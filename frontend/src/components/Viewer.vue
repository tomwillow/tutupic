<script setup lang="ts">
import { ref, computed, watch, onMounted, onUnmounted, nextTick } from 'vue'
import { api, originalUrl, videoUrl, type Asset } from '../api'
import {
  resolveSwipe, isTap, trackTransform, settleSwipe, COMMIT_FREEZE_FRAMES,
  slideSourceTiers, formatPageLabel, shouldPrefetchMore, detailSections, type SlideRole,
  originalBarState, originalBarText,
} from '../logic'
import { deleteSelected } from '../composables/useAssetActions'
import {
  canEdit, applyEditState, editTransformCss, hasPendingEdit, normalizeEditState,
  IDENTITY_EDIT, type EditState, type EditOp,
} from '../edit'
import { versionOf, bumpVersion, thumbUrl } from '../assetVersion'

const props = defineProps<{
  list: Asset[]
  index: number
  origin: 'photo' | 'file'
  total?: number
  loadMore?: () => Promise<void>
}>()
const emit = defineEmits<{
  close: [currentPath: string]
  deleted: [path: string]
}>()

const idx = ref(props.index)
const immersive = ref(false)
const infoOpen = ref(false)
const detail = ref<any>(null)
const originalFailed = ref(false)
const originalReady = ref(false)

// 缩放/平移
const scale = ref(1)
const tx = ref(0)
const ty = ref(0)
const pinchStart = ref<{ dist: number; scale: number } | null>(null)
const panStart = ref<{ x: number; y: number; tx: number; ty: number } | null>(null)

// 跟手滑动：dragX 是当前手指水平位移， transitional 松手后吸附
const dragX = ref(0)
const dragging = ref(false)
const committing = ref(false) // 提交复位的那一帧：轨道过渡必须为 none
const stageW = ref(1)

const current = computed(() => props.list[idx.value])
// 页码用总数 total（来自来源视图），缺省回落 list.length（如文件视图全量列表）
const pageLabel = computed(() => formatPageLabel(idx.value, props.total ?? props.list.length))
const isVideo = computed(() => current.value?.media_type === 'video')
// 舞台短边（Q11=a）：用于判定 current 是否需要加载原图
const stageH = ref(1)
const stageMin = computed(() => Math.min(stageW.value, stageH.value))

// === 分级预加载：每格按 320 打底 → 1024 覆盖（→ 条件原图），加载完成逐级切换 ===
// tiers[asset.path] = 该图已成功加载的尺寸档位集合
const loadedTiers = ref<Record<string, Set<number>>>({})

function tiersOf(role: SlideRole, a: Asset | null): number[] {
  if (!a) return []
  return slideSourceTiers(role, a.media_type, stageMin.value, scale.value)
}
function isTierLoaded(path: string, tier: number): boolean {
  return !!loadedTiers.value[path]?.has(tier)
}
function onTierLoad(a: Asset, tier: number) {
  if (!loadedTiers.value[a.path]) loadedTiers.value[a.path] = new Set()
  loadedTiers.value[a.path].add(tier)
}
// 当前显示的档位：取已加载的最高级，否则最低级（打底图先显示）
function activeTier(a: Asset, tiers: number[]): number {
  let active = tiers[0] ?? 1024
  for (const t of tiers) if (isTierLoaded(a.path, t)) active = t
  return active
}
// 旧接口保留给现有 loadOriginal 状态提示：原图加载成功/失败标记
function onOriginalLoaded() { originalReady.value = true; originalFailed.value = false }
function onOriginalFailed() { originalFailed.value = true }
const prev = computed(() => idx.value > 0 ? props.list[idx.value - 1] : null)
const next = computed(() => idx.value < props.list.length - 1 ? props.list[idx.value + 1] : null)
// 三图轨道位置：基准恒为 -100%（current 永远在中间那张）+ 手指位移，与 idx 无关
const trackStyle = computed(() => trackTransform(idx.value, dragX.value, dragging.value, committing.value))

// 尺寸档位 → 图片 URL。
// 版本号来自模块级 store（按 path），编辑保存后 bump；重开查看器不会归零，
// 避免 URL 退回 v=0 命中编辑前缓存的旧方向位图。
function tierSrc(a: Asset, tier: number): string {
  const v = versionOf(a.path)
  if (tier === 0) return originalUrl(a.path) + '&v=' + v
  return thumbUrl(a.path, tier)
}
// tier 是否作为「可见覆盖层」：首档始终显示（打底），更高档加载完成后叠加覆盖。
function tierVisible(a: Asset, tiers: number[], tier: number): boolean {
  if (tier === tiers[0]) return true
  return isTierLoaded(a.path, tier)
}

// 监听当前项而非 idx：删除后父级替换 list、同一 idx 指向下一张时也要刷新详情
watch(() => current.value?.path, async () => {
  resetView()
  await loadDetail()
  // originalLoading 由 computed 派生，这里只需复位底层状态；切图后 tier-0 不存在则自动回到未请求态
  originalFailed.value = false
  originalReady.value = false
})

function resetView() {
  scale.value = 1; tx.value = 0; ty.value = 0
  pinchStart.value = null; panStart.value = null
}

async function loadDetail() {
  try { detail.value = await api.detail(current.value.path) } catch (e) { detail.value = null }
}

// 详情页分区：文件属性 + EXIF 属性（纯函数，TDD 覆盖）
const sections = computed(() => detailSections(detail.value))

// 触底预加载下一页（仅 photo 来源，Q9/Q13）：距已加载末尾 2 张时无感加载
const moreLoading = ref(false)
const moreError = ref(false)
watch([idx, () => props.list.length, () => props.total], () => {
  if (props.origin !== 'photo' || !props.loadMore || moreError.value || moreLoading.value) return
  const loaded = props.list.length
  const total = props.total ?? loaded
  if (shouldPrefetchMore(idx.value, loaded, total, false)) {
    moreLoading.value = true
    props.loadMore().then(() => { moreLoading.value = false }).catch(() => {
      moreLoading.value = false; moreError.value = true
    })
  }
})
function retryMore() {
  moreError.value = false
  if (props.loadMore) {
    moreLoading.value = true
    props.loadMore().then(() => { moreLoading.value = false }).catch(() => {
      moreLoading.value = false; moreError.value = true
    })
  }
}

function close() {
  if (editBlock.value) { editBlock.value = ''; return }
  if (editing.value) { interceptEditNavigation(); return }
  if (scale.value > 1) { resetView(); return }
  emit('close', current.value?.path || '')
}

// 删除当前项：与文件/照片视图走同一条公共链路（确认 + affectCount + /api/delete 回收站）。
// 删除成功后通知父级同步底层数据源，并就地翻到相邻的下一张；删空则退出查看器。
const deleting = ref(false)
async function onDelete() {
  if (deleting.value) return
  const path = current.value?.path
  if (!path) return
  deleting.value = true
  try {
    const r = await deleteSelected([path])
    if (!r || r.outcome.failed_paths.includes(path) || r.remaining_paths.includes(path)) return // 取消确认 / 失败 → 什么都不做
    // 记录删除前是否末尾项，供跳转决策（父级同步 list 后 idx 会落在已删项位置）
    const wasLast = idx.value >= props.list.length - 1
    emit('deleted', path)
    await nextTick() // 等父级用新 list 刷新 props.list
    if (props.list.length === 0) {
      emit('close', '')
      return
    }
    // 删中间项：新 list 里同一 idx 已是下一张，无需动；删末尾项：回退到新的最后一张
    if (wasLast && idx.value > props.list.length - 1) idx.value = props.list.length - 1
  } finally {
    deleting.value = false
  }
}

// === 图片编辑：无损旋转/翻转（jpegtran DCT 域），即时预览 + 完成才落盘 ===
const editing = ref(false)
const editState = ref<EditState>({ ...IDENTITY_EDIT })
const editSaving = ref(false)
const editError = ref(false)
const editBlock = ref<'' | 'plain' | 'dirty'>('') // 滑动拦截弹窗类型
const editFlipInstant = ref(false) // 翻转瞬间关 transition（避免 scale 经过 0 压扁动画）
const canEditCurrent = computed(() => canEdit(current.value?.path || '', current.value?.media_type || 'image'))
// 编辑预览的 CSS transform：固定 rotate + scaleX + scaleY 结构，保证角度数值插值方向正确
const editCss = computed(() => editTransformCss(editState.value))
const editDirty = computed(() => hasPendingEdit(editState.value))

function openEdit() {
  if (!canEditCurrent.value) return
  editing.value = true
  editState.value = { ...IDENTITY_EDIT }
  editError.value = false
  editBlock.value = ''
  editFlipInstant.value = false
  // 编辑态复位视图，避免缩放/平移干扰预览
  resetView()
}
function closeEdit() {
  editing.value = false
  editState.value = { ...IDENTITY_EDIT }
  editError.value = false
  editBlock.value = ''
  editFlipInstant.value = false
}
function cancelEdit() { closeEdit() }

function onEditOp(op: EditOp) {
  if (op === 'flipH' || op === 'flipV') {
    // Q3=a：翻转瞬间切换，无压扁动画。关 transition → 改状态 → 下一帧恢复 transition。
    editFlipInstant.value = true
    editState.value = applyEditState(editState.value, op)
    nextTick(() => nextTick(() => { editFlipInstant.value = false }))
  } else {
    // 旋转（含 180°，deg 累加基于当前角度）与 reset（deg 动画归零）：保留 transition。
    editFlipInstant.value = false
    editState.value = applyEditState(editState.value, op)
  }
}

// 完成编辑：把累积变换作为单个 D4 op 提交后端（原子写 + 缩略图重生成）。
async function saveEdit() {
  if (editSaving.value || !current.value) return
  if (!editDirty.value) { closeEdit(); return }
  const path = current.value.path
  editSaving.value = true
  editError.value = false
  try {
    const op = normalizeEditState(editState.value)
    const res = await api.edit(path, op)
    // 用后端回传的新尺寸刷新当前资产（供详情页/播放器使用）
    if (current.value) {
      current.value.width = res.width
      current.value.height = res.height
    }
    // bump 模块级版本号：所有档位（320/1024/原图）重新请求，且退出重开后不归零，
    // 不再复用编辑前的旧方向缩略图。
    bumpVersion(path)
    loadedTiers.value = {}
    await loadDetail()
    closeEdit()
  } catch (e) {
    editError.value = true // 显示"保存失败·重试"条，不退出编辑态，不静默
  } finally {
    editSaving.value = false
  }
}
function retryEdit() { editError.value = false; saveEdit() }

// 编辑态下的切图/返回企图：归零滑动并弹窗询问。
function interceptEditNavigation(): boolean {
  if (!editing.value) return false
  dragX.value = 0
  dragging.value = false
  editBlock.value = editDirty.value ? 'dirty' : 'plain'
  return true
}
// 弹窗：继续编辑（留在当前图，丢弃本次滑动意图）
function editBlockContinue() { editBlock.value = '' }
// 弹窗：退出编辑（无暂存时）
function editBlockExit() { closeEdit() }
// 弹窗：保存并退出（有暂存时）
async function editBlockSaveExit() {
  editBlock.value = ''
  await saveEdit()
}
// 弹窗：放弃并退出（有暂存时）
function editBlockDiscard() { closeEdit() }

// === 两阶段翻页：先动画到相邻图居中，再无过渡提交 idx（避免闪现） ===
let settleTimer: number | null = null
let pendingCommit = 0
const SETTLE_MS = 260 // 与 trackTransform 中 transition 0.25s 对齐

function clearSettle() {
  if (settleTimer !== null) {
    clearTimeout(settleTimer)
    settleTimer = null
  }
}

// 提交阶段：先关闭过渡，再同时改 idx 与复位 dragX，保证视觉位置不变。
// 关键：复位帧必须让浏览器真正 paint 至少 COMMIT_FREEZE_FRAMES 帧后才能恢复过渡。
// 若用 nextTick（microtask，同一帧内）恢复，浏览器会把「none 复位」与「恢复过渡」
// 合并到同一帧，最终按 0.25s 播放 dragX 复位 → 相邻图滑到主图后又反向滑一次。
function commitSettle() {
  clearSettle()
  committing.value = true // 关过渡：dragX 复位不产生动画
  dragging.value = true
  if (pendingCommit !== 0) idx.value += pendingCommit
  pendingCommit = 0
  dragX.value = 0
  let frames = 0
  const unfreeze = () => {
    if (++frames < COMMIT_FREEZE_FRAMES) { requestAnimationFrame(unfreeze); return }
    committing.value = false // 跨帧后恢复过渡，供后续手势使用
    dragging.value = false
  }
  requestAnimationFrame(unfreeze)
}

function go(delta: number) {
  if (interceptEditNavigation()) return // 编辑态：归零并弹窗，不切图
  const width = stageW.value || (document.querySelector('.stage') as HTMLElement)?.clientWidth || 1
  const plan = settleSwipe(delta > 0 ? 'next' : 'prev', idx.value, props.list.length, width)
  dragging.value = false // 开过渡
  dragX.value = plan.targetDragX // 阶段一：把相邻图平滑推到主图位
  if (plan.commitDelta !== 0) {
    pendingCommit = plan.commitDelta
    clearSettle()
    settleTimer = window.setTimeout(commitSettle, SETTLE_MS)
  } else {
    pendingCommit = 0
    clearSettle()
  }
}

function onKey(e: KeyboardEvent) {
  if (e.key === 'Escape') {
    if (editBlock.value) { editBlock.value = ''; return }
    if (editing.value) { interceptEditNavigation(); return }
    close(); return
  }
  if (e.key === 'ArrowLeft' || e.key === 'ArrowRight') {
    if (interceptEditNavigation()) return
    go(e.key === 'ArrowLeft' ? -1 : 1)
  }
}

// === 触摸：绑在 stage 上，按钮点击不会误触发 ===
function dist(t: TouchList) {
  const dx = t[0].clientX - t[1].clientX
  const dy = t[0].clientY - t[1].clientY
  return Math.hypot(dx, dy)
}
const touchStart = ref<{ x: number; y: number; time: number } | null>(null)

function onTouchStart(e: TouchEvent) {
  if (settleTimer !== null) commitSettle() // 上一次翻页动画未完成：先落地，避免状态错乱
  // 编辑态：只记录起点用于识别滑动意图，绝不进入翻页拖动
  if (editing.value) {
    if (e.touches.length === 1) {
      touchStart.value = { x: e.touches[0].clientX, y: e.touches[0].clientY, time: Date.now() }
    } else {
      touchStart.value = null
    }
    dragging.value = false
    dragX.value = 0
    return
  }
  if (e.touches.length === 2) {
    pinchStart.value = { dist: dist(e.touches), scale: scale.value }
    touchStart.value = null
    dragging.value = false
    dragX.value = 0
  } else if (e.touches.length === 1) {
    if (scale.value > 1) {
      panStart.value = { x: e.touches[0].clientX, y: e.touches[0].clientY, tx: tx.value, ty: ty.value }
    } else {
      touchStart.value = { x: e.touches[0].clientX, y: e.touches[0].clientY, time: Date.now() }
      dragging.value = true
      stageW.value = (e.currentTarget as HTMLElement).clientWidth || 1
    }
  }
}
function onTouchMove(e: TouchEvent) {
  if (e.touches.length === 2 && pinchStart.value) {
    const ratio = dist(e.touches) / pinchStart.value.dist
    scale.value = Math.max(0.3, Math.min(6, pinchStart.value.scale * ratio))
    if (scale.value > 1 && !originalReady.value && !originalLoading.value) loadOriginal()
    e.preventDefault()
  } else if (e.touches.length === 1 && panStart.value) {
    tx.value = panStart.value.tx + (e.touches[0].clientX - panStart.value.x)
    ty.value = panStart.value.ty + (e.touches[0].clientY - panStart.value.y)
    e.preventDefault()
  } else if (e.touches.length === 1 && dragging.value && touchStart.value) {
    // 当前图跟随手指；边缘处阻尼（clamp 视觉反馈）
    let dx = e.touches[0].clientX - touchStart.value.x
    if ((idx.value === 0 && dx > 0) || (idx.value === props.list.length - 1 && dx < 0)) dx *= 0.35
    dragX.value = dx
    e.preventDefault()
  }
}
function onTouchEnd(e: TouchEvent) {
  if (e.touches.length > 0) return
  // 双指缩小到小于适应屏 → 退出
  if (pinchStart.value && scale.value < 1) {
    clearSettle()
    resetView(); dragX.value = 0; dragging.value = false
    emit('close', current.value?.path || '')
    return
  }
  pinchStart.value = null
  panStart.value = null

  let swiped = false
  const start = touchStart.value
  touchStart.value = null
  if (start) {
    const dx = e.changedTouches[0].clientX - start.x
    const dy = e.changedTouches[0].clientY - start.y
    const dt = Date.now() - start.time
    const swipe = resolveSwipe(dx, dy, scale.value, Math.min(50, stageW.value * 0.15))
    if (editing.value) {
      // 编辑态：滑动→归零并弹窗；点按→切沉浸（编辑栏始终显示，不受影响）
      if (swipe !== 'none') interceptEditNavigation()
      else if (isTap(dx, dy, dt)) immersive.value = !immersive.value
      swiped = true // 不触发下面的拖拽回弹（编辑态 dragX 恒为 0）
    } else if (swipe !== 'none') {
      swiped = true
      go(swipe === 'next' ? 1 : -1) // 阶段一动画由 go() 接管 dragX/dragging
    } else if (isTap(dx, dy, dt)) {
      immersive.value = !immersive.value
    }
  }
  if (swiped) return // 翻页动画进行中，不能再清零
  dragging.value = false
  dragX.value = 0 // 未翻页：回弹原位
}

function onDoubleClick() {
  scale.value = scale.value > 1 ? 1 : 2
  if (scale.value > 1) loadOriginal()
  else resetView()
}

// 档位与加载状态（版本号来自模块级 assetVersion store，见 tierSrc）
const currentTiers = computed(() => tiersOf('current', current.value))
const originalRequested = computed(() => !isVideo.value && currentTiers.value.includes(0))
const originalLoading = computed(() => originalRequested.value && !originalReady.value && !originalFailed.value)
const originalBar = computed(() => {
  const a = current.value
  if (!a) return { state: 'hidden' as const, text: '' }
  const state = originalBarState({
    path: a.path,
    mediaType: a.media_type,
    isCurrent: true,
    editing: editing.value,
    tier0Loaded: originalReady.value,
    tier0Loading: originalLoading.value,
  })
  return { state, text: originalBarText(state, a.path) }
})

function onTierImgLoad(a: Asset, tier: number) {
  onTierLoad(a, tier)
  if (tier === 0) onOriginalLoaded()
}
function onTierImgError(_a: Asset, tier: number) {
  if (tier === 0) onOriginalFailed()
}
function loadOriginal() { /* 兼容：放大时 tiers 已自动加入 0 档，无需额外动作 */ }
function retryOriginal() {
  originalFailed.value = false
  originalReady.value = false
  bumpVersion(current.value.path) // 变更 key 强制重建所有档位 <img> 重新请求（附新版本号绕缓存）
}

function measureStage() {
  const el = document.querySelector('.stage') as HTMLElement | null
  if (!el) return
  stageW.value = el.clientWidth || 1
  stageH.value = el.clientHeight || 1
}
onMounted(() => {
  window.addEventListener('keydown', onKey)
  window.addEventListener('resize', measureStage)
  measureStage()
  loadDetail()
})
onUnmounted(() => {
  window.removeEventListener('keydown', onKey)
  window.removeEventListener('resize', measureStage)
  clearSettle()
})
</script>

<template>
  <div class="viewer" :class="{ immersive }">
    <div v-if="originalBar.text" class="original-bar" :class="originalBar.state">{{ originalBar.text }}</div>
    <div class="vtop">
      <button class="vbtn" @click="close">‹ 返回</button>
      <span class="page">{{ pageLabel }}</span>
      <span class="spacer"></span>
      <button class="vbtn" @click="infoOpen = !infoOpen">ⓘ</button>
    </div>

    <!-- 三图轨道：触摸只绑在 stage，按钮不误触沉浸。
         每格按 path+档位 设 key：切图时重建 DOM，杜绝复用旧位图闪现当前图。
         320 打底先显，1024（及条件原图）加载完叠加覆盖。 -->
    <div class="stage"
         @touchstart="onTouchStart" @touchmove="onTouchMove" @touchend="onTouchEnd"
         @dblclick="onDoubleClick">
      <div class="track" :style="trackStyle">
        <div class="slide" v-if="prev">
          <img v-for="t in tiersOf('prev', prev)" :key="`${prev.path}#${t}#${versionOf(prev.path)}`" class="layer"
               :class="{ hidden: !tierVisible(prev, tiersOf('prev', prev), t) }"
               :src="tierSrc(prev, t)" :alt="prev.path" draggable="false"
               @load="onTierImgLoad(prev, t)" />
        </div>
        <div class="slide" v-else></div>
        <div class="slide current">
          <template v-if="!isVideo">
            <img v-for="t in currentTiers" :key="`${current.path}#${t}#${versionOf(current.path)}`" class="layer"
                 :class="[{ hidden: !tierVisible(current, currentTiers, t) }, { editing }, { 'flip-instant': editFlipInstant }]"
                 :src="tierSrc(current, t)" :alt="current?.path" draggable="false"
                 :style="{ transform: editing ? editCss : `translate(${tx}px, ${ty}px) scale(${scale})` }"
                 @load="onTierImgLoad(current, t)" @error="onTierImgError(current, t)" />
          </template>
          <video v-else :key="current.path" :src="videoUrl(current?.path || '')" controls autoplay playsinline></video>
        </div>
        <div class="slide" v-if="next">
          <img v-for="t in tiersOf('next', next)" :key="`${next.path}#${t}#${versionOf(next.path)}`" class="layer"
               :class="{ hidden: !tierVisible(next, tiersOf('next', next), t) }"
               :src="tierSrc(next, t)" :alt="next.path" draggable="false"
               @load="onTierImgLoad(next, t)" />
        </div>
        <div class="slide" v-else></div>
      </div>
    </div>

    <button v-if="idx > 0" class="nav left" @click="go(-1)">‹</button>
    <button v-if="idx < list.length - 1" class="nav right" @click="go(1)">›</button>

    <div v-if="moreError" class="notice bottom error" @click="retryMore">加载下一页失败 · 点击重试</div>

    <div v-if="editError" class="notice bottom error" @click="retryEdit">保存失败 · 点击重试</div>

    <!-- 编辑态：编辑栏原地替换下边栏 -->
    <div v-if="editing" class="editbar">
      <div class="edit-ops">
        <button class="edit-op" :disabled="!canEditCurrent" @click="onEditOp('rot270')" title="向左旋转90°">
          <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M3 12a9 9 0 1 0 9-9 9.75 9.75 0 0 0-6.74 2.74L3 8"/><path d="M3 3v5h5"/></svg>
          <span class="edit-label">左转</span>
        </button>
        <button class="edit-op" :disabled="!canEditCurrent" @click="onEditOp('rot90')" title="向右旋转90°">
          <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M21 12a9 9 0 1 1-9-9 9.75 9.75 0 0 1 6.74 2.74L21 8"/><path d="M21 3v5h5"/></svg>
          <span class="edit-label">右转</span>
        </button>
        <button class="edit-op" :disabled="!canEditCurrent" @click="onEditOp('rot180')" title="旋转180°">
          <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M20 7a8 8 0 0 0-14-2L4 7"/><path d="M4 3v4h4"/><path d="M4 17a8 8 0 0 0 14 2l2-2"/><path d="M20 21v-4h-4"/></svg>
          <span class="edit-label">180°</span>
        </button>
        <button class="edit-op" :disabled="!canEditCurrent" @click="onEditOp('flipH')" title="水平翻转">
          <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M12 3v18"/><path d="m8 7-4 5 4 5"/><path d="m16 7 4 5-4 5"/></svg>
          <span class="edit-label"><span>水平</span><span>翻转</span></span>
        </button>
        <button class="edit-op" :disabled="!canEditCurrent" @click="onEditOp('flipV')" title="垂直翻转">
          <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M3 12h18"/><path d="m7 8 5-4 5 4"/><path d="m7 16 5 4 5-4"/></svg>
          <span class="edit-label"><span>垂直</span><span>翻转</span></span>
        </button>
        <button class="edit-op" :disabled="!canEditCurrent" @click="onEditOp('reset')" title="重置">
          <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M3 12a9 9 0 1 0 9-9 9.75 9.75 0 0 0-6.74 2.74L3 8"/><path d="M3 3v5h5"/></svg>
          <span class="edit-label">重置</span>
        </button>
      </div>
      <div class="edit-actions">
        <button class="edit-done" :disabled="editSaving || !editDirty" @click="saveEdit">{{ editSaving ? '保存中…' : '完成' }}</button>
        <button class="edit-cancel" :disabled="editSaving" @click="cancelEdit">取消</button>
      </div>
    </div>

    <!-- 普通态下边栏 -->
    <div v-else class="vbottom">
      <button class="vbtn" :disabled="deleting" @click="onDelete">{{ deleting ? '删除中…' : '删除' }}</button>
      <button class="vbtn" :disabled="!canEditCurrent" :title="canEditCurrent ? '编辑图片' : '该格式暂不支持旋转'" @click="openEdit">编辑</button>
      <button class="vbtn" @click="infoOpen = !infoOpen">更多</button>
    </div>

    <!-- 编辑态滑动拦截弹窗 -->
    <div v-if="editBlock" class="edit-block-mask" @click.self="editBlockContinue">
      <div class="edit-block-card">
        <template v-if="editBlock === 'plain'">
          <p>滑动会退出编辑状态，是否继续？</p>
          <div class="edit-block-btns">
            <button @click="editBlockContinue">继续编辑</button>
            <button class="primary" @click="editBlockExit">退出编辑</button>
          </div>
        </template>
        <template v-else>
          <p>有未保存的修改，如何处理？</p>
          <div class="edit-block-btns three">
            <button class="primary" :disabled="editSaving" @click="editBlockSaveExit">{{ editSaving ? '保存中…' : '保存并退出' }}</button>
            <button @click="editBlockContinue">继续编辑</button>
            <button @click="editBlockDiscard">放弃并退出</button>
          </div>
        </template>
      </div>
    </div>

    <div v-if="infoOpen" class="info-panel" @click.self="infoOpen = false">
      <div class="info-card">
        <div class="info-head">
          <h3>图片信息</h3>
        </div>
        <div class="info-body">
          <p class="path">{{ current?.path }}</p>
          <template v-if="detail">
            <h4>文件属性</h4>
            <p v-for="f in sections.file" :key="'f-' + f.label"><b>{{ f.label }}</b> {{ f.value }}</p>
            <h4>EXIF 属性</h4>
            <p v-if="sections.exif.length === 0" class="hint">无 EXIF 信息</p>
            <p v-for="f in sections.exif" :key="'e-' + f.label"><b>{{ f.label }}</b> {{ f.value }}</p>
          </template>
          <p v-else class="hint">加载中…</p>
        </div>
        <div class="info-foot">
          <button @click="infoOpen = false">关闭</button>
        </div>
      </div>
    </div>
  </div>
</template>

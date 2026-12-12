<script setup lang="ts">
import { ref, computed, watch, onMounted, onUnmounted, nextTick } from 'vue'
import { api, originalUrl, videoUrl, previewUrl, type Asset } from '../api'
import { resolveSwipe, isTap, trackTransform, settleSwipe, COMMIT_FREEZE_FRAMES } from '../logic'
import { deleteSelected } from '../composables/useAssetActions'

const props = defineProps<{
  list: Asset[]
  index: number
  origin: 'photo' | 'file'
}>()
const emit = defineEmits<{
  close: [currentPath: string]
  deleted: [path: string]
}>()

const idx = ref(props.index)
const immersive = ref(false)
const infoOpen = ref(false)
const detail = ref<any>(null)
const originalLoading = ref(false)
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
const pageLabel = computed(() => `${idx.value + 1}/${props.list.length}`)
const isVideo = computed(() => current.value?.media_type === 'video')
const prev = computed(() => idx.value > 0 ? props.list[idx.value - 1] : null)
const next = computed(() => idx.value < props.list.length - 1 ? props.list[idx.value + 1] : null)
// 三图轨道位置：基准恒为 -100%（current 永远在中间那张）+ 手指位移，与 idx 无关
const trackStyle = computed(() => trackTransform(idx.value, dragX.value, dragging.value, committing.value))

function imgSrcOf(a: Asset | null) {
  if (!a) return ''
  return a.media_type === 'cr2' || a.media_type === 'image' ? originalUrl(a.path) : previewUrl(a.path)
}

// 监听当前项而非 idx：删除后父级替换 list、同一 idx 指向下一张时也要刷新详情
watch(() => current.value?.path, async () => {
  resetView()
  await loadDetail()
  if (isVideo.value) { originalLoading.value = false; originalReady.value = false; return }
  originalLoading.value = false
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

function close() {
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
    if (!(await deleteSelected([path]))) return // 取消确认 / 失败 → 什么都不做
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
  if (e.key === 'ArrowLeft') go(-1)
  else if (e.key === 'ArrowRight') go(1)
  else if (e.key === 'Escape') close()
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
    if (swipe !== 'none') {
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

async function loadOriginal() {
  if (originalLoading.value || originalReady.value) return
  originalLoading.value = true
  originalFailed.value = false
  try {
    await new Promise<void>((resolve, reject) => {
      const img = new Image()
      img.onload = () => resolve()
      img.onerror = () => reject(new Error('fail'))
      img.src = originalUrl(current.value.path) + '&t=' + Date.now()
    })
    originalReady.value = true
  } catch (e) {
    originalFailed.value = true
  } finally {
    originalLoading.value = false
  }
}
function retryOriginal() { originalFailed.value = false; originalReady.value = false; loadOriginal() }

onMounted(() => { window.addEventListener('keydown', onKey); loadDetail() })
onUnmounted(() => { window.removeEventListener('keydown', onKey); clearSettle() })
</script>

<template>
  <div class="viewer" :class="{ immersive }">
    <div v-if="originalLoading" class="notice">正在加载原图…</div>
    <div v-if="originalFailed" class="notice error" @click="retryOriginal">原图加载失败 · 点击重试</div>

    <div class="vtop">
      <button class="vbtn" @click="close">‹ 返回</button>
      <span class="page">{{ pageLabel }}</span>
      <span class="spacer"></span>
      <button class="vbtn" @click="infoOpen = !infoOpen">ⓘ</button>
    </div>

    <!-- 三图轨道：触摸只绑在 stage，按钮不误触沉浸 -->
    <div class="stage"
         @touchstart="onTouchStart" @touchmove="onTouchMove" @touchend="onTouchEnd"
         @dblclick="onDoubleClick">
      <div class="track" :style="trackStyle">
        <div class="slide" v-if="prev">
          <img :src="imgSrcOf(prev)" :alt="prev.path" draggable="false" />
        </div>
        <div class="slide" v-else></div>
        <div class="slide current">
          <img v-if="!isVideo" :src="imgSrcOf(current)" :alt="current?.path" draggable="false"
               :style="{ transform: `translate(${tx}px, ${ty}px) scale(${scale})` }" />
          <video v-else :src="videoUrl(current?.path || '')" controls autoplay playsinline></video>
        </div>
        <div class="slide" v-if="next">
          <img :src="imgSrcOf(next)" :alt="next.path" draggable="false" />
        </div>
        <div class="slide" v-else></div>
      </div>
    </div>

    <button v-if="idx > 0" class="nav left" @click="go(-1)">‹</button>
    <button v-if="idx < list.length - 1" class="nav right" @click="go(1)">›</button>

    <div class="vbottom">
      <button class="vbtn" :disabled="deleting" @click="onDelete">{{ deleting ? '删除中…' : '删除' }}</button>
      <button class="vbtn" @click="infoOpen = !infoOpen">更多</button>
    </div>

    <div v-if="infoOpen" class="info-panel" @click.self="infoOpen = false">
      <div class="info-card">
        <h3>图片信息</h3>
        <p class="path">{{ current?.path }}</p>
        <template v-if="detail">
          <p v-for="(v, k) in detail.exif" :key="k"><b>{{ k }}</b> {{ v }}</p>
          <p><b>尺寸</b> {{ detail.width }}×{{ detail.height }}</p>
          <p><b>大小</b> {{ (detail.size / 1024 / 1024).toFixed(2) }} MB</p>
        </template>
        <p v-else class="hint">加载中…</p>
        <button @click="infoOpen = false">关闭</button>
      </div>
    </div>
  </div>
</template>

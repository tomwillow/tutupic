<script setup lang="ts">
import { ref, onMounted, onUnmounted, watch, computed, nextTick } from 'vue'
import { api, type Asset } from '../api'
import { versionOf } from '../assetVersion'
import {
  groupByDate, loadScrollTop, shouldQueueReload, canLoadMore, overscrollReveal, isAtBottom,
  buildCategoryOptions, selectionAfterAction, type CategoryOption, type SelectAction,
} from '../logic'
import { useSelection } from '../composables/useSelection'
import { useBulkSelect } from '../composables/useBulkSelect'
import { deleteSelected, prepareMoveContext } from '../composables/useAssetActions'
import { getAutoExitSelectMode } from '../composables/useSettings'
import MoveDialog from './MoveDialog.vue'
import RenameDialog from './RenameDialog.vue'

const props = defineProps<{ highlight: string; category: string }>()
const emit = defineEmits<{
  open: [list: Asset[], index: number, origin: 'photo', total: number]
  'category-change': [c: string]
  'selection-change': [s: { selectMode: boolean; count: number; total: number }]
  freeze: [v: boolean]
}>()

const categories = ref<CategoryOption[]>([{ value: '全部', label: '全部' }])
const items = ref<Asset[]>([])
const total = ref(0)
const loading = ref(false)
const page = ref(0)
const pageSize = 300
const sentinel = ref<HTMLElement | null>(null)
const scroller = ref<HTMLElement | null>(null)

// 分组（数据数组始终完整；DOM 卸载交给浏览器 loading=lazy + 轻量节点，见下方说明）
const groups = computed(() => groupByDate(items.value).map((g, i) => ({ ...g, key: `${i}-${g.date}` })))

// === 选择模式：与文件视图共用 useSelection ===
const allPaths = computed(() => items.value.map(a => a.path))
const {
  selectMode, selected, allSelected,
  toggle, setSelection, removePaths: selRemovePaths,
  enterSelectMode, exitSelectMode, clearSelection,
  onTouchStart, onTouchEnd, onTouchMove, consumePress, onContextMenu,
} = useSelection({
  getAllPaths: () => allPaths.value,
  getTotal: () => total.value,
  onChange: (s) => emit('selection-change', s),
})

// 全选走批量加载状态机（与文件视图的即时全选不同）
const bulk = useBulkSelect()
// 全 UI 冻结跟随批量模态：模态在则冻结，关掉则解冻。
watch(() => bulk.state.value.active, (v) => emit('freeze', v))

// 移动对话框：导航上下文由 prepareMoveContext 算好。
const showMove = ref(false)
const moveInitial = ref('')
const moveFallbacks = ref<string[]>([])

// 重命名对话框：照片视图选中项都是文件，isDir 恒为 false。
const showRename = ref(false)
const renamePath = ref('')
const renameName = ref('')

// 触底拖拽「已到底」分割条
const endReveal = ref(0)          // 当前露出的高度（px）
const bottomTouchY = ref<number | null>(null)
const atEnd = computed(() => items.value.length >= total.value && total.value > 0 && !loading.value)
let pendingReload = false // 加载中被切分类时排队重载

async function loadCategories() {
  // 层级下拉：全部 → 当前目录（非根时）→ 当前目录的直接子目录
  // category 是完整路径（看图按钮从文件视图跳来时设为文件夹路径），
  // 用 files(category) 拿直接子目录；根（全部）时 files('') 给顶层目录。
  const p = props.category === '全部' ? '' : props.category
  try {
    const r = await api.files(p)
    categories.value = buildCategoryOptions(props.category, r.dirs ?? [])
  } catch (e) {
    // files 接口 404（目录刚被删等）时至少保留「全部 + 当前目录」
    categories.value = buildCategoryOptions(props.category, [])
  }
}

async function load(reset = true) {
  // BUG3 修复：加载中又切分类 → 排队重载，而不是被吞掉
  if (loading.value) {
    if (shouldQueueReload(loading.value, reset)) pendingReload = true
    return
  }
  loading.value = true
  try {
    if (reset) { page.value = 0; items.value = [] }
    const r = await api.timeline(props.category, pageSize, page.value * pageSize)
    items.value = items.value.concat(r.items)
    total.value = r.total
    page.value++
    // BUG2 修复：增量加载保持滚动位置，只有 reset 才回顶
    const host = scroller.value?.parentElement as HTMLElement || null
    const targetTop = loadScrollTop(reset, host?.scrollTop ?? 0)
    if (host) host.scrollTop = targetTop
    // 首屏插队：把当前可见批次顶到最高优先级；失败不影响浏览
    if (r.items.length > 0) {
      api.promoteTasks(r.items.slice(0, 60).map(a => a.path)).catch(() => {})
    }
  } finally {
    loading.value = false
    // 排队中的分类切换：本次加载结束后立即执行
    if (pendingReload) {
      pendingReload = false
      queueMicrotask(() => load(true))
    }
  }
}

function loadMore() {
  if (canLoadMore(items.value.length, total.value, loading.value)) load(false)
}

// 缩略图 URL 带内容版本号：编辑保存后 bump，返回照片流时不再复用旧方向缓存。
function thumbOf(a: Asset): string {
  return `/api/thumb?path=${encodeURIComponent(a.path)}&size=320&v=${versionOf(a.path)}`
}
function openAt(a: Asset) {
  if (consumePress()) return // 长按补发的 click 吞掉
  if (selectMode.value) { toggle(a.path); return }
  emit('open', items.value, items.value.findIndex(x => x.id === a.id), 'photo', total.value)
}

/**
 * 查看器触底加载下一页（Q9）：把新一页追加进同一 items 数组（viewerList 与本数组同引用，
 * 追加会就地反映到查看器 props.list）。返回 Promise 供查看器处理 loading/error。
 */
async function loadMoreForViewer(): Promise<void> {
  await load(false)
}

/** 顶部「全选」按钮：委托批量加载状态机。 */
async function onToggleAll() {
  if (allSelected.value) { clearSelection(); return }
  const { result, items: loaded } = await bulk.start(total.value, (offset, limit) =>
    api.timeline(props.category, limit, offset))
  if (result === 'done') setSelection(loaded.map(a => a.path))
  // 中止/失败：不动选中集，已选保留；已加载页留在 bulk 缓存供续传。
}

/** 中止全选：立刻停、解冻，选中态保持当前。 */
function onBulkAbort() { bulk.abort() }

/** 全选失败后重试本批。 */
async function onBulkRetry() {
  const { result, items: loaded } = await bulk.retry((offset, limit) =>
    api.timeline(props.category, limit, offset))
  if (result === 'done') setSelection(loaded.map(a => a.path))
}

function openMove() {
  if (!selected.value.size) return
  // 不再调用 api.dirs()（全树扫描的慢源）。照片视图当前目录取分类（「全部」视为根）。
  const currentDir = props.category === '全部' ? '' : props.category
  const ctx = prepareMoveContext(currentDir)
  moveInitial.value = ctx.initial
  moveFallbacks.value = ctx.fallbacks
  showMove.value = true
}

function onMoveDone(movedPaths: string[]) {
  if (!movedPaths.length) return
  selRemovePaths(movedPaths)
  bulk.removePaths(movedPaths)
  items.value = items.value.filter(a => !movedPaths.includes(a.path))
  finishAction('move')
}

/** 就地移除已删除/已搬走的资产（供查看器内删除同步调用）。 */
function removePaths(paths: string[]) {
  if (!paths.length) return
  selRemovePaths(paths)
  bulk.removePaths(paths)
  items.value = items.value.filter(a => !paths.includes(a.path))
}

async function doDelete() {
  if (!selected.value.size) return
  const paths = [...selected.value]
  const r = await deleteSelected(paths)
  if (!r) return
  const retained = new Set([...r.outcome.failed_paths, ...r.remaining_paths])
  removePaths(paths.filter(p => !retained.has(p)))
  finishAction('delete')
}

/** 打开重命名对话框：照片视图选中项都是文件，名称取 basename。 */
function openRename() {
  if (selected.value.size !== 1) return
  const p = [...selected.value][0]
  renamePath.value = p
  renameName.value = p.split('/').pop() || p
  showRename.value = true
}

/** 重命名完成：照片按 taken_at 排序（不依赖 name），就地换 path，定位到新路径并按开关收尾。 */
function onRenameDone(r: { oldPath: string; newPath: string; isDir: boolean }) {
  selRemovePaths([r.oldPath])
  bulk.removePaths([r.oldPath])
  items.value = items.value.map(a => a.path === r.oldPath ? { ...a, path: r.newPath } : a)
  finishAction('rename', r.newPath)
}

/** 重复文件清理后：就地移除已入回收站的项，并按开关收尾选择模式。 */
function afterDuplicateClean(paths: string[]) {
  if (!paths.length) return
  removePaths(paths)
  finishAction('delete')
}

defineExpose({ openMove, doDelete, openRename, removePaths, loadMoreForViewer, selectedPaths: () => [...selected.value], afterDuplicateClean })

// 高亮定位：查看器返回后滚动到当前图片；重命名后用内部 highlight 滚到新路径
const renameHighlight = ref('')
async function scrollToPath(p: string) {
  if (!p) return
  await nextTick()
  const el = document.querySelector(`[data-path="${CSS.escape(p)}"]`)
  if (el) {
    el.scrollIntoView({ behavior: 'smooth', block: 'center' })
    el.classList.add('just-viewed')
  }
}
watch(() => props.highlight, scrollToPath)
watch(renameHighlight, scrollToPath)

/**
 * 操作成功后的统一收尾：重命名先定位到新路径，再按开关决定是否退出选择模式。
 * 关闭开关时等价于改造前的既有行为（重命名保留选中新路径、移动/删除保持选择模式）。
 */
function finishAction(action: SelectAction, newPath = '') {
  const decision = selectionAfterAction(getAutoExitSelectMode(), action, newPath)
  if (decision.focusPath) {
    setSelection([decision.focusPath])
    renameHighlight.value = decision.focusPath
    setTimeout(() => { renameHighlight.value = '' }, 3000)
  }
  if (decision.exit) exitSelectMode()
}

// === 触底继续拖出「已到底」分割条 ===
const endDragging = ref(false)
function beginEndDrag(y: number) {
  if (!atEnd.value || !scrollHost) return
  if (isAtBottom(scrollHost.scrollTop, scrollHost.clientHeight, scrollHost.scrollHeight)) {
    bottomTouchY.value = y
    endDragging.value = true
  }
}
function moveEndDrag(y: number) {
  if (bottomTouchY.value === null) return
  endReveal.value = overscrollReveal(bottomTouchY.value, y, 72)
}
function endEndDrag() {
  if (bottomTouchY.value === null) return
  bottomTouchY.value = null
  endDragging.value = false
  endReveal.value = 0 // 松手回弹
}
function onBottomTouchStart(e: TouchEvent) {
  if (e.touches.length === 1) beginEndDrag(e.touches[0].clientY)
}
function onBottomTouchMove(e: TouchEvent) {
  if (e.touches.length === 1) moveEndDrag(e.touches[0].clientY)
}
function onMouseDown(e: MouseEvent) { beginEndDrag(e.clientY) }
function onMouseMove(e: MouseEvent) { if (endDragging.value) moveEndDrag(e.clientY) }
function onMouseUp() { endEndDrag() }

let io: IntersectionObserver | null = null
let scrollHost: HTMLElement | null = null
onMounted(() => {
  loadCategories()
  load()
  // 真正的滚动宿主是 .main（overflow-y:auto），不是 .timeline
  scrollHost = scroller.value?.parentElement as HTMLElement || null
  // 自动加载：底部哨兵进入视口就加载下一页
  io = new IntersectionObserver((entries) => {
    if (entries[0]?.isIntersecting) loadMore()
  }, { root: scrollHost, rootMargin: '300px' })
  if (sentinel.value) io.observe(sentinel.value)
  if (scrollHost) {
    scrollHost.addEventListener('touchstart', onBottomTouchStart, { passive: true })
    scrollHost.addEventListener('touchmove', onBottomTouchMove, { passive: true })
    scrollHost.addEventListener('touchend', endEndDrag, { passive: true })
    scrollHost.addEventListener('mousedown', onMouseDown)
    window.addEventListener('mousemove', onMouseMove)
    window.addEventListener('mouseup', onMouseUp)
  }
})
onUnmounted(() => {
  io?.disconnect()
  if (scrollHost) {
    scrollHost.removeEventListener('touchstart', onBottomTouchStart)
    scrollHost.removeEventListener('touchmove', onBottomTouchMove)
    scrollHost.removeEventListener('touchend', endEndDrag)
    scrollHost.removeEventListener('mousedown', onMouseDown)
    window.removeEventListener('mousemove', onMouseMove)
    window.removeEventListener('mouseup', onMouseUp)
  }
})
watch(() => props.category, () => {
  exitSelectMode()   // 切换分类退出选择态
  bulk.reset()      // 清空全选续传缓存，避免跨分类污染
  load()
  loadCategories()
})
</script>

<template>
  <div class="timeline" ref="scroller">
    <div class="tl-toolbar sticky-top">
      <template v-if="!selectMode">
        <select :value="category" class="cat-select" @change="emit('category-change', ($event.target as HTMLSelectElement).value)">
          <option v-for="c in categories" :key="c.value" :value="c.value">{{ c.label }}</option>
        </select>
        <span class="tl-count">{{ items.length }} / {{ total }} 张</span>
        <button class="fv-select-btn" @click="enterSelectMode()">选择</button>
      </template>
      <div v-else class="fv-selinfo">
        <span class="fv-selcount">已选 {{ selected.size }} / 共 {{ total }} 张</span>
        <button @click="onToggleAll">{{ allSelected ? '取消全选' : '全选' }}</button>
        <button @click="exitSelectMode">取消</button>
      </div>
    </div>

    <div v-for="g in groups" :key="g.key" class="date-group">
      <div class="date-header">{{ g.date }} <span>{{ g.list.length }}</span></div>
      <div class="grid" @contextmenu="onContextMenu">
        <div v-for="a in g.list" :key="a.id"
             class="cell" :data-path="a.path"
             :class="{ 'just-viewed': props.highlight === a.path, selected: selectMode && selected.has(a.path) }"
             @click="openAt(a)"
             @touchstart="onTouchStart(a.path)" @touchend="onTouchEnd" @touchmove="onTouchMove">
          <img v-if="a.media_type !== 'video'" :src="thumbOf(a)" :alt="a.path" loading="lazy" />
          <div v-else class="video-thumb">
            <span class="video-fallback" aria-hidden="true">🎬</span>
            <img :src="thumbOf(a)" :alt="a.path" loading="lazy" @error="($event.target as HTMLImageElement).style.display = 'none'" />
            <span class="play">▶</span>
          </div>
          <span v-if="a.media_type === 'cr2'" class="badge">RAW</span>
          <input v-if="selectMode" type="checkbox" class="cell-check" :checked="selected.has(a.path)" @click.stop="toggle(a.path)" />
        </div>
      </div>
    </div>

    <div v-if="loading" class="loading">加载中…</div>
    <div ref="sentinel" class="sentinel"></div>
    <div class="bottom-strip" :class="{ revealed: endReveal > 6, dragging: endDragging }" :style="{ height: endReveal + 'px' }">
      <span v-if="endReveal > 6">— 已到底 · 共 {{ total }} 张 —</span>
    </div>
    <div v-if="items.length === 0 && !loading" class="empty">这个分类下还没有照片</div>

    <!-- 公共移动对话框 -->
    <MoveDialog
      v-model:show="showMove"
      :paths="[...selected]"
      :initial="moveInitial"
      :fallbacks="moveFallbacks"
      @done="onMoveDone"
    />

    <!-- 公共重命名对话框 -->
    <RenameDialog
      v-model:show="showRename"
      :path="renamePath"
      :name="renameName"
      :is-dir="false"
      @done="onRenameDone"
    />

    <!-- 全选批量加载模态：冻结全部 UI，仅中止/重试/完成可解冻 -->
    <div v-if="bulk.state.value.active && bulk.state.value.phase !== 'done'" class="modal-mask bulk-mask">
      <div class="modal bulk-modal">
        <h2>正在全选全部照片</h2>
        <template v-if="bulk.state.value.phase === 'error'">
          <p class="bulk-error">加载失败：{{ bulk.state.value.errorMsg }}</p>
          <p class="hint">已加载 {{ bulk.state.value.loaded }} / {{ bulk.state.value.total }} 张，可从失败处继续。</p>
          <div class="bulk-actions">
            <button class="primary" @click="onBulkRetry">重试本批</button>
            <button @click="onBulkAbort">中止</button>
          </div>
        </template>
        <template v-else>
          <p class="bulk-progress">已加载 {{ bulk.state.value.loaded }} / {{ bulk.state.value.total }} 张</p>
          <div class="bulk-bar"><div class="bulk-bar-fill" :style="{ width: (bulk.state.value.total ? bulk.state.value.loaded / bulk.state.value.total * 100 : 0) + '%' }"></div></div>
          <p class="hint">{{ bulk.state.value.etaMs > 0 ? `预计还需约 ${Math.ceil(bulk.state.value.etaMs / 1000)} 秒` : '正在计算预计时间…' }}</p>
          <div class="bulk-actions">
            <button class="danger" @click="onBulkAbort">中止</button>
          </div>
        </template>
      </div>
    </div>
  </div>
</template>

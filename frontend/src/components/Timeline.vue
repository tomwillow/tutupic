<script setup lang="ts">
import { ref, onMounted, onUnmounted, watch, computed, nextTick } from 'vue'
import { api, type Asset } from '../api'
import {
  groupByDate, loadScrollTop, shouldQueueReload, canLoadMore, overscrollReveal, isAtBottom,
  buildCategoryOptions, type CategoryOption,
} from '../logic'

const props = defineProps<{ highlight: string; category: string }>()
const emit = defineEmits<{
  open: [list: Asset[], index: number, origin: 'photo']
  'category-change': [c: string]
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

function openAt(a: Asset) {
  emit('open', items.value, items.value.findIndex(x => x.id === a.id), 'photo')
}

// 高亮定位：查看器返回后滚动到当前图片
watch(() => props.highlight, async (p) => {
  if (!p) return
  await nextTick()
  const el = document.querySelector(`[data-path="${CSS.escape(p)}"]`)
  if (el) {
    el.scrollIntoView({ behavior: 'smooth', block: 'center' })
    el.classList.add('just-viewed')
  }
})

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
watch(() => props.category, () => { load(); loadCategories() })
</script>

<template>
  <div class="timeline" ref="scroller">
    <div class="tl-toolbar">
      <select :value="category" class="cat-select" @change="emit('category-change', ($event.target as HTMLSelectElement).value)">
        <option v-for="c in categories" :key="c.value" :value="c.value">{{ c.label }}</option>
      </select>
      <span class="tl-count">{{ items.length }} / {{ total }} 张</span>
    </div>

    <div v-for="g in groups" :key="g.key" class="date-group">
      <div class="date-header">{{ g.date }} <span>{{ g.list.length }}</span></div>
      <div class="grid">
        <div v-for="a in g.list" :key="a.id"
             class="cell" :data-path="a.path"
             :class="{ 'just-viewed': props.highlight === a.path }"
             @click="openAt(a)">
          <img v-if="a.media_type !== 'video'" :src="a.thumb_url" :alt="a.path" loading="lazy" />
          <div v-else class="video-thumb">
            <img :src="a.thumb_url" :alt="a.path" loading="lazy" />
            <span class="play">▶</span>
          </div>
          <span v-if="a.media_type === 'cr2'" class="badge">RAW</span>
        </div>
      </div>
    </div>

    <div v-if="loading" class="loading">加载中…</div>
    <div ref="sentinel" class="sentinel"></div>
    <div class="bottom-strip" :class="{ revealed: endReveal > 6, dragging: endDragging }" :style="{ height: endReveal + 'px' }">
      <span v-if="endReveal > 6">— 已到底 · 共 {{ total }} 张 —</span>
    </div>
    <div v-if="items.length === 0 && !loading" class="empty">这个分类下还没有照片</div>
  </div>
</template>

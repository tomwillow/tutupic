// 纯逻辑函数，无 Vue 依赖，便于单测。

export type SwipeResult = 'next' | 'prev' | 'none'

/**
 * 手势结束后的滑动判定。
 * dx>0 是右滑（看上一张），dx<0 是左滑（下一张）。
 * 仅当水平位移足够大、且明显大于垂直位移、且未处于放大态时才切图。
 */
export function resolveSwipe(dx: number, dy: number, scale: number, threshold = 50): SwipeResult {
  if (scale > 1) return 'none'
  if (Math.abs(dx) <= threshold) return 'none'
  if (Math.abs(dx) <= Math.abs(dy)) return 'none'
  return dx < 0 ? 'next' : 'prev'
}

/** 是否是「单击」（用于沉浸模式切换，位移小、时间短）。 */
export function isTap(dx: number, dy: number, dtMs: number, moveTol = 12, timeTol = 300): boolean {
  return Math.abs(dx) < moveTol && Math.abs(dy) < moveTol && dtMs < timeTol
}

export interface DateGroup<T> { date: string; list: T[] }

/** 按拍摄时间的本地日期分组（与 Timeline.vue 原逻辑一致）。 */
export function groupByDate<T extends { taken_at: number }>(items: T[]): DateGroup<T>[] {
  const map = new Map<string, T[]>()
  for (const a of items) {
    const d = new Date(a.taken_at * 1000)
    const key = Number.isNaN(d.getTime())
      ? '未知日期'
      : `${d.getFullYear()}年${d.getMonth() + 1}月${d.getDate()}日`
    if (!map.has(key)) map.set(key, [])
    map.get(key)!.push(a)
  }
  return [...map.entries()].map(([date, list]) => ({ date, list }))
}

export interface ViewState {
  tab: 'photo' | 'file' | 'discover'
  category: string
  dir: string
  view: string   // 查看器当前图片 path，空表示未打开
  upload: boolean
  trash: boolean
}

export const defaultState: ViewState = {
  tab: 'photo', category: '全部', dir: '', view: '', upload: false, trash: false,
}

/** 从 URL query 解析视图状态，缺省值回落到 defaultState。 */
export function parseState(search: string): ViewState {
  const q = new URLSearchParams(search)
  const tab = q.get('tab')
  return {
    tab: tab === 'file' || tab === 'discover' ? tab : 'photo',
    category: q.get('cat') || '全部',
    dir: q.get('dir') || '',
    view: q.get('view') || '',
    upload: q.get('upload') === '1',
    trash: q.get('trash') === '1',
  }
}

/** 把视图状态序列化为 URL query（省略缺省值，保持 URL 干净）。 */
export function buildQuery(s: ViewState): string {
  const q = new URLSearchParams()
  if (s.tab !== 'photo') q.set('tab', s.tab)
  if (s.category && s.category !== '全部') q.set('cat', s.category)
  if (s.dir) q.set('dir', s.dir)
  if (s.view) q.set('view', s.view)
  if (s.upload) q.set('upload', '1')
  if (s.trash) q.set('trash', '1')
  const str = q.toString()
  return str ? '?' + str : ''
}

/**
 * 长列表窗口渲染：根据滚动位置算出应渲染的索引范围 [start, end)。
 * buffer 是视口上下额外保留的项数，避免快速滚动露白。
 */
export function visibleRange(scrollTop: number, viewportH: number, rowH: number, total: number, bufferRows = 6): { start: number; end: number } {
  if (total <= 0 || rowH <= 0) return { start: 0, end: 0 }
  const count = Math.ceil(viewportH / rowH) + bufferRows * 2
  // 起始行向上留 buffer，但不早于 0、不晚于「尾部刚好装满一屏」的位置
  const maxStart = Math.max(0, total - count)
  const start = Math.min(maxStart, Math.max(0, Math.floor(scrollTop / rowH) - bufferRows))
  const end = Math.min(total, start + count)
  return { start, end }
}

// === 回归修复用纯函数（供 Viewer / Timeline 直接调用，测试可独立钳制） ===

/**
 * 三图轨道 CSS transform。轨道恒为 prev/current/next 三张，当前图永远在中间那张，
 * 所以基准偏移恒为 -100%，与列表序号 idx 无关；手指位移 dragX 叠加在其上。
 */
export function trackTransform(idx: number, dragX: number, dragging: boolean): { transform: string; transition: string } {
  // 轨道恒为 prev/current/next 三张，current 固定在中间（第 2 张），
  // 故基准偏移恒为 -100%（平移一个幻灯片宽度），与 idx 无关。
  // 修复前用 -idx*100%：idx=3 时 -300% 越过轨道末尾 → 空白（DSCF0091 回归）。
  void idx
  return {
    transform: `translateX(calc(-100% + ${dragX}px))`,
    transition: dragging ? 'none' : 'transform 0.25s ease',
  }
}

/** 一次加载后滚动位置应设成的值：reset=true 回顶，loadMore 保持原位。 */
export function loadScrollTop(reset: boolean, current: number): number {
  return reset ? 0 : current
}

/** 加载中又切了分类/目录时，是否需要排队重载（避免被 loading 守卫吞掉）。 */
export function shouldQueueReload(loading: boolean, reset: boolean): boolean {
  return loading && reset
}

/** 是否还能再加载一页。 */
export function canLoadMore(loaded: number, total: number, loading: boolean): boolean {
  return !loading && loaded < total
}

/** 触底后继续上拖露出的「已到底」分割条高度（0..max）。 */
export function overscrollReveal(startY: number, currentY: number, max = 72): number {
  const dy = currentY - startY
  return Math.max(0, Math.min(max, -dy))
}

/** 是否已滚动到底部（tol 为像素容差，容忍小数舍入）。 */
export function isAtBottom(scrollTop: number, clientHeight: number, scrollHeight: number, tol = 4): boolean {
  return scrollTop + clientHeight >= scrollHeight - tol
}

// 纯逻辑函数，无 Vue 依赖，便于单测。

export type SwipeResult = 'next' | 'prev' | 'none'

const videoExts = new Set(['.mp4', '.mov', '.avi', '.mts'])

/** 文件视图按扩展名识别视频，与后端媒体扫描保持一致。 */
export function isVideoFile(ext: string): boolean {
  return videoExts.has(ext.toLowerCase())
}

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
  tab: 'photo' | 'file' | 'discover' | 'settings' | 'tasks'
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
  const validTab = tab === 'file' || tab === 'discover' || tab === 'settings' || tab === 'tasks' ? tab : 'photo'
  const upload = q.get('upload') === '1'
  return {
    // 旧链接 ?upload=1 仍可直达上传抽屉，同时落到任务页（上传按钮现已归属任务页）
    tab: upload && validTab === 'photo' ? 'tasks' : validTab,
    category: q.get('cat') || '全部',
    dir: q.get('dir') || '',
    view: q.get('view') || '',
    upload,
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

export interface CategoryOption { value: string; label: string }

/**
 * 照片视图分类下拉的选项构造。
 * 顺序固定：全部 → 当前目录（仅非根时）→ 当前目录的直接子目录（"- " 前缀）。
 * subdirs 来自 api.files(path).dirs：name 为相对名、path 为完整路径，
 * 完整路径直接作为 value，保证下钻时 category 与 files.path 一致。
 */
export function buildCategoryOptions(category: string, subdirs: { name: string; path: string }[]): CategoryOption[] {
  const opts: CategoryOption[] = [{ value: '全部', label: '全部' }]
  if (category && category !== '全部') {
    opts.push({ value: category, label: '当前目录' })
  }
  for (const d of subdirs) {
    opts.push({ value: d.path, label: `- ${d.name}` })
  }
  return opts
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
/** 提交翻页后，dragX 从 ±stageW 复位到 0 时必须关闭过渡；否则浏览器会把
 *  「关过渡复位」与「恢复过渡」合并到同一帧，最终以 0.25s 播放复位
 *  → 相邻图滑到主图后又反向滑一次（二次跳变）。 */
export const COMMIT_FREEZE_FRAMES = 2

/** 轨道 transition：跟手 dragging 或提交复位 committing 时都必须是 none。 */
export function trackTransition(dragging: boolean, committing: boolean): string {
  return (dragging || committing) ? 'none' : 'transform 0.25s ease'
}

export function trackTransform(idx: number, dragX: number, dragging: boolean, committing = false): { transform: string; transition: string } {
  // 轨道恒为 prev/current/next 三张，current 固定在中间（第 2 张），
  // 故基准偏移恒为 -100%（平移一个幻灯片宽度），与 idx 无关。
  // 修复前用 -idx*100%：idx=3 时 -300% 越过轨道末尾 → 空白（DSCF0091 回归）。
  void idx
  return {
    transform: `translateX(calc(-100% + ${dragX}px))`,
    transition: trackTransition(dragging, committing),
  }
}

/**
 * 翻页吸附（settle）：松手判定要翻页时，不能立即改 idx（那样三图内容瞬间重排 → 闪现）。
 * 应先把轨道从手指当前位置动画到「目标图居中」的位置（targetDragX），
 * 动画结束后再在关闭过渡的一帧内提交 idx（commitDelta）并把 dragX 归零——
 * 由于动画末端和提交后显示的是同一张图且位置相同，肉眼无跳变。
 *
 * 轨道布局 [prev][current][next]，current 恒在中间；基准 -100%。
 * 下一张（右邻）要居中 → 轨道再左移一屏：targetDragX = -stageW，commitDelta = +1
 * 上一张（左邻）要居中 → 轨道再右移一屏：targetDragX = +stageW，commitDelta = -1
 */
export function settleSwipe(swipe: 'next' | 'prev' | 'none', idx: number, listLen: number, stageW: number): { targetDragX: number; commitDelta: number } {
  const delta = swipe === 'next' ? 1 : swipe === 'prev' ? -1 : 0
  const target = idx + delta
  if (delta === 0 || target < 0 || target >= listLen) return { targetDragX: 0, commitDelta: 0 }
  return { targetDragX: -delta * stageW, commitDelta: delta }
}

/** 给定 idx 与轨道位移，主图位（视口正中）当前显示的是第几张。 */
export function centerSlideIndex(idx: number, dragX: number, stageW: number): number {
  if (stageW <= 0) return idx
  return idx - Math.round(dragX / stageW)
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

// === 文件视图：选择模式纯函数 ===

export interface Crumb { name: string; path: string }

/**
 * 全路径分段：'' → 仅根 '/'；'a/b' → '/', 'a', 'a/b'。
 * 每段 name 为显示名，path 为可跳转的完整逻辑路径（根为 ''）。
 */
export function buildBreadcrumbs(path: string): Crumb[] {
  const segs = path.split('/').filter(Boolean)
  const out: Crumb[] = [{ name: '/', path: '' }]
  let acc = ''
  for (const s of segs) {
    acc = acc ? acc + '/' + s : s
    out.push({ name: s, path: acc })
  }
  return out
}

/**
 * 归一化选中集：若某祖先路径已选中，剔除其所有后代（目录与文件）。
 * 用于移动/删除提交前去重，避免「选了目录又选了它下面的文件」重复处理。
 * 纯字符串前缀判断——文件不会有后代，故无需知道类型信息。
 */
export function normalizeSelection(selected: string[]): string[] {
  const set = new Set(selected)
  const out: string[] = []
  for (const p of set) {
    let covered = false
    for (const q of set) {
      if (q !== p && p.startsWith(q + '/')) { covered = true; break }
    }
    if (!covered) out.push(p)
  }
  return out
}

/** 全选按钮的下一步：已全选 → 清空；否则 → 全选。 */
export function toggleAllSelected(allPaths: string[], selectedCount: number): string[] {
  return allPaths.length > 0 && selectedCount === allPaths.length ? [] : [...allPaths]
}

/** 整理类操作：移动 / 删除 / 重命名。 */
export type SelectAction = 'move' | 'delete' | 'rename'

/**
 * 整理操作成功后，选择模式的收尾决策（设置项 autoExitSelectMode 驱动）。
 * - autoExit=false：保持选择模式——改造前的既有行为，回归基线必须锁定。
 * - autoExit=true：退出选择模式——新默认行为。
 * - focusPath：重命名时无论是否退出，视图都要定位到新路径（Q8=A / Q9=A，
 *   行为等价于「重命名完成后手动点一下退出选择模式」前先滚到新文件）。
 */
export function selectionAfterAction(
  autoExit: boolean,
  action: SelectAction,
  newPath = ''
): { exit: boolean; focusPath: string } {
  return { exit: autoExit, focusPath: action === 'rename' ? newPath : '' }
}

/** 移动目标过滤：剔除自身及其后代目录，防止把目录移进自己/子目录。 */
export function filterMoveTargets(dirs: string[], selectedDirs: string[]): string[] {
  const blocked = new Set(selectedDirs)
  return dirs.filter(d => {
    for (const b of blocked) {
      if (d === b || d.startsWith(b + '/')) return false
    }
    return true
  })
}

// === 公共选择层：no-op 移动 / 批量全选纯函数 ===

/** 取路径的父目录：'a/b/c.jpg' → 'a/b'，'c.jpg' → ''（根）。 */
export function parentDir(path: string): string {
  const i = path.lastIndexOf('/')
  return i < 0 ? '' : path.slice(0, i)
}

/** 判断一项移动是否为 no-op：文件所在目录 == 目标目录。 */
export function isNoOpMove(path: string, target: string): boolean {
  return parentDir(path) === target
}

/**
 * 按 no-op 切分选中路径：同源的进 noOp（不计入移动请求），其余进 toMove。
 * 防止 rename/overwrite 策略下同源项被误处理（生成副本 / 先把源扔进回收站）。
 */
export function partitionNoOp(paths: string[], target: string): { toMove: string[]; noOp: string[] } {
  const toMove: string[] = []
  const noOp: string[] = []
  for (const p of paths) {
    if (isNoOpMove(p, target)) noOp.push(p)
    else toMove.push(p)
  }
  return { toMove, noOp }
}

/**
 * 按页大小切出 [offset, limit] 序列，用于全选时的批量加载。
 * 例：total=750, pageSize=300 → [{0,300},{300,300},{600,150}]。
 */
export function pageBatches(total: number, pageSize: number): { offset: number; limit: number }[] {
  const out: { offset: number; limit: number }[] = []
  for (let offset = 0; offset < total; offset += pageSize) {
    out.push({ offset, limit: Math.min(pageSize, total - offset) })
  }
  return out
}

/**
 * 线性外推剩余时间的毫秒数：已用时间按完成量摊平，推算剩余量所需时间。
 * done<=0 或已完成时返回 0（调用方显示为「计算中」/「即将完成」）。
 */
export function estimateEtaMs(elapsedMs: number, done: number, total: number): number {
  if (done <= 0 || total <= done || elapsedMs <= 0) return 0
  return Math.round((elapsedMs / done) * (total - done))
}

// === 本轮需求/缺陷修复用纯函数 ===

/**
 * 面包屑分隔符：crumbs 首项是根 '/'（本身就带斜杠），其后第一段不应再加 '/'
 * （否则渲染成 '//未整理'）。从第 2 段（i>=2）起才需要分隔符。
 */
export function crumbSeparatorAt(i: number): boolean {
  return i >= 2
}

/**
 * 三图轨道每一格要加载的图片尺寸层级（数值即 ?size= 参数；0 表示原图）。
 * - prev/next：只需 320 打底 + 1024 覆盖，绝不加载原图（几 MB 太重，且是闪现帮凶）。
 * - current video：只有 1024 预览。
 * - current image/cr2：默认 320+1024；当舞台短边 > 1024（预览不够清晰）或已放大(scale>1)才追加原图。
 * stageMin = min(stageW, stageH)，按 Q11=a 用短边判定。
 */
export type SlideRole = 'current' | 'prev' | 'next'
export function slideSourceTiers(role: SlideRole, mediaType: string, stageMin: number, scale: number): number[] {
  if (role !== 'current') return [320, 1024]
  if (mediaType === 'video') return [1024]
  return (stageMin > 1024 || scale > 1) ? [320, 1024, 0] : [320, 1024]
}

export type OriginalBarState = 'hidden' | 'zoom' | 'loading' | 'derived'

export function derivedFormat(path: string): string {
  const i = path.lastIndexOf('.')
  return i >= 0 ? path.slice(i + 1).toUpperCase() : ''
}

function isDerivedFormat(path: string): boolean {
  const format = derivedFormat(path)
  return format === 'HEIC' || format === 'HEIF' || format === 'CR2'
}

/**
 * 查看器置顶横条状态：
 * - 未加载原图档：提示可放大查看原图（所有图片格式通用）。
 * - 原图档加载中：显示加载提示。
 * - 原图档已加载：JPG/PNG 等显示的是原始文件，隐藏横条；
 *   HEIC/HEIF/CR2 显示的是派生 JPEG，提示格式原因。
 */
export function originalBarState(opts: {
  path: string
  mediaType: string
  isCurrent: boolean
  editing: boolean
  tier0Loaded: boolean
  tier0Loading: boolean
}): OriginalBarState {
  if (!opts.isCurrent || opts.editing || opts.mediaType === 'video') return 'hidden'
  if (opts.tier0Loading) return 'loading'
  if (opts.tier0Loaded) return isDerivedFormat(opts.path) ? 'derived' : 'hidden'
  return 'zoom'
}

export function originalBarText(state: OriginalBarState, path: string): string {
  switch (state) {
    case 'zoom': return '放大查看原图'
    case 'loading': return '正在加载原图…'
    case 'derived': return `由于格式(${derivedFormat(path)})原因无法直接加载原图`
    default: return ''
  }
}

/** 播放器页码：显示总数 total，而非已加载数。 */
export function formatPageLabel(index: number, total: number): string {
  return `${index + 1}/${total}`
}

/**
 * 是否触发预加载下一页：距已加载末尾不足 2 张（idx >= loaded-2）、仍有更多、且空闲。
 */
export function shouldPrefetchMore(idx: number, loaded: number, total: number, loading: boolean): boolean {
  return !loading && loaded < total && idx >= loaded - 2
}

/** 秒级时间戳 → 本地 'YYYY-MM-DD HH:mm'；非正数/非法值返回占位符 '—'。 */
export function formatLocalTime(unixSec: number): string {
  if (!unixSec || unixSec <= 0) return '—'
  const d = new Date(unixSec * 1000)
  if (Number.isNaN(d.getTime())) return '—'
  const p = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}`
}

export interface DetailField { label: string; value: string }

/**
 * 详情页分组：文件属性（路径/类型/尺寸/大小/拍摄时间/修改时间）+ EXIF 属性（全部键值）。
 * sha256 不展示（过长且用户无感）。
 */
export function detailSections(detail: any): { file: DetailField[]; exif: DetailField[] } {
  if (!detail) return { file: [], exif: [] }
  const mt: Record<string, string> = { image: '图片', video: '视频', cr2: 'RAW (CR2)' }
  const file: DetailField[] = [
    { label: '路径', value: detail.path ?? '' },
    { label: '类型', value: mt[detail.media_type] ?? detail.media_type ?? '—' },
    { label: '尺寸', value: detail.width && detail.height ? `${detail.width}×${detail.height}` : '—' },
    { label: '大小', value: detail.size ? `${(detail.size / 1024 / 1024).toFixed(2)} MB` : '—' },
    { label: '拍摄时间', value: formatLocalTime(detail.taken_at) },
    { label: '修改时间', value: formatLocalTime(detail.mtime) },
  ]
  const exif: DetailField[] = detail.exif
    ? Object.entries(detail.exif).map(([k, v]) => ({ label: k, value: String(v) }))
    : []
  return { file, exif }
}

/**
 * 目录导航后的滚动位置决策（Q4=b / Q8）。
 * - 下钻（to 是 from 的子孙）：记录离开前 scrollTop 到 memo[from]，返回 top=0。
 * - 上溯（from 是 to 的子孙 / 跨级）：恢复到 memo[to]（没记录过则 0），memo 不变。
 * - 无关目录（兄弟）：归零，memo 不变。
 * 路径统一去掉首尾 '/' 后比较，memo 的键沿用传入的原始字符串。
 */
export function scrollTopForNavigate(
  from: string, to: string, memo: Record<string, number>, currentTop: number
): { top: number; memo: Record<string, number> } {
  const norm = (p: string) => p.replace(/^\/+|\/+$/g, '')
  const f = norm(from)
  const t = norm(to)
  // 下钻：to 以 from 为前缀（且更长）
  if (f !== t && t.startsWith(f + '/')) {
    return { top: 0, memo: { ...memo, [from]: currentTop } }
  }
  // 上溯：from 以 to 为前缀（含跨级），或回到根（to=''）
  if (f !== t && (f.startsWith(t + '/') || t === '')) {
    return { top: memo[to] ?? 0, memo }
  }
  // 无关 / 同目录
  return { top: 0, memo }
}

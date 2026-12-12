// 选择模式公共逻辑：文件视图 / 照片视图共用。
// 只管「选择态 + 选中集 + 长按手势」，数据来源与全选策略由视图注入。
import { ref, computed } from 'vue'
import { toggleAllSelected } from '../logic'

export interface SelectionChange {
  selectMode: boolean
  count: number
  total: number
}

export interface UseSelectionOptions {
  getAllPaths: () => string[]
  getTotal: () => number
  onChange: (s: SelectionChange) => void
  longPressMs?: number
}

export function useSelection(opts: UseSelectionOptions) {
  const selectMode = ref(false)
  const selected = ref<Set<string>>(new Set())
  let pressTimer: number | null = null
  let pressFired = false

  function emitSel() {
    opts.onChange({
      selectMode: selectMode.value,
      count: selected.value.size,
      total: opts.getTotal(),
    })
  }

  function toggle(p: string) {
    const s = new Set(selected.value)
    if (s.has(p)) s.delete(p)
    else s.add(p)
    selected.value = s
    emitSel()
  }

  /** 整批设置选中集（文件视图全选用）。 */
  function setSelection(paths: string[]) {
    selected.value = new Set(paths)
    emitSel()
  }

  /** 追加一批 path（全选中断后保留已选 / 续传累积）。 */
  function addPaths(paths: string[]) {
    const s = new Set(selected.value)
    for (const p of paths) s.add(p)
    selected.value = s
    emitSel()
  }

  /** 就地移除：从 items 里搬走后，同步剔除选中集与计数。 */
  function removePaths(paths: string[]) {
    const gone = new Set(paths)
    const s = new Set(selected.value)
    for (const p of gone) s.delete(p)
    selected.value = s
    emitSel()
  }

  function toggleAll() {
    selected.value = new Set(toggleAllSelected(opts.getAllPaths(), selected.value.size))
    emitSel()
  }

  function enterSelectMode(p?: string) {
    selectMode.value = true
    if (p) toggle(p)
    emitSel()
  }

  function exitSelectMode() {
    selectMode.value = false
    selected.value = new Set()
    emitSel()
  }

  /** 刷新/重载后只清选择集，不退出选择模式。 */
  function clearSelection() {
    selected.value = new Set()
    emitSel()
  }

  function clearPress() {
    if (pressTimer !== null) {
      clearTimeout(pressTimer)
      pressTimer = null
    }
  }

  /** 行长按：到时进入选择模式并勾选该项。onTouchMove/End 取消。 */
  function onTouchStart(path: string) {
    pressFired = false
    clearPress()
    pressTimer = window.setTimeout(() => {
      pressFired = true
      enterSelectMode(path)
    }, opts.longPressMs ?? 500)
  }
  function onTouchEnd() { clearPress() }
  function onTouchMove() { clearPress() }

  /**
   * 触屏设备（主指针为粗指针）屏蔽浏览器原生长按菜单（Android contextmenu / iOS 由 CSS 兜底）。
   * PC 保留右键存图：右键不触发 click/touchstart，不干扰勾选。
   * 每次事件动态读 matchMedia，DevTools 切设备模拟即时生效。
   */
  function onContextMenu(e: MouseEvent) {
    if (window.matchMedia('(pointer: coarse)').matches) e.preventDefault()
  }

  /** 长按补发的 click 需吞掉：返回 true 表示本次 click 应忽略。 */
  function consumePress(): boolean {
    if (pressFired) { pressFired = false; return true }
    return false
  }

  const total = computed(() => opts.getTotal())
  const allSelected = computed(() => total.value > 0 && selected.value.size === total.value)

  return {
    selectMode, selected, total, allSelected,
    toggle, setSelection, addPaths, removePaths, toggleAll,
    enterSelectMode, exitSelectMode, clearSelection, emitSel,
    onTouchStart, onTouchEnd, onTouchMove, consumePress, onContextMenu,
  }
}

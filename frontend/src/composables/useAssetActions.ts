// 移动/删除公共动作：两个视图共用。
// 移动对话框 UI 在 MoveDialog.vue；这里封装删除（预扫 + 二次确认 + 回收站）与移动目标准备。
import { ref } from 'vue'
import { api } from '../api'
import { toast } from '../toast'

/** 会话级记忆：上次成功移动的目标目录（Q3/Q5）。模块级 ref，刷新即失效，两视图共享。仅移动成功后写。 */
const lastMoveTarget = ref<string>('')
export function getLastMoveTarget() { return lastMoveTarget.value }
export function setLastMoveTarget(p: string) { lastMoveTarget.value = p }

/** 删除选中的 paths 到回收站。返回是否真的执行了（用户确认且非空）。 */
export async function deleteSelected(paths: string[]): Promise<boolean> {
  if (!paths.length) return false
  let confirmMsg = `删除选中的 ${paths.length} 项到回收站？`
  try {
    const info = await api.affectCount(paths)
    if (info.dirs > 0) {
      const names = info.dir_names.slice(0, 5).join('、')
      confirmMsg = `选中的 ${paths.length} 项含 ${info.dirs} 个文件夹：${names}${info.dir_names.length > 5 ? '…' : ''}\n` +
        `将递归移入回收站 ${info.count} 个文件（其中媒体 ${info.media} 个）。确认删除？`
    }
  } catch { /* 预扫失败仍允许基于路径数量的确认 */ }
  if (!confirm(confirmMsg)) return false
  const r = await api.deleteAssets(paths)
  toast(`已移入回收站 ${r.moved_to_trash} 项`)
  return true
}

/**
 * 构造移动对话框的导航上下文（Q6/Q8/Q9）。
 * - blocked：被移动项自身及其后代目录不可选为目标（按钮禁用但仍显示，Q10）。
 *   文件路径不会等于任何目录目标，故无需 isDir 回调、一视同仁即可。
 * - initial 优先级：上次成功目标 > 当前目录 > 根；若被 blocked 则降级。
 * - fallbacks：initial 目录失效（后端 404）时 DirBrowser 依次降级的候选。
 */
export function prepareMoveContext(selectedPaths: string[], currentDir: string) {
  const blocked = (p: string) => selectedPaths.some(b => p === b || p.startsWith(b + '/'))
  let initial = getLastMoveTarget() || currentDir || ''
  if (blocked(initial)) initial = currentDir && !blocked(currentDir) ? currentDir : ''
  const fallbacks: string[] = []
  for (const c of [currentDir, '']) {
    if (c !== initial && !fallbacks.includes(c) && !blocked(c)) fallbacks.push(c)
  }
  return { initial, fallbacks, blocked }
}

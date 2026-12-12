// 移动/删除公共动作：两个视图共用。
// 移动对话框 UI 在 MoveDialog.vue；这里封装删除（预扫 + 二次确认 + 回收站）与移动目标准备。
import { api } from '../api'
import { toast } from '../toast'
import { filterMoveTargets } from '../logic'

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

/** 文件视图：按选中目录算出移动目标（剔除自身及后代），并取默认上级目录。 */
export function fileMoveTargets(
  selectedPaths: string[], dirs: string[], currentDir: string,
  isDir: (p: string) => boolean,
) {
  const selectedDirs = selectedPaths.filter(isDir)
  const targets = filterMoveTargets(dirs, selectedDirs)
  const parts = currentDir.split('/').filter(Boolean)
  parts.pop()
  return { targets, defaultTarget: parts.join('/') }
}

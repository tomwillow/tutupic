// 移动/删除公共动作：两个视图与重复文件清理共用。
// 移动对话框 UI 在 MoveDialog.vue；这里封装删除（预扫 + 二次确认 + 分批入回收站 + 进度）与移动目标准备。
import { ref } from 'vue'
import { api } from '../api'
import { toast } from '../toast'
import { cleanSummary, type DeleteOutcome } from '../duplicate'
export type { DeleteOutcome }

/** 会话级记忆：上次成功移动的目标目录（Q3/Q5）。模块级 ref，刷新即失效，两视图共享。仅移动成功后写。 */
const lastMoveTarget = ref<string>('')
export function getLastMoveTarget() { return lastMoveTarget.value }
export function setLastMoveTarget(p: string) { lastMoveTarget.value = p }

/** 每批调用 /api/delete 的路径数：响应快、进度实时，且完全复用同一后端删除函数。 */
export const DELETE_BATCH_SIZE = 20
/** 进度刷新间隔：批次可能耗时数十秒，逝去时间不能等批次返回才更新。 */
export const DELETE_PROGRESS_TICK_MS = 250

/** 全局删除进度状态：所有删除入口共用 App.vue 中的一个进度对话框。 */
export const deleteProgress = ref<DeleteProgress | null>(null)
export const stopDeleteProgress = ref(false)

export interface DeleteProgress {
  processed: number
  total: number
  percent: number
  speed: number // 项/秒
  elapsed: number // 秒
  eta: number // 秒（剩余预估）
}

export interface DeleteRunResult {
  outcome: DeleteOutcome
  stopped: boolean // 用户主动停止后续批次
  error: string | null // 某批请求异常
  remaining: number // 未处理的路径数
  remaining_paths: string[] // 未发出的路径，供调用方保留
}

export interface DeleteOptions {
  confirmMessage?: string // 提供时跳过 affectCount 预扫（重复清理页带可释放空间）
  onProgress?: (p: DeleteProgress) => void
  shouldStop?: () => boolean
}

/** 分批调用统一 /api/delete；每批返回即更新进度，单批异常即停，已成功项不回滚。 */
export async function deleteWithProgress(
  paths: string[],
  opts: Pick<DeleteOptions, 'onProgress' | 'shouldStop'> = {},
): Promise<DeleteRunResult> {
  const outcome: DeleteOutcome = { moved_to_trash: 0, succeeded: 0, failed: 0, failed_paths: [] }
  const total = paths.length
  const started = Date.now()
  let processed = 0
  let stopped = false
  let error: string | null = null

  const emit = () => {
    if (!opts.onProgress) return
    const elapsed = Math.max(0.001, (Date.now() - started) / 1000)
    const speed = processed / elapsed
    opts.onProgress({
      processed, total,
      percent: total ? Math.round(processed / total * 100) : 100,
      speed, elapsed,
      eta: !stopped && !error && speed > 0 && total > processed ? (total - processed) / speed : 0,
    })
  }
  emit()

  const timer = opts.onProgress ? setInterval(emit, DELETE_PROGRESS_TICK_MS) : null
  try {
    for (let i = 0; i < total; i += DELETE_BATCH_SIZE) {
      if (opts.shouldStop?.()) {
        stopped = true
        break
      }
      const batch = paths.slice(i, i + DELETE_BATCH_SIZE)
      try {
        const r = await api.deleteAssets(batch)
        outcome.moved_to_trash += r.moved_to_trash || 0
        outcome.succeeded += r.succeeded || 0
        outcome.failed += r.failed || 0
        outcome.failed_paths.push(...(r.failed_paths || []))
      } catch (e) {
        error = e instanceof Error ? e.message : String(e)
        break
      }
      processed += batch.length
      emit()
    }
  } finally {
    if (timer !== null) clearInterval(timer)
  }
  return { outcome, stopped, error, remaining: total - processed, remaining_paths: paths.slice(processed) }
}

/** 删除选中的 paths 到回收站：统一确认 + 分批进度。返回 null 表示用户取消确认。 */
export async function deleteSelected(
  paths: string[],
  opts: DeleteOptions = {},
): Promise<DeleteRunResult | null> {
  if (!paths.length) return null
  let confirmMsg = opts.confirmMessage
  if (!confirmMsg) {
    confirmMsg = `删除选中的 ${paths.length} 项到回收站？`
    try {
      const info = await api.affectCount(paths)
      if (info.dirs > 0) {
        const names = info.dir_names.slice(0, 5).join('、')
        confirmMsg = `选中的 ${paths.length} 项含 ${info.dirs} 个文件夹：${names}${info.dir_names.length > 5 ? '…' : ''}\n` +
          `将递归移入回收站 ${info.count} 个文件（其中媒体 ${info.media} 个）。确认删除？`
      }
    } catch { /* 预扫失败仍允许基于路径数量的确认 */ }
  }
  if (!confirm(confirmMsg)) return null

  stopDeleteProgress.value = false
  deleteProgress.value = null
  let result: DeleteRunResult
  try {
    result = await deleteWithProgress(paths, {
      ...opts,
      onProgress: p => {
        deleteProgress.value = p
        opts.onProgress?.(p)
      },
      shouldStop: () => stopDeleteProgress.value || (opts.shouldStop?.() ?? false),
    })
  } finally {
    deleteProgress.value = null
    stopDeleteProgress.value = false
  }
  if (result.stopped) {
    toast(`已停止删除：已移入回收站 ${result.outcome.moved_to_trash} 项，剩余 ${result.remaining} 项未处理`)
  } else if (result.error) {
    toast(`删除中断：已移入回收站 ${result.outcome.moved_to_trash} 项，${result.error}`)
  } else {
    toast(cleanSummary(result.outcome))
  }
  return result
}

/**
 * 构造移动对话框的导航上下文。
 * - initial 优先级：上次成功目标 > 当前目录 > 根。
 * - fallbacks：initial 目录失效（后端 404）时依次降级的候选。
 * 不再做 blocked 判定：任何目录都可设为目标，把目录移进自身/后代由后端校验并报错（Q1=C）。
 */
export function prepareMoveContext(currentDir: string) {
  const initial = getLastMoveTarget() || currentDir || ''
  const fallbacks: string[] = []
  for (const c of [currentDir, '']) {
    if (c !== initial && !fallbacks.includes(c)) fallbacks.push(c)
  }
  return { initial, fallbacks }
}

// 重复文件扫描任务控制器：前台/后台执行、任务列表轮询、完成处理移除。
import { ref, computed } from 'vue'
import { api } from '../api'
import { toast } from '../toast'
import type { DuplicateGroup, DuplicateKeepPolicy, DuplicateTaskSummary } from '../duplicate'

export interface DuplicateReviewState {
  scanId: string
  groups: DuplicateGroup[]
  cancelled: boolean
}

export function useDuplicateTasks(deps: {
  getSelectedPaths: () => string[]
  defaultPolicy: () => DuplicateKeepPolicy
  onCleaned: (deletedPaths: string[]) => void
}) {
  const tasks = ref<DuplicateTaskSummary[]>([])
  const showScanOption = ref(false)
  const activeScanId = ref<string | null>(null)
  const review = ref<DuplicateReviewState | null>(null)
  const notified = new Set<string>()
  let seeded = false
  let pollTimer: number | null = null

  const activeProgress = computed(() =>
    tasks.value.find(t => t.scan_id === activeScanId.value) ?? null,
  )

  function stopPolling() {
    if (pollTimer !== null) {
      window.clearInterval(pollTimer)
      pollTimer = null
    }
  }
  function startPolling() {
    if (pollTimer === null) {
      pollTimer = window.setInterval(() => { void loadTasks() }, 600)
    }
  }

  async function openReview(scanId: string) {
    try {
      const p = await api.duplicateProgress(scanId)
      review.value = { scanId, groups: p.groups, cancelled: p.status === 'cancelled' }
    } catch (e) {
      toast('获取扫描结果失败：' + (e instanceof Error ? e.message : String(e)))
    }
  }

  async function loadTasks() {
    let next: DuplicateTaskSummary[]
    try {
      next = (await api.duplicateTasks()).tasks
    } catch {
      return
    }
    // 首屏已有任务视为历史记录：不弹处理页、不弹完成提示
    if (!seeded) {
      seeded = true
      for (const t of next) {
        if (t.status === 'done' || t.status === 'cancelled') notified.add(t.scan_id)
      }
      tasks.value = next
      if (next.some(t => t.status === 'queued' || t.status === 'running')) startPolling()
      else stopPolling()
      return
    }
    tasks.value = next
    for (const t of next) {
      if (t.status !== 'done' && t.status !== 'cancelled') continue
      if (notified.has(t.scan_id)) continue
      notified.add(t.scan_id)
      if (activeScanId.value === t.scan_id) {
        activeScanId.value = null
        void openReview(t.scan_id)
      } else {
        toast(`重复文件扫描完成，发现 ${t.group_count} 组重复（可在任务列表查看）`)
      }
    }
    if (next.some(t => t.status === 'queued' || t.status === 'running')) startPolling()
    else stopPolling()
  }

  async function startScan(background: boolean) {
    showScanOption.value = false
    const paths = deps.getSelectedPaths()
    try {
      const started = await api.duplicateScan(paths)
      if (!background) activeScanId.value = started.scan_id
    } catch (e) {
      toast('启动扫描失败：' + (e instanceof Error ? e.message : String(e)))
      return
    }
    startPolling()
    await loadTasks()
  }

  function sendToBackground() {
    activeScanId.value = null
  }

  async function abortActive() {
    if (!activeScanId.value) return
    try {
      await api.duplicateCancel(activeScanId.value)
      await loadTasks()
    } catch (e) {
      toast('中止扫描失败：' + (e instanceof Error ? e.message : String(e)))
    }
  }

  async function openTask(task: DuplicateTaskSummary) {
    if (task.status === 'queued' || task.status === 'running') {
      activeScanId.value = task.scan_id
      startPolling()
      return
    }
    if (task.status === 'done' || task.status === 'cancelled') {
      await openReview(task.scan_id)
    }
  }

  async function finishTask(scanId: string, deletedPaths: string[] = []) {
    try {
      await api.duplicateFinish(scanId)
    } catch (e) {
      toast('结束任务失败：' + (e instanceof Error ? e.message : String(e)))
      return
    }
    notified.add(scanId)
    review.value = null
    if (activeScanId.value === scanId) activeScanId.value = null
    if (deletedPaths.length) deps.onCleaned(deletedPaths)
    await loadTasks()
  }

  return {
    tasks, showScanOption, activeProgress, review,
    loadTasks, startPolling, stopPolling, startScan, sendToBackground,
    abortActive, openTask, finishTask, dispose: stopPolling,
  }
}

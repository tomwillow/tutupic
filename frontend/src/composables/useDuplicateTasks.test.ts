// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { toasts } from '../toast'
import type { DuplicateTaskSummary } from '../duplicate'

const mocks = vi.hoisted(() => ({
  scan: vi.fn(),
  tasks: vi.fn(),
  progress: vi.fn(),
  cancel: vi.fn(),
  finish: vi.fn(),
}))

vi.mock('../api', () => ({
  api: {
    duplicateScan: mocks.scan,
    duplicateTasks: mocks.tasks,
    duplicateProgress: mocks.progress,
    duplicateCancel: mocks.cancel,
    duplicateFinish: mocks.finish,
  },
}))

import { useDuplicateTasks } from './useDuplicateTasks'

function t(over: Partial<DuplicateTaskSummary> = {}): DuplicateTaskSummary {
  return {
    scan_id: 's1', status: 'running', total: 10, processed: 0, percent: 0,
    speed: 0, elapsed: 0, eta: 0, skipped: 0, group_count: 0,
    sources: ['sel'], created_at: 1, finished_at: 0, error: '',
    ...over,
  }
}

describe('useDuplicateTasks', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    toasts.value.splice(0, toasts.value.length)
    mocks.scan.mockResolvedValue({ scan_id: 's1', total: 10, status: 'queued' })
    mocks.tasks.mockResolvedValue({ tasks: [] })
    mocks.progress.mockResolvedValue({
      scan_id: 's1', status: 'done', total: 10, processed: 10, percent: 100,
      speed: 5, elapsed: 2, eta: 0, skipped: 0,
      groups: [{ hash: 'h', has_other: true, items: [] }],
    })
    mocks.cancel.mockResolvedValue({ ok: true })
    mocks.finish.mockResolvedValue({ ok: true })
  })

  function make() {
    return useDuplicateTasks({
      getSelectedPaths: () => ['sel'],
      defaultPolicy: () => 'original',
      onCleaned: vi.fn(),
    })
  }

  it('前台任务结束自动弹处理页，后台任务只提示', async () => {
    mocks.tasks.mockResolvedValueOnce({ tasks: [] }) // 首屏 seed
    mocks.tasks.mockResolvedValueOnce({ tasks: [t({ status: 'queued' })] }) // 扫描入队
    const c = make()
    await c.loadTasks()
    await c.startScan(false)
    expect(c.activeProgress.value?.scan_id).toBe('s1')

    mocks.tasks.mockResolvedValue({ tasks: [t({ status: 'done', group_count: 1 })] })
    await c.loadTasks()
    expect(c.review.value?.scanId).toBe('s1')
    expect(toasts.value.length).toBe(0)
    expect(c.activeProgress.value).toBeNull()
    c.dispose()
  })

  it('后台任务完成不弹处理页，提示到任务列表；点击任务后弹处理页', async () => {
    mocks.tasks.mockResolvedValueOnce({ tasks: [] })
    const c = make()
    await c.loadTasks()
    await c.startScan(true)
    expect(c.activeProgress.value).toBeNull()

    mocks.tasks.mockResolvedValue({ tasks: [t({ status: 'done', group_count: 2 })] })
    await c.loadTasks()
    expect(c.review.value).toBeNull()
    expect(toasts.value.some(x => x.text.includes('任务列表'))).toBe(true)

    await c.openTask(t({ status: 'done', group_count: 2 }))
    expect(c.review.value?.scanId).toBe('s1')
    c.dispose()
  })

  it('运行中任务点击只弹进度；后台执行关闭进度弹窗但任务仍在列表', async () => {
    mocks.tasks.mockResolvedValue({ tasks: [t()] })
    const c = make()
    await c.loadTasks()
    await c.openTask(t())
    expect(c.activeProgress.value?.scan_id).toBe('s1')
    c.sendToBackground()
    expect(c.activeProgress.value).toBeNull()
    expect(c.tasks.value).toHaveLength(1)
    c.dispose()
  })

  it('完成处理调用 finish 接口、刷新列表并同步删除路径', async () => {
    mocks.tasks.mockResolvedValue({ tasks: [t({ status: 'done' })] })
    const onCleaned = vi.fn()
    const c = useDuplicateTasks({ getSelectedPaths: () => ['sel'], defaultPolicy: () => 'original', onCleaned })
    await c.loadTasks()
    await c.finishTask('s1', ['b.jpg'])
    expect(mocks.finish).toHaveBeenCalledWith('s1')
    expect(onCleaned).toHaveBeenCalledWith(['b.jpg'])
    expect(c.review.value).toBeNull()
    c.dispose()
  })

  it('首屏已有的已完成任务不弹窗也不提示', async () => {
    mocks.tasks.mockResolvedValue({ tasks: [t({ status: 'done', group_count: 1 })] })
    const c = make()
    await c.loadTasks()
    expect(c.review.value).toBeNull()
    expect(toasts.value.length).toBe(0)
    c.dispose()
  })
})

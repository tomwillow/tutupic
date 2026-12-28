// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { api } from '../api'
import { toasts } from '../toast'
import { DELETE_BATCH_SIZE, deleteProgress, stopDeleteProgress, deleteSelected, deleteWithProgress, type DeleteProgress } from './useAssetActions'

const okResult = (n: number) => ({
  moved_to_trash: n, succeeded: n, failed: 0, failed_paths: [] as string[],
})

beforeEach(() => {
  toasts.value = []
  deleteProgress.value = null
  stopDeleteProgress.value = false
  vi.restoreAllMocks()
})

describe('deleteWithProgress 分批删除', () => {
  it('按每批 20 条调用同一 /api/delete，并逐批上报进度', async () => {
    const paths = Array.from({ length: 45 }, (_, i) => `p${i}.jpg`)
    const del = vi.spyOn(api, 'deleteAssets').mockImplementation(async ps => okResult(ps.length))
    const updates: DeleteProgress[] = []
    const r = await deleteWithProgress(paths, { onProgress: p => updates.push({ ...p }) })

    expect(DELETE_BATCH_SIZE).toBe(20)
    expect(del).toHaveBeenCalledTimes(3)
    expect(del.mock.calls.map(c => c[0].length)).toEqual([20, 20, 5])
    expect(r.outcome).toEqual({ moved_to_trash: 45, succeeded: 45, failed: 0, failed_paths: [] })
    expect(r.stopped).toBe(false)
    expect(r.error).toBeNull()
    expect(r.remaining).toBe(0)
    expect(r.remaining_paths).toEqual([])
    expect(updates.length).toBeGreaterThanOrEqual(4) // 初始 + 3 批（定时器可能额外刷新）
    expect(updates[0].processed).toBe(0)
    expect(updates[2].processed).toBe(40)
    const last = updates[updates.length - 1]
    expect(last.processed).toBe(45)
    expect(last.total).toBe(45)
    expect(last.percent).toBe(100)
    expect(last.eta).toBe(0)
    expect(last.speed).toBeGreaterThan(0)
  })

  it('shouldStop 为 true 时停止后续批次，已成功项不回滚', async () => {
    const paths = Array.from({ length: 45 }, (_, i) => `p${i}.jpg`)
    const del = vi.spyOn(api, 'deleteAssets').mockImplementation(async ps => okResult(ps.length))
    let calls = 0
    const r = await deleteWithProgress(paths, {
      shouldStop: () => ++calls > 1,
    })
    expect(del).toHaveBeenCalledTimes(1)
    expect(r.stopped).toBe(true)
    expect(r.outcome.moved_to_trash).toBe(20)
    expect(r.remaining).toBe(25)
  })

  it('单批异常即停，返回已成功汇总与错误原因', async () => {
    const paths = Array.from({ length: 45 }, (_, i) => `p${i}.jpg`)
    const del = vi.spyOn(api, 'deleteAssets')
      .mockResolvedValueOnce(okResult(20))
      .mockRejectedValueOnce(new Error('500 服务异常'))
    const r = await deleteWithProgress(paths)
    expect(del).toHaveBeenCalledTimes(2)
    expect(r.error).toContain('500 服务异常')
    expect(r.outcome.moved_to_trash).toBe(20)
    expect(r.remaining).toBe(25)
    expect(r.remaining_paths).toEqual(paths.slice(20)) // 失败批次也未完成，需保留
  })

  it('批次等待期间实时刷新逝去时间，结束后清理定时器', async () => {
    vi.useFakeTimers()
    try {
      const paths = Array.from({ length: 40 }, (_, i) => `p${i}.jpg`)
      let resolveFirst!: (v: ReturnType<typeof okResult>) => void
      vi.spyOn(api, 'deleteAssets')
        .mockImplementationOnce(ps => new Promise(res => { resolveFirst = () => res(okResult(ps.length)) }))
        .mockResolvedValueOnce(okResult(20))
      const updates: DeleteProgress[] = []
      const run = deleteWithProgress(paths, { onProgress: p => updates.push({ ...p }) })

      await vi.advanceTimersByTimeAsync(0)
      vi.advanceTimersByTime(1000)
      expect(updates.length).toBeGreaterThanOrEqual(4)
      expect(updates[updates.length - 1].processed).toBe(0)
      expect(updates[updates.length - 1].elapsed).toBeGreaterThanOrEqual(0.99)

      resolveFirst(okResult(20))
      await vi.advanceTimersByTimeAsync(1)
      expect(updates.some(u => u.processed === 20)).toBe(true)
      await run

      const count = updates.length
      vi.advanceTimersByTime(2000)
      expect(updates.length).toBe(count) // 定时器已清理
    } finally {
      vi.useRealTimers()
    }
  })

  it('汇总后端单条失败路径', async () => {
    vi.spyOn(api, 'deleteAssets').mockResolvedValue({
      moved_to_trash: 1, succeeded: 1, failed: 1, failed_paths: ['ghost.jpg'],
    })
    const r = await deleteWithProgress(['a.jpg', 'ghost.jpg'])
    expect(r.outcome.failed).toBe(1)
    expect(r.outcome.failed_paths).toEqual(['ghost.jpg'])
  })
})

describe('deleteSelected 统一删除入口', () => {
  it('取消确认时返回 null，不调用删除接口', async () => {
    vi.spyOn(api, 'affectCount').mockResolvedValue({ count: 1, media: 1, dirs: 0, dir_names: [] })
    const del = vi.spyOn(api, 'deleteAssets')
    vi.spyOn(window, 'confirm').mockReturnValue(false)
    expect(await deleteSelected(['a.jpg'])).toBeNull()
    expect(del).not.toHaveBeenCalled()
  })

  it('默认确认文案基于 affectCount，确认后分批删除并 toast', async () => {
    vi.spyOn(api, 'affectCount').mockResolvedValue({ count: 2, media: 2, dirs: 0, dir_names: [] })
    const del = vi.spyOn(api, 'deleteAssets').mockResolvedValue(okResult(2))
    const confirm = vi.spyOn(window, 'confirm').mockReturnValue(true)
    const r = await deleteSelected(['a.jpg', 'b.jpg'])
    expect(confirm.mock.calls[0][0]).toContain('删除选中的 2 项到回收站？')
    expect(del).toHaveBeenCalledTimes(1)
    expect(r?.outcome.moved_to_trash).toBe(2)
    expect(toasts.value[0].text).toBe('已移入回收站 2 项')
  })

  it('自定义确认文案时跳过 affectCount（重复清理页带可释放空间）', async () => {
    const count = vi.spyOn(api, 'affectCount')
    vi.spyOn(api, 'deleteAssets').mockResolvedValue(okResult(2))
    const confirm = vi.spyOn(window, 'confirm').mockReturnValue(true)
    const r = await deleteSelected(['a.jpg', 'b.jpg'], {
      confirmMessage: '将把 2 个重复文件移入回收站（可释放约 1.0 MB）。确认清理？',
    })
    expect(count).not.toHaveBeenCalled()
    expect(confirm.mock.calls[0][0]).toContain('可释放约 1.0 MB')
    expect(r?.outcome.succeeded).toBe(2)
  })

  it('停止后明确提示剩余未处理项', async () => {
    vi.spyOn(window, 'confirm').mockReturnValue(true)
    const del = vi.spyOn(api, 'deleteAssets').mockImplementation(async ps => okResult(ps.length))
    const paths = Array.from({ length: 25 }, (_, i) => `p${i}.jpg`)
    let calls = 0
    const r = await deleteSelected(paths, {
      confirmMessage: '确认',
      shouldStop: () => ++calls > 1,
    })
    expect(del).toHaveBeenCalledTimes(1)
    expect(r?.stopped).toBe(true)
    expect(toasts.value[0].text).toContain('剩余 5 项未处理')
  })
})

import { describe, it, expect } from 'vitest'
import {
  type DuplicateGroup,
  type DuplicateProgress,
  type DuplicateCleanResult,
  defaultKeepPath,
  applyPolicyToGroups,
  keepPathsFromSelection,
  isSingleSideGroup,
  formatDuration,
  formatSpeed,
  progressDisplay,
  cleanSummary,
} from './duplicate'

function group(paths: string[], selectedFlags: boolean[], hash = 'h'): DuplicateGroup {
  return {
    hash,
    has_other: selectedFlags.includes(false),
    items: paths.map((path, i) => ({
      path, size: 10, thumb_url: `/api/thumb?path=${path}&size=320`,
      selected: selectedFlags[i], mtime: 0,
    })),
  }
}

describe('重复文件清理纯逻辑', () => {
  it('默认策略取自然顺序第一个符合条件的文件', () => {
    const g = group(['sel/a.jpg', 'sel/b.jpg', 'other/c.jpg'], [true, true, false])
    expect(defaultKeepPath(g, 'original')).toBe('sel/a.jpg')
    expect(defaultKeepPath(g, 'other')).toBe('other/c.jpg')
  })

  it('多组同条件各自取第 1 个', () => {
    const groups = [
      group(['sel/a.jpg', 'other/c.jpg'], [true, false], 'h1'),
      group(['sel/b.jpg', 'other/d.jpg', 'other/e.jpg'], [true, false, false], 'h2'),
    ]
    expect(applyPolicyToGroups(groups, 'original')).toEqual({ h1: 'sel/a.jpg', h2: 'sel/b.jpg' })
    expect(applyPolicyToGroups(groups, 'other')).toEqual({ h1: 'other/c.jpg', h2: 'other/d.jpg' })
  })

  it('单边组（全是原选中）在「保留其他位置」策略下保持第一个原选中', () => {
    const g = group(['sel/a.jpg', 'sel/b.jpg'], [true, true], 'h1')
    expect(isSingleSideGroup(g)).toBe(true)
    expect(defaultKeepPath(g, 'other')).toBe('sel/a.jpg')
    expect(applyPolicyToGroups([g], 'other')).toEqual({ h1: 'sel/a.jpg' })
  })

  it('keepPathsFromSelection 按组顺序输出保留路径', () => {
    const groups = [
      group(['sel/a.jpg', 'other/c.jpg'], [true, false], 'h1'),
      group(['sel/b.jpg', 'other/d.jpg'], [true, false], 'h2'),
    ]
    expect(keepPathsFromSelection(groups, { h2: 'other/d.jpg', h1: 'sel/a.jpg' }))
      .toEqual(['sel/a.jpg', 'other/d.jpg'])
  })

  it('时长与速度格式化', () => {
    expect(formatDuration(0)).toBe('00:00')
    expect(formatDuration(65.4)).toBe('01:05')
    expect(formatDuration(3661)).toBe('1:01:01')
    expect(formatSpeed(2.56)).toBe('2.6 项/秒')
    expect(formatSpeed(0)).toBe('0.0 项/秒')
  })

  it('进度展示指标：数量/总数、百分比、速度、逝去时间、预估完成时间', () => {
    const p: DuplicateProgress = {
      scan_id: 's1', status: 'running', total: 200, processed: 50,
      percent: 25, speed: 5, elapsed: 10, eta: 30, skipped: 2, groups: [],
    }
    expect(progressDisplay(p)).toEqual({
      countText: '50/200', percentText: '25%', speedText: '5.0 项/秒',
      elapsedText: '00:10', etaText: '00:30', skippedText: '跳过 2 个',
    })
    expect(progressDisplay({ ...p, status: 'cancelled', eta: 0 }).etaText).toBe('--:--')
  })

  it('清理结果汇总文案', () => {
    const ok: DuplicateCleanResult = { moved_to_trash: 3, succeeded: 3, failed: 0, failed_paths: [] }
    expect(cleanSummary(ok)).toBe('已移入回收站 3 项')
    const partial: DuplicateCleanResult = { moved_to_trash: 2, succeeded: 2, failed: 1, failed_paths: ['x.jpg'] }
    expect(cleanSummary(partial)).toBe('已移入回收站 2 项，失败 1 项')
  })
})

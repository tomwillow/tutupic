// @vitest-environment jsdom
import { describe, it, expect } from 'vitest'
import { mount } from '@vue/test-utils'
import DuplicateScanDialog from './DuplicateScanDialog.vue'
import DuplicateProgressDialog from './DuplicateProgressDialog.vue'
import DuplicateReview from './DuplicateReview.vue'
import type { DuplicateProgress, DuplicateTaskSummary } from '../duplicate'

describe('DuplicateScanDialog 后台执行', () => {
  it('确定 / 后台执行 / 取消 分别发对应事件', async () => {
    const w = mount(DuplicateScanDialog)
    await w.findAll('button')[0].trigger('click')
    await w.findAll('button')[1].trigger('click')
    await w.findAll('button')[2].trigger('click')
    expect(w.emitted('cancel')).toHaveLength(1)
    expect(w.emitted('confirm')).toHaveLength(1)
    expect(w.emitted('background')).toHaveLength(1)
  })
})

describe('DuplicateProgressDialog 转后台与排队', () => {
  const progress: DuplicateProgress = {
    scan_id: 's1', status: 'running', total: 10, processed: 4,
    percent: 40, speed: 2, elapsed: 2, eta: 3, skipped: 0,
    groups: [{ hash: 'h', has_other: true, items: [] }],
  }
  it('提供「后台执行」与「中止」按钮', async () => {
    const w = mount(DuplicateProgressDialog, { props: { progress } })
    const btns = w.findAll('.bulk-actions button')
    expect(btns.map(b => b.text())).toEqual(['中止', '后台执行'])
    await btns[0].trigger('click')
    await btns[1].trigger('click')
    expect(w.emitted('abort')).toHaveLength(1)
    expect(w.emitted('background')).toHaveLength(1)
  })
  it('排队中显示状态提示且预估完成时间为 --:--', () => {
    const queued: DuplicateTaskSummary = {
      ...progress, status: 'queued', processed: 0, percent: 0, speed: 0,
      elapsed: 0, eta: 0, group_count: 0, sources: ['sel'],
      created_at: 0, finished_at: 0, error: '',
    }
    const w = mount(DuplicateProgressDialog, { props: { progress: queued } })
    expect(w.text()).toContain('排队中')
    expect(w.text()).toContain('--:--')
  })
})

describe('DuplicateReview 完成处理', () => {
  it('有结果时提供「完成处理」与「稍后处理」', async () => {
    const w = mount(DuplicateReview, {
      props: {
        groups: [{ hash: 'h', has_other: true, items: [
          { path: 'a.jpg', size: 10, thumb_url: '/t', selected: true, mtime: 0 },
          { path: 'b.jpg', size: 10, thumb_url: '/t', selected: false, mtime: 0 },
        ] }],
        cancelled: false, defaultPolicy: 'original',
      },
    })
    const btns = w.findAll('.dr-actions button')
    expect(btns.map(b => b.text())).toEqual(['稍后处理', '完成处理', '确认清理'])
    await btns[0].trigger('click')
    expect(w.emitted('cancel')).toHaveLength(1)
    await btns[1].trigger('click')
    expect(w.emitted('finish')).toHaveLength(1)
  })
  it('空结果点「完成」发出 finish', async () => {
    const w = mount(DuplicateReview, { props: { groups: [], cancelled: false, defaultPolicy: 'original' } })
    await w.find('.dr-empty button').trigger('click')
    expect(w.emitted('finish')).toHaveLength(1)
  })
})

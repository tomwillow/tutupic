// @vitest-environment jsdom
import { describe, it, expect } from 'vitest'
import { mount } from '@vue/test-utils'
import TasksView from './TasksView.vue'
import type { DuplicateTaskSummary } from '../duplicate'

function task(over: Partial<DuplicateTaskSummary> = {}): DuplicateTaskSummary {
  return {
    scan_id: 't1', status: 'done', total: 10, processed: 10, percent: 100,
    speed: 5, elapsed: 2, eta: 0, skipped: 0, group_count: 3,
    sources: ['sel'], created_at: 1700000000000, finished_at: 1700000002000, error: '',
    ...over,
  }
}

describe('TasksView', () => {
  it('展示任务列表、状态与上传按钮', () => {
    const w = mount(TasksView, { props: { tasks: [task()] } })
    expect(w.text()).toContain('已完成 · 3 组重复')
    expect(w.text()).toContain('sel')
    expect(w.text()).toContain('＋ 上传照片')
    expect(w.find('[data-test="back"]').exists()).toBe(true)
  })

  it('空列表提示', () => {
    const w = mount(TasksView, { props: { tasks: [] } })
    expect(w.text()).toContain('暂无任务')
  })

  it('点击任务项唤起 open，点击移除不触发 open', async () => {
    const w = mount(TasksView, { props: { tasks: [task()] } })
    await w.find('[data-test="task-item"]').trigger('click')
    expect(w.emitted('open')?.[0]?.[0]).toMatchObject({ scan_id: 't1' })

    w.vm.$emit // keep type happy
    const w2 = mount(TasksView, { props: { tasks: [task()] } })
    await w2.find('[data-test="remove"]').trigger('click')
    expect(w2.emitted('finish')?.[0]?.[0]).toBe('t1')
    expect(w2.emitted('open')).toBeUndefined()
  })

  it('运行中任务不显示移除按钮，显示进度条', () => {
    const w = mount(TasksView, { props: { tasks: [task({ status: 'running', percent: 40 })] } })
    expect(w.find('[data-test="remove"]').exists()).toBe(false)
    expect(w.text()).toContain('扫描中 40%')
    expect(w.find('.tv-bar-fill').attributes('style')).toContain('40%')
  })

  it('上传与返回按钮发出对应事件', async () => {
    const w = mount(TasksView, { props: { tasks: [] } })
    await w.find('[data-test="upload"]').trigger('click')
    await w.find('[data-test="back"]').trigger('click')
    expect(w.emitted('upload')).toHaveLength(1)
    expect(w.emitted('back')).toHaveLength(1)
  })
})

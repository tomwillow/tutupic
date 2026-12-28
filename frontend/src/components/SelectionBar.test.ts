// @vitest-environment jsdom
import { describe, it, expect, vi } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import SelectionBar from './SelectionBar.vue'
import DuplicateReview from './DuplicateReview.vue'
import reviewSource from './DuplicateReview.vue?raw'
import { api } from '../api'
import { toast } from '../toast'
import { DELETE_BATCH_SIZE, deleteProgress, stopDeleteProgress } from '../composables/useAssetActions'
import DeleteProgressDialog from './DeleteProgressDialog.vue'
const reviewCSS = reviewSource.match(/<style scoped>([\s\S]*?)<\/style>/)?.[1] ?? ''
function cssRule(selector: string): string {
  const m = reviewCSS.match(new RegExp(`(?:^|\\})\\s*${selector.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')}\\s*\\{([^}]*)\\}`))
  return m?.[1] ?? ''
}

describe('SelectionBar 更多入口', () => {
  it('四个按钮；0 选中时更多置灰', () => {
    const w = mount(SelectionBar, { props: { count: 0 } })
    const btns = w.findAll('button')
    expect(btns.length).toBe(4)
    expect(btns[3].text()).toContain('更多')
    expect(btns[3].attributes('disabled')).toBeDefined()
  })

  it('点击更多弹出「扫描重复文件」并派发事件', async () => {
    const w = mount(SelectionBar, { props: { count: 2 } })
    const btns = w.findAll('button')
    expect(btns[3].attributes('disabled')).toBeUndefined()
    await btns[3].trigger('click')
    const item = w.find('.more-menu button')
    expect(item.exists()).toBe(true)
    expect(item.text()).toContain('扫描重复文件')
    await item.trigger('click')
    expect(w.emitted('scan-duplicates')).toBeTruthy()
  })
})

const groups = [
  {
    hash: 'h1', has_other: true,
    items: [
      { path: 'sel/a.jpg', size: 100, thumb_url: '/t/a', selected: true, mtime: 0 },
      { path: 'other/b.jpg', size: 100, thumb_url: '/t/b', selected: false, mtime: 0 },
    ],
  },
  {
    hash: 'h2', has_other: false,
    items: [
      { path: 'sel/c.jpg', size: 200, thumb_url: '/t/c', selected: true, mtime: 0 },
      { path: 'sel/d.jpg', size: 200, thumb_url: '/t/d', selected: true, mtime: 0 },
    ],
  },
]

describe('DuplicateReview 处理页', () => {
  it('按默认策略初始化各组保留项，单边组保持第一个原选中', () => {
    const w = mount(DuplicateReview, { props: { groups, cancelled: false, defaultPolicy: 'original' } })
    expect(w.find('input[name="h1"][value="sel/a.jpg"]').attributes('checked')).toBeDefined()
    expect(w.find('input[name="h2"][value="sel/c.jpg"]').attributes('checked')).toBeDefined()
    expect(w.text()).toContain('无其他位置文件')
    expect(w.text()).not.toContain('扫描已中止')
  })

  it('顶部按钮切换为「保留其他位置文件」，单边组保持不变', async () => {
    const w = mount(DuplicateReview, { props: { groups, cancelled: false, defaultPolicy: 'original' } })
    const btns = w.findAll('.dr-policy button')
    await btns[1].trigger('click')
    expect(w.find('input[name="h1"][value="other/b.jpg"]').attributes('checked')).toBeDefined()
    expect(w.find('input[name="h2"][value="sel/c.jpg"]').attributes('checked')).toBeDefined()
  })

  it('确认清理走统一 /api/delete 并派发 done（含已删除路径）', async () => {
    const del = vi.spyOn(api, 'deleteAssets').mockResolvedValue({
      moved_to_trash: 2, succeeded: 2, failed: 0, failed_paths: [],
    })
    vi.spyOn(window, 'confirm').mockReturnValue(true)
    const w = mount(DuplicateReview, { props: { groups, cancelled: true, defaultPolicy: 'original' } })
    expect(w.text()).toContain('扫描已中止，仅显示已扫描部分的结果')
    await w.find('.dr-confirm').trigger('click')
    await flushPromises()
    expect(del).toHaveBeenCalledTimes(1)
    expect(del).toHaveBeenCalledWith(['other/b.jpg', 'sel/d.jpg'])
    expect(w.emitted('done')?.[0]?.[0]).toEqual({
      moved_to_trash: 2, succeeded: 2, failed: 0, failed_paths: [],
      deletedPaths: ['other/b.jpg', 'sel/d.jpg'],
    })
  })

  it('无重复组时展示空态与「完成」按钮，不展示「确认清理」', () => {
    const w = mount(DuplicateReview, { props: { groups: [], cancelled: false, defaultPolicy: 'original' } })
    expect(w.text()).toContain('没有重复组')
    expect(w.text()).toContain('完成')
    expect(w.find('.dr-confirm').exists()).toBe(false)
  })

  it('部分失败时保留失败项供重试且不关闭页面', async () => {
    vi.spyOn(api, 'deleteAssets').mockResolvedValue({
      moved_to_trash: 1, succeeded: 1, failed: 1, failed_paths: ['sel/d.jpg'],
    })
    vi.spyOn(window, 'confirm').mockReturnValue(true)
    const w = mount(DuplicateReview, { props: { groups, cancelled: false, defaultPolicy: 'original' } })
    await w.find('.dr-confirm').trigger('click')
    await flushPromises()
    expect(w.emitted('done')).toBeFalsy()
    expect(toast).toBeDefined()
    expect(w.text()).toContain('sel/d.jpg')
    expect(w.text()).not.toContain('other/b.jpg')
  })

  it('大量重复组清理时驱动全局删除进度，并可停止后续删除', async () => {
    const many = Array.from({ length: DELETE_BATCH_SIZE + 5 }, (_, i) => ({
      hash: `h${i}`, has_other: true,
      items: [
        { path: `sel/${i}.jpg`, size: 100, thumb_url: `/t/${i}a`, selected: true, mtime: 0 },
        { path: `other/${i}.jpg`, size: 100, thumb_url: `/t/${i}b`, selected: false, mtime: 0 },
      ],
    }))
    const del = vi.spyOn(api, 'deleteAssets').mockImplementation(async ps => ({
      moved_to_trash: ps.length, succeeded: ps.length, failed: 0, failed_paths: [],
    }))
    let resolveFirst!: () => void
    del.mockImplementationOnce(ps => new Promise(res => { resolveFirst = () => res({
      moved_to_trash: ps.length, succeeded: ps.length, failed: 0, failed_paths: [],
    }) }))
    vi.spyOn(window, 'confirm').mockReturnValue(true)
    const w = mount(DuplicateReview, { props: { groups: many, cancelled: false, defaultPolicy: 'original' } })
    await w.find('.dr-confirm').trigger('click')

    expect(deleteProgress.value?.total).toBe(DELETE_BATCH_SIZE + 5)
    expect(deleteProgress.value?.processed).toBe(0)
    stopDeleteProgress.value = true // 等同于全局进度弹窗点击「停止后续删除」

    resolveFirst()
    await flushPromises()
    expect(del).toHaveBeenCalledTimes(1) // 停止后不再发第二批
    expect(deleteProgress.value).toBeNull()
    expect(w.emitted('done')).toBeFalsy()
    expect(w.text()).toContain('other/24.jpg') // 剩余未删项仍留在处理页
    stopDeleteProgress.value = false
  })
})

describe('DeleteProgressDialog 删除进度弹窗', () => {
  it('显示进度指标，点击停止派发 stop 且停止中置灰', async () => {
    const w = mount(DeleteProgressDialog, {
      props: {
        progress: { processed: 40, total: 100, percent: 40, speed: 12.5, elapsed: 3.2, eta: 4.8 },
      },
    })
    expect(w.text()).toContain('40/100 · 40%')
    expect(w.text()).toContain('12.5 项/秒')
    expect(w.text()).toContain('00:03')
    expect(w.text()).toContain('00:04')
    const btn = w.find('.delete-progress-modal button')
    expect(btn.text()).toContain('停止后续删除')
    await btn.trigger('click')
    expect(w.emitted('stop')).toBeTruthy()
    await w.setProps({ stopping: true })
    expect(w.find('.delete-progress-modal button').attributes('disabled')).toBeDefined()
    expect(w.text()).toContain('正在停止')
  })
})

describe('DuplicateReview 滚动布局', () => {
  const manyGroups = Array.from({ length: 12 }, (_, i) => ({
    hash: `h${i}`, has_other: true,
    items: [
      { path: `sel/${i}.jpg`, size: 100 + i, thumb_url: `/t/${i}a`, selected: true, mtime: 0 },
      { path: `other/${i}.jpg`, size: 100 + i, thumb_url: `/t/${i}b`, selected: false, mtime: 0 },
    ],
  }))

  it('操作按钮与快捷策略在滚动区之外，滚动区只包含重复组', () => {
    const w = mount(DuplicateReview, { props: { groups: manyGroups, cancelled: true, defaultPolicy: 'original' } })
    const dialog = w.find('.dup-review')
    const scroll = w.find('.dr-groups')
    expect(scroll.findAll('fieldset.dr-group').length).toBe(12)
    expect(dialog.element.contains(scroll.element)).toBe(true)
    expect(scroll.find('.dr-actions').exists()).toBe(false)
    expect(scroll.find('.dr-policy').exists()).toBe(false)
    expect(scroll.find('.dr-banner').exists()).toBe(false)
    expect(dialog.findAll('.dr-actions').length).toBe(1)
    expect(dialog.findAll('.dr-policy').length).toBe(1)
    expect(dialog.findAll('.dr-banner').length).toBe(1)
    for (const cls of ['.dr-head', '.dr-banner', '.dr-policy', '.dr-groups', '.dr-actions']) {
      expect(Array.from(dialog.element.children).includes(w.find(cls).element)).toBe(true)
    }
  })

  it('空态提示与完成按钮留在非滚动区', () => {
    const w = mount(DuplicateReview, { props: { groups: [], cancelled: false, defaultPolicy: 'original' } })
    expect(w.find('.dr-groups').exists()).toBe(false)
    expect(w.find('.dr-empty').exists()).toBe(true)
    expect(Array.from(w.find('.dup-review').element.children).includes(w.find('.dr-empty').element)).toBe(true)
  })

  it('对话框限高、列表弹性滚动、遮罩不产生第二滚动条', () => {
    expect(cssRule('.dup-review-mask')).toContain('overflow-y: hidden')
    expect(cssRule('.dup-review')).toContain('display: flex')
    expect(cssRule('.dup-review')).toContain('flex-direction: column')
    expect(cssRule('.dup-review')).toMatch(/max-height:\s*calc\(100vh - \d+px\)/)
    expect(cssRule('.dr-groups')).toContain('overflow-y: auto')
    expect(cssRule('.dr-groups')).toContain('min-height: 0')
    expect(cssRule('.dr-groups')).toMatch(/flex:\s*1/)
    expect(cssRule('.dr-actions')).toContain('flex: none')
  })

  it('切换快捷策略不改变列表滚动位置', async () => {
    const w = mount(DuplicateReview, { props: { groups: manyGroups, cancelled: false, defaultPolicy: 'original' } })
    const list = w.find('.dr-groups').element
    list.scrollTop = 120
    await w.findAll('.dr-policy button')[1].trigger('click')
    expect(list.scrollTop).toBe(120)
    expect(w.find('input[name="h0"][value="other/0.jpg"]').attributes('checked')).toBeDefined()
  })
})

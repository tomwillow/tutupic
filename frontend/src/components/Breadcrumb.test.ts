// @vitest-environment jsdom
import { describe, it, expect } from 'vitest'
import { mount } from '@vue/test-utils'
import Breadcrumb from './Breadcrumb.vue'

describe('Breadcrumb 组件：不多余斜杠', () => {
  it('根 + 单级：只显示一个 /，不出现 //', () => {
    const w = mount(Breadcrumb, { props: { path: '未整理' } })
    expect(w.text()).not.toContain('//')
    expect(w.text()).toBe('/未整理')
  })
  it('多级：段间各一个分隔符', () => {
    const w = mount(Breadcrumb, { props: { path: '旅行/2023/东京' } })
    expect(w.text()).toBe('/旅行/2023/东京')
    expect(w.findAll('.fv-crumb-sep').length).toBe(2)
  })
})

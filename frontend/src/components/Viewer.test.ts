// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { mount } from '@vue/test-utils'
import Viewer from './Viewer.vue'

vi.mock('../api', () => ({
  api: { detail: vi.fn() },
  originalUrl: (p: string) => `/api/original?path=${encodeURIComponent(p)}`,
  videoUrl: (p: string) => `/api/video?path=${encodeURIComponent(p)}`,
  previewUrl: (p: string) => `/api/thumb?path=${encodeURIComponent(p)}&size=1024`,
}))
vi.mock('../composables/useAssetActions', () => ({ deleteSelected: vi.fn() }))

import { api } from '../api'

const asset = (i: number, media_type = 'image') => ({
  id: i, path: `p${i}.jpg`, media_type, taken_at: 0, width: 0, height: 0, size: 1024,
  thumb_url: '', preview_url: '',
} as any)

function mk(list: any[], index = 1, total = 100) {
  return mount(Viewer, { props: { list, index, origin: 'photo', total }, attachTo: document.body })
}

beforeEach(() => {
  (api.detail as any).mockResolvedValue({
    path: 'p1.jpg', exif: { Make: 'Canon', FNumber: 'f/2.8' },
    taken_at: 1704067200, mtime: 1704153600, width: 6000, height: 4000,
    size: 12345678, media_type: 'image', sha256: 'deadbeefcafebabe',
  })
})

describe('Viewer 组件：序号/详情/图层', () => {
  it('页码用总数 total，而非已加载 list.length', () => {
    const w = mk([asset(0), asset(1), asset(2)], 1, 100)
    expect(w.find('.page').text()).toBe('2/100')
  })
  it('图片按 path 设 key（阻止 DOM 复用旧位图），前后图不绑原图', () => {
    const w = mk([asset(0), asset(1), asset(2)], 1, 100)
    const slides = w.findAll('.slide')
    const prevImgs = slides[0].findAll('img')
    const nextImgs = slides[2].findAll('img')
    expect(prevImgs.length).toBeGreaterThan(0)
    expect(nextImgs.length).toBeGreaterThan(0)
    const srcs = [...prevImgs, ...nextImgs].map(i => i.attributes('src') || '')
    expect(srcs.every(s => s.includes('size=320') || s.includes('size=1024'))).toBe(true)
    expect(srcs.some(s => s.includes('/api/original'))).toBe(false)
  })
  it('详情面板分「文件属性」「EXIF 属性」两组，时间本地化', async () => {
    const w = mk([asset(0), asset(1), asset(2)], 1, 100)
    await new Promise(r => setTimeout(r, 0)) // 等 detail 异步回填
    const infoBtns = w.findAll('button').filter(b => b.text().includes('ⓘ'))
    await infoBtns[0].trigger('click')
    const text = w.find('.info-card').text()
    expect(text).toContain('文件属性')
    expect(text).toContain('EXIF 属性')
    expect(text).toContain('拍摄时间')
    expect(text).toContain('修改时间')
    expect(text).not.toContain('deadbeefcafebabe') // sha256 不显示
    expect(text).toMatch(/\d{4}-\d{2}-\d{2} \d{2}:\d{2}/) // 本地化时间
  })
})

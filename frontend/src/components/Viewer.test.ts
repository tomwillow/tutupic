// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach } from 'vitest'
import * as AV from '../assetVersion'
import { mount } from '@vue/test-utils'
import Viewer from './Viewer.vue'

vi.mock('../api', () => ({
  api: { detail: vi.fn(), edit: vi.fn() },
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
  AV.resetVersions();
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

describe('Viewer 组件：编辑栏', () => {
  const editBtnOf = (w: any) => w.findAll('.vbottom .vbtn').find((b: any) => b.text() === '编辑')

  it('JPEG 显示编辑按钮并可打开编辑栏；非 JPEG 编辑按钮置灰', () => {
    const w = mk([asset(0), asset(1), asset(2)], 1, 100)
    expect(editBtnOf(w)?.attributes('disabled')).toBeUndefined()
    const w2 = mk([asset(0), { ...asset(1), path: 'p2.png' }, asset(2)], 1, 100)
    expect(editBtnOf(w2)?.attributes('disabled')).toBeDefined()
  })

  it('点编辑 → 编辑栏替换下边栏，含 6 个操作按钮 + 完成/取消横排', async () => {
    const w = mk([asset(0), asset(1), asset(2)], 1, 100)
    await editBtnOf(w)!.trigger('click')
    expect(w.find('.vbottom').exists()).toBe(false)
    expect(w.find('.editbar').exists()).toBe(true)
    expect(w.findAll('.edit-op').length).toBe(6)
    expect(w.find('.edit-actions .edit-done').exists()).toBe(true)
    expect(w.find('.edit-actions .edit-cancel').exists()).toBe(true)
  })

  it('即时预览：点左转后 current 图套用 rotate(-90deg)，完成前不落盘', async () => {
    const w = mk([asset(0), asset(1), asset(2)], 1, 100)
    await editBtnOf(w)!.trigger('click')
    const left = w.findAll('.edit-op').find((b: any) => b.text().includes('左转'))!
    await left.trigger('click')
    const cur = w.find('.slide.current img')
    expect(cur.classes()).toContain('editing')
    expect(cur.attributes('style')).toContain('rotate(-90deg)')
    expect((api.edit as any).mock.calls.length).toBe(0)
  })

  it('连续左转两次：角度累积到 -180（动画方向连续，不再反向 270°）', async () => {
    const w = mk([asset(0), asset(1), asset(2)], 1, 100)
    await editBtnOf(w)!.trigger('click')
    const left = w.findAll('.edit-op').find((b: any) => b.text().includes('左转'))!
    await left.trigger('click')
    await left.trigger('click')
    expect(w.find('.slide.current img').attributes('style')).toContain('rotate(-180deg)')
  })

  it('180° 基于当前角度累加：左转90后再180 → rotate(90deg)', async () => {
    const w = mk([asset(0), asset(1), asset(2)], 1, 100)
    await editBtnOf(w)!.trigger('click')
    const left = w.findAll('.edit-op').find((b: any) => b.text().includes('左转'))!
    const half = w.findAll('.edit-op').find((b: any) => b.text().includes('180'))!
    await left.trigger('click')
    await half.trigger('click')
    expect(w.find('.slide.current img').attributes('style')).toContain('rotate(90deg)')
  })

  it('翻转：瞬间关过渡（flip-instant），一次翻转后 rotate 不变、scaleX 取反', async () => {
    const w = mk([asset(0), asset(1), asset(2)], 1, 100)
    await editBtnOf(w)!.trigger('click')
    const flipH = w.findAll('.edit-op').find((b: any) => b.text().includes('水平'))!
    await flipH.trigger('click')
    const cur = w.find('.slide.current img')
    expect(cur.classes()).toContain('flip-instant')
    expect(cur.attributes('style')).toContain('scaleX(-1)')
  })

  it('完成 → 提交累积变换', async () => {
    ;(api.edit as any).mockResolvedValue({ ok: true, op: 'rot90', width: 4000, height: 6000, taken_at: 0 })
    const w = mk([asset(0), asset(1), asset(2)], 1, 100)
    await editBtnOf(w)!.trigger('click')
    const right = w.findAll('.edit-op').find((b: any) => b.text().includes('右转'))!
    await right.trigger('click')
    await w.find('.edit-done').trigger('click')
    await new Promise(r => setTimeout(r, 0))
    expect((api.edit as any).mock.calls.length).toBe(1)
    expect((api.edit as any).mock.calls[0][1]).toBe('rot90')
  })

  it('保存失败显示重试条且不退出编辑态', async () => {
    ;(api.edit as any).mockRejectedValueOnce(new Error('boom'))
    const w = mk([asset(0), asset(1), asset(2)], 1, 100)
    await editBtnOf(w)!.trigger('click')
    const right = w.findAll('.edit-op').find((b: any) => b.text().includes('右转'))!
    await right.trigger('click')
    await w.find('.edit-done').trigger('click')
    await new Promise(r => setTimeout(r, 0))
    expect(w.find('.notice.bottom.error').text()).toContain('保存失败')
    expect(w.find('.editbar').exists()).toBe(true)
  })

  it('编辑态滑动 → 拦截弹窗（无暂存：继续编辑/退出编辑）', async () => {
    const w = mk([asset(0), asset(1), asset(2)], 1, 100)
    await editBtnOf(w)!.trigger('click')
    const stage = w.find('.stage')
    const touch = (x: number, y: number) => ({ clientX: x, clientY: y })
    await stage.trigger('touchstart', { touches: [touch(200, 200)] })
    await stage.trigger('touchend', { changedTouches: [touch(100, 200)], touches: [] })
    expect(w.find('.edit-block-card').exists()).toBe(true)
    expect(w.find('.edit-block-card').text()).toContain('继续编辑')
    expect(w.find('.edit-block-card').text()).toContain('退出编辑')
    expect(w.find('.editbar').exists()).toBe(true)
  })

  it('连续左转两次后保存：提交 rot180（预览角度与落盘操作一致）', async () => {
    ;(api.edit as any).mockClear()
    ;(api.edit as any).mockResolvedValue({ ok: true, op: 'rot180', width: 4000, height: 6000, taken_at: 0 })
    const w = mk([asset(0), asset(1), asset(2)], 1, 100)
    await editBtnOf(w)!.trigger('click')
    const left = w.findAll('.edit-op').find((b: any) => b.text().includes('左转'))!
    await left.trigger('click')
    await left.trigger('click')
    expect(w.find('.slide.current img').attributes('style')).toContain('rotate(-180deg)')
    await w.find('.edit-done').trigger('click')
    await new Promise(r => setTimeout(r, 0))
    expect((api.edit as any).mock.calls.length).toBe(1)
    expect((api.edit as any).mock.calls[0][1]).toBe('rot180')
  })

  it('保存编辑后缩略图 URL 带新版本号：浏览器不再复用未旋转的旧缓存', async () => {
    ;(api.edit as any).mockClear()
    ;(api.edit as any).mockResolvedValue({ ok: true, op: 'rot90', width: 4000, height: 6000, taken_at: 0 })
    const w = mk([asset(0), asset(1), asset(2)], 1, 100)
    const srcsOf = () => w.find('.slide.current').findAll('img').map(i => i.attributes('src') || '')
    const before = srcsOf()
    expect(before.length).toBeGreaterThan(0)
    expect(before.every(s => s.includes('v=0'))).toBe(true)
    await editBtnOf(w)!.trigger('click')
    const right = w.findAll('.edit-op').find((b: any) => b.text().includes('右转'))!
    await right.trigger('click')
    await w.find('.edit-done').trigger('click')
    await new Promise(r => setTimeout(r, 0))
    const after = srcsOf()
    expect(after.length).toBe(before.length)
    expect(after.every(s => s.includes('v=1'))).toBe(true)
    expect(after.some((s, i) => s !== before[i])).toBe(true)
  })

  it('重开查看器后缩略图 URL 仍带编辑后的版本号（模块级版本不归零）', async () => {
    AV.resetVersions()
    const p = 'p1.jpg'
    // 模拟第一次打开时保存编辑 → bump 到 1
    AV.bumpVersion(p)
    expect(AV.versionOf(p)).toBe(1)
    // 模拟退出后重开：新 mount 的 Viewer 必须读到 v=1，而不是回落到 v=0
    const w = mk([asset(0), asset(1), asset(2)], 1, 100)
    const srcs = w.find('.slide.current').findAll('img').map(i => i.attributes('src') || '')
    expect(srcs.length).toBeGreaterThan(0)
    expect(srcs.every(s => s.includes('v=1'))).toBe(true)
    expect(srcs.every(s => !s.includes('v=0'))).toBe(true)
  })

  it('两次编辑累积版本号到 2，重开仍读到 v=2', async () => {
    AV.resetVersions()
    const p = 'p1.jpg'
    AV.bumpVersion(p)
    AV.bumpVersion(p)
    const w = mk([asset(0), asset(1), asset(2)], 1, 100)
    const srcs = w.find('.slide.current').findAll('img').map(i => i.attributes('src') || '')
    expect(srcs.every(s => s.includes('v=2'))).toBe(true)
  })

  it('编辑按钮双行文字拆成独立行元素，便于水平居中', async () => {
    const w = mk([asset(0), asset(1), asset(2)], 1, 100)
    await editBtnOf(w)!.trigger('click')
    const flipH = w.findAll('.edit-op').find((b: any) => b.text().includes('水平'))!
    expect(flipH.find('br').exists()).toBe(false)
    expect(flipH.findAll('.edit-label > span').length).toBe(2)
  })
})

describe('Viewer 组件：原图状态横条', () => {
  it('JPG 未加载原图时显示置顶放大提示', () => {
    const w = mk([asset(0), asset(1), asset(2)], 1, 100)
    expect(w.find('.original-bar').exists()).toBe(true)
    expect(w.find('.original-bar').text()).toBe('放大查看原图')
  })

  it('HEIC 未加载原图时同样显示放大提示', () => {
    const w = mk([asset(0), { ...asset(1), path: 'p1.HEIC' }, asset(2)], 1, 100)
    expect(w.find('.original-bar').exists()).toBe(true)
    expect(w.find('.original-bar').text()).toBe('放大查看原图')
  })

  it('视频不显示横条', () => {
    const w = mk([asset(0), { ...asset(1), path: 'p1.mp4', media_type: 'video' }, asset(2)], 1, 100)
    expect(w.find('.original-bar').exists()).toBe(false)
  })
})

// 本轮 5 项需求/缺陷的回归测试：先在此文件测新纯函数（旧代码上应 FAIL），
// 再在 logic.ts 落地实现使其 PASS。组件级 DOM 行为另见 components/*.test.ts。
import { describe, it, expect } from 'vitest'
import {
  crumbSeparatorAt,
  slideSourceTiers,
  formatPageLabel,
  shouldPrefetchMore,
  formatLocalTime,
  detailSections,
  scrollTopForNavigate,
} from './logic'

describe('Bug1 面包屑多余斜杠', () => {
  it('根 crumb 与其后第一段之间不再重复显示分隔符', () => {
    // crumbs = ['/', '未整理', '子目录']：i=0 根自身是 '/'；i=1 不该再加分隔符；i>=2 才加
    expect(crumbSeparatorAt(0)).toBe(false)
    expect(crumbSeparatorAt(1)).toBe(false)
    expect(crumbSeparatorAt(2)).toBe(true)
    expect(crumbSeparatorAt(3)).toBe(true)
  })
})

describe('Bug2 滑动闪现当前图 / 分级预加载', () => {
  it('前后图只加载 320 打底 + 1024 覆盖，绝不加载原图', () => {
    expect(slideSourceTiers('next', 'image', 1200, 1)).toEqual([320, 1024])
    expect(slideSourceTiers('prev', 'cr2', 1200, 1)).toEqual([320, 1024])
    expect(slideSourceTiers('next', 'image', 800, 3)).toEqual([320, 1024])
  })
  it('当前图默认 1024 起步，大屏或放大才追加原图', () => {
    expect(slideSourceTiers('current', 'image', 800, 1)).toEqual([320, 1024])   // 普通屏不放大
    expect(slideSourceTiers('current', 'image', 1200, 1)).toEqual([320, 1024, 0]) // min(stage)>1024
    expect(slideSourceTiers('current', 'image', 800, 2)).toEqual([320, 1024, 0])  // scale>1
  })
  it('视频不使用原图分级', () => {
    expect(slideSourceTiers('current', 'video', 1200, 2)).toEqual([1024])
  })
})

describe('Bug5 播放器序号总数 + 触底加载', () => {
  it('页码用总数 total，而非已加载数', () => {
    expect(formatPageLabel(0, 1000)).toBe('1/1000')
    expect(formatPageLabel(9, 1000)).toBe('10/1000')
    expect(formatPageLabel(0, 3)).toBe('1/3')
  })
  it('距已加载末尾 2 张时预加载下一页', () => {
    expect(shouldPrefetchMore(298, 300, 1000, false)).toBe(true)
    expect(shouldPrefetchMore(297, 300, 1000, false)).toBe(false)
    expect(shouldPrefetchMore(298, 300, 300, false)).toBe(false) // 已到底
    expect(shouldPrefetchMore(298, 300, 1000, true)).toBe(false) // 加载中不重复触发
  })
})

describe('Feat3 详情页分区 + 本地时间', () => {
  const detail = {
    path: 'a.jpg', exif: { Make: 'Canon', Model: 'EOS R5', FNumber: 'f/2.8' },
    taken_at: 1704067200, mtime: 1704153600, width: 6000, height: 4000,
    size: 12345678, media_type: 'image', sha256: 'deadbeefcafebabe',
  }
  it('文件属性含拍摄时间/修改时间，EXIF 独立成组，sha256 不显示', () => {
    const s = detailSections(detail)
    const fileLabels = s.file.map(x => x.label).join(',')
    expect(fileLabels).toContain('拍摄时间')
    expect(fileLabels).toContain('修改时间')
    expect(fileLabels).toContain('尺寸')
    expect(fileLabels).toContain('大小')
    expect(fileLabels).not.toContain('sha256')
    expect(s.exif.some(x => x.label === 'Make')).toBe(true)
    expect(s.exif.some(x => x.label === 'FNumber')).toBe(true)
  })
  it('时间格式化为 YYYY-MM-DD HH:mm，无效值为占位符', () => {
    expect(formatLocalTime(1704067200)).toMatch(/^\d{4}-\d{2}-\d{2} \d{2}:\d{2}$/)
    expect(formatLocalTime(1704067200)).not.toContain('NaN')
    expect(formatLocalTime(0)).toBe('—')
    expect(formatLocalTime(-1)).toBe('—')
  })
})

describe('Bug4 下钻归零 / 上溯保位', () => {
  it('下钻：记录离开前位置并归零', () => {
    expect(scrollTopForNavigate('/a', '/a/b', {}, 800)).toEqual({ top: 0, memo: { '/a': 800 } })
  })
  it('上溯：恢复到进入该目录前的位置，memo 不变', () => {
    expect(scrollTopForNavigate('/a/b', '/a', { '/a': 800 }, 300)).toEqual({ top: 800, memo: { '/a': 800 } })
  })
  it('面包屑跨级上溯：恢复到祖先记录位', () => {
    expect(scrollTopForNavigate('/a/b/c', '/a', { '/a': 500 }, 100)).toEqual({ top: 500, memo: { '/a': 500 } })
  })
  it('无记录的上溯：归零', () => {
    expect(scrollTopForNavigate('/a/b', '/a', {}, 300)).toEqual({ top: 0, memo: {} })
  })
  it('无关目录（兄弟）：归零且不写 memo', () => {
    expect(scrollTopForNavigate('/a', '/b', {}, 800)).toEqual({ top: 0, memo: {} })
  })
})

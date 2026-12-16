import { describe, it, expect } from 'vitest'
import {
  canEdit, applyEditOp, editCssMatrix, hasPendingEdit, editOpToServerOp,
  type EditTransform,
} from './edit'

describe('canEdit：仅 JPEG 可无损编辑', () => {
  it('jpg/jpeg 可编辑（大小写不敏感）', () => {
    expect(canEdit('a/b/photo.jpg', 'image')).toBe(true)
    expect(canEdit('a/b/photo.JPG', 'image')).toBe(true)
    expect(canEdit('a/b/photo.jpeg', 'image')).toBe(true)
    expect(canEdit('a/b/photo.JpEg', 'image')).toBe(true)
  })
  it('非 JPEG 后缀不可编辑', () => {
    expect(canEdit('a/b/photo.png', 'image')).toBe(false)
    expect(canEdit('a/b/photo.webp', 'image')).toBe(false)
    expect(canEdit('a/b/photo.gif', 'image')).toBe(false)
    expect(canEdit('a/b/photo.heic', 'image')).toBe(false)
  })
  it('cr2 / video 一律不可编辑', () => {
    expect(canEdit('a/b/raw.CR2', 'cr2')).toBe(false)
    expect(canEdit('a/b/clip.mp4', 'video')).toBe(false)
    // 即便后缀是 jpg，media_type 不是 image 也拒（防御）
    expect(canEdit('a/b/x.jpg', 'cr2')).toBe(false)
  })
})

describe('applyEditOp：D4 变换累积', () => {
  const I = 'none' as EditTransform
  it('单次操作', () => {
    expect(applyEditOp(I, 'rot90')).toBe('rot90')
    expect(applyEditOp(I, 'flipH')).toBe('flipH')
  })
  it('左转四次回到原状', () => {
    let t = I
    for (let i = 0; i < 4; i++) t = applyEditOp(t, 'rot90')
    expect(t).toBe('none')
  })
  it('右转再左转抵消', () => {
    expect(applyEditOp(applyEditOp(I, 'rot90'), 'rot270')).toBe('none')
  })
  it('旋转+翻转产生转置类变换（D4 群 8 元素）', () => {
    const t = applyEditOp(applyEditOp(I, 'rot90'), 'flipH')
    expect(['none', 'rot90', 'rot180', 'rot270', 'flipH', 'flipV', 'transpose', 'transverse']).toContain(t)
  })
  it('重置总是回到 none', () => {
    expect(applyEditOp('rot180', 'reset')).toBe('none')
    expect(applyEditOp('transpose', 'reset')).toBe('none')
  })
})

describe('hasPendingEdit：是否有未保存改动', () => {
  it('none 视为无改动', () => {
    expect(hasPendingEdit('none')).toBe(false)
  })
  it('任意非 none 视为有改动', () => {
    for (const t of ['rot90', 'rot180', 'rot270', 'flipH', 'flipV', 'transpose', 'transverse'] as EditTransform[]) {
      expect(hasPendingEdit(t)).toBe(true)
    }
  })
})

describe('editCssMatrix：变换 → CSS matrix 字符串', () => {
  it('none 为单位矩阵', () => {
    expect(editCssMatrix('none')).toBe('matrix(1, 0, 0, 1, 0, 0)')
  })
  it('rot90 的矩阵', () => {
    expect(editCssMatrix('rot90')).toBe('matrix(0, 1, -1, 0, 0, 0)')
  })
  it('flipH 的矩阵', () => {
    expect(editCssMatrix('flipH')).toBe('matrix(-1, 0, 0, 1, 0, 0)')
  })
})

describe('editOpToServerOp：前端操作 → 后端 op', () => {
  it('五个用户操作原样映射', () => {
    expect(editOpToServerOp('rot90')).toBe('rot90')
    expect(editOpToServerOp('rot180')).toBe('rot180')
    expect(editOpToServerOp('rot270')).toBe('rot270')
    expect(editOpToServerOp('flipH')).toBe('flipH')
    expect(editOpToServerOp('flipV')).toBe('flipV')
  })
  it('合成出的 transpose/transverse 也作为合法 op 传给后端', () => {
    expect(editOpToServerOp('transpose')).toBe('transpose')
    expect(editOpToServerOp('transverse')).toBe('transverse')
  })
})

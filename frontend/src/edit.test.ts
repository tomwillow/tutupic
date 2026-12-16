import { describe, it, expect } from 'vitest'
import {
  canEdit, EditState, IDENTITY_EDIT, applyEditState, editTransformCss,
  normalizeEditState, hasPendingEdit,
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
    expect(canEdit('a/b/x.jpg', 'cr2')).toBe(false)
  })
})

describe('applyEditState：连续累积，保证动画方向', () => {
  it('左转连续：deg 连续递减，不取模（关键：第二次是 -180 不是 +180）', () => {
    let s = IDENTITY_EDIT
    s = applyEditState(s, 'rot270')
    expect(s.deg).toBe(-90)
    s = applyEditState(s, 'rot270')
    expect(s.deg).toBe(-180)
  })
  it('右转 deg 递增', () => {
    expect(applyEditState(IDENTITY_EDIT, 'rot90').deg).toBe(90)
  })
  it('180° 基于当前角度累加', () => {
    let s = applyEditState(IDENTITY_EDIT, 'rot270') // -90
    s = applyEditState(s, 'rot180')
    expect(s.deg).toBe(90) // -90 + 180
  })
  it('翻转是布尔切换', () => {
    let s = applyEditState(IDENTITY_EDIT, 'flipH')
    expect(s.flipH).toBe(true)
    s = applyEditState(s, 'flipH')
    expect(s.flipH).toBe(false)
  })
  it('reset 回到 identity', () => {
    expect(applyEditState({ deg: -270, flipH: true, flipV: false }, 'reset')).toEqual(IDENTITY_EDIT)
  })
})

describe('editTransformCss：固定函数列表结构，保证 rotate 角度插值', () => {
  it('identity 结构', () => {
    expect(editTransformCss(IDENTITY_EDIT)).toBe('rotate(0deg) scaleX(1) scaleY(1)')
  })
  it('只改 deg 时仅 rotate 部分变化（scale 部分稳定 → 角度按数值插值，方向正确）', () => {
    expect(editTransformCss({ deg: -90, flipH: false, flipV: false })).toBe('rotate(-90deg) scaleX(1) scaleY(1)')
    expect(editTransformCss({ deg: -180, flipH: false, flipV: false })).toBe('rotate(-180deg) scaleX(1) scaleY(1)')
  })
  it('翻转反映在 scale 分量', () => {
    expect(editTransformCss({ deg: 90, flipH: true, flipV: false })).toBe('rotate(90deg) scaleX(-1) scaleY(1)')
    expect(editTransformCss({ deg: 90, flipH: false, flipV: true })).toBe('rotate(90deg) scaleX(1) scaleY(-1)')
  })
})

describe('normalizeEditState：连续状态 → D4 op（提交后端）', () => {
  it('纯旋转映射', () => {
    expect(normalizeEditState({ deg: 0, flipH: false, flipV: false })).toBe('none')
    expect(normalizeEditState({ deg: 90, flipH: false, flipV: false })).toBe('rot90')
    expect(normalizeEditState({ deg: 180, flipH: false, flipV: false })).toBe('rot180')
    expect(normalizeEditState({ deg: -90, flipH: false, flipV: false })).toBe('rot270')
    expect(normalizeEditState({ deg: 270, flipH: false, flipV: false })).toBe('rot270')
  })
  it('deg 取模：整圈回 none', () => {
    expect(normalizeEditState({ deg: 360, flipH: false, flipV: false })).toBe('none')
    expect(normalizeEditState({ deg: -360, flipH: false, flipV: false })).toBe('none')
    expect(normalizeEditState({ deg: 450, flipH: false, flipV: false })).toBe('rot90')
  })
  it('翻转映射', () => {
    expect(normalizeEditState({ deg: 0, flipH: true, flipV: false })).toBe('flipH')
    expect(normalizeEditState({ deg: 0, flipH: false, flipV: true })).toBe('flipV')
    expect(normalizeEditState({ deg: 0, flipH: true, flipV: true })).toBe('rot180')
  })
  it('旋转+翻转合成 D4 转置类', () => {
    expect(normalizeEditState({ deg: -90, flipH: true, flipV: false })).toBe('transpose')
    expect(normalizeEditState({ deg: 90, flipH: true, flipV: false })).toBe('transverse')
  })
})

describe('hasPendingEdit：是否有未保存改动', () => {
  it('identity / 整圈视为无改动', () => {
    expect(hasPendingEdit(IDENTITY_EDIT)).toBe(false)
    expect(hasPendingEdit({ deg: 360, flipH: false, flipV: false })).toBe(false)
  })
  it('有旋转或翻转则有改动', () => {
    expect(hasPendingEdit({ deg: -90, flipH: false, flipV: false })).toBe(true)
    expect(hasPendingEdit({ deg: 0, flipH: true, flipV: false })).toBe(true)
  })
})

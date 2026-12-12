import { describe, it, expect } from 'vitest'
import { validateRenameName, defaultSelection, byteLength, trimName } from './rename'

describe('trimName', () => {
  it('trim 首尾空格与点', () => {
    expect(trimName('  photo.jpg  ')).toBe('photo.jpg')
    expect(trimName('..hidden')).toBe('hidden')
    expect(trimName(' name. ')).toBe('name')
  })
})

describe('byteLength', () => {
  it('按 UTF-8 字节计（中文 3 字节）', () => {
    expect(byteLength('abc')).toBe(3)
    expect(byteLength('中文')).toBe(6)
  })
})

describe('validateRenameName', () => {
  it('合法名称通过', () => {
    expect(validateRenameName('photo.jpg').error).toBe('')
    expect(validateRenameName('2015 猫手机 [Final].jpg').error).toBe('')
  })
  it('trim 后校验并回填规范名', () => {
    const r = validateRenameName('  spaced .jpg  ')
    expect(r.name).toBe('spaced .jpg')
    expect(r.error).toBe('')
  })
  it('空名报错', () => {
    expect(validateRenameName('').error).toBe('名称不能为空')
    expect(validateRenameName('  ..  ').error).toBe('名称不能为空')
  })
  it('非法字符报错', () => {
    for (const n of ['a/b', 'a\\b', 'a:b', 'a*b', 'a?b', 'a"b', 'a<b', 'a|b']) {
      expect(validateRenameName(n).error).toContain('非法字符')
    }
  })
  it('保留名报错（含扩展名变体与大小写）', () => {
    for (const n of ['CON', 'con.txt', 'COM1.jpg', 'LPT9']) {
      expect(validateRenameName(n).error).toBe('名称是系统保留名，请换一个')
    }
  })
  it('相似非保留名不误伤', () => {
    expect(validateRenameName('CONFERENCE.txt').error).toBe('')
    expect(validateRenameName('COM10.jpg').error).toBe('')
  })
  it('超长（>255 字节）报错', () => {
    expect(validateRenameName('a'.repeat(256)).error).toBe('名称过长（最多 255 字节）')
  })
})

describe('defaultSelection', () => {
  it('文件夹全选', () => {
    expect(defaultSelection('album name', true)).toEqual({ start: 0, end: 10 })
  })
  it('文件只选主名、保留扩展名', () => {
    expect(defaultSelection('photo.jpg', false)).toEqual({ start: 0, end: 5 })
  })
  it('无扩展名文件全选', () => {
    expect(defaultSelection('README', false)).toEqual({ start: 0, end: 6 })
  })
  it('点开头的隐藏名：全选（首个点不算扩展名分隔符）', () => {
    expect(defaultSelection('.hidden', false)).toEqual({ start: 0, end: 7 })
  })
})

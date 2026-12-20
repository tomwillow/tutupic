// 回归基线：锁定「操作后选择模式收尾」的行为契约。
// 关闭开关 = 改造前的既有行为（保持选择模式），必须原样固定；
// 开启开关 = 新行为（自动退出），重命名仍要先定位到新路径。
import { describe, it, expect } from 'vitest'
import { selectionAfterAction } from './logic'

describe('关闭自动退出：保持选择模式（改造前行为基线）', () => {
  it('移动后保持选择模式、不定位', () => {
    expect(selectionAfterAction(false, 'move')).toEqual({ exit: false, focusPath: '' })
  })
  it('删除后保持选择模式、不定位', () => {
    expect(selectionAfterAction(false, 'delete')).toEqual({ exit: false, focusPath: '' })
  })
  it('重命名后保持选择模式，且定位到新路径', () => {
    expect(selectionAfterAction(false, 'rename', 'a/new.jpg'))
      .toEqual({ exit: false, focusPath: 'a/new.jpg' })
  })
})

describe('开启自动退出：操作完成后退出选择模式', () => {
  it('移动后退出', () => {
    expect(selectionAfterAction(true, 'move').exit).toBe(true)
  })
  it('删除后退出', () => {
    expect(selectionAfterAction(true, 'delete').exit).toBe(true)
  })
  it('重命名后退出，但仍定位到新路径', () => {
    expect(selectionAfterAction(true, 'rename', 'a/new.jpg'))
      .toEqual({ exit: true, focusPath: 'a/new.jpg' })
  })
})

describe('focusPath 仅重命名产生', () => {
  it('移动/删除即使传 newPath 也不定位', () => {
    expect(selectionAfterAction(true, 'move', 'ignored').focusPath).toBe('')
    expect(selectionAfterAction(false, 'delete', 'ignored').focusPath).toBe('')
  })
})

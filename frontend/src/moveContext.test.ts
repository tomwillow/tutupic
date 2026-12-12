import { describe, it, expect, beforeEach } from 'vitest'
import { prepareMoveContext, setLastMoveTarget } from './composables/useAssetActions'

// 会话记忆是模块级 ref，每个用例前清空，避免串味。
beforeEach(() => setLastMoveTarget(''))

describe('prepareMoveContext', () => {
  it('无会话记忆时，默认定位当前目录', () => {
    const { initial } = prepareMoveContext(['a/x.jpg'], 'a/b')
    expect(initial).toBe('a/b')
  })

  it('有会话记忆时优先上次成功目标', () => {
    setLastMoveTarget('old/target')
    const { initial } = prepareMoveContext(['a/x.jpg'], 'a/b')
    expect(initial).toBe('old/target')
  })

  it('上次目标恰好是被移动项自身/后代时降级到当前目录（Q6）', () => {
    setLastMoveTarget('photos/vacation')  // 正是要移动的目录
    const { initial } = prepareMoveContext(['photos/vacation'], 'photos')
    expect(initial).toBe('photos')
  })

  it('blocked 命中被移动项自身与其全部后代，但不命中兄弟目录', () => {
    const { blocked } = prepareMoveContext(['a/b'], 'a')
    expect(blocked('a/b')).toBe(true)          // 自身
    expect(blocked('a/b/c')).toBe(true)        // 后代
    expect(blocked('a/b/c/d.jpg')).toBe(true)  // 更深后代
    expect(blocked('a')).toBe(false)           // 祖先可选
    expect(blocked('a/bb')).toBe(false)        // 前缀相近的兄弟不算
  })

  it('fallbacks 不含 initial 且不含被 blocked 的候选', () => {
    setLastMoveTarget('a/b')                    // 正是要移动的目录 → 被 blocked
    const { initial, fallbacks } = prepareMoveContext(['a/b'], 'a/b')
    // initial 降级：currentDir 也被 blocked → ''
    expect(initial).toBe('')
    // fallbacks 里不应出现被 blocked 的 'a/b'
    expect(fallbacks).not.toContain('a/b')
  })

  it('移动文件（非目录）时不会被 block，任何目录都可作目标', () => {
    const { blocked } = prepareMoveContext(['a/x.jpg'], 'a')
    expect(blocked('a')).toBe(false)
    expect(blocked('a/b')).toBe(false)
  })
})

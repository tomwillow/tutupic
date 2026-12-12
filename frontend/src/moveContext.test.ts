import { describe, it, expect, beforeEach } from 'vitest'
import { prepareMoveContext, setLastMoveTarget } from './composables/useAssetActions'

// 会话记忆是模块级 ref，每个用例前清空，避免串味。
beforeEach(() => setLastMoveTarget(''))

describe('prepareMoveContext', () => {
  it('无会话记忆时，默认定位当前目录', () => {
    const { initial } = prepareMoveContext('a/b')
    expect(initial).toBe('a/b')
  })

  it('有会话记忆时优先上次成功目标', () => {
    setLastMoveTarget('old/target')
    const { initial } = prepareMoveContext('a/b')
    expect(initial).toBe('old/target')
  })

  it('上次目标恰好是被移动目录自身时也照常用它，不再降级（Q1=C：非法留给后端报错）', () => {
    setLastMoveTarget('photos/vacation')
    const { initial } = prepareMoveContext('photos')
    expect(initial).toBe('photos/vacation')
  })

  it('fallbacks 是当前目录与根，且不含 initial', () => {
    setLastMoveTarget('a/b')
    const { initial, fallbacks } = prepareMoveContext('a')
    expect(initial).toBe('a/b')
    expect(fallbacks).toContain('a')
    expect(fallbacks).toContain('')
    expect(fallbacks).not.toContain('a/b')
  })

  it('当前目录即 initial 时，fallbacks 只剩根', () => {
    const { initial, fallbacks } = prepareMoveContext('a')
    expect(initial).toBe('a')
    expect(fallbacks).toEqual([''])
  })

  it('不返回 blocked（前端不再拦截目标，全部交后端校验）', () => {
    const ctx: any = prepareMoveContext('a')
    expect(ctx.blocked).toBeUndefined()
  })
})

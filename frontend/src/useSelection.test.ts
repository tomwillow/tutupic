import { describe, it, expect, vi } from 'vitest'
import { useSelection } from './composables/useSelection'

function makeSel() {
  return useSelection({
    getAllPaths: () => [],
    getTotal: () => 0,
    onChange: () => {},
  })
}

function mockPointer(coarse: boolean) {
  vi.stubGlobal('window', {
    matchMedia: (q: string) => ({ matches: coarse && q === '(pointer: coarse)' }),
  })
}

describe('onContextMenu 平台分流', () => {
  it('触屏（pointer: coarse）拦截原生长按菜单', () => {
    mockPointer(true)
    const sel = makeSel()
    const e = { preventDefault: vi.fn() } as unknown as MouseEvent
    sel.onContextMenu(e)
    expect(e.preventDefault).toHaveBeenCalledTimes(1)
  })

  it('PC（pointer: fine）保留右键，不拦截', () => {
    mockPointer(false)
    const sel = makeSel()
    const e = { preventDefault: vi.fn() } as unknown as MouseEvent
    sel.onContextMenu(e)
    expect(e.preventDefault).not.toHaveBeenCalled()
  })

  it('每次调用动态读 matchMedia，不缓存', () => {
    let coarse = false
    vi.stubGlobal('window', {
      matchMedia: (q: string) => ({ matches: coarse && q === '(pointer: coarse)' }),
    })
    const sel = makeSel()
    const e1 = { preventDefault: vi.fn() } as unknown as MouseEvent
    sel.onContextMenu(e1)
    expect(e1.preventDefault).not.toHaveBeenCalled()

    coarse = true // 模拟 DevTools 切到设备模拟
    const e2 = { preventDefault: vi.fn() } as unknown as MouseEvent
    sel.onContextMenu(e2)
    expect(e2.preventDefault).toHaveBeenCalledTimes(1)
  })
})

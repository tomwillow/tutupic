// 目录数据源回归测试：删除/移动后必须从「渲染源」本身剔除，而不是只改副本。
import { describe, it, expect, vi, beforeEach } from 'vitest'

vi.mock('./api', () => ({
  api: {
    files: vi.fn(),
    promoteTasks: vi.fn(() => Promise.resolve({ promoted: 0 })),
  },
}))

import { api } from './api'
import { useDirList } from './composables/useDirList'

const filesMock = api.files as unknown as ReturnType<typeof vi.fn>
const promoteMock = api.promoteTasks as unknown as ReturnType<typeof vi.fn>

function dirResp(dirs: any[] = [], files: any[] = []) {
  return Promise.resolve({ path: '', dirs, files })
}

beforeEach(() => {
  filesMock.mockReset()
  promoteMock.mockClear()
})

describe('useDirList.load', () => {
  it('回填 dirs/files 并回调 onLoaded，首屏媒体缩略图插队', async () => {
    const loaded = vi.fn()
    filesMock.mockReturnValue(dirResp(
      [{ name: 'sub', path: '/sub' }],
      [{ name: 'a.jpg', path: '/a.jpg', is_media: true }, { name: 'b.txt', path: '/b.txt', is_media: false }],
    ))
    const list = useDirList({ onLoaded: loaded })
    await list.load('/')

    expect(filesMock).toHaveBeenCalledWith('/')
    expect(list.path.value).toBe('/')
    expect(list.dirs.value.map(d => d.path)).toEqual(['/sub'])
    expect(list.total.value).toBe(3)
    expect(loaded).toHaveBeenCalledTimes(1)
    expect(promoteMock).toHaveBeenCalledWith(['/a.jpg'])   // 只给媒体插队
  })

  it('后端返回 null 字段时按空数组兜底', async () => {
    filesMock.mockReturnValue(Promise.resolve({ path: '/', dirs: null, files: null }))
    const list = useDirList()
    await list.load('/')
    expect(list.dirs.value).toEqual([])
    expect(list.files.value).toEqual([])
    expect(list.total.value).toBe(0)
  })

  it('target 失效时按 fallbacks 降级，并回调 onDegraded', async () => {
    const degraded = vi.fn()
    filesMock
      .mockReturnValueOnce(Promise.reject(new Error('404')))
      .mockReturnValueOnce(dirResp([], [{ name: 'x.jpg', path: '/safe/x.jpg', is_media: true }]))
    const list = useDirList({ onDegraded: degraded })
    await list.load('/gone', ['/safe'])

    expect(list.path.value).toBe('/safe')
    expect(list.files.value.map(f => f.path)).toEqual(['/safe/x.jpg'])
    expect(degraded).toHaveBeenCalledWith('/safe')
  })

  it('候选全失效：清空列表，path 停在 target', async () => {
    filesMock.mockReturnValue(Promise.reject(new Error('404')))
    const list = useDirList()
    await list.load('/gone', ['/also-gone'])
    expect(list.path.value).toBe('/gone')
    expect(list.total.value).toBe(0)
  })

  it('并发加载：先发后到的过期响应被丢弃', async () => {
    let resolveA: any
    let resolveB: any
    filesMock
      .mockReturnValueOnce(new Promise(r => { resolveA = r }))
      .mockReturnValueOnce(new Promise(r => { resolveB = r }))
    const list = useDirList()
    const pA = list.load('/a')
    const pB = list.load('/b')

    resolveB({ path: '/b', dirs: [], files: [{ name: 'b.jpg', path: '/b/b.jpg', is_media: true }] })
    await pB
    resolveA({ path: '/a', dirs: [], files: [{ name: 'a.jpg', path: '/a/a.jpg', is_media: true }] })
    await pA

    expect(list.path.value).toBe('/b')
    expect(list.files.value.map(f => f.path)).toEqual(['/b/b.jpg'])
    expect(list.loading.value).toBe(false)
  })
})

describe('useDirList.removePaths', () => {
  it('从数据源本身剔除文件行（渲染源同步，不是改副本）', async () => {
    filesMock.mockReturnValue(dirResp([], [
      { name: 'a.jpg', path: '/a.jpg', is_media: true },
      { name: 'b.jpg', path: '/b.jpg', is_media: true },
      { name: 'c.jpg', path: '/c.jpg', is_media: true },
    ]))
    const list = useDirList({ promoteCount: 0 })
    await list.load('/')
    const before = list.files.value

    list.removePaths(['/a.jpg', '/c.jpg'])

    expect(list.files.value.map(f => f.path)).toEqual(['/b.jpg'])
    expect(list.files.value).not.toBe(before)   // 新数组 → v-for 必然重渲染
    expect(list.total.value).toBe(1)
    expect(list.allPaths.value).toEqual(['/b.jpg'])
  })

  it('目录行同样被剔除，total 与 allPaths 一起收敛', async () => {
    filesMock.mockReturnValue(dirResp(
      [{ name: 'sub', path: '/sub' }, { name: 'keep', path: '/keep' }],
      [{ name: 'a.jpg', path: '/a.jpg', is_media: true }],
    ))
    const list = useDirList({ promoteCount: 0 })
    await list.load('/')

    list.removePaths(['/sub', '/a.jpg'])

    expect(list.dirs.value.map(d => d.path)).toEqual(['/keep'])
    expect(list.files.value).toEqual([])
    expect(list.total.value).toBe(1)
    expect(list.allPaths.value).toEqual(['/keep'])
  })

  it('空数组是 no-op，不产生新引用', async () => {
    filesMock.mockReturnValue(dirResp([], [{ name: 'a.jpg', path: '/a.jpg', is_media: true }]))
    const list = useDirList({ promoteCount: 0 })
    await list.load('/')
    const before = list.files.value
    list.removePaths([])
    expect(list.files.value).toBe(before)
  })
})

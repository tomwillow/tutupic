import { describe, it, expect } from 'vitest'
import {
  resolveSwipe, isTap, groupByDate, parseState, buildQuery, defaultState, visibleRange,
  trackTransform, loadScrollTop, shouldQueueReload, canLoadMore, overscrollReveal, isAtBottom,
  settleSwipe, centerSlideIndex, trackTransition, COMMIT_FREEZE_FRAMES,
  buildCategoryOptions,
  buildBreadcrumbs, normalizeSelection, toggleAllSelected, filterMoveTargets,
  parentDir, isNoOpMove, partitionNoOp, pageBatches, estimateEtaMs,
  originalBarState, originalBarText, derivedFormat,
  type ViewState,
} from './logic'

describe('resolveSwipe', () => {
  it('左滑下一张，右滑上一张', () => {
    expect(resolveSwipe(-80, 5, 1)).toBe('next')
    expect(resolveSwipe(80, 5, 1)).toBe('prev')
  })
  it('位移不足不切', () => {
    expect(resolveSwipe(-30, 5, 1)).toBe('none')
    expect(resolveSwipe(0, 0, 1)).toBe('none')
  })
  it('垂直为主不切', () => {
    expect(resolveSwipe(-60, 80, 1)).toBe('none')
  })
  it('放大态不切', () => {
    expect(resolveSwipe(-100, 0, 2)).toBe('none')
  })
  it('自定义阈值', () => {
    expect(resolveSwipe(-40, 0, 1, 30)).toBe('next')
    expect(resolveSwipe(-40, 0, 1, 50)).toBe('none')
  })
})

describe('isTap', () => {
  it('短距短时是单击', () => {
    expect(isTap(3, 4, 120)).toBe(true)
  })
  it('拖动不是单击', () => {
    expect(isTap(30, 0, 120)).toBe(false)
    expect(isTap(3, 40, 120)).toBe(false)
  })
  it('长按不是单击', () => {
    expect(isTap(3, 4, 500)).toBe(false)
  })
})

describe('groupByDate', () => {
  it('按本地日期分组', () => {
    // 2024-01-02 10:00 UTC 和 2024-01-02 11:00 UTC → 同一天（UTC 环境下）
    const items = [
      { taken_at: 1704189600, name: 'a' },
      { taken_at: 1704193200, name: 'b' },
      { taken_at: 0, name: 'epoch' },
    ]
    const groups = groupByDate(items)
    expect(groups.length).toBeGreaterThanOrEqual(2)
    const a = groups.find(g => g.list.some(x => x.name === 'a'))!
    const b = groups.find(g => g.list.some(x => x.name === 'b'))!
    expect(a.date).toBe(b.date) // 同一天同组
    expect(a.list.length).toBe(2)
  })
  it('空数组返回空', () => {
    expect(groupByDate([])).toEqual([])
  })
})

describe('URL state', () => {
  it('解析缺省', () => {
    expect(parseState('')).toEqual(defaultState)
  })
  it('解析完整', () => {
    const s = parseState('?tab=file&cat=2026&dir=a%2Fb&view=x.jpg&upload=1&trash=1')
    expect(s.tab).toBe('file')
    expect(s.category).toBe('2026')
    expect(s.dir).toBe('a/b')
    expect(s.view).toBe('x.jpg')
    expect(s.upload).toBe(true)
    expect(s.trash).toBe(true)
  })
  it('非法 tab 回落 photo', () => {
    expect(parseState('?tab=hack').tab).toBe('photo')
  })
  it('序列化省略缺省', () => {
    expect(buildQuery(defaultState)).toBe('')
  })
  it('序列化往返一致', () => {
    const s: ViewState = { tab: 'file', category: '2026', dir: 'a/b', view: '', upload: false, trash: false }
    expect(parseState(buildQuery(s))).toEqual(s)
  })
  it('view 状态进入 URL', () => {
    const s: ViewState = { ...defaultState, view: '2016/x.jpg' }
    const q = buildQuery(s)
    expect(q).toContain('view=')
    expect(parseState(q).view).toBe('2016/x.jpg')
  })
  it('tasks 页可作为主内容 tab 往返', () => {
    const s: ViewState = { ...defaultState, tab: 'tasks' }
    expect(parseState(buildQuery(s))).toEqual(s)
    expect(parseState('?tab=tasks').tab).toBe('tasks')
  })
})

describe('visibleRange', () => {
  it('顶部范围含 buffer', () => {
    const r = visibleRange(0, 800, 100, 1000, 2)
    expect(r.start).toBe(0)
    expect(r.end).toBe(12) // 8 视口行 + 上下各 2 buffer
  })
  it('滚动中段窗口前移', () => {
    const r = visibleRange(5000, 800, 100, 1000, 2)
    expect(r.start).toBe(48)
    expect(r.end).toBe(60)
  })
  it('不超过总数', () => {
    const r = visibleRange(999999, 800, 100, 1000, 2)
    expect(r.end).toBe(1000)
    expect(r.start).toBeLessThanOrEqual(r.end)
  })
  it('空列表', () => {
    expect(visibleRange(0, 800, 100, 0)).toEqual({ start: 0, end: 0 })
  })
})

// === 回归测试：修复前应先 FAIL，修复后 PASS ===

describe('trackTransform（BUG1：图片点进去空白）', () => {
  it('当前图恒在中间，基准偏移固定 -100%，与列表 idx 无关', () => {
    // DSCF0091 位于 index=3。修复前的 -idx*100% 会得到 -300%，轨道只有 3 张 → 空白
    for (const idx of [0, 1, 3, 5, 100]) {
      const s = trackTransform(idx, 0, false)
      expect(s.transform, `idx=${idx}`).toBe('translateX(calc(-100% + 0px))')
    }
  })
  it('跟手位移叠加到 -100% 基准，拖动时无过渡', () => {
    const s = trackTransform(3, 45, true)
    expect(s.transform).toBe('translateX(calc(-100% + 45px))')
    expect(s.transition).toBe('none')
  })
  it('松手后恢复过渡', () => {
    expect(trackTransform(3, 0, false).transition).toContain('transform')
  })
})

describe('loadScrollTop（BUG2：自动加载失效）', () => {
  it('增量加载保持当前滚动位置，不回顶', () => {
    expect(loadScrollTop(false, 3200)).toBe(3200)
  })
  it('仅重置加载回顶', () => {
    expect(loadScrollTop(true, 3200)).toBe(0)
  })
})

describe('shouldQueueReload（BUG3：切换分类被吞）', () => {
  it('加载中切换分类需排队重载', () => {
    expect(shouldQueueReload(true, true)).toBe(true)
  })
  it('加载中的增量加载不需排队重载', () => {
    expect(shouldQueueReload(true, false)).toBe(false)
  })
  it('空闲时切换分类立即执行，无需排队', () => {
    expect(shouldQueueReload(false, true)).toBe(false)
  })
})

describe('canLoadMore', () => {
  it('有更多且空闲时可加载', () => {
    expect(canLoadMore(300, 1000, false)).toBe(true)
  })
  it('加载中或已到底不可加载', () => {
    expect(canLoadMore(300, 1000, true)).toBe(false)
    expect(canLoadMore(1000, 1000, false)).toBe(false)
  })
})

describe('overscrollReveal（BUG4：触底拖拽条）', () => {
  it('向下拖不露出', () => {
    expect(overscrollReveal(100, 200)).toBe(0)
  })
  it('向上拖露出，随位移增长并受 max 限制', () => {
    expect(overscrollReveal(200, 160)).toBe(40)
    expect(overscrollReveal(200, 50, 72)).toBe(72)
  })
})

describe('isAtBottom（触底判定）', () => {
  it('未到底返回 false', () => {
    expect(isAtBottom(0, 800, 3000)).toBe(false)
  })
  it('到底返回 true（含容差）', () => {
    expect(isAtBottom(2200, 800, 3000)).toBe(true) // 正好
    expect(isAtBottom(2198, 800, 3000)).toBe(true) // 容差内
  })
})

describe('翻页吸附动画（swipe settle）', () => {
  it('下一张：动画把 next 推到主图位，之后提交 +1', () => {
    const s = settleSwipe('next', 5, 10, 400)
    expect(s).toEqual({ targetDragX: -400, commitDelta: 1 })
  })
  it('上一张：动画把 prev 拉到主图位，之后提交 -1', () => {
    const s = settleSwipe('prev', 5, 10, 400)
    expect(s).toEqual({ targetDragX: 400, commitDelta: -1 })
  })
  it('不切图：留在原位', () => {
    expect(settleSwipe('none', 5, 10, 400)).toEqual({ targetDragX: 0, commitDelta: 0 })
  })
  it('首尾边界不越界', () => {
    expect(settleSwipe('prev', 0, 10, 400).commitDelta).toBe(0)
    expect(settleSwipe('next', 9, 10, 400).commitDelta).toBe(0)
  })
  it('视觉连续性：动画末端居中的图 == 提交后居中的图（不闪现的核心断言）', () => {
    for (const [swipe, delta] of [['next', 1], ['prev', -1]] as const) {
      const s = settleSwipe(swipe, 5, 10, 400)
      // 动画阶段：旧 idx + 目标位移，主图位显示哪张
      const atEnd = centerSlideIndex(5, s.targetDragX, 400)
      // 提交阶段：新 idx + dragX 归零（无过渡），主图位显示哪张
      const afterCommit = centerSlideIndex(5 + s.commitDelta, 0, 400)
      expect(atEnd).toBe(afterCommit)
      expect(atEnd).toBe(5 + delta) // 且正是目标那张
    }
  })
  it('centerSlideIndex 对超出一屏的位移按整页计算', () => {
    expect(centerSlideIndex(5, -800, 400)).toBe(7)
    expect(centerSlideIndex(5, 400, 400)).toBe(4)
  })
})

describe('翻页提交时不透明度过渡钳制（防二次跳变）', () => {
  it('commit 复位帧必须关闭过渡（否则 dragX 复位会再播一次动画）', () => {
    expect(trackTransition(false, true)).toBe('none')  // dragging=false 但 committing=true
    expect(trackTransition(true, false)).toBe('none')  // 跟手中
    expect(trackTransition(false, false)).toBe('transform 0.25s ease') // 平时有动画
  })
  it('提交后需跨至少 2 个渲染帧再恢复过渡，不能用 nextTick 同帧恢复', () => {
    expect(COMMIT_FREEZE_FRAMES).toBeGreaterThanOrEqual(2)
  })
})

describe('buildCategoryOptions：照片视图层级下拉', () => {
  it('根目录（全部）只有「全部」+ 顶层子目录，不显示「当前目录」', () => {
    expect(buildCategoryOptions('全部', [
      { name: '旅行', path: '旅行' },
      { name: '家人', path: '家人' },
    ])).toEqual([
      { value: '全部', label: '全部' },
      { value: '旅行', label: '- 旅行' },
      { value: '家人', label: '- 家人' },
    ])
  })
  it('非根目录：全部 → 当前目录 → 直接子目录，子目录 value 用完整路径', () => {
    expect(buildCategoryOptions('旅行/2023', [
      { name: '东京', path: '旅行/2023/东京' },
      { name: '京都', path: '旅行/2023/京都' },
    ])).toEqual([
      { value: '全部', label: '全部' },
      { value: '旅行/2023', label: '当前目录' },
      { value: '旅行/2023/东京', label: '- 东京' },
      { value: '旅行/2023/京都', label: '- 京都' },
    ])
  })
  it('非根但无子目录时仍保留「全部 + 当前目录」', () => {
    expect(buildCategoryOptions('空目录', [])).toEqual([
      { value: '全部', label: '全部' },
      { value: '空目录', label: '当前目录' },
    ])
  })
})

describe('面包屑分段（全路径）', () => {
  it('根路径只有一级 /', () => {
    expect(buildBreadcrumbs('')).toEqual([{ name: '/', path: '' }])
  })
  it('多级路径逐级累积 path', () => {
    expect(buildBreadcrumbs('旅行/2023/东京')).toEqual([
      { name: '/', path: '' },
      { name: '旅行', path: '旅行' },
      { name: '2023', path: '旅行/2023' },
      { name: '东京', path: '旅行/2023/东京' },
    ])
  })
  it('容忍首尾与连续斜杠', () => {
    expect(buildBreadcrumbs('/a//b/')).toEqual([
      { name: '/', path: '' },
      { name: 'a', path: 'a' },
      { name: 'b', path: 'a/b' },
    ])
  })
})

describe('normalizeSelection：剔除被选目录的后代', () => {
  it('目录与后代同选时只留目录', () => {
    expect(normalizeSelection(['a', 'a/b.jpg', 'a/sub/c.jpg'])).toEqual(['a'])
  })
  it('不含后代时原样保留', () => {
    expect(normalizeSelection(['a/b.jpg', 'c/d.jpg'])).toEqual(['a/b.jpg', 'c/d.jpg'])
  })
  it('多个祖先各自生效', () => {
    expect(normalizeSelection(['a', 'a/x', 'b', 'b/y', 'c'])).toEqual(['a', 'b', 'c'])
  })
  it('空集与顺序无关', () => {
    expect(normalizeSelection([])).toEqual([])
    expect(normalizeSelection(['a/b', 'a'])).toEqual(['a'])
  })
  it('仅前缀相同但不构成父子（a 与 ab）不误删', () => {
    expect(normalizeSelection(['a', 'ab', 'abc/x']).sort()).toEqual(['a', 'ab', 'abc/x'])
  })
})

describe('toggleAllSelected：全选 / 取消全选', () => {
  it('未全选 → 全选', () => {
    expect(toggleAllSelected(['a', 'b', 'c'], 2)).toEqual(['a', 'b', 'c'])
  })
  it('已全选 → 清空', () => {
    expect(toggleAllSelected(['a', 'b'], 2)).toEqual([])
  })
  it('空列表 → 空', () => {
    expect(toggleAllSelected([], 0)).toEqual([])
  })
})

describe('filterMoveTargets：移动目标过滤自身及后代', () => {
  it('剔除自身与后代，保留兄弟与祖先', () => {
    const dirs = ['', 'a', 'a/sub', 'a/sub/deep', 'a/sibling', 'b', 'b/x']
    expect(filterMoveTargets(dirs, ['a/sub'])).toEqual(['', 'a', 'a/sibling', 'b', 'b/x'])
  })
  it('多个选中目录各自的树都被剔除', () => {
    expect(filterMoveTargets(['', 'a', 'a/x', 'b', 'b/y', 'c'], ['a', 'b'])).toEqual(['', 'c'])
  })
  it('未选目录时原样返回', () => {
    expect(filterMoveTargets(['', 'a', 'b'], [])).toEqual(['', 'a', 'b'])
  })
})

describe('parentDir / isNoOpMove：同源移动判定', () => {
  it('父目录提取：多级 / 根级 / 无斜杠', () => {
    expect(parentDir('a/b/c.jpg')).toBe('a/b')
    expect(parentDir('c.jpg')).toBe('')
    expect(parentDir('旅行/2023/东京/a.jpg')).toBe('旅行/2023/东京')
  })
  it('同源 = no-op，跨源不是', () => {
    expect(isNoOpMove('a/b.jpg', 'a')).toBe(true)
    expect(isNoOpMove('b.jpg', '')).toBe(true)
    expect(isNoOpMove('a/b.jpg', 'c')).toBe(false)
    expect(isNoOpMove('a/b.jpg', '')).toBe(false)
  })
})

describe('partitionNoOp：按 no-op 切分', () => {
  it('同源项进 noOp，跨源进 toMove', () => {
    const r = partitionNoOp(['a/1.jpg', 'a/2.jpg', 'b/3.jpg', 'root.jpg'], 'a')
    expect(r.noOp).toEqual(['a/1.jpg', 'a/2.jpg'])
    expect(r.toMove).toEqual(['b/3.jpg', 'root.jpg'])
  })
  it('全部同源时 toMove 为空', () => {
    const r = partitionNoOp(['a/1.jpg', 'a/2.jpg'], 'a')
    expect(r.toMove).toEqual([])
    expect(r.noOp.length).toBe(2)
  })
})

describe('pageBatches：全选分批加载', () => {
  it('整除时按整页切', () => {
    expect(pageBatches(600, 300)).toEqual([
      { offset: 0, limit: 300 }, { offset: 300, limit: 300 },
    ])
  })
  it('尾批不足一页', () => {
    expect(pageBatches(750, 300)).toEqual([
      { offset: 0, limit: 300 }, { offset: 300, limit: 300 }, { offset: 600, limit: 150 },
    ])
  })
  it('总数不足一页 / 为 0', () => {
    expect(pageBatches(120, 300)).toEqual([{ offset: 0, limit: 120 }])
    expect(pageBatches(0, 300)).toEqual([])
  })
})

describe('estimateEtaMs：全选进度预估', () => {
  it('线性外推：300 项用 3s，剩 300 → 约 3s', () => {
    expect(estimateEtaMs(3000, 300, 600)).toBe(3000)
  })
  it('完成过半 → 剩余时间减半', () => {
    expect(estimateEtaMs(3000, 450, 600)).toBe(1000)
  })
  it('未完成 / 无耗时返回 0，调用方显示计算中', () => {
    expect(estimateEtaMs(3000, 0, 600)).toBe(0)
    expect(estimateEtaMs(0, 300, 600)).toBe(0)
    expect(estimateEtaMs(3000, 600, 600)).toBe(0)
  })
})

describe('原图状态横条', () => {
  const base = {
    path: 'a.jpg', mediaType: 'image', isCurrent: true, editing: false,
    tier0Loaded: false, tier0Loading: false,
  }

  it('JPG 未加载原图：提示放大查看原图', () => {
    expect(originalBarState(base)).toBe('zoom')
  })

  it('原图加载中：显示正在加载原图', () => {
    expect(originalBarState({ ...base, tier0Loading: true })).toBe('loading')
  })

  it('JPG 原图已显示：隐藏横条', () => {
    expect(originalBarState({ ...base, tier0Loaded: true })).toBe('hidden')
  })

  it('HEIC 未加载原图：同样提示放大查看原图', () => {
    expect(originalBarState({ ...base, path: 'a.HEIC' })).toBe('zoom')
  })

  it('HEIC 全尺寸派生图已显示：格式提示', () => {
    expect(originalBarState({ ...base, path: 'a.HEIC', tier0Loaded: true })).toBe('derived')
  })

  it('HEIF / CR2 派生图已显示：格式提示', () => {
    expect(originalBarState({ ...base, path: 'a.heif', tier0Loaded: true })).toBe('derived')
    expect(originalBarState({ ...base, path: 'a.CR2', tier0Loaded: true })).toBe('derived')
  })

  it('视频、非当前项、编辑态：隐藏横条', () => {
    expect(originalBarState({ ...base, mediaType: 'video' })).toBe('hidden')
    expect(originalBarState({ ...base, isCurrent: false })).toBe('hidden')
    expect(originalBarState({ ...base, editing: true })).toBe('hidden')
  })

  it('格式名按实际扩展名大写', () => {
    expect(derivedFormat('a.HEIC')).toBe('HEIC')
    expect(derivedFormat('a.heif')).toBe('HEIF')
    expect(derivedFormat('a.CR2')).toBe('CR2')
    expect(derivedFormat('a.jpg')).toBe('JPG')
    expect(derivedFormat('noext')).toBe('')
  })

  it('文案四态', () => {
    expect(originalBarText('hidden', 'a.jpg')).toBe('')
    expect(originalBarText('zoom', 'a.jpg')).toBe('放大查看原图')
    expect(originalBarText('loading', 'a.jpg')).toBe('正在加载原图…')
    expect(originalBarText('derived', 'a.HEIC')).toBe('由于格式(HEIC)原因无法直接加载原图')
    expect(originalBarText('derived', 'a.cr2')).toBe('由于格式(CR2)原因无法直接加载原图')
  })
})

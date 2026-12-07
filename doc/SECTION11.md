
---

## 11. 二次回归修复（2026-12-07，TDD：先 FAIL 后 PASS）

对第 10 节 E1/E2/E5 的回归与体验补强。每项先写测试复现、确认 FAIL，再修复至 PASS。

| # | 现象 | 根因 | 修复 |
|---|---|---|---|
| E6 | 部分图片点进去全空白（如 `DSCF0091.jpg`，位于时间线 index=3） | `Viewer.vue` 三图轨道位移写成 `translateX(-idx*100%)`；轨道只有 prev/current/next 三张，idx=3 时偏移到 `-300%` 越过轨道末尾 → 空白。只有 idx=1 恰好正确 | 轨道基准偏移恒为 `-100%`（current 永远在中间那张），手指位移叠加其上；抽成纯函数 `trackTransform(idx,dragX,dragging)`，与 idx 解耦 |
| E7 | 首页看到部分图片后，继续滚动再无新内容加载 | ①`load()` 无论 reset 与否都把 `scrollTop` 归零，增量加载后跳回顶部；②JS 窗口裁剪（ROW_H=120 按「项」当「行」算）只渲染约 23 项，容器高度不足以让哨兵再次进入视口 | 去掉 JS 窗口裁剪，全部已加载项入 DOM、靠图片 `loading=lazy` 控制成本；`loadScrollTop(reset,cur)` 仅在 reset 时回顶；`canLoadMore()` 守卫。滚动宿主 `.main` + IntersectionObserver 哨兵自动续页 |
| E8 | 切「全部」→「2015」缩略图插队看不到生效 | 后端 promote 链路实测正常（对照实验：promoted 组先出图、control 组为 0）；真实原因是 `load()` 的 `if(loading) return` 守卫把加载中的分类切换直接吞掉，导致切到 2015 后没有重新取数、也没有发起 promote | `shouldQueueReload(loading,reset)`：加载中遇到 reset（切分类/目录）就置 `pendingReload`，本次结束后 `queueMicrotask` 立即重载；增量的 loadMore 不排队 |
| E9 | 触底后希望能再拖出一条「已到底」分割条 | 新增需求 | `.main` 触底（`isAtBottom`）后继续上拖，`overscrollReveal()` 算出 0..72px 露出高度，渲染带「已到底 · 共 N 张」文字的分割条；松手回弹。触屏 + 鼠标拖拽均支持，拖动中禁用过渡以跟手 |

**测试**：`frontend/src/logic.test.ts` 由 20 例增至 34 例，新增 `trackTransform`（任意 idx 基准恒 `-100%`、DSCF0091 的 idx=3 用例）、`loadScrollTop`、`shouldQueueReload`、`canLoadMore`、`overscrollReveal`、`isAtBottom`。**修复前先确认 FAIL（4 例红），修复后 34 例全绿；`npm run build` 通过；后端 `go test ./...` 通过。** 已重新构建镜像并部署，`http://192.168.2.6:1025` 健康检查正常。

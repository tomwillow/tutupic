// 按 path 的图片内容版本号。
// 编辑旋转保存后 bump 对应 path 的版本，所有缩略图/原图 URL 都带上它，
// 让浏览器把编辑前后当成不同 URL，不再复用缓存里旧方向的位图。
//
// 关键：必须是模块级状态，不能放在 Viewer 组件内部。
// 查看器关闭重开、目录退出重进时组件会销毁重建，局部 ref 会归零 →
// URL 退回 v=0 → 命中编辑前缓存的旧缩略图（表现为"保存后缩略图没转，放大才转"）。
//
// 用 reactive(Map)：按 key 收集依赖——bump 某 path 时，所有渲染过该 path 缩略图 URL
// 的组件（目录、照片流、查看器）会重新渲染，把 URL 刷成新版本号。
import { reactive } from 'vue'

const versions = reactive(new Map<string, number>())

/** 取某 path 的当前版本号，未编辑过为 0。 */
export function versionOf(path: string): number {
  return versions.get(path) ?? 0
}

/** 递增某 path 的版本号并返回新值。 */
export function bumpVersion(path: string): number {
  const v = versionOf(path) + 1
  versions.set(path, v)
  return v
}

/** 清空版本（仅供测试隔离使用）。 */
export function resetVersions(): void {
  versions.clear()
}

/** 目录/网格缩略图 URL（带内容版本号）。 */
export function thumbUrl(path: string, size: number): string {
  return `/api/thumb?path=${encodeURIComponent(path)}&size=${size}&v=${versionOf(path)}`
}

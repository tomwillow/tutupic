// 单层目录数据源：逐层 api.files 加载 + 就地移除。
// 文件视图 / 移动对话框共用；DirBrowser 只负责渲染，数据所有权在消费方（唯一数据源）。
// 与照片视图 Timeline.items 同构：渲染源 === 数据源，删除/移动后直接过滤本数组。
import { ref, computed } from 'vue'
import { api } from '../api'

export type DirEntry = { name: string; path: string }

export interface DirListOptions {
  /** 每次加载完成（含降级/全失败）后回调：父级清选择集、同步 URL 等 */
  onLoaded?: (p: { dirs: DirEntry[]; files: any[]; path: string }) => void
  /** target 失效降级到 fallback 时回调（父级同步 URL / 目标目录） */
  onDegraded?: (p: string) => void
  /** 首屏缩略图插队条数，0 关闭（默认 60） */
  promoteCount?: number
}

export function useDirList(opts: DirListOptions = {}) {
  const path = ref('')
  const dirs = ref<DirEntry[]>([])
  const files = ref<any[]>([])
  const loading = ref(false)
  // 加载序号：快速连点目录时丢弃过期响应，避免旧结果覆盖新目录
  let seq = 0

  const total = computed(() => dirs.value.length + files.value.length)
  const allPaths = computed(() => [...dirs.value.map(d => d.path), ...files.value.map(f => f.path)])

  /**
   * 加载单层目录。target 失效（404）时按 fallbacks 依次降级；
   * 全失败则停在 target 且列表为空（面包屑仍可显示当前位置）。
   */
  async function load(target: string, fallbacks: string[] = []) {
    const my = ++seq
    path.value = target
    loading.value = true
    try {
      for (const p of [target, ...fallbacks]) {
        try {
          const r = await api.files(p)
          if (my !== seq) return
          dirs.value = r.dirs ?? []
          files.value = r.files ?? []
          path.value = p
          // 首屏插队：当前目录媒体缩略图优先生成（失败不影响浏览）
          const n = opts.promoteCount ?? 60
          const mediaPaths = n > 0 ? files.value.filter(x => x.is_media).slice(0, n).map(x => x.path) : []
          if (mediaPaths.length) api.promoteTasks(mediaPaths).catch(() => {})
          if (p !== target) opts.onDegraded?.(p)
          opts.onLoaded?.({ dirs: dirs.value, files: files.value, path: p })
          return
        } catch (_) { /* 该候选目录不存在，试下一个 */ }
      }
      if (my !== seq) return
      dirs.value = []
      files.value = []
      opts.onLoaded?.({ dirs: [], files: [], path: target })
    } finally {
      if (my === seq) loading.value = false
    }
  }

  /** 就地移除已删除/已搬走的项：过滤数据源本身，渲染立即跟随（不再维护副本）。 */
  function removePaths(paths: string[]) {
    if (!paths.length) return
    const gone = new Set(paths)
    files.value = files.value.filter(f => !gone.has(f.path))
    dirs.value = dirs.value.filter(d => !gone.has(d.path))
  }

  return { path, dirs, files, loading, total, allPaths, load, removePaths }
}

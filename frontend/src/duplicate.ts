// 重复文件清理：类型与纯逻辑（组件只负责渲染与交互）。

export type DuplicateKeepPolicy = 'original' | 'other'

export interface DuplicateItem {
  path: string
  size: number
  thumb_url: string
  selected: boolean // 是否属于「原选中文件」
  mtime: number
}

export interface DuplicateGroup {
  hash: string
  has_other: boolean
  items: DuplicateItem[]
}

export type DuplicateTaskStatus = 'queued' | 'running' | 'done' | 'cancelled'

export interface DuplicateProgress {
  scan_id: string
  status: DuplicateTaskStatus
  total: number
  processed: number
  percent: number
  speed: number
  elapsed: number
  eta: number
  skipped: number
  groups: DuplicateGroup[]
}

/** 统一删除接口 /api/delete 的响应，也是重复清理页的汇总结构。 */
export interface DeleteOutcome {
  moved_to_trash: number
  succeeded: number
  failed: number
  failed_paths: string[]
}

export type DuplicateCleanResult = DeleteOutcome

/** 每组按自然顺序取第一个符合条件的文件；单边组（无其他位置）回退到第一个原选中。 */
export function defaultKeepPath(group: DuplicateGroup, policy: DuplicateKeepPolicy): string | null {
  const wantSelected = policy === 'original'
  const hit = group.items.find(i => i.selected === wantSelected)
  return (hit ?? group.items[0])?.path ?? null
}

/** 顶部快捷策略：一键重设全部组的保留项（hash -> path）。 */
export function applyPolicyToGroups(
  groups: DuplicateGroup[], policy: DuplicateKeepPolicy,
): Record<string, string> {
  const out: Record<string, string> = {}
  for (const g of groups) {
    const p = defaultKeepPath(g, policy)
    if (p) out[g.hash] = p
  }
  return out
}

/** 按组顺序输出所有保留路径，供 /api/duplicates/clean 使用。 */
export function keepPathsFromSelection(
  groups: DuplicateGroup[], selection: Record<string, string>,
): string[] {
  const out: string[] = []
  for (const g of groups) {
    const p = selection[g.hash]
    if (p) out.push(p)
  }
  return out
}

export function isSingleSideGroup(g: DuplicateGroup): boolean {
  return !g.has_other
}

export function formatDuration(sec: number): string {
  const s = Math.max(0, Math.floor(sec || 0))
  const hh = Math.floor(s / 3600)
  const mm = Math.floor((s % 3600) / 60)
  const ss = s % 60
  const pad = (n: number) => String(n).padStart(2, '0')
  return hh > 0 ? `${hh}:${pad(mm)}:${pad(ss)}` : `${pad(mm)}:${pad(ss)}`
}

export function formatSpeed(filesPerSec: number): string {
  return `${(filesPerSec || 0).toFixed(1)} 项/秒`
}

export type ProgressFields = Pick<DuplicateProgress,
  'status' | 'total' | 'processed' | 'percent' | 'speed' | 'elapsed' | 'eta' | 'skipped'>

export function progressDisplay(p: ProgressFields) {
  return {
    countText: `${p.processed}/${p.total}`,
    percentText: `${Math.round(p.percent || 0)}%`,
    speedText: formatSpeed(p.speed),
    elapsedText: formatDuration(p.elapsed),
    etaText: p.status === 'running' ? formatDuration(p.eta) : '--:--',
    skippedText: `跳过 ${p.skipped || 0} 个`,
  }
}

/** 任务列表中的一条扫描任务摘要（不含完整分组，完整结果按需从 progress 拉取）。 */
export interface DuplicateTaskSummary extends ProgressFields {
  scan_id: string
  group_count: number
  sources: string[]
  created_at: number // unix ms
  finished_at: number // unix ms
  error: string
}

export function taskStatusText(t: DuplicateTaskSummary): string {
  switch (t.status) {
    case 'queued': return '排队中'
    case 'running': return `扫描中 ${Math.round(t.percent || 0)}%`
    case 'done': return t.group_count > 0 ? `已完成 · ${t.group_count} 组重复` : '已完成 · 无重复'
    case 'cancelled': return t.group_count > 0 ? `已中止 · ${t.group_count} 组重复` : '已中止 · 无重复'
  }
}

/** 任务来源摘要：单路径显示路径，多项显示「选中 N 项」。 */
export function sourceSummary(sources: string[]): string {
  if (!sources?.length) return '未知范围'
  if (sources.length === 1) return sources[0]
  return `选中 ${sources.length} 项`
}

export function cleanSummary(r: DuplicateCleanResult): string {
  return r.failed > 0
    ? `已移入回收站 ${r.moved_to_trash} 项，失败 ${r.failed} 项`
    : `已移入回收站 ${r.moved_to_trash} 项`
}

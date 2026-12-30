// 统一 API 封装。开发时 Vite 代理 /api 到服务器，生产同源。
import type { DeleteOutcome, DuplicateKeepPolicy, DuplicateProgress, DuplicateTaskSummary } from './duplicate'

const BASE = ''

export interface Asset {
  id: number
  path: string
  media_type: 'image' | 'video' | 'cr2'
  taken_at: number
  width: number
  height: number
  size: number
  thumb_url: string
  preview_url: string
}

async function req<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(BASE + path, init)
  if (!res.ok) {
    const msg = await res.text().catch(() => res.statusText)
    throw new Error(msg || res.statusText)
  }
  return res.json()
}

export const api = {
  categories: () => req<{ categories: string[] }>('/api/categories'),
  timeline: (category = '全部', limit = 300, offset = 0) =>
    req<{ items: Asset[]; total: number }>(`/api/timeline?category=${encodeURIComponent(category)}&limit=${limit}&offset=${offset}`),
  // dirs/files 标可选：后端历史 bug 可能返回 null，调用方需 ?? [] 防御
  files: (path = '') => req<{ path: string; dirs?: { name: string; path: string }[]; files?: any[] }>(`/api/files?path=${encodeURIComponent(path)}`),
  detail: (path: string) => req<any>(`/api/detail?path=${encodeURIComponent(path)}`),
  stats: () => req<Record<string, number>>('/api/stats'),
  settings: () => req<{ auto_exit_select_mode: boolean; duplicate_default_keep: DuplicateKeepPolicy }>('/api/settings'),
  setSettings: (patch: { auto_exit_select_mode?: boolean; duplicate_default_keep?: DuplicateKeepPolicy }) =>
    req<{ auto_exit_select_mode: boolean; duplicate_default_keep: DuplicateKeepPolicy }>('/api/settings', {
      method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(patch),
    }),
  promoteTasks: (paths: string[]) =>
    req<{ promoted: number }>('/api/tasks/promote', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ paths }) }),
  dirs: () => req<{ dirs: string[] }>('/api/dirs'),

  createDir: (parent: string, name: string) => {
    const fd = new FormData()
    fd.append('parent', parent)
    fd.append('name', name)
    return req<{ ok: boolean; path: string }>('/api/dirs', { method: 'POST', body: fd })
  },
  uploadCheck: (name: string, sha256: string, dir: string) => {
    const fd = new FormData()
    fd.append('name', name); fd.append('sha256', sha256); fd.append('dir', dir)
    return req<{ exists: boolean; uploaded_chunks: number }>('/api/upload/check', { method: 'POST', body: fd })
  },
  uploadChunk: (sha256: string, index: number, chunk: Blob) => {
    const fd = new FormData()
    fd.append('sha256', sha256); fd.append('index', String(index)); fd.append('chunk', chunk)
    return req<{ ok: boolean }>('/api/upload/chunk', { method: 'POST', body: fd })
  },
  uploadFinish: (name: string, sha256: string, total: number, dir: string) => {
    const fd = new FormData()
    fd.append('name', name); fd.append('sha256', sha256); fd.append('total', String(total)); fd.append('dir', dir)
    return req<{ ok: boolean; path: string; duplicate: boolean }>('/api/upload/finish', { method: 'POST', body: fd })
  },
  moveScan: (paths: string[], target: string) =>
    req<{ conflicts: any[]; ok_count: number }>('/api/move/scan', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ paths, target }) }),
  moveExecute: (paths: string[], target: string, conflict: string) =>
    req<{ moved: number; skipped: number; backed_up: number }>('/api/move/execute', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ paths, target, conflict }) }),
  renameExecute: (path: string, name: string) =>
    req<{ path: string; name: string; unchanged: boolean }>('/api/rename', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ path, name }) }),
  edit: (path: string, op: string) =>
    req<{ ok: boolean; op: string; width: number; height: number; taken_at: number }>('/api/edit', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ path, op }) }),
  affectCount: (paths: string[]) =>
    req<{ count: number; media: number; dirs: number; dir_names: string[] }>('/api/affect-count', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ paths }) }),
  deleteAssets: (paths: string[]) =>
    req<DeleteOutcome>('/api/delete', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ paths }) }),
  trash: () => req<{ items: any[] }>('/api/trash'),
  restore: (names: string[]) => req<{ restored: number; renamed: { from: string; to: string }[] }>('/api/trash/restore', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ names }) }),
  purge: () => req<{ purged: number }>('/api/trash/purge', { method: 'POST' }),

  duplicateScan: (paths: string[]) =>
    req<{ scan_id: string; total: number }>('/api/duplicates/scan', {
      method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ paths }),
    }),
  duplicateProgress: (scanId: string) =>
    req<DuplicateProgress>(`/api/duplicates/progress?scan_id=${encodeURIComponent(scanId)}`),
  duplicateCancel: (scanId: string) =>
    req<{ ok: boolean }>('/api/duplicates/cancel', {
      method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ scan_id: scanId }),
    }),
  duplicateTasks: () => req<{ tasks: DuplicateTaskSummary[] }>('/api/duplicates/tasks'),
  duplicateFinish: (scanId: string) =>
    req<{ ok: boolean }>('/api/duplicates/finish', {
      method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ scan_id: scanId }),
    }),
}

export function originalUrl(path: string) { return `/api/original?path=${encodeURIComponent(path)}` }
export function videoUrl(path: string) { return `/api/video?path=${encodeURIComponent(path)}` }
export function previewUrl(path: string) { return `/api/thumb?path=${encodeURIComponent(path)}&size=1024` }

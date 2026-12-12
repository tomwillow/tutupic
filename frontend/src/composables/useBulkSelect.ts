// 照片视图全选的批量加载状态机：进度 / 预估时间 / 中止 / 失败重试 / 续传。
// 纯状态逻辑放在这里，加载动作由视图注入（loadPage），便于把进度公式交给纯函数单测。
import { ref } from 'vue'
import type { Asset } from '../api'
import { estimateEtaMs } from '../logic'

export type BulkPhase = 'idle' | 'loading' | 'error' | 'done'

export interface BulkState {
  active: boolean        // 是否冻结 UI + 显示模态
  phase: BulkPhase
  loaded: number
  total: number
  etaMs: number
  errorMsg: string
}

export interface UseBulkOptions {
  threshold?: number
  pageSize?: number
}

export function useBulkSelect(opts: UseBulkOptions = {}) {
  const threshold = opts.threshold ?? 300
  const pageSize = opts.pageSize ?? 300

  const state = ref<BulkState>({
    active: false, phase: 'idle', loaded: 0, total: 0, etaMs: 0, errorMsg: '',
  })

  // 续传缓存：已成功拉取的资产；中止后保留，再次全选只补剩余批次。
  let collected: Asset[] = []
  let batches: { offset: number; limit: number }[] = []
  let cursor = 0
  let generation = 0
  let startedAt = 0

  function reset() {
    collected = []
    batches = []
    cursor = 0
    state.value = { active: false, phase: 'idle', loaded: 0, total: 0, etaMs: 0, errorMsg: '' }
  }

  /** 中止：立刻关模态解冻，丢弃进行中的请求结果，但保留已加载的 collected 供续传。 */
  function abort() {
    generation++
    state.value.active = false
    state.value.phase = 'idle'
    state.value.errorMsg = ''
  }

  /** 就地移除：删除/移动成功后同步清理续传缓存，避免残留已不存在的 path。 */
  function removePaths(paths: string[]) {
    const gone = new Set(paths)
    collected = collected.filter(a => !gone.has(a.path))
    state.value.loaded = collected.length
    state.value.total = Math.max(0, state.value.total - paths.length)
  }

  type LoadPage = (offset: number, limit: number) => Promise<{ items: Asset[]; total: number }>

  /** 从 cursor 起顺序拉取；generation 变化时立即停止（中止/重启）。 */
  async function run(myGen: number, loadPage: LoadPage) {
    for (; cursor < batches.length; cursor++) {
      if (myGen !== generation) return 'aborted'
      const b = batches[cursor]
      try {
        const r = await loadPage(b.offset, b.limit)
        if (myGen !== generation) return 'aborted'
        collected = collected.concat(r.items ?? [])
        // 后端 total 可能比首屏预估值小（并发删除等），取最小值避免进度条越过界。
        state.value.total = Math.min(state.value.total, r.total ?? state.value.total)
        state.value.loaded = collected.length
        state.value.etaMs = estimateEtaMs(Date.now() - startedAt, state.value.loaded, state.value.total)
      } catch (e: any) {
        if (myGen !== generation) return 'aborted'
        state.value.phase = 'error'
        state.value.errorMsg = e?.message || String(e)
        return 'error'
      }
    }
    state.value.phase = 'done'
    state.value.etaMs = 0
    return 'done'
  }

  /**
   * 启动全选。
   * - total<=threshold：静默加载完，不冻结、不弹窗。
   * - total>threshold：冻结 UI + 弹模态，逐页加载，可中止/重试。
   * 返回 { result, items }：result=done 时 items 为全部资产；aborted/error 时 items 为已加载部分。
   */
  async function start(total: number, loadPage: LoadPage): Promise<{ result: 'done' | 'aborted' | 'error'; items: Asset[] }> {
    const myGen = ++generation
    state.value.total = total
    state.value.errorMsg = ''
    state.value.etaMs = 0

    // 续传：若缓存已覆盖全部（上次拉完但用户中止在确认前），直接完成。
    if (collected.length >= total && total > 0) {
      state.value.loaded = collected.length
      state.value.phase = 'done'
      state.value.active = false
      return { result: 'done', items: collected }
    }

    // 按剩余量重算批次（跳过已缓存的 offset）。
    batches = []
    for (let offset = collected.length; offset < total; offset += pageSize) {
      batches.push({ offset, limit: Math.min(pageSize, total - offset) })
    }
    cursor = 0
    startedAt = Date.now()

    const large = total > threshold
    state.value.active = large && batches.length > 0
    state.value.phase = 'loading'
    state.value.loaded = collected.length

    const result = await run(myGen, loadPage)
    if (myGen !== generation) return { result: 'aborted', items: collected }
    state.value.active = false
    return { result, items: collected }
  }

  /** 失败后重试：从当前 cursor（失败批次）续拉，已成功批次不重来。 */
  async function retry(loadPage: LoadPage): Promise<{ result: 'done' | 'aborted' | 'error'; items: Asset[] }> {
    const myGen = ++generation
    state.value.phase = 'loading'
    state.value.errorMsg = ''
    state.value.active = true
    state.value.etaMs = estimateEtaMs(Date.now() - startedAt, state.value.loaded, state.value.total)
    const result = await run(myGen, loadPage)
    if (myGen !== generation) return { result: 'aborted', items: collected }
    state.value.active = false
    return { result, items: collected }
  }

  return { state, collected: () => collected, start, retry, abort, reset, removePaths }
}

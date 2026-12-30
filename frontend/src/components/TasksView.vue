<script setup lang="ts">
// 任务页：重复文件扫描任务列表（主内容 tab=tasks），上传按钮归属本页。
import type { DuplicateTaskSummary } from '../duplicate'
import { taskStatusText, sourceSummary, progressDisplay } from '../duplicate'

const props = defineProps<{ tasks: DuplicateTaskSummary[] }>()
const emit = defineEmits<{
  back: []
  upload: []
  open: [task: DuplicateTaskSummary]
  finish: [scanId: string]
}>()

function formatTime(ms: number): string {
  if (!ms) return ''
  const d = new Date(ms)
  return Number.isNaN(d.getTime()) ? '' : d.toLocaleString('zh-CN', { hour12: false })
}

function isRunning(t: DuplicateTaskSummary): boolean {
  return t.status === 'queued' || t.status === 'running'
}
</script>

<template>
  <div class="tasks-view">
    <div class="tv-head">
      <button class="tv-back" data-test="back" @click="emit('back')">‹ 返回</button>
      <h2>任务</h2>
      <button class="primary tv-upload" data-test="upload" @click="emit('upload')">＋ 上传照片</button>
    </div>
    <p class="hint">重复文件扫描会在后台串行执行，完成后的任务可在此重新打开处理；处理完成后自动移除。</p>

    <div v-if="!props.tasks.length" class="tv-empty">暂无任务</div>
    <ul v-else class="tv-list">
      <li v-for="t in props.tasks" :key="t.scan_id" class="tv-item" data-test="task-item"
          @click="emit('open', t)">
        <div class="tv-main">
          <div class="tv-title">
            <span class="tv-source">{{ sourceSummary(t.sources) }}</span>
            <span class="tv-badge" :class="'st-' + t.status">{{ taskStatusText(t) }}</span>
          </div>
          <div class="tv-sub">
            <span>{{ formatTime(t.created_at) }}</span>
            <span v-if="isRunning(t)">· {{ progressDisplay(t).countText }}</span>
            <span v-else-if="t.status === 'done' || t.status === 'cancelled'">· 点击处理结果</span>
          </div>
          <div v-if="isRunning(t)" class="bulk-bar tv-bar">
            <div class="tv-bar-fill" :style="{ width: progressDisplay(t).percentText }"></div>
          </div>
        </div>
        <button v-if="!isRunning(t)" class="tv-remove" data-test="remove" title="移除任务记录"
                @click.stop="emit('finish', t.scan_id)">移除</button>
      </li>
    </ul>
  </div>
</template>

<style scoped>
.tasks-view { padding: 16px; max-width: 720px; margin: 0 auto; }
.tv-head { display: flex; align-items: center; gap: 12px; margin-bottom: 14px; }
.tv-head h2 { margin: 0; font-size: 20px; flex: 1; }
.tv-back { border: 0; background: transparent; color: var(--accent); font-size: 15px; padding: 4px 0; cursor: pointer; }
.tv-upload { flex: none; }
.tv-empty { text-align: center; color: var(--muted); padding: 48px 12px; background: var(--surface);
  border: 1px solid var(--border); border-radius: 12px; }
.tv-list { list-style: none; padding: 0; margin: 16px 0 0; display: flex; flex-direction: column; gap: 10px; }
.tv-item { display: flex; align-items: center; gap: 12px; padding: 14px 16px; background: var(--surface);
  border: 1px solid var(--border); border-radius: 12px; cursor: pointer; }
.tv-item:hover { border-color: var(--accent); }
.tv-main { flex: 1; min-width: 0; }
.tv-title { display: flex; align-items: center; gap: 10px; flex-wrap: wrap; }
.tv-source { font-size: 15px; color: var(--text); word-break: break-all; }
.tv-badge { font-size: 12px; border-radius: 6px; padding: 2px 8px; background: var(--bg); color: var(--muted); }
.tv-badge.st-running, .tv-badge.st-queued { background: #e8f0fe; color: #2b6cb0; }
.tv-badge.st-done { background: #e8f8ee; color: #237a45; }
.tv-badge.st-cancelled { background: #fff4e5; color: #9a5b00; }
.tv-sub { font-size: 12px; color: var(--muted); margin-top: 6px; }
.tv-bar { margin-top: 10px; height: 6px; }
.tv-bar-fill { height: 100%; background: var(--accent); border-radius: 3px; transition: width .25s; }
.tv-remove { border: 0; background: transparent; color: var(--muted); font-size: 13px; flex: none; }
.tv-remove:hover { color: #c0392b; }
</style>

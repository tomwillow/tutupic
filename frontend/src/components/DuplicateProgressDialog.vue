<script setup lang="ts">
// 扫描进度模态：进行中忽略 ESC / 遮罩点击，避免误关导致后端空转。
import { computed } from 'vue'
import type { DuplicateProgress } from '../duplicate'
import { progressDisplay } from '../duplicate'

const props = defineProps<{ progress: DuplicateProgress | null }>()
const emit = defineEmits<{ abort: [] }>()

const d = computed(() => props.progress ? progressDisplay(props.progress) : null)
</script>

<template>
  <div class="modal-mask dup-progress-mask">
    <div class="modal dup-progress-modal">
      <h2>正在扫描重复文件</h2>
      <template v-if="d && progress">
        <div class="dp-row"><span>进度</span><b>{{ d.countText }} · {{ d.percentText }}</b></div>
        <div class="bulk-bar"><div class="bulk-bar-fill" :style="{ width: d.percentText }"></div></div>
        <ul class="dp-stats">
          <li><span>处理速度</span><b>{{ d.speedText }}</b></li>
          <li><span>逝去时间</span><b>{{ d.elapsedText }}</b></li>
          <li><span>预估完成时间</span><b>{{ d.etaText }}</b></li>
          <li v-if="progress.skipped > 0"><span>跳过</span><b>{{ d.skippedText }}</b></li>
        </ul>
      </template>
      <p v-else class="hint">正在启动扫描…</p>
      <div class="bulk-actions">
        <button class="danger" title="停止扫描并查看已找到的结果" @click="emit('abort')">中止</button>
      </div>
    </div>
  </div>
</template>

<style scoped>
.dup-progress-mask { z-index: 90; }
.dup-progress-modal { width: min(420px, 92vw); }
.dp-row { display: flex; justify-content: space-between; font-size: 14px; margin: 12px 0 8px; }
.dp-row b { color: var(--accent); }
.dp-stats { list-style: none; padding: 0; margin: 16px 0 0; font-size: 13px; }
.dp-stats li { display: flex; justify-content: space-between; padding: 8px 0; border-bottom: 1px solid var(--border); }
.dp-stats li:last-child { border-bottom: 0; }
.dp-stats span { color: var(--muted); }
</style>

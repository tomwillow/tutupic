<script setup lang="ts">
// 删除进度模态：复用扫描弹窗的指标格式化；进行中忽略 ESC / 遮罩，避免误关。
import { computed } from 'vue'
import { formatDuration, formatSpeed } from '../duplicate'
import type { DeleteProgress } from '../composables/useAssetActions'

const props = defineProps<{
  progress: DeleteProgress | null
  stopping?: boolean
}>()
const emit = defineEmits<{ stop: [] }>()

const p = computed(() => props.progress)
const percentText = computed(() => `${Math.round(p.value?.percent || 0)}%`)
const etaText = computed(() => {
  if (!p.value || props.stopping || !p.value.eta) return '--:--'
  return formatDuration(p.value.eta)
})
</script>

<template>
  <div class="modal-mask delete-progress-mask">
    <div class="modal delete-progress-modal">
      <h2>正在移入回收站</h2>
      <template v-if="p">
        <div class="dp-row"><span>进度</span><b>{{ p.processed }}/{{ p.total }} · {{ percentText }}</b></div>
        <div class="bulk-bar"><div class="bulk-bar-fill" :style="{ width: percentText }"></div></div>
        <ul class="dp-stats">
          <li><span>处理速度</span><b>{{ formatSpeed(p.speed) }}</b></li>
          <li><span>逝去时间</span><b>{{ formatDuration(p.elapsed) }}</b></li>
          <li><span>预估完成时间</span><b>{{ etaText }}</b></li>
        </ul>
      </template>
      <p v-else class="hint">正在启动删除…</p>
      <div class="bulk-actions">
        <button class="danger" :disabled="stopping" title="停止后续批次，已移入回收站的文件可从回收站恢复"
                @click="emit('stop')">
          {{ stopping ? '正在停止…' : '停止后续删除' }}
        </button>
      </div>
    </div>
  </div>
</template>

<style scoped>
.delete-progress-mask { z-index: 100; }
.delete-progress-modal { width: min(420px, 92vw); }
.dp-row { display: flex; justify-content: space-between; font-size: 14px; margin: 12px 0 8px; }
.dp-row b { color: var(--accent); }
.dp-stats { list-style: none; padding: 0; margin: 16px 0 0; font-size: 13px; }
.dp-stats li { display: flex; justify-content: space-between; padding: 8px 0; border-bottom: 1px solid var(--border); }
.dp-stats li:last-child { border-bottom: 0; }
.dp-stats span { color: var(--muted); }
</style>

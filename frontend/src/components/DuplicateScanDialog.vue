<script setup lang="ts">
// 重复文件扫描选项对话框：目前只有一项固定选项。
import { onMounted, onUnmounted } from 'vue'

const emit = defineEmits<{ confirm: []; background: []; cancel: [] }>()

function onKey(e: KeyboardEvent) {
  if (e.key === 'Escape') emit('cancel')
}
onMounted(() => window.addEventListener('keydown', onKey))
onUnmounted(() => window.removeEventListener('keydown', onKey))
</script>

<template>
  <div class="modal-mask" @click.self="emit('cancel')">
    <div class="modal dup-option-modal">
      <h2>扫描重复文件</h2>
      <label class="dup-option">
        <input type="radio" name="dup-mode" checked readonly />
        <span>别处是否有和选中项重复的照片/视频</span>
      </label>
      <p class="hint">将遍历选中文件与选中文件夹的递归子目录，按内容查找库中的重复项。</p>
      <div class="bulk-actions">
        <button @click="emit('cancel')">取消</button>
        <button class="primary" @click="emit('confirm')">确定</button>
        <button @click="emit('background')">后台执行</button>
      </div>
    </div>
  </div>
</template>

<style scoped>
.dup-option-modal { width: min(440px, 92vw); }
.dup-option {
  display: flex; align-items: center; gap: 10px;
  padding: 12px; border: 1px solid var(--border); border-radius: 10px;
  margin: 12px 0; font-size: 15px; color: var(--text);
}
.dup-option input { accent-color: var(--accent); flex: none; }
.dup-option-modal .hint { margin: 0; }
</style>

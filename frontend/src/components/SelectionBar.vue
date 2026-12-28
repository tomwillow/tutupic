<script setup lang="ts">
// 公共底部选择栏：选择态下替换主 tabbar，两个视图共用。
import { ref, onMounted, onUnmounted } from 'vue'

const props = defineProps<{ count: number }>()
const emit = defineEmits<{ move: []; rename: []; del: []; more: []; 'scan-duplicates': [] }>()

const showMore = ref(false)

function toggleMore() {
  if (props.count === 0) return
  showMore.value = !showMore.value
  if (showMore.value) emit('more')
}
function chooseScan() {
  showMore.value = false
  emit('scan-duplicates')
}
function onKey(e: KeyboardEvent) {
  if (e.key === 'Escape') showMore.value = false
}
onMounted(() => window.addEventListener('keydown', onKey))
onUnmounted(() => window.removeEventListener('keydown', onKey))
</script>

<template>
  <div class="selbar-wrap">
    <div v-if="showMore" class="more-menu" @click.stop>
      <button @click="chooseScan">🔍 扫描重复文件</button>
    </div>
    <div v-if="showMore" class="more-dismiss" @click="showMore = false"></div>
    <nav class="tabbar sel-actions">
      <button :disabled="props.count === 0" @click="emit('move')">
        <span class="ico">📦</span><span>移动到…</span>
      </button>
      <button :disabled="props.count !== 1" :title="props.count !== 1 ? '仅可重命名单个项目' : '重命名'"
              @click="emit('rename')">
        <span class="ico">✏️</span><span>重命名</span>
      </button>
      <button class="danger" :disabled="props.count === 0" @click="emit('del')">
        <span class="ico">🗑</span><span>删除</span>
      </button>
      <button :disabled="props.count === 0" @click="toggleMore">
        <span class="ico">⋯</span><span>更多</span>
      </button>
    </nav>
  </div>
</template>

<style scoped>
.more-dismiss { position: fixed; inset: 0; z-index: 19; }
.more-menu {
  position: fixed; bottom: 66px; right: 16px; z-index: 21;
  background: var(--surface); border: 1px solid var(--border);
  border-radius: 12px; box-shadow: 0 6px 24px rgba(0,0,0,.16);
  padding: 6px; min-width: 170px;
}
.more-menu button {
  width: 100%; border: 0; background: transparent; text-align: left;
  padding: 12px 14px; font-size: 15px; border-radius: 8px;
}
.more-menu button:hover { background: rgba(127,127,127,.08); }
</style>

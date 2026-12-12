<script setup lang="ts">
// 公共底部选择栏：选择态下替换主 tabbar，两个视图共用。
const props = defineProps<{ count: number }>()
const emit = defineEmits<{ move: []; del: [] }>()
</script>

<template>
  <nav class="tabbar sel-actions">
    <button :disabled="props.count === 0" @click="emit('move')">
      <span class="ico">📦</span><span>移动到…</span>
    </button>
    <button class="danger" :disabled="props.count === 0" @click="emit('del')">
      <span class="ico">🗑</span><span>删除</span>
    </button>
  </nav>
</template>

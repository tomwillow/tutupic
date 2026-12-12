<script setup lang="ts">
// 公共底部选择栏：选择态下替换主 tabbar，两个视图共用。
const props = defineProps<{ count: number }>()
const emit = defineEmits<{ move: []; rename: []; del: [] }>()
</script>

<template>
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
  </nav>
</template>

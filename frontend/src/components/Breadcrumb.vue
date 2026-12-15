<script setup lang="ts">
// 公共面包屑：全路径分段，每段可点，当前段禁用，横向滚动自动靠右。
// 从 FileView.vue 抽出，供文件视图与目录选择器（移动对话框）复用。
import { ref, computed, watch, nextTick } from 'vue'
import { buildBreadcrumbs, crumbSeparatorAt } from '../logic'

const props = defineProps<{ path: string }>()
const emit = defineEmits<{ navigate: [p: string] }>()

const crumbsEl = ref<HTMLElement | null>(null)
const crumbs = computed(() => buildBreadcrumbs(props.path))

function scrollRight() {
  nextTick(() => {
    const el = crumbsEl.value
    if (el) el.scrollLeft = el.scrollWidth
  })
}
watch(() => props.path, scrollRight, { immediate: true })

function go(p: string) { emit('navigate', p) }
</script>

<template>
  <div class="fv-crumbs" ref="crumbsEl">
    <template v-for="(c, i) in crumbs" :key="c.path || '__root'">
      <span v-if="crumbSeparatorAt(i)" class="fv-crumb-sep">/</span>
      <button class="fv-crumb" :class="{ current: i === crumbs.length - 1 }"
              :disabled="i === crumbs.length - 1" @click="go(c.path)">{{ c.name }}</button>
    </template>
  </div>
</template>

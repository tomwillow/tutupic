<script setup lang="ts">
import { ref, onMounted } from 'vue'
import { api } from '../api'
import { toast } from '../toast'

const emit = defineEmits<{ close: [] }>()
const items = ref<any[]>([])
const selected = ref<Set<string>>(new Set())

async function load() {
  const r = await api.trash()
  items.value = r.items
  selected.value = new Set()
}
function toggle(name: string) {
  const s = selected.value
  if (s.has(name)) s.delete(name); else s.add(name)
  selected.value = new Set(s)
}
async function restore() {
  const r = await api.restore([...selected.value])
  // 恢复统一「重命名加后缀」，绝不覆盖现有目录 → 逐条提示新名字
  if (r.renamed && r.renamed.length) {
    for (const x of r.renamed) toast(`为避免覆盖，已恢复为「${x.to}」`)
  }
  toast(`已恢复 ${r.restored} 个`)
  load()
}
async function purge() {
  if (!confirm('彻底清空回收站？此操作不可恢复。')) return
  const r = await api.purge()
  toast(`已彻底删除 ${r.purged} 个`)
  load()
}
onMounted(load)
</script>

<template>
  <div class="drawer-mask" @click.self="emit('close')">
    <div class="drawer">
      <div class="drawer-head"><h2>回收站</h2><button @click="emit('close')">×</button></div>
      <p class="hint">删除的照片先移到此处，可恢复或彻底清空。</p>
      <div class="trash-actions">
        <button :disabled="!selected.size" @click="restore">恢复所选</button>
        <button class="danger" @click="purge">彻底清空</button>
      </div>
      <div class="trash-list">
        <div v-for="it in items" :key="it.path" class="trash-item" @click="toggle(it.name)">
          <input type="checkbox" :checked="selected.has(it.name)" />
          <span>{{ it.name }}</span>
          <small>{{ (it.size / 1024 / 1024).toFixed(1) }}M</small>
        </div>
        <div v-if="!items.length" class="empty">回收站是空的</div>
      </div>
    </div>
  </div>
</template>

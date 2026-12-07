<script setup lang="ts">
import { ref, onMounted } from 'vue'
import { api } from '../api'

const emit = defineEmits<{ close: [] }>()

const dirs = ref<string[]>([])
const target = ref('未整理')
const newDir = ref('')
const files = ref<File[]>([])
const status = ref('')
const uploading = ref(false)
const dupWarn = ref<string[]>([])

const CHUNK = 2 * 1024 * 1024 // 2MB 分片

async function sha256(file: File): Promise<string> {
  const buf = await file.arrayBuffer()
  const digest = await crypto.subtle.digest('SHA-256', buf)
  return [...new Uint8Array(digest)].map(b => b.toString(16).padStart(2, '0')).join('')
}

async function loadDirs() {
  const r = await api.dirs()
  dirs.value = r.dirs
  if (!dirs.value.includes(target.value)) target.value = '未整理'
}

function pick(e: Event) {
  const input = e.target as HTMLInputElement
  files.value = Array.from(input.files || [])
  dupWarn.value = []
}

async function createDir() {
  if (!newDir.value.trim()) return
  const full = target.value ? `${target.value}/${newDir.value.trim()}` : newDir.value.trim()
  await api.createDir(target.value, newDir.value.trim())
  newDir.value = ''
  await loadDirs()
  target.value = full
}

async function uploadAll() {
  if (uploading.value || files.value.length === 0) return
  uploading.value = true
  dupWarn.value = []
  try {
    for (const file of files.value) {
      status.value = `计算校验: ${file.name}`
      const hash = await sha256(file)
      status.value = `检查: ${file.name}`
      const check = await api.uploadCheck(file.name, hash, target.value)
      if (check.exists) { dupWarn.value.push(`${file.name}（目标已存在）`); continue }
      const total = Math.ceil(file.size / CHUNK)
      const start = check.uploaded_chunks
      for (let i = start; i < total; i++) {
        const chunk = file.slice(i * CHUNK, Math.min((i + 1) * CHUNK, file.size))
        status.value = `上传 ${file.name} · 分片 ${i + 1}/${total}`
        await api.uploadChunk(hash, i, chunk)
      }
      status.value = `合并 ${file.name}`
      const r = await api.uploadFinish(file.name, hash, total, target.value)
      if (r.duplicate) dupWarn.value.push(`${file.name}（疑似重复，已保留）`)
    }
    status.value = '完成'
    files.value = []
    await loadDirs()
  } catch (e: any) {
    status.value = '失败: ' + e.message
  } finally {
    uploading.value = false
  }
}

onMounted(loadDirs)
</script>

<template>
  <div class="drawer-mask" @click.self="emit('close')">
    <div class="drawer">
      <div class="drawer-head"><h2>上传照片</h2><button @click="emit('close')">×</button></div>
      <p class="hint">照片会上传到所选目录。默认「未整理」，也可选历史目录或当场新建。</p>
      <label>目标目录：</label>
      <div class="dir-row">
        <select v-model="target">
          <option v-for="d in dirs" :key="d" :value="d">/{{ d || '(根)' }}</option>
        </select>
        <input v-model="newDir" placeholder="新建子目录名" />
        <button @click="createDir">新建</button>
      </div>
      <label class="file-pick">
        选择文件（可多选）
        <input type="file" multiple @change="pick" />
        <span v-if="files.length">已选 {{ files.length }} 个</span>
      </label>
      <button class="primary big" :disabled="uploading || !files.length" @click="uploadAll">
        {{ uploading ? status : '开始上传' }}
      </button>
      <div v-if="dupWarn.length" class="warn">
        <p>⚠ 以下文件可能重复（已保留，未覆盖）：</p>
        <ul><li v-for="w in dupWarn" :key="w">{{ w }}</li></ul>
      </div>
      <div v-if="status && !uploading" class="status">{{ status }}</div>
    </div>
  </div>
</template>

<script setup lang="ts">
// 新建文件夹对话框：文件视图 / 移动对话框（目录选择器面包屑旁）共用。
// 在当前目录 parent 下建子目录；Enter 确认 / Esc 取消；焦点默认在输入框。
// 成功后 emit done(path) 由父级刷新并定位。后端 MkdirAll 幂等：重名不报错，原样返回该路径。
import { ref, watch, nextTick } from 'vue'
import { api } from '../api'

const props = defineProps<{
  show: boolean
  parent: string   // 当前目录相对路径（/ 分隔），空串表示根
}>()
const emit = defineEmits<{
  'update:show': [v: boolean]
  done: [path: string]
}>()

const inputRef = ref<HTMLInputElement | null>(null)
const draft = ref('')
const error = ref('')
const shaking = ref(false)
const busy = ref(false)

function close() { emit('update:show', false) }

watch(() => props.show, async (v) => {
  if (!v) return
  draft.value = ''
  error.value = ''
  busy.value = false
  await nextTick()
  inputRef.value?.focus()
})

function onInput() {
  if (error.value) { error.value = ''; shaking.value = false }
}

function showError(msg: string) {
  error.value = msg
  shaking.value = false
  nextTick(() => {
    shaking.value = true
    setTimeout(() => { shaking.value = false }, 450)
  })
}

async function confirm() {
  if (busy.value) return
  const name = draft.value.trim()
  if (!name) { showError('请输入文件夹名'); return }
  if (name === '.' || name === '..' || name.includes('/') || name.includes('\\')) {
    showError('名称不能含 / 或 \\，且不能是 . 或 ..'); return
  }
  busy.value = true
  try {
    const r = await api.createDir(props.parent, name)
    emit('done', r.path)
    close()
  } catch (e: any) {
    showError(e?.message || '创建失败')
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div v-if="show" class="modal-mask">
    <div class="modal rename-modal" @keydown.enter="confirm" @keydown.esc.prevent="close">
      <h2>新建文件夹</h2>
      <p class="hint">{{ parent ? `在 /${parent} 下创建` : '在根目录下创建' }}</p>
      <input
        ref="inputRef"
        v-model="draft"
        class="rename-input"
        :class="{ invalid: !!error, shake: shaking }"
        type="text"
        placeholder="文件夹名"
        autocomplete="off"
        spellcheck="false"
        :aria-invalid="!!error"
        @input="onInput"
      />
      <p v-if="error" class="rename-error">{{ error }}</p>
      <div class="rename-actions">
        <button class="primary" :disabled="busy" @click="confirm">{{ busy ? '处理中…' : '创建' }}</button>
        <button @click="close">取消</button>
      </div>
    </div>
  </div>
</template>

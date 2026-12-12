<script setup lang="ts">
// 公共重命名对话框：文件视图 / 照片视图共用。
// 交互（Q3/Q4/Q5/Q6）：焦点默认在文本框、内容为当前名、按主名/全名选中；
// 无效输入时对话框不退出，文本框标红 + 晃动 + 下方红字，任意输入后清除；
// Enter 确认 / Esc 取消 / 点遮罩不关闭；成功后由父级刷新。
import { ref, watch, nextTick } from 'vue'
import { api } from '../api'
import { toast } from '../toast'
import { validateRenameName, defaultSelection } from '../rename'

const props = defineProps<{
  show: boolean
  path: string        // 源相对路径（/ 分隔）
  name: string        // 当前 basename
  isDir: boolean
}>()
const emit = defineEmits<{
  'update:show': [v: boolean]
  done: [result: { oldPath: string; newPath: string; isDir: boolean }]
}>()

const inputRef = ref<HTMLInputElement | null>(null)
const draft = ref('')
const error = ref('')
const shaking = ref(false)
const busy = ref(false)

function close() { emit('update:show', false) }

// 打开时初始化：当前名 + 默认选中区间 + 焦点；清空上次错误。
watch(() => props.show, async (v) => {
  if (!v) return
  draft.value = props.name
  error.value = ''
  busy.value = false
  await nextTick()
  const el = inputRef.value
  if (!el) return
  el.focus()
  const { start, end } = defaultSelection(props.name, props.isDir)
  el.setSelectionRange(start, end)
})

// 任意输入：立即清除红框与红字（Q5）。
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
  // 前端校验（与后端同规则）；失败不关窗，内联反馈。
  const { name, error: err } = validateRenameName(draft.value)
  if (err) { showError(err); return }

  // 名称未变化：静默关闭，toast 当前文件名（Q4 + Q14 文案）。
  if (name === props.name) {
    toast(props.name)
    close()
    return
  }

  busy.value = true
  try {
    const r = await api.renameExecute(props.path, name)
    if (r.unchanged) { toast(props.name); close(); return }
    toast(`${props.name}->${r.name}`)
    emit('done', { oldPath: props.path, newPath: r.path, isDir: props.isDir })
    close()
  } catch (e: any) {
    // 后端失败（重名/权限/IO）：复用同一套内联红框 + 红字（Q11）。
    showError(e?.message || '重命名失败')
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div v-if="show" class="modal-mask">
    <div class="modal rename-modal" @keydown.enter="confirm" @keydown.esc.prevent="close">
      <h2>重命名</h2>
      <input
        ref="inputRef"
        v-model="draft"
        class="rename-input"
        :class="{ invalid: !!error, shake: shaking }"
        type="text"
        autocomplete="off"
        spellcheck="false"
        :aria-invalid="!!error"
        @input="onInput"
      />
      <p v-if="error" class="rename-error">{{ error }}</p>
      <div class="rename-actions">
        <button class="primary" :disabled="busy" @click="confirm">{{ busy ? '处理中…' : '确认' }}</button>
        <button @click="close">取消</button>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
// 公共移动对话框：文件视图 / 照片视图共用。
// 目标选择改为公共 DirBrowser（逐层加载、面包屑，与文件视图同款风格）。
// paths 由视图算好传入；initial/fallbacks/blocked 由 prepareMoveContext 算好传入。
import { ref, watch } from 'vue'
import { api } from '../api'
import { toast } from '../toast'
import { partitionNoOp } from '../logic'
import { setLastMoveTarget } from '../composables/useAssetActions'
import DirBrowser from './DirBrowser.vue'

const props = defineProps<{
  show: boolean
  paths: string[]
  initial: string
  fallbacks: string[]
  blocked: (p: string) => boolean
}>()
const emit = defineEmits<{
  'update:show': [v: boolean]
  done: [movedPaths: string[]]
}>()

const moveTarget = ref('')
const conflicts = ref<any[]>([])
const moveResult = ref('')
const noOpCount = ref(0)
const busy = ref(false)

function close() { emit('update:show', false) }

watch(() => props.show, (v) => {
  if (!v) return
  // 每次打开重置：目标取传入的默认定位，冲突/结果清空，重算 no-op。
  moveTarget.value = props.initial
  conflicts.value = []
  moveResult.value = ''
  noOpCount.value = partitionNoOp(props.paths, moveTarget.value).noOp.length
})

// 切换目标目录时，no-op 数量跟随重算。
watch(moveTarget, (t) => {
  noOpCount.value = partitionNoOp(props.paths, t).noOp.length
})

async function scanMove() {
  if (busy.value) return
  busy.value = true
  try {
    const { toMove } = partitionNoOp(props.paths, moveTarget.value)
    if (!toMove.length) {
      conflicts.value = []
      moveResult.value = `所选项目全部已在目标目录，无需移动（${noOpCount.value} 项）`
      return
    }
    const r = await api.moveScan(toMove, moveTarget.value)
    conflicts.value = r.conflicts ?? []
    moveResult.value = ''
  } finally {
    busy.value = false
  }
}

async function doMove(conflict: string) {
  if (busy.value) return
  busy.value = true
  try {
    const { toMove } = partitionNoOp(props.paths, moveTarget.value)
    if (!toMove.length) {
      moveResult.value = `已跳过 ${noOpCount.value} 项（本就在目标目录）`
      // 全 no-op 也是一次"确认的移动"，同样记住目标（Q5）
      setLastMoveTarget(moveTarget.value)
      setTimeout(() => { close(); emit('done', []) }, 800)
      return
    }
    const r = await api.moveExecute(toMove, moveTarget.value, conflict)
    if (r.backed_up > 0) toast(`已覆盖，原目录已备份到回收站（${r.backed_up} 个文件）`)
    const skipNote = noOpCount.value ? `，跳过同源 ${noOpCount.value} 项` : ''
    moveResult.value = `已移动 ${r.moved} 个，跳过 ${r.skipped} 个${skipNote}`
    // 移动成功（含全部 no-op 跳过）才记住本次目标，供下次移动默认定位。
    setLastMoveTarget(moveTarget.value)
    // 只把真正移动成功的源 path 交给视图做就地移除；no-op 项留在原位。
    setTimeout(() => { close(); emit('done', toMove) }, 800)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div v-if="show" class="modal-mask" @click.self="close">
    <div class="modal modal-pick">
      <h2>移动到目录</h2>
      <p class="hint pick-hint">浏览选择目标目录：点文件夹进入，点「选择」定为目标。</p>
      <DirBrowser
        :initial="initial"
        :fallbacks="fallbacks"
        action-label="选择"
        :target="moveTarget"
        :is-blocked="blocked"
        @action="moveTarget = $event"
      />
      <p class="pick-target">目标目录：<b>/{{ moveTarget || '(根)' }}</b></p>
      <p v-if="noOpCount" class="hint">其中 {{ noOpCount }} 项已在目标目录，将自动跳过。</p>
      <button :disabled="busy" @click="scanMove">预扫重名</button>
      <div v-if="conflicts.length" class="conflict">
        <p>⚠ {{ conflicts.length }} 个文件在目标目录重名：</p>
        <ul><li v-for="c in conflicts.slice(0, 8)" :key="c.path">{{ c.name }}</li></ul>
        <p>请选择处理方式：</p>
        <button :disabled="busy" @click="doMove('skip')">跳过重名</button>
        <button :disabled="busy" @click="doMove('rename')">重命名加后缀</button>
        <button :disabled="busy" class="danger" @click="doMove('overwrite')">全部覆盖</button>
      </div>
      <button v-else-if="!moveResult" :disabled="busy" @click="doMove('skip')">确认移动（无重名）</button>
      <p v-if="moveResult">{{ moveResult }}</p>
      <button @click="close">关闭</button>
    </div>
  </div>
</template>

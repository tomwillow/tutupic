<script setup lang="ts">
// 公共移动对话框：文件视图 / 照片视图共用。
// 目标选择改为公共 DirBrowser（逐层加载、面包屑，与文件视图同款风格）。
// paths 由视图算好传入；initial/fallbacks/blocked 由 prepareMoveContext 算好传入。
// 交互：浏览目录/点面包屑即设当前目录为目标；底部「确认」「取消」，确认时自动预扫。
// 无重名直接搬并关窗；有重名弹策略菜单；非法移动（移进自身/后代）由后端报 400，toast 后保持对话框打开。
// 目录选择器面包屑旁可「＋ 新建文件夹」：复用 NewFolderDialog，建完刷新列表 + 目标设为新目录 + 高亮 1s。
import { ref, watch } from 'vue'
import { api } from '../api'
import { toast } from '../toast'
import { partitionNoOp } from '../logic'
import { setLastMoveTarget } from '../composables/useAssetActions'
import { useDirList } from '../composables/useDirList'
import DirBrowser from './DirBrowser.vue'
import NewFolderDialog from './NewFolderDialog.vue'

const props = defineProps<{
  show: boolean
  paths: string[]
  initial: string
  fallbacks: string[]
}>()
const emit = defineEmits<{
  'update:show': [v: boolean]
  done: [movedPaths: string[]]
}>()

const moveTarget = ref('')
const conflicts = ref<any[]>([])
const noOpCount = ref(0)
const busy = ref(false)
const showNewFolder = ref(false)       // 新建文件夹对话框（复用文件视图同款控件）
const newFolderHighlight = ref('')     // 新建后高亮新目录 1s

// 目标浏览目录：对话框自己持有数据源（DirBrowser 只渲染），打开时按 initial/fallbacks 加载。
const {
  path: browsePath, dirs: browseDirs, files: browseFiles, load: loadDir,
} = useDirList({
  // initial 失效降级：目标目录同步跟着降级，避免把文件搬向不存在的目录
  onDegraded: (p) => { moveTarget.value = p },
})

function close() { emit('update:show', false) }

watch(() => props.show, (v) => {
  if (!v) return
  moveTarget.value = props.initial
  conflicts.value = []
  noOpCount.value = partitionNoOp(props.paths, props.initial).noOp.length
  showNewFolder.value = false
  newFolderHighlight.value = ''
  loadDir(props.initial, props.fallbacks)
})

/** 点目录行进下一级 / 点面包屑跳转：加载该目录，并把它设为移动目标（Q1=C：进哪设哪） */
function onBrowseNavigate(p: string) {
  loadDir(p)
  moveTarget.value = p
}

/** 打开新建文件夹对话框：在当前浏览目录下创建（复用文件视图同款控件）。 */
function openNewFolder() {
  showNewFolder.value = true
}

/** 新建完成：刷新当前浏览目录 → 目标设为新目录 → 滚动定位并高亮新目录 1s。 */
async function onNewFolderDone(p: string) {
  await loadDir(browsePath.value)
  moveTarget.value = p
  newFolderHighlight.value = p
  setTimeout(() => { if (newFolderHighlight.value === p) newFolderHighlight.value = '' }, 1000)
}

watch(moveTarget, (t) => {
  conflicts.value = [] // 换目标清掉旧冲突，确认时重新预扫
  noOpCount.value = partitionNoOp(props.paths, t).noOp.length
})

/** 真正执行移动（含全 no-op）：成功关窗；后端报错则 toast 并保持对话框打开供重选。 */
async function execute(conflict: string) {
  const { toMove } = partitionNoOp(props.paths, moveTarget.value)
  if (!toMove.length) {
    toast(`已跳过 ${noOpCount.value} 项（本就在目标目录）`)
    setLastMoveTarget(moveTarget.value)
    close()
    emit('done', [])
    return
  }
  let r
  try {
    r = await api.moveExecute(toMove, moveTarget.value, conflict)
  } catch (e: any) {
    // 后端 400（如把目录移进自身/后代）：解析 {error} 文案 toast，保持对话框打开让用户改目标
    let msg = String(e?.message ?? e)
    try { const j = JSON.parse(msg); msg = j.error ?? msg } catch { /* 非 JSON 原样显示 */ }
    toast(`移动失败：${msg}`)
    return // 不关窗、不记忆、不移除视图项
  }
  if (r.backed_up > 0) toast(`已覆盖，原目录已备份到回收站（${r.backed_up} 个文件）`)
  const skipNote = noOpCount.value ? `，跳过同源 ${noOpCount.value} 项` : ''
  toast(`已移动 ${r.moved} 个，跳过 ${r.skipped} 个${skipNote}`)
  setLastMoveTarget(moveTarget.value) // 成功后才记住，供下次默认定位
  close()
  emit('done', toMove)
}

/** 点「确认」：自动预扫，无冲突直接移动；有冲突弹策略菜单。 */
async function confirm() {
  if (busy.value) return
  busy.value = true
  try {
    const { toMove } = partitionNoOp(props.paths, moveTarget.value)
    if (!toMove.length) { await execute('skip'); return } // 全 no-op：直接跳过并关窗
    let cs: any[] = []
    try {
      const r = await api.moveScan(toMove, moveTarget.value)
      cs = r.conflicts ?? []
    } catch { /* 预扫失败：按跳过策略直接执行，与删除预扫失败的降级一致 */ }
    if (cs.length) conflicts.value = cs // 有重名：弹菜单让用户选
    else await execute('skip')          // 无重名：直接搬并关窗
  } finally {
    busy.value = false
  }
}

/** 冲突菜单里选了策略：执行并关闭。 */
async function resolve(strategy: string) {
  if (busy.value) return
  busy.value = true
  try { await execute(strategy) } finally { busy.value = false }
}
</script>

<template>
  <div v-if="show" class="modal-mask" @click.self="close">
    <div class="modal modal-pick">
      <h2>移动到目录</h2>
      <p class="hint pick-hint">浏览目标目录：进入哪层就把哪层设为目标，面包屑可直接跳转。</p>
      <DirBrowser
        :path="browsePath"
        :dirs="browseDirs"
        :files="browseFiles"
        action-label="选择"
        :target="moveTarget"
        :highlight="newFolderHighlight"
        @navigate="onBrowseNavigate"
        @action="moveTarget = $event"
      >
        <template #toolbar>
          <button class="fv-select-btn" @click="openNewFolder">＋ 新建文件夹</button>
        </template>
      </DirBrowser>
      <p class="pick-target">目标目录：<b>/{{ moveTarget || '(根)' }}</b></p>
      <p v-if="noOpCount" class="hint">其中 {{ noOpCount }} 项已在目标目录，将自动跳过。</p>
      <div v-if="conflicts.length" class="conflict">
        <p>⚠ {{ conflicts.length }} 个文件在目标目录重名：</p>
        <ul><li v-for="c in conflicts.slice(0, 8)" :key="c.path">{{ c.name }}</li></ul>
        <p>请选择处理方式：</p>
        <button :disabled="busy" @click="resolve('skip')">跳过重名</button>
        <button :disabled="busy" @click="resolve('rename')">重命名加后缀</button>
        <button :disabled="busy" class="danger" @click="resolve('overwrite')">全部覆盖</button>
      </div>
      <button v-else :disabled="busy" @click="confirm">确认</button>
      <button @click="close">取消</button>

      <!-- 新建文件夹对话框：复用文件视图同款控件，叠在移动对话框之上 -->
      <NewFolderDialog
        v-model:show="showNewFolder"
        :parent="browsePath"
        @done="onNewFolderDone"
      />
    </div>
  </div>
</template>

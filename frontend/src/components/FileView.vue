<script setup lang="ts">
import { ref, watch, onMounted, computed, nextTick } from 'vue'
import { type Asset } from '../api'
import { normalizeSelection, scrollTopForNavigate, selectionAfterAction, type SelectAction } from '../logic'
import { versionOf } from '../assetVersion'
import { useSelection } from '../composables/useSelection'
import { useDirList } from '../composables/useDirList'
import { deleteSelected, prepareMoveContext } from '../composables/useAssetActions'
import { getAutoExitSelectMode } from '../composables/useSettings'
import MoveDialog from './MoveDialog.vue'
import RenameDialog from './RenameDialog.vue'
import DirBrowser from './DirBrowser.vue'
import NewFolderDialog from './NewFolderDialog.vue'

const props = defineProps<{ highlight: string; dir?: string }>()
const emit = defineEmits<{
  open: [list: Asset[], index: number, origin: 'file']
  'dir-change': [d: string]
  'view-photos': [path: string]
  'selection-change': [s: { selectMode: boolean; count: number; total: number }]
}>()

// 唯一数据源：目录内容由本视图持有并直接喂给 DirBrowser（渲染源 === 数据源）。
// 删除/移动后就地过滤同一份数组，渲染立即跟随，不再有「父级过滤副本、子组件仍渲染原件」的问题。
const { path, dirs, files, total, allPaths, load, removePaths: removeItems } = useDirList({
  // 每次加载完成只清选择集，不退出选择模式（移动/删除后刷新不误踢出）
  onLoaded: () => clearSelection(),
})

const moveInitial = ref('')
const moveFallbacks = ref<string[]>([])
const showMove = ref(false)

// 重命名对话框状态：单个选中项的路径 / 名称 / 类型，从当前数据源里取。
const showRename = ref(false)
const renamePath = ref('')
const renameName = ref('')
const renameIsDir = ref(false)
const renameHighlight = ref('')

// 新建文件夹：在当前浏览目录下创建，成功后刷新并高亮定位。
const showNewFolder = ref(false)
const newFolderHighlight = ref('')
const activeHighlight = computed(() => renameHighlight.value || newFolderHighlight.value || props.highlight)

// 公共选择层：三类行（媒体 / 非媒体 / 文件夹）一视同仁，长按或「选择」进入。
const {
  selectMode, selected, allSelected,
  toggle, removePaths, toggleAll, setSelection,
  enterSelectMode, exitSelectMode, clearSelection,
  onTouchStart, onTouchEnd, onTouchMove, onContextMenu,
} = useSelection({
  getAllPaths: () => allPaths.value,
  getTotal: () => total.value,
  onChange: (s) => emit('selection-change', s),
})

// === 目录导航滚动位置（Q4=b / Q8）：下钻归零、上溯恢复进入前的位置 ===
// 滚动宿主是 .main（overflow-y:auto），与 Timeline 一致。
const rootEl = ref<HTMLElement | null>(null)
const scrollMemo = ref<Record<string, number>>({}) // path -> 离开时的 scrollTop

function scrollHost(): HTMLElement | null {
  return (rootEl.value?.parentElement as HTMLElement) ?? null
}

// 目录导航：DirBrowser 只上报点击，加载由本视图在唯一数据源上完成
function onNavigate(p: string) {
  const host = scrollHost()
  const from = path.value
  const decision = scrollTopForNavigate(from, p, scrollMemo.value, host?.scrollTop ?? 0)
  scrollMemo.value = decision.memo
  exitSelectMode()
  load(p).then(() => nextTick(() => { if (host) host.scrollTop = decision.top }))
  emit('dir-change', p)
}
function viewPhotos(d: string) { emit('view-photos', d) }
// 长按补发的 click 已由 DirBrowser 统一吞掉，这里直接 toggle。
function onToggle(p: string) { toggle(p) }

function openMedia(f: any) {
  const list: Asset[] = files.value.filter(x => x.is_media).map(x => ({
    id: 0, path: x.path,
    media_type: (x.ext === '.mp4' || x.ext === '.mov' || x.ext === '.avi' || x.ext === '.mts') ? 'video' : (x.ext === '.cr2' ? 'cr2' : 'image'),
    taken_at: 0, width: 0, height: 0, size: x.size,
    thumb_url: `/api/thumb?path=${encodeURIComponent(x.path)}&size=320&v=${versionOf(x.path)}`,
    preview_url: `/api/thumb?path=${encodeURIComponent(x.path)}&size=1024&v=${versionOf(x.path)}`,
  }))
  const idx = list.findIndex(x => x.path === f.path)
  if (idx < 0) return   // 已被移走/删除的残留行（理论上不该出现，防呆）
  emit('open', list, idx, 'file')
}

/** 打开移动对话框：不再调用 api.dirs()（全树扫描的慢源），目录数据由 useDirList 逐层加载。 */
function openMove() {
  if (!selected.value.size) return
  const ctx = prepareMoveContext(path.value)
  moveInitial.value = ctx.initial
  moveFallbacks.value = ctx.fallbacks
  showMove.value = true
}

/** 就地移除已删除/已搬走的项：过滤唯一数据源，渲染与计数同步更新。 */
function syncRemoved(paths: string[]) {
  if (!paths.length) return
  removePaths(paths)     // 选择集 / 计数
  removeItems(paths)     // 数据源 → DirBrowser 立即少一行
}

/** 打开新建文件夹对话框：在当前浏览目录下创建（选择态下不显示入口，这里再防一手）。 */
function openNewFolder() {
  if (selectMode.value) return
  showNewFolder.value = true
}

/** 新建完成：刷新当前目录（新目录按 name 重排会跳位），并高亮定位到新路径。 */
async function onNewFolderDone(p: string) {
  await load(path.value)
  newFolderHighlight.value = p
  setTimeout(() => { newFolderHighlight.value = '' }, 3000)
}

/** 打开重命名对话框：仅在单选时由底部栏触发，名称/类型从数据源取。 */
function openRename() {
  if (selected.value.size !== 1) return
  const p = [...selected.value][0]
  const dir = dirs.value.find(d => d.path === p)
  const file = files.value.find(f => f.path === p)
  renamePath.value = p
  renameName.value = dir?.name || file?.name || p.split('/').pop() || p
  renameIsDir.value = !!dir
  showRename.value = true
}

/**
 * 操作成功后的统一收尾：先按决策定位（重命名滚动到新路径），再按开关决定是否退出选择模式。
 * 关闭开关时等价于改造前的既有行为（重命名保留选中新路径、移动/删除保持选择模式）。
 */
function finishAction(action: SelectAction, newPath = '') {
  const decision = selectionAfterAction(getAutoExitSelectMode(), action, newPath)
  if (decision.focusPath) {
    setSelection([decision.focusPath])
    renameHighlight.value = decision.focusPath
    setTimeout(() => { renameHighlight.value = '' }, 3000)
  }
  if (decision.exit) exitSelectMode()
}

/** 重命名完成：重新加载当前目录（按 name 重排会跳位），定位到新路径，再按开关收尾。 */
async function onRenameDone(r: { oldPath: string; newPath: string; isDir: boolean }) {
  await load(path.value)
  finishAction('rename', r.newPath)
}

/** 移动完成：与删除同一条同步路径，再按开关收尾。 */
function onMoveDone(movedPaths: string[]) {
  syncRemoved(movedPaths)
  finishAction('move')
}

/** 删除：公共预扫 + 确认 + 分批入回收站；仅移除成功项并按开关收尾。 */
async function doDelete() {
  if (!selected.value.size) return
  const paths = normalizeSelection([...selected.value])
  const r = await deleteSelected(paths)
  if (!r) return
  const retained = new Set([...r.outcome.failed_paths, ...r.remaining_paths])
  syncRemoved(paths.filter(p => !retained.has(p)))
  finishAction('delete')
}

/** 重复文件清理后：就地移除已入回收站的项，并按开关收尾选择模式。 */
function afterDuplicateClean(paths: string[]) {
  if (!paths.length) return
  syncRemoved(paths)
  finishAction('delete')
}

defineExpose({ openMove, doDelete, openRename, syncRemoved, selectedPaths: () => [...selected.value], afterDuplicateClean })

// 外部（URL/popstate）改变目录时同步：与本视图当前目录不同才加载，避免回环重载。
watch(() => props.dir, (d) => {
  if (d === undefined || d === path.value) return
  const host = scrollHost()
  const from = path.value
  const decision = scrollTopForNavigate(from, d, scrollMemo.value, host?.scrollTop ?? 0)
  scrollMemo.value = decision.memo
  exitSelectMode()
  load(d).then(() => nextTick(() => { if (host) host.scrollTop = decision.top }))
})
onMounted(() => load(props.dir || ''))
</script>

<template>
  <div class="fileview" ref="rootEl">
    <DirBrowser
      :path="path"
      :dirs="dirs"
      :files="files"
      :highlight="activeHighlight"
      :select-mode="selectMode"
      :selected="selected"
      action-label="看图"
      :on-touch-start-h="onTouchStart"
      :on-touch-end-h="onTouchEnd"
      :on-touch-move-h="onTouchMove"
      @navigate="onNavigate"
      @toggle="onToggle"
      @action="viewPhotos"
      @open-media="openMedia"
      @contextmenu="onContextMenu"
    >
      <template #toolbar>
        <template v-if="!selectMode">
          <button class="fv-select-btn" @click="openNewFolder">＋ 新建文件夹</button>
          <button class="fv-select-btn" @click="enterSelectMode()">选择</button>
        </template>
        <div v-else class="fv-selinfo">
          <span class="fv-selcount">已选 {{ selected.size }} / 共 {{ total }} 项</span>
          <button @click="toggleAll">{{ allSelected ? '取消全选' : '全选' }}</button>
          <button @click="exitSelectMode">取消</button>
        </div>
      </template>
    </DirBrowser>

    <!-- 公共移动对话框 -->
    <MoveDialog
      v-model:show="showMove"
      :paths="normalizeSelection([...selected])"
      :initial="moveInitial"
      :fallbacks="moveFallbacks"
      @done="onMoveDone"
    />

    <!-- 公共重命名对话框 -->
    <RenameDialog
      v-model:show="showRename"
      :path="renamePath"
      :name="renameName"
      :is-dir="renameIsDir"
      @done="onRenameDone"
    />

    <!-- 新建文件夹对话框：文件视图用；移动对话框内也复用同一控件 -->
    <NewFolderDialog
      v-model:show="showNewFolder"
      :parent="path"
      @done="onNewFolderDone"
    />
  </div>
</template>

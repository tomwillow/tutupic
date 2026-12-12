<script setup lang="ts">
import { ref, watch, onMounted } from 'vue'
import { type Asset } from '../api'
import { normalizeSelection } from '../logic'
import { useSelection } from '../composables/useSelection'
import { useDirList } from '../composables/useDirList'
import { deleteSelected, prepareMoveContext } from '../composables/useAssetActions'
import MoveDialog from './MoveDialog.vue'
import DirBrowser from './DirBrowser.vue'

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
const moveBlocked = ref<(p: string) => boolean>(() => false)
const showMove = ref(false)

// 公共选择层：三类行（媒体 / 非媒体 / 文件夹）一视同仁，长按或「选择」进入。
const {
  selectMode, selected, allSelected,
  toggle, removePaths, toggleAll,
  enterSelectMode, exitSelectMode, clearSelection,
  onTouchStart, onTouchEnd, onTouchMove, onContextMenu,
} = useSelection({
  getAllPaths: () => allPaths.value,
  getTotal: () => total.value,
  onChange: (s) => emit('selection-change', s),
})

// 目录导航：DirBrowser 只上报点击，加载由本视图在唯一数据源上完成
function onNavigate(p: string) {
  exitSelectMode()
  load(p)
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
    thumb_url: `/api/thumb?path=${encodeURIComponent(x.path)}&size=320`,
    preview_url: `/api/thumb?path=${encodeURIComponent(x.path)}&size=1024`,
  }))
  const idx = list.findIndex(x => x.path === f.path)
  if (idx < 0) return   // 已被移走/删除的残留行（理论上不该出现，防呆）
  emit('open', list, idx, 'file')
}

/** 打开移动对话框：不再调用 api.dirs()（全树扫描的慢源），目录数据由 useDirList 逐层加载。 */
function openMove() {
  if (!selected.value.size) return
  const ctx = prepareMoveContext(normalizeSelection([...selected.value]), path.value)
  moveInitial.value = ctx.initial
  moveFallbacks.value = ctx.fallbacks
  moveBlocked.value = ctx.blocked
  showMove.value = true
}

/** 就地移除已删除/已搬走的项：过滤唯一数据源，渲染与计数同步更新。 */
function syncRemoved(paths: string[]) {
  if (!paths.length) return
  removePaths(paths)     // 选择集 / 计数
  removeItems(paths)     // 数据源 → DirBrowser 立即少一行
}

/** 移动完成：与删除同一条同步路径。 */
function onMoveDone(movedPaths: string[]) { syncRemoved(movedPaths) }

/** 删除：公共预扫 + 确认 + 入回收站；成功后就地移除。 */
async function doDelete() {
  if (!selected.value.size) return
  const paths = normalizeSelection([...selected.value])
  if (!(await deleteSelected(paths))) return
  syncRemoved(paths)
}

defineExpose({ openMove, doDelete, syncRemoved })

// 外部（URL/popstate）改变目录时同步：与本视图当前目录不同才加载，避免回环重载。
watch(() => props.dir, (d) => {
  if (d === undefined || d === path.value) return
  exitSelectMode()
  load(d)
})
onMounted(() => load(props.dir || ''))
</script>

<template>
  <div class="fileview">
    <DirBrowser
      :path="path"
      :dirs="dirs"
      :files="files"
      :highlight="highlight"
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
        <button v-if="!selectMode" class="fv-select-btn" @click="enterSelectMode()">选择</button>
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
      :blocked="moveBlocked"
      @done="onMoveDone"
    />
  </div>
</template>

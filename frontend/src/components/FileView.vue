<script setup lang="ts">
import { ref, computed, watch } from 'vue'
import { api, type Asset } from '../api'
import { normalizeSelection } from '../logic'
import { useSelection } from '../composables/useSelection'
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

const path = ref(props.dir || '')
// 数据镜像：DirBrowser 加载后回填，供 useSelection 与 openMedia 使用。
const dirs = ref<{ name: string; path: string }[]>([])
const files = ref<any[]>([])
const moveInitial = ref('')
const moveFallbacks = ref<string[]>([])
const moveBlocked = ref<(p: string) => boolean>(() => false)
const showMove = ref(false)

const total = computed(() => dirs.value.length + files.value.length)
const allPaths = computed(() => [...dirs.value.map(d => d.path), ...files.value.map(f => f.path)])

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

// DirBrowser 每次加载完成回填镜像；只清选择集，不退出选择模式（移动/删除后刷新不误踢出）。
function onLoaded(p: { dirs: { name: string; path: string }[]; files: any[] }) {
  dirs.value = p.dirs
  files.value = p.files
  clearSelection()
}
function onNavigate(p: string) {
  path.value = p
  exitSelectMode()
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
  emit('open', list, idx, 'file')
}

/** 打开移动对话框：不再调用 api.dirs()（全树扫描的慢源），目录数据由 DirBrowser 逐层加载。 */
function openMove() {
  if (!selected.value.size) return
  const ctx = prepareMoveContext(normalizeSelection([...selected.value]), path.value)
  moveInitial.value = ctx.initial
  moveFallbacks.value = ctx.fallbacks
  moveBlocked.value = ctx.blocked
  showMove.value = true
}

/** 移动完成：就地移除被搬走的路径，保留当前目录其余内容与滚动位置。 */
function onMoveDone(movedPaths: string[]) {
  if (!movedPaths.length) return
  removePaths(movedPaths)
  files.value = files.value.filter(f => !movedPaths.includes(f.path))
  dirs.value = dirs.value.filter(d => !movedPaths.includes(d.path))
}

/** 就地移除已删除/已搬走的项（供查看器内删除同步调用）。 */
function syncRemoved(paths: string[]) {
  if (!paths.length) return
  removePaths(paths)
  files.value = files.value.filter(f => !paths.includes(f.path))
  dirs.value = dirs.value.filter(d => !paths.includes(d.path))
}

/** 删除：公共预扫 + 确认 + 入回收站；成功后就地移除。 */
async function doDelete() {
  if (!selected.value.size) return
  const paths = normalizeSelection([...selected.value])
  if (!(await deleteSelected(paths))) return
  syncRemoved(paths)
}

defineExpose({ openMove, doDelete, syncRemoved })

// 外部（URL/popstate）改变目录时同步：DirBrowser watch initial 会重载，这里只同步路径与选择态。
watch(() => props.dir, (d) => {
  if (d !== undefined && d !== path.value) { exitSelectMode(); path.value = d }
})
</script>

<template>
  <div class="fileview">
    <DirBrowser
      :initial="path"
      :highlight="highlight"
      :select-mode="selectMode"
      :selected="selected"
      action-label="看图"
      :on-touch-start-h="onTouchStart"
      :on-touch-end-h="onTouchEnd"
      :on-touch-move-h="onTouchMove"
      @loaded="onLoaded"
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

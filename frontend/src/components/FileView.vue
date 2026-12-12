<script setup lang="ts">
import { ref, computed, onMounted, watch, nextTick } from 'vue'
import { api, type Asset } from '../api'
import { buildBreadcrumbs, normalizeSelection } from '../logic'
import { useSelection } from '../composables/useSelection'
import { deleteSelected, fileMoveTargets } from '../composables/useAssetActions'
import MoveDialog from './MoveDialog.vue'

const props = defineProps<{ highlight: string; dir?: string }>()
const emit = defineEmits<{
  open: [list: Asset[], index: number, origin: 'file']
  'dir-change': [d: string]
  'view-photos': [path: string]
  'selection-change': [s: { selectMode: boolean; count: number; total: number }]
}>()

const path = ref(props.dir || '')
const dirs = ref<{ name: string; path: string }[]>([])
const files = ref<any[]>([])
const moveTargets = ref<string[]>([])
const defaultMoveTarget = ref('')
const showMove = ref(false)
const crumbsEl = ref<HTMLElement | null>(null)

const crumbs = computed(() => buildBreadcrumbs(path.value))
const total = computed(() => dirs.value.length + files.value.length)
const allPaths = computed(() => [...dirs.value.map(d => d.path), ...files.value.map(f => f.path)])

// 公共选择层：三类行（媒体 / 非媒体 / 文件夹）一视同仁，长按或「选择」进入。
const {
  selectMode, selected, allSelected,
  toggle, removePaths, toggleAll,
  enterSelectMode, exitSelectMode, clearSelection,
  onTouchStart, onTouchEnd, onTouchMove, consumePress, onContextMenu,
} = useSelection({
  getAllPaths: () => allPaths.value,
  getTotal: () => total.value,
  onChange: (s) => emit('selection-change', s),
})

async function load() {
  const r = await api.files(path.value)
  // 防御后端偶发 null 字段（历史 bug：nil slice 序列化为 null），
  // 否则 total/allPaths 等 computed 读 .length/.map 会崩，导致点击无响应。
  dirs.value = r.dirs ?? []
  files.value = r.files ?? []
  // 只清选择集，不退出选择模式（移动/删除后刷新不误踢出）
  clearSelection()
  // 首屏插队：当前目录的媒体文件缩略图优先生成
  const mediaPaths = files.value.filter(x => x.is_media).slice(0, 60).map(x => x.path)
  if (mediaPaths.length) api.promoteTasks(mediaPaths).catch(() => {})
  scrollCrumbsRight()
}

function scrollCrumbsRight() {
  nextTick(() => {
    const el = crumbsEl.value
    if (el) el.scrollLeft = el.scrollWidth
  })
}

function navigate(p: string) {
  exitSelectMode()
  path.value = p
  emit('dir-change', p)
  load()
}
function enter(d: { path: string }) { navigate(d.path) }
function viewPhotos(d: { path: string }) { emit('view-photos', d.path) }

/** 行单击：普通态按类型分流，选择态一律 toggle。 */
function onRowClick(item: any) {
  if (consumePress()) return // 长按补发的 click 吞掉
  if (selectMode.value) { toggle(item.path); return }
  if (item.path && dirs.value.some(d => d.path === item.path)) { enter(item); return }
  if (item.is_media) { openMedia(item); return }
  // 非媒体 📄 普通态静默
}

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

/** 打开移动对话框：准备 targets 与默认目标，UI 交给公共 MoveDialog。 */
async function openMove() {
  if (!selected.value.size) return
  const r = await api.dirs()
  const prepared = fileMoveTargets(
    normalizeSelection([...selected.value]), r.dirs, path.value,
    (p) => dirs.value.some(d => d.path === p),
  )
  moveTargets.value = prepared.targets
  defaultMoveTarget.value = prepared.defaultTarget
  showMove.value = true
}

/** 移动完成：视图只需就地移除被搬走的路径，保留当前目录其余内容与滚动位置。 */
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

// 供 App 底部选择控件调用
defineExpose({ openMove, doDelete, syncRemoved })

watch(() => props.highlight, async (p) => {
  if (!p) return
  await nextTick()
  const el = document.querySelector(`[data-path="${CSS.escape(p)}"]`)
  if (el) el.scrollIntoView({ behavior: 'smooth', block: 'center' })
})
// 外部（URL/popstate）改变目录时同步：显式退出选择模式
watch(() => props.dir, (d) => {
  if (d !== undefined && d !== path.value) { exitSelectMode(); path.value = d; load() }
})
watch(path, scrollCrumbsRight)

onMounted(load)
</script>

<template>
  <div class="fileview">
    <div class="fv-topbar sticky-top">
      <!-- 全路径面包屑：每段可点，当前段不可点；横向滚动 -->
      <div class="fv-crumbs" ref="crumbsEl">
        <template v-for="(c, i) in crumbs" :key="c.path || '__root'">
          <span v-if="i > 0" class="fv-crumb-sep">/</span>
          <button class="fv-crumb" :class="{ current: i === crumbs.length - 1 }"
                  :disabled="i === crumbs.length - 1" @click="navigate(c.path)">{{ c.name }}</button>
        </template>
      </div>
      <button v-if="!selectMode" class="fv-select-btn" @click="enterSelectMode()">选择</button>
      <!-- 顶部选择栏：仅多选模式 -->
      <div v-if="selectMode" class="fv-selinfo">
        <span class="fv-selcount">已选 {{ selected.size }} / 共 {{ total }} 项</span>
        <button @click="toggleAll">{{ allSelected ? '取消全选' : '全选' }}</button>
        <button @click="exitSelectMode">取消</button>
      </div>
    </div>

    <div class="fv-list" @contextmenu="onContextMenu">
      <div v-for="d in dirs" :key="d.path" class="fv-item dir" :data-path="d.path"
           :class="{ selected: selected.has(d.path) }"
           @click="onRowClick(d)"
           @touchstart="onTouchStart(d.path)" @touchend="onTouchEnd" @touchmove="onTouchMove">
        <input v-if="selectMode" type="checkbox" :checked="selected.has(d.path)" @click.stop="toggle(d.path)" />
        <span class="ico">📁</span>
        <span class="name">{{ d.name }}</span>
        <button v-if="!selectMode" class="view-photos" @click.stop="viewPhotos(d)">看图</button>
      </div>
      <div v-for="f in files" :key="f.path" class="fv-item file" :data-path="f.path"
           :class="{ selected: selected.has(f.path), 'not-media': !f.is_media }"
           @click="onRowClick(f)"
           @touchstart="onTouchStart(f.path)" @touchend="onTouchEnd" @touchmove="onTouchMove">
        <input v-if="selectMode" type="checkbox" :checked="selected.has(f.path)" @click.stop="toggle(f.path)" />
        <span v-if="f.is_media" class="thumb">
          <img v-if="f.ext !== '.mp4' && f.ext !== '.mov' && f.ext !== '.avi' && f.ext !== '.mts'"
               :src="`/api/thumb?path=${encodeURIComponent(f.path)}&size=320`" loading="lazy" />
          <span v-else>🎬</span>
        </span>
        <span v-else class="ico">📄</span>
        <span class="name">{{ f.name }}</span>
        <span class="size">{{ (f.size / 1024 / 1024).toFixed(1) }}M</span>
      </div>
    </div>

    <!-- 公共移动对话框 -->
    <MoveDialog
      v-model:show="showMove"
      :paths="normalizeSelection([...selected])"
      :targets="moveTargets"
      :default-target="defaultMoveTarget"
      @done="onMoveDone"
    />
  </div>
</template>

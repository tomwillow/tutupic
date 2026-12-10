<script setup lang="ts">
import { ref, computed, onMounted, watch, nextTick } from 'vue'
import { api, type Asset } from '../api'
import {
  buildBreadcrumbs, normalizeSelection, toggleAllSelected, filterMoveTargets,
} from '../logic'
import { toast } from '../toast'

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
const selected = ref<Set<string>>(new Set())
// 选择模式：三类行（媒体 / 非媒体 / 文件夹）一视同仁，长按或「选择」进入
const selectMode = ref(false)
let pressTimer: number | null = null
let pressFired = false
const allDirs = ref<string[]>([])
const moveTargets = ref<string[]>([])
const showMove = ref(false)
const moveTarget = ref('')
const conflicts = ref<any[]>([])
const moveResult = ref('')
const crumbsEl = ref<HTMLElement | null>(null)

const crumbs = computed(() => buildBreadcrumbs(path.value))
const total = computed(() => dirs.value.length + files.value.length)
const allPaths = computed(() => [...dirs.value.map(d => d.path), ...files.value.map(f => f.path)])
const allSelected = computed(() => total.value > 0 && selected.value.size === total.value)

function emitSel() {
  emit('selection-change', {
    selectMode: selectMode.value,
    count: selected.value.size,
    total: total.value,
  })
}

async function load() {
  const r = await api.files(path.value)
  // 防御后端偶发 null 字段（历史 bug：nil slice 序列化为 null），
  // 否则 total/allPaths 等 computed 读 .length/.map 会崩，导致点击无响应。
  dirs.value = r.dirs ?? []
  files.value = r.files ?? []
  // 只清选择集，不退出选择模式（移动/删除后刷新不误踢出）
  selected.value = new Set()
  emitSel()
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

function toggle(p: string) {
  const s = new Set(selected.value)
  if (s.has(p)) s.delete(p); else s.add(p)
  selected.value = s
  emitSel()
}

function onToggleAll() {
  selected.value = new Set(toggleAllSelected(allPaths.value, selected.value.size))
  emitSel()
}

function enterSelectMode(p?: string) {
  selectMode.value = true
  if (p) toggle(p)
  emitSel()
}
function exitSelectMode() {
  selectMode.value = false
  selected.value = new Set()
  emitSel()
}

/** 行单击：普通态按类型分流，选择态一律 toggle。 */
function onRowClick(item: any) {
  if (pressFired) { pressFired = false; return } // 长按补发的 click 吞掉
  if (selectMode.value) { toggle(item.path); return }
  if (item.path && dirs.value.some(d => d.path === item.path)) { enter(item); return }
  if (item.is_media) { openMedia(item); return }
  // 非媒体 📄 普通态静默
}

/** 任意行长按 500ms 进入选择模式并自动勾选该项。 */
function onTouchStart(item: any) {
  pressFired = false
  clearPress()
  const p = item.path
  pressTimer = window.setTimeout(() => {
    pressFired = true
    enterSelectMode(p)
  }, 500)
}
function clearPress() { if (pressTimer !== null) { clearTimeout(pressTimer); pressTimer = null } }
function onTouchEnd() { clearPress() }
function onTouchMove() { clearPress() }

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

/** 当前选中项里属于目录的路径（当前目录的直接子目录）。 */
function selectedDirs(): string[] {
  return dirs.value.filter(d => selected.value.has(d.path)).map(d => d.path)
}

async function openMove() {
  if (!selected.value.size) return
  const r = await api.dirs()
  allDirs.value = r.dirs
  moveTargets.value = filterMoveTargets(r.dirs, selectedDirs())
  // 默认目标 = 上级（避免原地移动），无上级则回落根
  const parts = path.value.split('/').filter(Boolean)
  parts.pop()
  moveTarget.value = parts.join('/')
  conflicts.value = []
  moveResult.value = ''
  showMove.value = true
}

async function scanMove() {
  const r = await api.moveScan(normalizeSelection([...selected.value]), moveTarget.value)
  conflicts.value = r.conflicts
}

async function doMove(conflict: string) {
  const r = await api.moveExecute(normalizeSelection([...selected.value]), moveTarget.value, conflict)
  if (r.backed_up > 0) toast(`已覆盖，原目录已备份到回收站（${r.backed_up} 个文件）`)
  moveResult.value = `已移动 ${r.moved} 个，跳过 ${r.skipped} 个`
  setTimeout(async () => { showMove.value = false; await load() }, 800)
}

async function doDelete() {
  if (!selected.value.size) return
  const paths = normalizeSelection([...selected.value])
  // 预扫递归影响：文件夹要显示会影响多少文件，避免盲删整棵子树
  let confirmMsg = `删除选中的 ${paths.length} 项到回收站？`
  try {
    const info = await api.affectCount(paths)
    if (info.dirs > 0) {
      const names = info.dir_names.slice(0, 5).join('、')
      confirmMsg = `选中的 ${paths.length} 项含 ${info.dirs} 个文件夹：${names}${info.dir_names.length > 5 ? '…' : ''}\n` +
        `将递归移入回收站 ${info.count} 个文件（其中媒体 ${info.media} 个）。确认删除？`
    }
  } catch { /* 预扫失败仍允许基于路径数量的确认 */ }
  if (!confirm(confirmMsg)) return
  const r = await api.deleteAssets(paths)
  toast(`已移入回收站 ${r.moved_to_trash} 项`)
  await load()
}

// 供 App 底部选择控件调用
defineExpose({ openMove, doDelete })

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
    <div class="fv-topbar">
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
        <button @click="onToggleAll">{{ allSelected ? '取消全选' : '全选' }}</button>
        <button @click="exitSelectMode">取消</button>
      </div>
    </div>

    <div class="fv-list">
      <div v-for="d in dirs" :key="d.path" class="fv-item dir" :data-path="d.path"
           :class="{ selected: selected.has(d.path) }"
           @click="onRowClick(d)"
           @touchstart="onTouchStart(d)" @touchend="onTouchEnd" @touchmove="onTouchMove">
        <input v-if="selectMode" type="checkbox" :checked="selected.has(d.path)" @click.stop="toggle(d.path)" />
        <span class="ico">📁</span>
        <span class="name">{{ d.name }}</span>
        <button v-if="!selectMode" class="view-photos" @click.stop="viewPhotos(d)">看图</button>
      </div>
      <div v-for="f in files" :key="f.path" class="fv-item file" :data-path="f.path"
           :class="{ selected: selected.has(f.path), 'not-media': !f.is_media }"
           @click="onRowClick(f)"
           @touchstart="onTouchStart(f)" @touchend="onTouchEnd" @touchmove="onTouchMove">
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

    <!-- 移动对话框 -->
    <div v-if="showMove" class="modal-mask" @click.self="showMove = false">
      <div class="modal">
        <h2>移动到目录</h2>
        <label>目标目录：</label>
        <select v-model="moveTarget">
          <option v-for="d in moveTargets" :key="d" :value="d">/{{ d || '(根)' }}</option>
        </select>
        <button @click="scanMove">预扫重名</button>
        <div v-if="conflicts.length" class="conflict">
          <p>⚠ {{ conflicts.length }} 个文件在目标目录重名：</p>
          <ul><li v-for="c in conflicts.slice(0, 8)" :key="c.path">{{ c.name }}</li></ul>
          <p>请选择处理方式：</p>
          <button @click="doMove('skip')">跳过重名</button>
          <button @click="doMove('rename')">重命名加后缀</button>
          <button class="danger" @click="doMove('overwrite')">全部覆盖</button>
        </div>
        <button v-else-if="!moveResult" @click="doMove('skip')">确认移动（无重名）</button>
        <p v-if="moveResult">{{ moveResult }}</p>
        <button @click="showMove = false">关闭</button>
      </div>
    </div>
  </div>
</template>

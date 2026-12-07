<script setup lang="ts">
import { ref, onMounted, watch, nextTick } from 'vue'
import { api, type Asset } from '../api'

const props = defineProps<{ highlight: string; dir?: string }>()
const emit = defineEmits<{
  open: [list: Asset[], index: number, origin: 'file']
  'dir-change': [d: string]
}>()

const path = ref(props.dir || '')
const dirs = ref<{ name: string; path: string }[]>([])
const files = ref<any[]>([])
const selected = ref<Set<string>>(new Set())
const allDirs = ref<string[]>([])
const showMove = ref(false)
const moveTarget = ref('')
const conflicts = ref<any[]>([])
const moveResult = ref('')

async function load() {
  const r = await api.files(path.value)
  dirs.value = r.dirs
  files.value = r.files
  selected.value = new Set()
  // 首屏插队：当前目录的媒体文件缩略图优先生成
  const mediaPaths = files.value.filter(x => x.is_media).slice(0, 60).map(x => x.path)
  if (mediaPaths.length) api.promoteTasks(mediaPaths).catch(() => {})
}

function navigate(p: string) { path.value = p; emit('dir-change', p); load() }
function enter(d: { path: string }) { navigate(d.path) }
function goUp() {
  const parts = path.value.split('/').filter(Boolean)
  parts.pop()
  navigate(parts.join('/'))
}
function goRoot() { navigate('') }

function toggle(p: string) {
  const s = selected.value
  if (s.has(p)) s.delete(p); else s.add(p)
  selected.value = new Set(s)
}
function selectAllMedia() {
  const s = new Set<string>()
  for (const f of files.value) if (f.is_media) s.add(f.path)
  selected.value = s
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

async function openMove() {
  const r = await api.dirs()
  allDirs.value = r.dirs
  moveTarget.value = path.value
  conflicts.value = []
  moveResult.value = ''
  showMove.value = true
}

async function scanMove() {
  const r = await api.moveScan([...selected.value], moveTarget.value)
  conflicts.value = r.conflicts
}

async function doMove(conflict: string) {
  const r = await api.moveExecute([...selected.value], moveTarget.value, conflict)
  moveResult.value = `已移动 ${r.moved} 个，跳过 ${r.skipped} 个`
  setTimeout(async () => { showMove.value = false; await load() }, 800)
}

async function doDelete() {
  if (!confirm(`删除选中的 ${selected.value.size} 个文件到回收站？`)) return
  const r = await api.deleteAssets([...selected.value])
  alert(`已移入回收站 ${r.moved_to_trash} 个`)
  load()
}

watch(() => props.highlight, async (p) => {
  if (!p) return
  await nextTick()
  const el = document.querySelector(`[data-path="${CSS.escape(p)}"]`)
  if (el) el.scrollIntoView({ behavior: 'smooth', block: 'center' })
})
// 外部（URL/popstate）改变目录时同步
watch(() => props.dir, (d) => {
  if (d !== undefined && d !== path.value) { path.value = d; load() }
})

onMounted(load)
</script>

<template>
  <div class="fileview">
    <div class="fv-toolbar">
      <button @click="goUp" :disabled="!path">↑ 上级</button>
      <button @click="goRoot">🏠 根</button>
      <span class="crumb">/{{ path }}</span>
      <span class="spacer"></span>
      <button v-if="selected.size" @click="selectAllMedia">全选媒体</button>
      <button v-if="selected.size" @click="openMove">移动到…</button>
      <button v-if="selected.size" class="danger" @click="doDelete">删除</button>
    </div>

    <div class="fv-list">
      <div v-for="d in dirs" :key="d.path" class="fv-item dir" @dblclick="enter(d)">
        <span class="ico">📁</span>
        <span class="name" @click="enter(d)">{{ d.name }}</span>
      </div>
      <div v-for="f in files" :key="f.path" class="fv-item file" :data-path="f.path"
           :class="{ selected: selected.has(f.path) }" @click="f.is_media && toggle(f.path)">
        <input v-if="f.is_media" type="checkbox" :checked="selected.has(f.path)" @click.stop="toggle(f.path)" />
        <span v-if="f.is_media" class="thumb">
          <img v-if="f.ext !== '.mp4' && f.ext !== '.mov' && f.ext !== '.avi' && f.ext !== '.mts'" :src="`/api/thumb?path=${encodeURIComponent(f.path)}&size=320`" loading="lazy" />
          <span v-else>🎬</span>
        </span>
        <span v-else class="ico">📄</span>
        <span class="name" @dblclick="f.is_media && openMedia(f)">{{ f.name }}</span>
        <span class="size">{{ (f.size / 1024 / 1024).toFixed(1) }}M</span>
      </div>
    </div>

    <div v-if="selected.size" class="selbar">已选 {{ selected.size }} 项</div>

    <!-- 移动对话框 -->
    <div v-if="showMove" class="modal-mask" @click.self="showMove = false">
      <div class="modal">
        <h2>移动到目录</h2>
        <label>目标目录：</label>
        <select v-model="moveTarget">
          <option v-for="d in allDirs" :key="d" :value="d">/{{ d || '(根)' }}</option>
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

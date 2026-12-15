<script setup lang="ts">
import { ref, onMounted, watch, computed } from 'vue'
import { api, type Asset } from './api'
import { parseState, buildQuery, type ViewState } from './logic'
import Timeline from './components/Timeline.vue'
import FileView from './components/FileView.vue'
import SelectionBar from './components/SelectionBar.vue'
import Viewer from './components/Viewer.vue'
import UploadPanel from './components/UploadPanel.vue'
import TrashPanel from './components/TrashPanel.vue'
import { toasts } from './toast'

// 从 URL 初始化（刷新可恢复 tab/分类/目录）
const initial = parseState(window.location.search)
const tab = ref<ViewState['tab']>(initial.tab)
const category = ref(initial.category)
const dir = ref(initial.dir)
const showUpload = ref(initial.upload)
const showTrash = ref(initial.trash)
const showSettings = ref(false)
const stats = ref<Record<string, number>>({})

// 公共选择态：不区分来源（文件 / 照片），由当前激活视图上报。
const fileViewRef = ref<InstanceType<typeof FileView> | null>(null)
const timelineRef = ref<InstanceType<typeof Timeline> | null>(null)
const selectionState = ref({ active: false, count: 0, total: 0 })
function onSelection(s: { selectMode: boolean; count: number; total: number }) {
  selectionState.value = { active: s.selectMode, count: s.count, total: s.total }
}
function clearSelectionState() {
  selectionState.value = { active: false, count: 0, total: 0 }
}

// 底部选择栏动作 → 派发到当前视图
function onBarMove() {
  if (tab.value === 'file') fileViewRef.value?.openMove()
  else if (tab.value === 'photo') timelineRef.value?.openMove()
}
function onBarDelete() {
  if (tab.value === 'file') fileViewRef.value?.doDelete()
  else if (tab.value === 'photo') timelineRef.value?.doDelete()
}
function onBarRename() {
  if (tab.value === 'file') fileViewRef.value?.openRename()
  else if (tab.value === 'photo') timelineRef.value?.openRename()
}

// 全 UI 冻结：照片视图全选批量加载期间置 true，遮罩拦截所有点击。
const uiFrozen = ref(false)

// 查看器状态
const viewerOpen = ref(false)
const viewerList = ref<Asset[]>([])
const viewerIndex = ref(0)
const viewerOrigin = ref<'photo' | 'file'>('photo')
const viewerTotal = ref(0) // 总数（含未加载），照片视图来自 Timeline.total
const highlightPath = ref('')

// 是否由 popstate 触发的状态更新（避免重复 pushState）
const restoring = ref(false)

function currentState(): ViewState {
  return {
    tab: tab.value,
    category: category.value,
    dir: dir.value,
    view: viewerOpen.value ? (viewerList.value[viewerIndex.value]?.path || '') : '',
    upload: showUpload.value,
    trash: showTrash.value,
  }
}

function pushURL() {
  if (restoring.value) return
  const url = window.location.pathname + buildQuery(currentState())
  window.history.pushState({}, '', url)
}

function openViewer(list: Asset[], index: number, origin: 'photo' | 'file', total?: number) {
  viewerList.value = list
  viewerIndex.value = index
  viewerOrigin.value = origin
  viewerTotal.value = total ?? list.length
  viewerOpen.value = true
}

/** 查看器触底：仅 photo 来源有下一页可加载；file 来源是全量列表，返回已 resolve 的 no-op。 */
function viewerLoadMore(): Promise<void> {
  if (viewerOrigin.value === 'photo') return timelineRef.value?.loadMoreForViewer() ?? Promise.resolve()
  return Promise.resolve()
}

function onViewerClosed(currentPath: string) {
  viewerOpen.value = false
  // 定位到退出瞬间查看器正在显示的那张（Q3=a）
  highlightPath.value = currentPath
  setTimeout(() => { highlightPath.value = '' }, 3000)
}

// 查看器内删除成功：同步底层视图数据源 + 查看器列表。
// 必须两处都改——照片视图 viewerList 与 Timeline.items 是同一引用，
// 文件视图 viewerList 是 openMedia 时的拷贝，与 FileView.files 独立。
function onViewerDeleted(path: string) {
  viewerList.value = viewerList.value.filter(a => a.path !== path)
  if (viewerTotal.value > 0) viewerTotal.value--
  if (viewerOrigin.value === 'photo') timelineRef.value?.removePaths([path])
  else fileViewRef.value?.syncRemoved([path])
}

// 文件视图文件夹行「看图」：切到照片视图并把分类设为该文件夹路径
function onViewPhotos(folderPath: string) {
  category.value = folderPath
  tab.value = 'photo'
}

// 逐层返回：任何内层状态开着就先关它（history.back 回到上一个状态），否则交给浏览器退站
function onPopState() {
  const s = parseState(window.location.search)
  restoring.value = true
  if (s.view) {
    // 返回后仍处于某个查看态：按 URL 重建（通常是退到上一张或被关闭）
    if (!viewerOpen.value) {
      viewerOpen.value = true
      // 无法从 URL 还原整个 list，若当前 list 里有该 path 就定位，否则退回来源页
      const i = viewerList.value.findIndex(a => a.path === s.view)
      if (i >= 0) viewerIndex.value = i
      else { viewerOpen.value = false; syncFromURL() }
    } else {
      const i = viewerList.value.findIndex(a => a.path === s.view)
      if (i >= 0) viewerIndex.value = i
    }
  } else if (viewerOpen.value) {
    // 浏览器返回键关闭查看器：补齐定位（仅文件视图来源，Q4=a）
    const p = viewerOrigin.value === 'file' ? (viewerList.value[viewerIndex.value]?.path || '') : ''
    viewerOpen.value = false
    if (p) {
      highlightPath.value = p
      setTimeout(() => { highlightPath.value = '' }, 3000)
    }
  } else if (s.upload && !showUpload.value) {
    showUpload.value = true
  } else if (s.trash && !showTrash.value) {
    showTrash.value = true
  } else {
    // URL 里没有内层状态：同步基础状态（tab/分类/目录/面板关闭）
    syncFromURL()
  }
  // 下一 tick 解除抑制
  setTimeout(() => { restoring.value = false }, 0)
}

function syncFromURL() {
  const s = parseState(window.location.search)
  tab.value = s.tab
  category.value = s.category
  dir.value = s.dir
  showUpload.value = s.upload
  showTrash.value = s.trash
  if (!s.view) viewerOpen.value = false
  // 选择态不进 URL：从 URL 重建时一律清掉，避免底部选择条残留
  clearSelectionState()
}

async function loadStats() {
  try { stats.value = await api.stats() } catch (e) { /* 忽略 */ }
}

onMounted(() => {
  window.addEventListener('popstate', onPopState)
  loadStats()
})
// 状态变化 → 写 URL（查看器/面板开关、tab、分类、目录）
watch([tab, category, dir, viewerOpen, showUpload, showTrash], pushURL)
watch(tab, () => clearSelectionState())
watch([showUpload, showTrash], () => { if (showUpload.value || showTrash.value) loadStats() })
</script>

<template>
  <div class="app">
    <header class="topbar">
      <div class="brand">tutupic <span class="sub">图库</span></div>
      <div class="top-actions">
        <button @click="showSettings = true" title="设置">⚙</button>
        <button @click="showTrash = !showTrash" title="回收站">🗑</button>
        <button @click="showUpload = !showUpload" class="primary">＋ 上传</button>
      </div>
    </header>

    <main class="main">
      <Timeline v-if="tab === 'photo'" ref="timelineRef" @open="openViewer" :highlight="highlightPath"
                :category="category" @category-change="category = $event"
                @selection-change="onSelection" @freeze="uiFrozen = $event" />
      <FileView v-else-if="tab === 'file'" ref="fileViewRef" @open="openViewer" :highlight="highlightPath"
                :dir="dir" @dir-change="dir = $event" @view-photos="onViewPhotos"
                @selection-change="onSelection" />
      <div v-else class="placeholder">
        <div class="placeholder-icon">🧭</div>
        <h2>发现</h2>
        <p>地图 / 人物视图后续开放，数据库已预留。</p>
      </div>
    </main>

    <nav class="tabbar" v-if="!selectionState.active">
      <button :class="{ active: tab === 'photo' }" @click="tab = 'photo'">
        <span class="ico">▦</span><span>照片</span>
      </button>
      <button :class="{ active: tab === 'file' }" @click="tab = 'file'">
        <span class="ico">📁</span><span>文件</span>
      </button>
      <button :class="{ active: tab === 'discover' }" @click="tab = 'discover'">
        <span class="ico">🧭</span><span>发现</span>
      </button>
    </nav>
    <!-- 公共选择态：替换底部 tabbar -->
    <SelectionBar v-else :count="selectionState.count" @move="onBarMove" @rename="onBarRename" @del="onBarDelete" />

    <!-- 全 UI 冻结遮罩：照片全选批量加载期间拦截所有点击（含顶栏） -->
    <div v-if="uiFrozen" class="freeze-mask" aria-hidden="true"></div>

    <!-- 全局 toast -->
    <div class="toast-host">
      <div v-for="t in toasts" :key="t.id" class="toast-item">{{ t.text }}</div>
    </div>

    <Viewer v-if="viewerOpen" :list="viewerList" :index="viewerIndex" :origin="viewerOrigin"
            :total="viewerTotal" :load-more="viewerLoadMore"
            @close="onViewerClosed" @deleted="onViewerDeleted" />
    <UploadPanel v-if="showUpload" @close="showUpload = false" />
    <TrashPanel v-if="showTrash" @close="showTrash = false" />
    <div v-if="showSettings" class="modal-mask" @click.self="showSettings = false">
      <div class="modal">
        <h2>索引状态</h2>
        <ul class="stats">
          <li>媒体资产：<b>{{ stats.total_assets ?? 0 }}</b></li>
          <li>缩略图完成：<b>{{ stats.thumb_done ?? 0 }}</b></li>
          <li>缩略图失败：<b>{{ stats.thumb_fail ?? 0 }}</b></li>
          <li>待处理任务：<b>{{ stats.task_pending ?? 0 }}</b></li>
          <li>CR2 工具：<b>{{ stats.cr2_tool ? '就绪' : '未安装 (需 libraw-tools)' }}</b></li>
        </ul>
        <p class="hint">首次索引在后台运行，缩略图优先、CR2 转码低优先级。可随时刷新状态。</p>
        <button @click="showSettings = false">关闭</button>
      </div>
    </div>
  </div>
</template>

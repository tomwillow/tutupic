<script setup lang="ts">
import { ref, onMounted, onUnmounted, watch } from 'vue'
import { api, type Asset } from './api'
import { parseState, buildQuery, type ViewState } from './logic'
import type { DuplicateCleanResult, DuplicateTaskSummary } from './duplicate'
import Timeline from './components/Timeline.vue'
import FileView from './components/FileView.vue'
import SelectionBar from './components/SelectionBar.vue'
import Viewer from './components/Viewer.vue'
import UploadPanel from './components/UploadPanel.vue'
import TrashPanel from './components/TrashPanel.vue'
import SettingsView from './components/SettingsView.vue'
import TasksView from './components/TasksView.vue'
import DuplicateScanDialog from './components/DuplicateScanDialog.vue'
import DuplicateProgressDialog from './components/DuplicateProgressDialog.vue'
import DuplicateReview from './components/DuplicateReview.vue'
import DeleteProgressDialog from './components/DeleteProgressDialog.vue'
import { toasts } from './toast'
import { loadSettings, getDupDefaultKeep } from './composables/useSettings'
import { useDuplicateTasks } from './composables/useDuplicateTasks'
import { deleteProgress, stopDeleteProgress } from './composables/useAssetActions'

// 从 URL 初始化（刷新可恢复 tab/分类/目录）
const initial = parseState(window.location.search)
const tab = ref<ViewState['tab']>(initial.tab)
const category = ref(initial.category)
const dir = ref(initial.dir)
const showUpload = ref(initial.upload)
const showTrash = ref(initial.trash)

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

// === 重复文件扫描任务 ===
function selectedPathsOfActiveView(): string[] {
  if (tab.value === 'file') return fileViewRef.value?.selectedPaths() ?? []
  if (tab.value === 'photo') return timelineRef.value?.selectedPaths() ?? []
  return []
}
const dup = useDuplicateTasks({
  getSelectedPaths: selectedPathsOfActiveView,
  defaultPolicy: getDupDefaultKeep,
  onCleaned: (paths) => {
    if (tab.value === 'file') fileViewRef.value?.afterDuplicateClean(paths)
    else if (tab.value === 'photo') timelineRef.value?.afterDuplicateClean(paths)
  },
})
function onDupReviewDone(r: DuplicateCleanResult & { deletedPaths: string[] }) {
  const id = dup.review.value?.scanId
  if (id) void dup.finishTask(id, r.deletedPaths)
}
function onDupReviewFinish() {
  const id = dup.review.value?.scanId
  if (id) void dup.finishTask(id)
}
function onOpenTask(t: DuplicateTaskSummary) {
  void dup.openTask(t)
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

// 进入设置页/任务页前记住来源 tab，返回时回到原处
const settingsFrom = ref<ViewState['tab']>('photo')
function openSettings() {
  settingsFrom.value = tab.value === 'settings' ? 'photo' : tab.value
  tab.value = 'settings'
}
function closeSettings() {
  tab.value = settingsFrom.value
}
const tasksFrom = ref<ViewState['tab']>('photo')
function openTasks() {
  tasksFrom.value = tab.value === 'tasks' ? 'photo' : tab.value
  tab.value = 'tasks'
  void dup.loadTasks()
}
function closeTasks() {
  tab.value = tasksFrom.value
}

onMounted(() => {
  window.addEventListener('popstate', onPopState)
  loadSettings()
  void dup.loadTasks()
})
onUnmounted(() => {
  window.removeEventListener('popstate', onPopState)
  dup.dispose()
})
// 状态变化 → 写 URL（查看器/面板开关、tab、分类、目录）
watch([tab, category, dir, viewerOpen, showUpload, showTrash], pushURL)
watch(tab, () => clearSelectionState())
</script>

<template>
  <div class="app">
    <header class="topbar">
      <div class="brand">tutupic <span class="sub">图库</span></div>
      <div class="top-actions">
        <button @click="openSettings" title="设置">⚙</button>
        <button @click="showTrash = !showTrash" title="回收站">🗑</button>
        <button class="primary" title="任务列表" @click="openTasks">
          📋 任务<span v-if="dup.tasks.value.length" class="task-badge">{{ dup.tasks.value.length }}</span>
        </button>
      </div>
    </header>

    <main class="main">
      <Timeline v-if="tab === 'photo'" ref="timelineRef" @open="openViewer" :highlight="highlightPath"
                :category="category" @category-change="category = $event"
                @selection-change="onSelection" @freeze="uiFrozen = $event" />
      <FileView v-else-if="tab === 'file'" ref="fileViewRef" @open="openViewer" :highlight="highlightPath"
                :dir="dir" @dir-change="dir = $event" @view-photos="onViewPhotos"
                @selection-change="onSelection" />
      <TasksView v-else-if="tab === 'tasks'" :tasks="dup.tasks.value"
                 @back="closeTasks" @upload="showUpload = true"
                 @open="onOpenTask" @finish="dup.finishTask" />
      <SettingsView v-else-if="tab === 'settings'" @back="closeSettings" />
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
    <SelectionBar v-else :count="selectionState.count" @move="onBarMove" @rename="onBarRename"
                  @del="onBarDelete" @scan-duplicates="dup.showScanOption.value = true" />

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
    <DuplicateScanDialog v-if="dup.showScanOption.value"
                         @confirm="dup.startScan(false)" @background="dup.startScan(true)"
                         @cancel="dup.showScanOption.value = false" />
    <DuplicateProgressDialog v-if="dup.activeProgress.value" :progress="dup.activeProgress.value"
                             @abort="dup.abortActive" @background="dup.sendToBackground" />
    <DuplicateReview v-if="dup.review.value" :groups="dup.review.value.groups"
                     :cancelled="dup.review.value.cancelled"
                     :default-policy="getDupDefaultKeep()"
                     @done="onDupReviewDone" @finish="onDupReviewFinish"
                     @cancel="dup.review.value = null" />
    <DeleteProgressDialog v-if="deleteProgress" :progress="deleteProgress" :stopping="stopDeleteProgress"
                          @stop="stopDeleteProgress = true" />
  </div>
</template>

<style scoped>
.task-badge {
  display: inline-block; margin-left: 6px; padding: 0 6px; border-radius: 9px;
  background: #c0392b; color: #fff; font-size: 11px; line-height: 18px; min-width: 18px;
  text-align: center; vertical-align: middle;
}
</style>

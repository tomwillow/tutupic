<script setup lang="ts">
import { ref, onMounted, watch, computed } from 'vue'
import { api, type Asset } from './api'
import { parseState, buildQuery, type ViewState } from './logic'
import Timeline from './components/Timeline.vue'
import FileView from './components/FileView.vue'
import Viewer from './components/Viewer.vue'
import UploadPanel from './components/UploadPanel.vue'
import TrashPanel from './components/TrashPanel.vue'

// 从 URL 初始化（刷新可恢复 tab/分类/目录）
const initial = parseState(window.location.search)
const tab = ref<ViewState['tab']>(initial.tab)
const category = ref(initial.category)
const dir = ref(initial.dir)
const showUpload = ref(initial.upload)
const showTrash = ref(initial.trash)
const showSettings = ref(false)
const stats = ref<Record<string, number>>({})

// 查看器状态
const viewerOpen = ref(false)
const viewerList = ref<Asset[]>([])
const viewerIndex = ref(0)
const viewerOrigin = ref<'photo' | 'file'>('photo')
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

function openViewer(list: Asset[], index: number, origin: 'photo' | 'file') {
  viewerList.value = list
  viewerIndex.value = index
  viewerOrigin.value = origin
  viewerOpen.value = true
}

function onViewerClosed(currentPath: string) {
  viewerOpen.value = false
  highlightPath.value = currentPath
  setTimeout(() => { highlightPath.value = '' }, 3000)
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
    viewerOpen.value = false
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
      <Timeline v-if="tab === 'photo'" @open="openViewer" :highlight="highlightPath"
                :category="category" @category-change="category = $event" />
      <FileView v-else-if="tab === 'file'" @open="openViewer" :highlight="highlightPath"
                :dir="dir" @dir-change="dir = $event" />
      <div v-else class="placeholder">
        <div class="placeholder-icon">🧭</div>
        <h2>发现</h2>
        <p>地图 / 人物视图后续开放，数据库已预留。</p>
      </div>
    </main>

    <nav class="tabbar">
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

    <Viewer v-if="viewerOpen" :list="viewerList" :index="viewerIndex" :origin="viewerOrigin"
            @close="onViewerClosed" />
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

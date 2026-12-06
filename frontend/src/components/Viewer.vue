<script setup lang="ts">
import { ref, computed, watch, onMounted, onUnmounted } from 'vue'
import { api, originalUrl, videoUrl, previewUrl, type Asset } from '../api'
import { resolveSwipe, isTap, trackTransform } from '../logic'

const props = defineProps<{
  list: Asset[]
  index: number
  origin: 'photo' | 'file'
}>()
const emit = defineEmits<{ close: [currentPath: string] }>()

const idx = ref(props.index)
const immersive = ref(false)
const infoOpen = ref(false)
const detail = ref<any>(null)
const originalLoading = ref(false)
const originalFailed = ref(false)
const originalReady = ref(false)

// 缩放/平移
const scale = ref(1)
const tx = ref(0)
const ty = ref(0)
const pinchStart = ref<{ dist: number; scale: number } | null>(null)
const panStart = ref<{ x: number; y: number; tx: number; ty: number } | null>(null)

// 跟手滑动：dragX 是当前手指水平位移， transitional 松手后吸附
const dragX = ref(0)
const dragging = ref(false)
const stageW = ref(1)

const current = computed(() => props.list[idx.value])
const pageLabel = computed(() => `${idx.value + 1}/${props.list.length}`)
const isVideo = computed(() => current.value?.media_type === 'video')
const prev = computed(() => idx.value > 0 ? props.list[idx.value - 1] : null)
const next = computed(() => idx.value < props.list.length - 1 ? props.list[idx.value + 1] : null)
// 三图轨道位置：基准恒为 -100%（current 永远在中间那张）+ 手指位移，与 idx 无关
const trackStyle = computed(() => trackTransform(idx.value, dragX.value, dragging.value))

function imgSrcOf(a: Asset | null) {
  if (!a) return ''
  return a.media_type === 'cr2' || a.media_type === 'image' ? originalUrl(a.path) : previewUrl(a.path)
}

watch(idx, async () => {
  resetView()
  await loadDetail()
  if (isVideo.value) { originalLoading.value = false; originalReady.value = false; return }
  originalLoading.value = false
  originalFailed.value = false
  originalReady.value = false
})

function resetView() {
  scale.value = 1; tx.value = 0; ty.value = 0
  pinchStart.value = null; panStart.value = null
}

async function loadDetail() {
  try { detail.value = await api.detail(current.value.path) } catch (e) { detail.value = null }
}

function close() {
  if (scale.value > 1) { resetView(); return }
  emit('close', current.value?.path || '')
}

function go(delta: number) {
  const n = Math.max(0, Math.min(props.list.length - 1, idx.value + delta)) // clamp
  if (n !== idx.value) idx.value = n
}

function onKey(e: KeyboardEvent) {
  if (e.key === 'ArrowLeft') go(-1)
  else if (e.key === 'ArrowRight') go(1)
  else if (e.key === 'Escape') close()
}

// === 触摸：绑在 stage 上，按钮点击不会误触发 ===
function dist(t: TouchList) {
  const dx = t[0].clientX - t[1].clientX
  const dy = t[0].clientY - t[1].clientY
  return Math.hypot(dx, dy)
}
const touchStart = ref<{ x: number; y: number; time: number } | null>(null)

function onTouchStart(e: TouchEvent) {
  if (e.touches.length === 2) {
    pinchStart.value = { dist: dist(e.touches), scale: scale.value }
    touchStart.value = null
    dragging.value = false
    dragX.value = 0
  } else if (e.touches.length === 1) {
    if (scale.value > 1) {
      panStart.value = { x: e.touches[0].clientX, y: e.touches[0].clientY, tx: tx.value, ty: ty.value }
    } else {
      touchStart.value = { x: e.touches[0].clientX, y: e.touches[0].clientY, time: Date.now() }
      dragging.value = true
      stageW.value = (e.currentTarget as HTMLElement).clientWidth || 1
    }
  }
}
function onTouchMove(e: TouchEvent) {
  if (e.touches.length === 2 && pinchStart.value) {
    const ratio = dist(e.touches) / pinchStart.value.dist
    scale.value = Math.max(0.3, Math.min(6, pinchStart.value.scale * ratio))
    if (scale.value > 1 && !originalReady.value && !originalLoading.value) loadOriginal()
    e.preventDefault()
  } else if (e.touches.length === 1 && panStart.value) {
    tx.value = panStart.value.tx + (e.touches[0].clientX - panStart.value.x)
    ty.value = panStart.value.ty + (e.touches[0].clientY - panStart.value.y)
    e.preventDefault()
  } else if (e.touches.length === 1 && dragging.value && touchStart.value) {
    // 当前图跟随手指；边缘处阻尼（clamp 视觉反馈）
    let dx = e.touches[0].clientX - touchStart.value.x
    if ((idx.value === 0 && dx > 0) || (idx.value === props.list.length - 1 && dx < 0)) dx *= 0.35
    dragX.value = dx
    e.preventDefault()
  }
}
function onTouchEnd(e: TouchEvent) {
  if (e.touches.length > 0) return
  // 双指缩小到小于适应屏 → 退出
  if (pinchStart.value && scale.value < 1) {
    resetView(); dragX.value = 0; dragging.value = false
    emit('close', current.value?.path || '')
    return
  }
  pinchStart.value = null
  panStart.value = null
  if (touchStart.value) {
    const dx = e.changedTouches[0].clientX - touchStart.value.x
    const dy = e.changedTouches[0].clientY - touchStart.value.y
    const dt = Date.now() - touchStart.value.time
    const swipe = resolveSwipe(dx, dy, scale.value, Math.min(50, stageW.value * 0.15))
    if (swipe !== 'none') go(swipe === 'next' ? 1 : -1)
    else if (isTap(dx, dy, dt)) immersive.value = !immersive.value
  }
  touchStart.value = null
  dragging.value = false
  dragX.value = 0
}

function onDoubleClick() {
  scale.value = scale.value > 1 ? 1 : 2
  if (scale.value > 1) loadOriginal()
  else resetView()
}

async function loadOriginal() {
  if (originalLoading.value || originalReady.value) return
  originalLoading.value = true
  originalFailed.value = false
  try {
    await new Promise<void>((resolve, reject) => {
      const img = new Image()
      img.onload = () => resolve()
      img.onerror = () => reject(new Error('fail'))
      img.src = originalUrl(current.value.path) + '&t=' + Date.now()
    })
    originalReady.value = true
  } catch (e) {
    originalFailed.value = true
  } finally {
    originalLoading.value = false
  }
}
function retryOriginal() { originalFailed.value = false; originalReady.value = false; loadOriginal() }

onMounted(() => { window.addEventListener('keydown', onKey); loadDetail() })
onUnmounted(() => window.removeEventListener('keydown', onKey))
</script>

<template>
  <div class="viewer" :class="{ immersive }">
    <div v-if="originalLoading" class="notice">正在加载原图…</div>
    <div v-if="originalFailed" class="notice error" @click="retryOriginal">原图加载失败 · 点击重试</div>

    <div class="vtop">
      <button class="vbtn" @click="close">‹ 返回</button>
      <span class="page">{{ pageLabel }}</span>
      <span class="spacer"></span>
      <button class="vbtn" @click="infoOpen = !infoOpen">ⓘ</button>
    </div>

    <!-- 三图轨道：触摸只绑在 stage，按钮不误触沉浸 -->
    <div class="stage"
         @touchstart="onTouchStart" @touchmove="onTouchMove" @touchend="onTouchEnd"
         @dblclick="onDoubleClick">
      <div class="track" :style="trackStyle">
        <div class="slide" v-if="prev">
          <img :src="imgSrcOf(prev)" :alt="prev.path" draggable="false" />
        </div>
        <div class="slide" v-else></div>
        <div class="slide current">
          <img v-if="!isVideo" :src="imgSrcOf(current)" :alt="current?.path" draggable="false"
               :style="{ transform: `translate(${tx}px, ${ty}px) scale(${scale})` }" />
          <video v-else :src="videoUrl(current?.path || '')" controls autoplay playsinline></video>
        </div>
        <div class="slide" v-if="next">
          <img :src="imgSrcOf(next)" :alt="next.path" draggable="false" />
        </div>
        <div class="slide" v-else></div>
      </div>
    </div>

    <button v-if="idx > 0" class="nav left" @click="go(-1)">‹</button>
    <button v-if="idx < list.length - 1" class="nav right" @click="go(1)">›</button>

    <div class="vbottom">
      <button class="vbtn" @click="close">删除</button>
      <button class="vbtn" @click="infoOpen = !infoOpen">更多</button>
    </div>

    <div v-if="infoOpen" class="info-panel" @click.self="infoOpen = false">
      <div class="info-card">
        <h3>图片信息</h3>
        <p class="path">{{ current?.path }}</p>
        <template v-if="detail">
          <p v-for="(v, k) in detail.exif" :key="k"><b>{{ k }}</b> {{ v }}</p>
          <p><b>尺寸</b> {{ detail.width }}×{{ detail.height }}</p>
          <p><b>大小</b> {{ (detail.size / 1024 / 1024).toFixed(2) }} MB</p>
        </template>
        <p v-else class="hint">加载中…</p>
        <button @click="infoOpen = false">关闭</button>
      </div>
    </div>
  </div>
</template>

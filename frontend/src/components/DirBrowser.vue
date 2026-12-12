<script setup lang="ts">
// 公共逐层目录浏览器：文件视图 / 移动对话框共用。
// 职责：逐层 api.files 加载（单层 ReadDir，绝不全树扫描）+ 面包屑导航 + 行渲染。
// 交互（选择态/看图/打开媒体/设目标）通过 props handler + emits 交给父级，保证风格一致。
import { ref, watch, onMounted, nextTick } from 'vue'
import { api } from '../api'
import Breadcrumb from './Breadcrumb.vue'

type Dir = { name: string; path: string }

const props = defineProps<{
  initial: string                       // 初始浏览目录
  fallbacks?: string[]                  // initial 失效时依次降级（Q9）
  actionLabel?: string                  // 右侧按钮文案：'看图' / '选择'；空则不显示
  selectMode?: boolean                  // 是否处于选择态（显示 checkbox、隐藏右侧按钮）
  selected?: Set<string>                // 选中集
  target?: string                       // 当前选中的移动目标（高亮，仅 pick 模式）
  isBlocked?: (p: string) => boolean    // 目录是否禁止选为目标（按钮禁用，Q10）
  highlight?: string                    // 高亮定位路径（查看器返回）
  onTouchStartH?: (p: string) => void   // 长按手势：转发给父级 useSelection
  onTouchEndH?: () => void
  onTouchMoveH?: () => void
  consumePressH?: () => boolean         // 吞掉长按补发的 click
}>()
const emit = defineEmits<{
  navigate: [p: string]                 // 目录发生变化（父级同步 URL / dir-change）
  action: [p: string]                   // 右侧按钮：看图 → view-photos；选择 → moveTarget
  toggle: [p: string]                   // 选择态勾选
  'open-media': [f: any]                // 打开媒体文件
  contextmenu: [e: MouseEvent]          // 右键（文件视图用于平台化屏蔽原生菜单）
  loaded: [payload: { dirs: Dir[]; files: any[]; path: string }] // 同步数据镜像给父级
}>()

const path = ref(props.initial)
const dirs = ref<Dir[]>([])
const files = ref<any[]>([])

async function load(target: string = path.value) {
  // Q9：target 失效（404）时按 fallbacks 依次降级；全失败则停在 target 且列表为空。
  const candidates = [target, ...(props.fallbacks ?? [])]
  let degraded = false
  for (const p of candidates) {
    try {
      const r = await api.files(p)
      dirs.value = r.dirs ?? []
      files.value = r.files ?? []
      path.value = p
      degraded = p !== target
      // 首屏插队：当前目录媒体缩略图优先生成（失败不影响浏览）
      const mediaPaths = files.value.filter(x => x.is_media).slice(0, 60).map(x => x.path)
      if (mediaPaths.length) api.promoteTasks(mediaPaths).catch(() => {})
      emit('loaded', { dirs: dirs.value, files: files.value, path: p })
      if (degraded) emit('navigate', p)
      await nextTick()
      scrollHighlight()
      return
    } catch (_) { /* 该候选目录不存在，试下一个 */ }
  }
  // 全部候选失效：清空，停在 target 便于面包屑显示
  path.value = target
  dirs.value = []
  files.value = []
  emit('loaded', { dirs: [], files: [], path: target })
}

function navigate(p: string) {
  path.value = p
  emit('navigate', p)
  load(p)
}

function onRowClick(item: any, isDir: boolean) {
  if (props.consumePressH?.()) return          // 长按补发的 click 吞掉
  if (props.selectMode) { emit('toggle', item.path); return }
  if (isDir) { navigate(item.path); return }
  if (item.is_media) { emit('open-media', item); return }
  // 非媒体文件：普通态静默
}

function scrollHighlight() {
  if (!props.highlight) return
  const el = document.querySelector(`[data-path="${CSS.escape(props.highlight)}"]`)
  if (el) el.scrollIntoView({ behavior: 'smooth', block: 'center' })
}

// 外部（URL/popstate）改变目录：父级更新 initial prop，这里同步重载
watch(() => props.initial, (p) => { if (p !== path.value) { path.value = p; load(p) } })
watch(() => props.highlight, () => nextTick(scrollHighlight))
onMounted(load)

defineExpose({ path, dirs, files, reload: load })
</script>

<template>
  <div class="dir-browser">
    <div class="fv-topbar sticky-top">
      <Breadcrumb :path="path" @navigate="navigate" />
      <slot name="toolbar" />
    </div>

    <div class="fv-list" @contextmenu="$emit('contextmenu', $event)">
      <!-- dirs -->
      <div v-for="d in dirs" :key="d.path" class="fv-item dir" :data-path="d.path"
           :class="{ selected: selected?.has(d.path), 'is-target': target === d.path }"
           @click="onRowClick(d, true)"
           @touchstart="onTouchStartH?.(d.path)" @touchend="onTouchEndH?.()" @touchmove="onTouchMoveH?.()">
        <input v-if="selectMode" type="checkbox" :checked="selected?.has(d.path)" @click.stop="emit('toggle', d.path)" />
        <span class="ico">📁</span>
        <span class="name">{{ d.name }}</span>
        <button v-if="actionLabel && !selectMode" class="view-photos" :class="{ 'pick-btn': actionLabel === '选择' }"
                :disabled="isBlocked?.(d.path) ?? false" @click.stop="emit('action', d.path)">{{ actionLabel }}</button>
      </div>
      <!-- files -->
      <div v-for="f in files" :key="f.path" class="fv-item file" :data-path="f.path"
           :class="{ selected: selected?.has(f.path), 'not-media': !f.is_media }"
           @click="onRowClick(f, false)"
           @touchstart="onTouchStartH?.(f.path)" @touchend="onTouchEndH?.()" @touchmove="onTouchMoveH?.()">
        <input v-if="selectMode" type="checkbox" :checked="selected?.has(f.path)" @click.stop="emit('toggle', f.path)" />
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
  </div>
</template>

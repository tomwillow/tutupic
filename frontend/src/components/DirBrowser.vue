<script setup lang="ts">
// 公共逐层目录浏览器：文件视图 / 移动对话框共用。
// 纯渲染组件：目录数据由消费方（useDirList）持有并作为 props 传入，这里不再自己加载。
// 导航/勾选/看图等交互一律 emit 给父级，加载与移除在父级的数据源上完成。
import { watch, nextTick } from 'vue'
import Breadcrumb from './Breadcrumb.vue'
import { isVideoFile } from '../logic'
import { versionOf } from '../assetVersion'

type Dir = { name: string; path: string }

const props = defineProps<{
  path: string                          // 当前浏览目录（面包屑/降级后的实际目录）
  dirs: Dir[]                           // 当前目录的子目录
  files: any[]                          // 当前目录的文件
  actionLabel?: string                  // 右侧按钮文案：'看图' / '选择'；空则不显示
  selectMode?: boolean                  // 是否处于选择态（显示 checkbox、隐藏右侧按钮）
  selected?: Set<string>                // 选中集
  target?: string                       // 当前选中的移动目标（高亮，仅 pick 模式）
  highlight?: string                    // 高亮定位路径（查看器返回）
  onTouchStartH?: (p: string) => void   // 长按手势：转发给父级 useSelection
  onTouchEndH?: () => void
  onTouchMoveH?: () => void
  consumePressH?: () => boolean         // 吞掉长按补发的 click
}>()
const emit = defineEmits<{
  navigate: [p: string]                 // 点击目录行：父级加载该目录
  action: [p: string]                   // 右侧按钮：看图 → view-photos；选择 → moveTarget
  toggle: [p: string]                   // 选择态勾选
  'open-media': [f: any]                // 打开媒体文件
  contextmenu: [e: MouseEvent]          // 右键（文件视图用于平台化屏蔽原生菜单）
}>()

function onRowClick(item: any, isDir: boolean) {
  if (props.consumePressH?.()) return          // 长按补发的 click 吞掉
  if (props.selectMode) { emit('toggle', item.path); return }
  if (isDir) { emit('navigate', item.path); return }
  if (item.is_media) { emit('open-media', item); return }
  // 非媒体文件：普通态静默
}

function scrollHighlight() {
  if (!props.highlight) return
  const el = document.querySelector(`[data-path="${CSS.escape(props.highlight)}"]`)
  if (el) el.scrollIntoView({ behavior: 'smooth', block: 'center' })
}

watch(() => props.highlight, () => nextTick(scrollHighlight))
// 数据换了（切目录 / 刷新 / 就地移除）也重新定位一次
watch(() => [props.path, props.dirs, props.files], () => nextTick(scrollHighlight), { flush: 'post' })
</script>

<template>
  <div class="dir-browser">
    <div class="fv-topbar sticky-top">
      <Breadcrumb :path="path" @navigate="emit('navigate', $event)" />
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
                @click.stop="emit('action', d.path)">{{ actionLabel }}</button>
      </div>
      <!-- files -->
      <div v-for="f in files" :key="f.path" class="fv-item file" :data-path="f.path"
           :class="{ selected: selected?.has(f.path), 'not-media': !f.is_media }"
           @click="onRowClick(f, false)"
           @touchstart="onTouchStartH?.(f.path)" @touchend="onTouchEndH?.()" @touchmove="onTouchMoveH?.()">
        <input v-if="selectMode" type="checkbox" :checked="selected?.has(f.path)" @click.stop="emit('toggle', f.path)" />
        <span v-if="f.is_media" class="thumb" :class="{ 'video-thumb': isVideoFile(f.ext) }">
          <span v-if="isVideoFile(f.ext)" class="video-fallback" aria-hidden="true">🎬</span>
          <img :src="`/api/thumb?path=${encodeURIComponent(f.path)}&size=320&v=${versionOf(f.path)}`" loading="lazy"
               @error="($event.target as HTMLImageElement).style.display = 'none'" />
          <span v-if="isVideoFile(f.ext)" class="play">▶</span>
        </span>
        <span v-else class="ico">📄</span>
        <span class="name">{{ f.name }}</span>
        <span class="size">{{ (f.size / 1024 / 1024).toFixed(1) }}M</span>
      </div>
    </div>
  </div>
</template>

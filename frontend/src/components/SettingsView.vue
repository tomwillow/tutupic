<script setup lang="ts">
// 设置页：承载设置项 + 「状态」二级页。作为 tab=settings 的主内容渲染。
// 原「索引状态」对话框内容搬到本页的状态二级页，不再用顶栏弹窗。
import { ref, onMounted, computed } from 'vue'
import { api } from '../api'
import { getAutoExitSelectMode, setAutoExitSelectMode, getDupDefaultKeep, setDupDefaultKeep } from '../composables/useSettings'
import type { DuplicateKeepPolicy } from '../duplicate'

const emit = defineEmits<{ back: [] }>()

// 'main' 设置主页 / 'status' 状态二级页
const view = ref<'main' | 'status'>('main')
const stats = ref<Record<string, number>>({})
const autoExit = ref(getAutoExitSelectMode())
const dupKeep = ref<DuplicateKeepPolicy>(getDupDefaultKeep())

async function loadStats() {
  try { stats.value = await api.stats() } catch { /* 忽略 */ }
}

onMounted(loadStats)

async function onToggle(e: Event) {
  const v = (e.target as HTMLInputElement).checked
  await setAutoExitSelectMode(v)
  autoExit.value = getAutoExitSelectMode()
}

async function onDupKeep(v: DuplicateKeepPolicy) {
  await setDupDefaultKeep(v)
  dupKeep.value = getDupDefaultKeep()
}

const statsRows = computed(() => [
  { label: '媒体资产', value: String(stats.value.total_assets ?? 0) },
  { label: '缩略图完成', value: String(stats.value.thumb_done ?? 0) },
  { label: '缩略图失败', value: String(stats.value.thumb_fail ?? 0) },
  { label: '待处理任务', value: String(stats.value.task_pending ?? 0) },
  { label: 'CR2 工具', value: stats.value.cr2_tool ? '就绪' : '未安装 (需 libraw-tools)' },
])
</script>

<template>
  <div class="settings-view">
    <div class="sv-head">
      <button class="sv-back" @click="view === 'status' ? view = 'main' : emit('back')">
        ‹ {{ view === 'status' ? '设置' : '返回' }}
      </button>
      <h2>{{ view === 'status' ? '索引状态' : '设置' }}</h2>
    </div>

    <template v-if="view === 'main'">
      <div class="sv-group">
        <label class="sv-row">
          <span class="sv-row-main">
            <span class="sv-row-title">操作后自动退出选择模式</span>
            <span class="sv-row-desc">移动、删除、重命名完成后自动退出选择模式；关闭则保持当前行为。</span>
          </span>
          <input type="checkbox" class="sv-switch" :checked="autoExit" @change="onToggle" />
        </label>
        <div class="sv-row sv-policy">
          <span class="sv-row-main">
            <span class="sv-row-title">重复文件清理默认保留策略</span>
            <span class="sv-row-desc">打开重复文件处理页时，默认选中哪一侧的文件</span>
          </span>
          <span class="sv-policy-choices">
            <label><input type="radio" name="dup-keep" value="original" :checked="dupKeep === 'original'"
                          @change="onDupKeep('original')" />原选中</label>
            <label><input type="radio" name="dup-keep" value="other" :checked="dupKeep === 'other'"
                          @change="onDupKeep('other')" />其他位置</label>
          </span>
        </div>
      </div>

      <div class="sv-group">
        <button class="sv-row sv-link" @click="view = 'status'">
          <span class="sv-row-main">
            <span class="sv-row-title">状态</span>
            <span class="sv-row-desc">查看索引与缩略图进度</span>
          </span>
          <span class="sv-chevron">›</span>
        </button>
      </div>
    </template>

    <template v-else>
      <ul class="sv-stats">
        <li v-for="r in statsRows" :key="r.label">
          <span>{{ r.label }}</span><b>{{ r.value }}</b>
        </li>
      </ul>
      <p class="hint">首次索引在后台运行，缩略图优先、CR2 转码低优先级。</p>
      <button class="sv-refresh" @click="loadStats">刷新状态</button>
    </template>
  </div>
</template>

<style scoped>
.settings-view { padding: 16px; max-width: 720px; margin: 0 auto; }
.sv-head { display: flex; align-items: center; gap: 12px; margin-bottom: 20px; }
.sv-head h2 { margin: 0; font-size: 20px; }
.sv-back { border: 0; background: transparent; color: var(--accent); font-size: 15px; padding: 4px 0; cursor: pointer; }
.sv-group { background: var(--surface); border: 1px solid var(--border); border-radius: 12px; margin-bottom: 16px; overflow: hidden; }
.sv-row { display: flex; align-items: center; justify-content: space-between; gap: 16px; width: 100%; padding: 16px; text-align: left; }
.sv-row-main { display: flex; flex-direction: column; gap: 4px; min-width: 0; }
.sv-row-title { font-size: 15px; color: var(--text); }
.sv-row-desc { font-size: 13px; color: var(--muted); line-height: 1.5; }
.sv-switch { width: 44px; height: 24px; flex: none; accent-color: var(--accent); cursor: pointer; }
.sv-policy-choices { display: flex; gap: 12px; flex: none; font-size: 13px; }
.sv-policy-choices label { display: flex; align-items: center; gap: 4px; cursor: pointer; white-space: nowrap; }
.sv-policy-choices input { accent-color: var(--accent); }
.sv-link { border: 0; background: transparent; cursor: pointer; font: inherit; }
.sv-link:hover { background: rgba(127,127,127,.06); }
.sv-chevron { font-size: 22px; color: var(--muted); }
.sv-stats { list-style: none; padding: 0; margin: 0; background: var(--surface); border: 1px solid var(--border); border-radius: 12px; overflow: hidden; }
.sv-stats li { display: flex; justify-content: space-between; padding: 14px 16px; border-bottom: 1px solid var(--border); }
.sv-stats li:last-child { border-bottom: 0; }
.sv-stats b { color: var(--accent); }
.sv-refresh { margin-top: 16px; }
</style>

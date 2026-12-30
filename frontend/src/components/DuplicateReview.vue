<script setup lang="ts">
// 重复文件处理页：按重复组展示，每组一个 radio group 选择保留项。
import { ref, watch, computed } from 'vue'
import { toast } from '../toast'
import { deleteSelected } from '../composables/useAssetActions'
import {
  type DuplicateGroup, type DuplicateKeepPolicy, type DeleteOutcome,
  applyPolicyToGroups, keepPathsFromSelection, isSingleSideGroup,
} from '../duplicate'

const props = defineProps<{
  groups: DuplicateGroup[]
  cancelled: boolean
  defaultPolicy: DuplicateKeepPolicy
}>()
const emit = defineEmits<{
  done: [result: DeleteOutcome & { deletedPaths: string[] }]
  finish: []
  cancel: []
}>()

const localGroups = ref<DuplicateGroup[]>(props.groups.map(g => ({ ...g, items: [...g.items] })))
const selection = ref<Record<string, string>>(applyPolicyToGroups(localGroups.value, props.defaultPolicy))
const brokenThumbs = ref<Record<string, boolean>>({})

watch(() => props.groups, (gs) => {
  localGroups.value = gs.map(g => ({ ...g, items: [...g.items] }))
  selection.value = applyPolicyToGroups(localGroups.value, props.defaultPolicy)
})

function applyPolicy(policy: DuplicateKeepPolicy) {
  selection.value = applyPolicyToGroups(localGroups.value, policy)
}

function formatSize(n: number): string {
  if (n < 1024) return `${n} B`
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KB`
  if (n < 1024 * 1024 * 1024) return `${(n / 1024 / 1024).toFixed(1)} MB`
  return `${(n / 1024 / 1024 / 1024).toFixed(2)} GB`
}

const totalReclaimable = computed(() => {
  const keep = new Set(Object.values(selection.value))
  return localGroups.value.reduce((sum, g) => {
    return sum + g.items.filter(i => !keep.has(i.path)).reduce((s, i) => s + i.size, 0)
  }, 0)
})

const deleting = ref(false)

async function confirmClean() {
  if (deleting.value) return
  const keep = keepPathsFromSelection(localGroups.value, selection.value)
  if (!keep.length) return
  const keepSet = new Set(keep)
  const deletedPaths = localGroups.value.flatMap(g => g.items.map(i => i.path)).filter(p => !keepSet.has(p))
  if (!deletedPaths.length) return
  const msg = `将把 ${deletedPaths.length} 个重复文件移入回收站（可释放约 ${formatSize(totalReclaimable.value)}）。确认清理？`
  deleting.value = true
  try {
    const r = await deleteSelected(deletedPaths, { confirmMessage: msg })
    if (!r) return // 用户取消确认
    const retained = new Set([...r.outcome.failed_paths, ...r.remaining_paths])
    if (retained.size > 0) {
      for (const g of localGroups.value) {
        g.items = g.items.filter(i => retained.has(i.path) || keepSet.has(i.path))
      }
      localGroups.value = localGroups.value.filter(g => g.items.length >= 2)
      return
    }
    emit('done', { ...r.outcome, deletedPaths })
  } catch (e) {
    toast('清理失败：' + (e instanceof Error ? e.message : String(e)))
  } finally {
    deleting.value = false
  }
}
</script>

<template>
  <div class="modal-mask dup-review-mask">
    <div class="dup-review">
      <div class="dr-head">
        <button class="dr-back" @click="emit('cancel')">‹ 返回</button>
        <h2>重复文件处理</h2>
      </div>

      <div v-if="cancelled" class="dr-banner">扫描已中止，仅显示已扫描部分的结果</div>

      <div class="dr-policy">
        <span class="dr-policy-label">快捷策略：</span>
        <button @click="applyPolicy('original')">保留原选中文件</button>
        <button @click="applyPolicy('other')">保留其他位置文件</button>
      </div>

      <div v-if="!localGroups.length" class="dr-empty">
        <div class="dr-empty-icon">✅</div>
        <h3>没有重复组</h3>
        <p class="hint">未发现内容完全一致的重复文件。</p>
        <button class="primary" @click="emit('finish')">完成</button>
      </div>

      <div v-else class="dr-groups">
        <fieldset v-for="(g, gi) in localGroups" :key="g.hash" class="dr-group">
          <legend>重复组 {{ gi + 1 }} · {{ g.items.length }} 个文件</legend>
          <div v-if="isSingleSideGroup(g)" class="dr-single-note">无其他位置文件</div>
          <label v-for="item in g.items" :key="item.path"
                 class="dr-item" :class="{ 'dr-kept': selection[g.hash] === item.path }">
            <input type="radio" :name="g.hash" :value="item.path"
                   :checked="selection[g.hash] === item.path"
                   @change="selection[g.hash] = item.path" />
            <div class="dr-thumb">
              <img v-if="!brokenThumbs[item.path]" :src="item.thumb_url" loading="lazy"
                   @error="brokenThumbs[item.path] = true" />
              <span v-else class="dr-thumb-fallback">🖼</span>
            </div>
            <div class="dr-meta">
              <div class="dr-path">{{ item.path }}</div>
              <div class="dr-sub">
                <span class="dr-tag" :class="item.selected ? 'tag-orig' : 'tag-other'">
                  {{ item.selected ? '原选中' : '其他位置' }}
                </span>
                <span>{{ formatSize(item.size) }}</span>
              </div>
            </div>
          </label>
        </fieldset>
      </div>

      <div v-if="localGroups.length" class="dr-actions">
        <button @click="emit('cancel')">稍后处理</button>
        <button @click="emit('finish')">完成处理</button>
        <button class="danger dr-confirm" :disabled="deleting" @click="confirmClean">确认清理</button>
      </div>
    </div>
  </div>
</template>

<style scoped>
.dup-review-mask { z-index: 95; display: flex; align-items: center; justify-content: center; overflow-y: hidden; padding: 16px; }
.dup-review {
  background: var(--surface); border-radius: 14px; width: min(780px, 100%);
  max-height: calc(100vh - 32px); display: flex; flex-direction: column;
  padding: 16px; box-shadow: 0 8px 32px rgba(0,0,0,.22);
}
.dr-head { display: flex; align-items: center; gap: 12px; flex: none; }
.dr-head h2 { margin: 0; font-size: 18px; }
.dr-back { border: 0; background: transparent; color: var(--accent); padding: 4px 0; }
.dr-banner { background: #fff4e5; color: #9a5b00; border-radius: 8px; padding: 10px 12px; font-size: 13px; margin-top: 12px; flex: none; }
.dr-policy { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; margin: 14px 0; flex: none; }
.dr-policy-label { font-size: 13px; color: var(--muted); }
.dr-policy button.primary-active { border-color: var(--accent); }
.dr-groups { display: flex; flex-direction: column; gap: 12px; flex: 1; min-height: 0; overflow-y: auto; padding: 2px 4px 4px 2px; }
.dr-group { border: 1px solid var(--border); border-radius: 12px; padding: 10px 12px 12px; margin: 0; }
.dr-group legend { font-size: 14px; font-weight: 600; padding: 0 6px; }
.dr-single-note { font-size: 12px; color: var(--muted); margin-bottom: 8px; }
.dr-item {
  display: flex; align-items: center; gap: 10px; padding: 8px;
  border: 1px solid var(--border); border-radius: 10px; margin-top: 6px; cursor: pointer;
}
.dr-item.dr-kept { border-color: var(--accent); background: #fff5f5; }
.dr-item input { accent-color: var(--accent); flex: none; }
.dr-thumb {
  width: 56px; height: 56px; flex: none; border-radius: 6px; overflow: hidden;
  background: var(--bg); display: grid; place-items: center;
}
.dr-thumb img { width: 100%; height: 100%; object-fit: cover; display: block; }
.dr-thumb-fallback { font-size: 22px; }
.dr-meta { min-width: 0; flex: 1; }
.dr-path { font-size: 13px; word-break: break-all; line-height: 1.4; }
.dr-sub { display: flex; align-items: center; gap: 8px; margin-top: 4px; font-size: 12px; color: var(--muted); }
.dr-tag { border-radius: 4px; padding: 1px 6px; font-size: 11px; }
.tag-orig { background: #ffe9e9; color: #c0392b; }
.tag-other { background: #e8f0fe; color: #2b6cb0; }
.dr-empty { text-align: center; padding: 36px 12px; }
.dr-empty-icon { font-size: 36px; }
.dr-empty h3 { margin: 8px 0 4px; font-size: 17px; }
.dr-actions { display: flex; justify-content: flex-end; gap: 10px; margin-top: 16px; flex: none; }
</style>

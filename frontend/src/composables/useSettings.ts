// 全局设置：模块级单例，应用启动时从后端拉取一次，两视图共享读取。
// 拉取失败回退默认值 true（开启自动退出）、original（保留原选中文件），与后端缺省定义保持一致。
import { ref } from 'vue'
import { api } from '../api'
import type { DuplicateKeepPolicy } from '../duplicate'
import { toast } from '../toast'

const autoExitSelectMode = ref(true)
const dupDefaultKeep = ref<DuplicateKeepPolicy>('original')
let loaded = false

export function getAutoExitSelectMode(): boolean {
  return autoExitSelectMode.value
}

export function getDupDefaultKeep(): DuplicateKeepPolicy {
  return dupDefaultKeep.value
}

/** 启动时拉取一次；失败静默回退默认值。重复调用不会重复拉取。 */
export async function loadSettings(): Promise<void> {
  if (loaded) return
  loaded = true
  try {
    const s = await api.settings()
    autoExitSelectMode.value = s.auto_exit_select_mode !== false
    dupDefaultKeep.value = s.duplicate_default_keep === 'other' ? 'other' : 'original'
  } catch {
    autoExitSelectMode.value = true
    dupDefaultKeep.value = 'original'
  }
}

/** 切换自动退出开关：乐观更新失败则回滚，并给出可见提示。 */
export async function setAutoExitSelectMode(v: boolean): Promise<boolean> {
  const prev = autoExitSelectMode.value
  autoExitSelectMode.value = v
  try {
    const r = await api.setSettings({ auto_exit_select_mode: v })
    autoExitSelectMode.value = r.auto_exit_select_mode
    return autoExitSelectMode.value
  } catch {
    autoExitSelectMode.value = prev
    toast('设置保存失败，已恢复原值')
    return prev
  }
}

/** 切换重复文件清理默认保留策略：乐观更新失败则回滚。 */
export async function setDupDefaultKeep(v: DuplicateKeepPolicy): Promise<DuplicateKeepPolicy> {
  const prev = dupDefaultKeep.value
  dupDefaultKeep.value = v
  try {
    const r = await api.setSettings({ duplicate_default_keep: v })
    dupDefaultKeep.value = r.duplicate_default_keep === 'other' ? 'other' : 'original'
    return dupDefaultKeep.value
  } catch {
    dupDefaultKeep.value = prev
    toast('设置保存失败，已恢复原值')
    return prev
  }
}

/** 仅供测试：重置模块状态，使每个用例独立。 */
export function resetSettingsForTest() {
  autoExitSelectMode.value = true
  dupDefaultKeep.value = 'original'
  loaded = false
}

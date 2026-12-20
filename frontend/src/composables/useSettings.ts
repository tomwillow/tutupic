// 全局设置：模块级单例，应用启动时从后端拉取一次，两视图共享读取。
// 拉取失败回退默认值 true（开启自动退出），与后端缺省定义保持一致。
import { ref } from 'vue'
import { api } from '../api'
import { toast } from '../toast'

const autoExitSelectMode = ref(true)
let loaded = false

export function getAutoExitSelectMode(): boolean {
  return autoExitSelectMode.value
}

/** 启动时拉取一次；失败静默回退默认值。重复调用不会重复拉取。 */
export async function loadSettings(): Promise<void> {
  if (loaded) return
  loaded = true
  try {
    const s = await api.settings()
    autoExitSelectMode.value = s.auto_exit_select_mode !== false
  } catch {
    autoExitSelectMode.value = true
  }
}

/** 切换开关：乐观更新失败则回滚，并给出可见提示。 */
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

/** 仅供测试：重置模块状态，使每个用例独立。 */
export function resetSettingsForTest() {
  autoExitSelectMode.value = true
  loaded = false
}

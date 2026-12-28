import { describe, it, expect, vi, beforeEach } from 'vitest'
import { api } from '../api'
import {
  getDupDefaultKeep, setDupDefaultKeep, loadSettings, resetSettingsForTest,
} from './useSettings'

describe('重复清理默认策略设置', () => {
  beforeEach(() => {
    resetSettingsForTest()
    vi.restoreAllMocks()
  })

  it('默认是保留原选中文件', () => {
    expect(getDupDefaultKeep()).toBe('original')
  })

  it('loadSettings 从后端同步 duplicate_default_keep', async () => {
    vi.spyOn(api, 'settings').mockResolvedValue({
      auto_exit_select_mode: true, duplicate_default_keep: 'other',
    })
    await loadSettings()
    expect(getDupDefaultKeep()).toBe('other')
  })

  it('setDupDefaultKeep 成功写入并更新单例', async () => {
    vi.spyOn(api, 'setSettings').mockResolvedValue({
      auto_exit_select_mode: true, duplicate_default_keep: 'other',
    })
    expect(await setDupDefaultKeep('other')).toBe('other')
    expect(getDupDefaultKeep()).toBe('other')
  })

  it('后端失败时回滚原值', async () => {
    vi.spyOn(api, 'setSettings').mockRejectedValue(new Error('fail'))
    expect(await setDupDefaultKeep('other')).toBe('original')
    expect(getDupDefaultKeep()).toBe('original')
  })
})

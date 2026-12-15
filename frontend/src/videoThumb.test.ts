import { describe, it, expect } from 'vitest'
import { isVideoFile } from './logic'

describe('isVideoFile', () => {
  it('识别后端支持的全部视频扩展名', () => {
    for (const ext of ['.mp4', '.mov', '.avi', '.mts']) {
      expect(isVideoFile(ext)).toBe(true)
    }
  })

  it('大小写不敏感且不误判图片', () => {
    expect(isVideoFile('.MP4')).toBe(true)
    expect(isVideoFile('.Mov')).toBe(true)
    expect(isVideoFile('.jpg')).toBe(false)
    expect(isVideoFile('.cr2')).toBe(false)
  })
})

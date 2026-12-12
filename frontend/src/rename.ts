// 重命名校验：规则取 ext4 ∩ NTFS 严格交集，与后端 validateRenameName 一一对应。
// 纯函数独立成文件，供对话框与 Vitest 共用，避免 UI 里散落校验逻辑。

const INVALID_CHARS = /[<>:"/\\|?*]/
const RESERVED_STEM = /^(CON|PRN|AUX|NUL|COM[1-9]|LPT[1-9])$/i

/** 按 UTF-8 字节数计算长度（ext4 文件名上限 255 字节，中文约 85 字）。 */
export function byteLength(s: string): number {
  return new TextEncoder().encode(s).length
}

/** trim 首尾空格与点（Q15）。 */
export function trimName(raw: string): string {
  return raw.replace(/^[ .]+|[ .]+$/g, '')
}

/**
 * 校验一个重命名目标名。返回 { name, error }：
 * - name 为 trim 后的规范化名称（无论是否出错都给出，便于 UI 回填）
 * - error 为空表示通过，否则为可直接显示的中文原因
 */
export function validateRenameName(raw: string): { name: string; error: string } {
  const name = trimName(raw)
  if (!name) return { name, error: '名称不能为空' }
  if (byteLength(name) > 255) return { name, error: '名称过长（最多 255 字节）' }
  for (const ch of name) {
    if (ch.charCodeAt(0) < 32 || INVALID_CHARS.test(ch)) {
      return { name, error: '名称含有非法字符：< > : " / \\ | ? *' }
    }
  }
  // 保留名：去掉扩展名后判断（CON.txt / com1.jpg 也命中）
  const dot = name.lastIndexOf('.')
  const stem = dot > 0 ? name.slice(0, dot) : name
  if (RESERVED_STEM.test(stem)) return { name, error: '名称是系统保留名，请换一个' }
  return { name, error: '' }
}

/**
 * 计算对话框文本框的默认选中区间（Q3）：
 * - 文件夹：全选
 * - 文件：只选主名、保留扩展名（最后一个点之后的部分不算）
 */
export function defaultSelection(name: string, isDir: boolean): { start: number; end: number } {
  if (isDir) return { start: 0, end: name.length }
  const dot = name.lastIndexOf('.')
  const end = dot > 0 ? dot : name.length
  return { start: 0, end }
}

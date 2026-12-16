// 图片无损编辑的纯逻辑。
// 编辑态用「连续累积角度 + 翻转布尔」表示，保证 CSS 旋转动画方向正确：
//   - rotate 角度按数值插值（左转两次 = -90 → -180，而不是被 matrix 分解走反向 270°）
//   - 180° 直接 deg += 180，天然基于当前角度
// 提交后端时再归一化成 8 种 D4 op（后端 jpegtran 同构）。

export type EditTransform =
  | 'none' | 'rot90' | 'rot180' | 'rot270'
  | 'flipH' | 'flipV' | 'transpose' | 'transverse'

export type EditOp = 'rot90' | 'rot180' | 'rot270' | 'flipH' | 'flipV' | 'reset'

// 连续编辑状态：deg 可无限累积（90 的倍数，可正可负），不取模。
export interface EditState {
  deg: number
  flipH: boolean
  flipV: boolean
}
export const IDENTITY_EDIT: EditState = { deg: 0, flipH: false, flipV: false }

type Mat = [number, number, number, number]

const ELEMENTS: Record<EditTransform, Mat> = {
  none: [1, 0, 0, 1],
  rot90: [0, -1, 1, 0],
  rot180: [-1, 0, 0, -1],
  rot270: [0, 1, -1, 0],
  flipH: [-1, 0, 0, 1],
  flipV: [1, 0, 0, -1],
  transpose: [0, 1, 1, 0],
  transverse: [0, -1, -1, 0],
}

// matMul 返回「先施加 x，再施加 y」的合成矩阵 = y * x。
function matMul(x: Mat, y: Mat): Mat {
  return [
    y[0] * x[0] + y[1] * x[2], y[0] * x[1] + y[1] * x[3],
    y[2] * x[0] + y[3] * x[2], y[2] * x[1] + y[3] * x[3],
  ]
}

function matName(m: Mat): EditTransform {
  for (const name of Object.keys(ELEMENTS) as EditTransform[]) {
    const e = ELEMENTS[name]
    if (m[0] === e[0] && m[1] === e[1] && m[2] === e[2] && m[3] === e[3]) return name
  }
  return 'none'
}

// canEdit 仅 jpg/jpeg 后缀且 media_type=image 可无损编辑。
export function canEdit(path: string, mediaType: string): boolean {
  if (mediaType !== 'image') return false
  const ext = path.slice(path.lastIndexOf('.') + 1).toLowerCase()
  return ext === 'jpg' || ext === 'jpeg'
}

// applyEditState 在当前连续状态上施加一个用户操作。
// 旋转累加角度（连续，不取模）；翻转切换布尔；reset 回 identity。
export function applyEditState(s: EditState, op: EditOp): EditState {
  switch (op) {
    case 'rot90': return { ...s, deg: s.deg + 90 }
    case 'rot270': return { ...s, deg: s.deg - 90 } // 左转 = 逆时针 = -90
    case 'rot180': return { ...s, deg: s.deg + 180 }
    case 'flipH': return { ...s, flipH: !s.flipH }
    case 'flipV': return { ...s, flipV: !s.flipV }
    case 'reset': return { ...IDENTITY_EDIT }
  }
}

// editTransformCss 生成固定结构的 CSS transform。
// 结构固定（rotate + scaleX + scaleY）→ 浏览器对 rotate 做角度数值插值，方向正确；
// 翻转时组件临时关闭 transition，scale 瞬间切换（无压扁动画）。
export function editTransformCss(s: EditState): string {
  return `rotate(${s.deg}deg) scaleX(${s.flipH ? -1 : 1}) scaleY(${s.flipV ? -1 : 1})`
}

// normalizeEditState 把连续状态归一化为单个 D4 op 提交后端（8 种之一）。
// 合成矩阵 M = Rotate(deg) · ScaleY(flipV) · ScaleX(flipH)（CSS transform 从右到左作用）。
export function normalizeEditState(s: EditState): EditTransform {
  const norm = ((s.deg % 360) + 360) % 360 // 0 / 90 / 180 / 270（deg 均为 90 的倍数）
  const rad = (norm * Math.PI) / 180
  const cos = Math.round(Math.cos(rad))
  const sin = Math.round(Math.sin(rad))
  const rot: Mat = [cos, -sin, sin, cos] // CSS rotate → [[cos,-sin],[sin,cos]]
  const sx: Mat = [s.flipH ? -1 : 1, 0, 0, 1]
  const sy: Mat = [1, 0, 0, s.flipV ? -1 : 1]
  // M = rot · sy · sx
  return matName(matMul(matMul(sx, sy), rot))
}

// hasPendingEdit 归一化后非 none 才算未保存改动（整圈回原位视为无改动）。
export function hasPendingEdit(s: EditState): boolean {
  return normalizeEditState(s) !== 'none'
}

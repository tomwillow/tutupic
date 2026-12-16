// 图片无损编辑的纯逻辑：D4 变换群（与后端 edit.go 同构）+ 可编辑判定。
// 变换以 2x2 矩阵 [a,b,c,d]（表示 [[a,b],[c,d]]）表示，元素取自 {0,±1}。

export type EditTransform =
  | 'none' | 'rot90' | 'rot180' | 'rot270'
  | 'flipH' | 'flipV' | 'transpose' | 'transverse'

export type EditOp = 'rot90' | 'rot180' | 'rot270' | 'flipH' | 'flipV' | 'reset'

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

// applyEditOp 在当前累积变换上施加一个用户操作（reset 回到 none）。
export function applyEditOp(current: EditTransform, op: EditOp): EditTransform {
  if (op === 'reset') return 'none'
  return matName(matMul(ELEMENTS[current], ELEMENTS[op]))
}

// hasPendingEdit 是否有未保存改动（none 视为无）。
export function hasPendingEdit(t: EditTransform): boolean {
  return t !== 'none'
}

// editCssMatrix 把变换转成 CSS matrix() 字符串。
// 内部矩阵 [a,b,c,d] = [[a,b],[c,d]]；CSS matrix(a,b,c,d,e,f) = [[a,c],[b,d]] + 平移。
// 故映射为 matrix(a, c, b, d, 0, 0)。
export function editCssMatrix(t: EditTransform): string {
  const [a, b, c, d] = ELEMENTS[t]
  return `matrix(${a}, ${c}, ${b}, ${d}, 0, 0)`
}

// editOpToServerOp 前端变换 → 后端 op（8 种同构，原样返回）。
export function editOpToServerOp(t: EditTransform): EditTransform {
  return t
}

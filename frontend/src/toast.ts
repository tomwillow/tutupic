// 轻量全局 toast：模块级队列 + App 挂载渲染。
// 任何组件 import { toast } 后直接调用，替代粗暴的 alert。
import { ref } from 'vue'

export interface ToastItem { id: number; text: string }

export const toasts = ref<ToastItem[]>([])
let seq = 0

/** 弹出一条提示，ms 毫秒后自动消失。 */
export function toast(text: string, ms = 3200): void {
  const id = ++seq
  toasts.value.push({ id, text })
  setTimeout(() => {
    toasts.value = toasts.value.filter(t => t.id !== id)
  }, ms)
}

// =============== 联机显示格式与剪贴板 ===============
// 说明：统一格式化端口与安全复制文本，供大厅、房间、弹窗与诊断抽屉复用；不改变后端状态。
import {ClipboardSetText} from '../../wailsjs/runtime/runtime'
import type {PortDecl} from '../types/multiplayer'

export function portText(decl: PortDecl): string {
  const range = decl.count > 1 ? `${decl.port}–${decl.port + decl.count - 1}` : `${decl.port}`
  return `${decl.proto === 'both' ? 'TCP+UDP' : decl.proto.toUpperCase()} ${range}`
}

export function protoLabel(proto: string): string {
  return proto === 'tcp' ? 'TCP' : proto === 'udp' ? 'UDP' : 'TCP+UDP'
}

// 说明：按 Wails、浏览器剪贴板、临时文本框的顺序尝试复制，全部失败时由调用方提示用户。
export async function copyMultiplayerText(text: string): Promise<void> {
  try {
    const win = window as Window & {runtime?: {ClipboardSetText?: unknown}}
    if (typeof win.runtime?.ClipboardSetText === 'function' && await ClipboardSetText(text)) return
  } catch {
    // 桌面桥调用失败时继续尝试浏览器剪贴板。
  }
  try {
    if (navigator.clipboard?.writeText) {
      await navigator.clipboard.writeText(text)
      return
    }
  } catch {
    // 浏览器拒绝写入时，仍可尝试复制当前选区。
  }

  let textarea: HTMLTextAreaElement | undefined
  try {
    textarea = document.createElement('textarea')
    textarea.value = text
    textarea.style.position = 'fixed'
    textarea.style.opacity = '0'
    document.body.appendChild(textarea)
    textarea.select()
    if (document.execCommand('copy')) return
  } catch {
    // 不支持选区复制和命令返回失败使用相同的错误提示。
  } finally {
    textarea?.remove()
  }
  throw new Error('写入剪贴板失败')
}

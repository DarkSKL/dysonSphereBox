import type { PetSize } from '../size'

// =============== WebView2 协议 ===============
// 宿主负责显示与设置。这里仅传输交互命令和当前 CSS 像素中的命中范围。
export interface HostState {
  visible: boolean
  independent: boolean
  passthrough: boolean
  size: PetSize
  motion: boolean
  expression?: string
  snapshot: string
  /** 各显示器工作区相对于虚拟桌面的比例，首项为首选屏。 */
  workAreas?: WorkArea[]
  /** 宿主成对注册显示和穿透快捷键；冲突后切到带 Shift 的备用组合。 */
  shortcutShift?: boolean
  /** 两组快捷键均不可用或穿透失败时给出恢复提示。 */
  shortcutError?: string
}

export type Point = { x: number; y: number }
export type WorkArea = { left: number; top: number; right: number; bottom: number }
export type Circle = Point & { r: number }
export type CapturedOrb = Point & { png: string }
type Capture = (width: number, height: number) => CapturedOrb | null
export type PetAction = 'restore' | 'independent' | 'passthrough' | 'size' | 'hide' | 'snapshot'
type RegionMessage = {
  type: 'regions'
  width: number
  height: number
  circles: Circle[]
  polygons: Point[][]
}
type HostMessage = { type: 'ready' } | { type: 'menu-focus'; value: string } | RegionMessage | { type: 'action'; action: PetAction; value: string }
type PetWindow = Window & {
  chrome?: { webview?: { postMessage(message: string): void } }
  __dsboxPetReceive?: (state: HostState) => void
  __dsboxPetCapture?: Capture
}

const host = window as PetWindow

export function send(message: HostMessage): void {
  host.chrome?.webview?.postMessage(JSON.stringify(message))
}

// 先安装接收与取样入口，再通知宿主。页面卸载时只解除本次安装的回调。
export function connect(receive: (state: HostState) => void, capture: Capture): () => void {
  host.__dsboxPetReceive = receive
  host.__dsboxPetCapture = capture
  send({ type: 'ready' })
  return () => {
    if (host.__dsboxPetReceive === receive) delete host.__dsboxPetReceive
    if (host.__dsboxPetCapture === capture) delete host.__dsboxPetCapture
  }
}

export function sendAction(action: PetAction, value = ''): void {
  send({ type: 'action', action, value })
}

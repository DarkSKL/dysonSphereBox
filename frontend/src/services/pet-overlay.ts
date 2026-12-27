import {computed, readonly, shallowRef} from 'vue'
import {EventsEmit, EventsOn} from '../../wailsjs/runtime/runtime'
import {isPetSize, type PetSize} from '../pet/size'

// =============== 悬浮宠物事件契约 ===============
// 说明：主窗与设置页共用完整快照。最小化、独立模式和临时隐藏由原生层统一处理。
export interface PetOverlayState {
  readonly enabled: boolean
  readonly independent: boolean
  readonly passthrough: boolean
  readonly size: PetSize
  readonly visible: boolean
  readonly supported: boolean
  readonly hidden: boolean
  readonly error: string
  readonly shortcutError: string
  // 旧版宿主没有该字段，收到降级回执后两组快捷键同时加按 Shift。
  readonly shortcutShift?: boolean
}

type ToggleSetting = 'enabled' | 'independent' | 'passthrough'
export type PetOverlaySetting = ToggleSetting | 'size'

// 档位和开关分别携带字符串和布尔值，等待回执时仍保留指令与值的对应关系。
type PendingCommand = [action: ToggleSetting, value: boolean]
  | [action: 'size', value: PetSize]
  | [action: 'show' | 'hide' | 'restore']
type PetOverlayCommand = PendingCommand | [action: 'motion', value: boolean] | [action: 'expression', value: string]
type Connection = 'syncing' | 'ready' | 'unavailable' | 'timed-out'
type EventBridge = {EventsOnMultiple?: unknown; EventsEmit?: unknown}

const state = shallowRef<PetOverlayState | null>(null)
const connection = shallowRef<Connection>('syncing')
const pending = shallowRef<PendingCommand | null>(null)
const commandError = shallowRef('')
export const petOverlayState = readonly(state)
export const petOverlayConnection = readonly(connection)
export const petOverlayPending = computed(() => pending.value?.[0])
export const petOverlayCommandError = readonly(commandError)
// 关闭功能到原生隐藏回执之间仍可能可见。断线时也保留最后确认的归属，避免出现两个球。
export const petOverlayVisible = computed(() => state.value?.supported === true && state.value.visible)

const booleanFields = ['enabled', 'independent', 'passthrough', 'visible', 'supported', 'hidden'] as const

/** 丢弃不完整事件，避免用空字段误判原生窗口已收回。 */
function isOverlayState(value: unknown): value is PetOverlayState {
  if (!value || typeof value !== 'object') return false
  const fields = value as Record<string, unknown>
  return isPetSize(fields.size) && booleanFields.every(field => typeof fields[field] === 'boolean')
    && typeof fields.error === 'string' && typeof fields.shortcutError === 'string'
    && (fields.shortcutShift === undefined || typeof fields.shortcutShift === 'boolean')
}

function eventBridge(): EventBridge | undefined {
  const runtime = (window as Window & {runtime?: EventBridge}).runtime
  if (typeof runtime?.EventsOnMultiple === 'function' && typeof runtime.EventsEmit === 'function') return runtime
}

// =============== 指令确认 ===============
// 说明：快捷键和窗口事件也会产生快照。仅匹配本次目标才结束等待，超时只回读，不重放用户操作。
let commandTimer: number | undefined

function commandApplied(next: PetOverlayState): boolean {
  const request = pending.value
  if (!request) return false
  const [action, value] = request
  switch (action) {
    case 'show': return next.visible && !next.hidden
    case 'hide': return !next.visible
    case 'restore': return !next.visible && !next.hidden
    default: return next[action] === value
  }
}

function finishCommand(error = ''): void {
  window.clearTimeout(commandTimer)
  commandTimer = undefined
  pending.value = null
  commandError.value = error
}

/** 主窗设置和快捷栏共用发送入口。动画偏好没有单独回执，不参与用户操作的等待。 */
export function sendPetOverlayCommand(...command: PetOverlayCommand): void {
  if (!state.value?.supported || connection.value !== 'ready') return
  const [action, value] = command
  if (action === 'size' && (!isPetSize(value) || value === state.value.size)) return
  if (action !== 'motion' && action !== 'expression') {
    if (pending.value) return
    pending.value = command
    commandError.value = ''
    // 原生层只在快照变化时广播，回执丢失或连续两次发生相同错误时需主动核对。
    commandTimer = window.setTimeout(() => {
      commandTimer = window.setTimeout(() => finishCommand('未确认操作结果，请核对当前状态后重试。'), 4000)
      syncPetOverlayState()
    }, 1000)
  }
  try {
    const bridge = eventBridge()
    if (!bridge || bridge !== subscription?.bridge) throw new Error()
    EventsEmit('box-pet:command', action, value === undefined ? '' : String(value))
  } catch {
    disconnect('unavailable')
  }
}

// =============== 状态同步与重连 ===============
// 说明：先订阅再请求。前台回读不清空界面，丢失回执时重新绑定，旧回调不能覆盖新连接。
const syncDelays = [250, 500, 1000, 2000, 2000]
let subscription: {bridge: EventBridge; stop?: () => void} | undefined
let syncTimer: number | undefined

/** 先解除订阅归属，底层已断开或解绑抛错时也能忽略旧回调。 */
function unsubscribe(): void {
  const previous = subscription
  subscription = undefined
  try {
    previous?.stop?.()
  } catch {
    // 失效的桥接可能无法撤销监听，不影响下一次订阅。
  }
}

/** 未收到有效回执时保留旧快照，明确标记失联并释放交互锁。 */
function disconnect(reason: 'unavailable' | 'timed-out'): void {
  window.clearTimeout(syncTimer)
  syncTimer = undefined
  // 桥接仍在时保留订阅，允许超时后迟到的原生回执自行恢复连接。
  if (reason === 'unavailable') unsubscribe()
  connection.value = reason
  if (pending.value) finishCommand('悬浮宠物连接中断，请重新同步后核对操作结果。')
}

function receiveState(payload: unknown): void {
  if (!isOverlayState(payload)) return
  window.clearTimeout(syncTimer)
  syncTimer = undefined
  if (connection.value !== 'ready') commandError.value = ''
  if (commandApplied(payload) || !payload.supported || payload.error
    || (pending.value?.[0] === 'passthrough' && payload.shortcutError)) {
    finishCommand()
  }
  state.value = payload
  connection.value = 'ready'
}

function requestState(attempt: number): void {
  const bridge = eventBridge()
  const delay = syncDelays[attempt]
  if (delay === undefined) {
    disconnect(bridge ? 'timed-out' : 'unavailable')
    return
  }
  syncTimer = window.setTimeout(() => requestState(attempt + 1), delay)
  if (!bridge) return
  try {
    if (bridge !== subscription?.bridge || attempt === 2) {
      unsubscribe()
      const current: NonNullable<typeof subscription> = {bridge}
      subscription = current
      current.stop = EventsOn('box-pet:state', (payload: unknown) => {
        if (subscription === current && bridge === eventBridge()) receiveState(payload)
      })
    }
    EventsEmit('box-pet:command', 'sync', '')
  } catch {
    // 启动或重连途中允许原生监听器稍后就绪，保留本轮重试计时。
    unsubscribe()
  }
}

/** 启动、手动重试和前台唤醒共用同一轮回读，避免聚焦与重新可见重复发起请求。 */
export function syncPetOverlayState(): void {
  if (syncTimer !== undefined) return
  if (connection.value !== 'ready' || eventBridge() !== subscription?.bridge) {
    unsubscribe()
    connection.value = 'syncing'
  }
  requestState(0)
}

/** 无桌面桥接的浏览器和明确不支持的平台不做周期性请求。 */
export function refreshPetOverlayState(): void {
  if (document.hidden || state.value?.supported === false) return
  if (!eventBridge() && connection.value === 'unavailable') return
  syncPetOverlayState()
}

/** 应用卸载时撤销所有计时和订阅，防止重挂载后旧消息影响新实例。 */
export function stopPetOverlaySync(): void {
  window.clearTimeout(syncTimer)
  syncTimer = undefined
  unsubscribe()
  finishCommand()
  state.value = null
  connection.value = 'syncing'
}

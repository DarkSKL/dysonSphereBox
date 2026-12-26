import {computed, shallowRef} from 'vue'
import {EventsOn} from '../../wailsjs/runtime/runtime'
import {actions, states, type PetAction, type PetState} from '../packages/orb-pet'
import {eventBus} from '../utils/event-bus'

// =============== 盒子宠物表现接口 ===============
// 说明：前端与 Wails 共用指令。睡眠期间只记录最新业务状态，不播放或排队短动作。
// 使用：用 wake / sleep 控制唤醒和睡眠，用 state 更新任务表情，reset 只清除任务表情。
export type PetCommand =
  | {type: 'wake'}
  | {type: 'sleep'}
  | {type: 'state'; state: PetState}
  | {type: 'action'; action: PetAction}
  | {type: 'reset'}

// 每次启动盒子时默认睡眠。切换页面或主题沿用当前选择，任务完成不会擅自唤醒。
const awake = shallowRef(false)
const requestedState = shallowRef<PetState | null>(null)
// 页面临时表情仅在激活期间覆盖日常状态，退出后恢复外部指令。
export const controlExpression = shallowRef<PetState | null>(null)
export const petState = computed<PetState | null>(() => awake.value ? controlExpression.value ?? requestedState.value : 'sleeping')

/** 这里只切换视觉状态。来自桌面端的未知指令忽略，避免意外打断当前动作。 */
export function dispatchPetCommand(command: PetCommand): void {
  switch (command?.type) {
    case 'wake':
      if (requestedState.value === 'sleeping') requestedState.value = null
      if (!awake.value) {
        awake.value = true
        eventBus.emit('pet:action:before', 'bounce')
      }
      break
    case 'sleep':
      awake.value = false
      break
    case 'state':
      if (states.some(option => option.id === command.state)) requestedState.value = command.state
      break
    case 'action':
      if (petState.value !== 'sleeping' && actions.includes(command.action)) {
        eventBus.emit('pet:action:before', command.action)
      }
      break
    case 'reset':
      requestedState.value = null
      break
  }
}

/** Wails 可通过 pet:command 发送单个指令对象，纯前端预览直接调用上面的入口。 */
export function installPetCommands(): () => void {
  const runtime = (window as Window & {runtime?: {EventsOnMultiple?: unknown}}).runtime
  if (typeof runtime?.EventsOnMultiple !== 'function') return () => undefined
  return EventsOn('pet:command', dispatchPetCommand)
}

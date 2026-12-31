import {preferences} from './control-preferences'
import {agentExpression, installAgentPet} from './agent-pet'
import {companion, installCompanion} from './agent-control'
import {computed, shallowRef, watch} from 'vue'
import {EventsOn} from '../../wailsjs/runtime/runtime'
import {actions, isPetState, type PetAction, type PetState} from '../pet/renderer/catalog'
import {eventBus} from '../utils/event-bus'

// =============== 盒子宠物表现接口 ===============
// 说明：前端与 Wails 共用指令。睡眠期间只记录最新业务状态，不播放或排队短动作。
// 使用：用 wake / sleep 控制唤醒和睡眠，用 state 更新任务表情，reset 只清除任务表情。
type PetCommand =
  | {type: 'wake'}
  | {type: 'sleep'}
  | {type: 'state'; state: PetState}
  | {type: 'action'; action: PetAction}
  | {type: 'reset'}

// 默认未激活。Agent 反馈可暂时覆盖睡眠画面，不改变点击激活资格。
const awake = shallowRef(false)
const requestedState = shallowRef<PetState | null>(null)
// 页面临时表情仅在激活期间覆盖日常状态，退出后恢复外部指令。
export const controlExpression = shallowRef<PetState | null>(null)
// =============== 全局交互与空闲轮换 ===============
// 说明：未激活时循环睡眠动作，单击短暂睁一只眼。激活后播放短暂表情，结束回到待机。
const interactions = [
  'wronged', 'tsundere', 'disgusted', 'speechless', 'eager', 'contented',
  'tongue', 'grimace', 'playingDead', 'sneaking', 'eyeRoll', 'dizzy',
  'cuddle', 'coax', 'blush', 'heartHands', 'nuzzle',
] satisfies PetState[]
const rests = ['yawn', 'snore', 'dreaming', 'snooze'] satisfies PetState[]
const resting = shallowRef<PetState>('sleeping')
const transient = shallowRef<PetState | null>(null)
let previous: PetState | null = null
let idleTimer: number | undefined
let expressionTimer: number | undefined
const peekDuration = 2000
const wakeDuration = 2500
const interactionDuration = 3000
export const petActivated = computed(() => awake.value)
export const petBusy = computed(() => !!agentExpression.value)
// 伴随反馈独立于交互锁，待审批时仍能打开外窗工具。
const companionExpression = computed<PetState | null>(() => {
  const value = companion.value?.expression
  return isPetState(value) && value !== 'idle' ? value : null
})
export const petState = computed<PetState>(() => companionExpression.value ?? agentExpression.value ?? (awake.value
  ? transient.value ?? controlExpression.value ?? requestedState.value ?? 'idle'
  : transient.value ?? resting.value))

function choose(pool: readonly PetState[], last: PetState | null): PetState {
  const choices = pool.filter(id => id !== last)
  return choices[Math.floor(Math.random() * choices.length)]
}

/** 只有小球互动和主控输入续期，切页、鼠标经过或睡眠动画不续期。 */
export function resetPetTimeout(): void {
  window.clearTimeout(idleTimer)
  const seconds = preferences.value.idle
  if (awake.value && !petBusy.value && seconds > 0) {
    idleTimer = window.setTimeout(() => dispatchPetCommand({type: 'sleep'}), seconds * 1000)
  }
}

function clearExpression(): void {
  window.clearTimeout(expressionTimer)
  expressionTimer = undefined
  transient.value = null
}

// 同一计时器管理睁眼、唤醒和点击表情，新的动作会取消旧动作的恢复计划。
function playExpression(state: PetState, duration: number): void {
  window.clearTimeout(expressionTimer)
  transient.value = state
  expressionTimer = window.setTimeout(clearExpression, duration)
}

/** 睡眠单击只睁一只眼。激活后单击重选表情，3 秒后回到待机并继续计算休眠时间。 */
export function interactWithPet(): void {
  if (petBusy.value) return
  if (!awake.value) {
    playExpression('peeking', peekDuration)
    return
  }
  controlExpression.value = null
  requestedState.value = null
  previous = choose(interactions, previous)
  playExpression(previous, interactionDuration)
  resetPetTimeout()
}

function installRest(): () => void {
  const stopIdle = watch([awake, petBusy, () => preferences.value.idle], () => {
    if (petBusy.value) clearExpression()
    resetPetTimeout()
  }, {immediate: true, flush: 'sync'})
  const stopRest = watch([awake, petBusy, transient], ([active, busy, expression], _, cleanup) => {
    if (active || busy || expression) return
    const rotate = () => { resting.value = choose(rests, resting.value) }
    rotate()
    const timer = window.setInterval(rotate, 7000)
    cleanup(() => window.clearInterval(timer))
  }, {immediate: true, flush: 'sync'})
  return () => {
    stopRest()
    stopIdle()
    window.clearTimeout(idleTimer)
    clearExpression()
  }
}

/** 这里只切换视觉状态。来自桌面端的未知指令忽略，避免意外打断当前动作。 */
export function dispatchPetCommand(command: PetCommand): void {
  switch (command?.type) {
    case 'wake':
      if (petBusy.value || awake.value) break
      requestedState.value = null
      controlExpression.value = null
      playExpression('waking', wakeDuration)
      awake.value = true
      break
    case 'sleep':
      if (petBusy.value) break
      awake.value = false
      controlExpression.value = null
      clearExpression()
      break
    case 'state':
      if (isPetState(command.state)) {
        clearExpression()
        requestedState.value = command.state
      }
      break
    case 'action':
      if (awake.value && !petBusy.value && actions.includes(command.action)) {
        eventBus.emit('pet:action:before', command.action)
      }
      break
    case 'reset':
      requestedState.value = null
      break
  }
}

/** Wails 可通过 pet:command 发送单个指令对象，盒内交互直接调用同一入口。 */
export function installPetCommands(): () => void {
  const runtime = (window as Window & {runtime?: {EventsOnMultiple?: unknown}}).runtime
  const stopRest = installRest()
  if (typeof runtime?.EventsOnMultiple !== 'function') return stopRest
  const stopAgent = installAgentPet()
  const stopCompanion = installCompanion()
  const stopCommands = EventsOn('pet:command', dispatchPetCommand)
  return () => { stopRest(); stopAgent(); stopCompanion(); stopCommands() }
}

import {onActivated, onBeforeUnmount, onDeactivated, watch} from 'vue'
import {controlExpression, dispatchPetCommand, petState} from '../services/box-pet'
import type {PetState} from '../packages/orb-pet'

// =============== 主控宠物交互 ===============
// 说明：仅入口页计时休眠。会话任务优先于输入反馈，缓存页停用时释放临时表情。
export function useControlPet(home = false) {
  let active = false
  let idleTimer: number | undefined
  let expressionTimer: number | undefined
  const events = ['pointermove', 'pointerdown', 'keydown', 'wheel'] as const

  function touch(): void {
    if (!home || !active || petState.value === 'sleeping') return
    window.clearTimeout(idleTimer)
    idleTimer = window.setTimeout(() => {
      if (active) dispatchPetCommand({type: 'sleep'})
    }, 90_000)
  }

  function show(state: PetState | null, duration?: number): void {
    if (!active) return
    window.clearTimeout(expressionTimer)
    controlExpression.value = state
    if (duration) expressionTimer = window.setTimeout(() => show(null), duration)
  }

  // 聚焦或继续输入均可唤醒已休眠的小球。
  function wake(): void {
    if (!active) return
    if (petState.value === 'sleeping') dispatchPetCommand({type: 'wake'})
    touch()
  }

  function listen(): void {
    wake()
    show('listening', 1500)
  }

  watch(petState, state => {
    if (state === 'sleeping') show(null)
    else touch()
  })
  onActivated(() => {
    active = true
    if (home) events.forEach(event => window.addEventListener(event, touch, {passive: true}))
    touch()
  })

  function release(): void {
    if (!active) return
    show(null)
    active = false
    window.clearTimeout(idleTimer)
    if (home) events.forEach(event => window.removeEventListener(event, touch))
  }
  onDeactivated(release)
  onBeforeUnmount(release)
  return {wake, listen, show}
}

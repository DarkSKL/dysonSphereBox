import {onActivated, onBeforeUnmount, onDeactivated, watch} from 'vue'
import {preferences} from './useControlChat'
import {controlExpression, dispatchPetCommand, petActivated, petBusy, resetPetTimeout} from '../services/box-pet'
import type {PetState} from '../pet/renderer'

// =============== 主控宠物交互 ===============
// 说明：自动休眠由全局服务计时。会话任务优先于输入反馈，缓存页停用时释放临时表情。
export function useControlPet() {
  let active = false
  let expressionTimer: number | undefined

  function show(state: PetState | null, duration?: number): void {
    if (!active) return
    window.clearTimeout(expressionTimer)
    controlExpression.value = state
    if (duration) expressionTimer = window.setTimeout(() => show(null), duration)
  }

  // 聚焦或继续输入均可唤醒已休眠的小球。
  function wake(): void {
    if (!active || petBusy.value) return
    if (preferences.value.wake && !petActivated.value) dispatchPetCommand({type: 'wake'})
    resetPetTimeout()
  }

  function listen(): void {
    wake()
    if (!petBusy.value && preferences.value.listen && petActivated.value) show('listening', 1500)
  }

  watch([petActivated, petBusy], ([awake, busy]) => {
    if (!awake || busy) show(null)
  })
  onActivated(() => { active = true })

  function release(): void {
    if (!active) return
    show(null)
    active = false
  }
  onDeactivated(release)
  onBeforeUnmount(release)
  return {wake, listen, show}
}

import {shallowRef} from 'vue'
import {EventsOn} from '../../wailsjs/runtime/runtime'
import * as control from '../../wailsjs/go/agent/AgentService'
import * as bridge from '../../wailsjs/go/system/GameBridgeService'
import type {Board, BridgeStatus, Companion, GameAction} from './game-display'

// =============== 主控视图绑定与事件 ===============
// 说明：只复用生成的方法。独立外窗通过原生白名单操作，不导入此模块。
export {control, bridge}
export const companion = shallowRef<Companion | null>(null)

export function installCompanion(): () => void {
  let closed = false
  function accept(value: Companion): void {
    if (closed || !value || (companion.value && value.updatedAt < companion.value.updatedAt)) return
    companion.value = value
  }
  const stop = EventsOn('agent:companionUpdated', accept)
  void control.GetCompanionState('').then(accept).catch(() => undefined)
  return () => { closed = true; stop(); companion.value = null }
}

export function subscribeControl(callbacks: {
  bridge: (value: BridgeStatus) => void
  board: (value: Board) => void
  action: (value: GameAction) => void
  changed: (version: number) => void
}): () => void {
  const stops = [
    EventsOn('gamebridge:statusUpdated', callbacks.bridge),
    EventsOn('agent:blackboardUpdated', callbacks.board),
    EventsOn('agent:gameActionUpdated', callbacks.action),
    EventsOn('agent:harnessChanged', callbacks.changed),
  ]
  return () => stops.forEach(stop => stop())
}

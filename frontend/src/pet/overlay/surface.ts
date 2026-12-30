import {ref, shallowRef} from 'vue'
import {mergeSessionDelta} from '../../composables/agent/session-delta'
import {mergeAction, type Board, type BridgeStatus, type Companion, type GameAction} from '../../services/game-display'
import type {AgentSession, AgentSessionDelta, GamePermissionStage} from '../../services/agent'
import type {ToolId} from '../catalog'
import {sendAction, type PetAction} from './host'

// =============== 独立页面的有界业务视图 ===============
// 说明：卡片聚焦先取首帧，再按窗口序号及聊天修订号归并。页面不能调用 Wails 或传入会话标识。
export interface SurfaceFrame {
  card: ToolId | ''
  kind: 'snapshot' | 'expression' | 'delta' | 'board' | 'action' | 'stage' | 'bridge' | 'companion' | 'error' | 'result'
  epoch: number
  seq: number
  sessionId?: string
  data: unknown
}

interface Brain {
  session: AgentSession | null
  actions: GameAction[]
  companion?: Companion
}

export const session = shallowRef<AgentSession | null>(null)
export const actions = shallowRef<GameAction[]>([])
export const companion = shallowRef<Companion>()
export const bridge = shallowRef<BridgeStatus>()
export const board = shallowRef<Board | null>(null)
export const stage = ref<GamePermissionStage>('readonly')
export const problem = ref('')
export const feedback = ref('')
export const pending = ref('')
export const memo = ref('')
export const ready = ref(false)
let focused: ToolId | '' = ''
let epoch = 0
let seq = 0
let repairing = false

export function focusCard(next: ToolId | ''): void {
  focused = next
  session.value = null
  actions.value = []
  board.value = null
  companion.value = undefined
  bridge.value = undefined
  problem.value = feedback.value = pending.value = ''
  ready.value = repairing = false
  sendAction('card-focus', next)
}

export function command(action: PetAction, value = ''): void {
  if (action !== 'game-stop' && (pending.value || !ready.value)) return
  problem.value = feedback.value = ''
  if (action !== 'game-stop') pending.value = action
  sendAction(action, value)
}

function repair(): void {
  if (!focused || repairing) return
  repairing = true
  ready.value = false
  sendAction('card-focus', focused)
}

function applySnapshot(data: unknown): void {
  if (focused === 'brain') {
    const value = data as Brain
    session.value = value.session
    actions.value = value.actions ?? []
    companion.value = value.companion
  } else if (focused === 'notes') {
    board.value = data as Board | null
  } else if (focused === 'monitor') {
    const value = data as {bridge: BridgeStatus; stage: GamePermissionStage}
    bridge.value = value.bridge
    stage.value = value.stage
  }
  ready.value = true
  problem.value = pending.value = ''
}

// 只消费当前焦点的代次，终态动作按原操作号单向合并。丢序只请求当前卡片重发，绝不重放控制命令。
export function receiveSurface(batch: SurfaceFrame[], expression: (id: string) => void): void {
  if (!Array.isArray(batch)) return
  for (const frame of batch) {
    if (frame.epoch < epoch || frame.card !== focused) continue
    if (frame.epoch > epoch) {
      epoch = frame.epoch
      seq = 0
      repairing = false
    }
    if (frame.seq <= seq) continue
    if (frame.seq !== seq + 1) { repair(); continue }
    seq = frame.seq
    if (frame.kind === 'expression') {
      if (typeof frame.data === 'string') expression(frame.data)
      continue
    }
    if (frame.kind === 'snapshot') { applySnapshot(frame.data); continue }
    if (frame.kind === 'error') {
      problem.value = String(frame.data)
      pending.value = ''
      continue
    }
    if (frame.kind === 'result') {
      if (frame.data === 'game-stop') feedback.value = '已急停，已提交的操作仍可查回'
      if (frame.data === 'bridge-reconnect') feedback.value = '已重新检测游戏桥'
      if (frame.data === pending.value) pending.value = ''
      continue
    }
    if (!ready.value || repairing) { repair(); continue }
    if (frame.kind === 'delta' && focused === 'brain') {
      const previous = session.value
      if (!previous || frame.sessionId !== previous.id) { repair(); continue }
      const merged = mergeSessionDelta(previous, frame.data as AgentSessionDelta)
      if (!merged) { repair(); continue }
      session.value = {...merged, messages: merged.messages.slice(-20)}
    } else if (frame.kind === 'action' && focused === 'brain' && frame.sessionId === session.value?.id) {
      actions.value = mergeAction(actions.value, frame.data as GameAction).slice(0, 12)
    } else if (frame.kind === 'companion' && focused === 'brain') {
      const next = frame.data as Companion
      if (!companion.value || next.updatedAt >= companion.value.updatedAt) companion.value = next
    } else if (frame.kind === 'board' && focused === 'notes') {
      const next = frame.data as Board
      if (!board.value || (board.value.sessionId === next.sessionId && board.value.revision < next.revision)) board.value = next
    } else if (frame.kind === 'bridge' && focused === 'monitor') {
      const next = frame.data as BridgeStatus
      if (!bridge.value || next.updatedAt >= bridge.value.updatedAt) bridge.value = next
    } else if (frame.kind === 'stage' && focused === 'monitor') {
      stage.value = frame.data as GamePermissionStage
    }
  }
}

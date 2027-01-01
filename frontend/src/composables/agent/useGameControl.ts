import {computed, onActivated, onBeforeUnmount, onDeactivated, onMounted, ref, shallowRef, watch} from 'vue'
import {useDialog, useMessage} from 'naive-ui'
import {agentBridgeAvailable, parseAgentError, type GamePermissionStage} from '../../services/agent'
import {bridge, companion, control, subscribeControl} from '../../services/agent-control'
import {gameStageHints, gameStages, mergeAction, type Board, type BridgeStatus, type GameAction, type HarnessState} from '../../services/game-display'
import type {useAgentChat} from './useChat'

// =============== 主控游戏状态与权限 ===============
// 说明：每个激活页面只订阅一次，切离后销毁监听，注册表和聊天回读均按来源过滤。
export function useGameControl(chat: ReturnType<typeof useAgentChat>, conversation: boolean, gameWorkspace: boolean) {
  const message = useMessage()
  const dialog = useDialog()
  const status = shallowRef<BridgeStatus>()
  const harness = shallowRef<HarnessState>()
  const board = shallowRef<Board>()
  const actions = shallowRef<GameAction[]>([])
  const stage = ref<GamePermissionStage>('readonly')
  const changing = ref(false)
  const checking = ref(false)
  const planning = ref(false)
  const busy = ref(new Set<string>())
  const drawer = ref(false)
  const id = chat.activeSessionId
  const planningAvailable = computed(() => !!harness.value?.plugins?.some(p => p.id === 'coordinator' && p.enabled))
  const suggestions = computed(() => {
    const value = companion.value
    return gameWorkspace && value && id.value && value.sessionId === id.value && !chat.activeRunning.value ? value.suggestions ?? [] : []
  })
  let stop: (() => void) | undefined
  let scope = 0
  let activity = 0

  function acceptStatus(value: BridgeStatus) {
    if (!status.value || value.updatedAt >= status.value.updatedAt) status.value = value
  }
  function acceptBoard(value: Board) {
    if (value.sessionId === id.value && (!board.value || value.revision >= board.value.revision)) board.value = value
  }
  function acceptAction(value: GameAction) {
    if (value.sessionId === id.value) actions.value = mergeAction(actions.value, value)
  }
  function acceptHarness(value: HarnessState) {
    if (value.error) { message.error(value.error); return }
    if (harness.value && harness.value.registryVersion > value.registryVersion) return
    harness.value = value
    const next = gameStages.find(option => option.value === value.gamePermissionStage)?.value ?? 'readonly'
    stage.value = next
    if (chat.status.value) chat.status.value.gamePermissionStage = next
    const saved = chat.settings.value
    if (saved && saved.gamePermissionStage !== next) {
      // 外窗切档时撤销旧草稿中的档位，避免保存其他开关时意外恢复高权限。
      saved.gamePermissionStage = next
      chat.settingsForm.value.gamePermissionStage = next
    }
  }
  async function refreshHarness() {
    const token = activity
    try {
      const value = await control.GetHarnessState()
      if (token === activity) acceptHarness(value)
    } catch (error) { if (token === activity) message.error(parseAgentError(error)) }
  }
  function refreshSession() {
    const token = ++scope
    board.value = undefined
    actions.value = []
    drawer.value = false
    if (!stop || !conversation || !id.value) return
    const session = id.value
    const report = (error: unknown) => { if (token === scope) message.error(parseAgentError(error)) }
    if (gameWorkspace) void control.GetSessionBlackboard(session).then(value => {
      if (token === scope) acceptBoard(value)
    }).catch(report)
    void control.ListGameActions(session).then(rows => {
      if (token !== scope) return
      let current = rows ?? []
      for (const row of actions.value) current = mergeAction(current, row)
      actions.value = current
    }).catch(report)
  }
  function enter() {
    if (stop || !agentBridgeAvailable()) return
    const token = ++activity
    stop = subscribeControl({
      bridge: acceptStatus, board: acceptBoard, action: acceptAction,
      changed: version => { if (!harness.value || version > harness.value.registryVersion) void refreshHarness() },
    })
    void bridge.GetStatus().then(value => { if (token === activity) acceptStatus(value) }).catch(() => undefined)
    void refreshHarness()
    refreshSession()
  }
  function leave() {
    activity++
    scope++
    stop?.()
    stop = undefined
    drawer.value = false
  }
  watch(id, refreshSession, {flush: 'sync'})
  onMounted(enter)
  onActivated(enter)
  onDeactivated(leave)
  onBeforeUnmount(leave)

  // =============== 风险提示与独立急停 ===============
  // 边界：任何从界面切入免确认档位的操作都要说明范围。实际鉴权和进档复核由后端完成。
  function confirmStage(value: GamePermissionStage, commit: () => void) {
    if (value !== 'auto' && value !== 'forbidden') { commit(); return }
    dialog.warning({
      title: value === 'auto' ? '切换到自动执行？' : '启用禁忌权限？',
      content: gameStageHints[value] + '联机时仍只读。该设置会保留到下次启动。',
      positiveText: '确认切换', negativeText: '取消', onPositiveClick: commit,
    })
  }
  function setStage(next: GamePermissionStage) {
    if (next === stage.value || changing.value) return
    confirmStage(next, async () => {
      changing.value = true
      try { await control.SetGamePermissionStage(next); await refreshHarness() }
      catch (error) { message.error(parseAgentError(error)) }
      finally { changing.value = false }
    })
  }
  async function reconnect() {
    if (checking.value) return
    checking.value = true
    try { acceptStatus(await bridge.Reconnect()); message.info('已重新检测游戏与桥接插件') }
    catch (error) { message.error(parseAgentError(error)) }
    finally { checking.value = false }
  }
  async function emergency() {
    try { await control.EmergencyStopGame(); message.warning('已中止在途操作并撤销待审批项，已提交的动作仍可查回') }
    catch (error) { message.error(parseAgentError(error)) }
  }
  async function resolve(row: GameAction, kind: 'approve' | 'reject' | 'recover') {
    if (row.sessionId !== id.value || busy.value.has(row.id)) return
    busy.value.add(row.id)
    const call = {approve: control.ApproveGameAction, reject: control.RejectGameAction, recover: control.RecoverGameAction}[kind]
    try { acceptAction(await call(row.id)) }
    catch (error) {
      message.error(parseAgentError(error))
      if (row.sessionId === id.value) void control.ListGameActions(row.sessionId).then(rows => rows?.forEach(acceptAction)).catch(() => undefined)
    } finally { busy.value.delete(row.id) }
  }

  // =============== 会话级规划 ===============
  // 说明：开关本身不触发模型。只有用户明确启动计划或在已启用会话中调度工具才开始推理。
  async function updatePlan(kind: 'toggle' | 'start' | 'pause', objective = '') {
    if (planning.value) return
    planning.value = true
    try {
      if (!id.value && kind === 'toggle') await chat.createSession()
      const session = id.value
      if (!session) return
      if (kind === 'toggle') acceptBoard(await control.SetSessionPlanning(session, !board.value?.enabled))
      if (kind === 'start') acceptBoard(await control.TriggerSessionPlan(session, objective.trim()))
      if (kind === 'pause') {
        await control.CancelSessionPlanning(session)
        acceptBoard(await control.GetSessionBlackboard(session))
      }
    } catch (error) { message.error(parseAgentError(error)) }
    finally { planning.value = false }
  }
  return {status, harness, board, actions, stage, changing, checking, planning, busy, drawer, planningAvailable,
    suggestions, setStage, confirmStage, reconnect, emergency, resolve, updatePlan, acceptHarness, refreshHarness}
}

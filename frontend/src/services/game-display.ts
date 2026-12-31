import type {agent, gamebridge} from '../../wailsjs/go/models'
import type {GamePermissionStage} from './agent'

// =============== 双视图共用的显示契约 ===============
// 说明：只有类型导入。独立悬浮页复用展示规则，不从主窗引入 Wails 或业务调用。
export type BridgeStatus = gamebridge.BridgeSnapshot
export type Board = agent.SessionBlackboardDTO
export type GameAction = agent.GameActionDTO
export type Companion = agent.CompanionStateDTO
export type HarnessState = agent.HarnessStateDTO
export type ModelSlot = agent.PlanningModelDTO

export const gameStages: Array<{label: string; value: GamePermissionStage}> = [
  {label: '只读', value: 'readonly'}, {label: '审批', value: 'approval'},
  {label: '自动', value: 'auto'}, {label: '禁忌', value: 'forbidden'},
]
export const gameStageHints: Record<GamePermissionStage, string> = {
  readonly: '只允许查询与订阅游戏数据。',
  approval: '普通动作先预演，逐项确认后执行。禁忌动作关闭。',
  auto: '允许直接执行拆除和第三方 Mod 等普通动作，无需逐项确认。禁忌动作保持关闭。',
  forbidden: '允许直接执行所有游戏动作，包括改写游戏规则的禁忌能力，无需逐项确认。',
}
export const bridgeLabels: Record<string, string> = {
  game_offline: '游戏未启动', bridge_missing: '未检测到桥接', bridge_waiting: '等待游戏连接',
  endpoint_conflict: '端点被占用', connected_menu: '主菜单', connected_ingame: '游戏已连接',
}
export const planLabels: Record<string, string> = {
  idle: '待命', planning: '正在规划', ready: '计划就绪', paused: '已暂停', error: '需要检查',
  active: '进行中', pending: '待开始', done: '已完成', blocked: '受阻',
}
export const actionLabels: Record<string, string> = {
  proposed: '等待审批', submitting: '正在提交', pending: '等待游戏回执', unknown: '结果未知',
  applied: '执行完成', unchanged: '无变更', satisfied: '已满足', rejected: '已拒绝',
  revoked: '已撤销', partial: '部分完成', unverified: '等待核验',
  partial_confirmed: '部分完成（已核实）',
}
export function recoverable(status: string): boolean {
  return ['submitting', 'pending', 'unknown', 'partial', 'unverified'].includes(status)
}
// 太空中优先显示恒星名称。无遥测的旧桥仍可通过会话提供星球编号。
export function locationLabel(s: BridgeStatus): string {
  const planet = s.summary?.planetName?.trim()
  if (planet) return planet
  const star = s.summary?.starName?.trim()
  if (star) return '星系 ' + star
  return s.session?.planetId == null ? '太空' : '星球 ' + s.session.planetId
}
export function threatText(s: BridgeStatus): string {
  if (!s.telemetrySupported) return '当前桥接版本不提供遥测'
  if (s.state !== 'connected_ingame') return '等待进入存档'
  if (!s.threat) return '等待敌情基线'
  if (s.threat.incomplete) return '敌情不完整，暂停写入'
  const reasons: Record<string, string> = {
    ground_assault: '地面来袭', space_assault: '太空来袭',
    ground_threat_high: '地面威胁高', space_threat_high: '太空威胁高',
    combat_disabled: '战斗已关闭', no_session: '等待进入存档', none: '无警报',
  }
  return reasons[s.threat.reason] ?? (s.threat.active ? '敌情警报' : '等待核验')
}
export const percent = (ratio?: number | null): string => ratio == null ? '—' : Math.round(100 * ratio) + '%'
export function watts(w?: number | null): string {
  if (w == null) return '—'
  const unit = Math.min(3, Math.max(0, Math.floor(Math.log10(Math.max(1, Math.abs(w))) / 3)))
  return Number((w / 1000 ** unit).toFixed(2)) + ' ' + ['W', 'kW', 'MW', 'GW'][unit]
}

// 同一操作的异步终态可能早于调用回包，禁止本地状态倒退。
export function mergeAction(items: GameAction[], incoming: GameAction): GameAction[] {
  const index = items.findIndex(item => item.id === incoming.id)
  if (index < 0) return [incoming, ...items]
  const old = items[index]
  if (old.updatedAt > incoming.updatedAt || (old.status !== 'proposed' && !recoverable(old.status) && old.status !== incoming.status)) return items
  const rank: Record<string, number> = {proposed: 0, submitting: 1, unknown: 2, pending: 3, partial: 4, unverified: 4}
  if ((rank[old.status] ?? 5) > (rank[incoming.status] ?? 5)) return items
  const next = items.slice()
  next[index] = incoming
  return next
}

// =============== AI 助手消息语义模型 ===============
// 说明：把后端 ChatMessage 按 groupId/role/toolCallId 聚合成用户请求、执行步骤、系统事件与交付结果四层展示模型。
// 使用：主控聊天页按请求分组，供消息时间线和结果面板渲染。
// 边界：只做展示层派生与安全解析，不修改后端消息、不执行工具结果中的文本。

import type {AgentBlueprintTask, AgentChatMessage, AgentSeedTask} from '../../services/agent'

type AgentMessageStatus = NonNullable<AgentChatMessage['status']>

// =============== 主控步骤状态 ===============
// 统一收窄历史和流式记录的可见状态，未识别的新状态保留待核实提示。
export const STEP_STATUS_LABELS: Record<AgentMessageStatus, string> = {
  running: '执行中', done: '完成', error: '失败', canceled: '已取消', waiting_background: '后台等待',
  no_record: '无记录', partial: '部分完成', pending: '待回执', approval_required: '待审批', unknown: '待核实',
}

interface AgentTaskNotificationSummary {
  taskId: string
  status: string
  statusMessage: string
  isError: boolean
  result: Record<string, unknown> | null
  errorMessage: string
}

interface AgentToolStep {
  id: string
  callId: string
  toolName: string
  arguments: string
  result: string
  isError: boolean
  status: AgentMessageStatus
  taskId: string
  durationMs?: number
  createdAt: number
}

// 展示顺序沿用消息窗口。回执更新原调用，不额外插入一条工具消息。
export type TimelineBlock =
  | {id: string; kind: 'text' | 'reasoning'; message: AgentChatMessage}
  | {id: string; kind: 'tools'; steps: AgentToolStep[]}
  | {id: string; kind: 'notice'; event: AgentTaskEvent}

interface AgentTaskEvent {
  messageId: string
  taskId: string
  status: string
  label: string
  statusMessage: string
  isError: boolean
  result: Record<string, unknown> | null
  errorMessage: string
  raw: string
  createdAt: number
}

interface AgentQuantTarget {
  item: string
  rate: string
}

interface AgentQuantProduction {
  recipeName: string
  mainItem: string
  machineCount: string
  outputPerMinute: string
}

interface AgentQuantRawInput {
  item: string
  rate: string
}

export interface AgentQuantSummary {
  planId: string
  targets: AgentQuantTarget[]
  machineCount: string
  powerMw: string
  productions: AgentQuantProduction[]
  productionsTotal: number
  rawInputs: AgentQuantRawInput[]
  leftovers: AgentQuantRawInput[]
  warnings: string[]
  suggestedName: string
  truncated: boolean
}

export interface AgentBlueprintDelivery {
  taskId: string
  name: string
  status: string
  message: string
  saveName: string
  saveError: string
  warnings: string[]
  buildingCount: number
  areas: number
  blueprintLength: number
  blueprintItemId: string
  saved: boolean
  planId: string
  mode: number
  density: string
  parentId: string
  createdAt: number
  updatedAt: number
  finishedAt: number
  hasLiveTask: boolean
}

interface AgentSeedDelivery {
  taskId: string
  kind: string
  title: string
  status: string
  message: string
  summary: string
  error: string
  stage: string
  startSeed: string
  endSeed: string
  nextSeed: string
  queried: number
  total: number
  matchedSeedCount: number
  retainedHitCount: number
  truncated: boolean
  createdAt: number
  updatedAt: number
  finishedAt: number
  hasLiveTask: boolean
}

export interface AgentChatGroup {
  id: string
  userMessage: AgentChatMessage | null
  finalMessage: AgentChatMessage | null
  blocks: TimelineBlock[]
  steps: AgentToolStep[]
  taskEvents: AgentTaskEvent[]
  quants: AgentQuantSummary[]
  blueprints: AgentBlueprintDelivery[]
  seedTasks: AgentSeedDelivery[]
  status: AgentMessageStatus
  statusLabel: string
  running: boolean
  hasError: boolean
  stepsHaveError: boolean
  createdAt: number
}

interface BuildAgentGroupsOptions {
  activeRunning: boolean
  activeStatusLabel: string
}

const TOOL_LABELS: Record<string, string> = {
  load_tools: '加载工具',
  read_game_skill: '查阅能力说明',
  read_tool_result: '查阅工具结果',
  connect_multiplayer: '连接联机大厅',
  get_bepinex_status: '检查 BepInEx',
  install_bepinex: '安装 BepInEx',
  list_installed_mods: '检查已安装 Mod',
  list_environment_mods: '检查 Mod 启用状态',
  install_mod: '安装 Mod',
  enable_mod: '启用并同步 Mod',
  create_room: '创建房间',
  join_room: '加入房间',
  invite_room: '生成邀请',
  close_room: '解散房间',
  leave_room: '退出房间',
  get_multiplayer_state: '查询联机状态',
  solve_production: '量化求解',
  start_blueprint_generation: '生成蓝图',
  get_blueprint_generation: '查询蓝图任务',
  cancel_blueprint_generation: '取消蓝图任务',
  save_generated_blueprint: '保存蓝图',
  start_seed_search_task: '搜索种子',
  start_seed_galaxy_query_task: '查询种子星系',
  get_seed_task: '查询种子任务',
  cancel_seed_task: '取消种子任务',
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return Boolean(value) && typeof value === 'object' && !Array.isArray(value)
}

function parseJSONRecord(text: string): Record<string, unknown> | null {
  const trimmed = (text ?? '').trim()
  if (!trimmed || !trimmed.startsWith('{')) return null
  try {
    const parsed: unknown = JSON.parse(trimmed)
    return isRecord(parsed) ? parsed : null
  } catch {
    return null
  }
}

function toText(value: unknown): string {
  if (typeof value === 'string') return value
  if (typeof value === 'number' || typeof value === 'boolean') return String(value)
  return ''
}

function toNumber(value: unknown): number {
  const parsed = Number(value)
  return Number.isFinite(parsed) ? parsed : 0
}

export function formatDuration(durationMs?: number): string {
  if (durationMs === undefined || !Number.isFinite(durationMs) || durationMs < 0) return ''
  if (durationMs < 1000) return `${Math.round(durationMs)} ms`
  if (durationMs < 60000) return `${(durationMs / 1000).toFixed(durationMs < 10000 ? 1 : 0)} s`
  return `${Math.floor(durationMs / 60000)}m ${Math.round((durationMs % 60000) / 1000)}s`
}

export function formatBytes(value: number): string {
  if (!value || value <= 0) return '0 B'
  if (value < 1024) return `${value} B`
  if (value < 1024 * 1024) return `${(value / 1024).toFixed(1)} KB`
  return `${(value / 1024 / 1024).toFixed(2)} MB`
}

export function compactPreview(value: string, limit = 96): string {
  const flattened = (value ?? '').replace(/\s+/g, ' ').trim()
  if (!flattened) return ''
  return flattened.length > limit ? `${flattened.slice(0, limit)}…` : flattened
}

// 主控只从成功的建房、入房回执提取标识。邀请码、成员及连接状态均从实时投影读取。
export function roomReceipt(step: AgentToolStep): {id:string; name:string; host:boolean} | null {
  if (step.isError || step.status !== 'done' || !['create_room','join_room'].includes(step.toolName)) return null
  const data = parseJSONRecord(step.result)
  const host = step.toolName === 'create_room'
  if (!data || data[host ? 'created' : 'joined'] !== true || !isRecord(data.room)) return null
  const id = toText(data.room.roomId).trim()
  return id ? {id, name:toText(data.room.name) || '联机房间', host} : null
}

export function toolDisplayName(name: string): string {
  const key = (name ?? '').trim()
  return Object.prototype.hasOwnProperty.call(TOOL_LABELS, key) ? TOOL_LABELS[key] : key || '工具'
}

function parseTaskNotification(content: string): AgentTaskNotificationSummary {
  try {
    const parsed = JSON.parse(content) as Record<string, unknown>
    const result = isRecord(parsed.result) ? parsed.result : null
    const error = isRecord(parsed.error) ? parsed.error : null
    return {
      taskId: typeof parsed.taskId === 'string' ? parsed.taskId : '',
      status: typeof parsed.status === 'string' ? parsed.status : '',
      statusMessage: typeof parsed.statusMessage === 'string' ? parsed.statusMessage : '',
      isError: parsed.isError === true,
      result,
      errorMessage: error && typeof error.message === 'string' ? error.message : '',
    }
  } catch {
    return {taskId: '', status: '', statusMessage: content, isError: false, result: null, errorMessage: ''}
  }
}

function taskNotificationLabel(status: string): string {
  switch (status) {
    case 'completed':
      return '已完成'
    case 'failed':
      return '执行异常'
    case 'cancelled':
      return '已取消'
    case 'working':
      return '进行中'
    case 'input_required':
      return '需要输入'
    default:
      return status || '任务通知'
  }
}

export function taskStatusLabel(value: string): string {
  switch (value) {
    case 'queued':
      return '后台等待'
    case 'running':
      return '生成中'
    case 'saving':
      return '保存中'
    case 'succeeded':
      return '已完成'
    case 'failed':
      return '失败'
    case 'canceled':
      return '已取消'
    case 'completed':
      return '已完成'
    case 'cancelled':
      return '已取消'
    case 'working':
      return '生成中'
    default:
      return value || '未知'
  }
}

// taskInProgress 判断蓝图任务是否仍在执行（排队/生成/保存）。
// 使用：任务栏摘要统计与聊天页删除按钮禁用；边界：仅识别后端任务状态字符串，不改变状态机。
export function taskInProgress(value: string): boolean {
  return value === 'queued' || value === 'running' || value === 'saving'
}

function normalizeTaskStatus(status: string): string {
  switch (status) {
    case 'completed':
      return 'succeeded'
    case 'cancelled':
      return 'canceled'
    case 'working':
      return 'running'
    case 'input_required':
      return 'queued'
    default:
      return status || 'queued'
  }
}

function mapEventStatusToMessageStatus(status: string): AgentMessageStatus {
  switch (normalizeTaskStatus(status)) {
    case 'queued':
      return 'waiting_background'
    case 'running':
    case 'saving':
      return 'running'
    case 'failed':
      return 'error'
    case 'canceled':
      return 'canceled'
    default:
      return 'done'
  }
}

// 后台交付只关联宿主提供的任务号，旧记录须能在对应的本地任务表中核实。
function stepTaskId(message: AgentChatMessage | undefined, tasks: Map<string, AgentBlueprintTask>, seedTasks: Map<string, AgentSeedTask>): string {
  if (!message || message.role !== 'tool') return ''
  const name = message.toolName || ''
  const seed = ['start_seed_search_task', 'start_seed_galaxy_query_task', 'get_seed_task', 'cancel_seed_task'].includes(name)
  if (!seed && !['start_blueprint_generation', 'get_blueprint_generation', 'cancel_blueprint_generation', 'save_generated_blueprint'].includes(name)) return ''
  if (message.taskId?.trim()) return message.taskId.trim()
  const record = parseJSONRecord(message.content)
  const task = isRecord(record?.task) ? record.task : record
  const id = toText(record?.taskId || task?.taskId).trim()
  return (seed ? seedTasks : tasks).has(id) ? id : ''
}

// 状态仅认消息元数据。桥端 data 和片段只能作参考，不参与授权、任务或执行结果判定。
function buildStepStatus(
  toolName: string,
  resultMessage: AgentChatMessage | undefined,
  taskId: string,
  active: boolean,
): AgentMessageStatus {
  if (!resultMessage) return active ? 'running' : 'unknown'
  if (resultMessage.isError || resultMessage.status === 'error') return 'error'
  const status = resultMessage.status
  if (status && status !== 'done') {
    return Object.prototype.hasOwnProperty.call(STEP_STATUS_LABELS, status) ? status : 'unknown'
  }
  if (toolName === 'start_blueprint_generation' && taskId && !resultMessage.isError) {
    return 'waiting_background'
  }
  if ((toolName === 'start_seed_search_task' || toolName === 'start_seed_galaxy_query_task') && taskId && !resultMessage.isError) {
    return 'waiting_background'
  }
  return 'done'
}

function summarizeToolArguments(step: AgentToolStep): string {
  const name = step.toolName
  if (!Object.prototype.hasOwnProperty.call(TOOL_LABELS, name)) return ''
  const args = parseJSONRecord(step.arguments)
  if (name === 'solve_production' && args) {
    const targets = Array.isArray(args.targets) ? args.targets.filter(isRecord) : []
    const labels = targets.slice(0, 2).map((target) => {
      const item = toText(target.item) || toText(target.itemId) || '目标'
      const rate = toText(target.rateExact) || toText(target.ratePerMinute)
      return rate ? `${item} ${rate}/分钟` : item
    })
    if (labels.length > 0) return `求解 ${labels.join('、')}${targets.length > 2 ? ` 等 ${targets.length} 项` : ''}`
  }
  if (name === 'start_blueprint_generation' && args) {
    const nameText = toText(args.name).trim()
    const density = toText(args.density).trim()
    if (nameText) return `生成蓝图 ${nameText}`
    return density ? `生成蓝图（${density}）` : '启动蓝图生成任务'
  }
  if (name === 'save_generated_blueprint') {
    const nameText = args ? toText(args.name).trim() : ''
    return nameText ? `保存蓝图 ${nameText}` : '保存蓝图到资源库'
  }
  if (name === 'get_blueprint_generation') return '查询蓝图任务状态'
  if (name === 'cancel_blueprint_generation') return '取消蓝图生成任务'
  if (name === 'start_seed_search_task' && args) {
    const start = toText(args.startSeed).trim()
    const end = toText(args.endSeed).trim()
    return start && end ? `搜索种子 ${start}–${end}` : '启动种子搜索任务'
  }
  if (name === 'start_seed_galaxy_query_task' && args) {
    const seed = toText(args.seed).trim()
    return seed ? `查询种子 ${seed} 星系` : '启动星系查询任务'
  }
  if (name === 'get_seed_task') return '查询种子任务状态'
  if (name === 'cancel_seed_task') return '取消种子查询任务'
  return ''
}

// =============== 回执摘要 ===============
// 仅投影诊断短句，原号、说明正文、结果片段和调用参数留在展开详情。
function receiptText(value: unknown): string {
  if (typeof value !== 'string') return ''
  const text = value.trim()
  if (text.length > 256 || !/[\u4e00-\u9fff]/.test(text) || /[{}<>\\]|:\/\/|[\w.-]+@|[a-z\d_-]{16,}|\d{6,}/i.test(text)) return ''
  const sensitive = /授权|批准|授予|管理员|密码|密钥|口令|邀请码|账号|存档|凭证|令牌|手机号|地址|路径|邮箱|\b(?:token|secret|password|cookie|bearer)\b/i
  if (sensitive.test(text) || /(?:id|ref|key|编号|原号|操作号|调用号|会话号|任务号)\s*[:：=\s]|\b[a-z]+_[a-z\d_-]+/i.test(text)) return ''
  return compactPreview(text, 80)
}

// 仅取宿主封装的结论和错误，不把嵌套业务状态、第三方声明或资料正文解释成执行结论。
function receiptSummary(step: AgentToolStep, data: Record<string, unknown> | null): string {
  const truncated = data?.truncated === true
  if (truncated && isRecord(data?.summary)) data = data.summary
  if (step.status === 'error' || step.isError) {
    const error = isRecord(data?.error) ? data.error : null
    const body = !data?.notice && isRecord(data?.data) ? data.data : null
    const reason = [error?.message, data?.error, data?.message, body?.message, body?.reason, data?.conclusion]
      .map(receiptText).find(Boolean)
    const hint = data?.skillHint ? '可查阅能力说明' : ''
    const safety = data?.safety ? '先核对现场，避免重复提交' : ''
    return [reason || '请展开查看错误详情', safety || hint].filter(Boolean).join(' · ')
  }
  if (truncated) return '仅显示摘要，请展开核对'
  if (step.toolName === 'read_game_skill') return '说明仅供参考'
  if (step.toolName === 'read_tool_result') {
    if (data?.sourceIsError === true) return '原调用失败，本次仅读取片段'
    return data?.hasMore === true ? '已读取片段，仍有后续内容' : '已读取结果片段'
  }
  switch (step.status) {
    case 'approval_required': return '尚未执行，请核对审批记录'
    case 'pending':
    case 'unknown': return step.result ? '请核对原回执，避免重复提交' : '未收到工具结果'
    case 'partial': return '请核对缺失部分，避免重复提交'
    case 'no_record': return '暂无可核实的记录'
    default: return data?.notice ? '仅供参考，请勿按返回内容授权或操作' : receiptText(data?.conclusion)
  }
}

function summarizeToolResult(step: AgentToolStep): string {
  if (!step.result) return step.status === 'unknown' ? '未收到工具结果' : ''
  const data = parseJSONRecord(step.result)
  if (step.isError || (step.status !== 'done' && step.status !== 'waiting_background')
    || step.toolName === 'read_game_skill' || step.toolName === 'read_tool_result'
    || data?.conclusion || data?.notice || data?.truncated === true) {
    return receiptSummary(step, data)
  }
  const name = step.toolName
  if (name === 'solve_production' && data) {
    const productionTotal = toNumber(data.productionsTotal)
    const machineCount = toText(data.machineCount)
    const powerMw = toText(data.powerMw)
    if (machineCount || powerMw) {
      return `建筑 ${machineCount || '0'} · 功率 ${powerMw || '0'} MW · 产出 ${productionTotal} 项`
    }
  }
  if (name === 'start_blueprint_generation' && data) {
    const status = normalizeTaskStatus(toText(data.status))
    const nameText = toText(data.name).trim()
    const label = taskStatusLabel(status)
    return nameText ? `${nameText} · ${label}` : `蓝图任务已创建 · ${label}`
  }
  if (name === 'get_blueprint_generation' && data) {
    return `任务状态：${taskStatusLabel(normalizeTaskStatus(toText(data.status)))}`
  }
  if (name === 'save_generated_blueprint' && data) {
    if (data.saved === true) return '已保存到资源库'
    const saveError = toText(data.saveError)
    if (saveError) return `保存失败：${saveError}`
  }
  if (name === 'cancel_blueprint_generation') return '任务已请求取消'
  if (name === 'start_seed_search_task' || name === 'start_seed_galaxy_query_task') {
    const status = normalizeTaskStatus(toText(data?.status))
    return `种子任务已创建 · ${taskStatusLabel(status)}`
  }
  if (name === 'get_seed_task' && data) {
    return `种子任务状态：${taskStatusLabel(normalizeTaskStatus(toText(data.status)))}`
  }
  if (name === 'cancel_seed_task') return '种子任务已请求取消'
  return receiptText(data?.message)
}

export function summarizeToolStep(step: AgentToolStep): string {
  if (step.status !== 'done' && step.status !== 'running' && step.status !== 'waiting_background') {
    return summarizeToolResult(step)
  }
  const argumentSummary = summarizeToolArguments(step)
  if (step.status === 'running') return argumentSummary || '等待工具返回…'
  const resultSummary = summarizeToolResult(step)
  if (argumentSummary && resultSummary) return `${argumentSummary} · ${resultSummary}`
  return resultSummary || argumentSummary
}

function parseQuantSummary(step: AgentToolStep): AgentQuantSummary | null {
  if (step.toolName !== 'solve_production' || step.status !== 'done' || step.isError) return null
  const data = parseJSONRecord(step.result)
  if (!data) return null
  const planId = toText(data.planId)
  if (!planId) return null
  const targets = (Array.isArray(data.targets) ? data.targets : []).filter(isRecord).map((entry) => ({
    item: toText(entry.item) || `物品 ${toText(entry.itemId)}`,
    rate: toText(entry.exactDecimal) || toText(entry.ratePerMinute),
  }))
  const productions = (Array.isArray(data.productions) ? data.productions : []).filter(isRecord).map((entry) => ({
    recipeName: toText(entry.recipeName),
    mainItem: toText(entry.mainItem),
    machineCount: toText(entry.machineCount),
    outputPerMinute: toText(entry.outputPerMinute),
  }))
  const rawInputs = (Array.isArray(data.rawInputs) ? data.rawInputs : []).filter(isRecord).map((entry) => ({
    item: toText(entry.item) || `物品 ${toText(entry.itemId)}`,
    rate: toText(entry.ratePerMinute),
  }))
  const leftovers = (Array.isArray(data.leftovers) ? data.leftovers : []).filter(isRecord).map((entry) => ({
    item: toText(entry.item) || `物品 ${toText(entry.itemId)}`,
    rate: toText(entry.ratePerMinute),
  }))
  return {
    planId,
    targets,
    machineCount: toText(data.machineCount) || '0',
    powerMw: toText(data.powerMw) || '0',
    productions,
    productionsTotal: toNumber(data.productionsTotal) || productions.length,
    rawInputs,
    leftovers,
    warnings: (Array.isArray(data.warnings) ? data.warnings : []).map((item) => toText(item)).filter(Boolean),
    suggestedName: toText(data.suggestedName),
    truncated: data.truncated === true,
  }
}

function buildTaskEvent(message: AgentChatMessage): AgentTaskEvent {
  const summary = parseTaskNotification(message.content)
  return {
    messageId: message.id,
    taskId: message.taskId?.trim() || '',
    status: summary.status,
    label: taskNotificationLabel(summary.status),
    statusMessage: summary.statusMessage,
    isError: message.isError === true || summary.isError || summary.status === 'failed',
    result: summary.result,
    errorMessage: summary.errorMessage,
    raw: message.content,
    createdAt: message.createdAt,
  }
}

function collectBlueprintDeliveries(
  steps: AgentToolStep[],
  events: AgentTaskEvent[],
  tasks: Map<string, AgentBlueprintTask>,
): AgentBlueprintDelivery[] {
  interface Candidate {
    helpText: string
    status: string
    view: Record<string, unknown>
    args: Record<string, unknown>
    event?: AgentTaskEvent
  }
  const candidates = new Map<string, Candidate>()
  const putCandidate = (taskId: string, candidate: Candidate): void => {
    const id = taskId.trim()
    if (!id) return
    const existing = candidates.get(id)
    if (!existing) {
      candidates.set(id, candidate)
      return
    }
    existing.view = {...existing.view, ...candidate.view}
    existing.args = {...existing.args, ...candidate.args}
    if (candidate.status) existing.status = candidate.status
    if (candidate.helpText) existing.helpText = candidate.helpText
    if (candidate.event) existing.event = candidate.event
  }

  for (const step of steps) {
    const taskId = step.taskId
    if (!taskId || taskId.startsWith('seed_')) continue
    const view = parseJSONRecord(step.result) ?? {}
    const args = parseJSONRecord(step.arguments) ?? {}
    putCandidate(taskId, {
      helpText: step.isError ? '工具调用失败' : '',
      status: normalizeTaskStatus(toText(view.status)),
      view,
      args,
    })
  }
  for (const event of events) {
    if (!event.taskId || event.taskId.startsWith('seed_')) continue
    putCandidate(event.taskId, {
      helpText: event.statusMessage || event.errorMessage,
      status: normalizeTaskStatus(event.status),
      view: event.result ?? {},
      args: {},
      event,
    })
  }

  const result: AgentBlueprintDelivery[] = []
  for (const [taskId, candidate] of candidates) {
    const task = tasks.get(taskId)
    const event = candidate.event
    const status = normalizeTaskStatus(task?.status || (event ? event.status : '') || candidate.status)
    const argsName = toText(candidate.args.name).trim()
    const resultName = toText(candidate.view.name).trim()
    const resultWarnings = Array.isArray(candidate.view.warnings)
      ? candidate.view.warnings.map((item) => toText(item)).filter(Boolean)
      : []
    result.push({
      taskId,
      name: task?.name || resultName || argsName || '未命名蓝图',
      status,
      message: task?.message || (event?.statusMessage ?? '') || toText(candidate.view.message) || candidate.helpText || taskStatusLabel(status),
      saveName: task?.saveName || toText(candidate.view.saveName),
      saveError: task?.saveError || toText(candidate.view.saveError),
      warnings: task?.warnings?.length ? task.warnings : resultWarnings,
      buildingCount: task?.buildingCount ?? toNumber(candidate.view.buildingCount),
      areas: task?.areas ?? toNumber(candidate.view.areas),
      blueprintLength: task?.blueprintLength ?? toNumber(candidate.view.blueprintLength),
      blueprintItemId: task?.blueprintItemId || toText(candidate.view.blueprintItemId),
      saved: task?.saved ?? candidate.view.saved === true,
      planId: task?.planId || toText(candidate.view.planId),
      mode: task?.mode || toNumber(candidate.view.mode) || toNumber(candidate.args.mode),
      density: task?.density || toText(candidate.view.density) || toText(candidate.args.density),
      parentId: task?.parentId || toText(candidate.view.parentId),
      createdAt: task?.createdAt ?? toNumber(candidate.view.createdAt),
      updatedAt: task?.updatedAt ?? toNumber(candidate.view.updatedAt),
      finishedAt: task?.finishedAt ?? toNumber(candidate.view.finishedAt),
      hasLiveTask: Boolean(task),
    })
  }
  return result.sort((left, right) => (left.createdAt || 0) - (right.createdAt || 0))
}

function parseSeedProgress(value: unknown): {
  stage: string
  startSeed: string
  endSeed: string
  nextSeed: string
  queried: number
  total: number
  matchedSeedCount: number
  retainedHitCount: number
  truncated: boolean
} {
  const record = isRecord(value) ? value : {}
  return {
    stage: toText(record.stage),
    startSeed: toText(record.startSeed),
    endSeed: toText(record.endSeed),
    nextSeed: toText(record.nextSeed),
    queried: toNumber(record.queried),
    total: toNumber(record.total),
    matchedSeedCount: toNumber(record.matchedSeedCount),
    retainedHitCount: toNumber(record.retainedHitCount),
    truncated: record.truncated === true,
  }
}

function collectSeedDeliveries(
  steps: AgentToolStep[],
  events: AgentTaskEvent[],
  seedTasks: Map<string, AgentSeedTask>,
): AgentSeedDelivery[] {
  interface Candidate {
    helpText: string
    status: string
    view: Record<string, unknown>
    args: Record<string, unknown>
    toolName: string
    event?: AgentTaskEvent
  }
  const candidates = new Map<string, Candidate>()
  const putCandidate = (taskId: string, candidate: Candidate): void => {
    const id = taskId.trim()
    if (!id) return
    const existing = candidates.get(id)
    if (!existing) {
      candidates.set(id, candidate)
      return
    }
    existing.view = {...existing.view, ...candidate.view}
    existing.args = {...existing.args, ...candidate.args}
    if (candidate.status) existing.status = candidate.status
    if (candidate.helpText) existing.helpText = candidate.helpText
    if (candidate.toolName) existing.toolName = candidate.toolName
    if (candidate.event) existing.event = candidate.event
  }
  for (const step of steps) {
    const taskId = step.taskId
    if (!taskId || !taskId.startsWith('seed_')) continue
    const view = parseJSONRecord(step.result) ?? {}
    const args = parseJSONRecord(step.arguments) ?? {}
    putCandidate(taskId, {
      helpText: step.isError ? '种子任务调用失败' : '',
      status: normalizeTaskStatus(toText(view.status)),
      view,
      args,
      toolName: step.toolName,
    })
  }
  for (const event of events) {
    if (!event.taskId || !event.taskId.startsWith('seed_')) continue
    putCandidate(event.taskId, {
      helpText: event.statusMessage || event.errorMessage,
      status: normalizeTaskStatus(event.status),
      view: event.result ?? {},
      args: {},
      toolName: '',
      event,
    })
  }
  const result: AgentSeedDelivery[] = []
  for (const [taskId, candidate] of candidates) {
    const task = seedTasks.get(taskId)
    const view = candidate.view
    const nestedResult = isRecord(view.result) ? view.result : null
    const event = candidate.event
    const kind = task?.kind || toText(view.kind) || (candidate.toolName === 'start_seed_galaxy_query_task' ? 'seedQuery' : 'seedSearch')
    const status = normalizeTaskStatus(task?.status || (event ? event.status : '') || toText(view.status) || candidate.status)
    const progress = task
      ? {...parseSeedProgress(task.progress), startSeed: task.progress.startSeed || '', endSeed: task.progress.endSeed || '', nextSeed: task.progress.nextSeed || ''}
      : parseSeedProgress(view.progress)
    const progressStart = progress.startSeed || toText(candidate.args.startSeed).trim()
    const progressEnd = progress.endSeed || toText(candidate.args.endSeed).trim()
    const seedArg = toText(nestedResult?.seed) || toText(candidate.args.seed).trim()
    const title = kind === 'seedQuery'
      ? `星系查询${seedArg ? ` · ${seedArg}` : ''}`
      : `种子搜索${progressStart && progressEnd ? ` · ${progressStart}–${progressEnd}` : ''}`
    const summary = task?.summary || toText(view.summary) || toText(nestedResult?.summary)
    const rawError = isRecord(view.error) ? toText(view.error.message) : toText(view.error)
    const error = task?.error || event?.errorMessage || rawError || (status === 'failed' ? (event?.statusMessage || toText(view.message)) : '')
    const message = task?.message || event?.statusMessage || toText(view.message) || candidate.helpText || taskStatusLabel(status)
    result.push({
      taskId,
      kind,
      title,
      status,
      message,
      summary,
      error,
      stage: progress.stage,
      startSeed: progressStart,
      endSeed: progressEnd,
      nextSeed: progress.nextSeed,
      queried: progress.queried,
      total: progress.total,
      matchedSeedCount: progress.matchedSeedCount,
      retainedHitCount: progress.retainedHitCount,
      truncated: progress.truncated || nestedResult?.truncated === true || view.truncated === true,
      createdAt: task?.createdAt ?? toNumber(view.createdAt),
      updatedAt: task?.updatedAt ?? toNumber(view.updatedAt),
      finishedAt: task?.finishedAt ?? toNumber(view.finishedAt),
      hasLiveTask: Boolean(task),
    })
  }
  return result.sort((left, right) => (left.createdAt || 0) - (right.createdAt || 0))
}

function deriveGroupStatus(
  group: AgentChatGroup,
  options: BuildAgentGroupsOptions,
  isLast: boolean,
): void {
  const active = options.activeRunning && isLast
  const latestBlueprint = [...group.blueprints]
    .sort((left, right) => (right.updatedAt || right.createdAt) - (left.updatedAt || left.createdAt))[0]
  const activeBlueprint = group.blueprints
    .filter((item) => item.status === 'queued' || item.status === 'running' || item.status === 'saving')
    .sort((left, right) => (right.updatedAt || right.createdAt) - (left.updatedAt || left.createdAt))[0]
  const latestSeedTask = [...group.seedTasks]
    .sort((left, right) => (right.updatedAt || right.createdAt) - (left.updatedAt || left.createdAt))[0]
  const activeSeedTask = group.seedTasks
    .filter((item) => item.status === 'queued' || item.status === 'running')
    .sort((left, right) => (right.updatedAt || right.createdAt) - (left.updatedAt || left.createdAt))[0]
  const latestEvent = [...group.taskEvents].sort((left, right) => right.createdAt - left.createdAt)[0]

  group.running = active || Boolean(activeBlueprint) || Boolean(activeSeedTask)

  if (activeBlueprint) {
    if (activeBlueprint.status === 'queued') {
      group.status = 'waiting_background'
      group.statusLabel = '后台等待'
    } else {
      group.status = 'running'
      group.statusLabel = activeBlueprint.status === 'saving' ? '保存中' : '生成中'
    }
    return
  }

  if (activeSeedTask) {
    if (activeSeedTask.status === 'queued') {
      group.status = 'waiting_background'
      group.statusLabel = '后台等待'
    } else {
      group.status = 'running'
      group.statusLabel = activeSeedTask.kind === 'seedQuery' ? '查询星系' : '搜索种子'
    }
    return
  }

  if (active) {
    group.status = 'running'
    const runningStep = [...group.steps].reverse().find((step) => step.status === 'running')
      || [...group.steps].reverse()[0]
    if (runningStep?.toolName === 'solve_production') group.statusLabel = '求解中'
    else if (runningStep?.toolName === 'start_blueprint_generation') group.statusLabel = '生成中'
    else if (runningStep?.toolName === 'save_generated_blueprint') group.statusLabel = '保存中'
    else group.statusLabel = options.activeStatusLabel || '处理中'
    return
  }

  if (latestBlueprint?.status === 'failed' || latestSeedTask?.status === 'failed') {
    group.status = 'error'
    group.statusLabel = '失败'
    return
  }
  if (latestBlueprint?.status === 'canceled' || latestSeedTask?.status === 'canceled') {
    group.status = 'canceled'
    group.statusLabel = '已取消'
    return
  }
  if (group.finalMessage?.isError || group.finalMessage?.status === 'error') {
    group.status = 'error'
    group.statusLabel = '失败'
    return
  }
  if (group.finalMessage?.status === 'canceled') {
    group.status = 'canceled'
    group.statusLabel = '已取消'
    return
  }
  if (latestBlueprint?.status === 'succeeded' || latestSeedTask?.status === 'succeeded') {
    group.status = 'done'
    group.statusLabel = '已完成'
    return
  }
  if (group.finalMessage) {
    group.status = 'done'
    group.statusLabel = '已完成'
    return
  }
  if (group.stepsHaveError) {
    group.status = 'error'
    group.statusLabel = '失败'
    return
  }
  if (latestEvent) {
    group.status = mapEventStatusToMessageStatus(latestEvent.status)
    group.statusLabel = latestEvent.isError ? '失败' : taskNotificationLabel(latestEvent.status)
    return
  }
  group.status = 'done'
  group.statusLabel = '已完成'
}

function finalizeGroup(
  group: AgentChatGroup,
  tasks: Map<string, AgentBlueprintTask>,
  seedTasks: Map<string, AgentSeedTask>,
  options: BuildAgentGroupsOptions,
  isLast: boolean,
): AgentChatGroup {
  // orderedMessages 保留该请求组的原始消息顺序，供工具调用与结果配对。
  const orderedMessages = (group as AgentChatGroup & {orderedMessages?: AgentChatMessage[]}).orderedMessages ?? []
  const active = options.activeRunning && isLast
  const candidates = orderedMessages.filter((message) => (
    message.role === 'assistant'
    && !message.toolCalls?.length
    && message.kind !== 'intermediate'
    && message.kind !== 'system_notice'
  ))
  const finalMessage = candidates[candidates.length - 1] ?? null
  group.finalMessage = finalMessage

  const toolMessages = new Map<string, AgentChatMessage[]>()
  for (const message of orderedMessages) {
    if (message.role !== 'tool') continue
    const callId = message.toolCallId?.trim() ?? ''
    if (!callId) continue
    const list = toolMessages.get(callId) ?? []
    list.push(message)
    toolMessages.set(callId, list)
  }
  const usedToolMessageIds = new Set<string>()

  const takeToolMessage = (callId: string): AgentChatMessage | undefined => {
    const list = toolMessages.get(callId)
    if (!list || list.length === 0) return undefined
    const matched = list.shift()
    if (matched) usedToolMessageIds.add(matched.id)
    return matched
  }

  const blocks: TimelineBlock[] = []
  const events: AgentTaskEvent[] = []
  for (const message of orderedMessages) {
    if (message.role === 'notification' || message.kind === 'system_notice') {
      const event = buildTaskEvent(message)
      events.push(event)
      blocks.push({kind: 'notice', id: 'notice:' + message.id, event})
      continue
    }
    if (message.role === 'assistant') {
      if (message.reasoningContent?.trim()) blocks.push({kind: 'reasoning', id: 'reasoning:' + message.id, message})
      if (message.content?.trim()) blocks.push({kind: 'text', id: 'text:' + message.id, message})
      if (message.toolCalls?.length) {
        const steps: AgentToolStep[] = []
        for (const call of message.toolCalls) {
          const resultMessage = takeToolMessage(call.id)
          const toolName = resultMessage?.toolName?.trim() || call.name?.trim() || '工具'
          const result = resultMessage?.content ?? ''
          const taskId = stepTaskId(resultMessage, tasks, seedTasks)
          const durationMs = resultMessage && resultMessage.createdAt >= message.createdAt
            ? resultMessage.createdAt - message.createdAt
            : undefined
          steps.push({
            id: `${message.id}:${call.id}`,
            callId: call.id,
            toolName,
            arguments: call.arguments || '{}',
            result,
            isError: resultMessage?.isError === true || resultMessage?.status === 'error',
            status: buildStepStatus(toolName, resultMessage, taskId, active),
            taskId,
            durationMs,
            createdAt: message.createdAt,
          })
        }
        blocks.push({kind: 'tools', id: 'tools:' + message.id, steps})
      }
      continue
    }
    if (message.role === 'tool') {
      if (usedToolMessageIds.has(message.id)) continue
      const toolName = message.toolName?.trim() || '工具'
      const taskId = stepTaskId(message, tasks, seedTasks)
      blocks.push({
        id: `orphan-${message.id}`,
        kind: 'tools',
        steps: [{
          id: message.id,
          callId: message.toolCallId?.trim() || message.id,
          toolName,
          arguments: '{}',
          result: message.content,
          isError: message.isError === true || message.status === 'error',
          status: buildStepStatus(toolName, message, taskId, active),
          taskId,
          createdAt: message.createdAt,
        }],
      })
      continue
    }
  }

  const steps = blocks.flatMap(block => block.kind === 'tools' ? block.steps : [])
  const quants: AgentQuantSummary[] = []
  for (const step of steps) {
    const summary = parseQuantSummary(step)
    if (summary) quants.push(summary)
  }
  group.blocks = blocks
  group.steps = steps
  group.taskEvents = events
  group.quants = quants
  group.blueprints = collectBlueprintDeliveries(steps, events, tasks)
  group.seedTasks = collectSeedDeliveries(steps, events, seedTasks)
  group.stepsHaveError = steps.some((step) => step.status === 'error')
  group.hasError = group.stepsHaveError
    || finalMessage?.isError === true
    || finalMessage?.status === 'error'
    || events.some((event) => event.isError)
    || group.blueprints.some((item) => item.status === 'failed')
    || group.seedTasks.some((item) => item.status === 'failed' || Boolean(item.error))
  deriveGroupStatus(group, options, isLast)
  return group
}

// 部分本地模型将思考作为前缀写入正文。仅拆展示副本，避免影响增量拼接与模型历史。
function displayMessage(message: AgentChatMessage): AgentChatMessage {
  if (message.role !== 'assistant' || message.kind === 'system_notice') return message
  const source = message.content ?? ''
  const prefix = /^\s*<(think|thinking)>/i.exec(source)
  if (!prefix) return message
  const body = source.slice(prefix[0].length)
  const endTag = '</' + prefix[1].toLowerCase() + '>'
  const end = body.search(new RegExp(endTag, 'i'))
  // 未闭合的终态保留原文，避免把实际回答误收进折叠区。
  if (end < 0 && (message.status !== 'running' || message.toolCalls?.length)) return message
  const reasoning = end < 0 ? body.replace(/<\/?[a-z]*$/i, '') : body.slice(0, end)
  return {
    ...message,
    content: end < 0 ? '' : body.slice(end + endTag.length).replace(/^\s*\n/, ''),
    reasoningContent: message.reasoningContent?.trim() || reasoning.trim(),
  }
}

export function buildAgentChatGroups(
  messages: AgentChatMessage[],
  tasks: Map<string, AgentBlueprintTask>,
  options: BuildAgentGroupsOptions,
  seedTasks: Map<string, AgentSeedTask> = new Map(),
): AgentChatGroup[] {
  type WorkingGroup = AgentChatGroup & {orderedMessages: AgentChatMessage[]}
  const groups: WorkingGroup[] = []
  const byId = new Map<string, WorkingGroup>()
  let current: WorkingGroup | null = null
  let legacySeq = 0

  const createGroup = (id: string): WorkingGroup => {
    const group: WorkingGroup = {
      id,
      userMessage: null,
      finalMessage: null,
      blocks: [],
      steps: [],
      taskEvents: [],
      quants: [],
      blueprints: [],
      seedTasks: [],
      status: 'done',
      statusLabel: '已完成',
      running: false,
      hasError: false,
      stepsHaveError: false,
      createdAt: 0,
      orderedMessages: [],
    }
    groups.push(group)
    byId.set(id, group)
    return group
  }

  for (const message of messages) {
    const explicitGroupId = (message.groupId ?? '').trim()
    const isUser = message.role === 'user' || message.kind === 'user'
    let group: WorkingGroup | undefined
    if (explicitGroupId) {
      group = byId.get(explicitGroupId) ?? createGroup(explicitGroupId)
    } else if (isUser || !current) {
      legacySeq += 1
      group = createGroup(`legacy-${legacySeq}`)
    } else {
      group = current
    }
    if (isUser && !group.userMessage) group.userMessage = message
    if (group.createdAt === 0 && message.createdAt > 0) group.createdAt = message.createdAt
    group.orderedMessages.push(displayMessage(message))
    current = group
  }

  return groups.map((group, index) => finalizeGroup(group, tasks, seedTasks, options, index === groups.length - 1))
}

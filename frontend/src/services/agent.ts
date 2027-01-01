// =============== AI 助手绑定封装 ===============
// 说明：集中声明 AgentService 的 Wails 调用与事件订阅契约，并统一错误文本解析。
// 使用：composables/agent/useChat 调用；页面不直接访问 window.go。
// 边界：不保存 API Key 明文；不依赖尚未重新生成的 wailsjs/go/agent 绑定文件，运行时直接访问 Wails 注入的全局桥接。

import {EventsOn} from '../../wailsjs/runtime/runtime'

const AGENT_SESSION_UPDATED_EVENT = 'agent:sessionUpdated'
const AGENT_SESSION_DELTA_EVENT = 'agent:sessionDelta'
const AGENT_TASK_UPDATED_EVENT = 'agent:taskUpdated'
const AGENT_SEED_TASK_UPDATED_EVENT = 'agent:seedTaskUpdated'

/** 游戏桥操作档位。盒子安装、社区及联机权限由各自的设置单独控制。 */
export type GamePermissionStage = 'readonly' | 'approval' | 'auto' | 'forbidden'

export interface AgentStatus {
  version: string
  configured: boolean
  model: string
  provider: string
  baseUrl: string
  allowModWrite: boolean
  gamePermissionStage: GamePermissionStage
  allowBlueprintWrite: boolean
  allowMultiplayerWrite: boolean
  allowCommunity: boolean
  sessionCount: number
  runningSessionId: string
  toolCount: number
  lastError?: string
}

export interface AgentModelOption {
  id: string
  label: string
  levels: Record<string, string>
  defaultEffort?: string
}

export interface AgentProviderProfile {
  preset?: string
  label?: string
  timeout?: number
  models?: AgentModelOption[] | null
  environment?: boolean
  efforts?: Record<string, string>
  provider: string
  baseUrl: string
  model: string
  hasApiKey: boolean
}

export interface AgentSettings {
  provider: string
  baseUrl: string
  model: string
  accountEffort?: string
  hasApiKey: boolean
  profiles: AgentProviderProfile[]
  allowModWrite: boolean
  gamePermissionStage: GamePermissionStage
  allowBlueprintWrite: boolean
  allowMultiplayerWrite: boolean
  allowCommunity: boolean
}

export interface AgentSaveSettingsRequest {
  provider: string
  baseUrl: string
  model: string
  apiKey: string
  allowModWrite: boolean
  gamePermissionStage: GamePermissionStage
  allowBlueprintWrite: boolean
  allowMultiplayerWrite: boolean
  allowCommunity: boolean
}

export interface AgentListModelsRequest {
  preset?: string
  provider: string
  baseUrl: string
  apiKey: string
}

interface AgentModelList {
  models: string[]
}

export interface AgentToolInfo {
  name: string
  displayName: string
  description: string
  group: string
  groupName: string
  domain: 'read' | 'community' | 'mod' | 'blueprint' | 'multiplayer' | string
  readOnly: boolean
  destructive: boolean
  enabled: boolean
  permissionKey: 'enabled' | 'disabled' | 'group_disabled' | string
}

interface AgentToolCallInfo {
  id: string
  name: string
  arguments: string
}

export interface AgentChatMessage {
  id: string
  role: 'user' | 'assistant' | 'tool' | 'notification'
  content: string
  reasoningContent?: string
  toolCalls?: AgentToolCallInfo[]
  toolName?: string
  toolCallId?: string
  isError?: boolean
  kind?: 'user' | 'intermediate' | 'tool' | 'final' | 'system_notice'
  groupId?: string
  taskId?: string
  status?: 'running' | 'waiting_background' | 'done' | 'error' | 'canceled'
    | 'no_record' | 'partial' | 'pending' | 'approval_required' | 'unknown'
  createdAt: number
}

export type AssistantType = 'box' | 'game'
export interface AgentSession {
  assistantType: AssistantType
  id: string
  generation: number
  revision: number
  title: string
  running: boolean
  status: string
  messages: AgentChatMessage[]
  createdAt: number
  updatedAt: number
}

export interface AgentSessionSummary {
  assistantType: AssistantType
  id: string
  title: string
  running: boolean
  status: string
  messageCount: number
  updatedAt: number
}

export interface AgentBlueprintTask {
  taskId: string
  status: string
  planId: string
  mode: number
  density: string
  name: string
  saveName?: string
  parentId?: string
  message: string
  saveError?: string
  warnings?: string[]
  buildingCount: number
  areas: number
  blueprintLength: number
  sourcePlanId: string
  saved: boolean
  blueprintItemId?: string
  createdAt: number
  updatedAt: number
  finishedAt?: number
}

interface AgentSeedTaskProgress {
  stage?: string
  startSeed?: string
  endSeed?: string
  nextSeed?: string
  queried: number
  total: number
  matchedSeedCount: number
  retainedHitCount: number
  truncated: boolean
}

export interface AgentSeedTask {
  taskId: string
  kind: string
  status: string
  message: string
  summary?: string
  error?: string
  progress: AgentSeedTaskProgress
  createdAt: number
  updatedAt: number
  finishedAt?: number
}

// =============== 账号 AI 多模型、额度与站内信礼包契约 ===============
// 说明：字段与 Go 端 AgentService 冻结契约保持逐字一致，严禁透传密钥或会话令牌。
export interface AccountAIModelItem {
  code: string
  name: string
  description: string
  badge: string
  isDefault: boolean
  supportsThinking: boolean
  thinkingProtocol: 'auto' | 'none' | 'deepseek' | 'reasoning_effort' | string
  allowedEfforts: Record<string, string>
  inputMultiplier: number
  outputMultiplier: number
  maxOutputTokens: number
}

interface AccountAIModelsResponse {
  enabled: boolean
  defaultModel: string
  models: AccountAIModelItem[]
}

interface AccountAIRateLimit {
  rpm: number
  rpd: number
  usedToday: number
  maxConcurrency?: number
}

export interface AccountAIAPIKeyItem {
  id: number | string
  name: string
  keyPrefix: string
  status: 'active' | 'revoked' | string
  expiresAt: string | null
  lastUsedAt: string | null
  createdAt: string
}

interface AccountAIAPIKeysResponse {
  apiKeysEnabled: boolean
  maxKeysPerUser: number
  baseUrl: string
  list: AccountAIAPIKeyItem[]
}

export interface CreateAccountAIAPIKeyResponse {
  key: AccountAIAPIKeyItem
  secretKey: string
}

interface AccountAITokenGrant {
  id: number
  sourceType: 'starter' | 'sponsor_level' | 'ops_gift' | 'admin_adjust' | string
  title: string
  totalTokens: number
  remainingTokens: number
  expiresAt: string | null
  status: 'active' | 'exhausted' | 'expired' | 'revoked' | string
}

export interface AccountAIQuotaResponse {
  enabled: boolean
  availableTokens: number
  reservedTokens: number
  expiringSoonTokens: number
  nextExpireAt: string | null
  rateLimit: AccountAIRateLimit
  grants: AccountAITokenGrant[]
}

export interface AccountAILedgerItem {
  id: number
  grantId: number
  changeType: 'grant' | 'consume' | 'revoke' | 'admin_adjust' | string
  deltaTokens: number
  balanceAfter: number
  refType: string
  refId: string
  modelCode: string
  promptTokens: number
  completionTokens: number
  remark: string
  createdAt: string
}

interface AccountAILedgersResponse {
  page: number
  pageSize: number
  total: number
  list: AccountAILedgerItem[]
}

export interface OpsGiftDetail {
  recipientId: string | number
  campaignTitle: string
  giftMode: 'claim' | 'auto' | string
  giftStatus: 'none' | 'pending' | 'claimed' | 'expired' | 'auto_granted' | string
  giftTokens: number
  giftValidDays: number
  claimExpireAt: string | null
  claimedAt: string | null
  grantId: number
  availableTokens: number
}

// =============== 会话版本与增量事件 ===============
// 说明：列表通知只携带版本和删除标志，正文通过增量事件传输。
export interface AgentSessionUpdatedPayload {
  sessionId: string
  generation: number
  revision: number
  deleted: boolean
}

export interface AgentSessionDelta {
  sessionId: string
  generation: number
  fromRevision: number
  revision: number
  messageId?: string
  groupId?: string
  role?: AgentChatMessage['role']
  kind?: AgentChatMessage['kind']
  status?: AgentChatMessage['status']
  contentDelta?: string
  reasoningDelta?: string
  message?: AgentChatMessage
  /** 宿主本次实际淘汰的消息。缺省兼容旧协议，空列表表示本帧没有删除。 */
  removedMessageIds?: string[]
  sessionStatus: string
  running: boolean
  createdAt?: number
  updatedAt: number
  title?: string
}

interface AgentTaskUpdatedPayload {
  taskId?: string
}

interface AgentServiceBridge {
  GetStatus: () => Promise<AgentStatus>
  GetSettings: () => Promise<AgentSettings>
  SaveSettings: (request: AgentSaveSettingsRequest) => Promise<AgentSettings>
  ListModels: (request: AgentListModelsRequest) => Promise<AgentModelList>
  ManageProvider: (action: 'create' | 'update' | 'delete', input: AgentProviderProfile, key: string) => Promise<AgentSettings>
  SelectModel: (provider: string, baseUrl: string, model: string, effort: string) => Promise<AgentSettings>
  ListTools: () => Promise<AgentToolInfo[]>
  CreateAssistantSession: (title: string, kind: AssistantType) => Promise<AgentSession>
  CreateSession: (title: string) => Promise<AgentSession>
  ListSessions: () => Promise<AgentSessionSummary[]>
  GetSession: (sessionId: string) => Promise<AgentSession>
  SetActiveSession: (sessionId: string) => Promise<void>
  SendMessage: (sessionId: string, text: string) => Promise<void>
  CancelSession: (sessionId: string) => Promise<void>
  DeleteSession: (sessionId: string) => Promise<void>
  GetBlueprintTask: (taskId: string) => Promise<AgentBlueprintTask>
  ListBlueprintTasks: () => Promise<AgentBlueprintTask[]>
  GetSeedTask: (taskId: string) => Promise<AgentSeedTask>
  ListSeedTasks: () => Promise<AgentSeedTask[]>
  GetAccountAIModels: () => Promise<AccountAIModelsResponse>
  GetAccountAIQuota: () => Promise<AccountAIQuotaResponse>
  GetAccountAILedgers: (page: number, pageSize: number) => Promise<AccountAILedgersResponse>
  GetAccountAIAPIKeys: () => Promise<AccountAIAPIKeysResponse>
  CreateAccountAIAPIKey: (name: string, validDays: number) => Promise<CreateAccountAIAPIKeyResponse>
  RevokeAccountAIAPIKey: (keyId: string) => Promise<void>
  GetOpsGiftDetail: (recipientId: string) => Promise<OpsGiftDetail>
  ClaimOpsGift: (recipientId: string) => Promise<OpsGiftDetail>
}

interface AgentBridgeWindow extends Window {
  go?: {
    agent?: {
      AgentService?: Partial<AgentServiceBridge>
    }
  }
}

const NOT_IN_DESKTOP = 'AI 助手需要在戴森球盒子桌面应用中运行（wails dev 或打包应用）。'

function getBridge(): Partial<AgentServiceBridge> | null {
  const service = (window as AgentBridgeWindow).go?.agent?.AgentService
  return service ?? null
}

function bridgeReady(): boolean {
  const service = getBridge()
  return Boolean(service && typeof service.GetStatus === 'function')
}

async function invoke<K extends keyof AgentServiceBridge>(
  method: K,
  ...args: Parameters<AgentServiceBridge[K]>
): Promise<Awaited<ReturnType<AgentServiceBridge[K]>>> {
  const service = getBridge()
  const fn = service?.[method]
  if (!service || typeof fn !== 'function') throw new Error(NOT_IN_DESKTOP)
  try {
    return await (fn as (...input: unknown[]) => Promise<Awaited<ReturnType<AgentServiceBridge[K]>>>)(...args)
  } catch (error) {
    throw new Error(parseAgentError(error))
  }
}

// parseAgentError 把 Wails 抛出的字符串、Error 或 JSON 错误统一转换为中文提示。
// 使用：所有服务调用与事件刷新失败处理；边界：不透传密钥或原始请求体。
export function parseAgentError(error: unknown): string {
  let text = ''
  if (error instanceof Error) text = error.message.trim()
  else if (typeof error === 'string') text = error.trim()
  else if (error && typeof error === 'object' && 'message' in error) {
    const message = (error as {message?: unknown}).message
    text = typeof message === 'string' ? message.trim() : ''
  }
  if (!text) return NOT_IN_DESKTOP
  if (
    (text.startsWith('"') && text.endsWith('"'))
    || (text.startsWith("'") && text.endsWith("'"))
  ) {
    const quote = text[0]
    const inner = text.slice(1, -1)
    if (quote === '"') {
      try {
        const parsed: unknown = JSON.parse(text)
        if (typeof parsed === 'string' && parsed.trim()) text = parsed.trim()
      } catch {
        text = inner.trim()
      }
    } else {
      text = inner.trim()
    }
  }
  if (text.startsWith('{')) {
    try {
      const parsed: unknown = JSON.parse(text)
      if (parsed && typeof parsed === 'object') {
        const payload = parsed as {error?: unknown; message?: unknown}
        if (typeof payload.error === 'string' && payload.error.trim()) return payload.error.trim()
        if (payload.error && typeof payload.error === 'object' && 'message' in payload.error) {
          const nested = (payload.error as {message?: unknown}).message
          if (typeof nested === 'string' && nested.trim()) return nested.trim()
        }
        if (typeof payload.message === 'string' && payload.message.trim()) return payload.message.trim()
      }
    } catch {
      // 非 JSON 错误文本按原文返回
    }
  }
  return text || '操作失败'
}

export const agentBridgeAvailable = (): boolean => bridgeReady()

export const getAgentStatus = (): Promise<AgentStatus> => invoke('GetStatus')
export const getAgentSettings = (): Promise<AgentSettings> => invoke('GetSettings')
export const saveAgentSettings = (request: AgentSaveSettingsRequest): Promise<AgentSettings> => invoke('SaveSettings', request)
export const listAgentModels = (request: AgentListModelsRequest): Promise<AgentModelList> => invoke('ListModels', request)
export const manageProvider = (...args: Parameters<AgentServiceBridge['ManageProvider']>): Promise<AgentSettings> => invoke('ManageProvider', ...args)
export const selectAgentModel = (provider: string, baseUrl: string, model: string, effort: string): Promise<AgentSettings> =>
  invoke('SelectModel', provider, baseUrl, model, effort)
export const listAgentTools = (): Promise<AgentToolInfo[]> => invoke('ListTools')
export const createAgentSession = (title = '', kind: AssistantType = 'box'): Promise<AgentSession> => invoke('CreateAssistantSession', title, kind)
export const listAgentSessions = (): Promise<AgentSessionSummary[]> => invoke('ListSessions')
export const getAgentSession = (sessionId: string): Promise<AgentSession> => invoke('GetSession', sessionId)
export const setActiveAgentSession = (sessionId: string): Promise<void> => invoke('SetActiveSession', sessionId)
export const sendAgentMessage = (sessionId: string, text: string): Promise<void> => invoke('SendMessage', sessionId, text)
export const cancelAgentSession = (sessionId: string): Promise<void> => invoke('CancelSession', sessionId)
export const deleteAgentSession = (sessionId: string): Promise<void> => invoke('DeleteSession', sessionId)
export const getAgentBlueprintTask = (taskId: string): Promise<AgentBlueprintTask> => invoke('GetBlueprintTask', taskId)
export const listAgentBlueprintTasks = (): Promise<AgentBlueprintTask[]> => invoke('ListBlueprintTasks')
export const getAgentSeedTask = (taskId: string): Promise<AgentSeedTask> => invoke('GetSeedTask', taskId)
export const listAgentSeedTasks = (): Promise<AgentSeedTask[]> => invoke('ListSeedTasks')

// =============== 账号 AI 开放模型、额度、流水与站内信礼包调用 ===============
// 说明：均通过运行时 window.go.agent.AgentService 桥接调用，避免强依赖未重新生成的 wailsjs 声明。
export const getAccountAIModels = (): Promise<AccountAIModelsResponse> => invoke('GetAccountAIModels')
export const getAccountAIQuota = (): Promise<AccountAIQuotaResponse> => invoke('GetAccountAIQuota')
export const getAccountAILedgers = (page = 1, pageSize = 20): Promise<AccountAILedgersResponse> =>
  invoke('GetAccountAILedgers', page, pageSize)
export const getAccountAIAPIKeys = (): Promise<AccountAIAPIKeysResponse> =>
  invoke('GetAccountAIAPIKeys')
export const createAccountAIAPIKey = (name: string, validDays: number): Promise<CreateAccountAIAPIKeyResponse> =>
  invoke('CreateAccountAIAPIKey', name, validDays)
export const revokeAccountAIAPIKey = (keyId: string): Promise<void> =>
  invoke('RevokeAccountAIAPIKey', keyId)
export const getOpsGiftDetail = (recipientId: string): Promise<OpsGiftDetail> =>
  invoke('GetOpsGiftDetail', recipientId)
export const claimOpsGift = (recipientId: string): Promise<OpsGiftDetail> =>
  invoke('ClaimOpsGift', recipientId)

// onAgentSessionDelta 订阅正文、思考片段与离散终态，注销时解除监听。
export function onAgentSessionDelta(listener: (payload: AgentSessionDelta) => void): () => void {
  return EventsOn(AGENT_SESSION_DELTA_EVENT, listener as (...args: unknown[]) => void)
}

// onAgentSessionUpdated 订阅会话列表更新事件，返回取消订阅函数。
// 使用：聊天页挂载时注册；边界：载荷只包含 sessionId，收到后按需拉取快照。
export function onAgentSessionUpdated(listener: (payload: AgentSessionUpdatedPayload) => void): () => void {
  return EventsOn(AGENT_SESSION_UPDATED_EVENT, listener as (...args: unknown[]) => void)
}

// onAgentTaskUpdated 订阅蓝图任务更新事件，返回取消订阅函数。
// 使用：聊天页挂载时注册；边界：载荷只包含 taskId，收到后拉取任务摘要。
export function onAgentTaskUpdated(listener: (payload: AgentTaskUpdatedPayload) => void): () => void {
  return EventsOn(AGENT_TASK_UPDATED_EVENT, listener as (...args: unknown[]) => void)
}

// onAgentSeedTaskUpdated 订阅种子查询任务更新事件，返回取消订阅函数。
// 使用：聊天页挂载时注册；边界：载荷只包含 taskId，收到后拉取种子任务摘要。
export function onAgentSeedTaskUpdated(listener: (payload: AgentTaskUpdatedPayload) => void): () => void {
  return EventsOn(AGENT_SEED_TASK_UPDATED_EVENT, listener as (...args: unknown[]) => void)
}

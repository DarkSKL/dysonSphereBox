// =============== AI 助手绑定封装 ===============
// 说明：集中声明 AgentService 的 Wails 调用与事件订阅契约，并统一错误文本解析。
// 使用：composables/agent/useChat 调用；页面不直接访问 window.go。
// 边界：不保存 API Key 明文；不依赖尚未重新生成的 wailsjs/go/agent 绑定文件，运行时直接访问 Wails 注入的全局桥接。

import {EventsOn} from '../../wailsjs/runtime/runtime'

export const AGENT_SESSION_UPDATED_EVENT = 'agent:sessionUpdated'
export const AGENT_TASK_UPDATED_EVENT = 'agent:taskUpdated'
export const AGENT_SEED_TASK_UPDATED_EVENT = 'agent:seedTaskUpdated'

export interface AgentStatus {
  version: string
  configured: boolean
  model: string
  provider: string
  baseUrl: string
  allowModWrite: boolean
  allowGameWrite: boolean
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
  hasApiKey: boolean
  profiles: AgentProviderProfile[]
  allowModWrite: boolean
  allowGameWrite: boolean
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
  allowGameWrite: boolean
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

export interface AgentModelList {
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

export interface AgentToolCallInfo {
  id: string
  name: string
  arguments: string
}

export interface AgentChatMessage {
  id: string
  role: 'user' | 'assistant' | 'tool' | 'notification'
  content: string
  toolCalls?: AgentToolCallInfo[]
  toolName?: string
  toolCallId?: string
  isError?: boolean
  kind?: 'user' | 'intermediate' | 'tool' | 'final' | 'system_notice'
  groupId?: string
  taskId?: string
  status?: 'running' | 'waiting_background' | 'done' | 'error' | 'canceled'
  createdAt: number
}

export interface AgentSession {
  id: string
  title: string
  running: boolean
  status: string
  messages: AgentChatMessage[]
  createdAt: number
  updatedAt: number
}

export interface AgentSessionSummary {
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

export interface AgentSeedTaskProgress {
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

interface AgentSessionUpdatedPayload {
  sessionId?: string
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
  SetModel: (model: string) => Promise<AgentSettings>
  ListTools: () => Promise<AgentToolInfo[]>
  CreateSession: (title: string) => Promise<AgentSession>
  ListSessions: () => Promise<AgentSessionSummary[]>
  GetSession: (sessionId: string) => Promise<AgentSession>
  SendMessage: (sessionId: string, text: string) => Promise<void>
  CancelSession: (sessionId: string) => Promise<void>
  DeleteSession: (sessionId: string) => Promise<void>
  GetBlueprintTask: (taskId: string) => Promise<AgentBlueprintTask>
  ListBlueprintTasks: () => Promise<AgentBlueprintTask[]>
  GetSeedTask: (taskId: string) => Promise<AgentSeedTask>
  ListSeedTasks: () => Promise<AgentSeedTask[]>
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
export const setAgentModel = (model: string): Promise<AgentSettings> => invoke('SetModel', model)
export const listAgentTools = (): Promise<AgentToolInfo[]> => invoke('ListTools')
export const createAgentSession = (title = ''): Promise<AgentSession> => invoke('CreateSession', title)
export const listAgentSessions = (): Promise<AgentSessionSummary[]> => invoke('ListSessions')
export const getAgentSession = (sessionId: string): Promise<AgentSession> => invoke('GetSession', sessionId)
export const sendAgentMessage = (sessionId: string, text: string): Promise<void> => invoke('SendMessage', sessionId, text)
export const cancelAgentSession = (sessionId: string): Promise<void> => invoke('CancelSession', sessionId)
export const deleteAgentSession = (sessionId: string): Promise<void> => invoke('DeleteSession', sessionId)
export const getAgentBlueprintTask = (taskId: string): Promise<AgentBlueprintTask> => invoke('GetBlueprintTask', taskId)
export const listAgentBlueprintTasks = (): Promise<AgentBlueprintTask[]> => invoke('ListBlueprintTasks')
export const getAgentSeedTask = (taskId: string): Promise<AgentSeedTask> => invoke('GetSeedTask', taskId)
export const listAgentSeedTasks = (): Promise<AgentSeedTask[]> => invoke('ListSeedTasks')

// onAgentSessionUpdated 订阅会话更新事件，返回取消订阅函数。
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

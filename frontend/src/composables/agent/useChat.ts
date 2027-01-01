import {petSending, petSent, petSendFailed} from '../../services/agent-pet'
// =============== AI 助手聊天状态编排 ===============
// 说明：维护会话列表、当前会话、设置面板、工具清单与蓝图任务，并订阅后端会话/任务事件。
// 使用：主控会话仓库调用 useAgentChat；页面只负责渲染与用户交互。
// 边界：不持久化会话；不拼装工具参数；所有模型与工具执行都在 Go 后端完成。

import {useMessage} from 'naive-ui'
import {computed, onActivated, onBeforeUnmount, onDeactivated, onMounted, ref, watch} from 'vue'
import {createSessionFeed} from './session-delta'
import {taskInProgress} from './chat-message-model'
import {accountProviderId} from '../../services/agent-providers'
import {accountIsAuthenticated} from '../../services/system/account'
import {syncActiveConnection, syncActiveSettings, useModelCatalog} from './useModelCatalog'
import {refreshAccountQuota} from './useAccountAIQuota'
import {
  cancelAgentSession,
  createAgentSession,
  deleteAgentSession,
  getAgentBlueprintTask,
  getAgentSeedTask,
  getAgentSettings,
  getAgentSession,
  getAgentStatus,
  listAgentBlueprintTasks,
  listAgentSeedTasks,
  listAgentSessions,
  listAgentTools,
  onAgentSeedTaskUpdated,
  onAgentSessionUpdated,
  onAgentSessionDelta,
  setActiveAgentSession,
  onAgentTaskUpdated,
  parseAgentError,
  saveAgentSettings,
  sendAgentMessage,
  type AgentBlueprintTask,
  type AgentSaveSettingsRequest,
  type AgentSeedTask,
  type AgentSession,
  type AssistantType,
  type AgentSessionSummary,
  type AgentSettings,
  type AgentStatus,
  type AgentToolInfo,
} from '../../services/agent'

const TASK_LIMIT = 8

// 两个缓存页共用前台切换队列，避免离开旧页的请求覆盖新页。
let activation = Promise.resolve()

export function useAgentChat(assistantType: AssistantType, takeOpening?: () => {question: string; origin?: DOMRect} | undefined) {
  const message = useMessage()
  const status = ref<AgentStatus | null>(null)
  const settings = ref<AgentSettings | null>(null)
  const tools = ref<AgentToolInfo[]>([])
  const sessions = ref<AgentSessionSummary[]>([])
  const activeSessionId = ref('')
  const activeSession = ref<AgentSession | null>(null)
  const tasks = ref<AgentBlueprintTask[]>([])
  const seedTasks = ref<AgentSeedTask[]>([])
  // 以会话标识隔离未发送草稿，后台消息更新不覆盖编辑内容。
  const drafts = ref<Record<string, string>>({})
  const draft = computed({
    get: () => drafts.value[activeSessionId.value] ?? '',
    set: (text: string) => { drafts.value[activeSessionId.value] = text },
  })
  const origin = ref<DOMRect>()
  const initializing = ref(true)
  const creating = ref(false)
  const sending = ref(false)
  const error = ref('')
  const settingsOpen = ref(false)
  const settingsReady = ref(false)
  let settingsRequest = 0
  const settingsSaving = ref(false)
  const settingsError = ref('')
  const hasApiKey = ref(false)
  const settingsForm = ref<AgentSaveSettingsRequest>({
    provider: 'custom',
    baseUrl: '',
    model: '',
    apiKey: '',
    allowModWrite: false,
    gamePermissionStage: 'readonly',
    allowBlueprintWrite: false,
    allowMultiplayerWrite: false,
    allowCommunity: false,
  })
  const modelCatalog = useModelCatalog()
  watch(() => modelCatalog.active.model, model => {
    if (!status.value || !model || status.value.model === model) return
    status.value = {...status.value, model, configured: modelCatalog.active.configured}
  })

  const configured = computed(() => status.value?.configured === true)
  const activeRunning = computed(() => (
    activeSession.value?.running === true
    || (Boolean(activeSessionId.value) && status.value?.runningSessionId === activeSessionId.value)
  ))
  // 账号 AI 对话一轮结束或取消后自动刷新剩余 Token 额度。
  watch(activeRunning, (running, wasRunning) => {
    if (wasRunning && !running && modelCatalog.active.provider === accountProviderId && accountIsAuthenticated.value) {
      void refreshAccountQuota(true)
    }
  })
  const anyRunning = computed(() => (
    Boolean(status.value?.runningSessionId)
    || sessions.value.some((session) => session.running)
    || activeRunning.value
  ))
  const sendDisabled = computed(() => (
    sending.value
    || !draft.value.trim()
    || anyRunning.value
    || !configured.value
  ))
  const enabledTools = computed(() => tools.value.filter((tool) => tool.enabled))
  const activeStatusLabel = computed(() => {
    if (!activeSession.value) return ''
    switch (activeSession.value.status) {
      case 'thinking':
        return '正在思考'
      case 'calling_tool':
        return '正在调用工具'
      case 'auto_resuming':
        return '正在自动继续'
      case 'error':
        return '上次执行出错'
      default:
        return activeSession.value.running ? '运行中' : '空闲'
    }
  })

  let disposed = false
  let loadedOnce = false
  let visible = false
  let lifecycle = 0

  let listSeq = 0
  let taskSeq = 0
  let seedTaskSeq = 0
  let offDelta: (() => void) | undefined
  let listRefreshTimer: number | undefined
  let offSessionUpdated: (() => void) | undefined
  let offTaskUpdated: (() => void) | undefined
  let offSeedTaskUpdated: (() => void) | undefined

  const summaryFromSession = (session: AgentSession): AgentSessionSummary => ({
    assistantType: session.assistantType,
    id: session.id,
    title: session.title,
    running: session.running,
    status: session.status,
    messageCount: session.messages.length,
    updatedAt: session.updatedAt,
  })

  function sortSessions(): void {
    sessions.value = [...sessions.value].sort((left, right) => right.updatedAt - left.updatedAt)
  }

  function upsertSummary(session: AgentSession): void {
    const summary = summaryFromSession(session)
    const index = sessions.value.findIndex((item) => item.id === session.id)
    if (index >= 0) sessions.value.splice(index, 1, summary)
    else sessions.value.unshift(summary)
    sortSessions()
  }

  async function refreshStatus(): Promise<void> {
    try {
      const next = await getAgentStatus()
      if (!disposed) {
        status.value = next
        syncActiveConnection(next)
      }
    } catch (caught) {
      if (!disposed) error.value = parseAgentError(caught)
    }
  }

  async function refreshTools(): Promise<void> {
    try {
      const next = await listAgentTools()
      if (!disposed) tools.value = next
    } catch {
      // 工具清单属于辅助信息，失败不覆盖主错误提示
    }
  }

  // =============== 版本化会话同步 ===============
  // 边界：同一会话只有一次回补请求。常规流式帧不读取完整会话或全局状态。
  const feed = createSessionFeed({
    read: getAgentSession,
    schedule: callback => window.requestAnimationFrame(callback),
    cancel: handle => window.cancelAnimationFrame(handle),
    render(session) {
      if (disposed || !visible || session.id !== activeSessionId.value || session.assistantType !== assistantType) return
      const previous = activeSession.value
      activeSession.value = session
      if (!previous || previous.title !== session.title || previous.running !== session.running
        || previous.status !== session.status || previous.messages.length !== session.messages.length
        || previous.updatedAt !== session.updatedAt) upsertSummary(session)
      if (status.value && (session.running || status.value.runningSessionId === session.id)) {
        status.value.runningSessionId = session.running ? session.id : ''
      }
    },
    failed(reason) {
      const text = parseAgentError(reason)
      if (text.includes('不存在')) {
        feed.reset()
        activeSessionId.value = ''
        activeSession.value = null
        void refreshSessions()
      } else error.value = text
    },
  })

  // 快速切换时串行提交前台归属，避免较早的调用晚于新页面到达。
  function activate(sessionId: string): Promise<void> {
    activation = activation.then(() => setActiveAgentSession(sessionId)).catch(reason => {
      if (!disposed && visible) error.value = parseAgentError(reason)
    })
    return activation
  }

  async function focusSession(sessionId: string, initial?: AgentSession): Promise<void> {
    if (!visible || disposed) return
    if (sessionId !== activeSessionId.value || !sessionId) activeSession.value = null
    activeSessionId.value = sessionId
    await Promise.all([activate(sessionId), feed.select(sessionId, initial)])
  }

  async function refreshSessions(choose = true): Promise<void> {
    const seq = ++listSeq
    try {
      const list = (await listAgentSessions()).filter(item => item.assistantType === assistantType)
      if (disposed || seq !== listSeq) return
      sessions.value = list
      const activeStillExists = activeSessionId.value !== '' && list.some((item) => item.id === activeSessionId.value)
      if (choose && !activeStillExists && (activeSessionId.value || list.length)) {
        await focusSession(list[0]?.id ?? '')
      }
    } catch (caught) {
      if (!disposed) error.value = parseAgentError(caught)
    }
  }

  function mergeTasks(list: AgentBlueprintTask[]): void {
    const byId = new Map(tasks.value.map((task) => [task.taskId, task]))
    for (const task of list) {
      const existing = byId.get(task.taskId)
      if (!existing || task.updatedAt >= existing.updatedAt) byId.set(task.taskId, task)
    }
    tasks.value = [...byId.values()]
      .sort((left, right) => right.createdAt - left.createdAt)
      .slice(0, TASK_LIMIT)
  }

  async function refreshTasks(): Promise<void> {
    const seq = ++taskSeq
    try {
      const list = await listAgentBlueprintTasks()
      if (disposed || seq !== taskSeq) return
      tasks.value = [...list].sort((left, right) => right.createdAt - left.createdAt).slice(0, TASK_LIMIT)
    } catch {
      // 任务列表刷新失败不打断聊天
    }
  }

  async function refreshTask(taskId: string): Promise<void> {
    if (!taskId) return
    try {
      const task = await getAgentBlueprintTask(taskId)
      if (disposed) return
      mergeTasks([task])
    } catch {
      if (!disposed) tasks.value = tasks.value.filter((task) => task.taskId !== taskId)
    }
  }

  function mergeSeedTasks(list: AgentSeedTask[]): void {
    const byId = new Map(seedTasks.value.map((task) => [task.taskId, task]))
    for (const task of list) {
      const existing = byId.get(task.taskId)
      if (!existing || task.updatedAt >= existing.updatedAt) byId.set(task.taskId, task)
    }
    seedTasks.value = [...byId.values()]
      .sort((left, right) => right.createdAt - left.createdAt)
      .slice(0, TASK_LIMIT)
  }

  async function refreshSeedTasks(): Promise<void> {
    const seq = ++seedTaskSeq
    try {
      const list = await listAgentSeedTasks()
      if (disposed || seq !== seedTaskSeq) return
      seedTasks.value = [...list].sort((left, right) => right.createdAt - left.createdAt).slice(0, TASK_LIMIT)
    } catch {
      // 种子任务列表刷新失败不打断聊天
    }
  }

  async function refreshSeedTask(taskId: string): Promise<void> {
    if (!taskId) return
    try {
      const task = await getAgentSeedTask(taskId)
      if (disposed) return
      mergeSeedTasks([task])
    } catch {
      if (!disposed) seedTasks.value = seedTasks.value.filter((task) => task.taskId !== taskId)
    }
  }

  // removeTask 从前端任务列表移除单个任务卡片。
  // 使用：聊天页任务面板单条删除；边界：只清理前端状态，不删除后端内存任务，页面重新激活后可能再次出现。
  function removeTask(taskId: string): void {
    if (!taskId) return
    tasks.value = tasks.value.filter((task) => task.taskId !== taskId)
  }

  // clearTasks 清空前端任务列表，保留仍在执行的任务。
  // 使用：聊天页任务面板「清空」；边界：只清理前端状态，运行中任务继续保留并接收事件更新。
  function clearTasks(): void {
    tasks.value = tasks.value.filter((task) => taskInProgress(task.status))
  }

  async function selectSession(sessionId: string): Promise<void> {
    if (!sessions.value.some(item => item.id === sessionId) || !sessionId || sessionId === activeSessionId.value) return
    error.value = ''
    await focusSession(sessionId)
  }

  async function createSession(): Promise<AgentSession | null> {
    if (creating.value) return null
    creating.value = true
    error.value = ''
    try {
      const session = await createAgentSession('', assistantType)
      if (disposed || !visible) return null
      await focusSession(session.id, session)
      return session
    } catch (caught) {
      error.value = parseAgentError(caught)
      message.error(error.value)
      return null
    } finally {
      creating.value = false
    }
  }

  async function removeSession(sessionId: string): Promise<void> {
    error.value = ''
    try {
      await deleteAgentSession(sessionId)
      delete drafts.value[sessionId]
      if (disposed) return
      if (activeSessionId.value === sessionId) {
        await focusSession('')
      }
      await refreshSessions()
      await refreshStatus()
    } catch (caught) {
      error.value = parseAgentError(caught)
      message.error(error.value)
    }
  }

  async function send(): Promise<void> {
    const text = draft.value.trim()
    if (!text || sending.value) return
    if (activeRunning.value) {
      message.warning('当前会话仍在运行，请等待完成或先停止')
      return
    }
    if (modelCatalog.active.provider === accountProviderId && !accountIsAuthenticated.value) {
      message.warning('请先登录 DysonSphereBox 账号或选择其他模型')
      return
    }
    if (!status.value?.configured) {
      await openSettings()
      message.warning('请先配置模型连接')
      return
    }
    petSending()
    sending.value = true
    error.value = ''
    try {
      let sessionId = activeSessionId.value
      if (!sessionId) {
        const session = await createAgentSession('', assistantType)
        drafts.value[session.id] = drafts.value[''] ?? text
        delete drafts.value['']
        if (disposed || !visible) return
        sessionId = session.id
        await focusSession(session.id, session)
      }
      await activation
      if (disposed || !visible || activeSessionId.value !== sessionId) return
      await sendAgentMessage(sessionId, text)
      if (disposed) return
      if (drafts.value[sessionId]?.trim() === text) delete drafts.value[sessionId]
    } catch (caught) {
      error.value = parseAgentError(caught)
      petSendFailed(caught)
    } finally {
      petSent()
      sending.value = false
    }
  }

  async function sendPrompt(text: string): Promise<void> {
    draft.value = text
    await send()
  }

  async function stopRun(): Promise<void> {
    if (!activeSessionId.value) return
    error.value = ''
    try {
      await cancelAgentSession(activeSessionId.value)
    } catch (caught) {
      error.value = parseAgentError(caught)
    }
  }

  async function openSettings(): Promise<void> {
    const request = ++settingsRequest
    settingsReady.value = false
    settingsOpen.value = true
    settingsError.value = ''
    try {
      const [current, toolList] = await Promise.all([getAgentSettings(), listAgentTools()])
      if (disposed || request !== settingsRequest) return
      settingsReady.value = true
      settings.value = current
      syncActiveSettings(current)
      tools.value = toolList
      hasApiKey.value = current.hasApiKey
      settingsForm.value = {
        provider: current.provider || 'custom',
        baseUrl: current.baseUrl,
        model: current.model,
        apiKey: '',
        allowModWrite: current.allowModWrite,
        gamePermissionStage: current.gamePermissionStage,
        allowBlueprintWrite: current.allowBlueprintWrite,
        allowMultiplayerWrite: current.allowMultiplayerWrite,
        allowCommunity: current.allowCommunity,
      }
    } catch (caught) {
      if (request === settingsRequest) settingsError.value = parseAgentError(caught)
    }
  }

  function closeSettings(): void {
    if (settingsSaving.value) return
    settingsRequest++
    settingsForm.value.apiKey = ''
    settingsOpen.value = false
    settingsError.value = ''
  }

  async function saveSettings(): Promise<void> {
    if (settingsSaving.value || !settingsReady.value) return
    settingsSaving.value = true
    settingsError.value = ''
    try {
      const form = settingsForm.value
      const saved = await saveAgentSettings({
        provider: form.provider.trim() || 'custom',
        baseUrl: form.baseUrl.trim(),
        model: form.model.trim(),
        apiKey: form.apiKey,
        allowModWrite: form.allowModWrite,
        gamePermissionStage: form.gamePermissionStage,
        allowBlueprintWrite: form.allowBlueprintWrite,
        allowMultiplayerWrite: form.allowMultiplayerWrite,
        allowCommunity: form.allowCommunity,
      })
      if (disposed) return
      settings.value = saved
      syncActiveSettings(saved)
      hasApiKey.value = saved.hasApiKey
      settingsForm.value = {
        ...form,
        provider: saved.provider,
        baseUrl: saved.baseUrl,
        model: saved.model,
        apiKey: '',
      }
      await Promise.all([refreshStatus(), refreshTools()])
      settingsOpen.value = false
      message.success('AI 助手设置已保存')
    } catch (caught) {
      settingsError.value = parseAgentError(caught)
    } finally {
      settingsSaving.value = false
    }
  }

  function clearError(): void {
    error.value = ''
  }

  function scheduleSessionListRefresh(): void {
    if (listRefreshTimer !== undefined) return
    listRefreshTimer = window.setTimeout(() => {
      listRefreshTimer = undefined
      if (!disposed && visible) void refreshSessions()
    }, 150)
  }

  function subscribeEvents(): void {
    if (offSessionUpdated) return
    offDelta = onAgentSessionDelta(feed.push)
    offSessionUpdated = onAgentSessionUpdated(notice => {
      if (notice.sessionId === activeSessionId.value && !notice.deleted) feed.check(notice)
      else {
        scheduleSessionListRefresh()
        if (notice.sessionId === status.value?.runningSessionId) void refreshStatus()
      }
    })
    offTaskUpdated = onAgentTaskUpdated((payload) => {
      const taskId = typeof payload?.taskId === 'string' ? payload.taskId : ''
      if (taskId) void refreshTask(taskId)
      else void refreshTasks()
    })
    offSeedTaskUpdated = onAgentSeedTaskUpdated((payload) => {
      const taskId = typeof payload?.taskId === 'string' ? payload.taskId : ''
      if (taskId) void refreshSeedTask(taskId)
      else void refreshSeedTasks()
    })
  }

  async function loadInitial(): Promise<void> {
    const token = ++lifecycle
    const opening = takeOpening?.()
    origin.value = opening?.origin
    if (!loadedOnce || opening) initializing.value = true
    try {
      await Promise.all([refreshStatus(), refreshTools(), refreshTasks(), refreshSeedTasks()])
      if (disposed || !visible || lifecycle !== token) return
      await refreshSessions(false)
      if (disposed || !visible || lifecycle !== token) return
      if (opening) {
        const session = await createSession()
        if (disposed || !visible || lifecycle !== token) return
        if (session && activeSessionId.value === session.id) {
          draft.value = opening.question
          if (!anyRunning.value) await send()
        } else if (!session && !disposed) {
          await focusSession('')
          draft.value = opening.question
        }
      } else {
        const previous = sessions.value.find(item => item.id === activeSessionId.value)
        await focusSession(previous?.id ?? sessions.value[0]?.id ?? '')
      }
    } finally {
      if (!disposed && lifecycle === token) {
        initializing.value = false
        loadedOnce = true
      }
    }
  }

  // 主控首页只复用设置。缓存聊天页切离时立即释放事件监听和规划归属。
  function enter(): void {
    if (visible || disposed || !takeOpening) return
    visible = true
    subscribeEvents()
    void loadInitial()
  }

  function leave(): void {
    if (!visible) return
    visible = false
    lifecycle++
    listSeq++
    feed.reset()
    if (listRefreshTimer !== undefined) window.clearTimeout(listRefreshTimer)
    listRefreshTimer = undefined
    offDelta?.()
    offSessionUpdated?.()
    offTaskUpdated?.()
    offSeedTaskUpdated?.()
    offDelta = undefined
    offSessionUpdated = undefined
    offTaskUpdated = undefined
    offSeedTaskUpdated = undefined
    void activate('')
  }

  onMounted(enter)
  onActivated(enter)
  onDeactivated(leave)
  onBeforeUnmount(() => {
    disposed = true
    leave()
  })

  return {
    status,
    settings,
    tools,
    sessions,
    activeSessionId,
    activeSession,
    tasks,
    seedTasks,
    draft,
    origin,
    initializing,
    creating,
    sending,
    error,
    settingsOpen,
    settingsReady,
    settingsSaving,
    settingsError,
    hasApiKey,
    settingsForm,
    configured,
    activeRunning,
    anyRunning,
    sendDisabled,
    enabledTools,
    activeStatusLabel,
    refreshStatus,
    refreshTools,
    refreshSessions,
    refreshTasks,
    refreshTask,
    refreshSeedTasks,
    refreshSeedTask,
    removeTask,
    clearTasks,
    selectSession,
    createSession,
    removeSession,
    send,
    sendPrompt,
    stopRun,
    openSettings,
    closeSettings,
    saveSettings,
    clearError,
  }
}

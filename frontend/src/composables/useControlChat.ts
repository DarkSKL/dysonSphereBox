import {computed, inject, provide, watch, type InjectionKey} from 'vue'
import {useAgentChat} from './agent/useChat'
import {useGameControl} from './agent/useGameControl'
import {buildAgentChatGroups} from './agent/chat-message-model'
import {getAgentSession, type AgentSessionSummary, type AssistantType} from '../services/agent'
import {chatScope, defaults, labels, preferences, saveChats, storageFailed, type Labels} from '../services/control-preferences'
export {chatScope, preferences} from '../services/control-preferences'

// =============== 主控 ↔ 对话双向因果过渡快照 ===============
// 说明：只在内存中跨页传递一次坐标与触发原因（提问发射 / 历史接续 / 返回主控），切换账号时清空。
// 边界：不持久化到 localStorage，也不自动重发历史提问。
export interface ControlTransitionSnapshot {
  mode: 'prompt' | 'history'
  question?: string
  origin?: DOMRect
}

type AssistantTransition = {
  opening?: {question: string; origin?: DOMRect}
  chatEntry?: ControlTransitionSnapshot
  homeReturnOrigin?: DOMRect
}

// 按助手隔离一次性的过渡快照，避免盒子与游戏会话互相消费提问或历史入口。
const transitions: Record<AssistantType, AssistantTransition> = {box: {}, game: {}}

watch(chatScope, () => {
  for (const state of Object.values(transitions)) {
    state.opening = undefined
    state.chatEntry = undefined
    state.homeReturnOrigin = undefined
  }
}, {flush: 'sync'})

/** 助手主控提交首条提问时记录问题与输入框起点，交由对应助手的对话页消费。 */
export function startChat(question: string, origin?: DOMRect, assistant: AssistantType = 'box'): void {
  const state = transitions[assistant]
  state.opening = {question, origin}
  state.chatEntry = {mode: 'prompt', question, origin}
}

/** 助手主控点击会话列表入口时记录输入台起点，进入对应对话页后展开历史会话列表。 */
export function openChatHistory(origin?: DOMRect, assistant: AssistantType = 'box'): void {
  transitions[assistant].chatEntry = {mode: 'history', origin}
}

/** 对话页点击“返回主控”时记录底部输入框坐标，触发对应助手首页的逆向抬升归位动画。 */
export function returnToHome(origin?: DOMRect, assistant: AssistantType = 'box'): void {
  transitions[assistant].homeReturnOrigin = origin
}

export function takeOpening(assistant: AssistantType = 'box') {
  const state = transitions[assistant]
  const result = state.opening
  state.opening = undefined
  return result
}

export function takeChatEntry(assistant: AssistantType = 'box'): ControlTransitionSnapshot | undefined {
  const state = transitions[assistant]
  const result = state.chatEntry
  state.chatEntry = undefined
  return result
}

export function takeHomeReturn(assistant: AssistantType = 'box'): DOMRect | undefined {
  const state = transitions[assistant]
  const result = state.homeReturnOrigin
  state.homeReturnOrigin = undefined
  return result
}

// =============== 主控会话视图 ===============
// 说明：每个聊天页共享一套事件订阅。仅偏好和会话别名写入本地，消息始终读取后端。
export interface Session extends AgentSessionSummary { pinned: boolean }
const key: InjectionKey<ReturnType<typeof provideControlChat>> = Symbol('control-chat')

export function provideControlChat(mode: 'chat' | 'settings' | 'game' | 'game-home' = 'chat') {
  const assistantType: AssistantType = mode === 'game' || mode === 'game-home' ? 'game' : 'box'
  const settingsOnly = mode === 'settings' || mode === 'game-home'
  const chat = useAgentChat(assistantType, settingsOnly ? undefined : () => takeOpening(assistantType))
  const game = useGameControl(chat, mode === 'chat' || mode === 'game', assistantType === 'game')
  function updateLabel(id: string, changes: Labels) {
    labels.value[id] = {...labels.value[id], ...changes}
    saveChats()
  }
  const sessions = computed<Session[]>(() => chat.sessions.value.map(item => ({
    ...item, title: labels.value[item.id]?.title || item.title || '新对话', pinned: !!labels.value[item.id]?.pinned,
  })))
  const current = computed(() => sessions.value.find(item => item.id === chat.activeSessionId.value))
  const turns = computed(() => buildAgentChatGroups(chat.activeSession.value?.messages ?? [],
    new Map(chat.tasks.value.map(t => [t.taskId, t])),
    {activeRunning: chat.activeRunning.value, activeStatusLabel: chat.activeStatusLabel.value},
    new Map(chat.seedTasks.value.map(t => [t.taskId, t]))))

  async function conversation(id: string) {
    const session = await getAgentSession(id)
    return buildAgentChatGroups(session.messages ?? [], new Map(), {activeRunning: session.running, activeStatusLabel: session.status}, new Map())
      .map(turn => '我：' + (turn.userMessage?.content ?? '') + '\n助手：' + (turn.finalMessage?.content ?? turn.statusLabel)).join('\n\n')
  }
  async function removeChat(id: string) {
    await chat.removeSession(id)
    if (!chat.sessions.value.some(item => item.id === id)) {
      delete labels.value[id]
      saveChats()
    }
  }
  function resetPreferences(): void {
    preferences.value = {...defaults}
    saveChats()
  }
  // 两个缓存页面共享账号偏好，各自读写对应助手的显示设置。
  const detailKey = assistantType === 'game' ? 'gameTimelineDetail' : 'timelineDetail'
  const historyKey = assistantType === 'game' ? 'gameExpanded' : 'expanded'
  const timelineDetail = computed({
    get: () => preferences.value[detailKey],
    set: value => { preferences.value[detailKey] = value },
  })
  const historyExpanded = computed({
    get: () => preferences.value[historyKey],
    set: value => { preferences.value[historyKey] = value },
  })
  const state = {assistantType, timelineDetail, historyExpanded, resetPreferences, chat, game, preferences, sessions, current, turns, saveChats, updateLabel, removeChat, storageFailed, conversation}
  provide(key, state)
  return state
}

export function useControlChat() {
  const state = inject(key)
  if (!state) throw new Error('主控会话未初始化')
  return state
}

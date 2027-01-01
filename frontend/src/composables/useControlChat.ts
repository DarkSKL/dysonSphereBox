import {computed, inject, provide, watch, type InjectionKey} from 'vue'
import {useAgentChat} from './agent/useChat'
import {useGameControl} from './agent/useGameControl'
import {buildAgentChatGroups} from './agent/chat-message-model'
import {getAgentSession, type AgentSessionSummary} from '../services/agent'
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

let opening: {question: string; origin?: DOMRect} | undefined
let chatEntry: ControlTransitionSnapshot | undefined
let homeReturnOrigin: DOMRect | undefined

watch(chatScope, () => {
  opening = undefined
  chatEntry = undefined
  homeReturnOrigin = undefined
}, {flush: 'sync'})

/** 主控提交首条提问时记录问题与输入框起点，触发中心向底部的垂直因果落位。 */
export function startChat(question: string, origin?: DOMRect): void {
  opening = {question, origin}
  chatEntry = {mode: 'prompt', question, origin}
}

/** 主控首页点击会话列表入口时记录输入台起点，进入对话页后展开历史会话列表。 */
export function openChatHistory(origin?: DOMRect): void {
  chatEntry = {mode: 'history', origin}
}

/** 对话页点击“返回主控”时记录底部输入框坐标，触发逆向抬升归位动画。 */
export function returnToHome(origin?: DOMRect): void {
  homeReturnOrigin = origin
}

export function takeOpening() {
  const result = opening
  opening = undefined
  return result
}

export function takeChatEntry(): ControlTransitionSnapshot | undefined {
  const result = chatEntry
  chatEntry = undefined
  return result
}

export function takeHomeReturn(): DOMRect | undefined {
  const result = homeReturnOrigin
  homeReturnOrigin = undefined
  return result
}

// =============== 主控会话视图 ===============
// 说明：每个聊天页共享一套事件订阅。仅偏好和会话别名写入本地，消息始终读取后端。
export interface Session extends AgentSessionSummary { pinned: boolean }
const key: InjectionKey<ReturnType<typeof provideControlChat>> = Symbol('control-chat')

export function provideControlChat(mode: 'chat' | 'settings' | 'embedded' = 'chat') {
  const opening = mode === 'embedded' ? () => undefined : takeOpening
  const chat = useAgentChat(mode === 'settings' ? undefined : opening)
  const game = useGameControl(chat, mode !== 'settings')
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
  const state = {resetPreferences, chat, game, preferences, sessions, current, turns, saveChats, updateLabel, removeChat, storageFailed, conversation}
  provide(key, state)
  return state
}

export function useControlChat() {
  const state = inject(key)
  if (!state) throw new Error('主控会话未初始化')
  return state
}

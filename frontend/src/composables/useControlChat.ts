import {computed, inject, provide, ref, watch, type InjectionKey} from 'vue'
import {useAgentChat} from './agent/useChat'
import {buildAgentChatGroups} from './agent/chat-message-model'
import {getAgentSession, type AgentSessionSummary} from '../services/agent'
import {verifiedAccountSession} from '../services/system/account'

// =============== 主控首条提问 ===============
// 说明：只在内存中跨页传递一次，切换账号时丢弃，历史由 AgentService 管理。
export const chatScope = computed(() => {
  const account = verifiedAccountSession.value
  return 'dsbox:control:v1:' + (account ? JSON.stringify([account.serverKey, account.subjectId]) : 'guest')
})

let opening: {question: string; origin?: DOMRect} | undefined
watch(chatScope, () => { opening = undefined }, {flush: 'sync'})

export function startChat(question: string, origin?: DOMRect): void {
  opening = {question, origin}
}

export function takeOpening() {
  const result = opening
  opening = undefined
  return result
}

// =============== 主控会话视图 ===============
// 说明：每个聊天页共享一套事件订阅。仅偏好和会话别名写入本地，消息始终读取后端。
export interface Session extends AgentSessionSummary { pinned: boolean }
interface Labels {title?: string; pinned?: boolean}
const key: InjectionKey<ReturnType<typeof provideControlChat>> = Symbol('control-chat')

export function provideControlChat() {
  const chat = useAgentChat(takeOpening)
  const preferences = ref({stream: true, toolLog: true, expanded: true})
  const labels = ref<Record<string, Labels>>({})
  const storageFailed = ref(false)
  const storageKey = computed(() => chatScope.value + ':display')
  watch(storageKey, name => {
    storageFailed.value = false
    labels.value = {}
    preferences.value = {stream: true, toolLog: true, expanded: true}
    try {
      const saved = JSON.parse(localStorage.getItem(name) || '{}')
      labels.value = saved.labels ?? {}
      Object.assign(preferences.value, saved.preferences)
    } catch { storageFailed.value = true }
  }, {immediate: true})

  function saveChats() {
    try {
      localStorage.setItem(storageKey.value, JSON.stringify({preferences: preferences.value, labels: labels.value}))
      storageFailed.value = false
    } catch { storageFailed.value = true }
  }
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
  const state = {chat, preferences, sessions, current, turns, saveChats, updateLabel, removeChat, storageFailed, conversation}
  provide(key, state)
  return state
}

export function useControlChat() {
  const state = inject(key)
  if (!state) throw new Error('主控会话未初始化')
  return state
}

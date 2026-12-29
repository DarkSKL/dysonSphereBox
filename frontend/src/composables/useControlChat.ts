import {computed, inject, provide, ref, watch, type InjectionKey, type Ref} from 'vue'
import {examples, type ExampleKey} from '../components/dysonSphere/control/examples'
import {verifiedAccountSession} from '../services/system/account'
import {dispatchPetCommand} from '../services/box-pet'

// =============== 本机会话仓库 ===============
// 说明：已提交的演示消息按服务器和账号隔离；访客单独保存。草稿和动画状态只保留在内存。
interface Turn {
  question: string
  tool?: ExampleKey
  reply: string
}
export interface Session {
  id: string
  title: string
  pinned: boolean
  turns: Turn[]
}
export const chatScope = computed(() => {
  const account = verifiedAccountSession.value
  return 'dsbox:control:v1:' + (account ? JSON.stringify([account.serverKey, account.subjectId]) : 'guest')
})
export const sessions = ref<Session[]>([])
export const current = computed(() => sessions.value[0])
export const turns = computed(() => current.value?.turns ?? [])
export const preferences = ref({stream: true, toolLog: true, expanded: true})
export const storageFailed = ref(false)
let opening: {origin?: DOMRect} | undefined

// 本地记录可能来自旧版本，仅恢复具有完整消息和已知工具的会话。
function validSession(item: Session): boolean {
  return !!item && typeof item.id === 'string' && typeof item.title === 'string' &&
    typeof item.pinned === 'boolean' && Array.isArray(item.turns) &&
    item.turns.every(turn => turn && typeof turn.question === 'string' && typeof turn.reply === 'string' &&
      (turn.tool === undefined || Object.prototype.hasOwnProperty.call(examples, turn.tool)))
}

watch(chatScope, key => {
  opening = undefined
  storageFailed.value = false
  let saved
  try {
    saved = JSON.parse(localStorage.getItem(key) ?? 'null')
  } catch {
    storageFailed.value = true
  }
  sessions.value = Array.isArray(saved?.sessions) ? saved.sessions.filter(validSession) : []
  preferences.value = {
    stream: saved?.preferences?.stream !== false,
    toolLog: saved?.preferences?.toolLog !== false,
    expanded: saved?.preferences?.expanded !== false,
  }
}, {immediate: true, flush: 'sync'})

// 只在用户操作时落盘，避免恢复账号时用初始空列表覆盖原记录。
export function saveChats(): void {
  try {
    localStorage.setItem(chatScope.value, JSON.stringify({sessions: sessions.value, preferences: preferences.value}))
    storageFailed.value = false
  } catch {
    storageFailed.value = true
  }
}

// =============== 会话操作 ===============
// 说明：数组首项始终是最近打开的会话，置顶只影响列表排序。
export function openChat(id: string): void {
  const item = sessions.value.find(session => session.id === id)
  if (!item || item === current.value) return
  sessions.value = [item, ...sessions.value.filter(session => session !== item)]
  saveChats()
}

export function removeChat(id: string): void {
  sessions.value = sessions.value.filter(session => session.id !== id)
  saveChats()
}

// 空会话直接在会话页编辑。首条提问生成默认标题，保留用户提前设置的名称。
export function createBlank(): void {
  sessions.value.unshift(blankSession())
}

function blankSession(): Session {
  return {id: crypto.randomUUID(), title: '新对话', pinned: false, turns: []}
}

// 首条消息和输入框起点通过内存交接，不放入路由地址。
export function startChat(question: string, tool?: ExampleKey, origin?: DOMRect): void {
  createBlank()
  appendTurn(question, tool)
  opening = {origin}
}

export function takeOpening() {
  const result = opening
  opening = undefined
  return result
}

// 手动输入示例问题也能命中相同的本地演示。
export function appendTurn(question: string, tool?: ExampleKey): void {
  if (!current.value) return
  writeTurn(current.value, question, tool)
  saveChats()
  dispatchPetCommand({type: 'wake'})
}

function writeTurn(item: Session, question: string, tool?: ExampleKey): void {
  if (!item.turns.length && item.title === '新对话') {
    item.title = Array.from(question.replace(/\s+/g, ' ')).slice(0, 60).join('')
  }
  tool ??= (Object.keys(examples) as ExampleKey[]).find(key => examples[key].question === question)
  const example = tool && examples[tool]
  const reply = example?.reply ?? '收到，工程师。当前是演示模式，可以从「工具」里选一个示例，看看调用过程。'
  item.turns.push({question, tool, reply})
}

// =============== 主题内的独立会话视图 ===============
// 说明：每份对话控件单独选择历史、保存未发送的输入、调整面板状态。确认发送后才进入账号历史。
// 边界：只有官方会话页消费主控入口的首轮消息，不能让任意一个嵌入的控件抢走它。
interface ChatView {
  sessions: Readonly<Ref<Session[]>>
  current: Readonly<Ref<Session | undefined>>
  turns: typeof turns
  preferences: typeof preferences
  saveChats: typeof saveChats
  openChat: typeof openChat
  createBlank: typeof createBlank
  removeChat: typeof removeChat
  appendTurn: typeof appendTurn
  takeOpening: typeof takeOpening
}
const defaultChat: ChatView = {
  sessions, current, turns, preferences, saveChats, openChat, createBlank, removeChat, appendTurn, takeOpening,
}
const chatKey: InjectionKey<ChatView> = Symbol('chat-view')

export function useChatView(): ChatView {
  return inject(chatKey, defaultChat)
}

export function provideIndependentChat(): ChatView {
  const local = ref<Session[]>([])
  const selected = ref('')
  const settings = ref({...preferences.value})
  const changed = (item: Session) => Boolean(item.turns.length || item.pinned || item.title !== '新对话')
  const history = computed(() => [...local.value, ...sessions.value.filter(changed)])
  const active = computed(() => history.value.find(item => item.id === selected.value))

  function create() {
    const item = blankSession()
    local.value.unshift(item)
    selected.value = item.id
  }
  watch(chatScope, () => {
    local.value = []
    settings.value = {...preferences.value}
    create()
  }, {immediate: true, flush: 'sync'})

  // 说明：沿用官方记录的对象身份，避免已选中的输入缓冲失效。新记录追加在当前官方会话之后。
  function persist() {
    const logged = local.value.filter(changed)
    if (logged.length) {
      sessions.value.splice(Math.min(1, sessions.value.length), 0, ...logged)
      local.value = local.value.filter(item => !logged.includes(item))
    }
    saveChats()
  }

  const view: ChatView = {
    sessions: history, current: active, turns: computed(() => active.value?.turns ?? []),
    preferences: settings, saveChats: persist, createBlank: create, takeOpening: () => undefined,
    openChat(id) {
      if (history.value.some(item => item.id === id)) selected.value = id
    },
    removeChat(id) {
      if (local.value.some(item => item.id === id)) local.value = local.value.filter(item => item.id !== id)
      else removeChat(id)
    },
    appendTurn(question, tool) {
      if (!active.value) return
      writeTurn(active.value, question, tool)
      persist()
      dispatchPetCommand({type: 'wake'})
    },
  }
  provide(chatKey, view)
  return view
}

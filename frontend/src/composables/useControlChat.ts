import {computed, ref, watch} from 'vue'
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
  sessions.value.unshift({id: crypto.randomUUID(), title: '新对话', pinned: false, turns: []})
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
  if (!turns.value.length && current.value.title === '新对话') {
    current.value.title = Array.from(question.replace(/\s+/g, ' ')).slice(0, 60).join('')
  }
  tool ??= (Object.keys(examples) as ExampleKey[]).find(key => examples[key].question === question)
  const example = tool && examples[tool]
  const reply = example?.reply ?? '收到，工程师。当前是演示模式，可以从「工具」里选一个示例，看看调用过程。'
  turns.value.push({question, tool, reply})
  saveChats()
  dispatchPetCommand({type: 'wake'})
}

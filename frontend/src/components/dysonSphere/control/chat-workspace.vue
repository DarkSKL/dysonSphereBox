<script setup lang="ts">
import {petOverlayVisible} from '../../../services/pet-overlay'
import ChatHistory from '../../../components/dysonSphere/control/chat-history.vue'
import ChatToolbar from '../../../components/dysonSphere/control/chat-toolbar.vue'
import ChatTraceIndex, {type TraceTurnSummary} from '../../../components/dysonSphere/control/chat-trace-index.vue'
import {ArrowDown, Heart, Undo2} from '@lucide/vue'
import {computed, nextTick, onActivated, onBeforeUnmount, onDeactivated, onMounted, reactive, ref, watch} from 'vue'
import {useRouter} from 'vue-router'
import {useMessage} from 'naive-ui'
import {usePagePetDock} from '../../../composables/layout/usePetDock'
import {openSponsorModal} from '../../../composables/system/useSponsorModal'
import {
  provideControlChat, returnToHome, takeChatEntry, type ControlTransitionSnapshot,
} from '../../../composables/useControlChat'
import {usePageAnimations} from '../../../composables/usePageAnimations'
import {useControlPet} from '../../../composables/useControlPet'
import {
  CONTROL_GAME_PATH, CONTROL_HOME_PATH, gameWorkspaceOpen, setControlSessionOpen, setGameSessionOpen,
} from '../../../services/control-navigation'
import {roomReceipt} from '../../../composables/agent/chat-message-model'
import Dialogue from '../../../components/dysonSphere/control/dialogue.vue'
import Composer from '../../../components/dysonSphere/control/composer.vue'

import GameStatusPanel from './game-status-panel.vue'
const props = defineProps<{gameMode: boolean}>()
const assistantType = props.gameMode ? 'game' as const : 'box' as const
const panelOpen = ref(false)
let panelInitialized = false

// =============== 单栏会话与长对话溯源 ===============
// 说明：缓存页仅维护输入、长对话溯源状态与轻量因果动效，离开后停止局部动效，后台会话继续执行。
const router = useRouter()

// =============== 首轮乐观占位（确保球体从主控一步直飞首轮左槽） ===============
// 说明：首次挂载在 setup 同步消费主控快照、缓存复用在前置 onActivated 消费快照，
//       并用 activeMounted 防止首次挂载后紧随的 onActivated 重复触发，确保首访与复访都能完整执行组装动效。
let preparedEntry: ControlTransitionSnapshot | undefined = takeChatEntry(assistantType)
const launchingQuestion = ref<string | null>(
  preparedEntry?.mode === 'prompt' && preparedEntry.question ? preparedEntry.question : null,
)
let launchPrevSessionId = ''
let activeMounted = false
let petDockOwner = ''

onActivated(() => {
  if (activeMounted) return
  preparedEntry = takeChatEntry(assistantType)
  if (preparedEntry?.mode === 'prompt' && preparedEntry.question) {
    launchPrevSessionId = activeSessionId.value
    launchingQuestion.value = preparedEntry.question
    selectedTurnId.value = '__launching__'
    // 复用缓存页切入新提问时先清空旧停靠引用，等待首轮乐观槽位挂出后再一次性接管主控快照。
    if (petDockOwner && petDockOwner !== '__launching__') {
      petDockOwner = ''
      petDock.value = null
    }
  } else {
    launchingQuestion.value = null
  }
})

const {petDock} = usePagePetDock()
// 避免 v-for 向上切轮时旧节点后卸载覆盖新节点 ref，仅允许当前归属者释放停靠点。
function bindPetDock(el: unknown, owner: string): void {
  const node = el instanceof HTMLElement ? el : null
  if (node) {
    petDockOwner = owner
    petDock.value = node
  } else if (petDockOwner === owner) {
    petDockOwner = ''
    petDock.value = null
  }
}

const footer = ref<HTMLElement>()
const composerHost = ref<HTMLElement>()
const historyRailRef = ref<HTMLElement>()
const toolbarWrapRef = ref<HTMLElement>()
const shell = ref<HTMLElement>()
const messages = ref<HTMLElement>()
const {wake, listen, show} = useControlPet()
const {chat, turns, preferences, saveChats, game, timelineDetail, historyExpanded} = provideControlChat(props.gameMode ? 'game' : 'chat')
const {suggestions} = game
const {activeRunning, anyRunning, sending, initializing, creating, error, activeSessionId} = chat
const QUOTA_ERROR_PATTERN = /余额不足|额度不足|额度已耗尽|额度已用完|insufficient_quota/i
const isQuotaError = computed(() => Boolean(error.value && QUOTA_ERROR_PATTERN.test(error.value)))
const waiting = computed(() => activeRunning.value || sending.value)
const visible = ref(false)
const partial = ref<string | null>(null)
const busy = computed(() => initializing.value || creating.value || anyRunning.value || waiting.value || partial.value !== null)
const reduced = window.matchMedia('(prefers-reduced-motion: reduce)')
let entryAnimations: Animation[] = []
let exitAnimations: Animation[] = []
let leaveToken = 0
const leavingHome = ref(false)
const {pageAnimationsEnabled} = usePageAnimations()
let timer: number | undefined

const effectiveLaunching = computed(() => (launchingQuestion.value && initializing.value ? launchingQuestion.value : null))

// 仅在初始化彻底完成，或新建会话已产出真实首轮后释放乐观占位，防止旧缓存会话的轮次误触发清空。
watch([initializing, activeSessionId, () => turns.value.length], ([loading, sid, count]) => {
  if (!launchingQuestion.value) return
  if (!loading || (sid && sid !== launchPrevSessionId && count > 0)) {
    launchingQuestion.value = null
  }
})

function cancelEntryAnimations(): void {
  entryAnimations.forEach(item => item.cancel())
  entryAnimations = []
}

function cancelExitAnimations(): void {
  exitAnimations.forEach(item => item.cancel())
  exitAnimations = []
}

// =============== 唯一悬浮球高亮轮次与溯源状态 ===============
// 说明：默认高亮最新一轮；点击正文、右缘微刻度、溯源索引或顶栏上下键可切换高亮并移动唯一悬浮球。
const selectedTurnId = ref('')
const returnTurnId = ref<string | null>(null)
const scrolledUp = ref(false)
const traceOpen = ref(false)

const traceItems = computed<TraceTurnSummary[]>(() => turns.value.map((turn, index) => {
  const rawQuestion = (turn.userMessage?.content ?? '').split('\n')[0].trim()
  const title = rawQuestion || `第 ${index + 1} 轮对话`
  let deliverableLabel = ''
  if (turn.blueprints.length) {
    const bp = turn.blueprints[0]
    deliverableLabel = `蓝图 · ${bp.saveName || bp.name || '生产蓝图'}`
  } else if (turn.quants.length) {
    const q = turn.quants[0]
    deliverableLabel = `量化 · ${q.targets[0]?.item || q.suggestedName || '产线方案'}`
  } else if (turn.seedTasks.length) {
    deliverableLabel = turn.seedTasks[0].title || '种子搜索'
  } else {
    const roomStep = turn.steps.find(step => !!roomReceipt(step))
    if (roomStep) deliverableLabel = `联机 · ${roomReceipt(roomStep)?.name || '房间'}`
  }
  const hasDeliverable = Boolean(deliverableLabel)
  const hasError = turn.hasError || turn.stepsHaveError
  const searchText = [
    rawQuestion,
    deliverableLabel,
    turn.finalMessage?.content ?? '',
    ...turn.steps.map(step => step.toolName),
  ].join(' ').toLowerCase()
  return {id: turn.id, index, title, deliverableLabel, hasDeliverable, hasError, searchText}
}))

const effectiveSelectedId = computed(() => {
  if (effectiveLaunching.value) return '__launching__'
  if (!turns.value.length) return ''
  if (selectedTurnId.value && turns.value.some(t => t.id === selectedTurnId.value)) return selectedTurnId.value
  return turns.value[turns.value.length - 1].id
})

const activeTurnIndex = computed(() => {
  const idx = traceItems.value.findIndex(item => item.id === effectiveSelectedId.value)
  return idx >= 0 ? idx : Math.max(0, traceItems.value.length - 1)
})

const activeTurnTitle = computed(() => traceItems.value[activeTurnIndex.value]?.title ?? '')
const showTurnContext = computed(() => (
  turns.value.length > 1 && (scrolledUp.value || activeTurnIndex.value < turns.value.length - 1)
))

// 单一克制返程按钮：刚跨轮跳转时提供“回到跳前轮次”，手动上翻时提供“回到最新”，绝不双丸重叠。
const floatingReturnMode = computed<'return' | 'bottom' | null>(() => {
  if (returnTurnId.value && returnTurnId.value !== effectiveSelectedId.value && turns.value.some(t => t.id === returnTurnId.value)) {
    return 'return'
  }
  if (scrolledUp.value && turns.value.length > 0) return 'bottom'
  return null
})

function updateScrollFlag(): void {
  const el = messages.value
  if (!el) {
    scrolledUp.value = false
    return
  }
  scrolledUp.value = el.scrollHeight - el.clientHeight - el.scrollTop > 88
}

function scrollToReply(smooth = false): void {
  nextTick(() => {
    const el = messages.value
    if (!el) return
    if (smooth && pageAnimationsEnabled.value && !reduced.matches) {
      el.scrollTo({top: el.scrollHeight, behavior: 'smooth'})
    } else {
      el.scrollTop = el.scrollHeight
    }
    updateScrollFlag()
  })
}

function focusTurn(id: string, options: {scroll?: boolean; recordReturn?: boolean} = {}): void {
  const {scroll = true, recordReturn = true} = options
  if (recordReturn && effectiveSelectedId.value && effectiveSelectedId.value !== id) {
    returnTurnId.value = effectiveSelectedId.value
  }
  selectedTurnId.value = id
  if (!scroll) return
  nextTick(() => {
    const container = messages.value
    const target = container?.querySelector<HTMLElement>(`[data-turn-id="${CSS.escape(id)}"]`)
    if (!target) return
    target.scrollIntoView({
      behavior: pageAnimationsEnabled.value && !reduced.matches ? 'smooth' : 'auto',
      block: 'center',
    })
  })
}

function stepTurn(delta: -1 | 1): void {
  if (!traceItems.value.length) return
  const nextIndex = Math.max(0, Math.min(traceItems.value.length - 1, activeTurnIndex.value + delta))
  const target = traceItems.value[nextIndex]
  if (target) focusTurn(target.id, {scroll: true, recordReturn: true})
}

function handleFloatingReturn(): void {
  if (floatingReturnMode.value === 'return' && returnTurnId.value) {
    const target = returnTurnId.value
    returnTurnId.value = null
    focusTurn(target, {scroll: true, recordReturn: false})
    return
  }
  returnTurnId.value = null
  const latest = turns.value[turns.value.length - 1]
  if (latest) selectedTurnId.value = latest.id
  scrollToReply(true)
}

function finish(): void {
  window.clearTimeout(timer)
  partial.value = null
  cancelEntryAnimations()
  show(null)
}

// =============== 历史会话与响应式布局 ===============
const narrow = ref(false)
const narrowTrace = ref(false)
const drawer = ref(false)
const expanded = computed(() => !narrow.value && historyExpanded.value)
const observer = new ResizeObserver(([entry]) => {
  if (!entry.contentRect.width) return
  narrow.value = entry.contentRect.width < 880
  narrowTrace.value = entry.contentRect.width < 940
  if (!narrow.value) drawer.value = false
  if (narrowTrace.value) panelOpen.value = false
})

const buffer = reactive({draft: chat.draft})

function toggleHistory(): void {
  if (narrow.value) drawer.value = !drawer.value
  else {
    historyExpanded.value = !historyExpanded.value
    saveChats()
  }
}

function toggleTrace(): void {
  traceOpen.value = !traceOpen.value
}

// 新对话与回到主控合并为同一入口：平滑清场后返回对应助手的主控起始台，消除重复空白对话页。
function newChat(): void {
  void back()
}

// 第一阶段退场清场（对话 → 主控）：先将顶栏、历史栏、溯源栏与正文内容移除，保留输入台与球体不动；
// 全部移除完成后再切换路由进入第二阶段（共享输入台与球体顺滑归位 + 主控部件组装）。
async function playChatExit(): Promise<void> {
  if (reduced.matches || !pageAnimationsEnabled.value) return
  cancelEntryAnimations()
  cancelExitAnimations()

  const easeOut = 'cubic-bezier(0.23, 1, 0.32, 1)'
  const anims: Animation[] = []

  if (expanded.value && historyRailRef.value) {
    anims.push(historyRailRef.value.animate([
      {opacity: 1, transform: 'translate3d(0, 0, 0)'},
      {opacity: 0, transform: 'translate3d(-34px, 0, 0)'},
    ], {duration: 165, easing: easeOut, fill: 'forwards'}))
  }

  if (toolbarWrapRef.value) {
    anims.push(toolbarWrapRef.value.animate([
      {opacity: 1, transform: 'translate3d(0, 0, 0)'},
      {opacity: 0, transform: 'translate3d(0, -16px, 0)'},
    ], {duration: 160, easing: easeOut, fill: 'forwards'}))
  }

  const traceNodes = shell.value?.querySelectorAll<HTMLElement>('.trace-panel, .edge-ticks, .return-pill')
  traceNodes?.forEach(node => {
    anims.push(node.animate([
      {opacity: 1, transform: 'translate3d(0, 0, 0)'},
      {opacity: 0, transform: 'translate3d(20px, 0, 0)'},
    ], {duration: 155, easing: easeOut, fill: 'forwards'}))
  })

  // 逐项退场消息内容而不位移/隐藏 .orb-dock，确保唯一悬浮球在清场阶段保持常亮稳定。
  const msgNodes = messages.value?.querySelectorAll<HTMLElement>(
    '.user-row, .answer, .orb-rail-node, .empty-name, .empty-prompt',
  )
  msgNodes?.forEach(node => {
    anims.push(node.animate([
      {opacity: 1, transform: 'translate3d(0, 0, 0)'},
      {opacity: 0, transform: 'translate3d(0, -18px, 0)'},
    ], {duration: 165, easing: easeOut, fill: 'forwards'}))
  })

  exitAnimations = anims
  if (!anims.length) return
  await Promise.allSettled(anims.map(item => item.finished))
}

// 点击“主控”返回首页：先等待对话四周部件退场完毕，再携带输入框坐标切回首页抬升归位。
async function back(): Promise<void> {
  if (leavingHome.value) return
  leavingHome.value = true
  drawer.value = false
  const token = ++leaveToken
  try {
    const origin = composerHost.value?.getBoundingClientRect()
    await playChatExit()
    if (token !== leaveToken) return
    returnToHome(origin, assistantType)
    if (props.gameMode) setGameSessionOpen(false)
    else setControlSessionOpen(false)
    if (await router.replace(props.gameMode ? CONTROL_GAME_PATH : CONTROL_HOME_PATH)) {
      cancelExitAnimations()
    }
  } finally {
    leavingHome.value = false
  }
}

function select(id: string): void {
  drawer.value = false
  launchingQuestion.value = null
  if (!initializing.value && !creating.value) void chat.selectSession(id)
}

// =============== 会话状态与宠物联动 ===============
const message = useMessage()
function retrySave(id: string): void {
  const request = '请重试保存已生成的蓝图（任务 ID：' + id + '）。'
  if (buffer.draft.trim() && buffer.draft !== request) message.info('请先处理输入框中的草稿，再重试保存。')
  else buffer.draft = request
  nextTick(() => footer.value?.querySelector('textarea')?.focus({preventScroll: true}))
}

// 建议只填入草稿，发送始终保留给玩家确认。
function useSuggestion(value: string): void {
  if (buffer.draft.trim()) return
  buffer.draft = value
  nextTick(() => footer.value?.querySelector('textarea')?.focus({preventScroll: true}))
}

function send(question: string): void {
  if (busy.value) return
  returnTurnId.value = null
  void chat.sendPrompt(question)
}

// 标记当前生成轮是否已通过后端真实 SSE 流式输出正文，防止结束后再次触发本地模拟打字导致闪回抖动。
let sawLiveStream = false

watch(activeSessionId, () => {
  sawLiveStream = false
  finish()
  returnTurnId.value = null
  selectedTurnId.value = ''
  scrollToReply()
})

// 详情变化时以可见正文为锚，底部阅读则继续跟随。
watch(timelineDetail, async () => {
  const el = messages.value
  if (!el || !visible.value) return
  if (!scrolledUp.value) return scrollToReply()
  const top = el.getBoundingClientRect().top
  const anchor = Array.from(el.querySelectorAll<HTMLElement>('[data-message]'))
    .find(node => node.getBoundingClientRect().bottom > top)
  if (!anchor) return
  const offset = anchor.getBoundingClientRect().top
  await nextTick()
  const next = Array.from(el.querySelectorAll<HTMLElement>('[data-message]'))
    .find(node => node.dataset.message === anchor.dataset.message)
  if (next) el.scrollTop += next.getBoundingClientRect().top - offset
})

watch(() => turns.value.at(-1)?.blocks, () => {
  if (waiting.value && !scrolledUp.value && visible.value) scrollToReply()
})

watch(() => turns.value[turns.value.length - 1]?.finalMessage?.content?.length ?? 0, (len) => {
  if (!waiting.value || len <= 0) return
  sawLiveStream = true
  if (!scrolledUp.value) scrollToReply(false)
})

watch(() => turns.value.length, (nextLen, prevLen) => {
  const latest = turns.value[nextLen - 1]
  if (latest && nextLen > (prevLen ?? 0)) {
    selectedTurnId.value = latest.id
    returnTurnId.value = null
    scrollToReply()
    return
  }
  const el = messages.value
  if (!el || el.scrollHeight - el.clientHeight - el.scrollTop < 72) scrollToReply()
})

watch([waiting, visible, activeSessionId], ([running, active, id], previous) => {
  if (!active) return
  if (running) {
    if (!previous[0] || previous[2] !== id) sawLiveStream = false
    const latest = turns.value[turns.value.length - 1]
    if (latest) {
      selectedTurnId.value = latest.id
      if (latest.finalMessage?.content) sawLiveStream = true
    }
    if (!scrolledUp.value) scrollToReply()
    return
  }
  if (!previous[0] || previous[2] !== id) return
  const streamedLive = sawLiveStream
  sawLiveStream = false
  const turn = turns.value[turns.value.length - 1]
  if (turn?.hasError || error.value) return show(null)
  const reply = turn?.finalMessage?.content
  if (!reply || turn.status === 'canceled') return show(null)
  if (streamedLive || !pageAnimationsEnabled.value || reduced.matches || !preferences.value.stream) return complete()
  let count = 0
  function stream(text: string): void {
    const el = messages.value
    const following = el && el.scrollHeight - el.clientHeight - el.scrollTop < 56
    count += Math.max(2, Math.ceil(text.length / 80))
    if (count < text.length) {
      partial.value = text.slice(0, count)
      timer = window.setTimeout(() => stream(text), 50)
    } else complete()
    if (following) scrollToReply()
  }
  stream(reply)
})

function complete(): void {
  partial.value = null
  show(null)
}

function settle(): void {
  finish()
  scrollToReply()
}
watch(pageAnimationsEnabled, enabled => { if (!enabled) settle() })

function leaveChat(): void {
  leaveToken += 1
  leavingHome.value = false
  activeMounted = false
  visible.value = false
  drawer.value = false
  traceOpen.value = false
  launchingQuestion.value = null
  observer.disconnect()
  reduced.removeEventListener('change', settle)
  cancelExitAnimations()
  finish()
}
onDeactivated(leaveChat)
onBeforeUnmount(leaveChat)

// =============== 主控入口恢复状态 ===============
watch([initializing, activeSessionId], ([loading, id]) => {
  if (loading) return
  if (props.gameMode) setGameSessionOpen(Boolean(id))
  else setControlSessionOpen(Boolean(id))
}, {immediate: true})

// =============== 主控 → 对话 因果组装编排（第二阶段） ===============
// 说明：
// 1. 主控芯片与外围部件已在第一阶段完全移除，本阶段直接让共享输入台从主控坐标平滑沉降底部（340ms 纯 GPU 平移）。
// 2. 历史栏自左缘、顶栏自上方、用户气泡自右下、AI 正文自左错峰拼装就位，全程不位移 .orb-dock。
async function enterChat(): Promise<void> {
  if (activeMounted) return
  activeMounted = true
  cancelExitAnimations()
  gameWorkspaceOpen.value = props.gameMode
  if (!initializing.value) {
    if (props.gameMode) setGameSessionOpen(Boolean(activeSessionId.value))
    else setControlSessionOpen(Boolean(activeSessionId.value))
  }
  if (shell.value) {
    narrow.value = shell.value.clientWidth < 880
    narrowTrace.value = shell.value.clientWidth < 940
    if (props.gameMode && !panelInitialized) {
      panelOpen.value = !narrowTrace.value
      panelInitialized = true
    }
    observer.observe(shell.value)
  }
  visible.value = true
  reduced.addEventListener('change', settle)

  const entry = preparedEntry
  preparedEntry = undefined
  if (entry?.mode === 'prompt' && entry.question) {
    selectedTurnId.value = '__launching__'
  }
  if (entry?.mode === 'history') {
    if (narrow.value) drawer.value = true
    else {
      historyExpanded.value = true
      saveChats()
    }
  }

  await nextTick()
  updateScrollFlag()

  const from = entry?.origin ?? chat.origin.value
  if (!from) return
  const el = composerHost.value
  if (!el?.isConnected) return
  el.querySelector('textarea')?.focus({preventScroll: true})
  if (reduced.matches || !pageAnimationsEnabled.value) return
  cancelEntryAnimations()

  const easeOut = 'cubic-bezier(0.23, 1, 0.32, 1)'
  const to = el.getBoundingClientRect()
  const dx = (from.left + from.width / 2) - (to.left + to.width / 2)
  const dy = from.top - to.top
  if (Math.hypot(dx, dy) > 2) {
    entryAnimations.push(el.animate([
      {transform: `translate3d(${dx}px, ${dy}px, 0)`},
      {transform: 'translate3d(0, 0, 0)'},
    ], {duration: 340, easing: easeOut}))
  }

  // 第一阶段已完全清场，此处各工作台部件紧随输入台沉降依次落位，无视觉穿插。
  if (expanded.value && historyRailRef.value) {
    entryAnimations.push(historyRailRef.value.animate([
      {opacity: 0, transform: 'translate3d(-34px, 0, 0)'},
      {opacity: 1, transform: 'translate3d(0, 0, 0)'},
    ], {duration: 260, delay: 45, easing: easeOut, fill: 'backwards'}))
  }

  if (toolbarWrapRef.value) {
    entryAnimations.push(toolbarWrapRef.value.animate([
      {opacity: 0, transform: 'translate3d(0, -16px, 0)'},
      {opacity: 1, transform: 'translate3d(0, 0, 0)'},
    ], {duration: 240, delay: 55, easing: easeOut, fill: 'backwards'}))

    const barLeft = toolbarWrapRef.value.querySelector<HTMLElement>('.bar-left')
    const barCenter = toolbarWrapRef.value.querySelector<HTMLElement>('.bar-center')
    const barRight = toolbarWrapRef.value.querySelector<HTMLElement>('.bar-right')
    if (barLeft) {
      entryAnimations.push(barLeft.animate([
        {opacity: 0, transform: 'translate3d(-20px, 0, 0)'},
        {opacity: 1, transform: 'translate3d(0, 0, 0)'},
      ], {duration: 230, delay: 75, easing: easeOut, fill: 'backwards'}))
    }
    if (barCenter) {
      entryAnimations.push(barCenter.animate([
        {opacity: 0, transform: 'translate3d(0, -10px, 0) scale(0.97)'},
        {opacity: 1, transform: 'translate3d(0, 0, 0) scale(1)'},
      ], {duration: 230, delay: 90, easing: easeOut, fill: 'backwards'}))
    }
    if (barRight) {
      entryAnimations.push(barRight.animate([
        {opacity: 0, transform: 'translate3d(20px, 0, 0)'},
        {opacity: 1, transform: 'translate3d(0, 0, 0)'},
      ], {duration: 230, delay: 75, easing: easeOut, fill: 'backwards'}))
    }
  }

  // 对话正文按因果方向组装：用户提问自右下方射入、AI 回复紧随球体落点自左微移舒展，绝不位移 .orb-dock。
  const userRows = messages.value?.querySelectorAll<HTMLElement>('.user-row')
  userRows?.forEach((node, idx) => {
    entryAnimations.push(node.animate([
      {opacity: 0, transform: 'translate3d(22px, 18px, 0) scale(0.97)'},
      {opacity: 1, transform: 'translate3d(0, 0, 0) scale(1)'},
    ], {duration: 260, delay: 85 + Math.min(idx, 3) * 24, easing: easeOut, fill: 'backwards'}))
  })
  const answers = messages.value?.querySelectorAll<HTMLElement>('.answer')
  answers?.forEach((node, idx) => {
    entryAnimations.push(node.animate([
      {opacity: 0, transform: 'translate3d(-14px, 10px, 0)'},
      {opacity: 1, transform: 'translate3d(0, 0, 0)'},
    ], {duration: 250, delay: 115 + Math.min(idx, 3) * 24, easing: easeOut, fill: 'backwards'}))
  })
  const emptyHints = messages.value?.querySelectorAll<HTMLElement>('.empty-name, .empty-prompt')
  emptyHints?.forEach((node, idx) => {
    entryAnimations.push(node.animate([
      {opacity: 0, transform: 'translate3d(0, 16px, 0)'},
      {opacity: 1, transform: 'translate3d(0, 0, 0)'},
    ], {duration: 240, delay: 90 + idx * 35, easing: easeOut, fill: 'backwards'}))
  })

  const edgeTicks = shell.value?.querySelector<HTMLElement>('.edge-ticks')
  if (edgeTicks) {
    entryAnimations.push(edgeTicks.animate([
      {opacity: 0, transform: 'translate3d(16px, 0, 0)'},
      {opacity: 1, transform: 'translate3d(0, 0, 0)'},
    ], {duration: 230, delay: 110, easing: easeOut, fill: 'backwards'}))
  }
}

onMounted(() => { void enterChat() })
onActivated(() => { void enterChat() })
</script>

<template>
  <!-- ~ 历史会话、主对话流与右侧溯源三段式工作区 -->
  <!-- * 说明：历史栏与溯源栏均为平滑按需收放，主阅读区保留最大留白与单行动态顶栏 -->
  <!-- * 交互：唯一悬浮球停靠当前高亮轮次，点击正文、刻度或溯源项即平滑移动过去 -->
  <section ref="shell" class="chat" :class="{'game-workspace': gameMode}" :aria-label="gameMode ? '游戏助手' : '盒子助手'">
    <div v-if="!narrow" ref="historyRailRef" class="history-rail" :class="{'is-open': expanded}" :aria-hidden="!expanded">
      <ChatHistory :busy="busy" @select="select" @close="toggleHistory" @create="newChat" />
    </div>
    <n-drawer
      v-if="narrow && shell"
      v-model:show="drawer"
      :to="shell"
      placement="left"
      :width="244"
      :auto-focus="false"
      :block-scroll="false"
    >
      <ChatHistory :busy="busy" drawer @select="select" @close="toggleHistory" @create="newChat" />
    </n-drawer>

    <div class="conversation">
      <div ref="toolbarWrapRef" class="toolbar-wrap">
        <ChatToolbar
          @status="panelOpen = !panelOpen"
          :expanded="expanded"
          :busy="busy"
          :trace-open="traceOpen"
          :turn-count="turns.length"
          :active-turn-index="activeTurnIndex"
          :active-turn-title="activeTurnTitle"
          :show-turn-context="showTurnContext"
          @expand="toggleHistory"
          @create="newChat"
          @toggle-trace="toggleTrace"
          @step-prev="stepTurn(-1)"
          @step-next="stepTurn(1)"
        />
      </div>

      <div class="stage-body">
        <!-- ~ 会话消息流 -->
        <div ref="messages" class="messages" role="log" aria-label="对话记录" @scroll.passive="updateScrollFlag">
          <Dialogue
            v-slot="{avatar, owner}"
            :waiting="waiting"
            :partial="partial"
            :selected-turn-id="effectiveSelectedId"
            :launching-question="effectiveLaunching"
            @retry="retrySave"
            @select="focusTurn($event, {scroll: false, recordReturn: true})"
          >
            <!-- 纯净原生球体停靠点：不叠加任何额外 CSS 光环或旋转特效 -->
            <div :ref="el => bindPetDock(el, owner)" class="orb-dock">
              <img v-if="petOverlayVisible" class="orb-fallback" :src="avatar" alt="AI" />
            </div>
          </Dialogue>
        </div>

        <!-- ~ 右缘零占宽刻度尺与按需右侧溯源栏 -->
        <ChatTraceIndex
          :items="traceItems"
          :selected-id="effectiveSelectedId"
          :open="traceOpen"
          :narrow="narrowTrace"
          @select="focusTurn($event, {scroll: true, recordReturn: true})"
          @close="traceOpen = false"
        />
      </div>

      <!-- ~ 底部共享输入台与单一返程轻浮钮 -->
      <footer ref="footer">
        <Transition name="pill-fade" :css="pageAnimationsEnabled">
          <button
            v-if="floatingReturnMode"
            type="button"
            class="return-pill"
            @click="handleFloatingReturn"
          >
            <Undo2 v-if="floatingReturnMode === 'return'" :size="13" />
            <ArrowDown v-else :size="13" />
            <span>{{ floatingReturnMode === 'return' ? '回到跳前轮次' : (waiting ? '最新回复生成中' : '回到最新') }}</span>
          </button>
        </Transition>

        <n-alert v-if="error" class="mb-2" type="error" closable @close="chat.clearError">
          <div class="chat-error-row">
            <span class="chat-error-text">{{ error }}</span>
            <button
              v-if="isQuotaError"
              type="button"
              class="chat-error-sponsor-btn"
              @click="openSponsorModal()"
            >
              <Heart :size="11.5" aria-hidden="true" />
              <span>前往赞助补充额度</span>
            </button>
          </div>
        </n-alert>
        <p v-else-if="anyRunning && !activeRunning" class="other-running">其他会话正在执行，请等待完成或切回该会话停止生成。</p>

        <!-- ~ 伴随模型只在完成一轮后给出建议，不覆盖草稿 -->
        <div v-if="suggestions.length && !buffer.draft.trim()" class="next-questions" aria-label="接下来可以问">
          <button v-for="item in suggestions" :key="item" type="button" :title="item" @click="useSuggestion(item)">{{ item }}</button>
        </div>
        <div ref="composerHost" class="composer-host">
          <Composer
            :key="activeSessionId"
            :buffer="buffer"
            :running="activeRunning"
            :busy="busy"
            :initial="!turns.length && !effectiveLaunching"
            @focus="wake"
            @typing="!busy && listen()"
            @stop="chat.stopRun"
            @send="send"
          />
        </div>
      </footer>
    </div>
    <GameStatusPanel v-if="gameMode && !narrowTrace && panelOpen" @close="panelOpen = false" />
    <n-drawer v-if="gameMode && narrowTrace && shell" v-model:show="panelOpen" :to="shell" :width="270">
      <GameStatusPanel @close="panelOpen = false" />
    </n-drawer>
  </section>
</template>

<style scoped lang="scss">
.chat {
  --control-highlight: var(--ds-info);
  --history-width: 226px;
  position: absolute;
  inset: 0;
  display: flex;
  overflow: hidden;
  background: color-mix(in srgb, var(--ds-bg-shell) 84%, transparent);
  color: var(--ds-text-primary);
  container: chat-shell / size;
}

.game-workspace {
  background: linear-gradient(135deg, color-mix(in srgb, var(--ds-info) 7%, var(--ds-bg-shell)), var(--ds-bg-shell) 60%);
}

.history-rail {
  flex: 0 0 auto;
  width: 0;
  opacity: 0;
  overflow: hidden;
  transition: width 240ms cubic-bezier(0.22, 1, 0.36, 1), opacity 180ms ease-out;
}

.history-rail.is-open {
  width: var(--history-width);
  opacity: 1;
}

.conversation {
  --chat-measure: min(760px, 90%);
  position: relative;
  flex: 1;
  min-width: 0;
  display: grid;
  grid-template-rows: auto minmax(0, 1fr) auto;
  container: chat-stage / size;
}

.toolbar-wrap {
  min-width: 0;
}

.stage-body {
  position: relative;
  min-height: 0;
  display: flex;
  overflow: hidden;
}

.messages {
  flex: 1;
  min-width: 0;
  padding: 28px max(40px, calc((100% - var(--chat-measure)) / 2)) 16px max(24px, calc((100% - var(--chat-measure)) / 2));
  overflow-y: auto;
  overscroll-behavior: contain;
  user-select: text;
  font-size: 15px;
  line-height: 1.8;
}

footer {
  position: relative;
  width: var(--chat-measure);
  margin: 8px auto 20px;
}

.next-questions {
  display: flex; gap: 6px; margin-bottom: 8px; overflow-x: auto; scrollbar-width: thin;
  button {
    max-width: 70%; flex: none; padding: 5px 9px; font-size: 12px; white-space: nowrap;
    text-overflow: ellipsis; overflow: hidden; border-radius: 5px;
    border: 1px solid var(--ds-border-default); background: var(--ds-bg-panel); color: var(--ds-text-secondary); cursor: pointer;
    &:hover, &:focus-visible { border-color: var(--ds-border-strong); color: var(--ds-text-primary); }
  }
}

.composer-host {
  will-change: transform;
}

.chat-error-row {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 6px 12px;
}

.chat-error-text {
  flex: 1 1 220px;
  min-width: 0;
  overflow-wrap: anywhere;
}

.chat-error-sponsor-btn {
  display: inline-flex;
  flex: none;
  align-items: center;
  gap: 4px;
  height: 24px;
  padding: 0 9px;
  border: 1px solid var(--ds-warning-border);
  border-radius: 4px;
  background: var(--ds-warning-bg);
  color: var(--ds-warning);
  font-family: inherit;
  font-size: 11.5px;
  font-weight: 600;
  line-height: 1;
  white-space: nowrap;
  cursor: pointer;
  transition: border-color 140ms ease, background-color 140ms ease, transform 110ms ease-out;

  &:hover {
    border-color: var(--ds-warning);
    background: color-mix(in srgb, var(--ds-warning-bg) 145%, var(--ds-bg-panel-elevated));
  }

  &:active {
    transform: scale(0.97);
  }
}

.other-running {
  margin: 0 0 8px;
  font-size: 13px;
  color: var(--ds-text-secondary);
}

// 单一返程按钮贴靠输入台右上外缘，绝不遮挡正文阅读。
.return-pill {
  position: absolute;
  right: 0;
  bottom: calc(100% + 8px);
  z-index: 8;
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 28px;
  padding: 0 10px;
  border: 1px solid var(--ds-border-default);
  border-radius: 4px;
  background: var(--ds-bg-panel-elevated);
  color: var(--ds-text-secondary);
  font-size: 12px;
  box-shadow: 0 8px 20px -12px rgb(0 0 0 / 0.28);
  cursor: pointer;
  transition: border-color 140ms ease-out, color 140ms ease-out, transform 110ms ease-out;

  &:hover {
    color: var(--ds-text-primary);
    border-color: var(--ds-border-strong);
  }

  &:active {
    transform: scale(0.96);
  }
}

.pill-fade-enter-active,
.pill-fade-leave-active {
  transition: opacity 150ms ease-out, transform 180ms cubic-bezier(0.22, 1, 0.36, 1);
}

.pill-fade-enter-from,
.pill-fade-leave-to {
  opacity: 0;
  transform: translateY(5px);
}

// 球体保持纯原生质感，不再叠加任何 CSS 旋转环或光晕。
.orb-dock {
  position: relative;
  width: 100%;
  height: 100%;
}

.orb-fallback {
  position: absolute;
  inset: 0;
  width: 100%;
  height: 100%;
}

// =============== 宽屏与紧凑高度容器自适应 ===============
@container chat-shell (min-width: 1440px) {
  .history-rail {
    --history-width: 256px;
  }
}

@container chat-stage (min-width: 1080px) {
  .stage-body,
  footer {
    --chat-measure: clamp(820px, 72cqw, 1060px);
  }
}

@container chat-stage (min-width: 1440px) {
  .stage-body,
  footer {
    --chat-measure: clamp(980px, 68cqw, 1180px);
  }
  .messages {
    padding-top: 34px;
  }
  footer {
    margin: 10px auto 24px;
  }
}

@container chat-stage (max-height: 540px) {
  footer {
    margin-block: 6px 10px;
  }
  .messages {
    padding-block: 14px 8px;
  }
}

:global(.ds-page-animations-off) .history-rail,
:global(.ds-page-animations-off) .return-pill,
:global(.ds-page-animations-off) .pill-fade-enter-active,
:global(.ds-page-animations-off) .pill-fade-leave-active {
  transition: none !important;
}

@media (prefers-reduced-motion: reduce) {
  .history-rail,
  .return-pill,
  .pill-fade-enter-active,
  .pill-fade-leave-active {
    transition: none !important;
  }
}
</style>

<style lang="scss">
// =============== 对话 ↔ 主控两段式过渡无缝交棒 ===============
// 说明：第一阶段清场已在路由切换前完成，切入瞬间保持满不透明度，直接交棒共享输入台与球体。
@media (prefers-reduced-motion: no-preference) {
  .app-route-viewport:has(.ds-page-fade-leave-active .control-scene) {
    .ds-page-fade-enter-active:has(.chat) {
      transition: none;
    }

    .ds-page-fade-enter-from:has(.chat) {
      opacity: 1;
    }
  }
}
</style>

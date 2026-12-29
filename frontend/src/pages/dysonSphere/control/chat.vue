<script setup lang="ts">
import {petOverlayVisible} from '../../../services/pet-overlay'
import ChatHistory from '../../../components/dysonSphere/control/chat-history.vue'
import ChatToolbar from '../../../components/dysonSphere/control/chat-toolbar.vue'
import ChatTraceIndex, {type TraceTurnSummary} from '../../../components/dysonSphere/control/chat-trace-index.vue'
import {ArrowDown, Undo2} from '@lucide/vue'
import {computed, nextTick, onActivated, onBeforeUnmount, onDeactivated, onMounted, reactive, ref, watch} from 'vue'
import {useRouter} from 'vue-router'
import {useMessage} from 'naive-ui'
import {usePagePetDock} from '../../../composables/layout/usePetDock'
import {
  provideControlChat, returnToHome, takeChatEntry, type ControlTransitionSnapshot,
} from '../../../composables/useControlChat'
import {usePageAnimations} from '../../../composables/usePageAnimations'
import {useControlPet} from '../../../composables/useControlPet'
import {CONTROL_HOME_PATH, setControlSessionOpen} from '../../../services/control-navigation'
import {roomReceipt} from '../../../composables/agent/chat-message-model'
import Dialogue from '../../../components/dysonSphere/control/dialogue.vue'
import Composer from '../../../components/dysonSphere/control/composer.vue'

definePage({meta: {layout: 'main', title: '主控对话', keepAlive: true, fullBleed: true}})

// =============== 单栏会话与长对话溯源 ===============
// 说明：缓存页仅维护输入、长对话溯源状态与轻量因果动效，离开后停止局部动效，后台会话继续执行。
const router = useRouter()

// =============== 首轮乐观占位（确保球体从主控一步直飞首轮左槽） ===============
// 说明：首次挂载在 setup 同步消费主控快照、缓存复用在前置 onActivated 消费快照，
//       并用 activeMounted 防止首次挂载后紧随的 onActivated 重复触发，确保首访与复访都能完整执行组装动效。
let preparedEntry: ControlTransitionSnapshot | undefined = takeChatEntry()
const launchingQuestion = ref<string | null>(
  preparedEntry?.mode === 'prompt' && preparedEntry.question ? preparedEntry.question : null,
)
let launchPrevSessionId = ''
let activeMounted = false
let petDockOwner = ''

onActivated(() => {
  if (activeMounted) return
  preparedEntry = takeChatEntry()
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
const {chat, turns, current, preferences, saveChats} = provideControlChat()
const {activeRunning, anyRunning, sending, initializing, creating, error, activeSessionId} = chat
const waiting = computed(() => activeRunning.value || sending.value)
const visible = ref(false)
const partial = ref<string | null>(null)
const busy = computed(() => initializing.value || creating.value || anyRunning.value || waiting.value || partial.value !== null)
const reduced = window.matchMedia('(prefers-reduced-motion: reduce)')
let entryAnimations: Animation[] = []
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
const expanded = computed(() => !narrow.value && preferences.value.expanded)
const observer = new ResizeObserver(([entry]) => {
  if (!entry.contentRect.width) return
  narrow.value = entry.contentRect.width < 880
  narrowTrace.value = entry.contentRect.width < 940
  if (!narrow.value) drawer.value = false
})

const buffer = reactive({draft: chat.draft})

function toggleHistory(): void {
  if (narrow.value) drawer.value = !drawer.value
  else {
    preferences.value.expanded = !preferences.value.expanded
    saveChats()
  }
}

function toggleTrace(): void {
  traceOpen.value = !traceOpen.value
}

async function newChat(): Promise<void> {
  drawer.value = false
  traceOpen.value = false
  returnTurnId.value = null
  launchingQuestion.value = null
  if (!current.value || turns.value.length || buffer.draft || current.value.title !== '新对话') {
    if (!initializing.value && !creating.value) await chat.createSession()
  }
  await nextTick()
  footer.value?.querySelector('textarea')?.focus({preventScroll: true})
}

// 点击“主控”返回首页时记录当前输入框坐标，驱动首页输入台逆向抬升归位；
// 乐观首轮占位与溯源栏均留待退场动画结束于 leaveChat 复位，避免离开前触发球体二次跳动或面板瞬隐。
function back(): void {
  drawer.value = false
  returnToHome(composerHost.value?.getBoundingClientRect())
  setControlSessionOpen(false)
  void router.replace(CONTROL_HOME_PATH)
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
  activeMounted = false
  visible.value = false
  drawer.value = false
  traceOpen.value = false
  launchingQuestion.value = null
  observer.disconnect()
  reduced.removeEventListener('change', settle)
  finish()
}
onDeactivated(leaveChat)
onBeforeUnmount(leaveChat)

// =============== 主控入口恢复状态 ===============
watch([initializing, activeSessionId], ([loading, id]) => {
  if (!loading) setControlSessionOpen(Boolean(id))
}, {immediate: true})

// =============== 主控 → 对话 因果组装编排 ===============
// 说明：
// 1. 共享输入台从主控精确坐标平滑直落底部（420ms 纯 GPU 平移，无横向挤压变形）。
// 2. 历史栏自左缘、顶栏按左/中/右分件、用户气泡自右下、AI 正文自左错峰拼装就位，
//    全程不位移 .orb-dock，保持宠物球落点测量 100% 精准。
async function enterChat(): Promise<void> {
  if (activeMounted) return
  activeMounted = true
  if (!initializing.value) setControlSessionOpen(Boolean(activeSessionId.value))
  if (shell.value) {
    narrow.value = shell.value.clientWidth < 880
    narrowTrace.value = shell.value.clientWidth < 940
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
      preferences.value.expanded = true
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

  const easeOut = 'cubic-bezier(0.22, 1, 0.36, 1)'
  const to = el.getBoundingClientRect()
  const dx = (from.left + from.width / 2) - (to.left + to.width / 2)
  const dy = from.top - to.top
  if (Math.hypot(dx, dy) > 2) {
    entryAnimations.push(el.animate([
      {transform: `translate3d(${dx}px, ${dy}px, 0)`},
      {transform: 'translate3d(0, 0, 0)'},
    ], {duration: 420, easing: easeOut}))
  }

  // 主控部件撤出后，对话工作台各分件按结构方位依次拼装合拢：历史栏自左、顶栏分左/中/右锁紧、正文分向呈现。
  if (expanded.value && historyRailRef.value) {
    entryAnimations.push(historyRailRef.value.animate([
      {opacity: 0, transform: 'translate3d(-52px, 0, 0)'},
      {opacity: 1, transform: 'translate3d(0, 0, 0)'},
    ], {duration: 310, delay: 105, easing: easeOut, fill: 'backwards'}))
  }

  if (toolbarWrapRef.value) {
    entryAnimations.push(toolbarWrapRef.value.animate([
      {opacity: 0, transform: 'translate3d(0, -20px, 0)'},
      {opacity: 1, transform: 'translate3d(0, 0, 0)'},
    ], {duration: 270, delay: 115, easing: easeOut, fill: 'backwards'}))

    const barLeft = toolbarWrapRef.value.querySelector<HTMLElement>('.bar-left')
    const barCenter = toolbarWrapRef.value.querySelector<HTMLElement>('.bar-center')
    const barRight = toolbarWrapRef.value.querySelector<HTMLElement>('.bar-right')
    if (barLeft) {
      entryAnimations.push(barLeft.animate([
        {opacity: 0, transform: 'translate3d(-32px, 0, 0)'},
        {opacity: 1, transform: 'translate3d(0, 0, 0)'},
      ], {duration: 270, delay: 145, easing: easeOut, fill: 'backwards'}))
    }
    if (barCenter) {
      entryAnimations.push(barCenter.animate([
        {opacity: 0, transform: 'translate3d(0, -16px, 0) scale(0.96)'},
        {opacity: 1, transform: 'translate3d(0, 0, 0) scale(1)'},
      ], {duration: 270, delay: 165, easing: easeOut, fill: 'backwards'}))
    }
    if (barRight) {
      entryAnimations.push(barRight.animate([
        {opacity: 0, transform: 'translate3d(36px, 0, 0)'},
        {opacity: 1, transform: 'translate3d(0, 0, 0)'},
      ], {duration: 270, delay: 145, easing: easeOut, fill: 'backwards'}))
    }
  }

  // 对话正文按因果方向组装：用户提问自右下方射入、AI 回复紧随球体落点自左微移舒展，绝不位移 .orb-dock。
  const userRows = messages.value?.querySelectorAll<HTMLElement>('.user-row')
  userRows?.forEach((node, idx) => {
    entryAnimations.push(node.animate([
      {opacity: 0, transform: 'translate3d(28px, 24px, 0) scale(0.97)'},
      {opacity: 1, transform: 'translate3d(0, 0, 0) scale(1)'},
    ], {duration: 310, delay: 165 + Math.min(idx, 3) * 28, easing: easeOut, fill: 'backwards'}))
  })
  const answers = messages.value?.querySelectorAll<HTMLElement>('.answer')
  answers?.forEach((node, idx) => {
    entryAnimations.push(node.animate([
      {opacity: 0, transform: 'translate3d(-18px, 12px, 0)'},
      {opacity: 1, transform: 'translate3d(0, 0, 0)'},
    ], {duration: 300, delay: 205 + Math.min(idx, 3) * 28, easing: easeOut, fill: 'backwards'}))
  })
  const emptyHints = messages.value?.querySelectorAll<HTMLElement>('.empty-name, .empty-prompt')
  emptyHints?.forEach((node, idx) => {
    entryAnimations.push(node.animate([
      {opacity: 0, transform: 'translate3d(0, 20px, 0)'},
      {opacity: 1, transform: 'translate3d(0, 0, 0)'},
    ], {duration: 280, delay: 170 + idx * 40, easing: easeOut, fill: 'backwards'}))
  })

  const edgeTicks = shell.value?.querySelector<HTMLElement>('.edge-ticks')
  if (edgeTicks) {
    entryAnimations.push(edgeTicks.animate([
      {opacity: 0, transform: 'translate3d(20px, 0, 0)'},
      {opacity: 1, transform: 'translate3d(0, 0, 0)'},
    ], {duration: 260, delay: 200, easing: easeOut, fill: 'backwards'}))
  }
}

onMounted(() => { void enterChat() })
onActivated(() => { void enterChat() })
</script>

<template>
  <!-- ~ 历史会话、主对话流与右侧溯源三段式工作区 -->
  <!-- * 说明：历史栏与溯源栏均为平滑按需收放，主阅读区保留最大留白与单行动态顶栏 -->
  <!-- * 交互：唯一悬浮球停靠当前高亮轮次，点击正文、刻度或溯源项即平滑移动过去 -->
  <section ref="shell" class="chat" aria-label="主控对话">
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
          :expanded="expanded"
          :busy="busy"
          :trace-open="traceOpen"
          :turn-count="turns.length"
          :active-turn-index="activeTurnIndex"
          :active-turn-title="activeTurnTitle"
          :show-turn-context="showTurnContext"
          @expand="toggleHistory"
          @back="back"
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

        <n-alert v-if="error" class="mb-2" type="error" closable @close="chat.clearError">{{ error }}</n-alert>
        <p v-else-if="anyRunning && !activeRunning" class="other-running">其他会话正在执行，请等待完成或切回该会话停止生成。</p>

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

.composer-host {
  will-change: transform;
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
// =============== 对话 ↔ 主控双向因果叠层过渡（非 scoped 确保关键帧名与全局选择器严格一致） ===============
// 说明：对话页退场返回主控时以绝对定位悬浮并透明化底板，顶栏上滑、历史栏左滑、溯源栏右滑、正文上飘渐隐，
//       输入框立即隐藏交棒给主控抬升的共享输入台；根节点采用确定性 animation 触发 animationend。
@media (prefers-reduced-motion: no-preference) {
  // 主控 → 对话：对话页入场立于 (0, 0)，不做整体缩放或位移以免干扰球体与输入台坐标。
  .app-route-viewport:has(.ds-page-fade-leave-active .control-scene) {
    .ds-page-fade-enter-active:has(.chat) {
      transition: opacity 220ms ease-out;
    }

    .ds-page-fade-enter-from:has(.chat) {
      opacity: 0.92;
    }
  }

  // 对话 → 主控：对话工作台向四周拆解撤出（顶栏按左/中/右三向飞散、历史栏向左、溯源栏向右、正文上飘）。
  .app-route-viewport:has(.ds-page-fade-enter-active .control-scene) {
    .ds-page-fade-leave-active:has(.chat) {
      position: absolute;
      inset: 0;
      z-index: 3;
      display: block;
      pointer-events: none;
      transition: none;
      animation: ds-ctrl-chat-leave-hold 300ms linear forwards;
    }

    .ds-page-fade-leave-active .chat {
      background: transparent !important;

      .composer-host,
      .return-pill {
        visibility: hidden !important;
      }

      .chat-toolbar {
        animation: ds-ctrl-chat-bar-fade 180ms ease-out forwards;

        .bar-left {
          animation: ds-ctrl-chat-bar-left 195ms cubic-bezier(0.32, 0, 0.67, 0) forwards;
        }

        .bar-center {
          animation: ds-ctrl-chat-fly-up 185ms cubic-bezier(0.32, 0, 0.67, 0) forwards;
        }

        .bar-right {
          animation: ds-ctrl-chat-bar-right 195ms cubic-bezier(0.32, 0, 0.67, 0) forwards;
        }
      }

      .history-rail {
        animation: ds-ctrl-chat-fly-left 220ms cubic-bezier(0.32, 0, 0.67, 0) forwards;
      }

      .trace-panel,
      .edge-ticks {
        animation: ds-ctrl-chat-fly-right 210ms cubic-bezier(0.32, 0, 0.67, 0) forwards;
      }

      .messages {
        animation: ds-ctrl-chat-drift-up 220ms cubic-bezier(0.32, 0, 0.67, 0) forwards;
      }
    }
  }

  .ds-page-animations-off .app-route-viewport .ds-page-fade-leave-active:has(.chat) {
    display: none !important;
    animation: none !important;
  }
}

@keyframes ds-ctrl-chat-leave-hold {
  0%, 92% {
    opacity: 1;
  }
  100% {
    opacity: 0;
  }
}

@keyframes ds-ctrl-chat-bar-fade {
  to {
    background-color: transparent;
    border-bottom-color: transparent;
    backdrop-filter: none;
  }
}

@keyframes ds-ctrl-chat-bar-left {
  to {
    opacity: 0;
    transform: translate3d(-52px, 0, 0);
  }
}

@keyframes ds-ctrl-chat-bar-right {
  to {
    opacity: 0;
    transform: translate3d(52px, 0, 0);
  }
}

@keyframes ds-ctrl-chat-fly-up {
  to {
    opacity: 0;
    transform: translate3d(0, -28px, 0);
  }
}

@keyframes ds-ctrl-chat-fly-left {
  to {
    opacity: 0;
    transform: translate3d(-72px, 0, 0);
  }
}

@keyframes ds-ctrl-chat-fly-right {
  to {
    opacity: 0;
    transform: translate3d(64px, 0, 0);
  }
}

@keyframes ds-ctrl-chat-drift-up {
  to {
    opacity: 0;
    transform: translate3d(0, -36px, 0) scale(0.985);
  }
}
</style>

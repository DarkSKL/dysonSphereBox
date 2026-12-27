<script setup lang="ts">
import {petOverlayVisible} from '../../../services/pet-overlay'
import ChatHistory from '../../../components/dysonSphere/control/chat-history.vue'
import ChatToolbar from '../../../components/dysonSphere/control/chat-toolbar.vue'
import {computed, nextTick, onActivated, onBeforeUnmount, onDeactivated, reactive, ref, watch} from 'vue'
import {useRouter} from 'vue-router'
import {useMessage} from 'naive-ui'
import {usePagePetDock} from '../../../composables/layout/usePetDock'
import {provideControlChat} from '../../../composables/useControlChat'
import {usePageAnimations} from '../../../composables/usePageAnimations'
import {useControlPet} from '../../../composables/useControlPet'
import {CONTROL_HOME_PATH, setControlSessionOpen} from '../../../services/control-navigation'
import {petState} from '../../../services/box-pet'
import Dialogue from '../../../components/dysonSphere/control/dialogue.vue'
import Composer from '../../../components/dysonSphere/control/composer.vue'

definePage({meta: {layout: 'main', title: '主控对话', keepAlive: true, fullBleed: true, pageTransition: 'fade'}})

// =============== 单栏会话 ===============
// 说明：缓存页仅维护输入和动效，离开后结束页面动效，后台会话继续执行。
const router = useRouter()
const {petDock} = usePagePetDock()
const footer = ref<HTMLElement>()
const shell = ref<HTMLElement>()
const toolbar = ref<InstanceType<typeof ChatToolbar>>()
const messages = ref<HTMLElement>()
const {wake, listen, show} = useControlPet()
const {chat, turns, current, preferences, saveChats} = provideControlChat()
const {activeRunning, anyRunning, sending, initializing, creating, error, activeSessionId} = chat
const waiting = computed(() => activeRunning.value || sending.value)
const visible = ref(false)
const partial = ref<string | null>(null)
const busy = computed(() => initializing.value || creating.value || anyRunning.value || waiting.value || partial.value !== null)
const reduced = window.matchMedia('(prefers-reduced-motion: reduce)')
let travel: Animation | undefined
const {pageAnimationsEnabled} = usePageAnimations()
let timer: number | undefined

function scrollToReply(): void {
  nextTick(() => {
    const el = messages.value
    if (el) el.scrollTop = el.scrollHeight
  })
}

function finish(): void {
  window.clearTimeout(timer)
  partial.value = null
  travel?.cancel()
  travel = undefined
  show(null)
}

// =============== 历史会话与响应式布局 ===============
// 说明：以实际工作区宽度决定固定栏或抽屉，避免受到外壳导航栏宽度变化的影响。
const narrow = ref(false)
const drawer = ref(false)
const expanded = computed(() => !narrow.value && preferences.value.expanded)
const observer = new ResizeObserver(([entry]) => {
  if (!entry.contentRect.width) return
  narrow.value = entry.contentRect.width < 880
  if (!narrow.value) drawer.value = false
})

// 草稿由会话标识隔离，切换会话时恢复各自未发送内容。
const buffer = reactive({draft: chat.draft})

function toggleHistory(): void {
  if (narrow.value) drawer.value = !drawer.value
  else {
    preferences.value.expanded = !preferences.value.expanded
    saveChats()
  }
}

// 原地创建草稿，已有空白且未输入时复用，避免连续点击堆积空记录。
async function newChat(): Promise<void> {
  drawer.value = false
  if (!current.value || turns.value.length || buffer.draft || current.value.title !== '新对话') {
    if (!initializing.value && !creating.value) await chat.createSession()
  }
  await nextTick()
  footer.value?.querySelector('textarea')?.focus({preventScroll: true})
}

// 只有明确点击主控才返回入口。
function back(): void {
  drawer.value = false
  setControlSessionOpen(false)
  void router.replace(CONTROL_HOME_PATH)
}

function select(id: string): void {
  drawer.value = false
  if (!initializing.value && !creating.value) void chat.selectSession(id)
}

function settings(): void {
  drawer.value = false
  toolbar.value?.settings()
}

// =============== 会话状态与宠物联动 ===============
// 说明：仅对当前可见会话新完成的真实回复做分段显示，切换会话时清理动画。
// 保存重试沿用会话授权，不自动发送，也不混入已有草稿。
const message = useMessage()
function retrySave(id: string): void {
  const request = '请重试保存已生成的蓝图（任务 ID：' + id + '）。'
  if (buffer.draft.trim() && buffer.draft !== request) message.info('请先处理输入框中的草稿，再重试保存。')
  else buffer.draft = request
  nextTick(() => footer.value?.querySelector('textarea')?.focus({preventScroll:true}))
}

function send(question: string): void {
  if (!busy.value) void chat.sendPrompt(question)
}

watch(activeSessionId, () => {
  finish()
  scrollToReply()
})
watch(turns, () => {
  const el = messages.value
  if (!el || el.scrollHeight - el.clientHeight - el.scrollTop < 64) scrollToReply()
})
watch([waiting, visible, activeSessionId], ([running, active, id], previous) => {
  if (!active) return
  if (running) {
    scrollToReply()
    return
  }
  if (!previous[0] || previous[2] !== id) return
  const turn = turns.value[turns.value.length - 1]
  if (turn?.hasError || error.value) return show(null)
  const reply = turn?.finalMessage?.content
  if (!reply || turn.status === 'canceled') return show(null)
  if (!pageAnimationsEnabled.value || reduced.matches || !preferences.value.stream) return complete()
  let count = 0
  function stream(text: string): void {
    const el = messages.value
    const following = el && el.scrollHeight - el.clientHeight - el.scrollTop < 48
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

// 关闭动效或切页时撤销尚未执行的片段，避免旧回复覆盖下一轮。
function settle(): void {
  finish()
  scrollToReply()
}
watch(pageAnimationsEnabled, enabled => { if (!enabled) settle() })
function leaveChat(): void {
  visible.value = false
  drawer.value = false
  observer.disconnect()
  reduced.removeEventListener('change', settle)
  finish()
}
onDeactivated(leaveChat)
onBeforeUnmount(leaveChat)

// =============== 主控入口恢复状态 ===============
// 说明：当前选中会话变化时同步主控入口目标；离开会话页时保留已打开状态供再次进入恢复。
watch([initializing, activeSessionId], ([loading, id]) => {
  if (!loading) setControlSessionOpen(Boolean(id))
}, {immediate: true})

// =============== 首轮过渡 ===============
// 说明：缓存恢复时只消费一次入口坐标，没有记录时直接显示空白会话。
onActivated(async () => {
  if (!initializing.value) setControlSessionOpen(Boolean(activeSessionId.value))
  if (shell.value) {
    narrow.value = shell.value.clientWidth < 880
    observer.observe(shell.value)
  }
  visible.value = true
  reduced.addEventListener('change', settle)
  await nextTick()
  const from = chat.origin.value
  if (!from) return
  const el = footer.value
  if (!el?.isConnected) return
  el.querySelector('textarea')?.focus({preventScroll: true})
  if (reduced.matches || !pageAnimationsEnabled.value) return
  const to = el.getBoundingClientRect()
  travel = el.animate([
    {transform: `translate(${from.x - to.x}px, ${from.y - to.y}px) scaleX(${from.width / to.width})`},
    {transform: 'none'},
  ], {duration: 900, easing: 'cubic-bezier(.35,0,.16,1)'})
})
</script>

<template>
  <!-- ~ 历史会话与主区域 -->
  <!-- * 说明：宽窗口可固定历史栏，窄窗口按需覆盖正文 -->
  <!-- * 交互：切换会话保留各自草稿，原地新建空白会话 -->
  <!-- * 依赖：工作区宽度、会话偏好与当前记录 -->
  <!-- * 边界：删除最后一项时显示空白会话 -->
  <section ref="shell" class="chat" aria-label="主控对话">
    <ChatHistory :busy="busy" v-if="expanded" class="fixed-history" @select="select" @close="toggleHistory"
      @create="newChat" @settings="settings" />
    <n-drawer v-if="narrow && shell" v-model:show="drawer" :to="shell" placement="left" :width="246"
      :auto-focus="false" :block-scroll="false">
      <ChatHistory :busy="busy" @select="select" @close="toggleHistory" @create="newChat" @settings="settings" />
    </n-drawer>
    <div class="conversation">
      <ChatToolbar ref="toolbar" :expanded="expanded" :busy="busy" @expand="toggleHistory"
        @back="back" @create="newChat" />
      <!-- ~ 会话消息 -->
      <!-- * 说明：按轮次显示问题、工具调用及回复 -->
      <!-- * 交互：底部输入框持续可用，等待时禁止重复提交 -->
      <!-- * 依赖：共享助手会话和任务状态 -->
      <!-- * 边界：操作由后端按权限执行 -->
      <div ref="messages" class="messages" role="log" aria-label="对话记录">
        <Dialogue v-slot="{avatar}" :waiting="waiting" :partial="partial" @retry="retrySave">
          <div ref="petDock" class="orb size-10 shrink-0" :data-state="petState">
            <img v-if="petOverlayVisible" class="absolute inset-0 size-full" :src="avatar" alt="AI" />
          </div>
        </Dialogue>
      </div>
      <footer ref="footer">
        <n-alert v-if="error" type="error" closable @close="chat.clearError">{{ error }}</n-alert>
        <p v-else-if="anyRunning && !activeRunning" class="text-sm">其他会话正在执行，请等待完成或切回该会话停止生成。</p>
        <Composer :key="activeSessionId" :buffer="buffer" :running="activeRunning"
          :busy="busy" :initial="!turns.length" @focus="wake" @typing="!busy && listen()"
          @stop="chat.stopRun" @send="send" />
      </footer>
    </div>
  </section>
</template>

<style scoped lang="scss">
.chat {
  --control-highlight: var(--ds-info);
  position: absolute;
  inset: 0;
  display: flex;
  overflow: hidden;
  background: color-mix(in srgb, var(--ds-bg-shell) 82%, transparent);
  color: var(--ds-text-primary);
  container-type: size;
}
.fixed-history { flex: 0 0 226px; min-width: 0; }
.conversation {
  flex: 1;
  min-width: 0;
  display: grid;
  grid-template-rows: auto minmax(0, 1fr) auto;
  container-type: size;
}
footer { width: min(780px, 92%); margin: 12px auto 24px; transform-origin: top left; }
.messages {
  padding: 32px max(4%, calc(50% - 390px)) 12px;
  overflow-y: auto;
  overscroll-behavior: contain;
  user-select: text;
  font-size: 15px;
  line-height: 1.8;
}
@container (max-height: 540px) {
  footer { margin-block: 6px; }
  .messages { padding-block: 12px; }
}
// 说明：光晕与轨道只装饰最新回复，不为历史头像启动额外时钟。
.orb { position: relative; }
.orb::before, .orb::after {
  position: absolute;
  inset: 0;
  border-radius: 50%;
  pointer-events: none;
}
.orb[data-state='working']::after {
  content: '';
  border: 1px solid var(--ds-border-default);
  border-top: 2px solid var(--control-highlight);
  border-right-color: var(--control-highlight);
  animation: orbit 1.1s linear infinite;
}
.orb[data-state='thinking']::before {
  content: '';
  background: conic-gradient(transparent 30%, var(--ds-brand), transparent 85%);
  filter: blur(5px);
  opacity: .55;
  animation: orbit 1.6s linear infinite;
}
@keyframes orbit { to { transform: rotate(1turn); } }
@media (prefers-reduced-motion: no-preference) {
  // 主控退场与会话入场重叠，输入框只由新页面绘制。
  :global(.app-route-viewport:has(.ds-page-fade-enter-active .chat) .ds-page-fade-leave-active:has(.control-scene)) {
    display: block;
    transition: opacity 620ms ease-out;
  }
  :global(.ds-page-fade-leave-to:has(.control-scene)) {
    opacity: 0;
  }
  :global(.ds-page-fade-leave-active .control-scene .composer) { visibility: hidden; }
  :global(.ds-page-fade-enter-active:has(> .app-route-scroll > .chat)) {
    transition: opacity 900ms cubic-bezier(.25,.55,.2,1);
  }
  :global(.ds-page-fade-enter-from:has(> .app-route-scroll > .chat)) { opacity: .18; }
  :global(.ds-page-fade-enter-active .chat .messages) { animation: reveal 850ms ease-out; }
}
@keyframes reveal {
  0%, 25% { opacity: 0; transform: translateY(16px); }
  100% { opacity: 1; transform: none; }
}
</style>

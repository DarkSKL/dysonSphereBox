<script setup lang="ts">
import GameAction from './game-action.vue'
import {useOrbAvatar} from '../../../composables/useOrbAvatar'
import {Check, ChevronDown, ChevronUp, CircleAlert, Copy, LoaderCircle} from '@lucide/vue'
import {computed, onActivated, reactive, ref, watch} from 'vue'
import {usePreloadedAvatar} from '../../../composables/usePreloadedAvatar'
import {accountIsAuthenticated, accountUser, resolveAvatarUrl} from '../../../services/system/account'
import {serverAddressReady, serverEffectiveAddress} from '../../../services/system/server'
import {useControlChat} from '../../../composables/useControlChat'
import {useRouter} from 'vue-router'
import {requestBlueprintLibrary} from '../../../services/dysonSphere/blueprint-navigation'
import MarkdownContent from '../../../pages/agent/MarkdownContent.vue'
import ExecutionLog from './execution-log.vue'
import ReplyResults from './reply-results.vue'
import JoinRoomTask from './join-room-task.vue'
import RoomTask from './room-task.vue'
import {examples} from './examples'
import {useRoomProjection} from '../../../composables/multiplayer/useMultiplayerState'
import {roomReceipt, taskInProgress, type AgentChatGroup} from '../../../composables/agent/chat-message-model'

function showProgress(turn: AgentChatGroup): boolean {
  return ![...turn.blueprints, ...turn.seedTasks].some(task => taskInProgress(task.status))
}

const props = defineProps<{
  waiting: boolean
  partial: string | null
  selectedTurnId: string
  launchingQuestion?: string | null
}>()

const emit = defineEmits<{
  retry: [id: string]
  select: [id: string]
}>()

const router = useRouter()
function openLibrary(): void {
  requestBlueprintLibrary()
  void router.push('/dysonSphere/environment')
}

const {preferences, turns, chat, game} = useControlChat()
const {actions: gameActions} = game

// =============== 联机任务 ===============
// 说明：同一房间多次进出仅保留最后一张实时卡片；激活时校准快照，平时由联机事件驱动。
const {state: roomState, restore} = useRoomProjection()
function joinReady(turn: AgentChatGroup): boolean {
  if (turn.userMessage?.content !== examples.join.question || turn.status !== 'done' || turn.running || turn.hasError ||
    !turn.finalMessage || turn.steps.some(step => step.isError)) return false
  const names = turn.steps.map(step => step.toolName)
  return names[names.length - 1] === 'get_multiplayer_state'
    && names.indexOf('get_multiplayer_state') < names.length - 1
    && names.includes('get_bepinex_status') && names.includes('list_installed_mods')
    && names.lastIndexOf('get_bepinex_status') > names.lastIndexOf('install_bepinex')
    && names.lastIndexOf('list_installed_mods') > names.lastIndexOf('install_mod')
}

const rooms = computed(() => {
  const latest = new Map<string, {turn: string; receipt: NonNullable<ReturnType<typeof roomReceipt>>}>()
  for (const turn of turns.value) {
    for (const step of turn.steps) {
      const receipt = roomReceipt(step)
      if (receipt) latest.set(receipt.id, {turn: turn.id, receipt})
    }
  }
  return [...latest.values()]
})

watch(() => rooms.value.map(item => item.receipt.id).join(','), ids => {
  if (ids) void restore()
})
onActivated(() => { if (rooms.value.length) void restore() })

// =============== 单一球体高亮停靠与首轮乐观占位 ===============
// 说明：整段长对话只保留唯一一颗悬浮球，不再为历史轮次绘制重复的静态黑球；
//       主控首条提问入场时若后端会话尚未就绪，先以乐观首轮占位，让悬浮球一步斜飞入位。
const syntheticLaunchTurn = computed<AgentChatGroup | null>(() => {
  const text = props.launchingQuestion?.trim()
  if (!text) return null
  return {
    id: '__launching__',
    userMessage: {
      id: '__launching_user__',
      groupId: '__launching__',
      role: 'user',
      content: text,
      status: 'done',
      isError: false,
      createdAt: Date.now(),
    },
    finalMessage: null,
    rounds: [],
    steps: [],
    taskEvents: [],
    quants: [],
    blueprints: [],
    seedTasks: [],
    status: 'running',
    statusLabel: '正在思考…',
    running: true,
    hasError: false,
    stepsHaveError: false,
    createdAt: Date.now(),
  }
})

const rows = computed<Array<AgentChatGroup | null>>(() => {
  if (syntheticLaunchTurn.value) return [syntheticLaunchTurn.value]
  return turns.value.length ? turns.value : [null]
})

const activeTurnId = computed(() => {
  if (syntheticLaunchTurn.value) return '__launching__'
  if (!turns.value.length) return ''
  if (props.selectedTurnId && turns.value.some(t => t.id === props.selectedTurnId)) return props.selectedTurnId
  return turns.value[turns.value.length - 1].id
})

const source = computed(() => accountIsAuthenticated.value && accountUser.value?.headerImg
  ? resolveAvatarUrl(accountUser.value.headerImg, serverEffectiveAddress.value, serverAddressReady.value)
  : '')
const {displayedUrl, handleRenderError} = usePreloadedAvatar(source, {identity: () => accountUser.value?.ID})
const orbAvatar = useOrbAvatar()

// 任务卡片包含入房表单、实时房间与蓝图/量化/种子任务结果。
function hasTaskCards(turn: AgentChatGroup, index: number): boolean {
  return (index === rows.value.length - 1 && joinReady(turn))
    || rooms.value.some(room => room.turn === turn.id)
    || turn.blueprints.length > 0
    || turn.quants.length > 0
    || turn.seedTasks.length > 0
}

// =============== 悬停微操作（置于回复底部，零遮挡气泡） ===============
const foldedIds = reactive(new Set<string>())
const copiedId = ref<string | null>(null)
let copyTimer: number | undefined

watch(() => chat.activeSessionId.value, () => {
  foldedIds.clear()
  copiedId.value = null
})

function toggleFold(id: string): void {
  if (foldedIds.has(id)) foldedIds.delete(id)
  else foldedIds.add(id)
}

async function copyReply(turn: AgentChatGroup): Promise<void> {
  const text = turn.finalMessage?.content?.trim()
  if (!text) return
  try {
    await navigator.clipboard.writeText(text)
    copiedId.value = turn.id
    window.clearTimeout(copyTimer)
    copyTimer = window.setTimeout(() => { copiedId.value = null }, 1500)
  } catch {
    // 剪贴板写入失败时静默忽略，不打断阅读流。
  }
}

// 点击正文空白区域可高亮选中该轮并召唤唯一悬浮球，避免干扰划词复制或按钮交互。
function handleTurnClick(event: MouseEvent, turn: AgentChatGroup | null): void {
  if (!turn || turn.id === '__launching__' || turn.id === activeTurnId.value) return
  if (window.getSelection()?.toString()) return
  const target = event.target as HTMLElement | null
  if (target?.closest('a, button, input, textarea, summary, details, .sticky-tasks')) return
  emit('select', turn.id)
}
</script>

<template>
  <!-- ~ 极简无框连续对话流 -->
  <!-- * 说明：去除每轮嵌套方框与重复静态球头，左侧以极细导轨衔接轮次微点，唯一悬浮球停靠当前高亮轮次 -->
  <!-- * 交互：点击任意轮次切换高亮并移动唯一悬浮球；回复下方悬停轻显复制与折叠操作，绝不遮挡气泡 -->
  <div class="dialogue-flow" :class="{'has-rail': rows.length > 1}">
    <article
      v-for="(turn, i) in rows"
      :key="turn ? turn.id : 'empty'"
      class="turn-item"
      :data-turn-id="turn?.id"
      :class="{
        'is-selected': !turn || turn.id === activeTurnId,
        'is-folded': !!turn && foldedIds.has(turn.id),
        'has-deliverable': !!turn && hasTaskCards(turn, i),
        'has-error': !!turn && (turn.hasError || turn.stepsHaveError),
      }"
      @click="handleTurnClick($event, turn)"
    >
      <div v-if="turn?.userMessage" class="user-row">
        <details v-if="[examples.multiplayer.question, examples.join.question].includes(turn.userMessage.content)" class="question">
          <summary>{{ turn.userMessage.content.split('\n')[0] }}</summary>
          <p>{{ turn.userMessage.content.slice(turn.userMessage.content.indexOf('\n')).trim() }}</p>
        </details>
        <p v-else class="question">{{ turn.userMessage.content }}</p>
        <img class="user-avatar" :src="displayedUrl" alt="我" @error="handleRenderError" />
      </div>

      <button
        v-if="turn && foldedIds.has(turn.id)"
        type="button"
        class="folded-hint"
        @click.stop="toggleFold(turn.id)"
      >
        已收起本轮回复{{ hasTaskCards(turn, i) ? '（含任务/产物卡）' : '' }} · 点击展开
      </button>

      <div v-else class="assistant-row" :class="{empty: !turn}" :aria-label="turn ? 'AI 回复' : '新对话'">
        <!-- 唯一悬浮球槽位：只有当前高亮轮（或空白首屏）承载插槽，其余轮次仅留轨道微点 -->
        <div
          v-if="!turn || turn.id === activeTurnId"
          class="orb-anchor"
          :class="{'is-empty-orb': !turn}"
        >
          <slot :avatar="orbAvatar" :owner="turn ? turn.id : 'empty'" />
        </div>
        <button
          v-else
          type="button"
          class="orb-rail-node"
          :title="`高亮第 ${i + 1} 轮并将助手球移至此处`"
          :aria-label="`高亮第 ${i + 1} 轮`"
          @click.stop="emit('select', turn.id)"
        >
          <span class="rail-dot" aria-hidden="true" />
        </button>

        <strong v-if="!turn" class="empty-name">{{ preferences.assistant.trim() || 'AI 助手' }}</strong>
        <p v-if="!turn" class="empty-prompt">{{ preferences.name.trim() || '工程师' }}，想聊点什么？</p>

        <div v-else :key="turn.id" class="answer">
          <div v-if="(turn.running || (waiting && i === rows.length - 1)) && showProgress(turn)" class="tool-log" role="status">
            <LoaderCircle class="spinner" :size="14" />{{ turn.running ? turn.statusLabel : '正在思考…' }}
          </div>
          <div v-else-if="turn.status === 'canceled'" class="tool-log">已取消</div>
          <div v-else-if="turn.status === 'error' && !turn.finalMessage?.content && !turn.blueprints.length && !turn.seedTasks.length" class="tool-log failed">
            <CircleAlert :size="14" />{{ turn.taskEvents.find(e => e.isError)?.errorMessage || '执行失败，请检查任务条件后重试' }}
          </div>
          <ExecutionLog v-if="preferences.toolLog && (turn.rounds.length || turn.taskEvents.length)" :turn="turn" />
          <!-- ~ 真实审批卡片与模型文本分离，按原请求组归位 -->
          <GameAction v-for="action in gameActions.filter(row => row.groupId === turn.id)" :key="action.id" :row="action" />
          <div v-if="hasTaskCards(turn, i)" class="sticky-tasks">
            <JoinRoomTask v-if="i === rows.length - 1 && joinReady(turn)" :key="turn.id" />
            <RoomTask
              v-for="item in rooms.filter(room => room.turn === turn.id)"
              :key="item.receipt.id"
              :receipt="item.receipt"
              :state="roomState"
            />
            <ReplyResults
              :turn="turn"
              @refresh="chat.refreshTask"
              @seed="chat.refreshSeedTask"
              @library="openLibrary"
              @retry="emit('retry', $event)"
            />
          </div>
          <details
            v-if="turn.finalMessage?.reasoningContent?.trim()"
            class="reasoning-block"
            :open="turn.running && !turn.finalMessage?.content"
          >
            <summary class="reasoning-summary">
              <span>{{ turn.running && !turn.finalMessage?.content ? '正在深度思考…' : '思考过程' }}</span>
            </summary>
            <p class="reasoning-body">{{ turn.finalMessage.reasoningContent }}</p>
          </details>
          <MarkdownContent
            v-if="turn.finalMessage?.content"
            :class="{failed: turn.finalMessage.isError || turn.finalMessage.status === 'error'}"
            :content="i === rows.length - 1 && partial !== null ? partial : turn.finalMessage.content"
          />

          <!-- 回复底部轻操作：平时隐身，悬停本轮时淡现，绝不遮挡用户气泡 -->
          <div v-if="turn.id !== '__launching__' && (turn.finalMessage?.content || (turns.length > 1 && i < rows.length - 1))" class="answer-ops">
            <button
              v-if="turn.finalMessage?.content"
              type="button"
              class="turn-op-btn"
              :class="{'is-copied': copiedId === turn.id}"
              :title="copiedId === turn.id ? '已复制' : '复制本轮回复'"
              @click.stop="copyReply(turn)"
            >
              <span class="op-swap" :key="copiedId === turn.id ? 'ok' : 'copy'">
                <Check v-if="copiedId === turn.id" :size="12" />
                <Copy v-else :size="12" />
                <span>{{ copiedId === turn.id ? '已复制' : '复制' }}</span>
              </span>
            </button>
            <button
              v-if="turns.length > 1 && i < rows.length - 1"
              type="button"
              class="turn-op-btn"
              :title="foldedIds.has(turn.id) ? '展开回答' : '收起回答'"
              @click.stop="toggleFold(turn.id)"
            >
              <ChevronDown v-if="foldedIds.has(turn.id)" :size="12" />
              <ChevronUp v-else :size="12" />
              <span>{{ foldedIds.has(turn.id) ? '展开' : '收起' }}</span>
            </button>
          </div>
        </div>
      </div>
    </article>
  </div>
</template>

<style scoped lang="scss">
.dialogue-flow {
  position: relative;
  display: flex;
  flex-direction: column;
  gap: 30px;
}

// 仅在多轮对话时显示左侧极细纵向导轨，从首轮球体中心连至末轮，避免单轮对话上方多出孤立竖线。
.dialogue-flow.has-rail::before {
  content: '';
  position: absolute;
  left: 17px;
  top: 74px;
  bottom: 24px;
  width: 1px;
  background: var(--ds-border-subtle);
  pointer-events: none;
}

.turn-item {
  position: relative;
  border-radius: 6px;
  transition: opacity 180ms ease-out;
}

.answer-ops {
  display: flex;
  align-items: center;
  gap: 6px;
  margin-top: 8px;
  opacity: 0;
  pointer-events: none;
  transition: opacity 150ms ease-out;
}

.turn-item:hover .answer-ops,
.turn-item:focus-within .answer-ops {
  opacity: 1;
  pointer-events: auto;
}

.turn-op-btn {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 24px;
  padding: 0 7px;
  border: 1px solid transparent;
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-muted);
  font-size: 11.5px;
  cursor: pointer;
  transition: color 140ms ease-out, border-color 140ms ease-out, background-color 140ms ease-out, transform 100ms ease-out;

  &:hover {
    color: var(--ds-text-primary);
    background: var(--ds-hover-bg);
    border-color: var(--ds-border-subtle);
  }

  &:active {
    transform: scale(0.95);
  }

  &.is-copied {
    color: var(--ds-success);
  }
}

.op-swap {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  animation: op-blur-in 160ms ease-out;
}

@keyframes op-blur-in {
  from {
    opacity: 0.3;
    filter: blur(1.5px);
    transform: scale(0.94);
  }
  to {
    opacity: 1;
    filter: none;
    transform: none;
  }
}

.user-row,
.assistant-row {
  display: flex;
  align-items: flex-start;
  gap: 12px;
}

.assistant-row.empty {
  flex-direction: column;
  align-items: center;
  justify-content: center;
  min-height: 46cqh;
  color: var(--ds-text-secondary);
  font-size: 15px;
  gap: 8px;
}

.empty-name {
  margin-top: 6px;
  font-size: 16px;
  color: var(--ds-text-primary);
}

.empty-prompt {
  color: var(--ds-text-secondary);
}

.orb-anchor {
  position: relative;
  z-index: 1;
  flex: none;
  width: 36px;
  height: 36px;
}

.orb-anchor.is-empty-orb {
  width: 78px;
  height: 78px;
}

.orb-rail-node {
  position: relative;
  z-index: 1;
  flex: none;
  width: 36px;
  height: 36px;
  padding: 0;
  border: none;
  background: transparent;
  display: grid;
  place-items: center;
  cursor: pointer;
}

.rail-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: var(--ds-border-strong);
  transition: transform 160ms cubic-bezier(0.22, 1, 0.36, 1), background-color 140ms ease-out;
}

.turn-item.has-deliverable .rail-dot {
  width: 7px;
  height: 7px;
  background: var(--ds-warning);
}

.turn-item.has-error .rail-dot {
  width: 7px;
  height: 7px;
  background: var(--ds-error);
}

.turn-item:hover .rail-dot,
.orb-rail-node:focus-visible .rail-dot {
  transform: scale(1.45);
  background: var(--ds-brand);
}

.user-row {
  justify-content: flex-end;
  margin-bottom: 16px;
}

.user-avatar {
  flex: none;
  width: 32px;
  height: 32px;
  margin-top: 3px;
  object-fit: cover;
  border-radius: 50%;
  border: 1px solid var(--ds-border-subtle);
}

.answer {
  flex: 1;
  min-width: 0;
  padding-top: 5px;
  transition: color 160ms ease-out;
}

.turn-item:not(.is-selected) .question {
  opacity: 0.84;
}

.turn-item:hover .question,
.turn-item.is-selected .question {
  opacity: 1;
}

// 仅关键产物卡保留克制的建筑细边框，在无框长对话中形成清晰视觉锚点。
.sticky-tasks {
  margin-bottom: 10px;
  padding: 8px 12px;
  border: 1px solid var(--ds-border-default);
  border-radius: 4px;
  background: var(--ds-bg-panel);
  box-sizing: border-box;
  transition: border-color 160ms ease-out;
}

.turn-item.is-selected .sticky-tasks {
  border-color: var(--ds-border-strong);
}

.folded-hint {
  display: inline-flex;
  align-items: center;
  margin-left: 48px;
  padding: 4px 10px;
  border: 1px dashed var(--ds-border-default);
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-muted);
  font-size: 12px;
  cursor: pointer;
  transition: color 140ms ease-out, border-color 140ms ease-out;

  &:hover {
    color: var(--ds-text-primary);
    border-color: var(--ds-border-strong);
  }
}

p {
  margin: 0;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}

.question {
  width: fit-content;
  max-width: min(78%, 680px);
  min-width: 0;
  padding: 7px 14px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 12px 3px 12px 12px;
  background: var(--ds-active-bg);
  transition: opacity 160ms ease-out;
}

.question summary {
  cursor: pointer;
}

.question summary + p {
  margin-top: 8px;
  font-size: 13px;
  color: var(--ds-text-secondary);
}

.turn-item:last-child .answer {
  animation: reply-in 260ms cubic-bezier(0.22, 1, 0.36, 1) both;
}

.tool-log {
  display: flex;
  align-items: center;
  gap: 6px;
  margin-bottom: 8px;
  color: var(--ds-text-secondary);
  font-size: 13px;
  overflow-wrap: anywhere;
}

.answer :deep(.markdown-body) {
  font-size: 15px;
  line-height: 1.8;
}

.reasoning-block {
  margin-bottom: 10px;
  padding: 6px 10px;
  border: 1px solid var(--ds-border-subtle);
  border-left: 2px solid var(--ds-border-strong);
  border-radius: 4px;
  background: var(--ds-bg-panel);
  font-size: 12.5px;
  color: var(--ds-text-secondary);
}

.reasoning-summary {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  color: var(--ds-text-muted);
  font-size: 12px;
  font-weight: 600;
  cursor: pointer;
  user-select: none;

  &:hover {
    color: var(--ds-text-primary);
  }
}

.reasoning-body {
  margin-top: 6px;
  line-height: 1.65;
  color: var(--ds-text-secondary);
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}

.answer :deep(.markdown-body.failed),
.tool-log.failed,
.tool-log.failed > svg {
  color: var(--ds-error);
}

.tool-log .spinner {
  color: var(--ds-brand);
  animation: spin 0.9s linear infinite;
}

@keyframes spin {
  to {
    transform: rotate(1turn);
  }
}

@keyframes reply-in {
  from {
    opacity: 0;
    transform: translateY(6px);
  }
}

:global(.ds-page-animations-off .dialogue-flow *) {
  animation: none !important;
  transition: none !important;
}

@media (prefers-reduced-motion: reduce) {
  .dialogue-flow * {
    animation: none !important;
    transition: none !important;
  }
}
</style>

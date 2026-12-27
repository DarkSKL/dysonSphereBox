<script setup lang="ts">
import {useOrbAvatar} from '../../../composables/useOrbAvatar'
import {LoaderCircle, CircleAlert} from '@lucide/vue'
import {computed, onActivated, watch} from 'vue'
import {usePreloadedAvatar} from '../../../composables/usePreloadedAvatar'
import {accountIsAuthenticated, accountUser, resolveAvatarUrl} from '../../../services/system/account'
import {serverAddressReady, serverEffectiveAddress} from '../../../services/system/server'
import {useControlChat} from '../../../composables/useControlChat'
import {useRouter} from 'vue-router'
import {requestBlueprintLibrary} from '../../../services/dysonSphere/blueprint-navigation'
import MarkdownContent from '../../../pages/agent/MarkdownContent.vue'
import ExecutionLog from './execution-log.vue'
import ReplyResults from './reply-results.vue'
import RoomTask from './room-task.vue'
import {examples} from './examples'
import {useRoomProjection} from '../../../composables/multiplayer/useMultiplayerState'
import {roomReceipt, taskInProgress, type AgentChatGroup} from '../../../composables/agent/chat-message-model'

function showProgress(turn: AgentChatGroup): boolean {
  return ![...turn.blueprints, ...turn.seedTasks].some(task => taskInProgress(task.status))
}
const emit = defineEmits<{retry:[id:string]}>()
const router = useRouter()
function openLibrary() {
  requestBlueprintLibrary()
  void router.push('/dysonSphere/environment')
}

const {preferences, turns, chat} = useControlChat()

// =============== 联机任务 ===============
// 同一房间多次进出仅保留最后一张实时卡片；激活时校准快照，平时由联机事件驱动。
const {state: roomState, restore} = useRoomProjection()
const rooms = computed(() => {
  const latest = new Map<string, {turn:string; receipt:NonNullable<ReturnType<typeof roomReceipt>>}>()
  for (const turn of turns.value) {
    for (const step of turn.steps) {
      const receipt = roomReceipt(step)
      if (receipt) latest.set(receipt.id, {turn:turn.id, receipt})
    }
  }
  return [...latest.values()]
})
watch(() => rooms.value.map(item => item.receipt.id).join(','), ids => {
  if (ids) void restore()
})
onActivated(() => { if (rooms.value.length) void restore() })

// =============== 会话消息 ===============
// 说明：仅最后一轮显示等待状态，滚动位置由外层会话页管理。
defineProps<{waiting: boolean; partial: string | null}>()

// =============== 会话头像 ===============
// 说明：用户头像沿用侧栏的预加载及默认图。历史回复共享一张当前主题下的小球静帧。
// 空白页也保留同一个末轮节点，首次发送时小球无需脱离停靠点。
const rows = computed(() => turns.value.length ? turns.value : [null])
const source = computed(() => accountIsAuthenticated.value && accountUser.value?.headerImg
  ? resolveAvatarUrl(accountUser.value.headerImg, serverEffectiveAddress.value, serverAddressReady.value)
  : '')
const {displayedUrl, handleRenderError} = usePreloadedAvatar(source, {identity: () => accountUser.value?.ID})
const orbAvatar = useOrbAvatar()
</script>

<template>
  <!-- ~ 对话轮次 -->
  <!-- * 说明：按顺序呈现用户问题和助手回答 -->
  <!-- * 交互：展示后台任务进度和最终回复 -->
  <!-- * 依赖：共享会话与父级等待状态 -->
  <!-- * 边界：仅展示后端返回的工具记录 -->
  <!-- * 依赖：最新一轮使用固定键，追加消息时保留插槽中的唯一交互小球 -->
  <article v-for="(turn, i) in rows" :key="i === rows.length - 1 ? 'latest' : i">
    <div v-if="turn?.userMessage" class="user-row">
      <!-- 长快捷指令默认显示操作范围，展开可核对实际发送的完整步骤。 -->
      <details v-if="turn.userMessage.content === examples.multiplayer.question" class="question">
        <summary>{{ examples.multiplayer.summary }}</summary>
        <p>{{ turn.userMessage.content.slice(examples.multiplayer.summary.length).trim() }}</p>
      </details>
      <p v-else class="question">{{ turn.userMessage.content }}</p>
      <img class="user-avatar" :src="displayedUrl" alt="我" @error="handleRenderError" />
    </div>
    <div class="assistant-row" :class="{empty: !turn}" :aria-label="turn ? 'AI 回复' : '新对话'">
      <slot v-if="i === rows.length - 1" :avatar="orbAvatar" />
      <img v-else class="size-10 shrink-0" :src="orbAvatar" alt="AI" />
      <strong v-if="!turn">{{ preferences.assistant.trim() || 'AI 助手' }}</strong>
      <p v-if="!turn">{{ preferences.name.trim() || '工程师' }}，想聊点什么？</p>
      <div v-else :key="turn.id" class="answer">
        <!-- 活跃任务自行显示进度，普通工具只占一行。最终回复始终在附件之前。 -->
        <div v-if="(turn.running || (waiting && i === rows.length - 1)) && showProgress(turn)" class="tool-log" role="status">
          <LoaderCircle class="spinner" :size="14" />{{ turn.running ? turn.statusLabel : '正在思考…' }}
        </div>
        <div v-else-if="turn.status === 'canceled'" class="tool-log">已取消</div>
        <div v-else-if="turn.status === 'error' && !turn.finalMessage?.content && !turn.blueprints.length && !turn.seedTasks.length" class="tool-log failed">
          <CircleAlert :size="14" />{{ turn.taskEvents.find(e => e.isError)?.errorMessage || '执行失败，请检查任务条件后重试' }}
        </div>
        <MarkdownContent v-if="turn.finalMessage?.content"
          :class="{failed:turn.finalMessage.isError || turn.finalMessage.status === 'error'}"
          :content="i === rows.length - 1 && partial !== null ? partial : turn.finalMessage.content" />
        <RoomTask v-for="item in rooms.filter(room => room.turn === turn.id)" :key="item.receipt.id"
          :receipt="item.receipt" :state="roomState" />
        <ReplyResults :turn="turn" @refresh="chat.refreshTask" @seed="chat.refreshSeedTask"
          @library="openLibrary" @retry="emit('retry',$event)" />
        <ExecutionLog v-if="preferences.toolLog && (turn.rounds.length || turn.taskEvents.length)" :turn="turn" />
      </div>
    </div>
  </article>
</template>

<style scoped lang="scss">
.user-row, .assistant-row { display: flex; align-items: flex-start; gap: 10px; }
.assistant-row.empty {
  flex-direction: column;
  align-items: center;
  justify-content: center;
  min-height: 48cqh;
  color: var(--ds-text-secondary);
  font-size: 16px;
}
.empty :deep(.orb) { width: 76px; height: 76px; }
.user-row { justify-content: flex-end; margin-bottom: 20px; }
.user-avatar {
  flex: none;
  width: 34px;
  height: 34px;
  margin-top: 4px;
  object-fit: cover;
  border-radius: 50%;
  border: 1px solid var(--ds-border-subtle);
}
.answer { flex: 1; min-width: 0; padding-top: 7px; }
article + article { margin-top: 28px; }
p { margin: 0; white-space: pre-wrap; overflow-wrap: anywhere; }
.question {
  width: fit-content;
  max-width: 80%;
  min-width: 0;
  padding: 7px 15px;
  border: 1px solid var(--ds-border-default);
  border-radius: 16px 4px 16px 16px;
  background: var(--ds-active-bg);
}
.question summary { cursor:pointer; }
.question summary + p { margin-top:8px; font-size:13px; color:var(--ds-text-secondary); }
article:last-child .answer { animation: reply-in .4s ease-out both; }

.tool-log { display: flex; align-items: center; gap: 6px; margin-bottom: 8px; color: var(--ds-text-secondary); font-size: 13px; overflow-wrap:anywhere; }

.answer :deep(.markdown-body) { font-size: 15px; line-height: 1.8; }
.answer :deep(.markdown-body.failed), .tool-log.failed, .tool-log.failed > svg { color: var(--ds-error); }
.tool-log .spinner { color: var(--ds-brand); animation: spin .9s linear infinite; }
@keyframes spin { to { transform: rotate(1turn); } }
@keyframes reply-in { from { opacity: 0; transform: translateY(6px); } }
:global(.ds-page-animations-off .messages *) { animation: none !important; }
@media (prefers-reduced-motion: reduce) {
  article .assistant-row * { animation: none !important; }
}
</style>

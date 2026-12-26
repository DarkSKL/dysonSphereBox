<script setup lang="ts">
import {LoaderCircle, CircleAlert} from '@lucide/vue'
import {computed} from 'vue'
import {usePreloadedAvatar} from '../../../composables/usePreloadedAvatar'
import {useThemeMode} from '../../../composables/useThemeMode'
import {accountIsAuthenticated, accountUser, resolveAvatarUrl} from '../../../services/system/account'
import {serverAddressReady, serverEffectiveAddress} from '../../../services/system/server'
import {createRenderer} from '../../../pet/renderer/renderer'
import {Timeline} from '../../../pet/renderer/timeline'
import {useControlChat} from '../../../composables/useControlChat'
import {useRouter} from 'vue-router'
import {requestBlueprintLibrary} from '../../../services/dysonSphere/blueprint-navigation'
import MarkdownContent from '../../../pages/agent/MarkdownContent.vue'
import ExecutionStepsCollapse from '../../agent/ExecutionStepsCollapse.vue'
import TaskEventLine from '../../agent/TaskEventLine.vue'
import QuantSummaryCard from '../../agent/QuantSummaryCard.vue'
import BlueprintDeliveryCard from '../../agent/BlueprintDeliveryCard.vue'
import SeedTaskCard from '../../agent/SeedTaskCard.vue'

const router = useRouter()
function openLibrary() {
  requestBlueprintLibrary()
  void router.push('/dysonSphere/environment')
}

const {preferences, turns, chat} = useControlChat()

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
const {themeMode} = useThemeMode()
const orbAvatar = computed(() => {
  const canvas = document.createElement('canvas')
  canvas.width = canvas.height = 96
  createRenderer(canvas, false)(new Timeline(false).frame(true), {
    theme: themeMode.value, shape: 'auto', outline: false, excitation: 0, backingScale: 1,
  })
  return canvas.toDataURL()
})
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
      <p class="question">{{ turn.userMessage.content }}</p>
      <img class="user-avatar" :src="displayedUrl" alt="我" @error="handleRenderError" />
    </div>
    <div class="assistant-row" :class="{empty: !turn}" :aria-label="turn ? 'AI 回复' : '新对话'">
      <slot v-if="i === rows.length - 1" />
      <img v-else class="size-10 shrink-0" :src="orbAvatar" alt="AI" />
      <strong v-if="!turn">{{ preferences.assistant.trim() || 'AI 助手' }}</strong>
      <p v-if="!turn">{{ preferences.name.trim() || '工程师' }}，想聊点什么？</p>
      <div v-else class="answer">
        <div v-if="turn.running || (waiting && i === rows.length - 1)" class="tool-log">
          <LoaderCircle class="spinner" :size="14" />{{ turn.running ? turn.statusLabel : '正在思考…' }}
        </div>
        <div v-else-if="turn.hasError || turn.status === 'canceled'" class="tool-log failed">
          <CircleAlert :size="14" />{{ turn.statusLabel }}
        </div>
        <template v-if="preferences.toolLog">
          <TaskEventLine v-for="event in turn.taskEvents" :key="event.messageId" :event="event" />
          <ExecutionStepsCollapse v-if="turn.rounds.length" :rounds="turn.rounds" :running="turn.running" :has-error="turn.stepsHaveError" />
        </template>
        <QuantSummaryCard v-for="(summary, j) in turn.quants" :key="j" :summary="summary" />
        <BlueprintDeliveryCard v-for="item in turn.blueprints" :key="item.taskId" :delivery="item"
          @refresh="chat.refreshTask" @open-library="openLibrary" />
        <SeedTaskCard v-for="item in turn.seedTasks" :key="item.taskId" :delivery="item" @refresh="chat.refreshSeedTask" />
        <p v-if="i === rows.length - 1 && partial !== null">{{ partial }}</p>
        <MarkdownContent v-else-if="turn.finalMessage?.content" :content="turn.finalMessage.content" />
      </div>
    </div>
  </article>
</template>

<style scoped lang="scss">
.tool-log { display: flex; align-items: center; }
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
.assistant-row > .tool-log, .answer { min-width: 0; padding-top: 7px; }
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
article:last-child .answer { animation: reply-in .4s ease-out both; }

.tool-log { gap: 6px; margin-bottom: 8px; color: var(--ds-text-secondary); font-size: 13px; }
.tool-log > svg { color: var(--ds-success); }
.tool-log.failed, .tool-log.failed > svg { color: var(--ds-error); }
.tool-log .spinner { color: var(--ds-brand); animation: spin .9s linear infinite; }
@keyframes spin { to { transform: rotate(1turn); } }
@keyframes reply-in { from { opacity: 0; transform: translateY(6px); } }
:global(.ds-page-animations-off .messages *) { animation: none !important; }
@media (prefers-reduced-motion: reduce) {
  article .assistant-row * { animation: none !important; }
}
</style>

<script setup lang="ts">
import {AlertCircle, CheckCircle2, CircleSlash, Clock3, LoaderCircle} from '@lucide/vue'
import {computed} from 'vue'
import type {AgentChatGroup} from '../../composables/agent/chat-message-model'
import AgentFinalResult from './AgentFinalResult.vue'
import ExecutionStepsCollapse from './ExecutionStepsCollapse.vue'
import TaskEventLine from './TaskEventLine.vue'

// =============== 单轮对话消息组 ===============
// 说明：按用户请求渲染 L1 用户输入、L2 状态条、L3 执行步骤折叠区和 L1 交付结果区。
// 使用：pages/agent/chat.vue 遍历 chatGroups 时渲染一轮对话。
// 边界：不直接调用后端；任务刷新与打开蓝图库通过事件上抛页面。
const props = defineProps<{
  group: AgentChatGroup
}>()

const emit = defineEmits<{
  refreshTask: [taskId: string]
  openLibrary: []
}>()

const hasBody = computed(() => (
  Boolean(props.group.finalMessage)
  || props.group.rounds.length > 0
  || props.group.taskEvents.length > 0
  || props.group.blueprints.length > 0
  || props.group.seedTasks.length > 0
  || props.group.quants.length > 0
  || props.group.running
))
const stepsRunning = computed(() => props.group.steps.some((step) => step.status === 'running'))
</script>

<template>
  <!-- ~ 单轮请求消息组 -->
  <!-- * 说明：用户请求始终展开；下方按状态、事件、过程、交付结果分层展示 -->
  <!-- * 交互：蓝图刷新与打开资源库事件交给页面处理 -->
  <!-- * 依赖：group（chat-message-model 聚合后的请求组） -->
  <!-- * 边界：没有用户消息的历史系统通知也可独立渲染 -->
  <article class="agent-turn" :class="`is-${group.status}`">
    <div v-if="group.userMessage" class="agent-user-message">
      <div class="agent-message-label">你</div>
      <div class="agent-user-bubble">{{ group.userMessage.content }}</div>
    </div>

    <div v-if="hasBody" class="agent-turn-body">
      <!-- ~ L2 状态条 -->
      <!-- * 说明：随同一请求组原地更新求解中/生成中/后台等待/已完成/失败/已取消 -->
      <!-- * 交互：无操作，仅展示当前阶段 -->
      <!-- * 依赖：group.status、group.statusLabel、group.running -->
      <!-- * 边界：只表示请求组当前状态，不追加新的大块消息 -->
      <div class="agent-turn-status" :class="`is-${group.status}`" role="status">
        <LoaderCircle v-if="group.status === 'running'" class="agent-spin" :size="13" aria-hidden="true" />
        <Clock3 v-else-if="group.status === 'waiting_background'" :size="13" aria-hidden="true" />
        <AlertCircle v-else-if="group.status === 'error'" :size="13" aria-hidden="true" />
        <CircleSlash v-else-if="group.status === 'canceled'" :size="13" aria-hidden="true" />
        <CheckCircle2 v-else :size="13" aria-hidden="true" />
        <span>{{ group.statusLabel }}</span>
      </div>

      <TaskEventLine v-for="event in group.taskEvents" :key="event.messageId" :event="event" />

      <ExecutionStepsCollapse
        v-if="group.rounds.length"
        :rounds="group.rounds"
        :running="stepsRunning"
        :has-error="group.stepsHaveError"
      />

      <AgentFinalResult
        :group="group"
        @refresh-task="emit('refreshTask', $event)"
        @open-library="emit('openLibrary')"
      />
    </div>
  </article>
</template>

<style scoped lang="scss">
.agent-turn {
  display: flex;
  flex-direction: column;
  gap: 10px;
  width: 100%;
}

.agent-user-message {
  display: flex;
  flex-direction: column;
  align-items: flex-end;
  gap: 5px;
}

.agent-message-label {
  font-size: 11px;
  color: var(--ds-text-muted);
}

.agent-user-bubble {
  max-width: min(760px, 92%);
  padding: 10px 12px;
  border: 1px solid var(--ds-border-default);
  border-radius: 4px;
  background: var(--ds-active-bg);
  font-size: 13px;
  line-height: 1.7;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
  color: var(--ds-text-primary);
}

.agent-turn-body {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 8px;
  width: 100%;
}

.agent-turn-status {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 3px 8px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 4px;
  background: var(--ds-bg-panel);
  font-size: 11px;
  color: var(--ds-text-secondary);
}

.agent-turn-status.is-running { color: var(--ds-info); border-color: var(--ds-border-default); }
.agent-turn-status.is-waiting_background { color: var(--ds-warning); border-color: var(--ds-warning-border); background: var(--ds-warning-bg); }
.agent-turn-status.is-done { color: var(--ds-success); border-color: var(--ds-success-border); background: var(--ds-success-bg); }
.agent-turn-status.is-error { color: var(--ds-error); border-color: var(--ds-error-border); background: var(--ds-error-bg); }
.agent-turn-status.is-canceled { color: var(--ds-text-muted); }

.agent-spin { animation: agent-turn-spin 1s linear infinite; }

@keyframes agent-turn-spin {
  to { transform: rotate(360deg); }
}
</style>

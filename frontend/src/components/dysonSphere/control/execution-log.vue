<script setup lang="ts">
import {Activity, ChevronRight, Check, CircleAlert, Clock3, LoaderCircle, Ban} from '@lucide/vue'
import {ref, computed} from 'vue'
import {formatDuration, compactPreview, summarizeToolStep, toolDisplayName, type AgentChatGroup} from '../../../composables/agent/chat-message-model'

// =============== 只读执行记录 ===============
// 说明：折叠态退化为一行轻文字不抢产物卡权重，展开采用 CSS Grid 0fr → 1fr 平滑手风琴过渡。
const props = defineProps<{turn: AgentChatGroup}>()
const open = ref(false)
// 联机原始参数可能含密码，历史回执可能含旧邀请码，仅展示步骤状态。
const privateTools = new Set(['create_room', 'join_room', 'invite_room', 'resolve_room', 'get_multiplayer_state'])
const payload = ref<{title: string; value: string}>()
const visible = computed({
  get: () => !!payload.value,
  set: value => { if (!value) payload.value = undefined },
})
const icons = {running: LoaderCircle, done: Check, error: CircleAlert, canceled: Ban, waiting_background: Clock3}
const labels = {running: '执行中', done: '完成', error: '失败', canceled: '已取消', waiting_background: '后台等待'}
function name(tool: string): string {
  const label = toolDisplayName(tool)
  return label === tool ? (tool === 'load_tools' ? '加载工具' : '调用工具') : label
}
</script>

<template>
  <!-- ~ 只读执行时间线 -->
  <!-- * 说明：默认仅展示一行极简摘要；长载荷按需进入右侧抽屉，避免撑开长对话 -->
  <section class="execution" :class="{'is-open': open}">
    <button type="button" class="toggle" :aria-expanded="open" @click="open = !open">
      <Activity :size="13" />
      <span>执行记录</span>
      <span v-if="turn.steps.length" class="count">· {{ turn.steps.length }} 次调用</span>
      <span v-if="turn.stepsHaveError" class="error">含失败步骤</span>
      <ChevronRight class="toggle-chev" :size="13" :class="{rotated: open}" />
    </button>

    <div class="accordion-body">
      <div class="accordion-inner">
        <div v-if="open" class="timeline">
          <template v-for="round in turn.rounds" :key="round.id">
            <p v-if="round.transition" class="round-note">{{ round.transition }}</p>
            <details v-for="step in round.steps" :key="step.id" class="step-row">
              <summary>
                <component :is="icons[step.status]" :class="step.status" :size="13" :aria-label="labels[step.status]" />
                <strong>{{ name(step.toolName) }}</strong>
                <span class="brief">
                  {{ labels[step.status] }}<template v-if="!privateTools.has(step.toolName)"> · {{ compactPreview(summarizeToolStep(step), 90) }}</template>
                </span>
                <span class="time">{{ formatDuration(step.durationMs) }}</span>
                <ChevronRight class="step-chev" :size="12" />
              </summary>
              <div class="data">
                <code>{{ step.toolName }} · {{ step.callId }}</code>
                <code v-if="step.taskId">任务 ID　{{ step.taskId }}</code>
                <span v-if="step.createdAt">{{ new Date(step.createdAt).toLocaleString() }}</span>
                <template v-for="(value, title) in privateTools.has(step.toolName) ? {} : {调用参数: step.arguments, 返回结果: step.result}" :key="title">
                  <template v-if="value">
                    <n-button v-if="value.length > 500" text @click="payload = {title, value}">查看完整{{ title }}</n-button>
                    <template v-else>{{ title }}<pre>{{ value }}</pre></template>
                  </template>
                </template>
              </div>
            </details>
          </template>
          <details v-for="event in turn.taskEvents" :key="event.messageId" class="step-row">
            <summary>
              <Clock3 :size="13" />
              <span>{{ event.label }}</span>
              <span class="brief">{{ event.errorMessage || event.statusMessage }}</span>
              <ChevronRight class="step-chev" :size="12" />
            </summary>
            <div class="data">
              {{ event.errorMessage || event.statusMessage }}
              <n-button v-if="event.raw" text @click="payload = {title: '任务通知', value: event.raw}">查看原始通知</n-button>
            </div>
          </details>
        </div>
      </div>
    </div>

    <n-drawer v-model:show="visible" :width="'min(520px, 92vw)'">
      <n-drawer-content :title="payload?.title" closable><pre>{{ payload?.value }}</pre></n-drawer-content>
    </n-drawer>
  </section>
</template>

<style scoped lang="scss">
.execution {
  color: var(--ds-text-muted);
  font-size: 12.5px;
  margin-bottom: 6px;
}

.toggle,
summary {
  display: flex;
  gap: 6px;
  align-items: center;
  min-height: 28px;
  border: none;
  background: transparent;
  padding: 0;
  color: inherit;
  cursor: pointer;
  transition: color 140ms ease-out;
}

.toggle:hover,
summary:hover {
  color: var(--ds-text-primary);
}

.toggle-chev,
.step-chev {
  transition: transform 180ms cubic-bezier(0.22, 1, 0.36, 1);
}

.rotated,
details[open] > summary > .step-chev {
  transform: rotate(90deg);
}

.accordion-body {
  display: grid;
  grid-template-rows: 0fr;
  transition: grid-template-rows 220ms cubic-bezier(0.22, 1, 0.36, 1);
}

.execution.is-open .accordion-body {
  grid-template-rows: 1fr;
}

.accordion-inner {
  overflow: hidden;
}

.timeline {
  border-left: 1px solid var(--ds-border-subtle);
  padding: 2px 0 4px 12px;
  margin: 2px 0 4px 6px;
  overflow-wrap: anywhere;
  animation: timeline-in 180ms ease-out;
}

@keyframes timeline-in {
  from {
    opacity: 0;
    transform: translateY(-4px);
  }
  to {
    opacity: 1;
    transform: none;
  }
}

.round-note {
  margin: 4px 0;
  color: var(--ds-text-secondary);
}

.brief {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.time {
  font-family: var(--ds-font-mono);
  font-size: 11.5px;
  font-variant-numeric: tabular-nums;
  white-space: nowrap;
}

summary svg {
  flex: none;
}

strong {
  color: var(--ds-text-primary);
  font-weight: 500;
  max-width: 45%;
}

.error {
  color: var(--ds-error);
}

.done {
  color: var(--ds-success);
}

.running {
  color: var(--ds-brand);
  animation: step-spin 0.9s linear infinite;
}

@keyframes step-spin {
  to {
    transform: rotate(1turn);
  }
}

.data {
  display: grid;
  gap: 5px;
  margin: 4px 0 6px;
  background: var(--ds-bg-panel);
  padding: 9px 10px;
  border-radius: 4px;
  font-size: 12px;
  justify-items: start;
}

pre,
code {
  font: 12px/1.65 var(--ds-font-mono);
  white-space: pre-wrap;
  overflow-wrap: anywhere;
  user-select: text;
}

:global(.ds-page-animations-off) .execution *,
:global(.ds-page-animations-off) .accordion-body {
  animation: none !important;
  transition: none !important;
}

@media (prefers-reduced-motion: reduce) {
  .execution *,
  .accordion-body {
    animation: none !important;
    transition: none !important;
  }
}
</style>

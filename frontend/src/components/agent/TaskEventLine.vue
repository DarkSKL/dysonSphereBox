<script setup lang="ts">
import {AlertCircle, BellRing, CheckCircle2, CircleSlash, LoaderCircle} from '@lucide/vue'
import {computed} from 'vue'
import {
  compactPreview,
  formatBytes,
  taskStatusType,
  type AgentTaskEvent,
} from '../../composables/agent/chat-message-model'

// =============== 系统任务事件行 ===============
// 说明：把系统任务通知降噪为 L2 状态徽章事件，详情和原始 JSON 折叠到 L4 诊断区。
// 使用：AgentTurnItem 在请求组内渲染 taskEvents，避免通知平铺成大卡片与最终回复重复。
// 交互：点击事件行展开详情；默认折叠。
// 边界：不修改任务状态，只展示通知内容并辅助聚合指标。
const props = defineProps<{
  event: AgentTaskEvent
}>()

const active = computed(() => props.event.status === 'working' || props.event.status === 'input_required')
const tagType = computed(() => taskStatusType(props.event.status))
const summaryText = computed(() => (
  props.event.errorMessage
  || props.event.statusMessage
  || (props.event.isError ? '任务执行失败' : '任务状态已更新')
))
const buildingCount = computed(() => resultNumber('buildingCount'))
const areas = computed(() => resultNumber('areas'))
const blueprintLength = computed(() => resultNumber('blueprintLength'))
const saved = computed(() => props.event.result?.saved === true)
const saveError = computed(() => resultText('saveError'))

function resultText(key: string): string {
  const value = props.event.result?.[key]
  return typeof value === 'string' || typeof value === 'number' ? String(value) : ''
}

function resultNumber(key: string): number {
  const value = props.event.result?.[key]
  const parsed = Number(value)
  return Number.isFinite(parsed) ? parsed : 0
}
</script>

<template>
  <!-- ~ 系统任务事件行 -->
  <!-- * 说明：紧凑展示任务状态、一句结果摘要与折叠详情入口 -->
  <!-- * 交互：点击展开指标、错误和原始通知 JSON -->
  <!-- * 依赖：event（由 role=notification/system_notice 消息解析） -->
  <!-- * 边界：默认折叠；错误只改变颜色与图标，不阻断最终结果展示 -->
  <details class="agent-event-line" :class="{ 'is-error': event.isError }">
    <summary class="agent-event-summary">
      <LoaderCircle v-if="active" class="agent-spin" :size="13" aria-hidden="true" />
      <AlertCircle v-else-if="event.isError" :size="13" aria-hidden="true" />
      <CircleSlash v-else-if="event.status === 'cancelled'" :size="13" aria-hidden="true" />
      <CheckCircle2 v-else-if="event.status === 'completed'" :size="13" aria-hidden="true" />
      <BellRing v-else :size="13" aria-hidden="true" />
      <span class="agent-event-kind">任务事件</span>
      <n-tag :type="tagType" size="tiny" :bordered="false">{{ event.label }}</n-tag>
      <span class="agent-event-text">{{ compactPreview(summaryText, 140) }}</span>
      <span class="agent-event-action">查看详情</span>
    </summary>

    <div class="agent-event-detail">
      <div v-if="buildingCount || areas || blueprintLength || saved || saveError" class="agent-event-metrics">
        <span v-if="buildingCount">建筑 {{ buildingCount }}</span>
        <span v-if="areas">区域 {{ areas }}</span>
        <span v-if="blueprintLength">{{ formatBytes(blueprintLength) }}</span>
        <span v-if="saved">已保存{{ resultText('blueprintItemId') ? `：${resultText('blueprintItemId')}` : '' }}</span>
        <span v-if="saveError">保存失败：{{ saveError }}</span>
      </div>
      <p v-if="event.errorMessage" class="agent-event-error">{{ event.errorMessage }}</p>
      <dl class="agent-event-meta">
        <template v-if="event.taskId">
          <dt>任务 ID</dt>
          <dd class="type-mono">{{ event.taskId }}</dd>
        </template>
        <template v-if="event.status">
          <dt>原始状态</dt>
          <dd class="type-mono">{{ event.status }}</dd>
        </template>
        <template v-if="event.createdAt">
          <dt>通知时间</dt>
          <dd class="type-mono">{{ new Date(event.createdAt).toLocaleString('zh-CN', {hour12: false}) }}</dd>
        </template>
      </dl>
      <pre class="agent-event-raw type-mono">{{ event.raw }}</pre>
    </div>
  </details>
</template>

<style scoped lang="scss">
.agent-event-line {
  width: min(860px, 100%);
  border: 1px solid var(--ds-border-subtle);
  border-radius: 4px;
  background: var(--ds-bg-panel);
  font-size: 12px;
  color: var(--ds-text-secondary);
}

.agent-event-line.is-error { border-color: var(--ds-error-border); }

.agent-event-summary {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 6px 10px;
  list-style: none;
  cursor: pointer;
}

.agent-event-summary::-webkit-details-marker { display: none; }
.agent-event-line.is-error .agent-event-summary { color: var(--ds-error); }

.agent-event-kind { flex: 0 0 auto; font-size: 11px; color: var(--ds-text-muted); }

.agent-event-text {
  flex: 1 1 auto;
  min-width: 0;
  overflow: hidden;
  white-space: nowrap;
  text-overflow: ellipsis;
  font-size: 11px;
  color: var(--ds-text-muted);
}

.agent-event-action { flex: 0 0 auto; font-size: 11px; color: var(--ds-text-muted); }

.agent-event-detail {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding: 8px 10px;
  border-top: 1px solid var(--ds-border-subtle);
}

.agent-event-metrics {
  display: flex;
  flex-wrap: wrap;
  gap: 3px 10px;
  font-size: 11px;
  color: var(--ds-text-muted);
}

.agent-event-error { margin: 0; font-size: 11px; color: var(--ds-error); overflow-wrap: anywhere; }

.agent-event-meta {
  display: grid;
  grid-template-columns: auto 1fr;
  gap: 3px 10px;
  margin: 0;
  font-size: 11px;
}

.agent-event-meta dt { color: var(--ds-text-muted); }
.agent-event-meta dd { margin: 0; min-width: 0; overflow-wrap: anywhere; color: var(--ds-text-secondary); }

.agent-event-raw {
  margin: 0;
  padding: 7px 8px;
  max-height: 200px;
  overflow: auto;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 4px;
  background: var(--ds-bg-panel-elevated);
  font-size: 11px;
  line-height: 1.55;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}

.agent-spin { animation: agent-event-spin 1s linear infinite; }

@keyframes agent-event-spin {
  to { transform: rotate(360deg); }
}
</style>

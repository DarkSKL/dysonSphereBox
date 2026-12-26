<script setup lang="ts">
import {AlertCircle, Clock3, LoaderCircle, RefreshCw, Search} from '@lucide/vue'
import {computed} from 'vue'
import {taskStatusLabel, taskStatusType, type AgentSeedDelivery} from '../../composables/agent/chat-message-model'

// =============== 种子查询任务卡 ===============
// 说明：展示异步区间搜索/星系查询任务的状态、进度、摘要与错误，刷新按钮重新拉取后端任务摘要。
// 使用：AgentFinalResult 在请求组内渲染；边界：不返回完整星图，不直接触发计算或取消。
const props = defineProps<{
  delivery: AgentSeedDelivery
}>()

const emit = defineEmits<{
  refresh: [taskId: string]
}>()

const active = computed(() => props.delivery.status === 'queued' || props.delivery.status === 'running')
const statusText = computed(() => taskStatusLabel(props.delivery.status))
const statusTone = computed(() => taskStatusType(props.delivery.status))
const progressPercent = computed(() => {
  if (props.delivery.kind !== 'seedSearch' || props.delivery.total <= 0) return 0
  return Math.min(100, Math.max(0, Math.round((props.delivery.queried / props.delivery.total) * 100)))
})
const kindLabel = computed(() => props.delivery.kind === 'seedQuery' ? '星系查询' : '种子搜索')
const rangeLabel = computed(() => {
  if (props.delivery.kind !== 'seedSearch') return props.delivery.stage || ''
  if (props.delivery.startSeed && props.delivery.endSeed) return `${props.delivery.startSeed}–${props.delivery.endSeed}`
  return ''
})
</script>

<template>
  <!-- ~ 种子任务卡片 -->
  <!-- * 说明：标题、状态、搜索/查询指标、摘要和刷新入口构成任务交付卡 -->
  <!-- * 交互：刷新按钮让页面重新拉取任务摘要；不包含取消按钮，取消通过对话工具或 MCP 任务取消完成 -->
  <!-- * 依赖：delivery（后端任务 DTO 与聊天消息合并后的种子任务视图） -->
  <!-- * 边界：只展示受限摘要，不展示完整星图 JSON -->
  <section class="agent-seed-card" :class="`is-${delivery.status}`" aria-label="种子查询任务">
    <header class="agent-seed-head">
      <div class="agent-seed-title">
        <Search :size="16" aria-hidden="true" />
        <div class="agent-seed-title-text">
          <strong>{{ delivery.title || kindLabel }}</strong>
          <span>{{ delivery.message || delivery.error || '等待任务状态更新' }}</span>
        </div>
      </div>
      <span class="agent-seed-status" :class="`is-${statusTone}`">
        <LoaderCircle v-if="active" class="agent-spin" :size="13" aria-hidden="true" />
        <AlertCircle v-else-if="delivery.status === 'failed'" :size="13" aria-hidden="true" />
        <Clock3 v-else-if="delivery.status === 'canceled'" :size="13" aria-hidden="true" />
        <span>{{ statusText }}</span>
      </span>
    </header>

    <div v-if="delivery.kind === 'seedSearch'" class="agent-seed-progress-block">
      <div class="agent-seed-progress-meta">
        <span>{{ rangeLabel || '种子区间' }}</span>
        <span class="type-mono">{{ delivery.queried }} / {{ delivery.total || '—' }}</span>
      </div>
      <div class="agent-seed-track" role="progressbar" :aria-valuemin="0" :aria-valuemax="100" :aria-valuenow="progressPercent" aria-label="种子搜索进度">
        <div class="agent-seed-fill" :style="{width: `${progressPercent}%`}" />
      </div>
    </div>

    <div class="agent-seed-metrics">
      <div class="agent-seed-metric">
        <span>已确认种子</span>
        <strong class="type-display">{{ delivery.kind === 'seedSearch' ? delivery.queried || '—' : '—' }}</strong>
      </div>
      <div class="agent-seed-metric">
        <span>命中种子</span>
        <strong class="type-display">{{ delivery.kind === 'seedSearch' ? delivery.matchedSeedCount || '—' : '—' }}</strong>
      </div>
      <div class="agent-seed-metric">
        <span>保留命中</span>
        <strong class="type-display">{{ delivery.kind === 'seedSearch' ? delivery.retainedHitCount || '—' : '—' }}</strong>
      </div>
      <div class="agent-seed-metric">
        <span>结果状态</span>
        <strong :class="delivery.truncated ? 'is-warning' : ''">{{ delivery.truncated ? '已裁剪' : active ? '处理中' : '完整' }}</strong>
      </div>
    </div>

    <p v-if="delivery.summary" class="agent-seed-summary">{{ delivery.summary }}</p>
    <p v-if="delivery.error" class="agent-seed-error">{{ delivery.error }}</p>

    <footer class="agent-seed-actions">
      <n-button size="small" secondary @click="emit('refresh', delivery.taskId)">
        <template #icon><RefreshCw :size="13" /></template>
        刷新状态
      </n-button>
      <span v-if="delivery.truncated" class="agent-seed-hint">结果已按条件裁剪并标记 truncated</span>
    </footer>

    <details class="agent-seed-diagnostic">
      <summary>查看诊断信息</summary>
      <dl>
        <dt>任务 ID</dt><dd class="type-mono">{{ delivery.taskId }}</dd>
        <dt>任务类型</dt><dd>{{ kindLabel }}</dd>
        <template v-if="delivery.stage"><dt>阶段</dt><dd>{{ delivery.stage }}</dd></template>
        <template v-if="delivery.nextSeed"><dt>下一个种子</dt><dd class="type-mono">{{ delivery.nextSeed }}</dd></template>
        <template v-if="delivery.createdAt"><dt>创建时间</dt><dd class="type-mono">{{ new Date(delivery.createdAt).toLocaleString('zh-CN', {hour12: false}) }}</dd></template>
      </dl>
    </details>
  </section>
</template>

<style scoped lang="scss">
.agent-seed-card { display: flex; width: min(860px, 100%); flex-direction: column; gap: 9px; padding: 12px 14px; border: 1px solid var(--ds-border-default); border-left: 3px solid var(--ds-info); border-radius: 4px; background: var(--ds-bg-panel-elevated); }
.agent-seed-card.is-failed { border-color: var(--ds-error-border); border-left-color: var(--ds-error); }
.agent-seed-card.is-succeeded { border-left-color: var(--ds-success); }
.agent-seed-card.is-canceled { border-left-color: var(--ds-border-strong); }
.agent-seed-head { display: flex; align-items: flex-start; justify-content: space-between; gap: 12px; }
.agent-seed-title { display: flex; min-width: 0; align-items: flex-start; gap: 8px; color: var(--ds-text-primary); }
.agent-seed-title-text { display: flex; min-width: 0; flex-direction: column; gap: 3px; }
.agent-seed-title-text strong { overflow-wrap: anywhere; font-size: 13px; font-weight: 700; }
.agent-seed-title-text span { color: var(--ds-text-muted); font-size: 11px; line-height: 1.55; overflow-wrap: anywhere; }
.agent-seed-status { display: inline-flex; flex: 0 0 auto; align-items: center; gap: 5px; border: 1px solid var(--ds-border-subtle); border-radius: 4px; padding: 3px 8px; background: var(--ds-bg-panel); color: var(--ds-text-secondary); font-size: 11px; }
.agent-seed-status.is-info { border-color: var(--ds-border-default); color: var(--ds-info); }
.agent-seed-status.is-success { border-color: var(--ds-success-border); background: var(--ds-success-bg); color: var(--ds-success); }
.agent-seed-status.is-error { border-color: var(--ds-error-border); background: var(--ds-error-bg); color: var(--ds-error); }
.agent-seed-status.is-warning { border-color: var(--ds-warning-border); background: var(--ds-warning-bg); color: var(--ds-warning); }
.agent-seed-progress-block { display: flex; flex-direction: column; gap: 5px; }
.agent-seed-progress-meta { display: flex; align-items: baseline; justify-content: space-between; gap: 8px; color: var(--ds-text-secondary); font-size: 11px; }
.agent-seed-track { height: 6px; overflow: hidden; border-radius: 2px; background: var(--ds-hover-bg); }
.agent-seed-fill { height: 100%; background: var(--ds-brand); transition: width 160ms ease; }
.agent-seed-metrics { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 1px; overflow: hidden; border: 1px solid var(--ds-border-subtle); border-radius: 4px; background: var(--ds-border-subtle); }
.agent-seed-metric { display: flex; flex-direction: column; gap: 3px; padding: 7px 10px; background: var(--ds-bg-panel); }
.agent-seed-metric span { color: var(--ds-text-muted); font-size: 11px; }
.agent-seed-metric strong { color: var(--ds-text-primary); font-size: 14px; font-weight: 600; font-variant-numeric: tabular-nums; }
.agent-seed-metric strong.is-warning { color: var(--ds-warning); }
.agent-seed-summary { margin: 0; border-left: 2px solid var(--ds-border-default); padding: 5px 8px; color: var(--ds-text-secondary); font-size: 12px; line-height: 1.6; overflow-wrap: anywhere; }
.agent-seed-error { margin: 0; color: var(--ds-error); font-size: 12px; line-height: 1.6; overflow-wrap: anywhere; }
.agent-seed-actions { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; }
.agent-seed-hint { color: var(--ds-warning); font-size: 11px; }
.agent-seed-diagnostic { color: var(--ds-text-muted); font-size: 11px; }
.agent-seed-diagnostic summary { cursor: pointer; }
.agent-seed-diagnostic dl { display: grid; grid-template-columns: auto 1fr; gap: 3px 10px; margin: 5px 0 0; }
.agent-seed-diagnostic dt { color: var(--ds-text-muted); }
.agent-seed-diagnostic dd { min-width: 0; margin: 0; color: var(--ds-text-secondary); overflow-wrap: anywhere; }
.agent-spin { animation: agent-seed-spin 1s linear infinite; }
.type-mono { font-family: var(--ds-font-mono); }
@keyframes agent-seed-spin { to { transform: rotate(360deg); } }
@media (max-width: 720px) { .agent-seed-metrics { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
</style>

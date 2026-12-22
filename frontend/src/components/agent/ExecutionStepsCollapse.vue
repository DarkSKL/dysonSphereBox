<script setup lang="ts">
import {AlertCircle, CheckCircle2, ChevronDown, ChevronRight, CircleSlash, LoaderCircle, Timer, Wrench} from '@lucide/vue'
import {computed, ref, watch} from 'vue'
import {
  compactPreview,
  formatDuration,
  summarizeToolStep,
  toolDisplayName,
  type AgentStepRound,
  type AgentToolStep,
} from '../../composables/agent/chat-message-model'

// =============== 执行步骤折叠区 ===============
// 说明：聚合同一轮用户请求中的 assistant 过渡话术与工具调用结果，作为 L3 过程层。
// 交互：运行中与出错时自动展开，完成后自动收起；参数/结果默认折叠，大结果可打开弹窗查看。
// 边界：只展示步骤摘要，不替代主结果卡片；原始数据仅在详情中只读展示。
const props = defineProps<{
  rounds: AgentStepRound[]
  running: boolean
  hasError: boolean
}>()

const expanded = ref(props.running || props.hasError)
const openStepIds = ref<string[]>([])
const viewerVisible = ref(false)
const viewerTitle = ref('')
const viewerContent = ref('')

const steps = computed<AgentToolStep[]>(() => props.rounds.flatMap((round) => round.steps))
const toolCount = computed(() => steps.value.length)
const completedCount = computed(() => steps.value.filter((step) => step.status !== 'running').length)
const transitionCount = computed(() => props.rounds.filter((round) => Boolean(round.transition)).length)

const summaryLabel = computed(() => {
  if (props.running) {
    if (toolCount.value > 0) return `执行中 · 已完成 ${completedCount.value}/${toolCount.value} 个工具`
    return transitionCount.value > 0 ? '正在处理…' : '正在准备执行…'
  }
  if (props.hasError) {
    return toolCount.value > 0 ? `执行出错 · 已调用 ${toolCount.value} 个工具` : '执行过程存在错误'
  }
  if (toolCount.value > 0) return `已调用 ${toolCount.value} 个工具`
  return '查看执行过程'
})

const summaryTone = computed(() => {
  if (props.running) return 'running'
  if (props.hasError) return 'error'
  return 'done'
})

watch(
  () => [props.running, props.hasError] as const,
  ([running, hasError], previous) => {
    if (running || hasError) {
      expanded.value = true
      return
    }
    if (previous?.[0]) expanded.value = false
  },
  {immediate: true},
)

watch(
  () => props.rounds,
  (rounds) => {
    const errorIds = rounds
      .flatMap((round) => round.steps)
      .filter((step) => step.status === 'error')
      .map((step) => step.id)
    if (errorIds.length === 0) return
    const merged = new Set(openStepIds.value)
    for (const id of errorIds) merged.add(id)
    openStepIds.value = [...merged]
  },
  {immediate: true, deep: true},
)

function toggleExpanded(): void {
  expanded.value = !expanded.value
}

function isStepOpen(stepId: string): boolean {
  return openStepIds.value.includes(stepId)
}

function handleStepToggle(stepId: string, event: Event): void {
  const element = event.target as HTMLDetailsElement | null
  const opened = element?.open === true
  const merged = new Set(openStepIds.value)
  if (opened) merged.add(stepId)
  else merged.delete(stepId)
  openStepIds.value = [...merged]
}

function isLargePayload(text: string): boolean {
  return (text ?? '').length > 1200
}

function previewPayload(text: string): string {
  const value = text ?? ''
  return value.length > 700 ? `${value.slice(0, 700)}\n…` : value
}

function openPayloadViewer(title: string, content: string): void {
  viewerTitle.value = title
  viewerContent.value = content
  viewerVisible.value = true
}

function stepStatusClass(step: AgentToolStep): string {
  return `is-${step.status}`
}

function stepStatusLabel(step: AgentToolStep): string {
  switch (step.status) {
    case 'running':
      return '执行中'
    case 'waiting_background':
      return '后台等待'
    case 'error':
      return '失败'
    case 'canceled':
      return '已取消'
    default:
      return '完成'
  }
}

function stepSummary(step: AgentToolStep): string {
  const text = summarizeToolStep(step)
  return compactPreview(text, 110) || toolDisplayName(step.toolName)
}
</script>

<template>
  <!-- ~ 执行步骤折叠区 -->
  <!-- * 说明：一行摘要展示工具数量与执行状态，展开后按轮次展示过渡话术和工具卡片 -->
  <!-- * 交互：点击摘要行展开/收起；工具卡片内参数与结果默认折叠；大结果按钮打开完整内容弹窗 -->
  <!-- * 依赖：rounds、running、hasError -->
  <!-- * 边界：错误步骤自动展开；原始 JSON 与任务 ID 仅作为 L4 诊断信息折叠展示 -->
  <section class="agent-steps" :class="`is-${summaryTone}`" aria-label="执行步骤">
    <button type="button" class="agent-steps-toggle" :aria-expanded="expanded" @click="toggleExpanded">
      <LoaderCircle v-if="summaryTone === 'running'" class="agent-spin" :size="14" aria-hidden="true" />
      <AlertCircle v-else-if="summaryTone === 'error'" :size="14" aria-hidden="true" />
      <Wrench v-else :size="14" aria-hidden="true" />
      <span class="agent-steps-summary">{{ summaryLabel }}</span>
      <ChevronDown v-if="expanded" :size="14" aria-hidden="true" />
      <ChevronRight v-else :size="14" aria-hidden="true" />
    </button>

    <div v-if="expanded" class="agent-steps-body">
      <div v-for="(round, roundIndex) in rounds" :key="round.id" class="agent-step-round">
        <div class="agent-round-head">
          <span class="agent-round-index">第 {{ roundIndex + 1 }} 轮</span>
          <p v-if="round.transition" class="agent-round-transition">{{ compactPreview(round.transition, 240) }}</p>
        </div>
        <div v-if="round.steps.length" class="agent-step-list">
          <details
            v-for="step in round.steps"
            :key="step.id"
            class="agent-step"
            :class="stepStatusClass(step)"
            :open="isStepOpen(step.id)"
            @toggle="handleStepToggle(step.id, $event)"
          >
            <summary class="agent-step-summary">
              <LoaderCircle v-if="step.status === 'running'" class="agent-spin" :size="13" aria-hidden="true" />
              <AlertCircle v-else-if="step.status === 'error'" :size="13" aria-hidden="true" />
              <CircleSlash v-else-if="step.status === 'canceled'" :size="13" aria-hidden="true" />
              <Timer v-else-if="step.status === 'waiting_background'" :size="13" aria-hidden="true" />
              <CheckCircle2 v-else :size="13" aria-hidden="true" />
              <span class="agent-step-name">{{ toolDisplayName(step.toolName) }}</span>
              <code class="agent-step-raw-name type-mono">{{ step.toolName }}</code>
              <span class="agent-step-desc">{{ stepSummary(step) }}</span>
              <span class="agent-step-tail">
                <span v-if="step.durationMs !== undefined" class="agent-step-duration type-mono">{{ formatDuration(step.durationMs) }}</span>
                <span class="agent-step-status">{{ stepStatusLabel(step) }}</span>
              </span>
            </summary>

            <div class="agent-step-detail">
              <div v-if="step.arguments && step.arguments !== '{}'" class="agent-step-block">
                <div class="agent-step-block-head">
                  <span>参数</span>
                  <n-button
                    v-if="isLargePayload(step.arguments)"
                    quaternary
                    size="tiny"
                    type="info"
                    @click="openPayloadViewer(`${toolDisplayName(step.toolName)} · 完整参数`, step.arguments)"
                  >
                    查看完整参数
                  </n-button>
                </div>
                <pre class="agent-payload-pre">{{ previewPayload(step.arguments) }}</pre>
              </div>

              <div class="agent-step-block">
                <div class="agent-step-block-head">
                  <span>{{ step.isError ? '错误结果' : '结果摘要' }}</span>
                  <n-button
                    v-if="step.result && isLargePayload(step.result)"
                    quaternary
                    size="tiny"
                    type="info"
                    @click="openPayloadViewer(`${toolDisplayName(step.toolName)} · 完整结果`, step.result)"
                  >
                    查看完整结果
                  </n-button>
                </div>
                <div v-if="step.status === 'running' && !step.result" class="agent-step-waiting">
                  <LoaderCircle class="agent-spin" :size="13" aria-hidden="true" />
                  <span>等待工具返回…</span>
                </div>
                <pre v-else class="agent-payload-pre">{{ previewPayload(step.result || '（无返回内容）') }}</pre>
              </div>

              <details v-if="step.taskId || step.result" class="agent-step-diagnostic">
                <summary>查看详情</summary>
                <dl class="agent-diagnostic-list">
                  <template v-if="step.taskId">
                    <dt>任务 ID</dt>
                    <dd class="type-mono">{{ step.taskId }}</dd>
                  </template>
                  <template v-if="step.callId">
                    <dt>调用 ID</dt>
                    <dd class="type-mono">{{ step.callId }}</dd>
                  </template>
                  <template v-if="step.createdAt">
                    <dt>调用时间</dt>
                    <dd class="type-mono">{{ new Date(step.createdAt).toLocaleString('zh-CN', {hour12: false}) }}</dd>
                  </template>
                </dl>
                <pre class="agent-payload-pre">{{ step.result || '{}' }}</pre>
              </details>
            </div>
          </details>
        </div>
      </div>
    </div>

    <!-- ~ 完整载荷弹窗 -->
    <!-- * 说明：展示被截断的参数或工具结果原始文本 -->
    <!-- * 交互：点击“查看完整结果/参数”打开，关闭后回到步骤区 -->
    <!-- * 依赖：viewerVisible、viewerTitle、viewerContent -->
    <!-- * 边界：只读展示，不解析或执行其中的内容 -->
    <n-modal
      v-model:show="viewerVisible"
      preset="card"
      :title="viewerTitle"
      class="agent-payload-modal"
      style="width: min(860px, calc(100vw - 32px))"
    >
      <pre class="agent-payload-modal-pre type-mono">{{ viewerContent }}</pre>
    </n-modal>
  </section>
</template>

<style scoped lang="scss">
.agent-steps {
  width: min(860px, 100%);
  border: 1px solid var(--ds-border-subtle);
  border-radius: 4px;
  background: var(--ds-bg-panel);
}

.agent-steps.is-running { border-color: var(--ds-border-default); }
.agent-steps.is-error { border-color: var(--ds-error-border); }

.agent-steps-toggle {
  display: flex;
  align-items: center;
  gap: 7px;
  width: 100%;
  padding: 7px 10px;
  border: 0;
  background: transparent;
  color: var(--ds-text-secondary);
  font-size: 12px;
  font-family: inherit;
  text-align: left;
  cursor: pointer;
}

.agent-steps-toggle:hover { color: var(--ds-text-primary); }
.agent-steps.is-error .agent-steps-toggle { color: var(--ds-error); }

.agent-steps-summary {
  flex: 1 1 auto;
  min-width: 0;
  overflow: hidden;
  white-space: nowrap;
  text-overflow: ellipsis;
}

.agent-steps-body {
  padding: 0 9px 9px;
  border-top: 1px solid var(--ds-border-subtle);
}

.agent-step-round { padding-top: 8px; }
.agent-step-round + .agent-step-round { margin-top: 8px; border-top: 1px dashed var(--ds-border-subtle); }

.agent-round-head {
  display: flex;
  align-items: baseline;
  gap: 8px;
  min-width: 0;
}

.agent-round-index {
  flex: 0 0 auto;
  font-size: 10px;
  color: var(--ds-text-muted);
}

.agent-round-transition {
  flex: 1 1 auto;
  min-width: 0;
  margin: 0;
  font-size: 11px;
  line-height: 1.55;
  color: var(--ds-text-muted);
  overflow-wrap: anywhere;
}

.agent-step-list {
  display: flex;
  flex-direction: column;
  gap: 5px;
  margin-top: 5px;
}

.agent-step {
  border: 1px solid var(--ds-border-subtle);
  border-radius: 4px;
  background: var(--ds-bg-panel-elevated);
}

.agent-step.is-error { border-color: var(--ds-error-border); }
.agent-step.is-running { border-color: var(--ds-border-default); }

.agent-step-summary {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 6px 8px;
  list-style: none;
  cursor: pointer;
  font-size: 12px;
  color: var(--ds-text-secondary);
}

.agent-step-summary::-webkit-details-marker { display: none; }
.agent-step.is-error .agent-step-summary { color: var(--ds-error); }
.agent-step[open] > .agent-step-summary { border-bottom: 1px solid var(--ds-border-subtle); }

.agent-step-name {
  flex: 0 0 auto;
  font-size: 12px;
  font-weight: 600;
  color: var(--ds-text-primary);
}

.agent-step-raw-name {
  flex: 0 0 auto;
  font-size: 10px;
  color: var(--ds-text-muted);
}

.agent-step-desc {
  flex: 1 1 auto;
  min-width: 0;
  overflow: hidden;
  white-space: nowrap;
  text-overflow: ellipsis;
  font-size: 11px;
  color: var(--ds-text-muted);
}

.agent-step-tail {
  flex: 0 0 auto;
  display: flex;
  align-items: center;
  gap: 7px;
  font-size: 10px;
  color: var(--ds-text-muted);
}

.agent-step-duration { font-variant-numeric: tabular-nums; }
.agent-step-status { white-space: nowrap; }

.agent-step-detail {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 8px;
}

.agent-step-block { display: flex; flex-direction: column; gap: 4px; }

.agent-step-block-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  font-size: 11px;
  color: var(--ds-text-muted);
}

.agent-payload-pre {
  margin: 0;
  padding: 7px 8px;
  max-height: 220px;
  overflow: auto;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 4px;
  background: var(--ds-bg-panel);
  color: var(--ds-text-secondary);
  font-family: var(--ds-font-mono);
  font-size: 11px;
  line-height: 1.55;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}

.agent-step-waiting {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 6px 8px;
  font-size: 11px;
  color: var(--ds-text-muted);
}

.agent-step-diagnostic {
  font-size: 11px;
  color: var(--ds-text-muted);
}

.agent-step-diagnostic summary { cursor: pointer; }

.agent-diagnostic-list {
  display: grid;
  grid-template-columns: auto 1fr;
  gap: 3px 8px;
  margin: 6px 0;
  font-size: 11px;
}

.agent-diagnostic-list dt { color: var(--ds-text-muted); }
.agent-diagnostic-list dd { margin: 0; min-width: 0; overflow-wrap: anywhere; }

.agent-spin { animation: agent-steps-spin 1s linear infinite; }

@keyframes agent-steps-spin {
  to { transform: rotate(360deg); }
}

:global(.agent-payload-modal .agent-payload-modal-pre) {
  margin: 0;
  max-height: 62vh;
  overflow: auto;
  padding: 10px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 4px;
  background: var(--ds-bg-panel);
  color: var(--ds-text-secondary);
  font-family: var(--ds-font-mono);
  font-size: 12px;
  line-height: 1.6;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}
</style>

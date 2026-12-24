<script setup lang="ts">
import {AlertCircle, Pause, Play, RotateCcw, Square} from '@lucide/vue'
import {computed} from 'vue'
import {formatSeed, type SearchSnapshot, type SearchStatus} from '../../../packages/DSP-Seed-Finder'
import {batchSizeOptions, formatInteger} from '../../../pages/services/dysonSphere/seed-presentation'

// =============== 区间搜索进度与操作 ===============
// 说明：管理闭区间草稿、批长选择、进度、已确认/未查范围与暂停/继续/取消/重试入口。
// 边界：快照来自仓库控制器；组件只展示已确认覆盖，不自行推进游标或重算命中。
const props = defineProps<{
  startText: string
  endText: string
  batchSize: number
  snapshot: SearchSnapshot | null
  error: string | null
  busy: boolean
  canStart: boolean
}>()

const emit = defineEmits<{
  (event: 'update:startText', value: string): void
  (event: 'update:endText', value: string): void
  (event: 'update:batchSize', value: number): void
  (event: 'start'): void
  (event: 'pause'): void
  (event: 'resume'): void
  (event: 'cancel'): void
  (event: 'retry'): void
}>()

const statusLabels: Readonly<Record<SearchStatus | 'idle', string>> = {
  idle: '未开始',
  running: '搜索中',
  pausing: '正在暂停',
  paused: '已暂停',
  completed: '已完成',
  cancelled: '已取消',
  failed: '已失败',
}

const status = computed<SearchStatus | 'idle'>(() => props.snapshot?.status ?? 'idle')
const statusLabel = computed(() => statusLabels[status.value])
const progress = computed(() => {
  const snapshot = props.snapshot
  if (!snapshot || snapshot.total <= 0) return 0
  return Math.min(100, Math.max(0, (snapshot.queried / snapshot.total) * 100))
})
const confirmedText = computed(() => {
  const snapshot = props.snapshot
  if (!snapshot || snapshot.queried <= 0) return '尚无'
  return `${formatSeed(snapshot.range.start)} – ${formatSeed(snapshot.nextSeed - 1)}`
})
const unconfirmedText = computed(() => {
  const snapshot = props.snapshot
  if (!snapshot) return '全部区间'
  if (snapshot.nextSeed > snapshot.range.end) return '无'
  return `${formatSeed(snapshot.nextSeed)} – ${formatSeed(snapshot.range.end)}`
})
const unconfirmedCount = computed(() => {
  const snapshot = props.snapshot
  if (!snapshot) return 0
  return Math.max(0, snapshot.total - snapshot.queried)
})
const isRunning = computed(() => status.value === 'running')
const isPausing = computed(() => status.value === 'pausing')
const isPaused = computed(() => status.value === 'paused')
const isFailed = computed(() => status.value === 'failed')
const isActive = computed(() => isRunning.value || isPausing.value || isPaused.value)
</script>

<template>
  <!-- ~ 区间搜索 -->
  <!-- * 说明：闭区间 [起, 止] 按批提交；进度只按已确认覆盖计算，命中总数单独统计 -->
  <!-- * 交互：开始、暂停、继续、取消、失败续查；暂停在当前批提交后生效，最后一批直接结束 -->
  <!-- * 依赖：仓库搜索任务快照，不直接访问 Worker -->
  <!-- * 边界：单次区间上限 100 万个种子，最多保留前 1000 个命中编号 -->
  <section class="search-panel" aria-labelledby="search-progress-title">
    <header class="panel-heading">
      <div>
        <h2 id="search-progress-title">区间搜索</h2>
        <p class="panel-subtitle">闭区间按批查找命中恒星，仅保留前 {{ formatInteger(1000) }} 个种子编号</p>
      </div>
      <span class="status-tag" :class="`status-${status}`">{{ statusLabel }}</span>
    </header>

    <div class="range-grid">
      <label class="field">
        <span class="field-label">起始种子</span>
        <n-input
          size="small"
          class="type-mono"
          :value="props.startText"
          :disabled="props.busy"
          placeholder="00000000"
          :input-props="{inputmode: 'numeric', autocomplete: 'off', spellcheck: false}"
          aria-label="起始种子"
          @update:value="emit('update:startText', $event)"
        />
      </label>
      <label class="field">
        <span class="field-label">结束种子</span>
        <n-input
          size="small"
          class="type-mono"
          :value="props.endText"
          :disabled="props.busy"
          placeholder="00000063"
          :input-props="{inputmode: 'numeric', autocomplete: 'off', spellcheck: false}"
          aria-label="结束种子"
          @update:value="emit('update:endText', $event)"
        />
      </label>
      <label class="field batch-field">
        <span class="field-label">批次长度</span>
        <n-select
          size="small"
          :value="props.batchSize"
          :options="batchSizeOptions"
          :disabled="props.busy"
          aria-label="批次长度"
          @update:value="emit('update:batchSize', $event)"
        />
      </label>
    </div>

    <div v-if="props.snapshot" class="progress-block">
      <div class="progress-meta">
        <span>已确认 {{ formatInteger(props.snapshot.queried) }} / {{ formatInteger(props.snapshot.total) }}</span>
        <span class="type-mono">{{ progress.toFixed(1) }}%</span>
      </div>
      <div class="progress-track" role="progressbar" :aria-valuemin="0" :aria-valuemax="100" :aria-valuenow="Math.round(progress)" aria-label="区间搜索进度">
        <div class="progress-fill" :class="`fill-${status}`" :style="{width: `${progress}%`}" />
      </div>
      <dl class="range-coverage">
        <div><dt>已确认范围</dt><dd class="type-mono">{{ confirmedText }}</dd></div>
        <div><dt>未查范围</dt><dd class="type-mono">{{ unconfirmedText }}<span v-if="unconfirmedCount > 0">（{{ formatInteger(unconfirmedCount) }} 个）</span></dd></div>
        <div><dt>命中情况</dt><dd>共 {{ formatInteger(props.snapshot.hitCount) }} 个种子，已保留 {{ formatInteger(props.snapshot.hits.length) }} 个</dd></div>
      </dl>
      <p v-if="props.snapshot.truncated" class="truncate-warning">命中超过保留上限，总数继续统计，仅展示前 {{ formatInteger(props.snapshot.hits.length) }} 个命中种子。</p>
      <p v-if="props.snapshot.error" class="failure-note" role="alert">
        <AlertCircle :size="13" />
        <span>{{ props.snapshot.error.message || '搜索失败' }}（可保留已确认范围并从首个未确认种子重试）</span>
      </p>
    </div>

    <div v-if="props.error" class="inline-error" role="alert">
      <AlertCircle :size="14" />
      <span>{{ props.error }}</span>
    </div>

    <div class="search-actions">
      <template v-if="isActive">
        <n-button v-if="isRunning" size="small" type="primary" secondary @click="emit('pause')">
          <template #icon><Pause :size="14" /></template>
          暂停
        </n-button>
        <n-button v-else-if="isPausing" size="small" disabled>
          <template #icon><Pause :size="14" /></template>
          正在暂停…
        </n-button>
        <n-button v-else size="small" type="primary" @click="emit('resume')">
          <template #icon><Play :size="14" /></template>
          继续
        </n-button>
        <n-button size="small" secondary @click="emit('cancel')">
          <template #icon><Square :size="13" /></template>
          取消
        </n-button>
      </template>
      <template v-else-if="isFailed">
        <n-button size="small" type="primary" @click="emit('retry')">
          <template #icon><RotateCcw :size="14" /></template>
          从失败处重试
        </n-button>
        <n-button size="small" secondary :disabled="!props.canStart" @click="emit('start')">重新开始</n-button>
      </template>
      <n-button v-else size="small" type="primary" :disabled="!props.canStart" @click="emit('start')">
        <template #icon><Play :size="14" /></template>
        {{ props.snapshot ? '重新搜索' : '开始搜索' }}
      </n-button>
    </div>

    <p class="panel-note">搜索进行中仍可操作界面和切页；切页会取消当前搜索并释放计算资源，返回后保留输入草稿。</p>
  </section>
</template>

<style scoped lang="scss">
.search-panel { border-top: 1px solid var(--ds-border-default); padding-top: 12px; }
.panel-heading { display: flex; align-items: flex-start; justify-content: space-between; gap: 10px; margin-bottom: 10px; }
h2 { margin: 0; font-size: 14px; font-weight: 600; }
.panel-subtitle { margin: 3px 0 0; color: var(--ds-text-muted); font-size: 11px; line-height: 1.5; }
.status-tag { flex: 0 0 auto; border: 1px solid var(--ds-border-default); border-radius: 2px; padding: 1px 6px; color: var(--ds-text-secondary); font-size: 11px; }
.status-running { border-color: var(--ds-border-strong); color: var(--ds-brand); }
.status-paused, .status-pausing { border-color: var(--ds-warning-border, rgb(148 104 42 / 0.32)); color: var(--ds-warning, #94682a); }
.status-completed { border-color: var(--ds-success-border, rgb(74 117 96 / 0.3)); color: var(--ds-success, #4a7560); }
.status-failed { border-color: var(--ds-danger, #b45454); color: var(--ds-danger, #b45454); }
.range-grid { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 8px 10px; }
.batch-field { grid-column: 1 / -1; }
.field { min-width: 0; }
.field-label { display: block; margin-bottom: 4px; color: var(--ds-text-secondary); font-size: 12px; }
.progress-block { margin-top: 12px; border-top: 1px solid var(--ds-border-subtle); padding-top: 10px; }
.progress-meta { display: flex; align-items: baseline; justify-content: space-between; gap: 8px; margin-bottom: 5px; color: var(--ds-text-secondary); font-size: 11px; }
.progress-track { height: 6px; overflow: hidden; border-radius: 2px; background: var(--ds-hover-bg); }
.progress-fill { height: 100%; background: var(--ds-brand); transition: width 160ms ease; }
.progress-fill.fill-completed { background: var(--ds-success, #4a7560); }
.progress-fill.fill-failed { background: var(--ds-danger, #b45454); }
.progress-fill.fill-cancelled { background: var(--ds-text-muted); }
.progress-fill.fill-paused, .progress-fill.fill-pausing { background: var(--ds-warning, #94682a); }
.range-coverage { display: flex; flex-direction: column; gap: 3px; margin: 9px 0 0; font-size: 11px; }
.range-coverage > div { display: flex; gap: 8px; }
.range-coverage dt { flex: 0 0 auto; min-width: 64px; color: var(--ds-text-muted); }
.range-coverage dd { min-width: 0; margin: 0; color: var(--ds-text-secondary); overflow-wrap: anywhere; }
.truncate-warning { margin: 8px 0 0; color: var(--ds-warning, #94682a); font-size: 11px; line-height: 1.5; }
.failure-note { display: flex; align-items: flex-start; gap: 5px; margin: 8px 0 0; color: var(--ds-danger, #b45454); font-size: 11px; line-height: 1.5; }
.failure-note svg { flex-shrink: 0; margin-top: 2px; }
.inline-error { display: flex; align-items: flex-start; gap: 6px; margin-top: 10px; border-left: 2px solid var(--ds-danger, #b45454); padding: 6px 8px; background: var(--ds-danger-bg, rgb(180 84 84 / 0.08)); color: var(--ds-danger, #b45454); font-size: 12px; line-height: 1.5; }
.inline-error svg { flex-shrink: 0; margin-top: 2px; }
.search-actions { display: flex; flex-wrap: wrap; gap: 8px; margin-top: 12px; }
.panel-note { margin: 9px 0 0; color: var(--ds-text-muted); font-size: 11px; line-height: 1.6; }
.type-mono { font-family: var(--ds-font-mono); }
</style>

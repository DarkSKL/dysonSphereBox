<script setup lang="ts">
import {
  ArrowDown,
  ArrowUp,
  BarChart3,
  Lock,
  PieChart,
  Plus,
  Trash2,
  TrendingUp,
} from '@lucide/vue'
import {computed, ref, watch} from 'vue'
import {validateForumSurveyDraft} from '../../../composables/forum/useForumRichBindings'
import type {ForumSurveyChart, ForumSurveyDraft, ForumSurveyOption} from '../../../types/forum'
import {formatSurveyChartLabel, formatSurveyQuestionTypeLabel} from '../content/forum-block-meta'
import ForumResourcePickerShell from './forum-resource-picker-shell.vue'

// =============== 数据统计收集表指令式配置面板 ===============
// 说明：沿用统一无壳层指令面板（ForumResourcePickerShell）与 _forum-resource-picker 扁平表单原语，
//       使用标准 Naive UI 控件（n-input / n-radio-group / n-select / n-switch / n-date-picker）组织题目、选项与统计规则，无嵌套卡片。
// 交互：支持 2..20 项动态增删与上下排序（末行回车快捷新增）；编辑已有玩家填报（responseCount > 0）的收集表时，
//       顶栏 subbar 明确提示并锁定题型与选项结构，仅开放元数据调整。
// 边界：截止时间自动转换为带本地时区偏移的 RFC3339；提交前经 validateForumSurveyDraft 校验。

const props = withDefaults(defineProps<{
  readonly show: boolean
  readonly initialValue?: ForumSurveyDraft | null
  readonly editingSlot?: string
  readonly lockedResponseCount?: number
  readonly disabled?: boolean
}>(), {
  initialValue: null,
  editingSlot: '',
  lockedResponseCount: 0,
  disabled: false,
})

const emit = defineEmits<{
  (event: 'update:show', value: boolean): void
  (event: 'confirm', draft: ForumSurveyDraft, editingSlot: string): void
}>()

const titleInput = ref('')
const descriptionInput = ref('')
const questionType = ref<ForumSurveyDraft['questionType']>('single')
const maxChoices = ref<number>(0)
const defaultChart = ref<ForumSurveyChart>('pie')
const options = ref<ForumSurveyOption[]>([])
const allowChange = ref(true)
const resultVisibility = ref<ForumSurveyDraft['resultVisibility']>('always')
const deadlineMs = ref<number | null>(null)
const submitAttempted = ref(false)

const isEditing = computed(() => Boolean(props.editingSlot))
const isStructureLocked = computed(() => isEditing.value && props.lockedResponseCount > 0)

const chartOptions = [
  {value: 'pie', label: '饼图', icon: PieChart},
  {value: 'line', label: '折线图', icon: TrendingUp},
  {value: 'bar', label: '分类柱状图', icon: BarChart3},
] as const satisfies ReadonlyArray<{
  readonly value: ForumSurveyChart
  readonly label: string
  readonly icon: typeof PieChart
}>

function nextOptionKey(list: readonly ForumSurveyOption[]): string {
  const used = new Set(list.map((item) => item.key))
  for (let i = 1; i <= 999; i += 1) {
    const candidate = `opt${i}`
    if (!used.has(candidate)) return candidate
  }
  return `opt${Date.now()}`
}

/** 将毫秒时间戳转为带本地时区偏移的 RFC3339 字符串。 */
function formatLocalRfc3339(ms: number | null): string | null {
  if (ms === null || !Number.isFinite(ms)) return null
  const date = new Date(ms)
  if (Number.isNaN(date.getTime())) return null
  const pad = (n: number) => String(n).padStart(2, '0')
  const offsetMin = -date.getTimezoneOffset()
  const sign = offsetMin >= 0 ? '+' : '-'
  const absMin = Math.abs(offsetMin)
  const tzH = pad(Math.floor(absMin / 60))
  const tzM = pad(absMin % 60)
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}T${pad(date.getHours())}:${pad(date.getMinutes())}:${pad(date.getSeconds())}${sign}${tzH}:${tzM}`
}

function resetFromProps(): void {
  submitAttempted.value = false
  if (props.initialValue) {
    titleInput.value = props.initialValue.title || ''
    descriptionInput.value = props.initialValue.description || ''
    questionType.value = props.initialValue.questionType || 'single'
    maxChoices.value = props.initialValue.questionType === 'multi'
      ? props.initialValue.maxChoices
      : 1
    defaultChart.value = props.initialValue.defaultChart || 'pie'
    options.value = props.initialValue.options.length >= 2
      ? props.initialValue.options.map((item) => ({key: item.key, label: item.label}))
      : [
          {key: 'opt1', label: ''},
          {key: 'opt2', label: ''},
        ]
    allowChange.value = props.initialValue.allowChange !== false
    resultVisibility.value = props.initialValue.resultVisibility === 'afterSubmit' ? 'afterSubmit' : 'always'
    const parsed = props.initialValue.deadline ? Date.parse(props.initialValue.deadline) : Number.NaN
    deadlineMs.value = Number.isFinite(parsed) ? parsed : null
    return
  }

  titleInput.value = ''
  descriptionInput.value = ''
  questionType.value = 'single'
  maxChoices.value = 0
  defaultChart.value = 'pie'
  options.value = [
    {key: 'opt1', label: ''},
    {key: 'opt2', label: ''},
    {key: 'opt3', label: ''},
  ]
  allowChange.value = true
  resultVisibility.value = 'always'
  deadlineMs.value = null
}

watch(() => props.show, (visible) => {
  if (visible) resetFromProps()
})

watch(questionType, (nextType, prevType) => {
  if (isStructureLocked.value) return
  if (nextType === 'multi') {
    if (prevType !== 'multi' && maxChoices.value === 1) {
      maxChoices.value = 0
    }
  } else {
    maxChoices.value = 1
    if (nextType === 'numeric' && !isEditing.value && defaultChart.value === 'pie') {
      defaultChart.value = 'line'
    }
  }
})

watch(() => options.value.length, (len) => {
  if (questionType.value === 'multi' && maxChoices.value > len) {
    maxChoices.value = len >= 2 ? len : 0
  }
})

const multiLimitOptions = computed(() => {
  const list: Array<{label: string; value: number}> = [{label: '不限选择项数', value: 0}]
  for (let count = 2; count <= options.value.length; count += 1) {
    list.push({label: `最多选 ${count} 项`, value: count})
  }
  return list
})

function addOption(): void {
  if (props.disabled || isStructureLocked.value || options.value.length >= 20) return
  options.value.push({key: nextOptionKey(options.value), label: ''})
}

function handleOptionEnter(idx: number): void {
  if (idx === options.value.length - 1 && options.value.length < 20) {
    addOption()
  }
}

function removeOption(index: number): void {
  if (props.disabled || isStructureLocked.value || options.value.length <= 2) return
  options.value.splice(index, 1)
}

function moveOption(index: number, delta: -1 | 1): void {
  if (props.disabled || isStructureLocked.value) return
  const target = index + delta
  if (target < 0 || target >= options.value.length) return
  const [moved] = options.value.splice(index, 1)
  options.value.splice(target, 0, moved)
}

const assembledDraft = computed<ForumSurveyDraft>(() => ({
  title: titleInput.value.trim(),
  description: descriptionInput.value.trim(),
  questionType: questionType.value,
  maxChoices: questionType.value === 'multi' ? maxChoices.value : 1,
  defaultChart: defaultChart.value,
  options: options.value.map((item) => ({key: item.key, label: item.label.trim()})),
  allowChange: allowChange.value,
  resultVisibility: resultVisibility.value,
  deadline: formatLocalRfc3339(deadlineMs.value),
}))

const liveError = computed(() => validateForumSurveyDraft(assembledDraft.value))
const filledOptionCount = computed(() => options.value.filter((item) => item.label.trim().length > 0).length)

function handleConfirm(): void {
  submitAttempted.value = true
  if (liveError.value) return
  emit('confirm', assembledDraft.value, props.editingSlot)
  emit('update:show', false)
}
</script>

<template>
  <!-- ~ 数据统计收集表指令式配置面板 -->
  <!-- * 说明：采用统一无壳层指令面板与扁平细线表单分区，配置标题、说明、题型、选项排序、默认图表及填报规则 -->
  <!-- * 交互：支持 2..20 项动态增删与上下调整；已有玩家填报时通过顶栏警示条提示并锁定题型与选项结构 -->
  <!-- * 依赖：ForumResourcePickerShell 与 validateForumSurveyDraft -->
  <!-- * 边界：提交前实时校验必填字段、选项数量与截止时间格式，错误通过内联状态条提示 -->
  <ForumResourcePickerShell
    :show="show"
    :title="isEditing ? '编辑数据统计收集表' : '插入数据统计收集表'"
    size="wide"
    @update:show="emit('update:show', $event)"
  >
    <template #icon>
      <BarChart3 :size="15" :stroke-width="1.9" />
    </template>

    <!-- 已有填报锁定提醒细条 -->
    <template v-if="isStructureLocked" #subbar>
      <div class="rp-subbar is-warn" role="status">
        <Lock :size="13" aria-hidden="true" />
        <span class="rp-subbar-path">
          已有 {{ lockedResponseCount }} 位玩家填报，题型与选项结构已锁定；当前可修改标题、说明、默认图表、修改权限、可见性与截止时间。
        </span>
      </div>
    </template>

    <div class="rp-form-pane survey-pane">
      <!-- 1. 题目与说明 -->
      <div class="rp-field">
        <div class="rp-field-head">
          <label class="rp-field-label" for="forum-survey-title-input">收集表标题</label>
          <span class="rp-field-meta">必填 · {{ Array.from(titleInput).length }}/120</span>
        </div>
        <n-input
          id="forum-survey-title-input"
          v-model:value="titleInput"
          size="small"
          placeholder="例如：后期主力发电方式调研 / 蓝图产出规模统计"
          :maxlength="120"
          clearable
          :disabled="disabled"
          :status="submitAttempted && !titleInput.trim() ? 'error' : undefined"
        />
      </div>

      <div class="rp-field">
        <div class="rp-field-head">
          <label class="rp-field-label" for="forum-survey-desc-input">补充说明（可选）</label>
          <span class="rp-field-meta">{{ Array.from(descriptionInput).length }}/500</span>
        </div>
        <n-input
          id="forum-survey-desc-input"
          v-model:value="descriptionInput"
          type="textarea"
          size="small"
          :autosize="{minRows: 1, maxRows: 2}"
          placeholder="简述统计口径或参与说明，帮助玩家更准确填报…"
          :maxlength="500"
          :disabled="disabled"
        />
      </div>

      <!-- 2. 收集方式与选项结构 -->
      <div class="survey-divider" />

      <div class="rp-field">
        <div class="rp-field-head">
          <span class="rp-field-label">收集方式</span>
          <span v-if="isStructureLocked" class="rp-field-meta is-locked">已锁定</span>
          <span v-else class="rp-field-meta">结构化题型便于高质量图表汇总</span>
        </div>
        <div class="survey-inline-controls">
          <n-radio-group v-model:value="questionType" size="small" :disabled="disabled || isStructureLocked">
            <n-radio-button value="single">单选分类</n-radio-button>
            <n-radio-button value="multi">多选分类</n-radio-button>
            <n-radio-button value="numeric">数值分档</n-radio-button>
          </n-radio-group>

          <n-select
            v-if="questionType === 'multi'"
            v-model:value="maxChoices"
            size="small"
            class="multi-limit-select"
            :options="multiLimitOptions"
            :disabled="disabled || isStructureLocked"
          />
        </div>
      </div>

      <div class="rp-field">
        <div class="rp-field-head">
          <span class="rp-field-label">
            {{ questionType === 'numeric' ? '分档选项列表' : '统计选项列表' }}
          </span>
          <div class="options-head-right">
            <span class="rp-field-meta type-mono">{{ options.length }} / 20 项</span>
            <button
              v-if="!isStructureLocked"
              type="button"
              class="rp-command-btn add-opt-link"
              :disabled="disabled || options.length >= 20"
              @click="addOption"
            >
              <Plus :size="13" />
              <span>添加选项</span>
            </button>
          </div>
        </div>

        <div class="options-list">
          <div v-for="(opt, idx) in options" :key="opt.key" class="option-row">
            <span class="option-idx type-mono">{{ String(idx + 1).padStart(2, '0') }}</span>
            <n-input
              v-model:value="opt.label"
              size="small"
              :placeholder="questionType === 'numeric' ? `档位 ${idx + 1}（如 1–5 GW）` : `选项 ${idx + 1}`"
              :maxlength="60"
              :disabled="disabled || isStructureLocked"
              :status="submitAttempted && !opt.label.trim() ? 'error' : undefined"
              @keyup.enter="handleOptionEnter(idx)"
            />
            <div class="option-ops">
              <button
                type="button"
                class="rp-command-btn"
                title="上移"
                aria-label="上移选项"
                :disabled="disabled || isStructureLocked || idx === 0"
                @click="moveOption(idx, -1)"
              >
                <ArrowUp :size="13" />
              </button>
              <button
                type="button"
                class="rp-command-btn"
                title="下移"
                aria-label="下移选项"
                :disabled="disabled || isStructureLocked || idx === options.length - 1"
                @click="moveOption(idx, 1)"
              >
                <ArrowDown :size="13" />
              </button>
              <button
                type="button"
                class="rp-command-btn opt-del-btn"
                title="删除选项"
                aria-label="删除选项"
                :disabled="disabled || isStructureLocked || options.length <= 2"
                @click="removeOption(idx)"
              >
                <Trash2 :size="13" />
              </button>
            </div>
          </div>
        </div>
      </div>

      <!-- 3. 展示图表与填报规则（扁平键值行，零嵌套卡片） -->
      <div class="survey-divider" />

      <div class="settings-list">
        <div class="setting-row">
          <div class="setting-copy">
            <span class="rp-field-label">默认首显图表</span>
            <span class="rp-field-meta">读者可在帖内自由切换三种图表</span>
          </div>
          <div class="chart-btn-group" role="radiogroup" aria-label="默认首显图表">
            <button
              v-for="item in chartOptions"
              :key="item.value"
              type="button"
              role="radio"
              class="chart-choice-btn"
              :class="{'is-active': defaultChart === item.value}"
              :aria-checked="defaultChart === item.value"
              :disabled="disabled"
              @click="defaultChart = item.value"
            >
              <component :is="item.icon" :size="14" :stroke-width="1.9" aria-hidden="true" />
              <span>{{ item.label }}</span>
            </button>
          </div>
        </div>

        <div class="setting-row">
          <div class="setting-copy">
            <span class="rp-field-label">结果可见性</span>
            <span class="rp-field-meta">提交后可见可有效防止跟风填报</span>
          </div>
          <n-radio-group v-model:value="resultVisibility" size="small" :disabled="disabled">
            <n-radio-button value="always">全员实时可见</n-radio-button>
            <n-radio-button value="afterSubmit">提交后可见</n-radio-button>
          </n-radio-group>
        </div>

        <div class="setting-row">
          <div class="setting-copy">
            <span class="rp-field-label">允许修改答案</span>
            <span class="rp-field-meta">开启后玩家可随时调整自己的选项</span>
          </div>
          <n-switch v-model:value="allowChange" size="small" :disabled="disabled" />
        </div>

        <div class="setting-row">
          <div class="setting-copy">
            <span class="rp-field-label">截止时间（可选）</span>
            <span class="rp-field-meta">到期自动停止填报并向全员公开统计</span>
          </div>
          <n-date-picker
            v-model:value="deadlineMs"
            type="datetime"
            size="small"
            placement="top-end"
            clearable
            placeholder="不设截止时间"
            class="deadline-picker"
            :disabled="disabled"
          />
        </div>
      </div>

      <div v-if="submitAttempted && liveError" class="rp-inline-status is-error" role="alert">
        {{ liveError }}
      </div>
    </div>

    <template #inspector>
      <div class="rp-inspector">
        <div class="rp-inspector-main">
          <span class="rp-inspector-title">{{ titleInput.trim() || '未命名收集表' }}</span>
          <span class="rp-inspector-sep" aria-hidden="true">·</span>
          <span class="rp-inspector-muted">{{ formatSurveyQuestionTypeLabel(questionType, maxChoices) }}</span>
          <span class="rp-inspector-sep" aria-hidden="true">·</span>
          <span class="rp-inspector-metric">
            有效选项 <strong class="type-mono">{{ filledOptionCount }}/{{ options.length }}</strong>
          </span>
          <span class="rp-inspector-sep" aria-hidden="true">·</span>
          <span class="rp-inspector-muted">默认{{ formatSurveyChartLabel(defaultChart) }}</span>
        </div>
      </div>
    </template>

    <template #footer-hint>
      <span class="rp-inspector-muted">每账号限填 1 次，由服务端实时聚合</span>
    </template>

    <template #footer-right>
      <n-button size="small" secondary :disabled="disabled" @click="emit('update:show', false)">取消</n-button>
      <n-button size="small" type="primary" :disabled="disabled" @click="handleConfirm">
        {{ isEditing ? '保存收集表' : '插入到正文' }}
      </n-button>
    </template>
  </ForumResourcePickerShell>
</template>

<style scoped lang="scss">
@use '../../../styles/forum-resource-picker';

.survey-pane {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  padding: 12px 16px;
  gap: 10px;
}

.survey-divider {
  height: 1px;
  background: var(--ds-border-subtle);
  flex-shrink: 0;
}

.is-locked {
  color: var(--ds-warning);
}

.survey-inline-controls {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
}

.multi-limit-select {
  width: 156px;
}

.options-head-right {
  display: inline-flex;
  align-items: center;
  gap: 8px;
}

.add-opt-link {
  color: var(--ds-brand);
  font-weight: 500;
}

.options-list {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.option-row {
  display: flex;
  align-items: center;
  gap: 6px;
}

.option-idx {
  width: 20px;
  font-size: 11px;
  color: var(--ds-text-muted);
  text-align: right;
  flex-shrink: 0;
}

.option-ops {
  display: inline-flex;
  align-items: center;
  gap: 2px;
  flex-shrink: 0;
}

.opt-del-btn:hover:not(:disabled) {
  background: var(--ds-error-bg);
  color: var(--ds-error);
}

.settings-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.setting-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
}

.setting-copy {
  display: flex;
  flex-direction: column;
  gap: 1px;
  min-width: 0;
}

.chart-btn-group {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}

.chart-choice-btn {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 28px;
  padding: 0 10px;
  border: 1px solid var(--ds-border-default);
  border-radius: 4px;
  background: var(--ds-bg-panel-elevated);
  color: var(--ds-text-secondary);
  font: inherit;
  font-size: 12px;
  font-weight: 500;
  line-height: 1;
  white-space: nowrap;
  cursor: pointer;
  transition: border-color 140ms ease, background-color 140ms ease, color 140ms ease;

  &:hover:not(:disabled) {
    border-color: var(--ds-border-strong);
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }

  &:focus-visible {
    outline: 1.5px solid var(--ds-brand);
    outline-offset: 1px;
  }

  &.is-active {
    border-color: var(--ds-brand);
    background: var(--ds-active-bg);
    color: var(--ds-brand);
    font-weight: 600;
  }

  &:disabled {
    opacity: 0.45;
    cursor: not-allowed;
  }
}

.deadline-picker {
  width: 200px;
  flex-shrink: 0;
}
</style>

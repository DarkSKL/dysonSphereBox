<script setup lang="ts">
import {
  AlertCircle,
  BarChart3,
  Check,
  Clock,
  EyeOff,
  Lock,
  PieChart,
  Play,
  Square,
  TrendingUp,
  Users,
} from '@lucide/vue'
import type {EChartsOption} from 'echarts'
import {BarChart, LineChart, PieChart as EChartsPieChart} from 'echarts/charts'
import {GraphicComponent, GridComponent, LegendComponent, TitleComponent, TooltipComponent} from 'echarts/components'
import {graphic, use} from 'echarts/core'
import {CanvasRenderer} from 'echarts/renderers'
import {useThemeVars} from 'naive-ui'
import {computed, onMounted, ref, watch} from 'vue'
import VChart from 'vue-echarts'
import {useThemeMode} from '../../../composables/useThemeMode'
import type {
  ForumBlockState,
  ForumPostSurvey,
  ForumSurveyChart,
  ForumSurveyDraft,
  ForumSurveyState,
} from '../../../types/forum'
import {formatSurveyQuestionTypeLabel} from './forum-block-meta'

// =============== 帖子正文互动数据统计收集表卡片 ===============
// 说明：复用内置 ECharts + vue-echarts 渲染饼图、折线图、分类柱状图三种统计视图，并承载登录玩家填报与作者开关收集动作。
// 交互：支持单选/多选/数值分档填报与修改答案；防跟风模式（afterSubmit）在未提交前隐藏图表与具体票数；图表随日夜主题自动切换配色。
// 边界：下架或不可用状态渲染克制虚线占位；折线图在非数值分档且每日趋势不足 2 天时平稳提示并兼容展示。

use([EChartsPieChart, LineChart, BarChart, GridComponent, TooltipComponent, LegendComponent, TitleComponent, GraphicComponent, CanvasRenderer])

const props = withDefaults(defineProps<{
  readonly state?: ForumBlockState
  readonly survey?: ForumPostSurvey
  readonly isAuthor?: boolean
  readonly pending?: boolean
  readonly previewDraft?: ForumSurveyDraft
}>(), {
  state: 'visible',
  survey: undefined,
  isAuthor: false,
  pending: false,
  previewDraft: undefined,
})

const emit = defineEmits<{
  (event: 'submit', surveyId: number, choices: string[]): void
  (event: 'toggle-state', surveyId: number, nextState: ForumSurveyState): void
}>()

const {isDarkMode} = useThemeMode()
const themeVars = useThemeVars()

// =============== Canvas 字体就绪同步 ===============
// 说明：ECharts Canvas 无法直接读取 CSS var(...)，读取计算后的字族并在 Oxanium 加载后刷新刻度字体。
const uiFontFamily = ref('Source Han Sans SC, sans-serif')
const displayFontFamily = ref('Oxanium, Source Han Sans SC, sans-serif')

onMounted(() => {
  const rootStyle = getComputedStyle(document.documentElement)
  const ui = rootStyle.getPropertyValue('--ds-font-ui').trim()
  const display = rootStyle.getPropertyValue('--ds-font-display').trim()
  if (ui) uiFontFamily.value = ui
  if (display) displayFontFamily.value = display
  void document.fonts?.load('500 12px Oxanium').then(() => {
    if (display) displayFontFamily.value = display
  }).catch(() => undefined)
})

// =============== 状态与填报选择管理 ===============
const isPreview = computed(() => Boolean(props.previewDraft && !props.survey))
const isUnavailable = computed(() => (
  !isPreview.value && (props.state === 'takenDown' || props.state === 'unavailable' || !props.survey)
))
const unavailableText = computed(() => (
  props.state === 'takenDown' ? '该数据统计收集表已被版务下架' : '收集表暂不可用'
))

const activeChart = ref<ForumSurveyChart>(props.survey?.defaultChart ?? props.previewDraft?.defaultChart ?? 'pie')
const selectedChoices = ref<string[]>([...(props.survey?.myChoices ?? [])])

watch(() => props.survey?.id, () => {
  if (props.survey) {
    activeChart.value = props.survey.defaultChart || 'pie'
    selectedChoices.value = [...(props.survey.myChoices ?? [])]
  }
})

watch(() => props.survey?.myChoices, (next) => {
  selectedChoices.value = [...(next ?? [])]
}, {deep: true})

const statusBadge = computed<{label: string; tone: 'active' | 'closed' | 'expired'}>(() => {
  if (!props.survey) return {label: '预览', tone: 'active'}
  if (props.survey.state === 'closed') return {label: '已关闭', tone: 'closed'}
  if (props.survey.isExpired) return {label: '已截止', tone: 'expired'}
  return {label: '进行中', tone: 'active'}
})

const formattedDeadline = computed(() => {
  const raw = props.survey?.deadline ?? props.previewDraft?.deadline
  if (!raw) return ''
  const date = new Date(raw)
  if (Number.isNaN(date.getTime())) return ''
  return date.toLocaleString('zh-CN', {
    hour12: false,
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
  })
})

const isMulti = computed(() => (props.survey?.questionType ?? props.previewDraft?.questionType) === 'multi')
const maxMultiChoices = computed(() => {
  const limit = props.survey?.maxChoices ?? props.previewDraft?.maxChoices ?? 0
  return isMulti.value ? limit : 1
})

const selectionUnchanged = computed(() => {
  const prev = props.survey?.myChoices ?? []
  if (!props.survey?.hasSubmitted) return false
  if (prev.length !== selectedChoices.value.length) return false
  const prevSet = new Set(prev)
  return selectedChoices.value.every((key) => prevSet.has(key))
})

const canClickSubmit = computed(() => (
  Boolean(props.survey?.canSubmit)
  && !props.pending
  && selectedChoices.value.length > 0
  && !selectionUnchanged.value
))

function isOptionSelected(key: string): boolean {
  return selectedChoices.value.includes(key)
}

function isOptionDisabled(key: string): boolean {
  if (!props.survey?.canSubmit || props.pending) return true
  if (!isMulti.value || maxMultiChoices.value <= 0) return false
  return !isOptionSelected(key) && selectedChoices.value.length >= maxMultiChoices.value
}

function toggleChoice(key: string): void {
  if (!props.survey?.canSubmit || props.pending) return
  if (!isMulti.value) {
    selectedChoices.value = [key]
    return
  }
  const idx = selectedChoices.value.indexOf(key)
  if (idx >= 0) {
    selectedChoices.value = selectedChoices.value.filter((item) => item !== key)
    return
  }
  if (maxMultiChoices.value > 0 && selectedChoices.value.length >= maxMultiChoices.value) return
  selectedChoices.value = [...selectedChoices.value, key]
}

function handleSubmit(): void {
  if (!props.survey || !canClickSubmit.value) return
  emit('submit', props.survey.id, [...selectedChoices.value])
}

function handleToggleState(): void {
  if (!props.survey || !props.isAuthor || props.pending || props.survey.state === 'takenDown') return
  const next: ForumSurveyState = props.survey.state === 'closed' ? 'visible' : 'closed'
  emit('toggle-state', props.survey.id, next)
}

// =============== ECharts 昼/夜双主题色板与图表配置 ===============
const LIGHT_PALETTE = [
  '#262930',
  '#2d7f76',
  '#b47c2d',
  '#4e6796',
  '#6c8a57',
  '#a65a5e',
  '#766294',
  '#557d8a',
  '#8f6a47',
  '#5d6470',
]

const DARK_PALETTE = [
  '#4cc2ff',
  '#3ee0b0',
  '#ffc15a',
  '#a78bfa',
  '#ff7a90',
  '#60a5fa',
  '#34d399',
  '#fbbf24',
  '#f472b6',
  '#38bdf8',
]

function withAlpha(hexColor: string, alpha: number): string {
  const hex = /^#([0-9a-f]{6})$/i.exec(hexColor)?.[1]
  if (!hex) return hexColor
  const r = Number.parseInt(hex.slice(0, 2), 16)
  const g = Number.parseInt(hex.slice(2, 4), 16)
  const b = Number.parseInt(hex.slice(4, 6), 16)
  return `rgba(${r}, ${g}, ${b}, ${alpha})`
}

const stats = computed(() => props.survey?.stats ?? null)
const optionCounts = computed(() => stats.value?.optionCounts ?? [])
const dailySeries = computed(() => stats.value?.dailySeries ?? [])

const lineChartHint = computed(() => {
  if (!props.survey || activeChart.value !== 'line') return ''
  if (props.survey.questionType === 'numeric') return '按数值分档顺序展示玩家分布曲线'
  if (dailySeries.value.length === 0) return '暂无每日参与趋势记录'
  if (dailySeries.value.length === 1) return '当前仅收集到 1 天数据，后续持续填报后将形成多日趋势折线'
  return '按日期统计每日填报人次趋势'
})

const chartHeightPx = computed(() => {
  if (activeChart.value === 'bar') {
    return Math.max(216, optionCounts.value.length * 40 + 42)
  }
  return 248
})

function truncateAxisLabel(text: string, maxLen = 12): string {
  const chars = Array.from(text)
  return chars.length > maxLen ? `${chars.slice(0, maxLen - 1).join('')}…` : text
}

const chartOption = computed<EChartsOption>(() => {
  const dark = isDarkMode.value
  const palette = dark ? DARK_PALETTE : LIGHT_PALETTE
  const textPrimary = dark ? '#eceef8' : '#18181a'
  const textSecondary = dark ? '#a6b0c8' : '#58585d'
  const textMuted = dark ? '#7e8ba8' : '#707072'
  const splitLineColor = dark ? 'rgba(148, 173, 224, 0.14)' : 'rgba(0, 0, 0, 0.08)'
  const axisLineColor = dark ? 'rgba(148, 173, 224, 0.24)' : 'rgba(0, 0, 0, 0.14)'
  const tooltipBg = dark ? '#0f1624' : '#f8f8f8'
  const tooltipBorder = dark ? 'rgba(130, 170, 235, 0.28)' : 'rgba(0, 0, 0, 0.14)'
  const panelBg = dark ? '#0a0f1a' : '#f3f3f3'
  const uiFont = uiFontFamily.value || themeVars.value.fontFamily
  const numFont = displayFontFamily.value || uiFont

  const baseTooltip = {
    confine: true,
    backgroundColor: tooltipBg,
    borderColor: tooltipBorder,
    borderWidth: 1,
    padding: [8, 12],
    textStyle: {color: textPrimary, fontSize: 12, fontFamily: uiFont},
    extraCssText: 'border-radius: 4px; box-shadow: 0 6px 18px rgba(0,0,0,0.16);',
  }

  // 1. 饼图（环形占比 + 百分比图例）
  if (activeChart.value === 'pie') {
    const items = optionCounts.value
    const total = stats.value?.totalResponses ?? 0
    return {
      color: palette,
      animationDuration: 360,
      backgroundColor: 'transparent',
      tooltip: {
        ...baseTooltip,
        trigger: 'item',
        formatter: (params: unknown) => {
          const p = params as {name?: string; value?: number; percent?: number; data?: {percent?: number}}
          const pct = p.data?.percent ?? p.percent ?? 0
          return `<div style="font-weight:600;margin-bottom:3px;">${p.name ?? ''}</div><div>${p.value ?? 0} 票（${Number(pct).toFixed(1)}%）</div>`
        },
      },
      legend: {
        type: 'scroll',
        orient: 'vertical',
        right: 8,
        top: 'middle',
        itemWidth: 10,
        itemHeight: 10,
        itemGap: 10,
        pageIconColor: textSecondary,
        pageTextStyle: {color: textMuted, fontFamily: numFont, fontSize: 11},
        textStyle: {
          color: textSecondary,
          fontFamily: uiFont,
          fontSize: 12,
          rich: {
            name: {color: textPrimary, fontSize: 12, fontFamily: uiFont},
            pct: {color: textMuted, fontSize: 11.5, fontFamily: numFont, padding: [0, 0, 0, 6]},
          },
        },
        formatter: (name: string) => {
          const hit = items.find((item) => item.label === name)
          const pct = hit ? `${hit.percent.toFixed(1)}%` : '0%'
          return `{name|${truncateAxisLabel(name, 14)}}{pct|${pct}}`
        },
      },
      title: {
        text: String(total),
        subtext: '参与人次',
        left: '29.2%',
        top: '39%',
        textAlign: 'center',
        itemGap: 4,
        textStyle: {
          color: textPrimary,
          fontFamily: numFont,
          fontSize: 22,
          fontWeight: 700,
        },
        subtextStyle: {
          color: textMuted,
          fontFamily: uiFont,
          fontSize: 11,
        },
      },
      series: [
        {
          name: props.survey?.title || '统计结果',
          type: 'pie',
          radius: ['46%', '74%'],
          center: ['30%', '50%'],
          avoidLabelOverlap: true,
          padAngle: 2,
          itemStyle: {
            borderRadius: 3,
            borderColor: panelBg,
            borderWidth: 2,
          },
          label: {show: false},
          emphasis: {
            scale: true,
            scaleSize: 4,
          },
          data: items.map((item) => ({
            name: item.label,
            value: item.count,
            percent: item.percent,
          })),
        },
      ],
    }
  }

  // 2. 折线图（数值分档：按档位分布曲线；单/多选：按日趋势曲线）
  if (activeChart.value === 'line') {
    const isNumeric = props.survey?.questionType === 'numeric'
    const lineColor = palette[0]
    const labels = isNumeric
      ? optionCounts.value.map((item) => item.label)
      : dailySeries.value.map((item) => item.date.slice(5))
    const values = isNumeric
      ? optionCounts.value.map((item) => item.count)
      : dailySeries.value.map((item) => item.count)

    return {
      color: [lineColor],
      animationDuration: 360,
      backgroundColor: 'transparent',
      grid: {left: 16, right: 20, top: 24, bottom: 26, containLabel: true},
      tooltip: {
        ...baseTooltip,
        trigger: 'axis',
        axisPointer: {type: 'line', lineStyle: {color: textMuted, type: 'dashed'}},
        formatter: (params: unknown) => {
          const list = Array.isArray(params) ? params : [params]
          const first = list[0] as {dataIndex?: number; value?: number} | undefined
          const idx = first?.dataIndex ?? 0
          if (isNumeric) {
            const opt = optionCounts.value[idx]
            if (!opt) return ''
            return `<div style="font-weight:600;margin-bottom:3px;">${opt.label}</div><div>${opt.count} 人（${opt.percent.toFixed(1)}%）</div>`
          }
          const day = dailySeries.value[idx]
          if (!day) return ''
          return `<div style="font-weight:600;margin-bottom:3px;">${day.date}</div><div>当日填报：${day.count} 人</div>`
        },
      },
      xAxis: {
        type: 'category',
        data: labels.map((l) => truncateAxisLabel(l, 10)),
        boundaryGap: labels.length <= 1,
        axisLine: {lineStyle: {color: axisLineColor}},
        axisTick: {show: false},
        axisLabel: {color: textMuted, fontFamily: isNumeric ? uiFont : numFont, fontSize: 11, margin: 10},
      },
      yAxis: {
        type: 'value',
        min: 0,
        minInterval: 1,
        axisLine: {show: false},
        axisTick: {show: false},
        axisLabel: {color: textMuted, fontFamily: numFont, fontSize: 11},
        splitLine: {lineStyle: {color: splitLineColor, type: 'dashed'}},
      },
      series: [
        {
          name: isNumeric ? '分档人数' : '每日参与',
          type: 'line',
          data: values,
          smooth: 0.32,
          showSymbol: true,
          symbol: 'circle',
          symbolSize: 7,
          itemStyle: {
            color: lineColor,
            borderColor: panelBg,
            borderWidth: 2,
          },
          lineStyle: {color: lineColor, width: 2.2},
          areaStyle: {
            color: new graphic.LinearGradient(0, 0, 0, 1, [
              {offset: 0, color: withAlpha(lineColor, dark ? 0.28 : 0.16)},
              {offset: 1, color: withAlpha(lineColor, 0.01)},
            ]),
          },
        },
      ],
    }
  }

  // 3. 分类柱状图（水平横向对比，清晰呈现票数与百分比）
  const ordered = [...optionCounts.value].reverse()
  const maxCount = Math.max(1, ...ordered.map((item) => item.count))
  return {
    animationDuration: 360,
    backgroundColor: 'transparent',
    grid: {left: 12, right: 86, top: 14, bottom: 14, containLabel: true},
    tooltip: {
      ...baseTooltip,
      trigger: 'axis',
      axisPointer: {type: 'shadow'},
      formatter: (params: unknown) => {
        const list = Array.isArray(params) ? params : [params]
        const first = list[0] as {dataIndex?: number} | undefined
        const opt = ordered[first?.dataIndex ?? 0]
        if (!opt) return ''
        return `<div style="font-weight:600;margin-bottom:3px;">${opt.label}</div><div>${opt.count} 票（${opt.percent.toFixed(1)}%）</div>`
      },
    },
    xAxis: {
      type: 'value',
      min: 0,
      max: Math.ceil(maxCount * 1.12),
      show: false,
    },
    yAxis: {
      type: 'category',
      data: ordered.map((item) => truncateAxisLabel(item.label, 14)),
      axisLine: {show: false},
      axisTick: {show: false},
      axisLabel: {
        color: textPrimary,
        fontFamily: uiFont,
        fontSize: 12,
        margin: 10,
      },
    },
    series: [
      {
        name: '票数',
        type: 'bar',
        barWidth: 16,
        showBackground: true,
        backgroundStyle: {
          color: dark ? 'rgba(255, 255, 255, 0.045)' : 'rgba(0, 0, 0, 0.045)',
          borderRadius: 3,
        },
        data: ordered.map((item, idx) => ({
          value: item.count,
          percent: item.percent,
          itemStyle: {
            color: palette[(ordered.length - 1 - idx) % palette.length],
            borderRadius: [0, 3, 3, 0],
          },
        })),
        label: {
          show: true,
          position: 'right',
          distance: 8,
          color: textSecondary,
          fontFamily: numFont,
          fontSize: 11.5,
          formatter: (params: unknown) => {
            const p = params as {value?: number; data?: {percent?: number}}
            return `${p.value ?? 0} 票 · ${Number(p.data?.percent ?? 0).toFixed(1)}%`
          },
        },
      },
    ],
  }
})
</script>

<template>
  <!-- ~ 数据统计收集表互动卡片 -->
  <!-- * 说明：展示收集表题目、状态、选项填报表单与内置 ECharts 饼图/折线图/分类柱状图统计区 -->
  <!-- * 交互：登录玩家点选选项并提交或修改答案，图表即时刷新；作者本人可一键关闭/重开收集 -->
  <!-- * 依赖：echarts/vue-echarts、useThemeMode、useForumState 的 submitSurveyResponse 与 setSurveyState -->
  <!-- * 边界：防跟风未填态隐藏票数与图表；下架态渲染克制虚线提示；源码预览态仅展示题目结构 -->
  <section class="forum-survey-card" :class="{'is-unavailable': isUnavailable}">
    <!-- 下架或不可用占位 -->
    <div v-if="isUnavailable" class="survey-placeholder" role="status">
      <AlertCircle :size="15" aria-hidden="true" />
      <span>{{ unavailableText }}</span>
    </div>

    <!-- 源码预览态简版 -->
    <div v-else-if="isPreview && previewDraft" class="survey-body">
      <header class="survey-header">
        <div class="header-main">
          <div class="title-row">
            <span class="kind-chip">收集表预览</span>
            <h4 class="survey-title">{{ previewDraft.title }}</h4>
          </div>
          <p v-if="previewDraft.description" class="survey-desc">{{ previewDraft.description }}</p>
          <div class="meta-strip">
            <span>{{ formatSurveyQuestionTypeLabel(previewDraft.questionType, previewDraft.maxChoices) }}</span>
            <span class="dot">·</span>
            <span>{{ previewDraft.resultVisibility === 'afterSubmit' ? '提交后可见' : '全员实时可见' }}</span>
            <span class="dot">·</span>
            <span>{{ previewDraft.allowChange ? '允许修改答案' : '单次锁定' }}</span>
          </div>
        </div>
      </header>
      <div class="preview-options">
        <div v-for="(opt, idx) in previewDraft.options" :key="opt.key" class="preview-opt-row">
          <span class="opt-num type-mono">{{ String(idx + 1).padStart(2, '0') }}</span>
          <span>{{ opt.label }}</span>
        </div>
      </div>
    </div>

    <!-- 正式阅读与互动收集表 -->
    <div v-else-if="survey" class="survey-body">
      <header class="survey-header">
        <div class="header-main">
          <div class="title-row">
            <span class="kind-chip">{{ formatSurveyQuestionTypeLabel(survey.questionType, survey.maxChoices) }}</span>
            <span class="state-chip" :class="`is-${statusBadge.tone}`">{{ statusBadge.label }}</span>
            <h4 class="survey-title">{{ survey.title }}</h4>
          </div>
          <p v-if="survey.description" class="survey-desc">{{ survey.description }}</p>
          <div class="meta-strip">
            <span class="meta-item">
              <Users :size="12.5" aria-hidden="true" />
              <strong class="type-display">{{ survey.responseCount }}</strong> 人参与
            </span>
            <template v-if="formattedDeadline">
              <span class="dot">·</span>
              <span class="meta-item">
                <Clock :size="12.5" aria-hidden="true" />
                <span>截止 <time class="type-mono">{{ formattedDeadline }}</time></span>
              </span>
            </template>
            <span class="dot">·</span>
            <span>{{ survey.allowChange ? '可修改答案' : '提交后锁定' }}</span>
          </div>
        </div>

        <div v-if="isAuthor && survey.state !== 'takenDown'" class="header-actions">
          <n-button
            size="tiny"
            secondary
            :loading="pending"
            :disabled="pending"
            @click="handleToggleState"
          >
            <template #icon>
              <Play v-if="survey.state === 'closed'" :size="12" />
              <Square v-else :size="12" />
            </template>
            {{ survey.state === 'closed' ? '重新开启' : '关闭收集' }}
          </n-button>
        </div>
      </header>

      <!-- 填报表单区 -->
      <div v-if="survey.canSubmit || survey.hasSubmitted" class="survey-vote-panel">
        <div class="vote-options" :role="isMulti ? 'group' : 'radiogroup'" :aria-label="survey.title">
          <button
            v-for="(opt, idx) in survey.options"
            :key="opt.key"
            type="button"
            class="vote-option-btn"
            :class="{
              'is-selected': isOptionSelected(opt.key),
              'is-readonly': !survey.canSubmit,
            }"
            :disabled="isOptionDisabled(opt.key)"
            :aria-pressed="isOptionSelected(opt.key)"
            @click="toggleChoice(opt.key)"
          >
            <span class="vote-indicator" :class="{'is-multi': isMulti, 'is-checked': isOptionSelected(opt.key)}" aria-hidden="true">
              <Check v-if="isOptionSelected(opt.key)" :size="11" :stroke-width="2.6" />
            </span>
            <span class="vote-index type-mono">{{ String.fromCharCode(65 + (idx % 26)) }}</span>
            <span class="vote-label">{{ opt.label }}</span>
            <span v-if="survey.myChoices.includes(opt.key)" class="my-choice-tag">我的选择</span>
          </button>
        </div>

        <div class="vote-footer">
          <span class="vote-hint">
            <template v-if="survey.canSubmit">
              <template v-if="isMulti">
                {{ maxMultiChoices > 0 ? `最多可选 ${maxMultiChoices} 项（已选 ${selectedChoices.length} 项）` : `可多选（已选 ${selectedChoices.length} 项）` }}
              </template>
              <template v-else>
                {{ survey.hasSubmitted ? '已提交统计，选择新选项后可修改答案' : '请选择 1 项后提交参与统计' }}
              </template>
            </template>
            <template v-else-if="survey.hasSubmitted && !survey.allowChange">
              <Lock :size="12" class="inline-icon" aria-hidden="true" />
              你已提交统计（本表不允许修改答案）
            </template>
            <template v-else>
              当前收集表已停止填报
            </template>
          </span>

          <n-button
            v-if="survey.canSubmit"
            type="primary"
            size="small"
            :loading="pending"
            :disabled="!canClickSubmit"
            @click="handleSubmit"
          >
            {{ survey.hasSubmitted ? '修改我的答案' : '提交统计' }}
          </n-button>
        </div>
      </div>

      <!-- 统计图表区 -->
      <div v-if="survey.canViewResults && stats" class="survey-chart-panel">
        <div class="chart-toolbar">
          <div class="chart-summary">
            <span class="chart-heading">实时统计结果</span>
            <span class="chart-sub type-display">
              共 {{ stats.totalResponses }} 人 · {{ stats.totalSelections }} 次选择
            </span>
          </div>

          <div class="chart-switcher" role="tablist" aria-label="切换统计图表类型">
            <button
              type="button"
              class="chart-tab"
              :class="{'is-active': activeChart === 'pie'}"
              role="tab"
              :aria-selected="activeChart === 'pie'"
              @click="activeChart = 'pie'"
            >
              <PieChart :size="13" aria-hidden="true" />
              <span>饼图</span>
            </button>
            <button
              type="button"
              class="chart-tab"
              :class="{'is-active': activeChart === 'line'}"
              role="tab"
              :aria-selected="activeChart === 'line'"
              @click="activeChart = 'line'"
            >
              <TrendingUp :size="13" aria-hidden="true" />
              <span>折线图</span>
            </button>
            <button
              type="button"
              class="chart-tab"
              :class="{'is-active': activeChart === 'bar'}"
              role="tab"
              :aria-selected="activeChart === 'bar'"
              @click="activeChart = 'bar'"
            >
              <BarChart3 :size="13" aria-hidden="true" />
              <span>分类柱状图</span>
            </button>
          </div>
        </div>

        <div v-if="stats.totalResponses === 0" class="chart-empty">
          暂无玩家填报，提交后即可在此查看实时图表统计
        </div>

        <template v-else>
          <p v-if="activeChart === 'line' && lineChartHint" class="line-hint">{{ lineChartHint }}</p>
          <div class="echarts-host" :style="{height: `${chartHeightPx}px`}">
            <VChart
              :key="`${survey.id}-${activeChart}-${isDarkMode ? 'dark' : 'light'}`"
              class="survey-echarts"
              :option="chartOption"
              autoresize
            />
          </div>
        </template>
      </div>

      <!-- 防跟风未填隐藏态 -->
      <div v-else-if="!survey.canViewResults" class="survey-hidden-results" role="status">
        <EyeOff :size="15" aria-hidden="true" />
        <span>提交后即可查看实时统计结果（已有 <strong class="type-display">{{ survey.responseCount }}</strong> 人参与）</span>
      </div>
    </div>
  </section>
</template>

<style scoped lang="scss">
.forum-survey-card {
  margin: 16px 0;
  border: 1px solid var(--ds-border-default);
  border-radius: 4px;
  background: var(--ds-bg-panel);
  overflow: hidden;

  &.is-unavailable {
    border-style: dashed;
    background: transparent;
  }
}

.survey-placeholder {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 12px 14px;
  font-size: 12.5px;
  color: var(--ds-text-muted);
}

.survey-body {
  display: flex;
  flex-direction: column;
}

.survey-header {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
  padding: 14px 16px 12px;
  border-bottom: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-panel-elevated);
}

.header-main {
  flex: 1;
  min-width: 0;
}

.title-row {
  display: flex;
  align-items: center;
  gap: 7px;
  flex-wrap: wrap;
}

.kind-chip {
  padding: 0 6px;
  border: 1px solid var(--ds-border-default);
  border-radius: 3px;
  background: var(--ds-bg-panel);
  color: var(--ds-text-secondary);
  font-size: 11px;
  font-weight: 600;
  line-height: 19px;
}

.state-chip {
  padding: 0 6px;
  border: 1px solid transparent;
  border-radius: 3px;
  font-size: 11px;
  font-weight: 600;
  line-height: 19px;

  &.is-active {
    border-color: var(--ds-success-border);
    background: var(--ds-success-bg);
    color: var(--ds-success);
  }

  &.is-closed,
  &.is-expired {
    border-color: var(--ds-warning-border);
    background: var(--ds-warning-bg);
    color: var(--ds-warning);
  }
}

.survey-title {
  margin: 0;
  font-size: 15px;
  font-weight: 700;
  line-height: 1.4;
  color: var(--ds-text-primary);
}

.survey-desc {
  margin: 6px 0 0;
  font-size: 12.5px;
  line-height: 1.6;
  color: var(--ds-text-secondary);
}

.meta-strip {
  display: flex;
  align-items: center;
  gap: 7px;
  flex-wrap: wrap;
  margin-top: 7px;
  font-size: 12px;
  color: var(--ds-text-muted);

  .dot {
    opacity: 0.45;
  }
}

.meta-item {
  display: inline-flex;
  align-items: center;
  gap: 4px;

  strong {
    color: var(--ds-text-primary);
    font-weight: 600;
  }
}

.header-actions {
  flex-shrink: 0;
}

.preview-options {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding: 12px 16px;
}

.preview-opt-row {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 7px 10px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 4px;
  background: var(--ds-bg-panel-elevated);
  font-size: 13px;
  color: var(--ds-text-primary);
}

.opt-num {
  font-size: 11.5px;
  color: var(--ds-text-muted);
}

.survey-vote-panel {
  display: flex;
  flex-direction: column;
  gap: 10px;
  padding: 12px 16px;
  border-bottom: 1px solid var(--ds-border-subtle);
}

.vote-options {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.vote-option-btn {
  display: flex;
  align-items: center;
  gap: 9px;
  width: 100%;
  min-width: 0;
  padding: 8px 11px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 4px;
  background: var(--ds-bg-panel-elevated);
  color: var(--ds-text-primary);
  font: inherit;
  font-size: 13px;
  text-align: left;
  cursor: pointer;
  transition: border-color 140ms ease, background-color 140ms ease;

  &:hover:not(:disabled) {
    border-color: var(--ds-border-default);
    background: var(--ds-hover-bg);
  }

  &.is-selected {
    border-color: var(--ds-brand);
    background: var(--ds-active-bg);
  }

  &.is-readonly {
    cursor: default;
  }

  &:disabled:not(.is-selected) {
    opacity: 0.56;
    cursor: not-allowed;
  }
}

.vote-indicator {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 16px;
  height: 16px;
  border: 1.5px solid var(--ds-border-strong);
  border-radius: 999px;
  flex-shrink: 0;
  color: var(--ds-brand-contrast-text);
  transition: background-color 140ms ease, border-color 140ms ease;

  &.is-multi {
    border-radius: 3px;
  }

  &.is-checked {
    border-color: var(--ds-brand);
    background: var(--ds-brand);
  }
}

.vote-index {
  font-size: 11px;
  color: var(--ds-text-muted);
  flex-shrink: 0;
}

.vote-label {
  flex: 1;
  min-width: 0;
  line-height: 1.45;
  overflow-wrap: anywhere;
}

.my-choice-tag {
  flex-shrink: 0;
  padding: 0 5px;
  border-radius: 3px;
  background: var(--ds-active-bg);
  color: var(--ds-brand);
  font-size: 10.5px;
  font-weight: 600;
  line-height: 17px;
}

.vote-footer {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  flex-wrap: wrap;
}

.vote-hint {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font-size: 12px;
  color: var(--ds-text-muted);
}

.inline-icon {
  flex-shrink: 0;
}

.survey-chart-panel {
  display: flex;
  flex-direction: column;
  gap: 10px;
  padding: 12px 16px 14px;
}

.chart-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  flex-wrap: wrap;
}

.chart-summary {
  display: flex;
  align-items: baseline;
  gap: 8px;
}

.chart-heading {
  font-size: 13px;
  font-weight: 600;
  color: var(--ds-text-primary);
}

.chart-sub {
  font-size: 12px;
  color: var(--ds-text-muted);
}

.chart-switcher {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  padding: 2px;
  border: 1px solid var(--ds-border-default);
  border-radius: 4px;
  background: var(--ds-bg-panel-elevated);
}

.chart-tab {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 25px;
  padding: 0 9px;
  border: none;
  border-radius: 3px;
  background: transparent;
  color: var(--ds-text-secondary);
  font: inherit;
  font-size: 12px;
  font-weight: 500;
  cursor: pointer;
  transition: background-color 140ms ease, color 140ms ease;

  &:hover {
    color: var(--ds-text-primary);
  }

  &.is-active {
    background: var(--ds-active-bg);
    color: var(--ds-brand);
    font-weight: 600;
  }
}

.line-hint {
  margin: 0;
  font-size: 11.5px;
  color: var(--ds-text-muted);
}

.chart-empty {
  display: flex;
  align-items: center;
  justify-content: center;
  min-height: 110px;
  border: 1px dashed var(--ds-border-subtle);
  border-radius: 4px;
  font-size: 12.5px;
  color: var(--ds-text-muted);
}

.echarts-host {
  width: 100%;
  min-width: 0;
}

.survey-echarts {
  width: 100%;
  height: 100%;
}

.survey-hidden-results {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 13px 16px;
  font-size: 12.5px;
  color: var(--ds-text-secondary);
  background: var(--ds-bg-panel);

  > svg {
    color: var(--ds-text-muted);
    flex-shrink: 0;
  }

  strong {
    color: var(--ds-text-primary);
  }
}
</style>

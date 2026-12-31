<script setup lang="ts">
import {
  AlertTriangle,
  ArrowRight,
  ChevronRight,
  Eye,
  EyeOff,
  FileText,
  Pencil,
  RefreshCw,
  RotateCcw,
  Search,
  ShieldAlert,
  Sparkles,
  Trash2,
  X,
} from '@lucide/vue'
import type {EChartsOption} from 'echarts'
import {LineChart} from 'echarts/charts'
import {GridComponent, TooltipComponent} from 'echarts/components'
import {graphic, use} from 'echarts/core'
import {CanvasRenderer} from 'echarts/renderers'
import {
  useMessage,
  type DropdownOption,
  type DropdownProps,
  type GlobalThemeOverrides,
  type PaginationProps,
  type TooltipProps,
} from 'naive-ui'
import {computed, h, nextTick, onBeforeUnmount, onMounted, ref, toRef, watch, type Component, type VNode} from 'vue'
import {useRouter} from 'vue-router'
import VChart from 'vue-echarts'
import {
  MAX_CREATOR_STUDIO_TABS,
  openStudioEditPost,
  openStudioEditResource,
  openStudioNewResource,
  openStudioPostDraft,
} from '../../../composables/community/useCreatorStudio'
import {
  useCreatorStudioAnalytics,
  type StudioAnalyticsRange,
  type StudioRejectedItem,
  type StudioWorkDailyPoint,
  type StudioWorkItem,
  type StudioWorkKind,
} from '../../../composables/community/useCreatorStudioAnalytics'
import type {EnvironmentTabId} from '../../../composables/dysonSphere/useEnvironmentState'
import {useMarketLocalDraftSummary} from '../../../composables/dysonSphere/useMarketLocalDraft'
import {useThemeMode} from '../../../composables/useThemeMode'
import {registerStudioHomeTourController} from '../../../tutorials/studio-tour-bridge'
import {accountSessionKey, accountUser} from '../../../services/system/account'
import {forumReviewTarget, forumSelfStudioTarget} from '../../../services/forum/forum'
import {pendingMarketTarget} from '../../../services/community/market'
import type {ResourceType} from '../../../types/market'
import {formatErrorMessage, formatFileSize} from '../../../utils/format'
import ResourceTabIcon from '../../dysonSphere/environment/resource-tab-icon.vue'
import {
  formatCompactCount,
  formatMarketDate,
  resourceTypeMeta,
} from '../../dysonSphere/market/market-helpers'

// =============== 社区创作台总览（极简星轨轨迹 + 作品档案） ===============
// 职责：全页采用单一开放式流光曲线视觉语言，上半区以极简数字汇总、静谧等级/配额悬停浮层与全幅发布轨迹为核心，
//       下半区承接作品列表（含紧贴曲线的近 7 天统一数字锚点与流光样条）、服务端搜索分页、本机草稿箱与待修订队列。
// 交互：上半区仅保留「近 30 天 / 近 6 个月」单组时间切换，悬停成长落款按需展开经验与云端存储配额；
//       作品行悬停折线查看 7 天逐日明细，点击整行直接进入编辑，搜索与翻页仅更新列表区不闪烁主曲线。
// 边界：所有指标、曲线与配额严格来源于真实聚合接口，全 0 诚实绘制贴底基线；日间保持无彩色石墨白昼基调，不引入炫蓝。

use([LineChart, GridComponent, TooltipComponent, CanvasRenderer])

const props = defineProps<{readonly active: boolean}>()
const message = useMessage()
const router = useRouter()
const {isDarkMode} = useThemeMode()

// =============== 真实数据聚合与本机草稿 ===============
const analytics = useCreatorStudioAnalytics(toRef(props, 'active'))
const {
  isRefreshing,
  forumDrafts,
  forumDraftsLoading,
  deletingDraftId,
  busyWorkKey,
  withdrawWork,
  restoreWork,
  deleteWork,
  totalAllWorks,
  totalPendingCount,
  featuredPostCount,
  weightedRating,
  levelProgress,
  quotaRows,
  combinedQuota,
  topStorageConsumers,
  typeBreakdown,
  timeline6m,
  timeline30d,
  unifiedWorks,
  dates7d,
  worksTotal,
  worksPage,
  worksPageSize,
  isWorksLoading,
  searchKeyword,
  kindFilter,
  rejectedQueue,
  setSearchKeyword,
  submitSearch,
  clearSearch,
  setKindFilter,
  setWorksPage,
  refreshAll,
  removeForumDraft,
} = analytics

const {
  savedDraftSummary: marketDraft,
  discardSavedDraft: discardMarketDraft,
} = useMarketLocalDraftSummary()

// =============== 页面交互视图状态 ===============
type LedgerTab = 'works' | 'drafts' | 'rejected'

const trendRange = ref<StudioAnalyticsRange>('30d')
const ledgerTab = ref<LedgerTab>('works')

const RESOURCE_TAB_ICON_MAP: Readonly<Record<ResourceType, EnvironmentTabId>> = {
  mod: 'mods',
  blueprint: 'blueprints',
  save: 'saves',
  mecha: 'mechas',
  shell: 'shells',
}

const KIND_LABELS: Readonly<Record<StudioWorkKind, string>> = {
  post: '帖子',
  blueprint: '蓝图',
  mod: '模组',
  save: '存档',
  mecha: '机甲',
  shell: '球壳',
}

// =============== Canvas 字体加载（ECharts 刻度使用 Oxanium） ===============
const displayFontFamily = ref('Oxanium, "Source Han Sans SC", sans-serif')
const uiFontFamily = ref('"Source Han Sans SC", "Microsoft YaHei", sans-serif')

onMounted(() => {
  const styles = getComputedStyle(document.documentElement)
  const display = styles.getPropertyValue('--ds-font-display').trim()
  const ui = styles.getPropertyValue('--ds-font-ui').trim()
  if (ui) uiFontFamily.value = ui
  void document.fonts.load('500 11px Oxanium').then(() => {
    if (display) displayFontFamily.value = display
  }).catch(() => {
    if (display) displayFontFamily.value = display
  })
})

// =============== 本机草稿汇总与作品筛选 ===============
interface LocalDraftEntry {
  readonly key: string
  readonly kind: 'forum' | 'market'
  readonly forumDraftId?: number
  readonly resourceType?: ResourceType
  readonly typeLabel: string
  readonly title: string
  readonly detail: string
  readonly updatedAt: string
}

const localDraftEntries = computed<LocalDraftEntry[]>(() => {
  const entries: LocalDraftEntry[] = []

  if (marketDraft.value) {
    const rt = marketDraft.value.resourceType
    const label = resourceTypeMeta(rt).shortLabel
    const hints: string[] = []
    if (marketDraft.value.hasFile) hints.push('含资源文件')
    if (marketDraft.value.hasCover) hints.push('含封面')
    if (marketDraft.value.imageCount > 0) hints.push(`${marketDraft.value.imageCount} 张正文图`)
    entries.push({
      key: 'draft:market',
      kind: 'market',
      resourceType: rt,
      typeLabel: `${label}草稿`,
      title: marketDraft.value.title.trim() || `未命名${label}草稿`,
      detail: hints.length > 0 ? hints.join(' · ') : '本机自动暂存，恢复后可继续完善发布',
      updatedAt: marketDraft.value.savedAt,
    })
  }

  for (const draft of forumDrafts.value) {
    const metaParts: string[] = []
    if (draft.excerpt?.trim()) metaParts.push(draft.excerpt.trim())
    if (draft.hasCover) metaParts.push('已选封面')
    if (draft.resourceSummary?.trim()) metaParts.push(draft.resourceSummary.trim())
    entries.push({
      key: `draft:forum:${draft.id}`,
      kind: 'forum',
      forumDraftId: draft.id,
      typeLabel: '帖子草稿',
      title: draft.title.trim() || '未命名帖子草稿',
      detail: metaParts.length > 0 ? metaParts.join(' · ') : '本机已暂存，点击恢复写作',
      updatedAt: draft.updatedAt,
    })
  }

  return entries.sort((a, b) => (b.updatedAt || '').localeCompare(a.updatedAt || ''))
})

watch(
  () => rejectedQueue.value.length,
  (len) => {
    if (len === 0 && ledgerTab.value === 'rejected') {
      ledgerTab.value = 'works'
    }
  },
)

// =============== 作品筛选、搜索与分页派生状态 ===============
const scrollContainerRef = ref<HTMLElement | null>(null)
const ledgerSectionRef = ref<HTMLElement | null>(null)
const searchInputRef = ref<HTMLInputElement | null>(null)

const availableFilterKinds = computed(() => typeBreakdown.value.filter((item) => item.count > 0).map((item) => item.key))
const filteredWorks = unifiedWorks
const worksBadgeCount = computed(() => (totalAllWorks.value > 0 ? totalAllWorks.value : worksTotal.value))
const trimmedSearchKeyword = computed(() => searchKeyword.value.trim())
const hasActiveWorkSearch = computed(() => trimmedSearchKeyword.value.length > 0)
const hasActiveWorkFilter = computed(() => hasActiveWorkSearch.value || kindFilter.value !== 'all')
const worksTotalPages = computed(() => Math.max(1, Math.ceil(worksTotal.value / worksPageSize)))
const worksRangeStart = computed(() => (worksTotal.value > 0 ? (worksPage.value - 1) * worksPageSize + 1 : 0))
const worksRangeEnd = computed(() => Math.min(worksTotal.value, worksPage.value * worksPageSize))

const leadRejected = computed<StudioRejectedItem | null>(() => rejectedQueue.value[0] ?? null)

const typeCountMap = computed(() => {
  const map = new Map<StudioWorkKind, number>()
  for (const row of typeBreakdown.value) map.set(row.key, row.count)
  return map
})

const postTotalCount = computed(() => typeCountMap.value.get('post') ?? 0)
const resourceTotalCount = computed(() => Math.max(0, totalAllWorks.value - postTotalCount.value))

const hasStatusCapsule = computed(() => (
  Boolean(levelProgress.value) || combinedQuota.value.limitBytes > 0 || totalPendingCount.value > 0
))

const storageBriefText = computed(() => {
  if (combinedQuota.value.limitBytes <= 0) return ''
  return formatFileSize(combinedQuota.value.usedBytes)
})

const isInitialLoading = computed(() => (
  isRefreshing.value
  && totalAllWorks.value === 0
  && unifiedWorks.value.length === 0
  && !levelProgress.value
))

// =============== 作品行近 7 天真实流光曲线（单调三次 Hermite 样条 + 末点微光锚点） ===============
// 说明：严格按后端 dates7d 与 item.daily7d 绘制 7 天真实走势；帖子口径统一为「近 7 天浏览」，资源统一为「近 7 天下载」。
// 边界：单条作品按自身 7 天峰值归一化；近 7 天全为 0 时诚实绘制贴底平直线，零伪造起伏。
interface SparklineDayReadout {
  readonly date: string
  readonly shortDate: string
  readonly value: number
  readonly barPercent: number
  readonly isPeak: boolean
}

interface WorkSparklineVisual {
  readonly strokeId: string
  readonly fillId: string
  readonly maskId: string
  readonly tone: 'featured' | 'post' | 'resource'
  readonly metricLabel: '浏览' | '下载'
  readonly unitLabel: '近 7 天浏览' | '近 7 天下载'
  readonly linePath: string
  readonly areaPath: string
  readonly endX: number
  readonly endY: number
  readonly isFlat: boolean
  readonly total7d: number
  readonly peak7d: number
  readonly days: readonly SparklineDayReadout[]
  readonly dateRangeLabel: string
  readonly cumulativeBrief: string
  readonly cumulativeParts: readonly string[]
  readonly canEdit: boolean
}

const SPARK_W = 152
const SPARK_H = 28

/** 将 YYYY-MM-DD 格式日期转为简洁的 M/D 标签，避免时区解析偏移。 */
function formatShortMonthDay(isoDate: string): string {
  const parts = isoDate.split('-')
  if (parts.length !== 3) return isoDate
  const month = Number(parts[1])
  const day = Number(parts[2])
  if (!Number.isFinite(month) || !Number.isFinite(day)) return isoDate
  return `${month}/${day}`
}

/** 基于 Fritsch-Carlson 单调三次样条生成 7 天真实曲线路径，防止 0 值区间下冲或峰值越界裁切。 */
function buildRealSparklinePaths(
  values: readonly number[],
): {
  readonly linePath: string
  readonly areaPath: string
  readonly endX: number
  readonly endY: number
  readonly isFlat: boolean
} {
  const padX = 3
  const padRight = 5
  const topY = 4
  const bottomY = 24
  const spanX = SPARK_W - padX - padRight
  const spanY = bottomY - topY

  const peak = values.reduce((max, val) => (val > max ? val : max), 0)
  if (peak <= 0 || values.length < 2) {
    return {
      linePath: `M ${padX.toFixed(1)} ${bottomY.toFixed(1)} L ${(SPARK_W - padRight).toFixed(1)} ${bottomY.toFixed(1)}`,
      areaPath: '',
      endX: SPARK_W - padRight,
      endY: bottomY,
      isFlat: true,
    }
  }

  const min = values.reduce((low, val) => (val < low ? val : low), peak)
  const count = values.length
  const dx = spanX / (count - 1)
  const pts = values.map((val, idx) => {
    const ratio = min === peak ? 0.62 : Math.max(0, Math.min(1, val / peak))
    return {
      x: padX + dx * idx,
      y: bottomY - ratio * spanY,
    }
  })

  const secants: number[] = []
  for (let i = 0; i < count - 1; i += 1) {
    secants.push((pts[i + 1].y - pts[i].y) / dx)
  }

  const tangents = new Array<number>(count).fill(0)
  tangents[0] = secants[0]
  tangents[count - 1] = secants[count - 2]
  for (let i = 1; i < count - 1; i += 1) {
    if (secants[i - 1] * secants[i] <= 0) {
      tangents[i] = 0
    } else {
      tangents[i] = (secants[i - 1] + secants[i]) / 2
    }
  }

  for (let i = 0; i < count - 1; i += 1) {
    const slope = secants[i]
    if (slope === 0) {
      tangents[i] = 0
      tangents[i + 1] = 0
      continue
    }
    const a = tangents[i] / slope
    const b = tangents[i + 1] / slope
    const normSq = a * a + b * b
    if (normSq > 9) {
      const tau = 3 / Math.sqrt(normSq)
      tangents[i] = tau * a * slope
      tangents[i + 1] = tau * b * slope
    }
  }

  let d = `M ${pts[0].x.toFixed(1)} ${pts[0].y.toFixed(1)}`
  for (let i = 0; i < count - 1; i += 1) {
    const p1 = pts[i]
    const p2 = pts[i + 1]
    const cp1x = p1.x + dx / 3
    const cp1y = Math.max(topY, Math.min(bottomY, p1.y + (tangents[i] * dx) / 3))
    const cp2x = p2.x - dx / 3
    const cp2y = Math.max(topY, Math.min(bottomY, p2.y - (tangents[i + 1] * dx) / 3))
    d += ` C ${cp1x.toFixed(1)} ${cp1y.toFixed(1)}, ${cp2x.toFixed(1)} ${cp2y.toFixed(1)}, ${p2.x.toFixed(1)} ${p2.y.toFixed(1)}`
  }

  const first = pts[0]
  const last = pts[count - 1]
  return {
    linePath: d,
    areaPath: `${d} L ${last.x.toFixed(1)} ${SPARK_H} L ${first.x.toFixed(1)} ${SPARK_H} Z`,
    endX: Number(last.x.toFixed(1)),
    endY: Number(last.y.toFixed(1)),
    isFlat: false,
  }
}

const workSparklineMap = computed<ReadonlyMap<string, WorkSparklineVisual>>(() => {
  const globalDates = dates7d.value
  const map = new Map<string, WorkSparklineVisual>()

  for (const item of filteredWorks.value) {
    const safeId = item.key.replace(/[^a-zA-Z0-9_-]/g, '-')
    const tone: WorkSparklineVisual['tone'] = item.isFeatured
      ? 'featured'
      : (item.kind === 'resource' ? 'resource' : 'post')
    const metricLabel: WorkSparklineVisual['metricLabel'] = item.kind === 'resource' ? '下载' : '浏览'
    const unitLabel: WorkSparklineVisual['unitLabel'] = item.kind === 'resource' ? '近 7 天下载' : '近 7 天浏览'

    const dailyLookup = new Map<string, StudioWorkDailyPoint>()
    for (const point of item.daily7d) {
      dailyLookup.set(point.date, point)
    }

    const orderedDates = globalDates.length > 0
      ? globalDates
      : item.daily7d.map((point) => point.date)

    const values = orderedDates.map((date) => {
      const point = dailyLookup.get(date)
      const raw = item.kind === 'resource' ? (point?.downloads ?? 0) : (point?.views ?? 0)
      return Math.max(0, raw)
    })

    const peak7d = values.reduce((max, val) => (val > max ? val : max), 0)
    const total7d = values.reduce((sum, val) => sum + val, 0)
    const days: SparklineDayReadout[] = orderedDates.map((date, idx) => {
      const value = values[idx] ?? 0
      return {
        date,
        shortDate: formatShortMonthDay(date),
        value,
        barPercent: peak7d > 0 ? Math.round((value / peak7d) * 100) : 0,
        isPeak: peak7d > 0 && value === peak7d,
      }
    })

    const {linePath, areaPath, endX, endY, isFlat} = buildRealSparklinePaths(values)
    const dateRangeLabel = days.length >= 2
      ? `${days[0].shortDate} – ${days[days.length - 1].shortDate}`
      : '近 7 天'

    const cumulativeParts: string[] = []
    let cumulativeBrief = ''
    if (item.kind === 'post') {
      cumulativeParts.push(`浏览 ${formatCompactCount(item.views)}`)
      cumulativeParts.push(`回复 ${formatCompactCount(item.replies)}`)
      cumulativeParts.push(`点赞 ${formatCompactCount(item.likes)}`)
      cumulativeParts.push(`收藏 ${formatCompactCount(item.favorites)}`)
      const briefParts = [`累计 ${formatCompactCount(item.views)} 浏览`, `${formatCompactCount(item.replies)} 回复`]
      if (item.likes > 0) briefParts.push(`${formatCompactCount(item.likes)} 赞`)
      cumulativeBrief = briefParts.join(' · ')
    } else {
      cumulativeParts.push(`下载 ${formatCompactCount(item.downloads)}`)
      cumulativeParts.push(`获赞 ${formatCompactCount(item.likes)}`)
      if (item.ratingCount > 0) {
        cumulativeParts.push(`评分 ${item.ratingAvg.toFixed(1)} (${item.ratingCount})`)
      } else {
        cumulativeParts.push('暂无评分')
      }
      const briefParts = [`累计 ${formatCompactCount(item.downloads)} 下载`, `${formatCompactCount(item.likes)} 赞`]
      if (item.ratingCount > 0) briefParts.push(`${item.ratingAvg.toFixed(1)} 分`)
      cumulativeBrief = briefParts.join(' · ')
    }

    map.set(item.key, {
      strokeId: `ds-spark-stroke-${safeId}`,
      fillId: `ds-spark-fill-${safeId}`,
      maskId: `ds-spark-mask-${safeId}`,
      tone,
      metricLabel,
      unitLabel,
      linePath,
      areaPath,
      endX,
      endY,
      isFlat,
      total7d,
      peak7d,
      days,
      dateRangeLabel,
      cumulativeBrief,
      cumulativeParts,
      canEdit: item.canEdit,
    })
  }

  return map
})

// =============== 浮层与分页器主题覆写（对齐昼夜 Token） ===============
const statusPopoverThemeOverrides = computed<GlobalThemeOverrides['Popover']>(() => (
  isDarkMode.value
    ? {
      color: '#0f1624',
      textColor: '#eceef8',
      borderRadius: '6px',
      padding: '12px 14px',
      boxShadow: '0 12px 28px rgba(0, 0, 0, 0.5), 0 0 0 1px rgba(140, 170, 230, 0.2)',
    }
    : {
      color: '#f8f8f8',
      textColor: '#18181a',
      borderRadius: '6px',
      padding: '12px 14px',
      boxShadow: '0 10px 24px rgba(0, 0, 0, 0.1), 0 0 0 1px rgba(0, 0, 0, 0.12)',
    }
))

const sparkTooltipThemeOverrides = computed<TooltipProps['themeOverrides']>(() => (
  isDarkMode.value
    ? {
      color: '#0f1624',
      textColor: '#eceef8',
      borderRadius: '5px',
      padding: '9px 11px',
      boxShadow: '0 10px 26px rgba(0, 0, 0, 0.5), 0 0 0 1px rgba(140, 170, 230, 0.2)',
    }
    : {
      color: '#f8f8f8',
      textColor: '#18181a',
      borderRadius: '5px',
      padding: '9px 11px',
      boxShadow: '0 8px 22px rgba(0, 0, 0, 0.1), 0 0 0 1px rgba(0, 0, 0, 0.12)',
    }
))

const contextMenuThemeOverrides = computed<DropdownProps['themeOverrides']>(() => (
  isDarkMode.value
    ? {
      color: '#0f1624',
      optionTextColor: '#eceef8',
      optionTextColorHover: '#eceef8',
      optionTextColorActive: '#4cc2ff',
      optionColorHover: 'rgb(76 194 255 / 0.12)',
      optionColorActive: 'rgb(76 194 255 / 0.16)',
      dividerColor: 'rgb(140 170 230 / 0.12)',
      borderRadius: '6px',
      padding: '4px',
      fontSizeMedium: '12.5px',
      optionHeightMedium: '30px',
      boxShadow: '0 14px 32px rgba(0, 0, 0, 0.54), 0 0 0 1px rgba(140, 170, 230, 0.22)',
    }
    : {
      color: '#f8f8f8',
      optionTextColor: '#18181a',
      optionTextColorHover: '#18181a',
      optionTextColorActive: '#18181a',
      optionColorHover: 'rgb(0 0 0 / 0.055)',
      optionColorActive: 'rgb(0 0 0 / 0.08)',
      dividerColor: 'rgb(0 0 0 / 0.08)',
      borderRadius: '6px',
      padding: '4px',
      fontSizeMedium: '12.5px',
      optionHeightMedium: '30px',
      boxShadow: '0 10px 26px rgba(0, 0, 0, 0.12), 0 0 0 1px rgba(0, 0, 0, 0.12)',
    }
))

const paginationThemeOverrides = computed<PaginationProps['themeOverrides']>(() => (
  isDarkMode.value
    ? {
      itemBorderRadius: '4px',
      itemSizeSmall: '24px',
      itemFontSizeSmall: '11.5px',
      itemColor: 'transparent',
      itemColorHover: 'rgb(190 190 255 / 0.08)',
      itemColorPressed: 'rgb(76 194 255 / 0.18)',
      itemColorActive: 'rgb(76 194 255 / 0.14)',
      itemColorActiveHover: 'rgb(76 194 255 / 0.2)',
      itemBorder: '1px solid transparent',
      itemBorderHover: '1px solid rgb(140 170 230 / 0.16)',
      itemBorderActive: '1px solid rgb(76 194 255 / 0.42)',
      itemTextColor: 'rgb(170 172 200 / 0.72)',
      itemTextColorHover: '#eceef8',
      itemTextColorActive: '#4cc2ff',
      buttonColor: 'transparent',
      buttonColorHover: 'rgb(190 190 255 / 0.08)',
      buttonBorder: '1px solid transparent',
      buttonBorderHover: '1px solid rgb(140 170 230 / 0.16)',
      buttonIconColor: 'rgb(170 172 200 / 0.72)',
      buttonIconColorHover: '#eceef8',
    }
    : {
      itemBorderRadius: '4px',
      itemSizeSmall: '24px',
      itemFontSizeSmall: '11.5px',
      itemColor: 'transparent',
      itemColorHover: 'rgb(0 0 0 / 0.055)',
      itemColorPressed: 'rgb(0 0 0 / 0.1)',
      itemColorActive: 'rgb(0 0 0 / 0.08)',
      itemColorActiveHover: 'rgb(0 0 0 / 0.11)',
      itemBorder: '1px solid transparent',
      itemBorderHover: '1px solid rgb(0 0 0 / 0.1)',
      itemBorderActive: '1px solid rgb(0 0 0 / 0.28)',
      itemTextColor: '#707072',
      itemTextColorHover: '#18181a',
      itemTextColorActive: '#18181a',
      buttonColor: 'transparent',
      buttonColorHover: 'rgb(0 0 0 / 0.055)',
      buttonBorder: '1px solid transparent',
      buttonBorderHover: '1px solid rgb(0 0 0 / 0.1)',
      buttonIconColor: '#707072',
      buttonIconColorHover: '#18181a',
    }
))

// =============== 发布轨迹全幅 ECharts 配置与无数据基线刻度 ===============
const activeTimeline = computed(() => (
  trendRange.value === '30d' ? timeline30d.value : timeline6m.value
))

const hasTrendData = computed(() => activeTimeline.value.some((item) => item.total > 0))
const hasResourceTrend = computed(() => activeTimeline.value.some((item) => item.resources > 0))
const hasPostTrend = computed(() => activeTimeline.value.some((item) => item.posts > 0))

const trendChartOption = computed<EChartsOption>(() => {
  const dark = isDarkMode.value
  const points = activeTimeline.value
  const labels = points.map((p) => p.label)
  const postSeries = points.map((p) => p.posts)
  const resSeries = points.map((p) => p.resources)
  const totalSeries = points.map((p) => p.total)
  const maxVal = Math.max(2, ...totalSeries)

  const primaryColor = dark ? '#4cc2ff' : '#1c1c1e'
  const resourceColor = dark ? '#3ee0b0' : '#0e9f8e'
  const gridColor = dark ? 'rgba(140, 170, 230, 0.09)' : 'rgba(0, 0, 0, 0.07)'
  const baseAxisColor = dark ? 'rgba(140, 170, 230, 0.16)' : 'rgba(0, 0, 0, 0.13)'
  const axisLabelColor = dark ? 'rgba(170, 172, 200, 0.62)' : '#707072'
  const tooltipBg = dark ? '#0f1624' : '#f8f8f8'
  const tooltipBorder = dark ? 'rgba(140, 170, 230, 0.2)' : 'rgba(0, 0, 0, 0.13)'
  const tooltipText = dark ? '#eceef8' : '#18181a'
  const splitSeries = hasPostTrend.value && hasResourceTrend.value

  const series: EChartsOption['series'] = splitSeries
    ? [
      {
        name: '帖子',
        type: 'line',
        data: postSeries,
        smooth: 0.34,
        symbol: 'circle',
        symbolSize: 6,
        showSymbol: false,
        lineStyle: {
          width: 2,
          color: primaryColor,
          shadowBlur: dark ? 10 : 0,
          shadowColor: dark ? 'rgba(76, 194, 255, 0.42)' : 'transparent',
        },
        itemStyle: {color: primaryColor},
        areaStyle: {
          color: new graphic.LinearGradient(0, 0, 0, 1, [
            {offset: 0, color: dark ? 'rgba(76, 194, 255, 0.2)' : 'rgba(28, 28, 30, 0.1)'},
            {offset: 1, color: 'rgba(0, 0, 0, 0)'},
          ]),
        },
      },
      {
        name: '资源',
        type: 'line',
        data: resSeries,
        smooth: 0.34,
        symbol: 'circle',
        symbolSize: 6,
        showSymbol: false,
        lineStyle: {
          width: 2,
          color: resourceColor,
          shadowBlur: dark ? 10 : 0,
          shadowColor: dark ? 'rgba(62, 224, 176, 0.42)' : 'transparent',
        },
        itemStyle: {color: resourceColor},
        areaStyle: {
          color: new graphic.LinearGradient(0, 0, 0, 1, [
            {offset: 0, color: dark ? 'rgba(62, 224, 176, 0.2)' : 'rgba(14, 159, 142, 0.1)'},
            {offset: 1, color: 'rgba(0, 0, 0, 0)'},
          ]),
        },
      },
    ]
    : [
      {
        name: hasResourceTrend.value && !hasPostTrend.value ? '资源发布' : '作品发布',
        type: 'line',
        data: totalSeries,
        smooth: 0.34,
        symbol: 'circle',
        symbolSize: 6,
        showSymbol: false,
        lineStyle: {
          width: 2,
          color: hasResourceTrend.value && !hasPostTrend.value ? resourceColor : primaryColor,
          shadowBlur: dark ? 10 : 0,
          shadowColor: dark
            ? (hasResourceTrend.value && !hasPostTrend.value ? 'rgba(62, 224, 176, 0.42)' : 'rgba(76, 194, 255, 0.42)')
            : 'transparent',
        },
        itemStyle: {
          color: hasResourceTrend.value && !hasPostTrend.value ? resourceColor : primaryColor,
          borderColor: dark ? '#03060d' : '#ebebeb',
          borderWidth: 2,
        },
        areaStyle: {
          color: new graphic.LinearGradient(0, 0, 0, 1, [
            {
              offset: 0,
              color: dark
                ? (hasResourceTrend.value && !hasPostTrend.value ? 'rgba(62, 224, 176, 0.22)' : 'rgba(76, 194, 255, 0.2)')
                : (hasResourceTrend.value && !hasPostTrend.value ? 'rgba(14, 159, 142, 0.12)' : 'rgba(28, 28, 30, 0.09)'),
            },
            {offset: 1, color: 'rgba(0, 0, 0, 0)'},
          ]),
        },
      },
    ]

  return {
    animationDuration: 340,
    animationEasing: 'cubicOut',
    grid: {left: 26, right: 14, top: 18, bottom: 26, outerBoundsMode: 'none'},
    tooltip: {
      trigger: 'axis',
      confine: true,
      backgroundColor: tooltipBg,
      borderColor: tooltipBorder,
      borderWidth: 1,
      padding: [7, 10],
      extraCssText: 'border-radius: 5px; box-shadow: none;',
      textStyle: {
        color: tooltipText,
        fontSize: 12,
        fontFamily: uiFontFamily.value,
      },
      axisPointer: {
        type: 'line',
        lineStyle: {
          color: dark ? 'rgba(140, 170, 230, 0.34)' : 'rgba(28, 28, 30, 0.24)',
          width: 1,
          type: 'dashed',
        },
      },
      formatter: (params: unknown) => {
        const list = Array.isArray(params) ? params : [params]
        const first = list[0] as {dataIndex?: number} | undefined
        const idx = first?.dataIndex ?? -1
        const point = idx >= 0 ? points[idx] : undefined
        if (!point) return ''
        const periodLabel = trendRange.value === '30d' ? `截至 ${point.label}` : point.label
        return [
          `<div style="font-weight:600;margin-bottom:4px;font-family:${displayFontFamily.value}">${periodLabel}</div>`,
          `<div style="display:flex;justify-content:space-between;gap:16px;font-size:11.5px;"><span>帖子</span><strong style="font-family:${displayFontFamily.value};color:${primaryColor}">${point.posts}</strong></div>`,
          `<div style="display:flex;justify-content:space-between;gap:16px;font-size:11.5px;"><span>资源</span><strong style="font-family:${displayFontFamily.value};color:${resourceColor}">${point.resources}</strong></div>`,
        ].join('')
      },
    },
    xAxis: {
      type: 'category',
      boundaryGap: false,
      data: labels,
      axisLine: {lineStyle: {color: baseAxisColor}},
      axisTick: {show: false},
      axisLabel: {
        color: axisLabelColor,
        fontSize: 10.5,
        margin: 10,
        fontFamily: displayFontFamily.value,
      },
    },
    yAxis: {
      type: 'value',
      min: 0,
      max: maxVal,
      minInterval: 1,
      splitNumber: Math.min(3, maxVal),
      axisLine: {show: false},
      axisTick: {show: false},
      splitLine: {lineStyle: {color: gridColor, type: 'dashed'}},
      axisLabel: {
        color: axisLabelColor,
        fontSize: 10.5,
        margin: 10,
        fontFamily: displayFontFamily.value,
      },
    },
    series,
  }
})

// =============== 创作入口与交互处理 ===============
function notifyIfLimitReached(result: {opened: boolean; limitReached?: boolean}): void {
  if (result.limitReached) {
    message.warning(`工作台最多同时打开 ${MAX_CREATOR_STUDIO_TABS} 个临时编辑标签，请先关闭不需要的标签。`)
  }
}

function handleEditWork(item: StudioWorkItem): void {
  if (!item.canEdit) {
    if (item.rawStatus === 'hidden') {
      message.info('该帖子已被版务隐藏，暂不支持直接编辑')
    } else if (item.rawStatus === 'takenDown') {
      message.info('该资源已被版务下架，暂不支持直接编辑')
    } else {
      message.info('该作品当前状态暂不支持直接编辑')
    }
    return
  }
  notifyIfLimitReached(
    item.kind === 'post'
      ? openStudioEditPost(item.targetId, '/community/studio')
      : openStudioEditResource(item.targetId, '/community/studio'),
  )
}

function handleEditRejected(item: StudioRejectedItem): void {
  const feedback = {
    reviewReason: item.reason || undefined,
    rejectKind: item.rejectKind,
    suggestions: item.suggestions,
    issueTags: item.issueTags,
  }
  notifyIfLimitReached(
    item.kind === 'post'
      ? openStudioEditPost(item.targetId, '/community/studio', feedback)
      : openStudioEditResource(item.targetId, '/community/studio', feedback),
  )
}

function handleResumeDraft(entry: LocalDraftEntry): void {
  if (entry.kind === 'market' && entry.resourceType) {
    notifyIfLimitReached(openStudioNewResource(entry.resourceType, {
      returnTo: '/community/studio',
      restoreLocalDraft: true,
    }))
    return
  }
  if (entry.kind === 'forum' && entry.forumDraftId) {
    notifyIfLimitReached(openStudioPostDraft(entry.forumDraftId, '/community/studio'))
  }
}

// =============== 状态胶囊语义判定 ===============
// 说明：区分作者自行下架（withdrawn）与版务处置（hidden / takenDown），在日夜双主题下提供一眼可辨的视觉层次。
function isWithdrawnWork(item: StudioWorkItem): boolean {
  return item.rawStatus === 'withdrawn'
}

function isModeratedWork(item: StudioWorkItem): boolean {
  return item.rawStatus === 'hidden' || item.rawStatus === 'takenDown'
}

function getWorkStatusClass(item: StudioWorkItem): string {
  if (isWithdrawnWork(item)) return 'is-withdrawn'
  if (isModeratedWork(item)) return 'is-moderated'
  return `is-${item.statusKey}`
}

// =============== 作品下架 / 恢复 / 彻底删除确认弹窗 ===============
// 说明：下架与彻底删除均经由二次确认弹窗防误触，提交态绑定 busyWorkKey 防连击；重新上架直接执行并及时反馈。
interface WorkConfirmTarget {
  readonly key: string
  readonly kind: StudioWorkItem['kind']
  readonly targetId: number
  readonly title: string
  readonly typeLabel: string
}

const pendingDeleteDraft = ref<LocalDraftEntry | null>(null)
const pendingWithdrawWork = ref<WorkConfirmTarget | null>(null)
const pendingDeleteWork = ref<WorkConfirmTarget | null>(null)

function toWorkConfirmTarget(item: StudioWorkItem): WorkConfirmTarget {
  return {
    key: item.key,
    kind: item.kind,
    targetId: item.targetId,
    title: item.title,
    typeLabel: item.typeLabel || (item.kind === 'post' ? '帖子' : '资源'),
  }
}

function toRejectedConfirmTarget(item: StudioRejectedItem): WorkConfirmTarget {
  return {
    key: item.key,
    kind: item.kind,
    targetId: item.targetId,
    title: item.title,
    typeLabel: item.kind === 'post' ? '帖子' : (item.badge || '资源'),
  }
}

function requestWithdrawWork(item: StudioWorkItem): void {
  if (!item.canWithdraw) return
  pendingWithdrawWork.value = toWorkConfirmTarget(item)
}

function requestDeleteWork(target: WorkConfirmTarget): void {
  pendingDeleteWork.value = target
}

function handleWithdrawModalShow(visible: boolean): void {
  if (!visible && !busyWorkKey.value) pendingWithdrawWork.value = null
}

function handleDeleteWorkModalShow(visible: boolean): void {
  if (!visible && !busyWorkKey.value) pendingDeleteWork.value = null
}

async function confirmWithdrawWork(): Promise<void> {
  const target = pendingWithdrawWork.value
  if (!target || busyWorkKey.value) return
  try {
    await withdrawWork(target)
    pendingWithdrawWork.value = null
    message.success('作品已下架，可随时重新上架')
  } catch (error) {
    message.error(formatErrorMessage(error) || '下架作品失败')
  }
}

async function handleRestoreWork(item: StudioWorkItem): Promise<void> {
  if (!item.canRestore || busyWorkKey.value) return
  try {
    await restoreWork(item)
    message.success('已重新上架并恢复公开可见')
  } catch (error) {
    message.error(formatErrorMessage(error) || '重新上架失败')
  }
}

async function confirmDeleteWork(): Promise<void> {
  const target = pendingDeleteWork.value
  if (!target || busyWorkKey.value) return
  try {
    const {closedEditorTab} = await deleteWork(target)
    pendingDeleteWork.value = null
    message.success(closedEditorTab ? '作品已彻底删除，并自动关闭对应编辑标签' : '作品已彻底删除')
  } catch (error) {
    message.error(formatErrorMessage(error) || '彻底删除失败')
  }
}

function handleViewWorkDetail(item: StudioWorkItem): void {
  if (item.kind === 'post') {
    if (item.statusKey === 'published') {
      forumReviewTarget.value = {
        sessionKey: accountSessionKey.value,
        postId: item.targetId,
        replyId: 0,
      }
      void router.push('/community/forum')
      return
    }
    if (item.rawStatus === 'hidden') {
      forumSelfStudioTarget.value = {
        sessionKey: accountSessionKey.value,
        section: 'posts',
        status: 'hidden',
        force: true,
      }
      void router.push('/community/profile')
    }
    return
  }
  pendingMarketTarget.value = {
    resourceId: item.targetId,
    resourceType: item.resourceType ?? 'blueprint',
    title: item.title,
    shareCode: '',
    authorUsername: accountUser.value?.userName || '',
  }
  void router.push('/community/market')
}

// =============== 全页签桌面级右键扩展选择栏 ===============
// 说明：统一承接「作品」「草稿箱」「待修订」三页签行级右键菜单，菜单展开期间高亮目标行，
//       滚动、切页签、翻页、失活或按 Esc 时自动收起，不残留脱离坐标的浮层。
type StudioContextMenuTarget =
  | {readonly kind: 'work'; readonly key: string; readonly item: StudioWorkItem}
  | {readonly kind: 'draft'; readonly key: string; readonly entry: LocalDraftEntry}
  | {readonly kind: 'rejected'; readonly key: string; readonly item: StudioRejectedItem}

const contextMenu = ref<{
  visible: boolean
  x: number
  y: number
  target: StudioContextMenuTarget | null
}>({
  visible: false,
  x: 0,
  y: 0,
  target: null,
})

let contextMenuSeq = 0

function renderMenuIcon(icon: Component, style?: Record<string, string>): () => VNode {
  return () => h(icon, {size: 14, strokeWidth: 1.85, style})
}

function closeContextMenu(): void {
  contextMenuSeq += 1
  if (!contextMenu.value.visible && !contextMenu.value.target) return
  contextMenu.value.visible = false
  contextMenu.value.target = null
}

function openRowContextMenu(event: MouseEvent, target: StudioContextMenuTarget): void {
  event.preventDefault()
  event.stopPropagation()
  const seq = ++contextMenuSeq
  contextMenu.value.visible = false
  contextMenu.value.x = event.clientX
  contextMenu.value.y = event.clientY
  contextMenu.value.target = target
  void nextTick(() => {
    if (seq === contextMenuSeq) {
      contextMenu.value.visible = true
    }
  })
}

function isContextRowActive(kind: StudioContextMenuTarget['kind'], key: string): boolean {
  return contextMenu.value.visible && contextMenu.value.target?.kind === kind && contextMenu.value.target?.key === key
}

const contextMenuOptions = computed<DropdownOption[]>(() => {
  const target = contextMenu.value.target
  if (!target) return []

  if (target.kind === 'draft') {
    const entry = localDraftEntries.value.find((d) => d.key === target.key) ?? target.entry
    const isDeletingDraft = entry.kind === 'forum' && deletingDraftId.value === entry.forumDraftId
    return [
      {label: '继续编辑', key: 'resume-draft', icon: renderMenuIcon(Pencil)},
      {type: 'divider', key: 'div-draft-danger'},
      {
        label: '删除草稿',
        key: 'delete-draft',
        icon: renderMenuIcon(Trash2, {color: 'var(--ds-error)'}),
        disabled: isDeletingDraft,
        props: {style: 'color: var(--ds-error);'},
      },
    ]
  }

  if (target.kind === 'rejected') {
    const busy = Boolean(busyWorkKey.value)
    return [
      {label: '立即修订', key: 'edit-rejected', icon: renderMenuIcon(Pencil)},
      {type: 'divider', key: 'div-rejected-danger'},
      {
        label: '彻底删除',
        key: 'delete-rejected',
        icon: renderMenuIcon(Trash2, {color: 'var(--ds-error)'}),
        disabled: busy,
        props: {style: 'color: var(--ds-error);'},
      },
    ]
  }

  const item = filteredWorks.value.find((w) => w.key === target.key) ?? target.item
  const busy = Boolean(busyWorkKey.value)
  const primaryGroup: DropdownOption[] = []
  const lifecycleGroup: DropdownOption[] = []
  const dangerGroup: DropdownOption[] = []

  if (item.kind === 'post') {
    if (item.statusKey === 'published') {
      primaryGroup.push({label: '前往论坛查看', key: 'view', icon: renderMenuIcon(Eye)})
    } else if (item.rawStatus === 'hidden') {
      primaryGroup.push({label: '前往个人页查看说明', key: 'view', icon: renderMenuIcon(Eye)})
    }
  } else {
    primaryGroup.push({label: '查看资源详情', key: 'view', icon: renderMenuIcon(Eye)})
  }

  if (item.canEdit) {
    primaryGroup.push({
      label: item.kind === 'post' ? '编辑帖子' : '编辑 / 发新版本',
      key: 'edit',
      icon: renderMenuIcon(Pencil),
    })
  }

  if (item.canWithdraw) {
    lifecycleGroup.push({
      label: '下架作品',
      key: 'withdraw',
      icon: renderMenuIcon(EyeOff),
      disabled: busy,
    })
  } else if (item.canRestore) {
    lifecycleGroup.push({
      label: '重新上架',
      key: 'restore',
      icon: renderMenuIcon(RotateCcw),
      disabled: busy,
    })
  } else if (item.rawStatus === 'hidden') {
    lifecycleGroup.push({
      label: '版务隐藏 · 不可自行恢复',
      key: 'moderated-info',
      icon: renderMenuIcon(ShieldAlert),
      disabled: true,
    })
  } else if (item.rawStatus === 'takenDown') {
    lifecycleGroup.push({
      label: '版务下架 · 不可自行恢复',
      key: 'moderated-info',
      icon: renderMenuIcon(ShieldAlert),
      disabled: true,
    })
  }

  if (item.canDelete !== false) {
    dangerGroup.push({
      label: '彻底删除',
      key: 'delete',
      icon: renderMenuIcon(Trash2, {color: 'var(--ds-error)'}),
      disabled: busy,
      props: {style: 'color: var(--ds-error);'},
    })
  }

  const options: DropdownOption[] = [...primaryGroup]
  if (lifecycleGroup.length > 0) {
    if (options.length > 0) options.push({type: 'divider', key: 'div-work-lifecycle'})
    options.push(...lifecycleGroup)
  }
  if (dangerGroup.length > 0) {
    if (options.length > 0) options.push({type: 'divider', key: 'div-work-danger'})
    options.push(...dangerGroup)
  }
  return options
})

function handleContextMenuSelect(key: string | number): void {
  const target = contextMenu.value.target
  closeContextMenu()
  if (!target) return

  if (target.kind === 'draft') {
    const entry = localDraftEntries.value.find((d) => d.key === target.key) ?? target.entry
    if (key === 'resume-draft') handleResumeDraft(entry)
    else if (key === 'delete-draft') requestDeleteDraft(entry)
    return
  }

  if (target.kind === 'rejected') {
    const item = rejectedQueue.value.find((r) => r.key === target.key) ?? target.item
    if (key === 'edit-rejected') handleEditRejected(item)
    else if (key === 'delete-rejected') requestDeleteWork(toRejectedConfirmTarget(item))
    return
  }

  const item = filteredWorks.value.find((w) => w.key === target.key) ?? target.item
  if (key === 'view') {
    handleViewWorkDetail(item)
  } else if (key === 'edit') {
    handleEditWork(item)
  } else if (key === 'withdraw') {
    requestWithdrawWork(item)
  } else if (key === 'restore') {
    void handleRestoreWork(item)
  } else if (key === 'delete') {
    requestDeleteWork(toWorkConfirmTarget(item))
  }
}

function handleContextMenuEsc(event: KeyboardEvent): void {
  if (event.key === 'Escape' && contextMenu.value.visible) {
    event.preventDefault()
    event.stopPropagation()
    closeContextMenu()
  }
}

watch(
  () => contextMenu.value.visible,
  (open) => {
    if (open) {
      window.addEventListener('keydown', handleContextMenuEsc, true)
    } else {
      window.removeEventListener('keydown', handleContextMenuEsc, true)
    }
  },
)

watch([ledgerTab, kindFilter, worksPage, accountSessionKey], closeContextMenu)

let unregisterHomeTourController: (() => void) | null = null

const syncHomeTourRegistration = (active: boolean): void => {
  unregisterHomeTourController?.()
  unregisterHomeTourController = null
  if (!active) return
  unregisterHomeTourController = registerStudioHomeTourController({
    setLedgerTab: (tab) => {
      if (tab === 'rejected' && rejectedQueue.value.length === 0) {
        ledgerTab.value = 'works'
        return
      }
      ledgerTab.value = tab
    },
    scrollToTop: () => {
      scrollContainerRef.value?.scrollTo({top: 0, behavior: 'instant'})
    },
    scrollToSelector: (selector) => {
      const el = scrollContainerRef.value?.querySelector<HTMLElement>(selector)
      el?.scrollIntoView({behavior: 'instant', block: 'center'})
    },
    getState: () => ({ledgerTab: ledgerTab.value}),
  })
}

watch(
  () => props.active,
  (isActive) => {
    syncHomeTourRegistration(isActive)
    if (!isActive) {
      closeContextMenu()
      pendingDeleteDraft.value = null
      pendingWithdrawWork.value = null
      pendingDeleteWork.value = null
    }
  },
  {immediate: true},
)

onBeforeUnmount(() => {
  unregisterHomeTourController?.()
  unregisterHomeTourController = null
  window.removeEventListener('keydown', handleContextMenuEsc, true)
  closeContextMenu()
})

function requestDeleteDraft(entry: LocalDraftEntry): void {
  pendingDeleteDraft.value = entry
}

function handleDeleteDraftModalShow(visible: boolean): void {
  if (!visible) pendingDeleteDraft.value = null
}

async function confirmDeleteDraft(): Promise<void> {
  const entry = pendingDeleteDraft.value
  if (!entry) return
  if (entry.kind === 'market') {
    pendingDeleteDraft.value = null
    if (discardMarketDraft()) message.success('已清除本机资源草稿')
    return
  }
  if (!entry.forumDraftId) {
    pendingDeleteDraft.value = null
    return
  }
  try {
    await removeForumDraft(entry.forumDraftId)
    pendingDeleteDraft.value = null
    message.success('已删除帖子草稿')
  } catch (error) {
    message.error(error instanceof Error ? error.message : '删除草稿失败')
  }
}

function formatDraftDateTime(raw?: string): string {
  if (!raw) return '—'
  const date = new Date(raw)
  if (Number.isNaN(date.getTime())) return formatDate(raw)
  const now = new Date()
  const pad = (n: number) => String(n).padStart(2, '0')
  const hm = `${pad(date.getHours())}:${pad(date.getMinutes())}`
  if (date.toDateString() === now.toDateString()) return `今天 ${hm}`
  if (date.getFullYear() === now.getFullYear()) return `${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${hm}`
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}`
}

// =============== 作品搜索与分页交互 ===============
function handleSearchInput(event: Event): void {
  const value = (event.target as HTMLInputElement).value
  setSearchKeyword(value)
}

function handleSearchEnter(event: KeyboardEvent): void {
  if (event.isComposing) return
  event.preventDefault()
  submitSearch()
}

function handleSearchEsc(event: KeyboardEvent): void {
  if (!searchKeyword.value) return
  event.preventDefault()
  clearSearch()
}

function handleClearSearch(): void {
  clearSearch()
  searchInputRef.value?.focus()
}

function handleResetWorksFilter(): void {
  if (searchKeyword.value) clearSearch()
  if (kindFilter.value !== 'all') setKindFilter('all')
}

function handleWorksPageChange(nextPage: number): void {
  setWorksPage(nextPage)
  const scroller = scrollContainerRef.value
  const ledger = ledgerSectionRef.value
  if (scroller && ledger && scroller.scrollTop > ledger.offsetTop - 12) {
    scroller.scrollTo({top: Math.max(0, ledger.offsetTop - 12), behavior: 'smooth'})
  }
}

function formatDate(raw?: string): string {
  if (!raw) return '—'
  const date = new Date(raw)
  if (Number.isNaN(date.getTime())) return formatMarketDate(raw)
  return `${date.getFullYear()}/${String(date.getMonth() + 1).padStart(2, '0')}/${String(date.getDate()).padStart(2, '0')}`
}

function getWorkIconKind(item: StudioWorkItem): EnvironmentTabId {
  return RESOURCE_TAB_ICON_MAP[item.resourceType ?? 'blueprint']
}
</script>

<template>
  <!-- ~ 社区创作台极简星轨总览 -->
  <!-- * 说明：采用克制居中版心与极轻大气护眼幕布；上半区为全幅发布轨迹与静谧落款，下半区为作品档案与行末流光折线 -->
  <!-- * 交互：悬停顶部成长与存储落款按需展开完整进度；悬停行末折线查看 7 天逐日明细；点击整行进入编辑 -->
  <!-- * 依赖：useCreatorStudioAnalytics、useMarketLocalDraftSummary、VChart 与全局 --ds-* Token -->
  <!-- * 边界：全部指标由真实接口派生，空态平滑降级；日间严格维持白灰黑无彩色基调 -->
  <div ref="scrollContainerRef" class="studio-desk-scroll" :class="{'is-dark': isDarkMode}" @scroll.passive="closeContextMenu">
    <div class="studio-desk">
      <!-- ~ 一、单焦点开放式发布轨迹主舞台 -->
      <section class="studio-hero" aria-label="创作者发布轨迹概览">
        <div class="hero-head">
          <div class="hero-summary" data-tour="studio-hero-summary">
            <div class="hero-total">
              <strong class="hero-total-num type-display">{{ formatCompactCount(totalAllWorks) }}</strong>
              <span class="hero-total-unit">件作品</span>
            </div>

            <div class="hero-inline-metrics">
              <span class="metric-chip">
                <i class="metric-dot is-post" aria-hidden="true" />
                <em class="type-display">{{ postTotalCount }}</em> 帖子
              </span>
              <span class="metric-chip">
                <i class="metric-dot is-resource" aria-hidden="true" />
                <em class="type-display">{{ resourceTotalCount }}</em> 资源
              </span>
              <span v-if="featuredPostCount > 0" class="metric-chip is-featured">
                <em class="type-display">{{ featuredPostCount }}</em> 精华
              </span>

              <template v-if="hasStatusCapsule">
                <span class="hero-sep" aria-hidden="true" />

                <!-- 成长进度与云端存储配额收敛为单行静谧落款，悬停按需展开 -->
                <n-popover
                  trigger="hover"
                  placement="bottom-start"
                  :delay="120"
                  :show-arrow="false"
                  :theme-overrides="statusPopoverThemeOverrides"
                >
                  <template #trigger>
                    <button
                      type="button"
                      class="status-quiet-btn"
                      aria-label="查看创作者成长进度与云端存储配额"
                    >
                      <template v-if="levelProgress">
                        <span class="status-quiet-lv type-display">Lv.{{ levelProgress.level }}</span>
                        <span>{{ levelProgress.titleName }}</span>
                      </template>
                      <template v-if="levelProgress && storageBriefText">
                        <span class="quiet-dot" aria-hidden="true">·</span>
                      </template>
                      <span v-if="storageBriefText" class="type-mono">{{ storageBriefText }}</span>
                      <template v-if="totalPendingCount > 0">
                        <span v-if="levelProgress || storageBriefText" class="quiet-dot" aria-hidden="true">·</span>
                        <span class="status-quiet-pending">{{ totalPendingCount }} 审核中</span>
                      </template>
                    </button>
                  </template>

                  <div class="status-popover-body">
                    <div v-if="levelProgress" class="pop-sec">
                      <div class="pop-row">
                        <span class="pop-title">
                          {{ levelProgress.titleName }}
                          <em class="type-display pop-lv">Lv.{{ levelProgress.level }}</em>
                        </span>
                        <span class="pop-mono type-display">
                          {{ levelProgress.isMax ? `${levelProgress.exp} EXP` : `${levelProgress.exp} / ${levelProgress.nextLevelExp}` }}
                        </span>
                      </div>
                      <div class="pop-track">
                        <div class="pop-fill is-brand" :style="{width: `${levelProgress.percent}%`}" />
                      </div>
                      <div class="pop-sub">
                        <span>已解锁头衔 <em class="type-display">{{ levelProgress.unlockedTitles }}/{{ levelProgress.totalTitles }}</em></span>
                        <span v-if="weightedRating.count > 0">
                          均分 <em class="type-display">{{ weightedRating.avg.toFixed(1) }}</em>
                        </span>
                      </div>
                    </div>

                    <div v-if="quotaRows.length > 0" class="pop-sec">
                      <div v-for="row in quotaRows" :key="row.key" class="pop-quota-item">
                        <div class="pop-row">
                          <span>{{ row.label }}</span>
                          <span class="pop-mono type-mono">
                            {{ formatFileSize(row.usedBytes) }} / {{ formatFileSize(row.limitBytes) }}
                          </span>
                        </div>
                        <div class="pop-track">
                          <div
                            class="pop-fill"
                            :class="row.tone || 'is-resource'"
                            :style="{width: `${row.usedBytes > 0 ? Math.max(2, row.percent) : 0}%`}"
                          />
                        </div>
                      </div>
                      <p v-if="topStorageConsumers.length > 0" class="pop-top-file" :title="topStorageConsumers[0].title">
                        最大占用：{{ topStorageConsumers[0].title }}（<em class="type-mono">{{ formatFileSize(topStorageConsumers[0].bytes) }}</em>）
                      </p>
                    </div>
                  </div>
                </n-popover>
              </template>
            </div>
          </div>

          <!-- 上半区唯一时间尺切换 -->
          <div class="hero-controls">
            <div v-if="hasTrendData && hasPostTrend && hasResourceTrend" class="legend-inline" aria-hidden="true">
              <span class="legend-item"><i class="legend-line is-post" />帖子</span>
              <span class="legend-item"><i class="legend-line is-resource" />资源</span>
            </div>

            <div class="range-switch" role="group" aria-label="发布轨迹时间范围">
              <button
                type="button"
                class="range-btn"
                :class="{'is-active': trendRange === '30d'}"
                @click="trendRange = '30d'"
              >
                近 30 天
              </button>
              <button
                type="button"
                class="range-btn"
                :class="{'is-active': trendRange === '6m'}"
                @click="trendRange = '6m'"
              >
                近 6 个月
              </button>
            </div>
          </div>
        </div>

        <!-- 全幅平滑流光轨迹图 -->
        <div class="wave-canvas" data-tour="studio-hero-chart">
          <VChart
            v-if="hasTrendData"
            class="wave-echart"
            :option="trendChartOption"
            autoresize
          />
          <div v-else-if="isInitialLoading" class="wave-skel" aria-hidden="true">
            <span class="ds-skel ds-skel-soft" style="width: 100%; height: 96px;" />
          </div>
          <div v-else class="baseline-ruler" aria-label="当前时间范围暂无发布记录">
            <div class="baseline-note">
              <span class="baseline-dot" aria-hidden="true" />
              <span>{{ trendRange === '30d' ? '近 30 天暂无发布轨迹' : '近 6 个月暂无发布轨迹' }}</span>
              <span class="baseline-sub">发布帖子或资源后自动绘制曲线</span>
            </div>
            <div class="baseline-axis" aria-hidden="true">
              <span class="baseline-track" />
              <div class="baseline-ticks">
                <span
                  v-for="point in activeTimeline"
                  :key="point.label"
                  class="baseline-tick"
                >
                  <i class="tick-mark" />
                  <em class="type-display">{{ point.label }}</em>
                </span>
              </div>
            </div>
          </div>
        </div>
      </section>

      <!-- 仅在存在审核驳回待修订项时显现的单行警示条（不占常态空间） -->
      <div v-if="leadRejected" class="rejected-inline-strip" role="alert">
        <div class="rejected-inline-main">
          <AlertTriangle :size="13.5" class="rejected-inline-icon" />
          <span class="rejected-inline-badge">待修订 {{ rejectedQueue.length }}</span>
          <strong class="rejected-inline-title" :title="leadRejected.title">{{ leadRejected.title }}</strong>
          <span class="rejected-inline-sep" aria-hidden="true">·</span>
          <span class="rejected-inline-reason" :title="leadRejected.reason">{{ leadRejected.reason }}</span>
        </div>
        <button type="button" class="rejected-inline-btn" @click="handleEditRejected(leadRejected)">
          <span>立即修订</span>
          <ArrowRight :size="12" />
        </button>
      </div>

      <!-- ~ 二、作品与草稿档案（三列节奏：标题信息 | 近 7 天数字锚点 | 7 天流光微折线） -->
      <section ref="ledgerSectionRef" class="works-ledger" aria-label="作品与草稿档案">
        <header class="ledger-head" data-tour="studio-ledger-head">
          <div class="ledger-tabs" role="tablist" aria-label="档案视图切换">
            <button
              type="button"
              role="tab"
              class="ledger-tab"
              :class="{'is-active': ledgerTab === 'works'}"
              :aria-selected="ledgerTab === 'works'"
              @click="ledgerTab = 'works'"
            >
              <span>作品</span>
              <span v-if="worksBadgeCount > 0" class="ledger-badge type-display">{{ worksBadgeCount }}</span>
            </button>
            <button
              type="button"
              role="tab"
              class="ledger-tab"
              :class="{'is-active': ledgerTab === 'drafts'}"
              :aria-selected="ledgerTab === 'drafts'"
              @click="ledgerTab = 'drafts'"
            >
              <span>草稿箱</span>
              <span v-if="localDraftEntries.length > 0" class="ledger-badge is-accent type-display">{{ localDraftEntries.length }}</span>
            </button>
            <button
              v-if="rejectedQueue.length > 0"
              type="button"
              role="tab"
              class="ledger-tab"
              :class="{'is-active': ledgerTab === 'rejected'}"
              :aria-selected="ledgerTab === 'rejected'"
              @click="ledgerTab = 'rejected'"
            >
              <span>待修订</span>
              <span class="ledger-badge is-error type-display">{{ rejectedQueue.length }}</span>
            </button>
          </div>

          <div class="ledger-head-right">
            <div
              v-if="ledgerTab === 'works' && availableFilterKinds.length > 1"
              class="ledger-filters"
              role="group"
              aria-label="按类型筛选作品"
            >
              <button
                type="button"
                class="filter-link"
                :class="{'is-active': kindFilter === 'all'}"
                @click="setKindFilter('all')"
              >
                全部
              </button>
              <button
                v-for="k in availableFilterKinds"
                :key="k"
                type="button"
                class="filter-link"
                :class="{'is-active': kindFilter === k}"
                @click="setKindFilter(k)"
              >
                {{ KIND_LABELS[k] }}
              </button>
            </div>

            <div class="ledger-tools">
              <div
                v-if="ledgerTab === 'works'"
                class="ledger-search"
                :class="{'has-value': Boolean(searchKeyword)}"
                role="search"
              >
                <Search :size="12.5" class="ledger-search-icon" aria-hidden="true" />
                <input
                  ref="searchInputRef"
                  :value="searchKeyword"
                  type="text"
                  maxlength="120"
                  class="ledger-search-input"
                  placeholder="搜索作品…"
                  aria-label="搜索作品标题或分类"
                  @input="handleSearchInput"
                  @keydown.enter="handleSearchEnter"
                  @keydown.esc="handleSearchEsc"
                />
                <button
                  v-if="searchKeyword"
                  type="button"
                  class="ledger-search-clear"
                  title="清空搜索"
                  aria-label="清空搜索"
                  @click="handleClearSearch"
                >
                  <X :size="12" />
                </button>
              </div>
              <span v-else-if="ledgerTab === 'drafts'" class="ledger-sample-note">保存在本机，不占用云端空间</span>

              <n-tooltip trigger="hover" :delay="180">
                <template #trigger>
                  <button
                    type="button"
                    class="ledger-refresh-btn"
                    :disabled="isRefreshing"
                    aria-label="刷新创作台数据"
                    @click="refreshAll"
                  >
                    <RefreshCw :size="12" :class="{'is-spinning': isRefreshing}" />
                  </button>
                </template>
                刷新创作台数据
              </n-tooltip>
            </div>
          </div>
        </header>

        <!-- 页签 1：作品列表 -->
        <div v-if="ledgerTab === 'works'" class="ledger-body" data-tour="studio-ledger-body">
          <div v-if="filteredWorks.length > 0" class="ledger-works-stage">
            <div v-if="isWorksLoading" class="ledger-loading-bar" aria-hidden="true" />

            <div class="ledger-list" :class="{'is-loading': isWorksLoading}">
              <div
                v-for="(item, index) in filteredWorks"
                :key="item.key"
                class="ledger-row is-work-row"
                :class="{
                  'is-editable': item.canEdit,
                  'is-featured': item.isFeatured,
                  'is-context-active': isContextRowActive('work', item.key),
                }"
                :data-tour="index === 0 ? 'studio-ledger-first-work' : undefined"
                @click="handleEditWork(item)"
                @contextmenu.prevent="openRowContextMenu($event, {kind: 'work', key: item.key, item})"
              >
                <span class="ledger-index type-display">{{ String((worksPage - 1) * worksPageSize + index + 1).padStart(2, '0') }}</span>

                <span class="ledger-icon" :class="{'is-resource': item.kind === 'resource'}">
                  <FileText v-if="item.kind === 'post'" :size="13.5" />
                  <ResourceTabIcon v-else :kind="getWorkIconKind(item)" :size="13.5" />
                </span>

                <div class="ledger-main">
                  <div class="ledger-title-line">
                    <span class="ledger-title" :title="item.title">{{ item.title }}</span>
                    <span v-if="item.isFeatured" class="status-chip is-featured">
                      <Sparkles :size="9.5" />
                      <span>精华</span>
                    </span>
                    <span class="status-chip" :class="getWorkStatusClass(item)">
                      <EyeOff v-if="isWithdrawnWork(item)" :size="9.5" aria-hidden="true" />
                      <ShieldAlert v-else-if="isModeratedWork(item)" :size="9.5" aria-hidden="true" />
                      <span>{{ item.statusLabel }}</span>
                    </span>
                  </div>
                  <div class="ledger-meta">
                    <span>{{ item.typeLabel }}</span>
                    <span class="meta-dot" aria-hidden="true">·</span>
                    <span>{{ item.categoryLabel }}</span>
                    <template v-if="item.versionLabel">
                      <span class="meta-dot" aria-hidden="true">·</span>
                      <span class="type-mono">{{ item.versionLabel }}</span>
                    </template>
                    <span class="meta-dot" aria-hidden="true">·</span>
                    <span class="type-display">{{ formatDate(item.updatedAt) }}</span>
                  </div>
                </div>

                <!-- 宽屏静谧累计读数（仅宽屏显现，自然衔接左侧标题与右侧 7 天曲线） -->
                <span
                  v-if="workSparklineMap.get(item.key)"
                  class="ledger-cumulative type-display"
                >
                  {{ workSparklineMap.get(item.key)!.cumulativeBrief }}
                </span>

                <!-- 紧贴折线左侧的统一数字锚点 -->
                <div
                  v-if="workSparklineMap.get(item.key)"
                  class="ledger-stat"
                  :class="{
                    'is-active': workSparklineMap.get(item.key)!.total7d > 0,
                    'is-featured': item.isFeatured && workSparklineMap.get(item.key)!.total7d > 0,
                  }"
                >
                  <span class="ledger-stat-val type-display">
                    {{ formatCompactCount(workSparklineMap.get(item.key)!.total7d) }}
                  </span>
                  <span class="ledger-stat-unit">{{ workSparklineMap.get(item.key)!.unitLabel }}</span>
                </div>

                <!-- 行末近 7 天真实流光折线（末点星芒 + 每日柱状详情浮层） -->
                <n-tooltip
                  v-if="workSparklineMap.get(item.key)"
                  trigger="hover"
                  :delay="120"
                  placement="top"
                  :theme-overrides="sparkTooltipThemeOverrides"
                >
                  <template #trigger>
                    <div
                      class="ledger-sparkline"
                      :class="[
                        `is-${workSparklineMap.get(item.key)!.tone}`,
                        {'is-flat': workSparklineMap.get(item.key)!.isFlat},
                      ]"
                      :aria-label="`近 7 天每日${workSparklineMap.get(item.key)!.metricLabel}趋势`"
                    >
                      <svg
                        class="ledger-sparkline-svg"
                        :viewBox="`0 0 ${SPARK_W} ${SPARK_H}`"
                        preserveAspectRatio="none"
                      >
                        <defs v-if="!workSparklineMap.get(item.key)!.isFlat">
                          <linearGradient
                            :id="workSparklineMap.get(item.key)!.strokeId"
                            x1="0%"
                            y1="0%"
                            x2="100%"
                            y2="0%"
                          >
                            <stop offset="0%" class="spark-stroke-start" />
                            <stop offset="55%" class="spark-stroke-mid" />
                            <stop offset="100%" class="spark-stroke-end" />
                          </linearGradient>
                          <linearGradient
                            :id="workSparklineMap.get(item.key)!.fillId"
                            x1="0%"
                            y1="0%"
                            x2="0%"
                            y2="100%"
                          >
                            <stop offset="0%" class="spark-fill-top" />
                            <stop offset="68%" class="spark-fill-mid" />
                            <stop offset="100%" class="spark-fill-bottom" />
                          </linearGradient>
                          <linearGradient
                            :id="`${workSparklineMap.get(item.key)!.maskId}-g`"
                            x1="0%"
                            y1="0%"
                            x2="100%"
                            y2="0%"
                          >
                            <stop offset="0%" stop-color="#ffffff" stop-opacity="0.26" />
                            <stop offset="30%" stop-color="#ffffff" stop-opacity="0.9" />
                            <stop offset="100%" stop-color="#ffffff" stop-opacity="1" />
                          </linearGradient>
                          <mask :id="workSparklineMap.get(item.key)!.maskId">
                            <rect
                              x="0"
                              y="0"
                              :width="SPARK_W"
                              :height="SPARK_H"
                              :fill="`url(#${workSparklineMap.get(item.key)!.maskId}-g)`"
                            />
                          </mask>
                        </defs>

                        <path
                          v-if="!workSparklineMap.get(item.key)!.isFlat && workSparklineMap.get(item.key)!.areaPath"
                          :d="workSparklineMap.get(item.key)!.areaPath"
                          :fill="`url(#${workSparklineMap.get(item.key)!.fillId})`"
                          :mask="`url(#${workSparklineMap.get(item.key)!.maskId})`"
                          class="sparkline-area"
                        />
                        <path
                          :d="workSparklineMap.get(item.key)!.linePath"
                          :stroke="workSparklineMap.get(item.key)!.isFlat ? undefined : `url(#${workSparklineMap.get(item.key)!.strokeId})`"
                          class="sparkline-line"
                          :class="{'is-flat': workSparklineMap.get(item.key)!.isFlat}"
                        />
                      </svg>
                      <span
                        v-if="!workSparklineMap.get(item.key)!.isFlat"
                        class="sparkline-end-dot"
                        :style="{
                          left: `${(workSparklineMap.get(item.key)!.endX / SPARK_W) * 100}%`,
                          top: `${(workSparklineMap.get(item.key)!.endY / SPARK_H) * 100}%`,
                        }"
                        aria-hidden="true"
                      />
                    </div>
                  </template>

                  <div
                    class="spark-tip"
                    :class="[`is-${workSparklineMap.get(item.key)!.tone}`, {'is-dark': isDarkMode}]"
                  >
                    <div class="spark-tip-head">
                      <span class="spark-tip-title">近 7 天每日{{ workSparklineMap.get(item.key)!.metricLabel }}</span>
                      <span class="spark-tip-total type-display">
                        {{
                          workSparklineMap.get(item.key)!.total7d > 0
                            ? `合计 ${formatCompactCount(workSparklineMap.get(item.key)!.total7d)}`
                            : '合计 0'
                        }}
                      </span>
                    </div>

                    <div v-if="workSparklineMap.get(item.key)!.total7d === 0" class="spark-tip-zero">
                      <span>近 7 天暂无新增{{ workSparklineMap.get(item.key)!.metricLabel }}</span>
                      <span class="spark-tip-range type-display">{{ workSparklineMap.get(item.key)!.dateRangeLabel }}</span>
                    </div>

                    <div v-else class="spark-tip-grid">
                      <div
                        v-for="day in workSparklineMap.get(item.key)!.days"
                        :key="day.date"
                        class="spark-tip-day"
                        :class="{'is-peak': day.isPeak, 'is-zero': day.value === 0}"
                      >
                        <span class="spark-tip-val type-display">{{ formatCompactCount(day.value) }}</span>
                        <span class="spark-tip-bar-track" aria-hidden="true">
                          <i
                            class="spark-tip-bar"
                            :style="{height: day.value > 0 ? `${Math.max(18, day.barPercent)}%` : '2px'}"
                          />
                        </span>
                        <span class="spark-tip-date type-display">{{ day.shortDate }}</span>
                      </div>
                    </div>

                    <div class="spark-tip-foot">
                      <span class="spark-tip-cum">{{ workSparklineMap.get(item.key)!.cumulativeParts.join(' · ') }}</span>
                      <span v-if="workSparklineMap.get(item.key)!.canEdit" class="spark-tip-edit">点击编辑 ›</span>
                    </div>
                  </div>
                </n-tooltip>

                <span class="ledger-chevron" aria-hidden="true">
                  <ChevronRight v-if="item.canEdit" :size="13" />
                </span>
              </div>
            </div>

            <!-- 作品列表底部分页器 -->
            <footer v-if="worksTotal > 0" class="ledger-pagination" aria-label="作品列表分页">
              <span class="ledger-pagination-summary">
                <template v-if="worksTotalPages > 1">
                  第 <em class="type-display">{{ worksRangeStart }}–{{ worksRangeEnd }}</em> 件 · 共 <em class="type-display">{{ worksTotal }}</em> 件{{ hasActiveWorkFilter ? '匹配' : '' }}
                </template>
                <template v-else>
                  共 <em class="type-display">{{ worksTotal }}</em> 件{{ hasActiveWorkFilter ? '匹配作品' : '作品' }}
                </template>
              </span>

              <div v-if="worksTotalPages > 1" class="ledger-pagination-ctrl">
                <n-pagination
                  size="small"
                  :page="worksPage"
                  :page-size="worksPageSize"
                  :item-count="worksTotal"
                  :page-slot="7"
                  :disabled="isWorksLoading"
                  :theme-overrides="paginationThemeOverrides"
                  @update:page="handleWorksPageChange"
                />
              </div>
              <span v-else class="ledger-pagination-single type-display">1 / 1</span>
            </footer>
          </div>

          <div v-else-if="isInitialLoading || isWorksLoading" class="ledger-skel" aria-hidden="true">
            <div v-for="idx in 3" :key="`lskel-${idx}`" class="ledger-skel-row">
              <span class="ds-skel ds-skel-soft" style="width: 18px; height: 12px;" />
              <span class="ds-skel ds-skel-round" style="width: 24px; height: 24px;" />
              <span class="ds-skel ds-skel-strong" style="width: 34%; height: 13px;" />
              <span class="ds-skel ds-skel-soft" style="width: 14%; height: 11px; margin-left: auto;" />
            </div>
          </div>

          <div v-else-if="hasActiveWorkFilter" class="ledger-empty-search" role="status">
            <div class="ledger-empty-search-main">
              <Search :size="14" class="ledger-empty-search-icon" aria-hidden="true" />
              <div class="ledger-empty-search-copy">
                <span class="ledger-empty-search-title">
                  <template v-if="hasActiveWorkSearch">
                    未找到与「{{ trimmedSearchKeyword }}」匹配的作品
                  </template>
                  <template v-else>
                    当前「{{ KIND_LABELS[kindFilter as StudioWorkKind] }}」分类下暂无作品
                  </template>
                </span>
                <span class="ledger-empty-search-sub">
                  {{ hasActiveWorkSearch ? '支持按作品标题或分类名称模糊检索，可调整关键词后重试。' : '切换回全部类型即可查看已发布作品。' }}
                </span>
              </div>
            </div>
            <div class="ledger-empty-search-actions">
              <button
                v-if="hasActiveWorkSearch"
                type="button"
                class="ledger-empty-action"
                @click="handleClearSearch"
              >
                清空搜索
              </button>
              <button
                v-if="kindFilter !== 'all'"
                type="button"
                class="ledger-empty-action"
                @click="handleResetWorksFilter"
              >
                {{ hasActiveWorkSearch ? '重置全部筛选' : '查看全部作品' }}
              </button>
            </div>
          </div>

          <div v-else class="ledger-empty-line">
            <span class="ledger-empty-text">暂无已发布作品 — 点击顶栏「+」即可新建帖子或游戏资源，作品档案会自动汇总于此。</span>
          </div>
        </div>

        <!-- 页签 2：草稿箱（统一承接帖子与资源本机草稿） -->
        <div v-else-if="ledgerTab === 'drafts'" class="ledger-body">
          <div v-if="forumDraftsLoading && localDraftEntries.length === 0" class="ledger-skel" aria-hidden="true">
            <div v-for="idx in 2" :key="`dskel-${idx}`" class="ledger-skel-row">
              <span class="ds-skel ds-skel-soft" style="width: 18px; height: 12px;" />
              <span class="ds-skel ds-skel-round" style="width: 24px; height: 24px;" />
              <span class="ds-skel ds-skel-strong" style="width: 32%; height: 13px;" />
              <span class="ds-skel ds-skel-soft" style="width: 16%; height: 11px; margin-left: auto;" />
            </div>
          </div>

          <div v-else-if="localDraftEntries.length > 0" class="ledger-list">
            <div
              v-for="(entry, index) in localDraftEntries"
              :key="entry.key"
              class="ledger-row is-editable"
              :class="{'is-context-active': isContextRowActive('draft', entry.key)}"
              @click="handleResumeDraft(entry)"
              @contextmenu.prevent="openRowContextMenu($event, {kind: 'draft', key: entry.key, entry})"
            >
              <span class="ledger-index type-display">{{ String(index + 1).padStart(2, '0') }}</span>

              <span class="ledger-icon is-resource">
                <FileText v-if="entry.kind === 'forum'" :size="13.5" />
                <ResourceTabIcon
                  v-else-if="entry.resourceType"
                  :kind="RESOURCE_TAB_ICON_MAP[entry.resourceType]"
                  :size="13.5"
                />
              </span>

              <div class="ledger-main">
                <div class="ledger-title-line">
                  <span class="ledger-title" :title="entry.title">{{ entry.title }}</span>
                  <span class="status-chip is-draft">{{ entry.typeLabel }}</span>
                </div>
                <div class="ledger-meta">
                  <span class="ledger-ellipsis">{{ entry.detail }}</span>
                </div>
              </div>

              <span class="ledger-date is-draft-time type-display">{{ formatDraftDateTime(entry.updatedAt) }}</span>

              <div class="ledger-draft-actions">
                <button type="button" class="ledger-action-btn is-accent" @click.stop="handleResumeDraft(entry)">
                  <span>继续编辑</span>
                  <ChevronRight :size="13" />
                </button>
                <button
                  type="button"
                  class="ledger-delete-btn"
                  :disabled="entry.kind === 'forum' && deletingDraftId === entry.forumDraftId"
                  title="删除这份草稿"
                  aria-label="删除这份草稿"
                  @click.stop="requestDeleteDraft(entry)"
                >
                  <Trash2 :size="13" />
                </button>
              </div>
            </div>
          </div>

          <div v-else class="ledger-empty-line">
            <span class="ledger-empty-text">草稿箱为空 — 在创作台撰写帖子或编辑资源时按 Ctrl+S 暂存，可随时在此恢复。</span>
          </div>
        </div>

        <!-- 页签 3：待修订队列 -->
        <div v-else class="ledger-body">
          <div class="ledger-list">
            <div
              v-for="(item, index) in rejectedQueue"
              :key="item.key"
              class="ledger-row is-editable is-rejected"
              :class="{'is-context-active': isContextRowActive('rejected', item.key)}"
              @click="handleEditRejected(item)"
              @contextmenu.prevent="openRowContextMenu($event, {kind: 'rejected', key: item.key, item})"
            >
              <span class="ledger-index is-error type-display">{{ String(index + 1).padStart(2, '0') }}</span>

              <span class="ledger-icon is-error">
                <AlertTriangle :size="13.5" />
              </span>

              <div class="ledger-main">
                <div class="ledger-title-line">
                  <span class="ledger-title" :title="item.title">{{ item.title }}</span>
                  <span class="status-chip is-rejected">{{ item.badge }}</span>
                </div>
                <div class="ledger-meta">
                  <span class="ledger-ellipsis" :title="item.reason">{{ item.reason }}</span>
                </div>
              </div>

              <span class="ledger-date type-display">{{ formatDate(item.updatedAt) }}</span>

              <button type="button" class="ledger-fix-btn" @click.stop="handleEditRejected(item)">
                <span>立即修订</span>
                <ArrowRight :size="12" />
              </button>
            </div>
          </div>
        </div>
      </section>
    </div>

    <!-- 删除草稿二次确认弹窗 -->
    <n-modal
      :show="Boolean(pendingDeleteDraft)"
      preset="card"
      title="删除草稿"
      style="width: min(92vw, 400px);"
      @update:show="handleDeleteDraftModalShow"
    >
      <div v-if="pendingDeleteDraft" class="draft-confirm-body">
        <p>确定要删除草稿<strong>「{{ pendingDeleteDraft.title }}」</strong>吗？</p>
        <p class="draft-confirm-note">仅删除本机暂存记录，不会影响硬盘上的原始本地文件。</p>
      </div>
      <template #footer>
        <div class="draft-confirm-footer">
          <n-button secondary @click="pendingDeleteDraft = null">取消</n-button>
          <n-button
            type="error"
            :loading="Boolean(pendingDeleteDraft?.kind === 'forum' && deletingDraftId === pendingDeleteDraft.forumDraftId)"
            @click="confirmDeleteDraft"
          >
            删除草稿
          </n-button>
        </div>
      </template>
    </n-modal>

    <!-- ~ 全页签桌面级右键扩展选择栏 -->
    <!-- * 说明：承接作品、草稿箱、待修订三页签行级快捷操作，昼夜浮层风格与顶部悬停弹层保持一致 -->
    <!-- * 交互：右击任意行打开并高亮该行；滚动、切页签、失活或按 Esc 自动关闭 -->
    <!-- * 依赖：contextMenu、contextMenuOptions 与 contextMenuThemeOverrides -->
    <!-- * 边界：版务隐藏/版务下架项以禁用条目清晰标示权限边界，绝不开放自助恢复 -->
    <n-dropdown
      trigger="manual"
      placement="bottom-start"
      :show="contextMenu.visible"
      :x="contextMenu.x"
      :y="contextMenu.y"
      :options="contextMenuOptions"
      :theme-overrides="contextMenuThemeOverrides"
      @clickoutside="closeContextMenu"
      @select="handleContextMenuSelect"
    />

    <!-- ~ 下架作品二次确认弹窗 -->
    <!-- * 说明：展示目标作品类型与标题，说明公开列表隐藏、短链失效与可随时重新上架语义 -->
    <!-- * 交互：提交按钮绑定 busyWorkKey 防连击；处理中不可误关弹窗 -->
    <!-- * 依赖：pendingWithdrawWork、busyWorkKey 与 withdrawWork -->
    <!-- * 边界：云端配额暂不释放；离开页面时自动重置确认态 -->
    <n-modal
      :show="Boolean(pendingWithdrawWork)"
      preset="card"
      title="下架作品"
      style="width: min(92vw, 430px);"
      @update:show="handleWithdrawModalShow"
    >
      <div v-if="pendingWithdrawWork" class="draft-confirm-body">
        <p>
          确定要下架<span class="work-confirm-type">{{ pendingWithdrawWork.typeLabel }}</span><strong>「{{ pendingWithdrawWork.title }}」</strong>吗？
        </p>
        <p class="draft-confirm-note">
          下架后将从公开列表隐藏，已有分享短链也会同步失效；云端空间暂不释放，你可以随时在创作台或个人页重新上架或编辑。
        </p>
      </div>
      <template #footer>
        <div class="draft-confirm-footer">
          <n-button secondary :disabled="Boolean(busyWorkKey)" @click="handleWithdrawModalShow(false)">取消</n-button>
          <n-button
            type="warning"
            :loading="Boolean(pendingWithdrawWork && busyWorkKey === pendingWithdrawWork.key)"
            @click="confirmWithdrawWork"
          >
            确认下架
          </n-button>
        </div>
      </template>
    </n-modal>

    <!-- ~ 彻底删除作品二次确认弹窗 -->
    <!-- * 说明：同时服务「作品」与「待修订」页签，明确告知不可恢复与立即释放云端存储配额 -->
    <!-- * 交互：红色危险按钮绑定 busyWorkKey 防连击；成功后自动关闭对应编辑标签并提示反馈 -->
    <!-- * 依赖：pendingDeleteWork、busyWorkKey 与 deleteWork -->
    <!-- * 边界：仅在用户显式确认后执行删除；离开页面时自动重置确认态 -->
    <n-modal
      :show="Boolean(pendingDeleteWork)"
      preset="card"
      title="彻底删除作品"
      style="width: min(92vw, 430px);"
      @update:show="handleDeleteWorkModalShow"
    >
      <div v-if="pendingDeleteWork" class="draft-confirm-body">
        <p>
          确定要彻底删除<span class="work-confirm-type">{{ pendingDeleteWork.typeLabel }}</span><strong>「{{ pendingDeleteWork.title }}」</strong>吗？
        </p>
        <p class="draft-confirm-note">
          彻底删除后不可恢复，作品将从列表永久移除，并立即释放其占用的云端存储配额。
        </p>
      </div>
      <template #footer>
        <div class="draft-confirm-footer">
          <n-button secondary :disabled="Boolean(busyWorkKey)" @click="handleDeleteWorkModalShow(false)">取消</n-button>
          <n-button
            type="error"
            :loading="Boolean(pendingDeleteWork && busyWorkKey === pendingDeleteWork.key)"
            @click="confirmDeleteWork"
          >
            彻底删除
          </n-button>
        </div>
      </template>
    </n-modal>
  </div>
</template>

<style scoped lang="scss">
$ease-out: cubic-bezier(0.23, 1, 0.32, 1);

// =============== 外层轻幕画布与舒适居中版心（杜绝宽屏大裂谷与星点穿透正文） ===============
.studio-desk-scroll {
  height: 100%;
  min-height: 0;
  overflow-y: auto;
  overflow-x: hidden;
  background: linear-gradient(180deg, rgb(242 242 244 / 0.68) 0%, rgb(236 236 238 / 0.48) 100%);

  &.is-dark {
    background: linear-gradient(180deg, rgb(5 10 22 / 0.56) 0%, rgb(4 8 18 / 0.42) 58%, rgb(3 6 14 / 0.28) 100%);
  }
}

.studio-desk {
  width: 100%;
  padding: calc(var(--ds-page-padding-top) + 6px) var(--ds-page-padding-x) calc(var(--ds-page-padding-bottom) + 12px);
  box-sizing: border-box;
  display: flex;
  flex-direction: column;
  gap: clamp(26px, 3.2vh, 38px);
  color: var(--ds-text-primary);
}

// =============== 一、单焦点开放式发布轨迹 ===============
.studio-hero {
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.hero-head {
  display: flex;
  align-items: flex-end;
  justify-content: space-between;
  gap: 14px 20px;
  flex-wrap: wrap;
}

.hero-summary {
  display: flex;
  align-items: baseline;
  flex-wrap: wrap;
  gap: 12px 18px;
  min-width: 0;
}

.hero-total {
  display: inline-flex;
  align-items: baseline;
  gap: 7px;
}

.hero-total-num {
  font-size: 36px;
  font-weight: 700;
  line-height: 0.95;
  letter-spacing: -0.04em;
  color: var(--ds-text-primary);
}

.hero-total-unit {
  font-size: 13px;
  font-weight: 500;
  color: var(--ds-text-muted);
}

.hero-inline-metrics {
  display: inline-flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 10px;
  font-size: 12.5px;
  color: var(--ds-text-muted);
}

.metric-chip {
  display: inline-flex;
  align-items: center;
  gap: 5px;

  em {
    font-style: normal;
    font-weight: 600;
    color: var(--ds-text-secondary);
  }

  &.is-featured,
  &.is-featured em {
    color: var(--ds-featured-accent);
  }
}

.metric-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  flex-shrink: 0;

  &.is-post {
    background: var(--ds-brand);
  }

  &.is-resource {
    background: var(--ds-res-on);
  }
}

.hero-sep {
  width: 1px;
  height: 11px;
  background: var(--ds-border-default);
  flex-shrink: 0;
}

// 成长等级与存储配额静谧触发器（悬停展开完整进度）
.status-quiet-btn {
  appearance: none;
  border: none;
  background: transparent;
  padding: 2px 6px;
  margin: -2px -6px;
  border-radius: 4px;
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font: inherit;
  font-size: 12px;
  color: var(--ds-text-muted);
  cursor: pointer;
  transition: background-color 140ms ease, color 140ms ease;

  &:hover {
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }
}

.status-quiet-lv {
  font-weight: 600;
  color: var(--ds-brand);
}

.quiet-dot {
  opacity: 0.45;
}

.status-quiet-pending {
  color: var(--ds-warning);
  font-weight: 500;
}

// 悬停弹层：成长进度与存储配额明细
.status-popover-body {
  width: 262px;
  display: flex;
  flex-direction: column;
  gap: 10px;
  font-family: var(--ds-font-ui);
}

.pop-sec {
  display: flex;
  flex-direction: column;
  gap: 6px;

  & + .pop-sec {
    padding-top: 10px;
    border-top: 1px solid var(--ds-border-subtle);
  }
}

.pop-quota-item {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.pop-row {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 10px;
  font-size: 11.5px;
  color: var(--ds-text-secondary);
}

.pop-title {
  display: inline-flex;
  align-items: baseline;
  gap: 6px;
  font-weight: 500;
  color: var(--ds-text-primary);
}

.pop-lv {
  font-style: normal;
  font-size: 11.5px;
  font-weight: 700;
  color: var(--ds-brand);
}

.pop-mono {
  font-size: 11px;
  font-variant-numeric: tabular-nums;
  color: var(--ds-text-muted);
  flex-shrink: 0;
}

.pop-track {
  height: 3.5px;
  border-radius: 2px;
  background: var(--ds-border-subtle);
  overflow: hidden;
}

.pop-fill {
  height: 100%;
  border-radius: 2px;
  transition: width 220ms $ease-out;

  &.is-brand { background: var(--ds-brand); }
  &.is-resource { background: var(--ds-res-on); }
  &.is-high { background: var(--ds-warning); }
  &.is-full { background: var(--ds-error); }
}

.pop-sub {
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-size: 11px;
  color: var(--ds-text-muted);

  em {
    font-style: normal;
    color: var(--ds-text-secondary);
  }
}

.pop-top-file {
  margin: 2px 0 0;
  font-size: 11px;
  color: var(--ds-text-muted);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;

  em {
    font-style: normal;
    color: var(--ds-text-secondary);
  }
}

// 右侧唯一时间范围控制组
.hero-controls {
  display: inline-flex;
  align-items: center;
  gap: 14px;
  flex-shrink: 0;
}

.legend-inline {
  display: inline-flex;
  align-items: center;
  gap: 10px;
  font-size: 11.5px;
  color: var(--ds-text-muted);
}

.legend-item {
  display: inline-flex;
  align-items: center;
  gap: 5px;
}

.legend-line {
  width: 10px;
  height: 2px;
  border-radius: 2px;

  &.is-post { background: var(--ds-brand); }
  &.is-resource { background: var(--ds-res-on); }
}

.range-switch {
  display: inline-flex;
  align-items: center;
  gap: 2px;
  padding: 2px;
  border-radius: 5px;
  border: 1px solid var(--ds-border-subtle);
  background: color-mix(in srgb, var(--ds-bg-panel) 45%, transparent);
}

.range-btn {
  appearance: none;
  border: none;
  border-radius: 3px;
  background: transparent;
  padding: 3px 9px;
  font: inherit;
  font-size: 11.5px;
  color: var(--ds-text-muted);
  cursor: pointer;
  transition: background-color 140ms ease, color 140ms ease;

  &:hover {
    color: var(--ds-text-primary);
  }

  &.is-active {
    background: var(--ds-active-bg);
    color: var(--ds-text-primary);
    font-weight: 600;
  }
}

// 全幅发布轨迹图容器（宽屏下随视口舒展增高，保持舒朗纵横比）
.wave-canvas {
  height: clamp(154px, 21vh, 224px);
  min-height: 154px;
  display: flex;
  flex-direction: column;
  justify-content: flex-end;
}

.wave-echart {
  display: block;
  width: 100%;
  height: 100%;
  min-width: 0;
}

.wave-skel {
  display: flex;
  align-items: center;
  height: 100%;
}

.baseline-ruler {
  display: flex;
  flex-direction: column;
  justify-content: flex-end;
  gap: 24px;
  height: 100%;
  padding-bottom: 4px;
}

.baseline-note {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 12px;
  color: var(--ds-text-secondary);
}

.baseline-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: var(--ds-border-strong);
  flex-shrink: 0;
}

.baseline-sub {
  color: var(--ds-text-muted);
}

.baseline-axis {
  position: relative;
  padding-top: 8px;
}

.baseline-track {
  display: block;
  width: 100%;
  height: 1px;
  background: linear-gradient(90deg, var(--ds-border-default) 0%, var(--ds-border-default) 85%, transparent 100%);
}

.baseline-ticks {
  display: flex;
  justify-content: space-between;
}

.baseline-tick {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 5px;

  .tick-mark {
    display: block;
    width: 1px;
    height: 5px;
    background: var(--ds-border-default);
  }

  em {
    font-style: normal;
    font-size: 11px;
    color: var(--ds-text-muted);
  }
}

// =============== 仅驳回态出现的单行警示条 ===============
.rejected-inline-strip {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 9px 12px;
  border-radius: 5px;
  border: 1px solid var(--ds-error-border);
  border-left: 3px solid var(--ds-error);
  background: var(--ds-error-bg);
}

.rejected-inline-main {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
  font-size: 12.5px;
}

.rejected-inline-icon {
  color: var(--ds-error);
  flex-shrink: 0;
}

.rejected-inline-badge {
  flex-shrink: 0;
  font-size: 11px;
  font-weight: 600;
  color: var(--ds-error);
}

.rejected-inline-title {
  color: var(--ds-text-primary);
  font-weight: 600;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
  max-width: 240px;
}

.rejected-inline-sep {
  color: var(--ds-text-muted);
  opacity: 0.5;
  flex-shrink: 0;
}

.rejected-inline-reason {
  color: var(--ds-text-secondary);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
  min-width: 0;
}

.rejected-inline-btn {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 26px;
  padding: 0 10px;
  border: 1px solid var(--ds-error-border);
  border-radius: 4px;
  background: var(--ds-bg-panel-elevated);
  color: var(--ds-error);
  font: inherit;
  font-size: 11.5px;
  font-weight: 600;
  cursor: pointer;
  flex-shrink: 0;
  transition: background-color 140ms ease;

  &:hover {
    background: var(--ds-error-bg);
  }
}

// =============== 二、作品与草稿档案 ===============
.works-ledger {
  display: flex;
  flex-direction: column;
}

.ledger-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 14px;
  padding-bottom: 10px;
  border-bottom: 1px solid var(--ds-border-subtle);
}

.ledger-tabs {
  display: inline-flex;
  align-items: center;
  gap: 20px;
}

.ledger-tab {
  position: relative;
  appearance: none;
  border: none;
  background: transparent;
  padding: 2px 0;
  display: inline-flex;
  align-items: baseline;
  gap: 6px;
  font: inherit;
  font-size: 13px;
  font-weight: 500;
  color: var(--ds-text-muted);
  cursor: pointer;
  transition: color 140ms ease;

  &::after {
    content: '';
    position: absolute;
    left: 0;
    right: 0;
    bottom: -11px;
    height: 1.5px;
    background: var(--ds-brand);
    opacity: 0;
    transform: scaleX(0.45);
    transform-origin: center;
    transition: opacity 150ms ease, transform 180ms $ease-out;
  }

  &:hover {
    color: var(--ds-text-primary);
  }

  &.is-active {
    color: var(--ds-text-primary);
    font-weight: 600;

    &::after {
      opacity: 1;
      transform: scaleX(1);
    }
  }
}

.ledger-badge {
  font-size: 11.5px;
  font-weight: 500;
  color: var(--ds-text-muted);

  &.is-accent { color: var(--ds-res-on); }
  &.is-error { color: var(--ds-error); }
}

.ledger-head-right {
  display: inline-flex;
  align-items: center;
  gap: 14px;
  min-width: 0;
}

// 纯字重轻量类型筛选（无灰底胶囊，不与左侧激活 Tab 冲突）
.ledger-filters {
  display: inline-flex;
  align-items: center;
  gap: 12px;
}

.filter-link {
  appearance: none;
  border: none;
  background: transparent;
  padding: 2px 0;
  font: inherit;
  font-size: 12px;
  color: var(--ds-text-muted);
  cursor: pointer;
  white-space: nowrap;
  transition: color 130ms ease;

  &:hover {
    color: var(--ds-text-secondary);
  }

  &.is-active {
    color: var(--ds-text-primary);
    font-weight: 600;
  }
}

.ledger-tools {
  display: inline-flex;
  align-items: center;
  gap: 8px;
}

.ledger-search {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 28px;
  width: 172px;
  padding: 0 8px;
  border-radius: 4px;
  border: 1px solid var(--ds-border-subtle);
  background: color-mix(in srgb, var(--ds-bg-panel) 40%, transparent);
  transition: width 180ms $ease-out, border-color 140ms ease, background-color 140ms ease;

  &:focus-within,
  &.has-value {
    width: 212px;
    border-color: var(--ds-border-default);
    background: var(--ds-bg-panel);
  }
}

.ledger-search-icon {
  color: var(--ds-text-muted);
  flex-shrink: 0;
}

.ledger-search-input {
  width: 100%;
  min-width: 0;
  border: none;
  outline: none;
  background: transparent;
  color: var(--ds-text-primary);
  font: inherit;
  font-size: 12px;

  &::placeholder {
    color: var(--ds-text-muted);
  }
}

.ledger-search-clear {
  appearance: none;
  border: none;
  background: transparent;
  padding: 0;
  width: 16px;
  height: 16px;
  border-radius: 3px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  color: var(--ds-text-muted);
  cursor: pointer;
  flex-shrink: 0;
  transition: color 120ms ease, background-color 120ms ease;

  &:hover {
    color: var(--ds-text-primary);
    background: var(--ds-hover-bg);
  }
}

.ledger-sample-note {
  font-size: 11.5px;
  color: var(--ds-text-muted);
}

.ledger-refresh-btn {
  appearance: none;
  width: 26px;
  height: 26px;
  padding: 0;
  border: none;
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-muted);
  display: inline-flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
  flex-shrink: 0;
  transition: color 140ms ease, background-color 140ms ease;

  &:hover:not(:disabled) {
    color: var(--ds-text-primary);
    background: var(--ds-hover-bg);
  }

  &:disabled {
    opacity: 0.5;
    cursor: default;
  }
}

// =============== 作品列表行（三段节奏：主信息 | 统一近 7 天数字锚点 | 流光微折线） ===============
.ledger-works-stage {
  position: relative;
}

.ledger-loading-bar {
  position: absolute;
  left: 0;
  right: 0;
  top: 0;
  height: 1.5px;
  overflow: hidden;
  z-index: 2;

  &::after {
    content: '';
    display: block;
    width: 34%;
    height: 100%;
    background: linear-gradient(90deg, transparent, var(--ds-brand), transparent);
    animation: ledger-scan 1.15s ease-in-out infinite;
  }
}

@keyframes ledger-scan {
  0% { transform: translateX(-100%); }
  100% { transform: translateX(360%); }
}

.ledger-list {
  display: flex;
  flex-direction: column;
  transition: opacity 160ms ease;

  &.is-loading {
    opacity: 0.62;
  }
}

.ledger-row {
  position: relative;
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 14px 10px;
  margin: 0 -10px;
  border-radius: 5px;
  border-bottom: 1px solid var(--ds-border-subtle);
  transition: background-color 140ms ease;

  &.is-work-row {
    display: grid;
    grid-template-columns: 24px 28px minmax(0, 1fr) auto auto clamp(152px, 16vw, 248px) 14px;
  }

  &.is-editable {
    cursor: pointer;

    &:hover {
      background: var(--ds-hover-bg);

      .ledger-chevron {
        opacity: 0.85;
        transform: translateX(2px);
      }
    }

    &.is-featured:hover {
      background: var(--ds-featured-surface-hover-bg);
    }
  }

  // 右键扩展选择栏展开期间持续高亮对应目标行，明确操作锚点
  &.is-context-active {
    background: var(--ds-active-bg);
    box-shadow: inset 0 0 0 1px var(--ds-border-default);

    &.is-featured {
      background: var(--ds-featured-surface-hover-bg);
      box-shadow: inset 0 0 0 1px var(--ds-featured-border);
    }
  }
}

.studio-desk-scroll.is-dark .ledger-row.is-context-active {
  background: rgb(76 194 255 / 0.1);
  box-shadow: inset 0 0 0 1px rgb(76 194 255 / 0.34);

  &.is-featured {
    background: var(--ds-featured-surface-hover-bg);
    box-shadow: inset 0 0 0 1px var(--ds-featured-border);
  }
}

.ledger-index {
  width: 24px;
  font-size: 11.5px;
  font-variant-numeric: tabular-nums;
  color: var(--ds-text-muted);
  opacity: 0.72;
  flex-shrink: 0;

  &.is-error {
    color: var(--ds-error);
    opacity: 1;
  }
}

.ledger-icon {
  width: 26px;
  height: 26px;
  border-radius: 5px;
  border: 1px solid var(--ds-border-subtle);
  background: color-mix(in srgb, var(--ds-bg-panel) 55%, transparent);
  color: var(--ds-text-secondary);
  display: inline-flex;
  align-items: center;
  justify-content: center;
  flex-shrink: 0;

  &.is-resource {
    color: var(--ds-res-on);
    border-color: var(--ds-res-on-hover-border);
    background: var(--ds-res-on-soft);
  }

  &.is-error {
    color: var(--ds-error);
    border-color: var(--ds-error-border);
    background: var(--ds-error-bg);
  }
}

.ledger-main {
  flex: 1 1 auto;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.ledger-title-line {
  display: flex;
  align-items: center;
  gap: 7px;
  min-width: 0;
}

.ledger-title {
  font-size: 13.5px;
  font-weight: 600;
  line-height: 1.35;
  color: var(--ds-text-primary);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.ledger-meta {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 11.5px;
  color: var(--ds-text-muted);
  min-width: 0;
}

.meta-dot {
  opacity: 0.45;
  flex-shrink: 0;
}

.ledger-ellipsis {
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
  min-width: 0;
}

// 宽屏静谧累计读数（窄屏自动隐藏，宽屏自然填充水平节奏）
.ledger-cumulative {
  padding-right: clamp(12px, 2vw, 32px);
  font-size: 11.5px;
  font-variant-numeric: tabular-nums;
  color: var(--ds-text-muted);
  opacity: 0.72;
  white-space: nowrap;
  text-align: right;
  flex-shrink: 0;
}

// 紧邻折线左侧的统一近 7 天数字锚点
.ledger-stat {
  display: flex;
  flex-direction: column;
  align-items: flex-end;
  gap: 1px;
  padding-right: 4px;
  flex-shrink: 0;

  &.is-active .ledger-stat-val {
    color: var(--ds-text-primary);
  }

  &.is-featured .ledger-stat-val {
    color: var(--ds-featured-accent);
  }
}

.studio-desk-scroll.is-dark .ledger-stat.is-featured .ledger-stat-val {
  color: #ffc15a;
}

.ledger-stat-val {
  font-size: 13px;
  font-weight: 600;
  line-height: 1.15;
  font-variant-numeric: tabular-nums;
  color: var(--ds-text-muted);
}

.ledger-stat-unit {
  font-size: 10.5px;
  line-height: 1.15;
  color: var(--ds-text-muted);
  opacity: 0.78;
  white-space: nowrap;
}

.ledger-chevron {
  display: inline-flex;
  align-items: center;
  justify-content: flex-end;
  color: var(--ds-text-muted);
  opacity: 0;
  transition: opacity 140ms ease, transform 140ms $ease-out;
}

// =============== 行末近 7 天流光微折线 ===============
.ledger-sparkline {
  position: relative;
  width: 100%;
  height: 28px;
  flex-shrink: 0;
  display: flex;
  align-items: center;

  // 日间：无彩色石墨（普通帖）/ 古铜金（精华）/ 清透青绿（资源）
  &.is-post {
    --spark-a: #98989c;
    --spark-b: #4e4e52;
    --spark-c: #1c1c1e;
    --spark-fill: #2c2c30;
  }

  &.is-featured {
    --spark-a: #e8cf9b;
    --spark-b: #c7902e;
    --spark-c: #a66a12;
    --spark-fill: #c7902e;
  }

  &.is-resource {
    --spark-a: #a8e0d8;
    --spark-b: #2fb3a3;
    --spark-c: #0e9f8e;
    --spark-fill: #0e9f8e;
  }
}

.studio-desk-scroll.is-dark .ledger-sparkline {
  &.is-post {
    --spark-a: #3b7ec2;
    --spark-b: #4cc2ff;
    --spark-c: #84ddff;
    --spark-fill: #4cc2ff;
    --spark-glow: rgba(76, 194, 255, 0.5);
  }

  &.is-featured {
    --spark-a: #b8842d;
    --spark-b: #ffc464;
    --spark-c: #ffe29e;
    --spark-fill: #ffc464;
    --spark-glow: rgba(255, 193, 90, 0.55);
  }

  &.is-resource {
    --spark-a: #248a8c;
    --spark-b: #3ee0b0;
    --spark-c: #85f5d4;
    --spark-fill: #3ee0b0;
    --spark-glow: rgba(62, 224, 176, 0.5);
  }

  &:not(.is-flat) .sparkline-line {
    filter: drop-shadow(0 0 6px var(--spark-glow));
  }
}

.ledger-sparkline-svg {
  width: 100%;
  height: 100%;
  display: block;
  overflow: visible;
}

.spark-stroke-start {
  stop-color: var(--spark-a);
  stop-opacity: 0.42;
}

.spark-stroke-mid {
  stop-color: var(--spark-b);
  stop-opacity: 0.84;
}

.spark-stroke-end {
  stop-color: var(--spark-c);
  stop-opacity: 1;
}

.spark-fill-top {
  stop-color: var(--spark-fill);
  stop-opacity: 0.16;
}

.spark-fill-mid {
  stop-color: var(--spark-fill);
  stop-opacity: 0.05;
}

.spark-fill-bottom {
  stop-color: var(--spark-fill);
  stop-opacity: 0;
}

.studio-desk-scroll.is-dark {
  .spark-fill-top { stop-opacity: 0.24; }
  .spark-fill-mid { stop-opacity: 0.07; }
}

.sparkline-line {
  fill: none;
  stroke-width: 1.85;
  stroke-linecap: round;
  stroke-linejoin: round;
  vector-effect: non-scaling-stroke;

  &.is-flat {
    stroke: var(--ds-border-default);
    stroke-width: 1.15;
    opacity: 0.72;
  }
}

.sparkline-area {
  pointer-events: none;
}

.sparkline-end-dot {
  position: absolute;
  width: 4.5px;
  height: 4.5px;
  border-radius: 50%;
  background: var(--spark-c);
  transform: translate(-50%, -50%);
  pointer-events: none;
}

.studio-desk-scroll.is-dark .ledger-sparkline:not(.is-flat) .sparkline-end-dot {
  box-shadow: 0 0 6px var(--spark-glow);
}

// =============== 近 7 天真实曲线 Tooltip 明细浮层 ===============
.spark-tip {
  --tip-accent: var(--ds-brand);
  min-width: 244px;
  max-width: 324px;
  display: flex;
  flex-direction: column;
  gap: 7px;
  color: var(--ds-text-primary);
  font-family: var(--ds-font-ui);

  &.is-featured { --tip-accent: var(--ds-featured-accent); }
  &.is-resource { --tip-accent: var(--ds-res-on); }
  &.is-dark.is-featured { --tip-accent: #ffc464; }
}

.spark-tip-head {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 12px;
}

.spark-tip-title {
  font-size: 11.5px;
  font-weight: 600;
  color: var(--ds-text-primary);
}

.spark-tip-total {
  font-size: 11px;
  font-weight: 600;
  font-variant-numeric: tabular-nums;
  color: var(--tip-accent);
}

.spark-tip-zero {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 4px 0 2px;
  font-size: 11.5px;
  color: var(--ds-text-secondary);
}

.spark-tip-range {
  font-size: 10.5px;
  color: var(--ds-text-muted);
  font-variant-numeric: tabular-nums;
}

.spark-tip-grid {
  display: grid;
  grid-template-columns: repeat(7, minmax(28px, 1fr));
  gap: 4px;
  padding: 2px 0;
}

.spark-tip-day {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 3px;

  &.is-zero {
    .spark-tip-val {
      color: var(--ds-text-muted);
      opacity: 0.6;
      font-weight: 500;
    }

    .spark-tip-bar {
      background: var(--ds-border-default);
      opacity: 0.6;
    }
  }

  &.is-peak {
    .spark-tip-val {
      color: var(--tip-accent);
      font-weight: 700;
    }

    .spark-tip-bar {
      background: var(--tip-accent);
      opacity: 1;
    }
  }
}

.spark-tip-val {
  font-size: 10.5px;
  font-weight: 600;
  line-height: 1.1;
  font-variant-numeric: tabular-nums;
  color: var(--ds-text-primary);
}

.spark-tip-bar-track {
  width: 100%;
  height: 18px;
  display: flex;
  align-items: flex-end;
  justify-content: center;
}

.spark-tip-bar {
  display: block;
  width: 5px;
  border-radius: 1.5px;
  background: var(--tip-accent);
  opacity: 0.56;
}

.spark-tip-date {
  font-size: 9.5px;
  line-height: 1.1;
  font-variant-numeric: tabular-nums;
  color: var(--ds-text-muted);
}

.spark-tip-foot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  padding-top: 6px;
  border-top: 1px solid var(--ds-border-subtle);
  font-size: 11px;
  line-height: 1.35;
}

.spark-tip-cum {
  color: var(--ds-text-secondary);
}

.spark-tip-edit {
  flex-shrink: 0;
  font-size: 10.5px;
  color: var(--ds-text-muted);
}

// =============== 分页器、草稿与待修订辅助样式 ===============
.ledger-pagination {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 12px 2px 2px;
  min-height: 36px;
}

.ledger-pagination-summary {
  font-size: 11.5px;
  color: var(--ds-text-muted);
  white-space: nowrap;

  em {
    font-style: normal;
    font-weight: 600;
    font-variant-numeric: tabular-nums;
    color: var(--ds-text-secondary);
  }
}

.ledger-pagination-single {
  font-size: 11px;
  font-variant-numeric: tabular-nums;
  color: var(--ds-text-muted);
  opacity: 0.8;
}

.ledger-pagination-ctrl {
  display: inline-flex;
  align-items: center;

  :deep(.n-pagination-item) {
    font-family: var(--ds-font-display);
    font-variant-numeric: tabular-nums;
  }
}

.ledger-date {
  width: 78px;
  text-align: right;
  font-size: 11.5px;
  color: var(--ds-text-muted);
  flex-shrink: 0;

  &.is-draft-time {
    width: auto;
    min-width: 78px;
    white-space: nowrap;
  }
}

.draft-confirm-body {
  font-size: 13.5px;
  line-height: 1.65;
  color: var(--ds-text-primary);

  p { margin: 0; }
}

.work-confirm-type {
  display: inline-block;
  margin: 0 3px;
  padding: 0 5px;
  border-radius: 3px;
  background: var(--ds-hover-bg);
  border: 1px solid var(--ds-border-subtle);
  color: var(--ds-text-secondary);
  font-size: 12px;
  font-weight: 500;
  line-height: 1.5;
  vertical-align: baseline;
}

.draft-confirm-note {
  margin-top: 8px !important;
  font-size: 12.5px;
  color: var(--ds-text-muted);
}

.draft-confirm-footer {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
}

.ledger-draft-actions {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  flex-shrink: 0;
}

.ledger-action-btn {
  display: inline-flex;
  align-items: center;
  gap: 2px;
  padding: 3px 6px;
  border: none;
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-muted);
  font: inherit;
  font-size: 12px;
  font-weight: 500;
  cursor: pointer;
  flex-shrink: 0;
  transition: background-color 140ms ease, color 140ms ease;

  &:hover {
    background: var(--ds-active-bg);
    color: var(--ds-text-primary);
  }

  &.is-accent {
    color: var(--ds-res-on);
    font-weight: 600;
  }
}

.ledger-delete-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 24px;
  height: 24px;
  padding: 0;
  border: none;
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-muted);
  cursor: pointer;
  transition: background-color 140ms ease, color 140ms ease;

  &:hover:not(:disabled) {
    background: var(--ds-error-bg);
    color: var(--ds-error);
  }

  &:disabled {
    opacity: 0.4;
    cursor: not-allowed;
  }
}

.ledger-fix-btn {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 26px;
  padding: 0 9px;
  border: 1px solid var(--ds-error-border);
  border-radius: 4px;
  background: var(--ds-bg-panel-elevated);
  color: var(--ds-error);
  font: inherit;
  font-size: 11.5px;
  font-weight: 600;
  cursor: pointer;
  flex-shrink: 0;
  transition: background-color 140ms ease;

  &:hover {
    background: var(--ds-error-bg);
  }
}

.ledger-skel {
  display: flex;
  flex-direction: column;
}

.ledger-skel-row {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 13px 10px;
  border-bottom: 1px solid var(--ds-border-subtle);
}

.ledger-empty-search {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  padding: 24px 6px;
  border-bottom: 1px solid var(--ds-border-subtle);
}

.ledger-empty-search-main {
  display: flex;
  align-items: flex-start;
  gap: 10px;
  min-width: 0;
}

.ledger-empty-search-icon {
  margin-top: 2px;
  color: var(--ds-text-muted);
  flex-shrink: 0;
}

.ledger-empty-search-copy {
  display: flex;
  flex-direction: column;
  gap: 3px;
  min-width: 0;
}

.ledger-empty-search-title {
  font-size: 13px;
  font-weight: 500;
  color: var(--ds-text-primary);
  word-break: break-word;
}

.ledger-empty-search-sub {
  font-size: 11.5px;
  color: var(--ds-text-muted);
}

.ledger-empty-search-actions {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  flex-shrink: 0;
}

.ledger-empty-action {
  height: 26px;
  padding: 0 10px;
  border: 1px solid var(--ds-border-default);
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-primary);
  font: inherit;
  font-size: 11.5px;
  font-weight: 500;
  cursor: pointer;
  white-space: nowrap;
  transition: background-color 140ms ease, border-color 140ms ease;

  &:hover {
    background: var(--ds-hover-bg);
    border-color: var(--ds-brand);
  }
}

.ledger-empty-line {
  padding: 24px 2px;
}

.ledger-empty-text {
  font-size: 12.5px;
  color: var(--ds-text-muted);
}

// =============== 状态标签 ===============
.status-chip {
  flex-shrink: 0;
  display: inline-flex;
  align-items: center;
  gap: 3px;
  height: 18px;
  padding: 0 6px;
  border-radius: 3px;
  font-size: 10.5px;
  font-weight: 500;

  &.is-featured {
    background: var(--ds-featured-bg);
    border: 1px solid var(--ds-featured-border);
    color: var(--ds-featured-text);
    font-weight: 600;
  }

  &.is-published { background: var(--ds-success-bg); color: var(--ds-success); }
  &.is-pending { background: var(--ds-warning-bg); color: var(--ds-warning); }
  &.is-rejected { background: var(--ds-error-bg); color: var(--ds-error); }
  &.is-withdrawn {
    background: color-mix(in srgb, var(--ds-text-muted) 11%, transparent);
    border: 1px solid var(--ds-border-default);
    color: var(--ds-text-secondary);
  }
  &.is-moderated {
    background: color-mix(in srgb, var(--ds-error) 10%, transparent);
    border: 1px solid var(--ds-error-border);
    color: var(--ds-error);
  }
  &.is-archived { background: var(--ds-hover-bg); color: var(--ds-text-muted); }
  &.is-draft { background: var(--ds-res-on-soft); color: var(--ds-res-on); }
}

.studio-desk-scroll.is-dark .status-chip {
  &.is-withdrawn {
    background: rgb(255 193 90 / 0.09);
    border-color: rgb(255 193 90 / 0.28);
    color: rgb(246 206 138 / 0.92);
  }

  &.is-moderated {
    background: rgb(255 107 127 / 0.14);
    border-color: rgb(255 107 127 / 0.44);
    color: #ff8596;
  }
}

.is-spinning {
  animation: studio-desk-spin 0.9s linear infinite;
}

@keyframes studio-desk-spin {
  to { transform: rotate(360deg); }
}

// =============== 响应式与减弱动态兼容 ===============
@media (min-width: 1360px) {
  .ledger-search {
    width: 216px;

    &:focus-within,
    &.has-value {
      width: 264px;
    }
  }
}

@media (max-width: 1120px) {
  .ledger-row.is-work-row {
    grid-template-columns: 24px 28px minmax(0, 1fr) auto 152px 14px;
  }

  .ledger-cumulative {
    display: none;
  }
}

@media (max-width: 780px) {
  .ledger-head {
    flex-wrap: wrap;
    row-gap: 8px;
  }

  .ledger-head-right {
    width: 100%;
    justify-content: space-between;
  }

  .ledger-search {
    width: clamp(140px, 42vw, 210px);
  }

  .ledger-row.is-work-row {
    grid-template-columns: 22px 26px minmax(0, 1fr) auto 104px;
  }

  .ledger-chevron {
    display: none;
  }
}

@media (max-width: 640px) {
  .ledger-row.is-work-row {
    grid-template-columns: 22px 26px minmax(0, 1fr) auto;
  }

  .ledger-sparkline,
  .ledger-date {
    display: none;
  }

  .ledger-empty-search {
    flex-direction: column;
    align-items: flex-start;
  }

  .ledger-pagination {
    flex-wrap: wrap;
  }
}

@media (prefers-reduced-motion: reduce) {
  .ledger-tab::after,
  .ledger-list,
  .ledger-search,
  .ledger-search-clear,
  .ledger-empty-action,
  .ledger-chevron,
  .pop-fill,
  .ledger-refresh-btn {
    transition: none;
  }

  .is-spinning,
  .ledger-loading-bar::after {
    animation: none;
  }
}

:global(.ds-page-animations-off .studio-desk .ledger-tab::after),
:global(.ds-page-animations-off .studio-desk .ledger-list),
:global(.ds-page-animations-off .studio-desk .ledger-search),
:global(.ds-page-animations-off .studio-desk .ledger-search-clear),
:global(.ds-page-animations-off .studio-desk .ledger-empty-action),
:global(.ds-page-animations-off .studio-desk .ledger-chevron),
:global(.ds-page-animations-off .studio-desk .pop-fill),
:global(.ds-page-animations-off .studio-desk .ledger-refresh-btn) {
  transition: none;
}

:global(.ds-page-animations-off .studio-desk .is-spinning),
:global(.ds-page-animations-off .studio-desk .ledger-loading-bar::after) {
  animation: none;
}
</style>

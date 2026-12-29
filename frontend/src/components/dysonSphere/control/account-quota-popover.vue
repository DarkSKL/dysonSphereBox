<script setup lang="ts">
import {
  ArrowRightLeft,
  ChevronRight,
  Clock3,
  KeyRound,
  LoaderCircle,
  RotateCw,
} from '@lucide/vue'
import {computed, onMounted, ref, watch} from 'vue'
import {accountIsAuthenticated} from '../../../services/system/account'
import {useAccountAIQuota} from '../../../composables/agent/useAccountAIQuota'
import {
  formatGrantSourceLabel,
  formatGrantTitle,
  formatLedgerTitle,
  formatShortDate,
  formatSignedTokens,
  formatTokenCompact,
  formatTokenExact,
} from '../../../composables/agent/account-ai-format'
import type {AccountAILedgerItem} from '../../../services/agent'
import AccountApiKeysDialog from './account-api-keys-dialog.vue'

// =============== 账号 AI Token 额度弹层 ===============
// 说明：采用克制的单色层级排版呈现当前账号可用余额、频控摘要、有效额度包余量与近期流水，
//       不依赖高饱和装饰色与发光特效，自动贴合日间石墨与夜间深空双主题。
// 交互：点击触发胶囊展开弹层并自动刷新余额；滑块切换额度包与流水视图；底部直达对外 API 密钥管理。
// 边界：不持有独立缓存副本，全部业务状态统一来自 useAccountAIQuota；严禁展示敏感凭据或对话原文。

const props = withDefaults(defineProps<{
  readonly compact?: boolean
  readonly showSwitchAction?: boolean
  readonly defaultOpen?: boolean
  readonly defaultTab?: 'grants' | 'ledgers'
  readonly placement?: 'top-start' | 'top-end' | 'bottom-end' | 'bottom-start'
  readonly trigger?: 'hover' | 'click'
}>(), {
  compact: false,
  showSwitchAction: false,
  defaultOpen: false,
  defaultTab: 'grants',
  placement: 'top-start',
  trigger: 'hover',
})

const emit = defineEmits<{
  (event: 'switch-model'): void
}>()

const {
  quota,
  ledgers,
  accountAIEnabled,
  availableTokens,
  reservedTokens,
  quotaTone,
  refreshAccountQuota,
  refreshAccountLedgers,
} = useAccountAIQuota()

const open = ref(props.defaultOpen)
const activeTab = ref<'grants' | 'ledgers'>(props.defaultTab)
const apiKeysOpen = ref(false)

const activeGrants = computed(() => quota.data?.grants ?? [])

// =============== 容量占比与触发胶囊派生 ===============
const aggregateCapacity = computed(() => {
  const grants = activeGrants.value
  let total = 0
  let remaining = 0
  for (const grant of grants) {
    if (Number.isFinite(grant.totalTokens) && grant.totalTokens > 0) {
      total += grant.totalTokens
    }
    if (Number.isFinite(grant.remainingTokens) && grant.remainingTokens > 0) {
      remaining += grant.remainingTokens
    }
  }
  const ratio = total > 0
    ? Math.max(0, Math.min(100, Math.round((remaining / total) * 100)))
    : (availableTokens.value > 0 ? 100 : 0)
  return {total, remaining, ratio}
})

const RING_RADIUS = 8
const RING_CIRCUMFERENCE = 2 * Math.PI * RING_RADIUS

const ringArcOffset = computed(() => {
  if (!accountIsAuthenticated.value || !accountAIEnabled.value) {
    return RING_CIRCUMFERENCE
  }
  if (!quota.loaded) {
    // 首次读取时展示四分之一旋转弧段
    return RING_CIRCUMFERENCE * 0.72
  }
  const ratio = aggregateCapacity.value.ratio
  if (ratio <= 0) return RING_CIRCUMFERENCE
  if (ratio >= 100) return 0
  // 留出清晰缺口避免 95%~99% 在圆头描边下闭合为实心圆，同时确保极低余量仍可见弧段
  const visualRatio = Math.min(92, Math.max(8, ratio))
  return RING_CIRCUMFERENCE * (1 - visualRatio / 100)
})

const triggerAriaLabel = computed(() => {
  if (!accountIsAuthenticated.value) return '账号 AI 额度：未登录'
  if (!accountAIEnabled.value) return '账号 AI 额度：暂未开放'
  if (!quota.loaded) return '账号 AI 额度：读取中'
  return `账号 AI 额度：剩余 ${formatTokenCompact(availableTokens.value)} Tokens（${aggregateCapacity.value.ratio}%）`
})

// 仅在异常或停用状态展示状态提示词，正常态保持画面静默克制。
const abnormalStatusLabel = computed(() => {
  if (!accountIsAuthenticated.value) return '未登录'
  if (quota.loading && !quota.loaded) return '同步中'
  if (!accountAIEnabled.value) return '未开放'
  if (availableTokens.value <= 0) return '已耗尽'
  if (quotaTone.value === 'low') return '余额偏低'
  return ''
})

// =============== 频控三栏摘要 ===============
// 说明：rpd > 0 时展示「已用 / 上限」，rpd === 0（不限每日次数）时仅展示当日已调用次数。
const telemetryItems = computed(() => {
  const limit = quota.data?.rateLimit
  if (!limit) return []
  const used = Math.max(0, Number(limit.usedToday) || 0)
  const hasRpm = limit.rpm > 0
  const hasConcurrency = Boolean(limit.maxConcurrency && limit.maxConcurrency > 0)
  if (!hasRpm && limit.rpd <= 0 && !hasConcurrency && used <= 0) return []
  const items: Array<{label: string; value: string}> = []
  if (limit.rpd > 0) {
    items.push({label: '今日调用', value: `${used} / ${limit.rpd}`})
  } else if (hasRpm || hasConcurrency || used > 0) {
    items.push({label: '今日调用', value: `${used} 次`})
  }
  if (hasRpm) {
    items.push({label: '速率上限', value: `${limit.rpm} 次/分`})
  }
  if (hasConcurrency) {
    items.push({label: '并发通道', value: `${limit.maxConcurrency} 路`})
  }
  return items
})

const guidanceNotice = computed<{tone: 'error' | 'warning' | 'muted'; text: string} | null>(() => {
  if (!accountIsAuthenticated.value) {
    return {tone: 'muted', text: '登录后可使用 DysonSphereBox 账号 AI 开放模型并同步额度包。'}
  }
  if (!accountAIEnabled.value) {
    return {tone: 'muted', text: '账号 AI 服务当前未开放，可切换第三方 API 或本地模型继续对话。'}
  }
  if (quota.loaded && availableTokens.value <= 0) {
    return {tone: 'error', text: '当前可用 Token 额度已耗尽，可领取站内信礼包或切换其他模型。'}
  }
  if (quotaTone.value === 'low') {
    return {tone: 'warning', text: '账号剩余 Token 偏低，长对话建议按需切换第三方或本地模型。'}
  }
  return null
})

// =============== Git 风格个人用量热力图（20 周 × 7 天） ===============
const HEATMAP_WEEKS = 20
const LEDGER_HEATMAP_PAGE_SIZE = 100
const WEEKDAY_NAMES = ['周日', '周一', '周二', '周三', '周四', '周五', '周六'] as const

interface HeatmapDayCell {
  readonly key: string
  readonly dateLabel: string
  readonly weekdayLabel: string
  readonly future: boolean
  readonly consumed: number
  readonly granted: number
  readonly count: number
  readonly grantOnly: boolean
  readonly level: 0 | 1 | 2 | 3 | 4
  readonly items: AccountAILedgerItem[]
}

const hoveredDayKey = ref('')
const pinnedDayKey = ref('')

function pad2(value: number): string {
  return String(value).padStart(2, '0')
}

function toLocalDayKey(date: Date): string {
  return `${date.getFullYear()}-${pad2(date.getMonth() + 1)}-${pad2(date.getDate())}`
}

function formatClock(raw: string): string {
  const dt = new Date(raw)
  if (Number.isNaN(dt.getTime())) return ''
  return `${pad2(dt.getHours())}:${pad2(dt.getMinutes())}`
}

const heatmapData = computed(() => {
  const today = new Date()
  today.setHours(0, 0, 0, 0)
  // 对齐到本周一，向前延伸 15 周（共 16 列 × 7 行，标准周一至周日 Git 贡献格）
  const todayDow = (today.getDay() + 6) % 7 // Mon=0 ... Sun=6
  const endMonday = new Date(today)
  endMonday.setDate(today.getDate() - todayDow)
  const startDate = new Date(endMonday)
  startDate.setDate(endMonday.getDate() - (HEATMAP_WEEKS - 1) * 7)

  const byDay = new Map<string, {consumed: number; granted: number; count: number; items: AccountAILedgerItem[]}>()
  for (const item of ledgers.list) {
    const dt = new Date(item.createdAt)
    if (Number.isNaN(dt.getTime())) continue
    const key = toLocalDayKey(dt)
    let agg = byDay.get(key)
    if (!agg) {
      agg = {consumed: 0, granted: 0, count: 0, items: []}
      byDay.set(key, agg)
    }
    if (item.changeType === 'consume' && item.deltaTokens < 0) {
      agg.consumed += Math.abs(item.deltaTokens)
    } else if (item.deltaTokens > 0) {
      agg.granted += item.deltaTokens
    }
    agg.count += 1
    agg.items.push(item)
  }

  // 先扫描窗口内最大单日消耗，用于划分 4 阶相对热力等级
  const rawDays: Array<{
    key: string
    date: Date
    future: boolean
    consumed: number
    granted: number
    count: number
    items: AccountAILedgerItem[]
  }> = []
  let maxConsumed = 0
  let totalConsumed = 0
  let totalCalls = 0
  let activeDays = 0

  for (let w = 0; w < HEATMAP_WEEKS; w += 1) {
    for (let d = 0; d < 7; d += 1) {
      const cellDate = new Date(startDate)
      cellDate.setDate(startDate.getDate() + w * 7 + d)
      const key = toLocalDayKey(cellDate)
      const future = cellDate.getTime() > today.getTime()
      const agg = future ? undefined : byDay.get(key)
      const consumed = agg?.consumed ?? 0
      const granted = agg?.granted ?? 0
      const count = agg?.count ?? 0
      const items = agg?.items ?? []
      if (consumed > maxConsumed) maxConsumed = consumed
      if (consumed > 0) {
        totalConsumed += consumed
        totalCalls += items.filter((entry) => entry.changeType === 'consume').length
        activeDays += 1
      }
      rawDays.push({key, date: cellDate, future, consumed, granted, count, items})
    }
  }

  const weeks: HeatmapDayCell[][] = []
  const monthLabels: Array<{col: number; text: string}> = []
  let lastMonth = -1
  let lastLabelCol = -3

  for (let w = 0; w < HEATMAP_WEEKS; w += 1) {
    const col: HeatmapDayCell[] = []
    const colFirst = rawDays[w * 7]
    if (colFirst && !colFirst.future) {
      const m = colFirst.date.getMonth()
      if (m !== lastMonth) {
        if (w - lastLabelCol >= 2) {
          monthLabels.push({col: w, text: `${m + 1}月`})
          lastLabelCol = w
        }
        lastMonth = m
      }
    }
    for (let d = 0; d < 7; d += 1) {
      const entry = rawDays[w * 7 + d]!
      let level: 0 | 1 | 2 | 3 | 4 = 0
      if (entry.consumed > 0 && maxConsumed > 0) {
        const ratio = entry.consumed / maxConsumed
        if (ratio <= 0.25) level = 1
        else if (ratio <= 0.5) level = 2
        else if (ratio <= 0.78) level = 3
        else level = 4
      }
      col.push({
        key: entry.key,
        dateLabel: `${pad2(entry.date.getMonth() + 1)}/${pad2(entry.date.getDate())}`,
        weekdayLabel: WEEKDAY_NAMES[entry.date.getDay()] ?? '',
        future: entry.future,
        consumed: entry.consumed,
        granted: entry.granted,
        count: entry.count,
        grantOnly: entry.consumed === 0 && entry.granted > 0,
        level,
        items: entry.items,
      })
    }
    weeks.push(col)
  }

  const cellMap = new Map<string, HeatmapDayCell>()
  for (const col of weeks) {
    for (const cell of col) {
      if (!cell.future) cellMap.set(cell.key, cell)
    }
  }

  return {
    weeks,
    monthLabels,
    cellMap,
    totalConsumed,
    totalCalls,
    activeDays,
  }
})

const focusedDay = computed<HeatmapDayCell | null>(() => {
  const key = hoveredDayKey.value || pinnedDayKey.value
  if (!key) return null
  return heatmapData.value.cellMap.get(key) ?? null
})

const pinnedDay = computed<HeatmapDayCell | null>(() => {
  if (!pinnedDayKey.value) return null
  return heatmapData.value.cellMap.get(pinnedDayKey.value) ?? null
})

function togglePinDay(cell: HeatmapDayCell): void {
  if (cell.future || cell.count === 0) {
    pinnedDayKey.value = ''
    return
  }
  pinnedDayKey.value = pinnedDayKey.value === cell.key ? '' : cell.key
}

function grantRatio(remaining: number, total: number): number {
  if (!Number.isFinite(total) || total <= 0) return 0
  return Math.max(0, Math.min(100, Math.round((remaining / total) * 100)))
}

async function handleRefresh(): Promise<void> {
  await refreshAccountQuota(true)
  if (activeTab.value === 'ledgers') {
    await refreshAccountLedgers(1, LEDGER_HEATMAP_PAGE_SIZE)
  }
}

function handleSwitchModel(): void {
  open.value = false
  emit('switch-model')
}

function handleOpenAPIKeys(): void {
  open.value = false
  apiKeysOpen.value = true
}

watch(open, (visible) => {
  if (!visible) {
    hoveredDayKey.value = ''
    return
  }
  if (!accountIsAuthenticated.value) return
  void refreshAccountQuota(false)
  if (activeTab.value === 'ledgers' && (!ledgers.loaded || ledgers.pageSize < LEDGER_HEATMAP_PAGE_SIZE)) {
    void refreshAccountLedgers(1, LEDGER_HEATMAP_PAGE_SIZE)
  }
})

watch(activeTab, (tab) => {
  if (tab !== 'ledgers') {
    hoveredDayKey.value = ''
    pinnedDayKey.value = ''
    return
  }
  if (open.value && accountIsAuthenticated.value && !ledgers.loading && (!ledgers.loaded || ledgers.pageSize < LEDGER_HEATMAP_PAGE_SIZE)) {
    void refreshAccountLedgers(1, LEDGER_HEATMAP_PAGE_SIZE)
  }
})

onMounted(() => {
  if (open.value && accountIsAuthenticated.value) {
    void refreshAccountQuota(false)
    if (activeTab.value === 'ledgers' && (!ledgers.loaded || ledgers.pageSize < LEDGER_HEATMAP_PAGE_SIZE)) {
      void refreshAccountLedgers(1, LEDGER_HEATMAP_PAGE_SIZE)
    }
  }
})
</script>

<template>
  <!-- ~ 账号 AI Token 额度摘要与弹层 -->
  <!-- * 说明：折叠态为克制单色胶囊；展开后以无嵌套盒框的分层排版展示总余量、频控、额度包与流水 -->
  <!-- * 交互：点击切换弹层显隐，滑块切换额度包与流水视图，支持手动刷新与对外 API 密钥管理 -->
  <!-- * 依赖：useAccountAIQuota 全局状态与 account-ai-format 格式化工具 -->
  <!-- * 边界：全部色彩严格基于 --ds-* 语义变量，随日夜主题自动切换 -->
  <n-popover
    v-model:show="open"
    :trigger="props.trigger"
    :placement="props.placement"
    :show-arrow="false"
    :delay="70"
    :duration="240"
    keep-alive-on-hover
    raw
    :style="{padding: 0, background: 'transparent', boxShadow: 'none', border: 'none'}"
  >
    <template #trigger>
      <button
        type="button"
        class="quota-ring-trigger"
        :class="[
          `is-${quotaTone}`,
          {
            'is-compact': props.compact,
            'is-open': open,
            'is-loading': quota.loading && !quota.loaded,
          },
        ]"
        :aria-label="triggerAriaLabel"
        :aria-expanded="open"
        aria-haspopup="dialog"
      >
        <svg class="quota-ring-svg" viewBox="0 0 22 22" aria-hidden="true">
          <circle
            class="quota-ring-track"
            cx="11"
            cy="11"
            :r="RING_RADIUS"
            fill="none"
            stroke-width="2.1"
          />
          <circle
            class="quota-ring-arc"
            cx="11"
            cy="11"
            :r="RING_RADIUS"
            fill="none"
            stroke-width="2.1"
            stroke-linecap="round"
            :stroke-dasharray="RING_CIRCUMFERENCE"
            :stroke-dashoffset="ringArcOffset"
          />
        </svg>
      </button>
    </template>

    <section
      class="quota-sheet"
      :class="[`is-${quotaTone}`, `from-${props.placement}`]"
      role="dialog"
      aria-label="账号 AI Token 额度明细"
    >
      <!-- ~ 顶部余额主视觉（单色留白，无装饰发光与嵌套卡片） -->
      <div class="sheet-hero">
        <header class="sheet-header">
          <div class="sheet-heading">
            <span class="sheet-title">账号 AI 额度</span>
            <span v-if="abnormalStatusLabel" class="sheet-state-tag">{{ abnormalStatusLabel }}</span>
          </div>

          <button
            type="button"
            class="sheet-refresh"
            :disabled="quota.loading || ledgers.loading || !accountIsAuthenticated"
            title="刷新额度与流水"
            aria-label="刷新额度与流水"
            @click="handleRefresh"
          >
            <RotateCw :size="13" :class="{'quota-spin': quota.loading || ledgers.loading}" aria-hidden="true" />
          </button>
        </header>

        <div class="sheet-balance">
          <div class="balance-top">
            <div class="balance-main">
              <strong class="balance-figure type-display">
                {{ accountIsAuthenticated && quota.loaded ? formatTokenCompact(availableTokens) : '—' }}
              </strong>
              <span class="balance-unit">Tokens</span>
            </div>

            <span
              v-if="accountIsAuthenticated && quota.loaded && accountAIEnabled"
              class="balance-ratio type-display"
              :title="`有效额度包剩余占比 ${aggregateCapacity.ratio}%`"
            >
              {{ aggregateCapacity.ratio }}%
            </span>
          </div>

          <div v-if="accountIsAuthenticated && quota.loaded" class="balance-sub type-mono">
            <span>{{ formatTokenExact(availableTokens) }}</span>
            <template v-if="reservedTokens > 0">
              <span class="balance-sep" aria-hidden="true">·</span>
              <span>冻结 {{ formatTokenExact(reservedTokens) }}</span>
            </template>
          </div>

          <div
            v-if="accountIsAuthenticated && quota.loaded && accountAIEnabled"
            class="balance-meter"
            aria-hidden="true"
          >
            <span class="balance-meter-fill" :style="{width: `${aggregateCapacity.ratio}%`}" />
          </div>
        </div>

        <div
          v-if="quota.data && quota.data.expiringSoonTokens > 0 && quota.data.nextExpireAt"
          class="sheet-expiring"
        >
          <Clock3 :size="11" aria-hidden="true" />
          <span>
            <b class="type-display">{{ formatTokenCompact(quota.data.expiringSoonTokens) }}</b>
            将于 {{ formatShortDate(quota.data.nextExpireAt) }} 到期
          </span>
        </div>

        <!-- ~ 三栏克制频控摘要 -->
        <div v-if="telemetryItems.length" class="sheet-telemetry">
          <div v-for="item in telemetryItems" :key="item.label" class="telemetry-item">
            <span class="telemetry-label">{{ item.label }}</span>
            <strong class="telemetry-value type-display">{{ item.value }}</strong>
          </div>
        </div>
      </div>

      <!-- ~ 异常与切换模型提示 -->
      <div v-if="quota.error" class="sheet-notice is-error" role="alert">
        <span>{{ quota.error }}</span>
        <button type="button" class="sheet-notice-btn" @click="handleRefresh">重试</button>
      </div>
      <div v-else-if="guidanceNotice" class="sheet-notice" :class="`is-${guidanceNotice.tone}`">
        <span>{{ guidanceNotice.text }}</span>
        <button
          v-if="props.showSwitchAction && accountIsAuthenticated"
          type="button"
          class="sheet-notice-btn"
          @click="handleSwitchModel"
        >
          <ArrowRightLeft :size="11" aria-hidden="true" />
          <span>切换模型</span>
        </button>
      </div>

      <!-- ~ 明细区：滑动分段切页 + 无框清单 -->
      <div v-if="accountIsAuthenticated" class="sheet-body">
        <div class="segment-rail" role="tablist" aria-label="额度明细视图">
          <span
            class="segment-thumb"
            :class="{'is-second': activeTab === 'ledgers'}"
            aria-hidden="true"
          />
          <button
            type="button"
            role="tab"
            class="segment-btn"
            :aria-selected="activeTab === 'grants'"
            :class="{'is-active': activeTab === 'grants'}"
            @click="activeTab = 'grants'"
          >
            <span>额度包</span>
            <span v-if="quota.loaded" class="segment-count type-display">{{ activeGrants.length }}</span>
          </button>
          <button
            type="button"
            role="tab"
            class="segment-btn"
            :aria-selected="activeTab === 'ledgers'"
            :class="{'is-active': activeTab === 'ledgers'}"
            @click="activeTab = 'ledgers'"
          >
            <span>消耗热力</span>
          </button>
        </div>

        <!-- ~ 额度包视图 -->
        <div v-if="activeTab === 'grants'" class="sheet-scroll" role="tabpanel">
          <div v-if="quota.loading && !quota.loaded" class="sheet-empty">
            <LoaderCircle class="quota-spin" :size="13" aria-hidden="true" />
            <span>正在读取额度包…</span>
          </div>
          <div v-else-if="!activeGrants.length" class="sheet-empty">
            暂无有效额度包
          </div>
          <div v-else class="grant-list">
            <div
              v-for="(grant, idx) in activeGrants"
              :key="grant.id"
              class="grant-item"
              :style="{'--stagger': `${Math.min(idx, 5) * 30}ms`}"
            >
              <div class="grant-row">
                <span class="grant-name" :title="formatGrantTitle(grant.title, grant.totalTokens)">
                  {{ formatGrantTitle(grant.title, grant.totalTokens) }}
                </span>
                <span
                  class="grant-figure type-display"
                  :title="`剩余 ${formatTokenExact(grant.remainingTokens)} / 初始 ${formatTokenExact(grant.totalTokens)}`"
                >
                  <b>{{ formatTokenCompact(grant.remainingTokens) }}</b>
                  <small>/ {{ formatTokenCompact(grant.totalTokens) }}</small>
                </span>
              </div>

              <div class="grant-meta">
                <span>{{ formatGrantSourceLabel(grant.sourceType) }}</span>
                <span aria-hidden="true">·</span>
                <span>{{ grant.expiresAt ? `${formatShortDate(grant.expiresAt)} 到期` : '永久有效' }}</span>
              </div>

              <div class="grant-meter" aria-hidden="true">
                <span
                  class="grant-meter-fill"
                  :style="{width: `${grantRatio(grant.remainingTokens, grant.totalTokens)}%`}"
                />
              </div>
            </div>
          </div>
        </div>

        <!-- ~ Git 风格消耗热力图视图 -->
        <div v-else class="heatmap-view" role="tabpanel">
          <div v-if="ledgers.loading && !ledgers.loaded" class="sheet-empty">
            <LoaderCircle class="quota-spin" :size="13" aria-hidden="true" />
            <span>正在绘制消耗热力图…</span>
          </div>
          <div v-else-if="ledgers.error" class="sheet-empty is-error">
            <span>{{ ledgers.error }}</span>
            <button type="button" class="sheet-notice-btn" @click="refreshAccountLedgers(1, LEDGER_HEATMAP_PAGE_SIZE)">重试</button>
          </div>
          <template v-else>
            <div class="heatmap-summary">
              <span>
                近 {{ HEATMAP_WEEKS }} 周消耗
                <b class="type-display">{{ formatTokenCompact(heatmapData.totalConsumed) }}</b>
              </span>
              <span class="heatmap-summary-meta type-display">
                {{ heatmapData.totalCalls }} 次 · {{ heatmapData.activeDays }} 天活跃
              </span>
            </div>

            <!-- ~ 月份刻度 + 周列矩阵 -->
            <div class="heatmap-board" @mouseleave="hoveredDayKey = ''">
              <div class="heatmap-months" aria-hidden="true">
                <span
                  v-for="m in heatmapData.monthLabels"
                  :key="`${m.col}-${m.text}`"
                  class="heatmap-month-label"
                  :style="{gridColumnStart: m.col + 1}"
                >
                  {{ m.text }}
                </span>
              </div>

              <div class="heatmap-grid-wrap">
                <div class="heatmap-weekdays" aria-hidden="true">
                  <span>一</span>
                  <span />
                  <span>三</span>
                  <span />
                  <span>五</span>
                  <span />
                  <span />
                </div>

                <div class="heatmap-weeks" role="grid" :aria-label="`近 ${HEATMAP_WEEKS} 周每日消耗热力图`">
                  <div v-for="(col, colIdx) in heatmapData.weeks" :key="colIdx" class="heatmap-col" role="row">
                    <template v-for="cell in col" :key="cell.key">
                      <span v-if="cell.future" class="heatmap-cell is-future" aria-hidden="true" />
                      <button
                        v-else
                        type="button"
                        role="gridcell"
                        class="heatmap-cell"
                        :class="[
                          `lv-${cell.level}`,
                          {
                            'is-grant-only': cell.grantOnly,
                            'is-pinned': pinnedDayKey === cell.key,
                          },
                        ]"
                        :aria-label="`${cell.dateLabel} ${cell.weekdayLabel}：消耗 ${formatTokenExact(cell.consumed)} Tokens，${cell.count} 条记录`"
                        @mouseenter="hoveredDayKey = cell.key"
                        @focus="hoveredDayKey = cell.key"
                        @blur="hoveredDayKey = ''"
                        @click="togglePinDay(cell)"
                      />
                    </template>
                  </div>
                </div>
              </div>
            </div>

            <!-- ~ 悬浮读数与五阶图例 -->
            <div class="heatmap-foot">
              <span v-if="focusedDay" class="heatmap-readout">
                <b class="type-mono">{{ focusedDay.dateLabel }}</b>
                <span>{{ focusedDay.weekdayLabel }}</span>
                <template v-if="focusedDay.consumed > 0">
                  <span class="heatmap-sep">·</span>
                  <b class="type-display">-{{ formatTokenCompact(focusedDay.consumed) }}</b>
                </template>
                <template v-if="focusedDay.granted > 0">
                  <span class="heatmap-sep">·</span>
                  <b class="type-display">+{{ formatTokenCompact(focusedDay.granted) }}</b>
                </template>
                <template v-if="focusedDay.count === 0">
                  <span class="heatmap-sep">·</span>
                  <span>无消耗</span>
                </template>
              </span>
              <span v-else class="heatmap-readout is-idle">
                悬停预览，点击方格查看当日记录
              </span>

              <div class="heatmap-legend" aria-hidden="true">
                <span>少</span>
                <i class="heatmap-swatch lv-0" />
                <i class="heatmap-swatch lv-1" />
                <i class="heatmap-swatch lv-2" />
                <i class="heatmap-swatch lv-3" />
                <i class="heatmap-swatch lv-4" />
                <span>多</span>
              </div>
            </div>

            <!-- ~ 点击锁定某日后的精简下钻明细 -->
            <div v-if="pinnedDay" class="heatmap-drill">
              <div class="heatmap-drill-head">
                <span class="type-mono">{{ pinnedDay.dateLabel }} {{ pinnedDay.weekdayLabel }} · {{ pinnedDay.items.length }} 条</span>
                <button
                  type="button"
                  class="heatmap-drill-close"
                  aria-label="收起当日明细"
                  @click="pinnedDayKey = ''"
                >
                  ×
                </button>
              </div>
              <div class="heatmap-drill-list">
                <div v-for="item in pinnedDay.items" :key="item.id" class="heatmap-drill-row">
                  <span class="heatmap-drill-time type-mono">{{ formatClock(item.createdAt) }}</span>
                  <span class="heatmap-drill-title" :title="formatLedgerTitle(item)">
                    {{ item.modelCode || formatLedgerTitle(item) }}
                  </span>
                  <strong class="heatmap-drill-delta type-display">
                    {{ formatSignedTokens(item.deltaTokens) }}
                  </strong>
                </div>
              </div>
            </div>
          </template>
        </div>
      </div>

      <!-- ~ 底部全宽融合动作栏 -->
      <footer v-if="accountIsAuthenticated" class="sheet-dock">
        <button type="button" class="dock-action" @click="handleOpenAPIKeys">
          <KeyRound :size="13" class="dock-icon" aria-hidden="true" />
          <span class="dock-label">对外 API 密钥</span>
          <span class="dock-hint">供第三方客户端调用</span>
          <ChevronRight class="dock-arrow" :size="13" aria-hidden="true" />
        </button>
      </footer>
    </section>
  </n-popover>

  <AccountApiKeysDialog v-model:show="apiKeysOpen" />
</template>

<style scoped lang="scss">
// =============== 极简环形额度指示器（Codex 风格） ===============
.quota-ring-trigger {
  display: inline-grid;
  place-items: center;
  flex: none;
  width: 30px;
  height: 30px;
  padding: 0;
  border: none;
  border-radius: 999px;
  background: transparent;
  color: var(--ds-text-primary);
  cursor: pointer;
  transition:
    background-color 150ms cubic-bezier(0.23, 1, 0.32, 1),
    color 150ms ease,
    opacity 150ms ease,
    transform 110ms cubic-bezier(0.23, 1, 0.32, 1);

  &.is-compact {
    width: 28px;
    height: 28px;
  }

  &:hover,
  &.is-open {
    background: var(--ds-hover-bg);
  }

  &:active {
    transform: scale(0.94);
  }

  &.is-low {
    color: var(--ds-warning);
  }

  &.is-exhausted {
    color: var(--ds-error);
  }

  &.is-disabled,
  &.is-unauthenticated {
    color: var(--ds-text-muted);
    opacity: 0.55;
  }
}

.quota-ring-svg {
  width: 19px;
  height: 19px;
  transform: rotate(-90deg);
}

.quota-ring-trigger.is-compact .quota-ring-svg {
  width: 17px;
  height: 17px;
}

.quota-ring-trigger.is-loading .quota-ring-svg {
  animation: quota-spin 0.95s linear infinite;
}

.quota-ring-track {
  stroke: var(--ds-border-default);
}

.quota-ring-arc {
  stroke: currentColor;
  opacity: 0.88;
  transition: stroke-dashoffset 400ms cubic-bezier(0.23, 1, 0.32, 1);
}

.quota-ring-trigger.is-exhausted .quota-ring-track {
  stroke: var(--ds-error-border);
}

// =============== 单色极简弹层主体（纯 --ds-* 变量自动适配日夜主题） ===============
.quota-sheet {
  width: min(376px, calc(100vw - 32px));
  max-height: min(480px, calc(100vh - 32px));
  display: flex;
  flex-direction: column;
  overflow: hidden;
  border-radius: 12px;
  border: 1px solid var(--ds-border-default);
  background: var(--ds-bg-panel-elevated);
  box-shadow:
    inset 0 1px 0 rgb(255 255 255 / 0.05),
    0 22px 54px -14px rgb(0 0 0 / 0.48),
    0 4px 14px -4px rgb(0 0 0 / 0.24);
  color: var(--ds-text-primary);
  font-size: 12.5px;
  transform-origin: top right;
  animation: sheet-enter 170ms cubic-bezier(0.23, 1, 0.32, 1);

  &.from-top-start {
    transform-origin: bottom left;
  }

  &.from-top-end {
    transform-origin: bottom right;
  }

  &.from-bottom-start {
    transform-origin: top left;
  }
}

// =============== 余额主视觉区 ===============
.sheet-hero {
  flex: none;
  display: flex;
  flex-direction: column;
  gap: 10px;
  padding: 13px 16px 11px;
  border-bottom: 1px solid var(--ds-border-subtle);
}

.sheet-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.sheet-heading {
  display: inline-flex;
  align-items: center;
  gap: 8px;
}

.sheet-title {
  font-size: 12px;
  font-weight: 500;
  letter-spacing: 0.01em;
  color: var(--ds-text-secondary);
}

.sheet-state-tag {
  padding: 1px 6px;
  border-radius: 4px;
  background: var(--ds-hover-bg);
  color: var(--ds-text-muted);
  font-size: 10.5px;
  font-weight: 500;
  line-height: 1.5;
}

.quota-sheet.is-low .sheet-state-tag {
  background: var(--ds-warning-bg);
  color: var(--ds-warning);
}

.quota-sheet.is-exhausted .sheet-state-tag {
  background: var(--ds-error-bg);
  color: var(--ds-error);
}

.sheet-refresh {
  display: inline-grid;
  place-items: center;
  width: 24px;
  height: 24px;
  padding: 0;
  border: 1px solid transparent;
  border-radius: 6px;
  background: transparent;
  color: var(--ds-text-muted);
  cursor: pointer;
  transition: color 140ms ease, background-color 140ms ease, transform 110ms ease-out;

  &:hover:enabled {
    color: var(--ds-text-primary);
    background: var(--ds-hover-bg);
  }

  &:active:enabled {
    transform: scale(0.92);
  }

  &:disabled {
    opacity: 0.38;
    cursor: default;
  }
}

.sheet-balance {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.balance-top {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 12px;
}

.balance-main {
  display: flex;
  align-items: baseline;
  gap: 7px;
  min-width: 0;
}

.balance-figure {
  font-size: 28px;
  font-weight: 600;
  line-height: 1.05;
  letter-spacing: -0.025em;
  font-variant-numeric: tabular-nums;
  color: var(--ds-text-primary);
}

.balance-unit {
  font-size: 12px;
  font-weight: 400;
  color: var(--ds-text-muted);
}

.balance-ratio {
  font-size: 12.5px;
  font-weight: 500;
  font-variant-numeric: tabular-nums;
  color: var(--ds-text-muted);
}

.balance-sub {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px;
  font-size: 11px;
  color: var(--ds-text-muted);
  font-variant-numeric: tabular-nums;
}

.balance-sep {
  opacity: 0.45;
}

.balance-meter {
  height: 2px;
  margin-top: 4px;
  overflow: hidden;
  border-radius: 999px;
  background: var(--ds-border-subtle);
}

.balance-meter-fill {
  display: block;
  height: 100%;
  border-radius: 999px;
  background: var(--ds-text-primary);
  opacity: 0.82;
  transition: width 400ms cubic-bezier(0.23, 1, 0.32, 1);
}

.quota-sheet.is-low .balance-meter-fill {
  background: var(--ds-warning);
  opacity: 0.9;
}

.quota-sheet.is-exhausted .balance-meter-fill {
  background: var(--ds-error);
  opacity: 0.9;
}

.sheet-expiring {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  color: var(--ds-text-secondary);
  font-size: 11px;
  line-height: 1.4;
}

// =============== 三栏极简遥测 ===============
.sheet-telemetry {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(0, 1fr));
  padding-top: 9px;
  border-top: 1px solid var(--ds-border-subtle);
}

.telemetry-item {
  display: flex;
  flex-direction: column;
  gap: 3px;
  padding: 0 10px;
  border-right: 1px solid var(--ds-border-subtle);

  &:first-child {
    padding-left: 0;
  }

  &:last-child {
    padding-right: 0;
    border-right: none;
  }
}

.telemetry-label {
  font-size: 10.5px;
  color: var(--ds-text-muted);
}

.telemetry-value {
  font-size: 12.5px;
  font-weight: 500;
  font-variant-numeric: tabular-nums;
  color: var(--ds-text-primary);
}

// =============== 异常与引导条 ===============
.sheet-notice {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 9px 18px;
  border-bottom: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-panel);
  color: var(--ds-text-secondary);
  font-size: 11.5px;
  line-height: 1.45;

  &.is-warning {
    color: var(--ds-warning);
  }

  &.is-error {
    color: var(--ds-error);
  }
}

.sheet-notice-btn {
  display: inline-flex;
  flex: none;
  align-items: center;
  gap: 4px;
  padding: 3px 8px;
  border: 1px solid var(--ds-border-default);
  border-radius: 5px;
  background: transparent;
  color: inherit;
  font-size: 11px;
  font-weight: 500;
  cursor: pointer;
  white-space: nowrap;
  transition: background-color 140ms ease, transform 110ms ease-out;

  &:hover {
    background: var(--ds-hover-bg);
  }

  &:active {
    transform: scale(0.96);
  }
}

// =============== 明细主体与滑块切页 ===============
.sheet-body {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  overscroll-behavior: contain;
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 10px 14px 8px;
}

.segment-rail {
  position: relative;
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  padding: 3px;
  border-radius: 8px;
  background: var(--ds-bg-panel);
  border: 1px solid var(--ds-border-subtle);
}

.segment-thumb {
  pointer-events: none;
  position: absolute;
  top: 3px;
  bottom: 3px;
  left: 3px;
  width: calc(50% - 3px);
  border-radius: 5.5px;
  background: var(--ds-bg-panel-elevated);
  border: 1px solid var(--ds-border-default);
  transform: translateX(0);
  transition: transform 210ms cubic-bezier(0.23, 1, 0.32, 1);

  &.is-second {
    transform: translateX(100%);
  }
}

.segment-btn {
  position: relative;
  z-index: 1;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 5px;
  height: 26px;
  border: none;
  border-radius: 5.5px;
  background: transparent;
  color: var(--ds-text-muted);
  font-size: 12px;
  font-weight: 500;
  cursor: pointer;
  transition: color 140ms ease;

  &:hover {
    color: var(--ds-text-secondary);
  }

  &.is-active {
    color: var(--ds-text-primary);
    font-weight: 600;
  }
}

.segment-count {
  font-size: 11px;
  color: var(--ds-text-muted);
}

// =============== 滚动列表区（极简无框） ===============
.sheet-scroll {
  max-height: 224px;
  overflow-y: auto;
  overscroll-behavior: contain;
  margin: 0 -4px;
  padding: 0 4px;
}

.sheet-empty {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 6px;
  padding: 24px 8px;
  color: var(--ds-text-muted);
  font-size: 12px;

  &.is-error {
    color: var(--ds-error);
  }
}

.grant-list,
.ledger-list {
  display: flex;
  flex-direction: column;
}

.grant-item,
.ledger-item {
  border-radius: 7px;
  transition: background-color 140ms ease;
  animation: row-fade-in 200ms cubic-bezier(0.23, 1, 0.32, 1) backwards;
  animation-delay: var(--stagger, 0ms);

  &:hover {
    background: var(--ds-hover-bg);
  }
}

.grant-item {
  display: flex;
  flex-direction: column;
  gap: 5px;
  padding: 10px 8px;
}

.grant-row {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 12px;
  min-width: 0;
}

.grant-name {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 12.5px;
  font-weight: 500;
  color: var(--ds-text-primary);
}

.grant-figure {
  flex: none;
  font-size: 12px;
  font-variant-numeric: tabular-nums;

  b {
    font-weight: 600;
    color: var(--ds-text-primary);
  }

  small {
    margin-left: 2px;
    font-size: 11px;
    font-weight: 400;
    color: var(--ds-text-muted);
  }
}

.grant-meta {
  display: flex;
  align-items: center;
  gap: 5px;
  font-size: 11px;
  color: var(--ds-text-muted);
  font-variant-numeric: tabular-nums;
}

.grant-meter {
  height: 2px;
  margin-top: 3px;
  overflow: hidden;
  border-radius: 999px;
  background: var(--ds-border-subtle);
}

.grant-meter-fill {
  display: block;
  height: 100%;
  border-radius: 999px;
  background: var(--ds-text-secondary);
  transition: width 380ms cubic-bezier(0.23, 1, 0.32, 1);
}

// =============== Git 风格单色热力图 ===============
.heatmap-view {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding: 0 2px 2px;
}

.heatmap-summary {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 8px;
  font-size: 11px;
  color: var(--ds-text-muted);

  b {
    margin-left: 3px;
    font-size: 12px;
    font-weight: 600;
    color: var(--ds-text-primary);
  }
}

.heatmap-summary-meta {
  font-size: 11px;
  font-variant-numeric: tabular-nums;
  color: var(--ds-text-muted);
}

.heatmap-board {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.heatmap-months {
  display: grid;
  grid-template-columns: repeat(20, minmax(0, 1fr));
  gap: 2.5px;
  padding-left: 19px;
  font-size: 9.5px;
  line-height: 1;
  color: var(--ds-text-muted);
}

.heatmap-month-label {
  white-space: nowrap;
}

.heatmap-grid-wrap {
  display: flex;
  align-items: stretch;
  gap: 5px;
}

.heatmap-weekdays {
  width: 14px;
  flex: none;
  display: grid;
  grid-template-rows: repeat(7, minmax(0, 1fr));
  gap: 2.5px;
  font-size: 9.5px;
  line-height: 1;
  color: var(--ds-text-muted);

  span {
    display: flex;
    align-items: center;
  }
}

.heatmap-weeks {
  flex: 1;
  min-width: 0;
  display: grid;
  grid-template-columns: repeat(20, minmax(0, 1fr));
  gap: 2.5px;
}

.heatmap-col {
  display: grid;
  grid-template-rows: repeat(7, minmax(0, 1fr));
  gap: 2.5px;
}

.heatmap-cell {
  width: 100%;
  aspect-ratio: 1;
  padding: 0;
  border: none;
  border-radius: 2.5px;
  cursor: pointer;
  transition: transform 110ms cubic-bezier(0.23, 1, 0.32, 1), outline-color 110ms ease;

  &.is-future {
    visibility: hidden;
    pointer-events: none;
  }

  &.lv-0 {
    background: color-mix(in srgb, var(--ds-text-primary) 5%, transparent);
    box-shadow: inset 0 0 0 1px var(--ds-border-subtle);
  }

  &.lv-1 {
    background: color-mix(in srgb, var(--ds-text-primary) 24%, transparent);
  }

  &.lv-2 {
    background: color-mix(in srgb, var(--ds-text-primary) 46%, transparent);
  }

  &.lv-3 {
    background: color-mix(in srgb, var(--ds-text-primary) 68%, transparent);
  }

  &.lv-4 {
    background: color-mix(in srgb, var(--ds-text-primary) 90%, transparent);
  }

  &.is-grant-only {
    background: color-mix(in srgb, var(--ds-text-primary) 11%, transparent);
    box-shadow: inset 0 0 0 1px color-mix(in srgb, var(--ds-text-primary) 34%, transparent);
  }

  &:hover,
  &:focus-visible {
    outline: 1.5px solid var(--ds-text-primary);
    outline-offset: 1px;
    transform: scale(1.12);
    z-index: 1;
  }

  &.is-pinned {
    outline: 1.5px solid var(--ds-text-primary);
    outline-offset: 1px;
  }
}

.heatmap-foot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  min-height: 18px;
  padding-top: 2px;
}

.heatmap-readout {
  display: inline-flex;
  align-items: baseline;
  gap: 4px;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 11px;
  color: var(--ds-text-secondary);
  font-variant-numeric: tabular-nums;

  b {
    font-weight: 600;
    color: var(--ds-text-primary);
  }

  &.is-idle {
    color: var(--ds-text-muted);
  }
}

.heatmap-sep {
  opacity: 0.45;
}

.heatmap-legend {
  display: inline-flex;
  flex: none;
  align-items: center;
  gap: 3px;
  font-size: 10px;
  color: var(--ds-text-muted);
}

.heatmap-swatch {
  display: inline-block;
  width: 9px;
  height: 9px;
  border-radius: 2px;

  &.lv-0 {
    background: color-mix(in srgb, var(--ds-text-primary) 5%, transparent);
    box-shadow: inset 0 0 0 1px var(--ds-border-subtle);
  }

  &.lv-1 {
    background: color-mix(in srgb, var(--ds-text-primary) 24%, transparent);
  }

  &.lv-2 {
    background: color-mix(in srgb, var(--ds-text-primary) 46%, transparent);
  }

  &.lv-3 {
    background: color-mix(in srgb, var(--ds-text-primary) 68%, transparent);
  }

  &.lv-4 {
    background: color-mix(in srgb, var(--ds-text-primary) 90%, transparent);
  }
}

.heatmap-drill {
  margin-top: 2px;
  padding-top: 8px;
  border-top: 1px solid var(--ds-border-subtle);
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.heatmap-drill-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-size: 10.5px;
  color: var(--ds-text-muted);
}

.heatmap-drill-close {
  border: none;
  background: transparent;
  padding: 0 3px;
  color: var(--ds-text-muted);
  font-size: 14px;
  line-height: 1;
  cursor: pointer;

  &:hover {
    color: var(--ds-text-primary);
  }
}

.heatmap-drill-list {
  max-height: 96px;
  overflow-y: auto;
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.heatmap-drill-row {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 3px 4px;
  border-radius: 4px;
  font-size: 11px;

  &:hover {
    background: var(--ds-hover-bg);
  }
}

.heatmap-drill-time {
  flex: none;
  color: var(--ds-text-muted);
  font-size: 10.5px;
}

.heatmap-drill-title {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--ds-text-secondary);
}

.heatmap-drill-delta {
  flex: none;
  font-weight: 600;
  font-variant-numeric: tabular-nums;
  color: var(--ds-text-primary);
}

// =============== 底部全宽融合动作栏 ===============
.sheet-dock {
  flex: none;
  border-top: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-panel);
}

.dock-action {
  display: flex;
  width: 100%;
  align-items: center;
  gap: 8px;
  padding: 9px 14px;
  border: none;
  background: transparent;
  color: var(--ds-text-primary);
  font-size: 12px;
  cursor: pointer;
  transition: background-color 140ms ease;

  &:hover {
    background: var(--ds-hover-bg);

    .dock-arrow {
      transform: translateX(2px);
      color: var(--ds-text-primary);
    }
  }

  &:active {
    background: var(--ds-active-bg);
  }
}

.dock-icon {
  flex: none;
  color: var(--ds-text-secondary);
}

.dock-label {
  font-weight: 500;
}

.dock-hint {
  margin-left: auto;
  font-size: 11px;
  color: var(--ds-text-muted);
}

.dock-arrow {
  flex: none;
  color: var(--ds-text-muted);
  transition: transform 150ms cubic-bezier(0.23, 1, 0.32, 1), color 140ms ease;
}

// =============== 极简动效 ===============
.quota-spin {
  animation: quota-spin 0.85s linear infinite;
}

@keyframes quota-spin {
  to {
    transform: rotate(1turn);
  }
}

@keyframes sheet-enter {
  from {
    opacity: 0;
    transform: scale(0.97) translateY(-3px);
  }
  to {
    opacity: 1;
    transform: scale(1) translateY(0);
  }
}

@keyframes row-fade-in {
  from {
    opacity: 0;
    transform: translateY(3px);
  }
  to {
    opacity: 1;
    transform: translateY(0);
  }
}

:global(.ds-page-animations-off) .quota-ring-trigger,
:global(.ds-page-animations-off) .quota-ring-trigger *,
:global(.ds-page-animations-off) .quota-sheet,
:global(.ds-page-animations-off) .quota-sheet * {
  transition: none !important;
  animation: none !important;
}

@media (prefers-reduced-motion: reduce) {
  .quota-ring-trigger,
  .quota-ring-trigger *,
  .quota-sheet,
  .quota-sheet * {
    transition: none !important;
    animation: none !important;
  }
}
</style>

<script lang="ts">
// SVG 图案与渐变 ID 需在文档内唯一，按组件实例递增编号。
let studioChartSerial = 0
</script>

<script setup lang="ts">
import {ChevronRight, HardDrive} from '@lucide/vue'
import {computed, ref} from 'vue'
import type {ForumMyOverview, ForumMyPostFilterStatus} from '../../types/forum'

// =============== 创作管理可视化仪表卡 ===============
// 说明：面向本人主页右侧栏，将各状态帖子（已发布、审核中、未通过、已下架）与本地草稿合成为交互式轨道环形图，
//       下方附带双向联动的占比列表与 2 GiB 云端托管空间刻度条。
// 交互：悬停或聚焦任意环段或列表行时双向高亮并切换环心读数；点击任一状态直接筛选左侧「我的主页」列表或切至「草稿箱」。
// 边界：总数为 0 时渲染虚线空轨道与可读空态；单状态占 100% 时绘制整环不留断口；微小占比保留最小可见弧长但展示真实百分比。

interface StudioSegmentItem {
  readonly key: 'published' | 'pending' | 'rejected' | 'hidden' | 'drafts'
  readonly label: string
  readonly count: number
  readonly share: number
  readonly colorVar: string
  readonly isLocal?: boolean
  readonly isAlert?: boolean
  readonly targetStatus: ForumMyPostFilterStatus
  readonly targetSection: 'posts' | 'drafts'
}

interface ArcGeometry {
  readonly key: StudioSegmentItem['key']
  readonly path: string
  readonly colorVar: string
  readonly isLocal: boolean
  readonly isFullCircle: boolean
  readonly label: string
  readonly count: number
  readonly share: number
  readonly targetStatus: ForumMyPostFilterStatus
  readonly targetSection: 'posts' | 'drafts'
}

const props = defineProps<{
  readonly overview: ForumMyOverview | null
  readonly localDraftsCount: number
  readonly activeSection?: 'posts' | 'drafts'
  readonly activeStatus?: ForumMyPostFilterStatus
}>()

const emit = defineEmits<{
  (event: 'select-filter', status: ForumMyPostFilterStatus, section: 'posts' | 'drafts'): void
}>()

const uid = `forum-studio-${++studioChartSerial}`
const activeKey = ref<StudioSegmentItem['key'] | null>(null)

// =============== 状态口径与占比计算 ===============
// 说明：云端帖子使用服务端 postCounts，本地草稿使用 SQLite 草稿计数；仅当存在已下架帖时展示「已下架」行以保持侧栏紧凑。
const rawCounts = computed(() => {
  const counts = props.overview?.postCounts
  const published = Math.max(0, counts?.published ?? 0)
  const pending = Math.max(0, counts?.pending ?? 0)
  const rejected = Math.max(0, counts?.rejected ?? 0)
  const hidden = Math.max(0, counts?.hidden ?? 0)
  const drafts = Math.max(0, props.localDraftsCount ?? 0)
  return {published, pending, rejected, hidden, drafts}
})

const totalCreations = computed(() => {
  const c = rawCounts.value
  return c.published + c.pending + c.rejected + c.hidden + c.drafts
})

const segments = computed<StudioSegmentItem[]>(() => {
  const c = rawCounts.value
  const total = totalCreations.value
  const ratio = (n: number) => (total > 0 ? n / total : 0)

  const list: StudioSegmentItem[] = [
    {
      key: 'published',
      label: '已发布',
      count: c.published,
      share: ratio(c.published),
      colorVar: 'var(--ds-success)',
      targetStatus: 'published',
      targetSection: 'posts',
    },
    {
      key: 'pending',
      label: '审核中',
      count: c.pending,
      share: ratio(c.pending),
      colorVar: 'var(--ds-warning)',
      targetStatus: 'pending',
      targetSection: 'posts',
    },
    {
      key: 'rejected',
      label: '未通过',
      count: c.rejected,
      share: ratio(c.rejected),
      colorVar: 'var(--ds-error)',
      isAlert: c.rejected > 0,
      targetStatus: 'rejected',
      targetSection: 'posts',
    },
    {
      key: 'drafts',
      label: '本地草稿',
      count: c.drafts,
      share: ratio(c.drafts),
      colorVar: 'var(--ds-brand)',
      isLocal: true,
      targetStatus: 'all',
      targetSection: 'drafts',
    },
  ]

  if (c.hidden > 0) {
    list.splice(3, 0, {
      key: 'hidden',
      label: '已下架',
      count: c.hidden,
      share: ratio(c.hidden),
      colorVar: 'var(--ds-text-muted)',
      targetStatus: 'hidden',
      targetSection: 'posts',
    })
  }

  return list
})

const activeSegment = computed(() => (
  activeKey.value ? segments.value.find((item) => item.key === activeKey.value) ?? null : null
))

// =============== 轨道环形图 SVG 几何 ===============
// 说明：画布 160×160，环半径 56，外圈 24 道精密刻度线；多段时留 5° 缝隙并保证极小非零项至少占 10° 以便点击与辨识。
const VIEW_SIZE = 160
const CX = 80
const CY = 80
const RING_R = 56
const TICK_INNER = 68
const TICK_OUTER_MINOR = 72
const TICK_OUTER_MAJOR = 75

const dialTicks = computed(() => {
  const ticks: Array<{x1: number; y1: number; x2: number; y2: number; major: boolean}> = []
  const count = 24
  for (let i = 0; i < count; i++) {
    const angle = (i * 360) / count - 90
    const rad = (angle * Math.PI) / 180
    const major = i % 6 === 0
    const r2 = major ? TICK_OUTER_MAJOR : TICK_OUTER_MINOR
    ticks.push({
      x1: CX + TICK_INNER * Math.cos(rad),
      y1: CY + TICK_INNER * Math.sin(rad),
      x2: CX + r2 * Math.cos(rad),
      y2: CY + r2 * Math.sin(rad),
      major,
    })
  }
  return ticks
})

function polarToCartesian(radius: number, angleDeg: number): {x: number; y: number} {
  const rad = ((angleDeg - 90) * Math.PI) / 180
  return {
    x: CX + radius * Math.cos(rad),
    y: CY + radius * Math.sin(rad),
  }
}

function buildArcPath(radius: number, startDeg: number, endDeg: number): string {
  const start = polarToCartesian(radius, startDeg)
  const end = polarToCartesian(radius, endDeg)
  const sweep = endDeg - startDeg
  const largeArcFlag = sweep > 180 ? 1 : 0
  return `M ${start.x.toFixed(2)} ${start.y.toFixed(2)} A ${radius} ${radius} 0 ${largeArcFlag} 1 ${end.x.toFixed(2)} ${end.y.toFixed(2)}`
}

const arcs = computed<ArcGeometry[]>(() => {
  const nonZero = segments.value.filter((item) => item.count > 0)
  if (!nonZero.length) return []

  if (nonZero.length === 1) {
    const only = nonZero[0]
    return [{
      key: only.key,
      path: '',
      colorVar: only.colorVar,
      isLocal: Boolean(only.isLocal),
      isFullCircle: true,
      label: only.label,
      count: only.count,
      share: 1,
      targetStatus: only.targetStatus,
      targetSection: only.targetSection,
    }]
  }

  const gapDeg = 5
  const minArcDeg = 10
  const availableDeg = 360 - gapDeg * nonZero.length

  // 先按比例分配角度，再对小于最小可见弧长的项做保底并从大项按权重回收，确保总角度严格闭合。
  const rawAngles = nonZero.map((item) => item.share * availableDeg)
  const clamped = rawAngles.map((deg) => Math.max(minArcDeg, deg))
  const excess = clamped.reduce((sum, deg) => sum + deg, 0) - availableDeg
  if (excess > 0.001) {
    const adjustable = clamped.reduce((sum, deg) => sum + Math.max(0, deg - minArcDeg), 0)
    if (adjustable > 0) {
      for (let i = 0; i < clamped.length; i++) {
        const slack = Math.max(0, clamped[i] - minArcDeg)
        clamped[i] -= (slack / adjustable) * excess
      }
    }
  }

  let cursor = gapDeg / 2
  return nonZero.map((item, idx) => {
    const span = clamped[idx]
    const startDeg = cursor
    const endDeg = cursor + span
    cursor = endDeg + gapDeg
    return {
      key: item.key,
      path: buildArcPath(RING_R, startDeg, endDeg),
      colorVar: item.colorVar,
      isLocal: Boolean(item.isLocal),
      isFullCircle: false,
      label: item.label,
      count: item.count,
      share: item.share,
      targetStatus: item.targetStatus,
      targetSection: item.targetSection,
    }
  })
})

function formatPercentText(share: number): string {
  if (!Number.isFinite(share) || share <= 0) return '0%'
  const pct = share * 100
  if (pct >= 99.95) return '100%'
  if (pct < 1) return '<1%'
  return `${Math.round(pct)}%`
}

// =============== 托管空间配额遥测 ===============
// 说明：将 2 GiB 托管空间换算为紧凑字节文案与 16 格分段仪表，便于在侧栏窄宽度下直观感知余量。
const quotaUsedBytes = computed(() => Math.max(0, props.overview?.quota.usedBytes ?? 0))
const quotaLimitBytes = computed(() => Math.max(1, props.overview?.quota.limitBytes ?? 2147483648))
const quotaRatio = computed(() => Math.min(1, quotaUsedBytes.value / quotaLimitBytes.value))
const quotaPercent = computed(() => Math.round(quotaRatio.value * 1000) / 10)
const quotaPercentText = computed(() => {
  if (quotaUsedBytes.value <= 0) return '0%'
  if (quotaPercent.value < 0.1) return '<0.1%'
  return `${quotaPercent.value.toFixed(quotaPercent.value >= 10 ? 0 : 1)}%`
})
const quotaToneClass = computed(() => {
  if (quotaPercent.value >= 95) return 'is-danger'
  if (quotaPercent.value >= 80) return 'is-warning'
  return ''
})

const QUOTA_CELLS = 16
const filledQuotaCells = computed(() => {
  if (quotaUsedBytes.value <= 0) return 0
  return Math.max(1, Math.min(QUOTA_CELLS, Math.round(quotaRatio.value * QUOTA_CELLS)))
})

function formatCompactBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes <= 0) return '0 B'
  const gib = 1024 * 1024 * 1024
  const mib = 1024 * 1024
  if (bytes >= gib) return `${(bytes / gib).toFixed(bytes % gib === 0 ? 0 : 1)} GB`
  if (bytes >= mib) return `${(bytes / mib).toFixed(bytes >= 100 * mib ? 0 : 1)} MB`
  return `${Math.max(1, Math.round(bytes / 1024))} KB`
}

// =============== 交互事件 ===============
function setActive(key: StudioSegmentItem['key'] | null): void {
  activeKey.value = key
}

function isSegmentSelected(item: Pick<StudioSegmentItem, 'targetStatus' | 'targetSection'>): boolean {
  if (!props.activeSection) return false
  if (item.targetSection === 'drafts') return props.activeSection === 'drafts'
  return props.activeSection === 'posts' && props.activeStatus === item.targetStatus
}

function jumpToSegment(item: Pick<StudioSegmentItem, 'targetStatus' | 'targetSection'>): void {
  emit('select-filter', item.targetStatus, item.targetSection)
}

const chartAriaLabel = computed(() => {
  if (totalCreations.value === 0) return '创作管理分布图：暂无创作内容'
  return `创作管理分布图：共 ${totalCreations.value} 篇，${segments.value.map((s) => `${s.label} ${s.count} 篇`).join('，')}`
})
</script>

<template>
  <!-- ~ 创作管理可视化仪表卡 -->
  <!-- * 说明：展示本人全生命周期帖子分布环形图、各状态占比快捷列表与云端托管空间刻度条 -->
  <!-- * 交互：悬停/聚焦环段或状态行同步切换环心指标，点击直达对应状态的「我的帖子」或「草稿箱」 -->
  <!-- * 依赖：overview（MyOverview 配额与状态计数）与 localDraftsCount（本地草稿数量） -->
  <!-- * 边界：全部计数为 0 时呈现虚线空轨道与可点击空态行；未通过计数大于 0 时突出警示色 -->
  <div class="studio-viz">
    <header class="studio-head">
      <h3 class="studio-heading">创作管理</h3>
      <button
        type="button"
        class="studio-all-btn"
        :class="{'is-selected': activeSection === 'posts' && activeStatus === 'all'}"
        @click="emit('select-filter', 'all', 'posts')"
      >
        <span>全部帖子</span>
        <ChevronRight :size="14" aria-hidden="true" />
      </button>
    </header>

    <!-- 轨道环形分布图 -->
    <div class="ring-stage" @mouseleave="setActive(null)">
      <svg
        class="ring-svg"
        :viewBox="`0 0 ${VIEW_SIZE} ${VIEW_SIZE}`"
        role="img"
        :aria-label="chartAriaLabel"
      >
        <defs>
          <!-- 本地草稿斜纹纹理：视觉区分本机 SQLite 草稿与云端帖子 -->
          <pattern
            :id="`${uid}-draft-hatch`"
            width="6"
            height="6"
            patternUnits="userSpaceOnUse"
            patternTransform="rotate(45)"
          >
            <rect width="6" height="6" fill="var(--ds-brand)" fill-opacity="0.24" />
            <line x1="0" y1="0" x2="0" y2="6" stroke="var(--ds-brand)" stroke-width="2.4" />
          </pattern>
        </defs>

        <!-- 外圈 24 道精密刻度线 -->
        <g class="dial-ticks" aria-hidden="true">
          <line
            v-for="(tick, idx) in dialTicks"
            :key="idx"
            :x1="tick.x1"
            :y1="tick.y1"
            :x2="tick.x2"
            :y2="tick.y2"
            :class="{'is-major': tick.major}"
          />
        </g>

        <!-- 底层轨道环 -->
        <circle
          class="ring-track"
          :class="{'is-empty': totalCreations === 0}"
          :cx="CX"
          :cy="CY"
          :r="RING_R"
        />

        <!-- 内装饰细环 -->
        <circle class="ring-inner-guide" :cx="CX" :cy="CY" :r="45" />

        <!-- 各状态数据弧段 -->
        <g v-if="arcs.length > 0" class="ring-arcs">
          <template v-for="arc in arcs" :key="arc.key">
            <circle
              v-if="arc.isFullCircle"
              class="arc-seg"
              :class="{
                'is-active': activeKey === arc.key,
                'is-dimmed': activeKey !== null && activeKey !== arc.key,
                'is-local': arc.isLocal,
              }"
              :cx="CX"
              :cy="CY"
              :r="RING_R"
              :stroke="arc.isLocal ? `url(#${uid}-draft-hatch)` : arc.colorVar"
              tabindex="0"
              role="button"
              :aria-label="`${arc.label} ${arc.count} 篇，占比 ${formatPercentText(arc.share)}，点击查看`"
              @mouseenter="setActive(arc.key)"
              @focus="setActive(arc.key)"
              @blur="setActive(null)"
              @click="jumpToSegment(arc)"
              @keydown.enter.prevent="jumpToSegment(arc)"
              @keydown.space.prevent="jumpToSegment(arc)"
            />
            <path
              v-else
              class="arc-seg"
              :class="{
                'is-active': activeKey === arc.key,
                'is-dimmed': activeKey !== null && activeKey !== arc.key,
                'is-local': arc.isLocal,
              }"
              :d="arc.path"
              :stroke="arc.isLocal ? `url(#${uid}-draft-hatch)` : arc.colorVar"
              tabindex="0"
              role="button"
              :aria-label="`${arc.label} ${arc.count} 篇，占比 ${formatPercentText(arc.share)}，点击查看`"
              @mouseenter="setActive(arc.key)"
              @focus="setActive(arc.key)"
              @blur="setActive(null)"
              @click="jumpToSegment(arc)"
              @keydown.enter.prevent="jumpToSegment(arc)"
              @keydown.space.prevent="jumpToSegment(arc)"
            />
          </template>
        </g>
      </svg>

      <!-- 环心动态读数 -->
      <div class="ring-center" aria-hidden="true">
        <template v-if="activeSegment">
          <strong class="center-num type-display" :style="{color: activeSegment.isAlert ? 'var(--ds-error)' : undefined}">
            {{ activeSegment.count }}
          </strong>
          <span class="center-label">{{ activeSegment.label }}</span>
          <span class="center-sub type-display">{{ formatPercentText(activeSegment.share) }}</span>
        </template>
        <template v-else>
          <strong class="center-num type-display">{{ totalCreations }}</strong>
          <span class="center-label">{{ totalCreations > 0 ? '全部创作' : '暂无创作' }}</span>
          <span v-if="rawCounts.rejected > 0" class="center-alert">
            {{ rawCounts.rejected }} 篇待修改
          </span>
          <span v-else-if="totalCreations > 0" class="center-sub">
            公开 {{ rawCounts.published }} 篇
          </span>
        </template>
      </div>
    </div>

    <!-- 双向联动状态占比列表 -->
    <ul class="status-breakdown" aria-label="创作状态分布">
      <li v-for="item in segments" :key="item.key">
        <button
          type="button"
          class="status-row"
          :class="{
            'is-active': activeKey === item.key,
            'is-selected': isSegmentSelected(item),
            'is-dimmed': activeKey !== null && activeKey !== item.key,
            'has-alert': item.isAlert,
          }"
          @mouseenter="setActive(item.key)"
          @mouseleave="setActive(null)"
          @focus="setActive(item.key)"
          @blur="setActive(null)"
          @click="jumpToSegment(item)"
        >
          <span
            class="row-swatch"
            :class="{'is-local': item.isLocal}"
            :style="{'--swatch-color': item.colorVar}"
            aria-hidden="true"
          />
          <span class="row-name">{{ item.label }}</span>
          <span class="row-bar-track" aria-hidden="true">
            <span
              class="row-bar-fill"
              :class="{'is-local': item.isLocal}"
              :style="{
                width: item.count > 0 ? `${Math.max(8, Math.round(item.share * 100))}%` : '0%',
                '--swatch-color': item.colorVar,
              }"
            />
          </span>
          <strong class="row-count type-display">{{ item.count }}</strong>
          <span class="row-share type-display">{{ formatPercentText(item.share) }}</span>
        </button>
      </li>
    </ul>

    <!-- 云端托管空间分段刻度条 -->
    <button
      type="button"
      class="quota-band"
      :aria-label="`云端托管空间已用 ${formatCompactBytes(quotaUsedBytes)}，上限 ${formatCompactBytes(quotaLimitBytes)}，占比 ${quotaPercent}%，点击查看全部帖子管理空间`"
      @click="emit('select-filter', 'all', 'posts')"
    >
      <div class="quota-top">
        <span class="quota-title">
          <HardDrive :size="13" aria-hidden="true" />
          <span>托管空间</span>
        </span>
        <span class="quota-usage type-display">
          <strong>{{ formatCompactBytes(quotaUsedBytes) }}</strong>
          <span>/ {{ formatCompactBytes(quotaLimitBytes) }}</span>
        </span>
      </div>
      <div class="quota-meter" :class="quotaToneClass">
        <div class="quota-cells" aria-hidden="true">
          <span
            v-for="idx in QUOTA_CELLS"
            :key="idx"
            class="quota-cell"
            :class="{'is-filled': idx <= filledQuotaCells}"
          />
        </div>
        <span class="quota-pct type-display">{{ quotaPercentText }}</span>
      </div>
    </button>
  </div>
</template>

<style scoped lang="scss">
.studio-viz {
  display: flex;
  flex-direction: column;
}

.studio-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  margin-bottom: 10px;
}

.studio-heading {
  margin: 0;
  font-size: 14.5px;
  font-weight: 700;
  color: var(--ds-text-primary);
}

.studio-all-btn {
  display: inline-flex;
  align-items: center;
  gap: 2px;
  padding: 2px 4px 2px 6px;
  border: none;
  border-radius: 3px;
  background: transparent;
  color: var(--ds-text-muted);
  font: inherit;
  font-size: 12px;
  cursor: pointer;
  transition: background-color 140ms ease, color 140ms ease;

  &:hover,
  &.is-selected {
    background: var(--ds-hover-bg);
    color: var(--ds-brand);
  }
}

// =============== 轨道环形图 ===============
.ring-stage {
  position: relative;
  width: 158px;
  height: 158px;
  margin: 2px auto 12px;
}

.ring-svg {
  display: block;
  width: 100%;
  height: 100%;
  overflow: visible;
}

.dial-ticks line {
  stroke: var(--ds-border-default);
  stroke-width: 1;
  opacity: 0.45;

  &.is-major {
    stroke: var(--ds-text-muted);
    stroke-width: 1.25;
    opacity: 0.58;
  }
}

.ring-track {
  fill: none;
  stroke: var(--ds-active-bg);
  stroke-width: 11;

  &.is-empty {
    stroke: var(--ds-border-default);
    stroke-width: 8;
    stroke-dasharray: 4 5;
    opacity: 0.72;
  }
}

.ring-inner-guide {
  fill: none;
  stroke: var(--ds-border-subtle);
  stroke-width: 1;
  stroke-dasharray: 2 3;
}

.arc-seg {
  fill: none;
  stroke-width: 11;
  stroke-linecap: butt;
  cursor: pointer;
  outline: none;
  transition: stroke-width 180ms cubic-bezier(0.22, 1, 0.36, 1), opacity 180ms ease;

  &.is-active {
    stroke-width: 14.5;
  }

  &.is-dimmed {
    opacity: 0.28;
  }

  &:focus-visible {
    stroke-width: 14.5;
  }
}

.ring-center {
  position: absolute;
  inset: 0;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  padding: 0 24px;
  text-align: center;
  pointer-events: none;
}

.center-num {
  font-size: 26px;
  font-weight: 700;
  line-height: 1.05;
  color: var(--ds-text-primary);
}

.center-label {
  margin-top: 3px;
  font-size: 11.5px;
  font-weight: 500;
  color: var(--ds-text-secondary);
  line-height: 1.2;
}

.center-sub {
  margin-top: 2px;
  font-size: 10.5px;
  color: var(--ds-text-muted);
  white-space: nowrap;
}

.center-alert {
  margin-top: 3px;
  padding: 1px 6px;
  border-radius: 3px;
  background: var(--ds-error-bg);
  color: var(--ds-error);
  font-size: 10.5px;
  font-weight: 600;
  white-space: nowrap;
}

// =============== 双向联动状态列表 ===============
.status-breakdown {
  list-style: none;
  margin: 0;
  padding: 0;
  display: flex;
  flex-direction: column;
  gap: 3px;
}

.status-row {
  display: grid;
  grid-template-columns: 9px 52px minmax(0, 1fr) 24px 32px;
  align-items: center;
  gap: 7px;
  width: 100%;
  padding: 6px 6px;
  border: none;
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-secondary);
  font: inherit;
  font-size: 12.5px;
  text-align: left;
  cursor: pointer;
  transition: background-color 140ms ease, color 140ms ease, opacity 160ms ease;

  &:hover,
  &.is-active {
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }

  &.is-selected {
    background: var(--ds-active-bg);
    color: var(--ds-text-primary);
    font-weight: 600;
  }

  &.is-dimmed:not(:hover) {
    opacity: 0.45;
  }

  &.has-alert {
    .row-name,
    .row-count {
      color: var(--ds-error);
    }
  }
}

.row-swatch {
  width: 8px;
  height: 8px;
  border-radius: 2px;
  background: var(--swatch-color);

  &.is-local {
    background: repeating-linear-gradient(
      45deg,
      var(--swatch-color) 0 2px,
      transparent 2px 4px
    );
    box-shadow: inset 0 0 0 1px var(--swatch-color);
  }
}

.row-name {
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.row-bar-track {
  position: relative;
  height: 4px;
  border-radius: 2px;
  background: var(--ds-active-bg);
  overflow: hidden;
}

.row-bar-fill {
  display: block;
  height: 100%;
  border-radius: 2px;
  background: var(--swatch-color);
  transition: width 260ms cubic-bezier(0.22, 1, 0.36, 1);

  &.is-local {
    background: repeating-linear-gradient(
      -45deg,
      var(--swatch-color) 0 3px,
      transparent 3px 5px
    );
  }
}

.row-count {
  text-align: right;
  font-size: 13px;
  font-weight: 700;
  color: var(--ds-text-primary);
}

.row-share {
  text-align: right;
  font-size: 11px;
  color: var(--ds-text-muted);
}

// =============== 云端托管空间分段刻度条 ===============
.quota-band {
  margin-top: 12px;
  padding: 11px 6px 2px;
  border: none;
  border-top: 1px solid var(--ds-border-subtle);
  border-radius: 0;
  background: transparent;
  width: 100%;
  text-align: left;
  font: inherit;
  cursor: pointer;
  transition: opacity 140ms ease;

  &:hover .quota-title {
    color: var(--ds-text-primary);
  }
}

.quota-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  margin-bottom: 7px;
}

.quota-title {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font-size: 12px;
  font-weight: 600;
  color: var(--ds-text-secondary);
  transition: color 140ms ease;
}

.quota-usage {
  display: inline-flex;
  align-items: baseline;
  gap: 3px;
  font-size: 11px;
  color: var(--ds-text-muted);

  strong {
    font-size: 12px;
    font-weight: 700;
    color: var(--ds-text-primary);
  }
}

.quota-meter {
  --quota-fill: var(--ds-brand);
  display: flex;
  align-items: center;
  gap: 8px;

  &.is-warning {
    --quota-fill: var(--ds-warning);
  }

  &.is-danger {
    --quota-fill: var(--ds-error);
  }
}

.quota-cells {
  flex: 1;
  display: grid;
  grid-template-columns: repeat(16, minmax(0, 1fr));
  gap: 2px;
}

.quota-cell {
  height: 7px;
  border-radius: 1.5px;
  background: var(--ds-active-bg);
  transition: background-color 180ms ease;

  &.is-filled {
    background: var(--quota-fill);
  }
}

.quota-pct {
  min-width: 34px;
  text-align: right;
  font-size: 11px;
  font-weight: 600;
  color: var(--ds-text-muted);
  white-space: nowrap;
}

@media (prefers-reduced-motion: reduce) {
  .arc-seg,
  .row-bar-fill,
  .quota-cell {
    transition: none;
  }
}
</style>

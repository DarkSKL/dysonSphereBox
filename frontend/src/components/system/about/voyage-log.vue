<script setup lang="ts">
import {computed, ref} from 'vue'
import {ABOUT_TELEMETRY} from '../../../data/about-dossier'
import type {AboutReleaseNode} from '../../../types/about'
import AboutSectionHead from './section-head.vue'

// =============== 航迹坐标与统计计算 ===============
// 说明：将仓库真实提交与发行日期映射到 600×182 的 SVG 坐标系，供版本航迹线与月度提交柱状图共用。
// 边界：同日发行的多个版本在纵轴错开展示，避免命中区与圆点重叠。
const CHART_LEFT = 16
const CHART_WIDTH = 568
const TRACK_Y = 58
const BAR_BASE_Y = 150
const BAR_MAX_HEIGHT = 52
const MS_PER_DAY = 86_400_000

const parseDayOffset = (isoDate: string, originDate: string): number => {
  const target = new Date(`${isoDate}T00:00:00`).getTime()
  const origin = new Date(`${originDate}T00:00:00`).getTime()
  return Math.round((target - origin) / MS_PER_DAY)
}

const totalSpanDays = Math.max(1, parseDayOffset(ABOUT_TELEMETRY.timelineEnd, ABOUT_TELEMETRY.timelineStart))
const launchOffset = parseDayOffset(ABOUT_TELEMETRY.launchDate, ABOUT_TELEMETRY.timelineStart)
const snapshotOffset = parseDayOffset(ABOUT_TELEMETRY.snapshotDate, ABOUT_TELEMETRY.timelineStart)
const voyageDays = Math.max(1, snapshotOffset - launchOffset)

const toX = (dayOffset: number): number => CHART_LEFT + (dayOffset / totalSpanDays) * CHART_WIDTH

const launchX = toX(launchOffset)
const snapshotX = toX(snapshotOffset)
const launchShortDate = ABOUT_TELEMETRY.launchDate.slice(5)
const snapshotShortDate = ABOUT_TELEMETRY.snapshotDate.slice(5)

interface ComputedBar {
  readonly label: string
  readonly count: number
  readonly x: number
  readonly y: number
  readonly width: number
  readonly height: number
  readonly centerX: number
  readonly strong: boolean
}

const maxMonthlyCount = Math.max(1, ...ABOUT_TELEMETRY.monthlyCommits.map((item) => item.count))

const monthlyBars: readonly ComputedBar[] = ABOUT_TELEMETRY.monthlyCommits.map((item, index) => {
  const startDay = parseDayOffset(item.monthStart, ABOUT_TELEMETRY.timelineStart)
  const nextItem = ABOUT_TELEMETRY.monthlyCommits[index + 1]
  const endDay = nextItem ? parseDayOffset(nextItem.monthStart, ABOUT_TELEMETRY.timelineStart) : totalSpanDays
  const barHeight = Math.max(2, (item.count / maxMonthlyCount) * BAR_MAX_HEIGHT)
  const barX = toX(startDay) + 2
  const barWidth = Math.max(6, toX(endDay) - toX(startDay) - 4)
  return {
    label: item.label,
    count: item.count,
    x: barX,
    y: BAR_BASE_Y - barHeight,
    width: barWidth,
    height: barHeight,
    centerX: barX + barWidth / 2,
    strong: item.count > 30,
  }
})

interface ComputedReleaseNode {
  readonly index: number
  readonly release: AboutReleaseNode
  readonly x: number
  readonly y: number
  readonly daySinceLaunch: number
  readonly isMajor: boolean
  readonly baseRadius: number
  readonly showVersionTag: boolean
}

const releaseNodes: readonly ComputedReleaseNode[] = (() => {
  const dateStackCounter = new Map<string, number>()
  const lastIndex = ABOUT_TELEMETRY.releases.length - 1
  return ABOUT_TELEMETRY.releases.map((release, index) => {
    const stackLevel = dateStackCounter.get(release.date) ?? 0
    dateStackCounter.set(release.date, stackLevel + 1)
    const offset = parseDayOffset(release.date, ABOUT_TELEMETRY.timelineStart)
    const isMajor = /\.0\.0$/.test(release.version)
    const isMinor = /\.\d+\.0$/.test(release.version)
    return {
      index,
      release,
      x: toX(offset),
      y: TRACK_Y - stackLevel * 9,
      daySinceLaunch: Math.max(0, offset - launchOffset),
      isMajor,
      baseRadius: isMajor ? 5 : isMinor ? 3.6 : 2.5,
      showVersionTag: isMajor || index === lastIndex,
    }
  })
})()

const cruiseFromNode = releaseNodes.find((item) => item.release.version === ABOUT_TELEMETRY.cruiseFromVersion)
const cruiseToNode = releaseNodes.find((item) => item.release.version === ABOUT_TELEMETRY.cruiseToVersion)
const cruiseStartX = cruiseFromNode?.x ?? launchX
const cruiseEndX = cruiseToNode?.x ?? snapshotX
const cruiseCenterX = (cruiseStartX + cruiseEndX) / 2
const cruiseDays = cruiseFromNode && cruiseToNode
  ? Math.max(0, cruiseToNode.daySinceLaunch - cruiseFromNode.daySinceLaunch)
  : 0

// =============== 当前选中版本节点 ===============
// 说明：默认聚焦最新公开发行版，悬停、点击或键盘聚焦任意节点时实时更新下方读数栏。
const selectedIndex = ref(Math.max(0, releaseNodes.length - 1))
const selectedNode = computed(() => releaseNodes[selectedIndex.value] ?? releaseNodes[0])

const selectNode = (index: number): void => {
  selectedIndex.value = index
}
</script>

<template>
  <!-- ~ 航迹记录分区 -->
  <!-- * 说明：左侧呈现主干提交、公开发行与启航天数读数；右侧以 SVG 航迹线串联 16 个发行版本并叠加月度提交柱图 -->
  <!-- * 交互：鼠标悬停、点击或键盘 Tab 聚焦发行节点，下方读数条同步展示版本号、发布日期与相对启航天数 -->
  <!-- * 依赖：依赖 ABOUT_TELEMETRY 静态数据快照与 AboutSectionHead 抬头组件 -->
  <!-- * 边界：图表基于快照日期绘制；窄窗口下左侧读数条自动转为横向三列置于图表上方 -->
  <section class="about-section" aria-labelledby="about-voyage-title">
    <AboutSectionHead
      id="about-voyage-title"
      title="航迹记录"
      meta="数据取自仓库提交与发行标签"
    />

    <div class="voyage-layout">
      <div class="voyage-readouts">
        <div class="voyage-readout">
          <div class="voyage-readout-val type-display">
            {{ ABOUT_TELEMETRY.totalCommits }}<small>次</small>
          </div>
          <div class="voyage-readout-label">主干提交</div>
        </div>
        <div class="voyage-readout">
          <div class="voyage-readout-val type-display">
            {{ ABOUT_TELEMETRY.releaseCount }}<small>版</small>
          </div>
          <div class="voyage-readout-label">公开发行</div>
        </div>
        <div class="voyage-readout">
          <div class="voyage-readout-val type-display">
            {{ voyageDays }}<small>天</small>
          </div>
          <div class="voyage-readout-label">启航至今</div>
        </div>
      </div>

      <div class="voyage-chart-wrap">
        <svg class="voyage-chart" viewBox="0 0 600 182" role="img" aria-label="版本发行航迹与月度提交分布">
          <!-- 月度提交柱状图 -->
          <g v-for="bar in monthlyBars" :key="bar.label">
            <rect
              :x="bar.x"
              :y="bar.y"
              :width="bar.width"
              :height="bar.height"
              fill="var(--ds-brand)"
              :fill-opacity="bar.strong ? 0.22 : 0.11"
            />
            <line
              :x1="bar.x"
              :y1="bar.y"
              :x2="bar.x + bar.width"
              :y2="bar.y"
              stroke="var(--ds-brand)"
              stroke-opacity="0.58"
            />
            <text
              :x="bar.centerX"
              :y="bar.y - 4"
              class="chart-mono"
              font-size="9"
              fill="var(--ds-text-muted)"
              text-anchor="middle"
            >
              {{ bar.count }}
            </text>
            <text
              :x="bar.centerX"
              :y="BAR_BASE_Y + 14"
              font-size="9.5"
              fill="var(--ds-text-muted)"
              text-anchor="middle"
            >
              {{ bar.label }}
            </text>
          </g>
          <line :x1="CHART_LEFT" :y1="BAR_BASE_Y" :x2="CHART_LEFT + CHART_WIDTH" :y2="BAR_BASE_Y" stroke="var(--ds-border-default)" />
          <text :x="CHART_LEFT" :y="BAR_BASE_Y + 27" font-size="9" fill="var(--ds-text-muted)">柱高：月度提交数</text>

          <!-- 航迹主线（1.x、2.0 深空巡航虚线段、2.x） -->
          <line :x1="launchX" :y1="TRACK_Y" :x2="cruiseStartX" :y2="TRACK_Y" stroke="var(--ds-brand)" stroke-width="1.4" />
          <line
            :x1="cruiseStartX"
            :y1="TRACK_Y"
            :x2="cruiseEndX"
            :y2="TRACK_Y"
            stroke="var(--ds-brand)"
            stroke-opacity="0.48"
            stroke-dasharray="2 4"
          />
          <line :x1="cruiseEndX" :y1="TRACK_Y" :x2="snapshotX" :y2="TRACK_Y" stroke="var(--ds-brand)" stroke-width="1.4" />
          <text :x="cruiseCenterX" :y="TRACK_Y - 10" font-size="10" fill="var(--ds-text-secondary)" text-anchor="middle">
            {{ ABOUT_TELEMETRY.cruiseLabel }}
          </text>
          <text
            :x="cruiseCenterX"
            :y="TRACK_Y + 17"
            class="chart-mono"
            font-size="9"
            fill="var(--ds-text-muted)"
            text-anchor="middle"
          >
            {{ cruiseDays }} 天
          </text>

          <!-- 启航与快照垂直参考线 -->
          <line :x1="launchX" :y1="TRACK_Y - 26" :x2="launchX" :y2="BAR_BASE_Y" stroke="var(--ds-featured-accent)" stroke-opacity="0.5" stroke-dasharray="1 3" />
          <text :x="launchX + 4" :y="TRACK_Y - 30" font-size="9.5" fill="var(--ds-featured-accent)">启航 {{ launchShortDate }}</text>
          <line :x1="snapshotX" :y1="TRACK_Y - 26" :x2="snapshotX" :y2="BAR_BASE_Y" stroke="var(--ds-brand)" stroke-opacity="0.5" stroke-dasharray="1 3" />
          <text :x="snapshotX - 4" :y="TRACK_Y - 30" font-size="9.5" fill="var(--ds-brand)" text-anchor="end">档案 {{ snapshotShortDate }}</text>

          <!-- 16 个发行版本节点 -->
          <g v-for="node in releaseNodes" :key="node.release.version">
            <circle
              class="voyage-node"
              :cx="node.x"
              :cy="node.y"
              :r="selectedIndex === node.index ? node.baseRadius + 2 : node.baseRadius"
              :fill="node.isMajor ? 'var(--about-gold-soft)' : 'var(--ds-brand)'"
              :stroke="node.isMajor ? 'var(--ds-featured-accent)' : 'var(--ds-brand)'"
              :stroke-width="node.isMajor ? 1.6 : 0"
            />
            <text
              v-if="node.showVersionTag"
              :x="node.x"
              :y="TRACK_Y + 20"
              class="chart-mono"
              font-size="9.5"
              :fill="node.isMajor ? 'var(--ds-featured-accent)' : 'var(--ds-brand)'"
              text-anchor="middle"
            >
              {{ node.release.version }}
            </text>
            <circle
              class="voyage-hit"
              :cx="node.x"
              :cy="node.y"
              r="8"
              tabindex="0"
              role="button"
              :aria-label="`${node.release.version}，发布于 ${node.release.date}`"
              @mouseenter="selectNode(node.index)"
              @focus="selectNode(node.index)"
              @click="selectNode(node.index)"
              @keydown.enter.prevent="selectNode(node.index)"
              @keydown.space.prevent="selectNode(node.index)"
            />
          </g>
        </svg>

        <div v-if="selectedNode" class="voyage-bar" aria-live="polite">
          <strong class="type-mono" :class="{ 'is-major': selectedNode.isMajor }">
            {{ selectedNode.release.version }}
          </strong>
          <span class="type-mono">{{ selectedNode.release.date }}</span>
          <span>启航后第 {{ selectedNode.daySinceLaunch }} 天</span>
          <span v-if="selectedNode.release.note">{{ selectedNode.release.note }}</span>
          <span class="voyage-bar-tip">悬停或聚焦节点查看</span>
        </div>
      </div>
    </div>
  </section>
</template>

<style scoped lang="scss">
.voyage-layout {
  display: grid;
  grid-template-columns: 148px minmax(0, 1fr);
  gap: 18px;
  align-items: stretch;
}

.voyage-readouts {
  display: flex;
  flex-direction: column;
  border-left: 1px solid var(--ds-border-default);
}

.voyage-readout {
  padding: 9px 0 9px 14px;
  border-bottom: 1px solid var(--ds-border-subtle);

  &:last-child {
    border-bottom: 0;
  }
}

.voyage-readout-val {
  color: var(--ds-text-primary);
  font-size: 24px;
  font-weight: 600;
  line-height: 1.1;

  small {
    margin-left: 3px;
    color: var(--ds-text-muted);
    font-family: var(--ds-font-ui);
    font-size: 11px;
    font-weight: 400;
  }
}

.voyage-readout-label {
  margin-top: 3px;
  color: var(--ds-text-muted);
  font-size: 11px;
}

.voyage-chart-wrap {
  min-width: 0;
}

.voyage-chart {
  display: block;
  width: 100%;
  height: auto;
  overflow: visible;

  text {
    font-family: var(--ds-font-ui);
  }

  .chart-mono {
    font-family: var(--ds-font-mono);
    font-variant-numeric: tabular-nums;
    font-variant-ligatures: none;
  }
}

.voyage-node {
  transition: r 160ms ease;
}

.voyage-hit {
  fill: transparent;
  cursor: pointer;

  &:focus {
    outline: none;
  }

  &:focus-visible {
    stroke: var(--ds-brand);
    stroke-width: 1.2;
  }
}

.voyage-bar {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  gap: 8px 14px;
  margin-top: 6px;
  padding: 8px 12px;
  border-left: 2px solid var(--ds-brand);
  background: var(--about-ink-soft);
  color: var(--ds-text-secondary);
  font-size: 12px;

  strong {
    color: var(--ds-text-primary);
    font-weight: 600;

    &.is-major {
      color: var(--ds-featured-accent);
    }
  }
}

.voyage-bar-tip {
  margin-left: auto;
  color: var(--ds-text-muted);
  font-size: 11px;
}

@media (max-width: 720px) {
  .voyage-layout {
    grid-template-columns: minmax(0, 1fr);
  }

  .voyage-readouts {
    flex-direction: row;
    border-top: 1px solid var(--ds-border-default);
    border-left: 0;
  }

  .voyage-readout {
    flex: 1 1 0;
    padding: 10px 12px;
    border-right: 1px solid var(--ds-border-subtle);
    border-bottom: 0;

    &:last-child {
      border-right: 0;
    }
  }
}
</style>

<script setup lang="ts">
import {
  AlertCircle,
  ChevronDown,
  CircleHelp,
  Download,
  FolderClock,
  Pause,
  Play,
  RotateCw,
  Save,
  Search,
  SlidersHorizontal,
  Square,
  Trash2,
  Upload,
  X,
} from '@lucide/vue'
import {computed, ref} from 'vue'
import {
  type ResourceMode,
  type SeedMeta,
  type GalaxyView,
  type SearchPlan,
  type StarView,
  type VeinType,
} from '../../../types/seed'
import type {Mode, useSeedScanner} from '../../../composables/dysonSphere/useSeedScanner'
import {
  RARE_VEIN_SET,
  describeStarType,
  dysonRadiusAU,
  formatDecimal,
  formatEtaDuration,
  formatSeed,
  formatScanRate,
  formatVeinCompact,
  formatVeinValue,
  spectrLabels,
  starDistanceToBirth,
  starIndicatorColor,
  veinIconUrl,
  veinLabels,
} from '../../../services/dysonSphere/seed-presentation'
import AstrolabeRuleBuilder from './astrolabe-rule-builder.vue'

// =============== 左侧观测台紧凑悬浮仪 ===============
// 说明：方案 A 减负形态——收窄至 312px 且在「寻种」标签下按内容自适应高度，释放左下角三维星图视野；
//       低频的扫描范围/并发与历史档案收拢为底部摘要弹层，待机态隐藏空遥测，仅扫描中展开实时速率与剩余时间。
// 边界：只协调界面输入与动作调用；扫描与档案由原生服务管理，切换子标签不中断扫描。
export type RailTab = 'scanner' | 'stars' | 'resources'

const props = defineProps<{
  meta?: SeedMeta
  resourceMode: ResourceMode
  activeTab: RailTab
  mode: Mode
  search: ReturnType<typeof useSeedScanner>
  blocked: boolean
  galaxy: GalaxyView | null
  stars: readonly StarView[]
  selectedStarIndex: number | null
  matchedSet: ReadonlySet<number>
  filterApplied: boolean
  filterSource: 'local' | 'search' | null
  onlyMatched: boolean
  highlightedVein: VeinType | null
  singleLoading: boolean
  filterLoading: boolean
  canApplyRule: boolean
  dark: boolean
}>()

const emit = defineEmits<{
  (event: 'update:activeTab', tab: RailTab): void
  (event: 'update:mode', mode: Mode): void
  (event: 'update:onlyMatched', value: boolean): void
  (event: 'selectStar', index: number): void
  (event: 'toggleVein', vein: VeinType | null): void
  (event: 'previewRule'): void
  (event: 'clearFilter'): void
  (event: 'close'): void
}>()

const starKeyword = ref('')
const starSort = ref<'index' | 'luminosity' | 'distance' | 'dyson' | 'planets'>('index')
const rangePopoverOpen = ref(false)
const archivePopoverOpen = ref(false)

defineExpose({
  applyStarFilter(keyword: string): void {
    starKeyword.value = starKeyword.value === keyword ? '' : keyword
  },
})

const activeTabIndex = computed(() => (props.activeTab === 'scanner' ? 0 : props.activeTab === 'stars' ? 1 : 2))

// 64 颗恒星光谱构成堆叠微条：一眼看出该种子的 O/B 高光星、巨星与黑洞/中子星占比，点击即筛选。
const spectralBreakdown = computed(() => {
  const stars = props.galaxy?.stars ?? []
  if (!stars.length) return []
  const buckets = [
    {key: 'O', label: 'O型星', query: 'O型', color: '#6cb2ff', count: 0},
    {key: 'B', label: 'B型星', query: 'B型', color: '#8cc4ff', count: 0},
    {key: 'A', label: 'A型星', query: 'A型', color: '#cfe0ff', count: 0},
    {key: 'F', label: 'F型星', query: 'F型', color: '#f3eee2', count: 0},
    {key: 'G', label: 'G型星', query: 'G型', color: '#f4d68c', count: 0},
    {key: 'K', label: 'K型星', query: 'K型', color: '#eba160', count: 0},
    {key: 'M', label: 'M型星', query: 'M型', color: '#d46b50', count: 0},
    {key: 'Giant', label: '巨星', query: '巨星', color: '#ff8a4c', count: 0},
    {key: 'Exotic', label: '致密天体', query: '黑洞', color: '#a882ff', count: 0},
  ]
  for (const star of stars) {
    if (star.type === 'BlackHole' || star.type === 'NeutronStar' || star.type === 'WhiteDwarf') {
      buckets[8].count += 1
    } else if (star.type === 'GiantStar') {
      buckets[7].count += 1
    } else {
      const target = buckets.find((item) => item.key === star.spectr)
      if (target) target.count += 1
    }
  }
  return buckets.filter((item) => item.count > 0)
})

// 运行态吞吐波形微图（66×18 SVG 折线与柔和填充面积）
const sparkline = computed(() => {
  const hist = activeSearch.value.rateHistory.value
  if (hist.length < 2) return null
  const w = 66
  const h = 18
  const peak = Math.max(...hist, 1)
  const step = w / (hist.length - 1)
  const pts = hist.map((val, idx) => {
    const x = (idx * step).toFixed(1)
    const y = (h - 2 - (val / peak) * (h - 4)).toFixed(1)
    return `${x},${y}`
  })
  return {
    line: pts.join(' '),
    area: `0,${h} ${pts.join(' ')} ${w},${h}`,
  }
})

const activeSearch = computed(() => props.search)
const locked = computed(() => (
  activeSearch.value.running.value
  || !activeSearch.value.ready.value
  || activeSearch.value.saving.value
))

const checkedCount = computed(() => activeSearch.value.current.value?.nextPosition ?? 0)
const totalCount = computed(() => activeSearch.value.current.value?.totalCount ?? 0)
const progressPercent = computed(() => {
  if (totalCount.value <= 0) return 0
  return Math.min(100, (checkedCount.value / totalCount.value) * 100)
})

function scanRangeLabel(plan: SearchPlan): string {
  return plan.hasSeedList ? `${plan.seedCount} 个指定种子` : `${formatSeed(plan.start)}–${formatSeed(plan.end)}`
}

const rangeSummaryText = computed(() => {
  const threads = `${activeSearch.value.concurrency.value} 路`
  if (activeSearch.value.list.value) {
    return `指定 ${activeSearch.value.list.value.count.toLocaleString()} 种子 · ${threads}`
  }
  const s = activeSearch.value.start.value.trim()
  const e = activeSearch.value.end.value.trim()
  if ((s === '00000000' || s === '0') && e === '99999999') {
    return `全区间 · ${threads}`
  }
  return `${s || '0'}–${e || '99999999'} · ${threads}`
})

const profileOptions = computed(() => activeSearch.value.profiles.value.map((profile) => ({
  label: `${profile.name}（${profile.totalHits} 命中 · ${scanRangeLabel(profile.plan)}）`,
  value: profile.id,
})))

const threadOptions = computed(() => Array.from({length: props.search.maxConcurrency.value}, (_, index) => ({
  value: index + 1,
  label: `${index + 1} 路`,
})))

const sortOptions = [
  {label: '默认序号', value: 'index'},
  {label: '光度从高到低', value: 'luminosity'},
  {label: '距母星由近到远', value: 'distance'},
  {label: '戴森半径从大到小', value: 'dyson'},
  {label: '行星数量从多到少', value: 'planets'},
]

// 编辑器仅提示尚未选择的空条件，完整语义交给服务层校验。
const ruleSetupError = computed(() => props.search.conditionGroups.value.some(row =>
  row.some(group => !group.draft.conditions.length || group.draft.conditions.some(node => 'kind' in node && node.kind === 'Unselected'))) ? '请补全筛选条件' : '')

// =============== 星表筛选与排序 ===============
const sortedStars = computed<readonly StarView[]>(() => {
  const keyword = starKeyword.value.trim().toLowerCase()
  const filtered = props.stars.filter((star) => {
    if (!keyword) return true
    const num = String(star.index + 1)
    return star.name.toLowerCase().includes(keyword)
      || num === keyword
      || `#${num}` === keyword
      || describeStarType(star.type, star.spectr).toLowerCase().includes(keyword)
  })
  return filtered.slice().sort((a, b) => {
    switch (starSort.value) {
      case 'luminosity': return b.luminosity - a.luminosity
      case 'distance': return starDistanceToBirth(a) - starDistanceToBirth(b)
      case 'dyson': return b.dysonRadius - a.dysonRadius
      case 'planets': return b.planets.length - a.planets.length
      default: return a.index - b.index
    }
  })
})

// =============== 全星系矿脉分类统计 ===============
const galaxyResourceGroups = computed(() => {
  const exact = props.resourceMode === 'actual'
  const actual = new Map(props.galaxy?.actualTotals?.map(item => [item.veinType, item]))
  const totals = (props.galaxy?.totals ?? []).map(item => ({...item,
    avg: exact ? actual.get(item.veinType)?.amount ?? 0 : item.avg,
    kind: exact ? '精确模拟' : '估算均值',
  }))
  const stars = props.galaxy?.stars ?? []
  const countStarsWith = (veinType: VeinType): number => (
    stars.reduce((acc, star) => acc + ((exact ? star.actualResources?.some(item => item.veinType === veinType && item.amount > 0) : star.resources.some(item => item.veinType === veinType && item.max > 0)) ? 1 : 0), 0)
  )
  const makeGroup = (rare: boolean) => {
    const items = totals.filter((item) => RARE_VEIN_SET.has(item.veinType) === rare)
    const peak = Math.max(...items.map((item) => item.veinType === 'Oil' ? item.avg * 0.00004 : item.avg), 1)
    return items.map((item) => {
      const val = item.veinType === 'Oil' ? item.avg * 0.00004 : item.avg
      return {
        ...item,
        starCount: countStarsWith(item.veinType),
        ratio: Math.max(10, Math.min(100, (Math.log1p(val) / Math.log1p(peak)) * 100)),
      }
    })
  }
  return {rare: makeGroup(true), base: makeGroup(false)}
})

const activeScanDots = computed(() => Math.min(12, Math.max(1, activeSearch.value.concurrency.value)))
</script>

<template>
  <!-- ~ 左侧观测台紧凑悬浮仪 -->
  <!-- * 说明：在三维星图左上悬浮承载寻种规则、64 星目录与全星系矿脉反查；寻种视图按内容自适应高度，释放下方银河视野 -->
  <!-- * 交互：低频的扫描区间、并发路数与搜索档案收拢为底部摘要弹层；运行中自动展开实时速率与剩余时间遥测 -->
  <!-- * 依赖：useSeedScanner、GalaxyView、AstrolabeRuleBuilder -->
  <!-- * 边界：收起或留白区域指针穿透至三维星图，切换子标签不中断后台扫描 -->
  <aside
    class="scanner-rail"
    :class="{'is-list-mode': props.activeTab !== 'scanner'}"
    aria-label="地图种子检索与目录"
  >


    <header class="rail-header">
      <div class="rail-tabs" role="tablist" aria-label="左侧工作面板">
        <span
          class="rail-tab-thumb"
          :style="{transform: `translateX(calc(${activeTabIndex * 100}% + ${activeTabIndex * 2}px))`}"
          aria-hidden="true"
        />
        <button
          type="button"
          role="tab"
          class="rail-tab"
          :class="{'is-active': props.activeTab === 'scanner'}"
          :aria-selected="props.activeTab === 'scanner'"
          @click="emit('update:activeTab', 'scanner')"
        >
          <span>寻种</span>
          <span v-if="activeSearch.running.value" class="live-dot" aria-label="正在扫描" />
        </button>
        <button
          type="button"
          role="tab"
          class="rail-tab"
          :class="{'is-active': props.activeTab === 'stars'}"
          :aria-selected="props.activeTab === 'stars'"
          @click="emit('update:activeTab', 'stars')"
        >
          <span>星表</span>
          <span v-if="props.galaxy" class="tab-count type-mono">{{ props.stars.length }}</span>
        </button>
        <button
          type="button"
          role="tab"
          class="rail-tab"
          :class="{'is-active': props.activeTab === 'resources'}"
          :aria-selected="props.activeTab === 'resources'"
          @click="emit('update:activeTab', 'resources')"
        >
          <span>矿脉</span>
          <span v-if="props.highlightedVein" class="live-dot is-warn" aria-label="已开启矿脉反查" />
        </button>
      </div>
      <button type="button" class="rail-close" aria-label="收起左侧面板" title="收起面板" @click="emit('close')">
        <X :size="13" />
      </button>
    </header>

    <!-- ~ 子视图 1：精简寻种规则区（低频档案与范围移入底部弹层） -->
    <div v-show="props.activeTab === 'scanner'" class="rail-scroll">
      <AstrolabeRuleBuilder
        :max-groups="props.meta?.maxSearchGroups ?? 0"
        :max-leaves="props.meta?.maxRuleLeaves ?? 0"
        :mode="props.mode"
        :blocked="props.blocked"
        :condition-groups="activeSearch.conditionGroups.value"
        :star-count="activeSearch.params.value.starCount"
        :disabled="locked"
        :has-error="!!ruleSetupError"
        :can-preview-on-galaxy="Boolean(props.galaxy) && props.canApplyRule"
        :preview-busy="props.filterLoading"
        @update:mode="emit('update:mode', $event)"
        @update:condition-groups="activeSearch.conditionGroups.value = $event"
        @reset="activeSearch.reset($event)"
        @import-rule="activeSearch.importRule()"
        @export-rule="activeSearch.exportRule()"
        @preview-on-galaxy="emit('previewRule')"
      />

      <div v-if="ruleSetupError && !activeSearch.running.value" class="inline-alert" role="alert">
        <AlertCircle :size="13" />
        <span>{{ ruleSetupError }}</span>
      </div>
      <div v-if="activeSearch.error.value || activeSearch.runError.value" class="inline-alert" role="alert">
        <AlertCircle :size="13" />
        <span>{{ activeSearch.runError.value || activeSearch.error.value }}</span>
      </div>
    </div>

    <!-- ~ 子视图 2：64 颗恒星排序目录 -->
    <div v-show="props.activeTab === 'stars'" class="rail-scroll">
      <div class="star-tools">
        <n-input
          v-model:value="starKeyword"
          size="small"
          clearable
          placeholder="搜索恒星名、编号或类型…"
          aria-label="筛选恒星列表"
        >
          <template #prefix><Search :size="13" /></template>
        </n-input>
        <!-- 全星系光谱构成堆叠条（点击某一段即可快速筛选该类恒星） -->
        <div v-if="spectralBreakdown.length" class="spectrum-bar" role="group" aria-label="星系光谱分布">
          <button
            v-for="seg in spectralBreakdown"
            :key="seg.key"
            type="button"
            class="spectrum-seg"
            :class="{'is-selected': starKeyword === seg.query}"
            :style="{flexGrow: seg.count, backgroundColor: seg.color}"
            :title="`${seg.label} ${seg.count} 颗（点击筛选）`"
            :aria-label="`筛选${seg.label}（${seg.count} 颗）`"
            @click="starKeyword = starKeyword === seg.query ? '' : seg.query"
          />
        </div>
        <div class="star-sort-row">
          <n-select v-model:value="starSort" size="small" :options="sortOptions" aria-label="恒星排序方式" />
          <label v-if="props.filterApplied" class="matched-only-check">
            <n-switch
              size="small"
              :value="props.onlyMatched"
              :disabled="props.singleLoading"
              @update:value="emit('update:onlyMatched', $event)"
            />
            <span>仅命中</span>
          </label>
        </div>
        <div v-if="props.filterApplied" class="filter-bar">
          <span>{{ props.filterSource === 'search' ? '搜索规则命中' : '星系筛选命中' }} {{ props.matchedSet.size }} 颗</span>
          <button type="button" class="link-btn" @click="emit('clearFilter')">清除</button>
        </div>
      </div>

      <div v-if="!props.galaxy && props.singleLoading" class="star-state">
        <n-skeleton :sharp="false" height="40px" :repeat="5" />
      </div>
      <div v-else-if="sortedStars.length === 0" class="star-state">
        <span>{{ props.filterApplied && props.onlyMatched ? '当前规则未命中任何恒星' : '没有匹配的恒星' }}</span>
      </div>
      <div v-else class="star-catalog" role="listbox" aria-label="恒星目录">
        <button
          v-for="star in sortedStars"
          :key="star.index"
          type="button"
          role="option"
          class="star-item"
          :class="{
            'is-selected': star.index === props.selectedStarIndex,
            'is-matched': props.filterApplied && props.matchedSet.has(star.index),
          }"
          :aria-selected="star.index === props.selectedStarIndex"
          @click="emit('selectStar', star.index)"
        >
          <span class="star-dot" :style="{backgroundColor: starIndicatorColor(star, props.dark)}" aria-hidden="true" />
          <span class="star-order type-mono">{{ String(star.index + 1).padStart(2, '0') }}</span>
          <span class="star-copy">
            <span class="star-name-line">
              <strong class="star-name">{{ star.name }}</strong>
              <span v-if="star.index === 0" class="mini-tag is-warn">母星</span>
              <span v-else-if="props.filterApplied && props.matchedSet.has(star.index)" class="mini-tag is-ok">命中</span>
            </span>
            <span class="star-meta">
              {{ describeStarType(star.type, star.spectr) }} · {{ spectrLabels[star.spectr] }} · {{ formatDecimal(starDistanceToBirth(star), 1) }} ly
            </span>
          </span>
          <span class="star-metrics type-mono">
            <span>{{ star.luminosity.toFixed(2) }} L</span>
            <span>{{ dysonRadiusAU(star).toFixed(2) }} AU</span>
          </span>
        </button>
      </div>
    </div>

    <!-- ~ 子视图 3：全星系矿脉分布与星图反查 -->
    <div v-show="props.activeTab === 'resources'" class="rail-scroll">
      <div class="resource-intro">
        <span>点击矿脉即在三维星图高亮含矿恒星</span>
        <button
          v-if="props.highlightedVein"
          type="button"
          class="link-btn"
          @click="emit('toggleVein', null)"
        >
          清除反查
        </button>
      </div>

      <div v-if="!props.galaxy" class="star-state">加载星系后展示全星系矿量。</div>
      <template v-else>
        <section class="ore-section">
          <span class="section-label">珍奇矿脉</span>
          <div class="ore-list">
            <button
              v-for="item in galaxyResourceGroups.rare"
              :key="item.veinType"
              type="button"
              class="ore-row is-rare"
              :class="{'is-active': props.highlightedVein === item.veinType}"
              :title="`${veinLabels[item.veinType]}：${item.kind} ${formatVeinValue(item.veinType, item.avg)}（估算 ${formatVeinValue(item.veinType, item.min)} – ${formatVeinValue(item.veinType, item.max)}）`"
              @click="emit('toggleVein', item.veinType)"
            >
              <div class="ore-top">
                <img v-if="veinIconUrl(item.veinType)" :src="veinIconUrl(item.veinType)!" alt="" class="ore-thumb" loading="lazy" />
                <span class="ore-name">{{ veinLabels[item.veinType] }}</span>
                <span class="ore-stars type-mono">{{ item.starCount }} 星</span>
                <strong class="ore-val type-mono">{{ formatVeinCompact(item.veinType, item.avg) }}</strong>
              </div>
              <div class="ore-bar"><span :style="{transform: `scaleX(${item.ratio / 100})`}" /></div>
            </button>
          </div>
        </section>

        <section class="ore-section">
          <span class="section-label">基础矿脉</span>
          <div class="ore-list">
            <button
              v-for="item in galaxyResourceGroups.base"
              :key="item.veinType"
              type="button"
              class="ore-row"
              :class="{'is-active': props.highlightedVein === item.veinType}"
              :title="`${veinLabels[item.veinType]}：${item.kind} ${formatVeinValue(item.veinType, item.avg)}（估算 ${formatVeinValue(item.veinType, item.min)} – ${formatVeinValue(item.veinType, item.max)}）`"
              @click="emit('toggleVein', item.veinType)"
            >
              <div class="ore-top">
                <img v-if="veinIconUrl(item.veinType)" :src="veinIconUrl(item.veinType)!" alt="" class="ore-thumb" loading="lazy" />
                <span class="ore-name">{{ veinLabels[item.veinType] }}</span>
                <span class="ore-stars type-mono">{{ item.starCount }} 星</span>
                <strong class="ore-val type-mono">{{ formatVeinCompact(item.veinType, item.avg) }}</strong>
              </div>
              <div class="ore-bar"><span :style="{transform: `scaleX(${item.ratio / 100})`}" /></div>
            </button>
          </div>
        </section>
      </template>
    </div>

    <!-- ~ 紧凑底部控制台（待机隐藏空遥测；扫描范围与历史档案按需弹层；扫描中展开实时指标） -->
    <footer class="telemetry-dock" aria-label="本地扫描引擎控制台">
      <!-- 单行摘要配置触发条（范围并发 + 档案管理） -->
      <div class="dock-meta-bar">
        <n-popover
          v-model:show="rangePopoverOpen"
          trigger="click"
          placement="right-end"
          :show-arrow="false"
        >
          <template #trigger>
            <button type="button" class="meta-trigger is-grow" title="配置扫描种子范围、种子表与并发路数">
              <SlidersHorizontal :size="11" />
              <span class="meta-text type-mono">{{ rangeSummaryText }}</span>
              <ChevronDown :size="11" />
            </button>
          </template>

          <div class="dock-popover">
            <div class="pop-head">
              <strong>扫描范围与并发</strong>
              <button type="button" class="mini-text-btn" :disabled="locked" @click="activeSearch.importList()">
                <Upload :size="11" />
                <span>导入种子表</span>
              </button>
            </div>

            <div v-if="!activeSearch.list.value" class="range-pair">
              <n-input
                v-model:value="activeSearch.start.value"
                size="small"
                class="type-mono"
                :disabled="locked"
                aria-label="起始种子"
              />
              <span class="range-sep">至</span>
              <n-input
                v-model:value="activeSearch.end.value"
                size="small"
                class="type-mono"
                :disabled="locked"
                aria-label="结束种子"
              />
            </div>
            <div v-else class="seed-list-banner">
              <span class="type-mono">指定种子 · {{ activeSearch.list.value.count.toLocaleString() }} 个</span>
              <div class="seed-list-ops">
                <button type="button" class="mini-text-btn" :disabled="locked" @click="activeSearch.exportList()">
                  <Download :size="11" />导出
                </button>
                <button type="button" class="mini-text-btn" :disabled="locked" @click="activeSearch.list.value = undefined">
                  恢复区间
                </button>
              </div>
            </div>

            <div class="thread-row">
              <span class="thread-label">
                本地并发
                <n-tooltip>
                  <template #trigger>
                    <button type="button" class="help-btn" aria-label="并发说明"><CircleHelp :size="12" /></button>
                  </template>
                  本机 Go 原生并行扫描（1–{{ activeSearch.maxConcurrency.value }} 路）。路数越高扫描越快，同时会占用更多 CPU 线程。
                </n-tooltip>
              </span>
              <n-select
                v-model:value="activeSearch.concurrency.value"
                size="small"
                class="thread-select"
                :options="threadOptions"
                :disabled="locked"
                aria-label="并发路数"
              />
            </div>
          </div>
        </n-popover>

        <n-popover
          v-model:show="archivePopoverOpen"
          trigger="click"
          placement="right-end"
          :show-arrow="false"
        >
          <template #trigger>
            <button
              type="button"
              class="meta-trigger"
              :title="activeSearch.current.value ? `当前档案：${activeSearch.current.value.name}` : '管理本地搜索档案'"
            >
              <FolderClock :size="11" />
              <span>档案</span>
              <span v-if="activeSearch.profiles.value.length" class="meta-count type-mono">{{ activeSearch.profiles.value.length }}</span>
              <ChevronDown :size="11" />
            </button>
          </template>

          <div class="dock-popover">
            <div class="pop-head">
              <strong>搜索档案</strong>
              <span class="pop-sub">{{ activeSearch.profiles.value.length }} 条本地记录</span>
            </div>

            <n-select
              size="small"
              filterable
              :value="activeSearch.current.value?.id ?? null"
              :options="profileOptions"
              :disabled="locked || !activeSearch.profiles.value.length"
              placeholder="尚无已保存档案，启动扫描后自动创建"
              aria-label="选择搜索档案"
              @update:value="id => activeSearch.select(activeSearch.profiles.value.find(p => p.id === id))"
            />

            <n-input
              v-model:value="activeSearch.name.value"
              size="small"
              :maxlength="64"
              placeholder="新档案名称（留空按时间命名）"
              :disabled="locked"
              aria-label="新档案名称"
            />

            <div class="archive-ops">
              <n-button
                size="tiny"
                secondary
                :disabled="locked || !!ruleSetupError"
                @click="activeSearch.save()"
              >
                <template #icon><Save :size="12" /></template>
                {{ activeSearch.current.value ? '保存修改' : '保存档案' }}
              </n-button>
              <n-popconfirm @positive-click="activeSearch.remove()">
                <template #trigger>
                  <n-button
                    size="tiny"
                    quaternary
                    type="error"
                    :disabled="locked || !activeSearch.current.value"
                  >
                    <template #icon><Trash2 :size="12" /></template>
                    删除档案
                  </n-button>
                </template>
                删除此档案及所有已保存命中结果？此操作无法撤销。
              </n-popconfirm>
            </div>

            <p v-if="activeSearch.isLegacyProfile.value" class="warn-note">
              该档案由旧版引擎生成，仍可浏览与导出历史命中；按当前规则新建搜索可获得新版结果。
            </p>
          </div>
        </n-popover>
      </div>

      <!-- 实时扫描遥测（仅扫描运行时展开，含实时吞吐率波形微图，待机零噪音） -->
      <div v-if="activeSearch.running.value" class="live-telemetry">
        <div class="live-top-row">
          <div class="live-stat-line">
            <strong class="live-rate type-display">{{ formatScanRate(activeSearch.scanRate.value) }}</strong>
            <span class="live-sep" aria-hidden="true">·</span>
            <span class="live-item type-mono">已检 {{ checkedCount.toLocaleString() }}</span>
            <span class="live-sep" aria-hidden="true">·</span>
            <span class="live-item type-mono">命中 {{ (activeSearch.current.value?.totalHits ?? 0).toLocaleString() }}</span>
          </div>
          <svg v-if="sparkline" class="rate-sparkline" viewBox="0 0 66 18" preserveAspectRatio="none" aria-hidden="true">
            <polygon :points="sparkline.area" class="spark-area" />
            <polyline :points="sparkline.line" class="spark-line" />
          </svg>
        </div>
        <div class="progress-wrap">
          <div class="progress-track" role="progressbar" :aria-valuenow="Math.round(progressPercent)" aria-valuemin="0" aria-valuemax="100">
            <div class="progress-fill" :style="{transform: `scaleX(${progressPercent / 100})`}" />
          </div>
          <span class="eta-readout type-mono">剩余 {{ formatEtaDuration(activeSearch.etaSeconds.value) }}</span>
          <div class="worker-ticks" :title="`当前运行 ${activeSearch.concurrency.value} 路原生扫描`">
            <span
              v-for="idx in 12"
              :key="idx"
              class="worker-tick"
              :class="{
                'is-configured': idx <= activeScanDots,
                'is-active': idx <= activeScanDots,
              }"
              :style="{animationDelay: `${(idx % 5) * 140}ms`}"
            />
          </div>
        </div>
      </div>

      <!-- 克制的舰载操作按钮组 -->
      <div class="dock-actions">
        <template v-if="activeSearch.running.value">
          <button type="button" class="scan-btn is-primary" @click="activeSearch.pause()">
            <Pause :size="13" />
            <span>暂停扫描</span>
          </button>
          <button type="button" class="scan-btn" @click="activeSearch.cancel()">
            <Square :size="11" />
            <span>取消</span>
          </button>
        </template>
        <template v-else>
          <button
            type="button"
            class="scan-btn is-primary"
            :disabled="locked || props.blocked || !!ruleSetupError"
            @click="activeSearch.run(false)"
          >
            <Play :size="13" />
            <span>新建并扫描</span>
          </button>
          <button
            v-if="activeSearch.canResume.value"
            type="button"
            class="scan-btn"
            :disabled="locked || props.blocked"
            @click="activeSearch.run(true)"
          >
            <RotateCw :size="12" />
            <span>续搜</span>
          </button>
        </template>
      </div>
    </footer>
  </aside>
</template>

<style scoped lang="scss">
.scanner-rail {
  --seed-ease-out: cubic-bezier(0.23, 1, 0.32, 1);
  display: flex;
  flex-direction: column;
  width: 312px;
  max-width: 100%;
  max-height: 100%;
  min-height: 0;
  border: 1px solid var(--ds-border-default);
  border-radius: 4px;
  background: color-mix(in srgb, var(--ds-bg-panel) 95%, transparent);
  backdrop-filter: blur(6px);
  box-shadow: inset 0 1px 0 rgb(255 255 255 / 0.04);
  color: var(--ds-text-primary);
  overflow: hidden;

  &.is-list-mode {
    height: 100%;
  }
}

.rail-header {
  display: flex;
  flex: 0 0 auto;
  align-items: center;
  justify-content: space-between;
  gap: 6px;
  padding: 5px 7px;
  border-bottom: 1px solid var(--ds-border-subtle);
  background: color-mix(in srgb, var(--ds-bg-panel-elevated) 88%, transparent);
}

.rail-tabs {
  position: relative;
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  flex: 1;
  gap: 2px;
}

.rail-tab-thumb {
  position: absolute;
  top: 0;
  bottom: 0;
  left: 0;
  width: calc((100% - 4px) / 3);
  border: 1px solid var(--ds-border-default);
  border-radius: 3px;
  background: var(--ds-bg-panel);
  transition: transform 190ms var(--seed-ease-out);
  pointer-events: none;
}

.rail-tab {
  position: relative;
  z-index: 1;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 4px;
  height: 26px;
  border: 1px solid transparent;
  border-radius: 3px;
  background: transparent;
  color: var(--ds-text-secondary);
  font-size: 11.5px;
  font-weight: 500;
  cursor: pointer;
  transition: color 140ms ease;

  &.is-active {
    color: var(--ds-text-primary);
    font-weight: 700;
  }
}

.tab-count {
  color: var(--ds-text-muted);
  font-size: 10px;
}

.live-dot {
  width: 5px;
  height: 5px;
  border-radius: 50%;
  background: var(--ds-brand);

  &.is-warn {
    background: var(--ds-warning);
  }
}

.rail-close {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 22px;
  height: 22px;
  border: 1px solid transparent;
  border-radius: 3px;
  background: transparent;
  color: var(--ds-text-secondary);
  cursor: pointer;

  &:hover {
    border-color: var(--ds-border-subtle);
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }
}

.rail-scroll {
  flex: 1 1 auto;
  min-height: 0;
  overflow-y: auto;
  padding: 9px 10px;
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.inline-alert {
  display: flex;
  align-items: flex-start;
  gap: 6px;
  padding: 6px 8px;
  border: 1px solid var(--ds-error-border);
  border-radius: 3px;
  background: var(--ds-error-bg);
  color: var(--ds-error);
  font-size: 11px;
  line-height: 1.45;

  svg {
    flex-shrink: 0;
    margin-top: 2px;
  }
}

/* 星表子视图 */
.star-tools {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

/* 全星系光谱构成堆叠条 */
.spectrum-bar {
  display: flex;
  gap: 2px;
  height: 7px;
  padding: 1px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 3px;
  background: color-mix(in srgb, var(--ds-bg-shell) 60%, var(--ds-bg-panel));
}

.spectrum-seg {
  min-width: 6px;
  height: 100%;
  padding: 0;
  border: 0;
  border-radius: 1.5px;
  opacity: 0.78;
  cursor: pointer;
  transition: opacity 130ms ease, transform 130ms var(--seed-ease-out);

  &.is-selected {
    opacity: 1;
    box-shadow: 0 0 0 1px var(--ds-text-primary);
  }
}

.star-sort-row {
  display: flex;
  align-items: center;
  gap: 8px;

  > :deep(.n-select) {
    flex: 1;
    min-width: 0;
  }
}

.matched-only-check {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  color: var(--ds-text-secondary);
  font-size: 11px;
  white-space: nowrap;
  cursor: pointer;
}

.filter-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 4px 7px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 3px;
  background: var(--ds-active-bg);
  color: var(--ds-text-secondary);
  font-size: 11px;
}

.link-btn {
  border: 0;
  padding: 0;
  background: transparent;
  color: var(--ds-brand);
  font-size: 11px;
  cursor: pointer;

  &:hover {
    text-decoration: underline;
  }
}

.star-state {
  padding: 18px 8px;
  color: var(--ds-text-muted);
  font-size: 11.5px;
  text-align: center;
}

.star-catalog {
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.star-item {
  display: flex;
  align-items: center;
  gap: 6px;
  width: 100%;
  padding: 5px 6px;
  border: 1px solid transparent;
  border-radius: 3px;
  background: transparent;
  color: var(--ds-text-primary);
  text-align: left;
  cursor: pointer;
  transition: background-color 110ms, border-color 110ms;

  &:hover {
    background: var(--ds-hover-bg);
  }

  &.is-selected {
    border-color: var(--ds-border-strong);
    background: var(--ds-active-bg);
  }

  &.is-matched:not(.is-selected) {
    border-color: color-mix(in srgb, var(--ds-success) 34%, transparent);
  }
}

.star-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  flex-shrink: 0;
}

.star-order {
  color: var(--ds-text-muted);
  font-size: 10px;
  width: 16px;
  flex-shrink: 0;
}

.star-copy {
  display: flex;
  flex: 1;
  min-width: 0;
  flex-direction: column;
  gap: 1px;
}

.star-name-line {
  display: flex;
  align-items: center;
  gap: 4px;
  min-width: 0;
}

.star-name {
  overflow: hidden;
  font-size: 11.5px;
  font-weight: 600;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.mini-tag {
  padding: 0 4px;
  border-radius: 2px;
  font-size: 9.5px;
  line-height: 1.5;
  flex-shrink: 0;

  &.is-warn {
    border: 1px solid var(--ds-warning-border);
    background: var(--ds-warning-bg);
    color: var(--ds-warning);
  }

  &.is-ok {
    border: 1px solid var(--ds-success-border);
    background: var(--ds-success-bg);
    color: var(--ds-success);
  }
}

.star-meta {
  overflow: hidden;
  color: var(--ds-text-muted);
  font-size: 10px;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.star-metrics {
  display: flex;
  flex-direction: column;
  align-items: flex-end;
  gap: 1px;
  color: var(--ds-text-secondary);
  font-size: 10px;
  flex-shrink: 0;
}

/* 矿脉反查子视图 */
.resource-intro {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  color: var(--ds-text-muted);
  font-size: 11px;
}

.ore-section {
  display: flex;
  flex-direction: column;
  gap: 5px;
}

.section-label {
  color: var(--ds-text-secondary);
  font-size: 11px;
  font-weight: 600;
}

.ore-list {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.ore-row {
  display: flex;
  flex-direction: column;
  gap: 3px;
  width: 100%;
  padding: 5px 7px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 3px;
  background: transparent;
  color: var(--ds-text-primary);
  text-align: left;
  cursor: pointer;
  transition: border-color 120ms, background-color 120ms;

  &:hover {
    border-color: var(--ds-border-default);
    background: var(--ds-hover-bg);
  }

  &.is-active {
    border-color: var(--ds-warning-border);
    background: var(--ds-warning-bg);
  }
}

.ore-top {
  display: flex;
  align-items: center;
  gap: 5px;
  font-size: 11px;
}

.ore-thumb {
  width: 15px;
  height: 15px;
  object-fit: contain;
  flex-shrink: 0;
}

.ore-name {
  color: var(--ds-text-secondary);

  .is-rare & {
    color: var(--ds-warning);
    font-weight: 600;
  }
}

.ore-stars {
  color: var(--ds-text-muted);
  font-size: 10px;
}

.ore-val {
  margin-left: auto;
  font-size: 11px;
  font-weight: 600;
}

.ore-bar {
  height: 3px;
  border-radius: 2px;
  background: var(--ds-hover-bg);
  overflow: hidden;

  > span {
    display: block;
    width: 100%;
    height: 100%;
    border-radius: 2px;
    background: var(--ds-brand);
    transform-origin: left center;
    transition: transform 220ms var(--seed-ease-out);
  }

  .is-rare & > span {
    background: var(--ds-warning);
  }
}

/* 底部紧凑控制台 */
.telemetry-dock {
  flex: 0 0 auto;
  display: flex;
  flex-direction: column;
  gap: 7px;
  padding: 8px 10px 9px;
  border-top: 1px solid var(--ds-border-subtle);
  background: color-mix(in srgb, var(--ds-bg-panel-elevated) 92%, transparent);
}

.dock-meta-bar {
  display: flex;
  align-items: center;
  gap: 5px;
  min-width: 0;
}

.meta-trigger {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 24px;
  padding: 0 7px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 3px;
  background: var(--ds-bg-panel);
  color: var(--ds-text-secondary);
  font-size: 10.5px;
  cursor: pointer;
  white-space: nowrap;
  transition: border-color 120ms ease, color 120ms ease, background-color 120ms ease;

  &.is-grow {
    flex: 1;
    min-width: 0;
  }

  &:hover {
    border-color: var(--ds-border-default);
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }
}

.meta-text {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  text-align: left;
}

.meta-count {
  color: var(--ds-text-muted);
  font-size: 10px;
}

/* 弹层内容 */
.dock-popover {
  display: flex;
  flex-direction: column;
  gap: 8px;
  width: 276px;
}

.pop-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;

  strong {
    font-size: 12px;
    font-weight: 700;
  }
}

.pop-sub {
  color: var(--ds-text-muted);
  font-size: 10.5px;
}

.mini-text-btn {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  padding: 2px 6px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 3px;
  background: transparent;
  color: var(--ds-text-secondary);
  font-size: 10.5px;
  cursor: pointer;

  &:hover:not(:disabled) {
    border-color: var(--ds-border-default);
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }

  &:disabled {
    color: var(--ds-text-disabled);
    cursor: not-allowed;
  }
}

.range-pair {
  display: flex;
  align-items: center;
  gap: 6px;
}

.range-sep {
  color: var(--ds-text-muted);
  font-size: 11px;
}

.seed-list-banner {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 6px;
  padding: 5px 7px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 3px;
  background: var(--ds-bg-panel);
  font-size: 11px;
}

.seed-list-ops {
  display: flex;
  gap: 4px;
}

.thread-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.thread-label {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  color: var(--ds-text-secondary);
  font-size: 11.5px;
}

.help-btn {
  display: inline-flex;
  align-items: center;
  padding: 0;
  border: 0;
  background: transparent;
  color: var(--ds-text-muted);
  cursor: pointer;
}

.thread-select {
  width: 96px;
}

.archive-ops {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.warn-note {
  margin: 0;
  color: var(--ds-warning);
  font-size: 10.5px;
  line-height: 1.45;
}

/* 运行态实时遥测 */
.live-telemetry {
  display: flex;
  flex-direction: column;
  gap: 5px;
  padding: 6px 7px;
  border: 1px solid color-mix(in srgb, var(--ds-brand) 28%, var(--ds-border-subtle));
  border-radius: 3px;
  background: color-mix(in srgb, var(--ds-brand) 6%, var(--ds-bg-panel));
  opacity: 1;
  transform: translateY(0);
  transition:
    opacity 180ms var(--seed-ease-out),
    transform 180ms var(--seed-ease-out);

  @starting-style {
    opacity: 0;
    transform: translateY(4px);
  }
}

.live-top-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 6px;
  min-width: 0;
}

.live-stat-line {
  display: flex;
  align-items: baseline;
  gap: 4px;
  min-width: 0;
  font-size: 10.5px;
  white-space: nowrap;
  overflow: hidden;
}

.rate-sparkline {
  width: 58px;
  height: 16px;
  flex: 0 0 auto;
  display: block;
}

.spark-area {
  fill: color-mix(in srgb, var(--ds-brand) 16%, transparent);
}

.spark-line {
  fill: none;
  stroke: var(--ds-brand);
  stroke-width: 1.25;
  stroke-linecap: round;
  stroke-linejoin: round;
}

.live-rate {
  color: var(--ds-brand);
  font-size: 11.5px;
  font-weight: 700;
}

.live-sep {
  color: var(--ds-text-disabled);
}

.live-item {
  color: var(--ds-text-secondary);
  font-size: 10px;
}

.progress-wrap {
  display: flex;
  align-items: center;
  gap: 6px;
}

.progress-track {
  flex: 1;
  height: 3px;
  border-radius: 2px;
  background: var(--ds-hover-bg);
  overflow: hidden;
}

.progress-fill {
  width: 100%;
  height: 100%;
  background: var(--ds-brand);
  transform-origin: left center;
  transition: transform 200ms linear;
}

.eta-readout {
  flex: 0 0 auto;
  color: var(--ds-text-muted);
  font-size: 10px;
  white-space: nowrap;
}

.worker-ticks {
  display: flex;
  flex: 0 0 auto;
  gap: 2px;
}

.worker-tick {
  width: 3px;
  height: 8px;
  border-radius: 1px;
  background: var(--ds-border-subtle);

  &.is-configured {
    background: var(--ds-border-default);
  }

  &.is-active {
    background: var(--ds-brand);
    animation: ds-worker-pulse 900ms ease-in-out infinite alternate;
  }
}

@keyframes ds-worker-pulse {
  from { opacity: 0.38; }
  to { opacity: 1; }
}

.ds-page-animations-off .worker-tick.is-active {
  animation: none;
  opacity: 0.9;
}

@media (prefers-reduced-motion: reduce) {
  .worker-tick.is-active {
    animation: none;
    opacity: 0.9;
  }
}

/* 克制的舰载操作按钮 */
.dock-actions {
  display: flex;
  gap: 6px;
}

.scan-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 5px;
  height: 29px;
  padding: 0 10px;
  border: 1px solid var(--ds-border-default);
  border-radius: 3px;
  background: var(--ds-bg-panel);
  color: var(--ds-text-primary);
  font-size: 11.5px;
  font-weight: 600;
  cursor: pointer;
  transition:
    transform 130ms var(--seed-ease-out),
    border-color 140ms ease,
    background-color 140ms ease,
    color 140ms ease;

  &:active:not(:disabled) {
    transform: scale(0.97);
  }

  &.is-primary {
    flex: 1;
    border-color: color-mix(in srgb, var(--ds-brand) 62%, transparent);
    background: color-mix(in srgb, var(--ds-brand) 16%, var(--ds-bg-panel));
    color: var(--ds-text-primary);
  }

  &:disabled {
    opacity: 0.48;
    cursor: not-allowed;
  }
}

.meta-trigger:active,
.rail-close:active,
.star-item:active,
.ore-row:active {
  transform: scale(0.98);
}

@media (hover: hover) and (pointer: fine) {
  .rail-tab:hover:not(.is-active) {
    color: var(--ds-text-primary);
  }
  .spectrum-seg:hover {
    opacity: 1;
    transform: scaleY(1.25);
  }
  .scan-btn:hover:not(:disabled) {
    border-color: var(--ds-border-strong);
    background: var(--ds-hover-bg);
  }
  .scan-btn.is-primary:hover:not(:disabled) {
    border-color: var(--ds-brand);
    background: color-mix(in srgb, var(--ds-brand) 24%, var(--ds-bg-panel));
  }
}

.ds-page-animations-off {
  .rail-tab-thumb,
  .ore-bar > span,
  .progress-fill,
  .live-telemetry,
  .scan-btn,
  .meta-trigger,
  .spectrum-seg {
    transition: none;
  }
}

@media (prefers-reduced-motion: reduce) {
  .rail-tab-thumb,
  .ore-bar > span,
  .progress-fill {
    transition: none;
  }
  .live-telemetry {
    transition: opacity 140ms ease;
    @starting-style {
      opacity: 0;
      transform: none;
    }
  }
  .scan-btn:active:not(:disabled),
  .meta-trigger:active,
  .rail-close:active,
  .star-item:active,
  .ore-row:active {
    transform: none;
  }
}
</style>
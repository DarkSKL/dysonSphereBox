<script setup lang="ts">
import {ChevronLeft, Compass, Crosshair, Droplets, Flame, Orbit, Snowflake, Sun, Wind, X} from '@lucide/vue'
import {computed, ref, watch} from 'vue'
import {OCEAN_TYPES, type OceanItemId, type PlanetView, type StarView, type VeinType, type VeinView, type ResourceMode, type ActualVeinView} from '../../../types/seed'
import {
  RARE_VEIN_SET,
  describePlanetTraits,
  describeStarType,
  dysonRadiusAU,
  formatAngleDegMin,
  formatDecimal,
  formatInteger,
  formatStarAgeBillion,
  formatVeinValue,
  gasIconUrl,
  gasTypeLabels,
  oceanIconUrl,
  oceanTypeLabels,
  planetThemeColor,
  spectrLabels,
  starDistanceToBirth,
  themeLabels,
  veinIconUrl,
  veinLabels,
} from '../../../services/dysonSphere/seed-presentation'
import SystemOrrery from './system-orrery.vue'

// =============== 戴森球风格右侧天体检验面板 ===============
// 说明：高度参考《戴森球计划》原版星图右侧面板：左侧外挂竖向标签耳（基础信息 / 轨道剖面），
//       纯黑半透明高对比台账、原版彩色矿物 PNG 图标、原油与珍奇矿暖橙高亮、以及度分轨道力学参数。
// 边界：只读展示选中恒星与行星投影；点击“查看三维轨道”联动中央三维星图推镜进入恒星系轨道特写。
const props = defineProps<{
  resourceMode: ResourceMode
  star: StarView | null
  planet: PlanetView | null
  focusTarget: 'star' | 'planet'
  inSystemView: boolean
  matched: boolean
  highlightedVein: VeinType | null
  dark: boolean
}>()

const emit = defineEmits<{
  (event: 'update:resourceMode', mode: ResourceMode): void
  (event: 'selectPlanet', index: number): void
  (event: 'update:focusTarget', target: 'star' | 'planet'): void
  (event: 'focusStar', index: number): void
  (event: 'enterSystem', index: number): void
  (event: 'exitSystem'): void
  (event: 'toggleVein', vein: VeinType): void
  (event: 'close'): void
}>()

const earTab = ref<'basic' | 'orbits'>('basic')
const expandedVein = ref<string | null>(null)

watch(() => props.star?.index, () => {
  expandedVein.value = null
})
watch(() => props.planet?.index, () => {
  expandedVein.value = null
})

const isPlanetMode = computed(() => props.focusTarget === 'planet' && Boolean(props.planet))
const birthDistance = computed(() => props.star ? starDistanceToBirth(props.star) : 0)
const dysonAU = computed(() => props.star ? dysonRadiusAU(props.star) : 0)
const planetTraits = computed(() => (props.star && props.planet) ? describePlanetTraits(props.planet, props.star) : [])

const BASE_ORDER: readonly Exclude<VeinType, 'None'>[] = ['Iron', 'Copper', 'Silicium', 'Titanium', 'Stone', 'Coal']

interface LedgerRow {
  readonly key: string
  readonly veinType: Exclude<VeinType, 'None'>
  readonly label: string
  readonly icon: string | null
  readonly valueText: string
  readonly rangeText: string
  readonly accent: boolean
  readonly zero: boolean
  readonly ratio: number
  readonly detail?: VeinView
  readonly actual?: ActualVeinView
}

// 恒星光谱温标位置（M -> O 顺序映射至 0–100%，用于天体头部精密光谱游标）
const SPECTR_ORDER = ['M', 'K', 'G', 'F', 'A', 'B', 'O'] as const
const spectralMeter = computed(() => {
  const star = props.star
  if (!star) return null
  if (star.type === 'BlackHole') {
    return {exotic: true as const, label: '黑洞 · 奇点引力井', pct: 100}
  }
  if (star.type === 'NeutronStar') {
    return {exotic: true as const, label: '中子星 · 磁脉冲星', pct: 92}
  }
  if (star.type === 'WhiteDwarf') {
    return {exotic: true as const, label: '白矮星 · 致密残骸', pct: 78}
  }
  const idx = SPECTR_ORDER.indexOf(star.spectr as typeof SPECTR_ORDER[number])
  const pct = idx >= 0 ? Math.round(((idx + 0.5) / SPECTR_ORDER.length) * 100) : 50
  return {exotic: false as const, label: `${spectrLabels[star.spectr]} · ${formatInteger(star.temperature)} K`, pct}
})

// =============== 矿量台账 ===============
// 说明：直接选择服务端给出的精确值或估算均值，仅对底轨长度做对数映射。
const resourceRows = computed<readonly LedgerRow[]>(() => {
  const star = props.star
  const planet = isPlanetMode.value ? props.planet : null
  if (!star || planet?.type === 'Gas') return []
  const exact = props.resourceMode === 'actual'
  const measured = new Map((planet ? planet.actualVeins : star.actualResources)?.map(item => [item.veinType, item]))
  const estimates = new Map<Exclude<VeinType, 'None'>, {min: number; max: number; avg: number; detail?: VeinView}>()
  if (planet) {
    for (const item of planet.veins) {
      if (item.veinType !== 'None') estimates.set(item.veinType, {min: item.minTotal, max: item.maxTotal, avg: item.avgTotal, detail: item})
    }
  } else {
    for (const item of star.resources) estimates.set(item.veinType, item)
  }
  const kinds = [...new Set([...BASE_ORDER, ...estimates.keys(), ...measured.keys()])]
  const values = kinds.map(kind => exact ? measured.get(kind)?.amount ?? 0 : estimates.get(kind)?.avg ?? 0)
  const normalized = values.map((value, i) => kinds[i] === 'Oil' ? value * 0.00004 : value)
  const peak = Math.max(...normalized, 1)
  return kinds.map((veinType, i): LedgerRow => {
    const range = estimates.get(veinType)
    const actual = measured.get(veinType)
    return {
      key: veinType, veinType, label: veinLabels[veinType], icon: veinIconUrl(veinType),
      valueText: formatVeinValue(veinType, values[i]),
      rangeText: range ? `${formatVeinValue(veinType, range.min)} – ${formatVeinValue(veinType, range.max)}` : '无分布',
      accent: veinType === 'Oil' || RARE_VEIN_SET.has(veinType), zero: values[i] <= 0,
      ratio: values[i] > 0 ? Math.max(0.08, Math.log1p(normalized[i]) / Math.log1p(peak)) : 0,
      detail: range?.detail, actual,
    }
  })
})

// 恒星系存在的海洋类型汇总（水 / 硫酸，对应参考图 2 底部「水 海洋」）
const starOceans = computed<readonly {id: OceanItemId; label: string; icon: string | null}[]>(() => {
  if (!props.star) return []
  const seen = new Set<number>()
  const out: {id: OceanItemId; label: string; icon: string | null}[] = []
  for (const planet of props.star.planets) {
    const id = planet.theme.waterItemId as OceanItemId
    if (id === OCEAN_TYPES.None || seen.has(id)) continue
    seen.add(id)
    out.push({id, label: oceanTypeLabels[id] ?? '海洋', icon: oceanIconUrl(id)})
  }
  return out
})

const planetOcean = computed(() => {
  if (!props.planet) return null
  const id = props.planet.theme.waterItemId as OceanItemId
  return {
    id,
    label: oceanTypeLabels[id] ?? '无海洋',
    icon: oceanIconUrl(id),
  }
})

function toggleExpandVein(key: string): void {
  expandedVein.value = expandedVein.value === key ? null : key
}

function choosePlanetAndShow(index: number): void {
  emit('selectPlanet', index)
  emit('update:focusTarget', 'planet')
  earTab.value = 'basic'
}
</script>

<template>
  <!-- ~ 戴森球风格右侧天体检验面板 -->
  <!-- * 说明：复刻游戏内星图右侧暗底信息台账与左侧外挂竖向标签耳，承载恒星/行星基础信息与轨道剖面 -->
  <!-- * 交互：左侧标签耳切换基础信息与轨道剖面；点击任意矿物可展开估算区间或触发三维星图反查 -->
  <!-- * 依赖：StarView、PlanetView、SystemOrrery 与原版矿物图标资源 -->
  <!-- * 边界：未选中恒星时展示轻量空态，日/夜模式自动切换高对比色阶 -->
  <aside class="dsp-inspector" aria-label="天体详情面板">
    <!-- 左侧外挂竖向标签耳（对齐官方参考图 1 / 图 2，仅选中天体时挂载避免无主体悬空） -->
    <nav v-if="props.star" class="ear-rail" role="tablist" aria-label="天体详情视图">
      <button
        type="button"
        role="tab"
        class="ear-tab"
        :class="{'is-active': earTab === 'basic'}"
        :aria-selected="earTab === 'basic'"
        @click="earTab = 'basic'"
      >
        基础信息
      </button>
      <button
        type="button"
        role="tab"
        class="ear-tab"
        :class="{'is-active': earTab === 'orbits'}"
        :aria-selected="earTab === 'orbits'"
        @click="earTab = 'orbits'"
      >
        行星轨道
      </button>
      <button
        v-if="props.star"
        type="button"
        class="ear-tab is-action"
        :class="{'is-active': props.inSystemView}"
        @click="props.inSystemView ? emit('exitSystem') : emit('enterSystem', props.star.index)"
      >
        {{ props.inSystemView ? '返回星团' : '查看天体' }}
      </button>
    </nav>

    <!-- 主信息面板本体 -->
    <div class="dsp-panel-body">
      <div class="panel-top-tools">
        <button
          v-if="isPlanetMode && props.star"
          type="button"
          class="back-star-btn"
          @click="emit('update:focusTarget', 'star')"
        >
          <ChevronLeft :size="13" />
          <span>{{ props.star.name }}</span>
        </button>
        <span v-else class="panel-top-hint type-mono">
          {{ props.star ? `STAR #${String(props.star.index + 1).padStart(2, '0')} · ${formatDecimal(birthDistance, 2)} ly` : '未选择天体' }}
        </span>
        <div class="top-icon-group">
          <button
            v-if="props.star"
            type="button"
            class="panel-icon-btn"
            aria-label="在星图中聚焦该恒星"
            title="聚焦该恒星"
            @click="emit('focusStar', props.star.index)"
          >
            <Crosshair :size="13" />
          </button>
          <button
            type="button"
            class="panel-icon-btn"
            aria-label="收起天体详情面板"
            title="收起面板"
            @click="emit('close')"
          >
            <X :size="13" />
          </button>
        </div>
      </div>

      <div v-if="!props.star" class="empty-body">
        <Orbit :size="22" />
        <span>在星图中点选一颗恒星以查看明细</span>
      </div>

      <!-- ~ 标签 1：基础信息（高还原官方 DSP 台账） -->
      <div v-else-if="earTab === 'basic'" class="body-scroll">
        <!-- 头部天体标识 -->
        <header class="celestial-head">
          <div class="celestial-emblem" aria-hidden="true">
            <svg v-if="isPlanetMode" viewBox="0 0 28 28" fill="none">
              <circle cx="14" cy="14" r="7.2" fill="currentColor" />
              <ellipse cx="14" cy="14" rx="12.5" ry="4.4" stroke="currentColor" stroke-width="1.35" transform="rotate(-26 14 14)" />
              <circle cx="23.5" cy="8.5" r="2.1" fill="currentColor" />
            </svg>
            <svg v-else viewBox="0 0 28 28" fill="none">
              <circle cx="14" cy="14" r="6.8" stroke="currentColor" stroke-width="1.6" />
              <circle cx="14" cy="14" r="4.2" fill="currentColor" />
              <path d="M14 2.5V5.3M14 22.7V25.5M2.5 14H5.3M22.7 14H25.5M5.8 5.8L7.8 7.8M20.2 20.2L22.2 22.2M22.2 5.8L20.2 7.8M7.8 20.2L5.8 22.2" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" />
            </svg>
          </div>
          <div class="celestial-title">
            <h2 v-if="isPlanetMode && props.planet">{{ props.star.name }} - {{ props.planet.index + 1 }}号星</h2>
            <h2 v-else>{{ props.star.name }}</h2>
            <div class="celestial-sub">
              <template v-if="isPlanetMode && props.planet">
                <span>{{ themeLabels[props.planet.theme.id] ?? props.planet.theme.name }}</span>
                <span
                  v-for="trait in planetTraits.slice(0, 3)"
                  :key="trait.key"
                  class="dsp-badge"
                  :class="`is-${trait.tone}`"
                >
                  {{ trait.label }}
                </span>
              </template>
              <template v-else>
                <span>{{ describeStarType(props.star.type, props.star.spectr) }}</span>
                <span v-if="props.star.index === 0" class="dsp-badge is-warning">出生星</span>
                <span v-if="props.matched" class="dsp-badge is-success">规则命中</span>
              </template>
            </div>
          </div>
        </header>

        <!-- 恒星光谱温标微标尺（仅恒星模式展示；真实黑体色阶 + 滑动游标） -->
        <div v-if="!isPlanetMode && spectralMeter" class="spectral-gauge" :title="spectralMeter.label">
          <div v-if="spectralMeter.exotic" class="spectral-exotic type-mono">
            <span class="exotic-pulse" aria-hidden="true" />
            <span>{{ spectralMeter.label }}</span>
            <span class="gauge-lum">{{ formatDecimal(props.star.luminosity, 2) }} L☉</span>
          </div>
          <template v-else>
            <div class="spectral-track" aria-hidden="true">
              <span class="spectral-cursor" :style="{left: `${spectralMeter.pct}%`}" />
            </div>
            <div class="spectral-ticks type-mono" aria-hidden="true">
              <span
                v-for="sp in SPECTR_ORDER"
                :key="sp"
                :class="{'is-here': props.star.spectr === sp}"
              >
                {{ sp }}
              </span>
            </div>
          </template>
        </div>

        <!-- 快捷行星切换条（一键在恒星总览与各行星明细间切换） -->
        <div v-if="props.star.planets.length" class="quick-body-tabs" role="tablist" aria-label="切换恒星与行星">
          <button
            type="button"
            role="tab"
            class="quick-tab"
            :class="{'is-selected': !isPlanetMode}"
            @click="emit('update:focusTarget', 'star')"
          >
            恒星
          </button>
          <button
            v-for="item in props.star.planets"
            :key="item.index"
            type="button"
            role="tab"
            class="quick-tab"
            :class="{'is-selected': isPlanetMode && props.planet?.index === item.index}"
            @click="choosePlanetAndShow(item.index)"
          >
            <span class="dot-mini" :style="{backgroundColor: planetThemeColor(item.theme.id)}" aria-hidden="true" />
            <span class="type-mono">{{ item.index + 1 }}</span>
          </button>
        </div>

        <!-- 储量台账标题横线 -->
        <div class="ledger-divider-head">
          <span class="ledger-caption">{{ isPlanetMode ? '行星储量' : '恒星系总储量' }}</span>
          <div class="ledger-modes" role="group" aria-label="储量口径">
            <button type="button" :aria-pressed="props.resourceMode === 'actual'" @click="emit('update:resourceMode', 'actual')">精确模拟</button>
            <button type="button" :aria-pressed="props.resourceMode === 'estimate'" @click="emit('update:resourceMode', 'estimate')">估算均值</button>
          </div>
        </div>

        <!-- 气态巨星气体产出（行星模式为气巨时置顶） -->
        <div v-if="isPlanetMode && props.planet && props.planet.gases.length" class="ledger-list">
          <div v-for="gas in props.planet.gases" :key="gas.gasType" class="ledger-row is-accent">
            <span class="lr-name">{{ gasTypeLabels[gas.gasType as keyof typeof gasTypeLabels] ?? `气体 ${gas.gasType}` }}</span>
            <span class="lr-icon">
              <img v-if="gasIconUrl(gas.gasType)" :src="gasIconUrl(gas.gasType)!" alt="" class="ore-img" />
            </span>
            <span class="lr-val type-mono">{{ formatDecimal(gas.rate, 3) }} /s</span>
          </div>
        </div>

        <!-- 矿脉台账（对齐参考图 1 / 图 2） -->
        <div class="ledger-list">
          <template v-for="row in resourceRows" :key="row.key">
            <button
              type="button"
              class="ledger-row is-clickable"
              :class="{
                'is-accent': row.accent,
                'is-zero': row.zero,
                'is-highlighted': props.highlightedVein === row.veinType,
              }"
              :aria-expanded="expandedVein === row.key"
              :title="`实际 ${row.actual?.groupCount ?? 0} 矿群 × ${row.actual?.patchCount ?? 0} 节点 · 估算 ${row.rangeText}`"
              @click="toggleExpandVein(row.key)"
            >
              <span class="lr-name">{{ row.label }}</span>
              <span class="lr-icon">
                <img v-if="row.icon" :src="row.icon" alt="" class="ore-img" loading="lazy" />
              </span>
              <span class="lr-val type-mono">{{ row.valueText }}</span>
              <span
                v-if="row.ratio > 0"
                class="lr-bar"
                :class="{'is-accent': row.accent}"
                :style="{transform: `scaleX(${row.ratio})`}"
                aria-hidden="true"
              />
            </button>
            <div v-if="expandedVein === row.key" class="ledger-expand type-mono">
              <div class="expand-line">
                <span>估算 {{ row.rangeText }}</span>
                <button
                  type="button"
                  class="locate-btn"
                  @click.stop="emit('toggleVein', row.veinType)"
                >
                  {{ props.highlightedVein === row.veinType ? '取消星图反查' : '星图反查' }}
                </button>
              </div>
              <div class="expand-sub">实际 {{ row.actual?.groupCount ?? 0 }} 矿群 × {{ row.actual?.patchCount ?? 0 }} 节点</div>
              <div v-if="row.detail" class="expand-sub">
                估算组 {{ row.detail.minGroup }}–{{ row.detail.maxGroup }} · 矿脉 {{ row.detail.minPatch }}–{{ row.detail.maxPatch }} · 单矿 {{ row.detail.minAmount }}–{{ row.detail.maxAmount }}
              </div>
            </div>
          </template>

          <!-- 行星模式追加：海洋类型 / 风能利用率 / 光能利用率（精确对齐图 1） -->
          <template v-if="isPlanetMode && props.planet">
            <div v-if="props.planet.type !== 'Gas'" class="ledger-row">
              <span class="lr-name">适建区域</span>
              <span aria-hidden="true" />
              <span class="lr-val type-mono">{{ props.planet.landPercent == null ? '···' : props.planet.landPercent.toFixed(1) + '%' }}</span>
            </div>
            <div v-if="planetOcean && planetOcean.id !== OCEAN_TYPES.None" class="ledger-row">
              <span class="lr-name">海洋类型</span>
              <span class="lr-icon">
                <img v-if="planetOcean.icon" :src="planetOcean.icon" alt="" class="ore-img" />
                <Flame v-else-if="planetOcean.id === OCEAN_TYPES.Lava" :size="14" class="env-ico is-warm" />
                <Snowflake v-else-if="planetOcean.id === OCEAN_TYPES.Ice" :size="14" class="env-ico" />
                <Droplets v-else :size="14" class="env-ico" />
              </span>
              <span class="lr-val">{{ planetOcean.label }}</span>
            </div>
            <div class="ledger-row is-energy">
              <span class="lr-name">风能利用率</span>
              <span class="lr-icon"><Wind :size="14" class="env-ico" /></span>
              <span class="lr-energy-val">
                <span class="energy-meter" aria-hidden="true">
                  <span
                    class="energy-fill"
                    :class="{'is-high': props.planet.theme.wind > 1}"
                    :style="{transform: `scaleX(${Math.min(1, Math.max(0, props.planet.theme.wind / 1.5))})`}"
                  />
                  <i class="energy-nominal" />
                </span>
                <span class="lr-val type-mono">{{ Math.round(props.planet.theme.wind * 100) }} %</span>
              </span>
            </div>
            <div class="ledger-row is-energy">
              <span class="lr-name">光能利用率</span>
              <span class="lr-icon"><Sun :size="14" class="env-ico" /></span>
              <span class="lr-energy-val">
                <span class="energy-meter" aria-hidden="true">
                  <span
                    class="energy-fill"
                    :class="{'is-high': props.planet.luminosity > 1}"
                    :style="{transform: `scaleX(${Math.min(1, Math.max(0, props.planet.luminosity / 1.5))})`}"
                  />
                  <i class="energy-nominal" />
                </span>
                <span class="lr-val type-mono">{{ Math.round(props.planet.luminosity * 100) }} %</span>
              </span>
            </div>
          </template>

          <!-- 恒星模式追加：星系内海洋类型（精确对齐图 2 底部「水 海洋」） -->
          <template v-else>
            <div v-for="ocean in starOceans" :key="ocean.id" class="ledger-row">
              <span class="lr-name">{{ ocean.label }}</span>
              <span class="lr-icon">
                <img v-if="ocean.icon" :src="ocean.icon" alt="" class="ore-img" />
                <Flame v-else-if="ocean.id === OCEAN_TYPES.Lava" :size="14" class="env-ico is-warm" />
                <Snowflake v-else :size="14" class="env-ico" />
              </span>
              <span class="lr-val">海洋</span>
            </div>
          </template>
        </div>

        <!-- 下半区物理 / 轨道参数（精确对齐参考图 1 / 图 2） -->
        <dl v-if="isPlanetMode && props.planet" class="spec-table">
          <div class="spec-row">
            <dt>轨道半径</dt>
            <dd class="spec-mid">{{ props.planet.orbitAround === null ? '绕恒星' : `环绕 ${props.planet.orbitAround + 1} 号星` }}</dd>
            <dd class="spec-val type-mono">{{ formatDecimal(props.planet.orbitRadius, 3) }} AU</dd>
          </div>
          <div class="spec-row">
            <dt>公转周期</dt>
            <dd class="spec-mid" />
            <dd class="spec-val type-mono">{{ formatInteger(props.planet.orbitalPeriod) }} 秒</dd>
          </div>
          <div class="spec-row">
            <dt>自转周期</dt>
            <dd class="spec-mid" />
            <dd class="spec-val type-mono">{{ formatInteger(props.planet.rotationPeriod) }} 秒</dd>
          </div>
          <div class="spec-row">
            <dt>轨道倾角</dt>
            <dd class="spec-mid" />
            <dd class="spec-val type-mono">{{ formatAngleDegMin(props.planet.orbitInclination) }}</dd>
          </div>
          <div class="spec-row">
            <dt>升交点经度</dt>
            <dd class="spec-mid" />
            <dd class="spec-val type-mono">{{ formatAngleDegMin(props.planet.orbitLongitude) }}</dd>
          </div>
          <div class="spec-row">
            <dt>地轴倾角</dt>
            <dd class="spec-mid" />
            <dd class="spec-val type-mono">{{ formatAngleDegMin(props.planet.obliquity) }}</dd>
          </div>
        </dl>

        <dl v-else class="spec-table">
          <div class="spec-row">
            <dt>质量</dt>
            <dd class="spec-mid" />
            <dd class="spec-val type-mono">{{ formatDecimal(props.star.mass, 3) }} M☉</dd>
          </div>
          <div class="spec-row">
            <dt>光谱类型</dt>
            <dd class="spec-mid" />
            <dd class="spec-val type-mono">{{ spectrLabels[props.star.spectr] }}</dd>
          </div>
          <div class="spec-row">
            <dt>半径</dt>
            <dd class="spec-mid" />
            <dd class="spec-val type-mono">{{ formatDecimal(props.star.radius, 2) }} R☉</dd>
          </div>
          <div class="spec-row">
            <dt>光度</dt>
            <dd class="spec-mid" />
            <dd class="spec-val type-mono">{{ formatDecimal(props.star.luminosity, 3) }} L☉</dd>
          </div>
          <div class="spec-row">
            <dt>戴森球半径</dt>
            <dd class="spec-mid type-mono">{{ formatInteger(props.star.dysonRadius) }} m</dd>
            <dd class="spec-val type-mono">{{ formatDecimal(dysonAU, 2) }} AU</dd>
          </div>
          <div class="spec-row">
            <dt>表面温度</dt>
            <dd class="spec-mid" />
            <dd class="spec-val type-mono">{{ formatInteger(props.star.temperature) }} K</dd>
          </div>
          <div class="spec-row">
            <dt>年龄</dt>
            <dd class="spec-mid" />
            <dd class="spec-val type-mono">{{ formatStarAgeBillion(props.star.age, props.star.lifetime) }}</dd>
          </div>
          <div v-if="props.star.initialHiveCount !== undefined && props.star.maxHiveCount !== undefined" class="spec-row">
            <dt>黑雾巢穴</dt>
            <dd class="spec-mid">初始 / 上限</dd>
            <dd class="spec-val type-mono">{{ props.star.initialHiveCount }} / {{ props.star.maxHiveCount }}</dd>
          </div>
        </dl>
      </div>

      <!-- ~ 标签 2：行星轨道剖面与快速跳转 -->
      <div v-else class="body-scroll">
        <SystemOrrery
          :star="props.star"
          :selected-planet-index="props.planet?.index ?? null"
          :dark="props.dark"
          @select-planet="choosePlanetAndShow"
        />

        <div class="orbit-action-bar">
          <n-button
            size="small"
            type="primary"
            block
            @click="props.inSystemView ? emit('exitSystem') : emit('enterSystem', props.star.index)"
          >
            <template #icon><Compass :size="13" /></template>
            {{ props.inSystemView ? '返回银河星团全景' : '在三维星图推镜查看行星轨道' }}
          </n-button>
        </div>

        <div v-if="props.star.planets.length" class="orbit-planet-list">
          <button
            v-for="item in props.star.planets"
            :key="item.index"
            type="button"
            class="orbit-planet-row"
            :class="{'is-selected': props.planet?.index === item.index}"
            @click="choosePlanetAndShow(item.index)"
          >
            <div class="op-top">
              <span class="op-title">
                <span class="dot-mini" :style="{backgroundColor: planetThemeColor(item.theme.id)}" />
                <strong>#{{ item.index + 1 }} {{ themeLabels[item.theme.id] ?? item.theme.name }}</strong>
              </span>
              <span class="op-traits">
                <span
                  v-for="t in describePlanetTraits(item, props.star).slice(0, 2)"
                  :key="t.key"
                  class="dsp-badge"
                  :class="`is-${t.tone}`"
                >
                  {{ t.label }}
                </span>
              </span>
            </div>
            <small class="op-meta type-mono">
              {{ formatDecimal(item.orbitRadius, 2) }} AU · 光 {{ Math.round(item.luminosity * 100) }}% · 风 {{ Math.round(item.theme.wind * 100) }}%
            </small>
          </button>
        </div>
        <p v-else class="empty-orbit-note">该恒星没有行星。</p>
      </div>
    </div>
  </aside>
</template>

<style scoped lang="scss">
.dsp-inspector {
  display: flex;
  align-items: flex-start;
  height: 100%;
  min-height: 0;
  color: var(--ds-text-primary);
  pointer-events: none;
}

/* 左侧外挂竖向标签耳（复刻原版 DSP 右侧信息栏外挂耳） */
.ear-rail {
  display: flex;
  flex: 0 0 auto;
  flex-direction: column;
  gap: 2px;
  padding-top: 28px;
  pointer-events: auto;
}

.ear-tab {
  position: relative;
  width: 66px;
  padding: 8px 6px;
  border: 1px solid var(--ds-border-subtle);
  border-right: 0;
  border-radius: 3px 0 0 3px;
  background: color-mix(in srgb, var(--ds-bg-shell) 90%, transparent);
  color: var(--ds-text-secondary);
  font-size: 11.5px;
  font-weight: 500;
  text-align: center;
  cursor: pointer;
  transition:
    transform 130ms cubic-bezier(0.23, 1, 0.32, 1),
    background-color 140ms ease,
    color 140ms ease,
    border-color 140ms ease;

  &::before {
    content: '';
    position: absolute;
    top: 4px;
    bottom: 4px;
    left: 0;
    width: 2px;
    border-radius: 0 1px 1px 0;
    background: var(--ds-brand);
    opacity: 0;
    transform: scaleY(0.35);
    transition:
      opacity 160ms ease,
      transform 180ms cubic-bezier(0.23, 1, 0.32, 1);
  }

  &:active {
    transform: scale(0.96);
  }

  &.is-active {
    border-color: var(--ds-border-default);
    background: var(--ds-bg-panel-elevated);
    color: var(--ds-text-primary);
    font-weight: 700;

    &::before {
      opacity: 1;
      transform: scaleY(1);
    }
  }

  &.is-action.is-active {
    color: var(--ds-brand);
  }
}

.dsp-panel-body {
  display: flex;
  flex-direction: column;
  width: 306px;
  max-height: 100%;
  min-height: 0;
  border: 1px solid var(--ds-border-default);
  border-radius: 3px;
  background: color-mix(in srgb, var(--ds-bg-panel) 95%, transparent);
  backdrop-filter: blur(6px);
  box-shadow: inset 0 1px 0 rgb(255 255 255 / 0.04);
  overflow: hidden;
  pointer-events: auto;
}

.panel-top-tools {
  display: flex;
  flex: 0 0 auto;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 6px 10px;
  border-bottom: 1px solid var(--ds-border-subtle);
}

.back-star-btn {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  min-width: 0;
  padding: 1px 4px 1px 0;
  border: 0;
  background: transparent;
  color: var(--ds-brand);
  font-size: 11.5px;
  font-weight: 600;
  cursor: pointer;

  span {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
}

.panel-top-hint {
  color: var(--ds-text-muted);
  font-size: 10.5px;
}

.top-icon-group {
  display: flex;
  align-items: center;
  gap: 2px;
}

.panel-icon-btn {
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

.empty-body {
  display: flex;
  flex: 1;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 10px;
  padding: 24px;
  color: var(--ds-text-muted);
  font-size: 12px;
  text-align: center;
}

.body-scroll {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  padding: 12px 13px 14px;
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.celestial-head {
  display: flex;
  align-items: flex-start;
  gap: 9px;
}

.celestial-emblem {
  width: 26px;
  height: 26px;
  margin-top: 1px;
  flex-shrink: 0;
  color: var(--ds-text-primary);

  svg {
    display: block;
    width: 100%;
    height: 100%;
  }
}

.celestial-title {
  min-width: 0;
  flex: 1;

  h2 {
    margin: 0;
    font-size: 15.5px;
    font-weight: 700;
    line-height: 1.25;
    overflow-wrap: anywhere;
  }
}

.celestial-sub {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 5px;
  margin-top: 3px;
  color: var(--ds-text-secondary);
  font-size: 11.5px;
}

.dsp-badge {
  display: inline-flex;
  align-items: center;
  padding: 0 5px;
  border-radius: 2px;
  font-size: 10px;
  line-height: 1.55;
  font-weight: 600;

  &.is-warning {
    background: var(--ds-warning-bg);
    border: 1px solid var(--ds-warning-border);
    color: var(--ds-warning);
  }

  &.is-success {
    background: var(--ds-success-bg);
    border: 1px solid var(--ds-success-border);
    color: var(--ds-success);
  }

  &.is-brand {
    background: color-mix(in srgb, var(--ds-brand) 12%, transparent);
    border: 1px solid color-mix(in srgb, var(--ds-brand) 36%, transparent);
    color: var(--ds-brand);
  }

  &.is-neutral {
    border: 1px solid var(--ds-border-subtle);
    color: var(--ds-text-secondary);
  }
}

/* 恒星光谱温标微标尺 */
.spectral-gauge {
  display: flex;
  flex-direction: column;
  gap: 3px;
  padding: 4px 0 1px;
}

.spectral-track {
  position: relative;
  height: 4px;
  border-radius: 2px;
  background: linear-gradient(
    90deg,
    #c8634a 0%,
    #d99559 18%,
    #e8cd82 36%,
    #e8ecee 54%,
    #b7d3f2 72%,
    #78b2f8 88%,
    #5298ff 100%
  );
  opacity: 0.78;
}

.spectral-cursor {
  position: absolute;
  top: -2px;
  bottom: -2px;
  width: 3px;
  margin-left: -1.5px;
  border-radius: 1px;
  background: var(--ds-text-primary);
  box-shadow: 0 0 0 1px var(--ds-bg-panel);
  transition: left 210ms cubic-bezier(0.23, 1, 0.32, 1);
}

.spectral-ticks {
  display: grid;
  grid-template-columns: repeat(7, 1fr);
  color: var(--ds-text-disabled);
  font-size: 9px;
  text-align: center;

  .is-here {
    color: var(--ds-text-primary);
    font-weight: 700;
  }
}

.spectral-exotic {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 3px 7px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 3px;
  background: color-mix(in srgb, var(--ds-bg-shell) 62%, var(--ds-bg-panel));
  color: var(--ds-text-secondary);
  font-size: 10px;
}

.exotic-pulse {
  width: 5px;
  height: 5px;
  border-radius: 50%;
  background: var(--ds-brand);
}

.gauge-lum {
  margin-left: auto;
  color: var(--ds-text-primary);
}

.quick-body-tabs {
  display: flex;
  flex-wrap: wrap;
  gap: 3px;
}

.quick-tab {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 22px;
  padding: 0 7px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 2px;
  background: transparent;
  color: var(--ds-text-secondary);
  font-size: 11px;
  cursor: pointer;
  transition:
    transform 130ms cubic-bezier(0.23, 1, 0.32, 1),
    background-color 140ms ease,
    border-color 140ms ease,
    color 140ms ease;

  &:active {
    transform: scale(0.95);
  }

  &.is-selected {
    border-color: var(--ds-border-strong);
    background: var(--ds-active-bg);
    color: var(--ds-text-primary);
    font-weight: 600;
  }
}

.dot-mini {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  flex-shrink: 0;
}

.ledger-divider-head {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  padding-top: 6px;
  border-top: 1px solid var(--ds-border-default);
}

.ledger-caption {
  color: var(--ds-text-secondary);
  font-size: 11px;
  font-weight: 600;
}

.ledger-modes {
  display: inline-flex;
  padding: 2px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 4px;
  gap: 2px;

  button {
    font-size: 11px;
    padding: 3px 7px;
    border: 0;
    border-radius: 2px;
    color: var(--ds-text-secondary);
    background: transparent;
    cursor: pointer;
  }
  button[aria-pressed='true'] {
    color: var(--ds-brand);
    background: var(--ds-hover-bg);
    box-shadow: inset 0 -1px var(--ds-brand);
  }
  button:hover { color: var(--ds-text-primary); }
}

.ledger-list {
  display: flex;
  flex-direction: column;
  gap: 1px;
}

.ledger-row {
  position: relative;
  display: grid;
  grid-template-columns: 1fr 24px auto;
  align-items: center;
  gap: 8px;
  width: 100%;
  min-height: 25px;
  padding: 2px 4px 3px;
  border: 0;
  border-radius: 2px;
  background: transparent;
  color: var(--ds-text-primary);
  font-size: 12px;
  text-align: left;
  transition: background-color 130ms ease;

  &.is-clickable {
    cursor: pointer;
  }

  &.is-zero {
    color: var(--ds-text-muted);
  }

  &.is-accent .lr-name {
    color: var(--ds-warning);
    font-weight: 600;
  }

  &.is-highlighted {
    background: var(--ds-warning-bg);
  }
}

.lr-bar {
  position: absolute;
  right: 4px;
  bottom: 0;
  left: 4px;
  height: 1.5px;
  border-radius: 1px;
  background: color-mix(in srgb, var(--ds-brand) 36%, transparent);
  transform-origin: left center;
  pointer-events: none;
  transition: transform 220ms cubic-bezier(0.23, 1, 0.32, 1);

  &.is-accent {
    background: color-mix(in srgb, var(--ds-warning) 56%, transparent);
  }
}

.lr-energy-val {
  display: inline-flex;
  align-items: center;
  gap: 7px;
}

.energy-meter {
  position: relative;
  width: 44px;
  height: 4px;
  border-radius: 2px;
  background: var(--ds-hover-bg);
  overflow: hidden;
}

.energy-fill {
  display: block;
  width: 100%;
  height: 100%;
  background: color-mix(in srgb, var(--ds-brand) 72%, transparent);
  transform-origin: left center;
  transition: transform 200ms cubic-bezier(0.23, 1, 0.32, 1);

  &.is-high {
    background: var(--ds-warning);
  }
}

.energy-nominal {
  position: absolute;
  top: 0;
  bottom: 0;
  left: 66.7%;
  width: 1px;
  background: var(--ds-border-strong);
  opacity: 0.7;
}

.lr-name {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.lr-icon {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 20px;
  height: 20px;
}

.ore-img {
  width: 18px;
  height: 18px;
  object-fit: contain;
  display: block;
}

.env-ico {
  color: var(--ds-text-secondary);

  &.is-warm {
    color: var(--ds-warning);
  }
}

.lr-val {
  text-align: right;
  font-size: 11.5px;
  white-space: nowrap;
}

.ledger-expand {
  margin: 2px 0 4px;
  padding: 5px 7px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 3px;
  background: color-mix(in srgb, var(--ds-bg-shell) 62%, var(--ds-bg-panel));
  color: var(--ds-text-muted);
  font-size: 10px;
  line-height: 1.5;
  opacity: 1;
  transform: translateY(0);
  transition:
    opacity 160ms cubic-bezier(0.23, 1, 0.32, 1),
    transform 160ms cubic-bezier(0.23, 1, 0.32, 1);

  @starting-style {
    opacity: 0;
    transform: translateY(-3px);
  }
}

.expand-line {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 6px;
}

.expand-sub {
  margin-top: 2px;
}

.locate-btn {
  border: 0;
  padding: 0;
  background: transparent;
  color: var(--ds-brand);
  font-family: var(--ds-font-ui);
  font-size: 10.5px;
  cursor: pointer;

  &:hover {
    text-decoration: underline;
  }
}

.spec-table {
  display: flex;
  flex-direction: column;
  gap: 4px;
  margin: 4px 0 0;
  padding-top: 9px;
  border-top: 1px solid var(--ds-border-default);
}

.spec-row {
  display: grid;
  grid-template-columns: 74px minmax(0, 1fr) auto;
  align-items: baseline;
  gap: 10px;
  font-size: 11.5px;

  dt {
    color: var(--ds-text-secondary);
  }

  dd {
    margin: 0;
  }
}

.spec-mid {
  color: var(--ds-text-muted);
  font-size: 10.5px;
  text-align: right;
  white-space: nowrap;
}

.spec-val {
  color: var(--ds-text-primary);
  text-align: right;
  white-space: nowrap;
}

.orbit-action-bar {
  margin-top: 2px;
}

.orbit-planet-list {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.orbit-planet-row {
  display: flex;
  flex-direction: column;
  gap: 4px;
  width: 100%;
  padding: 6px 8px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 3px;
  background: transparent;
  color: var(--ds-text-primary);
  text-align: left;
  cursor: pointer;

  &:hover {
    background: var(--ds-hover-bg);
  }

  &.is-selected {
    border-color: var(--ds-border-strong);
    background: var(--ds-active-bg);
  }
}

.op-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 6px;
  width: 100%;
}

.op-title {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  min-width: 0;

  strong {
    font-size: 11.5px;
    font-weight: 600;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
}

.op-meta {
  padding-left: 12px;
  color: var(--ds-text-muted);
  font-size: 10px;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.op-traits {
  display: flex;
  flex-wrap: wrap;
  justify-content: flex-end;
  gap: 3px;
  flex-shrink: 0;
}

.empty-orbit-note {
  margin: 0;
  color: var(--ds-text-muted);
  font-size: 11.5px;
}

@media (hover: hover) and (pointer: fine) {
  .ear-tab:hover {
    background: color-mix(in srgb, var(--ds-bg-panel-elevated) 95%, transparent);
    color: var(--ds-text-primary);
  }
  .quick-tab:hover {
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }
  .ledger-row.is-clickable:hover {
    background: var(--ds-hover-bg);
  }
}

.ds-page-animations-off {
  .ear-tab,
  .ear-tab::before,
  .quick-tab,
  .spectral-cursor,
  .lr-bar,
  .energy-fill,
  .ledger-expand {
    transition: none;
  }
}

@media (prefers-reduced-motion: reduce) {
  .ear-tab:active,
  .quick-tab:active {
    transform: none;
  }
  .spectral-cursor,
  .lr-bar,
  .energy-fill {
    transition: none;
  }
  .ledger-expand {
    transition: opacity 130ms ease;
    @starting-style {
      opacity: 0;
      transform: none;
    }
  }
}
</style>
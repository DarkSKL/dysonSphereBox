<script setup lang="ts">
import {AlertCircle, Orbit} from '@lucide/vue'
import type {PlanetView, StarView} from '../../../packages/DSP-Seed-Finder/index'
import {
  describeStarType,
  describeTheme,
  formatDecimal,
  formatInteger,
  formatVeinValue,
  gasTypeLabels,
  planetTypeLabels,
  spectrLabels,
  themeLabels,
  veinLabels,
} from '../../../pages/services/dysonSphere/seed-presentation'

// =============== 恒星与行星详情 ===============
// 说明：展示选中恒星的基础参数、行星切换条与选中行星的轨道、主题、气体和矿脉明细。
// 边界：只渲染已校验投影；行星类型原始拼写 Vocano 在展示层映射为中文。
const props = defineProps<{
  star: StarView | null
  planet: PlanetView | null
}>()

const emit = defineEmits<{
  (event: 'selectPlanet', index: number): void
}>()
</script>

<template>
  <!-- ~ 恒星与行星详情 -->
  <!-- * 说明：恒星摘要 + 行星标签 + 选中行星参数与资源明细 -->
  <!-- * 交互：点击行星标签切换当前行星，不触发重新计算 -->
  <!-- * 边界：没有选中恒星时显示引导空态；无行星时保留恒星摘要 -->
  <section class="detail-panel" aria-label="恒星与行星详情">
    <section class="detail-column" aria-labelledby="seed-star-details-title" tabindex="0">
      <h2 id="seed-star-details-title" class="column-heading">恒星详情</h2>
      <div v-if="!props.star" class="detail-empty">
        <Orbit :size="24" />
        <span>选择一颗恒星后查看详情</span>
      </div>
      <div v-else class="star-summary">
      <div class="star-title-row">
        <div>
          <h3 class="star-name">{{ props.star.name }}</h3>
          <p class="star-subtitle">恒星 #{{ props.star.index + 1 }} · {{ describeStarType(props.star.type, props.star.spectr) }} · {{ spectrLabels[props.star.spectr] }} 光谱</p>
        </div>
        <span class="type-tag">{{ describeStarType(props.star.type, props.star.spectr) }}</span>
      </div>
      <dl class="metric-grid">
        <div><dt>光度</dt><dd class="type-mono">{{ formatDecimal(props.star.luminosity, 3) }}</dd></div>
        <div><dt>温度</dt><dd class="type-mono">{{ formatInteger(props.star.temperature) }}</dd></div>
        <div><dt>质量</dt><dd class="type-mono">{{ formatDecimal(props.star.mass, 3) }}</dd></div>
        <div><dt>半径</dt><dd class="type-mono">{{ formatDecimal(props.star.radius, 3) }}</dd></div>
        <div><dt>戴森球半径</dt><dd class="type-mono">{{ formatDecimal(props.star.dysonRadius, 3) }}</dd></div>
        <div><dt>年龄 / 寿命</dt><dd class="type-mono">{{ formatDecimal(props.star.age, 1) }} / {{ formatDecimal(props.star.lifetime, 1) }}</dd></div>
      </dl>
      <div class="position-line type-mono">坐标 {{ props.star.position.map((axis) => formatDecimal(axis, 3)).join(' / ') }}</div>
      </div>
    </section>

    <section class="detail-column" aria-labelledby="seed-planet-data-title" tabindex="0">
      <h2 id="seed-planet-data-title" class="column-heading">行星数据</h2>
      <div v-if="!props.star" class="detail-empty">
        <Orbit :size="24" />
        <span>选择一颗恒星后查看行星</span>
      </div>
    <div v-else-if="props.star.planets.length === 0" class="planet-empty">
      <AlertCircle :size="16" />
      <span>该恒星没有行星</span>
    </div>
    <template v-else>
      <div class="planet-tabs" role="tablist" aria-label="恒星的行星">
        <button
          v-for="planet in props.star.planets"
          :key="planet.index"
          type="button"
          role="tab"
          class="planet-tab"
          :class="{'is-selected': props.planet?.index === planet.index}"
          :aria-selected="props.planet?.index === planet.index"
          @click="emit('selectPlanet', planet.index)"
        >
          <span class="planet-index type-mono">#{{ planet.index + 1 }}</span>
          <span>{{ themeLabels[planet.theme.id] ?? planetTypeLabels[planet.type] }}</span>
          <span v-if="planet.orbitAround !== null" class="moon-tag">卫星</span>
        </button>
      </div>

      <div v-if="props.planet" class="planet-detail-content">
        <header class="planet-heading">
          <div>
            <h3>行星 #{{ props.planet.index + 1 }} · {{ planetTypeLabels[props.planet.type] }}</h3>
            <p class="planet-subtitle">{{ describeTheme(props.planet.theme) }}</p>
          </div>
          <span class="theme-wind">风能 {{ formatDecimal(props.planet.theme.wind, 2) }}</span>
        </header>

        <dl class="metric-grid planet-metrics">
          <div><dt>轨道半径</dt><dd class="type-mono">{{ formatDecimal(props.planet.orbitRadius, 3) }}</dd></div>
          <div><dt>公转周期</dt><dd class="type-mono">{{ formatDecimal(props.planet.orbitalPeriod, 3) }}</dd></div>
          <div><dt>轨道倾角</dt><dd class="type-mono">{{ formatDecimal(props.planet.orbitInclination, 3) }}°</dd></div>
          <div><dt>轨道经度</dt><dd class="type-mono">{{ formatDecimal(props.planet.orbitLongitude, 3) }}°</dd></div>
          <div><dt>初始相位</dt><dd class="type-mono">{{ formatDecimal(props.planet.orbitPhase, 3) }}</dd></div>
          <div><dt>轨道序号</dt><dd class="type-mono">{{ props.planet.orbitIndex + 1 }}</dd></div>
          <div><dt>自转周期</dt><dd class="type-mono">{{ formatDecimal(props.planet.rotationPeriod, 3) }}</dd></div>
          <div><dt>转轴倾角</dt><dd class="type-mono">{{ formatDecimal(props.planet.obliquity, 3) }}°</dd></div>
          <div><dt>自转相位</dt><dd class="type-mono">{{ formatDecimal(props.planet.rotationPhase, 3) }}</dd></div>
          <div><dt>行星光度</dt><dd class="type-mono">{{ formatDecimal(props.planet.luminosity, 3) }}</dd></div>
          <div><dt>归属</dt><dd>{{ props.planet.orbitAround === null ? '绕恒星公转' : `环绕行星 #${props.planet.orbitAround + 1}` }}</dd></div>
        </dl>

        <div v-if="props.planet.gases.length" class="sub-section">
          <h4>气体资源</h4>
          <div class="gas-list">
            <span v-for="gas in props.planet.gases" :key="gas.gasType" class="gas-item">
              {{ gasTypeLabels[gas.gasType as keyof typeof gasTypeLabels] ?? `气体 ${gas.gasType}` }}
              <b class="type-mono">{{ formatDecimal(gas.rate, 3) }}</b>
            </span>
          </div>
        </div>

        <div class="sub-section">
          <h4>行星矿脉（估算）</h4>
          <div v-if="props.planet.veins.length === 0" class="planet-empty">该行星没有矿脉</div>
          <div v-else class="vein-list">
            <div v-for="vein in props.planet.veins" :key="vein.veinType" class="vein-row">
              <div class="vein-main">
                <span class="vein-name">{{ veinLabels[vein.veinType] }}</span>
                <span class="vein-total type-mono">{{ formatVeinValue(vein.veinType, vein.avgTotal) }}</span>
                <span class="vein-range type-mono">{{ formatVeinValue(vein.veinType, vein.minTotal) }} – {{ formatVeinValue(vein.veinType, vein.maxTotal) }}</span>
              </div>
              <div class="vein-composition type-mono">
                组 {{ vein.minGroup }}–{{ vein.maxGroup }} · 矿脉 {{ vein.minPatch }}–{{ vein.maxPatch }} · 单矿 {{ vein.minAmount }}–{{ vein.maxAmount }}
              </div>
            </div>
          </div>
        </div>
      </div>
    </template>
    </section>
  </section>
</template>

<style scoped lang="scss">
.detail-empty { display: flex; min-height: 120px; flex-direction: column; align-items: center; justify-content: center; gap: 10px; padding: 16px; color: var(--ds-text-muted); font-size: 13px; text-align: center; }
.detail-panel { display: grid; min-width: 0; min-height: 0; grid-column: span 2; grid-template-columns: subgrid; }
.detail-column { min-width: 0; min-height: 0; overflow: auto; border-top: 1px solid var(--ds-border-default); padding: 10px 4px 0 0; }
.detail-column:focus-visible { outline: 2px solid var(--ds-focus-ring); outline-offset: -2px; }
.column-heading { margin: 0 0 8px; font-size: 14px; font-weight: 600; }
.star-title-row { display: flex; flex-wrap: wrap; align-items: flex-start; justify-content: space-between; gap: 6px 12px; }
.star-name { margin: 0; font-size: 16px; font-weight: 600; overflow-wrap: anywhere; }
.star-subtitle, .planet-subtitle { margin: 3px 0 0; color: var(--ds-text-muted); font-size: 12px; line-height: 1.5; }
.type-tag, .theme-tag { border: 1px solid var(--ds-border-default); border-radius: 2px; padding: 1px 6px; color: var(--ds-text-secondary); font-size: 11px; white-space: nowrap; }
.metric-grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(min(112px, 100%), 1fr)); gap: 8px 12px; margin: 10px 0 0; }
.metric-grid > div { min-width: 0; }
.metric-grid dt { margin-bottom: 2px; color: var(--ds-text-muted); font-size: 11px; }
.metric-grid dd { margin: 0; overflow: hidden; color: var(--ds-text-primary); font-size: 12px; text-overflow: ellipsis; white-space: nowrap; }
.position-line { margin-top: 8px; color: var(--ds-text-muted); font-size: 11px; overflow-wrap: anywhere; }
.planet-tabs { display: flex; flex-wrap: wrap; gap: 4px; margin: 10px 0 12px; }
.planet-tab { display: inline-flex; align-items: center; gap: 5px; border: 1px solid var(--ds-border-subtle); border-radius: 2px; padding: 4px 8px; background: transparent; color: var(--ds-text-secondary); font-size: 12px; cursor: pointer; transition: background-color 120ms, border-color 120ms, color 120ms; }
.planet-tab:hover { background: var(--ds-hover-bg); color: var(--ds-text-primary); }
.planet-tab:focus-visible { outline: 2px solid var(--ds-focus-ring); outline-offset: 1px; }
.planet-tab.is-selected { border-color: var(--ds-border-strong); background: var(--ds-active-bg); color: var(--ds-text-primary); }
.planet-index { color: var(--ds-text-muted); font-size: 10px; }
.moon-tag { border-radius: 2px; padding: 0 3px; background: var(--ds-hover-bg); color: var(--ds-text-muted); font-size: 10px; }
.planet-heading { display: flex; flex-wrap: wrap; align-items: flex-start; justify-content: space-between; gap: 6px 12px; }
h3 { margin: 0; font-size: 14px; font-weight: 600; }
.theme-wind { flex: 0 0 auto; color: var(--ds-text-muted); font-size: 11px; }
.planet-metrics { margin-top: 10px; }
.sub-section { margin-top: 14px; }
h4 { margin: 0 0 6px; color: var(--ds-text-secondary); font-size: 12px; font-weight: 600; }
.gas-list { display: flex; flex-wrap: wrap; gap: 6px; }
.gas-item { display: inline-flex; align-items: center; gap: 5px; border: 1px solid var(--ds-border-subtle); border-radius: 2px; padding: 3px 7px; color: var(--ds-text-secondary); font-size: 11px; }
.gas-item b { color: var(--ds-text-primary); font-weight: 500; }
.vein-list { display: flex; flex-direction: column; gap: 2px; }
.vein-row { border-bottom: 1px solid var(--ds-border-subtle); padding: 6px 0; }
.vein-main { display: flex; flex-wrap: wrap; align-items: baseline; gap: 2px 8px; font-size: 12px; }
.vein-name { color: var(--ds-text-secondary); }
.vein-total { color: var(--ds-text-primary); }
.vein-range { color: var(--ds-text-muted); font-size: 10px; }
.vein-composition { margin-top: 3px; color: var(--ds-text-muted); font-size: 10px; }
.planet-empty { display: flex; align-items: center; gap: 6px; padding: 12px 0; color: var(--ds-text-muted); font-size: 12px; }
.type-mono { font-family: var(--ds-font-mono); }
@media (max-width: 720px) {
  .detail-panel { grid-column: 1; grid-template-columns: minmax(0, 1fr); gap: 14px; }
}
</style>

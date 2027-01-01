<script setup lang="ts">
import {computed} from 'vue'
import type {PlanetView, StarView} from '../../../types/seed'
import {
  dysonRadiusAU,
  isPlanetInsideDyson,
  isPlanetTidallyLocked,
  planetThemeColor,
  starIndicatorColor,
  themeLabels,
} from '../../../services/dysonSphere/seed-presentation'

// =============== 恒星系比例轨道仪 ===============
// 说明：按真实轨道半径与戴森球最大包络半径（dysonRadius / 40000 AU）绘制矢量轨道图，
//       直观呈现戴森球包络内行星、气态巨星环与环绕母星的卫星层级。
// 边界：只读展示 StarView 投影，点击行星节点向上派发 selectPlanet 事件，不触发重算。
const props = defineProps<{
  star: StarView
  selectedPlanetIndex: number | null
  dark: boolean
}>()

const emit = defineEmits<{
  (event: 'selectPlanet', index: number): void
}>()

const VIEW_WIDTH = 320
const VIEW_HEIGHT = 152
const ORIGIN_X = 36
const ORIGIN_Y = 76
const MIN_ORBIT_PX = 34
const MAX_ORBIT_PX = 264

interface MappedOrbitBody {
  readonly planet: PlanetView
  readonly cx: number
  readonly cy: number
  readonly orbitPx: number
  readonly radiusPx: number
  readonly color: string
  readonly isGas: boolean
  readonly isMoon: boolean
  readonly insideDyson: boolean
  readonly tidalLocked: boolean
  readonly shortName: string
  readonly labelY: number
}

const dysonAU = computed(() => dysonRadiusAU(props.star))

// 对数混合映射：既保留轨道内外顺序与戴森壳相对位置，又避免近轨行星拥挤重叠。
const layout = computed(() => {
  const star = props.star
  const primaries = star.planets
    .filter((planet) => planet.orbitAround === null)
    .slice()
    .sort((a, b) => a.orbitRadius - b.orbitRadius)
  const moonsByHost = new Map<number, PlanetView[]>()
  for (const planet of star.planets) {
    if (planet.orbitAround === null) continue
    const list = moonsByHost.get(planet.orbitAround) ?? []
    list.push(planet)
    moonsByHost.set(planet.orbitAround, list)
  }

  const maxOrbitAU = Math.max(
    dysonAU.value * 1.08,
    ...primaries.map((planet) => planet.orbitRadius),
    0.8,
  )
  const mapAU = (au: number): number => {
    const clamped = Math.max(0, au)
    const norm = Math.log1p(clamped * 2.2) / Math.log1p(maxOrbitAU * 2.2)
    return MIN_ORBIT_PX + norm * (MAX_ORBIT_PX - MIN_ORBIT_PX)
  }

  // 主行星轨道半径防碰撞最小间距，保证密集系统仍可准确点选。
  const primaryOrbits = new Map<number, number>()
  let lastPx = MIN_ORBIT_PX - 20
  for (const planet of primaries) {
    let px = mapAU(planet.orbitRadius)
    if (px - lastPx < 24) px = lastPx + 24
    primaryOrbits.set(planet.index, px)
    lastPx = px
  }
  const overflowScale = lastPx > MAX_ORBIT_PX
    ? (MAX_ORBIT_PX - MIN_ORBIT_PX) / Math.max(1, lastPx - MIN_ORBIT_PX)
    : 1
  if (overflowScale < 1) {
    for (const [index, px] of primaryOrbits.entries()) {
      primaryOrbits.set(index, MIN_ORBIT_PX + (px - MIN_ORBIT_PX) * overflowScale)
    }
  }

  const dysonPx = Math.min(MAX_ORBIT_PX + 8, Math.max(MIN_ORBIT_PX - 6, mapAU(dysonAU.value)))
  const bodies: MappedOrbitBody[] = []
  const primaryCoords = new Map<number, {cx: number; cy: number; radiusPx: number}>()

  primaries.forEach((planet, order) => {
    const orbitPx = primaryOrbits.get(planet.index) ?? MIN_ORBIT_PX
    const isGas = planet.type === 'Gas'
    const radiusPx = isGas ? 8.5 : 5.2
    const yOffset = primaries.length <= 1 ? 0 : (order % 2 === 0 ? -10 : 12)
    const cx = ORIGIN_X + orbitPx
    const cy = ORIGIN_Y + yOffset
    primaryCoords.set(planet.index, {cx, cy, radiusPx})
    bodies.push({
      planet,
      cx,
      cy,
      orbitPx,
      radiusPx,
      color: planetThemeColor(planet.theme.id),
      isGas,
      isMoon: false,
      insideDyson: isPlanetInsideDyson(planet, star),
      tidalLocked: isPlanetTidallyLocked(planet),
      shortName: `#${planet.index + 1}`,
      labelY: yOffset <= 0 ? cy - radiusPx - 7 : cy + radiusPx + 13,
    })
  })

  // 卫星沿宿主行星上下方排布并绘制微型绕行环。
  for (const [hostIndex, moons] of moonsByHost.entries()) {
    const host = primaryCoords.get(hostIndex)
    if (!host) continue
    moons.sort((a, b) => a.orbitIndex - b.orbitIndex)
    moons.forEach((moon, idx) => {
      const sign = host.cy >= ORIGIN_Y ? -1 : 1
      const spreadAngle = (-0.55 + idx * 0.55) + (sign < 0 ? -Math.PI / 2 : Math.PI / 2)
      const dist = host.radiusPx + 15 + idx * 5
      const cx = Math.min(VIEW_WIDTH - 14, Math.max(ORIGIN_X + 22, host.cx + Math.cos(spreadAngle) * dist))
      const cy = Math.min(VIEW_HEIGHT - 16, Math.max(16, host.cy + Math.sin(spreadAngle) * dist))
      bodies.push({
        planet: moon,
        cx,
        cy,
        orbitPx: 0,
        radiusPx: 3.6,
        color: planetThemeColor(moon.theme.id),
        isGas: false,
        isMoon: true,
        insideDyson: isPlanetInsideDyson(moon, star),
        tidalLocked: isPlanetTidallyLocked(moon),
        shortName: `#${moon.index + 1}`,
        labelY: cy + (sign < 0 ? -7 : 12),
      })
    })
  }

  return {dysonPx, bodies, primaryCoords, maxOrbitAU}
})

const starColor = computed(() => starIndicatorColor(props.star, props.dark))
const dysonScalePct = computed(() => Math.min(100, Math.max(4, (dysonAU.value / Math.max(0.01, layout.value.maxOrbitAU)) * 100)))
</script>

<template>
  <!-- ~ 恒星系轨道仪 -->
  <!-- * 说明：按轨道半径与戴森球包络半径绘制交互式行星轨道截面 -->
  <!-- * 交互：点击任意行星或卫星即可切换右侧下方明细，悬停显示星球名称与轨道距 -->
  <!-- * 依赖：StarView、selectedPlanetIndex 与暗/亮主题 -->
  <!-- * 边界：无行星时仍保留恒星与戴森壳参考圆弧 -->
  <div class="orrery-frame" :class="{'is-dark': props.dark}">
    <header class="orrery-header">
      <span>轨道剖面</span>
      <span class="orrery-dyson-legend type-mono">戴森壳 {{ dysonAU.toFixed(2) }} AU</span>
    </header>
    <svg
      class="orrery-svg"
      :viewBox="`0 0 ${VIEW_WIDTH} ${VIEW_HEIGHT}`"
      role="img"
      :aria-label="`${props.star.name} 行星轨道与戴森球包络图`"
    >
      <defs>
        <radialGradient id="ds-orrery-star-glow" cx="50%" cy="50%" r="50%">
          <stop offset="0%" :stop-color="starColor" stop-opacity="0.92" />
          <stop offset="42%" :stop-color="starColor" stop-opacity="0.32" />
          <stop offset="100%" :stop-color="starColor" stop-opacity="0" />
        </radialGradient>
      </defs>

      <!-- 主轴参考线 -->
      <line
        :x1="ORIGIN_X"
        :y1="ORIGIN_Y"
        :x2="VIEW_WIDTH - 10"
        :y2="ORIGIN_Y"
        class="orrery-axis"
      />

      <!-- 戴森球最大包络半径虚线弧（极慢天文仪相位旋转） -->
      <circle
        :cx="ORIGIN_X"
        :cy="ORIGIN_Y"
        :r="layout.dysonPx"
        class="orrery-dyson-ring"
        :style="{transformOrigin: `${ORIGIN_X}px ${ORIGIN_Y}px`}"
      />

      <!-- 主行星公转轨道圆弧 -->
      <circle
        v-for="body in layout.bodies.filter((item) => !item.isMoon)"
        :key="`orbit-${body.planet.index}`"
        :cx="ORIGIN_X"
        :cy="ORIGIN_Y"
        :r="body.orbitPx"
        class="orrery-orbit"
        :class="{'is-selected': props.selectedPlanetIndex === body.planet.index}"
      />

      <!-- 卫星归属连线 -->
      <line
        v-for="body in layout.bodies.filter((item) => item.isMoon && item.planet.orbitAround !== null)"
        :key="`moon-link-${body.planet.index}`"
        :x1="layout.primaryCoords.get(body.planet.orbitAround!)?.cx ?? body.cx"
        :y1="layout.primaryCoords.get(body.planet.orbitAround!)?.cy ?? body.cy"
        :x2="body.cx"
        :y2="body.cy"
        class="orrery-moon-link"
      />

      <!-- 恒星本体 -->
      <circle :cx="ORIGIN_X" :cy="ORIGIN_Y" r="20" fill="url(#ds-orrery-star-glow)" />
      <circle
        :cx="ORIGIN_X"
        :cy="ORIGIN_Y"
        :r="props.star.type === 'BlackHole' ? 6.5 : props.star.type === 'GiantStar' ? 9.5 : 7"
        :fill="props.star.type === 'BlackHole' ? (props.dark ? '#020409' : '#18181a') : starColor"
        :stroke="props.star.type === 'BlackHole' ? starColor : 'none'"
        :stroke-width="props.star.type === 'BlackHole' ? 1.5 : 0"
      />

      <!-- 行星与卫星可点击节点 -->
      <g
        v-for="body in layout.bodies"
        :key="body.planet.index"
        class="orrery-body"
        :class="{'is-selected': props.selectedPlanetIndex === body.planet.index}"
        tabindex="0"
        role="button"
        :aria-label="`选择行星 #${body.planet.index + 1} ${themeLabels[body.planet.theme.id] ?? body.planet.theme.name}`"
        @click="emit('selectPlanet', body.planet.index)"
        @keydown.enter.prevent="emit('selectPlanet', body.planet.index)"
        @keydown.space.prevent="emit('selectPlanet', body.planet.index)"
      >
        <title>
          #{{ body.planet.index + 1 }} {{ themeLabels[body.planet.theme.id] ?? body.planet.theme.name }} · 轨道 {{ body.planet.orbitRadius.toFixed(2) }} AU{{ body.insideDyson ? ' · 戴森球内' : '' }}{{ body.tidalLocked ? ' · 潮汐锁定' : '' }}
        </title>
        <!-- 扩大点击热区 -->
        <circle :cx="body.cx" :cy="body.cy" :r="Math.max(11, body.radiusPx + 5)" fill="transparent" />
        <!-- 戴森球内行星细标记圈 -->
        <circle
          v-if="body.insideDyson"
          :cx="body.cx"
          :cy="body.cy"
          :r="body.radiusPx + 3.2"
          class="orrery-inside-mark"
        />
        <!-- 选中态瞄准外圈 -->
        <circle
          v-if="props.selectedPlanetIndex === body.planet.index"
          :cx="body.cx"
          :cy="body.cy"
          :r="body.radiusPx + 5.6"
          class="orrery-select-ring"
        />
        <!-- 气态行星星环 -->
        <ellipse
          v-if="body.isGas"
          :cx="body.cx"
          :cy="body.cy"
          :rx="body.radiusPx + 5"
          ry="3.1"
          class="orrery-gas-ring"
          :transform="`rotate(-18 ${body.cx} ${body.cy})`"
        />
        <circle :cx="body.cx" :cy="body.cy" :r="body.radiusPx" :fill="body.color" class="orrery-planet-dot" />
        <text
          :x="body.cx"
          :y="body.labelY"
          class="orrery-label type-mono"
          :class="{'is-selected': props.selectedPlanetIndex === body.planet.index}"
          text-anchor="middle"
        >
          {{ body.shortName }}
        </text>
      </g>
    </svg>
    <!-- 底部量化标尺：0 AU / 戴森包络占比 / 最外行星轨 -->
    <footer class="orrery-scale type-mono" aria-hidden="true">
      <span>0 AU</span>
      <div class="scale-track">
        <span class="scale-dyson-fill" :style="{transform: `scaleX(${dysonScalePct / 100})`}" />
      </div>
      <span>{{ layout.maxOrbitAU.toFixed(2) }} AU</span>
    </footer>
  </div>
</template>

<style scoped lang="scss">
.orrery-frame {
  border: 1px solid var(--ds-border-subtle);
  border-radius: 4px;
  background: color-mix(in srgb, var(--ds-bg-shell) 68%, var(--ds-bg-panel));
  overflow: hidden;
}

.orrery-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 5px 9px;
  border-bottom: 1px solid var(--ds-border-subtle);
  color: var(--ds-text-muted);
  font-size: 11px;
}

.orrery-dyson-legend {
  color: var(--ds-warning);
  font-size: 10px;
}

.orrery-svg {
  display: block;
  width: 100%;
  height: 148px;
}

.orrery-axis {
  stroke: var(--ds-border-subtle);
  stroke-width: 1;
}

.orrery-dyson-ring {
  fill: color-mix(in srgb, var(--ds-warning) 5%, transparent);
  stroke: var(--ds-warning);
  stroke-opacity: 0.72;
  stroke-width: 1.1;
  stroke-dasharray: 4 3;
  animation: ds-orrery-phase 56s linear infinite;
}

@keyframes ds-orrery-phase {
  to { transform: rotate(360deg); }
}

.orrery-orbit {
  fill: none;
  stroke: var(--ds-border-default);
  stroke-opacity: 0.55;
  stroke-width: 1;
  transition: stroke 160ms ease, stroke-opacity 160ms ease;

  &.is-selected {
    stroke: var(--ds-brand);
    stroke-opacity: 0.8;
    stroke-width: 1.25;
  }
}

.orrery-moon-link {
  stroke: var(--ds-border-default);
  stroke-dasharray: 2 2;
  stroke-width: 1;
}

.orrery-body {
  cursor: pointer;
  outline: none;

  &:focus-visible .orrery-planet-dot {
    stroke: var(--ds-brand);
    stroke-width: 2;
  }
}

.orrery-planet-dot {
  transition: opacity 150ms ease;
}

.orrery-inside-mark {
  fill: none;
  stroke: var(--ds-warning);
  stroke-opacity: 0.58;
  stroke-width: 1;
}

.orrery-select-ring {
  fill: none;
  stroke: var(--ds-brand);
  stroke-width: 1.35;
  opacity: 1;
  transition: opacity 180ms cubic-bezier(0.23, 1, 0.32, 1);

  @starting-style {
    opacity: 0;
  }
}

.orrery-gas-ring {
  fill: none;
  stroke: var(--ds-text-secondary);
  stroke-opacity: 0.5;
  stroke-width: 1.1;
}

.orrery-label {
  fill: var(--ds-text-muted);
  font-size: 9.5px;
  pointer-events: none;
  transition: fill 140ms ease;

  &.is-selected {
    fill: var(--ds-text-primary);
    font-weight: 600;
  }
}

.orrery-scale {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 4px 9px 5px;
  border-top: 1px solid var(--ds-border-subtle);
  color: var(--ds-text-muted);
  font-size: 9.5px;
}

.scale-track {
  position: relative;
  flex: 1;
  height: 2px;
  border-radius: 1px;
  background: var(--ds-border-subtle);
  overflow: hidden;
}

.scale-dyson-fill {
  display: block;
  width: 100%;
  height: 100%;
  background: var(--ds-warning);
  opacity: 0.72;
  transform-origin: left center;
  transition: transform 220ms cubic-bezier(0.23, 1, 0.32, 1);
}

.ds-page-animations-off .orrery-dyson-ring {
  animation: none;
}

@media (prefers-reduced-motion: reduce) {
  .orrery-dyson-ring {
    animation: none;
  }
  .scale-dyson-fill {
    transition: none;
  }
}
</style>

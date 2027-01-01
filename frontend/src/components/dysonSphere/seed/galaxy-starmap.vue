<script setup lang="ts">
// 文件职责：承接地图种子页面的星系快照和显示选项，并将三维场景接入 Vue 生命周期。
// 使用：页面通过 selectStar、hoverStar 获取选择与悬停，调用 resetView、focusStar 控制镜头。
// 边界：不触发种子计算或写入页面筛选，缓存页离开时暂停，组件卸载时释放全部图层。

import {ArrowLeft} from '@lucide/vue'
import {onActivated, onBeforeUnmount, onDeactivated, onMounted, ref, shallowRef, watch} from 'vue'
import BodyWheel from './starmap/body-wheel.vue'
import type {BodyInfo} from './starmap/planetary-system'
import {StarmapScene} from './starmap/scene'
import type {StarmapExpose, StarmapHoverInfo, StarmapProps} from './starmap/types'

// =============== 星图公共契约 ===============
// 说明：矿脉反查集合可省略，空星系只展示环境背景。
const props = withDefaults(defineProps<StarmapProps>(), {
  resourceHighlightSet: () => new Set<number>(),
})
const emit = defineEmits<{
  (event: 'selectStar', index: number): void
  (event: 'selectPlanet', starIndex: number, planetIndex: number): void
  (event: 'inspectSystem', starIndex: number | null): void
  (event: 'hoverStar', info: StarmapHoverInfo | null): void
  (event: 'toggleLabels'): void
  (event: 'toggleLinks'): void
}>()

const host = ref<HTMLDivElement | null>(null)
const canvas = ref<HTMLCanvasElement | null>(null)
const fallback = ref<HTMLCanvasElement | null>(null)
const labels = ref<SVGSVGElement | null>(null)
const wheel = ref<HTMLDivElement | null>(null)
const body = shallowRef<BodyInfo | null>(null)
const inspected = ref<number | null>(props.inspectedStarIndex ?? null)
let scene: StarmapScene | undefined

function resetView(): void {
  scene?.resetView()
}

function focusStar(index: number): void {
  scene?.focusStar(index)
}

function enterSystemView(index: number): void {
  scene?.enterSystemView(index)
}

function exitSystemView(): void {
  scene?.exitSystemView()
}

function focusPlanet(starIndex: number, planetIndex: number): void {
  scene?.focusPlanet(starIndex, planetIndex)
}

defineExpose<StarmapExpose>({resetView, focusStar, enterSystemView, exitSystemView, focusPlanet})

// =============== 场景生命周期 ===============
// 说明：星系是不可变快照，只观察引用。集合与安全区支持原位更新，避免递归遍历所有行星、矿脉。
watch(() => [
  props.galaxy, props.selectedStarIndex, props.selectedPlanetIndex, props.highlightOnly, props.showLinks, props.showLabels,
  props.scanning, props.loading, props.theme, props.reducedMotion,
  ...props.matchedSet, ...props.resourceHighlightSet,
  props.insets.left, props.insets.right, props.insets.top, props.insets.bottom,
], () => scene?.invalidate(), {flush: 'post'})

watch(() => props.inspectedStarIndex, index => {
  inspected.value = index ?? null
  scene?.syncInspection(inspected.value)
})
watch(() => [props.selectedStarIndex, props.selectedPlanetIndex], ([star, planet]) => {
  const menu = body.value
  if (menu && (menu.star.index !== (inspected.value ?? star) || (menu.planet && menu.planet.index !== planet))) scene?.closeWheel()
})

onMounted(() => {
  if (!host.value || !canvas.value || !fallback.value || !labels.value || !wheel.value) return
  scene = new StarmapScene(
    {host: host.value, canvas: canvas.value, fallback: fallback.value, labels: labels.value, wheel: wheel.value},
    props, {
      selectStar: index => emit('selectStar', index),
      selectPlanet: (starIndex, planetIndex) => emit('selectPlanet', starIndex, planetIndex),
      hover: info => emit('hoverStar', body.value ? null : info),
      inspect: index => {
        inspected.value = index
        emit('inspectSystem', index)
      },
      wheel: info => {
        body.value = info
        if (info) emit('hoverStar', null)
      },
    },
  )
})
onActivated(() => scene?.setActive(true))
onDeactivated(() => scene?.setActive(false))
onBeforeUnmount(() => {
  scene?.dispose()
  scene = undefined
})
</script>

<template>
  <!-- ~ 三维星系与屏幕标注 -->
  <!-- * 说明：全幅星图容器同时承载天体、测绘线、目标标记和名称。 -->
  <!-- * 交互：左键旋转，右键或 Shift 加左键平移，滚轮缩放，双击恒星聚焦或空白复位。 -->
  <!-- * 依赖：星系投影、过滤命中集合、主题、动效设置和页面安全区。 -->
  <!-- * 边界：指针只由容器接收，WebGL 不可用或恢复期间使用独立二维画布。 -->
  <div class="galaxy-starmap" :class="{'is-light': theme === 'light'}">
    <div ref="host" class="map-surface" role="img"
         aria-label="三维星图，拖动旋转，右键拖动平移，滚轮缩放，单击展开轮盘，双击查看天体或双击空白复位">
      <canvas ref="canvas" aria-hidden="true" />
      <canvas ref="fallback" hidden aria-hidden="true" />
      <svg ref="labels" class="map-overlay" aria-hidden="true" />
    </div>

    <!-- ~ 天体操作与返回 -->
    <!-- * 说明：操作层独立于捕获拖拽的画布，轮盘跟随天体中心。 -->
    <!-- * 交互：查看天体、切换标签或方位指示，可通过返回按钮或 Esc 退出近景。 -->
    <!-- * 依赖：轮盘快照、单恒星系索引和 HUD 安全区。 -->
    <!-- * 边界：无目标时不展开菜单，图层移出视口时由场景隐藏。 -->
    <div ref="wheel" class="wheel-anchor" hidden>
      <BodyWheel v-if="body" :body="body" :show-labels="showLabels" :show-links="showLinks"
                 @view="scene?.viewWheel()" @toggle-labels="emit('toggleLabels')" @toggle-links="emit('toggleLinks')" />
    </div>
    <button v-if="inspected !== null && galaxy" type="button" class="return-cluster"
            :style="{left: (insets.left + 14) + 'px', top: (insets.top + 12) + 'px'}"
            title="返回星团全景（Esc）" @click="exitSystemView">
      <ArrowLeft :size="15" /> 返回星团全景
    </button>
  </div>
</template>

<style scoped lang="scss">
.galaxy-starmap {
  --map-paper: #020408;
  --wheel-fill: rgba(21, 49, 56, .9);
  --wheel-card: rgba(12, 38, 43, .94);
  --wheel-edge: #528590;
  --wheel-icon: #b2e8f1;
  --wheel-caption: #f0f5f7;
  --wheel-ink: #c6dadd;
  --wheel-hot: #75d2e9;
  --wheel-hot-ink: #073541;
  --wheel-shadow: rgba(0, 0, 0, .44);
  --map-faint: #7899b8;
  --map-link: #8eb4d7;
  --map-label: #bfd0e2;
  --map-accent: #83d8ff;
  --map-home: #ffcf7c;
  --map-match: #3ee0b0;
  --map-resource: #dda4ff;
  position: absolute;
  inset: 0;
  z-index: 0;
  overflow: hidden;
  isolation: isolate;
  touch-action: none;
  user-select: none;
  background: var(--map-paper);
  cursor: grab;

  &.is-light {
    --map-paper: #ebebeb;
    --wheel-fill: rgba(207, 226, 226, .95);
    --wheel-card: rgba(239, 246, 245, .97);
    --wheel-edge: #5b888e;
    --wheel-icon: #194f5c;
    --wheel-caption: #102c31;
    --wheel-ink: #244950;
    --wheel-hot: #1a6472;
    --wheel-hot-ink: #f4f9fa;
    --wheel-shadow: rgba(15, 34, 37, .17);
    --map-faint: #67707b;
    --map-link: #475e71;
    --map-label: #344151;
    --map-accent: #0c5c80;
    --map-home: #8a5514;
    --map-match: #0e9f8e;
    --map-resource: #9354ae;
  }

  .map-surface { position: absolute; inset: 0; }
  .wheel-anchor { position: absolute; left: 0; top: 0; pointer-events: none; }

  .wheel-anchor.is-tight :deep(.hint) { display: none; }
  .wheel-anchor.is-flipped :deep(.readout) { left: auto; right: 57px; }
  .wheel-anchor.is-stacked :deep(.readout) {
    top: 58px;
    left: var(--readout-x);
    max-width: var(--readout-width);
    min-width: min(141px, var(--readout-width));
  }
  .wheel-anchor.is-raised :deep(.readout) { top: auto; bottom: 58px; }

  .return-cluster {
    position: absolute;
    display: flex;
    align-items: center;
    gap: 6px;
    padding: 6px 10px;
    border: 1px solid var(--wheel-edge);
    border-radius: 2px;
    color: var(--wheel-caption);
    background: var(--wheel-card);
    font: 400 12px var(--ds-font-ui);
    cursor: pointer;

    &:hover, &:focus-visible { color: var(--wheel-hot-ink); background: var(--wheel-hot); }
  }

  canvas, .map-overlay {
    position: absolute;
    inset: 0;
    width: 100%;
    height: 100%;
    pointer-events: none;
  }

  canvas[hidden] { display: none; }
}

.map-overlay {
  // SVG 路径与文字由投影器直接维护，避免把每帧坐标写回 Vue 响应系统。
  :deep(.map-lines) {
    fill: none;
    stroke-width: 1;
    stroke-linejoin: round;

    .routes { stroke: var(--map-link); stroke-opacity: .21; stroke-width: .78; }
    .vector { stroke: var(--map-accent); stroke-opacity: .92; stroke-dasharray: 5 3; }
    .drops { stroke: var(--map-accent); stroke-opacity: .62; stroke-dasharray: 2 3; }
    .feet { stroke: var(--map-accent); stroke-opacity: .72; }
    .birth { stroke: var(--map-home); stroke-width: 1.95; }
    .bearing { fill: var(--map-home); }
    .planet-target { stroke: var(--map-accent); stroke-width: 1; }
    .matched { stroke: var(--map-match); stroke-width: 1.25; }
    .resource { stroke: var(--map-resource); stroke-width: 1.45; stroke-dasharray: 5 2; }
    .hover { stroke: var(--map-label); stroke-opacity: .9; stroke-dasharray: 2 3; }
    .target { stroke: var(--map-accent); stroke-width: 1.3; }
    .reticle { stroke-dasharray: 17 4 5 4; }
    .leaders { stroke: var(--map-faint); stroke-opacity: .67; stroke-width: .86; }
  }

  :deep(text) {
    fill: var(--map-label);
    font: 500 12px var(--ds-font-display);
    letter-spacing: 0;
    paint-order: stroke;
    stroke: var(--map-paper);
    stroke-opacity: .88;
    stroke-width: 3px;
    stroke-linejoin: round;

    &.home { fill: var(--map-home); }
    &.hit { fill: var(--map-match); }
    &.active, &.measure { fill: var(--map-accent); }
    &.measure { text-anchor: middle; font-variant-numeric: tabular-nums; }
    &.scale { fill: var(--map-faint); opacity: .76; font-size: 10px; }
  }
}
</style>

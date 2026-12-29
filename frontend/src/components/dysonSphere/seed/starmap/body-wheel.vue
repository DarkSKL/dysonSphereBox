<script setup lang="ts">
// 文件职责：在选中目标的投影中心显示三扇区操作和天体信息。
// 使用：由星图容器定位，按钮向上派发查看、标注、方位操作。
// 边界：轮盘本身不改页面状态，透明中心和读数面板透传指针，保留双击与拖拽。

import {MoveUpRight, Pin, Search} from '@lucide/vue'
import {computed} from 'vue'
import {describeStarType, starDistanceToBirth, themeLabels} from '../../../../services/dysonSphere/seed-presentation'
import type {BodyInfo} from './planetary-system'

const props = defineProps<{body: BodyInfo; showLabels: boolean; showLinks: boolean}>()
const emit = defineEmits<{(event: 'view'): void; (event: 'toggleLabels'): void; (event: 'toggleLinks'): void}>()

// =============== 目标读数 ===============
// 说明：恒星距离沿用母星光年口径，行星另列轨道半径，卫星使用绕宿主的半径。
const title = computed(() => {
  const {star, planet} = props.body
  return planet ? star.name + ' - ' + (planet.index + 1) + ' 号星' : star.name
})
const type = computed(() => {
  const {star, planet} = props.body
  if (!planet) return star.type === 'MainSeqStar' ? star.spectr + ' 型恒星' : describeStarType(star.type, star.spectr)
  const kind = planet.orbitAround !== null ? '卫星' : planet.type === 'Gas' ? '气态巨星' : '行星'
  return kind + ' ' + (themeLabels[planet.theme.id] ?? planet.theme.name)
})
</script>

<template>
  <!-- ~ 天体轮盘 -->
  <!-- * 说明：三个独立扇区围绕目标，右下角保留名称、天体类型和距离。 -->
  <!-- * 交互：扇区可点击或用键盘触发，工具栏开关的状态由父页面提供。 -->
  <!-- * 依赖：选中的天体快照及标注、航路开关。 -->
  <!-- * 边界：靠近 HUD 时省略外侧提示，按钮仍有可访问名称和原生提示。 -->
  <div class="body-wheel" role="group" :aria-label="title + '操作'">
    <span class="lock-ring" aria-hidden="true" />
    <button class="sector inspect" type="button" title="查看天体" aria-label="查看天体" @click="emit('view')">
      <Search :size="16" :stroke-width="3" />
    </button>
    <button class="sector label" type="button" title="显示或隐藏标签" aria-label="显示或隐藏标签"
            :aria-pressed="showLabels" @click="emit('toggleLabels')">
      <Pin :size="15" :stroke-width="2.3" fill="currentColor" />
    </button>
    <button class="sector direction" type="button" title="方位指示" aria-label="方位指示"
            :aria-pressed="showLinks" @click="emit('toggleLinks')">
      <MoveUpRight :size="17" :stroke-width="3.4" />
    </button>
    <span aria-hidden="true" class="hint inspect-hint">查看天体</span>
    <span aria-hidden="true" class="hint label-hint">自动显示/隐藏标签</span>
    <span aria-hidden="true" class="hint direction-hint">方位指示</span>
    <div class="readout">
      <strong>{{ title }}</strong>
      <span>{{ type }}</span>
      <span>距离 {{ starDistanceToBirth(body.star).toFixed(2) }} 光年</span>
      <span v-if="body.planet">轨道 {{ body.planet.orbitRadius.toFixed(3) }} AU</span>
    </div>
  </div>
</template>

<style scoped lang="scss">
.body-wheel {
  position: relative;
  width: 0;
  height: 0;
  color: var(--wheel-ink);
  text-shadow: 0 1px 3px var(--map-paper), 0 0 5px var(--map-paper);
  font: 400 13px/1.34 var(--ds-font-ui);
  white-space: nowrap;
  pointer-events: none;

  &::before, .lock-ring {
    content: '';
    position: absolute;
    left: -20px;
    top: -20px;
    width: 40px;
    height: 40px;
    border-radius: 50%;
    border: 1px dashed var(--wheel-edge);
    opacity: .62;
  }

  .lock-ring {
    inset: -7px auto auto -7px;
    width: 14px;
    height: 14px;
    border: 1.5px solid var(--wheel-icon);
    opacity: .94;
  }
}

// 四分之一圆环使用裁剪后的真实点击区域，中间空心区域仍然可供画布拾取。
.sector {
  position: absolute;
  top: -54px;
  left: -54px;
  display: grid;
  place-items: center;
  width: 54px;
  height: 54px;
  padding: 0;
  border: 0;
  appearance: none;
  clip-path: path('M1 52 A51 51 0 0 1 52 1 L52 29 A23 23 0 0 0 29 52 Z');
  transform-origin: bottom right;
  color: var(--wheel-icon);
  background: radial-gradient(circle at 54px 54px, transparent 23px, var(--wheel-edge) 24px,
    var(--wheel-fill) 25px 50.7px, var(--wheel-edge) 51.6px 54px);
  pointer-events: auto;
  cursor: pointer;

  &:hover, &:focus-visible {
    background: var(--wheel-hot);
    color: var(--wheel-hot-ink);
    outline: none;
  }

  &.label {
    transform: rotate(90deg);
    svg { transform: rotate(-45deg); }
  }

  &.direction {
    transform: rotate(-90deg);
    svg { transform: rotate(90deg); }
  }
}

.hint {
  position: absolute;
  font-size: 12px;
  font-weight: 500;
  color: var(--wheel-caption);
}

.inspect-hint { right: 54px; bottom: 30px; }
.label-hint { left: 50px; bottom: 30px; }
.direction-hint { right: 54px; top: 30px; }

.readout {
  position: absolute;
  top: 7px;
  left: 7px;
  display: grid;
  width: max-content;
  min-width: 141px;
  max-width: 212px;
  box-sizing: border-box;
  padding: 7px 18px 7px 14px;
  background: var(--wheel-card);
  box-shadow: 0 0 12px var(--wheel-shadow);
  text-shadow: none;
  font-variant-numeric: tabular-nums;

  strong {
    white-space: normal;
    overflow-wrap: anywhere;
    font: 600 14px/1.4 var(--ds-font-display);
    color: var(--wheel-caption);
  }

  &::after {
    content: '';
    position: absolute;
    inset: 4px 3px 4px auto;
    width: 5px;
    background: repeating-linear-gradient(18deg, var(--wheel-edge) 0 4px, transparent 4px 7px);
    opacity: .86;
  }
}
</style>

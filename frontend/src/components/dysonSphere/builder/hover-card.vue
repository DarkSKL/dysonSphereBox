<script setup lang="ts">
import {computed} from 'vue'
import {Zap} from '@lucide/vue'
import {useBuilder} from '../../../composables/dysonSphere/useBlueprintBuilder'
import {info, isArm, isBelt, isStation, label, stationCount} from '../../../packages/blueprint-builder/catalog'
import {clamp, world} from '../../../packages/blueprint-builder/planet'
import {meterWatts, nominal, recipeOf} from '../../../packages/blueprint-builder/production'
import {powerGrid} from '../../../packages/blueprint-builder/power'
import {footprint} from '../../../packages/blueprint-builder/render/entities'
import type {Entity} from '../../../packages/blueprint-builder/types'
import ItemIcon from './item-icon.vue'

// =============== 建筑悬停信息 ===============
// 实录 55、77、84、101 和 132 秒。这里只读蓝图配置和已建电网，没有存档里的实时库存。
// 机器等料和分拣器等货时显示待机需求，物流站读当前充电设置，不把满负荷生产功率当作实耗。
const props = defineProps<{node: Entity}>()
const {ui, edit, hud, options, work} = useBuilder()
const slots = computed(() =>
  isStation(props.node)
    ? Array.from({length: stationCount(props.node.item)}, (_, i) => props.node.params[i * 6] || 0)
    : [],
)
const product = computed(() =>
  isBelt(props.node)
    ? props.node.params[0]
    : isArm(props.node)
      ? props.node.filter
      : recipeOf(props.node)?.outputs[0]?.id,
)
const meter = computed(() => {
  void ui.revision
  const n = props.node
  const demand = isStation(n) ? nominal(n) : info(n.item).idle || nominal(n)
  if (!demand) return
  const {coverage} = powerGrid(work.value).reading(n)
  return {supply: demand * coverage, demand, offline: coverage < 1}
})
const position = computed(() => {
  void hud.camera
  const n = props.node
  const rig = edit.value?.rig
  const p = rig?.screen(world(n, isBelt(n) ? 0.17 : isArm(n) ? 0.41 : footprint(n).y))
  const x = (p?.visible ? p.x : (hud.pointer?.x ?? 0)) / ui.scale
  const y = (p?.visible ? p.y : (hud.pointer?.y ?? 0)) / ui.scale
  const w = slots.value.length ? 192 : options.tips ? 156 : 122
  const h = (slots.value.length ? 99 : 64) + (options.tips ? 34 : 0)
  const dx = isBelt(n) ? 34 : 36
  const left = x + dx + w > ui.width - 10 ? x - dx - w : x + dx
  return {
    left: clamp(left, 6, ui.width - w - 8) + 'px',
    top: clamp(y - (isBelt(n) ? 16 : isArm(n) ? 14 : 31), 6, ui.height - h - 8) + 'px',
  }
})
</script>

<template>
  <!-- ~ 信息浮层 -->
  <!-- * 交互：不拦截点击。Shift 复制建筑，斜杠切换按键说明 -->
  <div class="hover-card" :style="position" role="tooltip">
    <div class="data" :class="{station: slots.length, compact: !meter && !slots.length}">
      <header>
        <ItemIcon :id="node.item" :size="15" />
        {{ label(node) }}
      </header>
      <div class="facts">
        <div v-if="slots.length" class="cargo">
          <template v-for="(item, i) in slots" :key="i">
            <ItemIcon v-if="item" :id="item" :size="26" />
            <i v-else aria-label="空栏位"></i>
          </template>
        </div>
        <div v-else class="product"><ItemIcon v-if="product" :id="product" :size="28" /></div>
        <div v-if="meter" class="watts" :class="{offline: meter.offline}">
          <span><Zap :size="13" fill="currentColor" /></span>
          <div>
            {{ meterWatts(meter.supply) }}
            <br />
            {{ meterWatts(meter.demand) }}
          </div>
        </div>
      </div>
    </div>
    <div v-if="options.tips" class="keys">
      <div>[ SHIFT + 鼠标左键 ]　复制此建筑</div>
      <div>[ / ? ]　隐藏 / 显示按键提示</div>
    </div>
  </div>
</template>

<style scoped lang="scss">
.hover-card {
  position: absolute;
  z-index: 4;
  pointer-events: none;
  color: #fff;
  font-size: 10px;
  line-height: 1.24;
  font-weight: 700;
  text-shadow: 0 1px 2px #000;
  animation: preview 0.07s 0.14s both;
}
@keyframes preview {
  from {
    opacity: 0;
  }
  to {
    opacity: 1;
  }
}
.data {
  width: max-content;
  min-width: 121px;
  background: rgb(8 9 18 / 0.72);
  box-shadow: 0 2px 9px #03020c61;
  backdrop-filter: blur(6px);
  &.station {
    min-width: 191px;
  }
  &.compact {
    min-width: 97px;
  }
  header {
    display: flex;
    align-items: center;
    gap: 2px;
    white-space: nowrap;
    height: 21px;
    padding: 1px 6px 1px 4px;
    background: rgb(7 8 18 / 0.86);
  }
}
.facts {
  display: flex;
  align-items: flex-start;
  min-height: 42px;
  justify-content: space-between;
}
.product {
  display: grid;
  place-items: center;
  width: 42px;
  min-height: 41px;
}
.cargo {
  display: grid;
  grid-template-columns: repeat(3, 34px);
  grid-auto-rows: 34px;
  padding: 3px 4px 5px;
  place-items: center;
  i {
    width: 21px;
    height: 21px;
    position: relative;
    display: block;
    border: 2px solid #fff;
    clip-path: polygon(
      0 0,
      35% 0,
      35% 14%,
      65% 14%,
      65% 0,
      100% 0,
      100% 35%,
      87% 35%,
      87% 65%,
      100% 65%,
      100% 100%,
      65% 100%,
      65% 86%,
      35% 86%,
      35% 100%,
      0 100%,
      0 65%,
      13% 65%,
      13% 35%,
      0 35%
    );
    &::after {
      content: '';
      position: absolute;
      top: 50%;
      left: 50%;
      background: #f1f3fa;
      width: 17px;
      height: 1.5px;
      transform: translate(-50%, -50%) rotate(-45deg);
    }
  }
}
.watts {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin: 8px 5px 0 7px;
  width: 63px;
  gap: 2px;
  text-align: right;
  color: #aaf7ff;
  white-space: nowrap;
  font: 600 10px/1.25 var(--ds-font-display);
  letter-spacing: -0.35px;
  text-shadow: 0 0 4px #70dff077;
  span {
    border: 1.6px solid currentColor;
    width: 24px;
    height: 24px;
    flex: none;
    border-radius: 50%;
    display: grid;
    place-items: center;
  }
  &.offline {
    color: #ff8478;
    text-shadow: 0 0 4px #ff514d91;
    span {
      opacity: 0.38;
    }
  }
}
.keys {
  margin-top: 2px;
  white-space: nowrap;
  line-height: 1.34;
  text-shadow:
    0 0 2px #04040f,
    1px 1px 2px #03031a,
    -1px -1px 1px #050519;
}
</style>

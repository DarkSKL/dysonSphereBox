<script setup lang="ts">
import {computed} from 'vue'
import {info} from '../../../packages/blueprint-builder/catalog'
import {
  fuelRate,
  fuelType,
  fuels,
  needsFuel,
  boosted,
  toggleBoost,
} from '../../../packages/blueprint-builder/generation'
import {capacity, fmt, meterWatts, watts} from '../../../packages/blueprint-builder/production'
import {powerGrid} from '../../../packages/blueprint-builder/power'
import type {Entity} from '../../../packages/blueprint-builder/types'
import {useBuilder} from '../../../composables/dysonSphere/useBlueprintBuilder'
import ItemIcon from './item-icon.vue'
import AlarmToggle from './alarm-toggle.vue'

// =============== 电网信息与燃料 ===============
// 本机图纸可求解发电上限、总需求及当前规划负荷，无法读取存档的剩余燃料和蓄电池瞬时电量。
const props = defineProps<{node: Entity}>()
const {work, ui, picker, plan, command, update} = useBuilder()
const details = computed(() => info(props.node.item))
const kind = computed(() => fuelType(props.node.item))
const fuel = computed(() => props.node.plan?.fuel)
const amount = computed(() => capacity(props.node))
const electric = computed(() => {
  void ui.revision
  return powerGrid(work.value).reading(props.node)
})
const stack = computed(() => (fuel.value ? info(fuel.value).properties['堆叠上限'] : 0))
const fuelHelp = computed(() => {
  if (!fuel.value) return '选择' + kind.value + '燃料'
  const rate = fuelRate(props.node, amount.value.supply * electric.value.load)
  const duration = rate && stack.value ? '，约可发电 ' + fmt(stack.value / rate, 1) + ' 分钟' : ''
  const batch = stack.value ? '　按图鉴一组 ' + stack.value + ' 个试算' : ''
  return info(fuel.value).name + batch + '　当前负荷消耗 ' + fmt(rate, 3) + ' / 分钟' + duration + '　右键取下'
})
const battery = computed(() => props.node.item === 2206 || props.node.item === 2207)
function selectFuel() {
  const n = props.node
  picker.value = {
    title: '选择燃料',
    mode: 'material',
    value: fuel.value,
    items: fuels(n.item),
    clear: true,
    choose: (id) => plan(n, {fuel: id, power: undefined}),
  }
}
</script>
<template>
  <!-- ~ 发电与电网负荷 -->
  <!-- * 交互：点击燃料或从并排清单放入合适的物品，右键取下。功率根据本电网需求分摊 -->
  <div class="power-head">
    <button
      v-if="node.item === 2210"
      class="power-boost"
      :aria-pressed="boosted(node)"
      title="沙盒百倍发电。燃料消耗随发电量提高，开关写入蓝图"
      @click="update(node, toggleBoost(node), '切换百倍发电')"
    >
      百倍发电
      <i></i>
    </button>
    <div class="side">
      <div class="circle" :class="{offline: !electric.supply}">
        <svg width="16" height="30" viewBox="0 0 16 30" fill="currentColor" aria-hidden="true">
          <path d="M6 1h7L9 10l6-2-12 21 4-15-6 2z" />
        </svg>
      </div>
      <span>电网负荷 {{ fmt(100 * electric.load, 0) }}%</span>
    </div>
    <div class="power-arrows" :title="'本机额定功率 ' + watts(amount.supply || amount.draw)">
      <b>{{ meterWatts(amount.supply ? amount.supply * electric.load : amount.draw * electric.coverage) }}</b>
      <div aria-hidden="true"><i v-for="i in 3" :key="i"></i></div>
    </div>
    <div v-if="kind" class="side fuel">
      <button
        class="circle"
        aria-label="选择燃料"
        :data-bp-item="fuel || undefined"
        :title="fuelHelp"
        @click="selectFuel"
        @contextmenu.prevent.stop="plan(node, {fuel: 0, power: undefined})"
      >
        <ItemIcon v-if="fuel" :id="fuel" :size="38" />
        <b v-if="stack" class="fuel-count" :aria-label="'按一组 ' + stack + ' 个试算'">{{ stack }}</b>
      </button>
      <span>
        {{
          needsFuel(node) ? '需要燃料' : fuel ? '转化率 ' + (details.properties['能量转化率'] ?? 100) + '%' : '额定发电'
        }}
      </span>
    </div>
    <div v-else class="side">
      <ItemIcon :id="node.item" :size="43" />
      <span v-if="details.radius">供电半径 {{ fmt(details.radius) }} m</span>
      <span v-else-if="battery">蓄电量 {{ fmt(details.properties['蓄电量'] / 1e6) }} MJ</span>
      <span v-else>发电性能 {{ meterWatts(amount.supply) }}</span>
    </div>
  </div>
  <div class="alarm-line">
    <template v-if="battery">
      <button
        v-for="(text, i) in ['待机', '充电', '放电']"
        :key="i"
        :class="{on: (node.plan?.battery ?? 0) === i}"
        @click="plan(node, {battery: i as 0 | 1 | 2})"
      >
        {{ text }}
      </button>
    </template>
    <AlarmToggle v-else :node="node" />
  </div>
  <!-- ~ 电网信息 -->
  <!-- * 说明：按供电网络编号计算，图纸里的独立电网互不借电。供电率与负荷按同一组求解值显示 -->
  <div class="info">
    <div class="rows">
      <button class="heading" title="打开生产统计" @click="command('stats')">电网信息</button>
      <b>电网 #{{ electric.id }}</b>
      <div
        class="generation"
        :title="
          electric.performance === electric.supply
            ? '本电网发电性能'
            : '空载显示基础性能　带载规划 ' + meterWatts(electric.supply)
        "
      >
        <span>发电性能</span>
        {{ meterWatts(electric.performance) }}
      </div>
      <div>
        <span>耗电需求</span>
        {{ meterWatts(electric.draw) }}
      </div>
      <div title="蓝图规划中可同时满足的发电和用电负荷">
        <span>实际发电</span>
        {{ meterWatts(electric.actual) }}
      </div>
      <div v-if="electric.group?.discharge" class="storage">
        <span>蓄电池放电</span>
        {{ meterWatts(electric.group.discharge * electric.load) }}
      </div>
      <div v-else class="storage">
        <span>蓄电池充电</span>
        {{ meterWatts((electric.group?.charge ?? 0) * electric.coverage) }}
      </div>
      <div title="按图纸中的满蓄电器统计">
        <span>总蓄电量</span>
        {{ electric.group?.stored ? fmt(electric.group.stored / 1e6) + ' MJ' : '0 J' }}
      </div>
    </div>
    <div class="chart">
      <div class="meter" :style="{'--pct': electric.coverage * 100 + '%'}">
        <strong>{{ fmt(100 * electric.coverage, 0) }}%</strong>
        供电率
      </div>
      <div class="legend">
        <span>发电性能</span>
        <span>耗电需求</span>
        <span>放电</span>
        <span>充电</span>
      </div>
    </div>
  </div>
</template>
<style scoped lang="scss">
.power-head {
  position: relative;
  display: flex;
  align-items: center;
  justify-content: center;
  height: 90px;
  padding-top: 8px;
  font-size: 10.5px;
  font-weight: 600;
}
.power-boost {
  position: absolute;
  z-index: 1;
  top: 0;
  right: 6px;
  display: flex;
  align-items: center;
  gap: 6px;
  color: white;
  font-size: 10px;
  i {
    width: 28px;
    height: 11px;
    border-radius: 8px;
    background: rgb(255 255 255 / 0.38);
    display: flex;
    &::after {
      content: '';
      width: 12px;
      height: 12px;
      border-radius: 50%;
      background: white;
    }
  }
  &[aria-pressed='true'] i {
    background: #53afc5;
    justify-content: flex-end;
  }
}
.side {
  display: grid;
  place-items: center;
  gap: 7px;
  width: 83px;
  &:not(.fuel) {
    transform: translateX(5px);
  }
  span {
    white-space: nowrap;
  }
}
.circle {
  width: 46px;
  height: 46px;
  border-radius: 50%;
  background: rgb(0 6 17 / 0.43);
  display: grid;
  place-items: center;
  &.offline {
    box-shadow:
      inset 0 0 0 1.7px #b4faff,
      13px 19px 24px rgb(255 45 8 / 0.64);
  }
}
.fuel {
  span {
    color: #ffcc96;
    font-size: 10px;
  }
  transform: translateX(-4px);
  button {
    position: relative;
  }
  .bp-item {
    scale: 0.8;
  }
  .fuel-count {
    position: absolute;
    bottom: -2px;
    right: 0;
    color: #a9fbff;
    font: 700 9px/1 var(--ds-font-display);
    text-shadow:
      0 0 4px #32eaff,
      0 1px 2px #03131d;
  }
  button:hover {
    box-shadow: inset 0 0 0 1px #97faff;
  }
}
.power-arrows {
  display: grid;
  place-items: center;
  gap: 3px;
  width: 60px;
  transform: translateX(3px);
  font: 650 11.5px var(--ds-font-display);
  color: #ffd59f;
  margin-top: -21px;
  div {
    display: flex;
    gap: 1px;
    transform: translateX(-3px);
  }
  i {
    width: 6px;
    height: 8px;
    background: #ad866d;
    clip-path: polygon(0 50%, 100% 0, 100% 100%);
  }
}
.alarm-line {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  height: 21px;
  font-size: 12px;
  &::before,
  &::after {
    content: '';
    flex: 1;
    height: 1px;
    background: rgb(216 242 255 / 0.09);
  }
  .on {
    color: #b0fcff;
    text-decoration: underline;
  }
}
.info {
  display: grid;
  grid-template-columns: minmax(0, 120px) 1fr;
  gap: 42px;
  padding-top: 7px;
  line-height: 15px;
  font-size: 10.5px;
  font-weight: 600;
  .rows {
    display: flex;
    flex-direction: column;
    .heading {
      text-align: left;
      font: 700 12px/18px var(--ds-font-ui);
    }
    button:hover {
      color: #b2faff;
    }
    b {
      margin: 3px 0 7px 4px;
    }
    div {
      display: flex;
      justify-content: space-between;
      padding-left: 4px;
      font-variant-numeric: tabular-nums;
    }
    span {
      color: #c9d0da;
    }
    .storage {
      margin-top: 7px;
    }
  }
  .chart {
    display: grid;
    justify-items: center;
    align-content: start;
  }
}
.meter {
  position: relative;
  isolation: isolate;
  height: 80px;
  width: 80px;
  background: rgb(0 7 16 / 0.38);
  border-radius: 50%;
  display: flex;
  flex-direction: column;
  justify-content: center;
  align-items: center;
  margin-block: 5px 10px;
  &::before {
    content: '';
    position: absolute;
    inset: 0;
    border-radius: inherit;
    background: conic-gradient(#b2ffff var(--pct), transparent 0);
    mask: radial-gradient(closest-side, transparent 91%, #fff 93%);
  }
  strong {
    font: 700 14px/16px var(--ds-font-display);
  }
}
.legend {
  display: grid;
  grid-template-columns: auto auto;
  gap: 0 8px;
  font-size: 10px;
  span {
    display: flex;
    gap: 4px;
    align-items: center;
  }
  span::before {
    content: '';
    width: 15px;
    height: 2px;
    background: #b1ffff;
    box-shadow: 0 0 5px rgb(175 239 255 / 0.41);
  }
  span:nth-child(2)::before {
    background: #f6d5ad;
  }
  span:nth-child(3)::before {
    background: #9ca7fe;
  }
  span:nth-child(4)::before {
    background: #f0b8f7;
  }
}
</style>

<script setup lang="ts">
import {computed, ref, watch} from 'vue'
import {LockKeyhole, UnlockKeyhole, Unplug, Zap} from '@lucide/vue'
import {useBlueprintPort} from '../../../composables/dysonSphere/useBlueprintPort'
import {useBuilder} from '../../../composables/dysonSphere/useBlueprintBuilder'
import {info} from '../../../packages/blueprint-builder/catalog'
import {logicKeys, logicNames, station} from '../../../packages/blueprint-builder/logistics'
import {chargeRange, stationLimit, stationPorts, type StationPatch} from '../../../packages/blueprint-builder/station'
import {powerGrid} from '../../../packages/blueprint-builder/power'
import {fmt} from '../../../packages/blueprint-builder/production'
import type {Entity, StorageLogic} from '../../../packages/blueprint-builder/types'
import ItemIcon from './item-icon.vue'
import RangeReadout from './range-readout.vue'
import SettingRange from './setting-range.vue'

// =============== 物流站设置 ===============
// 充能、集装和供需逻辑分别写入原生参数。容量拖动时只预览，松手后合并为一次撤销。
const props = defineProps<{node: Entity}>()
const {ui, readings, changeStation, configure, work, locate, applySame, message} = useBuilder()
const st = computed(() => station(props.node))
const settings = computed(() => st.value.settings)
const tech = computed(() => props.node.plan?.pilerLevel ?? 1)
const fixed = computed(() => settings.value.pilerCount > 0)
const range = computed(() => chargeRange(props.node))
const live = computed(() => readings.get(props.node.id))
const star = computed(() => props.node.item === 2104)
const networkStatus = computed(() => {
  void ui.revision
  if (live.value?.powered != null) return live.value.powered ? '电力充足' : '无法充电'
  return powerGrid(work.value).status(props.node)
})
const grid = computed(() => networkStatus.value === '电力充足' || networkStatus.value === '本网缺电')
const mode = computed({
  get: () => ui.stationTab,
  set: (value) => (ui.stationTab = value),
})
const portProps = useBlueprintPort(props.node.id, () => mode.value === 'ports')
const preview = ref<{slot: number; value: number}>()
watch(
  () => props.node,
  () => {
    preview.value = undefined
  },
)
const max = computed(() => stationLimit(props.node))
const energy = computed(() => {
  const joules = live.value?.energy
  if (joules == null) return '— J'
  const level = joules >= 1e9 ? 3 : joules >= 1e6 ? 2 : joules >= 1e3 ? 1 : 0
  return fmt(joules / 1000 ** level, 2) + ' ' + ['J', 'kJ', 'MJ', 'GJ'][level]
})
const ports = computed(() => {
  void ui.revision
  return stationPorts(work.value, props.node)
})
const connected = computed(() => ports.value.filter((p) => p.belt).length)
const used = computed(() => st.value.storage.filter(Boolean).length)
const gauges = computed(() =>
  st.value.storage.map((slot, i) => {
    const data = live.value?.storage?.find((v) => v.slot === i && v.itemId === slot?.itemId)
    const ceiling = Math.max(max.value, slot?.max ?? 0)
    const limit = preview.value?.slot === i ? preview.value.value : (slot?.max ?? 0)
    const count = data?.current
    const transit = data?.transit
    const fraction = (v: number) => Math.max(0, Math.min(1, v / ceiling))
    const start = count ?? 0
    const end = start + (transit ?? 0)
    return {
      limit,
      ceiling,
      count,
      transit,
      available: fraction(Math.min(start, end)),
      inTransit: Math.abs(fraction(end) - fraction(start)),
      percent: fraction(limit) * 100 + '%',
    }
  }),
)
function change(patch: StationPatch) {
  try {
    changeStation(props.node.id, patch)
  } catch (error) {
    message(error instanceof Error ? error.message : '物流站设置有误', true)
  }
}
function material(i: number) {
  configure(props.node, i)
}
function cycle(i: number, logic: StorageLogic, remote = false) {
  const next = logicKeys[(logicKeys.indexOf(logic) + 1) % 3]
  change({storage: [{slot: i, ...(remote ? {remote: next} : {local: next})}]})
}
function number(e: Event) {
  return (e.target as HTMLInputElement).valueAsNumber || 0
}
function commitCapacity(slot: number, value: number) {
  preview.value = undefined
  change({storage: [{slot, max: value}]})
}
function setFilter(slot: number, event: Event) {
  change({ports: [{slot, filter: +(event.target as HTMLSelectElement).value}]})
}
</script>

<template>
  <!-- ~ 储物槽列表 -->
  <!-- * 交互：点击货物更换，右键清空，拖动容量滑条；两组供需开关相互独立 -->
  <div class="station-name">
    {{ star ? '星际站点' : '行星站点' }} #{{ node.id }}
    <button class="bp-right" title="将物品槽、供需与充能设置应用到同型站" @click="applySame(node)">同步同型站</button>
  </div>
  <div class="storage">
    <div
      v-for="(slot, i) in st.storage"
      :key="i + '/' + (slot?.itemId ?? 0)"
      class="lane"
      :class="slot ? [slot.local, star ? 'star-' + slot.remote : ''] : 'empty'"
    >
      <template v-if="slot">
        <button
          class="cargo"
          :title="info(slot.itemId).name + '　右键清空'"
          :aria-label="'更换' + info(slot.itemId).name"
          @click="material(i)"
          @contextmenu.prevent.stop="change({storage: [{slot: i, itemId: 0}]})"
        >
          <ItemIcon :id="slot.itemId" :size="40" />
        </button>
        <button
          class="keep"
          :class="{on: node.params[i * 6 + 4]}"
          title="保持模式"
          :aria-label="info(slot.itemId).name + '保持模式'"
          :aria-pressed="!!node.params[i * 6 + 4]"
          @click="change({storage: [{slot: i, keep: !node.params[i * 6 + 4]}]})"
        >
          <component :is="node.params[i * 6 + 4] ? LockKeyhole : UnlockKeyhole" :size="11" />
        </button>
        <div
          class="values"
          :title="gauges[i].count == null ? '蓝图没有实时库存，横线表示未提供读数' : '来自宿主的实时读数'"
        >
          <div>
            当前<span>{{ gauges[i].count ?? '—' }}</span>
          </div>
          <div>
            在途<span>{{ gauges[i].transit ?? '—' }}</span>
          </div>
          <div>
            上限
            <RangeReadout
              :label="info(slot.itemId).name + '容量'"
              :min="0"
              :max="gauges[i].ceiling"
              :step="100"
              :value="slot.max"
              @change="commitCapacity(i, $event)"
              >{{ gauges[i].limit }}</RangeReadout
            >
          </div>
        </div>
        <div class="capacity" :class="{dragging: preview?.slot === i}" :style="{'--limit': gauges[i].percent}">
          <div class="gauge" aria-hidden="true">
            <i class="allowance"></i>
            <i class="balance" :style="{transform: 'scaleX(' + gauges[i].available + ')'}"></i>
            <i
              class="in-transit"
              :class="{outbound: (gauges[i].transit ?? 0) < 0}"
              :style="{transform: 'translateX(' + gauges[i].available * 100 + '%) scaleX(' + gauges[i].inTransit + ')'}"
            ></i>
          </div>
          <input
            type="range"
            :min="0"
            :max="gauges[i].ceiling"
            :step="100"
            :aria-label="info(slot.itemId).name + '容量'"
            :aria-valuetext="gauges[i].limit + ' / ' + gauges[i].ceiling"
            :value="gauges[i].limit"
            @input="preview = {slot: i, value: number($event)}"
            @pointercancel="preview = undefined"
            @change="commitCapacity(i, number($event))"
          />
          <i class="limit-pin" aria-hidden="true"></i>
          <button
            class="cap-max"
            :aria-label="info(slot.itemId).name + '设为仓容上限'"
            :title="'设为科技仓容上限 ' + max"
            @click="commitCapacity(i, max)"
          >
            MAX
          </button>
        </div>
        <div class="logics">
          <button :class="slot.local" @click="cycle(i, slot.local)">
            本地{{ logicNames[logicKeys.indexOf(slot.local)] }}
          </button>
          <button v-if="star" :class="slot.remote" @click="cycle(i, slot.remote, true)">
            星际{{ logicNames[logicKeys.indexOf(slot.remote)] }}
          </button>
        </div>
      </template>
      <button v-else class="add-slot" :aria-label="'设置空栏位 ' + (i + 1)" @click="material(i)">
        <span class="empty-ring"></span>
        <span class="empty-label">空栏位</span>
      </button>
    </div>
  </div>

  <!-- ~ 站点充能与端口 -->
  <!-- * 说明：离线工程不保存物流站的实时电量，充能上限单独在设置页显示 -->
  <!-- * 交互：端口切换及定位使用正在编辑的图纸，供电只读取所在电网 -->
  <!-- * 依赖：物流站原生参数、端口引用与电网状态 -->
  <!-- * 边界：库存和在途数值在离线图纸中不可用 -->
  <div class="station-power">
    <div class="station-use">
      <div>
        货物栏位
        <b>{{ used }} / {{ st.storage.length }}</b>
      </div>
      <button @click="mode = 'ports'">
        接入端口
        <b>{{ connected }} / 12</b>
      </button>
    </div>
    <Zap :size="18" :class="networkStatus === '电力充足' ? 'bp-cyan' : 'bp-warn'" fill="currentColor" />
    <div
      class="charge"
      :class="{available: grid}"
      :title="
        (live?.energy == null ? '蓝图不含实时蓄电量' : '宿主实时读数') +
        '　最大充能功率 ' +
        fmt(settings.chargePower / 1e6, 1) +
        ' MW'
      "
    >
      <i :style="{transform: 'scaleX(' + (live?.capacity ? (live.energy ?? 0) / live.capacity : 0) + ')'}"></i
      ><span>{{ energy }}</span>
    </div>
    <div
      class="status"
      :class="networkStatus === '电力充足' ? 'bp-cyan' : 'bp-warn'"
      :title="(live?.powered == null ? '工程电网试算　' : '宿主供电状态　') + networkStatus"
    >
      <b>{{ grid ? 'POWER ON' : 'POWER OFF' }}</b>
      <span>{{ networkStatus === '本网缺电' ? '电力不足' : grid ? '电力充足' : '无法充电' }}</span>
    </div>
  </div>
  <div class="bp-tabs station-tabs" :class="{ports: mode === 'ports'}">
    <button :class="{on: mode === 'settings'}" @click="mode = 'settings'">物流站设置</button>
    <button :class="{on: mode === 'ports'}" @click="mode = 'ports'">端口设置</button>
  </div>
  <div v-if="mode === 'settings'" class="logistics">
    <div>
      <SettingRange
        label="最大充能功率"
        :digits="1"
        :value="settings.chargePower / 1e6"
        :min="range.min / 1e6"
        :max="range.max / 1e6"
        :step="range.step / 1e6"
        unit=" MW"
        @change="change({chargePower: Math.round($event * 1e6)})"
      />
      <SettingRange
        label="科技仓容加成"
        :min="0"
        :max="10000"
        :step="500"
        :value="node.plan?.storageBonus ?? 0"
        @change="change({storageBonus: $event})"
      />
      <SettingRange
        label="集装科技上限"
        :min="1"
        :max="4"
        :value="tech"
        title="按目标存档科技试算，只随工程保存"
        @change="change({pilerLevel: $event})"
      />
      <SettingRange
        label="输出货物集装数量"
        :value="fixed ? settings.pilerCount : tech"
        :min="1"
        :max="4"
        :disabled="!fixed"
        title="取消使用科技上限后可指定输出层数"
        @change="change({pilerCount: $event})"
      />
    </div>
    <div class="flags">
      <label v-if="star">
        <input
          type="checkbox"
          :checked="settings.includeOrbitCollector"
          @change="change({includeOrbitCollector: !settings.includeOrbitCollector})"
        />
        轨道采集器
      </label>
      <span v-if="settings.pilerCount > tech" class="bp-warn">按 {{ tech }} 层试算</span>
      <label>
        <input type="checkbox" :checked="!fixed" @change="change({pilerCount: fixed ? 0 : tech})" />
        使用科技上限
      </label>
    </div>
  </div>
  <div v-if="mode === 'ports'" class="port-list">
    <div
      v-for="p in ports"
      :key="p.slot"
      v-bind="portProps(p.slot)"
      :class="{outgoing: p.dir === '输出', incoming: p.dir === '输入'}"
    >
      <span>#{{ p.slot + 1 }}</span>
      <button v-if="p.belt" class="bp-cyan" @click="locate(p.belt, true)">{{ p.dir }}</button>
      <span v-else class="bp-dim">
        <Unplug :size="12" />
        空闲
      </span>
      <select
        v-if="p.dir === '输出'"
        :value="p.filter"
        :aria-label="'端口 ' + (p.slot + 1) + ' 过滤'"
        @change="setFilter(p.slot, $event)"
      >
        <option :value="0">未过滤</option>
        <template v-for="(s, i) in st.storage" :key="i">
          <option v-if="s" :value="i + 1">{{ info(s.itemId).name }}</option>
        </template>
      </select>
    </div>
  </div>
</template>

<style scoped lang="scss">
.station-name {
  display: flex;
  align-items: center;
  height: 22px;
  padding: 0 4px 5px;
  font-size: 11px;
  color: rgb(232 245 255 / 0.73);
  button {
    color: var(--bp-dim);
    &:hover {
      color: var(--bp-cyan);
    }
  }
  @media (hover: hover) {
    &:not(:hover):not(:focus-within) button {
      opacity: 0;
    }
  }
}
.storage {
  display: grid;
  gap: 3px;
}
.lane {
  height: 54px;
  display: grid;
  grid-template-columns: 44px 10px 74px minmax(0, 1fr) 60px;
  gap: 3px;
  padding: 0 12px 0 11px;
  align-items: center;
  border-left: 2px solid rgb(187 224 236 / 0.4);
  background: rgb(0 2 14 / 0.59);
  &.supply {
    border-left-color: #76c8e2;
  }
  &.demand {
    border-left-color: #f9bb66;
  }
  &.empty {
    border-left-color: rgb(235 243 249 / 0.54);
  }
}
.cargo {
  display: grid;
  place-items: center;
  height: 46px;
  &:hover {
    filter: brightness(1.22) drop-shadow(0 0 5px #51d0ed);
  }
}
.keep {
  align-self: start;
  margin-top: 7px;
  color: #96a9b8;
  &.on {
    color: #c5c2b8;
  }
  &:hover {
    color: #ffe3a3;
  }
}
.values {
  font-variant-numeric: tabular-nums;
  font-size: 10px;
  line-height: 1.33;
  font-weight: 600;
  div {
    display: flex;
    justify-content: space-between;
  }
  span,
  output {
    font-family: var(--ds-font-display);
    font-weight: 650;
  }
}
.builder-viewport .capacity {
  position: relative;
  margin: 0 16px 0 3px;
  height: 26px;
  color: #b8c3ca;
  &:is(:hover, :focus-within) {
    color: #fff;
  }
  .gauge {
    position: absolute;
    inset: 0;
    background: rgb(0 0 0 / 0.23);
    outline: 1px solid rgb(199 210 215 / 0.09);
    overflow: hidden;
    i {
      display: block;
      position: absolute;
      inset: 0;
      transform-origin: left center;
      transition: transform 220ms ease-out;
    }
    .allowance {
      width: var(--limit);
      background: rgb(151 145 144 / 0.22);
      border: 1px solid rgb(201 206 210 / 0.07);
      transition: width 130ms;
    }
    .balance {
      background: linear-gradient(#4689a7, #41849b 80%, #58b5ce);
    }
    .in-transit {
      background: repeating-linear-gradient(125deg, #69d0e775 0 4px, #4fbad338 4px 7px);
      &.outbound {
        background: repeating-linear-gradient(125deg, #f4b76a94 0 4px, #bc814f5e 4px 7px);
      }
    }
  }
  .limit-pin {
    position: absolute;
    top: -5px;
    bottom: -5px;
    left: var(--limit);
    transform: translateX(-50%);
    pointer-events: none;
    width: 6px;
    background: currentColor;
    clip-path: polygon(0 0, 100% 0, 50% 10%, 50% 90%, 100% 100%, 0 100%, 50% 90%, 50% 10%);
    transition:
      left 130ms,
      color 90ms;
  }
  &.dragging .limit-pin,
  &.dragging .allowance {
    transition: none;
  }
  input[type='range'] {
    appearance: none;
    position: absolute;
    inset: -4px -3px;
    width: calc(100% + 6px);
    height: 34px;
    cursor: ew-resize;
    background: none;
    border: none;
    padding: 0;
    &::-webkit-slider-thumb {
      appearance: none;
      width: 6px;
      height: 30px;
      background: transparent;
    }
    &::-moz-range-thumb {
      width: 6px;
      height: 30px;
      border: 0;
      background: transparent;
    }
    &::-moz-range-track {
      background: transparent;
    }
    &:focus-visible {
      outline: 1px solid #a2ecf7;
    }
    &:is(:hover, :focus-visible) + .limit-pin {
      clip-path: polygon(0 0, 100% 0, 58% 10%, 58% 90%, 100% 100%, 0 100%, 42% 90%, 42% 10%);
    }
  }
  .cap-max {
    position: absolute;
    top: calc(100% + 4px);
    right: -12px;
    width: 24px;
    height: 10px;
    font: 700 7px/9px var(--ds-font-display);
    &:hover {
      color: var(--bp-cyan);
      text-shadow: 0 0 3px #77e8ff;
    }
  }
}
.logics {
  display: grid;
  gap: 2px;
  button {
    height: 20px;
    line-height: 20px;
    transition:
      background-color 120ms,
      filter 90ms;
    &:active {
      translate: 0 1px;
    }
    font-size: 11px;
    font-weight: 600;
    background: rgb(98 115 124 / 0.8);
    border-radius: 3px;
    clip-path: polygon(5px 0, 100% 0, 100% 100%, 0 100%, 0 5px);
    &.supply {
      background: rgb(71 170 198 / 0.86);
    }
    &.demand {
      background: rgb(202 123 47 / 0.91);
    }
    &:hover {
      filter: brightness(1.23);
    }
  }
}
.add-slot {
  grid-column: 1/-1;
  height: 100%;
  position: relative;
  display: flex;
  align-items: center;
  .empty-ring {
    transition:
      background-color 110ms,
      box-shadow 110ms;
    width: 43px;
    height: 43px;
    border-radius: 50%;
    margin-left: 4px;
    background: rgb(255 255 255 / 0.91);
    border: 2px solid #070b10;
    box-shadow: 0 0 0 1px rgb(225 252 255 / 0.2);
  }
  .empty-label {
    position: absolute;
    left: 56%;
    transform: translateX(-50%);
    font-size: 20px;
    font-weight: 600;
    color: rgb(234 239 255 / 0.27);
  }
  &:hover {
    .empty-ring {
      background: white;
      box-shadow: 0 0 9px #96edff;
    }
    .empty-label {
      color: #f0ffff;
    }
  }
}
.station-power {
  height: 70px;
  display: grid;
  align-items: center;
  grid-template-columns: 148px 18px 1fr 58px;
  gap: 6px;
  padding: 0 4px;
  border-bottom: 1px solid rgb(212 237 244 / 0.12);
}
.station-use {
  font-size: 11px;
  color: #ddedf2;
  line-height: 18px;
  div,
  button {
    width: 107px;
    display: flex;
    justify-content: space-between;
  }
  button:hover {
    color: var(--bp-cyan);
  }
  b {
    font-family: var(--ds-font-display);
    color: var(--bp-cyan);
  }
}
.charge {
  position: relative;
  i {
    position: absolute;
    inset: 0;
    transform-origin: left;
    background: linear-gradient(90deg, #256d91, #357ea3);
    transition: transform 240ms ease-out;
  }
  span {
    position: relative;
    font-variant-numeric: tabular-nums;
  }
  height: 19px;
  line-height: 18px;
  padding-left: 8px;
  background: rgb(1 5 12 / 0.69);
  border: 1px solid rgb(155 185 192 / 0.2);
  font: 650 11px/17px var(--ds-font-display);
  color: var(--bp-warn);
  &.available {
    color: #cef9ff;
  }
}
.status {
  display: flex;
  flex-direction: column;
  align-items: center;
  font-size: 11px;
  line-height: 15px;
  b {
    font: 700 10px var(--ds-font-display);
  }
}
.builder-viewport .station-tabs {
  gap: 0;
  position: relative;
  &::after {
    content: '';
    position: absolute;
    left: 0;
    bottom: 0;
    width: 76px;
    height: 2px;
    background: white;
    transition: transform 140ms ease-out;
    pointer-events: none;
  }
  &.ports::after {
    transform: translateX(76px) scaleX(0.84);
    transform-origin: left;
  }
  height: 28px;
  margin: 0 0 5px;
  align-items: end;
  border-bottom: none;
  button {
    width: 76px;
    &:last-child {
      width: 64px;
    }
    padding: 3px 8px;
    line-height: 18px;
    font-size: 12px;
    border-bottom: 1px solid rgb(255 255 255 / 0.25);
    &.on {
      background: none;
      color: white;
    }
  }
}
.logistics,
.port-list {
  min-height: 97px;
  animation: show-tab 120ms ease-out;
}
@keyframes show-tab {
  from {
    opacity: 0.55;
  }
  to {
    opacity: 1;
  }
}
.logistics {
  display: grid;
  grid-template-columns: 1fr 94px;
  align-items: stretch;
  gap: 12px;
  :deep(.bp-slider) {
    grid-template-columns: 109px minmax(0, 1fr) 54px;
    font-size: 11px;
    min-height: 24px;
    gap: 5px;
  }
  :deep(output) {
    font-size: 11px;
  }
  .flags {
    display: flex;
    flex-direction: column;
    gap: 6px;
    white-space: nowrap;
    font-size: 11px;
    padding: 12px 0 4px;
    label:last-child {
      margin-top: auto;
    }
  }
}
.port-list {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 3px 5px;
  > div {
    display: flex;
    align-items: center;
    gap: 3px;
    background: rgb(2 4 12 / 0.48);
    padding: 2px 4px;
    height: 22px;
    font-size: 10px;
    &[data-highlighted] {
      --accent: #ffe4aa;
      &.incoming {
        --accent: #73efff;
      }
      &.outgoing {
        --accent: #ffcf87;
      }
      background: rgb(44 94 111 / 0.61);
      box-shadow: inset 2px 0 var(--accent);
      span:first-child {
        color: var(--accent);
      }
    }
  }
  span {
    display: flex;
    gap: 4px;
    align-items: center;
  }
  span:first-child {
    width: 20px;
    color: var(--bp-dim);
  }
  select {
    width: 61px;
    flex: 1;
    height: 19px;
    padding: 0;
    font-size: 10px;
  }
}
</style>

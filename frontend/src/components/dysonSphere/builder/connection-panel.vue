<script setup lang="ts">
import {computed} from 'vue'
import {ArrowLeftRight, ChevronDown, Filter, Zap} from '@lucide/vue'
import {useBuilder} from '../../../composables/dysonSphere/useBlueprintBuilder'
import {station} from '../../../packages/blueprint-builder/logistics'
import {info, isBelt, isStation, label} from '../../../packages/blueprint-builder/catalog'
import {beltBudget} from '../../../packages/blueprint-builder/throughput'
import {powerGrid} from '../../../packages/blueprint-builder/power'
import {fmt, throughput, trips} from '../../../packages/blueprint-builder/production'
import type {Entity} from '../../../packages/blueprint-builder/types'
import ItemIcon from './item-icon.vue'
import DisplayMenu from './display-menu.vue'
import PanelFrame from './panel-frame.vue'

// =============== 带段与分拣器小窗 ===============
// 实录 84.87 秒。分拣器窗口靠画面中心右侧，点中右侧设备时改放左边避开连接。
const props = defineProps<{node: Entity}>()
const emit = defineEmits<{expand: []}>()
const {ui, work, configure, update, parameters, reverse, changeStation} = useBuilder()
const belt = computed(() => isBelt(props.node))
const lane = computed(() => {
  void ui.revision
  return beltBudget(work.value, props.node)
})
const filter = computed(() => (belt.value ? props.node.params[0] : props.node.filter))
// 只在出站的第一段显示实际出货口。它和手动标记分开，修改会同步物流站窗口与产能检查。
const outlet = computed(() => {
  void ui.revision
  const input = props.node.input
  if (!belt.value || !input || input.slot < 0 || input.slot >= 12) return
  const host = work.value.nodes.get(input.id)
  if (!host || !isStation(host)) return
  return {host, slot: input.slot, storage: station(host).storage, filter: host.params[193 + 4 * input.slot] || 0}
})
function selectPort(event: Event) {
  const port = outlet.value
  if (!port) return
  const item = Number((event.target as HTMLSelectElement).value)
  changeStation(port.host.id, {ports: [{slot: port.slot, filter: item}]}, '设置输出口过滤')
}
const networkStatus = computed(() => {
  void ui.revision
  return powerGrid(work.value).status(props.node)
})
const net = computed(() => {
  void ui.revision
  return powerGrid(work.value).reading(props.node)
})
const powered = computed(() => networkStatus.value === '电力充足')
const x = computed(() => {
  if (belt.value || ui.width < 650) return ui.anchorX + 244 < ui.width ? ui.anchorX + 34 : ui.anchorX - 232
  const right = ui.width / 2 + 89
  return ui.anchorX > right - 34 && ui.anchorX < right + 232 ? ui.width / 2 - 287 : right
})
const y = computed(() => (belt.value || ui.width < 650 ? ui.anchorY - 69 : ui.height / 2 - 123))
function clear() {
  if (belt.value) parameters(props.node, {0: 0, 1: 0})
  else update(props.node, {filter: 0})
}
</script>

<template>
  <!-- ~ 物流小窗 -->
  <!-- * 交互：点击图标选物品，右键取消过滤，展开后调整运载、集装或管理端点 -->
  <PanelFrame
    class="connection-frame"
    @position="ui.entityWindow = $event"
    :title="label(node)"
    :width="198"
    :height="outlet ? 169 : 139"
    :x="x"
    :y="y"
  >
    <template #tools>
      <DisplayMenu :node="node" />
      <button class="bp-tool-trigger" title="展开详细设置" aria-label="展开详细设置" @click="emit('expand')">
        <ChevronDown :size="15" />
      </button>
    </template>
    <div class="connection" :class="{sorter: !belt}">
      <div class="filter">
        <button
          class="mark"
          :title="filter ? info(filter).name : '选择物品'"
          :aria-label="belt ? '传送带标记' : '分拣器过滤'"
          @click="configure(node)"
          @contextmenu.stop.prevent="clear"
        >
          <ItemIcon v-if="filter" :id="filter" :size="35" />
          <Filter v-else-if="belt" :size="18" />
        </button>
        <button class="apply-filter" @click="configure(node)" @contextmenu.stop.prevent="clear">
          <Filter :size="11" fill="currentColor" />
          <span>{{ filter ? info(filter).name : belt ? '标记' : '设置过滤器' }}</span>
        </button>
      </div>
      <div class="reading">
        <b v-if="!belt" :class="powered ? 'bp-cyan' : 'bp-warn'">
          <Zap :size="12" fill="currentColor" />
          {{
            net.coverage
              ? Math.round(info(node.item).idle * net.coverage) + 'W ' + fmt(net.coverage * 100, 0) + '%'
              : '未供电'
          }}
        </b>
        <b v-else class="bp-cyan">{{ node.h.toFixed(1) }} 层</b>
        <button v-if="belt" class="reverse" title="反转传送方向" @click="reverse(node)">
          <ArrowLeftRight :size="12" />
          反向
        </button>
        <span v-else>等待货物</span>
        <span v-if="!belt">长度：{{ node.params[0] || 1 }} 格</span>
        <span v-else>倾斜 {{ fmt(node.tilt) }}°</span>
        <span v-if="lane" class="belt-rate" :title="lane.stack + ' 层　整线限制 ' + fmt(lane.speed / 60) + ' 件 / 秒'">
          {{ fmt(lane.rate / 60) }} 件 / 秒
        </span>
        <span v-else :title="'额定运量 ' + fmt(throughput(node) / 60) + ' 件/秒'">
          {{ trips(node).toFixed(2) }} 往返/秒
        </span>
      </div>
    </div>
    <label v-if="outlet" class="outlet">
      <span>输出口 {{ outlet.slot + 1 }}</span>
      <select aria-label="出站物品过滤" :value="outlet.filter" @change="selectPort">
        <option :value="0">未过滤</option>
        <template v-for="(cargo, i) in outlet.storage" :key="i">
          <option v-if="cargo" :value="i + 1">{{ info(cargo.itemId).name }}</option>
        </template>
      </select>
    </label>
  </PanelFrame>
</template>

<style scoped lang="scss">
.outlet {
  width: 100%;
  white-space: nowrap;
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-size: 11px;
  color: #bde4f2;
  height: 27px;
  border-top: 1px solid #73889555;
  select {
    color: white;
    max-width: 100px;
    width: 58%;
    font-size: 11px;
    background: #203a48;
    border: 0;
    outline-color: #74c3d8;
    padding: 2px;
  }
}
.connection {
  height: 88px;
  display: flex;
  align-items: center;
  justify-content: space-between;
}
.filter {
  display: grid;
  justify-items: center;
  gap: 5px;
}
.sorter {
  padding-right: 4px;
  .filter {
    padding-top: 4px;
    gap: 7px;
  }
  .apply-filter {
    min-width: 74px;
    gap: 5px;
    font-size: 10px;
  }
  .reading b {
    font-size: 10px;
  }
}
.mark {
  width: 44px;
  height: 44px;
  display: grid;
  place-items: center;
  border-radius: 50%;
  background: rgb(0 4 11 / 0.48);
  color: rgb(226 238 247 / 0.5);
  &:hover {
    box-shadow: inset 0 0 0 1px #a6eafa;
    color: white;
  }
}
.apply-filter {
  background: linear-gradient(100deg, #36788c, #52a6b9);
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 9px;
  color: white;
  min-width: 72px;
  height: 20px;
  font-size: 11px;
  border-radius: 2px;
  span {
    white-space: nowrap;
    max-width: 52px;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  &:hover {
    filter: brightness(1.2);
  }
}
.reading {
  font-size: 10.5px;
  line-height: 18px;
  color: #f6f8fb;
  display: flex;
  flex-direction: column;
  align-items: flex-end;
  white-space: nowrap;
  b,
  .reverse {
    display: flex;
    align-items: center;
    gap: 4px;
  }
  b {
    font: 650 11px/18px var(--ds-font-display);
  }
  .reverse {
    font-size: 11px;
    color: #dbf0fa;
    &:hover {
      color: #86eeff;
    }
  }
}
</style>

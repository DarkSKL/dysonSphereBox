<script setup lang="ts">
import {computed} from 'vue'
import {ArrowUp} from '@lucide/vue'
import {beltPorts, setPriority} from '../../../packages/blueprint-builder/logistics'
import {info} from '../../../packages/blueprint-builder/catalog'
import {bearing, DEG, frame, point} from '../../../packages/blueprint-builder/planet'
import {useBlueprintPort} from '../../../composables/dysonSphere/useBlueprintPort'
import {useBuilder} from '../../../composables/dysonSphere/useBlueprintBuilder'
import type {Entity} from '../../../packages/blueprint-builder/types'
import ItemIcon from './item-icon.vue'

// =============== 四向分流器 ===============
// 按真实连接区分输入、输出与空闲。第二种样式同向口上下重叠，平面图中并列且标明层数。
const props = defineProps<{node: Entity}>()
const {ui, hud, work, configure, update} = useBuilder()
const ports = computed(() => {
  void ui.revision
  const n = props.node
  // 从相机右向量取得机身所在切平面的朝向。相机绕过极点时不能只用方位角相减。
  const {x, y, azimuth} = hud.camera
  const right = frame(point(x, y), azimuth).right
  const local = frame(n)
  const heading = Math.atan2(-right.dot(local.north), right.dot(local.right)) / DEG
  return beltPorts(work.value, n).map((p) => {
    const angle = bearing(n, p.pin) - heading
    const high = p.pin.h > n.h + 0.5
    const side = n.model === 39 ? (high ? 41 : -41) * (p.pin.slot >= 2 ? -1 : 1) : 0
    const x = Math.sin(angle * DEG) * 89 + Math.cos(angle * DEG) * side
    const y = -Math.cos(angle * DEG) * 70 + Math.sin(angle * DEG) * side
    const title = '端口 ' + (p.pin.slot + 1) + '　' + p.dir + (p.priority ? '优先' : '')
    return {...p, title, high, x, y, arrow: angle + (p.dir === '输入' ? 180 : 0)}
  })
})
const output = computed(() => ports.value.find((p) => p.dir === '输出' && p.priority))
// 退出悬停后回到选定的优先口，查看过滤物品时也能一直对照出口。
const portProps = useBlueprintPort(
  props.node.id,
  undefined,
  () => (output.value ?? ports.value.find((p) => p.priority && p.belt))?.pin.slot,
)
function tap(slot: number, reset = false) {
  const pin = ports.value[slot]
  if (!pin.belt) return
  if (!reset && pin.dir === '输出' && pin.priority) {
    configure(props.node)
    return
  }
  const next = setPriority(work.value, props.node, slot, !reset && !pin.priority)
  update(props.node, next, '调整分流器优先级')
}
</script>

<template>
  <!-- ~ 四向分流器实际端口 -->
  <!-- * 交互：左键指定优先口，再点优先输出选过滤物，右键解除优先 -->
  <div class="split-map" aria-label="分流器端口">
    <ItemIcon :id="node.item" :size="62" />
    <div
      v-for="p in ports"
      :key="p.pin.slot"
      v-bind="portProps(p.pin.slot)"
      class="port"
      :class="{incoming: p.dir === '输入', outgoing: p.dir === '输出', priority: p.priority}"
      :style="{left: 'calc(50% + ' + p.x + 'px)', top: 'calc(50% + ' + p.y + 'px)'}"
    >
      <button
        :disabled="!p.belt"
        :aria-label="p.title"
        :title="p.title"
        :aria-pressed="p.priority"
        @click="tap(p.pin.slot)"
        @contextmenu.prevent.stop="tap(p.pin.slot, true)"
      >
        <ItemIcon v-if="p === output && node.filter" :id="node.filter" :size="29" />
        <ArrowUp v-else-if="p.belt" :size="24" :stroke-width="3.1" :style="{transform: 'rotate(' + p.arrow + 'deg)'}" />
        <span v-else>{{ p.pin.slot + 1 }}</span>
      </button>
      <small>
        {{ node.model !== 38 ? (p.high ? '上层' : '下层') + ' · ' : '' }}{{ p.dir }}{{ p.priority ? '优先' : '' }}
      </small>
    </div>
  </div>
  <div class="filter-line">
    <span>输出过滤</span>
    <button
      v-bind="output ? portProps(output.pin.slot) : {}"
      :disabled="!output"
      @click="configure(node)"
      @contextmenu.prevent.stop="update(node, {filter: 0}, '清除过滤')"
    >
      <ItemIcon v-if="node.filter" :id="node.filter" :size="21" />
      {{ node.filter ? info(node.filter).name : '无' }}
    </button>
    <span>样式 {{ node.model - 37 }} / 3</span>
  </div>
  <p class="bp-caption">
    {{
      ports.some((p) => p.belt)
        ? '点击接口设为优先，再点优先输出口设置过滤，右键取消优先。'
        : '接入传送带后，可分别指定优先输入口和优先输出口。'
    }}
  </p>
</template>

<style scoped lang="scss">
.split-map {
  height: 215px;
  position: relative;
  display: grid;
  place-items: center;
  background: radial-gradient(ellipse at center, rgb(70 128 147 / 0.24), transparent 65%);
  .port {
    position: absolute;
    translate: -50% -50%;
    text-align: center;
    color: #82939a;
    &.incoming {
      color: #a8f5ff;
    }
    &.outgoing {
      color: #ffce8c;
    }
    button {
      display: grid;
      place-items: center;
      border-radius: 50%;
      border: 1px solid currentColor;
      width: 38px;
      height: 38px;
      margin: auto;
      color: inherit;
      background: rgb(0 7 14 / 0.56);
    }
    button:disabled {
      opacity: 0.6;
    }
    &[data-highlighted] button,
    button:not(:disabled):hover {
      box-shadow: 0 0 11px currentColor;
    }
    &.priority button {
      border: 2px solid currentColor;
      box-shadow:
        0 0 9px currentColor,
        inset 0 0 10px rgb(173 218 244 / 0.36);
    }
    small {
      font-size: 10px;
      white-space: nowrap;
      line-height: 18px;
    }
  }
}
.filter-line {
  display: flex;
  align-items: center;
  gap: 10px;
  font-size: 12px;
  span:last-child {
    font-size: 11px;
    color: #abc6d4;
    margin-left: auto;
  }
  button {
    height: 25px;
    display: flex;
    align-items: center;
    justify-content: center;
    min-width: 76px;
    gap: 6px;
    background: rgb(57 150 177 / 0.53);
    padding-inline: 10px;
  }
  button:disabled {
    opacity: 0.5;
  }
}
</style>

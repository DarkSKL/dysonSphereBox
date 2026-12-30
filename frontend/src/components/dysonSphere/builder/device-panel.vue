<script setup lang="ts">
import {computed} from 'vue'
import {ArrowLeftRight, ChevronRight, Link, Settings2, Zap} from '@lucide/vue'
import {useBlueprintPort} from '../../../composables/dysonSphere/useBlueprintPort'
import {useBuilder} from '../../../composables/dysonSphere/useBlueprintBuilder'
import {info, isArm, isBelt, isStore, label, itemDetails} from '../../../packages/blueprint-builder/catalog'
import {filterOf} from '../../../packages/blueprint-builder/device'
import type {DevicePatch} from '../../../packages/blueprint-builder/api/contract'
import {baseOffset, beltPorts} from '../../../packages/blueprint-builder/logistics'
import {baseGeneration, boosted} from '../../../packages/blueprint-builder/generation'
import {powerGrid} from '../../../packages/blueprint-builder/power'
import SplitterPanel from './splitter-panel.vue'
import {
  capacity,
  fmt,
  meterWatts,
  nominal,
  throughput,
  utilization,
  watts,
} from '../../../packages/blueprint-builder/production'
import {beltBudget, setLineStack} from '../../../packages/blueprint-builder/throughput'
import {sprayFeed} from '../../../packages/blueprint-builder/connections'
import {clamp, coords} from '../../../packages/blueprint-builder/planet'
import type {Entity} from '../../../packages/blueprint-builder/types'
import ItemIcon from './item-icon.vue'
import SettingRange from './setting-range.vue'

// =============== 输送、仓储、配电与附属设施 ===============
// 按设备类型呈现游戏可保存字段。科技、速度与单次载量只进入规划区。层叠件可以直接定位底座和相邻端点。
const props = defineProps<{node: Entity}>()
const portProps = useBlueprintPort(props.node.id)
const {work, ui, edit, changeDevice, plan, message, reverse, locate, configure, applySame} = useBuilder()
const nodeInfo = computed(() => info(props.node.item))
const lane = computed(() => {
  void ui.revision
  return beltBudget(work.value, props.node)
})
function planStack(value?: number) {
  const w = work.value
  const node = w.nodes.get(props.node.id)
  if (node) w.commit(setLineStack(w, node, value))
}
const amount = computed(() => capacity(props.node))
const warehouse = computed(() => (props.node.item === 2101 ? 30 : 60))
const properties = computed(() => {
  const id = props.node.item
  if (![2040, 2313, 2311, 2312, 2105, 3001, 3002, 3003, 3004, 3005, 3006, 3007, 3008, 3009, 3010].includes(id))
    return []
  return (
    itemDetails
      .get(id)
      ?.properties.filter((p) => !/无人机|运输机|运输船|堆叠上限|基础耐久|^(工作|待机)功率$/.test(p.label)) ?? []
  )
})
const network = computed(() => {
  void ui.revision
  return powerGrid(work.value).status(props.node)
})
const supply = computed(() => {
  void ui.revision
  return sprayFeed(props.node, work.value)
})
function layFeed() {
  const feed = supply.value
  if (!edit.value || !feed) return
  const host = work.value.nodes.get(props.node.parent ?? -1)
  edit.value.part(host && isBelt(host) ? host.item : 2003)
  edit.value.lift(feed.point.h)
}
const ports = computed(() => {
  void ui.revision
  return beltPorts(work.value, props.node)
})
const connected = computed(() => {
  void ui.revision
  const n = props.node
  const ids = new Set([n.parent, n.input?.id, n.output?.id, ...work.value.neighbors(n.id).map((o) => o.id)])
  return [...ids].map((id) => id && work.value.nodes.get(id)).filter((o): o is Entity => !!o)
})
const filter = computed(() => filterOf(props.node))
function change(patch: DevicePatch) {
  try {
    changeDevice(props.node, patch)
  } catch (e) {
    message(e instanceof Error ? e.message : '设置无效', true)
  }
}
const storageKind = computed(() => (props.node.item === 3009 ? 'base' : 'storage'))
const baseSwitches = ['collect', 'combat', 'rebuild'] as const
const base = computed(() => baseOffset(props.node))
const monitorRate = computed(() => (((props.node.params[2] ?? 0) / 10) * 3600) / (props.node.params[3] || 3600))
function material() {
  configure(props.node)
}
function storeFilter(i: number) {
  configure(props.node, i)
}
function checked(e: Event) {
  return (e.target as HTMLInputElement).checked
}
function value(e: Event) {
  return (e.target as HTMLInputElement).value
}
function numeric(e: Event, max = 2147483647) {
  return clamp(Math.round(+value(e) || 0), 0, max)
}
function reading(value: string | number, unit?: string) {
  if (typeof value !== 'number') return value + (unit ?? '')
  if (unit === 'W') return watts(value)
  if (unit === 'J') return value >= 1e9 ? fmt(value / 1e9) + ' GJ' : fmt(value / 1e6) + ' MJ'
  return fmt(value, 2) + (unit ? ' ' + unit : '')
}
function copyLine() {
  edit.value?.select(work.value.chain(props.node).map((n) => n.id))
  edit.value?.copy()
}
</script>

<template>
  <!-- ~ 设备状态和端点 -->
  <!-- * 交互：物品标记、方向和筛选直接写回，跳转端点后自动聚焦 -->
  <div class="bp-line device-name">
    <ItemIcon :id="node.item" :size="54" />
    <div>
      <b>{{ coords(node) }}</b>
      <br />
      <span class="bp-dim">高度 {{ fmt(node.h) }} 层　朝向 {{ fmt(node.yaw, 1) }}°</span>
    </div>
    <div class="bp-right">
      <div v-if="amount.draw" class="reading">
        <span class="bp-cyan">{{ watts(amount.draw) }}</span>
        <small :class="network === '电力充足' ? 'bp-dim' : 'bp-warn'">{{ network }}</small>
      </div>
      <span v-if="amount.supply" class="bp-warm">{{ watts(amount.supply) }}</span>
    </div>
  </div>
  <div v-if="isArm(node) || isBelt(node) || [2107, 2030].includes(node.item)" class="bp-line">
    <button class="bp-button" @click="material">
      <ItemIcon v-if="filter" :id="filter" :size="25" />
      <Settings2 v-else :size="14" />
      {{ isBelt(node) ? '传送带标记' : '物品过滤' }}　{{ filter ? info(filter).name : '无' }}
    </button>
    <span v-if="lane" class="bp-right bp-cyan">{{ fmt(lane.rate / 60) }} 件 / 秒</span>
    <span v-else-if="throughput(node)" class="bp-right bp-cyan">{{ fmt(throughput(node) / 60) }} 件 / 秒</span>
  </div>
  <template v-if="isBelt(node)">
    <div class="bp-line">
      <label>
        标记数值
        <input
          type="number"
          min="0"
          :value="node.params[1] || 0"
          @change="change({kind: 'belt', markerCount: numeric($event)})"
        />
      </label>
      <button class="bp-button bp-right" @click="reverse(node)">
        <ArrowLeftRight :size="14" />
        整线反向
      </button>
      <button class="bp-button" @click="copyLine">复制整线</button>
    </div>
    <SettingRange
      label="整线规划集装层数"
      title="跨带速等级应用，遇汇流停止。出站带还受站点科技和集装设置限制"
      :min="1"
      :max="4"
      :value="node.plan?.stack ?? (lane?.limit || 1)"
      @change="planStack"
    />
    <div v-if="lane" class="bp-line">
      <button v-if="lane.station" class="bp-cyan" @click="locate(lane.station, true)">
        物流站 #{{ lane.station }} · {{ lane.limit }} 层
      </button>
      <span :class="lane.speed < lane.rate || (node.plan?.stack ?? 0) > lane.stack ? 'bp-warn' : ''">
        整线 {{ fmt(lane.speed / 60) }} 件 / 秒
      </span>
      <button class="bp-button bp-right" title="清除整线手动层数，专用带跟随上游站口" @click="planStack()">
        恢复自动
      </button>
    </div>
    <div class="bp-line">
      <button v-for="id in [2030, 2313]" :key="id" class="bp-button" @click="edit?.part(id)">
        <ItemIcon :id="id" :size="20" />
        加装{{ info(id).name }}
      </button>
    </div>
  </template>
  <template v-if="isArm(node)">
    <div class="bp-line">
      <span>跨度 {{ node.params[0] || 1 }} 格</span>
      <button class="bp-button" @click="reverse(node)">反转方向</button>
    </div>
    <SettingRange
      label="单次运载量"
      :min="1"
      :max="12"
      :value="node.plan?.cargo ?? (node.item === 2014 ? 2 : 1)"
      @change="plan(node, {cargo: $event})"
    />
  </template>
  <SplitterPanel v-if="node.item === 2020" :node="node" />
  <dl v-if="properties.length" class="properties">
    <div v-for="p in properties" :key="p.label">
      <dt>{{ p.label }}</dt>
      <dd>{{ reading(p.value, p.unit) }}</dd>
    </div>
  </dl>
  <!-- ~ 喷涂机双通道 -->
  <!-- * 交互：供剂带贯穿上层，独立于下层货物带的流向。只在真有对应带点时显示接入 -->
  <template v-if="supply">
    <div class="bp-line">
      <span>增产剂入口　{{ fmt(supply.point.h) }} 层</span>
      <button v-if="supply.belt" class="bp-button bp-right" @click="locate(supply.belt.id, true)">
        <ItemIcon :id="supply.belt.item" :size="20" />
        供剂带 #{{ supply.belt.id }}
        <ChevronRight :size="13" />
      </button>
      <button v-else class="bp-button bp-right" @click="layFeed">铺设供剂带</button>
    </div>
    <p v-if="!supply.belt" class="bp-caption">上层尚未接带。将供剂带对准青色圆环，方向与下层货物带垂直。</p>
  </template>
  <div v-if="node.item === 2040" class="bp-line">
    <button
      v-for="p in ports"
      :key="p.pin.slot"
      v-bind="portProps(p.pin.slot)"
      class="bp-button"
      :disabled="!p.belt"
      @click="p.belt && locate(p.belt.id, true)"
    >
      端口 {{ p.pin.slot + 1 }}　{{ p.dir }}
      <ItemIcon v-if="p.belt" :id="p.belt.item" :size="18" />
    </button>
  </div>
  <template v-if="node.item === 2030">
    <div class="bp-line">
      <label>
        监测目标
        <input
          type="number"
          min="0"
          step=".1"
          :value="(node.params[2] || 0) / 10"
          @change="change({kind: 'monitor', amount: Math.round(clamp(+value($event), 0, 1e6) * 10) / 10})"
        />
      </label>
      件
      <label>
        周期
        <input
          type="number"
          min="1"
          :value="(node.params[3] || 3600) / 60"
          @change="change({kind: 'monitor', seconds: Math.max(1, numeric($event, 35791394))})"
        />
        秒
      </label>
    </div>
    <div class="bp-line">
      <label>
        比较方式
        <select :value="node.params[4] || 0" @change="change({kind: 'monitor', compare: numeric($event)})">
          <option v-for="(symbol, i) in ['=', '≠', '≥', '≤', '>', '<']" :key="i" :value="i">{{ symbol }}</option>
        </select>
      </label>
      <label>
        系统警报
        <select :value="node.params[10] || 0" @change="change({kind: 'monitor', alarm: numeric($event)})">
          <option :value="0">关闭</option>
          <option :value="1">达标时</option>
          <option :value="2">未达标时</option>
        </select>
      </label>
    </div>
    <div class="bp-line">
      <label>
        沙盒操作
        <select
          aria-label="监测器沙盒操作"
          :value="node.params[20] || 0"
          @change="change({kind: 'monitor', sandbox: numeric($event, 2)})"
        >
          <option v-for="(label, id) in ['关闭', '生成物品', '消耗物品']" :key="id" :value="id">{{ label }}</option>
        </select>
      </label>
      <span class="bp-right bp-cyan">目标 {{ fmt(monitorRate, 2) }} 件 / 分钟</span>
    </div>
    <p v-if="node.params[20] === 1 && !filter" class="bp-caption bp-warn">生成物品前请指定物品过滤。</p>
  </template>
  <template v-if="isStore(node) || node.item === 3009">
    <SettingRange
      label="自动化可用格"
      :min="0"
      :max="warehouse"
      :value="node.params[0] ?? warehouse"
      @change="change({kind: storageKind, automatedSlots: $event})"
    />
    <div class="bp-caption">单击筛选格子，右键取消指定</div>
    <div class="storage-slots">
      <button
        v-for="(_, i) in warehouse"
        :key="i"
        :class="{blocked: i >= (node.params[0] ?? warehouse)}"
        :title="'筛选格 ' + (i + 1)"
        @click="storeFilter(i)"
        @contextmenu.prevent.stop="change({kind: storageKind, filters: [{slot: i, itemId: 0}]})"
      >
        <ItemIcon v-if="node.params[1] === 9 && node.params[10 + i]" :id="node.params[10 + i]" :size="29" />
      </button>
    </div>
    <div class="bp-line">
      <button v-if="isStore(node)" class="bp-button" @click="edit?.part(2107)">
        <ItemIcon :id="2107" :size="23" />
        加装物流配送器
      </button>
    </div>
  </template>
  <div v-if="node.item === 2106" class="bp-line">
    <span>流体容量 {{ fmt(nodeInfo.properties['流体容量']) }}</span>
    <label v-for="(text, i) in ['允许输出', '允许输入']" :key="i">
      <input
        type="checkbox"
        :checked="node.params[i] > 0"
        @change="change({kind: 'tank', [i ? 'allowInput' : 'allowOutput']: checked($event)})"
      />
      {{ text }}
    </label>
  </div>
  <template v-if="node.item === 2107">
    <div class="bp-title">物流配送器</div>
    <div class="bp-line">
      <label>
        仓储模式
        <select :value="node.params[1]" @change="change({kind: 'distributor', warehouse: numeric($event)})">
          <option v-for="(s, i) in ['仓储', '供应', '需求']" :key="i" :value="i">{{ s }}</option>
        </select>
      </label>
      <label>
        配送模式
        <select :value="node.params[0]" @change="change({kind: 'distributor', delivery: numeric($event)})">
          <option v-for="(s, i) in ['无', '回收', '双向', '供应']" :key="i" :value="i">{{ s }}</option>
        </select>
      </label>
    </div>
    <SettingRange
      label="充能功率"
      :value="((node.params[2] || 0) * 60) / 1e6"
      :min="0.3"
      :max="9"
      :step="0.3"
      unit=" MW"
      @change="change({kind: 'distributor', chargePower: Math.round($event * 1e6)})"
    />
  </template>
  <template v-if="node.item === 3009">
    <div class="bp-title">战场分析基站</div>
    <SettingRange
      label="充能功率"
      :min="0.06"
      :max="nodeInfo.properties['最大充能功率'] / 1e6"
      :value="nominal(node) / 1e6"
      :step="0.06"
      unit=" MW"
      @change="change({kind: 'base', chargePower: Math.round($event * 1e6)})"
    />
    <div class="bp-line">
      <label v-for="(s, i) in ['自动拾取', '允许战斗', '自动重建']" :key="i">
        <input
          type="checkbox"
          :checked="node.params[base + (i ? i + 2 : 1)] > 0"
          @change="change({kind: 'base', [baseSwitches[i]]: checked($event)})"
        />
        {{ s }}
      </label>
    </div>
  </template>
  <label v-if="node.item === 2401" class="bp-line">
    信标文字
    <input :value="node.content || ''" maxlength="128" @change="change({kind: 'beacon', text: value($event)})" />
  </label>
  <div v-if="node.item === 2311" class="bp-line">
    <label>
      轨道编号
      <input
        type="number"
        min="0"
        max="20"
        :value="node.params[0] || 0"
        @change="change({kind: 'ejector', orbit: numeric($event, 20)})"
      />
    </label>
    <label>
      <input
        type="checkbox"
        :checked="node.params[1] > 0"
        @change="change({kind: 'ejector', boost: checked($event)})"
      />
      增效模式
    </label>
  </div>
  <template v-if="node.item === 2206 || node.item === 2207">
    <div class="bp-line">
      蓄电量 {{ fmt(nodeInfo.properties['蓄电量'] / 1e6) }} MJ
      <button
        v-for="(name, i) in ['待机', '充电', '放电']"
        :key="i"
        class="bp-button"
        :class="{on: (node.plan?.battery ?? 0) === i}"
        @click="plan(node, {battery: i as 0 | 1 | 2})"
      >
        {{ name }}
      </button>
    </div>
    <div class="bp-caption">仅规划当前瞬时功率，充放电受剩余电量和电网负荷限制。</div>
  </template>
  <template v-if="nodeInfo.radius">
    <div class="bp-line">
      <Zap :size="16" />
      供电半径 {{ nodeInfo.radius }} m　连接距离 {{ nodeInfo.reach }} m
      <button class="bp-button" @click="edit?.part(node.item)">继续建造</button>
    </div>
    <template v-if="node.item === 2202">
      <!-- ~ 无线输电塔充电负荷 -->
      <!-- * 说明：仅按充电时长估算工程平均负荷，游戏蓝图不保存这项设置 -->
      <SettingRange
        label="充电时间占比"
        :value="Math.round(utilization(node) * 100)"
        :min="0"
        :max="100"
        unit="%"
        off="待机"
        @change="plan(node, {utilization: $event / 100, active: true})"
      />
      <div class="bp-caption">
        待机 {{ meterWatts(nodeInfo.idle) }}，充电 {{ meterWatts(nodeInfo.work) }}。按时间占比估算用电，仅随工程保存。
      </div>
    </template>
  </template>
  <label v-if="nodeInfo.properties['基础发电功率'] || nodeInfo.properties['发电功率']" class="bp-line">
    {{ boosted(node) ? '百倍前基准功率' : '规划发电功率' }}
    <input
      type="number"
      min="0"
      step=".1"
      :value="baseGeneration(node) / 1e6"
      @change="plan(node, {power: clamp(+value($event), 0, 1e6) * 1e6})"
    />
    MW
  </label>

  <!-- ~ 连接与批量编辑 -->
  <!-- * 交互：定位任一相邻设备或同步同型号设置，全部操作纳入历史 -->
  <div v-if="connected.length" class="bp-title">
    <Link :size="14" />
    直接连接
  </div>
  <div class="bp-line">
    <button v-for="n in connected" :key="n.id" class="bp-button" @click="locate(n.id, true)">
      <ItemIcon :id="n.item" :size="20" />
      {{ label(n) }} #{{ n.id }}
      <ChevronRight :size="12" />
    </button>
  </div>
  <div class="bp-line">
    <input
      class="bp-right"
      :value="node.plan?.note || ''"
      placeholder="工程备注"
      maxlength="120"
      @change="plan(node, {note: value($event)})"
    />
    <button class="bp-button" @click="applySame(node)">同步到同型号</button>
  </div>
</template>

<style scoped lang="scss">
.reading {
  display: grid;
  gap: 3px;
  text-align: right;
  small {
    font-size: 10.5px;
  }
}
.properties {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 2px 20px;
  margin: 9px 0 13px;
  font-size: 11.5px;
  div {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: 2px;
    border-bottom: 1px solid rgb(196 224 249 / 0.14);
    min-height: 24px;
  }
  dt {
    color: #b8cfdf;
  }
  dd {
    margin: 0;
    color: white;
  }
}
.device-name {
  min-height: 62px;
  background: linear-gradient(96deg, rgb(8 24 42 / 0.84), rgb(6 16 30 / 0.7));
  border: 1px solid rgb(116 202 238 / 0.24);
  border-left: 3px solid var(--bp-cyan);
  padding: 5px 11px;
  font-size: 12px;
}
.storage-slots {
  display: grid;
  grid-template-columns: repeat(10, 1fr);
  gap: 2px;
  padding: 3px;
  background: rgb(4 11 22 / 0.78);
  border: 1px solid rgb(104 182 222 / 0.26);
  button {
    aspect-ratio: 1;
    display: grid;
    place-items: center;
    background: linear-gradient(160deg, rgb(32 60 86 / 0.66), rgb(16 32 50 / 0.76));
    box-shadow: inset 0 0 0 1px rgb(120 198 236 / 0.22);
    color: #e7fbff;
    &.blocked {
      background: linear-gradient(160deg, rgb(138 48 42 / 0.56), rgb(78 24 24 / 0.68));
      box-shadow: inset 0 0 0 1px rgb(255 124 104 / 0.34);
    }
    &:hover {
      box-shadow: inset 0 0 0 1.2px #9ef5ff;
      background: rgb(52 134 176 / 0.78);
    }
  }
}
</style>

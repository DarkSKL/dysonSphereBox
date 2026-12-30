<script setup lang="ts">
import {computed, ref} from 'vue'
import {CircleCheck, LocateFixed, RefreshCw, TriangleAlert} from '@lucide/vue'
import {useBuilder} from '../../../composables/dysonSphere/useBlueprintBuilder'
import {info, label} from '../../../packages/blueprint-builder/catalog'
import {ports, sharedLanes} from '../../../packages/blueprint-builder/throughput'
import {fmt, manufacturing, Production, recipeOf, watts} from '../../../packages/blueprint-builder/production'
import {powerGrid, type PowerIsland} from '../../../packages/blueprint-builder/power'
import {coords} from '../../../packages/blueprint-builder/planet'
import ItemIcon from './item-icon.vue'
import PanelFrame from './panel-frame.vue'

// =============== 生产、能源与检查 ===============
// 生产汇总使用增量台账，限定选区时从选中设备重新计算。供电检查始终需要完整星球的上下文。
const {ui, work, selected, ledger, diagnostics, locate, scan, command} = useBuilder()
const local = ref(false),
  seconds = ref(false),
  onlyIssues = ref(false),
  page = ref(64)
const errors = computed(() => diagnostics.value.filter((d) => d.kind === 'error'))
const errorsOnly = ref(false)
const shortages = computed(() => {
  void ui.revision
  return sharedLanes(work.value)
})
const connections = computed(() => {
  void ui.revision
  const w = work.value
  const list = []
  for (const n of w.nodes.values()) {
    if (n.parent || !manufacturing(n.item)) continue
    const recipe = recipeOf(n)
    if (!recipe) continue
    const io = ports(n, w)
    if (onlyIssues.value && io.ratio >= 1) continue
    list.push({n, io, item: recipe.outputs[0].id})
  }
  return list.sort((a, b) => a.io.ratio - b.io.ratio)
})
const totals = computed(() => (local.value && selected.value.length ? new Production(selected.value) : ledger.value))
const rows = computed(() => {
  void ui.revision
  return [...totals.value.balance.values()].sort((a, b) => b.output - a.output || b.input - a.input)
})
const max = computed(() => Math.max(1, ...rows.value.flatMap((o) => [o.output, o.input])))
const rate = (n: number) => fmt(n / (seconds.value ? 60 : 1))
const shortage = computed(() => {
  void ui.revision
  return totals.value.supply - totals.value.draw
})
const types = computed(() => {
  void ui.revision
  return [...work.value.counts].sort((a, b) => b[1] - a[1])
})
const networks = computed(() => {
  void ui.revision
  const grid = powerGrid(work.value)
  const lookup = local.value && selected.value.length ? new Set(selected.value.map((n) => grid.network(n))) : undefined
  return [...grid.summary().values()]
    .filter((n) => !lookup || lookup.has(n.id))
    .sort((a, b) => a.supply - a.draw - (b.supply - b.draw))
})
function balance(n: PowerIsland): string {
  if (!n.id) return '未覆盖'
  if (!n.draw) return '无负荷'
  if (!n.supply) return '无电源'
  return n.supply < n.draw ? '缺 ' + watts(n.draw - n.supply) : '余 ' + watts(n.supply - n.draw)
}
function target(id: number) {
  const n = work.value.nodes.get(id)
  return n ? label(n) + '　' + coords(n) : '#' + id
}
</script>

<template>
  <!-- ~ 统计面板 -->
  <!-- * 交互：按秒或分钟切换，查看选区需求，点击问题直接定位 -->
  <PanelFrame title="生产统计" :width="770" :height="604" center>
    <div class="bp-tabs">
      <button
        v-for="(title, key) in {
          all: '产能统计',
          io: '接驳',
          power: '电力',
          items: '建筑清单',
          audit: '施工检查',
        }"
        :key="key"
        :class="{on: ui.tab === key}"
        @click="ui.tab = key"
      >
        {{ title }}{{ key === 'audit' && diagnostics.length ? ' · ' + diagnostics.length : '' }}
      </button>
      <label v-if="['all', 'power'].includes(ui.tab)" class="bp-right">
        <input v-model="local" type="checkbox" :disabled="!selected.length" />
        仅选区
      </label>
      <button v-if="ui.tab === 'all'" class="on" @click="seconds = !seconds">{{ seconds ? '每秒' : '每分钟' }}</button>
    </div>
    <div v-if="ui.tab === 'all'">
      <div class="summary">
        <span>
          生产设备
          <b>{{ totals.producers }}</b>
        </span>
        <span>
          待设配方或产物
          <b>{{ totals.unset }}</b>
        </span>
        <span>
          规划用电
          <b>{{ watts(totals.draw) }}</b>
        </span>
        <span>
          发电余量
          <b :class="shortage < 0 ? 'bp-warn' : ''">{{ watts(shortage) }}</b>
        </span>
      </div>
      <div v-if="totals.researchers" class="bp-line bp-well research">
        科技研究　{{ totals.researchers }} 层
        <span class="bp-right">
          规划研究速度　
          <b class="bp-cyan">{{ fmt(totals.research) }} Hash/s</b>
        </span>
      </div>
      <div v-if="rows.length" class="rate-table">
        <header>
          <span>物品</span>
          <span>规划产出</span>
          <span>规划消耗</span>
          <span>净产量</span>
        </header>
        <div v-for="r in rows" :key="r.id">
          <span>
            <ItemIcon :id="r.id" :size="27" />
            {{ info(r.id).name }}
          </span>
          <span class="meter">
            <em>{{ rate(r.output) }}</em>
            <u class="bar"><i :style="{width: (100 * r.output) / max + '%'}"></i></u>
          </span>
          <span class="meter consume">
            <em>{{ rate(r.input) }}</em>
            <u class="bar"><i :style="{width: (100 * r.input) / max + '%'}"></i></u>
          </span>
          <b class="net" :class="r.n < -0.0001 ? 'bp-warm' : 'bp-cyan'">{{ r.n > 0.0001 ? '+' : '' }}{{ rate(r.n) }}</b>
        </div>
      </div>
      <div v-if="!rows.length && !totals.researchers" class="empty">选择生产设施并设置配方，即可查看理论产能。</div>
      <p v-if="totals.researchers" class="bp-caption">
        研究按图鉴基础速度和各层利用率计算，未计入具体科技的矩阵消耗与速度加成。
      </p>
      <p v-if="rows.length" class="bp-caption">
        流量依据配方、增产剂、加工速度与规划利用率计算。负净产量代表需额外供给的原料。施工检查可查看供电及接驳限制。
      </p>
    </div>
    <div v-if="ui.tab === 'io'">
      <div class="bp-line">
        <b>生产设备接驳</b>
        <label class="bp-right">
          <input v-model="onlyIssues" type="checkbox" />
          仅显示不足
        </label>
      </div>
      <p class="bp-caption">
        按物料逐项检查过滤、机型、分拣跨度和带速。单机上限假定上游供应充足，暂不模拟库存、断电与堵塞。点击一行打开设备。
      </p>
      <button v-for="lane in shortages" :key="lane.id" class="inspection bp-warm" @click="locate(lane.id, true)">
        <TriangleAlert :size="15" />
        共用带 #{{ lane.id }} 超载　规划 {{ fmt(lane.requested) }} / min　带速 {{ fmt(lane.speed) }} / min
      </button>
      <div class="port-row">
        <span>主产物 / 建筑编号</span>
        <span>规划 / min</span>
        <span>接驳上限 / min</span>
        <span>限制因素</span>
      </div>
      <button
        v-for="{n, io, item} in connections.slice(0, page)"
        :key="n.id"
        class="port-row inspection"
        @click="locate(n.id, true)"
      >
        <span>
          <ItemIcon :id="item" :size="24" />
          {{ info(item).name }} #{{ n.id }}{{ io.count > 1 ? ' × ' + io.count : '' }}
        </span>
        <b>{{ fmt(io.planned) }}</b>
        <b :class="io.ratio < 1 ? 'bp-warm' : 'bp-cyan'">{{ fmt(io.planned * io.ratio) }}</b>
        <span :class="io.ratio < 1 ? 'bp-warm' : 'bp-dim'">{{ io.reason || '满足规划' }}</span>
      </button>
      <button v-if="page < connections.length" class="bp-button" @click="page += 64">继续显示</button>
      <div v-if="!connections.length" class="empty">
        {{ onlyIssues ? '没有受限的设备' : '设置生产配方后可以检查接驳能力' }}
      </div>
    </div>
    <div v-if="ui.tab === 'power'">
      <div class="summary">
        <span>
          规划发电
          <b>{{ watts(totals.supply) }}</b>
        </span>
        <span>
          规划需求
          <b>{{ watts(totals.draw) }}</b>
        </span>
        <span>
          待机合计
          <b>{{ watts(totals.idle) }}</b>
        </span>
        <span>
          余量
          <b :class="shortage < 0 ? 'bp-warn' : ''">{{ watts(shortage) }}</b>
        </span>
      </div>
      <div class="power">
        <div>
          发电
          <span><i :style="{width: (100 * totals.supply) / Math.max(totals.supply, totals.draw, 1) + '%'}"></i></span>
          {{ watts(totals.supply) }}
        </div>
        <div>
          用电
          <span><i :style="{width: (100 * totals.draw) / Math.max(totals.supply, totals.draw, 1) + '%'}"></i></span>
          {{ watts(totals.draw) }}
        </div>
      </div>
      <div class="bp-line">
        <b>{{ local && selected.length ? '选区涉及的完整电网' : '全球电网' }}</b>
        <button class="bp-button primary bp-right" @click="command('power')">切换供电范围 [P]</button>
      </div>
      <p class="bp-caption">
        按塔的连接长度和供电半径划分电网。发电按所选燃料和规划值估算，未模拟燃料耗尽、昼夜和图外供电。点击一行定位。
      </p>
      <button v-for="n in networks" :key="n.id" class="network inspection" @click="locate(n.sample)">
        <b>{{ n.id ? '电网 #' + n.id : '未接入' }}</b>
        <span>{{ n.towers }} 座塔</span>
        <span>{{ n.users }} 处用电</span>
        <span>发电 {{ watts(n.supply) }}</span>
        <span>用电 {{ watts(n.draw) }}</span>
        <strong :class="n.supply < n.draw ? 'bp-warn' : 'bp-cyan'">
          {{ balance(n) }}
        </strong>
        <LocateFixed :size="14" />
      </button>
    </div>
    <div v-if="ui.tab === 'items'" class="listing">
      <button
        v-for="[id, count] in types"
        :key="id"
        @click="locate([...work.nodes.values()].find((n) => n.item === id)!.id)"
      >
        <ItemIcon :id="id" :size="32" />
        {{ info(id).name }}
        <b class="bp-right bp-cyan">× {{ count }}</b>
      </button>
    </div>
    <div v-if="ui.tab === 'audit'">
      <div class="bp-line">
        <span v-if="ui.progress < 0">
          错误 {{ errors.length }}　提示 {{ diagnostics.length - errors.length }}　点击问题定位
        </span>
        <span v-else role="status">正在检查碰撞、连接和工况　{{ ui.progress }}%</span>
        <label v-if="diagnostics.length">
          <input v-model="errorsOnly" type="checkbox" />
          仅错误
        </label>
        <button class="bp-button bp-right" :disabled="ui.progress >= 0" @click="scan">
          <RefreshCw :size="13" />
          重新检查
        </button>
      </div>
      <div v-if="ui.progress >= 0" class="progress"><i :style="{width: ui.progress + '%'}"></i></div>
      <div v-else-if="!diagnostics.length" class="empty">
        <CircleCheck :size="24" />
        未发现已覆盖规则内的问题
      </div>
      <div v-else-if="errorsOnly && !errors.length" class="empty">
        <CircleCheck :size="24" />
        没有阻止施工的错误，取消筛选可查看其他提示
      </div>
      <button
        v-for="(d, i) in errorsOnly ? errors : diagnostics"
        :key="i"
        class="inspection"
        @click="locate(d.id, true)"
      >
        <TriangleAlert :size="15" :class="d.kind === 'error' ? 'bp-warn' : 'bp-warm'" />
        <b>#{{ d.id }}</b>
        {{ target(d.id) }}
        <span class="bp-right">{{ d.message }}</span>
        <LocateFixed :size="14" />
      </button>
      <div class="bp-caption">
        优先显示错误，最多列出 500 个施工问题。蓝图无法验证存档中的地形、敌对设施、资源和科技。
      </div>
    </div>
  </PanelFrame>
</template>

<style scoped lang="scss">
.progress {
  height: 5px;
  margin: 16px 0;
  background: rgb(5 14 26 / 0.85);
  border: 1px solid rgb(112 198 236 / 0.28);
  i {
    display: block;
    background: linear-gradient(90deg, #32a8d8, #8cf4ff);
    height: 100%;
    box-shadow: 0 0 12px #54dfff;
  }
}
.summary {
  display: grid;
  grid-template-columns: repeat(4, 1fr);
  gap: 6px;
  margin: 10px 0 12px;
  span {
    padding: 10px 12px;
    background: linear-gradient(142deg, rgb(20 50 76 / 0.72), rgb(8 20 36 / 0.84));
    border: 1px solid rgb(116 202 238 / 0.24);
    border-top: 2px solid rgb(104 216 248 / 0.56);
    clip-path: polygon(6px 0, 100% 0, 100% calc(100% - 6px), calc(100% - 6px) 100%, 0 100%, 0 6px);
    font-size: 11px;
    color: #a9c6da;
    display: grid;
    gap: 4px;
  }
  b {
    font: 650 19px var(--ds-font-display);
    color: #bcf8ff;
    text-shadow: 0 0 8px rgb(86 220 255 / 0.28);
  }
  b.bp-warn {
    color: #ff947c;
  }
}
.rate-table {
  header,
  > div {
    display: grid;
    grid-template-columns: 1.25fr 1.2fr 1.2fr 0.72fr;
    align-items: center;
    gap: 17px;
    background: linear-gradient(96deg, rgb(7 18 32 / 0.82), rgb(10 24 40 / 0.68));
    border: 1px solid rgb(110 190 226 / 0.14);
    padding: 6px 12px;
    margin-bottom: 3px;
  }
  header {
    font-size: 11px;
    color: #9ec0d6;
    background: none;
    border: 0;
    padding-bottom: 3px;
  }
  > div > span {
    display: flex;
    position: relative;
    align-items: center;
    gap: 8px;
  }
  > div > span.meter {
    flex-direction: column;
    align-items: stretch;
    gap: 4px;
    em {
      font-style: normal;
      font: 650 12px/1 var(--ds-font-display);
      color: #dcf7ff;
    }
    .bar {
      display: block;
      height: 6px;
      text-decoration: none;
      background:
        repeating-linear-gradient(90deg, transparent 0 11px, rgb(4 10 20 / 0.42) 11px 12px), rgb(4 11 22 / 0.9);
      border: 1px solid rgb(108 188 226 / 0.24);
      overflow: hidden;
    }
    i {
      display: block;
      height: 100%;
      background: linear-gradient(90deg, #2ca4d4, #84f2ff);
      box-shadow: 0 0 8px rgb(86 218 255 / 0.55);
    }
    &.consume em {
      color: #ffe2ab;
    }
    &.consume i {
      background: linear-gradient(90deg, #c67b2a, #ffd680);
      box-shadow: 0 0 8px rgb(255 182 78 / 0.48);
    }
  }
  b {
    font-family: var(--ds-font-display);
  }
  b.net {
    justify-self: end;
    padding: 2px 7px;
    background: rgb(6 18 34 / 0.72);
    border: 1px solid rgb(112 194 232 / 0.22);
    font-size: 12px;
  }
}
.power {
  padding: 12px;
  background: rgb(5 14 26 / 0.76);
  border: 1px solid rgb(114 198 236 / 0.24);
  margin-bottom: 16px;
  div {
    display: grid;
    grid-template-columns: 55px 1fr 104px;
    align-items: center;
    gap: 14px;
    padding: 7px 6px;
    font-size: 12px;
  }
  span {
    height: 12px;
    background: repeating-linear-gradient(90deg, transparent 0 15px, rgb(4 10 20 / 0.46) 15px 16px), rgb(3 9 18 / 0.9);
    border: 1px solid rgb(112 194 232 / 0.28);
  }
  i {
    display: block;
    background: linear-gradient(90deg, #2ca4d6, #8cf2ff);
    box-shadow: 0 0 8px rgb(74 218 255 / 0.5);
    height: 100%;
  }
  div + div i {
    background: linear-gradient(90deg, #d8832a, #ffe08a);
    box-shadow: 0 0 8px rgb(255 174 58 / 0.5);
  }
}
.inspection,
.listing button {
  display: flex;
  align-items: center;
  width: 100%;
  gap: 10px;
  padding: 7px 10px;
  background: linear-gradient(96deg, rgb(10 28 46 / 0.8), rgb(7 19 34 / 0.7));
  border: 1px solid rgb(112 194 232 / 0.18);
  border-left: 2.5px solid rgb(96 206 244 / 0.52);
  margin-top: 3px;
  font-size: 12px;
}
div.port-row,
button.port-row {
  display: grid;
  grid-template-columns: 1.45fr 0.76fr 1fr 1.8fr;
  gap: 6px;
  text-align: left;
  padding: 6px 9px;
  font-size: 12px;
  > span {
    display: flex;
    gap: 8px;
    align-items: center;
  }
}
button.network {
  display: grid;
  grid-template-columns: 1fr 0.75fr 1fr 1.4fr 1.4fr 1.3fr auto;
  text-align: left;
}
button.inspection:hover,
.listing button:hover {
  background: linear-gradient(96deg, rgb(28 76 112 / 0.86), rgb(16 48 76 / 0.82));
  border-color: rgb(134 228 255 / 0.56);
}
.listing {
  display: grid;
  grid-template-columns: repeat(3, 1fr);
  gap: 5px;
}
.empty {
  padding: 72px 20px;
  text-align: center;
  color: #bceaff;
  display: flex;
  justify-content: center;
  align-items: center;
  gap: 10px;
}
</style>

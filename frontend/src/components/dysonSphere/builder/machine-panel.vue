<script setup lang="ts">
import {computed, ref, watch, onMounted, onBeforeUnmount} from 'vue'
import {ChevronLeft, Factory, Settings, Settings2} from '@lucide/vue'
import {dischargeId, info, isLab, researching} from '../../../packages/blueprint-builder/catalog'
import {
  capacity,
  configured,
  effects,
  extraAllowed,
  fmt,
  manufacturing,
  productionSetting,
  productionTarget,
  researchRate,
  speedMode,
  utilization,
  watts,
} from '../../../packages/blueprint-builder/production'
import {baseGeneration} from '../../../packages/blueprint-builder/generation'
import {advanceTrial, newTrial, trialProducts} from '../../../packages/blueprint-builder/trial'
import {ports} from '../../../packages/blueprint-builder/throughput'
import {powerGrid} from '../../../packages/blueprint-builder/power'
import {clamp} from '../../../packages/blueprint-builder/planet'
import type {Entity, Spray} from '../../../packages/blueprint-builder/types'
import {useBuilder} from '../../../composables/dysonSphere/useBlueprintBuilder'
import AlarmToggle from './alarm-toggle.vue'
import InventoryGrid from './inventory-grid.vue'
import ItemIcon from './item-icon.vue'
import SettingRange from './setting-range.vue'

// =============== 生产设施参数 ===============
// 制造、冶炼、化工和研究共享生产头；矿脉、水源和分馏按对应的外部条件估算，不向游戏注入虚拟配方。
const props = defineProps<{node: Entity; waiting: boolean}>()
const {ui, picker, message, plan, update, parameters, applySame, edit, work, configure: chooseRecipe} = useBuilder()
const study = computed(() => researching(props.node))
const setting = computed(() => productionSetting(props.node.item))
const workingMode = computed(() => props.node.item === 2208 || props.node.item === 2209)
const tab = ref(manufacturing(props.node.item) && !study.value ? 'inventory' : 'capacity')
const tower = computed(() => {
  void ui.revision
  const layers = work.value.labColumns([props.node])
  return {count: layers.length, rate: layers.reduce((sum, n) => sum + researchRate(n), 0)}
})
const stat = computed(() => capacity(props.node))
const recipe = computed(() => stat.value.recipe)
const io = computed(() => {
  void ui.revision
  return ports(props.node, work.value)
})
const spray = computed(() => props.node.plan?.spray ?? 0)
const mode = computed(() => speedMode(props.node))
const inactiveTitle = computed(() =>
  props.node.item === 2209
    ? '待机'
    : props.node.item === 2208
      ? '直接发电'
      : props.node.item === 2901 || props.node.item === 2902
        ? props.node.params[0] === 2
          ? '科技研究'
          : '请指定制造配方'
        : manufacturing(props.node.item)
          ? '请指定制造配方'
          : '请选择' + setting.value,
)
const support = computed(() => !!recipe.value && !!(recipe.value.spray & 3))
// =============== 当前窗口的单机试产 ===============
// 每次放入的是配方中一批所需的原料，按电网供给、增产模式与利用率计时。只在本窗口演算，不修改背包或蓝图。
const grid = computed(() => {
  void ui.revision
  return powerGrid(work.value).reading(props.node)
})
const maker = computed(() => manufacturing(props.node.item))
const trial = computed(() => maker.value && !!recipe.value?.inputs.length)
const batch = ref(newTrial())
const pending = computed(() => batch.value.pending)
const products = computed(() => trialProducts(recipe.value, trial.value ? batch.value.finished : 1))
const perf = computed(() => grid.value.coverage)
const inPower = computed(() => perf.value >= 1)
const activity = computed(() => trial.value && pending.value > 0 && perf.value && ui.active && stat.value.cycles > 0)
// 接收站直接发电不需要配方。发电、交换功率和物料流量分别取同一份规划结果。
const receiverLimit = computed(() => (info(2208).properties['无透镜发电上限'] ?? baseGeneration(props.node)) / 1e6)
const stateTitle = computed(() => {
  if (props.node.item === 2105) return '采集自供'
  if (props.node.item === 2208) return recipe.value ? '光子生成' : watts(stat.value.supply)
  if (props.node.item === 2209 && !stat.value.draw) return watts(stat.value.supply)
  if (!perf.value) return '未供电'
  if (!inPower.value) return '供电不足'
  return watts(stat.value.draw) + ' 100%'
})
const status = computed(() => {
  if (!utilization(props.node)) return '待机'
  if (study.value) return '规划研究'
  if (props.node.item === 2208 && !recipe.value) return stat.value.supply ? '规划发电' : '待机'
  if (props.node.item === 2209) return stat.value.supply ? '规划放电' : stat.value.draw ? '规划充电' : '待机'
  if (!recipe.value) return '待机'
  if (!trial.value) return '规划产能'
  if (activity.value) return '生产中'
  if (!pending.value && !io.value.input) return '缺少原材料'
  if (!perf.value) return '待机'
  if (!pending.value && io.value.ratio < 1) return io.value.reason.includes('进料') ? '缺少原材料' : '待机'
  return '规划产能'
})
const rate = computed(() => {
  if (!maker.value) return stat.value.outputs[0]?.n ?? 0
  const ratio = pending.value ? 1 : io.value.ratio
  return (stat.value.outputs[0]?.n ?? 0) * Math.min(perf.value, ratio)
})
const increment = computed(() => ((mode.value ? effects(spray.value).rate : stat.value.extra) - 1) * 100)
// 只在预计完成、换配方或改变工况时结算，不开启逐帧计时循环。
let timer = 0,
  rateBefore = 0,
  extraBefore = 1,
  stamp = 0
function settle() {
  window.clearTimeout(timer)
  const now = performance.now()
  if (rateBefore) batch.value = advanceTrial(batch.value, now - stamp, rateBefore, extraBefore)
  stamp = now
  rateBefore = timer = 0
}
function schedule() {
  settle()
  if (!activity.value) return
  rateBefore = stat.value.cycles * perf.value
  extraBefore = stat.value.extra
  const delay = (60000 * (1 - batch.value.progress)) / rateBefore
  timer = window.setTimeout(schedule, clamp(Math.ceil(delay), 5, 2147483647))
}
watch([() => props.node.id, () => recipe.value?.id], () => {
  window.clearTimeout(timer)
  timer = rateBefore = 0
  batch.value = newTrial()
})
watch([activity, () => stat.value.cycles, perf, () => stat.value.extra], schedule)
onBeforeUnmount(() => window.clearTimeout(timer))
function feed() {
  if (!trial.value) return
  settle()
  batch.value.pending++
  schedule()
  if (!perf.value && pending.value === 1) message('已放入原料，接通电网后试产')
}
function collect() {
  schedule()
  if (!batch.value.finished) {
    message('暂无产物')
    return
  }
  message('取走 ' + products.value.map((p) => info(p.id).name + ' × ' + fmt(p.n)).join('、'))
  batch.value.finished = 0
}
function trialKey(e: KeyboardEvent) {
  if (
    !ui.active ||
    ui.panel !== 'entity' ||
    !trial.value ||
    picker.value ||
    e.isComposing ||
    e.ctrlKey ||
    e.metaKey ||
    e.altKey ||
    e.shiftKey
  )
    return
  const field = e.target
  if (
    field instanceof Element &&
    field.closest('input,textarea,select,[contenteditable=true],.display-menu,.bp-tool-menu')
  )
    return
  if (e.code !== 'Tab' && e.code !== 'Backquote') return
  e.stopPropagation()
  e.preventDefault()
  if (!e.repeat) (e.code === 'Tab' ? feed : collect)()
}
onMounted(() => window.addEventListener('keydown', trialKey, true))
onBeforeUnmount(() => window.removeEventListener('keydown', trialKey, true))
const levels: Spray[] = [0, 1, 2, 4]
const target = ref(0)
watch(
  () => props.node.plan?.target,
  (v) => {
    target.value = v ?? 0
  },
  {immediate: true},
)
function configure(id: number, level = spray.value, speed = mode.value) {
  const n = props.node
  const change = configured(n, id, level, speed)
  update(n, change, '设置' + setting.value)
}
function pickRecipe() {
  chooseRecipe(props.node)
}
function toggleSpeed() {
  if (!recipe.value || !extraAllowed(recipe.value)) return
  configure(recipe.value.id, spray.value, !mode.value)
}
function setTarget(match = false) {
  const value = clamp(Number(target.value) || 0, 0, 1e8)
  plan(props.node, productionTarget(value, stat.value.full, match))
}
function productionLaw(value: number) {
  plan(props.node, {utilization: value / 100, active: true})
}
defineExpose({pickRecipe})
</script>

<template>
  <!-- ~ 设备生产头 -->
  <!-- * 交互：点击齿轮或成品打开配方，右键成品清除；增产倍率与耗电随等级变化 -->
  <div class="machine-head">
    <div class="recipe-row" :class="{multiple: products.length > 1}">
      <button
        class="product"
        :class="{empty: trial && !batch.finished}"
        :data-product="recipe?.outputs[0]?.id"
        :aria-label="'选择' + setting"
        :title="'选择' + setting"
        @click="pickRecipe"
        @contextmenu.prevent.stop="configure(0)"
      >
        <ItemIcon v-if="recipe" :id="recipe.outputs[0].id" :size="recipe.outputs.length > 1 ? 30 : 33" />
        <ItemIcon v-else-if="study || !maker" :id="node.item" :size="40" />
        <span v-else class="blank-gear"><Settings :size="30" :stroke-width="1.65" /></span>
        <b v-if="products.length">{{ fmt(products[0].n) }}</b>
      </button>
      <template v-if="recipe">
        <button
          v-for="item in products.slice(1)"
          :key="item.id"
          class="product"
          :class="{empty: trial && !item.n}"
          :data-product="item.id"
          :data-bp-item="item.id"
          :aria-label="'产物 ' + info(item.id).name"
          @click="pickRecipe"
          @contextmenu.prevent.stop="configure(0)"
        >
          <ItemIcon :id="item.id" :size="30" />
          <b>{{ fmt(item.n) }}</b>
        </button>
        <div class="arrows" :class="{idle: !rate}">
          <span title="根据试产或图内供电、接驳条件估算">{{ rate.toFixed(1) }} / 分钟</span>
          <div><ChevronLeft v-for="i in 3" :key="i" :size="12" fill="currentColor" :stroke-width="4" /></div>
        </div>
        <button class="ingredients" @click="pickRecipe">
          <span v-for="p in recipe.inputs" :key="p.id" :data-bp-item="p.id">
            <ItemIcon :id="p.id" :size="34" />
            <b :class="{empty: trial && !pending}">{{ fmt(p.n * (trial ? pending : 1)) }}</b>
          </span>
          <span v-if="!recipe.inputs.length" class="bp-cyan">{{ info(recipe.outputs[0].id).name }}</span>
        </button>
      </template>
      <button v-else class="prompt" @click="pickRecipe">
        <ChevronLeft :size="12" fill="currentColor" />
        {{ inactiveTitle }}
      </button>
      <div class="state">
        <AlarmToggle :node="node" />
        <span :class="inPower || stat.supply || node.item === 2105 ? 'bp-cyan' : 'bp-warn'">{{ stateTitle }}</span>
        <b :class="{short: status === '缺少原材料'}">{{ status }}</b>
      </div>
    </div>
    <div v-if="support" class="effects" :class="{extra: !mode}">
      <span>增产效果</span>
      <strong>+{{ increment.toFixed(1) }} %</strong>
      <button class="toggle" :class="{speed: mode}" :disabled="!extraAllowed(recipe)" @click="toggleSpeed">
        {{ mode ? '生产加速' : '额外产出' }}
        <i></i>
      </button>
      <button class="copy" title="复制设置" @click="edit?.settingsCopy(node)">
        复制
        <span>&lt;</span>
      </button>
      <span></span>
      <small>+{{ (((node.item === 2209 ? effects(spray).rate : effects(spray).power) - 1) * 100).toFixed(1) }}%</small>
      <small>{{ node.item === 2209 ? '交换功率' : '电力消耗' }}</small>
    </div>
  </div>

  <!-- ~ 物品清单与产能规划 -->
  <!-- * 依赖：原生参数与本地工况分别写入，估算不代表实时游戏库存 -->
  <template v-if="!waiting">
    <div class="machine-heading" :class="{trial}">
      <button :class="{on: tab === 'inventory'}" @click="tab = 'inventory'">物品清单</button>
      <button :class="{on: tab === 'capacity'}" @click="tab = 'capacity'">
        <Settings2 :size="14" />
        产能设置
      </button>
      <span class="bp-right recipe-label" :title="recipe?.name">
        {{ recipe?.name || (workingMode || study ? inactiveTitle : '选择' + setting + ' [Tab]') }}
      </span>
      <template v-if="trial">
        <button class="batch" title="按配方放入一批原料，仅用于本窗口试产" @click="feed">
          放入原料
          <kbd>[Tab]</kbd>
        </button>
        <button class="batch" title="取走本窗口试产的成品" @click="collect">
          取走产物
          <kbd>[~]</kbd>
        </button>
      </template>
    </div>
    <div v-if="tab === 'inventory'" class="pack"><InventoryGrid /></div>
    <div v-else class="production-settings">
      <div class="bp-line">
        <button v-if="!workingMode" class="bp-button primary" @click="pickRecipe">
          <Factory :size="13" />
          {{ (recipe ? '更换' : '选择') + setting }}
        </button>
        <button v-if="recipe && !workingMode" class="bp-button" @click="configure(0)">清除</button>
        <button
          v-if="isLab(node)"
          class="bp-button"
          :class="{on: study}"
          :aria-pressed="study"
          title="切换整列研究站的工作模式，返回矩阵生产时保留原配方"
          @click="parameters(node, {0: study ? 1 : 2})"
        >
          科技研究模式
        </button>
        <button class="bp-button bp-right" title="应用到本图所有同型号设备，可撤销" @click="applySame(node)">
          同步到同型号
        </button>
      </div>
      <div v-if="node.item === 2209" class="bp-line">
        工作模式
        <button
          v-for="[id, title] in [
            [12208, '充电'],
            [0, '待机'],
            [dischargeId, '放电'],
          ] as const"
          :key="id"
          class="bp-button"
          :class="{on: (recipe?.id ?? 0) === id}"
          @click="configure(id)"
        >
          {{ title }}
        </button>
        <span class="bp-right">
          {{ stat.supply ? '向电网输出' : stat.draw ? '从电网输入' : '未交换能量' }}
          {{ watts(stat.supply || stat.draw) }}
        </span>
      </div>
      <div v-if="node.item === 2208" class="bp-line">
        工作模式
        <button
          v-for="[id, title] in [
            [0, '直接发电'],
            [11208, '临界光子'],
            [21208, '光子 · 带透镜'],
          ] as const"
          :key="id"
          class="bp-button"
          :class="{on: (recipe?.id ?? 0) === id}"
          @click="configure(id)"
        >
          {{ title }}
        </button>
      </div>
      <SettingRange
        v-if="node.item === 2208 && !recipe"
        label="规划接收功率"
        :value="baseGeneration(node) / 1e6"
        :min="0"
        :max="Math.max(receiverLimit, baseGeneration(node) / 1e6)"
        :step="0.1"
        unit=" MW"
        @change="plan(node, {power: $event * 1e6})"
      />
      <div v-if="node.item === 2208 && !recipe" class="bp-caption">
        图鉴无透镜发电上限 {{ receiverLimit }} MW。工程按接收功率和规划利用率计算。
      </div>
      <SettingRange
        v-if="node.item === 2105 || node.item === 2307"
        :label="node.item === 2307 ? '原油涌出速度' : '基础采集量'"
        :value="node.plan?.fieldRate ?? 1"
        :min="0.01"
        :max="20"
        :step="0.01"
        unit="/s"
        @change="plan(node, {fieldRate: $event})"
      />
      <div v-if="support" class="bp-line levels">
        <span>增产剂</span>
        <button
          v-for="(level, i) in levels"
          :key="level"
          class="bp-button"
          :class="{on: spray === level}"
          @click="configure(recipe!.id, level, mode)"
        >
          <ItemIcon v-if="level" :id="1140 + i" :size="20" />
          {{ ['无', 'Ⅰ', 'Ⅱ', 'Ⅲ'][i] }}
        </button>
        <button class="bp-button bp-right" :disabled="!extraAllowed(recipe)" @click="toggleSpeed">
          {{ mode ? '生产加速' : '额外产出' }}
        </button>
      </div>
      <SettingRange
        v-if="[2301, 2316].includes(node.item)"
        label="矿脉数量"
        :value="node.plan?.veins ?? 1"
        :min="1"
        :max="48"
        @change="plan(node, {veins: $event})"
      />
      <SettingRange
        v-if="node.item === 2316"
        label="采矿速度"
        :value="(node.params[329] || 10000) / 100"
        :min="100"
        :max="300"
        :step="10"
        unit="%"
        @change="parameters(node, {329: $event * 100})"
      />
      <SettingRange
        v-if="node.item === 2314"
        label="氢流量"
        :value="node.plan?.flow ?? 30"
        :min="1"
        :max="120"
        unit="/s"
        @change="plan(node, {flow: $event})"
      />
      <SettingRange
        label="规划利用率"
        :min="0"
        :max="100"
        :value="utilization(node) * 100"
        unit="%"
        @change="productionLaw"
      />
      <div v-if="study" class="bp-well research">
        <div class="bp-line">
          基础研究速度
          <b class="bp-cyan">{{ fmt(info(node.item).properties['基础研究速度']) }} Hash/s</b>
        </div>
        <div class="bp-line">
          本层规划
          <b class="bp-cyan">{{ fmt(researchRate(node)) }} Hash/s</b>
          <span class="bp-right">
            整列 {{ tower.count }} 层　
            <b class="bp-cyan">{{ fmt(tower.rate) }} Hash/s</b>
          </span>
        </div>
      </div>
      <div v-if="recipe" class="bp-line">
        <label>
          目标产能
          <input v-model.number="target" type="number" min="0" max="100000000" step="1" @change="setTarget()" />
          / 分钟
        </label>
        <button class="bp-button" :disabled="!stat.full" @click="setTarget(true)">匹配负荷</button>
        <span v-if="stat.machines" class="bp-warm">至少 {{ stat.machines }} 台</span>
      </div>
      <div v-if="recipe" class="bp-well">
        <div class="bp-line">
          单机满载
          <b class="bp-cyan">{{ fmt(stat.full) }}/min</b>
          <span class="bp-right">{{ fmt(stat.speed) }} 倍速　{{ fmt(stat.seconds) }} 秒 / 次</span>
        </div>
        <div
          v-for="row in [
            {label: '产出', items: stat.outputs},
            {label: '消耗', items: stat.inputs},
          ]"
          :key="row.label"
          class="rate-grid"
        >
          <div v-for="p in row.items" :key="p.id">
            <ItemIcon :id="p.id" :size="24" />
            <span>{{ row.label }}　{{ info(p.id).name }}</span>
            <strong>{{ fmt(p.n) }} / min</strong>
          </div>
        </div>
        <div v-if="stat.spray" class="bp-line">
          <ItemIcon :id="stat.spray.id" :size="23" />
          预估增产剂　{{ fmt(stat.spray.n) }} / min
        </div>
        <template v-if="manufacturing(node.item)">
          <div class="bp-caption">
            分拣器 {{ io.arms }} 条　进料上限 {{ fmt(io.input) }} / min　出料上限 {{ fmt(io.output) }} / min
          </div>
          <div class="bp-line" :class="io.ratio < 1 ? 'bp-warm' : 'bp-cyan'">
            {{ io.count > 1 ? '整塔' : '单机' }}接驳上限 {{ fmt(io.ratio * io.planned) }} / min
            <span class="bp-right">{{ io.reason || '接口满足规划' }}</span>
          </div>
        </template>
      </div>
      <p v-if="study" class="bp-caption">
        研究速度按图鉴基础值和规划利用率计算。没有指定科技时不估算矩阵消耗。再次点「科技研究模式」可恢复矩阵生产。
      </p>
      <p v-else class="bp-caption">
        产能按设定工况计算。
        <template v-if="trial">每次放入一批配方原料，按本电网供电率试产。切换配方或关闭窗口时清空试产物料。</template>
        <template v-else>资源条件和产能目标只随工程保存。</template>
      </p>
    </div>
  </template>
</template>

<style scoped lang="scss">
.machine-head {
  min-height: 97px;
}
.recipe-row {
  display: flex;
  align-items: center;
  gap: 8px;
  height: 60px;
  font-size: 11px;
}
.product {
  flex: none;
  position: relative;
  display: grid;
  place-items: center;
  width: 46px;
  height: 46px;
  border-radius: 50%;
  background: rgb(1 6 12 / 0.52);
  color: #fff;
  box-shadow: inset 0 0 0 1px rgb(201 237 247 / 0.09);
  &:hover {
    background: rgb(51 117 146 / 0.63);
    box-shadow: inset 0 0 0 1px #c5faff;
  }
  b {
    color: #a6fcff;
  }
  &.empty:not(:hover) :deep(.bp-item) {
    opacity: 0.34;
  }
}
.multiple .product {
  border-radius: 0;
  box-shadow: none;
  &:first-child {
    border-radius: 24px 0 0 24px;
  }
  & + .product {
    margin-left: -8px;
  }
  &:has(+ .arrows) {
    border-radius: 0 24px 24px 0;
  }
}
.blank-gear {
  background: white;
  color: #13161e;
  display: grid;
  place-items: center;
  border-radius: 50%;
  width: 37px;
  height: 37px;
}
.product b,
.ingredients b {
  position: absolute;
  right: 1px;
  bottom: 1px;
  font: 700 10px/12px var(--ds-font-display);
  text-shadow:
    0 1px 3px #000,
    0 0 4px currentColor;
}
.prompt {
  display: flex;
  align-items: center;
  gap: 11px;
  padding: 8px 4px;
  color: #eefaff;
  font-size: 11.5px;
  &:hover {
    color: #8ce9ff;
  }
}
.arrows {
  display: grid;
  gap: 3px;
  text-align: center;
  font: 600 11px/14px var(--ds-font-display);
  color: #ffbd79;
  text-shadow: 0 0 5px #7e3b12;
  white-space: nowrap;
  div {
    display: flex;
    justify-content: center;
  }
  svg + svg {
    margin-left: -4px;
  }
  &.idle div {
    opacity: 0.48;
  }
}
.ingredients {
  display: flex;
  flex: 0 1 auto;
  min-width: 0;
  gap: 2px;
  align-items: center;
  padding: 0 4px;
  min-height: 36px;
  border-radius: 22px;
  background: rgb(0 4 12 / 0.43);
  &:hover {
    background: rgb(40 102 133 / 0.5);
  }
  > span {
    position: relative;
    display: grid;
    place-items: center;
    min-width: 0;
  }
  b {
    bottom: -3px;
    color: #eeeeff;
    &.empty {
      color: #ff8b7b;
    }
  }
  :deep(.bp-item) {
    max-width: 100%;
    max-height: 100%;
  }
}
.state {
  margin-left: auto;
  text-align: right;
  flex: none;
  display: grid;
  justify-items: end;
  gap: 4px;
  line-height: 15px;
  > span {
    display: flex;
    align-items: center;
    justify-content: flex-end;
    gap: 3px;
  }
  b {
    font-weight: 600;
    color: white;
    &.short {
      color: #ffd498;
    }
  }
}
.effects {
  display: grid;
  grid-template-columns: max-content 45px max-content 1fr;
  grid-template-rows: 18px 15px;
  align-items: center;
  column-gap: 9px;
  height: 37px;
  padding: 6px 2px 0;
  font-size: 11px;
  strong {
    color: #ffbb88;
    text-align: center;
  }
  small {
    font-size: 10px;
    color: #bfcbd5;
  }
  small:nth-last-child(2) {
    text-align: center;
  }
  &.extra {
    strong,
    .toggle {
      color: #9ef6ff;
    }
    .toggle i {
      background: #54c9ed;
    }
  }
  .copy {
    font-size: 9px;
    justify-self: end;
    padding: 1px 7px;
    display: flex;
    gap: 3px;
    align-items: center;
    color: #effbff;
    background: rgb(198 226 240 / 0.18);
    border-radius: 2px;
    &:hover {
      background: rgb(108 209 255 / 0.35);
    }
  }
  .toggle {
    display: flex;
    align-items: center;
    gap: 6px;
    color: #ffdcac;
    &[disabled] {
      opacity: 0.72;
    }
    i {
      position: relative;
      width: 24px;
      height: 10px;
      border-radius: 10px;
      background: #c67c42;
      &::after {
        content: '';
        position: absolute;
        left: 1px;
        top: 0;
        width: 10px;
        height: 10px;
        background: white;
        border-radius: 50%;
        box-shadow: 0 0 6px #ffc383;
      }
    }
    &.speed {
      color: #ffd39a;
    }
    &.speed[disabled] {
      opacity: 1;
    }
    &.speed i {
      background: #ad754c;
      &::after {
        left: 13px;
        box-shadow: 0 0 5px #f8dbc8;
      }
    }
  }
}
.machine-heading {
  height: 24px;
  display: flex;
  align-items: center;
  gap: 7px;
  padding-right: 123px;
  &.trial {
    padding-right: 0;
    .recipe-label {
      margin-right: 121px;
    }
  }
  @media (hover: hover) {
    :global(
      .builder-viewport .bp-window:not(:hover):not(:has(:focus-visible)) .machine-heading button:not(.batch, .on)
    ),
    :global(.builder-viewport .bp-window:not(:hover):not(:has(:focus-visible)) .machine-heading .recipe-label) {
      opacity: 0;
    }
  }
  font-size: 11px;
  button {
    display: flex;
    align-items: center;
    gap: 4px;
    color: #d0dce4;
    white-space: nowrap;
    &:hover {
      color: #a1f6ff;
    }
    &.on {
      font-size: 13px;
      font-weight: 700;
      color: white;
    }
  }
  .batch {
    color: #f3f5f6;
    gap: 2px;
    kbd {
      font: 600 10.5px var(--ds-font-display);
      color: #ffc683;
    }
  }
  .recipe-label {
    text-overflow: ellipsis;
    min-width: 0;
    overflow: hidden;
    white-space: nowrap;
    text-align: right;
    color: #d4e6f1;
  }
}
.pack {
  position: relative;
  width: 100%;
}
.trial + .pack :deep(.pager) {
  right: 151px;
}
.production-settings {
  font-size: 12px;
  .levels {
    gap: 5px;
  }
  .bp-well {
    margin-top: 10px;
  }
  .rate-grid > div {
    display: flex;
    align-items: center;
    gap: 6px;
    color: #d2e4f0;
    margin: 4px 0;
  }
  .rate-grid strong {
    margin-left: auto;
    color: #a6f6ff;
    font-family: var(--ds-font-display);
  }
}
</style>

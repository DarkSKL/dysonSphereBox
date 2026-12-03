<script setup lang="ts">
import {Handle, Position} from '@vue-flow/core'
import {ArrowRight, Lock, PackageOpen, Plus, RefreshCw, Unlock} from '@lucide/vue'
import {computed} from 'vue'
import type {quant} from '../../../../wailsjs/go/models'
import {exactSelfRecycleRates, formatExactTooltip} from '../../../pages/services/dysonSphere/factory-exact'
import type {FlowNodeData} from '../../../pages/services/dysonSphere/factory-graph'
import IconSelect from './icon-select.vue'
import ItemIcon from './item-icon.vue'

// 节点上下文：编辑配置、精确格式化与向后扩展触发器由画布统一注入，节点只负责渲染端口与交互。
export interface FactoryNodeContext {
  format: (value: number) => string
  formatExact: (exact: quant.ExactNumber | undefined, fallback?: number) => string
  recipeOptions: (itemId: number) => {label: string; value: number; icon?: string}[]
  recipeChoice: (itemId: number) => number
  buildingOptions: (itemId: number, recipeId?: number) => {label: string; value: number; icon?: string}[]
  sprayOptions: (itemId: number, recipeId?: number) => {label: string; value: number; icon?: string}[]
  pointOptions: {label: string; value: number; icon?: string}[]
  override: (itemId: number, recipeId?: number) => {building: number; productionMode: number; increasePoints: number}
  itemName: (id: number) => string
  setRecipe: (itemId: number, choice: number) => void
  setOverride: (itemId: number, patch: Partial<{building: number; productionMode: number; increasePoints: number}>, recipeId?: number) => void
  setTargetRate: (itemId: number, rate: number) => void
  removeTarget: (itemId: number) => void
  canRemoveTarget: boolean
  setExternal: (itemId: number, external: boolean) => void
  isExternal: (itemId: number) => boolean
  setFixedSupply: (itemId: number, rate: number, mode: 'exact' | 'cap', rateExact?: string) => void
  removeFixedSupply: (itemId: number) => void
  updateSeedInput: (itemId: number, patch: {ratePerMinute?: number; mode?: 'exact' | 'cap'}) => void
  removeSeedInput: (itemId: number) => void
  updatePinnedRecipe: (recipeId: number, machineCount: number) => void
  unpinRecipe: (recipeId: number) => void
  removeExtension: (recipeId: number) => void
  promoteDerivedTarget: (itemId: number) => void
  openExtendMenu: (nodeId: string, event: MouseEvent) => void
  zoneOf: (productionIndex: number | undefined) => {key: string; color: string; label: string} | undefined
  activeZone: string | null
  locked: boolean
}

const props = defineProps<{id: string; data: FlowNodeData; selected: boolean; context: FactoryNodeContext}>()
const production = computed(() => props.data.production)
const recipeId = computed(() => production.value?.recipeId)
const override = computed(() => props.context.override(props.data.itemId, recipeId.value))
const recipeOptions = computed(() => props.context.recipeOptions(props.data.itemId))
const buildingOptions = computed(() => props.context.buildingOptions(props.data.itemId, recipeId.value))
const sprayOptions = computed(() => props.context.sprayOptions(props.data.itemId, recipeId.value))
const sprayLabel = computed(() => sprayOptions.value.find(option => option.value === override.value.productionMode)?.label ?? '不喷涂')
const selfRecycles = computed(() => exactSelfRecycleRates(production.value))
// 分区：多目标时节点左侧色条与顶部标签显示所属目标分区；聚焦某分区时其它节点变淡。
const zone = computed(() => props.context.zoneOf(props.data.productionIndex))
const dimmed = computed(() => Boolean(props.context.activeZone && zone.value && zone.value.key !== props.context.activeZone))

const kindText = computed(() => {
  if (props.data.isSeedInput) return '原输入起点 · 右键扩展'
  if (props.data.kind === 'source') {
    if (props.data.fixedSupply?.mode === 'exact') return '定量原输入 · 正向吃满'
    if (props.data.fixedSupply?.mode === 'cap') return '限量配额 · 不足补产'
    return props.data.externalSource ? '指定外供' : '外部原料'
  }
  if (props.data.kind === 'target') {
    if (props.data.derivedTarget && !props.data.hasExplicitTarget) return '正算产出 · 随上游联动'
    if (props.data.derivedTarget && props.data.hasExplicitTarget) return '目标 + 正算增量'
    return '目标锚点'
  }
  if (props.data.kind === 'leftover') return '持续过剩 · 须外运或消化'
  if (props.data.pinnedRecipe) return '锁定产线'
  if (props.data.isExtension) return '扩展产线'
  return '产线'
})

const showRecipeSubtitle = computed(() => Boolean(props.data.recipeName && props.data.recipeName !== props.data.title))
const rateTooltip = computed(() => {
  const exactHint = formatExactTooltip(props.data.expectedExact)
  if (props.data.kind === 'production') {
    const capHint = props.data.capacity?.outputPerMinuteExact ? ` · 配置满负荷 ${formatExactTooltip(props.data.capacity.outputPerMinuteExact)}` : ''
    return `${exactHint || '期望净流'}${capHint}。蓝图机器带按本行整数设备配置速率标注；边界与跨产线分配保留期望净流。`
  }
  return exactHint || '规划期望流量'
})
const hasAnchor = computed(() =>
  Boolean(props.data.fixedSupply)
  || Boolean(props.data.pinnedRecipe)
  || (props.data.kind === 'target' && Boolean(props.data.hasExplicitTarget)),
)
</script>

<template>
  <!-- ~ 量化节点 -->
  <!-- * 说明：类似数字电路元件，左侧为输入端口、右侧为输出端口，端口展示无损精确十进制速率；支持右键或点击扩展按钮向后添加下游卡片 -->
  <!-- * 交互：产线节点内可直接切换配方、设备、喷涂、点数或编辑锁定台数；目标/定量原输入节点直接编辑速率；卡片右键弹出向后扩展菜单 -->
  <!-- * 依赖：画布注入的 FactoryNodeContext；数值来自 Go 全有理数精确求解快照 -->
  <!-- * 边界：控件阻止拖拽冒泡（nodrag），编辑只修改请求参数，由工作区重新求解 -->
  <div class="factory-node" :class="[`is-${data.kind}`, {'is-selected': selected, 'is-related': data.related, 'is-dimmed': dimmed || data.dimmed, 'is-anchor': hasAnchor, 'is-seed': data.isSeedInput, 'is-derived': data.derivedTarget && !data.hasExplicitTarget}]" :style="zone ? {'--accent': zone.color} : undefined" :data-production="data.productionIndex" :data-zone="zone?.key">
    <header class="node-head">
      <ItemIcon :name="data.title" :size="data.kind === 'production' ? 30 : 24" />
      <div class="node-title">
        <span class="node-kind">
          <Lock v-if="data.pinnedRecipe || data.fixedSupply" :size="10" class="kind-icon" />
          {{ kindText }}<template v-if="zone"> · {{ zone.label }}</template>
        </span>
        <strong>{{ showRecipeSubtitle ? data.recipeName : data.title }}</strong>
        <span v-if="showRecipeSubtitle" class="node-subtitle">主产物：{{ data.title }}</span>
      </div>
      <span class="node-rate" :title="rateTooltip">
        <span class="rate-label">{{ data.kind === 'production' ? '期望 / 满负荷' : '期望' }}</span>
        <span class="type-display">{{ context.formatExact(data.expectedExact, data.expectedRate) }}<small>/min</small><template v-if="data.kind === 'production'"> / {{ data.capacity ? context.formatExact(data.capacity.outputPerMinuteExact, data.capacity.outputPerMinute) : '—' }}<small>/min</small></template></span>
      </span>
      <div class="head-actions nodrag">
        <n-tooltip><template #trigger><button type="button" class="node-action is-extend" :disabled="context.locked" :aria-label="`${data.title} 向后扩展配方`" @click.stop="e => context.openExtendMenu(id, e)"><Plus :size="13" /></button></template>向后扩展配方（右键卡片亦可）</n-tooltip>
        <n-tooltip v-if="data.kind === 'production' && !data.isExtension"><template #trigger><button type="button" class="node-action" :disabled="context.locked" :aria-label="`${data.title} 改为外部供应`" @click.stop="context.setExternal(data.itemId, true)"><PackageOpen :size="13" /></button></template>改为外部供应</n-tooltip>
      </div>
    </header>

    <!-- 产线参数：机器数 × 设备，配方，喷涂，自回流提示与锁定台数 -->
    <div v-if="data.kind === 'production' && production" class="node-body nodrag nowheel">
      <div class="node-metrics">
        <span class="machine-count type-display">{{ production.machineCount }}<small>×</small></span>
        <span class="machine-name">{{ context.itemName(production.machineId) }}</span>
        <span class="node-power type-display" :title="formatExactTooltip(production.powerMwExact, ' MW') || '按期望速率折算的工作功率'">{{ context.formatExact(production.powerMwExact, production.powerMw) }} MW</span>
      </div>
      <div v-if="data.pinnedRecipe" class="anchor-row">
        <span class="anchor-label"><Lock :size="11" />锁定台数</span>
        <n-input-number size="tiny" class="anchor-input" :value="data.pinnedRecipe.machineCount ?? production.machineCount" :min="1" :max="1000000" :precision="0" :show-button="false" :disabled="context.locked" aria-label="锁定整数台数" @update:value="value => value && context.updatePinnedRecipe(production!.recipeId, value)"><template #suffix>台</template></n-input-number>
        <button type="button" class="node-link" :disabled="context.locked" @click="context.unpinRecipe(production!.recipeId)"><Unlock :size="11" />解锁</button>
      </div>
      <div v-if="selfRecycles.length" class="recycle-strip">
        <RefreshCw :size="11" />
        <span v-for="entry in selfRecycles" :key="entry.itemId" :title="`内部回流精确分数：${entry.fraction}/min`">自回流 {{ entry.name }} {{ entry.decimal }}/min</span>
      </div>
      <div class="node-fields">
        <IconSelect v-if="recipeOptions.length > 1 && !data.isExtension && !data.pinnedRecipe" class="node-field" :icon-size="14" :value="context.recipeChoice(data.itemId)" :options="recipeOptions" :disabled="context.locked" aria-label="配方" @update:value="value => context.setRecipe(data.itemId, Number(value))" />
        <IconSelect v-if="buildingOptions.length > 1" class="node-field" :icon-size="14" :value="override.building" :options="buildingOptions" :disabled="context.locked" aria-label="设备" @update:value="value => context.setOverride(data.itemId, {building: Number(value)}, production!.recipeId)" />
        <div class="spray-row">
          <IconSelect class="node-field" :icon-size="14" :value="override.productionMode" :options="sprayOptions" :disabled="context.locked" aria-label="喷涂模式" @update:value="value => context.setOverride(data.itemId, {productionMode: Number(value)}, production!.recipeId)" />
          <IconSelect v-if="override.productionMode > 0" class="node-field points" :icon-size="14" :value="override.increasePoints" :options="context.pointOptions" :disabled="context.locked" aria-label="喷涂点数" @update:value="value => context.setOverride(data.itemId, {increasePoints: Number(value)}, production!.recipeId)" />
        </div>
      </div>
      <div class="node-foot">
        <span :class="{'is-spray': override.productionMode > 0}">{{ sprayLabel }}</span>
        <span :title="formatExactTooltip(production.exactMachineCountExact, ' 台')">精确 {{ context.formatExact(production.exactMachineCountExact, production.exactMachineCount) }} · 余量 {{ context.formatExact(production.roundingMarginExact, production.roundingMargin) }}</span>
      </div>
      <div v-if="data.isExtension" class="node-inline-actions">
        <button type="button" class="node-link" :disabled="context.locked" @click="context.removeExtension(production.recipeId)">移除扩展产线</button>
      </div>
    </div>

    <!-- 目标卡片：区分显式目标锚点与正向推算出的派生目标 -->
    <div v-else-if="data.kind === 'target'" class="node-body nodrag nowheel">
      <template v-if="data.hasExplicitTarget">
        <n-input-number size="tiny" class="node-field" :value="data.expectedRate" :min="0.000001" :max="1000000000" :show-button="false" :disabled="context.locked" aria-label="期望目标产量" @update:value="value => value && context.setTargetRate(data.itemId, value)"><template #suffix>/min</template></n-input-number>
        <div class="node-inline-actions">
          <button type="button" class="node-link is-accent" :disabled="context.locked" @click.stop="e => context.openExtendMenu(id, e)"><ArrowRight :size="11" />向后扩展</button>
          <button v-if="context.canRemoveTarget" type="button" class="node-link" :disabled="context.locked" @click="context.removeTarget(data.itemId)">移除目标</button>
        </div>
      </template>
      <template v-else>
        <span class="node-derived-note">由上游供给/消化正向推算</span>
        <div class="node-inline-actions">
          <button type="button" class="node-link is-accent" :disabled="context.locked" @click.stop="e => context.openExtendMenu(id, e)"><ArrowRight :size="11" />继续向后扩展</button>
          <button type="button" class="node-link" :disabled="context.locked" @click="context.promoteDerivedTarget(data.itemId)">转为固定目标</button>
        </div>
      </template>
    </div>

    <!-- 来源 / 定量原输入 / 草稿起点卡片 -->
    <div v-else-if="data.kind === 'source' && (data.isSeedInput || data.fixedSupply || context.isExternal(data.itemId))" class="node-body nodrag nowheel">
      <template v-if="data.isSeedInput && data.fixedSupply">
        <n-input-number size="tiny" class="node-field" :value="data.fixedSupply.ratePerMinute" :min="0.000001" :max="1000000000" :show-button="false" :disabled="context.locked" aria-label="原输入供给量" @update:value="value => value && context.updateSeedInput(data.itemId, {ratePerMinute: value})"><template #suffix>/min</template></n-input-number>
        <div class="node-inline-actions">
          <button type="button" class="node-link is-accent" :disabled="context.locked" @click.stop="e => context.openExtendMenu(id, e)"><ArrowRight :size="11" />向后添加配方</button>
          <button type="button" class="node-link" :disabled="context.locked" @click="context.removeSeedInput(data.itemId)">移除起点</button>
        </div>
      </template>
      <template v-else-if="data.fixedSupply">
        <n-input-number size="tiny" class="node-field" :value="data.fixedSupply.ratePerMinute" :min="data.fixedSupply.mode === 'cap' ? 0 : 0.000001" :max="1000000000" :show-button="false" :disabled="context.locked" aria-label="定量原输入速率" @update:value="value => value !== null && context.setFixedSupply(data.itemId, value, data.fixedSupply!.mode)"><template #suffix>/min</template></n-input-number>
        <div class="node-inline-actions">
          <button type="button" class="node-link" :disabled="context.locked" @click="context.setFixedSupply(data.itemId, data.fixedSupply.ratePerMinute, data.fixedSupply.mode === 'exact' ? 'cap' : 'exact', data.fixedSupply.rateExact)">{{ data.fixedSupply.mode === 'exact' ? '切换配额' : '切换吃满' }}</button>
          <button type="button" class="node-link" :disabled="context.locked" @click="context.removeFixedSupply(data.itemId)">取消锁定</button>
        </div>
      </template>
      <template v-else>
        <div class="node-inline-actions">
          <button type="button" class="node-link" :disabled="context.locked" @click="context.setExternal(data.itemId, false)">改为本地生产</button>
          <button type="button" class="node-link is-accent" :disabled="context.locked" @click.stop="e => context.openExtendMenu(id, e)"><ArrowRight :size="11" />向后扩展</button>
        </div>
      </template>
    </div>

    <!-- 持续过剩副产物卡片：提供直接向后消化入口 -->
    <div v-else-if="data.kind === 'leftover'" class="node-body nodrag">
      <span>库存满会阻塞联产，可右键向后消化。</span>
      <button type="button" class="node-link is-accent" :disabled="context.locked" @click.stop="e => context.openExtendMenu(id, e)"><ArrowRight :size="11" />向后添加消化/循环配方</button>
    </div>

    <!-- 端口：每个物品一个连接点，标签显示精确期望净流量 -->
    <div class="node-ports" title="端口为精确期望净流量 /min">
      <div class="port-column is-in">
        <div v-for="port in data.inputs" :key="port.id" class="port-row" :title="formatExactTooltip(port.exact)">
          <Handle :id="port.id" type="target" :position="Position.Left" class="port-handle" :connectable="false" />
          <ItemIcon :name="port.name" :size="16" /><span class="port-name">{{ port.name }}</span><span class="port-rate type-display">{{ context.formatExact(port.exact, port.rate) }}</span>
        </div>
      </div>
      <div class="port-column is-out">
        <div v-for="port in data.outputs" :key="port.id" class="port-row" :title="formatExactTooltip(port.exact)">
          <span class="port-rate type-display">{{ context.formatExact(port.exact, port.rate) }}</span><span class="port-name">{{ port.name }}</span><ItemIcon :name="port.name" :size="16" />
          <Handle :id="port.id" type="source" :position="Position.Right" class="port-handle" :connectable="false" />
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped lang="scss">
// 元件外壳：右上 / 左下切角与图鉴面板一致，左侧色条区分节点类型与驱动锚点。
.factory-node { --chamfer: 10px; --accent: var(--ds-brand); position: relative; width: 244px; color: var(--ds-text-primary); font-size: 12px; isolation: isolate; transition: opacity 150ms; }
.factory-node::before, .factory-node::after { content: ''; position: absolute; z-index: -1; clip-path: polygon(0 0, calc(100% - var(--chamfer)) 0, 100% var(--chamfer), 100% 100%, var(--chamfer) 100%, 0 calc(100% - var(--chamfer))); }
.factory-node::before { inset: 0; background: var(--ds-border-default); transition: background-color 150ms; }
.factory-node::after { inset: 1px; background: var(--ds-bg-panel-elevated); }
.factory-node:hover::before { background: var(--ds-border-strong); }
.factory-node.is-anchor::before { background: color-mix(in srgb, var(--accent) 55%, var(--ds-border-default)); }
.factory-node.is-seed::before { background: var(--ds-success); }
.factory-node.is-related::before { background: color-mix(in srgb, var(--ds-brand) 68%, var(--ds-border-default)); }
.factory-node.is-related::after { background: color-mix(in srgb, var(--ds-bg-panel-elevated) 94%, var(--ds-brand)); }
.factory-node.is-selected::before { background: var(--ds-brand); }
.factory-node.is-dimmed { opacity: .32; }
.is-source { --accent: var(--ds-success); width: 214px; }
.is-target { --accent: var(--ds-warning); width: 214px; }
.is-target.is-derived { --accent: var(--ds-success); }
.is-leftover { --accent: var(--ds-error); width: 214px; }
.node-head { position: relative; display: flex; align-items: center; gap: 8px; border-bottom: 1px solid var(--ds-border-subtle); padding: 8px 8px 8px 12px; }
.node-head::before { content: ''; position: absolute; top: 9px; bottom: 9px; left: 0; width: 2px; background: var(--accent); }
.node-title { display: flex; min-width: 0; flex: 1; flex-direction: column; }
.node-title strong { overflow: hidden; font-size: 13px; font-weight: 600; line-height: 1.3; text-overflow: ellipsis; white-space: nowrap; }
.node-subtitle { overflow: hidden; color: var(--ds-text-muted); font-size: 10px; text-overflow: ellipsis; white-space: nowrap; }
.node-kind { display: inline-flex; align-items: center; gap: 3px; overflow: hidden; color: var(--ds-text-muted); font-size: 10px; letter-spacing: .02em; text-overflow: ellipsis; white-space: nowrap; }
.kind-icon { flex: 0 0 auto; color: var(--accent); }
.node-rate { display: flex; flex: 0 0 auto; flex-direction: column; align-items: flex-end; color: var(--accent); font-size: 12px; font-weight: 600; line-height: 1.2; white-space: nowrap; }
.node-rate .rate-label { color: var(--ds-text-muted); font-size: 9px; font-weight: 400; }
.node-rate small { margin-left: 1px; color: var(--ds-text-muted); font-size: 10px; font-weight: 400; }
.head-actions { display: flex; flex: 0 0 auto; align-items: center; gap: 1px; margin-right: -2px; }
.node-body { display: grid; gap: 6px; border-bottom: 1px solid var(--ds-border-subtle); padding: 8px 10px; font-size: 11px; color: var(--ds-text-secondary); }
.node-metrics { display: flex; align-items: baseline; gap: 6px; color: var(--ds-text-primary); }
.machine-count { font-size: 18px; font-weight: 700; line-height: 1; }
.machine-count small { margin-left: 1px; color: var(--ds-text-muted); font-size: 11px; }
.machine-name { min-width: 0; flex: 1; overflow: hidden; color: var(--ds-text-secondary); text-overflow: ellipsis; white-space: nowrap; }
.node-power { flex: 0 0 auto; color: var(--ds-text-muted); font-size: 11px; }
.anchor-row { display: flex; align-items: center; gap: 6px; padding: 3px 5px; border: 1px solid var(--ds-border-subtle); border-radius: 2px; background: var(--ds-hover-bg); }
.anchor-label { display: inline-flex; align-items: center; gap: 3px; color: var(--ds-text-secondary); font-size: 10.5px; white-space: nowrap; }
.anchor-input { width: 76px; flex: 1; }
.recycle-strip { display: flex; flex-wrap: wrap; align-items: center; gap: 4px; padding: 2px 5px; border: 1px dashed var(--ds-border-default); border-radius: 2px; color: var(--ds-text-secondary); font-size: 10px; }
.node-fields { display: grid; gap: 4px; }
.spray-row { display: flex; gap: 4px; }
.spray-row > .node-field { min-width: 0; flex: 1; }
.spray-row > .points { flex: 0 0 78px; }
.node-field :deep(.n-base-selection) { --n-font-size: 12px !important; --n-height: 22px !important; }
.node-foot { display: flex; justify-content: space-between; gap: 6px; color: var(--ds-text-muted); font-size: 10px; }
.node-foot .is-spray { color: var(--ds-brand); }
.node-derived-note { color: var(--ds-text-muted); font-size: 10.5px; }
.node-inline-actions { display: flex; align-items: center; justify-content: space-between; gap: 8px; }
.node-action { display: inline-flex; width: 20px; height: 20px; flex: 0 0 auto; align-items: center; justify-content: center; border: 0; border-radius: 2px; padding: 0; background: transparent; color: var(--ds-text-muted); cursor: pointer; opacity: 0; transition: opacity 150ms, background-color 150ms; }
.factory-node:hover .node-action, .node-action:focus-visible, .factory-node.is-seed .node-action.is-extend { opacity: 1; }
.node-action:hover:not(:disabled) { background: var(--ds-hover-bg); color: var(--ds-text-primary); }
.node-action.is-extend:hover:not(:disabled) { color: var(--ds-brand); }
.node-action:disabled { cursor: not-allowed; }
.node-link { display: inline-flex; align-items: center; gap: 3px; justify-self: start; border: 0; padding: 0; background: transparent; color: var(--ds-text-secondary); font-size: 11px; cursor: pointer; }
.node-link.is-accent { color: var(--accent); font-weight: 600; }
.node-link:hover:not(:disabled) { color: var(--ds-brand); }
.node-link:disabled { cursor: not-allowed; opacity: .5; }
.node-ports { display: flex; justify-content: space-between; gap: 8px; padding: 5px 0; }
.port-column { display: flex; min-width: 0; flex: 1; flex-direction: column; }
.port-column.is-out { align-items: flex-end; }
.port-row { position: relative; display: flex; height: 22px; max-width: 100%; align-items: center; gap: 4px; padding: 0 10px; }
.port-name { min-width: 0; overflow: hidden; color: var(--ds-text-secondary); font-size: 11px; text-overflow: ellipsis; white-space: nowrap; }
.port-rate { flex: 0 0 auto; color: var(--ds-text-primary); font-size: 11px; }
// 端口点：与节点描边同色的小方块，悬停端口行时提升为强调色。
.port-handle { width: 7px !important; height: 7px !important; min-width: 0 !important; min-height: 0 !important; border: 1px solid var(--ds-bg-panel-elevated) !important; border-radius: 1px !important; background: var(--ds-text-muted) !important; }
.is-in .port-handle { left: -4px !important; }
.is-out .port-handle { right: -4px !important; }
.port-row:hover .port-handle { background: var(--ds-brand) !important; }
</style>

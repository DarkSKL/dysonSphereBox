<script setup lang="ts">
import {ArrowRight, ArrowRightLeft, Factory, Lock, PackageOpen, Plus, Settings2, Trash2, Unlock, X} from '@lucide/vue'
import {computed} from 'vue'
import {sprayTiers, type QuantWorkspace} from '../../../composables/dysonSphere/useQuantWorkspace'
import {exactSelfRecycleRates, exactToInputText, formatExactTooltip} from '../../../pages/services/dysonSphere/factory-exact'
import type {FlowNodeData} from '../../../pages/services/dysonSphere/factory-graph'
import {defineResilientAsyncComponent} from '../../../utils/async-component'
import IconSelect from './icon-select.vue'
import ItemIcon from './item-icon.vue'
import {generationDebugOptions} from '../../../composables/dysonSphere/useGenerationTimeline'

const LatitudeGlobe = defineResilientAsyncComponent(() => import('./latitude-globe.vue'))
const props = defineProps<{w: QuantWorkspace; node: FlowNodeData | null}>()
const emit = defineEmits<{(event: 'clear'): void}>()

// 设备方块按类型单选；物流设备写入布局等级，生产设施写入对应配方的设备选择。
const beltTiles = [{label: '传送带', value: 1, icon: '传送带'}, {label: '高速传送带', value: 2, icon: '高速传送带'}, {label: '极速传送带', value: 3, icon: '急速传送带'}]
const inserterTiles = [{label: '分拣器', value: 1, icon: '分拣器'}, {label: '高速分拣器', value: 2, icon: '高速分拣器'}, {label: '极速分拣器', value: 3, icon: '极速分拣器'}, {label: '集装分拣器', value: 4, icon: '集装分拣器'}]
const sprayTiles = (mode: 1 | 2, effect: string) => sprayTiers.map(({value, icon}) => ({mode, points: value, icon, label: `${icon}（${effect}）`}))
const sprayRows = [
  {label: '增产剂 · 加速', tiles: [{mode: 0 as const, points: 0, icon: 'proliferator-disabled', label: '不喷涂'}, ...sprayTiles(1, '加速')]},
  {label: '额外产出', tiles: sprayTiles(2, '额外产出')},
]
const equipmentGroups = computed(() => [
  {key: 'belt', label: '传送带', tiles: beltTiles, selected: props.w.layout.beltLv as number | null, pick: (value: number) => { props.w.layout.beltLv = value }},
  {key: 'inserter', label: '分拣器', tiles: inserterTiles, selected: props.w.layout.inserterLv as number | null, pick: (value: number) => { props.w.layout.inserterLv = value }},
  {key: 'smelter', label: '熔炉', tiles: props.w.machineChoices(1), selected: props.w.selectedMachine(1), pick: (value: number) => props.w.selectMachine(1, value)},
  {key: 'assembler', label: '工作台', tiles: props.w.machineChoices(4), selected: props.w.selectedMachine(4), pick: (value: number) => props.w.selectMachine(4, value)},
  {key: 'lab', label: '矩阵研究站', tiles: props.w.machineChoices(15), selected: props.w.selectedMachine(15), pick: (value: number) => props.w.selectMachine(15, value)},
  {key: 'chemical', label: '化工厂', tiles: props.w.machineChoices(2), selected: props.w.selectedMachine(2), pick: (value: number) => props.w.selectMachine(2, value)},
].filter(group => group.tiles.length > 0))
// 生成选项使用设施或物品图标；带模式限制的选项只在对应布局下可用。
type FacilityFlag = 'needPower' | 'enableFlowMonitor' | 'enableIntermediateBuffer' | 'requestStationWarpers'
type FacilityToggle = {key: FacilityFlag; label: string; icon: string; hint?: string; mode?: number}
const facilityToggles: FacilityToggle[] = [
  {key: 'needPower', label: '供电设施', icon: '电力感应塔'},
  {key: 'enableFlowMonitor', label: '流速监测器', icon: '流速监测器'},
  {key: 'requestStationWarpers', label: '请求翘曲器', icon: '空间翘曲器', mode: 4, hint: '有星际供应或需求的塔向外星补货，专用货槽上限 500 个。塔已有翘曲器业务时复用该货槽。'},
  {key: 'enableIntermediateBuffer', label: '中转缓存', icon: '小型储物仓', hint: '在产物主带旁增加缓存箱/储液罐：箱子从同一主带取料、补回，主带保持直通；储液罐采用优先直行的溢流旁路。超密度布局会预留箱罐顶部扩建空间。缓存速度不限制主带运力，有限库存只缓解短时积压，持续过剩仍需外运。'},
]
// 悬停提示带当前状态；中转缓存附带原勾选项下的缓存说明。
const facilityDisabled = (facility: FacilityToggle): boolean => facility.mode !== undefined && props.w.mode !== facility.mode
const facilityTitle = (facility: FacilityToggle): string => facilityDisabled(facility)
  ? `${facility.label}（仅星际物流塔模式可用）`
  : `${facility.label}：${props.w.layout[facility.key] ? '已开启' : '已关闭'}${facility.hint ? `。${facility.hint}` : ''}`
const merges = [{label: '纵向单列', value: 1, icon: ''}, {label: '按宽度换列', value: 2, icon: ''}]
// =============== 存档物流站输出层数（点击循环计数） ===============
// 说明：仅行星内/星际物流塔模式生效；默认 1 层（未升级、无角标），每次点击依次切至 2 → 3 → 4 层，满 4 层后再点归零恢复 1 层未升级。
const stationPilerDisabled = computed(() => props.w.mode !== 3 && props.w.mode !== 4)
const stationPilerLevel = computed(() => {
  const raw = Math.trunc(props.w.layout.stationInputPilerLevel || 1)
  return raw >= 2 && raw <= 4 ? raw : 1
})
const stationPilerActive = computed(() => !stationPilerDisabled.value && stationPilerLevel.value > 1)
const cycleStationPilerLevel = (): void => {
  if (stationPilerDisabled.value) return
  const current = stationPilerLevel.value
  props.w.layout.stationInputPilerLevel = current <= 1 ? 2 : current >= 4 ? 1 : current + 1
}
const stationPilerTitle = computed(() => {
  if (stationPilerDisabled.value) return '存档物流站输出层数（仅行星内/星际物流塔模式可用）'
  const level = stationPilerLevel.value
  if (level <= 1) return '存档物流站输出层数：1 层（未升级）。点击切换为 2 层（科技 1 级）'
  if (level < 4) return `存档物流站输出层数：${level} 层（科技 ${level - 1} 级）。点击切换为 ${level + 1} 层`
  return '存档物流站输出层数：4 层（科技 3 级 · 已满）。再次点击归零恢复 1 层（未升级）'
})
const densityOptions: {label: string; value: 'standard' | 'dense'; code: string}[] = [{label: '普通', value: 'standard', code: 'STD'}, {label: '超密度', value: 'dense', code: 'DENSE'}]
// 超密度经纬位置由球体选择器呈现；纬带几何来自后端选项，未提供选项时值为空以显示占位提示。
const latitudeZone = computed({
  get: () => props.w.denseLatitudeOptions.length ? props.w.denseLatitudeZone : null,
  set: (value: string | null | undefined) => { if (typeof value === 'string') props.w.denseLatitudeZone = value },
})
const surfaceModes = [{label: '自动模式', value: 'autoTropic', icon: ''}, {label: '旧平面兼容', value: 'planar', icon: ''}]
// 旧工作区的指定纬圈值在界面上归一到自动策略；后端仍保留旧值读取兼容。
const surfaceMode = computed({
  get: () => props.w.surfaceLayout.mode === 'explicitTropic' ? 'autoTropic' : props.w.surfaceLayout.mode,
  set: (value: string | number | null) => { props.w.surfaceLayout.mode = String(value ?? 'autoTropic') },
})

// 选中节点对应的配方与配置；产线节点优先按 recipeId 匹配，兼容同产物多配方并存场景。
const recipe = computed(() => props.node?.production ? props.w.recipeById(props.node.production.recipeId) : (props.node ? props.w.selectedRecipe(props.node.itemId) : null))
const override = computed(() => props.w.overrideFor(recipe.value))
const production = computed(() => props.node?.production)
const capacity = computed(() => props.node?.capacity)
const selfRecycles = computed(() => exactSelfRecycleRates(production.value))
const quickDownstream = computed(() => props.node ? props.w.downstreamRecipes(props.node.itemId).slice(0, 6) : [])
const extensionRoleLabel: Record<'forward' | 'consume' | 'cycle', string> = {forward: '正向', consume: '消化', cycle: '闭环'}
const nodeKindHeader = computed(() => {
  const n = props.node
  if (!n) return ''
  if (n.isSeedInput) return '原输入起点（草稿）'
  if (n.kind === 'source') {
    if (n.fixedSupply?.mode === 'exact') return '定量原输入 · 正向吃满'
    if (n.fixedSupply?.mode === 'cap') return '限量配额 · 不足补产'
    return n.externalSource ? '指定外部供应' : '外部原料'
  }
  if (n.kind === 'target') {
    if (n.derivedTarget && !n.hasExplicitTarget) return '正算派生交付'
    if (n.derivedTarget && n.hasExplicitTarget) return '目标 + 正算增量'
    return '目标产物'
  }
  if (n.kind === 'leftover') return '持续过剩副产物'
  if (n.pinnedRecipe) return '锁定台数产线'
  if (n.isExtension) return '向后扩展产线'
  return '产线'
})
const importedRows = computed(() => {
  const rows = new Map<number, {recipeId: number; count: number; first: number; outputs: string}>()
  for (const machine of props.w.inspection?.machines ?? []) {
    const existing = rows.get(machine.recipeId)
    if (existing) existing.count++
    else rows.set(machine.recipeId, {recipeId: machine.recipeId, count: 1, first: machine.buildingIndex, outputs: machine.outputs.map(output => props.w.itemName(output.itemId)).join('、')})
  }
  return [...rows.values()]
})
</script>

<template>
  <!-- ~ 格式面板 -->
  <!-- * 说明：类似 draw.io 右侧格式面板；未选节点时编辑全局计算与布局参数，选中节点时编辑该元件 -->
  <!-- * 交互：所有修改立即写入工作区请求，由自动量化与生成刷新画布和预览 -->
  <!-- * 依赖：工作区请求状态；节点数据来自量化快照 -->
  <!-- * 边界：导入回放为只读，只提供转为量化目标的入口 -->
  <aside class="inspector" aria-label="参数面板">
    <!-- 导入回放 -->
    <template v-if="w.replay && w.inspection">
      <header class="inspector-head"><span>{{ w.sourceName }} · 只读回放</span></header>
      <div class="inspector-body">
        <div class="metric-grid ds-bracket"><div><span>建筑</span><strong class="type-display">{{ w.inspection.summary.buildingCount }}</strong></div><div><span>制造设备</span><strong class="type-display">{{ w.inspection.machines.length }}</strong></div></div>
        <div class="list">
          <button v-for="row in importedRows" :key="row.recipeId" type="button" class="list-row" :class="{'is-active': w.selectedBuildings.includes(row.first)}" @click="w.selectedBuildings = [row.first]"><span class="row-main">{{ row.outputs }}</span><span class="row-value type-display">× {{ row.count }}</span></button>
        </div>
        <h3>未喷涂理论产出</h3>
        <div class="list"><div v-for="output in w.inspection.outputs" :key="output.itemId" class="list-row"><ItemIcon :name="output.name" :size="18" /><span class="row-main">{{ output.name }}</span><span class="row-value type-display">{{ w.number(output.ratePerMinute) }}</span></div></div>
        <n-alert v-if="w.inspection.unknownIds.length" type="warning" class="inline-alert">无法识别的原型：{{ w.inspection.unknownIds.join('、') }}</n-alert>
        <n-button size="small" type="primary" block @click="w.recalculateImport"><template #icon><ArrowRightLeft :size="14" /></template>转为量化目标</n-button>
      </div>
    </template>

    <!-- 选中节点 -->
    <template v-else-if="node">
      <header class="inspector-head"><ItemIcon :name="node.title" :size="22" /><span class="head-title"><small>{{ nodeKindHeader }}</small>{{ node.recipeName && node.recipeName !== node.title ? node.recipeName : node.title }}</span><button type="button" class="icon-button" aria-label="返回全局参数" @click="emit('clear')"><X :size="14" /></button></header>
      <div class="inspector-body">
        <template v-if="node.kind === 'production' && production">
          <div class="metric-grid ds-bracket">
            <div :title="formatExactTooltip(production.outputExact)"><span>期望净产出</span><strong class="type-display">{{ w.formatExact(production.outputExact, production.outputCount) }}<small>/min</small></strong></div>
            <div :title="formatExactTooltip(capacity?.outputPerMinuteExact)"><span>配置满负荷净产出</span><strong class="type-display">{{ capacity ? w.formatExact(capacity.outputPerMinuteExact, capacity.outputPerMinute) : '—' }}<small v-if="capacity">/min</small></strong></div>
            <div><span>设备</span><strong class="type-display">{{ production.machineCount }}<small>台</small></strong></div>
            <div :title="formatExactTooltip(capacity?.utilizationExact)"><span>满足期望所需负载</span><strong class="type-display">{{ capacity ? w.number(capacity.utilization * 100) : '—' }}<small v-if="capacity">%</small></strong></div>
            <div :title="formatExactTooltip(capacity?.outputPerMachinePerMinuteExact)"><span>单机净产出</span><strong class="type-display">{{ capacity ? w.formatExact(capacity.outputPerMachinePerMinuteExact, capacity.outputPerMachinePerMinute) : '—' }}<small v-if="capacity">件/min</small></strong></div>
            <div :title="formatExactTooltip(capacity?.cyclesPerMinuteExact)"><span>单机等效配方循环</span><strong class="type-display">{{ capacity ? w.formatExact(capacity.cyclesPerMinuteExact, capacity.cyclesPerMinute) : '—' }}<small v-if="capacity">次/min</small></strong></div>
            <div :title="formatExactTooltip(production.powerMwExact)"><span>期望工作功耗</span><strong class="type-display">{{ w.formatExact(production.powerMwExact, production.powerMw) }}<small>MW</small></strong></div>
            <div :title="formatExactTooltip(capacity?.powerMwExact)"><span>满负荷工作功耗</span><strong class="type-display">{{ capacity ? w.formatExact(capacity.powerMwExact, capacity.powerMw) : '—' }}<small v-if="capacity">MW</small></strong></div>
          </div>
          <div v-if="selfRecycles.length" class="self-recycle-box">
            <h3>本地自回流（净量已抵消）</h3>
            <div class="list">
              <div v-for="item in selfRecycles" :key="item.itemId" class="list-row" :title="`内部回流精确分数：${item.fraction}/min`"><ItemIcon :name="item.name" :size="16" /><span class="row-main">{{ item.name }}</span><span class="row-value type-display">{{ item.decimal }}<small>/min</small></span></div>
            </div>
          </div>
          <div v-if="node.pinnedRecipe" class="pin-editor">
            <label class="field">锁定台数（正向推动）<n-input-number size="small" :value="node.pinnedRecipe.machineCount ?? production.machineCount" :min="1" :max="100000" :precision="0" @update:value="value => value && w.updatePinnedRecipe(production!.recipeId, value)"><template #suffix>台</template></n-input-number></label>
            <n-button size="tiny" secondary block @click="w.unpinRecipe(production.recipeId)"><template #icon><Unlock :size="12" /></template>取消台数锁定</n-button>
          </div>
          <n-button v-else size="small" secondary block @click="w.pinRecipe(production.recipeId, production.mainItemId, production.machineCount)"><template #icon><Lock :size="13" /></template>锁定当前台数（{{ production.machineCount }} 台）</n-button>
          <p v-if="capacity" class="capacity-hint">蓝图机器带按每行整数设备的配置满负荷毛流标注，拆行后合计对应当前配置；有本地回流时，机器带毛流与此处主产物净产能不同。外部边界与跨产线线路保留期望净流分配，不代表全厂可同时满负荷。满负荷要求原料、增产剂、电力和出货畅通，游戏实际产量仍需验证。等效配方循环不一定等于游戏面板次数，也不等于物品数量。</p>
          <p v-else class="capacity-hint">此方案未提供满负荷数据，请重新计算；不以期望产量代替。</p>
          <label v-if="!node.isExtension && !node.pinnedRecipe" class="field">配方<IconSelect size="small" :value="w.itemRecipeChoices[w.itemName(node.itemId)] ?? 1" :options="w.recipeOptions(node.itemId)" @update:value="value => w.updateRecipe(node!.itemId, Number(value))" /></label>
          <label class="field">设备<IconSelect size="small" :value="override.building" :options="w.buildingOptions(recipe)" @update:value="value => w.updateOverride(recipe, {building: Number(value)})" /></label>
          <div class="field-row">
            <label class="field">喷涂<IconSelect size="small" :value="override.productionMode" :options="w.sprayModes(recipe)" @update:value="value => w.updateOverride(recipe, {productionMode: Number(value)})" /></label>
            <label class="field">点数<IconSelect size="small" :value="override.increasePoints" :options="w.pointOptions" :disabled="!override.productionMode" @update:value="value => w.updateOverride(recipe, {increasePoints: Number(value)})" /></label>
          </div>
          <p v-if="override.productionMode > 0" class="capacity-hint">重新生成时会按量化喷涂配置包含喷涂设备、供剂支路和外部增产剂入口；入口仍需在游戏内接入持续供料。</p>
          <h3>期望输入 · 净流量 /min</h3>
          <div class="list"><div v-for="port in node.inputs" :key="port.id" class="list-row" :title="formatExactTooltip(port.exact)"><ItemIcon :name="port.name" :size="18" /><span class="row-main">{{ port.name }}</span><span class="row-value type-display">{{ w.formatExact(port.exact, port.rate) }}</span></div></div>
          <h3>期望输出 · 净流量 /min</h3>
          <div class="list"><div v-for="port in node.outputs" :key="port.id" class="list-row" :title="formatExactTooltip(port.exact)"><ItemIcon :name="port.name" :size="18" /><span class="row-main">{{ port.name }}</span><span class="row-value type-display">{{ w.formatExact(port.exact, port.rate) }}</span></div></div>
          <template v-if="capacity">
            <h3>设备满负荷输入 · 净流量 /min</h3>
            <div class="list"><div v-for="item in capacity.inputs" :key="item.itemId" class="list-row" :title="formatExactTooltip(item.exact)"><ItemIcon :name="item.name" :size="18" /><span class="row-main">{{ item.name }}</span><span class="row-value type-display">{{ w.formatExact(item.exact, item.ratePerMinute) }}</span></div><span v-if="!capacity.inputs?.length" class="capacity-hint">无净输入</span></div>
            <h3>设备满负荷输出 · 净流量 /min</h3>
            <div class="list"><div v-for="item in capacity.outputs" :key="item.itemId" class="list-row" :title="formatExactTooltip(item.exact)"><ItemIcon :name="item.name" :size="18" /><span class="row-main">{{ item.name }}</span><span class="row-value type-display">{{ w.formatExact(item.exact, item.ratePerMinute) }}</span></div><span v-if="!capacity.outputs?.length" class="capacity-hint">无净输出</span></div>
            <n-collapse class="capacity-details"><n-collapse-item title="查看满负荷机器毛物料" name="gross">
              <p class="capacity-hint">毛物料包括回流物料和供剂，不等于物流图的净流量。</p>
              <h3>毛输入 /min</h3>
              <div class="list"><div v-for="item in capacity.grossInputs" :key="item.itemId" class="list-row" :title="formatExactTooltip(item.exact)"><ItemIcon :name="item.name" :size="18" /><span class="row-main">{{ item.name }}</span><span class="row-value type-display">{{ w.formatExact(item.exact, item.ratePerMinute) }}</span></div><span v-if="!capacity.grossInputs?.length" class="capacity-hint">无毛输入</span></div>
              <h3>毛输出 /min</h3>
              <div class="list"><div v-for="item in capacity.grossOutputs" :key="item.itemId" class="list-row" :title="formatExactTooltip(item.exact)"><ItemIcon :name="item.name" :size="18" /><span class="row-main">{{ item.name }}</span><span class="row-value type-display">{{ w.formatExact(item.exact, item.ratePerMinute) }}</span></div><span v-if="!capacity.grossOutputs?.length" class="capacity-hint">无毛输出</span></div>
            </n-collapse-item></n-collapse>
          </template>
          <n-button v-if="node.isExtension" size="small" block secondary type="error" @click="w.removeExtension(production.recipeId); emit('clear')"><template #icon><Trash2 :size="14" /></template>移除此扩展产线</n-button>
          <n-button v-else size="small" block secondary @click="w.toggleExternal(node.itemId, true)">改为外部供应</n-button>
        </template>
        <template v-else-if="node.kind === 'target'">
          <template v-if="node.derivedTarget && !node.hasExplicitTarget">
            <div class="metric-grid single ds-bracket"><div :title="formatExactTooltip(node.expectedExact)"><span>正算派生交付</span><strong class="type-display">{{ w.formatExact(node.expectedExact, node.expectedRate) }}<small>/min</small></strong></div></div>
            <p class="capacity-hint">此产出由上游定量原输入或锁定产线正向推算得到。可在画布右键继续向后多跳扩展，或提升为显式需求锚点。</p>
            <n-button size="small" block secondary @click="w.promoteDerivedTarget(node.itemId)"><template #icon><Plus :size="14" /></template>提升为显式需求目标</n-button>
            <n-button size="small" block secondary @click="w.convertTargetToSeedInput(node.itemId); emit('clear')"><template #icon><PackageOpen :size="14" /></template>截断上游转为原输入起点</n-button>
          </template>
          <template v-else>
            <label class="field">期望目标产量<n-input-number size="small" :value="node.expectedRate" :min="0.000001" :max="1000000000" :show-button="false" @update:value="value => value && w.setTargetRate(node!.itemId, value)"><template #suffix>/min</template></n-input-number></label>
            <p class="capacity-hint">此处是期望需求；右击画布上的目标卡片可向后接续新配方，或截断上游转为原输入向后扩展。</p>
            <n-button size="small" block secondary @click="w.convertTargetToSeedInput(node.itemId); emit('clear')"><template #icon><PackageOpen :size="14" /></template>截断上游转为原输入起点</n-button>
            <n-button size="small" block secondary :disabled="!w.canRemoveTarget" @click="w.removeTarget(node.itemId); emit('clear')"><template #icon><Trash2 :size="14" /></template>移除目标</n-button>
          </template>
        </template>
        <template v-else-if="node.kind === 'source'">
          <template v-if="node.isSeedInput && node.fixedSupply">
            <label class="field">原输入起点速率<n-input-number size="small" :value="node.fixedSupply.ratePerMinute" :min="0.000001" :max="1000000000" :show-button="false" @update:value="value => value && w.updateSeedInput(node!.itemId, {ratePerMinute: value})"><template #suffix>/min</template></n-input-number></label>
            <div class="mode-switch">
              <button type="button" class="mode-pill" :class="{'is-active': node.fixedSupply.mode === 'exact'}" @click="w.updateSeedInput(node.itemId, {mode: 'exact'})">正向吃满</button>
              <button type="button" class="mode-pill" :class="{'is-active': node.fixedSupply.mode === 'cap'}" @click="w.updateSeedInput(node.itemId, {mode: 'cap'})">限量配额</button>
            </div>
            <p class="capacity-hint">此卡片尚未挂载下游消费配方。点击下方推荐配方或在画布上右击卡片即可向后生长产线。</p>
            <template v-if="quickDownstream.length">
              <h3>快捷向后扩展</h3>
              <div class="list">
                <button v-for="opt in quickDownstream" :key="opt.recipeId" type="button" class="list-row" @click="w.extendForwardConsume(node.itemId, opt)">
                  <ItemIcon :name="opt.mainItemName" :size="18" /><span class="row-main">{{ opt.recipeName }}</span><ArrowRight :size="12" />
                </button>
              </div>
            </template>
            <n-button size="small" block secondary type="error" @click="w.removeSeedInput(node.itemId); emit('clear')"><template #icon><Trash2 :size="14" /></template>移除原输入起点</n-button>
          </template>
          <template v-else-if="node.fixedSupply">
            <label class="field">供给约束速率<n-input-number size="small" :value="node.fixedSupply.ratePerMinute" :min="0.000001" :max="1000000000" :show-button="false" @update:value="value => value && w.setFixedSupply(node!.itemId, value, node!.fixedSupply!.mode)"><template #suffix>/min</template></n-input-number></label>
            <div class="mode-switch">
              <button type="button" class="mode-pill" :class="{'is-active': node.fixedSupply.mode === 'exact'}" @click="w.setFixedSupply(node.itemId, node.fixedSupply.ratePerMinute, 'exact', node.fixedSupply.rateExact)">正向吃满</button>
              <button type="button" class="mode-pill" :class="{'is-active': node.fixedSupply.mode === 'cap'}" @click="w.setFixedSupply(node.itemId, node.fixedSupply.ratePerMinute, 'cap', node.fixedSupply.rateExact)">限量配额</button>
            </div>
            <p class="capacity-hint">{{ node.fixedSupply.mode === 'exact' ? '正向吃满模式：严格消耗全部原输入并向后推算下游产出。' : '限量配额模式：优先吃满外供配额，不足部分自动本地补产。' }}</p>
            <n-button size="small" block secondary @click="w.removeFixedSupply(node.itemId)"><template #icon><Unlock :size="14" /></template>取消供给约束</n-button>
          </template>
          <template v-else>
            <div class="metric-grid single ds-bracket"><div :title="formatExactTooltip(node.expectedExact)"><span>期望外部供应</span><strong class="type-display">{{ w.formatExact(node.expectedExact, node.expectedRate) }}<small>/min</small></strong></div></div>
            <n-button size="small" block secondary @click="w.setFixedSupply(node.itemId, node.expectedExact ? node.expectedRate : (node.expectedRate || 60), 'exact', exactToInputText(node.expectedExact))"><template #icon><Lock :size="14" /></template>锁定为定量原输入</n-button>
            <n-button v-if="w.isExternal(node.itemId)" size="small" block secondary @click="w.toggleExternal(node.itemId, false)">改为本地生产</n-button>
          </template>
        </template>
        <template v-else>
          <div class="metric-grid single ds-bracket"><div :title="formatExactTooltip(node.expectedExact)"><span>预计剩余</span><strong class="type-display">{{ w.formatExact(node.expectedExact, node.expectedRate) }}<small>/min</small></strong></div></div>
          <p class="capacity-hint">这是每分钟持续过剩的产物。可点击下方下游消化/闭环配方自动消解余量，或连接外部接收设施。</p>
          <template v-if="quickDownstream.length">
            <h3>下游消化 / 闭环配方</h3>
            <div class="list">
              <button v-for="opt in quickDownstream" :key="opt.recipeId" type="button" class="list-row" @click="w.extendForwardConsume(node.itemId, opt, opt.isSelfLoop ? 'cycle' : 'consume')">
                <ItemIcon :name="opt.mainItemName" :size="18" /><span class="row-main">{{ opt.recipeName }}</span><ArrowRight :size="12" />
              </button>
            </div>
          </template>
          <n-button size="small" block secondary @click="w.addTargetItem(node.itemId, node.expectedRate, exactToInputText(node.expectedExact))">列为交付目标</n-button>
        </template>
      </div>
    </template>

    <!-- 全局参数 -->
    <template v-else>
      <header class="inspector-head"><Settings2 :size="15" /><span class="head-title">计算与布局</span></header>
      <div class="inspector-body">
        <!-- 目标：图标 + 名称 + 速率一行，速率直接输入；物品库或画布中添加，名称可下拉更换 -->
        <h3>期望目标<span class="count">{{ w.targets.length }}</span></h3>
        <div class="target-list">
          <div v-for="target in w.targets" :key="target.key" class="target-card ds-bracket">
            <ItemIcon :name="target.itemId ? w.itemName(target.itemId) : ''" :size="26" />
            <div class="target-main">
              <IconSelect :value="target.itemId" filterable :options="w.targetOptionsFor(target.itemId)" :icon-size="0" placeholder="选择物品" class="target-item" aria-label="目标物品" @update:value="v => w.setTargetItem(target.key, v === null ? null : Number(v))" />
              <n-input-number v-model:value="target.ratePerMinute" size="tiny" :min="0.000001" :max="1000000000" :show-button="false" class="target-rate" aria-label="期望目标产量" @update:value="target.rateExact = undefined"><template #suffix>/min</template></n-input-number>
            </div>
            <button type="button" class="icon-button" :disabled="!w.canRemoveTarget" aria-label="移除目标" @click="target.itemId ? w.removeTarget(target.itemId) : w.targets.splice(w.targets.indexOf(target), 1)"><X :size="13" /></button>
          </div>
          <button type="button" class="target-add" :disabled="w.targets.length >= 100" @click="w.addTarget">＋ 添加目标</button>
        </div>

        <!-- 定量原输入与待扩展起点 -->
        <template v-if="w.fixedSupplies.length || w.seedInputs.length">
          <h3><PackageOpen :size="13" />定量原输入<span class="count">{{ w.fixedSupplies.length + w.seedInputs.length }}</span></h3>
          <div class="target-list">
            <div v-for="supply in w.fixedSupplies" :key="`fs-${supply.key}`" class="supply-row">
              <ItemIcon :name="w.itemName(supply.itemId)" :size="20" />
              <div class="supply-main">
                <span class="supply-name">{{ w.itemName(supply.itemId) }}<button type="button" class="mini-mode" @click="w.setFixedSupply(supply.itemId, supply.ratePerMinute, supply.mode === 'exact' ? 'cap' : 'exact', supply.rateExact)">{{ supply.mode === 'exact' ? '吃满' : '配额' }}</button></span>
                <n-input-number size="tiny" :value="supply.ratePerMinute" :min="0.000001" :max="1000000000" :show-button="false" class="target-rate" @update:value="v => v && w.setFixedSupply(supply.itemId, v, supply.mode)"><template #suffix>/min</template></n-input-number>
              </div>
              <button type="button" class="icon-button" aria-label="移除定量原输入" @click="w.removeFixedSupply(supply.itemId)"><X :size="13" /></button>
            </div>
            <div v-for="seed in w.seedInputs" :key="`seed-${seed.key}`" class="supply-row is-seed">
              <ItemIcon :name="w.itemName(seed.itemId)" :size="20" />
              <div class="supply-main">
                <span class="supply-name">{{ w.itemName(seed.itemId) }}<em class="mini-draft">待扩展</em></span>
                <n-input-number size="tiny" :value="seed.ratePerMinute" :min="0.000001" :max="1000000000" :show-button="false" class="target-rate" @update:value="v => v && w.updateSeedInput(seed.itemId, {ratePerMinute: v})"><template #suffix>/min</template></n-input-number>
              </div>
              <button type="button" class="icon-button" aria-label="移除草稿原输入" @click="w.removeSeedInput(seed.itemId)"><X :size="13" /></button>
            </div>
          </div>
        </template>

        <!-- 锁定产线台数 -->
        <template v-if="w.pinnedRecipes.length">
          <h3><Lock :size="13" />锁定产线<span class="count">{{ w.pinnedRecipes.length }}</span></h3>
          <div class="chip-list">
            <span v-for="pin in w.pinnedRecipes" :key="pin.key" class="supply-chip">
              <ItemIcon :name="w.itemName(pin.mainItemId)" :size="16" />
              <span>{{ w.recipeNameById(pin.recipeId) || w.itemName(pin.mainItemId) }} · {{ pin.machineCount ? `${pin.machineCount}台` : `定速 ${pin.rateExact ?? pin.ratePerMinute}/min` }}</span>
              <button type="button" class="chip-remove" aria-label="取消产线锁定" @click="w.unpinRecipe(pin.recipeId)"><X :size="11" /></button>
            </span>
          </div>
        </template>

        <!-- 向后扩展配方 -->
        <template v-if="w.extensions.length">
          <h3>向后扩展配方<span class="count">{{ w.extensions.length }}</span></h3>
          <div class="chip-list">
            <span v-for="ext in w.extensions" :key="ext.key" class="supply-chip">
              <ItemIcon :name="w.itemName(ext.mainItemId)" :size="16" />
              <span>{{ w.recipeNameById(ext.recipeId) || w.itemName(ext.mainItemId) }} · {{ extensionRoleLabel[ext.role] }}</span>
              <button type="button" class="chip-remove" aria-label="移除扩展配方" @click="w.removeExtension(ext.recipeId)"><X :size="11" /></button>
            </span>
          </div>
        </template>

        <h3 v-if="!w.automaticSurface">计算</h3>
        <div v-if="!w.automaticSurface" class="field-row">
          <label class="field">小数位<n-input-number v-model:value="w.fixedNum" size="small" :min="0" :max="8" :precision="0" /></label>
        </div>
        <div v-if="!w.automaticSurface" class="field-row">
          <label class="field">占地权重<n-input-number v-model:value="w.spaceCost" size="small" :min="0" /></label>
          <label class="field">电力权重<n-input-number v-model:value="w.powerCost" size="small" :min="0" /></label>
        </div>
        <template v-if="w.mineralized.length">
          <h3><PackageOpen :size="13" />外部供应<span class="count">{{ w.mineralized.length }}</span></h3>
          <div class="chip-list">
            <span v-for="name in w.mineralized" :key="name" class="supply-chip"><ItemIcon :name="name" :size="16" />{{ name }}<button type="button" class="chip-remove" :aria-label="`${name} 改为本地生产`" @click="w.mineralized = w.mineralized.filter(value => value !== name)"><X :size="11" /></button></span>
          </div>
        </template>

        <h3><Factory :size="13" />蓝图布局</h3>
        <!-- ~ 密度切换 -->
        <!-- * 说明：密度独立于运输模式；交互：左右二选一滑块，超密度下球面策略原位替换为经纬位置选择，沿用现有任务替代生成；依赖：工作区 density；边界：试验规则不承诺所有设备或游戏放置。 -->
        <div class="field">布局密度
          <!-- 滑块使用全局括角：常亮括线随选中项平移，底部品牌色光条标示当前通道。 -->
          <div class="density-segment" :class="{'is-dense': w.density === 'dense'}" role="radiogroup" aria-label="布局密度">
            <i class="density-thumb ds-bracket" aria-hidden="true" />
            <button v-for="option in densityOptions" :key="option.value" type="button" role="radio" class="density-option" :class="{'is-active': w.density === option.value}" :aria-checked="w.density === option.value" @click="w.density = option.value">{{ option.label }}<small>{{ option.code }}</small></button>
          </div>
        </div>
        <!-- ~ 设备类型 -->
        <!-- * 各组从工作区读取设备选项，切换后触发已有的量化与生成流程。 -->
        <div v-for="group in equipmentGroups" :key="group.key" class="field equip-field">{{ group.label }}
          <div class="tile-group" role="radiogroup" :aria-label="group.label">
            <button v-for="tile in group.tiles" :key="tile.value" type="button" role="radio" class="tile" :class="{'is-active': group.selected === tile.value}" :aria-checked="group.selected === tile.value" :title="tile.label" :aria-label="tile.label" @click="group.pick(tile.value)"><ItemIcon :name="tile.icon" :size="22" /></button>
          </div>
        </div>
        <!-- ~ 全局喷涂：两行共用一个单选组，三个等级上下对齐；选中产线后仍可逐配方调整。 -->
        <div class="spray-presets" role="radiogroup" aria-label="增产剂">
          <div v-for="row in sprayRows" :key="row.label" class="field equip-field">
            <span>{{ row.label }}</span>
            <div class="tile-group">
              <label v-for="tile in row.tiles" :key="tile.points" class="tile spray-tile" :title="tile.label">
                <input type="radio" name="factory-global-spray" :aria-label="tile.label"
                       :checked="w.selectedSpray?.mode === tile.mode && w.selectedSpray.points === tile.points"
                       :disabled="!w.sprayAvailable(tile.mode)" @change="w.selectSpray(tile.mode, tile.points)" />
                <ItemIcon :name="tile.icon" :size="22" />
              </label>
            </div>
          </div>
        </div>
        <!-- ~ 生成选项 -->
        <!-- * 说明：图标按钮控制附加设施、星际塔补货及物流站集装输出层数。 -->
        <!-- * 交互：前四项点击开关切换；第五项集装图标点击循环计数（未升级 → 2 → 3 → 4 → 归零恢复未升级）并显示角标。 -->
        <!-- * 依赖：facilityToggles 与 stationInputPilerLevel 读写布局选项；工作区模式决定星际补货与物流站集装是否可用。 -->
        <!-- * 边界：附加设施、补货与集装层数仅影响生成蓝图。 -->
        <h3>生成选项</h3>
        <div class="tile-group toggle-group" role="group" aria-label="生成选项">
          <button v-for="facility in facilityToggles" :key="facility.key" type="button" class="tile" :class="{'is-active': !facilityDisabled(facility) && w.layout[facility.key]}" :disabled="facilityDisabled(facility)" :aria-pressed="!facilityDisabled(facility) && w.layout[facility.key]" :title="facilityTitle(facility)" :aria-label="facility.label" @click="w.layout[facility.key] = !w.layout[facility.key]"><ItemIcon :name="facility.icon" :size="22" /></button>
          <button
            type="button"
            class="tile counter-tile"
            :class="{'is-active': stationPilerActive}"
            :disabled="stationPilerDisabled"
            :aria-pressed="stationPilerActive"
            :title="stationPilerTitle"
            :aria-label="`存档物流站输出层数，当前 ${stationPilerLevel} 层`"
            @click="cycleStationPilerLevel"
          >
            <ItemIcon name="自动集装机" :size="22" />
            <span v-if="stationPilerActive" class="tile-badge type-display" aria-hidden="true">{{ stationPilerLevel }}</span>
          </button>
        </div>
        <template v-if="w.density === 'dense'">
          <!-- 经纬位置来自后端能力目录；旧后端不提供伪造选项。 -->
          <div class="field">经纬位置
            <LatitudeGlobe v-model:value="latitudeZone" :options="w.denseLatitudeOptions" :disabled="w.loadingDataset || !w.denseLatitudeOptions.length" :placeholder="w.loadingDataset ? '读取位置…' : '后端需更新'" />
          </div>
          <p v-if="w.denseLatitudeError && !w.loadingDataset" class="region-error" role="alert">{{ w.denseLatitudeError }}</p>
          <p v-else-if="w.denseLatitudeOption" class="surface-hint">{{ w.denseLatitudeOption.description }}</p>
        </template>
        <template v-else>
          <div class="field-row">
            <label class="field">球面策略<IconSelect v-model:value="surfaceMode" size="small" :options="surfaceModes" /></label>
          </div>
          <n-checkbox v-if="w.automaticSurface" v-model:checked="w.surfaceLayout.expandAdjacent" size="small">容量不足时将后续产线扩展到邻圈</n-checkbox>
        </template>
        <div class="field-row">
          <label v-if="w.density !== 'dense' && !w.automaticSurface" class="field">单列机器<n-input-number v-model:value="w.layout.maxMachineInALine" size="small" :min="1" :max="200" /></label>
          <label class="field">研究站层数<n-input-number v-model:value="w.layout.maxLays" size="small" :min="1" :max="15" /></label>
        </div>
        <!-- ~ 调试模式 -->
        <!-- * 说明：开启后显示右侧生成事件时间流；关闭时隐藏时间流，并且不再请求预览差量事件。 -->
        <div class="switch-row"><span>调试模式<small>显示生成事件</small></span><n-switch v-model:value="generationDebugOptions.debugMode" size="small" aria-label="调试模式" /></div>
        <div v-if="w.density !== 'dense' && !w.automaticSurface" class="field-row">
          <label class="field">街区宽度<n-input-number v-model:value="w.layout.blockWidthLimit" size="small" :min="10" :max="500" /></label>
          <label class="field">排列<IconSelect v-model:value="w.layout.mergeType" size="small" :options="merges" /></label>
        </div>
      </div>
    </template>
  </aside>
</template>

<style scoped lang="scss">
.inspector { display: flex; width: clamp(232px, 20vw, 280px); min-height: 0; flex: 0 0 auto; flex-direction: column; border-left: 1px solid var(--ds-border-subtle); background: color-mix(in srgb, var(--ds-bg-panel) 70%, transparent); color: var(--ds-text-primary); }
.inspector-head { position: relative; display: flex; min-height: 40px; align-items: center; gap: 8px; border-bottom: 1px solid var(--ds-border-subtle); padding: 6px 10px 6px 14px; font-size: 13px; font-weight: 600; }
.inspector-head > svg { color: var(--ds-text-secondary); }
.head-title { display: flex; min-width: 0; flex: 1; flex-direction: column; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.head-title small { color: var(--ds-text-muted); font-size: 10px; font-weight: 400; }
.inspector-body { display: flex; min-height: 0; flex: 1; flex-direction: column; gap: 8px; overflow-y: auto; padding: 10px 12px 16px; }
h3 { display: flex; align-items: center; gap: 5px; margin: 8px 0 0; color: var(--ds-text-muted); font-size: 11px; font-weight: 600; letter-spacing: .06em; }
.field { display: flex; min-width: 0; flex: 1; flex-direction: column; gap: 4px; color: var(--ds-text-secondary); font-size: 11px; }
.field-row { display: flex; gap: 8px; }
.surface-hint { margin: 0; color: var(--ds-text-muted); font-size: 10px; line-height: 1.45; }
.capacity-hint { margin: 0; color: var(--ds-text-secondary); font-size: 10px; line-height: 1.6; }
.region-error { margin: 0; color: var(--ds-warning); font-size: 11px; line-height: 1.6; }
.capacity-details :deep(.n-collapse-item__header-main) { font-size: 11px; }
.switch-row { display: flex; align-items: center; justify-content: space-between; gap: 8px; color: var(--ds-text-secondary); font-size: 11px; }
.switch-row small { margin-left: 6px; color: var(--ds-text-muted); font-size: 10px; }
// 密度滑块：轨道只用底色与中缝刻线区分，滑块沿用括角卡片（与图标选择栏同尺寸），底部光条在暗色主题下带品牌辉光。
.density-segment { position: relative; display: grid; height: 30px; grid-template-columns: 1fr 1fr; border-radius: 2px; background: var(--ds-hover-bg); }
.density-segment::before { position: absolute; top: 9px; bottom: 9px; left: 50%; width: 1px; background: var(--ds-border-subtle); content: ''; }
.density-thumb { --bracket-color: var(--ds-brand); --bracket-size: 8px; position: absolute; top: 0; bottom: 0; left: 0; width: 50%; border-radius: 2px; background: var(--ds-active-bg); box-shadow: var(--ds-active-glow); transition: transform 280ms cubic-bezier(.22, 1, .36, 1); }
.density-thumb::before { position: absolute; right: 30%; bottom: 0; left: 30%; height: 1px; background: var(--ds-brand); box-shadow: 0 0 6px var(--ds-brand-glow); content: ''; }
.density-segment.is-dense .density-thumb { transform: translateX(100%); }
.equip-field { flex: none; flex-direction: row; align-items: center; justify-content: space-between; gap: 8px; }
.tile-group { display: flex; flex-wrap: wrap; justify-content: flex-end; gap: 4px; }
.tile { display: flex; width: 32px; height: 32px; align-items: center; justify-content: center; border: 1px solid var(--ds-border-subtle); border-radius: 2px; padding: 0; background: var(--ds-hover-bg); cursor: pointer; transition: border-color 150ms, background 150ms; }
.tile:hover:not(:disabled) { border-color: var(--ds-text-muted); }
.tile:disabled { cursor: not-allowed; opacity: .4; }
.counter-tile { position: relative; }
.tile-badge { position: absolute; right: -1px; bottom: -1px; display: inline-flex; min-width: 14px; height: 14px; align-items: center; justify-content: center; border: 1px solid var(--ds-bg-panel); border-radius: 2px; padding: 0 2px; background: var(--ds-brand); color: var(--ds-brand-contrast-text); font-size: 9.5px; font-weight: 700; line-height: 1; pointer-events: none; }
.spray-presets { display: grid; gap: 4px; }
.spray-presets .tile-group { flex: none; flex-wrap: nowrap; }
.spray-tile { position: relative; }
.spray-tile input { position: absolute; inset: 0; width: 100%; height: 100%; margin: 0; opacity: 0; cursor: inherit; }
.spray-tile:has(:disabled) { opacity: .4; cursor: not-allowed; }
.spray-tile:has(:focus-visible) { outline: 2px solid var(--ds-brand); outline-offset: 1px; }
.tile.is-active, .spray-tile:has(:checked) { border-color: var(--ds-brand); background: var(--ds-active-bg); box-shadow: var(--ds-active-glow); }
.density-option { position: relative; z-index: 1; display: flex; align-items: center; justify-content: center; gap: 5px; border: 0; padding: 0 6px; background: transparent; color: var(--ds-text-muted); font-size: 12px; line-height: 1; cursor: pointer; transition: color 150ms; }
.density-option:hover { color: var(--ds-text-secondary); }
.density-option.is-active { color: var(--ds-text-primary); font-weight: 600; }
// 中文标签与英文代号字体度量不同，统一行高为 1 后按盒子居中，避免两段文字上下错位；代号末尾字距用负边距抵消以保持整体水平居中。
.density-option small { margin-right: -.12em; font-family: var(--ds-font-display); font-size: 9px; font-weight: 400; line-height: 1; letter-spacing: .12em; opacity: .7; }
.density-option.is-active small { color: var(--ds-brand); opacity: 1; }
.density-option:focus-visible { outline: 1px solid var(--ds-brand); outline-offset: -1px; }
@media (prefers-reduced-motion: reduce) { .density-thumb { transition: none; } }
.count { margin-left: auto; color: var(--ds-text-muted); font-family: var(--ds-font-display); font-weight: 400; letter-spacing: 0; }
.metric-grid { display: grid; grid-template-columns: 1fr 1fr; gap: 1px; background: var(--ds-border-subtle); }
.metric-grid > div { display: flex; min-width: 0; flex-direction: column; gap: 2px; padding: 6px 8px; background: var(--ds-bg-panel-elevated); }
.metric-grid.single { grid-template-columns: 1fr; }
.metric-grid span { color: var(--ds-text-muted); font-size: 10px; }
.metric-grid strong { overflow-wrap: anywhere; font-size: 15px; }
.metric-grid small { margin-left: 2px; color: var(--ds-text-muted); font-size: 10px; font-weight: 400; }
.list { display: grid; gap: 1px; }
.list-row { display: flex; width: 100%; align-items: center; gap: 6px; border: 0; border-radius: 2px; padding: 3px 4px; background: transparent; color: var(--ds-text-secondary); font-size: 12px; text-align: left; }
button.list-row { cursor: pointer; }
button.list-row:hover, .list-row.is-active { background: var(--ds-hover-bg); color: var(--ds-text-primary); }
.row-main { min-width: 0; flex: 1; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.row-value { flex: 0 0 auto; color: var(--ds-text-primary); }
.target-list { display: grid; gap: 4px; }
.target-card { --bracket-color: var(--ds-border-strong); display: flex; align-items: center; gap: 8px; padding: 6px 4px 6px 10px; background: var(--ds-bg-panel-elevated); }
.target-card > * { position: relative; z-index: 1; }
.target-card:hover, .target-card:focus-within { --bracket-color: var(--ds-brand); }
.target-main { display: flex; min-width: 0; flex: 1; flex-direction: column; gap: 2px; }
.target-item { min-width: 0; }
.target-item :deep(.n-base-selection) { --n-border: 1px solid transparent !important; --n-color: transparent !important; --n-padding-single-left: 2px !important; --n-font-size: 13px !important; font-weight: 600; }
.target-rate { width: 100%; }
.target-rate :deep(.n-input) { --n-border: 1px solid transparent !important; --n-color: var(--ds-hover-bg) !important; --n-padding-left: 4px !important; --n-font-size: 12px !important; font-family: var(--ds-font-display); }
.target-add { border: 1px dashed var(--ds-border-default); border-radius: 2px; padding: 5px 0; background: transparent; color: var(--ds-text-secondary); font-size: 12px; cursor: pointer; transition: border-color 150ms, color 150ms; }
.target-add:hover:not(:disabled) { border-color: var(--ds-brand); color: var(--ds-brand); }
.target-add:disabled { cursor: not-allowed; opacity: .4; }
.chip-list { display: flex; flex-wrap: wrap; gap: 4px; }
.supply-chip { display: inline-flex; height: 22px; align-items: center; gap: 4px; border: 1px solid var(--ds-border-subtle); border-radius: 2px; padding: 0 2px 0 5px; background: var(--ds-bg-panel-elevated); color: var(--ds-text-secondary); font-size: 11px; }
.chip-remove { display: inline-flex; width: 16px; height: 16px; align-items: center; justify-content: center; border: 0; border-radius: 2px; padding: 0; background: transparent; color: var(--ds-text-muted); cursor: pointer; }
.chip-remove:hover { background: var(--ds-hover-bg); color: var(--ds-text-primary); }
.self-recycle-box { display: flex; flex-direction: column; gap: 3px; border: 1px solid color-mix(in srgb, var(--ds-brand) 30%, var(--ds-border-subtle)); border-radius: 2px; padding: 5px 6px; background: color-mix(in srgb, var(--ds-brand) 6%, var(--ds-bg-panel-elevated)); }
.self-recycle-box h3 { margin: 0; color: var(--ds-brand); }
.pin-editor { display: flex; flex-direction: column; gap: 5px; }
.mode-switch { display: grid; grid-template-columns: 1fr 1fr; gap: 4px; }
.mode-pill { height: 24px; border: 1px solid var(--ds-border-subtle); border-radius: 2px; background: var(--ds-hover-bg); color: var(--ds-text-secondary); font-size: 11px; cursor: pointer; }
.mode-pill.is-active { border-color: var(--ds-brand); background: var(--ds-active-bg); color: var(--ds-text-primary); font-weight: 600; }
.supply-row { display: flex; align-items: center; gap: 7px; border: 1px solid var(--ds-border-subtle); border-radius: 2px; padding: 5px 4px 5px 8px; background: var(--ds-bg-panel-elevated); }
.supply-row.is-seed { border-style: dashed; border-color: color-mix(in srgb, var(--ds-brand) 55%, var(--ds-border-subtle)); }
.supply-main { display: flex; min-width: 0; flex: 1; flex-direction: column; gap: 3px; }
.supply-name { display: flex; align-items: center; gap: 5px; font-size: 12px; font-weight: 600; color: var(--ds-text-primary); }
.mini-mode { margin-left: auto; border: 1px solid var(--ds-border-default); border-radius: 2px; padding: 0 5px; height: 17px; background: var(--ds-hover-bg); color: var(--ds-brand); font-size: 10px; font-weight: 500; cursor: pointer; }
.mini-mode:hover { border-color: var(--ds-brand); }
.mini-draft { margin-left: auto; font-style: normal; color: var(--ds-brand); font-size: 10px; font-weight: 400; }
.icon-button { display: inline-flex; width: 22px; height: 22px; flex: 0 0 auto; align-items: center; justify-content: center; border: 0; border-radius: 2px; background: transparent; color: var(--ds-text-muted); cursor: pointer; }
.icon-button:hover:not(:disabled) { background: var(--ds-hover-bg); color: var(--ds-text-primary); }
.icon-button:disabled { cursor: not-allowed; opacity: .4; }
.inline-alert { font-size: 12px; }
.inspector :deep(.n-input), .inspector :deep(.n-base-selection) { --n-border-radius: 2px !important; }
</style>

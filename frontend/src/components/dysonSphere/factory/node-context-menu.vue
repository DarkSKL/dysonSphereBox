<script setup lang="ts">
import {computed, nextTick, onBeforeUnmount, onMounted, ref, watch} from 'vue'
import type {QuantWorkspace} from '../../../composables/dysonSphere/useQuantWorkspace'
import {ceilBigRat, divRat, exactSpareRate, exactToInputText, formatRatDisplay, isPositiveExactValue, mulRat, ONE_RAT, parseExactOrNumber, parseExactText, ratToExactInputText, ratToNumber, type BigRat, type DownstreamRecipeOption} from '../../../pages/services/dysonSphere/factory-exact'
import type {FlowNodeData} from '../../../pages/services/dysonSphere/factory-graph'
import ItemIcon from './item-icon.vue'

// =============== 画布卡片向后扩展面板 ===============
// 职责：采用四层极简切角面板（搜索、基准/模式、图标网格、配方预览），为任意画布卡片提供向后扩展下游配方的快捷入口。
// 边界：只读查询下游配方并用纯 BigInt 有理数预估产出与台数，所有求解变更统一委托 useQuantWorkspace 原子方法执行。

type RateBasis = 'spare' | 'oneMachine' | 'portRate' | 'custom' | 'consume'
type TargetExtendMode = 'continue' | 'branch' | 'asExactInput' | 'asDemandInput' | 'consume'

const props = defineProps<{
  w: QuantWorkspace
  node: FlowNodeData
  initialItemId?: number
  x: number
  y: number
  flipped?: boolean
  originY?: number
}>()
const emit = defineEmits<{(event: 'close'): void}>()

const PANEL_H = 444

const searchInput = ref<HTMLInputElement | null>(null)
const gridWrap = ref<HTMLElement | null>(null)
const isGridScrollable = ref(false)
const query = ref('')
const customRateText = ref('60')
const kbdIndex = ref(0)

// =============== 多产物输出端口与精确余量 ===============
const outputCandidates = computed(() => {
  if (props.node.kind === 'production' && props.node.outputs.length > 1) {
    return props.node.outputs.map(port => ({itemId: port.itemId, name: port.name, rate: port.rate, exact: port.exact}))
  }
  return [{itemId: props.node.itemId, name: props.node.title, rate: props.node.expectedRate, exact: props.node.expectedExact}]
})
const activeItemId = ref(props.initialItemId ?? props.node.itemId)
watch(() => [props.node.itemId, props.initialItemId], () => {
  const target = props.initialItemId ?? props.node.itemId
  activeItemId.value = outputCandidates.value.some(c => c.itemId === target) ? target : props.node.itemId
})

const activePort = computed(() =>
  outputCandidates.value.find(c => c.itemId === activeItemId.value) ?? outputCandidates.value[0],
)

const activePortRat = computed<BigRat | null>(() => {
  const port = activePort.value
  if (!port) return null
  const r = parseExactOrNumber(port.exact, port.rate)
  return r && r.num > 0n ? r : null
})

const spareRat = computed<BigRat | null>(() =>
  props.node.kind === 'production'
    ? exactSpareRate(props.node.capacity, props.node.expectedExact, props.node.expectedRate, activeItemId.value, props.node.itemId)
    : null,
)

// =============== 扩展模式与速率基准 ===============
const isTargetNode = computed(() => props.node.kind === 'target')
const isDerivedOnlyTarget = computed(() => isTargetNode.value && Boolean(props.node.derivedTarget) && !props.node.hasExplicitTarget)
const isForcedConsumeSource = computed(() =>
  props.node.kind === 'source' && (Boolean(props.node.isSeedInput) || props.node.fixedSupply?.mode === 'exact'),
)

const defaultBasis = (): RateBasis => {
  if (props.node.kind === 'leftover' || isForcedConsumeSource.value || props.node.pinnedRecipe) return 'consume'
  if (spareRat.value) return 'spare'
  return 'oneMachine'
}
const defaultTargetMode = (): TargetExtendMode => (isDerivedOnlyTarget.value ? 'consume' : 'continue')

const basis = ref<RateBasis>(defaultBasis())
const targetMode = ref<TargetExtendMode>(defaultTargetMode())
const hoveredTargetMode = ref<TargetExtendMode | null>(null)
const hoveredBasis = ref<RateBasis | null>(null)

watch(() => [props.node.kind, props.node.itemId, activeItemId.value, props.node.derivedTarget, props.node.isSeedInput, props.node.fixedSupply?.mode, Boolean(props.node.pinnedRecipe)], () => {
  basis.value = defaultBasis()
  targetMode.value = defaultTargetMode()
  hoveredTargetMode.value = null
  hoveredBasis.value = null
  query.value = ''
  kbdIndex.value = 0
})

interface TargetModeOption {
  key: TargetExtendMode
  label: string
  dividerBefore?: boolean
}

const targetModeOptions = computed<TargetModeOption[]>(() =>
  isDerivedOnlyTarget.value
    ? [
      {key: 'consume', label: '继续吃完'},
      {key: 'asExactInput', label: '转定量原料', dividerBefore: true},
      {key: 'asDemandInput', label: '改外供原料'},
    ]
    : [
      {key: 'continue', label: '接续目标'},
      {key: 'branch', label: '同时保留'},
      {key: 'asExactInput', label: '转定量原料', dividerBefore: true},
      {key: 'asDemandInput', label: '改外供原料'},
    ],
)

interface ModeHint {
  tag: string
  tone: 'brand' | 'warn' | 'success' | 'muted'
  text: string
}

// 实时模式/基准说明：支持悬浮预读，帮助一眼区分「保留上游 vs 截断上游」及正算/倒推口径。
const activeModeHint = computed<ModeHint | null>(() => {
  const itemName = props.w.itemName(activeItemId.value)
  const portText = props.w.formatExact(activePort.value?.exact, activePort.value?.rate)

  if (isTargetNode.value) {
    const mode = hoveredTargetMode.value ?? targetMode.value
    if (mode === 'continue') {
      return {tag: '保留上游', tone: 'brand', text: `不再单独交付${itemName}，改由下游新产物作为目标`}
    }
    if (mode === 'branch') {
      return {tag: '保留上游', tone: 'brand', text: `保留${itemName}目标不动，额外分流新增下游目标`}
    }
    if (mode === 'asExactInput') {
      return {tag: '截断上游', tone: 'warn', text: `将${itemName}改为固定输入 ${portText}/min，下游正算全部吃满`}
    }
    if (mode === 'asDemandInput') {
      return {tag: '截断上游', tone: 'warn', text: `${itemName}改由外部按需拉取，按新目标倒推需求`}
    }
    return {tag: '正向接续', tone: 'success', text: `保持当前正向链，将产出的${itemName}全部送入下游`}
  }

  if (props.node.kind === 'leftover') {
    const cur = hoveredBasis.value ?? basis.value
    if (cur === 'consume') {
      return {tag: '消化过剩', tone: 'success', text: `将持续过剩的 ${portText}/min ${itemName} 全部消化，不留余料`}
    }
    return {tag: '新增目标', tone: 'brand', text: `保留当前过剩状态，按 ${portText}/min 额外新增下游目标`}
  }

  if (isForcedConsumeSource.value) {
    return {tag: '正向吃满', tone: 'success', text: `按定量原输入 ${portText}/min 正算，下游刚好全部消耗`}
  }

  const cur = hoveredBasis.value ?? basis.value
  if (cur === 'spare' && spareRat.value) {
    return {tag: '吃满余量', tone: 'warn', text: `利用当前富余 ${formatRatDisplay(spareRat.value, 2)}/min 产能，刚好填满现有设备`}
  }
  if (cur === 'consume') {
    return props.node.pinnedRecipe
      ? {tag: '零剩余', tone: 'success', text: `按锁定产线实际产出正向接续，不产生持续余料`}
      : {tag: '正向吃满', tone: 'success', text: `转为定量原输入 ${portText}/min，下游按全部吃完正算产出`}
  }
  if (cur === 'oneMachine') {
    return {tag: '按单机', tone: 'muted', text: `按 1 台下游设备满载产量新增目标`}
  }
  if (cur === 'portRate') {
    return {tag: '按等量', tone: 'muted', text: `按当前节点 ${portText}/min 对应比例新增下游目标`}
  }
  if (cur === 'custom') {
    return {tag: '自定义', tone: 'muted', text: `手动输入精确目标速率，支持小数或分数（如 1/3）`}
  }
  return null
})

// =============== 下游配方分组排序与筛选 ===============
const inGraphRecipeIds = computed(() => new Set((props.w.plan?.productions ?? []).map(p => p.recipeId)))
const allRecipes = computed(() => props.w.downstreamRecipes(activeItemId.value))

const groupedRecipes = computed(() => {
  const q = query.value.trim().toLowerCase()
  const filtered = q
    ? allRecipes.value.filter(opt =>
      opt.recipeName.toLowerCase().includes(q)
      || opt.mainItemName.toLowerCase().includes(q)
      || opt.formulaText.toLowerCase().includes(q)
      || String(opt.recipeId).includes(q),
    )
    : allRecipes.value

  const sortGroup = (list: DownstreamRecipeOption[]): DownstreamRecipeOption[] =>
    [...list].sort((a, b) => {
      const aIn = inGraphRecipeIds.value.has(a.recipeId) ? 1 : 0
      const bIn = inGraphRecipeIds.value.has(b.recipeId) ? 1 : 0
      if (aIn !== bIn) return aIn - bIn
      return a.recipeId - b.recipeId
    })

  const parts = sortGroup(filtered.filter(opt => !opt.isBuilding))
  const buildings = sortGroup(filtered.filter(opt => opt.isBuilding))
  return {parts, buildings, flat: [...parts, ...buildings]}
})

watch(() => groupedRecipes.value.flat.length, len => {
  if (kbdIndex.value >= len) kbdIndex.value = Math.max(0, len - 1)
})

const activeOption = computed(() => groupedRecipes.value.flat[kbdIndex.value] ?? groupedRecipes.value.flat[0] ?? null)

// =============== 无损有理数产出与台数预览 ===============
interface PreviewEstimate {
  outRat: BigRat
  outText: string
  machines: bigint
  factoryName: string
  accent: 'default' | 'spare' | 'consume'
}

const estimateFor = (option: DownstreamRecipeOption): PreviewEstimate | null => {
  const unit = props.w.estimateDownstream(option)
  const portRat = activePortRat.value ?? parseExactOrNumber(undefined, 60) ?? ONE_RAT
  const ratio = unit?.mainPerConsume ?? divRat(
    parseExactOrNumber(undefined, option.mainNetCount) ?? ONE_RAT,
    parseExactOrNumber(undefined, option.consumeNetCount) ?? ONE_RAT,
  )
  if (!ratio || ratio.num <= 0n) return null

  let outRat: BigRat | null = null
  let accent: PreviewEstimate['accent'] = 'default'

  if (isTargetNode.value || props.node.kind === 'leftover') {
    outRat = mulRat(portRat, ratio)
    const isConsume = props.node.kind === 'leftover' ? basis.value === 'consume' : targetMode.value === 'consume'
    accent = isConsume ? 'consume' : 'default'
  } else if (basis.value === 'spare' && spareRat.value) {
    outRat = mulRat(spareRat.value, ratio)
    accent = 'spare'
  } else if (basis.value === 'oneMachine' && unit) {
    outRat = unit.mainPerMachine
  } else if (basis.value === 'custom') {
    const parsed = parseExactText(customRateText.value)
    outRat = parsed && parsed.num > 0n ? parsed : (unit?.mainPerMachine ?? mulRat(portRat, ratio))
  } else if (basis.value === 'consume') {
    outRat = mulRat(portRat, ratio)
    accent = 'consume'
  } else {
    outRat = mulRat(portRat, ratio)
  }

  if (!outRat || outRat.num <= 0n) return null
  const exactMachines = unit ? divRat(outRat, unit.mainPerMachine) : null
  const machines = exactMachines ? (ceilBigRat(exactMachines) || 1n) : 1n
  return {
    outRat,
    outText: formatRatDisplay(outRat, props.w.effectiveFixedNum),
    machines,
    factoryName: unit?.factoryName ?? props.w.itemName(option.factories[0] ?? 0),
    accent,
  }
}

const activePreview = computed(() => activeOption.value ? estimateFor(activeOption.value) : null)

// =============== 浮层位置与触发原点 ===============
// 说明：面板位于 VueFlow 缩放层（#zoom-pane）内，直接使用画布流坐标定位，与流程图节点卡片同步缩放与平移。
const panelStyle = computed(() => {
  const originY = Math.min(Math.max(0, props.originY ?? 18), PANEL_H)
  return {
    left: `${props.x}px`,
    top: `${props.y}px`,
    '--origin': `${props.flipped ? '100%' : '0'} ${originY}px`,
  }
})

// 仅在配方网格存在纵向溢出时阻止画布滚轮缩放，使列表滚动与画布缩放互不干扰。
const syncGridScrollable = (): void => {
  const el = gridWrap.value
  isGridScrollable.value = Boolean(el && el.scrollHeight > el.clientHeight + 1)
}
watch(groupedRecipes, () => {
  void nextTick(syncGridScrollable)
}, {immediate: true})

// 普通原输入切换为正向吃满时严格保留无损精确速率（防止 10^-324 退化回 60）。
const sourceSupplyArgs = (): {rate: number; rateExact?: string} => {
  const exactText = isPositiveExactValue(props.node.expectedExact, props.node.expectedRate)
    ? exactToInputText(props.node.expectedExact)
    : undefined
  const rate = exactText ? props.node.expectedRate : (props.node.expectedRate > 0 ? props.node.expectedRate : 60)
  return {rate, rateExact: exactText}
}

const rateOverrideFromPreview = (option: DownstreamRecipeOption): {rate: number; rateExact?: string} | undefined => {
  const est = estimateFor(option)
  if (!est) return undefined
  return {rate: ratToNumber(est.outRat), rateExact: ratToExactInputText(est.outRat)}
}

const applyRecipe = (option: DownstreamRecipeOption, keepOpen = false): void => {
  const itemId = activeItemId.value
  if (isTargetNode.value) {
    if (targetMode.value === 'continue') {
      props.w.extendTargetContinue(itemId, option, rateOverrideFromPreview(option))
    } else if (targetMode.value === 'branch') {
      props.w.extendBranchTarget(itemId, option, rateOverrideFromPreview(option))
    } else if (targetMode.value === 'asExactInput') {
      props.w.extendTargetAsInput(itemId, option, 'exact')
    } else if (targetMode.value === 'asDemandInput') {
      props.w.extendTargetAsInput(itemId, option, 'demand', rateOverrideFromPreview(option))
    } else {
      props.w.extendForwardConsume(itemId, option, option.suggestedRole)
    }
  } else if (props.node.kind === 'leftover') {
    if (basis.value === 'consume') {
      props.w.extendForwardConsume(itemId, option, option.isSelfLoop ? 'cycle' : 'consume')
    } else {
      props.w.extendBranchTarget(itemId, option, rateOverrideFromPreview(option))
    }
  } else if (basis.value === 'consume') {
    if (props.node.kind === 'source' && !props.node.isSeedInput && !props.node.fixedSupply) {
      const supply = sourceSupplyArgs()
      props.w.setFixedSupply(itemId, supply.rate, 'exact', supply.rateExact)
    }
    props.w.extendForwardConsume(itemId, option, option.suggestedRole)
  } else {
    props.w.extendBranchTarget(itemId, option, rateOverrideFromPreview(option))
  }
  if (!keepOpen) emit('close')
}

// =============== 键盘网格导航 ===============
// 边界：仅滚动内部 gridWrap 容器，避免 scrollIntoView 或 focus 触发外层 overflow:hidden 的 .vue-flow 意外滚动偏移。
const scrollActiveTileIntoGrid = (): void => {
  const container = gridWrap.value
  const tile = container?.querySelector<HTMLElement>('.xp-tile.is-kbd')
  if (!container || !tile) return
  const tileTop = tile.offsetTop
  const tileBottom = tileTop + tile.offsetHeight
  if (tileTop < container.scrollTop) {
    container.scrollTop = Math.max(0, tileTop - 4)
  } else if (tileBottom > container.scrollTop + container.clientHeight) {
    container.scrollTop = tileBottom - container.clientHeight + 4
  }
}

const onSearchKeyDown = (event: KeyboardEvent): void => {
  const list = groupedRecipes.value.flat
  const stepMap: Record<string, number> = {ArrowRight: 1, ArrowLeft: -1, ArrowDown: 6, ArrowUp: -6}
  const step = stepMap[event.key]
  if (step !== undefined && list.length) {
    event.preventDefault()
    kbdIndex.value = Math.min(Math.max(0, kbdIndex.value + step), list.length - 1)
    void nextTick(scrollActiveTileIntoGrid)
    return
  }
  if (event.key === 'Enter' && list[kbdIndex.value]) {
    event.preventDefault()
    applyRecipe(list[kbdIndex.value], event.shiftKey)
  }
}

const onWindowKeyDown = (event: KeyboardEvent): void => {
  if (event.key === 'Escape') emit('close')
}

onMounted(() => {
  window.addEventListener('keydown', onWindowKeyDown)
  void nextTick(() => {
    syncGridScrollable()
    searchInput.value?.focus({preventScroll: true})
  })
})
onBeforeUnmount(() => window.removeEventListener('keydown', onWindowKeyDown))
</script>

<template>
  <!-- ~ 卡片向后扩展面板 -->
  <!-- * 说明：四层极简切角面板（搜索、基准/模式、6 列图标网格、图文配方预览），渲染在 VueFlow 缩放层内，与节点卡片同步缩放 -->
  <!-- * 交互：自动聚焦搜索，方向键在图标间移动，Enter 立即添加，Shift+点击/Enter 连续分叉不关闭 -->
  <!-- * 依赖：useQuantWorkspace 下游配方查询、精确单机速率估算与原子扩展方法 -->
  <!-- * 边界：带 nopan/nodrag 避免误拖画布，仅在网格溢出时加 nowheel；内容退进 1px 并按切角裁切，无下游配方时展示空提示 -->
  <div class="xpanel nopan nodrag" :style="panelStyle" role="dialog" :aria-label="`${w.itemName(activeItemId)} 向后扩展`" @click.stop @mousedown.stop @dblclick.stop @contextmenu.prevent.stop>
    <div class="xp-inner">
      <!-- 第一层：搜索 -->
      <div class="xp-search">
        <ItemIcon :name="w.itemName(activeItemId)" :size="18" />
        <input
          ref="searchInput"
          v-model="query"
          type="text"
          spellcheck="false"
          autocomplete="off"
          :placeholder="`扩展${w.itemName(activeItemId)}，搜索下游配方`"
          @keydown="onSearchKeyDown"
        />
        <kbd>Esc</kbd>
      </div>

      <!-- 多产物输出端口切换（仅多输出产线出现） -->
      <div v-if="outputCandidates.length > 1" class="xp-row">
        <span class="xp-label">从</span>
        <div class="seg" role="radiogroup" aria-label="选择扩展产物">
          <button
            v-for="cand in outputCandidates"
            :key="cand.itemId"
            type="button"
            role="radio"
            :class="{'is-on': activeItemId === cand.itemId}"
            :aria-checked="activeItemId === cand.itemId"
            @click="activeItemId = cand.itemId"
          >
            <ItemIcon :name="cand.name" :size="14" />{{ cand.name }} <b class="type-display">{{ w.formatExact(cand.exact, cand.rate) }}</b>
          </button>
        </div>
      </div>

      <!-- 第二层：模式或基准速率 -->
      <div class="xp-row">
        <template v-if="isTargetNode">
          <div class="seg" role="radiogroup" aria-label="目标扩展方式" @mouseleave="hoveredTargetMode = null">
            <template v-for="opt in targetModeOptions" :key="opt.key">
              <span v-if="opt.dividerBefore" class="seg-sep" aria-hidden="true" />
              <button
                type="button"
                role="radio"
                :class="{'is-on': targetMode === opt.key, 'is-warn': targetMode === opt.key && (opt.key === 'asExactInput' || opt.key === 'asDemandInput'), 'is-spare': targetMode === opt.key && opt.key === 'consume'}"
                :aria-checked="targetMode === opt.key"
                @mouseenter="hoveredTargetMode = opt.key"
                @focus="hoveredTargetMode = opt.key"
                @blur="hoveredTargetMode = null"
                @click="targetMode = opt.key"
              >{{ opt.label }}</button>
            </template>
          </div>
        </template>

        <template v-else-if="node.kind === 'leftover'">
          <span class="xp-label">按</span>
          <div class="seg" role="radiogroup" aria-label="过剩处理方式" @mouseleave="hoveredBasis = null">
            <button
              type="button"
              role="radio"
              :class="{'is-on is-spare': basis === 'consume'}"
              :aria-checked="basis === 'consume'"
              @mouseenter="hoveredBasis = 'consume'"
              @focus="hoveredBasis = 'consume'"
              @blur="hoveredBasis = null"
              @click="basis = 'consume'"
            >
              全部消化 <b class="type-display">{{ w.formatExact(node.expectedExact, node.expectedRate) }}</b>
            </button>
            <button
              type="button"
              role="radio"
              :class="{'is-on': basis === 'portRate'}"
              :aria-checked="basis === 'portRate'"
              @mouseenter="hoveredBasis = 'portRate'"
              @focus="hoveredBasis = 'portRate'"
              @blur="hoveredBasis = null"
              @click="basis = 'portRate'"
            >设为新目标</button>
          </div>
        </template>

        <template v-else-if="isForcedConsumeSource">
          <span class="xp-label">按</span>
          <div class="seg">
            <button type="button" class="is-on is-spare">
              全部吃满 <b class="type-display">{{ w.formatExact(activePort?.exact, activePort?.rate) }}</b>/min
            </button>
          </div>
        </template>

        <template v-else>
          <span class="xp-label">按</span>
          <div class="seg" role="radiogroup" aria-label="扩展基准速率" @mouseleave="hoveredBasis = null">
            <button
              v-if="spareRat"
              type="button"
              role="radio"
              :class="{'is-on is-warn': basis === 'spare'}"
              :aria-checked="basis === 'spare'"
              @mouseenter="hoveredBasis = 'spare'"
              @focus="hoveredBasis = 'spare'"
              @blur="hoveredBasis = null"
              @click="basis = 'spare'"
            >吃满余量 <b class="type-display">{{ formatRatDisplay(spareRat, 2) }}</b></button>
            <button
              v-if="node.kind === 'source' || node.pinnedRecipe"
              type="button"
              role="radio"
              :class="{'is-on is-spare': basis === 'consume'}"
              :aria-checked="basis === 'consume'"
              @mouseenter="hoveredBasis = 'consume'"
              @focus="hoveredBasis = 'consume'"
              @blur="hoveredBasis = null"
              @click="basis = 'consume'"
            >{{ node.pinnedRecipe ? '零剩余接续' : '正向吃满' }}</button>
            <button
              type="button"
              role="radio"
              :class="{'is-on': basis === 'oneMachine'}"
              :aria-checked="basis === 'oneMachine'"
              @mouseenter="hoveredBasis = 'oneMachine'"
              @focus="hoveredBasis = 'oneMachine'"
              @blur="hoveredBasis = null"
              @click="basis = 'oneMachine'"
            >下游 1 台</button>
            <button
              type="button"
              role="radio"
              :class="{'is-on': basis === 'portRate'}"
              :aria-checked="basis === 'portRate'"
              @mouseenter="hoveredBasis = 'portRate'"
              @focus="hoveredBasis = 'portRate'"
              @blur="hoveredBasis = null"
              @click="basis = 'portRate'"
            >
              等量 <b class="type-display">{{ w.formatExact(activePort?.exact, activePort?.rate) }}</b>
            </button>
            <button
              type="button"
              role="radio"
              :class="{'is-on': basis === 'custom'}"
              :aria-checked="basis === 'custom'"
              @mouseenter="hoveredBasis = 'custom'"
              @focus="hoveredBasis = 'custom'"
              @blur="hoveredBasis = null"
              @click="basis = 'custom'"
            >自定义</button>
          </div>
          <input
            v-if="basis === 'custom'"
            v-model="customRateText"
            type="text"
            class="xp-custom type-display"
            placeholder="如 60 或 1/3"
            aria-label="自定义下游目标速率"
            @keydown.enter.prevent="activeOption && applyRecipe(activeOption, $event.shiftKey)"
          />
        </template>
      </div>

      <!-- 模式/基准实时一句话说明（悬浮任意选项即时预读） -->
      <div v-if="activeModeHint" class="xp-hint" aria-live="polite">
        <span class="xp-hint-tag" :class="`is-${activeModeHint.tone}`">{{ activeModeHint.tag }}</span>
        <span class="xp-hint-text">{{ activeModeHint.text }}</span>
      </div>

      <!-- 第三层：6 列配方图标网格 -->
      <div ref="gridWrap" class="xp-grid-wrap" :class="{nowheel: isGridScrollable}">
        <div v-if="groupedRecipes.flat.length" class="xp-grid">
          <div v-if="groupedRecipes.parts.length && groupedRecipes.buildings.length" class="xp-group">产线组件</div>
          <button
            v-for="(opt, idx) in groupedRecipes.parts"
            :key="opt.recipeId"
            type="button"
            class="xp-tile"
            :class="{'is-kbd': kbdIndex === idx}"
            :title="opt.recipeName"
            @mouseenter="kbdIndex = idx"
            @click="applyRecipe(opt, $event.shiftKey)"
          >
            <i v-if="inGraphRecipeIds.has(opt.recipeId)" title="已在图中" />
            <ItemIcon :name="opt.mainItemName" :size="24" />
            <span>{{ opt.recipeName }}</span>
          </button>

          <div v-if="groupedRecipes.parts.length && groupedRecipes.buildings.length" class="xp-group">建筑</div>
          <button
            v-for="(opt, idx) in groupedRecipes.buildings"
            :key="opt.recipeId"
            type="button"
            class="xp-tile"
            :class="{'is-kbd': kbdIndex === groupedRecipes.parts.length + idx}"
            :title="opt.recipeName"
            @mouseenter="kbdIndex = groupedRecipes.parts.length + idx"
            @click="applyRecipe(opt, $event.shiftKey)"
          >
            <i v-if="inGraphRecipeIds.has(opt.recipeId)" title="已在图中" />
            <ItemIcon :name="opt.mainItemName" :size="24" />
            <span>{{ opt.recipeName }}</span>
          </button>
        </div>
        <p v-else class="xp-empty">{{ allRecipes.length ? '没有匹配的下游配方' : `${w.itemName(activeItemId)} 暂无受支持的下游制造配方` }}</p>
      </div>

      <!-- 第四层：实时图文配方预览 -->
      <div class="xp-foot">
        <template v-if="activeOption">
          <div class="xp-foot-top">
            <span class="xp-foot-name">
              <ItemIcon :name="activeOption.mainItemName" :size="18" />
              <strong>{{ activeOption.recipeName }}</strong>
              <span v-if="activeOption.isSelfLoop" class="xp-badge is-cycle">闭环</span>
              <span v-else-if="activeOption.isMultiOutput" class="xp-badge">联产</span>
            </span>
            <span v-if="activePreview" class="xp-foot-rate" :class="{'is-warn': activePreview.accent === 'spare', 'is-spare': activePreview.accent === 'consume'}">
              +{{ activePreview.outText }}/min<small>{{ activePreview.machines.toString() }} 台{{ activePreview.factoryName }}</small>
            </span>
          </div>
          <div class="xp-formula">
            <template v-for="(inp, idx) in activeOption.inputs" :key="`in-${inp.itemId}-${idx}`">
              <span v-if="idx > 0">+</span>
              <span class="xp-chip" :class="{'is-src': inp.itemId === activeItemId}"><ItemIcon :name="inp.name" :size="13" />{{ inp.count }} {{ inp.name }}</span>
            </template>
            <span>→</span>
            <template v-for="(out, idx) in activeOption.outputs" :key="`out-${out.itemId}-${idx}`">
              <span v-if="idx > 0">+</span>
              <span class="xp-chip"><ItemIcon :name="out.name" :size="13" />{{ out.count }} {{ out.name }}</span>
            </template>
          </div>
        </template>
        <span v-else class="xp-foot-empty">换个关键词，或按 Esc 关闭</span>
      </div>
    </div>
  </div>
</template>

<style scoped lang="scss">
.xpanel {
  --chamfer: 10px;
  --ease-out: cubic-bezier(0.23, 1, 0.32, 1);
  --recess-bg: color-mix(in srgb, var(--ds-bg-panel) 78%, var(--ds-bg-shell));
  position: absolute;
  z-index: 2000;
  width: 340px;
  color: var(--ds-text-primary);
  font-size: 12px;
  isolation: isolate;
  pointer-events: auto;
  cursor: default;
  transform-origin: var(--origin, 0 0);
  filter: drop-shadow(0 18px 36px rgb(0 0 0 / 0.42));
  animation: xpanel-in 170ms var(--ease-out) both;
}
.xpanel::before,
.xpanel::after {
  content: '';
  position: absolute;
  z-index: -1;
  clip-path: polygon(0 0, calc(100% - var(--chamfer)) 0, 100% var(--chamfer), 100% 100%, var(--chamfer) 100%, 0 calc(100% - var(--chamfer)));
}
.xpanel::before { inset: 0; background: var(--ds-border-strong); }
.xpanel::after { inset: 1px; background: var(--ds-bg-panel-elevated); }
@keyframes xpanel-in {
  from { opacity: 0; transform: scale(0.96); }
  to { opacity: 1; transform: none; }
}
// 内容退进 1px 并按切角裁切，保证底部预览区底色不会盖住外边框。
.xp-inner {
  margin: 1px;
  clip-path: polygon(0 0, calc(100% - 9px) 0, 100% 9px, 100% 100%, 9px 100%, 0 calc(100% - 9px));
}

.xp-search { display: flex; height: 40px; align-items: center; gap: 9px; padding: 0 12px 0 13px; border-bottom: 1px solid var(--ds-border-subtle); }
.xp-search input { flex: 1; min-width: 0; height: 100%; border: 0; background: transparent; color: var(--ds-text-primary); font-size: 12.5px; outline: none; }
.xp-search input::placeholder { color: var(--ds-text-muted); }
.xp-search kbd { padding: 0 4px; border: 1px solid var(--ds-border-default); border-radius: 2px; color: var(--ds-text-muted); font-family: var(--ds-font-display); font-size: 9.5px; line-height: 15px; }

.xp-row { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; padding: 8px 12px 2px; }
.xp-label { color: var(--ds-text-muted); font-size: 10.5px; white-space: nowrap; }
.seg { display: flex; flex-wrap: wrap; align-items: center; gap: 2px; padding: 2px; border-radius: 2px; background: var(--recess-bg); box-shadow: inset 0 0 0 1px var(--ds-border-subtle); }
.seg-sep { width: 1px; height: 12px; margin: 0 2px; background: var(--ds-border-default); opacity: 0.7; }
.seg button { display: inline-flex; height: 22px; align-items: center; gap: 4px; padding: 0 7px; border: 0; border-radius: 2px; background: transparent; color: var(--ds-text-muted); font-size: 11px; white-space: nowrap; cursor: pointer; transition: background-color 130ms ease, color 130ms ease; }
.seg button:hover { color: var(--ds-text-primary); }
.seg button b { font-weight: 600; }
.seg button.is-on { background: var(--ds-bg-panel-elevated); color: var(--ds-text-primary); box-shadow: inset 0 0 0 1px var(--ds-border-default); }
.seg button.is-on.is-warn { color: var(--ds-warning); box-shadow: inset 0 0 0 1px color-mix(in srgb, var(--ds-warning) 48%, transparent); }
.seg button.is-on.is-spare { color: var(--ds-success); box-shadow: inset 0 0 0 1px color-mix(in srgb, var(--ds-success) 45%, transparent); }
.xp-custom { width: 72px; height: 24px; padding: 0 6px; border: 1px solid var(--ds-border-strong); border-radius: 2px; background: var(--ds-bg-shell); color: var(--ds-text-primary); font-size: 11px; outline: none; }

.xp-hint { display: flex; min-height: 20px; align-items: baseline; gap: 6px; padding: 5px 12px 3px; color: var(--ds-text-muted); font-size: 10.5px; line-height: 1.4; }
.xp-hint-tag { flex: 0 0 auto; padding: 0 4px; border: 1px solid var(--ds-border-default); border-radius: 2px; font-size: 9.5px; font-weight: 500; line-height: 15px; }
.xp-hint-tag.is-brand { border-color: color-mix(in srgb, var(--ds-brand) 45%, transparent); background: color-mix(in srgb, var(--ds-brand) 10%, transparent); color: var(--ds-brand); }
.xp-hint-tag.is-warn { border-color: color-mix(in srgb, var(--ds-warning) 48%, transparent); background: color-mix(in srgb, var(--ds-warning) 10%, transparent); color: var(--ds-warning); }
.xp-hint-tag.is-success { border-color: color-mix(in srgb, var(--ds-success) 45%, transparent); background: color-mix(in srgb, var(--ds-success) 10%, transparent); color: var(--ds-success); }
.xp-hint-tag.is-muted { color: var(--ds-text-secondary); }
.xp-hint-text { min-width: 0; color: var(--ds-text-secondary); }

.xp-grid-wrap { position: relative; max-height: 220px; overflow-y: auto; padding: 4px 12px 12px; }
.xp-grid { display: grid; grid-template-columns: repeat(6, minmax(0, 1fr)); gap: 4px; }
.xp-group { grid-column: 1 / -1; padding: 8px 1px 2px; color: var(--ds-text-muted); font-size: 10px; }
.xp-tile { position: relative; display: flex; height: 50px; flex-direction: column; align-items: center; justify-content: center; gap: 4px; padding: 2px; border: 1px solid transparent; border-radius: 2px; background: var(--recess-bg); color: var(--ds-text-secondary); cursor: pointer; transition: border-color 110ms ease, background-color 110ms ease, color 110ms ease, transform 100ms var(--ease-out); }
.xp-tile span { width: 100%; overflow: hidden; font-size: 9.5px; text-align: center; text-overflow: ellipsis; white-space: nowrap; }
.xp-tile.is-kbd { border-color: var(--ds-border-strong); background: var(--ds-active-bg); color: var(--ds-text-primary); }
.xp-tile:active { transform: scale(0.95); }
.xp-tile i { position: absolute; top: 4px; right: 4px; width: 4px; height: 4px; border-radius: 50%; background: var(--ds-warning); }
.xp-empty { margin: 0; padding: 22px 0; color: var(--ds-text-muted); font-size: 11px; text-align: center; }

.xp-foot { display: flex; min-height: 68px; flex-direction: column; gap: 6px; padding: 10px 13px 11px; border-top: 1px solid var(--ds-border-subtle); background: var(--ds-bg-panel); }
.xp-foot-top { display: flex; align-items: center; justify-content: space-between; gap: 8px; }
.xp-foot-name { display: flex; min-width: 0; align-items: center; gap: 6px; font-size: 12.5px; }
.xp-foot-name strong { overflow: hidden; font-weight: 600; text-overflow: ellipsis; white-space: nowrap; }
.xp-badge { flex: 0 0 auto; padding: 0 4px; border: 1px solid var(--ds-border-default); border-radius: 2px; color: var(--ds-text-muted); font-size: 9.5px; line-height: 14px; }
.xp-badge.is-cycle { border-color: var(--ds-brand); color: var(--ds-brand); }
.xp-foot-rate { flex: 0 0 auto; color: var(--ds-brand); font-family: var(--ds-font-display); font-size: 12px; font-weight: 600; white-space: nowrap; }
.xp-foot-rate.is-warn { color: var(--ds-warning); }
.xp-foot-rate.is-spare { color: var(--ds-success); }
.xp-foot-rate small { margin-left: 4px; color: var(--ds-text-muted); font-family: var(--ds-font-ui); font-size: 10px; font-weight: 400; }
.xp-formula { display: flex; flex-wrap: wrap; align-items: center; gap: 4px; color: var(--ds-text-muted); font-size: 10.5px; }
.xp-chip { display: inline-flex; align-items: center; gap: 3px; padding: 1px 5px; border-radius: 2px; background: var(--ds-hover-bg); color: var(--ds-text-secondary); }
.xp-chip.is-src { color: var(--ds-brand); box-shadow: inset 0 0 0 1px color-mix(in srgb, var(--ds-brand) 45%, transparent); }
.xp-foot-empty { color: var(--ds-text-muted); font-size: 11px; }

@media (prefers-reduced-motion: reduce) {
  .xpanel { animation: xpanel-fade 150ms ease both; }
}
@keyframes xpanel-fade {
  from { opacity: 0; }
  to { opacity: 1; }
}
</style>

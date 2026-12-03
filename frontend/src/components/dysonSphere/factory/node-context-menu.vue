<script setup lang="ts">
import {ArrowRight, GitBranch, Lock, PackageOpen, Plus, RefreshCw, Search, Trash2, Unlock, X} from '@lucide/vue'
import {computed, onBeforeUnmount, onMounted, ref, watch} from 'vue'
import type {QuantWorkspace} from '../../../composables/dysonSphere/useQuantWorkspace'
import {exactToInputText, isPositiveExactValue, type DownstreamRecipeOption} from '../../../pages/services/dysonSphere/factory-exact'
import type {FlowNodeData} from '../../../pages/services/dysonSphere/factory-graph'
import ItemIcon from './item-icon.vue'

// =============== 画布节点右键扩展菜单 ===============
// 职责：为画布上的目标、产线、原输入及过剩副产物卡片提供上下文向后扩展配方与锚点切换入口。
// 边界：不自行修改求解快照，所有动作委托 useQuantWorkspace 的原子变更方法执行。

type ExtendMode = 'continue' | 'asExactInput' | 'asDemandInput' | 'branch' | 'consume'

const props = defineProps<{
  w: QuantWorkspace
  node: FlowNodeData
  x: number
  y: number
  containerWidth: number
  containerHeight: number
}>()
const emit = defineEmits<{(event: 'close'): void}>()

const query = ref('')

// 多产物产线（如等离子精炼）允许在菜单顶部切换要向后扩展的输出物品端口。
const outputCandidates = computed<{itemId: number; name: string}[]>(() => {
  if (props.node.kind === 'production' && props.node.outputs.length > 1) {
    return props.node.outputs.map(port => ({itemId: port.itemId, name: port.name}))
  }
  return [{itemId: props.node.itemId, name: props.node.title}]
})
const activeItemId = ref(props.node.itemId)
watch(() => props.node.itemId, id => { activeItemId.value = id })

const defaultModeForNode = (): ExtendMode => {
  if (props.node.kind === 'leftover') return 'consume'
  if (props.node.kind === 'source') return props.node.isSeedInput || props.node.fixedSupply?.mode === 'exact' ? 'consume' : 'branch'
  if (props.node.kind === 'target') return props.node.derivedTarget && !props.node.hasExplicitTarget ? 'consume' : 'continue'
  if (props.node.pinnedRecipe) return 'consume'
  return 'branch'
}
const extendMode = ref<ExtendMode>(defaultModeForNode())
watch(() => [props.node.kind, props.node.itemId, props.node.derivedTarget, props.node.isSeedInput], () => {
  extendMode.value = defaultModeForNode()
  query.value = ''
})

const modeTabs = computed<{key: ExtendMode; label: string; hint: string}[]>(() => {
  if (props.node.kind === 'target') {
    if (props.node.derivedTarget && !props.node.hasExplicitTarget) {
      return [
        {key: 'consume', label: '正向接续', hint: '保持上游正向吃满，继续向后多跳延伸'},
        {key: 'asExactInput', label: '转定量原输入', hint: '截断上游，以当前产出作为固定原输入向后推'},
        {key: 'asDemandInput', label: '转按需外供', hint: '截断上游，以按需外供入口向后扩展'},
      ]
    }
    return [
      {key: 'continue', label: '接续目标', hint: '原目标降级为中间产线，新产物成为目标（需求倒推）'},
      {key: 'asExactInput', label: '转定量输入', hint: '截断上游，把原目标转为固定原输入吃满正推'},
      {key: 'asDemandInput', label: '转按需外供', hint: '截断上游，把原目标转为外供入口，由新目标倒推'},
      {key: 'branch', label: '分流新增', hint: '保留原目标，额外分出一条下游目标'},
    ]
  }
  if (props.node.kind === 'leftover') {
    return [
      {key: 'consume', label: '消化 / 闭环', hint: '按当前过剩余量严格消化或反哺闭环，消除堵线'},
      {key: 'branch', label: '设为新目标', hint: '以需求倒推方式新增使用该副产物的目标'},
    ]
  }
  if (props.node.kind === 'source') {
    return [
      {key: 'consume', label: '正向吃满', hint: '严格消耗本原输入，正向推算下游产出'},
      {key: 'branch', label: '按需新增目标', hint: '新增下游目标，按需求倒推本原料消耗量'},
    ]
  }
  return [
    {key: 'branch', label: '分流新增目标', hint: '保留现有产线，向后分叉出新的下游目标'},
    {key: 'consume', label: '消化 / 闭环', hint: '约束该产物零剩余并接入下游消化或闭环配方'},
  ]
})

const allRecipes = computed(() => props.w.downstreamRecipes(activeItemId.value))
const filteredRecipes = computed(() => {
  const q = query.value.trim().toLowerCase()
  if (!q) return allRecipes.value
  return allRecipes.value.filter(opt =>
    opt.recipeName.toLowerCase().includes(q)
    || opt.mainItemName.toLowerCase().includes(q)
    || opt.formulaText.toLowerCase().includes(q)
    || String(opt.recipeId).includes(q),
  )
})

// 将浮层坐标限制在画布容器可视区内，避免靠近边缘时被裁剪。
const menuStyle = computed(() => {
  const menuW = 304
  const menuH = 380
  const maxX = Math.max(8, props.containerWidth - menuW - 8)
  const maxY = Math.max(8, props.containerHeight - menuH - 8)
  return {
    left: `${Math.min(Math.max(8, props.x), maxX)}px`,
    top: `${Math.min(Math.max(8, props.y), maxY)}px`,
  }
})

const sourceSupplyArgs = (): {rate: number; rateExact?: string} => {
  const exactText = isPositiveExactValue(props.node.expectedExact, props.node.expectedRate)
    ? exactToInputText(props.node.expectedExact)
    : undefined
  const rate = exactText ? props.node.expectedRate : (props.node.expectedRate > 0 ? props.node.expectedRate : 60)
  return {rate, rateExact: exactText}
}

const applyRecipe = (option: DownstreamRecipeOption): void => {
  const itemId = activeItemId.value
  if (extendMode.value === 'continue') {
    props.w.extendTargetContinue(itemId, option)
  } else if (extendMode.value === 'asExactInput') {
    props.w.extendTargetAsInput(itemId, option, 'exact')
  } else if (extendMode.value === 'asDemandInput') {
    props.w.extendTargetAsInput(itemId, option, 'demand')
  } else if (extendMode.value === 'branch') {
    props.w.extendBranchTarget(itemId, option)
  } else {
    const role = props.node.kind === 'leftover' ? (option.isSelfLoop ? 'cycle' : 'consume') : option.suggestedRole
    if (props.node.kind === 'source' && !props.node.isSeedInput && !props.node.fixedSupply) {
      const supply = sourceSupplyArgs()
      props.w.setFixedSupply(itemId, supply.rate, 'exact', supply.rateExact)
    }
    props.w.extendForwardConsume(itemId, option, role)
  }
  emit('close')
}

const runAction = (fn: () => void): void => {
  fn()
  emit('close')
}

const onKeyDown = (event: KeyboardEvent): void => {
  if (event.key === 'Escape') emit('close')
}
onMounted(() => window.addEventListener('keydown', onKeyDown))
onBeforeUnmount(() => window.removeEventListener('keydown', onKeyDown))
</script>

<template>
  <!-- ~ 画布卡片右键扩展浮层 -->
  <!-- * 说明：展示当前卡片可执行的向后扩展配方列表、扩展驱动模式切换与锚点/锁定快捷操作 -->
  <!-- * 交互：点击配方项立即按所选模式更新求解请求；Esc 或点击空白关闭 -->
  <!-- * 依赖：useQuantWorkspace 下游配方查询与原子扩展方法 -->
  <!-- * 边界：当物品无受支持下游配方时展示空提示，仍保留卡片自身锚点操作 -->
  <div class="node-ctx-menu" :style="menuStyle" role="menu" :aria-label="`${node.title} 快捷扩展`" @click.stop @contextmenu.prevent.stop>
    <header class="ctx-head">
      <ItemIcon :name="node.title" :size="20" />
      <div class="ctx-title">
        <strong>{{ node.recipeName && node.recipeName !== node.title ? node.recipeName : node.title }}</strong>
        <span>{{ node.kind === 'leftover' ? '持续过剩 · 向后消化' : node.kind === 'target' ? (node.derivedTarget && !node.hasExplicitTarget ? '正算产出 · 继续扩展' : '目标产物 · 向后扩展') : node.kind === 'source' ? '原输入 · 向后延伸' : '产线 · 分叉与锁定' }}</span>
      </div>
      <button type="button" class="ctx-close" aria-label="关闭菜单" @click="emit('close')"><X :size="13" /></button>
    </header>

    <!-- 多产物输出端口选择 -->
    <div v-if="outputCandidates.length > 1" class="ctx-ports" role="radiogroup" aria-label="选择扩展产物">
      <span>扩展产物</span>
      <button v-for="cand in outputCandidates" :key="cand.itemId" type="button" role="radio" class="ctx-port-chip" :class="{'is-active': activeItemId === cand.itemId}" :aria-checked="activeItemId === cand.itemId" @click="activeItemId = cand.itemId">
        <ItemIcon :name="cand.name" :size="14" />{{ cand.name }}
      </button>
    </div>

    <!-- 下游配方扩展区块 -->
    <section class="ctx-section">
      <div class="ctx-modes" role="radiogroup" aria-label="扩展模式">
        <button v-for="tab in modeTabs" :key="tab.key" type="button" role="radio" class="ctx-mode" :class="{'is-active': extendMode === tab.key}" :aria-checked="extendMode === tab.key" :title="tab.hint" @click="extendMode = tab.key">{{ tab.label }}</button>
      </div>
      <p class="ctx-mode-hint">{{ modeTabs.find(t => t.key === extendMode)?.hint }}</p>

      <div v-if="allRecipes.length" class="ctx-search-wrap">
        <n-input v-model:value="query" size="tiny" placeholder="搜索下游配方或产物" clearable class="ctx-search">
          <template #prefix><Search :size="12" /></template>
        </n-input>
      </div>

      <div v-if="filteredRecipes.length" class="ctx-recipes">
        <button v-for="opt in filteredRecipes" :key="opt.recipeId" type="button" role="menuitem" class="ctx-recipe" @click="applyRecipe(opt)">
          <ItemIcon :name="opt.mainItemName" :size="20" />
          <div class="ctx-recipe-body">
            <div class="ctx-recipe-top">
              <strong>{{ opt.recipeName }}</strong>
              <span v-if="opt.isSelfLoop" class="ctx-tag is-cycle">闭环</span>
              <span v-else-if="opt.isMultiOutput" class="ctx-tag">联产</span>
            </div>
            <span class="ctx-formula">{{ opt.formulaText }}</span>
          </div>
          <ArrowRight :size="13" class="ctx-arrow" />
        </button>
      </div>
      <p v-else class="ctx-empty">{{ allRecipes.length ? '无匹配的下游配方' : `${w.itemName(activeItemId)} 暂无受支持的下游制造配方` }}</p>
    </section>

    <!-- 节点快捷锚点与状态动作 -->
    <footer class="ctx-actions">
      <template v-if="node.kind === 'target'">
        <button v-if="node.derivedTarget && !node.hasExplicitTarget" type="button" role="menuitem" class="ctx-action" @click="runAction(() => w.promoteDerivedTarget(node.itemId))"><Plus :size="13" />提升为显式需求目标</button>
        <button type="button" role="menuitem" class="ctx-action" @click="runAction(() => w.convertTargetToSeedInput(node.itemId))"><PackageOpen :size="13" />截断上游，仅转为原输入起点</button>
        <button v-if="node.hasExplicitTarget && w.canRemoveTarget" type="button" role="menuitem" class="ctx-action is-danger" @click="runAction(() => w.removeTarget(node.itemId))"><Trash2 :size="13" />移除此目标</button>
      </template>

      <template v-else-if="node.kind === 'production' && node.production">
        <button v-if="!node.pinnedRecipe" type="button" role="menuitem" class="ctx-action" @click="runAction(() => w.pinRecipe(node.production!.recipeId, node.production!.mainItemId, node.production!.machineCount))"><Lock :size="13" />锁定当前台数（{{ node.production.machineCount }} 台）</button>
        <button v-else type="button" role="menuitem" class="ctx-action" @click="runAction(() => w.unpinRecipe(node.production!.recipeId))"><Unlock :size="13" />取消台数锁定</button>
        <button type="button" role="menuitem" class="ctx-action" @click="runAction(() => w.addTargetItem(node.itemId, node.expectedRate, exactToInputText(node.expectedExact)))"><GitBranch :size="13" />将 {{ node.title }} 设为交付目标</button>
        <button v-if="node.isExtension" type="button" role="menuitem" class="ctx-action is-danger" @click="runAction(() => w.removeExtension(node.production!.recipeId))"><Trash2 :size="13" />移除此扩展产线</button>
        <button v-else type="button" role="menuitem" class="ctx-action" @click="runAction(() => w.toggleExternal(node.itemId, true))"><PackageOpen :size="13" />改为外部供应</button>
      </template>

      <template v-else-if="node.kind === 'source'">
        <button v-if="!node.isSeedInput && node.fixedSupply?.mode !== 'exact'" type="button" role="menuitem" class="ctx-action" @click="runAction(() => { const s = sourceSupplyArgs(); w.setFixedSupply(node.itemId, s.rate, 'exact', s.rateExact) })"><Lock :size="13" />锁定为定量原输入（正向吃满）</button>
        <button v-if="!node.isSeedInput && node.fixedSupply?.mode !== 'cap'" type="button" role="menuitem" class="ctx-action" @click="runAction(() => { const s = sourceSupplyArgs(); w.setFixedSupply(node.itemId, s.rate, 'cap', s.rateExact) })"><RefreshCw :size="13" />设为限量配额（不足本地补产）</button>
        <button v-if="!node.isSeedInput && node.fixedSupply" type="button" role="menuitem" class="ctx-action" @click="runAction(() => w.removeFixedSupply(node.itemId))"><Unlock :size="13" />取消供给约束（恢复按需）</button>
        <button v-if="node.isSeedInput" type="button" role="menuitem" class="ctx-action is-danger" @click="runAction(() => w.removeSeedInput(node.itemId))"><Trash2 :size="13" />移除草稿原输入</button>
        <button v-else-if="w.isExternal(node.itemId)" type="button" role="menuitem" class="ctx-action" @click="runAction(() => w.toggleExternal(node.itemId, false))"><RefreshCw :size="13" />改为本地生产</button>
      </template>

      <template v-else-if="node.kind === 'leftover'">
        <button type="button" role="menuitem" class="ctx-action" @click="runAction(() => w.addTargetItem(node.itemId, node.expectedRate, exactToInputText(node.expectedExact)))"><Plus :size="13" />列为交付目标</button>
      </template>
    </footer>
  </div>
</template>

<style scoped lang="scss">
.node-ctx-menu { position: absolute; z-index: 30; display: flex; width: 304px; max-height: 380px; flex-direction: column; border: 1px solid var(--ds-border-strong); border-radius: 2px; background: var(--ds-bg-panel-elevated); color: var(--ds-text-primary); box-shadow: 0 8px 24px rgb(0 0 0 / 0.24); overflow: hidden; font-size: 12px; }
.ctx-head { display: flex; align-items: center; gap: 8px; border-bottom: 1px solid var(--ds-border-subtle); padding: 8px 8px 8px 10px; background: var(--ds-bg-panel); }
.ctx-title { display: flex; min-width: 0; flex: 1; flex-direction: column; }
.ctx-title strong { overflow: hidden; font-size: 12.5px; font-weight: 600; text-overflow: ellipsis; white-space: nowrap; }
.ctx-title span { color: var(--ds-text-muted); font-size: 10px; }
.ctx-close { display: inline-flex; width: 22px; height: 22px; align-items: center; justify-content: center; border: 0; border-radius: 2px; background: transparent; color: var(--ds-text-muted); cursor: pointer; }
.ctx-close:hover { background: var(--ds-hover-bg); color: var(--ds-text-primary); }
.ctx-ports { display: flex; flex-wrap: wrap; align-items: center; gap: 4px; border-bottom: 1px solid var(--ds-border-subtle); padding: 6px 10px; font-size: 11px; color: var(--ds-text-muted); }
.ctx-port-chip { display: inline-flex; align-items: center; gap: 4px; height: 22px; border: 1px solid var(--ds-border-default); border-radius: 2px; padding: 0 6px; background: transparent; color: var(--ds-text-secondary); font-size: 11px; cursor: pointer; }
.ctx-port-chip:hover { border-color: var(--ds-border-strong); color: var(--ds-text-primary); }
.ctx-port-chip.is-active { border-color: var(--ds-brand); background: var(--ds-active-bg); color: var(--ds-text-primary); font-weight: 600; }
.ctx-section { display: flex; min-height: 0; flex: 1; flex-direction: column; padding: 8px 8px 6px; gap: 5px; }
.ctx-modes { display: flex; flex-wrap: wrap; gap: 3px; }
.ctx-mode { border: 1px solid var(--ds-border-subtle); border-radius: 2px; padding: 2px 6px; background: var(--ds-hover-bg); color: var(--ds-text-secondary); font-size: 11px; cursor: pointer; transition: border-color 140ms, color 140ms; }
.ctx-mode:hover { border-color: var(--ds-border-strong); color: var(--ds-text-primary); }
.ctx-mode.is-active { border-color: var(--ds-brand); background: var(--ds-active-bg); color: var(--ds-text-primary); font-weight: 600; }
.ctx-mode-hint { margin: 0; color: var(--ds-text-muted); font-size: 10.5px; line-height: 1.4; }
.ctx-search-wrap { padding-top: 2px; }
.ctx-search { --n-border-radius: 2px !important; }
.ctx-recipes { display: flex; min-height: 0; max-height: 175px; flex-direction: column; gap: 2px; overflow-y: auto; }
.ctx-recipe { display: flex; width: 100%; align-items: center; gap: 8px; border: 1px solid transparent; border-radius: 2px; padding: 5px 6px; background: transparent; color: var(--ds-text-primary); text-align: left; cursor: pointer; }
.ctx-recipe:hover { border-color: var(--ds-border-default); background: var(--ds-hover-bg); }
.ctx-recipe-body { display: flex; min-width: 0; flex: 1; flex-direction: column; gap: 1px; }
.ctx-recipe-top { display: flex; align-items: center; gap: 5px; }
.ctx-recipe-top strong { overflow: hidden; font-size: 12px; font-weight: 600; text-overflow: ellipsis; white-space: nowrap; }
.ctx-tag { flex: 0 0 auto; border: 1px solid var(--ds-border-default); border-radius: 2px; padding: 0 4px; color: var(--ds-text-muted); font-size: 9.5px; line-height: 15px; }
.ctx-tag.is-cycle { border-color: var(--ds-brand); color: var(--ds-brand); }
.ctx-formula { overflow: hidden; color: var(--ds-text-muted); font-size: 10.5px; text-overflow: ellipsis; white-space: nowrap; }
.ctx-arrow { flex: 0 0 auto; color: var(--ds-text-muted); opacity: .65; }
.ctx-recipe:hover .ctx-arrow { color: var(--ds-brand); opacity: 1; }
.ctx-empty { margin: 8px 0; color: var(--ds-text-muted); font-size: 11px; text-align: center; }
.ctx-actions { display: flex; flex-direction: column; gap: 2px; border-top: 1px solid var(--ds-border-subtle); padding: 6px; background: var(--ds-bg-panel); }
.ctx-action { display: flex; width: 100%; align-items: center; gap: 6px; border: 0; border-radius: 2px; padding: 5px 6px; background: transparent; color: var(--ds-text-secondary); font-size: 11.5px; text-align: left; cursor: pointer; }
.ctx-action:hover { background: var(--ds-hover-bg); color: var(--ds-text-primary); }
.ctx-action.is-danger:hover { color: var(--ds-error); }
</style>

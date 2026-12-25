<script setup lang="ts">
import {AlertCircle, Filter, Plus, Trash2, X} from '@lucide/vue'
import {
  MAX_RULE_LEAVES,
  RESOURCE_VEINS,
  SPECTR_TYPES,
  STAR_TYPES,
  THEME_IDS,
  type ConditionComparison,
  type ConditionDraft,
  type GasItemId,
  type OceanItemId,
  type RuleDraft,
  type RuleDraftLeaf,
  type RuleDraftLeafKind,
  type SpectrType,
  type StarType,
  type VeinType,
} from '../../../packages/DSP-Seed-Finder/index'
import {
  combineOptions,
  conditionMax,
  conditionMin,
  conditionOf,
  conditionTypeOptions,
  conditionValue,
  createDefaultLeaf,
  gasCountModeOptions,
  gasTypeOptions,
  isConditionLeaf,
  isOilVeinLeaf,
  isRangeCondition,
  oceanTypeOptions,
  ruleKindOptions,
  spectrOptions,
  starTypeOptions,
  themeOptions,
  veinOptions,
  type ConditionLeaf,
} from '../../../pages/services/dysonSphere/seed-presentation'

// =============== 规则编辑器 ===============
// 说明：编辑页面上限内的规则草稿；原油阈值保持每秒产量，直到提交时由包内编译函数统一换算。
// 边界：只编辑草稿和请求筛选，不直接构造引擎规则或调用 Worker；能力集合与当前预构建产物一致。
const props = defineProps<{
  search?: boolean
  draft: RuleDraft
  disabled: boolean
  busy: boolean
  error: string | null
  summary: string
  canApply: boolean
  filterApplied: boolean
  filterSource: 'local' | 'search' | null
  filterRuleMatchesDraft: boolean
}>()

const emit = defineEmits<{
  (event: 'update:draft', draft: RuleDraft): void
  (event: 'apply'): void
  (event: 'clear'): void
  (event: 'clear-filter'): void
}>()

function commit(next: RuleDraft): void {
  emit('update:draft', next)
}

function replaceLeaf(index: number, leaf: RuleDraftLeaf): void {
  const conditions = props.draft.conditions.slice()
  conditions[index] = leaf
  commit({...props.draft, conditions})
}

function setCombine(value: unknown): void {
  if (value === 'And' || value === 'Or') commit({...props.draft, combine: value})
}

function addCondition(): void {
  if (props.disabled || props.draft.conditions.length >= MAX_RULE_LEAVES) return
  commit({...props.draft, conditions: [...props.draft.conditions, createDefaultLeaf('StarType')]})
}

function removeCondition(index: number): void {
  if (props.disabled) return
  commit({...props.draft, conditions: props.draft.conditions.filter((_, itemIndex) => itemIndex !== index)})
}

function isLeafKind(value: unknown): value is RuleDraftLeafKind {
  return typeof value === 'string' && ruleKindOptions.some((option) => option.value === value)
}

function changeKind(index: number, value: unknown): void {
  if (props.disabled || !isLeafKind(value)) return
  replaceLeaf(index, createDefaultLeaf(value))
}

function setStarTypes(index: number, value: unknown): void {
  if (props.disabled || !Array.isArray(value)) return
  const starTypes = value.filter((item): item is StarType => typeof item === 'string' && (STAR_TYPES as readonly string[]).includes(item))
  if (starTypes.length === 0) return
  replaceLeaf(index, {kind: 'StarType', starTypes})
}

function setSpectrs(index: number, value: unknown): void {
  if (props.disabled || !Array.isArray(value)) return
  const spectrs = value.filter((item): item is SpectrType => typeof item === 'string' && (SPECTR_TYPES as readonly string[]).includes(item))
  if (spectrs.length === 0) return
  replaceLeaf(index, {kind: 'Spectr', spectrs})
}

function setVein(index: number, value: unknown): void {
  if (props.disabled) return
  const leaf = props.draft.conditions[index]
  if (!leaf || leaf.kind !== 'AverageVeinAmount') return
  if (typeof value !== 'string' || !(RESOURCE_VEINS as readonly string[]).includes(value)) return
  replaceLeaf(index, {kind: 'AverageVeinAmount', vein: value as VeinType, condition: leaf.condition})
}

function setGasType(index: number, value: unknown): void {
  if (props.disabled) return
  const leaf = props.draft.conditions[index]
  if (!leaf || leaf.kind !== 'GasRate') return
  if (typeof value !== 'number' || !Number.isFinite(value) || !gasTypeOptions.some((option) => option.value === value)) return
  replaceLeaf(index, {kind: 'GasRate', gasType: value as GasItemId, condition: leaf.condition})
}

function setOceanType(index: number, value: unknown): void {
  if (props.disabled) return
  const leaf = props.draft.conditions[index]
  if (!leaf || leaf.kind !== 'OceanType') return
  if (typeof value !== 'number' || !Number.isFinite(value) || !oceanTypeOptions.some((option) => option.value === value)) return
  replaceLeaf(index, {kind: 'OceanType', oceanType: value as OceanItemId})
}

function setThemeIds(index: number, value: unknown): void {
  if (props.disabled || !Array.isArray(value)) return
  const themeIds = value.filter((item): item is number => typeof item === 'number' && Number.isInteger(item) && (THEME_IDS as readonly number[]).includes(item))
  if (themeIds.length === 0) return
  replaceLeaf(index, {kind: 'ThemeId', themeIds})
}

function setGasMode(index: number, value: unknown): void {
  if (props.disabled) return
  const leaf = props.draft.conditions[index]
  if (!leaf || leaf.kind !== 'GasCount') return
  if (value !== 'all' && value !== 'ice' && value !== 'nonIce') return
  replaceLeaf(index, {kind: 'GasCount', iceMode: value, condition: leaf.condition})
}

function setPlanetCountExcludeGiant(index: number, value: unknown): void {
  if (props.disabled) return
  const leaf = props.draft.conditions[index]
  if (!leaf || leaf.kind !== 'PlanetCount' || typeof value !== 'boolean') return
  replaceLeaf(index, {kind: 'PlanetCount', excludeGiant: value, condition: leaf.condition})
}

function setPlanetInDysonIncludeGiant(index: number, value: unknown): void {
  if (props.disabled) return
  const leaf = props.draft.conditions[index]
  if (!leaf || leaf.kind !== 'PlanetInDysonCount' || typeof value !== 'boolean') return
  replaceLeaf(index, {kind: 'PlanetInDysonCount', includeGiant: value, condition: leaf.condition})
}

function setXDistanceAll(index: number, value: unknown): void {
  if (props.disabled) return
  const leaf = props.draft.conditions[index]
  if (!leaf || leaf.kind !== 'XDistance' || typeof value !== 'boolean') return
  replaceLeaf(index, {kind: 'XDistance', all: value, condition: leaf.condition})
}

function conditionLeafAt(index: number): ConditionLeaf | null {
  const leaf = props.draft.conditions[index]
  return leaf && isConditionLeaf(leaf) ? leaf : null
}

function conditionTypeText(index: number): string {
  return conditionLeafAt(index)?.condition.type ?? 'Gte'
}

function setConditionType(index: number, value: unknown): void {
  if (props.disabled) return
  const leaf = conditionLeafAt(index)
  if (!leaf || typeof value !== 'string' || !conditionTypeOptions.some((option) => option.value === value)) return
  const nextType = value as ConditionComparison
  const current = leaf.condition
  let min: number
  let max: number
  let numeric: number
  if (isRangeCondition(current)) {
    min = current.min
    max = current.max
    numeric = current.min
  } else {
    min = Math.min(0, current.value)
    max = Math.max(0, current.value)
    numeric = current.value
  }
  const condition: ConditionDraft = nextType === 'Between' || nextType === 'NotBetween'
    ? {type: nextType, min, max}
    : {type: nextType, value: numeric}
  replaceLeaf(index, {...leaf, condition} as RuleDraftLeaf)
}

function setConditionValue(index: number, field: 'value' | 'min' | 'max', value: unknown): void {
  if (props.disabled) return
  const leaf = conditionLeafAt(index)
  if (!leaf) return
  const numeric = typeof value === 'number' && Number.isFinite(value) ? value : 0
  const current = leaf.condition
  if (!isRangeCondition(current)) {
    if (field === 'value') {
      replaceLeaf(index, {...leaf, condition: {type: current.type, value: numeric}} as RuleDraftLeaf)
    }
    return
  }
  if (field === 'min') {
    replaceLeaf(index, {...leaf, condition: {type: current.type, min: numeric, max: current.max}} as RuleDraftLeaf)
    return
  }
  if (field === 'max') {
    replaceLeaf(index, {...leaf, condition: {type: current.type, min: current.min, max: numeric}} as RuleDraftLeaf)
  }
}

function clearDraft(): void {
  if (props.disabled) return
  emit('clear')
}
</script>

<template>
  <!-- ~ 筛选规则 -->
  <!-- * 说明：支持当前预构建产物验证过的 16 类叶子条件、且/或组合及 16 条上限 -->
  <!-- * 交互：增删条件、切换条件类型与参数、应用当前星系筛选；原油阈值按每秒产量录入 -->
  <!-- * 边界：不提供实际矿量与 HiveCount；不执行任意脚本或自定义表达式 -->
  <section class="rule-panel" :class="{'search-rules': props.search}" aria-label="筛选规则">
    <header class="rule-heading">
      <div>
        <h2>筛选规则</h2>
        <p class="rule-subtitle">{{ props.draft.conditions.length }} / {{ MAX_RULE_LEAVES }} 条条件 · 原油阈值单位：每秒产量</p>
      </div>
      <n-button v-if="props.draft.conditions.length > 0" size="tiny" quaternary :disabled="props.disabled" @click="clearDraft">清空规则</n-button>
    </header>

    <div v-if="props.draft.conditions.length > 0" class="combine-row">
      <span class="combine-label">组合方式</span>
      <n-select
        size="small"
        class="combine-select"
        :value="props.draft.combine"
        :options="combineOptions"
        :disabled="props.disabled"
        aria-label="规则组合方式"
        @update:value="setCombine"
      />
    </div>

    <div v-if="props.draft.conditions.length === 0" class="rule-empty">
      点击「添加条件」设置恒星的筛选条件。
    </div>

    <div v-else class="condition-list">
      <div v-for="(leaf, index) in props.draft.conditions" :key="index" class="condition-block">
        <div class="condition-top">
          <span class="condition-order type-mono">{{ index + 1 }}</span>
          <n-select
            size="small"
            class="kind-select"
            :value="leaf.kind"
            :options="ruleKindOptions"
            :disabled="props.disabled"
            :aria-label="`第 ${index + 1} 条条件类型`"
            @update:value="changeKind(index, $event)"
          />
          <n-button size="tiny" quaternary class="remove-button" :disabled="props.disabled" :aria-label="`删除第 ${index + 1} 条条件`" @click="removeCondition(index)">
            <template #icon><Trash2 :size="14" /></template>
          </n-button>
        </div>

        <div class="condition-fields">
          <template v-if="leaf.kind === 'StarType'">
            <n-select
              size="small"
              multiple
              :value="leaf.starTypes.slice()"
              :options="starTypeOptions"
              :disabled="props.disabled"
              aria-label="恒星类型"
              @update:value="setStarTypes(index, $event)"
            />
          </template>
          <template v-else-if="leaf.kind === 'Spectr'">
            <n-select
              size="small"
              multiple
              :value="leaf.spectrs.slice()"
              :options="spectrOptions"
              :disabled="props.disabled"
              aria-label="光谱类型"
              @update:value="setSpectrs(index, $event)"
            />
          </template>
          <template v-else-if="leaf.kind === 'AverageVeinAmount'">
            <n-select
              size="small"
              :value="leaf.vein"
              :options="veinOptions"
              :disabled="props.disabled"
              aria-label="矿脉类型"
              @update:value="setVein(index, $event)"
            />
          </template>
          <template v-else-if="leaf.kind === 'PlanetCount'">
            <label class="switch-field">
              <n-switch size="small" :value="leaf.excludeGiant" :disabled="props.disabled" @update:value="setPlanetCountExcludeGiant(index, $event)" />
              <span>排除气态行星</span>
            </label>
          </template>
          <template v-else-if="leaf.kind === 'PlanetInDysonCount'">
            <label class="switch-field">
              <n-switch size="small" :value="leaf.includeGiant" :disabled="props.disabled" @update:value="setPlanetInDysonIncludeGiant(index, $event)" />
              <span>包含气态行星</span>
            </label>
          </template>
          <template v-else-if="leaf.kind === 'GasCount'">
            <n-select
              size="small"
              :value="leaf.iceMode"
              :options="gasCountModeOptions"
              :disabled="props.disabled"
              aria-label="气体行星范围"
              @update:value="setGasMode(index, $event)"
            />
          </template>
          <template v-else-if="leaf.kind === 'GasRate'">
            <n-select
              size="small"
              :value="leaf.gasType"
              :options="gasTypeOptions"
              :disabled="props.disabled"
              aria-label="气体类型"
              @update:value="setGasType(index, $event)"
            />
          </template>
          <template v-else-if="leaf.kind === 'OceanType'">
            <n-select
              size="small"
              :value="leaf.oceanType"
              :options="oceanTypeOptions"
              :disabled="props.disabled"
              aria-label="海洋类型"
              @update:value="setOceanType(index, $event)"
            />
          </template>
          <template v-else-if="leaf.kind === 'ThemeId'">
            <n-select
              size="small"
              multiple
              :value="leaf.themeIds.slice()"
              :options="themeOptions"
              :disabled="props.disabled"
              :max-tag-count="3"
              aria-label="星球主题"
              @update:value="setThemeIds(index, $event)"
            />
          </template>
          <template v-else-if="leaf.kind === 'XDistance'">
            <label class="switch-field">
              <n-switch size="small" :value="leaf.all" :disabled="props.disabled" @update:value="setXDistanceAll(index, $event)" />
              <span>检查所有黑洞和中子星</span>
            </label>
          </template>
          <template v-else-if="leaf.kind === 'Birth'">
            <span class="birth-hint">命中任一出生恒星即通过该条件。</span>
          </template>

          <div v-if="conditionOf(leaf)" class="condition-row">
            <n-select
              size="small"
              class="condition-type"
              :value="conditionTypeText(index)"
              :options="conditionTypeOptions"
              :disabled="props.disabled"
              aria-label="比较方式"
              @update:value="setConditionType(index, $event)"
            />
            <template v-if="isRangeCondition(conditionOf(leaf))">
              <span class="range-sep">从</span>
              <n-input-number
                size="small"
                class="condition-number"
                :show-button="false"
                :value="conditionMin(conditionOf(leaf))"
                :disabled="props.disabled"
                aria-label="最小值"
                @update:value="setConditionValue(index, 'min', $event)"
              />
              <span class="range-sep">到</span>
              <n-input-number
                size="small"
                class="condition-number"
                :show-button="false"
                :value="conditionMax(conditionOf(leaf))"
                :disabled="props.disabled"
                aria-label="最大值"
                @update:value="setConditionValue(index, 'max', $event)"
              />
            </template>
            <template v-else>
              <n-input-number
                size="small"
                class="condition-number"
                :show-button="false"
                :value="conditionValue(conditionOf(leaf))"
                :disabled="props.disabled"
                aria-label="阈值"
                @update:value="setConditionValue(index, 'value', $event)"
              />
            </template>
            <span v-if="isOilVeinLeaf(leaf)" class="unit-hint">/s</span>
          </div>
        </div>
      </div>
    </div>

    <div class="rule-actions">
      <n-button size="small" secondary :disabled="props.disabled || props.draft.conditions.length >= MAX_RULE_LEAVES" @click="addCondition">
        <template #icon><Plus :size="14" /></template>
        添加条件
      </n-button>
      <n-button v-if="!props.search" size="small" type="primary" :loading="props.busy" :disabled="props.disabled || !props.canApply || props.draft.conditions.length === 0" @click="emit('apply')">
        <template #icon><Filter :size="14" /></template>
        筛选当前星系
      </n-button>
    </div>

    <div class="rule-summary" :title="props.summary">
      <span class="summary-label">当前规则</span>
      <span class="summary-text">{{ props.summary }}</span>
    </div>

    <div v-if="props.filterApplied" class="filter-state">
      <span>
        {{ props.filterSource === 'search'
          ? '当前列表来自命中种子的搜索结果规则'
          : props.filterRuleMatchesDraft
            ? '当前星系已按上述规则筛选'
            : '规则草稿已修改，当前筛选仍按上次应用的规则' }}
      </span>
      <n-button size="tiny" quaternary :disabled="props.disabled" @click="emit('clear-filter')">
        <template #icon><X :size="13" /></template>
        清除筛选
      </n-button>
    </div>

    <div v-if="props.error" class="inline-error" role="alert">
      <AlertCircle :size="14" />
      <span>{{ props.error }}</span>
    </div>
  </section>
</template>

<style scoped lang="scss">
.rule-panel { border-top: 1px solid var(--ds-border-default); padding-top: 12px; }
.search-rules { border: 0; padding: 0; }
.search-rules .condition-list { max-height: none; overflow: visible; }
.search-rules .condition-top { max-width: 520px; }
.rule-heading { display: flex; align-items: flex-start; justify-content: space-between; gap: 10px; margin-bottom: 8px; }
h2 { margin: 0; font-size: 14px; font-weight: 600; }
.rule-subtitle { margin: 3px 0 0; color: var(--ds-text-muted); font-size: 11px; line-height: 1.5; }
.combine-row { display: flex; align-items: center; gap: 8px; margin-bottom: 8px; }
.combine-label { flex: 0 0 auto; color: var(--ds-text-secondary); font-size: 12px; }
.combine-select { width: 140px; }
.rule-empty { border: 1px dashed var(--ds-border-subtle); padding: 12px; color: var(--ds-text-muted); font-size: 12px; line-height: 1.6; }
.condition-list { display: flex; max-height: 360px; flex-direction: column; gap: 8px; overflow: auto; padding-right: 2px; }
.condition-block { border-left: 2px solid var(--ds-border-subtle); padding: 0 0 8px 8px; }
.condition-top { display: flex; align-items: center; gap: 6px; margin-bottom: 6px; }
.condition-order { flex: 0 0 auto; width: 18px; color: var(--ds-text-muted); font-size: 11px; }
.kind-select { min-width: 0; flex: 1; }
.remove-button { flex: 0 0 auto; }
.condition-fields { display: flex; flex-direction: column; gap: 6px; }
.condition-row { display: flex; flex-wrap: wrap; align-items: center; gap: 5px; }
.condition-type { width: 104px; }
.condition-number { width: 100px; }
.range-sep { color: var(--ds-text-muted); font-size: 11px; }
.unit-hint { color: var(--ds-text-muted); font-size: 11px; }
.switch-field { display: inline-flex; align-items: center; gap: 6px; color: var(--ds-text-secondary); font-size: 12px; }
.birth-hint { color: var(--ds-text-muted); font-size: 11px; line-height: 1.5; }
.rule-actions { display: flex; flex-wrap: wrap; gap: 8px; margin-top: 10px; }
.rule-summary { display: flex; gap: 6px; margin-top: 10px; border-top: 1px solid var(--ds-border-subtle); padding-top: 8px; font-size: 11px; line-height: 1.6; }
.summary-label { flex: 0 0 auto; color: var(--ds-text-muted); }
.summary-text { min-width: 0; overflow: hidden; color: var(--ds-text-secondary); text-overflow: ellipsis; white-space: nowrap; }
.filter-state { display: flex; align-items: center; justify-content: space-between; gap: 8px; margin-top: 8px; color: var(--ds-text-muted); font-size: 11px; line-height: 1.5; }
.inline-error { display: flex; align-items: flex-start; gap: 6px; margin-top: 8px; border-left: 2px solid var(--ds-danger, #b45454); padding: 6px 8px; background: var(--ds-danger-bg, rgb(180 84 84 / 0.08)); color: var(--ds-danger, #b45454); font-size: 12px; line-height: 1.5; }
.inline-error svg { flex-shrink: 0; margin-top: 2px; }
.type-mono { font-family: var(--ds-font-mono); }
</style>

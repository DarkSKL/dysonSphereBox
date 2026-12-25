<script setup lang="ts">
import {Trash2} from '@lucide/vue'
import {
  RESOURCE_VEINS,
  SPECTR_TYPES,
  STAR_TYPES,
  THEME_IDS,
  type ConditionComparison,
  type ConditionDraft,
  type GasItemId,
  type OceanItemId,
  type RuleDraftLeaf,
  type RuleDraftLeafKind,
  type SpectrType,
  type StarType,
  type VeinType,
} from '../../../packages/DSP-Seed-Finder/index'
import {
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

// =============== 单条条件编辑器 ===============
// 说明：编辑规则草稿中的一条叶子条件；原油阈值保持每秒产量，提交时由包内编译函数统一换算。
// 边界：只更新传入的叶子草稿，不持有整组列表或嵌套组合关系。
const props = defineProps<{
  leaf: RuleDraftLeaf
  order: number
  disabled: boolean
}>()

const emit = defineEmits<{
  (event: 'update:leaf', leaf: RuleDraftLeaf): void
  (event: 'remove'): void
}>()

function replaceLeaf(leaf: RuleDraftLeaf): void {
  emit('update:leaf', leaf)
}

function isLeafKind(value: unknown): value is RuleDraftLeafKind {
  return typeof value === 'string' && ruleKindOptions.some((option) => option.value === value)
}

function changeKind(value: unknown): void {
  if (props.disabled || !isLeafKind(value)) return
  replaceLeaf(createDefaultLeaf(value))
}

function setStarTypes(value: unknown): void {
  if (props.disabled || !Array.isArray(value)) return
  const starTypes = value.filter((item): item is StarType => typeof item === 'string' && (STAR_TYPES as readonly string[]).includes(item))
  if (starTypes.length === 0) return
  replaceLeaf({kind: 'StarType', starTypes})
}

function setSpectrs(value: unknown): void {
  if (props.disabled || !Array.isArray(value)) return
  const spectrs = value.filter((item): item is SpectrType => typeof item === 'string' && (SPECTR_TYPES as readonly string[]).includes(item))
  if (spectrs.length === 0) return
  replaceLeaf({kind: 'Spectr', spectrs})
}

function setVein(value: unknown): void {
  if (props.disabled) return
  const leaf = props.leaf
  if (leaf.kind !== 'AverageVeinAmount') return
  if (typeof value !== 'string' || !(RESOURCE_VEINS as readonly string[]).includes(value)) return
  replaceLeaf({kind: 'AverageVeinAmount', vein: value as VeinType, condition: leaf.condition})
}

function setGasType(value: unknown): void {
  if (props.disabled) return
  const leaf = props.leaf
  if (leaf.kind !== 'GasRate') return
  if (typeof value !== 'number' || !Number.isFinite(value) || !gasTypeOptions.some((option) => option.value === value)) return
  replaceLeaf({kind: 'GasRate', gasType: value as GasItemId, condition: leaf.condition})
}

function setOceanType(value: unknown): void {
  if (props.disabled) return
  const leaf = props.leaf
  if (leaf.kind !== 'OceanType') return
  if (typeof value !== 'number' || !Number.isFinite(value) || !oceanTypeOptions.some((option) => option.value === value)) return
  replaceLeaf({kind: 'OceanType', oceanType: value as OceanItemId})
}

function setThemeIds(value: unknown): void {
  if (props.disabled || !Array.isArray(value)) return
  const themeIds = value.filter((item): item is number => typeof item === 'number' && Number.isInteger(item) && (THEME_IDS as readonly number[]).includes(item))
  if (themeIds.length === 0) return
  replaceLeaf({kind: 'ThemeId', themeIds})
}

function setGasMode(value: unknown): void {
  if (props.disabled) return
  const leaf = props.leaf
  if (leaf.kind !== 'GasCount') return
  if (value !== 'all' && value !== 'ice' && value !== 'nonIce') return
  replaceLeaf({kind: 'GasCount', iceMode: value, condition: leaf.condition})
}

function setPlanetCountExcludeGiant(value: unknown): void {
  if (props.disabled) return
  const leaf = props.leaf
  if (leaf.kind !== 'PlanetCount' || typeof value !== 'boolean') return
  replaceLeaf({kind: 'PlanetCount', excludeGiant: value, condition: leaf.condition})
}

function setPlanetInDysonIncludeGiant(value: unknown): void {
  if (props.disabled) return
  const leaf = props.leaf
  if (leaf.kind !== 'PlanetInDysonCount' || typeof value !== 'boolean') return
  replaceLeaf({kind: 'PlanetInDysonCount', includeGiant: value, condition: leaf.condition})
}

function setXDistanceAll(value: unknown): void {
  if (props.disabled) return
  const leaf = props.leaf
  if (leaf.kind !== 'XDistance' || typeof value !== 'boolean') return
  replaceLeaf({kind: 'XDistance', all: value, condition: leaf.condition})
}

function conditionLeaf(): ConditionLeaf | null {
  return isConditionLeaf(props.leaf) ? props.leaf : null
}

function conditionTypeText(): string {
  return conditionLeaf()?.condition.type ?? 'Gte'
}

function setConditionType(value: unknown): void {
  if (props.disabled) return
  const leaf = conditionLeaf()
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
  replaceLeaf({...leaf, condition} as RuleDraftLeaf)
}

function setConditionValue(field: 'value' | 'min' | 'max', value: unknown): void {
  if (props.disabled) return
  const leaf = conditionLeaf()
  if (!leaf) return
  const numeric = typeof value === 'number' && Number.isFinite(value) ? value : 0
  const current = leaf.condition
  if (!isRangeCondition(current)) {
    if (field === 'value') {
      replaceLeaf({...leaf, condition: {type: current.type, value: numeric}} as RuleDraftLeaf)
    }
    return
  }
  if (field === 'min') {
    replaceLeaf({...leaf, condition: {type: current.type, min: numeric, max: current.max}} as RuleDraftLeaf)
    return
  }
  if (field === 'max') {
    replaceLeaf({...leaf, condition: {type: current.type, min: current.min, max: numeric}} as RuleDraftLeaf)
  }
}
</script>

<template>
  <div class="condition-block">
    <div class="condition-top">
      <span class="condition-order type-mono">{{ props.order }}</span>
      <n-select
        size="small"
        class="kind-select"
        :value="props.leaf.kind"
        :options="ruleKindOptions"
        :disabled="props.disabled"
        :aria-label="`第 ${props.order} 条条件类型`"
        @update:value="changeKind"
      />
      <n-button size="tiny" quaternary class="remove-button" :disabled="props.disabled" :aria-label="`删除第 ${props.order} 条条件`" @click="emit('remove')">
        <template #icon><Trash2 :size="14" /></template>
      </n-button>
    </div>

    <div class="condition-fields">
      <template v-if="props.leaf.kind === 'StarType'">
        <n-select
          size="small"
          multiple
          :value="props.leaf.starTypes.slice()"
          :options="starTypeOptions"
          :disabled="props.disabled"
          aria-label="恒星类型"
          @update:value="setStarTypes"
        />
      </template>
      <template v-else-if="props.leaf.kind === 'Spectr'">
        <n-select
          size="small"
          multiple
          :value="props.leaf.spectrs.slice()"
          :options="spectrOptions"
          :disabled="props.disabled"
          aria-label="光谱类型"
          @update:value="setSpectrs"
        />
      </template>
      <template v-else-if="props.leaf.kind === 'AverageVeinAmount'">
        <n-select
          size="small"
          :value="props.leaf.vein"
          :options="veinOptions"
          :disabled="props.disabled"
          aria-label="矿脉类型"
          @update:value="setVein"
        />
      </template>
      <template v-else-if="props.leaf.kind === 'PlanetCount'">
        <label class="switch-field">
          <n-switch size="small" :value="props.leaf.excludeGiant" :disabled="props.disabled" @update:value="setPlanetCountExcludeGiant" />
          <span>排除气态行星</span>
        </label>
      </template>
      <template v-else-if="props.leaf.kind === 'PlanetInDysonCount'">
        <label class="switch-field">
          <n-switch size="small" :value="props.leaf.includeGiant" :disabled="props.disabled" @update:value="setPlanetInDysonIncludeGiant" />
          <span>包含气态行星</span>
        </label>
      </template>
      <template v-else-if="props.leaf.kind === 'GasCount'">
        <n-select
          size="small"
          :value="props.leaf.iceMode"
          :options="gasCountModeOptions"
          :disabled="props.disabled"
          aria-label="气体行星范围"
          @update:value="setGasMode"
        />
      </template>
      <template v-else-if="props.leaf.kind === 'GasRate'">
        <n-select
          size="small"
          :value="props.leaf.gasType"
          :options="gasTypeOptions"
          :disabled="props.disabled"
          aria-label="气体类型"
          @update:value="setGasType"
        />
      </template>
      <template v-else-if="props.leaf.kind === 'OceanType'">
        <n-select
          size="small"
          :value="props.leaf.oceanType"
          :options="oceanTypeOptions"
          :disabled="props.disabled"
          aria-label="海洋类型"
          @update:value="setOceanType"
        />
      </template>
      <template v-else-if="props.leaf.kind === 'ThemeId'">
        <n-select
          size="small"
          multiple
          :value="props.leaf.themeIds.slice()"
          :options="themeOptions"
          :disabled="props.disabled"
          :max-tag-count="3"
          aria-label="星球主题"
          @update:value="setThemeIds"
        />
      </template>
      <template v-else-if="props.leaf.kind === 'XDistance'">
        <label class="switch-field">
          <n-switch size="small" :value="props.leaf.all" :disabled="props.disabled" @update:value="setXDistanceAll" />
          <span>检查所有黑洞和中子星</span>
        </label>
      </template>
      <template v-else-if="props.leaf.kind === 'Birth'">
        <span class="birth-hint">命中任一出生恒星即通过该条件。</span>
      </template>

      <div v-if="conditionOf(props.leaf)" class="condition-row">
        <n-select
          size="small"
          class="condition-type"
          :value="conditionTypeText()"
          :options="conditionTypeOptions"
          :disabled="props.disabled"
          aria-label="比较方式"
          @update:value="setConditionType"
        />
        <template v-if="isRangeCondition(conditionOf(props.leaf))">
          <span class="range-sep">从</span>
          <n-input-number
            size="small"
            class="condition-number"
            :show-button="false"
            :value="conditionMin(conditionOf(props.leaf))"
            :disabled="props.disabled"
            aria-label="最小值"
            @update:value="setConditionValue('min', $event)"
          />
          <span class="range-sep">到</span>
          <n-input-number
            size="small"
            class="condition-number"
            :show-button="false"
            :value="conditionMax(conditionOf(props.leaf))"
            :disabled="props.disabled"
            aria-label="最大值"
            @update:value="setConditionValue('max', $event)"
          />
        </template>
        <template v-else>
          <n-input-number
            size="small"
            class="condition-number"
            :show-button="false"
            :value="conditionValue(conditionOf(props.leaf))"
            :disabled="props.disabled"
            aria-label="阈值"
            @update:value="setConditionValue('value', $event)"
          />
        </template>
        <span v-if="isOilVeinLeaf(props.leaf)" class="unit-hint">/s</span>
      </div>
    </div>
  </div>
</template>

<style scoped lang="scss">
.condition-block { border-left: 2px solid var(--ds-border-subtle); padding: 0 0 8px 8px; }
.condition-top { display: flex; align-items: center; max-width: 560px; gap: 6px; margin-bottom: 6px; }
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
.type-mono { font-family: var(--ds-font-mono); }
</style>

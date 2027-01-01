<script setup lang="ts">
import {Trash2} from '@lucide/vue'
import {
  RESOURCE_VEINS,
  SPECTR_TYPES,
  STAR_TYPES,
  THEME_IDS,
  type ConditionDraft,
  type GasItemId,
  type OceanItemId,
  type RuleDraftLeaf,
  type RuleDraftLeafKind,
  type SpectrType,
  type StarType,
  type VeinType,
} from '../../../types/seed'
import {
  createDefaultLeaf,
  describeLeafCost,
  gasCountModeOptions,
  gasTypeOptions,
  groupedRuleKindOptions,
  isConditionLeaf,
  isOilVeinLeaf,
  oceanTypeOptions,
  ruleKindOptions,
  spectrOptions,
  starTypeOptions,
  themeOptions,
  veinOptions,
} from '../../../services/dysonSphere/seed-presentation'
import {computed} from 'vue'
import type {SelectGroupOption} from 'naive-ui'
import ConditionInput from './condition-input.vue'

// =============== 单条条件编辑器 ===============
// 说明：编辑规则草稿中的一条叶子条件；原油阈值保持每秒产量，提交时由包内编译函数统一换算。
// 边界：只更新传入的叶子草稿，不持有整组列表或嵌套组合关系。
const props = defineProps<{
  leaf: RuleDraftLeaf
  order: number
  disabled: boolean
  compact?: boolean
}>()

const costInfo = computed(() => describeLeafCost(props.leaf))
const kindSelectOptions: SelectGroupOption[] = groupedRuleKindOptions.map((group) => ({
  type: 'group',
  label: group.label,
  key: group.key,
  children: group.children.map((item) => ({label: item.label, value: item.value})),
}))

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
  if (leaf.kind !== 'AverageVeinAmount' && leaf.kind !== 'VeinAmount') return
  if (typeof value !== 'string' || !(RESOURCE_VEINS as readonly string[]).includes(value)) return
  replaceLeaf({...leaf, vein: value as VeinType})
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
  if (props.disabled || !Array.isArray(value) || props.leaf.kind !== 'ThemeId') return
  const themeIds = value.filter((item): item is number => typeof item === 'number' && Number.isInteger(item) && (THEME_IDS as readonly number[]).includes(item))
  if (themeIds.length === 0) return
  replaceLeaf({...props.leaf, themeIds})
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

function setCondition(condition: ConditionDraft): void {
  if (!props.disabled && isConditionLeaf(props.leaf)) replaceLeaf({...props.leaf, condition})
}
</script>

<template>
  <div class="condition-block" :class="{'is-compact': props.compact}">
    <div class="condition-head-row">
      <n-select
        size="small"
        class="kind-select"
        filterable
        :value="props.leaf.kind === 'Unselected' ? null : props.leaf.kind"
        placeholder="选择条件类型…"
        :status="props.leaf.kind === 'Unselected' ? 'error' : undefined"
        :options="kindSelectOptions"
        :disabled="props.disabled"
        :aria-label="`第 ${props.order} 条条件类型`"
        @update:value="changeKind"
      />
      <span
        v-if="props.leaf.kind !== 'Unselected'"
        class="cost-dot"
        :class="`is-${costInfo.tier}`"
        :title="`剪枝速度：${costInfo.label}（引擎优先级 P${costInfo.score}，数值越小越先剪枝）`"
        :aria-label="`剪枝速度：${costInfo.label}`"
      />
      <button
        type="button"
        class="remove-button"
        :disabled="props.disabled"
        :aria-label="`删除本块第 ${props.order} 条条件`"
        title="删除条件"
        @click="emit('remove')"
      >
        <Trash2 :size="12" />
      </button>
    </div>
    <div v-if="props.leaf.kind !== 'Unselected'" class="condition-fields">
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
      <template v-else-if="props.leaf.kind === 'AverageVeinAmount' || props.leaf.kind === 'VeinAmount'">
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
        <label class="switch-field">
          <n-switch size="small" :value="props.leaf.negate ?? false" :disabled="props.disabled"
            @update:value="value => props.leaf.kind === 'ThemeId' && replaceLeaf({...props.leaf, negate: value})" />
          <span>不存在任何所选主题</span>
        </label>
      </template>
      <template v-else-if="props.leaf.kind === 'HiveCount'">
        <label class="switch-field">
          <n-switch size="small" :value="props.leaf.initial" :disabled="props.disabled"
            @update:value="value => props.leaf.kind === 'HiveCount' && replaceLeaf({...props.leaf, initial: value})" />
          <span>{{ props.leaf.initial ? '初始巢穴数量' : '最大巢穴数量' }}</span>
        </label>
      </template>
      <template v-else-if="props.leaf.kind === 'SpectrDistance'">
        <n-select size="small" :value="props.leaf.spectr" :options="spectrOptions" :disabled="props.disabled"
          aria-label="周围恒星光谱"
          @update:value="value => props.leaf.kind === 'SpectrDistance' && replaceLeaf({...props.leaf, spectr: value})" />
        <ConditionInput :condition="props.leaf.distanceCondition" :disabled="props.disabled" label="距离（光年）"
          @update:condition="distanceCondition => props.leaf.kind === 'SpectrDistance' && replaceLeaf({...props.leaf, distanceCondition})" />
        <ConditionInput :condition="props.leaf.countCondition" :disabled="props.disabled" label="数量（颗）"
          @update:condition="countCondition => props.leaf.kind === 'SpectrDistance' && replaceLeaf({...props.leaf, countCondition})" />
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

      <ConditionInput v-if="isConditionLeaf(props.leaf)" :condition="props.leaf.condition"
        :disabled="props.disabled" @update:condition="setCondition">
        <span v-if="isOilVeinLeaf(props.leaf)" class="unit-hint">/s</span>
      </ConditionInput>
    </div>
  </div>
</template>

<style scoped lang="scss">
.condition-block {
  display: flex;
  flex-direction: column;
  gap: 5px;
  min-width: 0;
}
.condition-head-row {
  display: flex;
  align-items: center;
  gap: 5px;
  min-width: 0;
}
.kind-select { flex: 1; min-width: 0; }
.cost-dot {
  flex: 0 0 auto;
  width: 6px;
  height: 6px;
  border-radius: 50%;

  &.is-fast { background: var(--ds-success); }
  &.is-medium { background: var(--ds-warning); }
  &.is-slow { background: var(--ds-error); }
}
.condition-fields { display: flex; flex-wrap: wrap; align-items: center; gap: 5px; min-width: 0; }
.condition-fields > :deep(.n-select) { width: 100%; max-width: 240px; }
.is-compact .condition-fields > :deep(.n-select) { max-width: 100%; }
.remove-button {
  display: inline-flex;
  flex: 0 0 auto;
  align-items: center;
  justify-content: center;
  width: 20px;
  height: 20px;
  padding: 0;
  border: 0;
  border-radius: 3px;
  background: transparent;
  color: var(--ds-text-muted);
  cursor: pointer;
  opacity: 0.58;
  transition: opacity 120ms ease, color 120ms ease, background-color 120ms ease;

  .condition-block:hover &,
  &:focus-visible {
    opacity: 1;
  }

  &:hover:not(:disabled) {
    background: var(--ds-hover-bg);
    color: var(--ds-error);
  }

  &:disabled {
    opacity: 0.28;
    cursor: not-allowed;
  }
}
.unit-hint { color: var(--ds-text-muted); font-size: 11px; }
.switch-field { display: inline-flex; align-items: center; gap: 6px; color: var(--ds-text-secondary); font-size: 11.5px; }
.birth-hint { color: var(--ds-text-muted); font-size: 11px; line-height: 1.5; }
.type-mono { font-family: var(--ds-font-mono); }
</style>

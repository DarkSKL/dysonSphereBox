<script setup lang="ts">
import type {ConditionComparison, ConditionDraft} from '../../../types/seed'
import {conditionTypeOptions, isRangeCondition} from '../../../services/dysonSphere/seed-presentation'

// 数值规则、周围恒星计数和距离共用比较控件；最终范围由规则编译层校验。
const props = defineProps<{condition: ConditionDraft; disabled: boolean; label?: string}>()
const emit = defineEmits<{(event: 'update:condition', value: ConditionDraft): void}>()

function changeType(type: ConditionComparison): void {
  const current = props.condition
  const value = isRangeCondition(current) ? current.min : current.value
  const high = isRangeCondition(current) ? current.max : Math.max(0, value)
  emit('update:condition', type === 'Between' || type === 'NotBetween'
    ? {type, min: isRangeCondition(current) ? current.min : Math.min(0, value), max: high}
    : {type, value})
}

function changeNumber(field: 'min' | 'max' | 'value', value: number | null): void {
  const current = props.condition
  const numeric = value ?? 0
  if (isRangeCondition(current)) {
    if (field !== 'value') emit('update:condition', {...current, [field]: numeric})
  } else {
    emit('update:condition', {type: current.type, value: numeric})
  }
}
</script>

<template>
  <div class="condition-row">
    <span v-if="props.label" class="hint">{{ props.label }}</span>
    <n-select
      size="small"
      class="condition-type"
      :value="props.condition.type"
      :options="conditionTypeOptions"
      :disabled="props.disabled"
      :aria-label="`${props.label ?? '条件'}比较方式`"
      @update:value="changeType"
    />
    <template v-if="isRangeCondition(props.condition)">
      <n-input-number
        size="small"
        class="condition-number is-range"
        :show-button="false"
        :value="props.condition.min"
        :disabled="props.disabled"
        :aria-label="`${props.label ?? '条件'}最小值`"
        @update:value="changeNumber('min', $event)"
      />
      <span class="hint">–</span>
      <n-input-number
        size="small"
        class="condition-number is-range"
        :show-button="false"
        :value="props.condition.max"
        :disabled="props.disabled"
        :aria-label="`${props.label ?? '条件'}最大值`"
        @update:value="changeNumber('max', $event)"
      />
    </template>
    <n-input-number
      v-else
      size="small"
      class="condition-number"
      :show-button="false"
      :value="'value' in props.condition ? props.condition.value : 0"
      :disabled="props.disabled"
      :aria-label="`${props.label ?? '条件'}阈值`"
      @update:value="changeNumber('value', $event)"
    />
    <slot />
  </div>
</template>

<style scoped lang="scss">
.condition-row {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 5px;
  width: 100%;
  min-width: 0;
}

.condition-type {
  width: 108px;
  flex: 0 0 auto;
}

.condition-number {
  flex: 1 1 76px;
  min-width: 68px;

  &.is-range {
    flex: 1 1 56px;
    min-width: 52px;
  }
}

.hint {
  color: var(--ds-text-muted);
  font-size: 10.5px;
  flex: 0 0 auto;
}
</style>

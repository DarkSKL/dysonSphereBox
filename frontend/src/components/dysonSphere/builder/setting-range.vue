<script setup lang="ts">
import {computed, ref, watch} from 'vue'
import RangeReadout from './range-readout.vue'
import {clamp} from '../../../packages/blueprint-builder/planet'
import {fmt} from '../../../packages/blueprint-builder/production'

// =============== 滑条 ===============
// 拖动中只更新读数。松手使用一次事务写入，避免一次拖动占满整个撤销历史。
const props = withDefaults(
  defineProps<{
    label: string
    value: number
    min: number
    max: number
    step?: number
    digits?: number
    unit?: string
    off?: string
    infinite?: boolean
    disabled?: boolean
  }>(),
  {step: 1, unit: '', infinite: false},
)
const emit = defineEmits<{change: [value: number]}>()
const preview = ref<number>()
watch(
  () => [props.value, props.min, props.max, props.disabled],
  () => {
    preview.value = undefined
  },
)
const current = computed(() => preview.value ?? props.value)
const percent = computed(() => clamp((100 * (current.value - props.min)) / (props.max - props.min || 1), 0, 100))
function read(e: Event) {
  return (e.target as HTMLInputElement).valueAsNumber
}
function apply(e: Event) {
  preview.value = undefined
  emit('change', read(e))
}
</script>

<template>
  <!-- ~ 配置数值 -->
  <!-- * 交互：鼠标拖动或方向键调整，按原生参数的单位提交 -->
  <div class="bp-slider">
    <span>{{ label }}</span>
    <input
      type="range"
      :min="min"
      :max="max"
      :step="step"
      :value="current"
      :disabled="disabled"
      :aria-label="label"
      :style="{'--progress': percent + '%'}"
      @input="preview = read($event)"
      @change="apply"
      @pointercancel="preview = undefined"
    />
    <RangeReadout
      :label="label"
      :value="value"
      :min="min"
      :max="max"
      :step="step"
      :disabled="disabled"
      @change="emit('change', $event)"
    >
      {{
        infinite && current >= max
          ? '∞'
          : off && current === 0
            ? off
            : (digits == null ? fmt(current) : current.toFixed(digits)) + unit
      }}
    </RangeReadout>
  </div>
</template>

<style scoped lang="scss">
.builder-viewport .bp-slider {
  display: grid;
  grid-template-columns: 118px minmax(62px, 1fr) 66px;
  align-items: center;
  width: 100%;
  gap: 8px;
  font-size: 12px;
  min-height: 24px;
  white-space: nowrap;
  color: #cfe6f5;
  input[type='range'] {
    appearance: none;
    height: 19px;
    min-width: 0;
    margin: 0;
    border: none;
    cursor: ew-resize;
    border-radius: 0;
    background: linear-gradient(to right, #f0f0ea var(--progress), rgb(1 5 10 / 0.67) var(--progress)) center / 100% 4px
      no-repeat;
    &:disabled {
      opacity: 0.42;
      cursor: default;
    }
    &:focus-visible {
      outline: 1px solid #91e5fb;
      outline-offset: 1px;
    }
    &::-webkit-slider-thumb {
      appearance: none;
      background: #fff;
      width: 5px;
      height: 8px;
      transition:
        height 90ms,
        box-shadow 90ms;
      box-shadow: 0 0 2px #020617;
    }
    &:enabled:hover::-webkit-slider-thumb {
      height: 12px;
      box-shadow: 0 0 5px #86efff;
    }
    &::-moz-range-thumb {
      width: 5px;
      height: 8px;
      border: none;
      border-radius: 0;
      background: white;
    }
  }
  output {
    text-align: right;
    font: 650 12px var(--ds-font-display);
    color: #e6fbff;
    text-shadow: 0 1px 3px #06090e;
  }
}
</style>

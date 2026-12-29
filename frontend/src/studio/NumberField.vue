<script setup lang="ts">
import {clamp, round} from './geometry'

// 空白表示继承布局规则。数值在提交时收敛到手册允许的范围。
const props = withDefaults(defineProps<{label: string; value?: number; fallback?: number; min?: number; max?: number; step?: number; unit?: string}>(),
  {min: 0, max: 16384, step: 1})
const emit = defineEmits<{change: [value?: number]}>()
function update(event: Event) {
  const input = event.target as HTMLInputElement
  if (!input.value) { emit('change',undefined); return }
  const raw = Number(input.value)
  const value = clamp(props.step === 1 ? Math.round(raw) : round(raw), props.min, props.max)
  input.value = String(value)
  emit('change',value)
}
</script>
<template>
  <!-- ~ 统一像素、百分比和比例输入 -->
  <label class="studio-field">
    <span>{{ label }}<small v-if="unit">{{ unit }}</small></span>
    <input class="studio-input" type="number" :aria-label="label" :value="value" :min="min" :max="max" :step="step"
      :placeholder="fallback === undefined ? '自动' : String(fallback)" @change="update" @keydown.enter="($event.target as HTMLInputElement).blur()" />
  </label>
</template>
<style scoped>small { margin-left: auto; color: var(--ds-text-muted); font: 11px var(--ds-font-display); }</style>

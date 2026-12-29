<script setup lang="ts">
import {onBeforeUnmount} from 'vue'
import {useStudio} from './store'

// 将拖动中的实时预览合成一次撤销。键盘操作和单击同样保留数值反馈。
withDefaults(defineProps<{label: string; value: number; min?: number; max?: number; unit?: string; automatic?: boolean}>(),
  {min: 0, max: 100, unit: '%'})
const emit = defineEmits<{change: [value: number]}>()
const {model} = useStudio()
let editing = false
function begin() {
  if (editing) return
  editing = true
  model.gesture(true)
}
function finish() {
  if (!editing) return
  editing = false
  model.gesture(false)
}
onBeforeUnmount(finish)
</script>
<template>
  <!-- ~ 数字与滑块始终显示相同单位 -->
  <label class="slider studio-field">
    <span>{{ label }}<output class="studio-num">{{ automatic ? '自动' : value + unit }}</output></span>
    <input type="range" :min="min" :max="max" step="1" :aria-label="label" :aria-valuetext="automatic ? '自动' : value + unit" :value="value"
      @pointerdown="begin" @change="finish" @pointerup="finish" @pointercancel="finish" @lostpointercapture="finish" @blur="finish"
      @input="emit('change',($event.target as HTMLInputElement).valueAsNumber)" />
  </label>
</template>
<style scoped>
.slider { gap: 2px; }
output { margin-left: auto; color: var(--ds-text-primary); }
input { width: 100%; height: 18px; margin: 0; accent-color: var(--ds-brand); cursor: pointer; }
</style>

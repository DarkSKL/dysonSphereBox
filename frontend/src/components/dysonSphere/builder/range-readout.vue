<script setup lang="ts">
import {nextTick, ref, watch} from 'vue'
import {useBuilder} from '../../../composables/dysonSphere/useBlueprintBuilder'

// =============== 滑条精确输入 ===============
// 读数原位切换。Enter 或失焦提交一次，Esc、撤销和外部更新都丢弃未提交的草稿。
const props = defineProps<{label: string; value: number; min: number; max: number; step: number; disabled?: boolean}>()
const emit = defineEmits<{change: [value: number]}>()
const {message} = useBuilder()
const editing = ref(false)
const field = ref<HTMLInputElement>()
watch(
  () => [props.value, props.min, props.max, props.disabled],
  () => {
    editing.value = false
  },
)
async function edit() {
  editing.value = true
  await nextTick()
  field.value?.select()
}
function commit(enter: boolean) {
  const input = field.value
  if (!input || !editing.value) return
  if (!input.validity.valid) {
    message(`${props.label}可填 ${props.min} 至 ${props.max}，步长 ${props.step}`, true)
    if (enter) return
  } else if (input.valueAsNumber !== props.value) emit('change', input.valueAsNumber)
  editing.value = false
}
</script>

<template>
  <!-- ~ 参数读数 -->
  <output class="bp-readout">
    <input
      v-if="editing"
      ref="field"
      type="number"
      required
      :value="value"
      :aria-label="'输入' + label"
      :min="min"
      :max="max"
      :step="step"
      @keydown.stop
      @keydown.enter.prevent="commit(true)"
      @keydown.esc.prevent="editing = false"
      @blur="commit(false)"
    />
    <button
      v-else
      type="button"
      :disabled="disabled"
      :title="disabled ? '' : '点击输入' + label"
      :aria-label="'编辑' + label"
      @click="edit"
    >
      <slot />
    </button>
  </output>
</template>

<style scoped lang="scss">
.builder-viewport .bp-readout {
  position: relative;
  min-width: 0;
  font-variant-numeric: tabular-nums;
  button {
    text-align: right;
    width: 100%;
    &:enabled:hover {
      color: var(--bp-cyan);
      cursor: text;
    }
    &:disabled {
      opacity: 0.7;
    }
  }
  input[type='number'] {
    position: absolute;
    top: 50%;
    right: -2px;
    transform: translateY(-50%);
    width: max(100%, 49px);
    height: 18px;
    font: inherit;
    font-size: 11px;
    text-align: right;
    padding: 0 2px;
    appearance: textfield;
    border-color: var(--bp-cyan);
    z-index: 3;
    &::-webkit-inner-spin-button,
    &::-webkit-outer-spin-button {
      appearance: none;
      margin: 0;
    }
    &:invalid {
      border-color: var(--bp-warn);
    }
  }
}
</style>

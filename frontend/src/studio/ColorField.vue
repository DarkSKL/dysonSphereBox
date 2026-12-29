<script setup lang="ts">
import {X} from '@lucide/vue'

// 只写入六位或带透明通道的十六进制颜色，清空后继承原值。
const props = defineProps<{label: string; value?: string; presets?: boolean; opaque?: boolean}>()
const swatches = ['#FFFFFF','#1C1C1E','#4CC2FF','#04111D','#2D62D8','#8472EF','#FFE4AA']
const emit = defineEmits<{change: [value?: string]}>()
function color(value: string | null) {
  if (!value) emit('change', undefined)
  else if (/^#(?:[\da-f]{3}|[\da-f]{6}|[\da-f]{8})$/i.test(value)) emit('change',props.opaque ? value.slice(0,7) : value)
}
</script>
<template>
  <!-- ~ 支持透明度的颜色控件 -->
  <div class="studio-field">
    <span>{{ label }}</span>
    <div class="studio-row color-control">
      <template v-if="presets">
        <button v-for="[id,text] in [['','跟随'],['#FFFFFF','白字'],['#19191C','黑字']]" :key="id" class="studio-btn line tone"
          :class="{active:(value || '').toUpperCase() === id}" :aria-pressed="(value || '').toUpperCase() === id"
          :title="id ? text : '跟随页面或盒子的文字颜色'" @click="emit('change', id || undefined)">{{ text }}</button>
      </template>
      <n-color-picker size="small" :value="value ?? null" :modes="['hex']" :show-alpha="!opaque" :actions="['confirm']"
        :swatches="opaque ? swatches : [...swatches,'#00000000']"
        @update:value="color" />
      <button v-if="value && !presets" :aria-label="'清除' + label" class="reset" @click="emit('change',undefined)"><X :size="12" /></button>
    </div>
  </div>
</template>
<style scoped>
.color-control { position: relative; }
.color-control .tone { font-size: 12px; padding: 3px 8px; }
.tone ~ :deep(.n-color-picker) { flex: 1; min-width: 22px; }
.tone ~ :deep(.n-color-picker-trigger__value) { display: none; }
.reset { position: absolute; top: -20px; right: 0; width: 14px; height: 14px; cursor: pointer; display: grid; place-items: center; }
.color-control :deep(.n-color-picker-trigger__value) { font: 10px var(--ds-font-mono); }
</style>

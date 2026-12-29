<script setup lang="ts">
import {computed} from 'vue'
import type {Frame, Layer, Navigation} from '../services/theme/types'
import {frameUnits} from '../services/theme/layout'
import {round} from './geometry'
import NumberField from './NumberField.vue'

// 位置相对于当前父级。清空宽高允许流式布局分配空间。
const props = defineProps<{node: Layer | Navigation; flow?: boolean}>()
const box = computed(() => props.node.frame)
function usePercent(enabled: boolean) {
  if (!('type' in props.node) || enabled === !!box.value?.unit) return
  const el = document.querySelector<HTMLElement>('[data-design-plane] [data-layer="' + CSS.escape(props.node.id) + '"]')
  const parent = (el?.offsetParent ?? el?.parentElement) as HTMLElement | null
  if (!el || !parent?.clientWidth || !parent.clientHeight) return
  const units = frameUnits({unit: '%'}, parent.clientWidth, parent.clientHeight)
  const f: Frame = {...box.value, position: 'absolute'}
  const x = enabled ? 1 / units.x : units.x, y = enabled ? 1 / units.y : units.y
  const convert = (n: number) => Math.max(-16384, Math.min(16384, round(n)))
  if (f.x != null) f.x = convert(f.x * x)
  if (f.y != null) f.y = convert(f.y * y)
  if (f.width != null) f.width = convert(f.width * x)
  else if (enabled && el.offsetWidth) f.width = convert(el.offsetWidth * x)
  if (f.height != null) f.height = convert(f.height * y)
  else if (enabled && el.offsetHeight) f.height = convert(el.offsetHeight * y)
  if (enabled) f.unit = '%'
  else delete f.unit
  props.node.frame = f
}
function set<K extends keyof Frame>(key: K, value: Frame[K]) {
  if (key === 'position' && value === 'flow') {
    usePercent(false)
    if (box.value?.unit) return
  }
  const frame = props.node.frame ??= {}
  if (value === undefined) delete frame[key]
  else frame[key] = value
}
</script>
<template>
  <!-- ~ 布局、尺寸、偏移和锚点 -->
  <div class="studio-fields">
    <template v-if="flow">
      <label class="studio-field"><span>定位方式</span>
        <select class="studio-input" :value="box?.position || 'flow'" @change="set('position',($event.target as HTMLSelectElement).value as Frame['position'])">
          <option value="flow">跟随排列</option><option value="absolute">自由定位</option>
        </select>
      </label>
      <NumberField label="伸展权重" :value="box?.grow" :max="100" :step=".1" @change="set('grow',$event)" />
    </template>
    <label v-if="'type' in node && (!flow || box?.position === 'absolute')" class="studio-field"><span>随窗口变化</span>
      <select class="studio-input" :value="box?.unit || 'px'" @change="usePercent(($event.target as HTMLSelectElement).value === '%')">
        <option value="px">固定像素</option><option value="%">按父层比例</option>
      </select>
    </label>
    <NumberField label="水平偏移" :unit="box?.unit || 'X'" :min="-16384" :step=".1" :value="box?.x" :fallback="0" @change="set('x',$event)" />
    <NumberField label="垂直偏移" :unit="box?.unit || 'Y'" :min="-16384" :step=".1" :value="box?.y" :fallback="0" @change="set('y',$event)" />
    <NumberField label="宽度" :unit="box?.unit || 'W'" :step=".1" :value="box?.width" @change="set('width',$event)" />
    <NumberField label="高度" :unit="box?.unit || 'H'" :step=".1" :value="box?.height" @change="set('height',$event)" />
    <template v-if="!flow || box?.position === 'absolute'">
      <label class="studio-field"><span>水平锚点</span><select class="studio-input" :value="box?.anchorX || 'start'"
        @change="set('anchorX',($event.target as HTMLSelectElement).value as Frame['anchorX'])">
        <option value="start">靠左</option><option value="center">居中</option><option value="end">靠右</option>
      </select></label>
      <label class="studio-field"><span>垂直锚点</span><select class="studio-input" :value="box?.anchorY || 'start'"
        @change="set('anchorY',($event.target as HTMLSelectElement).value as Frame['anchorY'])">
        <option value="start">靠上</option><option value="center">居中</option><option value="end">靠下</option>
      </select></label>
    </template>
  </div>
</template>

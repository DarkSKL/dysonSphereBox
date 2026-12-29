<script setup lang="ts">
import {computed} from 'vue'
import type {Frame, Layer, Navigation} from '../services/theme/types'
import NumberField from './NumberField.vue'

// 位置相对于当前父级。清空宽高允许流式布局分配空间。
const props = defineProps<{node: Layer | Navigation; flow?: boolean}>()
const box = computed(() => props.node.frame)
function set<K extends keyof Frame>(key: K, value: Frame[K]) {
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
    <NumberField label="水平偏移" unit="X" :min="-16384" :step=".1" :value="box?.x" :fallback="0" @change="set('x',$event)" />
    <NumberField label="垂直偏移" unit="Y" :min="-16384" :step=".1" :value="box?.y" :fallback="0" @change="set('y',$event)" />
    <NumberField label="宽度" unit="W" :step=".1" :value="box?.width" @change="set('width',$event)" />
    <NumberField label="高度" unit="H" :step=".1" :value="box?.height" @change="set('height',$event)" />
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

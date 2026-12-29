<script setup lang="ts">
import {computed} from 'vue'
import type {Appearance} from '../services/theme/types'
import NumberField from './NumberField.vue'
import ColorField from './ColorField.vue'

// =============== 外观属性 ===============
// 颜色、间距与排版均为声明式数据，组件不会执行自定义 CSS。
const props = defineProps<{surface: {style?: Appearance}; expanded?: boolean}>()
const style = computed(() => props.surface.style ?? {})
function set<K extends keyof Appearance>(key: K, value: Appearance[K]) {
  const s = props.surface.style ??= {}
  if (value == null || value === '') delete s[key]
  else s[key] = value
}
const choices = [
  {key:'fontFamily', label:'字体', options:{ui:'界面字体',display:'展示字体',mono:'等宽字体'}},
  {key:'fontWeight', label:'字重', options:{normal:'常规',bold:'粗体'}},
  {key:'textAlign', label:'文字对齐', options:{left:'左对齐',center:'居中',right:'右对齐'}},
  {key:'borderStyle', label:'线型', options:{solid:'实线',dashed:'虚线',dotted:'点线'}},
] as const
const colors = [['color','文字'],['backgroundColor','填充'],['accent','强调色'],['gradientTo','渐变终点'],['borderColor','边线']] as const
</script>
<template>
  <!-- ~ 所有层级共享这些属性，空值继承上级外观 -->
  <details class="studio-group" :open="expanded">
    <summary>外观与排版</summary>
    <div class="studio-fields">
      <ColorField v-for="[key,label] in colors" :key="key" :label="label" :value="style[key]" @change="set(key,$event)" />
      <NumberField label="边线宽度" :max="60" :value="style.borderWidth" @change="set('borderWidth',$event)" />
      <NumberField v-if="style.gradientTo" label="渐变角度" unit="°" :min="-360" :max="360" :value="style.angle" @change="set('angle',$event)" />
      <NumberField label="圆角" :max="8192" :value="style.radius" @change="set('radius',$event)" />
      <NumberField label="内边距" :max="1024" :value="style.padding" @change="set('padding',$event)" />
      <NumberField label="阴影" :max="100" :value="style.shadow" @change="set('shadow',$event)" />
      <NumberField label="字号" unit="px" :min="8" :max="256" :value="style.fontSize" @change="set('fontSize',$event)" />
      <NumberField label="行高" :step=".1" :min="1" :max="4" :value="style.lineHeight" @change="set('lineHeight',$event)" />
      <label v-for="choice in choices" :key="choice.key" class="studio-field">
        <span>{{ choice.label }}</span>
        <select class="studio-input" :value="style[choice.key] ?? ''" @change="set(choice.key,($event.target as HTMLSelectElement).value as Appearance[typeof choice.key])">
          <option value="">继承</option><option v-for="(name,id) in choice.options" :key="id" :value="id">{{ name }}</option>
        </select>
      </label>
      <button v-if="surface.style" class="studio-btn line wide" @click="delete surface.style">清除自定义外观</button>
    </div>
  </details>
</template>

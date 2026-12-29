<script setup lang="ts">
import {computed} from 'vue'
import type {Alignment, Layout, Surface} from '../services/theme/types'
import {effectiveLayout} from '../services/theme/layout'
import NumberField from './NumberField.vue'

// 类型来自同一份布局规范。切换排列时保留图层尺寸，清除绝对定位以便参与新排列。
const props = defineProps<{surface: Surface}>()
const layout = computed(() => effectiveLayout(props.surface))
const aligns = {start: '起始', center: '居中', end: '末端', stretch: '拉伸', 'space-between': '两端分布'}
function set<K extends keyof Layout>(key: K, value: Layout[K]) {
  const l = props.surface.layout ??= {...layout.value}
  if (value === undefined) delete l[key]
  else l[key] = value
}
function change(event: Event) {
  const type = (event.target as HTMLSelectElement).value as Layout['type']
  if (type === 'free' && layout.value.type !== 'free') {
    for (const node of props.surface.children ?? []) {
      if (node.frame?.position === 'absolute') continue
      const el = document.querySelector<HTMLElement>('[data-design-plane] [data-layer="' + CSS.escape(node.id) + '"]')
      if (el) node.frame = {x: el.offsetLeft, y: el.offsetTop, width: el.offsetWidth, height: el.offsetHeight}
    }
  } else if (layout.value.type === 'free') {
    for (const node of props.surface.children ?? []) {
      if (!node.frame) continue
      if (node.frame.unit) {
        const el = document.querySelector<HTMLElement>('[data-design-plane] [data-layer="' + CSS.escape(node.id) + '"]')
        if (el) { node.frame.width = el.offsetWidth; node.frame.height = el.offsetHeight }
        delete node.frame.unit
      }
      node.frame.position = 'flow'
      delete node.frame.x
      delete node.frame.y
    }
  }
  set('type',type)
}
</script>
<template>
  <!-- ~ 自由排版或随窗口重新排列 -->
  <details class="studio-group" open>
    <summary>子层布局</summary>
    <div class="studio-fields">
      <label class="studio-field" :class="{wide: layout.type === 'free'}"><span>排列方式</span>
        <select class="studio-input" :value="layout.type" @change="change">
          <option value="free">自由布局</option><option value="row">横向排列</option>
          <option value="column">纵向排列</option><option value="grid">网格</option>
        </select>
      </label>
      <template v-if="layout.type !== 'free'">
        <NumberField label="间距" :max="1024" :value="layout.gap" :fallback="8" @change="set('gap',$event)" />
        <template v-if="layout.type === 'grid'">
          <NumberField label="最大列数" :min="1" :max="24" :value="layout.columns" :fallback="2" @change="set('columns',$event)" />
          <NumberField label="最小列宽" :min="1" :max="8192" :value="layout.minColumnWidth" :fallback="220" @change="set('minColumnWidth',$event)" />
        </template>
        <label class="studio-field"><span>交叉轴</span>
          <select class="studio-input" :value="layout.align ?? 'stretch'" @change="set('align',($event.target as HTMLSelectElement).value as Alignment)">
            <option v-for="(name,id) in aligns" :key="id" :value="id" :disabled="id === 'space-between'">{{ name }}</option>
          </select>
        </label>
        <label class="studio-field"><span>主轴</span>
          <select class="studio-input" :value="layout.justify ?? 'start'" @change="set('justify',($event.target as HTMLSelectElement).value as Alignment)">
            <option v-for="(name,id) in aligns" :key="id" :value="id">{{ name }}</option>
          </select>
        </label>
        <label v-if="layout.type !== 'grid'" class="studio-check wide">
          <input type="checkbox" :checked="layout.wrap" @change="set('wrap',($event.target as HTMLInputElement).checked)" />自动换行
        </label>
      </template>
    </div>
  </details>
</template>

<script setup lang="ts">
import {computed, onBeforeUnmount} from 'vue'
import {RotateCcw} from '@lucide/vue'
import type {Layer, ItemPart} from '../services/theme/types'
import {itemTypes, useItemEditor} from '../services/theme/items'
import NumberField from './NumberField.vue'
import AppearanceFields from './AppearanceFields.vue'

// =============== 列表条目模板 ===============
// 展开期间可以在画布内拖动相应部件，也可通过选择框调整被隐藏的元素。进入编辑状态不改写作品。
const props = defineProps<{node: Layer}>()
const editor = useItemEditor()!
const def = computed(() => itemTypes.get(props.node.type)!)
const part = computed(() => props.node.items?.parts?.[editor.part])
function open(expanded: boolean) {
  if (expanded) { editor.id = props.node.id; editor.part = 'card' }
  else if (editor.id === props.node.id) editor.id = ''
}
onBeforeUnmount(() => open(false))
function entry() {
  const items = props.node.items ??= {}
  const parts = items.parts ??= {}
  return parts[editor.part] ??= {}
}
function setGrid(key: 'minWidth' | 'gap', value?: number) {
  const items = props.node.items ??= {}
  if (value == null) delete items[key]
  else items[key] = value
}
function set<K extends keyof ItemPart>(key: K, value: ItemPart[K]) {
  const config = entry()
  if (value == null || value === false) delete config[key]
  else config[key] = value
}
function reset() {
  const parts = props.node.items?.parts
  if (parts) delete parts[editor.part]
}
</script>

<template>
  <!-- ~ 调整所有重复条目时保留原本的取值、触发事件和确认弹窗 -->
  <details class="studio-group item-group" @toggle="open(($event.target as HTMLDetailsElement).open)">
    <summary>条目模板</summary>
    <div class="studio-stack">
      <p class="studio-muted">可拖动画布上的示例部位。调整对这个列表的每一条结果生效。</p>
      <div v-if="def.grid" class="studio-fields">
        <NumberField label="最小列宽" :min="20" :max="4096" :value="node.items?.minWidth" @change="setGrid('minWidth',$event)" />
        <NumberField label="条目间距" :max="512" :value="node.items?.gap" @change="setGrid('gap',$event)" />
      </div>
      <label class="studio-field">
        <span>编辑部位</span>
        <select v-model="editor.part" aria-label="编辑部位" class="studio-input">
          <option v-for="(item,key) in def.parts" :key="key" :value="key">
            {{ item.name }}{{ node.items?.parts?.[key]?.hidden ? '（隐藏）' : '' }}
          </option>
        </select>
      </label>
      <div class="studio-fields" :key="editor.part">
        <NumberField label="水平偏移" :min="-16384" :fallback="0" :value="part?.x" @change="set('x',$event)" />
        <NumberField label="垂直偏移" :min="-16384" :fallback="0" :value="part?.y" @change="set('y',$event)" />
        <NumberField label="部位宽度" :value="part?.width" @change="set('width',$event)" />
        <NumberField label="部位高度" :value="part?.height" @change="set('height',$event)" />
        <NumberField label="旋转角度" :min="-360" :max="360" :step=".1" :value="part?.rotation" @change="set('rotation',$event)" />
        <NumberField label="部位层级" :min="-9999" :max="9999" :value="part?.z" @change="set('z',$event)" />
        <NumberField label="部位不透明度" :max="1" :step=".05" :fallback="1" :value="part?.opacity" @change="set('opacity',$event)" />
        <div class="studio-stack checks">
          <label class="studio-check">
            <input type="checkbox" :checked="part?.passThrough" @change="set('passThrough',($event.target as HTMLInputElement).checked)" />点击穿透
          </label>
          <label class="studio-check">
            <input type="checkbox" :checked="part?.hidden" @change="set('hidden',($event.target as HTMLInputElement).checked)" />隐藏
          </label>
        </div>
      </div>
      <AppearanceFields v-if="part" :surface="part" :key="editor.part" expanded />
      <button v-else class="studio-btn line" @click="entry()">设置当前部位的外观</button>
      <div class="studio-row" v-if="node.items">
        <button class="studio-btn" :disabled="!part" @click="reset"><RotateCcw :size="13" />还原部位</button>
        <button class="studio-btn" @click="delete node.items">还原整个条目</button>
      </div>
    </div>
  </details>
</template>

<style scoped>
.item-group .studio-group { padding-inline: 0; }
.checks { gap: 3px; }
</style>

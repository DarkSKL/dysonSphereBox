<script setup lang="ts">
import {computed} from 'vue'
import {info, distinctFormula} from '../../../packages/blueprint-builder/catalog'

// =============== 物品图标 ===============
// 利用图鉴的单张精灵图。位置以可移动的背景宽高为分母，任意界面缩放下都能保持单格对齐。
const props = withDefaults(defineProps<{id: number; size?: number; recipe?: number}>(), {size: 32})
const item = computed(() => info(props.id))
const formula = computed(() => (props.recipe ? distinctFormula(props.recipe) : undefined))
const tile = computed(() => formula.value?.icon ?? item.value.icon)
const style = computed(() => {
  const icon = tile.value
  return {
    width: props.size + 'px',
    height: props.size + 'px',
    backgroundPosition: icon ? `${(icon.x / 1408) * 100}% ${(icon.y / 1408) * 100}%` : undefined,
  }
})
</script>

<template>
  <!-- ~ 图鉴物品格 -->
  <!-- * 说明：显示建筑、配方原料或成品；缺失图标时保留可读文字 -->
  <span class="bp-item" :class="{mapped: tile}" :style="style" role="img" :aria-label="formula?.name.zh ?? item.name">
    <template v-if="!tile">{{ item.name.slice(0, 1) }}</template>
  </span>
</template>

<style scoped>
.bp-item {
  flex: none;
  display: inline-grid;
  vertical-align: middle;
  place-items: center;
  font-size: 13px;
  color: #c3f7ff;
  font-weight: 600;
  filter: drop-shadow(0 1px 2px rgb(0 12 24 / 0.45));
  pointer-events: none;
}
.mapped {
  background-image: var(--bp-item-atlas);
  background-repeat: no-repeat;
  background-size: 2300% 2300%;
}
</style>

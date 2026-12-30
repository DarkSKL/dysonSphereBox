<script setup lang="ts">
import {computed} from 'vue'
import {PencilRuler} from '@lucide/vue'
import {coverGeometry} from '../../../packages/blueprint-builder/cover'
import {info} from '../../../packages/blueprint-builder/catalog'
import type {BlueprintCover} from '../../../packages/blueprint-builder/api/contract'
import ItemIcon from './item-icon.vue'

// =============== 游戏蓝图封面 ===============
// 资源页的布局配合工作区已有图鉴。未收录的信号、科技和模组图标显示原始编号。
const props = defineProps<{cover: BlueprintCover; size: number}>()
const slots = computed(() => coverGeometry(props.cover))
</script>

<template>
  <!-- ~ 封面图标组 -->
  <span class="cover-icon" :style="{width: size + 'px', height: size + 'px'}">
    <PencilRuler v-if="!slots.length" :size="size * 0.46" />
    <span
      v-for="(p, i) in slots"
      :key="i"
      class="cover-mark"
      :style="{left: p.left + '%', top: p.top + '%', zIndex: p.zIndex ?? 1}"
    >
      <ItemIcon v-if="info(p.id).icon" :id="p.id" :size="(size * p.size) / 100" />
      <small v-else :title="'图标 #' + p.id" :style="{fontSize: Math.min(13, (size * p.size) / 420) + 'px'}"
        >#{{ p.id }}</small
      >
    </span>
  </span>
</template>
<style scoped lang="scss">
.cover-icon {
  display: inline-grid;
  place-items: center;
  position: relative;
  flex: none;
  color: var(--bp-dim);
  background: linear-gradient(148deg, rgb(18 39 58 / 0.92), rgb(6 17 29 / 0.92));
  box-shadow: inset 0 0 0 1px rgb(129 201 220 / 0.22);
  .cover-mark {
    position: absolute;
    transform: translate(-50%, -50%);
    display: flex;
    align-items: center;
  }
  small {
    font: 600 10px var(--ds-font-display);
    color: #e7f9ff;
  }
}
</style>

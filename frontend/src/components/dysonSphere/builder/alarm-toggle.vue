<script setup lang="ts">
import {Activity} from '@lucide/vue'
import type {Entity} from '../../../packages/blueprint-builder/types'
import {useBuilder} from '../../../composables/dysonSphere/useBlueprintBuilder'

// =============== 建筑警报 ===============
// 警报提高异常标记的辨识度，受全局与本建筑显示开关控制，保存在工程中。
defineProps<{node: Entity}>()
const {plan} = useBuilder()
</script>

<template>
  <!-- ~ 建筑异常提示 -->
  <!-- * 交互：点击切换，图纸检查始终保留未解决的问题 -->
  <button
    class="alarm"
    aria-label="建筑警报"
    :aria-pressed="!!node.plan?.alarm"
    title="开启时放大本建筑异常标记，随工程保存"
    @click="plan(node, {alarm: !node.plan?.alarm})"
  >
    <Activity :size="14" />
    警报{{ node.plan?.alarm ? '开' : '关' }}
  </button>
</template>
<style scoped lang="scss">
.alarm {
  color: #f3f4f4;
  display: inline-flex;
  align-items: center;
  gap: 3px;
  font-size: 11.5px;
  &:hover {
    color: #b9f6ff;
  }
  &[aria-pressed='true'] {
    color: #ffd08a;
  }
}
</style>

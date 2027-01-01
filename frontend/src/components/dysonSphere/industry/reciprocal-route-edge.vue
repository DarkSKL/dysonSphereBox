<script setup lang="ts">
import {computed} from 'vue'
import {BaseEdge, type EdgeProps} from '@vue-flow/core'

// =============== 双向运输线 ===============
// 说明：成对路线向相反侧弯曲，各自保留方向箭头和物料标签。
const props = defineProps<EdgeProps<{side: number}>>()
const arc = computed(() => {
  const {sourceX: x1, sourceY: y1, targetX: x2, targetY: y2} = props
  const bend = (props.data?.side ?? 1) * 75
  const width = Math.min(82, Math.abs(x2 - x1) / 4 + 22)
  return {
    path: `M${x1},${y1} C${x1 + width},${y1 + bend} ${x2 - width},${y2 + bend} ${x2},${y2}`,
    x: (x1 + x2) * .5,
    y: (y1 + y2) * .5 + bend * .75,
  }
})
</script>

<template>
  <BaseEdge :id="id" :path="arc.path" :label-x="arc.x" :label-y="arc.y" :label="label" :label-style="labelStyle"
    :label-bg-style="labelBgStyle" :marker-end="markerEnd" :style="style"/>
</template>

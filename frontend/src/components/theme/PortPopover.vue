<script setup lang="ts">
import {shallowRef} from 'vue'

// Naive UI 懒挂载浮层。单独放在画布上的子控件应从页面加载起就能使用。
// 保留同一棵表单子树，打开浮层只搬移仍留在原位的部分，不复制表单或事件。
defineOptions({inheritAttrs: false})
defineProps<{detached: boolean}>()
const panel = shallowRef<HTMLElement>()
</script>

<template>
  <n-popover v-bind="$attrs">
    <template #trigger><slot name="trigger" /></template>
    <div v-if="detached" ref="panel" style="display: contents" />
    <slot v-else />
  </n-popover>
  <div v-if="detached" hidden>
    <Teleport :to="panel || 'body'" :disabled="!panel"><slot /></Teleport>
  </div>
</template>

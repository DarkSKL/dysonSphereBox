<script setup lang="ts">
import {onMounted, ref, shallowRef, type Component} from 'vue'
import OrbitalLoader from '../../common/orbital-loader.vue'

// =============== 异步面板懒加载容器 ===============
// 说明：按需挂载重型分析 / 预览面板，加载期间展示统一的戴森球轨道建造环动画。
// 使用：由 blueprint-generator.vue 与 analysis-stage.vue 传入面板标题和动态 import 函数。
// 边界：加载失败时停留在原位提供重试入口，不切换当前标签。
defineOptions({inheritAttrs: false})
const props = defineProps<{label: string; load: () => Promise<{default: Component}>}>()
const panel = shallowRef<Component>()
const failed = ref(false)

// 首次挂载才请求模块；失败时保留当前标签，允许在原位重试。
const loadPanel = async (): Promise<void> => {
  failed.value = false
  try {
    panel.value = (await props.load()).default
  } catch (error) {
    console.error(`[${props.label}] 面板加载失败`, error)
    failed.value = true
  }
}
onMounted(loadPanel)
</script>

<template>
  <component :is="panel" v-if="panel" v-bind="$attrs" />
  <!-- ~ 异步面板加载与失败状态 -->
  <!-- * 说明：面板资源未就绪时在同区域展示轨道建造环或失败重试按钮，避免露出空白背景 -->
  <!-- * 交互：失败时点击「重新加载」原地重新请求模块 -->
  <!-- * 依赖：OrbitalLoader 轨道建造环与 props.load -->
  <!-- * 边界：仅在 panel 尚未解析时挂载，成功加载后完全让出区域 -->
  <div v-else class="panel-status" :role="failed ? 'alert' : undefined">
    <template v-if="failed">
      <span>{{ label }}加载失败</span>
      <n-button size="tiny" @click="loadPanel">重新加载</n-button>
    </template>
    <OrbitalLoader v-else size="lg" :label="`正在加载${label}…`" />
  </div>
</template>

<style scoped>
.panel-status {
  position: absolute;
  inset: 0;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 10px;
  color: var(--ds-text-secondary);
  background: var(--ds-bg-panel);
  font-size: 13px;
}
</style>

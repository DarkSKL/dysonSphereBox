<script setup lang="ts">
import {computed} from 'vue'
import {
  formatMultiplierLabel,
  formatMultiplierTooltip,
  hasCustomMultiplier,
} from '../../../composables/agent/account-ai-format'

// =============== 模型标签与倍率徽章 ===============
// 说明：用于账号 AI 模型选择器与摘要位，统一渲染官方短标签（如“推荐”“深度思考”）及非 1x 计费倍率提示。
// 边界：标准 1x 倍率不渲染倍率徽章以保持界面克制；纯展示组件，不持有业务状态。
const props = defineProps<{
  readonly badge?: string
  readonly inputMultiplier?: number
  readonly outputMultiplier?: number
}>()

const badgeText = computed(() => props.badge?.trim() ?? '')
const showMultiplier = computed(() => hasCustomMultiplier(props.inputMultiplier, props.outputMultiplier))
const multiplierText = computed(() => formatMultiplierLabel(props.inputMultiplier, props.outputMultiplier))
const multiplierTitle = computed(() => formatMultiplierTooltip(props.inputMultiplier, props.outputMultiplier))
</script>

<template>
  <!-- ~ 模型徽章组 -->
  <!-- * 说明：紧随模型展示名并排渲染官方标签与非 1x 倍率提示 -->
  <!-- * 交互：倍率徽章悬浮展示完整输入/输出倍率明细 -->
  <!-- * 依赖：account-ai-format 纯格式化函数 -->
  <!-- * 边界：无标签且倍率为 1x 时不输出多余占位节点 -->
  <span v-if="badgeText || showMultiplier" class="model-badges">
    <span v-if="badgeText" class="model-badge is-tag">{{ badgeText }}</span>
    <span
      v-if="showMultiplier"
      class="model-badge is-multiplier type-mono"
      :title="multiplierTitle"
    >{{ multiplierText }}</span>
  </span>
</template>

<style scoped lang="scss">
.model-badges {
  display: inline-flex;
  flex: none;
  align-items: center;
  gap: 4px;
}

.model-badge {
  display: inline-flex;
  align-items: center;
  height: 18px;
  padding: 0 5px;
  border-radius: 3px;
  font-size: 10.5px;
  font-weight: 600;
  line-height: 1;
  white-space: nowrap;
}

.model-badge.is-tag {
  border: 1px solid var(--ds-border-default);
  background: var(--ds-hover-bg);
  color: var(--ds-text-primary);
}

:root[data-theme='dark'] .model-badge.is-tag {
  border-color: rgb(76 194 255 / 0.34);
  background: rgb(76 194 255 / 0.12);
  color: #7dd4ff;
}

.model-badge.is-multiplier {
  border: 1px solid var(--ds-warning-border);
  background: var(--ds-warning-bg);
  color: var(--ds-warning);
  font-size: 10px;
}
</style>

<script setup lang="ts">
import {AlertCircle, Sparkles} from '@lucide/vue'
import {computed} from 'vue'
import type {AgentChatGroup} from '../../composables/agent/chat-message-model'
import MarkdownContent from '../../pages/agent/MarkdownContent.vue'
import BlueprintDeliveryCard from './BlueprintDeliveryCard.vue'
import QuantSummaryCard from './QuantSummaryCard.vue'
import SeedTaskCard from './SeedTaskCard.vue'

// =============== L1 交付结果区 ===============
// 说明：组合量化摘要、蓝图交付卡与最后一条无工具调用的 assistant 结论，作为主结果层。
// 使用：AgentTurnItem 在请求组内渲染；仅最后一条 assistant 无 toolCalls 消息进入结论区。
// 交互：蓝图操作按钮向页面上抛刷新任务/打开资源库事件。
// 边界：中间过渡话术不在此处渲染；无结构结果时用普通结论卡承接纯文本回复。
const props = defineProps<{
  group: AgentChatGroup
}>()

const emit = defineEmits<{
  refreshTask: [taskId: string]
  openLibrary: []
}>()

const finalMessage = computed(() => props.group.finalMessage)
const finalError = computed(() => (
  finalMessage.value?.isError === true
  || finalMessage.value?.status === 'error'
  || finalMessage.value?.status === 'canceled'
  || props.group.status === 'error'
))
const hasStructuredResult = computed(() => props.group.quants.length > 0 || props.group.blueprints.length > 0 || props.group.seedTasks.length > 0)
const hasResult = computed(() => Boolean(finalMessage.value?.content) || hasStructuredResult.value)
const resultTag = computed(() => {
  if (props.group.status === 'error') return '执行失败'
  if (props.group.status === 'canceled') return '已取消'
  return finalMessage.value?.status === 'canceled' ? '已取消' : '交付结果'
})
</script>

<template>
  <!-- ~ 交付结果主层 -->
  <!-- * 说明：结构化结果卡与最终 AI 结论共同构成 L1 主层，始终展开 -->
  <!-- * 交互：蓝图卡片刷新状态或打开资源库，通过事件交给页面处理 -->
  <!-- * 依赖：group.quants、group.blueprints、group.finalMessage -->
  <!-- * 边界：错误结论使用错误色；无最终内容且无结构结果时不渲染空容器 -->
  <section v-if="hasResult" class="agent-final-result" :class="{ 'is-error': finalError }" aria-label="交付结果">
    <header class="agent-result-head">
      <AlertCircle v-if="finalError" :size="14" aria-hidden="true" />
      <Sparkles v-else :size="14" aria-hidden="true" />
      <span>{{ resultTag }}</span>
    </header>

    <QuantSummaryCard v-for="(summary, index) in group.quants" :key="`quant-${summary.planId}-${index}`" :summary="summary" />

    <BlueprintDeliveryCard
      v-for="delivery in group.blueprints"
      :key="delivery.taskId"
      :delivery="delivery"
      @refresh="emit('refreshTask', $event)"
      @open-library="emit('openLibrary')"
    />

    <SeedTaskCard
      v-for="delivery in group.seedTasks"
      :key="delivery.taskId"
      :delivery="delivery"
      @refresh="emit('refreshTask', $event)"
    />

    <div v-if="finalMessage?.content" class="agent-result-conclusion" :class="{ 'is-error': finalError }">
      <MarkdownContent :content="finalMessage.content" />
    </div>
  </section>
</template>

<style scoped lang="scss">
.agent-final-result {
  display: flex;
  flex-direction: column;
  gap: 9px;
  width: min(860px, 100%);
}

.agent-result-head {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 11px;
  font-weight: 600;
  color: var(--ds-text-muted);
}

.agent-final-result.is-error .agent-result-head { color: var(--ds-error); }

.agent-result-conclusion {
  padding: 12px 14px;
  border: 1px solid var(--ds-border-default);
  border-radius: 4px;
  background: var(--ds-bg-panel-elevated);
  color: var(--ds-text-primary);
}

.agent-result-conclusion.is-error {
  border-color: var(--ds-error-border);
  background: var(--ds-error-bg);
  color: var(--ds-error);
}
</style>

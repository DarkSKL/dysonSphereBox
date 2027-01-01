<script setup lang="ts">
import {computed} from 'vue'
import {Brain, ChevronRight} from '@lucide/vue'
import type {AgentChatGroup} from '../../../composables/agent/chat-message-model'
import {timelineSections} from '../../../composables/agent/timeline-policy'
import {useControlChat} from '../../../composables/useControlChat'
import MarkdownContent from '../../../pages/agent/MarkdownContent.vue'
import ExecutionLog from './execution-log.vue'

// =============== 单轮消息 ===============
// 流式预览转为中间回复时复用相同的消息标识，档位切换才重置默认展开状态。
const props = defineProps<{turn: AgentChatGroup; partial: string | null}>()
const {timelineDetail: detail} = useControlChat()
const sections = computed(() => timelineSections(props.turn.blocks, detail.value))
</script>

<template>
  <!-- 正文永远不进入活动折叠区 -->
  <div :key="detail" class="timeline">
    <component :is="section.summary ? 'details' : 'div'" v-for="section in sections" :key="section.id">
      <summary v-if="section.summary">{{ section.blocks.reduce((n,b) => n + (b.kind === 'tools' ? b.steps.length : 1), 0) }} 项活动</summary>
      <template v-for="block in section.blocks" :key="block.id">
        <MarkdownContent v-if="block.kind === 'text'" :data-message="block.id"
          :class="{failed: block.message.isError || block.message.status === 'error'}"
          :content="block.message.id === turn.finalMessage?.id && partial !== null ? partial : block.message.content" />
        <details v-else-if="block.kind === 'reasoning'" class="reasoning" :open="detail === 5">
          <summary>
            <Brain :size="15" aria-hidden="true" />
            {{ turn.running && block.message.status === 'running' && !block.message.content && !block.message.toolCalls?.length ? '正在思考…' : '思考过程' }}
            <ChevronRight class="arrow" :size="14" aria-hidden="true" />
          </summary>
          <div class="body">{{ block.message.reasoningContent }}</div>
        </details>
        <ExecutionLog v-else-if="block.kind === 'tools'" :steps="block.steps" :detail="detail" />
        <details v-else-if="block.kind === 'notice'" :open="detail === 5">
          <summary :class="{failed: block.event.isError}">{{ block.event.label }} · {{ block.event.errorMessage || block.event.statusMessage }}</summary>
          <div class="body">{{ block.event.raw }}</div>
        </details>
      </template>
    </component>
  </div>
</template>

<style scoped>
.timeline { display: grid; grid-template-columns: minmax(0, 1fr); gap: 10px; }
.timeline:not(:empty) { margin-bottom: 12px; }
summary { color: var(--ds-text-secondary); cursor: pointer; font-size: 13px; line-height: 28px; overflow-wrap: anywhere; }
summary.failed { color: var(--ds-error); }
summary:hover { color: var(--ds-text-primary); }
.reasoning > summary { display: flex; align-items: center; width: fit-content; gap: 6px; font-weight: 600; list-style: none; }
.reasoning > summary::-webkit-details-marker { display: none; }
.reasoning[open] .arrow { transform: rotate(90deg); }
.reasoning .body { margin: 5px 0 8px 7px; }
details > details { margin-left: 14px; }
.body { max-height: 260px; overflow: auto; padding-left: 12px; border-left: 2px solid var(--ds-border-strong); color: var(--ds-text-secondary); font-size: 13px; line-height: 1.7; white-space: pre-wrap; overflow-wrap: anywhere; user-select: text; }
</style>

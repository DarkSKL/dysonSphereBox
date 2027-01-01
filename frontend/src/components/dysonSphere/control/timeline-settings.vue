<script setup lang="ts">
import {useControlChat} from '../../../composables/useControlChat'
const {assistantType, timelineDetail, saveChats} = useControlChat()

// =============== 时间轴偏好 ===============
const levels = [
  ['极简', '单独折叠思考，隐藏已完成的常规工具调用。'],
  ['精简', '单独折叠思考，将相邻的成功调用汇总为一行。'],
  ['紧凑', '单独折叠思考，合并连续的工具调用。'],
  ['标准', '逐条显示工具调用，折叠思考、参数和结果。'],
  ['详细', '展开思考和工具详情，长内容仅显示预览。'],
]
</script>

<template>
  <!-- 显示偏好立即作用于当前对话和历史消息 -->
  <section class="timeline-settings">
    <strong>时间轴详细信息 · {{ assistantType === 'game' ? '游戏助手' : '盒子助手' }}</strong>
    <p>选择时间轴上显示的活动量。消息始终可见。</p>
    <n-slider v-model:value="timelineDetail" :min="1" :max="5" :step="1"
      :marks="{1:'极简', 2:'精简', 3:'紧凑', 4:'标准', 5:'详细'}" :tooltip="false"
      aria-label="时间轴详细信息" @update:value="saveChats" />
    <p aria-live="polite">{{ levels[timelineDetail - 1].join(' · ') }}</p>
  </section>
</template>

<style scoped>
.timeline-settings { padding: 14px 0; border-bottom: 1px solid var(--ds-border-subtle); }
p { color: var(--ds-text-secondary); margin: 6px 0; font-size: 13px; }
/* 刻度标签绝对定位且不占高度，底部留白避免与下方说明文字重叠 */
.n-slider { margin: 12px 16px 34px; width: calc(100% - 32px); }
</style>

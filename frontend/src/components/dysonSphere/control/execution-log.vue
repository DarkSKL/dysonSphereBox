<script setup lang="ts">
import {Activity, ChevronRight, Check, CircleAlert, Clock3, LoaderCircle, Ban} from '@lucide/vue'
import {ref, computed} from 'vue'
import {formatDuration, compactPreview, summarizeToolStep, toolDisplayName, type AgentChatGroup} from '../../../composables/agent/chat-message-model'

// =============== 只读执行记录 ===============
// 仅用户主动展开时渲染诊断数据。保留原始调用顺序，后台事件不计入工具次数。
const props = defineProps<{turn: AgentChatGroup}>()
const open = ref(false)
// 联机原始参数可能含密码，历史回执可能含旧邀请码，仅展示步骤状态。
const privateTools = new Set(['create_room','join_room','invite_room','resolve_room','get_multiplayer_state'])
const payload = ref<{title: string; value: string}>()
const visible = computed({
  get: () => !!payload.value,
  set: value => { if (!value) payload.value = undefined },
})
const icons = {running: LoaderCircle, done: Check, error: CircleAlert, canceled: Ban, waiting_background: Clock3}
const labels = {running:'执行中', done:'完成', error:'失败', canceled:'已取消', waiting_background:'后台等待'}
function name(tool: string): string {
  const label = toolDisplayName(tool)
  return label === tool ? (tool === 'load_tools' ? '加载工具' : '调用工具') : label
}
</script>

<template>
  <!-- 时间线只展示摘要，长载荷按需进入抽屉，避免撑开整个对话。 -->
  <section class="execution">
    <button type="button" class="toggle" :aria-expanded="open" @click="open = !open">
      <Activity :size="15"/>执行记录<span v-if="turn.steps.length">· {{ turn.steps.length }} 次调用</span>
      <span v-if="turn.stepsHaveError" class="error">含失败步骤</span>
      <ChevronRight :size="14" :class="{rotated: open}"/>
    </button>
    <div v-if="open" class="timeline">
      <template v-for="round in turn.rounds" :key="round.id">
        <p v-if="round.transition">{{ round.transition }}</p>
        <details v-for="step in round.steps" :key="step.id">
          <summary>
            <component :is="icons[step.status]" :class="step.status" :size="14" :aria-label="labels[step.status]"/>
            <strong>{{ name(step.toolName) }}</strong>
            <span class="brief">{{ labels[step.status] }}<template v-if="!privateTools.has(step.toolName)"> · {{ compactPreview(summarizeToolStep(step), 90) }}</template></span>
            <span class="time">{{ formatDuration(step.durationMs) }}</span><ChevronRight :size="13"/>
          </summary>
          <div class="data">
            <code>{{ step.toolName }} · {{ step.callId }}</code>
            <code v-if="step.taskId">任务 ID　{{ step.taskId }}</code>
            <span v-if="step.createdAt">{{ new Date(step.createdAt).toLocaleString() }}</span>
            <template v-for="(value, title) in privateTools.has(step.toolName) ? {} : {调用参数: step.arguments, 返回结果: step.result}" :key="title">
              <template v-if="value">
                <n-button v-if="value.length > 500" text @click="payload = {title, value}">查看完整{{ title }}</n-button>
                <template v-else>{{ title }}<pre>{{ value }}</pre></template>
              </template>
            </template>
          </div>
        </details>
      </template>
      <details v-for="event in turn.taskEvents" :key="event.messageId">
        <summary><Clock3 :size="14"/>{{ event.label }}<span class="brief">{{ event.errorMessage || event.statusMessage }}</span><ChevronRight :size="13"/></summary>
        <div class="data">
          {{ event.errorMessage || event.statusMessage }}
          <n-button v-if="event.raw" text @click="payload = {title:'任务通知', value:event.raw}">查看原始通知</n-button>
        </div>
      </details>
    </div>
    <n-drawer v-model:show="visible" :width="'min(520px, 92vw)'">
      <n-drawer-content :title="payload?.title" closable><pre>{{ payload?.value }}</pre></n-drawer-content>
    </n-drawer>
  </section>
</template>

<style scoped lang="scss">
.execution { color:var(--ds-text-secondary); font-size:13px; margin-bottom:6px; }
.toggle, summary { display:flex; gap:7px; align-items:center; min-height:32px; cursor:pointer; }
.toggle:hover, summary:hover { color:var(--ds-brand); }
.rotated, details[open] > summary > svg:last-child { transform:rotate(90deg); }
.timeline { border-left:1px solid var(--ds-border-default); padding-left:13px; margin-left:7px; overflow-wrap:anywhere; }
.brief { flex:1; min-width:0; overflow:hidden; text-overflow:ellipsis; white-space:nowrap; }
.time { font-variant-numeric:tabular-nums; white-space:nowrap; }
summary svg { flex:none; }
strong { color:var(--ds-text-primary); font-weight:500; max-width:45%; }
.error { color:var(--ds-error); }
.done { color:var(--ds-success); }
.data { display:grid; gap:5px; background:var(--ds-bg-panel); padding:10px; border-radius:4px; font-size:12px; justify-items:start; }
pre, code { font:12px/1.65 var(--ds-font-mono); white-space:pre-wrap; overflow-wrap:anywhere; user-select:text; }
</style>

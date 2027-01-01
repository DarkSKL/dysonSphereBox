<script setup lang="ts">
import {computed} from 'vue'
import {Boxes, Calculator, Search, RefreshCw, ChevronRight, LoaderCircle} from '@lucide/vue'
import {taskInProgress, taskStatusLabel, formatBytes, type AgentChatGroup, type AgentBlueprintDelivery, type AgentQuantSummary} from '../../../composables/agent/chat-message-model'
import QuantSummaryCard from '../../agent/QuantSummaryCard.vue'

// =============== 主控消息附件 ===============
// 仅用非空方案 ID 关联量化结果，不按数组位置猜测归属。不同任务保持独立刷新。
const props = defineProps<{turn: AgentChatGroup}>()
defineEmits<{refresh:[id:string]; seed:[id:string]; library:[]; retry:[id:string]}>()
const plans = computed(() => new Map(props.turn.quants.filter(q => q.planId).map(q => [q.planId, q])))
const standalone = computed(() => props.turn.quants.filter(q => !q.planId || !props.turn.blueprints.some(b => b.planId === q.planId)))
function metrics(q?: AgentQuantSummary): string {
  return q ? [q.machineCount && q.machineCount + ' 台设备', q.powerMw && q.powerMw + ' MW'].filter(Boolean).join(' · ') : ''
}
function state(b: AgentBlueprintDelivery): string {
  if (b.saved) return '已保存'
  if (b.saveError) return '保存失败'
  return b.status === 'succeeded' ? '已生成，未保存' : taskStatusLabel(b.status)
}
</script>

<template>
  <!-- 蓝图、种子按任务原地更新。失败原因保留在折叠区域外。 -->
  <section v-for="b in turn.blueprints" :key="b.taskId" class="asset">
    <div class="row">
      <LoaderCircle v-if="taskInProgress(b.status)" class="spinner" :size="18"/>
      <Boxes v-else :size="22"/>
      <div class="title">
        <strong>{{ b.saveName || b.name || '生产蓝图' }}</strong>
        <p :class="{error:b.status==='failed' || !!b.saveError}">
          {{ [state(b), b.buildingCount ? b.buildingCount+' 个建筑' : '', b.areas ? b.areas+' 个区域' : '', metrics(plans.get(b.planId))].filter(Boolean).join(' · ') }}
        </p>
      </div>
      <n-button v-if="b.saved" size="small" @click="$emit('library')">打开蓝图库</n-button>
      <n-button v-else-if="b.saveError" size="small" @click="$emit('retry',b.taskId)">重试保存</n-button>
      <n-button v-else-if="taskInProgress(b.status)" text aria-label="刷新蓝图状态" @click="$emit('refresh', b.taskId)"><RefreshCw :size="15"/></n-button>
    </div>
    <p v-if="b.saveError || b.status==='failed'" class="error">{{ b.saveError || b.message }}</p>
    <p v-else-if="taskInProgress(b.status)">{{ b.message }}</p>
    <details>
      <summary>方案明细 <span v-if="b.warnings.length || plans.get(b.planId)?.warnings.length">含提示</span><ChevronRight :size="14"/></summary>
      <template v-for="plan in [plans.get(b.planId)]" :key="b.taskId">
        <QuantSummaryCard v-if="plan" :summary="plan"/>
      </template>
      <p v-for="(warning,i) in b.warnings" :key="i">{{ warning }}</p>
      <p>{{ b.message }} {{ b.blueprintLength ? formatBytes(b.blueprintLength) : '' }}</p>
      <code>任务 ID　{{ b.taskId }}<br>方案 ID　{{ b.planId || '—' }}<br>生成模式　{{ b.mode }}　布局密度　{{ b.density || '—' }}<br>保存目录　{{ b.parentId || '—' }}　资源 ID　{{ b.blueprintItemId || '—' }}</code>
      <n-button text size="small" @click="$emit('refresh',b.taskId)">刷新状态</n-button>
    </details>
  </section>
  <section v-for="(q,i) in standalone" :key="q.planId || i" class="asset">
    <div class="row"><Calculator :size="20"/><div class="title">
      <strong>{{ q.targets.map(t => t.item + (t.rate ? ' '+t.rate+'/分钟' : '')).join('、') || q.suggestedName || '量化方案' }}</strong>
      <p>{{ metrics(q) }}</p>
    </div></div>
    <details><summary>方案明细 <span v-if="q.warnings.length">{{ q.warnings.length }} 条提示</span><ChevronRight :size="14"/></summary>
      <QuantSummaryCard :summary="q"/>
    </details>
  </section>
  <section v-for="s in turn.seedTasks" :key="s.taskId" class="asset">
    <div class="row">
      <Search :size="19"/>
      <div class="title">
        <strong>{{ s.title || (s.kind==='seedSearch'?'种子搜索':'星系查询') }}</strong>
        <p :class="{error:s.status==='failed'}">{{ s.status === 'running' ? (s.kind === 'seedSearch' ? '搜索中' : '查询中') : taskStatusLabel(s.status) }}
          <template v-if="s.kind==='seedSearch'"> · 已检查 {{ s.queried }} / {{ s.total || '—' }} · 命中 {{ s.matchedSeedCount }} 个</template>
          <span v-if="s.truncated"> · 结果已裁剪</span>
        </p>
      </div>
      <n-button text aria-label="刷新种子任务" @click="$emit('seed',s.taskId)"><RefreshCw :size="15"/></n-button>
    </div>
    <progress v-if="s.kind==='seedSearch' && s.total>0 && taskInProgress(s.status)" :value="s.queried" :max="s.total" aria-label="搜索进度"/>
    <p v-if="s.error || s.summary || s.message" :class="{error:!!s.error}">{{ s.error || s.summary || s.message }}</p>
    <details><summary>任务明细<ChevronRight :size="14"/></summary>
      <p v-if="s.kind==='seedSearch'">{{ s.startSeed }} – {{ s.endSeed }} · 保留 {{ s.retainedHitCount }} 个结果</p>
      <code>{{ s.stage }}　{{ s.nextSeed }}　任务 ID　{{ s.taskId }}</code>
    </details>
  </section>
</template>

<style scoped lang="scss">
.asset { margin-top:10px; padding:10px 0; border-block:1px solid var(--ds-border-subtle); color:var(--ds-text-secondary); font-size:13px; overflow-wrap:anywhere; }
.asset:first-child { margin-top:0; border-top:0; padding-top:0; }
.asset + .asset { border-top:0; margin-top:0; }
.row,summary { display:flex; align-items:center; gap:10px; flex-wrap:wrap; }
.title { flex:1 1 150px; min-width:0; }
strong { color:var(--ds-text-primary); font-size:14px; }
summary { cursor:pointer; gap:5px; width:fit-content; margin-top:4px; }
summary:hover { color:var(--ds-brand); }
details[open] > summary svg { transform:rotate(90deg); }
summary span { color:var(--ds-warning); }
code { display:block; font-size:12px; margin-block:6px; }
progress { display:block; width:100%; height:4px; accent-color:var(--ds-brand); margin-block:8px; }
.error { color:var(--ds-error); }
.spinner { color:var(--ds-brand); animation:rotate 1s linear infinite; }
@keyframes rotate { to { transform:rotate(360deg); } }
</style>

<script setup lang="ts">
import {computed, ref, watch} from 'vue'
import {Activity, Crosshair} from '@lucide/vue'
import {byproductAttemptText, demand} from '../../../utils/industry-quantities'
import type {industryworkspace} from '../../../../wailsjs/go/models'

// =============== 实际规划回执 ===============
// 说明：时间与顺序来自 Go 任务。并行回执以实际抵达顺序展示，不推测未回报的搜索步骤。
const props = defineProps<{
  events: industryworkspace.TraceEvent[]
  truncated: boolean
  taskId?: number
  siteName: (id: number) => string
  itemName: (id: number) => string
}>()
const emit = defineEmits<{locate: [id: number]}>()
const current = ref<number | null>(null)
watch(() => props.taskId, () => { current.value = null })
const entries = computed(() => props.events.slice().reverse())
const event = computed(() => entries.value.find(row => row.sequence === current.value) ?? entries.value[0])
const picked = (e: industryworkspace.TraceEvent) => e.sequence === event.value?.sequence
const labels: Readonly<Record<string, string>> = {
  running: '开始或继续计算', paused: '搜索窗口已暂停', cancelling: '正在取消', cancelled: '任务已取消', failed: '计算失败', ready: '报告已生成',
  quant: '开始计算物料平衡', 'quant-ready': '物料关系已算出', resources: '已调查候选资源',
  'center-probe': '试算单星方案', 'assignment-probe': '评估候选分工', 'site-start': '派发星球布局', 'site-checked': '星球布局通过核验',
  repair: '调整布局与分工', verified: '本轮方案通过核验', packaging: '整理规划报告与施工清单',
  'factory-move-trial': '制造改派已进入试排',
  'process-trial': '试排同目标替代工艺',
  'process-verified': '替代工艺方案通过施工核验',
  'process-fallback': '保留已核验分工',
  'consolidate-start': '已核验基准工地',
  'consolidate-trial': '正在试排撤站',
  'consolidate-accepted': '撤站方案已通过核验',
  'consolidate-finished': '工地优化结束',
  'byproduct-scale-down': '下调副产物加工量',
}
const processItems: Readonly<Record<string, {source: [number, string]; output?: [number, string]}>> = {
  kimberlite: {source: [1012, '金伯利矿'], output: [1112, '金刚石']},
  organic: {source: [1117, '有机晶体']},
  'fire-ice': {source: [1011, '可燃冰'], output: [1123, '石墨烯']},
}
const processStates: Readonly<Record<string, string>> = {
  'process-trial': '待核验',
  'process-verified': '已采用此工艺分工',
  'process-fallback': '试排未采纳，继续用已核验方案',
}
// ~ 工艺字段来自整案真实回执。组合按实际给出的原料路线逐项读物品名。
function processNames(reason?: string): string[] {
  const name = ([id, fallback]: [number, string]) => {
    const label = props.itemName(id)
    return label && label !== String(id) ? label : fallback
  }
  return (reason ?? '').split('+').flatMap(key => {
    const process = processItems[key]
    if (!process) return []
    return [process.output ? `用${name(process.source)}制造${name(process.output)}` : `直接采集天然${name(process.source)}`]
  })
}
const reasons: Readonly<Record<string, string>> = {
  reused: '沿用同一施工合同的核验回执', power: '电力不足或供电布置受限', source: '采集布置未满足当前方案', factory: '制造设施未能按当前方案落位',
  'local-fleet': '本地配送机位预算超限',

}
const time = (ms: number) => {
  const s = Math.floor(ms / 1000)
  const two = (value: number) => String(value).padStart(2, '0')
  return s < 3600 ? `${two(Math.floor(s / 60))}:${two(s % 60)}` : `${Math.floor(s / 3600)}:${two(Math.floor(s / 60) % 60)}:${two(s % 60)}`
}
const detail = (row: industryworkspace.TraceEvent) => {
  if (row.kind === 'byproduct-scale-down') return byproductAttemptText(row.reason ?? '')
  if (processStates[row.kind]) {
    return [...processNames(row.reason), '交付目标不变', processStates[row.kind]].join(' · ')
  }
  if (row.kind === 'factory-move-trial' && row.planetId && row.toPlanetId && row.itemId && row.machineCount) {
    return `${props.siteName(row.planetId)} → ${props.siteName(row.toPlanetId)} · ${props.itemName(row.itemId)} · ${demand(row.machineCount)} 台 · 待核验`
  }
  const parts: string[] = []
  if (row.planetId) parts.push(props.siteName(row.planetId))
  if (row.reason && reasons[row.reason]) parts.push(reasons[row.reason]!)
  if (row.reason === 'local-fleet' && row.droneBudget && row.droneCapacity) {
    const material = row.itemId ? props.itemName(row.itemId) + '配送' : '配送'
    parts.push(`${material}预算 ${demand(row.droneBudget)} 架，可用 ${row.droneCapacity} 个机位`)
  }
  if (row.total && row.kind.startsWith('consolidate-')) parts.push(`同目标工地数 ${row.total} → ${row.completed ?? row.total}`)
  if (row.total && ['resources', 'center-probe', 'assignment-probe', 'site-checked'].includes(row.kind)) {
    const scope = row.kind === 'site-checked' ? '本批已核验' : '本轮'
    parts.push(`${scope} ${row.completed ?? 0}/${row.total}`)
  }
  return parts.join(' · ')
}
</script>

<template>
  <!-- ~ 倒序让最新回执不用自动滚动就可读；选中历史时仍可读，不打断用户。 -->
  <aside class="timeline" aria-label="规划决策时间线">
    <header><Activity :size="15" aria-hidden="true"/><h3>规划过程</h3><span>最新在前</span></header>
    <div v-if="event" class="decision-focus">
      <p><time>{{time(event.elapsedMs)}}</time> {{labels[event.kind] ?? event.kind}}</p>
      <small v-if="detail(event)">{{detail(event)}}</small>
      <button v-if="event.planetId" type="button" class="timeline-locate" @click="emit('locate',event.planetId)"><Crosshair :size="13" aria-hidden="true"/> {{event.toPlanetId ? '定位迁出星' : '星图定位'}}</button>
      <button v-if="event.toPlanetId" type="button" class="timeline-locate" @click="emit('locate',event.toPlanetId)"><Crosshair :size="13" aria-hidden="true"/> 定位承接星</button>
      <button v-if="current!=null && event.sequence!==entries[0]?.sequence" type="button" class="timeline-locate" @click="current=null">回到最新</button>
    </div>
    <ol v-if="entries.length">
      <li v-for="entry in entries" :key="entry.sequence">
        <button type="button" :class="{picked:picked(entry)}" :aria-pressed="picked(entry)" @click="current=entry.sequence">
          <time>{{time(entry.elapsedMs)}}</time><strong>{{labels[entry.kind] ?? entry.kind}}</strong>
          <small v-if="detail(entry)">{{detail(entry)}}</small>
        </button>
      </li>
      <li v-if="truncated" class="trace-empty">仅保留最近的回执</li>
    </ol>
    <p v-else class="trace-empty">生成后，每次资源调查、调整和核验都会在这里出现。</p>
  </aside>
</template>

<style scoped lang="scss">
.timeline{min-height:0;display:flex;flex-direction:column;border-left:1px solid var(--telemetry-line);background:var(--telemetry-panel)}
header{height:43px;padding:0 14px;display:flex;align-items:center;gap:8px;border-bottom:1px solid var(--telemetry-line);color:var(--telemetry-accent);flex:none}
h3,p{margin:0}h3{font-size:13px;color:var(--telemetry-text);font-weight:650} header span{margin-left:auto;font-size:10px;color:var(--telemetry-muted)}
.decision-focus{display:grid;gap:5px;justify-items:start;align-content:start;padding:11px 14px 12px;border-bottom:1px solid var(--telemetry-line);color:var(--telemetry-text);font-size:13px}
.timeline-locate{display:inline-flex;gap:5px;align-items:center;color:var(--telemetry-accent);font-size:11px;text-align:left}
.timeline-locate:hover{text-decoration:underline}
time{font:12px var(--ds-font-display);font-variant-numeric:tabular-nums;color:var(--telemetry-accent)}
.decision-focus time{margin-right:5px}
ol{list-style:none;margin:0;padding:7px 9px 12px;overflow:auto;scrollbar-gutter:stable;min-height:0}
li{position:relative;padding-left:8px;border-left:1px solid var(--telemetry-line);margin-left:4px}
li:before{content:'';width:5px;height:5px;border-radius:1px;background:var(--telemetry-muted);position:absolute;top:13px;left:-3px}
li:has(.picked):before{background:var(--telemetry-accent);box-shadow:0 0 9px var(--telemetry-accent)}
li button{display:grid;grid-template-columns:44px minmax(0,1fr);gap:2px 4px;align-items:baseline;width:100%;border-radius:2px;text-align:left;padding:5px;color:var(--telemetry-text)}
li button:hover,li button.picked{background:var(--telemetry-highlight)}
strong{font-size:11px;font-weight:600}
small{color:var(--telemetry-muted);font-size:11px;line-height:1.5;overflow-wrap:anywhere}li small{grid-column:2}
.trace-empty{padding:12px;font-size:11px;color:var(--telemetry-muted);line-height:1.6}
</style>

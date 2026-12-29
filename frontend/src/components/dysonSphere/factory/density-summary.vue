<script setup lang="ts">
import {computed} from 'vue'
import type {build} from '../../../../wailsjs/go/models'

// =============== 实际布局覆盖 ===============
// 说明：只汇总后端报告中的实体数；边界：没有普通对照时不推算节省率，旧报告仍可查看但明确标记。
const props = defineProps<{report: build.DensityReport; surfacePlan?: build.SurfacePlan; metrics?: build.LayoutMetrics; stale: boolean; canLocate?: boolean; itemName: (id: number) => string}>()
const emit = defineEmits<{(event: 'locate', index: number): void}>()
const totals = computed(() => props.report.productions.reduce((sum, row) => ({
  paired: sum.paired + row.pairedMachines,
  rows: sum.rows + row.rowMachines,
  single: sum.single + row.singleMachines,
  reference: sum.reference + (row.referenceMachines ?? 0),
}), {paired: 0, rows: 0, single: 0, reference: 0}))
// =============== 已验证建造位置 ===============
// 说明：使用后端的整图起点，避免把某个纬带的中心当成首行。边界：没有完整落点数据的旧图只显示其已知信息。
const shifted = computed(() => {
  const plan = props.surfacePlan
  return !!plan && Number.isInteger(plan.anchorLatitudeGrid) && Number.isInteger(plan.preferredLatitudeGrid)
    && plan.preferredLatitudeGrid !== plan.anchorLatitudeGrid
})
const placementLatitude = computed(() => {
  const latitude = props.surfacePlan?.latitudeDegrees
  if (typeof latitude !== 'number' || !Number.isFinite(latitude)) return ''
  if (Math.abs(latitude) < .005) return '赤道（0°）'
  return `${latitude > 0 ? '北纬' : '南纬'} ${Math.abs(latitude).toLocaleString('zh-CN', {maximumFractionDigits: 2})}°`
})
// 说明：展示后端逐起点核验后的连续范围；边界：缺少结果时保留单点建议，不把地区名称当作整个纬带均可放置。
const placementRange = computed(() => {
  const low = props.surfacePlan?.safeLatitudeMinDegrees
  const high = props.surfacePlan?.safeLatitudeMaxDegrees
  if (typeof low !== 'number' || typeof high !== 'number' || !Number.isFinite(low) || !Number.isFinite(high) || low > high) return ''
  const degrees = (n: number): string => Math.abs(n).toLocaleString('zh-CN', {maximumFractionDigits: 2}) + '°'
  const label = (n: number): string => n === 0 ? '赤道' : (n < 0 ? '南纬 ' : '北纬 ') + degrees(n)
  if (low === high) return label(low)
  if (low < 0 && high < 0) return label(high) + '–' + degrees(low)
  if (low > 0) return label(low) + '–' + degrees(high)
  return label(low) + ' 至 ' + label(high)
})
// =============== 实体带段预览定位 ===============
// 说明：位置来自输出边的真实起点。边界：零号也是合法建筑，旧图没有实物度量时不推断索引。
const beltLocations = computed(() => {
  const m = props.metrics
  if (!m?.beltGeometryMeasured) return []
  const points: {label: string; index: number}[] = []
  if (m.beltAxisMeasured && m.beltDiagonalEdges) points.push({label: '最长斜带', index: m.beltDiagonalIndex ?? 0})
  if (m.beltAxisMeasured && m.beltNarrowReturns) points.push({label: '窄回头弯', index: m.beltReturnIndex ?? 0})
  if (m.beltReversals) points.push({label: '折返', index: m.beltReversalIndex ?? 0})
  if (m.beltCrossings || m.beltOverlapGrid || m.beltVerticalContacts) {
    const kind = m.beltOverlapGrid ? '重合' : m.beltCrossings ? '交叉' : '升降接触'
    points.push({label: kind + '带 A', index: m.beltContactIndex ?? 0}, {label: kind + '带 B', index: m.beltContactPeer ?? 0})
  }
  return points.filter(p => Number.isInteger(p.index) && p.index >= 0)
})
const hasBeltMetrics = computed(() => typeof props.metrics?.beltCount === 'number' && Number.isFinite(props.metrics.totalBeltLengthMeters))
const formatMetric = (value: number | undefined): string => (value ?? 0).toLocaleString('zh-CN', {maximumFractionDigits: 1})
</script>

<template>
  <!-- ~ 获选候选的密度说明 -->
  <!-- * 说明：实际单排/双排覆盖及预检范围；交互：展开查看逐产线；依赖：DensityReport；边界：数值检查不等同游戏验收。 -->
  <section class="density-summary" aria-label="生成密度结果">
    <div class="density-heading"><strong>{{ report.requested === 'dense' ? '超密度 · 试验' : '普通密度' }}</strong><span v-if="stale" role="status">上次成功结果</span></div>
    <p v-if="placementLatitude && surfacePlan && surfacePlan.mode !== 'planar'" class="placement-location" :class="{shifted}">
      <strong v-if="surfacePlan.latitudeZoneLabel">{{ surfacePlan.latitudeZoneLabel }} · </strong>建议起点 <strong>{{ placementLatitude }}</strong>
      <span v-if="Number.isInteger(surfacePlan.anchorLatitudeGrid)">（纬格 {{ surfacePlan.anchorLatitudeGrid }}）</span>
      <template v-if="placementRange"><br />已核验的起点范围 {{ placementRange }}</template>
      <template v-if="surfacePlan.placementHint"><br />{{ surfacePlan.placementHint }}</template>
      <br /><strong v-if="shifted">请按建议纬格对齐首行。</strong>按默认方向整张粘贴。旋转蓝图或更换纬度可能改变传送带坡度和建筑间距。
    </p>
    <p v-else-if="report.requested === 'dense'" class="placement-location">此结果未记录建造地区，请重新生成后按建议位置放置。</p>
    <template v-if="report.requested === 'dense'">
      <p v-if="!report.applied">本次为独立单机或单列堆叠，没有可压缩的相邻水平间距。</p>
      <dl><div><dt>相向双排</dt><dd>{{ totals.paired }} 台</dd></div><div><dt>密集单排</dt><dd>{{ totals.rows }} 台</dd></div><div><dt>单机 / 单列堆叠</dt><dd>{{ totals.single }} 台</dd></div></dl>
      <p v-if="totals.reference">其中 {{ totals.reference }} 台采用参考蓝图的低层轨道变体；多物料变体会额外预留分拣空间。</p>
      <details><summary>逐产线应用范围</summary><ul><li v-for="row in report.productions" :key="row.productionIndex">产线 {{ row.productionIndex + 1 }} · {{ itemName(row.machineId) }}<br />双排 {{ row.pairedMachines }} / 单排 {{ row.rowMachines }} / 单机或单列 {{ row.singleMachines }}</li></ul></details>
    </template>
    <p>{{ report.verification }}</p>
    <p>布局外框 {{ report.layoutEnvelopeArea }} 格²。用于比较占地大小。</p>
    <dl v-if="hasBeltMetrics"><div><dt>传送带数量</dt><dd>{{ formatMetric(metrics?.beltCount) }} 节</dd></div><div><dt>总带长</dt><dd>{{ formatMetric(metrics?.totalBeltLengthMeters) }} 米</dd></div></dl>
    <p v-if="metrics && metrics.envelopeArea > 0 && metrics.footprintArea > 0 && metrics.envelopeArea >= metrics.footprintArea">
      设备和带路占格 {{ formatMetric(100 * metrics.footprintArea / metrics.envelopeArea) }}%，空白 {{ formatMetric(metrics.envelopeArea - metrics.footprintArea) }} 格。按区域粗估，空白格不保证可建造。
    </p>
    <!-- ~ 实物走线 -->
    <!-- * 说明：按实物出边展示方向与接驳，点击样例可在预览中定位。边界：已失效或尚未加载的预览禁止定位。 -->
    <details v-if="metrics?.beltGeometryMeasured && metrics.beltCount" class="belt-shape">
      <summary>实际走线 · 转向 {{ metrics.beltTurns ?? 0 }} 次 · 折返 {{ metrics.beltReversals ?? 0 }} 次</summary>
      <dl>
        <div v-if="metrics.beltAxisMeasured"><dt>偏轴带边 / 投影总长</dt><dd>{{ metrics.beltDiagonalEdges ?? 0 }} 段 / {{ formatMetric(metrics.beltDiagonalGrid) }} 格</dd></div>
        <div v-if="metrics.beltAxisMeasured"><dt>连续斜带 ≥ 2 格 / 最长</dt><dd>{{ metrics.beltDiagonalRuns ?? 0 }} 段 / {{ formatMetric(metrics.beltDiagonalLongest) }} 格</dd></div>
        <div v-if="metrics.beltAxisMeasured"><dt>窄回头弯</dt><dd>{{ metrics.beltNarrowReturns ?? 0 }} 处</dd></div>
        <div><dt>两格内连续转向</dt><dd>{{ metrics.beltTightTurns ?? 0 }} 次</dd></div>
        <div><dt>升降段 / 短距反向升降</dt><dd>{{ metrics.beltLifts ?? 0 }} / {{ metrics.beltLiftReversals ?? 0 }}</dd></div>
        <div><dt>外接段转向 / 往返多走</dt><dd>{{ metrics.beltAccessTurns ?? 0 }} 次 / {{ formatMetric(metrics.beltAccessDetourGrid) }} 格</dd></div>
        <div><dt>同高交叉 / 共线重合</dt><dd>{{ metrics.beltCrossings ?? 0 }} 处 / {{ formatMetric(metrics.beltOverlapGrid) }} 格</dd></div>
        <div v-if="metrics.beltAxisMeasured"><dt>升降段同高接触</dt><dd>{{ metrics.beltVerticalContacts ?? 0 }} 对</dd></div>
      </dl>
      <div v-if="beltLocations.length" class="belt-location" aria-label="走线样例定位">
        <button v-for="point in beltLocations" :key="point.label" type="button" :disabled="stale || !canLocate"
                :aria-label="`定位${point.label}，建筑 ${point.index}`" @click="emit('locate', point.index)">{{ point.label }} #{{ point.index }}</button>
      </div>
      <p v-if="metrics.beltAxisMeasured">偏轴带边指同一区域内俯视偏离网格轴超过 2° 的传送带连接。与首段方向相差不超过 5° 的连续斜带按一段计，最长值也包含不足两格的短接。两次同向直角转弯之间的带长不超过两格时，计为窄回头弯。</p>
      <p>转向按同一蓝图区内的八个方向统计。外接段止于首个取放点或汇流点。交叉与重合按带中心线计算，需结合实际建造复核。</p>
    </details>
    <small>规则 <code>{{ report.profileVersion }}</code></small>
  </section>
</template>

<style scoped lang="scss">
.density-summary { margin-top: 8px; border-top: 1px solid var(--ds-border-subtle); padding-top: 10px; color: var(--ds-text-secondary); font-size: 11px; line-height: 1.6; }
.density-heading { display: flex; flex-wrap: wrap; align-items: baseline; justify-content: space-between; gap: 4px; }
.density-heading strong { color: var(--ds-text-primary); font-weight: 600; }
.density-heading span { color: var(--ds-warning); }
.placement-location strong { color: var(--ds-text-primary); font-weight: 600; }
p { margin: 6px 0; }
dl { margin: 6px 0; }
dl > div { display: flex; justify-content: space-between; gap: 8px; }
dd { margin: 0; color: var(--ds-text-primary); font-family: var(--ds-font-display); font-variant-numeric: tabular-nums; }
summary { cursor: pointer; color: var(--ds-text-primary); }
.placement-location.shifted { border-inline-start: 2px solid var(--ds-brand); padding-inline-start: 8px; }
.belt-shape { padding-block: 6px; border-top: 1px solid var(--ds-border-subtle); }
.belt-shape summary { font-weight: 600; font-variant-numeric: tabular-nums; }
.belt-location { display: flex; flex-wrap: wrap; gap: 6px; }
.belt-location button { background: transparent; color: var(--ds-brand); border: 1px solid var(--ds-border-subtle); font: inherit; border-radius: 4px; padding: 2px 6px; cursor: pointer; }
.belt-location button:not(:disabled):hover { border-color: currentColor; }
.belt-location button:disabled { cursor: default; color: var(--ds-text-secondary); opacity: .65; }
.belt-location button:focus-visible, summary:focus-visible { outline: 1px solid var(--ds-brand); outline-offset: 3px; }
ul { max-height: 180px; overflow-y: auto; padding-left: 16px; }
li + li { margin-top: 6px; }
small { font-size: 10px; }
code { overflow-wrap: anywhere; }
</style>

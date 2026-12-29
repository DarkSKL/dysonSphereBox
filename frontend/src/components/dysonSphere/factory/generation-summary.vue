<script setup lang="ts">
import {ClipboardList} from '@lucide/vue'
import {computed, onDeactivated, ref, watch} from 'vue'
import type {QuantWorkspace} from '../../../composables/dysonSphere/useQuantWorkspace'
import DensitySummary from './density-summary.vue'
import LogisticsSummary from './logistics-summary.vue'

// =============== 已生成蓝图的建造信息 ===============
// 说明：只读取本次蓝图随附的终检和建筑统计，按需展开，不在预览过程中重新解析蓝图。
// 边界：旧结果仍可查看，不用当前设置替代原设置，也不能从旧结果跳到新图中的同号建筑。
const props = defineProps<{w: QuantWorkspace}>()
const emit = defineEmits<{(event: 'focus', index: number): void}>()
const visible = ref(false)
const result = computed(() => props.w.generated)
const stale = computed(() => props.w.previewStale || props.w.quantStale || result.value?.blueprint !== props.w.code)
const adjusted = computed(() => result.value?.logisticsSummary?.checks?.some(check =>
  check.status === 'passed' && (check.ruleId === 'transport-reserve' || check.ruleId === 'dense-belt-clearance')))
// 成品按实际设备重算。旧结果不展示推测结论，单层可行也不能代替实际运行验收。
const capacity = computed(() => result.value?.logisticsSummary?.checks?.find(check => check.ruleId === 'plan-transport-headroom'))
const capacityLabel = computed(() => {
  if (capacity.value?.status === 'passed') return '可留 5% 余量'
  if (capacity.value?.status === 'warning') return '额定可行，余量待核'
  return '待核验'
})
const materials = computed(() => (result.value?.statistics?.buildings ?? [])
  .filter(row => (row.itemId >= 2001 && row.itemId <= 2003) || (row.itemId >= 2011 && row.itemId <= 2014))
  .sort((a, b) => a.itemId - b.itemId))
const title = computed(() => stale.value ? '上次生成的蓝图' : adjusted.value ? '建造明细 · 已优化运输' : '建造明细')
watch([result, () => props.w.active], () => { visible.value = false })
onDeactivated(() => { visible.value = false })

// 说明：交给预览面板定位当前蓝图中的一个真实带段或外口。边界：生成期间、预览未显示及失效编号均不定位。
const focusBuilding = (index: number): void => {
  if (stale.value || props.w.generating || !props.w.showPreview || !Number.isInteger(index) || index < 0 || index >= (result.value?.buildingCount ?? 0)) return
  visible.value = false
  emit('focus', index)
}
</script>

<template>
  <!-- ~ 建造信息入口 -->
  <!-- * 说明：预览工具栏内直接查看建议纬度、实际带爪和外接物流；交互：选择接口定位当前建筑。 -->
  <n-button size="tiny" quaternary :type="adjusted && !stale ? 'primary' : 'default'"
            :aria-label="title" :title="title + '（落点、用料、走线和接口）'" :aria-expanded="visible" @click="visible = true">
    <template #icon><ClipboardList :size="14" /></template>
    <span v-if="adjusted && !stale">已优化</span>
  </n-button>
  <n-drawer v-if="result" v-model:show="visible" placement="right" width="min(410px, 96vw)">
    <n-drawer-content :title="title" closable :native-scrollbar="false">
      <section class="materials" aria-label="实际运输用料">
        <p v-if="stale" class="notice" role="status">当前参数已变化。以下数据来自上次成功生成的蓝图。</p>
        <section v-if="capacity" class="capacity" aria-label="成图计划运力" :class="{'is-warning': capacity.status !== 'passed'}">
          <h3>计划运力 <span>{{ capacityLabel }}</span></h3>
          <p>{{ capacity.message }}</p>
        </section>
        <h3>运输用料</h3>
        <dl v-if="materials.length">
          <div v-for="row in materials" :key="row.itemId"><dt>{{ row.name || w.itemName(row.itemId) }}</dt><dd>{{ w.number(row.count) }}</dd></div>
        </dl>
        <p v-else>此结果未提供传送带和分拣器的分档数量。</p>
      </section>
      <DensitySummary v-if="result.densityReport" :report="result.densityReport" :surface-plan="result.surfacePlan"
                      :metrics="result.logisticsSummary?.metrics" :item-name="w.itemName" :stale="stale"
                      :can-locate="w.showPreview && !w.generating" @locate="focusBuilding" />
      <LogisticsSummary v-if="result.logisticsSummary" class="transport" :summary="result.logisticsSummary" :audit="result.ruleAudit"
                        :graph="w.generatedFlowGraph" :stale="stale" :can-locate="w.showPreview && !w.generating"
                        :item-name="w.itemName" :format="w.number" @select="focusBuilding" />
    </n-drawer-content>
  </n-drawer>
</template>

<style scoped lang="scss">
.materials { font-size: 12px; color: var(--ds-text-secondary); }
h3 { margin: 0 0 8px; color: var(--ds-text-primary); font-size: 13px; }
dl { display: grid; grid-template-columns: repeat(auto-fit, minmax(138px, 1fr)); margin: 0; gap: 4px 16px; }
dl > div { display: flex; align-items: baseline; justify-content: space-between; gap: 6px; }
dd { margin: 0; color: var(--ds-text-primary); font-variant-numeric: tabular-nums; }
.capacity { border-bottom: 1px solid var(--ds-border-subtle); padding-bottom: 10px; margin-bottom: 10px; }
.capacity h3 { display: flex; justify-content: space-between; gap: 8px; margin-bottom: 4px; }
.capacity h3 span { color: var(--ds-text-secondary); font-weight: 500; }
.capacity.is-warning h3 span { color: var(--ds-warning); }
.capacity p { line-height: 1.6; margin: 0; }
.notice { margin: 0 0 10px; color: var(--ds-warning); }
.transport { border-top: 1px solid var(--ds-border-subtle); margin-top: 12px; padding-top: 12px; }
</style>

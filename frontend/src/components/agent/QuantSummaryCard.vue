<script setup lang="ts">
import {AlertTriangle, Calculator} from '@lucide/vue'
import {computed} from 'vue'
import type {AgentQuantSummary} from '../../composables/agent/chat-message-model'

// =============== 量化摘要交付卡 ===============
// 说明：把 solve_production 结果中的目标、设备表、原料需求提升为 L1 主卡片。
// 使用：AgentFinalResult 在用户请求包含量化求解时渲染。
// 边界：只读展示，不重新计算方案；planId 等内部信息折叠到诊断区。
const props = defineProps<{
  summary: AgentQuantSummary
}>()

const targetTags = computed(() => props.summary.targets.map((target) => (
  target.rate ? `${target.item} ${target.rate}/分钟` : target.item
)))
const productionRows = computed(() => props.summary.productions)
const productionOverflow = computed(() => (
  props.summary.productionsTotal > productionRows.value.length
))
</script>

<template>
  <!-- ~ 量化摘要主卡片 -->
  <!-- * 说明：指标行、目标标签、设备表、原料需求构成 L1 交付结果 -->
  <!-- * 交互：设备表独立滚动；警告与诊断信息默认折叠 -->
  <!-- * 依赖：summary（量化求解工具结果解析后的模型） -->
  <!-- * 边界：不展示完整 plan；truncated 时提示列表仅保留摘要范围 -->
  <section class="agent-quant-card" aria-label="量化摘要">
    <header class="agent-quant-head">
      <div class="agent-quant-title">
        <Calculator :size="16" aria-hidden="true" />
        <span>量化摘要</span>
        <code v-if="summary.suggestedName" class="agent-quant-suggestion">{{ summary.suggestedName }}</code>
      </div>
      <div v-if="targetTags.length" class="agent-quant-tags">
        <span v-for="tag in targetTags" :key="tag" class="agent-quant-tag">{{ tag }}</span>
      </div>
    </header>

    <div class="agent-quant-metrics">
      <div class="agent-quant-metric">
        <span>建筑总数</span>
        <strong class="type-display">{{ summary.machineCount }}</strong>
      </div>
      <div class="agent-quant-metric">
        <span>总功率</span>
        <strong class="type-display">{{ summary.powerMw }}<small> MW</small></strong>
      </div>
      <div class="agent-quant-metric">
        <span>生产项</span>
        <strong class="type-display">{{ summary.productionsTotal }}</strong>
      </div>
      <div class="agent-quant-metric">
        <span>外部原料</span>
        <strong class="type-display">{{ summary.rawInputs.length }}</strong>
      </div>
    </div>

    <!-- ~ 设备表 -->
    <!-- * 说明：展示主要生产配方与设备数量 -->
    <!-- * 交互：表格区域固定高度内滚动 -->
    <!-- * 依赖：productionRows、productionOverflow -->
    <!-- * 边界：无生产项时显示空提示 -->
    <section v-if="productionRows.length" class="agent-quant-section">
      <div class="agent-quant-section-head">
        <h4>设备表</h4>
        <span v-if="productionOverflow || summary.truncated">展示前 {{ productionRows.length }} 项摘要</span>
      </div>
      <div class="agent-quant-table-wrap">
        <table class="agent-quant-table">
          <thead>
            <tr>
              <th>产物</th>
              <th>配方</th>
              <th>设备</th>
              <th class="is-number">产出 / 分钟</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="(row, index) in productionRows" :key="`${row.mainItem}-${row.recipeName}-${index}`">
              <td>{{ row.mainItem || '—' }}</td>
              <td class="agent-quant-recipe">{{ row.recipeName || '—' }}</td>
              <td class="type-display">{{ row.machineCount }}</td>
              <td class="is-number type-display">{{ row.outputPerMinute }}</td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>

    <!-- ~ 原料与剩余产物 -->
    <!-- * 说明：以紧凑标签列出量化后的外部输入与副产物 -->
    <!-- * 交互：无操作，直接阅读 -->
    <!-- * 依赖：summary.rawInputs、summary.leftovers -->
    <!-- * 边界：无原料时仍说明外部输入为空 -->
    <section class="agent-quant-section">
      <div class="agent-quant-section-head">
        <h4>原料需求</h4>
        <span>{{ summary.rawInputs.length }} 项</span>
      </div>
      <div v-if="summary.rawInputs.length" class="agent-quant-chips">
        <span v-for="input in summary.rawInputs" :key="input.item" class="agent-quant-chip">
          {{ input.item }} <strong class="type-display">{{ input.rate }}</strong>/分钟
        </span>
      </div>
      <p v-else class="agent-quant-empty">无外部原料需求</p>

      <template v-if="summary.leftovers.length">
        <div class="agent-quant-section-head is-secondary">
          <h4>剩余产物</h4>
          <span>{{ summary.leftovers.length }} 项</span>
        </div>
        <div class="agent-quant-chips">
          <span v-for="leftover in summary.leftovers" :key="leftover.item" class="agent-quant-chip">
            {{ leftover.item }} <strong class="type-display">{{ leftover.rate }}</strong>/分钟
          </span>
        </div>
      </template>
    </section>

    <details v-if="summary.warnings.length" class="agent-quant-warnings">
      <summary>
        <AlertTriangle :size="13" aria-hidden="true" />
        {{ summary.warnings.length }} 条求解提示
      </summary>
      <ul>
        <li v-for="(warning, index) in summary.warnings" :key="index">{{ warning }}</li>
      </ul>
    </details>

    <details class="agent-quant-diagnostic">
      <summary>查看诊断信息</summary>
      <dl>
        <dt>方案 ID</dt>
        <dd class="type-mono">{{ summary.planId }}</dd>
        <dt v-if="summary.suggestedName">建议名称</dt>
        <dd v-if="summary.suggestedName">{{ summary.suggestedName }}</dd>
        <dt>摘要截断</dt>
        <dd>{{ summary.truncated ? '是，完整 plan 未返回前端' : '否' }}</dd>
      </dl>
    </details>
  </section>
</template>

<style scoped lang="scss">
.agent-quant-card {
  display: flex;
  flex-direction: column;
  gap: 10px;
  width: min(860px, 100%);
  padding: 12px 14px;
  border: 1px solid var(--ds-border-default);
  border-radius: 4px;
  background: var(--ds-bg-panel-elevated);
}

.agent-quant-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 10px;
  flex-wrap: wrap;
}

.agent-quant-title {
  display: flex;
  align-items: center;
  gap: 7px;
  min-width: 0;
  font-size: 13px;
  font-weight: 700;
  color: var(--ds-text-primary);
}

.agent-quant-suggestion {
  min-width: 0;
  overflow: hidden;
  white-space: nowrap;
  text-overflow: ellipsis;
  font-family: var(--ds-font-mono);
  font-size: 11px;
  font-weight: 400;
  color: var(--ds-text-muted);
}

.agent-quant-tags { display: flex; flex-wrap: wrap; gap: 5px; }

.agent-quant-tag {
  padding: 2px 7px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 4px;
  background: var(--ds-bg-panel);
  font-size: 11px;
  color: var(--ds-text-secondary);
}

.agent-quant-metrics {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 1px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 4px;
  overflow: hidden;
  background: var(--ds-border-subtle);
}

.agent-quant-metric {
  display: flex;
  flex-direction: column;
  gap: 3px;
  padding: 8px 10px;
  background: var(--ds-bg-panel);
}

.agent-quant-metric span { font-size: 11px; color: var(--ds-text-muted); }
.agent-quant-metric strong { font-size: 18px; line-height: 1.1; font-weight: 600; color: var(--ds-text-primary); font-variant-numeric: tabular-nums; }
.agent-quant-metric small { font-size: 10px; font-weight: 400; color: var(--ds-text-muted); }

.agent-quant-section { display: flex; flex-direction: column; gap: 6px; }

.agent-quant-section-head {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 10px;
}

.agent-quant-section-head.is-secondary { margin-top: 4px; }
.agent-quant-section-head h4 { margin: 0; font-size: 12px; font-weight: 600; color: var(--ds-text-secondary); }
.agent-quant-section-head span { font-size: 11px; color: var(--ds-text-muted); }

.agent-quant-table-wrap {
  max-height: 220px;
  overflow: auto;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 4px;
}

.agent-quant-table {
  width: 100%;
  border-collapse: collapse;
  font-size: 12px;
}

.agent-quant-table th,
.agent-quant-table td {
  padding: 6px 8px;
  border-bottom: 1px solid var(--ds-border-subtle);
  text-align: left;
  white-space: nowrap;
}

.agent-quant-table th {
  position: sticky;
  top: 0;
  z-index: 1;
  background: var(--ds-bg-panel);
  font-size: 11px;
  font-weight: 600;
  color: var(--ds-text-muted);
}

.agent-quant-table tbody tr:last-child td { border-bottom: 0; }
.agent-quant-table td { color: var(--ds-text-secondary); }
.agent-quant-table .is-number { text-align: right; font-variant-numeric: tabular-nums; }
.agent-quant-recipe { max-width: 240px; overflow: hidden; text-overflow: ellipsis; }

.agent-quant-chips { display: flex; flex-wrap: wrap; gap: 5px; }

.agent-quant-chip {
  padding: 3px 7px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 4px;
  background: var(--ds-bg-panel);
  font-size: 11px;
  color: var(--ds-text-secondary);
}

.agent-quant-chip strong { color: var(--ds-text-primary); font-weight: 600; }
.agent-quant-empty { margin: 0; font-size: 11px; color: var(--ds-text-muted); }

.agent-quant-warnings,
.agent-quant-diagnostic {
  font-size: 11px;
  color: var(--ds-text-muted);
}

.agent-quant-warnings summary {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  cursor: pointer;
  color: var(--ds-warning);
}

.agent-quant-warnings ul { margin: 5px 0 0; padding-left: 20px; line-height: 1.6; color: var(--ds-text-secondary); }

.agent-quant-diagnostic summary { cursor: pointer; }

.agent-quant-diagnostic dl {
  display: grid;
  grid-template-columns: auto 1fr;
  gap: 4px 10px;
  margin: 6px 0 0;
}

.agent-quant-diagnostic dt { color: var(--ds-text-muted); }
.agent-quant-diagnostic dd { margin: 0; min-width: 0; overflow-wrap: anywhere; color: var(--ds-text-secondary); }

@media (max-width: 720px) {
  .agent-quant-metrics { grid-template-columns: repeat(2, minmax(0, 1fr)); }
}
</style>

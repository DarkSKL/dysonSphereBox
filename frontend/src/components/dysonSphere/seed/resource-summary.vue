<script setup lang="ts">
import type {VeinSummary} from '../../../packages/DSP-Seed-Finder/index'
import {formatVeinCompact, formatVeinValue, veinLabels} from '../../../pages/services/dysonSphere/seed-presentation'

// =============== 资源估算摘要 ===============
// 说明：显示星系或单颗恒星的估算矿量区间与均值；原油按内部系数换算为每秒产量。
// 边界：当前预构建产物没有实际矿量字段，因此本组件仅展示估算口径。
defineProps<{
  title: string
  items: readonly VeinSummary[]
  emptyText?: string
}>()
</script>

<template>
  <!-- ~ 资源估算摘要 -->
  <!-- * 说明：按矿脉类型汇总最小值、估算均值与最大值 -->
  <!-- * 交互：只读展示，悬停标题可查看完整格式化数值 -->
  <!-- * 依赖：Worker 校验后的 VeinSummary 投影 -->
  <!-- * 边界：不代表实际游戏存档或实际矿量模式结果 -->
  <section class="resource-panel" aria-label="资源估算摘要">
    <header class="resource-header">
      <h2>{{ title }}</h2>
      <span class="estimate-tag">估算</span>
    </header>
    <div v-if="items.length === 0" class="resource-empty">{{ emptyText || '该范围内没有矿脉资源' }}</div>
    <div v-else class="resource-grid">
      <div v-for="item in items" :key="item.veinType" class="resource-row" :title="`${veinLabels[item.veinType]}：均值 ${formatVeinValue(item.veinType, item.avg)}（${formatVeinValue(item.veinType, item.min)} – ${formatVeinValue(item.veinType, item.max)}）`">
        <span class="resource-name">{{ veinLabels[item.veinType] }}</span>
        <span class="resource-value type-mono">{{ formatVeinCompact(item.veinType, item.avg) }}</span>
        <span class="resource-range type-mono">{{ formatVeinCompact(item.veinType, item.min) }} – {{ formatVeinCompact(item.veinType, item.max) }}</span>
      </div>
    </div>
  </section>
</template>

<style scoped lang="scss">
.resource-panel { border-top: 1px solid var(--ds-border-default); padding-top: 10px; }
.resource-header { display: flex; align-items: center; gap: 8px; margin-bottom: 8px; }
h2 { margin: 0; font-size: 14px; font-weight: 600; }
.estimate-tag { border: 1px solid var(--ds-border-default); border-radius: 2px; padding: 0 5px; color: var(--ds-text-muted); font-size: 10px; line-height: 1.6; }
.resource-grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(190px, 1fr)); gap: 4px 14px; }
.resource-row { display: grid; grid-template-columns: 70px minmax(0, 1fr); align-items: baseline; gap: 0 8px; border-bottom: 1px solid var(--ds-border-subtle); padding: 5px 0; font-size: 12px; }
.resource-name { color: var(--ds-text-secondary); }
.resource-value { color: var(--ds-text-primary); font-size: 12px; text-align: right; }
.resource-range { grid-column: 2; color: var(--ds-text-muted); font-size: 10px; text-align: right; }
.resource-empty { padding: 10px 0; color: var(--ds-text-muted); font-size: 12px; }
.type-mono { font-family: var(--ds-font-mono); }
</style>

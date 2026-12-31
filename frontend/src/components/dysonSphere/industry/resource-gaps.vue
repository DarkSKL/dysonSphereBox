<script setup lang="ts">
import {computed} from 'vue'
import {demand} from '../../../utils/industry-quantities'
import type {industryplan} from '../../../../wailsjs/go/models'

// =============== 矿源缺口 ===============
// 仍有待查星球时，只计算已查明矿源与本单需求的差额。
const props = defineProps<{
  gaps: industryplan.ResourceGap[]
  itemName: (id: number) => string
}>()
defineEmits<{(event: 'select-gap', itemId: number): void}>()
const rows = computed(() => props.gaps.map(gap => ({gap,
  deficit: gap.shortfallPerMinute ?? Math.max(0, gap.requiredPerMinute - gap.availablePerMinute),
  complete: !gap.pendingPlanets && !gap.unknownPlanets})))
const quantity = (value: number) => value.toLocaleString('zh-CN', {maximumFractionDigits: value > 0 && value < 0.001 ? 6 : 3})
</script>

<template>
  <!-- ~ 从缺口跳转至关系图中的对应原料。 -->
  <section class="gaps" aria-label="采集供给缺口">
    <h3>采集供给缺口</h3>
    <article v-for="row in rows" :key="row.gap.itemId" class="gap">
      <header>
        <strong>{{ itemName(row.gap.itemId) }}</strong>
        <span class="deficit">{{ row.complete ? '每分钟至少缺' : '已查矿源每分钟差' }} {{ demand(row.deficit) }} 件</span>
        <n-button text size="tiny" @click="$emit('select-gap', row.gap.itemId)">查看关系图</n-button>
      </header>
      <p>需求 {{ demand(row.gap.requiredPerMinute) }} 件/分 · 已查矿源采速上限 {{ quantity(row.gap.availablePerMinute) }} 件/分<span v-if="row.gap.knownRemainingItems != null"> · 已查空闲固矿余量 {{ quantity(row.gap.knownRemainingItems) }} 件</span></p>
      <p v-if="!row.complete">待查 {{ row.gap.pendingPlanets }} 颗星球，另有 {{ row.gap.unknownPlanets }} 颗资料不全。</p>
    </article>
  </section>
</template>

<style scoped lang="scss">
.gaps { margin-top: 14px; color: var(--ds-text-primary); }
h3, p { margin: 0; }
h3 { font-size: 14px; }
.gap { padding: 10px 0; border-bottom: 1px solid var(--ds-border-subtle); }
header { display: flex; align-items: baseline; flex-wrap: wrap; gap: 4px 12px; margin-bottom: 4px; }
header strong { font-size: 14px; }
header :last-child { margin-inline-start: auto; }
.deficit { font-variant-numeric: tabular-nums; color: var(--ds-text-primary); font-weight: 600; }
p { color: var(--ds-text-secondary); font-size: 12px; line-height: 1.65; }
</style>

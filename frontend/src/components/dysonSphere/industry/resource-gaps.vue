<script setup lang="ts">
import {computed} from 'vue'
import type {industryplan, industryworkspace} from '../../../../wailsjs/go/models'

// =============== 矿源缺口与现场补给 ===============
// 以当前存档调查为依据。相邻工序的掉落替代项分别展示，用户可定位原料节点或实际基地所在星球。
const props = defineProps<{
  gaps: industryplan.ResourceGap[]
  advice: industryworkspace.FogAdvice[]
  itemName: (id: number) => string
  siteName: (id: number) => string
}>()
defineEmits<{
  (event: 'select-gap', itemId: number): void
  (event: 'select-planet', planetId: number): void
}>()
const rows = computed(() => {
  const byItem = new Map(props.advice.map(entry => [entry.itemId, entry]))
  return props.gaps.map(gap => ({gap, advice: byItem.get(gap.itemId),
    deficit: gap.shortfallPerMinute ?? Math.max(0, gap.requiredPerMinute - gap.availablePerMinute),
    complete: !gap.pendingPlanets && !gap.unknownPlanets}))
})
const quantity = (value: number) => value.toLocaleString('zh-CN', {maximumFractionDigits: value > 0 && value < 0.001 ? 6 : 3})
const coordinate = (value: number, positive: string, negative: string) => `${Math.abs(value).toFixed(2)}°${value >= 0 ? positive : negative}`
</script>

<template>
  <!-- 矿源、采速和替代方案逐项对读。候选星球尚未查完时明确列出数量；点击星名交给主页面定位。 -->
  <section class="gaps" aria-label="采集供给缺口">
    <h3>采集供给缺口</h3>
    <article v-for="row in rows" :key="row.gap.itemId" class="gap">
      <header>
        <strong>{{ itemName(row.gap.itemId) }}</strong>
        <span class="deficit">{{ row.complete ? '每分钟至少缺' : '已查矿源每分钟差' }} {{ quantity(row.deficit) }} 件</span>
        <n-button text size="tiny" @click="$emit('select-gap', row.gap.itemId)">查看关系图</n-button>
      </header>
      <p>需求 {{ quantity(row.gap.requiredPerMinute) }} 件/分 · 已查矿源采速上限 {{ quantity(row.gap.availablePerMinute) }} 件/分<span v-if="row.gap.knownRemainingItems != null"> · 已查空闲固矿余量 {{ quantity(row.gap.knownRemainingItems) }} 件</span></p>
      <p v-if="!row.complete">待查 {{ row.gap.pendingPlanets }} 颗星球，另有 {{ row.gap.unknownPlanets }} 颗资料不全。</p>
      <p v-if="row.advice?.message">{{ row.advice.message }}</p>
      <template v-if="row.advice?.options?.length">
        <h4>黑雾圈养补给</h4>
        <p>选择一种补法，按战场分析基站的实际入库量核对下列目标。</p>
        <details v-for="(option, index) in row.advice.options" :key="option.itemId" :open="index === 0" class="recovery">
          <summary>回收{{ itemName(option.itemId) }} <b>{{ quantity(option.collectPerMinute) }} 件/分</b></summary>
          <p>可少用{{ itemName(row.gap.itemId) }} {{ quantity(option.replacesPerMinute) }} 件/分<span v-if="row.deficit - option.replacesPerMinute > 0.000001">，还缺 {{ quantity(row.deficit - option.replacesPerMinute) }} 件/分</span>。基地等级要求 {{ option.minimumLevel }} 级。</p>
          <p v-if="option.message">{{ option.message }}</p>
          <ul v-if="option.sites?.length">
            <li v-for="site in option.sites" :key="site.planetId">
              <n-button text size="small" :aria-label="`在星图定位${siteName(site.planetId)}`" @click="$emit('select-planet', site.planetId)">{{ siteName(site.planetId) }}</n-button>
              <span>基地 {{ site.baseId }} · {{ site.level }} 级 · {{ coordinate(site.latitude, 'N', 'S') }} {{ coordinate(site.longitude, 'E', 'W') }}</span>
              <span v-if="site.gapCount > 1">可补 {{ site.gapCount }} 种缺料</span><span v-if="site.reducedByTheme">此星球掉落量较低</span>
            </li>
          </ul>
        </details>
      </template>
    </article>
  </section>
</template>

<style scoped lang="scss">
.gaps { margin-top: 14px; color: var(--ds-text-primary); }
h3, h4, p { margin: 0; }
h3 { font-size: 14px; }
h4 { margin: 10px 0 2px; font-size: 13px; }
.gap { padding: 10px 0; border-bottom: 1px solid var(--ds-border-subtle); }
header, li { display: flex; align-items: baseline; flex-wrap: wrap; gap: 4px 12px; }
header { margin-bottom: 4px; }
header strong { font-size: 14px; }
header :last-child { margin-inline-start: auto; }
.deficit, summary b { font-variant-numeric: tabular-nums; }
.deficit { color: var(--ds-text-primary); font-weight: 600; }
p, li { color: var(--ds-text-secondary); font-size: 12px; line-height: 1.65; }
.recovery { padding: 5px 0; }
summary { cursor: pointer; font-size: 13px; }
ul { margin: 3px 0 0; padding: 0; list-style: none; }
li { padding: 3px 0; }
</style>

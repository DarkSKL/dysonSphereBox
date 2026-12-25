<script setup lang="ts">
import {Search} from '@lucide/vue'
import type {StarView} from '../../../packages/DSP-Seed-Finder/index'
import {describeStarType, spectrLabels} from '../../../pages/services/dysonSphere/seed-presentation'

// =============== 恒星星系列表 ===============
// 说明：仅在当前星系快照内切换选中恒星，不触发重新计算；筛选时高亮命中并按开关隐藏未命中项。
const props = defineProps<{
  stars: readonly StarView[]
  selectedIndex: number | null
  matchedSet: ReadonlySet<number>
  filterApplied: boolean
  onlyMatched: boolean
  totalCount: number
  loading: boolean
}>()

const emit = defineEmits<{
  (event: 'select', index: number): void
  (event: 'update:onlyMatched', value: boolean): void
}>()
</script>

<template>
  <!-- ~ 星系列表 -->
  <!-- * 说明：显示恒星序号、名称、类型、光谱、行星数与筛选命中标记 -->
  <!-- * 交互：点击选择恒星；规则生效时可切换仅显示命中 -->
  <!-- * 边界：列表只读投影数据，不展示原始对象或未校验字段 -->
  <section class="star-panel" aria-labelledby="star-list-title">
    <header class="star-list-header">
      <div class="star-list-heading">
        <h2 id="star-list-title">恒星列表</h2>
        <span class="star-count">{{ props.stars.length }} / {{ props.totalCount }}</span>
      </div>
      <label v-if="props.filterApplied" class="matched-toggle">
        <n-switch size="small" :value="props.onlyMatched" :disabled="props.loading" @update:value="emit('update:onlyMatched', $event)" />
        <span>仅显示命中</span>
      </label>
    </header>

    <div v-if="props.loading && props.stars.length === 0" class="star-list-state" aria-busy="true">
      <n-skeleton :sharp="false" height="42px" :repeat="4" />
    </div>
    <div v-else-if="props.stars.length === 0" class="star-list-state">
      <Search :size="20" />
      <span>{{ props.filterApplied && props.onlyMatched ? '当前规则未命中任何恒星' : '暂无可显示的恒星' }}</span>
    </div>
    <div v-else class="star-list" role="listbox" aria-label="恒星列表">
      <button
        v-for="star in props.stars"
        :key="star.index"
        type="button"
        role="option"
        class="star-row"
        :class="{'is-selected': star.index === props.selectedIndex, 'is-matched': props.filterApplied && props.matchedSet.has(star.index)}"
        :aria-selected="star.index === props.selectedIndex"
        @click="emit('select', star.index)"
      >
        <span class="star-order type-mono">{{ String(star.index + 1).padStart(2, '0') }}</span>
        <span class="star-main">
          <span class="star-name-row">
            <span class="star-name">{{ star.name }}</span>
            <span v-if="props.filterApplied && props.matchedSet.has(star.index)" class="matched-badge">命中</span>
          </span>
          <span class="star-meta">{{ describeStarType(star.type, star.spectr) }} · {{ spectrLabels[star.spectr] }} · {{ star.planets.length }} 行星</span>
        </span>
        <span class="star-numbers type-mono">
          <span>L {{ star.luminosity.toFixed(2) }}</span>
          <span>D {{ star.dysonRadius.toFixed(2) }}</span>
        </span>
      </button>
    </div>
  </section>
</template>

<style scoped lang="scss">
.star-panel { display: flex; min-width: 0; min-height: 0; flex-direction: column; overflow: auto; border-top: 1px solid var(--ds-border-default); padding-top: 10px; }
.star-list-header { display: flex; flex: 0 0 auto; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 4px 10px; margin-bottom: 8px; }
.star-list-heading { display: flex; align-items: baseline; gap: 8px; }
h2 { margin: 0; font-size: 14px; font-weight: 600; }
.star-count { color: var(--ds-text-muted); font-family: var(--ds-font-mono); font-size: 11px; }
.matched-toggle { display: inline-flex; align-items: center; gap: 6px; color: var(--ds-text-secondary); font-size: 12px; white-space: nowrap; }
.star-list { display: flex; min-height: 0; flex: 1; flex-direction: column; gap: 2px; overflow: auto; padding-right: 2px; }
.star-row { display: flex; width: 100%; align-items: center; gap: 9px; border: 0; border-left: 2px solid transparent; padding: 7px 8px; background: transparent; color: var(--ds-text-primary); text-align: left; cursor: pointer; transition: background-color 120ms, border-color 120ms; }
.star-row:hover { background: var(--ds-hover-bg); }
.star-row:focus-visible { outline: 2px solid var(--ds-focus-ring); outline-offset: -2px; }
.star-row.is-selected { border-left-color: var(--ds-brand); background: var(--ds-active-bg); }
.star-row.is-matched:not(.is-selected) { border-left-color: var(--ds-success, #4a7560); }
.star-order { flex: 0 0 auto; color: var(--ds-text-muted); font-size: 11px; }
.star-main { min-width: 0; flex: 1; }
.star-name-row { display: flex; align-items: center; gap: 6px; }
.star-name { overflow: hidden; font-size: 13px; font-weight: 600; text-overflow: ellipsis; white-space: nowrap; }
.matched-badge { border: 1px solid var(--ds-success-border, rgb(74 117 96 / 0.3)); border-radius: 2px; padding: 0 4px; background: var(--ds-success-bg, rgb(74 117 96 / 0.1)); color: var(--ds-success, #4a7560); font-size: 10px; line-height: 1.5; }
.star-meta { display: block; margin-top: 2px; overflow: hidden; color: var(--ds-text-muted); font-size: 11px; text-overflow: ellipsis; white-space: nowrap; }
.star-numbers { display: flex; flex: 0 0 auto; flex-direction: column; align-items: flex-end; gap: 2px; color: var(--ds-text-muted); font-size: 10px; }
.star-list-state { display: flex; min-height: 150px; flex-direction: column; align-items: center; justify-content: center; gap: 8px; padding: 20px; color: var(--ds-text-muted); font-size: 12px; text-align: center; }
.type-mono { font-family: var(--ds-font-mono); }
</style>

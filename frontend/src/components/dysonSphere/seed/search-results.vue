<script setup lang="ts">
import {ChevronRight, Copy} from '@lucide/vue'
import {computed} from 'vue'
import {formatSeed, type SearchHit, type SearchSnapshot} from '../../../packages/DSP-Seed-Finder'
import {formatInteger} from '../../../pages/services/dysonSphere/seed-presentation'

// =============== 区间搜索结果列表 ===============
// 说明：展示已提交批次的命中种子和恒星零基索引（界面转换为从一开始的序号）。
// 边界：活动搜索期间只允许复制编号，打开命中星系须等待搜索结束或取消，避免单 Worker 并发任务。
const props = defineProps<{
  snapshot: SearchSnapshot | null
  busy: boolean
  ruleSummary: string
}>()

const emit = defineEmits<{
  (event: 'open', hit: SearchHit): void
  (event: 'copy', seed: number): void
}>()

const emptyText = computed(() => {
  const snapshot = props.snapshot
  if (!snapshot) return '开始区间搜索后，这里会列出命中的种子与恒星序号。'
  if (snapshot.hits.length > 0) return ''
  if (snapshot.status === 'completed') return '该区间内没有符合当前规则的种子。'
  if (snapshot.status === 'cancelled') return '搜索已取消，已确认范围内没有命中种子。'
  if (snapshot.status === 'failed') return '搜索失败，失败前已确认范围内没有命中种子。'
  return '尚未发现命中种子，已确认范围会随批次推进。'
})
</script>

<template>
  <!-- ~ 搜索结果 -->
  <!-- * 说明：按命中种子列出匹配到的恒星序号，点击查看会生成对应种子星图 -->
  <!-- * 交互：搜索活动期间可复制编号；终态或取消后可打开命中星系 -->
  <!-- * 依赖：搜索快照与仓库生命周期，不直接保存原始星图 -->
  <!-- * 边界：列表最多保留前 1000 个命中，超出时显示截断提示 -->
  <section v-if="props.snapshot" class="results-panel" aria-labelledby="search-results-title">
    <header class="results-heading">
      <div class="results-title-row">
        <h2 id="search-results-title">搜索结果</h2>
        <span class="results-count">命中 {{ formatInteger(props.snapshot.hitCount) }} 个种子</span>
      </div>
      <p class="results-rule" :title="props.ruleSummary">{{ props.ruleSummary }}</p>
    </header>

    <p v-if="props.snapshot.truncated" class="truncate-note">命中数超过保留上限，当前仅显示前 {{ formatInteger(props.snapshot.hits.length) }} 个种子，计数仍为完整命中总数。</p>

    <div v-if="props.snapshot.hits.length === 0" class="results-empty">{{ emptyText }}</div>
    <div v-else class="hit-list" role="list">
      <div v-for="hit in props.snapshot.hits" :key="hit.seed" class="hit-row" role="listitem">
        <div class="hit-main">
          <span class="hit-seed type-mono">{{ formatSeed(hit.seed) }}</span>
          <span class="hit-indexes" :title="hit.indexes.map((index) => `恒星 #${index + 1}`).join('、')">
            <span v-for="index in hit.indexes.slice(0, 8)" :key="index" class="hit-index">恒星 #{{ index + 1 }}</span>
            <span v-if="hit.indexes.length > 8" class="hit-index">+{{ hit.indexes.length - 8 }}</span>
          </span>
        </div>
        <div class="hit-actions">
          <n-tooltip>
            <template #trigger>
              <n-button size="tiny" quaternary aria-label="复制命中种子" @click="emit('copy', hit.seed)">
                <template #icon><Copy :size="13" /></template>
              </n-button>
            </template>
            复制种子编号
          </n-tooltip>
          <n-tooltip :disabled="!props.busy">
            <template #trigger>
              <span>
                <n-button size="tiny" secondary :disabled="props.busy" @click="emit('open', hit)">
                  查看
                  <template #icon><ChevronRight :size="13" /></template>
                </n-button>
              </span>
            </template>
            搜索进行中暂不能打开命中星系，请等待完成或取消搜索
          </n-tooltip>
        </div>
      </div>
    </div>
  </section>
</template>

<style scoped lang="scss">
.results-panel { border-top: 1px solid var(--ds-border-default); padding-top: 10px; }
.results-heading { margin-bottom: 8px; }
.results-title-row { display: flex; align-items: baseline; gap: 8px; }
h2 { margin: 0; font-size: 14px; font-weight: 600; }
.results-count { color: var(--ds-text-muted); font-size: 11px; }
.results-rule { margin: 3px 0 0; overflow: hidden; color: var(--ds-text-muted); font-size: 11px; line-height: 1.5; text-overflow: ellipsis; white-space: nowrap; }
.truncate-note { margin: 0 0 8px; border-left: 2px solid var(--ds-warning-border, rgb(148 104 42 / 0.32)); padding: 5px 8px; background: var(--ds-warning-bg, rgb(148 104 42 / 0.1)); color: var(--ds-warning, #94682a); font-size: 11px; line-height: 1.5; }
.results-empty { padding: 14px 0; color: var(--ds-text-muted); font-size: 12px; line-height: 1.6; }
.hit-list { display: flex; max-height: 260px; flex-direction: column; gap: 2px; overflow: auto; padding-right: 2px; }
.hit-row { display: flex; align-items: center; justify-content: space-between; gap: 10px; border-bottom: 1px solid var(--ds-border-subtle); padding: 6px 4px; }
.hit-row:hover { background: var(--ds-hover-bg); }
.hit-main { display: flex; min-width: 0; flex: 1; flex-wrap: wrap; align-items: baseline; gap: 4px 10px; }
.hit-seed { color: var(--ds-text-primary); font-size: 13px; font-weight: 600; }
.hit-indexes { display: inline-flex; min-width: 0; flex-wrap: wrap; gap: 4px; }
.hit-index { border: 1px solid var(--ds-border-subtle); border-radius: 2px; padding: 0 4px; color: var(--ds-text-secondary); font-size: 10px; line-height: 1.6; }
.hit-actions { display: flex; flex: 0 0 auto; align-items: center; gap: 4px; }
.type-mono { font-family: var(--ds-font-mono); }
</style>

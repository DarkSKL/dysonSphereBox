<script setup lang="ts">
import {computed} from 'vue'
import {AlertCircle, Filter, X} from '@lucide/vue'
import {MAX_RULE_LEAVES, type RuleDraft} from '../../../packages/DSP-Seed-Finder/index'
import {countRuleLeaves} from '../../../pages/services/dysonSphere/seed-presentation'
import RuleGroupEditor from './rule-group-editor.vue'

// =============== 规则编辑器 ===============
// 说明：在页面上限内编辑由“且/或”条件组组成的规则草稿；原油阈值保持每秒产量，直到提交时由包内编译函数统一换算。
// 边界：只编辑草稿和请求筛选，不直接构造引擎规则或调用 Worker；能力集合与当前预构建产物一致。
const props = defineProps<{
  search?: boolean
  draft: RuleDraft
  disabled: boolean
  busy: boolean
  error: string | null
  summary: string
  canApply: boolean
  filterApplied: boolean
  filterSource: 'local' | 'search' | null
  filterRuleMatchesDraft: boolean
}>()

const emit = defineEmits<{
  (event: 'update:draft', draft: RuleDraft): void
  (event: 'apply'): void
  (event: 'clear'): void
  (event: 'clear-filter'): void
}>()

const leafCount = computed(() => countRuleLeaves(props.draft))

function commit(next: RuleDraft): void {
  emit('update:draft', next)
}

function clearDraft(): void {
  if (props.disabled) return
  emit('clear')
}
</script>

<template>
  <!-- ~ 筛选规则 -->
  <!-- * 说明：支持当前预构建产物验证过的 16 类叶子条件、嵌套且/或条件组及 16 条上限 -->
  <!-- * 交互：增删条件、切换条件类型与参数、应用当前星系筛选；原油阈值按每秒产量录入 -->
  <!-- * 边界：不提供实际矿量与 HiveCount；不执行任意脚本或自定义表达式 -->
  <section class="rule-panel" :class="{'search-rules': props.search}" aria-label="筛选规则">
    <header class="rule-heading">
      <div>
        <h2>筛选规则</h2>
        <p class="rule-subtitle">{{ leafCount }} / {{ MAX_RULE_LEAVES }} 条条件 · 原油阈值单位：每秒产量</p>
      </div>
      <n-button v-if="leafCount > 0" size="tiny" quaternary :disabled="props.disabled" @click="clearDraft">清空规则</n-button>
    </header>

    <RuleGroupEditor
      :draft="props.draft"
      :disabled="props.disabled"
      :depth="1"
      :total-leaves="leafCount"
      @update:draft="commit"
    />

    <div v-if="!props.search" class="rule-actions">
      <n-button size="small" type="primary" :loading="props.busy" :disabled="props.disabled || !props.canApply || leafCount === 0" @click="emit('apply')">
        <template #icon><Filter :size="14" /></template>
        筛选当前星系
      </n-button>
    </div>

    <div class="rule-summary" :title="props.summary">
      <span class="summary-label">当前规则</span>
      <span class="summary-text">{{ props.summary }}</span>
    </div>

    <div v-if="props.filterApplied" class="filter-state">
      <span>
        {{ props.filterSource === 'search'
          ? '当前列表来自命中种子的搜索结果规则'
          : props.filterRuleMatchesDraft
            ? '当前星系已按上述规则筛选'
            : '规则草稿已修改，当前筛选仍按上次应用的规则' }}
      </span>
      <n-button size="tiny" quaternary :disabled="props.disabled" @click="emit('clear-filter')">
        <template #icon><X :size="13" /></template>
        清除筛选
      </n-button>
    </div>

    <div v-if="props.error" class="inline-error" role="alert">
      <AlertCircle :size="14" />
      <span>{{ props.error }}</span>
    </div>
  </section>
</template>

<style scoped lang="scss">
.rule-panel { border-top: 1px solid var(--ds-border-default); padding-top: 12px; }
.search-rules { border: 0; padding: 0; }
.rule-heading { display: flex; align-items: flex-start; justify-content: space-between; gap: 10px; margin-bottom: 8px; }
h2 { margin: 0; font-size: 14px; font-weight: 600; }
.rule-subtitle { margin: 3px 0 0; color: var(--ds-text-muted); font-size: 11px; line-height: 1.5; }
.rule-actions { display: flex; flex-wrap: wrap; gap: 8px; margin-top: 10px; }
.rule-summary { display: flex; gap: 6px; margin-top: 10px; border-top: 1px solid var(--ds-border-subtle); padding-top: 8px; font-size: 11px; line-height: 1.6; }
.summary-label { flex: 0 0 auto; color: var(--ds-text-muted); }
.summary-text { min-width: 0; overflow: hidden; color: var(--ds-text-secondary); text-overflow: ellipsis; white-space: nowrap; }
.filter-state { display: flex; align-items: center; justify-content: space-between; gap: 8px; margin-top: 8px; color: var(--ds-text-muted); font-size: 11px; line-height: 1.5; }
.inline-error { display: flex; align-items: flex-start; gap: 6px; margin-top: 8px; border-left: 2px solid var(--ds-danger, #b45454); padding: 6px 8px; background: var(--ds-danger-bg, rgb(180 84 84 / 0.08)); color: var(--ds-danger, #b45454); font-size: 12px; line-height: 1.5; }
.inline-error svg { flex-shrink: 0; margin-top: 2px; }
.type-mono { font-family: var(--ds-font-mono); }
</style>

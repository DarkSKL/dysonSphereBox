<script setup lang="ts">
import {computed} from 'vue'
import {MAX_RULE_LEAVES, type RuleDraft, type RuleDraftLeaf} from '../../../packages/DSP-Seed-Finder/index'
import {draftFromRuleRows, ruleRows} from '../../../pages/services/dysonSphere/seed-rule-rows'
import AndOrRows from './and-or-rows.vue'
import RuleLeafEditor from './rule-leaf-editor.vue'

// =============== 条件集编辑 ===============
// 只编辑两层列表；新增条件先留空，直至用户选择规则类型。
const props = defineProps<{draft: RuleDraft; disabled: boolean}>()
const emit = defineEmits<{(event: 'update:draft', draft: RuleDraft): void}>()
const rows = computed(() => ruleRows(props.draft))
const rowSizes = computed(() => rows.value?.map((row) => row.length) ?? [])
const atLimit = computed(() => rowSizes.value.reduce((total, size) => total + size, 0) >= MAX_RULE_LEAVES)

function addRule(row?: number): void {
  if (props.disabled || atLimit.value || !rows.value) return
  const leaf: RuleDraftLeaf = {kind: 'Unselected'}
  const next = row === undefined
    ? [...rows.value, [leaf]]
    : rows.value.map((items, index) => index === row ? [...items, leaf] : items)
  emit('update:draft', draftFromRuleRows(next))
}

function changeRule(row: number, column: number, leaf?: RuleDraftLeaf): void {
  if (props.disabled || !rows.value) return
  const next = rows.value.map((items, index) => {
    if (index !== row) return items
    const updated = items.slice()
    updated.splice(column, 1, ...(leaf ? [leaf] : []))
    return updated
  })
  emit('update:draft', draftFromRuleRows(next.filter((items) => items.length > 0)))
}
</script>

<template>
  <!-- ~ 恒星条件集 -->
  <!-- * 说明：相关备选条件放在同一块，各块都必须满足 -->
  <!-- * 边界：不能等价展开的较复杂旧规则可保持使用，也可清空后重填 -->
  <p v-if="!rows" class="text-xs text-[var(--ds-text-secondary)]">
    原规则展开后超过 {{ MAX_RULE_LEAVES }} 条，仍按原逻辑使用。若要改用此编辑器，请先清空规则。
  </p>
  <AndOrRows v-else :rows="rowSizes" :disabled="props.disabled" :at-limit="atLimit"
    @add-and="addRule()" @add-or="addRule">
    <template #default="{row, column}">
      <RuleLeafEditor :leaf="rows[row][column]" :order="column + 1" :disabled="props.disabled"
        @update:leaf="changeRule(row, column, $event)" @remove="changeRule(row, column)" />
    </template>
  </AndOrRows>
</template>

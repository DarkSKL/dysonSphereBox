<script setup lang="ts">
import {computed} from 'vue'
import type {RuleDraft, RuleDraftLeaf} from '../../../types/seed'
import {draftFromRuleRows, ruleRows} from '../../../services/dysonSphere/seed-rule-rows'
import AndOrRows from './and-or-rows.vue'
import RuleLeafEditor from './rule-leaf-editor.vue'

// =============== 条件集编辑 ===============
// 说明：编辑两层规则列表并透传底部右侧附加操作插槽；新增条件先留空，直至用户选择规则类型。
const props = defineProps<{maxLeaves: number; draft: RuleDraft; disabled: boolean; compact?: boolean}>()
const emit = defineEmits<{(event: 'update:draft', draft: RuleDraft): void}>()
const rows = computed(() => ruleRows(props.draft, props.maxLeaves))
const rowSizes = computed(() => rows.value?.map((row) => row.length) ?? [])
const atLimit = computed(() => rowSizes.value.reduce((total, size) => total + size, 0) >= props.maxLeaves)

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
  <!-- * 说明：相关备选条件放在同一导轨块，各块之间为「且」关系 -->
  <!-- * 边界：不能等价展开的较复杂旧规则可保持使用，也可清空后重填 -->
  <p v-if="!rows" class="legacy-rule-note">
    原规则展开后超过 {{ props.maxLeaves }} 条，仍按原逻辑使用。若要改用此编辑器，请先清空规则。
  </p>
  <AndOrRows
    v-else
    :rows="rowSizes"
    :disabled="props.disabled"
    :at-limit="atLimit"
    add-and-label="添加条件"
    @add-and="addRule()"
    @add-or="addRule"
  >
    <template #default="{row, column}">
      <RuleLeafEditor
        :leaf="rows[row][column]"
        :order="column + 1"
        :disabled="props.disabled"
        :compact="props.compact"
        @update:leaf="changeRule(row, column, $event)"
        @remove="changeRule(row, column)"
      />
    </template>
    <template #actions>
      <slot name="actions" />
    </template>
  </AndOrRows>
</template>

<style scoped lang="scss">
.legacy-rule-note {
  margin: 0;
  color: var(--ds-text-secondary);
  font-size: 11px;
  line-height: 1.5;
}
</style>

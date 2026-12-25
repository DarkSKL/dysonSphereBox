<script setup lang="ts">
import {Plus, Trash2} from '@lucide/vue'
import {
  MAX_RULE_LEAVES,
  type RuleCombineMode,
  type RuleDraftGroup,
  type RuleDraftNode,
} from '../../../packages/DSP-Seed-Finder/index'
import {
  createDefaultLeaf,
  isRuleDraftGroup,
} from '../../../pages/services/dysonSphere/seed-presentation'
import RuleLeafEditor from './rule-leaf-editor.vue'

// =============== 规则组编辑器 ===============
// 说明：递归编辑“且/或”规则组；根组与嵌套组都通过明确的添加按钮选择新条件的组合方式。
// 边界：最多保留两级规则组以匹配引擎三层规则深度；只编辑传入的草稿节点。
const MAX_GROUP_DEPTH = 2

const props = defineProps<{
  draft: RuleDraftGroup
  disabled: boolean
  depth: number
  totalLeaves: number
}>()

const emit = defineEmits<{
  (event: 'update:draft', draft: RuleDraftGroup): void
  (event: 'remove'): void
}>()

function maxGroupDepth(group: RuleDraftGroup): number {
  return 1 + Math.max(0, ...group.conditions.map((node) => isRuleDraftGroup(node) ? maxGroupDepth(node) : 0))
}

function canAddWith(mode: RuleCombineMode): boolean {
  if (props.disabled || props.totalLeaves >= MAX_RULE_LEAVES) return false
  if (props.draft.conditions.length <= 1 || props.draft.combine === mode) return true
  return props.depth + maxGroupDepth(props.draft) <= MAX_GROUP_DEPTH
}

function addLeaf(mode: RuleCombineMode): void {
  if (!canAddWith(mode)) return
  const leaf = createDefaultLeaf('StarType')
  const conditions = props.draft.conditions
  if (conditions.length === 0) {
    emit('update:draft', {combine: mode, conditions: [leaf]})
    return
  }
  if (conditions.length === 1 || props.draft.combine === mode) {
    emit('update:draft', {
      ...props.draft,
      combine: conditions.length === 1 ? mode : props.draft.combine,
      conditions: [...conditions, leaf],
    })
    return
  }
  emit('update:draft', {combine: mode, conditions: [props.draft, leaf]})
}

function updateChild(index: number, node: RuleDraftNode): void {
  const conditions = props.draft.conditions.slice()
  conditions[index] = node
  emit('update:draft', {...props.draft, conditions})
}

function removeAt(index: number): void {
  if (props.disabled) return
  const conditions = props.draft.conditions.filter((_, itemIndex) => itemIndex !== index)
  if (conditions.length === 0 && props.depth > 1) {
    emit('remove')
    return
  }
  emit('update:draft', {...props.draft, conditions})
}
</script>

<template>
  <div class="rule-group" :class="{'nested-group': props.depth > 1}">
    <div v-if="props.draft.conditions.length === 0" class="rule-empty">
      {{ props.depth > 1 ? '此条件组还没有条件，点击下方按钮添加。' : '点击下方按钮设置恒星的筛选条件。' }}
    </div>
    <div v-else class="condition-list">
      <template v-for="(child, index) in props.draft.conditions" :key="index">
        <div v-if="index > 0" class="rule-connector" aria-hidden="true">
          <span>{{ props.draft.combine === 'And' ? '且' : '或' }}</span>
        </div>
        <div v-if="isRuleDraftGroup(child)" class="rule-subgroup">
          <div class="subgroup-heading">
            <span>{{ child.combine === 'And' ? '全部满足（且）' : '任一满足（或）' }}</span>
            <n-button size="tiny" quaternary :disabled="props.disabled" aria-label="移除条件组" @click="removeAt(index)">
              <template #icon><Trash2 :size="13" /></template>
            </n-button>
          </div>
          <RuleGroupEditor
            :draft="child"
            :disabled="props.disabled"
            :depth="props.depth + 1"
            :total-leaves="props.totalLeaves"
            @update:draft="updateChild(index, $event)"
            @remove="removeAt(index)"
          />
        </div>
        <RuleLeafEditor
          v-else
          :leaf="child"
          :order="index + 1"
          :disabled="props.disabled"
          @update:leaf="updateChild(index, $event)"
          @remove="removeAt(index)"
        />
      </template>
    </div>

    <div class="group-actions">
      <n-button size="tiny" secondary :disabled="!canAddWith('And')" @click="addLeaf('And')">
        <template #icon><Plus :size="13" /></template>
        添加 且 条件
      </n-button>
      <n-button size="tiny" secondary :disabled="!canAddWith('Or')" @click="addLeaf('Or')">
        <template #icon><Plus :size="13" /></template>
        添加 或 条件
      </n-button>
    </div>
  </div>
</template>

<style scoped lang="scss">
.rule-group { display: grid; gap: 8px; min-width: 0; }
.condition-list { display: flex; max-height: 360px; flex-direction: column; gap: 8px; overflow: auto; padding-right: 2px; }
.nested-group .condition-list { max-height: none; overflow: visible; }
.rule-connector { display: flex; align-items: center; gap: 6px; color: var(--ds-text-muted); font-size: 11px; line-height: 1; }
.rule-connector::after { content: ''; height: 1px; flex: 1; background: var(--ds-border-subtle); }
.rule-subgroup { display: grid; gap: 8px; border: 1px solid var(--ds-border-subtle); border-radius: 4px; padding: 8px; background: var(--ds-bg-panel); }
.subgroup-heading { display: flex; align-items: center; justify-content: space-between; gap: 8px; color: var(--ds-text-secondary); font-size: 11px; }
.rule-empty { border: 1px dashed var(--ds-border-subtle); padding: 12px; color: var(--ds-text-muted); font-size: 12px; line-height: 1.6; }
.group-actions { display: flex; flex-wrap: wrap; gap: 6px; }
</style>

<script setup lang="ts">
import {Check, ChevronDown, ChevronUp, Lock, RotateCcw, Users} from '@lucide/vue'
import {computed, ref, watch} from 'vue'
import type {MarketCategory, ModMetaItem} from '../../../types/market'

// =============== 模组中文分类投票建议区（平面分隔版） ===============
// 说明：沿用 pack-dialog 的平面分隔线结构，不在弹窗内嵌套外框盒子；展示中文分类票数与阈值并支持玩家点选 1~2 项投票或撤回。
// 边界：管理员锁定分类后仅展示锁定提示并冻结编辑；未登录提交由上层统一引导登录。

const props = withDefaults(defineProps<{
  readonly categories: readonly MarketCategory[]
  readonly meta?: ModMetaItem
  readonly voteThreshold?: number
  readonly busy?: boolean
  readonly loggedIn?: boolean
  readonly defaultOpen?: boolean
}>(), {
  voteThreshold: 3,
  busy: false,
  loggedIn: false,
  defaultOpen: true,
})

const emit = defineEmits<{
  (event: 'submit', categoryIds: number[]): void
}>()

const expanded = ref(props.defaultOpen)
const selectedIds = ref<number[]>([])

const isLocked = computed(() => Boolean(props.meta?.locked || props.meta?.categorySource === 'locked'))
const threshold = computed(() => (props.voteThreshold > 0 ? props.voteThreshold : 3))
const mySavedVotes = computed(() => [...(props.meta?.myVoteCategoryIds ?? [])].sort((a, b) => a - b))

watch(
  () => props.meta?.myVoteCategoryIds,
  (ids) => {
    selectedIds.value = [...(ids ?? [])]
  },
  {immediate: true},
)

const voteCountOf = (categoryId: number): number => {
  const counts = props.meta?.voteCounts
  if (!counts) return 0
  return Number(counts[String(categoryId)] ?? (counts as Record<number, number>)[categoryId] ?? 0)
}

const totalVotes = computed(() =>
  props.categories.reduce((sum, cat) => sum + voteCountOf(cat.id), 0),
)

const isSelected = (categoryId: number): boolean => selectedIds.value.includes(categoryId)

const isChanged = computed(() => {
  const current = [...selectedIds.value].sort((a, b) => a - b)
  const saved = mySavedVotes.value
  if (current.length !== saved.length) return true
  return current.some((id, idx) => id !== saved[idx])
})

function toggleCategory(categoryId: number): void {
  if (isLocked.value || props.busy) return
  if (selectedIds.value.includes(categoryId)) {
    selectedIds.value = selectedIds.value.filter((id) => id !== categoryId)
    return
  }
  if (selectedIds.value.length >= 2) {
    selectedIds.value = [selectedIds.value[1], categoryId]
    return
  }
  selectedIds.value = [...selectedIds.value, categoryId]
}

function handleSubmit(): void {
  if (isLocked.value || props.busy) return
  emit('submit', [...selectedIds.value])
}

function handleWithdraw(): void {
  if (isLocked.value || props.busy || mySavedVotes.value.length === 0) return
  selectedIds.value = []
  emit('submit', [])
}
</script>

<template>
  <!-- ~ 模组分类投票建议分区 -->
  <!-- * 说明：平面细线分区，避免在弹窗内嵌套卡片；展示当前票数与生效阈值，支持 1~2 项点选 -->
  <!-- * 交互：点击标题行折叠/展开；勾选后提交建议或撤回投票 -->
  <!-- * 依赖：依赖父级传入的 modCategories、ModMetaItem 与 modVoteThreshold -->
  <!-- * 边界：管理员锁定分类后禁用点选并展示说明 -->
  <section class="mod-vote-section" aria-label="模组分类投票建议">
    <button
      type="button"
      class="mod-vote-header"
      :aria-expanded="expanded"
      @click="expanded = !expanded"
    >
      <span class="mod-vote-header__left">
        <Lock v-if="isLocked" :size="13.5" :stroke-width="1.9" class="mod-vote-icon is-locked" aria-hidden="true" />
        <Users v-else :size="13.5" :stroke-width="1.9" class="mod-vote-icon" aria-hidden="true" />
        <span class="mod-vote-title">模组分类建议</span>
        <span class="mod-vote-subtitle">
          <template v-if="isLocked">已由管理员锁定分类</template>
          <template v-else>
            满 <em class="type-display">{{ threshold }}</em> 票生效 · 累计 <em class="type-display">{{ totalVotes }}</em> 票
          </template>
        </span>
      </span>
      <span class="mod-vote-header__right">
        <span v-if="!isLocked && mySavedVotes.length > 0" class="mod-vote-mine-text">
          已投 {{ mySavedVotes.length }} 项
        </span>
        <ChevronUp v-if="expanded" :size="14" :stroke-width="1.8" aria-hidden="true" />
        <ChevronDown v-else :size="14" :stroke-width="1.8" aria-hidden="true" />
      </span>
    </button>

    <div v-if="expanded" class="mod-vote-body">
      <p v-if="isLocked" class="mod-vote-locked-notice" role="status">
        管理员已校准并锁定此模组的中文分类，社区投票已冻结，以下票数仅供参考。
      </p>

      <div class="mod-vote-grid">
        <button
          v-for="cat in categories"
          :key="cat.id"
          type="button"
          class="mod-vote-option"
          :class="{
            'is-selected': isSelected(cat.id),
            'is-reached': voteCountOf(cat.id) >= threshold,
          }"
          :disabled="isLocked || busy"
          :aria-pressed="isSelected(cat.id)"
          @click="toggleCategory(cat.id)"
        >
          <span class="mod-vote-option__check" aria-hidden="true">
            <Check v-if="isSelected(cat.id)" :size="10" :stroke-width="2.6" />
          </span>
          <span class="mod-vote-option__name">{{ cat.name }}</span>
          <span
            class="mod-vote-option__count type-display"
            :title="`当前 ${voteCountOf(cat.id)} 票（满 ${threshold} 票生效）`"
          >
            {{ voteCountOf(cat.id) }}
          </span>
        </button>
      </div>

      <div v-if="!isLocked" class="mod-vote-footer">
        <span class="mod-vote-hint">
          <template v-if="!loggedIn">选择 1~2 个最贴切的分类，提交时将引导登录。</template>
          <template v-else>可为同一模组选择 1~2 个分类（已选 {{ selectedIds.length }}/2）。</template>
        </span>
        <div class="mod-vote-actions">
          <n-button
            v-if="mySavedVotes.length > 0"
            size="tiny"
            text
            :disabled="busy"
            @click="handleWithdraw"
          >
            <template #icon><RotateCcw :size="12" :stroke-width="1.9" /></template>
            撤回投票
          </n-button>
          <n-button
            size="tiny"
            secondary
            :loading="busy"
            :disabled="busy || (!isChanged && loggedIn) || (selectedIds.length === 0 && mySavedVotes.length === 0)"
            @click="handleSubmit"
          >
            {{ mySavedVotes.length > 0 ? '更新建议' : '提交建议' }}
          </n-button>
        </div>
      </div>
    </div>
  </section>
</template>

<style scoped lang="scss">
.mod-vote-section {
  margin-bottom: 16px;
  padding: 10px 0 12px;
  border-top: 1px solid var(--ds-border-subtle);
  border-bottom: 1px solid var(--ds-border-subtle);
}

.mod-vote-header {
  display: flex;
  width: 100%;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 2px 0;
  border: none;
  background: transparent;
  color: var(--ds-text-primary);
  text-align: left;
  cursor: pointer;
}

.mod-vote-header__left {
  display: flex;
  min-width: 0;
  align-items: center;
  gap: 7px;
  flex-wrap: wrap;
}

.mod-vote-icon {
  color: var(--ds-text-muted);
  flex-shrink: 0;

  &.is-locked {
    color: var(--ds-warning);
  }
}

.mod-vote-title {
  font-size: 13px;
  font-weight: 600;
}

.mod-vote-subtitle {
  color: var(--ds-text-muted);
  font-size: 11.5px;

  em {
    font-style: normal;
    color: var(--ds-text-secondary);
    font-weight: 600;
  }
}

.mod-vote-header__right {
  display: inline-flex;
  flex-shrink: 0;
  align-items: center;
  gap: 8px;
  color: var(--ds-text-muted);
}

.mod-vote-mine-text {
  color: var(--ds-brand);
  font-size: 11.5px;
  font-weight: 500;
}

.mod-vote-body {
  padding-top: 10px;
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.mod-vote-locked-notice {
  margin: 0;
  padding-left: 10px;
  border-left: 2px solid var(--ds-warning);
  color: var(--ds-warning);
  font-size: 12px;
  line-height: 1.5;
}

.mod-vote-grid {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.mod-vote-option {
  display: inline-flex;
  height: 27px;
  align-items: center;
  gap: 6px;
  padding: 0 9px 0 7px;
  border: 1px solid var(--ds-border-default);
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-secondary);
  font-size: 12px;
  cursor: pointer;
  transition:
    border-color 140ms ease,
    background-color 140ms ease,
    color 140ms ease;

  &:hover:not(:disabled) {
    border-color: var(--ds-border-strong);
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }

  &.is-selected {
    border-color: var(--ds-brand);
    background: var(--ds-active-bg);
    color: var(--ds-text-primary);
    font-weight: 600;

    .mod-vote-option__check {
      border-color: var(--ds-brand);
      background: var(--ds-brand);
      color: var(--ds-brand-contrast-text);
    }
  }

  &.is-reached .mod-vote-option__count {
    color: var(--ds-success);
    font-weight: 600;
  }

  &:disabled {
    cursor: default;
    opacity: 0.7;
  }
}

.mod-vote-option__check {
  display: inline-flex;
  width: 13px;
  height: 13px;
  align-items: center;
  justify-content: center;
  border: 1px solid var(--ds-border-default);
  border-radius: 3px;
  background: transparent;
  color: transparent;
  transition: all 120ms ease;
}

.mod-vote-option__count {
  color: var(--ds-text-muted);
  font-size: 11px;
  font-variant-numeric: tabular-nums;
}

.mod-vote-footer {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 8px;
}

.mod-vote-hint {
  color: var(--ds-text-muted);
  font-size: 11.5px;
}

.mod-vote-actions {
  display: flex;
  align-items: center;
  gap: 10px;
  margin-left: auto;
}
</style>

<script setup lang="ts">
import {ArrowUpDown, ChevronDown} from '@lucide/vue'
import {computed} from 'vue'
import type {MarketCategory} from '../../../types/market'

// =============== 模组中文分类命令轨与排序控制 ===============
// 说明：沿用论坛广场的无框文字下划线分类轨设计，左侧提供中文模组分类横向切换，右侧提供结果计数与轻量排序菜单。
// 边界：连接旧版服务器（hideCategories）时仅保留排序控制，不渲染空分类行；窄屏下分类轨平滑横向滚动不挤压排序入口。

export interface ModSortOption {
  readonly label: string
  readonly value: string
}

const props = withDefaults(defineProps<{
  readonly categories: readonly MarketCategory[]
  readonly selectedCategoryId: number
  readonly sortBy: string
  readonly sortOptions: readonly ModSortOption[]
  readonly disabled?: boolean
  readonly hideCategories?: boolean
  readonly totalCount?: number
}>(), {
  disabled: false,
  hideCategories: false,
  totalCount: 0,
})

const emit = defineEmits<{
  (event: 'update:selectedCategoryId', value: number): void
  (event: 'update:sortBy', value: string): void
}>()

const selectOptions = computed(() =>
  props.sortOptions.map((item) => ({label: item.label, value: item.value})),
)

const activeSortLabel = computed(() =>
  props.sortOptions.find((item) => item.value === props.sortBy)?.label || '排序',
)

function selectCategory(id: number): void {
  if (props.disabled || props.selectedCategoryId === id) return
  emit('update:selectedCategoryId', id)
}

function handleSortChange(value: string): void {
  if (props.disabled || !value) return
  emit('update:sortBy', value)
}
</script>

<template>
  <!-- ~ 模组分类文字轨与排序栏 -->
  <!-- * 说明：采用去胶囊化的纯文字底线页签与右侧轻排序触发器，保持深空画布通透感 -->
  <!-- * 交互：点击分类即时筛选；点击右侧排序按钮弹出排序选项 -->
  <!-- * 依赖：依赖父级传入的 modCategories、selectedModCategoryId 与排序选项 -->
  <!-- * 边界：旧版服务器降级或手动来源时隐藏分类项并禁用切换 -->
  <div class="mod-filter-rail" role="region" aria-label="模组分类与排序">
    <nav
      v-if="!hideCategories && categories.length > 0"
      class="mod-category-tabs"
      role="tablist"
      aria-label="模组分类"
    >
      <button
        type="button"
        role="tab"
        class="mod-cat-tab"
        :class="{'is-active': selectedCategoryId === 0}"
        :aria-selected="selectedCategoryId === 0"
        :disabled="disabled"
        @click="selectCategory(0)"
      >
        <span>全部</span>
      </button>
      <button
        v-for="cat in categories"
        :key="cat.id"
        type="button"
        role="tab"
        class="mod-cat-tab"
        :class="{'is-active': selectedCategoryId === cat.id}"
        :aria-selected="selectedCategoryId === cat.id"
        :disabled="disabled"
        @click="selectCategory(cat.id)"
      >
        <span>{{ cat.name }}</span>
      </button>
    </nav>

    <div class="mod-filter-rail__right">
      <span v-if="totalCount > 0" class="mod-filter-rail__count">
        共 <em class="type-display">{{ totalCount.toLocaleString('zh-CN') }}</em> 项
      </span>
      <span v-if="totalCount > 0" class="mod-filter-rail__divider" aria-hidden="true" />
      <n-popselect
        :value="sortBy"
        :options="selectOptions"
        :disabled="disabled"
        trigger="click"
        @update:value="handleSortChange"
      >
        <button
          type="button"
          class="mod-sort-trigger"
          :disabled="disabled"
          aria-label="切换排序方式"
        >
          <ArrowUpDown :size="13" :stroke-width="1.85" aria-hidden="true" />
          <span>{{ activeSortLabel }}</span>
          <ChevronDown :size="12" :stroke-width="1.85" class="mod-sort-trigger__caret" aria-hidden="true" />
        </button>
      </n-popselect>
    </div>
  </div>
</template>

<style scoped lang="scss">
.mod-filter-rail {
  display: flex;
  min-height: 38px;
  align-items: stretch;
  justify-content: space-between;
  gap: 16px;
  margin-bottom: 14px;
  border-bottom: 1px solid var(--ds-border-subtle);
}

.mod-category-tabs {
  display: flex;
  min-width: 0;
  flex: 1 1 auto;
  align-items: stretch;
  gap: 18px;
  overflow-x: auto;
  scrollbar-width: none;

  &::-webkit-scrollbar {
    display: none;
  }
}

.mod-cat-tab {
  position: relative;
  display: inline-flex;
  min-height: 38px;
  flex-shrink: 0;
  align-items: center;
  padding: 0 2px;
  border: none;
  background: transparent;
  color: var(--ds-text-muted);
  font: inherit;
  font-size: 13px;
  font-weight: 500;
  line-height: 1;
  white-space: nowrap;
  cursor: pointer;
  transition: color 140ms ease;

  &:hover:not(:disabled) {
    color: var(--ds-text-primary);
  }

  &.is-active {
    color: var(--ds-text-primary);
    font-weight: 600;

    &::after {
      content: '';
      position: absolute;
      left: 0;
      right: 0;
      bottom: 0;
      height: 2px;
      border-radius: 1px;
      background: var(--ds-brand);
    }
  }

  &:disabled {
    cursor: not-allowed;
    opacity: 0.45;
  }

  &:focus-visible {
    outline: 1.5px solid var(--ds-focus-ring);
    outline-offset: -3px;
    border-radius: 3px;
  }
}

.mod-filter-rail__right {
  display: flex;
  flex-shrink: 0;
  align-items: center;
  gap: 10px;
  margin-left: auto;
}

.mod-filter-rail__count {
  color: var(--ds-text-muted);
  font-size: 12px;
  white-space: nowrap;

  em {
    font-style: normal;
    color: var(--ds-text-secondary);
    font-weight: 600;
  }
}

.mod-filter-rail__divider {
  width: 1px;
  height: 13px;
  background: var(--ds-border-default);
}

.mod-sort-trigger {
  display: inline-flex;
  height: 28px;
  align-items: center;
  gap: 5px;
  padding: 0 8px;
  border: 1px solid transparent;
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-secondary);
  font: inherit;
  font-size: 12.5px;
  font-weight: 500;
  white-space: nowrap;
  cursor: pointer;
  transition:
    color 140ms ease,
    background-color 140ms ease;

  &:hover:not(:disabled) {
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }

  &:disabled {
    cursor: not-allowed;
    opacity: 0.45;
  }

  &:focus-visible {
    outline: 1.5px solid var(--ds-focus-ring);
    outline-offset: 1px;
  }
}

.mod-sort-trigger__caret {
  opacity: 0.7;
}

@media (max-width: 720px) {
  .mod-filter-rail__count,
  .mod-filter-rail__divider {
    display: none;
  }
}
</style>

<script setup lang="ts">
import {Plus} from '@lucide/vue'

// =============== 两层逻辑导轨列表 ===============
// 说明：块间为「且」逻辑，块内为「或」逻辑；使用左侧 2px 细导轨替代厚重嵌套边框卡片，大幅降低视觉噪音。
// 边界：只负责结构排布与增行事件派发，单行编辑交由调用方默认插槽渲染。
const props = withDefaults(defineProps<{
  rows: readonly number[]
  disabled: boolean
  atLimit: boolean
  addAndLabel?: string
  hideAddAnd?: boolean
}>(), {
  addAndLabel: '添加条件',
  hideAddAnd: false,
})

const emit = defineEmits<{
  (event: 'add-and'): void
  (event: 'add-or', row: number): void
}>()
</script>

<template>
  <!-- ~ 逻辑导轨规则列表 -->
  <!-- * 说明：每条「且」块以左侧细轨归组，块内悬停或底部微按钮可追加「或」备选条件 -->
  <!-- * 交互：点击块内「+ 或」追加备选规则，底部插槽或按钮追加新的「且」块 -->
  <!-- * 依赖：rows 维度数组、禁用与上限状态 -->
  <!-- * 边界：不持有草稿状态，只派发 add-and / add-or 索引事件 -->
  <div class="logic-rows">
    <template v-for="(size, row) in props.rows" :key="row">
      <div v-if="row > 0" class="and-divider" aria-hidden="true">
        <span>且</span>
      </div>
      <div class="logic-rail-group" :class="{'has-or': size > 1}">
        <template v-for="entry in size" :key="entry">
          <div v-if="entry > 1" class="or-divider" aria-hidden="true">
            <span>或</span>
          </div>
          <slot :row="row" :column="entry - 1" />
        </template>
        <div class="rail-footer">
          <button
            type="button"
            class="or-add-btn"
            :disabled="props.disabled || props.atLimit"
            title="向当前条件块追加一条「或」备选条件（满足其一即可）"
            @click="emit('add-or', row)"
          >
            <Plus :size="10" />
            <span>或条件</span>
          </button>
        </div>
      </div>
    </template>

    <div v-if="!props.hideAddAnd" class="and-action-bar">
      <button
        type="button"
        class="and-add-btn"
        :disabled="props.disabled || props.atLimit"
        @click="emit('add-and')"
      >
        <Plus :size="12" />
        <span>{{ props.addAndLabel }}</span>
      </button>
      <slot name="actions" />
    </div>
  </div>
</template>

<style scoped lang="scss">
.logic-rows {
  display: flex;
  flex-direction: column;
  gap: 5px;
  min-width: 0;
}

.logic-rail-group {
  display: flex;
  flex-direction: column;
  gap: 5px;
  min-width: 0;
  padding: 2px 0 1px 8px;
  border-left: 2px solid color-mix(in srgb, var(--ds-brand) 44%, var(--ds-border-default));
  opacity: 1;
  transform: translateY(0);
  transition:
    border-color 140ms ease,
    opacity 180ms cubic-bezier(0.23, 1, 0.32, 1),
    transform 180ms cubic-bezier(0.23, 1, 0.32, 1);

  @starting-style {
    opacity: 0;
    transform: translateY(-4px);
  }
}

@media (hover: hover) and (pointer: fine) {
  .logic-rail-group:hover {
    border-left-color: var(--ds-brand);
  }
}

.and-divider {
  display: flex;
  align-items: center;
  gap: 6px;
  margin: 1px 0;

  &::before,
  &::after {
    content: '';
    flex: 1;
    height: 1px;
    background: var(--ds-border-subtle);
  }

  &::before {
    flex: 0 0 10px;
  }

  span {
    color: var(--ds-text-muted);
    font-size: 10px;
    font-weight: 600;
    line-height: 1;
  }
}

.or-divider {
  display: flex;
  align-items: center;
  gap: 6px;

  &::after {
    content: '';
    flex: 1;
    height: 1px;
    border-top: 1px dashed var(--ds-border-subtle);
  }

  span {
    color: var(--ds-text-muted);
    font-size: 9.5px;
  }
}

.rail-footer {
  display: flex;
  justify-content: flex-end;
  margin-top: -1px;
}

.or-add-btn {
  display: inline-flex;
  align-items: center;
  gap: 2px;
  padding: 0 4px;
  border: 0;
  border-radius: 2px;
  background: transparent;
  color: var(--ds-text-muted);
  font-size: 10px;
  line-height: 1.5;
  cursor: pointer;
  opacity: 0.68;
  transition: opacity 120ms ease, color 120ms ease, background-color 120ms ease;

  .logic-rail-group:hover &,
  &:focus-visible {
    opacity: 1;
  }

  &:hover:not(:disabled) {
    background: var(--ds-hover-bg);
    color: var(--ds-brand);
  }

  &:disabled {
    opacity: 0.32;
    cursor: not-allowed;
  }
}

.and-action-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 6px;
  padding-top: 3px;
}

.and-add-btn {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 24px;
  padding: 0 8px;
  border: 1px dashed var(--ds-border-default);
  border-radius: 3px;
  background: transparent;
  color: var(--ds-text-secondary);
  font-size: 11px;
  cursor: pointer;
  transition:
    transform 130ms cubic-bezier(0.23, 1, 0.32, 1),
    border-color 140ms ease,
    color 140ms ease,
    background-color 140ms ease;

  &:active:not(:disabled) {
    transform: scale(0.96);
  }

  &:disabled {
    color: var(--ds-text-disabled);
    cursor: not-allowed;
  }
}

@media (hover: hover) and (pointer: fine) {
  .and-add-btn:hover:not(:disabled) {
    border-style: solid;
    border-color: var(--ds-border-strong);
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }
}

.ds-page-animations-off .logic-rail-group,
.ds-page-animations-off .and-add-btn,
.ds-page-animations-off .or-add-btn {
  transition: none;
}

@media (prefers-reduced-motion: reduce) {
  .logic-rail-group {
    transition: opacity 140ms ease, border-color 140ms ease;
    @starting-style {
      opacity: 0;
      transform: none;
    }
  }
  .and-add-btn:active:not(:disabled) {
    transform: none;
  }
}
</style>

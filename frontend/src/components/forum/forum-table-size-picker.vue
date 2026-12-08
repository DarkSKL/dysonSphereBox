<script setup lang="ts">
import {computed, ref} from 'vue'

// =============== 表格尺寸选择器（网格可视化 + 行列输入） ===============
// 说明：随工具栏表格按钮的弹出层展示，鼠标悬停网格预览尺寸，点击直接插入；也可在下方输入行列数后确认。
// 边界：网格固定 10 × 10 便于快速点选，自定义输入上限 20；本组件只负责产出行列数，插入动作由父组件执行。

const GRID_ROWS = 10
const GRID_COLS = 10
const MAX_INPUT = 20

const props = defineProps<{
  readonly disabled?: boolean
}>()

const emit = defineEmits<{
  (event: 'select', size: {rows: number; cols: number}): void
}>()

const inputRows = ref<number | null>(3)
const inputCols = ref<number | null>(3)
const hover = ref<{rows: number; cols: number} | null>(null)

const cells = Array.from({length: GRID_ROWS * GRID_COLS}, (_, index) => ({
  key: index,
  row: Math.floor(index / GRID_COLS) + 1,
  col: (index % GRID_COLS) + 1,
}))

const previewRows = computed(() => hover.value?.rows ?? normalize(inputRows.value))
const previewCols = computed(() => hover.value?.cols ?? normalize(inputCols.value))

function normalize(value: number | null): number {
  if (!value || !Number.isFinite(value)) return 1
  return Math.min(MAX_INPUT, Math.max(1, Math.trunc(value)))
}

function isActive(cell: {row: number; col: number}): boolean {
  const target = hover.value
  return Boolean(target && cell.row <= target.rows && cell.col <= target.cols)
}

function previewSize(rows: number, cols: number): void {
  hover.value = {rows, cols}
  inputRows.value = rows
  inputCols.value = cols
}

function selectSize(rows: number, cols: number): void {
  if (props.disabled) return
  hover.value = null
  inputRows.value = rows
  inputCols.value = cols
  emit('select', {rows, cols})
}

function confirmInput(): void {
  if (props.disabled) return
  hover.value = null
  emit('select', {rows: normalize(inputRows.value), cols: normalize(inputCols.value)})
}
</script>

<template>
  <div class="table-size-picker">
    <div class="picker-head">
      <span>插入表格</span>
      <span class="picker-size type-mono">{{ previewRows }} × {{ previewCols }}</span>
    </div>

    <div class="picker-grid" @mouseleave="hover = null">
      <button
        v-for="cell in cells"
        :key="cell.key"
        type="button"
        class="picker-cell"
        :class="{'is-active': isActive(cell)}"
        tabindex="-1"
        :aria-label="`${cell.row} 行 ${cell.col} 列`"
        @mouseenter="previewSize(cell.row, cell.col)"
        @click="selectSize(cell.row, cell.col)"
      />
    </div>

    <div class="picker-divider" aria-hidden="true" />

    <div class="picker-custom">
      <n-input-number
        v-model:value="inputRows"
        :min="1"
        :max="MAX_INPUT"
        :show-button="false"
        size="small"
        aria-label="行数"
        @keyup.enter="confirmInput"
      />
      <span class="picker-x" aria-hidden="true">×</span>
      <n-input-number
        v-model:value="inputCols"
        :min="1"
        :max="MAX_INPUT"
        :show-button="false"
        size="small"
        aria-label="列数"
        @keyup.enter="confirmInput"
      />
      <button type="button" class="picker-confirm" :disabled="disabled" @click="confirmInput">
        插入
      </button>
    </div>
  </div>
</template>

<style scoped lang="scss">
.table-size-picker {
  width: 100%;
  padding: 2px;
}

.picker-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 6px;
  font-size: 12px;
  color: var(--ds-text-muted);
}

.picker-size {
  color: var(--ds-text-primary);
  font-size: 12px;
}

.picker-grid {
  display: grid;
  grid-template-columns: repeat(10, 1fr);
  gap: 3px;
}

.picker-cell {
  width: 100%;
  aspect-ratio: 1;
  padding: 0;
  border: 1px solid var(--ds-border-default, rgb(0 0 0 / 0.14));
  border-radius: 2px;
  background: var(--ds-bg-panel, #f4f4f4);
  cursor: pointer;
  transition: background 0.12s ease, border-color 0.12s ease;

  &:hover,
  &.is-active {
    border-color: var(--ds-brand, #1c1c1e);
    background: var(--ds-brand, #1c1c1e);
  }
}

.picker-divider {
  height: 1px;
  margin: 10px 0;
  background: var(--ds-border-default);
}

.picker-custom {
  display: flex;
  align-items: center;
  gap: 6px;

  :deep(.n-input-number) {
    width: 54px;
  }
}

.picker-x {
  font-size: 12px;
  color: var(--ds-text-muted);
}

.picker-confirm {
  height: 28px;
  margin-left: auto;
  padding: 0 10px;
  border: 1px solid var(--ds-border-strong);
  border-radius: 4px;
  background: var(--ds-brand);
  color: var(--ds-brand-contrast-text);
  font-size: 12px;
  cursor: pointer;

  &:hover:not(:disabled) {
    background: var(--ds-brand-hover);
  }

  &:disabled {
    cursor: not-allowed;
    opacity: 0.5;
  }
}
</style>

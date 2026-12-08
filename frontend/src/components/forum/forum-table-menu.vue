<script setup lang="ts">
import {ref, watch} from 'vue'
import {Table2} from '@lucide/vue'
import type {Editor} from '@tiptap/vue-3'
import type {DocEditorMode} from './forum-editor-types'
import ForumTableSizePicker from './forum-table-size-picker.vue'

// =============== 表格菜单（插入入口 + 行列操作） ===============
// 说明：主工具栏与选区悬浮条共用同一菜单。首屏显示「插入表格」入口及其下方的表格操作按钮，
//       点击「插入表格」后切换为尺寸选择器，选择行列后由父组件执行插入。
// 边界：操作按钮仅在光标位于表格内（canEdit）时可用；非可视化模式不执行行列命令。

const props = defineProps<{
  readonly editor?: Editor | null
  readonly editorMode: DocEditorMode
  readonly disabled?: boolean
  readonly canEdit: boolean
  readonly active: boolean
}>()

const emit = defineEmits<{
  (event: 'insert', size: {rows: number; cols: number}): void
  (event: 'edit', key: TableEditKey): void
}>()

const tableEditActions = [
  {key: 'row-before', label: '上方插入行'},
  {key: 'row-after', label: '下方插入行'},
  {key: 'row-delete', label: '删除当前行'},
  {key: 'col-before', label: '左侧插入列'},
  {key: 'col-after', label: '右侧插入列'},
  {key: 'col-delete', label: '删除当前列'},
  {key: 'toggle-header', label: '切换表头行'},
  {key: 'delete', label: '删除表格'},
] as const

type TableEditKey = typeof tableEditActions[number]['key']

const step = ref<'menu' | 'picker'>('menu')

// 每次打开菜单时回到首屏，避免上次停留在尺寸选择页。
watch(() => props.active, (active) => {
  if (active) step.value = 'menu'
}, {immediate: true})

function openPicker(): void {
  if (props.disabled) return
  step.value = 'picker'
}

function chooseSize(size: {rows: number; cols: number}): void {
  if (props.disabled) return
  emit('insert', size)
}

function runEdit(key: TableEditKey): void {
  if (props.disabled || !props.canEdit) return
  const ed = props.editor
  if (!ed || props.editorMode !== 'wysiwyg') return
  switch (key) {
    case 'row-before':
      ed.chain().focus().addRowBefore().run()
      break
    case 'row-after':
      ed.chain().focus().addRowAfter().run()
      break
    case 'row-delete':
      ed.chain().focus().deleteRow().run()
      break
    case 'col-before':
      ed.chain().focus().addColumnBefore().run()
      break
    case 'col-after':
      ed.chain().focus().addColumnAfter().run()
      break
    case 'col-delete':
      ed.chain().focus().deleteColumn().run()
      break
    case 'toggle-header':
      ed.chain().focus().toggleHeaderRow().run()
      break
    case 'delete':
      ed.chain().focus().deleteTable().run()
      break
  }
  emit('edit', key)
}
</script>

<template>
  <div class="table-menu">
    <template v-if="step === 'menu'">
      <button type="button" class="table-menu-item" :disabled="disabled" @click="openPicker">
        <Table2 :size="14" :stroke-width="1.9" />
        <span>插入表格</span>
      </button>

      <div class="table-menu-divider" aria-hidden="true" />

      <div class="table-edit-grid">
        <button
          v-for="action in tableEditActions"
          :key="action.key"
          type="button"
          class="table-edit-btn"
          :disabled="disabled || !canEdit"
          @click="runEdit(action.key)"
        >
          {{ action.label }}
        </button>
      </div>
    </template>

    <ForumTableSizePicker v-else :disabled="disabled" @select="chooseSize" />
  </div>
</template>

<style scoped lang="scss">
.table-menu {
  display: flex;
  flex-direction: column;
  width: 196px;
}

.table-menu-item {
  display: flex;
  align-items: center;
  gap: 8px;
  width: 100%;
  height: 32px;
  padding: 0 8px;
  margin-bottom: 6px;
  border: none;
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-primary);
  font: inherit;
  font-size: 13px;
  text-align: left;
  cursor: pointer;

  &:hover:not(:disabled) {
    background: var(--ds-hover-bg);
  }

  &:disabled {
    opacity: 0.4;
    cursor: not-allowed;
  }
}

.table-menu-divider {
  height: 1px;
  margin: 0 0 8px;
  background: var(--ds-border-default);
}

.table-edit-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 4px;
}

.table-edit-btn {
  height: 26px;
  padding: 0 8px;
  border: 1px solid var(--ds-border-default);
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-primary);
  font: inherit;
  font-size: 12px;
  text-align: left;
  white-space: nowrap;
  cursor: pointer;

  &:hover:not(:disabled) {
    background: var(--ds-hover-bg);
  }

  &:disabled {
    opacity: 0.4;
    cursor: not-allowed;
  }
}
</style>
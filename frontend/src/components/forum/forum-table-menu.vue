<script setup lang="ts">
import type {Editor} from '@tiptap/vue-3'
import {nextTick, ref, watch} from 'vue'
import ForumTableSizePicker from './forum-table-size-picker.vue'

// =============== 表格操作菜单 ===============
// 说明：主工具栏与选区悬浮条共用菜单。光标位于表格内时显示行列操作，其余位置显示插入尺寸。
const props = defineProps<{
  readonly editor?: Editor | null
  readonly disabled?: boolean
  readonly canEdit: boolean
  readonly active: boolean
}>()

const emit = defineEmits<{
  insert: [size: {rows: number; cols: number}]
  edit: []
  dismiss: []
}>()

const tableEditActions = [
  {command: 'addRowBefore', label: '上方插入行'},
  {command: 'addRowAfter', label: '下方插入行'},
  {command: 'addColumnBefore', label: '左侧插入列'},
  {command: 'addColumnAfter', label: '右侧插入列'},
  {command: 'deleteRow', label: '删除当前行'},
  {command: 'deleteColumn', label: '删除当前列'},
] as const

const panel = ref<HTMLElement | null>(null)

watch(() => props.active, async (active) => {
  if (!active) return
  await nextTick()
  panel.value?.querySelector<HTMLElement>('input, button:not([tabindex="-1"])')?.focus()
}, {immediate: true})

// GFM 固定使用首行为表头，行列操作完成后将焦点交回文档。
function runEdit(command: typeof tableEditActions[number]['command'] | 'deleteTable'): void {
  if (props.disabled || !props.canEdit || !props.editor?.isActive('table')) return
  if (props.editor.chain().focus()[command]().run()) emit('edit')
}
</script>

<template>
  <div
    ref="panel"
    class="forum-style-options table-menu"
    role="dialog"
    :aria-label="canEdit ? '编辑表格' : '插入表格'"
    @keydown.esc.stop.prevent="emit('dismiss')"
  >
    <template v-if="canEdit">
      <p class="table-menu-title">编辑表格</p>
      <div class="grid grid-cols-2 gap-1">
        <n-button
          v-for="action in tableEditActions"
          :key="action.command"
          size="small"
          :disabled="disabled"
          @click="runEdit(action.command)"
        >
          {{ action.label }}
        </n-button>
      </div>
      <div class="table-menu-footer">
        <n-button size="small" type="error" quaternary :disabled="disabled" @click="runEdit('deleteTable')">
          删除表格
        </n-button>
      </div>
    </template>
    <ForumTableSizePicker v-else :disabled="disabled" @select="emit('insert', $event)" />
  </div>
</template>

<style scoped lang="scss">
.table-menu {
  width: 216px;
  max-height: min(350px, 75vh);
  overflow-y: auto;
  padding: 8px;
}

.table-menu-title {
  margin: 0 0 8px;
  font-size: 12px;
  font-weight: 600;
}

.table-menu-footer {
  margin-top: 6px;
  padding-top: 4px;
  border-top: 1px solid var(--ds-border-subtle);
}
</style>

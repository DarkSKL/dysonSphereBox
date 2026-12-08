<script setup lang="ts">
import {
  Bold,
  ChevronDown,
  Code,
  Code2,
  Eye,
  FileArchive,
  FileCode2,
  Film,
  Image as ImageIcon,
  Italic,
  Link2,
  List,
  ListOrdered,
  Minus,
  Package,
  Plus,
  Quote,
  Redo2,
  Strikethrough,
  Table2,
  Undo2,
} from '@lucide/vue'
import type {Editor} from '@tiptap/vue-3'
import {computed, ref, watch} from 'vue'
import ForumTableMenu from './forum-table-menu.vue'
import type {DocEditorMode} from './forum-editor-types'

// =============== 帖子发布页格式与插入工具栏（金山文档风格） ===============
// 说明：固定在顶栏下方的全宽居中单行格式条，统一承接撤销重做、标题层级下拉、行内样式、段落块结构与游戏资源插入。
// 交互：可视化模式下直接调用 TipTap 命令并实时反馈激活态；Markdown 源码模式下自动切换为语法包裹与插入命令，并显示实时预览开关。
// 边界：工具栏在宽屏展开快捷资源按钮，在中等/窄容器下平滑折叠为「+ 插入」菜单，避免工具栏折行堆叠。

const props = defineProps<{
  readonly editor: Editor | null | undefined
  readonly editorMode: DocEditorMode
  readonly showSourcePreview: boolean
  readonly disabled: boolean
  readonly imageCount: number
  readonly maxImages: number
  readonly hasVideo: boolean
  readonly hasBlueprint: boolean
  readonly hasMod: boolean
  readonly hasSave: boolean
  readonly compactInsert: boolean
}>()

const emit = defineEmits<{
  (event: 'toggle-source-preview'): void
  (event: 'open-link'): void
  (event: 'insert-images'): void
  (event: 'insert-video'): void
  (event: 'insert-blueprint'): void
  (event: 'mod-action', key: 'thunderstore' | 'file'): void
  (event: 'insert-save'): void
  (event: 'source-format', action: SourceFormatAction, payload?: SourceFormatPayload): void
}>()

export type SourceFormatPayload = {
  href?: string
  range?: {start: number; end: number}
  rows?: number
  cols?: number
}

export type SourceFormatAction =
  | 'paragraph'
  | 'h1'
  | 'h2'
  | 'h3'
  | 'h4'
  | 'bold'
  | 'italic'
  | 'strike'
  | 'code'
  | 'codeBlock'
  | 'blockquote'
  | 'bulletList'
  | 'orderedList'
  | 'hr'
  | 'link'
  | 'table'

// =============== 标题层级下拉（正文 / H1-H4） ===============
const activeHeadingLabel = computed(() => {
  if (props.editorMode !== 'wysiwyg' || !props.editor) return '标题 / 正文'
  if (props.editor.isActive('heading', {level: 1})) return '标题 1'
  if (props.editor.isActive('heading', {level: 2})) return '标题 2'
  if (props.editor.isActive('heading', {level: 3})) return '标题 3'
  if (props.editor.isActive('heading', {level: 4})) return '标题 4'
  return '正文'
})

const headingOptions = [
  {label: '正文', key: 'paragraph'},
  {label: '一级标题  H1', key: 'h1'},
  {label: '二级标题  H2', key: 'h2'},
  {label: '三级标题  H3', key: 'h3'},
  {label: '四级标题  H4', key: 'h4'},
]

const modMenuOptions = [
  {label: '从模组市场选择 / 粘贴 Thunderstore 链接', key: 'thunderstore'},
  {label: '上传模组压缩包 (.zip，最大 256 MiB)', key: 'file'},
]

const unifiedInsertOptions = computed(() => [
  {
    label: `插入图片 (${props.imageCount}/${props.maxImages})`,
    key: 'images',
    disabled: props.disabled || props.imageCount >= props.maxImages,
  },
  {
    label: props.hasVideo ? '替换 MP4 视频' : '插入 MP4 视频',
    key: 'video',
    disabled: props.disabled,
  },
  {type: 'divider', key: 'd1'},
  {
    label: props.hasBlueprint ? '替换蓝图（盒子库 / 编码 / 本地）' : '插入蓝图（盒子库 / 编码 / 本地）',
    key: 'blueprint',
    disabled: props.disabled,
  },
  {type: 'divider', key: 'd2'},
  {
    label: props.hasMod ? '替换模组：从模组市场选择' : '模组：从模组市场选择',
    key: 'mod-thunderstore',
    disabled: props.disabled,
  },
  {
    label: props.hasMod ? '替换模组：上传 .zip 压缩包' : '模组：上传 .zip 压缩包',
    key: 'mod-file',
    disabled: props.disabled,
  },
  {type: 'divider', key: 'd3'},
  {
    label: props.hasSave ? '替换存档（盒子存档 / 本地 .dsv）' : '插入存档（盒子存档 / 本地 .dsv）',
    key: 'save',
    disabled: props.disabled,
  },
])

// =============== 表格插入与编辑（弹出层） ===============
// 说明：弹出层复用 ForumTableMenu：首屏为「插入表格」入口与表格操作按钮，点击入口后切换为尺寸网格。
// 边界：光标位于表格内时操作按钮可用；源码模式仅插入 Markdown 表格，不执行行列命令。
const tableMenuOpen = ref(false)
const tableEditAvailable = ref(false)

watch(tableMenuOpen, (open) => {
  tableEditAvailable.value = open && props.editorMode === 'wysiwyg' && Boolean(props.editor?.isActive('table'))
})

function handleInsertTable(size: {rows: number; cols: number}): void {
  if (props.disabled) return
  tableMenuOpen.value = false
  if (props.editorMode === 'source') {
    emit('source-format', 'table', {rows: size.rows, cols: size.cols})
    return
  }
  props.editor?.chain().focus().insertTable({rows: size.rows, cols: size.cols, withHeaderRow: true}).run()
}

const totalAttachedKinds = computed(() => (
  props.imageCount
  + (props.hasVideo ? 1 : 0)
  + (props.hasBlueprint ? 1 : 0)
  + (props.hasMod ? 1 : 0)
  + (props.hasSave ? 1 : 0)
))

// =============== 格式命令分派 ===============
function handleSelectHeading(key: string): void {
  if (props.disabled) return
  if (props.editorMode === 'source') {
    emit('source-format', key as SourceFormatAction)
    return
  }
  const ed = props.editor
  if (!ed) return
  if (key === 'paragraph') {
    ed.chain().focus().setParagraph().run()
  } else if (key === 'h1') {
    ed.chain().focus().toggleHeading({level: 1}).run()
  } else if (key === 'h2') {
    ed.chain().focus().toggleHeading({level: 2}).run()
  } else if (key === 'h3') {
    ed.chain().focus().toggleHeading({level: 3}).run()
  } else if (key === 'h4') {
    ed.chain().focus().toggleHeading({level: 4}).run()
  }
}

function runInlineOrBlock(action: SourceFormatAction): void {
  if (props.disabled) return
  if (props.editorMode === 'source') {
    emit('source-format', action)
    return
  }
  const ed = props.editor
  if (!ed) return
  switch (action) {
    case 'bold':
      ed.chain().focus().toggleBold().run()
      break
    case 'italic':
      ed.chain().focus().toggleItalic().run()
      break
    case 'strike':
      ed.chain().focus().toggleStrike().run()
      break
    case 'code':
      ed.chain().focus().toggleCode().run()
      break
    case 'codeBlock':
      ed.chain().focus().toggleCodeBlock().run()
      break
    case 'blockquote':
      ed.chain().focus().toggleBlockquote().run()
      break
    case 'bulletList':
      ed.chain().focus().toggleBulletList().run()
      break
    case 'orderedList':
      ed.chain().focus().toggleOrderedList().run()
      break
    case 'hr':
      ed.chain().focus().setHorizontalRule().run()
      break
    case 'link':
      emit('open-link')
      break
  }
}

function isMarkActive(name: string): boolean {
  return props.editorMode === 'wysiwyg' && Boolean(props.editor?.isActive(name))
}

function handleUnifiedInsert(key: string): void {
  if (key === 'images') emit('insert-images')
  else if (key === 'video') emit('insert-video')
  else if (key === 'blueprint') emit('insert-blueprint')
  else if (key === 'mod-thunderstore') emit('mod-action', 'thunderstore')
  else if (key === 'mod-file') emit('mod-action', 'file')
  else if (key === 'save') emit('insert-save')
}
</script>

<template>
  <!-- ~ 金山文档风固定格式与插入工具条 -->
  <!-- * 说明：全宽居中单行排布，包含历史操作、正文/标题层级下拉、文本格式、块结构以及帖子资源插入入口 -->
  <!-- * 交互：点击即时作用于光标选区；Markdown 源码模式下切换为语法插入并显示实时预览开关 -->
  <!-- * 边界：disabled 态禁止所有编辑操作；窄容器中资源项自动收拢进「+ 插入」菜单不折行 -->
  <div class="doc-toolbar" :class="{'is-disabled': disabled}" role="toolbar" aria-label="文档格式工具栏">
    <div class="toolbar-rail">
      <!-- 历史操作（仅可视化模式可用） -->
      <div v-if="editorMode === 'wysiwyg'" class="tool-group">
        <button
          type="button"
          class="icon-btn"
          title="撤销 (Ctrl+Z)"
          aria-label="撤销"
          :disabled="disabled || !editor?.can().undo()"
          @click="editor?.chain().focus().undo().run()"
        >
          <Undo2 :size="15" :stroke-width="1.85" />
        </button>
        <button
          type="button"
          class="icon-btn"
          title="重做 (Ctrl+Y)"
          aria-label="重做"
          :disabled="disabled || !editor?.can().redo()"
          @click="editor?.chain().focus().redo().run()"
        >
          <Redo2 :size="15" :stroke-width="1.85" />
        </button>
      </div>

      <span v-if="editorMode === 'wysiwyg'" class="tool-sep" aria-hidden="true" />

      <!-- 正文与 H1-H4 标题下拉 -->
      <div class="tool-group">
        <n-dropdown trigger="click" :options="headingOptions" @select="handleSelectHeading">
          <button
            type="button"
            class="heading-trigger"
            title="段落与标题层级"
            aria-label="切换段落或标题层级"
            :disabled="disabled"
          >
            <span>{{ activeHeadingLabel }}</span>
            <ChevronDown :size="13" :stroke-width="2" />
          </button>
        </n-dropdown>
      </div>

      <span class="tool-sep" aria-hidden="true" />

      <!-- 行内样式 -->
      <div class="tool-group">
        <button
          type="button"
          class="icon-btn"
          :class="{'is-active': isMarkActive('bold')}"
          title="加粗 (Ctrl+B)"
          aria-label="加粗"
          :disabled="disabled"
          @click="runInlineOrBlock('bold')"
        >
          <Bold :size="15" :stroke-width="2.1" />
        </button>
        <button
          type="button"
          class="icon-btn"
          :class="{'is-active': isMarkActive('italic')}"
          title="斜体 (Ctrl+I)"
          aria-label="斜体"
          :disabled="disabled"
          @click="runInlineOrBlock('italic')"
        >
          <Italic :size="15" :stroke-width="1.95" />
        </button>
        <button
          type="button"
          class="icon-btn"
          :class="{'is-active': isMarkActive('strike')}"
          title="删除线"
          aria-label="删除线"
          :disabled="disabled"
          @click="runInlineOrBlock('strike')"
        >
          <Strikethrough :size="15" :stroke-width="1.9" />
        </button>
        <button
          type="button"
          class="icon-btn"
          :class="{'is-active': isMarkActive('code')}"
          title="行内代码"
          aria-label="行内代码"
          :disabled="disabled"
          @click="runInlineOrBlock('code')"
        >
          <Code :size="15" :stroke-width="1.9" />
        </button>
      </div>

      <span class="tool-sep" aria-hidden="true" />

      <!-- 列表、引用、代码块、表格、链接、分割线 -->
      <div class="tool-group">
        <button
          type="button"
          class="icon-btn"
          :class="{'is-active': isMarkActive('bulletList')}"
          title="无序列表"
          aria-label="无序列表"
          :disabled="disabled"
          @click="runInlineOrBlock('bulletList')"
        >
          <List :size="15" :stroke-width="1.9" />
        </button>
        <button
          type="button"
          class="icon-btn"
          :class="{'is-active': isMarkActive('orderedList')}"
          title="有序列表"
          aria-label="有序列表"
          :disabled="disabled"
          @click="runInlineOrBlock('orderedList')"
        >
          <ListOrdered :size="15" :stroke-width="1.9" />
        </button>
        <button
          type="button"
          class="icon-btn"
          :class="{'is-active': isMarkActive('blockquote')}"
          title="引用块"
          aria-label="引用块"
          :disabled="disabled"
          @click="runInlineOrBlock('blockquote')"
        >
          <Quote :size="15" :stroke-width="1.9" />
        </button>
        <button
          type="button"
          class="icon-btn"
          :class="{'is-active': isMarkActive('codeBlock')}"
          title="代码块"
          aria-label="代码块"
          :disabled="disabled"
          @click="runInlineOrBlock('codeBlock')"
        >
          <Code2 :size="15" :stroke-width="1.9" />
        </button>
        <n-popover
          v-model:show="tableMenuOpen"
          trigger="click"
          placement="bottom-start"
          :disabled="disabled"
          :show-arrow="false"
        >
          <template #trigger>
            <button
              type="button"
              class="icon-btn"
              :class="{'is-active': isMarkActive('table')}"
              title="插入表格"
              aria-label="插入表格"
              :disabled="disabled"
            >
              <Table2 :size="15" :stroke-width="1.9" />
            </button>
          </template>

          <ForumTableMenu
            :editor="editor"
            :editor-mode="editorMode"
            :disabled="disabled"
            :can-edit="tableEditAvailable"
            :active="tableMenuOpen"
            @insert="handleInsertTable"
            @edit="tableMenuOpen = false"
          />
        </n-popover>
        <button
          type="button"
          class="icon-btn"
          :class="{'is-active': isMarkActive('link')}"
          title="插入链接"
          aria-label="插入链接"
          :disabled="disabled"
          @click="runInlineOrBlock('link')"
        >
          <Link2 :size="15" :stroke-width="1.9" />
        </button>
        <button
          type="button"
          class="icon-btn"
          title="分割线"
          aria-label="插入分割线"
          :disabled="disabled"
          @click="runInlineOrBlock('hr')"
        >
          <Minus :size="15" :stroke-width="1.9" />
        </button>
      </div>

      <span class="tool-sep" aria-hidden="true" />

      <!-- 资源插入组：宽屏直接展示快捷入口，窄容器收拢为「+ 插入」菜单 -->
      <div class="tool-group is-insert">
        <n-dropdown v-if="compactInsert" trigger="click" :options="unifiedInsertOptions" @select="handleUnifiedInsert">
          <button type="button" class="insert-primary-btn" :disabled="disabled">
            <Plus :size="14" :stroke-width="2.2" />
            <span>插入</span>
            <span v-if="totalAttachedKinds > 0" class="insert-badge type-mono">{{ totalAttachedKinds }}</span>
          </button>
        </n-dropdown>

        <template v-else>
          <button
            type="button"
            class="insert-chip"
            :class="{'is-bound': imageCount > 0}"
            :disabled="disabled || imageCount >= maxImages"
            title="插入本地图片（最多 8 张）"
            @click="emit('insert-images')"
          >
            <ImageIcon :size="14" :stroke-width="1.85" />
            <span>图片</span>
            <span class="chip-count type-mono">{{ imageCount }}/{{ maxImages }}</span>
          </button>

          <button
            type="button"
            class="insert-chip"
            :class="{'is-bound': hasVideo}"
            :disabled="disabled"
            title="插入或替换 MP4 视频"
            @click="emit('insert-video')"
          >
            <Film :size="14" :stroke-width="1.85" />
            <span>{{ hasVideo ? '换视频' : '视频' }}</span>
          </button>

          <button
            type="button"
            class="insert-chip"
            :class="{'is-bound': hasBlueprint}"
            :disabled="disabled"
            title="从盒子蓝图库选择、粘贴编码或上传本地蓝图"
            @click="emit('insert-blueprint')"
          >
            <FileCode2 :size="14" :stroke-width="1.85" />
            <span>{{ hasBlueprint ? '换蓝图' : '蓝图' }}</span>
          </button>

          <n-dropdown trigger="click" :options="modMenuOptions" @select="(key) => emit('mod-action', key)">
            <button
              type="button"
              class="insert-chip"
              :class="{'is-bound': hasMod}"
              :disabled="disabled"
              title="引用 Thunderstore 模组或上传压缩包"
            >
              <Package :size="14" :stroke-width="1.85" />
              <span>{{ hasMod ? '换模组' : '模组' }}</span>
              <ChevronDown :size="11" :stroke-width="2" />
            </button>
          </n-dropdown>

          <button
            type="button"
            class="insert-chip"
            :class="{'is-bound': hasSave}"
            :disabled="disabled"
            title="从盒子存档库或本地选择戴森球主存档 (.dsv)"
            @click="emit('insert-save')"
          >
            <FileArchive :size="14" :stroke-width="1.85" />
            <span>{{ hasSave ? '换存档' : '存档' }}</span>
          </button>
        </template>
      </div>

      <!-- Markdown 源码分栏预览开关 -->
      <template v-if="editorMode === 'source'">
        <span class="tool-sep" aria-hidden="true" />
        <button
          type="button"
          class="preview-toggle-btn"
          :class="{'is-active': showSourcePreview}"
          title="开启或关闭右侧实时渲染预览"
          @click="emit('toggle-source-preview')"
        >
          <Eye :size="14" :stroke-width="1.85" />
          <span>分屏预览</span>
        </button>
      </template>
    </div>
  </div>
</template>

<style scoped lang="scss">
.doc-toolbar {
  flex-shrink: 0;
  border-bottom: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-panel-elevated);
  padding: 0 16px;
  overflow-x: auto;
  scrollbar-width: none;

  &::-webkit-scrollbar {
    display: none;
  }

  &.is-disabled {
    opacity: 0.65;
  }
}

.toolbar-rail {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 4px;
  min-height: 40px;
  width: max-content;
  min-width: 100%;
  margin: 0 auto;
}

.tool-group {
  display: inline-flex;
  align-items: center;
  gap: 2px;
  flex-shrink: 0;
}

.tool-sep {
  width: 1px;
  height: 16px;
  margin: 0 6px;
  background: var(--ds-border-default);
  flex-shrink: 0;
}

.icon-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 28px;
  height: 28px;
  padding: 0;
  border: 1px solid transparent;
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-secondary);
  cursor: pointer;
  transition: background-color 140ms ease, color 140ms ease, border-color 140ms ease;

  &:hover:not(:disabled) {
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }

  &.is-active {
    background: var(--ds-active-bg);
    color: var(--ds-brand);
  }

  &:disabled {
    opacity: 0.34;
    cursor: not-allowed;
  }
}

.heading-trigger {
  display: inline-flex;
  align-items: center;
  justify-content: space-between;
  gap: 6px;
  height: 28px;
  min-width: 82px;
  padding: 0 9px;
  border: 1px solid transparent;
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-primary);
  font: inherit;
  font-size: 12.5px;
  font-weight: 500;
  cursor: pointer;
  transition: background-color 140ms ease, border-color 140ms ease;

  &:hover:not(:disabled) {
    background: var(--ds-hover-bg);
    border-color: var(--ds-border-subtle);
  }

  &:disabled {
    opacity: 0.4;
    cursor: not-allowed;
  }
}

.insert-chip,
.insert-primary-btn,
.preview-toggle-btn {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 28px;
  padding: 0 9px;
  border: 1px solid transparent;
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-secondary);
  font: inherit;
  font-size: 12.5px;
  font-weight: 500;
  white-space: nowrap;
  cursor: pointer;
  transition: background-color 140ms ease, border-color 140ms ease, color 140ms ease;

  &:hover:not(:disabled) {
    background: var(--ds-hover-bg);
    border-color: var(--ds-border-subtle);
    color: var(--ds-text-primary);
  }

  &:disabled {
    opacity: 0.4;
    cursor: not-allowed;
  }
}

.insert-chip.is-bound {
  border-color: var(--ds-border-default);
  background: var(--ds-active-bg);
  color: var(--ds-text-primary);
  font-weight: 600;
}

.preview-toggle-btn.is-active {
  border-color: var(--ds-border-default);
  background: var(--ds-active-bg);
  color: var(--ds-brand);
  font-weight: 600;
}

.insert-primary-btn {
  border-color: var(--ds-border-default);
  background: var(--ds-bg-panel);
  color: var(--ds-text-primary);
  font-weight: 600;
}

.chip-count,
.insert-badge {
  font-size: 11px;
  color: var(--ds-text-muted);
}

.insert-chip.is-bound .chip-count {
  color: var(--ds-brand);
}
</style>

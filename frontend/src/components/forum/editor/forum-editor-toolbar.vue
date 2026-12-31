<script setup lang="ts">
import {
  AtSign,
  BarChart3,
  Bold,
  BookOpen,
  Camera,
  ChevronDown,
  Code,
  Code2,
  Columns2,
  Eye,
  FileArchive,
  FileCode2,
  Film,
  Globe,
  Image as ImageIcon,
  ImagePlus,
  Italic,
  Link2,
  List,
  ListOrdered,
  Minus,
  Package,
  Quote,
  Redo2,
  RotateCcw,
  Sparkles,
  Strikethrough,
  Table2,
  Trash2,
  Undo2,
} from '@lucide/vue'
import type {Editor} from '@tiptap/vue-3'
import {computed, nextTick, onActivated, onBeforeUnmount, onMounted, ref, watch} from 'vue'
import type {ForumResolvedCoverState} from '../../../types/forum'
import type {ForumEmojiItem} from '../../../utils/forum/forum-emojis'
import type {ForumTextStyle, ForumTextStyleChange} from '../../../utils/forum/forum-text-style'
import ForumEmojiPicker from './forum-emoji-picker.vue'
import ForumFontPicker from './forum-font-picker.vue'
import ForumTableSizePicker from './forum-table-size-picker.vue'
import ForumTextStylePicker from './forum-text-style-picker.vue'
import type {DocEditorMode} from '../../../types/forum-editor'

// =============== 帖子发布页格式与插入工具栏（金山文档风格） ===============
// 说明：固定在顶栏下方的全宽居中工具条，分为「文档格式排布」与「资源插入、封面与模式」两组功能带。
// 交互：实时测量容器宽度与两组控件单行总宽——单行放得下时始终保持一行居中，放不下时自动切换为两行清晰排布，所有图标始终完整可见。
// 边界：可视化模式下直接调用 TipTap 命令并实时反馈激活态；封面设置通过紧凑浮层承接预览、选图、拖入裁剪、恢复与移除。

const props = withDefaults(defineProps<{
  readonly editor: Editor | null | undefined
  readonly editorMode: DocEditorMode
  readonly showSourcePreview?: boolean
  readonly disabled: boolean
  readonly loading?: boolean
  readonly reserveDetailSpace?: boolean
  readonly imageCount: number
  readonly maxImages: number
  readonly videoCount?: number
  readonly blueprintCount?: number
  readonly modCount?: number
  readonly saveCount?: number
  readonly hasVideo?: boolean
  readonly hasBlueprint?: boolean
  readonly hasMod?: boolean
  readonly hasSave?: boolean
  readonly activeCoverUrl?: string
  readonly resolvedCoverState?: ForumResolvedCoverState | null
  readonly hasCoverPresets?: boolean
  readonly canRestoreCover?: boolean
  readonly emojiCount?: number
  readonly maxEmojis?: number
  readonly textStyle: ForumTextStyle
  readonly showMention?: boolean
  readonly showVideo?: boolean
  readonly showGameResources?: boolean
  readonly showEmbed?: boolean
  readonly showSurvey?: boolean
  readonly showCodex?: boolean
  readonly embedCount?: number
  readonly maxEmbeds?: number
  readonly surveyCount?: number
  readonly maxSurveys?: number
  readonly codexCount?: number
  readonly maxCodexRefs?: number
  readonly showCover?: boolean
  readonly showModeToggle?: boolean
}>(), {
  showSourcePreview: false,
  videoCount: undefined,
  blueprintCount: undefined,
  modCount: undefined,
  saveCount: undefined,
  hasVideo: false,
  hasBlueprint: false,
  hasMod: false,
  hasSave: false,
  resolvedCoverState: null,
  hasCoverPresets: false,
  showMention: true,
  showVideo: true,
  showGameResources: true,
  showEmbed: false,
  showSurvey: false,
  showCodex: false,
  embedCount: 0,
  maxEmbeds: 0,
  surveyCount: 0,
  maxSurveys: 0,
  codexCount: 0,
  maxCodexRefs: 0,
  showCover: true,
  showModeToggle: true,
})

const emit = defineEmits<{
  (event: 'toggle-source-preview'): void
  (event: 'open-link'): void
  (event: 'trigger-mention'): void
  (event: 'select-emoji', emoji: ForumEmojiItem): void
  (event: 'insert-images'): void
  (event: 'insert-video'): void
  (event: 'insert-blueprint'): void
  (event: 'insert-mod'): void
  (event: 'insert-save'): void
  (event: 'insert-embed'): void
  (event: 'insert-survey'): void
  (event: 'insert-codex'): void
  (event: 'pick-cover'): void
  (event: 'open-cover-presets'): void
  (event: 'drop-cover-file', file: File): void
  (event: 'restore-cover'): void
  (event: 'remove-cover'): void
  (event: 'source-format', action: SourceFormatAction, payload?: SourceFormatPayload): void
  (event: 'text-style', change: ForumTextStyleChange): void
  (event: 'toggle-editor-mode'): void
}>()

export type SourceFormatPayload = {
  href?: string
  range?: {start: number; end: number}
  tableSize?: {rows: number; cols: number}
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
  | 'columns'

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

// =============== 资源计数与封面设置浮层状态 ===============
const isUnlimitedImages = computed(() => !Number.isFinite(props.maxImages))
const resolvedVideoCount = computed(() => (
  typeof props.videoCount === 'number' ? props.videoCount : (props.hasVideo ? 1 : 0)
))
const resolvedBlueprintCount = computed(() => (
  typeof props.blueprintCount === 'number' ? props.blueprintCount : (props.hasBlueprint ? 1 : 0)
))
const resolvedModCount = computed(() => (
  typeof props.modCount === 'number' ? props.modCount : (props.hasMod ? 1 : 0)
))
const resolvedSaveCount = computed(() => (
  typeof props.saveCount === 'number' ? props.saveCount : (props.hasSave ? 1 : 0)
))

const coverPopoverOpen = ref(false)
const coverDragOver = ref(false)
const coverPreviewError = ref(false)
const hasCover = computed(() => Boolean(props.activeCoverUrl))
const isManualCover = computed(() => {
  if (!props.resolvedCoverState) return hasCover.value
  return props.resolvedCoverState.mode === 'manual-upload' || props.resolvedCoverState.mode === 'manual-preset'
})
const coverModeShortTag = computed(() => {
  if (!hasCover.value) return ''
  if (!props.resolvedCoverState) return '已设'
  switch (props.resolvedCoverState.mode) {
    case 'manual-upload':
      return '已设'
    case 'manual-preset':
      return '预设'
    default:
      return '自动'
  }
})
const coverPopTitle = computed(() => {
  if (!props.resolvedCoverState) return '帖子封面'
  switch (props.resolvedCoverState.mode) {
    case 'manual-upload':
      return '独立上传封面'
    case 'manual-preset':
      return '官方预选封面'
    case 'auto-first-image':
      return '自动取自正文首图'
    case 'auto-blueprint':
      return props.resolvedCoverState.generating ? '正在生成蓝图工程图' : '自动取自蓝图工程图'
    default:
      return '自动套用官方封面'
  }
})

watch(() => props.activeCoverUrl, () => {
  coverPreviewError.value = false
})

watch(() => props.disabled, (disabled) => {
  if (disabled && coverPopoverOpen.value) {
    coverPopoverOpen.value = false
    coverDragOver.value = false
  }
})

function handleCoverPopoverShow(next: boolean): void {
  if (props.disabled && next) return
  coverPopoverOpen.value = next
  if (!next) coverDragOver.value = false
}

function handlePickCover(): void {
  if (props.disabled) return
  coverPopoverOpen.value = false
  emit('pick-cover')
}

function handleOpenCoverPresets(): void {
  if (props.disabled) return
  coverPopoverOpen.value = false
  emit('open-cover-presets')
}

function handleRestoreCover(): void {
  if (props.disabled) return
  emit('restore-cover')
}

function handleRemoveCover(): void {
  if (props.disabled) return
  emit('remove-cover')
}

function onCoverDragOver(event: DragEvent): void {
  const transfer = event.dataTransfer
  if (!transfer?.types.includes('Files')) return
  coverDragOver.value = !props.disabled
  transfer.dropEffect = props.disabled ? 'none' : 'copy'
}

function onCoverDrop(event: DragEvent): void {
  coverDragOver.value = false
  if (props.disabled) return
  const file = event.dataTransfer?.files?.[0]
  if (!file) return
  coverPopoverOpen.value = false
  emit('drop-cover-file', file)
}

// =============== 表格插入（尺寸选择弹出层） ===============
// 说明：顶部工具栏仅保留「插入新表格」尺寸选择器；光标已在表格内时禁用入口，编辑动作交由表格自带行列控制条与悬浮操作栏承接。
const tableMenuOpen = ref(false)
const tableTrigger = ref<HTMLButtonElement | null>(null)
const isInTable = computed(() => props.editorMode === 'wysiwyg' && Boolean(props.editor?.isActive('table')))
const isInColumns = computed(() => props.editorMode === 'wysiwyg' && Boolean(props.editor?.isActive('forumColumns')))

watch(() => [props.disabled, props.editorMode, isInTable.value] as const, () => {
  if (props.disabled || isInTable.value || props.editorMode !== 'wysiwyg') {
    tableMenuOpen.value = false
  }
})

function dismissTableMenu(): void {
  tableMenuOpen.value = false
  tableTrigger.value?.focus()
}

function handleInsertTable(size: {rows: number; cols: number}): void {
  if (props.disabled || isInTable.value) return
  tableMenuOpen.value = false
  if (props.editorMode === 'source') {
    emit('source-format', 'table', {tableSize: size})
    return
  }
  props.editor?.chain().focus().insertTable({rows: size.rows, cols: size.cols, withHeaderRow: true}).run()
}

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
    case 'columns':
      ed.chain().focus().insertForumColumns().run()
      break
    case 'link':
      emit('open-link')
      break
  }
}

function isMarkActive(name: string): boolean {
  return props.editorMode === 'wysiwyg' && Boolean(props.editor?.isActive(name))
}

// =============== 自适应单行 / 两行精准测量 ===============
// 说明：按控件在单行态的真实像素宽度求和，只要容器一行放得下就坚持单行；仅当总宽超出容器可用宽度时切为两行。
// 边界：由于单行/两行模式保持一致的控件内边距与分隔线宽度，测量结果与当前是否换行无关，不会在临界宽度处反复抖动。
const toolbarRef = ref<HTMLElement | null>(null)
const formatBandRef = ref<HTMLElement | null>(null)
const actionsBandRef = ref<HTMLElement | null>(null)
const isTwoRow = ref(false)

let toolbarResizeObserver: ResizeObserver | null = null
let layoutMeasureRaf: number | null = null

function measureBandSingleRowWidth(band: HTMLElement | null): number {
  if (!band) return 0
  const gap = parseFloat(getComputedStyle(band).columnGap)
  let total = 0
  for (const [index, child] of Array.from(band.children).entries()) {
    if (!(child instanceof HTMLElement)) continue
    if (index > 0) total += gap
    const style = getComputedStyle(child)
    if (child.classList.contains('tool-sep')) {
      total += child.offsetWidth + parseFloat(style.marginLeft) + parseFloat(style.marginRight)
      continue
    }
    const items = Array.from(child.children)
    for (const [itemIndex, item] of items.entries()) {
      if (!(item instanceof HTMLElement)) continue
      if (itemIndex > 0) total += parseFloat(style.columnGap)
      total += item.offsetWidth
    }
  }
  return total
}

function updateToolbarLayout(): void {
  const host = toolbarRef.value
  if (!host || host.clientWidth <= 0) return
  if (host.parentElement?.closest('[inert]')) return
  const formatWidth = measureBandSingleRowWidth(formatBandRef.value)
  const actionsWidth = measureBandSingleRowWidth(actionsBandRef.value)
  if (formatWidth <= 0 || actionsWidth <= 0) return
  // 控件和宿主都使用布局像素，避免与缩放后的视觉宽度混用。留出少量余量吸收 offsetWidth 的取整。
  const style = getComputedStyle(host)
  const requiredSingleRowWidth = formatWidth + actionsWidth
    + 2 * parseFloat(style.getPropertyValue('--toolbar-single-padding'))
    + 2 * parseFloat(style.getPropertyValue('--toolbar-gap'))
    + 1 + 2 * parseFloat(style.getPropertyValue('--toolbar-sep-margin')) + 4
  isTwoRow.value = requiredSingleRowWidth > host.clientWidth
}

function scheduleLayoutMeasure(): void {
  if (layoutMeasureRaf !== null) window.cancelAnimationFrame(layoutMeasureRaf)
  layoutMeasureRaf = window.requestAnimationFrame(() => {
    layoutMeasureRaf = null
    updateToolbarLayout()
  })
}

watch(
  () => [
    props.editorMode,
    props.imageCount,
    isUnlimitedImages.value,
    resolvedVideoCount.value,
    resolvedBlueprintCount.value,
    resolvedModCount.value,
    resolvedSaveCount.value,
    props.showEmbed,
    props.showSurvey,
    props.showCodex,
    props.reserveDetailSpace,
    props.showMention,
    props.showVideo,
    props.showGameResources,
    props.showCover,
    props.showModeToggle,
    props.embedCount,
    props.maxEmbeds,
    props.surveyCount,
    props.maxSurveys,
    props.codexCount,
    coverModeShortTag.value,
    props.textStyle.fontFamily,
    activeHeadingLabel.value,
    props.maxImages,
  ],
  updateToolbarLayout,
  {flush: 'post'},
)

onMounted(() => {
  void nextTick(updateToolbarLayout)
  if (typeof document !== 'undefined' && document.fonts?.ready) {
    void document.fonts.ready.then(() => {
      scheduleLayoutMeasure()
    })
  }
  const host = toolbarRef.value
  if (host && typeof ResizeObserver !== 'undefined') {
    toolbarResizeObserver = new ResizeObserver(() => {
      scheduleLayoutMeasure()
    })
    toolbarResizeObserver.observe(host)
  }
})

onActivated(() => {
  scheduleLayoutMeasure()
})

onBeforeUnmount(() => {
  toolbarResizeObserver?.disconnect()
  toolbarResizeObserver = null
  if (layoutMeasureRaf !== null) {
    window.cancelAnimationFrame(layoutMeasureRaf)
    layoutMeasureRaf = null
  }
})
</script>

<template>
  <!-- ~ 金山文档风固定格式与插入工具条 -->
  <!-- * 说明：单行放得下时保持一行居中排布，容器不足时自动拆分为两行（第一行文本与段落格式，第二行资源插入、封面与编辑模式） -->
  <!-- * 交互：点击即时作用于光标选区；Markdown 源码模式下切换为语法插入并显示实时预览开关 -->
  <!-- * 边界：disabled 态禁止所有编辑操作；窄容器下保持全部图标可见不折叠隐藏、不横向裁切 -->
  <div
    ref="toolbarRef"
    class="doc-toolbar"
    :class="{
      'is-disabled': disabled && !loading,
      'is-two-row': isTwoRow,
      'is-loading': loading,
      'has-detail-slots': reserveDetailSpace,
    }"
    :inert="loading"
    role="toolbar"
    aria-label="文档格式工具栏"
  >
    <div class="toolbar-rail">
      <!-- 第一功能带：历史、标题层级、字体/字色/行内样式、段落块与行内插入 -->
      <div ref="formatBandRef" class="toolbar-band is-format" data-tour="studio-editor-toolbar-format">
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
          <ForumFontPicker
            :value="textStyle.fontFamily"
            :disabled="disabled"
            @select="emit('text-style', {fontFamily: $event})"
          />
          <ForumTextStylePicker :value="textStyle" :disabled="disabled" @select="emit('text-style', $event)" />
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

        <!-- 列表、引用、代码块、链接、提及、表情、分割线 -->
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
            :disabled="disabled || isInTable"
            :show-arrow="false"
            raw
            :z-index="2100"
          >
            <template #trigger>
              <button
                ref="tableTrigger"
                type="button"
                class="icon-btn"
                :class="{'is-active': tableMenuOpen}"
                :title="isInTable ? '当前已在表格内，请使用表格控制条与悬浮栏编辑' : '插入表格'"
                aria-label="插入表格"
                aria-haspopup="dialog"
                :aria-expanded="tableMenuOpen"
                :disabled="disabled || isInTable"
                @mousedown.prevent
              >
                <Table2 :size="15" :stroke-width="1.9" />
              </button>
            </template>

            <div
              class="forum-style-options table-insert-popover"
              role="dialog"
              aria-label="插入表格"
              @keydown.esc.stop.prevent="dismissTableMenu"
            >
              <ForumTableSizePicker :disabled="disabled" @select="handleInsertTable" />
            </div>
          </n-popover>
          <button
            type="button"
            class="icon-btn"
            :class="{'is-active': isInColumns}"
            :title="isInColumns ? '当前已在双栏排版内，暂不支持嵌套分栏' : '插入双栏排版'"
            aria-label="插入双栏排版"
            :disabled="disabled || isInColumns"
            @click="runInlineOrBlock('columns')"
          >
            <Columns2 :size="15" :stroke-width="1.9" />
          </button>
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
            v-if="showMention && editorMode === 'wysiwyg'"
            type="button"
            class="icon-btn"
            title="提及用户 (@)"
            aria-label="提及用户"
            :disabled="disabled"
            @click="emit('trigger-mention')"
          >
            <AtSign :size="15" :stroke-width="1.9" />
          </button>
          <ForumEmojiPicker
            :disabled="disabled"
            :emoji-count="emojiCount ?? 0"
            :max-emojis="maxEmojis ?? 0"
            placement="bottom-start"
            @select="emit('select-emoji', $event)"
          />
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
      </div>

      <span v-if="!isTwoRow" class="tool-sep is-band-sep" aria-hidden="true" />

      <!-- 第二功能带：游戏资源插入、帖子封面设置与编辑模式切换 -->
      <div ref="actionsBandRef" class="toolbar-band is-actions" data-tour="studio-editor-toolbar-actions">
        <div class="tool-group is-insert">
          <button
            type="button"
            class="insert-chip"
            :class="{'is-bound': imageCount > 0}"
            :disabled="disabled || (!isUnlimitedImages && imageCount >= maxImages)"
            :title="isUnlimitedImages ? '插入本地图片（可添加多张，支持拖入或粘贴）' : `插入本地图片（最多 ${maxImages} 张，支持拖入或粘贴）`"
            @click="emit('insert-images')"
          >
            <ImageIcon :size="14" :stroke-width="1.85" />
            <span>图片</span>
            <span
              v-if="reserveDetailSpace || !isUnlimitedImages || imageCount > 0"
              class="chip-count type-mono"
              :class="{'is-empty': isUnlimitedImages && !imageCount, 'is-ratio': !isUnlimitedImages}"
            >
              {{ isUnlimitedImages ? imageCount : `${imageCount}/${maxImages}` }}
            </span>
          </button>

          <button
            v-if="showVideo"
            type="button"
            class="insert-chip"
            :class="{'is-bound': resolvedVideoCount > 0}"
            :disabled="disabled"
            title="插入本地 MP4 视频（支持追加多个）"
            @click="emit('insert-video')"
          >
            <Film :size="14" :stroke-width="1.85" />
            <span>视频</span>
            <span v-if="reserveDetailSpace || resolvedVideoCount > 0" class="chip-count type-mono" :class="{'is-empty': !resolvedVideoCount}">{{ resolvedVideoCount }}</span>
          </button>

          <template v-if="showGameResources">
            <button
              type="button"
              class="insert-chip"
              :class="{'is-bound': resolvedBlueprintCount > 0}"
              :disabled="disabled"
              title="从盒子蓝图库选择、粘贴编码或上传本地蓝图（支持追加多份）"
              @click="emit('insert-blueprint')"
            >
              <FileCode2 :size="14" :stroke-width="1.85" />
              <span>蓝图</span>
              <span v-if="reserveDetailSpace || resolvedBlueprintCount > 0" class="chip-count type-mono" :class="{'is-empty': !resolvedBlueprintCount}">{{ resolvedBlueprintCount }}</span>
            </button>

            <button
              type="button"
              class="insert-chip"
              :class="{'is-bound': resolvedModCount > 0}"
              :disabled="disabled"
              title="从模组市场选择、粘贴 Thunderstore 链接或上传本地 .zip（支持追加多个）"
              @click="emit('insert-mod')"
            >
              <Package :size="14" :stroke-width="1.85" />
              <span>模组</span>
              <span v-if="reserveDetailSpace || resolvedModCount > 0" class="chip-count type-mono" :class="{'is-empty': !resolvedModCount}">{{ resolvedModCount }}</span>
            </button>

            <button
              type="button"
              class="insert-chip"
              :class="{'is-bound': resolvedSaveCount > 0}"
              :disabled="disabled"
              title="从盒子存档库或本地选择戴森球主存档 .dsv（支持追加多份）"
              @click="emit('insert-save')"
            >
              <FileArchive :size="14" :stroke-width="1.85" />
              <span>存档</span>
              <span v-if="reserveDetailSpace || resolvedSaveCount > 0" class="chip-count type-mono" :class="{'is-empty': !resolvedSaveCount}">{{ resolvedSaveCount }}</span>
            </button>
          </template>

          <button
            v-if="showEmbed"
            type="button"
            class="insert-chip"
            :class="{'is-bound': embedCount > 0}"
            :disabled="disabled || (maxEmbeds > 0 && embedCount >= maxEmbeds)"
            :title="maxEmbeds > 0 ? `插入公网 HTTPS 内联页面（最多 ${maxEmbeds} 个）` : '插入公网 HTTPS 内联页面'"
            @click="emit('insert-embed')"
          >
            <Globe :size="14" :stroke-width="1.85" />
            <span>网页</span>
            <span
              v-if="reserveDetailSpace || embedCount > 0"
              class="chip-count type-mono"
              :class="{'is-empty': !embedCount, 'is-ratio': maxEmbeds > 0}"
            >{{ maxEmbeds > 0 ? `${embedCount}/${maxEmbeds}` : embedCount }}</span>
          </button>

          <button
            v-if="showSurvey"
            type="button"
            class="insert-chip"
            :class="{'is-bound': surveyCount > 0}"
            :disabled="disabled || (maxSurveys > 0 && surveyCount >= maxSurveys)"
            :title="maxSurveys > 0 ? `插入互动数据统计收集表（最多 ${maxSurveys} 份）` : '插入互动数据统计收集表'"
            @click="emit('insert-survey')"
          >
            <BarChart3 :size="14" :stroke-width="1.85" />
            <span>收集表</span>
            <span
              v-if="reserveDetailSpace || surveyCount > 0"
              class="chip-count type-mono"
              :class="{'is-empty': !surveyCount, 'is-ratio': maxSurveys > 0}"
            >{{ maxSurveys > 0 ? `${surveyCount}/${maxSurveys}` : surveyCount }}</span>
          </button>

          <button
            v-if="showCodex"
            type="button"
            class="insert-chip"
            :class="{'is-bound': codexCount > 0}"
            :disabled="disabled || (maxCodexRefs > 0 && codexCount >= maxCodexRefs)"
            :title="maxCodexRefs > 0 ? `搜索插入 6 类戴森球游戏图鉴（已用 ${codexCount}/${maxCodexRefs}）` : '搜索插入戴森球游戏图鉴'"
            @click="emit('insert-codex')"
          >
            <BookOpen :size="14" :stroke-width="1.85" />
            <span>图鉴</span>
            <span v-if="reserveDetailSpace || codexCount > 0" class="chip-count type-mono" :class="{'is-empty': !codexCount}">{{ codexCount }}</span>
          </button>
        </div>

        <!-- 帖子封面设置 -->
        <template v-if="showCover">
          <span class="tool-sep" aria-hidden="true" />
          <div class="tool-group is-cover">
          <n-popover
            :show="coverPopoverOpen"
            trigger="click"
            placement="bottom-end"
            :disabled="disabled"
            :show-arrow="false"
            :raw="true"
            :z-index="2100"
            @update:show="handleCoverPopoverShow"
          >
            <template #trigger>
              <button
                type="button"
                class="cover-trigger-btn"
                :class="{
                  'is-bound': isManualCover,
                  'is-open': coverPopoverOpen,
                }"
                :disabled="disabled"
                :title="isManualCover ? '查看、更换或恢复自动封面' : '上传自定义封面或选择官方预选封面'"
                :aria-label="isManualCover ? '封面设置，已手动设置封面' : '封面设置'"
              >
                <ImagePlus :size="14" :stroke-width="1.85" class="cover-trigger-icon" />
                <span>封面</span>
                <span v-if="reserveDetailSpace || coverModeShortTag" class="cover-state-tag">{{ coverModeShortTag }}</span>
              </button>
            </template>

            <div class="cover-popover" role="dialog" aria-label="帖子封面设置">
              <div class="cover-pop-head">
                <span class="cover-pop-title">{{ coverPopTitle }}</span>
                <span class="cover-pop-ratio type-mono">16:9</span>
              </div>

              <div class="cover-pop-body">
                <div
                  v-if="hasCover"
                  class="cover-pop-preview"
                  :class="{'is-over': coverDragOver}"
                  @dragover.prevent.stop="onCoverDragOver"
                  @dragleave="coverDragOver = false"
                  @drop.prevent.stop="onCoverDrop"
                >
                  <img
                    v-if="!coverPreviewError"
                    :src="activeCoverUrl"
                    alt="帖子封面预览"
                    draggable="false"
                    @error="coverPreviewError = true"
                  />
                  <div v-else class="cover-pop-fallback">封面预览加载失败，可重新选择或恢复</div>
                  <div class="cover-pop-actions">
                    <button
                      type="button"
                      class="cover-pop-btn"
                      :disabled="disabled"
                      @click="handlePickCover"
                    >
                      <Camera :size="12" />
                      <span>上传裁剪</span>
                    </button>
                    <button
                      v-if="hasCoverPresets"
                      type="button"
                      class="cover-pop-btn"
                      :disabled="disabled"
                      @click="handleOpenCoverPresets"
                    >
                      <Sparkles :size="12" />
                      <span>官方预设</span>
                    </button>
                    <button
                      v-if="canRestoreCover"
                      type="button"
                      class="cover-pop-btn"
                      :disabled="disabled"
                      @click="handleRestoreCover"
                    >
                      <RotateCcw :size="12" />
                      <span>原封面</span>
                    </button>
                    <button
                      v-if="isManualCover"
                      type="button"
                      class="cover-pop-btn is-danger"
                      :disabled="disabled"
                      @click="handleRemoveCover"
                    >
                      <Trash2 :size="12" />
                      <span>恢复自动</span>
                    </button>
                  </div>
                </div>

                <div v-else class="cover-pop-empty">
                  <button
                    type="button"
                    class="cover-pop-drop"
                    :class="{'is-over': coverDragOver}"
                    :disabled="disabled"
                    @click="handlePickCover"
                    @dragover.prevent.stop="onCoverDragOver"
                    @dragleave="coverDragOver = false"
                    @drop.prevent.stop="onCoverDrop"
                  >
                    <ImagePlus :size="18" :stroke-width="1.65" />
                    <span>{{ coverDragOver ? '松开以裁剪封面' : '点击或拖入封面图' }}</span>
                    <small>自动裁剪为 960 × 540 横版</small>
                  </button>

                  <button
                    v-if="canRestoreCover"
                    type="button"
                    class="cover-pop-restore"
                    :disabled="disabled"
                    @click="handleRestoreCover"
                  >
                    <RotateCcw :size="12" />
                    <span>已标记移除，点此恢复原封面</span>
                  </button>
                </div>
              </div>
            </div>
          </n-popover>
        </div>
        </template>

        <!-- Markdown 编辑模式与分栏预览入口 -->
        <template v-if="showModeToggle">
          <span class="tool-sep" aria-hidden="true" />
          <div class="tool-group is-mode">
            <button
              type="button"
              class="preview-toggle-btn"
              :aria-pressed="editorMode === 'source'"
              :disabled="disabled"
              @mousedown.prevent
              @click="emit('toggle-editor-mode')"
            >
              <Code2 :size="14" :stroke-width="1.85" />
              <span>{{ editorMode === 'source' ? '可视化' : 'Markdown' }}</span>
            </button>
            <button
              v-if="editorMode === 'source'"
              type="button"
              class="preview-toggle-btn"
              :class="{'is-active': showSourcePreview}"
              title="开启或关闭右侧实时渲染预览"
              @click="emit('toggle-source-preview')"
            >
              <Eye :size="14" :stroke-width="1.85" />
              <span>分屏预览</span>
            </button>
          </div>
        </template>
      </div>
    </div>
  </div>
</template>

<style scoped lang="scss">
.doc-toolbar {
  --toolbar-single-padding: 16px;
  --toolbar-gap: 4px;
  --toolbar-sep-margin: 5px;
  container: forum-editor-toolbar / inline-size;
  flex-shrink: 0;
  border-bottom: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-panel-elevated);
  padding: 0 var(--toolbar-single-padding);

  &.is-disabled {
    opacity: 0.65;
  }

  &.is-two-row {
    padding: 0;

    .toolbar-rail {
      flex-direction: column;
      align-items: stretch;
      justify-content: flex-start;
      gap: 0;
      min-height: 0;
    }

    .toolbar-band {
      width: 100%;
      flex-wrap: wrap;
      row-gap: 4px;
      gap: var(--toolbar-gap);
      min-height: 36px;
      padding: 4px 12px;

      &.is-actions {
        border-top: 1px solid var(--ds-border-subtle);
      }
    }

    .tool-group {
      max-width: 100%;
      flex-wrap: wrap;
      justify-content: center;
    }
  }
}

// 小窗口让每个按钮参与换行，避免整组移到下一行后挤占纸面高度。
@container forum-editor-toolbar (max-width: 680px) {
  .doc-toolbar.is-two-row .toolbar-band {
    padding-inline: 8px;

    .tool-group {
      display: contents;
    }

    .tool-sep {
      visibility: hidden;
      margin-inline: 0;
    }
  }
}

// 高倍率且窗口较矮时，两条工具带各自滚动，给正文保留足够的可视高度。
@container forum-post-editor (max-height: 410px) {
  @container forum-editor-toolbar (max-width: 580px) {
    .doc-toolbar.is-two-row .toolbar-band {
      flex-wrap: nowrap;
      justify-content: safe center;
      overflow-x: auto;
      overflow-y: hidden;

      .tool-group {
        display: inline-flex;
        flex-wrap: nowrap;
        max-width: none;
      }

      .tool-sep {
        visibility: visible;
        margin-inline: var(--toolbar-sep-margin);
      }
    }
  }
}

// 保留真实按钮的盒尺寸与分组位置，只替换按钮表面，加载结束时布局无需重新挂载。
.doc-toolbar.is-loading .tool-group :deep(button) {
  position: relative;
  border-color: transparent;
  background: transparent;
  color: transparent;
  opacity: 1;

  > * {
    visibility: hidden;
  }

  &::after {
    content: '';
    position: absolute;
    inset: 4px 2px;
    border: 1px solid var(--ds-border-subtle);
    border-radius: 4px;
    background: var(--ds-skel-soft);
  }
}

.toolbar-rail {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: var(--toolbar-gap);
  min-height: 40px;
  width: 100%;
  margin: 0 auto;
}

.toolbar-band {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: var(--toolbar-gap);
  flex-shrink: 0;
  box-sizing: border-box;
}

.tool-group {
  display: inline-flex;
  align-items: center;
  gap: 2px;
  flex-shrink: 0;

  > :deep(*) {
    flex-shrink: 0;
  }
}

.tool-sep {
  width: 1px;
  height: 16px;
  margin: 0 var(--toolbar-sep-margin);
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
.cover-trigger-btn,
.preview-toggle-btn {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 28px;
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

.insert-chip.is-bound,
.cover-trigger-btn.is-bound {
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

.cover-trigger-btn.is-open:not(:disabled) {
  border-color: var(--ds-border-default);
  background: var(--ds-active-bg);
  color: var(--ds-text-primary);
}

.cover-trigger-btn.is-bound .cover-trigger-icon {
  color: var(--ds-brand);
}

.chip-count,
.cover-state-tag {
  font-size: 11px;
  color: var(--ds-text-muted);
}

// 原稿返回前也保留计数和封面状态的位置，让两条工具带按同一宽度排布。
.has-detail-slots {
  .chip-count {
    min-width: 2ch;
    font-variant-numeric: tabular-nums;

    &.is-ratio {
      min-width: 5ch;
    }

    &.is-empty {
      visibility: hidden;
    }
  }

  .cover-state-tag {
    min-width: 2em;
  }
}

.insert-chip.is-bound .chip-count,
.cover-trigger-btn.is-bound .cover-state-tag {
  color: var(--ds-brand);
  font-weight: 500;
}

.cover-popover {
  width: 268px;
  border-radius: 6px;
  border: 1px solid var(--ds-border-default);
  background: var(--ds-bg-panel-elevated);
  color: var(--ds-text-primary);
  box-shadow: 0 10px 28px rgba(0, 0, 0, 0.18);
  overflow: hidden;
}

.cover-pop-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 8px 10px;
  border-bottom: 1px solid var(--ds-border-subtle);
}

.cover-pop-title {
  font-size: 12px;
  font-weight: 600;
  color: var(--ds-text-primary);
}

.cover-pop-ratio {
  font-size: 11px;
  color: var(--ds-text-muted);
}

.cover-pop-body {
  padding: 10px;
}

.cover-pop-preview {
  display: flex;
  flex-direction: column;
  border-radius: 4px;
  border: 1px solid var(--ds-border-default);
  background: var(--ds-bg-panel);
  overflow: hidden;

  &.is-over {
    border-color: var(--ds-brand);
  }

  img {
    display: block;
    width: 100%;
    aspect-ratio: 16 / 9;
    object-fit: cover;
  }
}

.cover-pop-fallback {
  display: flex;
  align-items: center;
  justify-content: center;
  width: 100%;
  aspect-ratio: 16 / 9;
  padding: 12px;
  text-align: center;
  font-size: 12px;
  color: var(--ds-text-muted);
}

.cover-pop-actions {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: 4px;
  padding: 6px 8px;
  border-top: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-panel-elevated);
}

.cover-pop-btn {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 24px;
  padding: 0 7px;
  border: none;
  border-radius: 3px;
  background: transparent;
  color: var(--ds-text-secondary);
  font: inherit;
  font-size: 11.5px;
  cursor: pointer;
  transition: background-color 140ms ease, color 140ms ease;

  &:hover:not(:disabled) {
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }

  &.is-danger:hover:not(:disabled) {
    background: var(--ds-error-bg);
    color: var(--ds-error);
  }

  &:disabled {
    opacity: 0.45;
    cursor: not-allowed;
  }
}

.cover-pop-empty {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.cover-pop-drop {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 4px;
  width: 100%;
  min-height: 92px;
  padding: 12px;
  border: 1px dashed var(--ds-border-default);
  border-radius: 4px;
  background: var(--ds-bg-panel);
  color: var(--ds-text-secondary);
  font: inherit;
  font-size: 12.5px;
  cursor: pointer;
  transition: border-color 140ms ease, background-color 140ms ease, color 140ms ease;

  > * {
    pointer-events: none;
  }

  small {
    font-size: 11px;
    color: var(--ds-text-muted);
  }

  &:hover:not(:disabled),
  &.is-over {
    border-color: var(--ds-brand);
    background: var(--ds-active-bg);
    color: var(--ds-brand);
  }

  &:disabled {
    opacity: 0.45;
    cursor: not-allowed;
  }
}

.cover-pop-restore {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 5px;
  height: 26px;
  border: none;
  border-radius: 4px;
  background: transparent;
  color: var(--ds-brand);
  font: inherit;
  font-size: 12px;
  cursor: pointer;

  &:hover:not(:disabled) {
    background: var(--ds-hover-bg);
  }

  &:disabled {
    opacity: 0.45;
    cursor: not-allowed;
  }
}

.table-insert-popover {
  width: 224px;
  padding: 10px;
}
</style>

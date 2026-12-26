<script setup lang="ts">
import {AlertCircle, Image as ImageIcon, ImagePlus, Loader2} from '@lucide/vue'
import type {JSONContent} from '@tiptap/core'
import Placeholder from '@tiptap/extension-placeholder'
import StarterKit from '@tiptap/starter-kit'
import {EditorContent, useEditor} from '@tiptap/vue-3'
import {useMessage} from 'naive-ui'
import {computed, nextTick, onActivated, onBeforeUnmount, onDeactivated, ref, watch} from 'vue'

import {claimDomFileDrop, hasDraggedFiles, retainWailsFileDrop} from '../../services/wails-file-drop'
import {countFeedbackEmojis} from '../../types/feedback'
import {
  FORUM_EMOJI_KEY_PATTERN,
  formatForumEmojiToken,
  isValidForumEmojiKey,
  type ForumEmojiItem,
} from '../../utils/forum/forum-emojis'
import {ForumEmojiNode} from '../forum/editor/extensions/forum-emoji-node'
import ForumEmojiPicker from '../forum/editor/forum-emoji-picker.vue'

// =============== 社区纯文本所见即所得表情编辑器 ===============
// 说明：复用论坛 TipTap 引擎与 ForumEmojiNode / ForumEmojiPicker，实现与论坛紧凑评论框像素级对齐的输入体验。
// 协议：编辑态直接渲染 24×24px 本地 WebP 表情原子节点，对外 v-model 始终输出纯文本 + [[emoji:<pack>:<id>]] 短码，
//       不引入加粗/标题/列表等 Markdown 富格式，100% 兼容反馈后端的纯文本校验协议。
// 交互：支持点击表情插入、粘贴含 [[emoji:...]] 纯文本自动转真图（剥离富文本并校验配额）、拖入/粘贴图片、
//       退格键整块删除表情、Ctrl/Cmd+Enter 快捷提交与分层 Escape 收起。
// 边界：bare 模式省略内置工具底栏，供详情页正文就地编辑与外部底栏联动。

const EMOJI_TOKEN_SOURCE = '\\[\\[emoji:(' + FORUM_EMOJI_KEY_PATTERN.source.slice(1, -1) + ')\\]\\]'

const props = withDefaults(defineProps<{
  readonly modelValue: string
  readonly placeholder?: string
  readonly disabled?: boolean
  readonly compact?: boolean
  /** 仅渲染统一边框编辑区与拖入提示，隐藏内置工具底栏（供正文就地编辑复用） */
  readonly bare?: boolean
  readonly minHeight?: number
  readonly maxHeight?: number
  readonly maxLength?: number
  readonly maxEmojis?: number
  readonly allowImages?: boolean
  readonly imageCount?: number
  readonly maxImages?: number
  readonly imageBusy?: boolean
  readonly invalid?: boolean
  readonly ariaLabel?: string
  readonly emojiPlacement?: 'bottom-start' | 'bottom' | 'bottom-end' | 'top-start' | 'top' | 'top-end'
}>(), {
  placeholder: '写下你的想法…',
  disabled: false,
  compact: true,
  bare: false,
  minHeight: 56,
  maxHeight: 220,
  maxLength: 300,
  maxEmojis: 8,
  allowImages: true,
  imageCount: 0,
  maxImages: 2,
  imageBusy: false,
  invalid: false,
  ariaLabel: '社区文本输入框',
  emojiPlacement: 'top-start',
})

const emit = defineEmits<{
  'update:modelValue': [value: string]
  submit: []
  escape: []
  chooseImages: []
  dropImagePaths: [paths: string[]]
  dropImageFiles: [files: File[]]
  pasteImages: [files: File[]]
}>()

const message = useMessage()
const hostRef = ref<HTMLElement>()
const active = ref(true)
const isDragOver = ref(false)

let syncingFromEditor = false
let dragDepth = 0
let disposeWailsDrop: (() => void) | null = null
let cancelDropClaim: (() => void) | null = null

// =============== 纯文本 ⇄ TipTap 文档无损双向序列化 ===============
function escapeHtml(raw: string): string {
  return raw
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&#39;')
}

function normalizeLineBreaks(raw: string): string {
  return String(raw ?? '').replace(/\r\n?/g, '\n')
}

function plainTextToTiptapHtml(raw: string): string {
  const normalized = normalizeLineBreaks(raw)
  if (!normalized) return '<p></p>'

  return normalized
    .split('\n')
    .map((line) => {
      if (!line) return '<p></p>'
      const pattern = new RegExp(EMOJI_TOKEN_SOURCE, 'g')
      let html = ''
      let cursor = 0
      let match = pattern.exec(line)
      while (match !== null) {
        if (match.index > cursor) {
          html += escapeHtml(line.slice(cursor, match.index))
        }
        const key = match[1]
        if (isValidForumEmojiKey(key)) {
          html += `<span data-forum-emoji="" data-emoji-key="${escapeHtml(key)}"></span>`
        } else {
          html += escapeHtml(match[0])
        }
        cursor = match.index + match[0].length
        match = pattern.exec(line)
      }
      if (cursor < line.length) {
        html += escapeHtml(line.slice(cursor))
      }
      return `<p>${html}</p>`
    })
    .join('')
}

function parseLineToInlineNodes(line: string): JSONContent[] {
  if (!line) return []
  const pattern = new RegExp(EMOJI_TOKEN_SOURCE, 'g')
  const nodes: JSONContent[] = []
  let cursor = 0
  let match = pattern.exec(line)
  while (match !== null) {
    if (match.index > cursor) {
      nodes.push({type: 'text', text: line.slice(cursor, match.index)})
    }
    const key = match[1]
    if (isValidForumEmojiKey(key)) {
      nodes.push({type: 'forumEmoji', attrs: {key}})
    } else {
      nodes.push({type: 'text', text: match[0]})
    }
    cursor = match.index + match[0].length
    match = pattern.exec(line)
  }
  if (cursor < line.length) {
    nodes.push({type: 'text', text: line.slice(cursor)})
  }
  return nodes
}

function plainTextToTiptapContent(raw: string): JSONContent[] {
  const normalized = normalizeLineBreaks(raw)
  const lines = normalized.split('\n')
  if (lines.length === 1) {
    return parseLineToInlineNodes(lines[0])
  }
  return lines.map((line) => {
    const content = parseLineToInlineNodes(line)
    return content.length ? {type: 'paragraph', content} : {type: 'paragraph'}
  })
}

function serializeInlineNodes(nodes?: JSONContent[]): string {
  if (!nodes?.length) return ''
  let out = ''
  for (const node of nodes) {
    if (node.type === 'text') {
      out += node.text ?? ''
    } else if (node.type === 'hardBreak') {
      out += '\n'
    } else if (node.type === 'forumEmoji') {
      const key = String(node.attrs?.key ?? '').trim()
      out += formatForumEmojiToken(key)
    } else if (node.content?.length) {
      out += serializeInlineNodes(node.content)
    }
  }
  return out
}

function tiptapDocToPlainText(doc: JSONContent): string {
  const blocks = doc.content ?? []
  if (!blocks.length) return ''
  return blocks
    .map((block) => {
      if (block.type === 'paragraph') {
        return serializeInlineNodes(block.content)
      }
      if (block.type === 'text') return block.text ?? ''
      if (block.type === 'hardBreak') return '\n'
      if (block.type === 'forumEmoji') return formatForumEmojiToken(String(block.attrs?.key ?? '').trim())
      return serializeInlineNodes(block.content)
    })
    .join('\n')
}

function serializeProseMirrorFragment(fragment: {
  forEach: (fn: (node: {type: {name: string}; isText: boolean; text?: string | null; attrs?: Record<string, unknown>; content?: unknown}) => void) => void
  childCount: number
}): string {
  const blocks: string[] = []
  let inlineBuf = ''
  const walkInline = (frag: typeof fragment): string => {
    let text = ''
    frag.forEach((child) => {
      if (child.isText) text += child.text ?? ''
      else if (child.type.name === 'hardBreak') text += '\n'
      else if (child.type.name === 'forumEmoji') text += formatForumEmojiToken(String(child.attrs?.key ?? '').trim())
      else if (child.content) text += walkInline(child.content as typeof fragment)
    })
    return text
  }
  fragment.forEach((child) => {
    if (child.type.name === 'paragraph') {
      if (inlineBuf) {
        blocks.push(inlineBuf)
        inlineBuf = ''
      }
      blocks.push(child.content ? walkInline(child.content as typeof fragment) : '')
    } else if (child.isText) {
      inlineBuf += child.text ?? ''
    } else if (child.type.name === 'hardBreak') {
      inlineBuf += '\n'
    } else if (child.type.name === 'forumEmoji') {
      inlineBuf += formatForumEmojiToken(String(child.attrs?.key ?? '').trim())
    } else if (child.content) {
      inlineBuf += walkInline(child.content as typeof fragment)
    }
  })
  if (inlineBuf) blocks.push(inlineBuf)
  return blocks.join('\n')
}

// =============== 配额与状态计算 ===============
const normalizedValue = computed(() => normalizeLineBreaks(props.modelValue || ''))
const bodyCharCount = computed(() => [...normalizedValue.value].length)
const emojiCount = computed(() => countFeedbackEmojis(normalizedValue.value))
const remainingImages = computed(() => Math.max(0, props.maxImages - props.imageCount))
const isImageLimitReached = computed(() => props.allowImages && remainingImages.value <= 0)
const isOverLength = computed(() => props.maxLength > 0 && bodyCharCount.value > props.maxLength)
const isOverEmoji = computed(() => props.maxEmojis > 0 && emojiCount.value > props.maxEmojis)
const showCharCount = computed(() => (
  props.maxLength > 0 && (!props.compact || bodyCharCount.value >= Math.floor(props.maxLength * 0.7) || isOverLength.value)
))
const showEmojiCount = computed(() => (
  props.maxEmojis > 0 && (props.compact ? emojiCount.value >= props.maxEmojis : emojiCount.value > 0)
))

function extractClipboardImages(event: ClipboardEvent): File[] {
  const data = event.clipboardData
  if (!data) return []
  const files: File[] = []
  for (const item of Array.from(data.items ?? [])) {
    if (item.kind !== 'file' || !item.type.startsWith('image/')) continue
    const file = item.getAsFile()
    if (file) files.push(file)
  }
  if (!files.length) {
    for (const file of Array.from(data.files ?? [])) {
      if (file.type.startsWith('image/')) files.push(file)
    }
  }
  return files
}

function dismissOpenEmojiPopover(): boolean {
  const popover = document.querySelector('.forum-emoji-popover')
  if (!popover) return false
  const trigger = hostRef.value?.querySelector<HTMLButtonElement>('.emoji-trigger-btn.is-active')
    ?? document.querySelector<HTMLButtonElement>('.emoji-trigger-btn.is-active')
  if (trigger) {
    trigger.click()
    return true
  }
  return false
}

// =============== TipTap 编辑器实例 ===============
// 边界：禁用所有 Markdown 富格式节点与标记，仅保留纯文本段落、换行、撤销重做与 ForumEmojiNode。
const editor = useEditor({
  content: plainTextToTiptapHtml(props.modelValue || ''),
  editable: !props.disabled,
  parseOptions: {
    preserveWhitespace: 'full',
  },
  editorProps: {
    attributes: {
      'aria-label': props.ariaLabel,
      role: 'textbox',
      'aria-multiline': 'true',
    },
    // 防御性清洗外部 HTML 粘贴，防止外链图片或未受控标签落入文档。
    transformPastedHTML(html: string): string {
      return html.replace(/<img\b[^>]*>/gi, '')
    },
    // 拖入外部文件时交由外层容器与 Wails 路径解析器统一处理，不写入文本路径。
    handleDrop(_view, event, _slice, moved) {
      if (moved || !props.allowImages || !hasDraggedFiles(event)) return false
      event.preventDefault()
      return true
    },
    handleKeyDown(_view, event) {
      if ((event.ctrlKey || event.metaKey) && event.key === 'Enter') {
        event.preventDefault()
        if (!props.disabled) emit('submit')
        return true
      }
      if (event.key === 'Escape') {
        if (event.isComposing) return false
        if (document.querySelector('.community-lightbox-overlay')) return false
        if (dismissOpenEmojiPopover()) {
          event.preventDefault()
          event.stopPropagation()
          return true
        }
        event.preventDefault()
        event.stopPropagation()
        if (!props.disabled) emit('escape')
        return true
      }
      return false
    },
    handlePaste(view, event) {
      if (props.disabled) return true
      const imageFiles = extractClipboardImages(event)
      if (imageFiles.length > 0) {
        if (props.allowImages) {
          event.preventDefault()
          emit('pasteImages', imageFiles)
        }
        return true
      }

      const rawPlain = event.clipboardData?.getData('text/plain') ?? ''
      const plain = normalizeLineBreaks(rawPlain)
      if (!plain) {
        // 若剪贴板只有外部富文本/图片 HTML 而无纯文本，拦截避免写入脏 HTML。
        if (event.clipboardData?.getData('text/html')) {
          event.preventDefault()
          return true
        }
        return false
      }

      event.preventDefault()
      const instance = editor.value
      if (!instance) return true

      const currentPlain = tiptapDocToPlainText(instance.getJSON())
      const selectedPlain = view.state.selection.empty
        ? ''
        : serializeProseMirrorFragment(view.state.selection.content().content)
      const baseEmojis = Math.max(0, countFeedbackEmojis(currentPlain) - countFeedbackEmojis(selectedPlain))
      const baseChars = Math.max(0, [...currentPlain].length - [...selectedPlain].length)
      const pastedEmojis = countFeedbackEmojis(plain)
      const pastedChars = [...plain].length

      if (props.maxEmojis > 0 && baseEmojis + pastedEmojis > props.maxEmojis) {
        message.warning(`最多使用 ${props.maxEmojis} 个表情`)
        return true
      }
      if (props.maxLength > 0 && baseChars + pastedChars > props.maxLength) {
        message.warning(`正文不能超过 ${props.maxLength} 字`)
        return true
      }

      const nodes = plainTextToTiptapContent(plain)
      if (nodes.length > 0) {
        instance.chain().focus().insertContent(nodes).run()
      }
      return true
    },
  },
  extensions: [
    StarterKit.configure({
      heading: false,
      bold: false,
      italic: false,
      strike: false,
      code: false,
      codeBlock: false,
      blockquote: false,
      bulletList: false,
      orderedList: false,
      listItem: false,
      horizontalRule: false,
    }),
    Placeholder.configure({
      placeholder: () => props.placeholder,
    }),
    ForumEmojiNode,
  ],
  onUpdate: ({editor: instance}) => {
    syncingFromEditor = true
    const plain = tiptapDocToPlainText(instance.getJSON())
    emit('update:modelValue', plain)
    void nextTick(() => {
      syncingFromEditor = false
    })
  },
})

watch(() => props.disabled, (disabled) => {
  editor.value?.setEditable(!disabled)
})

watch(() => props.placeholder, () => {
  const instance = editor.value
  if (instance) {
    instance.view.dispatch(instance.state.tr)
  }
})

watch(() => props.ariaLabel, (label) => {
  editor.value?.view.dom.setAttribute('aria-label', label)
})

// 外部重置草稿或切换模式时同步回 TipTap；内部编辑通过 syncingFromEditor 跳过，避免光标跳动。
watch(() => props.modelValue, (nextValue) => {
  if (syncingFromEditor) return
  const instance = editor.value
  if (!instance) return
  const normalizedNext = normalizeLineBreaks(nextValue || '')
  const currentPlain = tiptapDocToPlainText(instance.getJSON())
  if (currentPlain === normalizedNext) return
  instance.commands.setContent(plainTextToTiptapHtml(normalizedNext), false, {preserveWhitespace: 'full'})
})

// =============== 拖入本机图片处理（复用 Wails 文件拖入协调器） ===============
function handleDragEnter(event: DragEvent): void {
  if (props.disabled || !props.allowImages || !hasDraggedFiles(event)) return
  event.preventDefault()
  dragDepth += 1
  isDragOver.value = true
}

function handleDragOver(event: DragEvent): void {
  if (props.disabled || !props.allowImages || !hasDraggedFiles(event)) return
  event.preventDefault()
  if (event.dataTransfer) event.dataTransfer.dropEffect = isImageLimitReached.value ? 'none' : 'copy'
  isDragOver.value = true
}

function handleDragLeave(event: DragEvent): void {
  if (!hasDraggedFiles(event)) return
  const current = event.currentTarget as HTMLElement | null
  const related = event.relatedTarget as Node | null
  if (!related || (current && !current.contains(related))) {
    dragDepth = 0
    isDragOver.value = false
    return
  }
  dragDepth = Math.max(0, dragDepth - 1)
  if (dragDepth === 0) isDragOver.value = false
}

function handleDrop(event: DragEvent): void {
  dragDepth = 0
  isDragOver.value = false
  if (props.disabled || !props.allowImages || !hasDraggedFiles(event)) return
  event.preventDefault()
  if (isImageLimitReached.value) {
    message.warning(`最多添加 ${props.maxImages} 张图片`)
    return
  }
  cancelDropClaim?.()
  cancelDropClaim = claimDomFileDrop(event, (payload) => {
    cancelDropClaim = null
    if (payload.paths.length > 0) {
      emit('dropImagePaths', payload.paths)
      return
    }
    const imageFiles = payload.files.filter((file) => file.type.startsWith('image/') || /\.(?:jpe?g|png|webp)$/i.test(file.name))
    if (imageFiles.length > 0) emit('dropImageFiles', imageFiles)
  })
}

function syncWailsDrop(enabled: boolean): void {
  if (enabled && !disposeWailsDrop) {
    disposeWailsDrop = retainWailsFileDrop()
  } else if (!enabled && disposeWailsDrop) {
    cancelDropClaim?.()
    cancelDropClaim = null
    disposeWailsDrop()
    disposeWailsDrop = null
    dragDepth = 0
    isDragOver.value = false
  }
}

watch(
  [() => props.allowImages && !props.disabled, active],
  ([enabled, isActive]) => {
    syncWailsDrop(enabled && isActive)
  },
  {immediate: true},
)

onActivated(() => {
  active.value = true
})
onDeactivated(() => {
  active.value = false
})
onBeforeUnmount(() => {
  syncWailsDrop(false)
  editor.value?.destroy()
})

// =============== 对外方法：聚焦与表情节点插入 ===============
function focus(position: 'start' | 'end' | boolean = 'end'): void {
  editor.value?.commands.focus(position)
}

function insertEmoji(emoji: ForumEmojiItem | string): boolean {
  if (props.disabled || !editor.value) return false
  const key = (typeof emoji === 'string' ? emoji : emoji.key).trim()
  if (!isValidForumEmojiKey(key)) return false
  if (props.maxEmojis > 0 && emojiCount.value >= props.maxEmojis) {
    message.warning(`最多使用 ${props.maxEmojis} 个表情`)
    return false
  }
  const token = formatForumEmojiToken(key)
  if (props.maxLength > 0 && bodyCharCount.value + [...token].length > props.maxLength) {
    message.warning(`正文字数已达上限（${props.maxLength} 字）`)
    return false
  }
  editor.value.chain().focus().insertForumEmoji(key).run()
  return true
}

defineExpose({
  focus,
  insertEmoji,
})
</script>

<template>
  <!-- ~ 社区纯文本所见即所得表情输入框架 -->
  <!-- * 说明：全面对齐 forum-editor.vue 紧凑评论框结构，编辑态实时渲染 24×24px 本地 WebP 表情图。 -->
  <!-- * 交互：支持点击表情、拖入/粘贴图片、粘贴含表情短码文本自动转图、退格整块删表情与 Ctrl/Cmd+Enter 快捷提交。 -->
  <!-- * 依赖：@tiptap/vue-3、ForumEmojiNode、ForumEmojiPicker 与 wails-file-drop。 -->
  <!-- * 边界：bare 态省略底部工具栏供正文就地编辑复用；拖入超限时显示警示浮层且不写入路径文本。 -->
  <div
    ref="hostRef"
    class="community-emoji-editor"
    :class="{
      'is-compact': compact,
      'is-bare': bare,
      'is-disabled': disabled,
      'is-error': invalid || isOverLength || isOverEmoji,
      'is-drop-active': isDragOver && !isImageLimitReached,
      'is-drop-limit': isDragOver && isImageLimitReached,
    }"
    :style="{
      '--editor-min-height': `${minHeight}px`,
      '--editor-max-height': `${maxHeight}px`,
    }"
    @dragenter="handleDragEnter"
    @dragover="handleDragOver"
    @dragleave="handleDragLeave"
    @drop="handleDrop"
  >
    <!-- ~ 外部图片拖入覆盖提示（对齐论坛 .editor-drop-overlay） -->
    <Transition name="editor-drop-fade">
      <div
        v-if="isDragOver"
        class="editor-drop-overlay"
        :class="{'is-limit': isImageLimitReached}"
        aria-hidden="true"
      >
        <div class="editor-drop-pill">
          <AlertCircle v-if="isImageLimitReached" :size="15" :stroke-width="1.85" />
          <ImagePlus v-else :size="15" :stroke-width="1.85" />
          <span class="editor-drop-title">
            {{ isImageLimitReached ? `图片已达上限（${imageCount}/${maxImages}）` : '松开插入图片' }}
          </span>
          <span v-if="!isImageLimitReached" class="editor-drop-meta type-mono">
            还可添加 {{ remainingImages }} 张
          </span>
        </div>
      </div>
    </Transition>

    <!-- 可选顶缘上下文槽（回复某人条 / 追评轻标识，无内容时不占位） -->
    <div v-if="$slots.header" class="editor-header-slot">
      <slot name="header" />
    </div>

    <!-- 所见即所得无边框正文区 -->
    <div class="editor-wysiwyg-body">
      <EditorContent v-if="editor" :editor="editor" class="tiptap-content-host" />
    </div>

    <!-- 可选附件预览槽（内嵌待发图片缩略图条） -->
    <div v-if="$slots.attachments" class="editor-attachments-slot">
      <slot name="attachments" />
    </div>

    <!-- 一体式底部紧凑工具栏（对齐 forum-editor.vue .editor-footer.is-compact） -->
    <div v-if="!bare" class="editor-footer" :class="{'is-compact': compact}">
      <div class="compact-tools">
        <ForumEmojiPicker
          :compact="compact"
          :disabled="disabled"
          :emoji-count="emojiCount"
          :max-emojis="maxEmojis"
          :placement="emojiPlacement"
          @select="insertEmoji"
        />

        <button
          v-if="allowImages"
          type="button"
          class="compact-tool-btn"
          :class="{'is-active': imageCount > 0}"
          :disabled="disabled || imageBusy || isImageLimitReached"
          :title="isImageLimitReached ? `已达图片上限 (${imageCount}/${maxImages})` : `插入、拖入或粘贴图片 (${imageCount}/${maxImages})`"
          :aria-label="`插入图片，当前 ${imageCount} / ${maxImages}`"
          @click="emit('chooseImages')"
        >
          <Loader2 v-if="imageBusy" :size="14" class="compact-tool-spin" aria-hidden="true" />
          <ImageIcon v-else :size="14" aria-hidden="true" />
          <span v-if="imageCount > 0" class="compact-tool-count type-mono">{{ imageCount }}/{{ maxImages }}</span>
        </button>

        <slot name="tools-extra" />
      </div>

      <div class="footer-meta">
        <span
          v-if="showEmojiCount"
          class="footer-mention-count"
          :class="{'is-over': isOverEmoji}"
        >
          表情 {{ emojiCount }}/{{ maxEmojis }}
        </span>
        <span
          v-if="showCharCount"
          class="footer-count"
          :class="{'is-over': isOverLength}"
        >
          {{ bodyCharCount }} / {{ maxLength }}
        </span>
      </div>

      <div v-if="$slots.actions" class="footer-actions">
        <slot name="actions" />
      </div>
    </div>
  </div>
</template>

<style scoped lang="scss">
// =============== 统一紧凑所见即所得编辑器（对齐论坛 forum-editor.vue） ===============
.community-emoji-editor {
  position: relative;
  display: flex;
  flex-direction: column;
  border-radius: 6px;
  border: 1px solid var(--ds-border-default);
  background: var(--ds-bg-panel-elevated);
  overflow: hidden;
  transition: border-color 140ms ease, box-shadow 140ms ease;

  &:focus-within {
    border-color: var(--ds-brand);
    box-shadow: 0 0 0 2px color-mix(in srgb, var(--ds-brand) 12%, transparent);
  }

  &.is-error {
    border-color: var(--ds-error);

    &:focus-within {
      border-color: var(--ds-error);
      box-shadow: 0 0 0 2px color-mix(in srgb, var(--ds-error) 14%, transparent);
    }
  }

  &.is-drop-active {
    border-color: var(--ds-brand);
    box-shadow: 0 0 0 2px color-mix(in srgb, var(--ds-brand) 16%, transparent);
  }

  &.is-drop-limit {
    border-color: var(--ds-warning-border);
    box-shadow: 0 0 0 2px color-mix(in srgb, var(--ds-warning) 14%, transparent);
  }

  &.is-disabled {
    opacity: 0.72;
    pointer-events: none;
  }
}

.editor-drop-overlay {
  position: absolute;
  inset: 4px;
  z-index: 12;
  display: flex;
  align-items: center;
  justify-content: center;
  border-radius: 4px;
  border: 1.5px dashed var(--ds-brand);
  background: color-mix(in srgb, var(--ds-bg-panel-elevated) 90%, transparent);
  backdrop-filter: blur(2px);
  pointer-events: none;

  &.is-limit {
    border-color: var(--ds-warning-border);
  }
}

.editor-drop-pill {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  padding: 6px 12px;
  border-radius: 4px;
  border: 1px solid var(--ds-border-default);
  background: var(--ds-bg-panel);
  color: var(--ds-text-primary);
  font-size: 12.5px;
  font-weight: 600;
  box-shadow: 0 4px 12px rgb(0 0 0 / 0.08);
}

.editor-drop-overlay.is-limit .editor-drop-pill {
  border-color: var(--ds-warning-border);
  color: var(--ds-warning);
}

.editor-drop-title {
  line-height: 1.3;
}

.editor-drop-meta {
  font-size: 11px;
  font-weight: 500;
  color: var(--ds-text-muted);
  font-variant-numeric: tabular-nums;
}

.editor-drop-fade-enter-active,
.editor-drop-fade-leave-active {
  transition: opacity 130ms cubic-bezier(0.23, 1, 0.32, 1), transform 130ms cubic-bezier(0.23, 1, 0.32, 1);
}

.editor-drop-fade-enter-from,
.editor-drop-fade-leave-to {
  opacity: 0;
  transform: scale(0.985);
}

.editor-header-slot {
  padding: 7px 10px 0;
}

.editor-wysiwyg-body {
  padding: 10px 12px 4px;
  max-height: var(--editor-max-height, 220px);
  overflow-y: auto;

  .community-emoji-editor.is-compact & {
    padding: 8px 11px 3px;
  }

  .community-emoji-editor.is-bare & {
    padding: 9px 11px;
  }
}

.editor-attachments-slot {
  padding: 4px 11px 6px;
}

.tiptap-content-host {
  :deep(.ProseMirror) {
    outline: none;
    min-height: var(--editor-min-height, 56px);
    font-size: 14px;
    line-height: 1.72;
    color: var(--ds-text-primary);
    word-break: break-word;

    p {
      margin: 0 0 5px;

      &:last-child {
        margin-bottom: 0;
      }
    }

    p.is-editor-empty:first-child::before {
      content: attr(data-placeholder);
      float: left;
      color: var(--ds-text-muted);
      pointer-events: none;
      height: 0;
    }

    // 与论坛 forum-editor.vue 完全一致的行内表情原子节点样式
    .forum-editor-emoji {
      display: inline-flex;
      align-items: center;
      justify-content: center;
      margin: 0 2px;
      vertical-align: -6px;
      border-radius: 4px;
      user-select: none;

      &.is-unknown {
        padding: 0 4px;
        vertical-align: baseline;
        background: var(--ds-hover-bg);
        color: var(--ds-text-muted);
        font-size: 12px;
        line-height: 1.45;
      }

      &.ProseMirror-selectednode {
        box-shadow: 0 0 0 1.5px var(--ds-brand);
        background: var(--ds-active-bg);
      }
    }

    .forum-editor-emoji-img {
      width: 24px;
      height: 24px;
      object-fit: contain;
      display: block;
    }
  }

  .community-emoji-editor.is-compact & :deep(.ProseMirror) {
    font-size: 13.5px;
    line-height: 1.65;
  }
}

.editor-footer {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 6px 10px;
  border-top: 1px solid var(--ds-border-subtle);
  font-size: 11.5px;
  color: var(--ds-text-muted);

  &.is-compact {
    padding: 4px 8px 7px;
    border-top: none;
  }
}

.compact-tools {
  display: inline-flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 3px;
}

.compact-tool-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 3px;
  min-width: 26px;
  height: 26px;
  padding: 0 6px;
  border: none;
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-muted);
  font: inherit;
  font-size: 11px;
  cursor: pointer;
  transition: background-color 120ms ease, color 120ms ease, transform 140ms ease-out;

  &:hover:not(:disabled) {
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }

  &:active:not(:disabled) {
    transform: scale(0.96);
  }

  &.is-active {
    background: var(--ds-active-bg);
    color: var(--ds-brand);
    font-weight: 600;
  }

  &:disabled {
    opacity: 0.35;
    cursor: not-allowed;
  }
}

.compact-tool-count {
  font-size: 10.5px;
  font-variant-numeric: tabular-nums;
}

.compact-tool-spin {
  animation: community-editor-spin 800ms linear infinite;
}

@keyframes community-editor-spin {
  to {
    transform: rotate(360deg);
  }
}

.footer-meta {
  display: inline-flex;
  align-items: center;
  gap: 10px;
  margin-left: auto;
  font-variant-numeric: tabular-nums;
}

.footer-mention-count,
.footer-count {
  white-space: nowrap;
  font-family: var(--ds-font-mono);
  color: var(--ds-text-secondary);

  &.is-over {
    color: var(--ds-error);
    font-weight: 600;
  }
}

.footer-count {
  color: var(--ds-text-muted);
}

.footer-actions {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  flex-wrap: wrap;
  gap: 6px;
}

@media (prefers-reduced-motion: reduce) {
  .editor-drop-fade-enter-active,
  .editor-drop-fade-leave-active {
    transition: opacity 120ms ease;
  }

  .editor-drop-fade-enter-from,
  .editor-drop-fade-leave-to {
    transform: none;
  }

  .compact-tool-spin {
    animation: none;
  }
}

.ds-page-animations-off .editor-drop-fade-enter-active,
.ds-page-animations-off .editor-drop-fade-leave-active {
  transition: none;
}
</style>

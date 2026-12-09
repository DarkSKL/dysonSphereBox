<script setup lang="ts">
import {
  AlertCircle,
  AtSign,
  Bold,
  Code,
  Code2,
  FileArchive,
  FileCode2,
  Film,
  Heading2,
  Heading3,
  Image as ImageIcon,
  ImagePlus,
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
  Trash2,
  Undo2,
} from '@lucide/vue'
import Link from '@tiptap/extension-link'
import Placeholder from '@tiptap/extension-placeholder'
import StarterKit from '@tiptap/starter-kit'
import {EditorContent, useEditor} from '@tiptap/vue-3'
import {useMessage} from 'naive-ui'
import {computed, nextTick, onBeforeUnmount, ref, watch} from 'vue'
import {useForumImageDrop} from '../../composables/forum/useForumImageDrop'
import {forumLimits} from '../../composables/forum/useForumLimits'
import {
  releaseForumLocalPreviews,
  selectForumImages,
} from '../../services/forum'
import {hasDraggedFiles} from '../../services/wails-file-drop'
import type {
  ForumBlueprintDraft,
  ForumDraftBindings,
  ForumMentionCandidate,
  ForumModDraft,
  ForumResource,
  ForumSelectedLocalFile,
} from '../../types/forum'
import {
  countForumEmojis,
  extractMentionedUserIds,
  extractReferencedResourceSlots,
  isImageResourceSlot,
  isNumericResourceSlot,
  markdownToTiptapHtml,
  tiptapDocToMarkdown,
} from '../../utils/forum-markdown'
import type {ForumEmojiItem} from '../../utils/forum-emojis'
import {normalizeForumTextStyle, type ForumTextStyleChange} from '../../utils/forum-text-style'
import {formatErrorMessage, formatFileSize} from '../../utils/format'
import {forumTableExtensions, pasteForumMarkdownTable} from './forum-editor-table'
import ForumBlueprintModal from './forum-blueprint-modal.vue'
import {ForumEmojiNode} from './forum-emoji-node'
import ForumEmojiPicker from './forum-emoji-picker.vue'
import ForumFontPicker from './forum-font-picker.vue'
import {
  findImplicitReplyMentionId,
  ForumMentionNode,
  type ForumMentionSuggestState,
} from './forum-mention-node'
import ForumMentionPicker from './forum-mention-picker.vue'
import ForumModPickerModal from './forum-mod-picker-modal.vue'
import {ForumResourceNode} from './forum-resource-node'
import ForumSavePickerModal from './forum-save-picker-modal.vue'
import {ForumStyledCode, ForumTextStyleMark} from './forum-text-style-mark'
import ForumTextStylePicker from './forum-text-style-picker.vue'
import ForumVideoPickerModal from './forum-video-picker-modal.vue'

const props = withDefaults(defineProps<{
  modelValue: string
  bindings: ForumDraftBindings
  mode?: 'post' | 'reply'
  postId?: number
  localParticipants?: ForumMentionCandidate[]
  replyToReplyId?: number
  compact?: boolean
  placeholder?: string
  disabled?: boolean
  minHeight?: number
}>(), {
  mode: 'post',
  postId: 0,
  localParticipants: () => [],
  replyToReplyId: 0,
  compact: false,
  placeholder: '输入正文内容，或使用上方工具栏插入图片、视频与游戏资源…',
  disabled: false,
  minHeight: 220,
})

const emit = defineEmits<{
  (event: 'update:modelValue', value: string): void
  (event: 'update:replyToReplyId', value: number): void
}>()

const message = useMessage()
const mentionPickerRef = ref<InstanceType<typeof ForumMentionPicker> | null>(null)
const mentionSuggest = ref<ForumMentionSuggestState>({
  active: false,
  query: '',
  from: 0,
  to: 0,
  coords: {left: 0, top: 0, bottom: 0},
})
let queuedReplyTarget: {userId: number; label: string; replyToReplyId: number} | null = null
const videoModalOpen = ref(false)
const blueprintModalOpen = ref(false)
const modModalOpen = ref(false)
const saveModalOpen = ref(false)
const linkModalOpen = ref(false)
const linkUrlInput = ref('')

// 标记是否由编辑器内部更新，避免循环回写重置光标。
let syncingFromEditor = false
const styleTransaction = ref(0)
const textStyle = computed(() => {
  void styleTransaction.value
  return normalizeForumTextStyle(editor.value?.getAttributes('forumTextStyle') ?? {})
})

function handleTextStyle(change: ForumTextStyleChange): void {
  if (props.mode !== 'post' || props.disabled) return
  editor.value?.chain().focus().updateForumTextStyle(change).run()
}

const maxImages = computed(() => (props.mode === 'post' ? forumLimits.value.post.maxImages : forumLimits.value.reply.maxImages))
const maxBodyChars = computed(() => (props.mode === 'post' ? forumLimits.value.post.bodyMaxChars : forumLimits.value.reply.bodyMaxChars))
const maxMentions = computed(() => (props.mode === 'post' ? forumLimits.value.post.maxMentions : forumLimits.value.reply.maxMentions))
const maxEmojis = computed(() => (props.mode === 'post' ? forumLimits.value.post.maxEmojis : forumLimits.value.reply.maxEmojis))
const bodyCharCount = computed(() => Array.from(props.modelValue || '').length)
const mentionedUserIds = computed(() => extractMentionedUserIds(props.modelValue || ''))
const emojiCount = computed(() => countForumEmojis(props.modelValue || ''))
const referencedSlots = computed(() => new Set(extractReferencedResourceSlots(props.modelValue || '')))

const activeRemoteResources = computed<Array<{slot: string; resource: ForumResource}>>(() => {
  const remoteMap = props.bindings.remote
  if (!remoteMap) return []
  const items: Array<{slot: string; resource: ForumResource}> = []
  for (const slot of referencedSlots.value) {
    if (!isNumericResourceSlot(slot)) continue
    const res = remoteMap[slot]
    if (res) items.push({slot, resource: res})
  }
  return items
})

const remoteImageCount = computed(() => activeRemoteResources.value.filter((item) => item.resource.type === 'image').length)
const imageCount = computed(() => Object.keys(props.bindings.images).length + remoteImageCount.value)
const activeRemoteVideo = computed(() => activeRemoteResources.value.find((item) => item.resource.type === 'video')?.resource ?? null)
const hasVideo = computed(() => Boolean(props.bindings.video || activeRemoteVideo.value))
const hasBlueprint = computed(() => Boolean(props.bindings.blueprint || activeRemoteResources.value.some((item) => item.resource.type === 'blueprint')))
const hasMod = computed(() => Boolean(props.bindings.mod || activeRemoteResources.value.some((item) => item.resource.type === 'mod')))
const hasSave = computed(() => Boolean(props.bindings.save || activeRemoteResources.value.some((item) => item.resource.type === 'save')))

const boundItems = computed(() => {
  const items: Array<{slot: string; label: string; detail: string; referenced: boolean}> = []
  for (let i = 1; i <= maxImages.value; i++) {
    const slot = `image${i}`
    const file = props.bindings.images[slot]
    if (file) {
      items.push({
        slot,
        label: file.name,
        detail: `图片 · ${formatFileSize(file.size)}`,
        referenced: referencedSlots.value.has(slot),
      })
    }
  }
  if (props.mode === 'post') {
    if (props.bindings.video) {
      items.push({
        slot: 'video',
        label: props.bindings.video.name,
        detail: `MP4 视频 · ${formatFileSize(props.bindings.video.size)}`,
        referenced: referencedSlots.value.has('video'),
      })
    }
    if (props.bindings.blueprint) {
      items.push({
        slot: 'blueprint',
        label: props.bindings.blueprint.name,
        detail: props.bindings.blueprint.mode === 'file'
          ? `蓝图文件 · ${formatFileSize(props.bindings.blueprint.file?.size ?? 0)}`
          : '内联蓝图编码',
        referenced: referencedSlots.value.has('blueprint'),
      })
    }
    if (props.bindings.mod) {
      items.push({
        slot: 'mod',
        label: props.bindings.mod.label,
        detail: props.bindings.mod.mode === 'file'
          ? `模组文件 · ${formatFileSize(props.bindings.mod.file?.size ?? 0)}`
          : `Thunderstore${props.bindings.mod.version ? ` v${props.bindings.mod.version}` : ''}`,
        referenced: referencedSlots.value.has('mod'),
      })
    }
    if (props.bindings.save) {
      items.push({
        slot: 'save',
        label: props.bindings.save.name,
        detail: `主存档 · ${formatFileSize(props.bindings.save.size)}`,
        referenced: referencedSlots.value.has('save'),
      })
    }
  }
  return items
})

// =============== TipTap 实例配置 ===============
// 说明：基于 StarterKit + Link + Placeholder + 自定义 ForumResourceNode 构造所见即所得编辑器。
// 边界：不启用外部 Image 节点，所有图片与游戏资源都受控挂载为 [[resource:key]] 块节点。
const editor = useEditor({
  content: markdownToTiptapHtml(props.modelValue || '', undefined, props.mode === 'post'),
  editable: !props.disabled,
  editorProps: {
    // 粘贴过滤：移除外部 <img> 与伪造的 data-forum-resource / data-forum-mention 属性，防止外链图片请求或注入未受控节点。
    transformPastedHTML(html: string): string {
      return html
        .replace(/<img\b[^>]*>/gi, '')
        .replace(/\sdata-forum-resource(?:\s*=\s*(?:"[^"]*"|'[^']*'|[^\s>]+))?/gi, '')
        .replace(/\sdata-forum-mention(?:\s*=\s*(?:"[^"]*"|'[^']*'|[^\s>]+))?/gi, '')
    },
    // 外部文件拖入时接管 ProseMirror 默认落盘行为，避免插入原始文本或链接，同时保持冒泡给容器与 Wails 路径解析器。
    handleDrop(_view, event, _slice, moved) {
      if (moved || !hasDraggedFiles(event)) return false
      event.preventDefault()
      return true
    },
    handlePaste: (view, event) => pasteForumMarkdownTable(view, event),
  },
  extensions: [
    StarterKit.configure({
      heading: {levels: [1, 2, 3, 4]},
      ...(props.mode === 'post' ? {code: false} : {}),
    }),
    ...forumTableExtensions,
    Link.configure({
      openOnClick: false,
      autolink: true,
      protocols: ['http', 'https'],
      HTMLAttributes: {
        rel: 'noopener noreferrer',
      },
    }),
    Placeholder.configure({
      placeholder: props.placeholder,
    }),
    ForumResourceNode.configure({
      getBindings: () => props.bindings,
      onRemoveSlot: (slot) => removeBinding(slot, false),
    }),
    ForumMentionNode.configure({
      onSuggestChange: (state) => {
        mentionSuggest.value = state
      },
      onSuggestKeyDown: (event) => mentionPickerRef.value?.handleKeyDown(event) ?? false,
    }),
    ForumEmojiNode,
    ...(props.mode === 'post' ? [ForumTextStyleMark, ForumStyledCode] : []),
  ],
  onTransaction: () => { styleTransaction.value++ },
  onCreate: ({editor: instance}) => {
    if (queuedReplyTarget) {
      const target = queuedReplyTarget
      queuedReplyTarget = null
      instance.chain().focus().setLeadingReplyMention(target).run()
    }
  },
  onUpdate: ({editor: instance}) => {
    syncingFromEditor = true
    const markdown = tiptapDocToMarkdown(instance.getJSON(), props.mode === 'post')
    emit('update:modelValue', markdown)
    const activeReplyId = findImplicitReplyMentionId(instance.state.doc)
    if (activeReplyId !== (props.replyToReplyId || 0)) {
      emit('update:replyToReplyId', activeReplyId)
    }
    void nextTick(() => {
      syncingFromEditor = false
    })
  },
})

watch(() => props.disabled, (disabled) => {
  editor.value?.setEditable(!disabled)
  if (disabled) {
    mentionSuggest.value = {...mentionSuggest.value, active: false}
  }
})

// 外部重置草稿（如发布成功清空）时同步回 TipTap。
watch(() => props.modelValue, (nextValue) => {
  if (syncingFromEditor) return
  const instance = editor.value
  if (!instance) return
  const currentMarkdown = tiptapDocToMarkdown(instance.getJSON(), props.mode === 'post')
  if (currentMarkdown === (nextValue || '')) return
  instance.commands.setContent(markdownToTiptapHtml(nextValue || '', undefined, props.mode === 'post'), false)
})

onBeforeUnmount(() => {
  editor.value?.destroy()
})

// =============== 内联 @ 检索插入与隐式回复目标绑定 ===============
function handleSelectMention(candidate: ForumMentionCandidate): void {
  const instance = editor.value
  if (!instance) return
  const currentIds = mentionedUserIds.value
  if (!currentIds.includes(candidate.userId) && currentIds.length >= maxMentions.value) {
    message.warning(`${props.mode === 'post' ? '帖子' : '回复'}最多提及 ${maxMentions.value} 位不同用户`)
    return
  }
  const range = mentionSuggest.value.active
    ? {from: mentionSuggest.value.from, to: mentionSuggest.value.to}
    : undefined
  instance.chain().focus().insertForumMention(
    {userId: candidate.userId, label: candidate.nickName},
    range,
  ).run()
  mentionSuggest.value = {...mentionSuggest.value, active: false}
}

function handleTriggerMentionButton(): void {
  if (props.disabled) return
  editor.value?.chain().focus().triggerForumMention().run()
}

// =============== 本地表情包插入 ===============
function handleSelectEmoji(emoji: ForumEmojiItem): void {
  if (props.disabled || !editor.value) return
  if (emojiCount.value >= maxEmojis.value) {
    message.warning(`${props.mode === 'post' ? '帖子' : '回复'}最多使用 ${maxEmojis.value} 个表情`)
    return
  }
  editor.value.chain().focus().insertForumEmoji(emoji.key).run()
}

// 说明：点击楼层「回复」后由父级调用，自动插入或替换带隐式 replyToReplyId 的 @ 胶囊并聚焦。
function applyReplyTarget(target: {userId: number; label: string; replyToReplyId: number}): void {
  const instance = editor.value
  if (!instance) {
    queuedReplyTarget = target
    return
  }
  instance.chain().focus().setLeadingReplyMention(target).run()
}

function focusEditor(): void {
  editor.value?.commands.focus('end')
}

defineExpose({applyReplyTarget, focusEditor})

// =============== 插入资源标签到当前光标位置 ===============
function insertSlotTags(slots: string[], insertPos?: number | null): void {
  const validSlots = slots.filter(Boolean)
  if (!validSlots.length || !editor.value) return
  const contentNodes = validSlots.flatMap((slot) => [
    {type: 'forumResource', attrs: {slot}},
    {type: 'paragraph'},
  ])
  const chain = editor.value.chain().focus()
  if (typeof insertPos === 'number' && insertPos >= 0 && insertPos <= editor.value.state.doc.content.size) {
    chain.setTextSelection(insertPos)
  }
  chain.insertContent(contentNodes).run()
}

function insertSlotTag(slot: string): void {
  insertSlotTags([slot])
}

// 从文档中移除指定槽位的全部标签节点。
function removeSlotTagFromBody(slot: string): void {
  if (!editor.value) return
  const {state, view} = editor.value
  const tr = state.tr
  const positions: Array<{from: number; to: number}> = []
  state.doc.descendants((node, pos) => {
    if (node.type.name === 'forumResource' && node.attrs.slot === slot) {
      positions.push({from: pos, to: pos + node.nodeSize})
    }
  })
  if (positions.length) {
    for (let i = positions.length - 1; i >= 0; i--) {
      tr.delete(positions[i].from, positions[i].to)
    }
    view.dispatch(tr)
  }
}

// 解除槽位绑定并释放受控本地预览令牌。
function removeBinding(slot: string, alsoRemoveTags = true): void {
  const tokensToRelease: string[] = []
  if (isImageResourceSlot(slot, maxImages.value)) {
    const file = props.bindings.images[slot]
    if (file?.previewToken) tokensToRelease.push(file.previewToken)
    delete props.bindings.images[slot]
  } else if (slot === 'video') {
    if (props.bindings.video?.previewToken) tokensToRelease.push(props.bindings.video.previewToken)
    props.bindings.video = null
  } else if (slot === 'blueprint') {
    props.bindings.blueprint = null
  } else if (slot === 'mod') {
    props.bindings.mod = null
  } else if (slot === 'save') {
    props.bindings.save = null
  }
  if (tokensToRelease.length) {
    void releaseForumLocalPreviews(tokensToRelease)
  }
  if (alsoRemoveTags) {
    removeSlotTagFromBody(slot)
  }
}

// 编辑态替换单一资源（视频/蓝图/模组/存档）时，自动移除正文中同类型旧远端资源标签，保证总数不超服务端上限。
function removeRemoteResourcesByKind(kind: 'video' | 'blueprint' | 'mod' | 'save'): void {
  const toRemove = activeRemoteResources.value
    .filter((item) => item.resource.type === kind)
    .map((item) => item.slot)
  for (const slot of toRemove) {
    removeSlotTagFromBody(slot)
  }
}

// =============== 资源插入操作与外部图片拖入 ===============
function getFreeImageSlots(): string[] {
  const remaining = maxImages.value - imageCount.value
  const freeSlots: string[] = []
  for (let i = 1; i <= maxImages.value && freeSlots.length < remaining; i++) {
    const slot = `image${i}`
    if (!props.bindings.images[slot]) freeSlots.push(slot)
  }
  return freeSlots
}

function bindAndInsertImages(files: ForumSelectedLocalFile[], dropPos?: number | null): void {
  const freeSlots = getFreeImageSlots()
  const insertedSlots: string[] = []
  const unusedTokens: string[] = []
  files.forEach((file, idx) => {
    const slot = freeSlots[idx]
    if (!slot) {
      if (file.previewToken) unusedTokens.push(file.previewToken)
      return
    }
    props.bindings.images[slot] = file
    insertedSlots.push(slot)
  })
  if (unusedTokens.length) {
    void releaseForumLocalPreviews(unusedTokens)
  }
  insertSlotTags(insertedSlots, dropPos)
}

const {
  isDragOver: isImageDragOver,
  remainingSlots: imageRemainingSlots,
  isLimitReached: isImageLimitReached,
  handleDragEnter: handleImageDragEnter,
  handleDragOver: handleImageDragOver,
  handleDragLeave: handleImageDragLeave,
  handleDrop: handleImageDrop,
} = useForumImageDrop({
  enabled: () => (
    !props.disabled
    && !videoModalOpen.value
    && !blueprintModalOpen.value
    && !modModalOpen.value
    && !saveModalOpen.value
    && !linkModalOpen.value
  ),
  getFreeSlots: getFreeImageSlots,
  getMaxImages: () => maxImages.value,
  getMaxImageBytes: () => forumLimits.value.files.maxImageBytes,
  resolveDropPos: (clientX, clientY) => {
    const view = editor.value?.view
    if (!view) return null
    return view.posAtCoords({left: clientX, top: clientY})?.pos ?? null
  },
  onInsertFiles: (files, dropPos) => bindAndInsertImages(files, dropPos),
})

async function handleInsertImages(): Promise<void> {
  if (props.disabled) return
  const freeSlots = getFreeImageSlots()
  if (!freeSlots.length) {
    message.warning(`最多只能插入 ${maxImages.value} 张图片`)
    return
  }
  try {
    const result = await selectForumImages(freeSlots.length)
    if (result.canceled || !result.files.length) return
    bindAndInsertImages(result.files)
  } catch (error) {
    message.error(formatErrorMessage(error))
  }
}

function openVideoPicker(): void {
  if (props.disabled || props.mode !== 'post') return
  videoModalOpen.value = true
}

function handleConfirmVideo(nextFile: ForumSelectedLocalFile): void {
  if (props.bindings.video?.previewToken) {
    void releaseForumLocalPreviews([props.bindings.video.previewToken])
  }
  removeRemoteResourcesByKind('video')
  const hadTag = referencedSlots.value.has('video')
  props.bindings.video = nextFile
  if (!hadTag) {
    insertSlotTag('video')
  }
}

function handleRemoveVideo(): void {
  if (props.bindings.video) {
    removeBinding('video', true)
  }
  removeRemoteResourcesByKind('video')
}

function openBlueprintPicker(): void {
  if (props.disabled || props.mode !== 'post') return
  blueprintModalOpen.value = true
}

function handleConfirmBlueprint(draft: ForumBlueprintDraft): void {
  removeRemoteResourcesByKind('blueprint')
  const hadTag = referencedSlots.value.has('blueprint')
  props.bindings.blueprint = draft
  if (!hadTag) {
    insertSlotTag('blueprint')
  }
}

function openModPicker(): void {
  if (props.disabled || props.mode !== 'post') return
  modModalOpen.value = true
}

function handleConfirmMod(draft: ForumModDraft): void {
  removeRemoteResourcesByKind('mod')
  const hadTag = referencedSlots.value.has('mod')
  props.bindings.mod = draft
  if (!hadTag) {
    insertSlotTag('mod')
  }
}

function openSavePicker(): void {
  if (props.disabled || props.mode !== 'post') return
  saveModalOpen.value = true
}

function handleConfirmSave(file: ForumSelectedLocalFile): void {
  removeRemoteResourcesByKind('save')
  const hadTag = referencedSlots.value.has('save')
  props.bindings.save = file
  if (!hadTag) {
    insertSlotTag('save')
  }
}

// =============== 链接工具栏按钮 ===============
function openLinkModal(): void {
  if (!editor.value) return
  linkUrlInput.value = String(editor.value.getAttributes('link').href || '')
  linkModalOpen.value = true
}

function applyLink(): void {
  if (!editor.value) return
  const href = linkUrlInput.value.trim()
  if (!href) {
    editor.value.chain().focus().extendMarkRange('link').unsetLink().run()
    linkModalOpen.value = false
    return
  }
  if (!/^https?:\/\//i.test(href)) {
    message.warning('仅支持 http:// 或 https:// 链接')
    return
  }
  editor.value.chain().focus().extendMarkRange('link').setLink({href}).run()
  linkModalOpen.value = false
}

// 说明：仅在存在未插入正文的本地附件时展示托盘提醒，便于一键补插或移除。
const visibleTrayItems = computed(() => boundItems.value.filter((item) => !item.referenced))
</script>

<template>
  <!-- ~ 论坛特化 TipTap 可视化编辑器 -->
  <!-- * 说明：采用所见即所得编辑体验，内置 [[resource:...]] 附件预览、@ 提及检索、本地表情节点与图片拖入 -->
  <!-- * 交互：工具栏直接触发格式编排、表情、@ 提及与附件插入，拖入本机图片后自动校验并插入光标/落点处 -->
  <!-- * 边界：禁用外部图片直连与原始 HTML；回复模式仅开放图片（最多 4 张），超限时展示上限提醒 -->
  <div
    class="forum-editor"
    :class="{
      'is-disabled': disabled,
      'is-compact': compact,
      'is-drop-active': isImageDragOver && !isImageLimitReached,
      'is-drop-limit': isImageDragOver && isImageLimitReached,
    }"
    @dragenter="handleImageDragEnter"
    @dragover="handleImageDragOver"
    @dragleave="handleImageDragLeave"
    @drop="handleImageDrop"
  >
    <!-- ~ 外部图片拖入覆盖提示 -->
    <!-- * 说明：拖入文件悬停在编辑区上方时提供清晰克制的落点边框与配额反馈，pointer-events 透传不打断拖放 -->
    <Transition name="editor-drop-fade">
      <div
        v-if="isImageDragOver"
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
            还可添加 {{ imageRemainingSlots }} 张
          </span>
        </div>
      </div>
    </Transition>
    <div v-if="!compact" class="editor-toolbar">
      <div v-if="editor" class="toolbar-group">
        <template v-if="mode === 'post'">
          <ForumFontPicker :value="textStyle.fontFamily" :disabled="disabled" @select="handleTextStyle({fontFamily: $event})" />
          <ForumTextStylePicker :value="textStyle" :disabled="disabled" @select="handleTextStyle" />
        </template>
        <button type="button" class="tool-btn" :disabled="disabled" :class="{'is-active': editor.isActive('heading', {level: 2})}" title="二级标题" @click="editor.chain().focus().toggleHeading({level: 2}).run()"><Heading2 :size="15" /></button>
        <button type="button" class="tool-btn" :disabled="disabled" :class="{'is-active': editor.isActive('heading', {level: 3})}" title="三级标题" @click="editor.chain().focus().toggleHeading({level: 3}).run()"><Heading3 :size="15" /></button>
        <button type="button" class="tool-btn" :disabled="disabled" :class="{'is-active': editor.isActive('bold')}" title="加粗" @click="editor.chain().focus().toggleBold().run()"><Bold :size="15" /></button>
        <button type="button" class="tool-btn" :disabled="disabled" :class="{'is-active': editor.isActive('italic')}" title="斜体" @click="editor.chain().focus().toggleItalic().run()"><Italic :size="15" /></button>
        <button type="button" class="tool-btn" :disabled="disabled" :class="{'is-active': editor.isActive('strike')}" title="删除线" @click="editor.chain().focus().toggleStrike().run()"><Strikethrough :size="15" /></button>
        <button type="button" class="tool-btn" :disabled="disabled" :class="{'is-active': editor.isActive('code')}" title="行内代码" @click="editor.chain().focus().toggleCode().run()"><Code :size="15" /></button>
        <button type="button" class="tool-btn" :disabled="disabled" :class="{'is-active': editor.isActive('codeBlock')}" title="代码块" @click="editor.chain().focus().toggleCodeBlock().run()"><Code2 :size="15" /></button>
        <button type="button" class="tool-btn" :disabled="disabled" :class="{'is-active': editor.isActive('blockquote')}" title="引用" @click="editor.chain().focus().toggleBlockquote().run()"><Quote :size="15" /></button>
        <button type="button" class="tool-btn" :disabled="disabled" :class="{'is-active': editor.isActive('bulletList')}" title="无序列表" @click="editor.chain().focus().toggleBulletList().run()"><List :size="15" /></button>
        <button type="button" class="tool-btn" :disabled="disabled" :class="{'is-active': editor.isActive('orderedList')}" title="有序列表" @click="editor.chain().focus().toggleOrderedList().run()"><ListOrdered :size="15" /></button>
        <button type="button" class="tool-btn" :disabled="disabled" :class="{'is-active': editor.isActive('link')}" title="插入链接" @click="openLinkModal"><Link2 :size="15" /></button>
        <button type="button" class="tool-btn" :disabled="disabled" title="提及用户 (@)" @click="handleTriggerMentionButton"><AtSign :size="15" /></button>
        <button type="button" class="tool-btn" :disabled="disabled" title="分割线" @click="editor.chain().focus().setHorizontalRule().run()"><Minus :size="15" /></button>
        <span class="toolbar-divider" />
        <button type="button" class="tool-btn" :disabled="disabled || !editor.can().undo()" title="撤销" @click="editor.chain().focus().undo().run()"><Undo2 :size="15" /></button>
        <button type="button" class="tool-btn" :disabled="disabled || !editor.can().redo()" title="重做" @click="editor.chain().focus().redo().run()"><Redo2 :size="15" /></button>
      </div>

      <span class="toolbar-divider" />

      <div class="toolbar-group is-insert">
        <ForumEmojiPicker
          :disabled="disabled"
          :emoji-count="emojiCount"
          :max-emojis="maxEmojis"
          placement="bottom-start"
          @select="handleSelectEmoji"
        />
        <button type="button" class="tool-insert-btn" :disabled="disabled || imageCount >= maxImages" @click="handleInsertImages">
          <ImageIcon :size="14" />
          <span>图片 {{ imageCount }}/{{ maxImages }}</span>
        </button>

        <template v-if="mode === 'post'">
          <button type="button" class="tool-insert-btn" :class="{'is-bound': hasVideo}" :disabled="disabled" @click="openVideoPicker">
            <Film :size="14" />
            <span>{{ hasVideo ? '替换视频' : '视频' }}</span>
          </button>

          <button type="button" class="tool-insert-btn" :class="{'is-bound': hasBlueprint}" :disabled="disabled" @click="openBlueprintPicker">
            <FileCode2 :size="14" />
            <span>{{ hasBlueprint ? '替换蓝图' : '蓝图' }}</span>
          </button>

          <button type="button" class="tool-insert-btn" :class="{'is-bound': hasMod}" :disabled="disabled" @click="openModPicker">
            <Package :size="14" />
            <span>{{ hasMod ? '替换模组' : '模组' }}</span>
          </button>

          <button type="button" class="tool-insert-btn" :class="{'is-bound': hasSave}" :disabled="disabled" @click="openSavePicker">
            <FileArchive :size="14" />
            <span>{{ hasSave ? '替换存档' : '存档' }}</span>
          </button>
        </template>
      </div>
    </div>

    <div class="editor-wysiwyg-body" :style="{minHeight: `${minHeight}px`}">
      <EditorContent v-if="editor" :editor="editor" class="tiptap-content-host" />
    </div>

    <!-- ~ 待处理附件托盘 -->
    <!-- * 说明：仅提示未插入正文的本地附件，避免上传冗余或遗漏引用 -->
    <div v-if="visibleTrayItems.length > 0" class="binding-tray">
      <div v-for="item in visibleTrayItems" :key="item.slot" class="binding-chip" :class="{'is-unreferenced': !item.referenced}">
        <span class="chip-name" :title="item.label">{{ item.label }}</span>
        <span class="chip-detail">{{ item.detail }}</span>
        <button v-if="!item.referenced" type="button" class="chip-action is-insert" :disabled="disabled" @click="insertSlotTag(item.slot)">
          <Plus :size="12" />插入正文
        </button>
        <button type="button" class="chip-action is-remove" :disabled="disabled" title="移除附件" @click="removeBinding(item.slot, true)">
          <Trash2 :size="12" />
        </button>
      </div>
    </div>

    <div class="editor-footer" :class="{'is-compact': compact}">
      <div v-if="compact" class="compact-tools">
        <ForumEmojiPicker
          compact
          :disabled="disabled"
          :emoji-count="emojiCount"
          :max-emojis="maxEmojis"
          placement="top-start"
          @select="handleSelectEmoji"
        />
        <button
          type="button"
          class="compact-tool-btn"
          :disabled="disabled"
          title="提及用户 (@)"
          aria-label="提及用户"
          @click="handleTriggerMentionButton"
        >
          <AtSign :size="14" />
        </button>
        <button
          type="button"
          class="compact-tool-btn"
          :disabled="disabled || imageCount >= maxImages"
          :title="`插入或拖入图片 (${imageCount}/${maxImages})`"
          aria-label="插入图片"
          @click="handleInsertImages"
        >
          <ImageIcon :size="14" />
          <span v-if="imageCount > 0" class="compact-tool-count type-mono">{{ imageCount }}/{{ maxImages }}</span>
        </button>
      </div>
      <div class="footer-meta">
        <span
          v-if="compact ? emojiCount >= maxEmojis : emojiCount > 0"
          class="footer-mention-count"
          :class="{'is-over': emojiCount > maxEmojis}"
        >
          表情 {{ emojiCount }}/{{ maxEmojis }}
        </span>
        <span
          v-if="compact ? mentionedUserIds.length >= maxMentions : mentionedUserIds.length > 0"
          class="footer-mention-count"
          :class="{'is-over': mentionedUserIds.length > maxMentions}"
        >
          @ {{ mentionedUserIds.length }}/{{ maxMentions }}
        </span>
        <span
          v-if="!compact || bodyCharCount >= Math.floor(maxBodyChars * 0.7)"
          class="footer-count"
          :class="{'is-over': bodyCharCount > maxBodyChars}"
        >
          {{ bodyCharCount }} / {{ maxBodyChars }}
        </span>
      </div>
      <div v-if="$slots.actions" class="footer-actions">
        <slot name="actions" />
      </div>
    </div>

    <ForumMentionPicker
      ref="mentionPickerRef"
      :open="!disabled && mentionSuggest.active"
      :query="mentionSuggest.query"
      :coords="mentionSuggest.coords"
      :post-id="postId"
      :local-participants="localParticipants"
      :max-mentions="maxMentions"
      :selected-user-ids="mentionedUserIds"
      @select="handleSelectMention"
      @close="mentionSuggest = {...mentionSuggest, active: false}"
    />

    <ForumVideoPickerModal
      v-model:show="videoModalOpen"
      :current-local="bindings.video"
      :current-remote="activeRemoteVideo"
      :disabled="disabled"
      @confirm="handleConfirmVideo"
      @remove="handleRemoveVideo"
    />
    <ForumBlueprintModal v-model:show="blueprintModalOpen" :initial="bindings.blueprint" @confirm="handleConfirmBlueprint" />
    <ForumSavePickerModal v-model:show="saveModalOpen" :initial="bindings.save" @confirm="handleConfirmSave" />
    <ForumModPickerModal v-model:show="modModalOpen" :initial="bindings.mod" @confirm="handleConfirmMod" />

    <n-modal v-model:show="linkModalOpen" preset="card" title="设置链接" style="width: min(90vw, 440px);">
      <n-input v-model:value="linkUrlInput" placeholder="https://example.com" clearable @keyup.enter="applyLink" />
      <template #footer>
        <div class="link-modal-footer">
          <n-button secondary @click="linkModalOpen = false">取消</n-button>
          <n-button type="primary" @click="applyLink">确定</n-button>
        </div>
      </template>
    </n-modal>
  </div>
</template>

<style scoped lang="scss">
@use "../../styles/forum-editor-table" as tables;

.forum-editor {
  position: relative;
  display: flex;
  flex-direction: column;
  border-radius: 4px;
  border: 1px solid var(--ds-border-default);
  background: var(--ds-bg-panel);
  overflow: hidden;
  transition: border-color 140ms ease, box-shadow 140ms ease;

  &:focus-within {
    border-color: var(--ds-border-strong);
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

@media (prefers-reduced-motion: reduce) {
  .editor-drop-fade-enter-active,
  .editor-drop-fade-leave-active {
    transition: opacity 120ms ease;
  }

  .editor-drop-fade-enter-from,
  .editor-drop-fade-leave-to {
    transform: none;
  }
}

:global(.ds-page-animations-off) .editor-drop-fade-enter-active,
:global(.ds-page-animations-off) .editor-drop-fade-leave-active {
  transition: none;
}

.editor-toolbar {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
  padding: 7px 10px;
  border-bottom: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-panel-elevated);
}

.toolbar-group {
  display: inline-flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 2px;
}

.toolbar-divider {
  width: 1px;
  height: 18px;
  margin: 0 4px;
  background: var(--ds-border-default);
}

.tool-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 28px;
  height: 28px;
  border: none;
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-secondary);
  cursor: pointer;

  &:hover:not(:disabled) {
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }

  &.is-active {
    background: var(--ds-active-bg);
    color: var(--ds-brand);
  }

  &:disabled {
    opacity: 0.35;
    cursor: not-allowed;
  }
}

.tool-insert-btn {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 28px;
  padding: 0 8px;
  border-radius: 4px;
  border: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-panel-elevated);
  color: var(--ds-text-primary);
  font-size: 12px;
  cursor: pointer;

  &:hover:not(:disabled) {
    border-color: var(--ds-border-default);
    background: var(--ds-hover-bg);
  }

  &.is-bound {
    border-color: var(--ds-brand);
    color: var(--ds-brand);
  }

  &:disabled {
    opacity: 0.45;
    cursor: not-allowed;
  }
}

.editor-wysiwyg-body {
  padding: 12px 14px;
  overflow-y: auto;
  max-height: 480px;
}

.tiptap-content-host {
  :deep(.ProseMirror) {
    outline: none;
    min-height: 180px;
    font-size: 14px;
    line-height: 1.75;
    color: var(--ds-text-primary);
    word-break: break-word;

    p.is-editor-empty:first-child::before {
      content: attr(data-placeholder);
      float: left;
      color: var(--ds-text-muted);
      pointer-events: none;
      height: 0;
    }

    h1, h2, h3, h4 {
      margin: 14px 0 8px;
      font-weight: 700;
      line-height: 1.4;
    }

    h2 { font-size: 17px; }
    h3 { font-size: 15px; }

    p { margin: 0 0 8px; }
    ul { list-style: disc; padding-left: 22px; margin: 6px 0 10px; }
    ol { list-style: decimal; padding-left: 22px; margin: 6px 0 10px; }

    blockquote {
      margin: 8px 0;
      padding: 6px 12px;
      border-left: 3px solid var(--ds-border-strong);
      background: var(--ds-hover-bg);
      color: var(--ds-text-secondary);
    }

    code {
      padding: 1px 5px;
      border-radius: 4px;
      background: var(--ds-active-bg);
      font-family: var(--ds-font-mono);
      font-size: 12.5px;
    }

    pre {
      margin: 8px 0;
      padding: 10px 12px;
      border-radius: 6px;
      border: 1px solid var(--ds-border-subtle);
      background: var(--ds-bg-panel);
      font-family: var(--ds-font-mono);
      overflow-x: auto;

      code {
        padding: 0;
        background: transparent;
      }
    }

    a {
      color: var(--ds-brand);
      text-decoration: underline;
    }

    .forum-mention-node {
      display: inline-block;
      padding: 0 4px;
      margin: 0 1px 0 0;
      border-radius: 3px;
      background: var(--ds-mention-node-bg);
      color: var(--ds-mention-text);
      font-weight: 600;
      line-height: 1.45;
      white-space: nowrap;
      user-select: none;

      &.ProseMirror-selectednode {
        background: var(--ds-mention-self-bg);
        box-shadow: 0 0 0 1px var(--ds-brand);
      }
    }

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

    hr {
      margin: 12px 0;
      border: none;
      border-top: 1px solid var(--ds-border-default);
    }

    @include tables.forum-editor-table;
  }
}

.forum-editor.is-compact {
  background: var(--ds-bg-panel-elevated);

  .editor-wysiwyg-body {
    padding: 8px 11px 2px;
  }

  .tiptap-content-host :deep(.ProseMirror) {
    min-height: 40px;
    font-size: 13.5px;
    line-height: 1.65;
  }
}

.binding-tray {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  padding: 8px 10px;
  border-top: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-panel);
}

.binding-chip {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  max-width: 100%;
  padding: 3px 8px;
  border-radius: 4px;
  border: 1px solid var(--ds-border-default);
  background: var(--ds-bg-panel-elevated);
  font-size: 12px;

  &.is-unreferenced {
    border-color: var(--ds-warning-border);
    background: var(--ds-warning-bg);
  }
}

.chip-name {
  max-width: 160px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--ds-text-primary);
}

.chip-detail {
  font-size: 11px;
  color: var(--ds-text-muted);
}

.chip-action {
  display: inline-flex;
  align-items: center;
  gap: 2px;
  padding: 2px 5px;
  border: none;
  border-radius: 3px;
  background: transparent;
  font-size: 11px;
  cursor: pointer;

  &.is-insert {
    color: var(--ds-warning);
    &:hover { background: var(--ds-hover-bg); }
  }

  &.is-remove {
    color: var(--ds-text-muted);
    &:hover { color: var(--ds-error); background: var(--ds-error-bg); }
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
  gap: 2px;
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

.footer-meta {
  display: inline-flex;
  align-items: center;
  gap: 10px;
  margin-left: auto;
  font-variant-numeric: tabular-nums;
}

.footer-mention-count {
  white-space: nowrap;
  font-family: var(--ds-font-mono);
  color: var(--ds-text-secondary);

  &.is-over {
    color: var(--ds-error);
    font-weight: 600;
  }
}

.footer-count {
  white-space: nowrap;
  font-family: var(--ds-font-mono);

  &.is-over {
    color: var(--ds-error);
    font-weight: 600;
  }
}

.footer-actions {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  flex-wrap: wrap;
  gap: 6px;
}

.link-modal-footer {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
}
</style>

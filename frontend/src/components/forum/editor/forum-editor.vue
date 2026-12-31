<script setup lang="ts">
import {
  AlertCircle,
  AtSign,
  Bold,
  BookOpen,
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
  Quote,
  Redo2,
  Strikethrough,
  Undo2,
} from '@lucide/vue'
import Link from '@tiptap/extension-link'
import Placeholder from '@tiptap/extension-placeholder'
import StarterKit from '@tiptap/starter-kit'
import {EditorContent, useEditor} from '@tiptap/vue-3'
import {useMessage} from 'naive-ui'
import {computed, nextTick, onBeforeUnmount, ref, watch} from 'vue'
import {useForumBindingSync} from '../../../composables/forum/useForumBindingSync'
import {useForumImageDrop, type ForumImageInsertTarget} from '../../../composables/forum/useForumImageDrop'
import {forumLimits} from '../../../composables/forum/useForumLimits'
import {releaseForumLocalPreviews} from '../../../services/forum/forum'
import {hasDraggedFiles} from '../../../services/wails-file-drop'
import type {
  ForumBlueprintDraft,
  ForumDraftBindings,
  ForumQuotaPreflight,
  ForumMentionCandidate,
  ForumModDraft,
  ForumResource,
  ForumSelectedLocalFile,
} from '../../../types/forum'
import {
  countForumEmojis,
  extractMentionedUserIds,
  extractReferencedResourceSlots,
  isImageResourceSlot,
  isNumericResourceSlot,
  countCodexRefs,
  markdownToTiptapHtml,
  tiptapDocToMarkdown,
} from '../../../utils/forum/forum-markdown'
import type {ForumEmojiItem} from '../../../utils/forum/forum-emojis'
import {formatFileSize} from '../../../utils/format'
import {normalizeForumTextStyle, type ForumTextStyleChange} from '../../../utils/forum/forum-text-style'
import {forumTableExtensions, pasteForumMarkdownTable} from './extensions/forum-editor-table'
import ForumBlueprintModal from '../picker/forum-blueprint-modal.vue'
import {ForumEmojiNode} from './extensions/forum-emoji-node'
import type {ForumCodexRef, ForumEmbedDraft, ForumSurveyDraft, ForumUpdateSurveyInput} from '../../../types/forum'
import {stageForumSurveyUpdate} from '../../../composables/forum/useForumRichBindings'
import {ForumCodexNode} from './extensions/forum-codex-node'
import ForumCodexModal from '../picker/forum-codex-modal.vue'
import {ForumEmbedNode} from './extensions/forum-embed-node'
import {ForumSurveyNode} from './extensions/forum-survey-node'
import ForumEmojiPicker from './forum-emoji-picker.vue'
import ForumFontPicker from './forum-font-picker.vue'
import ForumImagePickerModal from '../picker/forum-image-picker-modal.vue'
import {
  findImplicitReplyMentionId,
  ForumMentionNode,
  type ForumMentionSuggestState,
} from './extensions/forum-mention-node'
import ForumMentionPicker from './forum-mention-picker.vue'
import ForumModPickerModal from '../picker/forum-mod-picker-modal.vue'
import {ForumResourceNode} from './extensions/forum-resource-node'
import ForumSavePickerModal from '../picker/forum-save-picker-modal.vue'
import {ForumStyledCode, ForumTextStyleMark} from './extensions/forum-text-style-mark'
import ForumTextStylePicker from './forum-text-style-picker.vue'
import ForumVideoPickerModal from '../picker/forum-video-picker-modal.vue'

const props = withDefaults(defineProps<{
  modelValue: string
  bindings: ForumDraftBindings
  quotaPreflight?: ForumQuotaPreflight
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
const imageModalOpen = ref(false)
const croppingImageSlot = ref('')
const videoModalOpen = ref(false)
const blueprintModalOpen = ref(false)
const modModalOpen = ref(false)
const saveModalOpen = ref(false)
const codexModalOpen = ref(false)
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

const attachmentLimits = computed(() => props.mode === 'post' ? forumLimits.value.post : forumLimits.value.reply)
const maxImages = computed(() => attachmentLimits.value.unlimitedResources ? Infinity : attachmentLimits.value.maxImages)
const maxBodyChars = computed(() => (props.mode === 'post' ? forumLimits.value.post.bodyMaxChars : forumLimits.value.reply.bodyMaxChars))
const maxMentions = computed(() => (props.mode === 'post' ? forumLimits.value.post.maxMentions : forumLimits.value.reply.maxMentions))
const maxEmojis = computed(() => (props.mode === 'post' ? forumLimits.value.post.maxEmojis : forumLimits.value.reply.maxEmojis))
const maxCodexRefs = computed(() => attachmentLimits.value.maxCodexRefs)
const bodyCharCount = computed(() => Array.from(props.modelValue || '').length)
const mentionedUserIds = computed(() => extractMentionedUserIds(props.modelValue || ''))
const emojiCount = computed(() => countForumEmojis(props.modelValue || ''))
const codexCount = computed(() => countCodexRefs(props.modelValue || ''))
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
const isUnlimitedImages = computed(() => !Number.isFinite(maxImages.value))
const videoCount = computed(() => Object.keys(props.bindings.videos).length + activeRemoteResources.value.filter((item) => item.resource.type === 'video').length)
const blueprintCount = computed(() => Object.keys(props.bindings.blueprints).length + activeRemoteResources.value.filter((item) => item.resource.type === 'blueprint').length)
const modCount = computed(() => Object.keys(props.bindings.mods).length + activeRemoteResources.value.filter((item) => item.resource.type === 'mod').length)
const saveCount = computed(() => Object.keys(props.bindings.saves).length + activeRemoteResources.value.filter((item) => item.resource.type === 'save').length)
const hasVideo = computed(() => videoCount.value > 0)
const hasBlueprint = computed(() => blueprintCount.value > 0)
const hasMod = computed(() => modCount.value > 0)
const hasSave = computed(() => saveCount.value > 0)
const hasQuotaPreflight = computed(() => Boolean(props.quotaPreflight && props.quotaPreflight.limitBytes > 0))
const quotaOverBytes = computed(() => {
  const q = props.quotaPreflight
  if (!q || !q.exceeded) return 0
  return Math.max(0, q.projectedBytes - q.limitBytes)
})
const quotaAvailableBefore = computed(() => {
  const q = props.quotaPreflight
  if (!q || q.limitBytes <= 0) return 0
  return Math.max(0, q.limitBytes - q.usedBytes)
})
const croppingImageFile = computed<ForumSelectedLocalFile | null>(() => (
  croppingImageSlot.value ? props.bindings.images[croppingImageSlot.value] ?? null : null
))

// =============== 正文与本地附件实时同步（不在正文即直接删除） ===============
const {
  discardStashedSlot,
  appendResources,
  appendEmbed,
  appendSurvey,
  clearStash,
} = useForumBindingSync({
  getBody: () => props.modelValue || '',
  getBindings: () => props.bindings,
  enabled: () => true,
  allowPostOnlyResources: props.mode === 'post',
  allowBlueprint: true,
  getResetKey: () => `${props.postId}:${props.mode}`,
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
    handlePaste: (view, event) => {
      const sel = view.state.selection
      const target: ForumImageInsertTarget = sel.empty
        ? {pos: sel.from}
        : 'node' in sel
          ? {pos: sel.to}
          : {pos: sel.from, to: sel.to}
      if (handleImagePaste(event, target)) return true
      return pasteForumMarkdownTable(view, event)
    },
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
      onCropSlot: (slot) => openCropForExistingImage(slot),
    }),
    ForumMentionNode.configure({
      onSuggestChange: (state) => {
        mentionSuggest.value = state
      },
      onSuggestKeyDown: (event) => mentionPickerRef.value?.handleKeyDown(event) ?? false,
    }),
    ForumEmojiNode,
    ForumCodexNode,
    ...(props.mode === 'post'
      ? [
          ForumEmbedNode.configure({getBindings: () => props.bindings}),
          ForumSurveyNode.configure({getBindings: () => props.bindings}),
        ]
      : []),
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
  if (!nextValue && !Object.keys(props.bindings.images).length && !Object.keys(props.bindings.blueprints).length) {
    clearStash()
  }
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

// 供工具栏和配置弹窗调用，插入命令与绑定在同一编辑事务内落定。
function insertCodex(ref: ForumCodexRef): boolean {
  if (props.disabled || countCodexRefs(props.modelValue) >= attachmentLimits.value.maxCodexRefs) return false
  return editor.value?.chain().focus().insertForumCodex(ref).run() ?? false
}

function insertEmbed(input: ForumEmbedDraft): boolean {
  if (props.disabled) return false
  return appendEmbed(input, slot => editor.value?.chain().focus().insertForumEmbed(slot).run() ?? false)
}

function insertSurvey(input: ForumSurveyDraft): boolean {
  if (props.disabled) return false
  return appendSurvey(input, slot => editor.value?.chain().focus().insertForumSurvey(slot).run() ?? false)
}

function updateSurvey(input: ForumUpdateSurveyInput): boolean {
  if (props.disabled) return false
  return stageForumSurveyUpdate(props.bindings, input)
}

function openCodexModal(): void {
  if (props.disabled || maxCodexRefs.value <= 0) return
  if (codexCount.value >= maxCodexRefs.value) {
    message.warning(`${props.mode === 'post' ? '帖子' : '回复'}最多引用 ${maxCodexRefs.value} 个游戏图鉴`)
    return
  }
  codexModalOpen.value = true
}

function handleSelectCodex(ref: ForumCodexRef): void {
  if (!insertCodex(ref)) {
    message.warning(`插入图鉴失败，可能已达到最多 ${maxCodexRefs.value} 个引用上限。`)
  }
}

defineExpose({applyReplyTarget, focusEditor, insertCodex, insertEmbed, insertSurvey, updateSurvey})



// =============== 插入资源标签到当前光标位置 ===============
function insertSlotTags(slots: string[], insertTarget?: ForumImageInsertTarget | null): void {
  const validSlots = slots.filter(Boolean)
  if (!validSlots.length || !editor.value) return
  const contentNodes = validSlots.flatMap((slot) => [
    {type: 'forumResource', attrs: {slot}},
    {type: 'paragraph'},
  ])
  const docSize = editor.value.state.doc.content.size
  const hasExplicitPos = typeof insertTarget?.pos === 'number'
  const from = hasExplicitPos
    ? Math.max(0, Math.min(insertTarget.pos!, docSize))
    : editor.value.state.selection.from
  const to = typeof insertTarget?.to === 'number'
    ? Math.max(from, Math.min(insertTarget.to, docSize))
    : hasExplicitPos
      ? from
      : editor.value.state.selection.to
  const $from = editor.value.state.doc.resolve(from)
  for (let depth = $from.depth; depth >= 1; depth--) {
    if ($from.node(depth).type.name === 'table') {
      editor.value.chain().focus().insertContentAt($from.after(depth), contentNodes).run()
      return
    }
  }
  const chain = editor.value.chain().focus()
  if (hasExplicitPos) {
    chain.setTextSelection(from === to ? from : {from, to})
  }
  chain.insertContent(contentNodes).run()
}

// 删除单个节点后由正文同步器判断是否仍有引用，保留重复引用的绑定。
function remainingImageCount(): number {
  return Math.max(0, maxImages.value - imageCount.value)
}

function bindAndInsertImages(files: ForumSelectedLocalFile[], insertTarget?: ForumImageInsertTarget | null): void {
  const count = Math.min(files.length, remainingImageCount())
  const insertedSlots = appendResources('image', files.slice(0, count))
  const unusedTokens = files.slice(insertedSlots.length).flatMap(file => file.previewToken ? [file.previewToken] : [])
  if (unusedTokens.length) void releaseForumLocalPreviews(unusedTokens)
  insertSlotTags(insertedSlots, insertTarget)
}

const {
  isDragOver: isImageDragOver,
  remainingSlots: imageRemainingSlots,
  isLimitReached: isImageLimitReached,
  handleDragEnter: handleImageDragEnter,
  handleDragOver: handleImageDragOver,
  handleDragLeave: handleImageDragLeave,
  handleDrop: handleImageDrop,
  handlePaste: handleImagePaste,
} = useForumImageDrop({
  enabled: () => (
    !props.disabled
    && !imageModalOpen.value
    && !videoModalOpen.value
    && !blueprintModalOpen.value
    && !modModalOpen.value
    && !saveModalOpen.value
    && !codexModalOpen.value
    && !linkModalOpen.value
  ),
  getFreeSlots: remainingImageCount,
  getMaxImages: () => maxImages.value,
  getMaxImageBytes: () => forumLimits.value.files.maxImageBytes,
  resolveDropPos: (clientX, clientY) => {
    const view = editor.value?.view
    if (!view) return null
    return view.posAtCoords({left: clientX, top: clientY})?.pos ?? null
  },
  onInsertFiles: (files, insertTarget) => bindAndInsertImages(files, insertTarget),
})

function handleInsertImages(): void {
  if (props.disabled) return
  if (!remainingImageCount()) {
    message.warning(`最多只能插入 ${maxImages.value} 张图片`)
    return
  }
  croppingImageSlot.value = ''
  imageModalOpen.value = true
}

function openCropForExistingImage(slot: string): void {
  if (props.disabled) return
  if (!isImageResourceSlot(slot, maxImages.value) || !props.bindings.images[slot]) return
  croppingImageSlot.value = slot
  imageModalOpen.value = true
}

function handleImageModalShow(visible: boolean): void {
  imageModalOpen.value = visible
  if (!visible) {
    croppingImageSlot.value = ''
  }
}

function handleConfirmImages(files: ForumSelectedLocalFile[]): void {
  if (!files.length) return
  const targetSlot = croppingImageSlot.value
  croppingImageSlot.value = ''
  if (targetSlot) {
    const nextFile = files[0]
    const prevFile = props.bindings.images[targetSlot]
    if (prevFile?.previewToken && prevFile.previewToken !== nextFile.previewToken) {
      void releaseForumLocalPreviews([prevFile.previewToken])
    }
    discardStashedSlot(targetSlot)
    props.bindings.images[targetSlot] = nextFile
    return
  }
  bindAndInsertImages(files)
}

function openVideoPicker(): void {
  if (props.disabled || props.mode !== 'post') return
  if (!attachmentLimits.value.unlimitedResources && hasVideo.value) {
    message.warning('当前服务器仅允许一份同类附件，请先移除已有附件。')
    return
  }
  videoModalOpen.value = true
}

function handleConfirmVideo(input: ForumSelectedLocalFile | ForumSelectedLocalFile[]): void {
  const slots = appendResources('video', input)
  if (!slots.length) {
    const files = Array.isArray(input) ? input : [input]
    void releaseForumLocalPreviews(files.flatMap(file => file.previewToken ? [file.previewToken] : []))
    message.warning('当前服务器限制同类附件数量，请先移除已有附件。')
    return
  }
  insertSlotTags(slots)
}

function openBlueprintPicker(): void {
  if (props.disabled) return
  if (!attachmentLimits.value.unlimitedResources && hasBlueprint.value) {
    message.warning('当前服务器仅允许一份同类附件，请先移除已有附件。')
    return
  }
  blueprintModalOpen.value = true
}

function handleConfirmBlueprint(input: ForumBlueprintDraft | ForumBlueprintDraft[]): void {
  const slots = appendResources('blueprint', input)
  if (!slots.length) {
    const items = Array.isArray(input) ? input : [input]
    void releaseForumLocalPreviews(items.flatMap(item => item.file?.previewToken ? [item.file.previewToken] : []))
    message.warning('当前服务器限制同类附件数量，请先移除已有附件。')
    return
  }
  insertSlotTags(slots)
}

function openModPicker(): void {
  if (props.disabled || props.mode !== 'post') return
  if (!attachmentLimits.value.unlimitedResources && hasMod.value) {
    message.warning('当前服务器仅允许一份同类附件，请先移除已有附件。')
    return
  }
  modModalOpen.value = true
}

function handleConfirmMod(input: ForumModDraft | ForumModDraft[]): void {
  const slots = appendResources('mod', input)
  if (!slots.length) {
    message.warning('当前服务器限制同类附件数量，请先移除已有附件。')
    return
  }
  insertSlotTags(slots)
}

function openSavePicker(): void {
  if (props.disabled || props.mode !== 'post') return
  if (!attachmentLimits.value.unlimitedResources && hasSave.value) {
    message.warning('当前服务器仅允许一份同类附件，请先移除已有附件。')
    return
  }
  saveModalOpen.value = true
}

function handleConfirmSave(input: ForumSelectedLocalFile | ForumSelectedLocalFile[]): void {
  const slots = appendResources('save', input)
  if (!slots.length) {
    message.warning('当前服务器限制同类附件数量，请先移除已有附件。')
    return
  }
  insertSlotTags(slots)
}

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
</script>

<template>
  <!-- ~ 论坛特化 TipTap 可视化编辑器 -->
  <!-- * 说明：采用所见即所得编辑体验，内置 [[resource:...]] 附件预览、@ 提及检索、本地表情节点与图片拖入 -->
  <!-- * 交互：工具栏直接触发格式编排、表情、@ 提及与附件插入，拖入本机图片后自动校验并插入光标/落点处 -->
  <!-- * 边界：禁用外部图片直连与原始 HTML；回复模式开放图片与单份蓝图，超限时展示上限提醒 -->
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
            {{ isImageLimitReached ? `图片已达上限（${imageCount}/${Number.isFinite(maxImages) ? maxImages : '∞'}）` : '松开插入图片' }}
          </span>
          <span v-if="!isImageLimitReached" class="editor-drop-meta type-mono">
            {{ attachmentLimits.unlimitedResources ? '按剩余配额上传' : `还可添加 ${imageRemainingSlots} 张` }}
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
        <button type="button" class="tool-insert-btn" :class="{'is-bound': imageCount > 0}" :disabled="disabled || (!isUnlimitedImages && imageCount >= maxImages)" @click="handleInsertImages">
          <ImageIcon :size="14" />
          <span>图片</span>
          <span v-if="!isUnlimitedImages || imageCount > 0" class="tool-insert-count type-mono">{{ isUnlimitedImages ? imageCount : `${imageCount}/${maxImages}` }}</span>
        </button>

        <button v-if="mode === 'post'" type="button" class="tool-insert-btn" :class="{'is-bound': hasVideo}" :disabled="disabled" @click="openVideoPicker">
          <Film :size="14" />
          <span>视频</span>
          <span v-if="videoCount > 0" class="tool-insert-count type-mono">{{ videoCount }}</span>
        </button>

        <button type="button" class="tool-insert-btn" :class="{'is-bound': hasBlueprint}" :disabled="disabled" @click="openBlueprintPicker">
          <FileCode2 :size="14" />
          <span>蓝图</span>
          <span v-if="blueprintCount > 0" class="tool-insert-count type-mono">{{ blueprintCount }}</span>
        </button>

        <button
          v-if="maxCodexRefs > 0"
          type="button"
          class="tool-insert-btn"
          :class="{'is-bound': codexCount > 0}"
          :disabled="disabled || codexCount >= maxCodexRefs"
          :title="`搜索插入游戏图鉴（${codexCount}/${maxCodexRefs}）`"
          @click="openCodexModal"
        >
          <BookOpen :size="14" />
          <span>图鉴</span>
          <span v-if="codexCount > 0" class="tool-insert-count type-mono">{{ codexCount }}</span>
        </button>

        <template v-if="mode === 'post'">
          <button type="button" class="tool-insert-btn" :class="{'is-bound': hasMod}" :disabled="disabled" @click="openModPicker">
            <Package :size="14" />
            <span>模组</span>
            <span v-if="modCount > 0" class="tool-insert-count type-mono">{{ modCount }}</span>
          </button>

          <button type="button" class="tool-insert-btn" :class="{'is-bound': hasSave}" :disabled="disabled" @click="openSavePicker">
            <FileArchive :size="14" />
            <span>存档</span>
            <span v-if="saveCount > 0" class="tool-insert-count type-mono">{{ saveCount }}</span>
          </button>
        </template>
      </div>
    </div>

    <div class="editor-wysiwyg-body" :style="{minHeight: `${minHeight}px`}">
      <EditorContent v-if="editor" :editor="editor" class="tiptap-content-host" />
    </div>

    <!-- ~ 回复/编辑区实时配额超额预警条 -->
    <div
      v-if="hasQuotaPreflight && quotaPreflight?.exceeded"
      class="editor-quota-alert"
      role="alert"
    >
      <AlertCircle :size="13" aria-hidden="true" />
      <span>
        预计超出存储配额 <strong class="type-mono">{{ formatFileSize(quotaOverBytes) }}</strong>（当前可用 {{ formatFileSize(quotaAvailableBefore) }}），请先移除部分图片或蓝图。
      </span>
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
          :class="{'is-active': imageCount > 0}"
          :disabled="disabled || (!isUnlimitedImages && imageCount >= maxImages)"
          :title="isUnlimitedImages ? '插入、拖入或粘贴图片（支持添加多张，按剩余配额上传）' : `插入、拖入或粘贴图片 (${imageCount}/${maxImages})`"
          aria-label="插入图片"
          @click="handleInsertImages"
        >
          <ImageIcon :size="14" />
          <span v-if="imageCount > 0" class="compact-tool-count type-mono">{{ isUnlimitedImages ? imageCount : `${imageCount}/${maxImages}` }}</span>
        </button>
        <button
          type="button"
          class="compact-tool-btn"
          :class="{'is-active': hasBlueprint}"
          :disabled="disabled"
          title="插入蓝图（支持添加多份：盒子蓝图库 / 粘贴编码 / 本地 .txt）"
          aria-label="插入蓝图"
          @click="openBlueprintPicker"
        >
          <FileCode2 :size="14" />
          <span v-if="blueprintCount > 0" class="compact-tool-count type-mono">{{ blueprintCount }}</span>
        </button>
        <button
          v-if="maxCodexRefs > 0"
          type="button"
          class="compact-tool-btn"
          :class="{'is-active': codexCount > 0}"
          :disabled="disabled || codexCount >= maxCodexRefs"
          :title="`插入游戏图鉴（${codexCount}/${maxCodexRefs}）`"
          aria-label="插入游戏图鉴"
          @click="openCodexModal"
        >
          <BookOpen :size="14" />
          <span v-if="codexCount > 0" class="compact-tool-count type-mono">{{ codexCount }}</span>
        </button>
      </div>
      <div class="footer-meta">
        <span
          v-if="hasQuotaPreflight && quotaPreflight && !quotaPreflight.exceeded"
          class="footer-quota-chip type-mono"
          :class="{'is-warn': quotaPreflight.projectedBytes / quotaPreflight.limitBytes >= 0.85}"
          :title="`已用 ${formatFileSize(quotaPreflight.usedBytes)} / 上限 ${formatFileSize(quotaPreflight.limitBytes)}`"
        >
          <template v-if="quotaPreflight.pendingBytes > 0">
            本次 +{{ formatFileSize(quotaPreflight.pendingBytes) }} · 剩余 {{ formatFileSize(quotaPreflight.remainingBytes) }}
          </template>
          <template v-else>
            可用配额 {{ formatFileSize(quotaPreflight.remainingBytes) }}
          </template>
        </span>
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

    <ForumImagePickerModal
      :show="imageModalOpen"
      :max-count="Math.max(1, maxImages - imageCount)"
      :max-image-bytes="forumLimits.files.maxImageBytes"
      :disabled="disabled"
      :editing-file="croppingImageFile"
      @update:show="handleImageModalShow"
      @confirm="handleConfirmImages"
    />

    <ForumVideoPickerModal
      v-model:show="videoModalOpen"
      :disabled="disabled"
      @confirm="handleConfirmVideo"
    />
    <ForumBlueprintModal v-model:show="blueprintModalOpen" @confirm="handleConfirmBlueprint" />
    <ForumSavePickerModal v-model:show="saveModalOpen" @confirm="handleConfirmSave" />
    <ForumModPickerModal v-model:show="modModalOpen" @confirm="handleConfirmMod" />
    <ForumCodexModal
      v-model:show="codexModalOpen"
      :used-count="codexCount"
      :max-count="maxCodexRefs"
      :disabled="disabled"
      @select="handleSelectCodex"
    />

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
@use "../../../styles/forum-editor-table" as tables;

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

.ds-page-animations-off .editor-drop-fade-enter-active,
.ds-page-animations-off .editor-drop-fade-leave-active {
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

    p {
      margin: 0 0 6px;
    }

    p:last-child {
      margin-bottom: 0;
    }

    // 紧凑回复框内嵌蓝图/资源条收紧边距与内边距，适配楼中楼窄宽与 58-72px 高度而不撑出横向滚动条。
    .forum-node-wrapper {
      margin: 6px 0;
      max-width: 100%;
    }

    .forum-node-wrapper:first-child {
      margin-top: 2px;
    }

    .node-resource-strip {
      gap: 9px;
      padding: 7px 10px;
    }

    .node-resource-glyph {
      width: 18px;
      height: 18px;
    }

    .node-resource-title {
      font-size: 12.5px;
      line-height: 1.35;
    }

    .node-resource-meta {
      margin-top: 1px;
      font-size: 11px;
    }

    .node-remove-btn {
      height: 24px;
      padding: 0 7px;
      font-size: 11.5px;
    }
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

    &:hover:not(:disabled) {
      background: color-mix(in srgb, var(--ds-brand) 14%, transparent);
      color: var(--ds-brand);
    }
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

.tool-insert-count {
  font-size: 10.5px;
  color: var(--ds-brand);
  font-variant-numeric: tabular-nums;
}

.editor-quota-alert {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 6px 10px;
  border-top: 1px solid var(--ds-error-border);
  background: var(--ds-error-bg);
  color: var(--ds-error);
  font-size: 11.5px;
  line-height: 1.45;

  svg {
    flex-shrink: 0;
  }
}

.footer-quota-chip {
  font-size: 11px;
  color: var(--ds-text-muted);
  white-space: nowrap;

  &.is-warn {
    color: var(--ds-warning);
    font-weight: 500;
  }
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

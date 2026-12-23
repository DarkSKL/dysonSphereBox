<script setup lang="ts">
import {
  AlertCircle,
  ArrowLeft,
  ChevronDown,
  ChevronsLeft,
  Columns2,
  FileArchive,
  FileCode2,
  ImagePlus,
  ListTree,
  Maximize2,
  MoreHorizontal,
  Package,
  PanelRight,
  Save,
  Send,
  Trash2,
} from '@lucide/vue'
import Link from '@tiptap/extension-link'
import Placeholder from '@tiptap/extension-placeholder'
import StarterKit from '@tiptap/starter-kit'
import {EditorContent, useEditor} from '@tiptap/vue-3'
import {useMessage} from 'naive-ui'
import {computed, nextTick, onActivated, onBeforeUnmount, onDeactivated, onMounted, ref, watch} from 'vue'
import {inferAutoCoverPreset, useForumCoverPresets} from '../../composables/forum/useForumCoverPresets'
import {changeForumPostCover} from '../../composables/forum/useForumPostCover'
import type {ForumResolvedCoverState} from '../../types/forum'
import {useForumDraftResources} from '../../composables/forum/useForumDraftResources'
import {useForumBindingSync} from '../../composables/forum/useForumBindingSync'
import {useForumImageDrop, type ForumImageInsertTarget} from '../../composables/forum/useForumImageDrop'
import {formatForumByteLimit, forumLimits} from '../../composables/forum/useForumLimits'
import {accountUser, defaultAvatarUrl, resolveAvatarUrl} from '../../pages/services/account'
import {serverAddressReady, serverEffectiveAddress} from '../../pages/services/server'
import {
  buildForumMediaUrl,
  releaseForumLocalPreviews,
} from '../../services/forum'
import {hasDraggedFiles} from '../../services/wails-file-drop'
import type {
  ForumBlueprintDraft,
  ForumCategory,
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
  isTakenDownSlot,
  countCodexRefs,
  formatCodexToken,
  inspectForumRichMarkdown,
  replaceForumEmbedSlot,
  markdownToTiptapHtml,
  tiptapDocToMarkdown,
} from '../../utils/forum-markdown'
import {formatForumEmojiToken, type ForumEmojiItem} from '../../utils/forum-emojis'
import {
  applyForumSourceStyle,
  countForumStyles,
  forumSourceStyleSelection,
  normalizeForumTextStyle,
  type ForumTextStyleChange,
} from '../../utils/forum-text-style'
import {formatFileSize} from '../../utils/format'
import {
  checkForumPostPrecheck,
  countEffectiveChars,
  DEFAULT_FORUM_PRECHECK,
  resolveModerationThresholds,
  type ModerationFeedback,
} from '../../utils/moderation-feedback'
import {
  studioWidthMode,
  toggleStudioWidthMode,
  type StudioRevisionFeedback,
} from '../../composables/community/useCreatorStudio'
import type {MuteStatus} from '../../types/cocreator'
import {forumColumnsExtensions} from './forum-editor-columns'
import {forumTableExtensions, pasteForumMarkdownTable} from './forum-editor-table'
import ForumBlueprintModal from './forum-blueprint-modal.vue'
import ForumBodyRenderer from './forum-body-renderer.vue'
import ForumCoverPicker from './forum-cover-picker.vue'
import ForumCoverPresetModal from './forum-cover-preset-modal.vue'
import ForumEditorBubbleMenu, {type BubbleSourceAction} from './forum-editor-bubble-menu.vue'
import ForumEditorInspector from './forum-editor-inspector.vue'
import ForumEditorOutline from './forum-editor-outline.vue'
import ForumEditorToolbar, {type SourceFormatPayload} from './forum-editor-toolbar.vue'
import {ForumEmojiNode} from './forum-emoji-node'
import type {ForumCodexRef, ForumEmbedDraft, ForumSurveyDraft, ForumUpdateSurveyInput} from '../../types/forum'
import {stageForumSurveyUpdate} from '../../composables/forum/useForumRichBindings'
import {ForumCodexNode} from './forum-codex-node'
import ForumCodexModal from './forum-codex-modal.vue'
import {ForumEmbedNode} from './forum-embed-node'
import ForumEmbedModal from './forum-embed-modal.vue'
import {ForumSurveyNode} from './forum-survey-node'
import ForumSurveyModal from './forum-survey-modal.vue'
import ForumImagePickerModal from './forum-image-picker-modal.vue'
import {ForumMentionNode, type ForumMentionSuggestState} from './forum-mention-node'
import ForumMentionPicker from './forum-mention-picker.vue'
import type {
  DocAttachmentItem,
  DocEditorMode,
  DocOutlineHeading,
  DocOutlineTab,
  DocPublishCheckItem,
  DocSelectableCategory,
  ForumPostDraftModel,
} from './forum-editor-types'
import {
  extractOutlineFromProseMirrorDoc,
  resolveForumCategoryTone,
} from './forum-editor-types'
import ForumModPickerModal from './forum-mod-picker-modal.vue'
import {ForumResourceNode} from './forum-resource-node'
import ForumSavePickerModal from './forum-save-picker-modal.vue'
import type {ForumSlashActionId} from './forum-slash-commands'
import {ForumSlashExtension, type ForumSlashSuggestState} from './forum-slash-extension'
import ForumSlashMenu from './forum-slash-menu.vue'
import ForumTableControls from './forum-table-controls.vue'
import {ForumStyledCode, ForumTextStyleMark} from './forum-text-style-mark'
import ForumVideoPickerModal from './forum-video-picker-modal.vue'

// =============== 社区论坛发帖与编辑工作台（金山文档风宽屏三栏架构） ===============
// 说明：参考金山文档的轻盈全屏文档体验：顶部双层固定控制区（文档标题操作栏 + 居中单行格式工具条），下方三栏自适应（左侧可折叠目录/附件栏 + 居中无框文档画布 + 宽屏右侧发布设置与检查器）。
// 交互：完整承接新建发帖、草稿续写、已发帖编辑与驳回重提；提供可视化文档编辑、标准 / 宽幅页宽切换、目录点击定位与 Ctrl+S 快捷存草稿。
// 边界：所有提交与草稿状态由父级 useForumState 持有；不暴露底层 [[resource:...]] 语法给可视化作者；窄窗口自动将左右辅助栏转为浮层或折叠态，保证正文写作宽度。

export type {ForumPostDraftModel}

const props = withDefaults(defineProps<{
  readonly draft: ForumPostDraftModel
  readonly resolvedCoverState: ForumResolvedCoverState
  readonly enabledCategories: ForumCategory[]
  readonly backLabel: string
  readonly muteStatus?: MuteStatus | null
  readonly revisionFeedback?: StudioRevisionFeedback | null
  readonly moderationFeedback?: ModerationFeedback | null
  readonly embeddedInStudio?: boolean
  readonly studioActive?: boolean
  readonly actionsTeleportTarget?: string | HTMLElement | null
}>(), {
  revisionFeedback: null,
  moderationFeedback: null,
  embeddedInStudio: false,
  studioActive: true,
  actionsTeleportTarget: null,
})

const emit = defineEmits<{
  (event: 'back'): void
  (event: 'reset'): void
  (event: 'save-draft'): void
  (event: 'submit'): void
  (event: 'retry-load'): void
  (event: 'remove-plain-resource', resourceId: number): void
}>()

const attachmentLimits = computed(() => forumLimits.value.post)
const maxImages = computed(() => attachmentLimits.value.unlimitedResources ? Infinity : attachmentLimits.value.maxImages)
const maxTitleChars = computed(() => forumLimits.value.post.titleMaxChars)
const maxBodyChars = computed(() => forumLimits.value.post.bodyMaxChars)
const maxMentions = computed(() => forumLimits.value.post.maxMentions)
const maxEmojis = computed(() => forumLimits.value.post.maxEmojis)
const maxStyles = computed(() => forumLimits.value.post.maxStyles)
const maxImageBytes = computed(() => forumLimits.value.files.maxImageBytes)
const maxImageSizeLabel = computed(() => formatForumByteLimit(maxImageBytes.value))

const message = useMessage()

// =============== 容器响应式宽度与三栏布局控制 ===============
// 说明：监听编辑器根容器真实宽度（而非仅 window 宽度），以便在应用侧边栏展开/收起时精准适配三栏与工具条密度。
const studioRootRef = ref<HTMLElement | null>(null)
const canvasHostRef = ref<HTMLElement | null>(null)
const canvasScrollRef = ref<HTMLElement | null>(null)
const titleTextareaRef = ref<HTMLTextAreaElement | null>(null)
const coverPickerRef = ref<InstanceType<typeof ForumCoverPicker> | null>(null)

const studioWidth = ref(1440)
const rightUserToggled = ref(false)
const leftOpen = ref(false)
const rightOpen = ref(true)
const outlineTab = ref<DocOutlineTab>('outline')

const widthMode = studioWidthMode

const rightIsOverlay = computed(() => studioWidth.value < 1120)

let resizeObserver: ResizeObserver | null = null

function syncAutoPanelVisibility(width: number): void {
  if (!rightUserToggled.value) {
    rightOpen.value = width >= 1120
  }
}

function toggleLeftPanel(): void {
  leftOpen.value = !leftOpen.value
}

function openOutlineTab(tab: DocOutlineTab): void {
  if (leftOpen.value && outlineTab.value === tab) {
    leftOpen.value = false
    return
  }
  outlineTab.value = tab
  leftOpen.value = true
}

function toggleRightPanel(): void {
  rightUserToggled.value = true
  rightOpen.value = !rightOpen.value
}

function toggleWidthMode(): void {
  toggleStudioWidthMode()
}

// =============== 编辑状态、作者资料与文案映射 ===============
const imageModalOpen = ref(false)
const croppingImageSlot = ref('')
const videoModalOpen = ref(false)
const blueprintModalOpen = ref(false)
const modModalOpen = ref(false)
const saveModalOpen = ref(false)
const embedModalOpen = ref(false)
const editingEmbedSlot = ref('')
const editingEmbedInitial = ref<ForumEmbedDraft | null>(null)
const surveyModalOpen = ref(false)
const editingSurveySlot = ref('')
const editingSurveyInitial = ref<ForumSurveyDraft | null>(null)
const editingSurveyLockedResponses = ref(0)
const codexModalOpen = ref(false)
const coverPresetModalOpen = ref(false)
const quotaHighlightToken = ref(0)
const linkModalOpen = ref(false)
const linkUrlInput = ref('')
const clearConfirmOpen = ref(false)
const activeHeadingId = ref('')
const mentionPickerRef = ref<InstanceType<typeof ForumMentionPicker> | null>(null)
const mentionSuggest = ref<ForumMentionSuggestState>({
  active: false,
  query: '',
  from: 0,
  to: 0,
  coords: {left: 0, top: 0, bottom: 0},
})
const slashMenuRef = ref<InstanceType<typeof ForumSlashMenu> | null>(null)
const slashSuggest = ref<ForumSlashSuggestState>({
  active: false,
  query: '',
  from: 0,
  to: 0,
  coords: {left: 0, top: 0, bottom: 0},
})
const mentionedUserIds = computed(() => (
  isPlainMode.value ? [] : extractMentionedUserIds(props.draft.body || '')
))
const emojiCount = computed(() => (
  isPlainMode.value ? 0 : countForumEmojis(props.draft.body || '')
))
const richSummary = computed(() => (
  isPlainMode.value
    ? {embeds: [] as string[], surveys: [] as string[], codexRefs: 0, invalidBlocks: false}
    : inspectForumRichMarkdown(props.draft.body || '')
))
const embedCount = computed(() => new Set(richSummary.value.embeds).size)
const surveyCount = computed(() => new Set(richSummary.value.surveys).size)
const codexCount = computed(() => richSummary.value.codexRefs)
const styleCount = computed(() => isPlainMode.value ? 0 : countForumStyles(props.draft.body || ''))
const editorMode = ref<DocEditorMode>('wysiwyg')
// 仅用于原稿加载骨架屏估算高度；实际工具栏由 ForumEditorToolbar 依据真实控件总宽精准判定单行/两行。
const skeletonTwoRow = computed(() => studioWidth.value < 1340)
const showSourcePreview = ref(true)
const sourceTextarea = ref<HTMLTextAreaElement | null>(null)
const sourceRange = ref({start: 0, end: 0})
const styleTransaction = ref(0)
const textStyle = computed(() => {
  if (editorMode.value === 'source') {
    const {start, end} = sourceRange.value
    return forumSourceStyleSelection(props.draft.body, start, end).style
  }
  void styleTransaction.value
  return normalizeForumTextStyle(editor.value?.getAttributes('forumTextStyle') ?? {})
})
const outlineHeadings = ref<DocOutlineHeading[]>([])
const isActive = ref(true)
let syncingFromEditor = false
let headingHighlightTimer: ReturnType<typeof setTimeout> | null = null

const isEditing = computed(() => props.draft.editingPostId > 0)
const isPlainMode = computed(() => props.draft.bodyFormat === 'plain')
const titleCharCount = computed(() => Array.from(props.draft.title || '').length)
const bodyCharCount = computed(() => Array.from(props.draft.body || '').length)

const estimatedReadMinutes = computed(() => {
  const plainLen = (props.draft.body || '')
    .replace(/\[\[resource:[^\]]+\]\]/g, '')
    .replace(/^:::(?:columns(?:\[\d{2}:\d{2}\])?|column)?$/gm, '')
    .replace(/[#>*`~\-[\]()]/g, '')
    .replace(/\s+/g, '')
    .length
  if (plainLen === 0) return 0
  return Math.max(1, Math.ceil(plainLen / 380))
})

const authorDisplayName = computed(() => accountUser.value?.nickName || accountUser.value?.userName || '当前创作者')
const authorAvatarUrl = computed(() => {
  const raw = accountUser.value?.headerImg
  if (!raw) return defaultAvatarUrl
  return resolveAvatarUrl(raw, serverEffectiveAddress.value, serverAddressReady.value) || defaultAvatarUrl
})

function handleAvatarError(event: Event): void {
  const img = event.currentTarget as HTMLImageElement | null
  if (img && img.src !== defaultAvatarUrl) img.src = defaultAvatarUrl
}

const statusBadge = computed<{text: string; tone: 'neutral' | 'warn' | 'error' | 'brand'}>(() => {
  if (!isEditing.value) {
    return props.draft.localDraftId > 0
      ? {text: `草稿 #${props.draft.localDraftId}`, tone: 'brand'}
      : {text: '新建帖子', tone: 'neutral'}
  }
  if (props.draft.editingStatus === 'rejected') return {text: '审核未通过', tone: 'error'}
  if (props.draft.editingStatus === 'pending') return {text: '待审修改', tone: 'warn'}
  return {text: '编辑中', tone: 'brand'}
})

const submitLabel = computed(() => {
  if (props.draft.lastError) return '重试提交'
  if (props.draft.editingStatus === 'rejected') return '重新提交审核'
  if (isEditing.value) return '保存修改'
  return '发布帖子'
})

const {coverPresets} = useForumCoverPresets()
const activeCoverUrl = computed(() => props.resolvedCoverState.previewUrl)
const canRestoreCover = computed(() => Boolean(
  (props.draft.editingOriginalCoverId || props.draft.editingOriginalCoverPreset) && props.draft.coverAction !== 'keep',
))

const autoCoverPresetId = computed(() => {
  const kinds: string[] = []
  for (const item of attachmentItems.value) {
    if (!item.isTakenDown && item.kind !== 'unknown' && item.kind !== 'image') {
      kinds.push(item.kind)
    }
  }
  return inferAutoCoverPreset(kinds, selectedCategory.value?.code)
})

const recommendedCoverGroup = computed(() => {
  const matched = coverPresets.value.find((item) => item.id === autoCoverPresetId.value)
  if (matched?.group) return matched.group
  if (autoCoverPresetId.value.startsWith('blueprint-')) return 'blueprint'
  if (autoCoverPresetId.value.startsWith('video-')) return 'video'
  if (autoCoverPresetId.value.startsWith('mod-')) return 'mod'
  if (autoCoverPresetId.value.startsWith('save-')) return 'save'
  return 'general'
})

const selectableCategories = computed<DocSelectableCategory[]>(() => {
  const list: DocSelectableCategory[] = props.enabledCategories.map((item) => ({
    id: item.id,
    name: item.name,
    code: item.code,
    sort: item.sort,
  }))
  const orig = props.draft.editingOriginalCategory
  if (isEditing.value && orig && orig.id > 0 && !list.some((item) => item.id === orig.id)) {
    list.unshift({
      id: orig.id,
      name: `${orig.name}（原分类，已停用）`,
      code: orig.code,
      sort: orig.sort,
      disabledHint: true,
    })
  }
  return list
})

const selectedCategory = computed(() => (
  selectableCategories.value.find((item) => item.id === props.draft.categoryId) ?? null
))

const categoryDropdownOptions = computed(() => selectableCategories.value.map((item) => ({
  label: item.name,
  key: item.id,
})))

const moreMenuOptions = [
  {label: '清空当前草稿内容', key: 'clear'},
]

const pickerResetKey = computed(() => `${props.draft.editingPostId}:${props.draft.localDraftId}:${props.draft.requestId}`)

const croppingImageFile = computed<ForumSelectedLocalFile | null>(() => (
  croppingImageSlot.value ? props.draft.bindings.images[croppingImageSlot.value] ?? null : null
))

// =============== 正文与本地附件实时同步（不在正文即直接删除） ===============
// 说明：当用户在可视化编辑器退格/删除或源码中删去 [[resource:...]] 标记时，自动移除对应本地附件绑定；
//       保留轻量会话撤销暂存，以便 Ctrl+Z 立即恢复，且不残留任何未插入正文附件。
const {
  stashAndRemoveBinding,
  discardStashedSlot,
  appendResources,
  appendEmbed,
  appendSurvey,
  clearStash,
} = useForumBindingSync({
  getBody: () => props.draft.body || '',
  getBindings: () => props.draft.bindings,
  enabled: () => !isPlainMode.value && !props.draft.loadingEditDetail && !props.draft.editLoadError,
  allowPostOnlyResources: true,
  getResetKey: () => pickerResetKey.value,
})

// =============== 资源引用统计、附件列表与发布前实时检查 ===============
const referencedSlots = computed(() => new Set(extractReferencedResourceSlots(props.draft.body || '')))

const activeRemoteResources = computed<Array<{slot: string; resource: ForumResource}>>(() => {
  const remoteMap = props.draft.bindings.remote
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
const imageCount = computed(() => Object.keys(props.draft.bindings.images).length + remoteImageCount.value)
const remoteVideoCount = computed(() => activeRemoteResources.value.filter((item) => item.resource.type === 'video').length)
const remoteBlueprintCount = computed(() => activeRemoteResources.value.filter((item) => item.resource.type === 'blueprint').length)
const remoteModCount = computed(() => activeRemoteResources.value.filter((item) => item.resource.type === 'mod').length)
const remoteSaveCount = computed(() => activeRemoteResources.value.filter((item) => item.resource.type === 'save').length)

const videoCount = computed(() => Object.keys(props.draft.bindings.videos).length + remoteVideoCount.value)
const blueprintCount = computed(() => Object.keys(props.draft.bindings.blueprints).length + remoteBlueprintCount.value)
const modCount = computed(() => Object.keys(props.draft.bindings.mods).length + remoteModCount.value)
const saveCount = computed(() => Object.keys(props.draft.bindings.saves).length + remoteSaveCount.value)

const activeRemoteVideo = computed(() => activeRemoteResources.value.find((item) => item.resource.type === 'video')?.resource ?? null)
const activeRemoteBlueprint = computed(() => activeRemoteResources.value.find((item) => item.resource.type === 'blueprint')?.resource ?? null)
const activeRemoteMod = computed(() => activeRemoteResources.value.find((item) => item.resource.type === 'mod')?.resource ?? null)
const activeRemoteSave = computed(() => activeRemoteResources.value.find((item) => item.resource.type === 'save')?.resource ?? null)

const hasVideo = computed(() => videoCount.value > 0)
const hasBlueprint = computed(() => blueprintCount.value > 0)
const hasMod = computed(() => modCount.value > 0)
const hasSave = computed(() => saveCount.value > 0)

const videoLabel = computed(() => Object.values(props.draft.bindings.videos)[0]?.name || activeRemoteVideo.value?.name || '')
const blueprintLabel = computed(() => Object.values(props.draft.bindings.blueprints)[0]?.name || activeRemoteBlueprint.value?.name || '')
const modLabel = computed(() => Object.values(props.draft.bindings.mods)[0]?.label || activeRemoteMod.value?.name || '')
const saveLabel = computed(() => Object.values(props.draft.bindings.saves)[0]?.name || activeRemoteSave.value?.name || '')

const utf8Encoder = new TextEncoder()
function measureUtf8Bytes(text?: string): number {
  return text ? utf8Encoder.encode(text).length : 0
}

function normalizeResourceKind(type: string): DocAttachmentItem['kind'] {
  if (type === 'image' || type === 'video' || type === 'blueprint' || type === 'mod' || type === 'save') return type
  return 'unknown'
}

const attachmentItems = computed<DocAttachmentItem[]>(() => {
  const items: DocAttachmentItem[] = []
  if (isPlainMode.value) {
    for (const res of props.draft.plainKeepResources) {
      const isTs = res.source === 'thunderstore'
      items.push({
        slot: String(res.id),
        kind: normalizeResourceKind(res.type),
        label: res.name || resourceKindLabel(res.type),
        detail: (res.size ?? 0) > 0 ? formatFileSize(res.size ?? 0) : resourceKindLabel(res.type),
        sourceLabel: isTs ? 'Thunderstore' : '已上传',
        sizeBytes: isTs ? 0 : (res.size ?? 0),
        quotaFree: isTs,
        referenced: true,
        isRemote: true,
      })
    }
    return items
  }

  for (const [slot, file] of Object.entries(props.draft.bindings.images)) {
    if (file) {
      items.push({
        slot,
        kind: 'image',
        label: file.name,
        detail: `本地图片 · ${formatFileSize(file.size)}`,
        sourceLabel: '本地图片',
        sizeBytes: file.size,
        referenced: referencedSlots.value.has(slot),
        isRemote: false,
        previewUrl: file.previewUrl,
      })
    }
  }
  for (const [slot, item] of Object.entries(props.draft.bindings.videos)) {
    items.push({
      slot,
      kind: 'video',
      label: item.name,
      detail: `MP4 视频 · ${formatFileSize(item.size)}`,
      sourceLabel: 'MP4 视频',
      sizeBytes: item.size,
      referenced: referencedSlots.value.has(slot),
      isRemote: false,
    })
  }
  for (const [slot, item] of Object.entries(props.draft.bindings.blueprints)) {
    const inlineBytes = item.mode === 'inline' ? measureUtf8Bytes(item.blueprintCode) : 0
    const sizeBytes = item.mode === 'file' ? (item.file?.size ?? 0) : inlineBytes
    items.push({
      slot,
      kind: 'blueprint',
      label: item.name,
      detail: item.mode === 'file'
        ? `蓝图文件 · ${formatFileSize(sizeBytes)}`
        : `内联编码 · ${formatFileSize(sizeBytes)}`,
      sourceLabel: item.mode === 'file' ? 'TXT 文件' : '内联编码',
      sizeBytes,
      referenced: referencedSlots.value.has(slot),
      isRemote: false,
    })
  }
  for (const [slot, item] of Object.entries(props.draft.bindings.mods)) {
    const isTs = item.mode === 'thunderstore'
    items.push({
      slot,
      kind: 'mod',
      label: item.label,
      detail: item.mode === 'file'
        ? `模组压缩包 · ${formatFileSize(item.file?.size ?? 0)}`
        : `Thunderstore${item.version ? ` v${item.version}` : ''}`,
      sourceLabel: isTs ? (item.version ? `Thunderstore v${item.version}` : 'Thunderstore') : 'ZIP 压缩包',
      sizeBytes: isTs ? 0 : (item.file?.size ?? 0),
      quotaFree: isTs,
      referenced: referencedSlots.value.has(slot),
      isRemote: false,
    })
  }
  for (const [slot, item] of Object.entries(props.draft.bindings.saves)) {
    items.push({
      slot,
      kind: 'save',
      label: item.name,
      detail: `主存档 · ${formatFileSize(item.size)}`,
      sourceLabel: 'DSV 存档',
      sizeBytes: item.size,
      referenced: referencedSlots.value.has(slot),
      isRemote: false,
    })
  }

  for (const {slot, resource} of activeRemoteResources.value) {
    const kind = normalizeResourceKind(resource.type)
    const isTs = resource.source === 'thunderstore'
    const sizeBytes = isTs ? 0 : (resource.size || (resource.source === 'inline' ? measureUtf8Bytes(resource.blueprintCode) : 0))
    const sourceLabel = isTs
      ? (resource.version ? `Thunderstore v${resource.version}` : 'Thunderstore')
      : resource.source === 'inline'
        ? '已存内联'
        : '已上传'
    items.push({
      slot,
      kind,
      label: resource.name || `已有${resourceKindLabel(resource.type)}`,
      detail: sizeBytes > 0 ? `${sourceLabel} · ${formatFileSize(sizeBytes)}` : sourceLabel,
      sourceLabel,
      sizeBytes,
      quotaFree: isTs,
      referenced: true,
      isRemote: true,
      previewUrl: kind === 'image' ? buildForumMediaUrl(resource.id) : undefined,
    })
  }

  for (const slot of referencedSlots.value) {
    if (isTakenDownSlot(slot, props.draft.bindings)) {
      items.push({
        slot,
        kind: 'unknown',
        label: `已下架资源 #${slot}`,
        detail: '需移除后再提交',
        sourceLabel: '已下架',
        referenced: true,
        isRemote: true,
        isTakenDown: true,
      })
    }
  }

  return items
})

const {resourceError, quotaPreflight, thunderstoreCount} = useForumDraftResources(props.draft, false, () => props.resolvedCoverState)

// =============== 审核修改指引与发布前实时自检 ===============
// 说明：承接驳回回执带入的 revisionFeedback，并结合 forumLimits.precheck 实时计算标题与正文有效字符底线；
//       草稿保存完全不拦截，所有自检、警告、禁言与审核回复统一收拢至右侧「发布检查」面板内。
watch(() => props.moderationFeedback, (next) => {
  if (next) {
    rightOpen.value = true
    rightUserToggled.value = true
  }
})

const effectiveRevisionFeedback = computed<StudioRevisionFeedback | null>(() => {
  const carried = props.revisionFeedback
  if (carried && (carried.reviewReason?.trim() || carried.suggestions?.length || carried.issueTags?.length)) {
    return carried
  }
  if (isEditing.value && props.draft.editingStatus === 'rejected') {
    return {
      reviewReason: props.draft.editingReviewReason?.trim() || '请根据社区规范修改内容后重新提交审核。',
      rejectKind: carried?.rejectKind,
      suggestions: carried?.suggestions ?? [],
      issueTags: carried?.issueTags ?? [],
    }
  }
  return null
})

const precheckLimits = computed(() => resolveModerationThresholds(DEFAULT_FORUM_PRECHECK, forumLimits.value.precheck))
const hasAnyPostResource = computed(() => (
  isPlainMode.value ? props.draft.plainKeepResources.length > 0 : attachmentItems.value.length > 0
))
const titleEffectiveChars = computed(() => countEffectiveChars(props.draft.title.trim()))
const bodyEffectiveChars = computed(() => countEffectiveChars(props.draft.body || ''))
const requiredBodyMinChars = computed(() => (
  hasAnyPostResource.value ? precheckLimits.value.postBodyWithResourceMinChars : precheckLimits.value.postBodyMinChars
))
const livePrecheck = computed<ModerationFeedback | null>(() => checkForumPostPrecheck({
  title: props.draft.title.trim(),
  body: props.draft.body || '',
  hasResource: hasAnyPostResource.value,
}, forumLimits.value.precheck))

const publishChecks = computed<DocPublishCheckItem[]>(() => {
  const titleTrimmed = props.draft.title.trim()
  const minTitle = precheckLimits.value.postTitleMinChars
  const titleCheck: DocPublishCheckItem = !titleTrimmed
    ? {key: 'title', label: '帖子标题', detail: `请输入标题（至少 ${minTitle} 个有效字符）`, status: 'pending'}
    : titleCharCount.value > maxTitleChars.value
      ? {key: 'title', label: '帖子标题', detail: `已超出上限（${titleCharCount.value}/${maxTitleChars.value}）`, status: 'error'}
      : titleEffectiveChars.value < minTitle
        ? {
            key: 'title',
            label: '帖子标题',
            detail: `还需 ${minTitle - titleEffectiveChars.value} 个有效字符（当前 ${titleEffectiveChars.value}/${minTitle}）`,
            status: props.moderationFeedback?.fields.includes('title') ? 'error' : 'pending',
          }
        : {key: 'title', label: '帖子标题', detail: `已填写 ${titleCharCount.value} / ${maxTitleChars.value} 字`, status: 'ok'}

  const catCheck: DocPublishCheckItem = selectedCategory.value
    ? {key: 'category', label: '发布板块', detail: selectedCategory.value.name, status: 'ok'}
    : {key: 'category', label: '发布板块', detail: '请选择所属板块', status: 'pending'}

  const bodyTrimmed = props.draft.body.trim()
  const minBody = requiredBodyMinChars.value
  const bodyCheck: DocPublishCheckItem = !bodyTrimmed
    ? {key: 'body', label: '正文内容', detail: `请编写帖子正文（至少 ${minBody} 个有效字符）`, status: 'pending'}
    : bodyCharCount.value > maxBodyChars.value
      ? {key: 'body', label: '正文内容', detail: `已超出上限（${bodyCharCount.value}/${maxBodyChars.value}）`, status: 'error'}
      : bodyEffectiveChars.value < minBody
        ? {
            key: 'body',
            label: '正文内容',
            detail: `还需 ${minBody - bodyEffectiveChars.value} 个有效字符（当前 ${bodyEffectiveChars.value}/${minBody}）`,
            status: props.moderationFeedback?.fields.includes('body') ? 'error' : 'pending',
          }
        : {key: 'body', label: '正文内容', detail: `${bodyCharCount.value} / ${maxBodyChars.value} 字符`, status: 'ok'}

  const checks: DocPublishCheckItem[] = [titleCheck, catCheck, bodyCheck]

  if (quotaPreflight.value.exceeded) {
    const over = quotaPreflight.value.projectedBytes - quotaPreflight.value.limitBytes
    checks.push({
      key: 'quota',
      label: '存储配额校验',
      detail: `预计超出 ${formatFileSize(over)}，点击定位配额详情`,
      status: 'error',
    })
  } else if (resourceError.value) {
    checks.push({key: 'resources', label: '正文资源校验', detail: resourceError.value, status: 'error'})
  } else if (!isPlainMode.value) {
    checks.push({
      key: 'resources', label: '正文资源校验',
      detail: attachmentItems.value.length > 0 ? `已正常嵌入 ${attachmentItems.value.length} 项资源` : '无异常占位',
      status: 'ok',
    })
  }

  if (!isPlainMode.value) {
    if (mentionedUserIds.value.length > maxMentions.value) {
      checks.push({
        key: 'mentions',
        label: '提及用户上限',
        detail: `已提及 ${mentionedUserIds.value.length} 人，超出最多 ${maxMentions.value} 人上限`,
        status: 'error',
      })
    }

    if (emojiCount.value > maxEmojis.value) {
      checks.push({
        key: 'emojis',
        label: '表情数量上限',
        detail: `已使用 ${emojiCount.value} 个表情，超出最多 ${maxEmojis.value} 个上限`,
        status: 'error',
      })
    }
    if (styleCount.value > maxStyles.value) {
      checks.push({
        key: 'textStyles',
        label: '文字样式上限',
        detail: `已使用 ${styleCount.value} 处样式，最多 ${maxStyles.value} 处，请精简正文样式`,
        status: 'error',
      })
    }
  }

  return checks
})

const hasCheckError = computed(() => publishChecks.value.some((item) => item.status === 'error'))
const warningAttachmentCount = computed(() => (
  attachmentItems.value.filter((item) => item.isTakenDown).length
))

// =============== TipTap 文档编辑器实例与大纲同步 ===============
function refreshOutline(): void {
  if (isPlainMode.value || !editor.value) {
    outlineHeadings.value = []
    activeHeadingId.value = ''
    return
  }
  outlineHeadings.value = extractOutlineFromProseMirrorDoc(editor.value.state.doc)
  syncActiveHeadingFromSelection()
}

function syncActiveHeadingFromSelection(): void {
  const ed = editor.value
  if (!ed || !outlineHeadings.value.length) return
  const cursorPos = ed.state.selection.from
  let matched = outlineHeadings.value[0].id
  for (const item of outlineHeadings.value) {
    if (typeof item.pos === 'number' && item.pos <= cursorPos) {
      matched = item.id
    } else if (typeof item.pos === 'number' && item.pos > cursorPos) {
      break
    }
  }
  activeHeadingId.value = matched
}

const editor = useEditor({
  content: markdownToTiptapHtml(props.draft.body || '', props.draft.editingMentions, !isPlainMode.value),
  editable: !props.draft.submitting,
  editorProps: {
    transformPastedHTML(html: string): string {
      return html
        .replace(/<img\b[^>]*>/gi, '')
        .replace(/\sdata-forum-resource(?:\s*=\s*(?:"[^"]*"|'[^']*'|[^\s>]+))?/gi, '')
        .replace(/\sdata-forum-mention(?:\s*=\s*(?:"[^"]*"|'[^']*'|[^\s>]+))?/gi, '')
    },
    // 外部文件拖入时接管 ProseMirror 默认落盘行为，避免插入原始文本或链接，同时保持冒泡给画布与 Wails 路径解析器。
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
      if (handleCanvasImagePaste(event, target)) return true
      return pasteForumMarkdownTable(view, event, !isPlainMode.value)
    },
  },
  extensions: [
    StarterKit.configure({
      heading: {levels: [1, 2, 3, 4]},
      code: false,
    }),
    ForumStyledCode,
    ForumTextStyleMark,
    ...forumTableExtensions,
    ...forumColumnsExtensions,
    Link.configure({
      openOnClick: false,
      autolink: true,
      protocols: ['http', 'https'],
      HTMLAttributes: {
        rel: 'noopener noreferrer',
      },
    }),
    Placeholder.configure({
      placeholder: '开始正文写作，输入 / 唤起快捷指令、输入 @ 提及社区用户，支持拖入或粘贴图片，或通过上方工具栏插入蓝图、模组与存档…',
    }),
    ForumResourceNode.configure({
      getBindings: () => props.draft.bindings,
      onCropSlot: (slot) => openCropForExistingImage(slot),
    }),
    ForumMentionNode.configure({
      onSuggestChange: (state) => {
        mentionSuggest.value = state
      },
      onSuggestKeyDown: (event) => mentionPickerRef.value?.handleKeyDown(event) ?? false,
    }),
    ForumSlashExtension.configure({
      onSuggestChange: (state) => {
        slashSuggest.value = state
      },
      onSuggestKeyDown: (event) => {
        if (mentionSuggest.value.active) return false
        return slashMenuRef.value?.handleKeyDown(event) ?? false
      },
    }),
    ForumEmojiNode,
    ForumCodexNode,
    ForumEmbedNode.configure({
      getBindings: () => props.draft.bindings,
      onEditSlot: (slot) => openEditEmbedModal(slot),
    }),
    ForumSurveyNode.configure({
      getBindings: () => props.draft.bindings,
      onEditSlot: (slot) => openEditSurveyModal(slot),
    }),
  ],
  onCreate: () => {
    refreshOutline()
  },
  onTransaction: () => { styleTransaction.value++ },
  onUpdate: ({editor: instance}) => {
    if (editorMode.value === 'source') return
    syncingFromEditor = true
    props.draft.body = tiptapDocToMarkdown(instance.getJSON(), true)
    outlineHeadings.value = extractOutlineFromProseMirrorDoc(instance.state.doc)
    syncActiveHeadingFromSelection()
    void nextTick(() => {
      syncingFromEditor = false
    })
  },
  onSelectionUpdate: () => {
    syncActiveHeadingFromSelection()
  },
})

watch(() => props.draft.submitting, (disabled) => {
  editor.value?.setEditable(!disabled)
  if (disabled) {
    mentionSuggest.value = {...mentionSuggest.value, active: false}
    slashSuggest.value = {...slashSuggest.value, active: false}
  }
})

// =============== 正文内联 @ 提及选择 ===============
function handleSelectMention(candidate: ForumMentionCandidate): void {
  const instance = editor.value
  if (!instance || isPlainMode.value) return
  const currentIds = mentionedUserIds.value
  if (!currentIds.includes(candidate.userId) && currentIds.length >= maxMentions.value) {
    message.warning(`帖子正文最多提及 ${maxMentions.value} 位不同用户`)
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

function handleTriggerMention(): void {
  if (props.draft.submitting || isPlainMode.value) return
  editor.value?.chain().focus().triggerForumMention().run()
}

// =============== 正文插入本地表情 ===============
// 供工具栏和配置弹窗调用，插入命令与绑定在同一编辑事务内落定。
function insertCodex(ref: ForumCodexRef): boolean {
  if (isPlainMode.value || props.draft.loadingEditDetail || props.draft.submitting || countCodexRefs(props.draft.body) >= attachmentLimits.value.maxCodexRefs) return false
  if (editorMode.value === 'source') {
    const token = formatCodexToken(ref)
    if (!token) return false
    const {start, end} = readSourceSelection()
    replaceSourceRange(start, end, token)
    return true
  }
  return editor.value?.chain().focus().insertForumCodex(ref).run() ?? false
}

function insertEmbed(input: ForumEmbedDraft): boolean {
  if (isPlainMode.value || props.draft.loadingEditDetail || props.draft.submitting) return false
  return appendEmbed(input, slot => {
    if (editorMode.value === 'source') return insertSourceSlotBlock('[[embed:' + slot + ']]')
    return editor.value?.chain().focus().insertForumEmbed(slot).run() ?? false
  })
}

function insertSurvey(input: ForumSurveyDraft): boolean {
  if (isPlainMode.value || props.draft.loadingEditDetail || props.draft.submitting) return false
  return appendSurvey(input, slot => {
    if (editorMode.value === 'source') return insertSourceSlotBlock('[[survey:' + slot + ']]')
    return editor.value?.chain().focus().insertForumSurvey(slot).run() ?? false
  })
}

/** 更改网页时分配新槽位，旧资料随旧编号的最后一次引用被删除。 */
function replaceEmbed(original: string, input: ForumEmbedDraft): boolean {
  if (isPlainMode.value || props.draft.loadingEditDetail || props.draft.submitting) return false
  return appendEmbed(input, slot => {
    if (editorMode.value === 'source') {
      const body = replaceForumEmbedSlot(props.draft.body, original, slot)
      if (body === props.draft.body) return false
      props.draft.body = body
      return true
    }
    const instance = editor.value
    if (!instance) return false
    const positions: {from: number; to: number}[] = []
    instance.state.doc.descendants((node, from) => {
      if (node.type.name === 'forumEmbed' && node.attrs.slot === original) positions.push({from, to: from + node.nodeSize})
    })
    if (!positions.length) return false
    const chain = instance.chain()
    for (const range of positions.reverse()) chain.insertContentAt(range, {type: 'forumEmbed', attrs: {slot}})
    return chain.run()
  }, original)
}

function updateSurvey(input: ForumUpdateSurveyInput): boolean {
  if (isPlainMode.value || props.draft.loadingEditDetail || props.draft.submitting) return false
  return stageForumSurveyUpdate(props.draft.bindings, input)
}

// =============== 富交互配置弹窗（内联页面 / 收集表 / 游戏图鉴） ===============
function openEmbedModal(): void {
  if (props.draft.submitting || isPlainMode.value) return
  if (attachmentLimits.value.maxEmbeds <= 0) {
    message.warning('当前服务器暂未开放内联页面功能')
    return
  }
  if (embedCount.value >= attachmentLimits.value.maxEmbeds) {
    message.warning(`每篇帖子最多插入 ${attachmentLimits.value.maxEmbeds} 个内联页面`)
    return
  }
  editingEmbedSlot.value = ''
  editingEmbedInitial.value = null
  embedModalOpen.value = true
}

function openEditEmbedModal(slot: string): void {
  if (props.draft.submitting || isPlainMode.value) return
  const existing = props.draft.bindings.embeds[slot] ?? props.draft.bindings.remoteEmbeds[slot]
  if (!existing) return
  editingEmbedSlot.value = slot
  editingEmbedInitial.value = {
    url: existing.url,
    title: existing.title,
    widthMode: existing.widthMode,
    height: existing.height,
  }
  embedModalOpen.value = true
}

function handleConfirmEmbed(draftInput: ForumEmbedDraft, slot: string): void {
  const ok = slot ? replaceEmbed(slot, draftInput) : insertEmbed(draftInput)
  if (!ok) {
    message.warning(slot ? '更新内联页面配置失败，请检查网址和配额限制。' : '请在正文顶层空白行或普通段落处插入内联页面（不支持在列表、表格、双栏或代码块内嵌套）。')
  }
}

function openSurveyModal(): void {
  if (props.draft.submitting || isPlainMode.value) return
  if (attachmentLimits.value.maxSurveys <= 0) {
    message.warning('当前服务器暂未开放数据统计收集表功能')
    return
  }
  if (surveyCount.value >= attachmentLimits.value.maxSurveys) {
    message.warning(`每篇帖子最多插入 ${attachmentLimits.value.maxSurveys} 份数据统计收集表`)
    return
  }
  editingSurveySlot.value = ''
  editingSurveyInitial.value = null
  editingSurveyLockedResponses.value = 0
  surveyModalOpen.value = true
}

function openEditSurveyModal(slot: string): void {
  if (props.draft.submitting || isPlainMode.value) return
  const local = props.draft.bindings.surveys[slot]
  if (local) {
    editingSurveySlot.value = slot
    editingSurveyInitial.value = {...local, options: local.options.map((item) => ({...item}))}
    editingSurveyLockedResponses.value = 0
    surveyModalOpen.value = true
    return
  }
  const remote = props.draft.bindings.remoteSurveys[slot]
  if (!remote) return
  const staged = props.draft.bindings.surveyUpdates.find((item) => String(item.id) === slot)
  editingSurveySlot.value = slot
  editingSurveyInitial.value = {
    title: staged?.title ?? remote.title,
    description: staged?.description ?? remote.description,
    questionType: staged?.questionType ?? remote.questionType,
    maxChoices: staged?.maxChoices ?? remote.maxChoices,
    defaultChart: staged?.defaultChart ?? remote.defaultChart,
    options: (staged?.options ?? remote.options).map((item) => ({...item})),
    allowChange: staged?.allowChange ?? remote.allowChange,
    resultVisibility: staged?.resultVisibility ?? remote.resultVisibility,
    deadline: staged?.deadline !== undefined ? staged.deadline : remote.deadline,
  }
  editingSurveyLockedResponses.value = remote.responseCount
  surveyModalOpen.value = true
}

function handleConfirmSurvey(draftInput: ForumSurveyDraft, slot: string): void {
  if (!slot) {
    if (!insertSurvey(draftInput)) {
      message.warning('请在正文顶层空白行或普通段落处插入收集表（不支持在列表、表格、双栏或代码块内嵌套）。')
    }
    return
  }
  if (props.draft.bindings.surveys[slot]) {
    props.draft.bindings.surveys[slot] = {
      ...draftInput,
      options: draftInput.options.map((item) => ({...item})),
    }
    return
  }
  const remote = props.draft.bindings.remoteSurveys[slot]
  if (!remote) return
  const payload: ForumUpdateSurveyInput = remote.responseCount > 0
    ? {
        id: remote.id,
        title: draftInput.title,
        description: draftInput.description,
        defaultChart: draftInput.defaultChart,
        allowChange: draftInput.allowChange,
        resultVisibility: draftInput.resultVisibility,
        deadline: draftInput.deadline ?? null,
      }
    : {
        id: remote.id,
        title: draftInput.title,
        description: draftInput.description,
        questionType: draftInput.questionType,
        maxChoices: draftInput.maxChoices,
        defaultChart: draftInput.defaultChart,
        options: draftInput.options.map((item) => ({...item})),
        allowChange: draftInput.allowChange,
        resultVisibility: draftInput.resultVisibility,
        deadline: draftInput.deadline ?? null,
      }
  if (!updateSurvey(payload)) {
    message.warning('更新收集表失败，请检查配置项或确认题型结构是否已锁定。')
  }
}

function openCodexModal(): void {
  if (props.draft.submitting || isPlainMode.value) return
  if (attachmentLimits.value.maxCodexRefs <= 0) {
    message.warning('当前服务器暂未开放游戏图鉴引用功能')
    return
  }
  if (codexCount.value >= attachmentLimits.value.maxCodexRefs) {
    message.warning(`帖子正文最多引用 ${attachmentLimits.value.maxCodexRefs} 个游戏图鉴`)
    return
  }
  codexModalOpen.value = true
}

function handleSelectCodex(ref: ForumCodexRef): void {
  if (!insertCodex(ref)) {
    message.warning(`插入图鉴失败，可能已达到最多 ${attachmentLimits.value.maxCodexRefs} 个引用上限。`)
  }
}

defineExpose({insertCodex, insertEmbed, replaceEmbed, insertSurvey, updateSurvey})

function handleSelectEmoji(emoji: ForumEmojiItem): void {
  if (props.draft.submitting || isPlainMode.value) return
  if (emojiCount.value >= maxEmojis.value) {
    message.warning(`帖子正文最多使用 ${maxEmojis.value} 个表情`)
    return
  }
  const token = formatForumEmojiToken(emoji.key)
  if (!token) return
  if (editorMode.value === 'source') {
    const {start, end} = readSourceSelection()
    replaceSourceRange(start, end, token)
    return
  }
  editor.value?.chain().focus().insertForumEmoji(emoji.key).run()
}

// =============== 正文内联 `/` 快捷指令执行 ===============
function consumeSlashRange(): {from: number; to: number} | null {
  if (!slashSuggest.value.active) return null
  const range = {from: slashSuggest.value.from, to: slashSuggest.value.to}
  slashSuggest.value = {...slashSuggest.value, active: false}
  return range
}

function handleDismissSlash(): void {
  editor.value?.commands.dismissForumSlash()
  slashSuggest.value = {...slashSuggest.value, active: false}
}

function handleSlashEmoji(emoji: ForumEmojiItem): void {
  const instance = editor.value
  if (!instance || props.draft.submitting || isPlainMode.value) return
  if (emojiCount.value >= maxEmojis.value) {
    message.warning(`帖子正文最多使用 ${maxEmojis.value} 个表情`)
    return
  }
  const range = consumeSlashRange()
  if (range) {
    instance.chain().focus().deleteRange(range).insertContent({type: 'forumEmoji', attrs: {key: emoji.key}}).run()
  } else {
    instance.chain().focus().insertForumEmoji(emoji.key).run()
  }
}

function handleSlashTextStyle(change: ForumTextStyleChange): void {
  const instance = editor.value
  if (!instance || props.draft.submitting || isPlainMode.value) return
  const range = consumeSlashRange()
  const chain = instance.chain().focus()
  if (range) chain.deleteRange(range)
  chain.updateForumTextStyle(change).run()
}

function handleSlashCommand(id: ForumSlashActionId): void {
  const instance = editor.value
  if (!instance || props.draft.submitting || isPlainMode.value) return
  const range = consumeSlashRange()

  const deleteSlashOnly = (): void => {
    if (range) {
      instance.chain().focus().deleteRange(range).run()
    }
  }

  switch (id) {
    case 'insert-image':
      deleteSlashOnly()
      void handleInsertImages()
      return
    case 'insert-table':
      deleteSlashOnly()
      if (instance.isActive('table')) {
        message.info('当前已在表格内，暂不支持嵌套表格')
        return
      }
      instance.chain().focus().insertTable({rows: 3, cols: 3, withHeaderRow: true}).run()
      return
    case 'insert-columns':
      deleteSlashOnly()
      if (instance.isActive('forumColumns')) {
        message.info('当前已在双栏排版内，暂不支持嵌套分栏')
        return
      }
      instance.chain().focus().insertForumColumns().run()
      return
    case 'insert-blueprint':
      deleteSlashOnly()
      openBlueprintPicker()
      return
    case 'insert-mod':
      deleteSlashOnly()
      openModPicker()
      return
    case 'insert-save':
      deleteSlashOnly()
      openSavePicker()
      return
    case 'insert-video':
      deleteSlashOnly()
      openVideoPicker()
      return
    case 'insert-link':
      deleteSlashOnly()
      openLinkModal()
      return
    case 'insert-mention':
      // triggerForumMention 读取当前 state.selection，需先提交删除 `/...` 事务后再插入 `@`。
      deleteSlashOnly()
      instance.chain().focus().triggerForumMention().run()
      return
    case 'clear-style': {
      const chain = instance.chain().focus()
      if (range) chain.deleteRange(range)
      chain.updateForumTextStyle(null).run()
      return
    }
    case 'h1':
    case 'h2':
    case 'h3':
    case 'h4': {
      const level = Number(id.slice(1)) as 1 | 2 | 3 | 4
      const chain = instance.chain().focus()
      if (range) chain.deleteRange(range)
      chain.setHeading({level}).run()
      return
    }
    case 'bullet-list': {
      const chain = instance.chain().focus()
      if (range) chain.deleteRange(range)
      chain.toggleBulletList().run()
      return
    }
    case 'ordered-list': {
      const chain = instance.chain().focus()
      if (range) chain.deleteRange(range)
      chain.toggleOrderedList().run()
      return
    }
    case 'blockquote': {
      const chain = instance.chain().focus()
      if (range) chain.deleteRange(range)
      chain.toggleBlockquote().run()
      return
    }
    case 'code-block': {
      const chain = instance.chain().focus()
      if (range) chain.deleteRange(range)
      chain.setCodeBlock().run()
      return
    }
    case 'hr': {
      const chain = instance.chain().focus()
      if (range) chain.deleteRange(range)
      chain.setHorizontalRule().run()
      return
    }
    case 'bold': {
      const chain = instance.chain().focus()
      if (range) chain.deleteRange(range)
      chain.toggleBold().run()
      return
    }
    case 'italic': {
      const chain = instance.chain().focus()
      if (range) chain.deleteRange(range)
      chain.toggleItalic().run()
      return
    }
    case 'strike': {
      const chain = instance.chain().focus()
      if (range) chain.deleteRange(range)
      chain.toggleStrike().run()
      return
    }
    case 'inline-code': {
      const chain = instance.chain().focus()
      if (range) chain.deleteRange(range)
      chain.toggleCode().run()
      return
    }
  }
}

// 外部加载编辑原稿、恢复草稿或清空表单时，将最新 Markdown 同步回可视化文档与大纲。
watch(
  () => [props.draft.body, props.draft.loadingEditDetail, props.draft.bodyFormat, editorMode.value] as const,
  ([nextBody, loading, format, mode]) => {
    if (loading || format !== 'markdown' || syncingFromEditor) {
      refreshOutline()
      return
    }
    const instance = editor.value
    if (!instance) return
    if (mode === 'source') return
    const currentMarkdown = tiptapDocToMarkdown(instance.getJSON(), true)
    if (currentMarkdown !== (nextBody || '')) {
      instance.commands.setContent(markdownToTiptapHtml(nextBody || '', props.draft.editingMentions, true), false)
    }
    refreshOutline()
  },
)

// =============== Markdown 源码选区与格式命令 ===============
// 使用：顶部工具条与划词工具条共用同一组选区与焦点恢复逻辑。
function readSourceSelection(): {start: number; end: number} {
  const input = sourceTextarea.value
  if (input) sourceRange.value = {start: input.selectionStart, end: input.selectionEnd}
  return sourceRange.value
}

function restoreSourceSelection(start: number, end = start): void {
  sourceRange.value = {start, end}
  void nextTick(() => {
    const input = sourceTextarea.value
    if (!input) return
    input.focus({preventScroll: true})
    input.setSelectionRange(start, end)
  })
}

function replaceSourceRange(start: number, end: number, replacement: string, cursor = start + replacement.length, selectedEnd = cursor): void {
  const body = props.draft.body
  props.draft.body = body.slice(0, start) + replacement + body.slice(end)
  restoreSourceSelection(cursor, selectedEnd)
}

function toggleEditorMode(): void {
  if (props.draft.submitting || isPlainMode.value) return
  if (editorMode.value === 'source') {
    editorMode.value = 'wysiwyg'
    void nextTick(() => editor.value?.commands.focus())
  } else {
    mentionSuggest.value = {...mentionSuggest.value, active: false}
    slashSuggest.value = {...slashSuggest.value, active: false}
    editorMode.value = 'source'
    restoreSourceSelection(props.draft.body.length)
  }
}

function handleTextStyle(change: ForumTextStyleChange): void {
  if (props.draft.submitting || isPlainMode.value) return
  if (editorMode.value === 'wysiwyg') {
    editor.value?.chain().focus().updateForumTextStyle(change).run()
    return
  }
  const {start, end} = readSourceSelection()
  const next = applyForumSourceStyle(props.draft.body, start, end, change)
  if (!next) {
    message.warning('请选择同一段落内的正文文字，代码区不支持文字样式')
    return
  }
  props.draft.body = next.markdown
  restoreSourceSelection(next.start, next.end)
}

function handleSourceFormat(action: BubbleSourceAction, payload?: SourceFormatPayload): void {
  if (props.draft.submitting || editorMode.value !== 'source') return
  const {start, end} = payload?.range ?? readSourceSelection()
  const body = props.draft.body
  const selected = body.slice(start, end)
  if (action === 'table') {
    if (!payload?.tableSize) return
    const {rows, cols} = payload.tableSize
    const firstCell = '表头 1'
    const row = (cells: string[]): string => '| ' + cells.join(' | ') + ' |'
    const table = [
      row(Array.from({length: cols}, (_, index) => '表头 ' + (index + 1))),
      row(Array.from({length: cols}, () => '---')),
      ...Array.from({length: rows - 1}, () => row(Array.from({length: cols}, () => ''))),
    ].join('\n')
    const before = body.slice(0, start)
    const after = body.slice(end)
    const leading = !before || before.endsWith('\n\n') ? '' : before.endsWith('\n') ? '\n' : '\n\n'
    const trailing = !after || after.startsWith('\n\n') ? '' : after.startsWith('\n') ? '\n' : '\n\n'
    const cellStart = start + leading.length + 2
    replaceSourceRange(start, end, leading + table + trailing, cellStart, cellStart + firstCell.length)
    return
  }
  if (action === 'columns') {
    const leftPlaceholder = selected || '左栏内容'
    const block = `:::columns\n\n${leftPlaceholder}\n\n:::column\n\n右栏内容\n\n:::`
    const before = body.slice(0, start)
    const after = body.slice(end)
    const leading = !before || before.endsWith('\n\n') ? '' : before.endsWith('\n') ? '\n' : '\n\n'
    const trailing = !after || after.startsWith('\n\n') ? '' : after.startsWith('\n') ? '\n' : '\n\n'
    const leftStart = start + leading.length + ':::columns\n\n'.length
    replaceSourceRange(start, end, leading + block + trailing, leftStart, leftStart + leftPlaceholder.length)
    return
  }
  if (action === 'link') {
    if (!payload?.href) { openLinkModal(); return }
    const label = selected || payload.href
    replaceSourceRange(start, end, `[${label}](${payload.href})`)
    return
  }
  if (action === 'clearFormat') {
    handleTextStyle(null)
    const range = sourceRange.value
    const content = props.draft.body.slice(range.start, range.end)
    const plain = content.replace(/(\*\*|\*|~~|`)([^\n]+?)\1/g, '$2')
    if (plain !== content) replaceSourceRange(range.start, range.end, plain, range.start, range.start + plain.length)
    return
  }
  const delimiter = {bold: '**', italic: '*', strike: '~~', code: '`'}[action as 'bold' | 'italic' | 'strike' | 'code']
  if (delimiter) {
    const selectionStart = start + delimiter.length
    replaceSourceRange(start, end, delimiter + selected + delimiter, selectionStart, selectionStart + selected.length)
    return
  }
  if (action === 'codeBlock' || action === 'hr') {
    const prefix = action === 'codeBlock' ? '\n\n```\n' : '\n\n---\n\n'
    const suffix = action === 'codeBlock' ? '\n```\n\n' : ''
    replaceSourceRange(start, end, prefix + selected + suffix, start + prefix.length)
    return
  }
  const lineStart = start === 0 ? 0 : body.lastIndexOf('\n', start - 1) + 1
  const nextLine = body.indexOf('\n', end)
  const lineEnd = nextLine < 0 ? body.length : nextLine
  const prefixes = {paragraph: '', h1: '# ', h2: '## ', h3: '### ', h4: '#### ', blockquote: '> ', bulletList: '- ', orderedList: '1. '}
  const prefix = prefixes[action as keyof typeof prefixes]
  const lines = body.slice(lineStart, lineEnd).split('\n')
  const replacement = lines.map((line) => prefix + line.replace(/^(?:#{1,6}|>|[-+*]|\d+\.) /, '')).join('\n')
  replaceSourceRange(lineStart, lineEnd, replacement, lineStart, lineStart + replacement.length)
}

watch([() => props.draft.title, leftOpen, rightOpen, widthMode, studioWidth], () => {
  void nextTick(autoResizeTitle)
})

function autoResizeTitle(): void {
  const el = titleTextareaRef.value
  if (!el) return
  el.style.height = 'auto'
  el.style.height = `${Math.max(42, el.scrollHeight)}px`
}

function handleTitleEnter(): void {
  if (editorMode.value === 'source' && sourceTextarea.value) {
    sourceTextarea.value.focus()
    return
  }
  if (isPlainMode.value) return
  editor.value?.commands.focus('start')
}

// =============== 滚动大纲追踪与目录跳转 ===============
function handleCanvasScroll(): void {
  if (!outlineHeadings.value.length || !canvasScrollRef.value) return
  const container = canvasScrollRef.value
  const headingEls = container.querySelectorAll<HTMLElement>(
    '.doc-prosemirror .ProseMirror h1, .doc-prosemirror .ProseMirror h2, .doc-prosemirror .ProseMirror h3, .doc-prosemirror .ProseMirror h4',
  )
  if (!headingEls.length) return

  const containerTop = container.getBoundingClientRect().top
  let activeIdx = 0
  headingEls.forEach((el, idx) => {
    const offset = el.getBoundingClientRect().top - containerTop
    if (offset <= 112) {
      activeIdx = idx
    }
  })
  const matched = outlineHeadings.value[activeIdx]
  if (matched) activeHeadingId.value = matched.id
}

function flashElement(el: HTMLElement): void {
  el.classList.remove('is-outline-flash')
  void el.offsetWidth
  el.classList.add('is-outline-flash')
  if (headingHighlightTimer) clearTimeout(headingHighlightTimer)
  headingHighlightTimer = setTimeout(() => {
    el.classList.remove('is-outline-flash')
  }, 1100)
}

function jumpToHeading(heading: DocOutlineHeading): void {
  activeHeadingId.value = heading.id

  const container = canvasScrollRef.value
  if (!container) return

  const headingEls = container.querySelectorAll<HTMLElement>(
    '.doc-prosemirror .ProseMirror h1, .doc-prosemirror .ProseMirror h2, .doc-prosemirror .ProseMirror h3, .doc-prosemirror .ProseMirror h4',
  )
  const targetEl = headingEls[heading.index]
  if (targetEl) {
    targetEl.scrollIntoView({behavior: 'smooth', block: 'start'})
    flashElement(targetEl)
  }
  if (editor.value && typeof heading.pos === 'number') {
    editor.value.chain().focus().setTextSelection(heading.pos + 1).run()
  }
}

function insertQuickHeading(): void {
  if (props.draft.submitting || isPlainMode.value) return
  if (editorMode.value === 'source') {
    handleSourceFormat('h2')
    return
  }
  editor.value?.chain().focus().toggleHeading({level: 2}).run()
}

function locateAttachmentInBody(slot: string): void {
  const container = canvasScrollRef.value
  if (!container) return
  const escaped = slot.replace(/"/g, '\\"')
  const targetEl = container.querySelector<HTMLElement>(`[data-slot="${escaped}"]`)
  if (targetEl) {
    targetEl.scrollIntoView({behavior: 'smooth', block: 'center'})
    flashElement(targetEl)
  }
}

// =============== 资源插入、移除与槽位同步 ===============
function insertSourceSlotBlock(tagBlock: string, range = readSourceSelection()): boolean {
  const body = props.draft.body || ''
  const start = Math.max(0, Math.min(range.start, body.length))
  const end = Math.max(start, Math.min(range.end, body.length))
  const before = body.slice(0, start)
  const after = body.slice(end)
  const leading = !before || before.endsWith('\n\n') ? '' : before.endsWith('\n') ? '\n' : '\n\n'
  const trailing = !after ? '\n\n' : after.startsWith('\n\n') ? '' : after.startsWith('\n') ? '\n' : '\n\n'
  replaceSourceRange(start, end, leading + tagBlock + trailing)
  return true
}

function insertSlotTags(slots: string[], insertTarget?: ForumImageInsertTarget | null): void {
  const validSlots = slots.filter(Boolean)
  if (!validSlots.length) return
  const tagBlock = validSlots.map((slot) => `[[resource:${slot}]]`).join('\n\n')
  if (editorMode.value === 'source') {
    insertSourceSlotBlock(tagBlock, insertTarget?.sourceRange ?? undefined)
    return
  }

  if (editor.value) {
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
    return
  }

  const current = props.draft.body || ''
  props.draft.body = current.trimEnd() ? `${current.trimEnd()}\n\n${tagBlock}\n` : `${tagBlock}\n`
}

function removeSlotTagFromBody(slot: string): void {
  if (editorMode.value === 'wysiwyg' && editor.value) {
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
      return
    }
  }

  const escaped = slot.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
  const pattern = new RegExp(`^\\s*\\[\\[resource:${escaped}\\]\\]\\s*$`, 'gm')
  props.draft.body = (props.draft.body || '').replace(pattern, '').replace(/\n{3,}/g, '\n\n').trim()
}

function handleRemoveAttachmentItem(item: DocAttachmentItem): void {
  if (isPlainMode.value) {
    const numericId = Number(item.slot)
    if (numericId > 0) emit('remove-plain-resource', numericId)
    return
  }
  if (item.isRemote || item.isTakenDown) {
    removeSlotTagFromBody(item.slot)
    return
  }
  stashAndRemoveBinding(item.slot)
  removeSlotTagFromBody(item.slot)
}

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

// =============== 正文画布外部图片拖入与剪贴板粘贴 ===============
// 说明：支持直接向居中写作画布拖入或在可视化/源码模式下粘贴一张或多张图片并自动插入落点/光标处；
// 边界：裁剪封面或打开资源弹窗时暂停正文图片导入。
const {
  isDragOver: isCanvasImageDragOver,
  isImporting: isCanvasImageImporting,
  remainingSlots: canvasImageRemainingSlots,
  isLimitReached: isCanvasImageLimitReached,
  handleDragEnter: handleCanvasDragEnter,
  handleDragOver: handleCanvasDragOver,
  handleDragLeave: handleCanvasDragLeave,
  handleDrop: handleCanvasDrop,
  handlePaste: handleCanvasImagePaste,
} = useForumImageDrop({
  enabled: () => (
    !props.draft.submitting
    && !isPlainMode.value
    && !props.draft.loadingEditDetail
    && !props.draft.editLoadError
    && !props.draft.croppingCover
    && !imageModalOpen.value
    && !videoModalOpen.value
    && !blueprintModalOpen.value
    && !modModalOpen.value
    && !saveModalOpen.value
    && !embedModalOpen.value
    && !surveyModalOpen.value
    && !codexModalOpen.value
    && !linkModalOpen.value
    && !clearConfirmOpen.value
  ),
  getFreeSlots: remainingImageCount,
  getMaxImages: () => maxImages.value,
  getMaxImageBytes: () => maxImageBytes.value,
  resolveDropPos: (clientX, clientY) => {
    if (editorMode.value === 'source') return null
    const view = editor.value?.view
    if (!view) return null
    return view.posAtCoords({left: clientX, top: clientY})?.pos ?? null
  },
  onInsertFiles: (files, insertTarget) => bindAndInsertImages(files, insertTarget),
})

function handleSourcePaste(event: ClipboardEvent): void {
  handleCanvasImagePaste(event, {sourceRange: readSourceSelection()})
}

function handleInsertImages(): void {
  if (props.draft.submitting || isPlainMode.value) return
  if (!remainingImageCount()) {
    message.warning(`最多只能插入 ${maxImages.value} 张图片`)
    return
  }
  croppingImageSlot.value = ''
  imageModalOpen.value = true
}

function openCropForExistingImage(slot: string): void {
  if (props.draft.submitting || isPlainMode.value) return
  if (!isImageResourceSlot(slot) || !props.draft.bindings.images[slot]) return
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
    const prevFile = props.draft.bindings.images[targetSlot]
    if (prevFile?.previewToken && prevFile.previewToken !== nextFile.previewToken) {
      void releaseForumLocalPreviews([prevFile.previewToken])
    }
    discardStashedSlot(targetSlot)
    props.draft.bindings.images[targetSlot] = nextFile
    return
  }
  bindAndInsertImages(files)
}

function openVideoPicker(): void {
  if (props.draft.submitting || isPlainMode.value) return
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
  if (props.draft.submitting || isPlainMode.value) return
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
  if (props.draft.submitting || isPlainMode.value) return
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
  if (props.draft.submitting || isPlainMode.value) return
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
  linkUrlInput.value = editorMode.value === 'source' ? '' : String(editor.value.getAttributes('link').href || '')
  linkModalOpen.value = true
}

function applyLink(): void {
  if (!editor.value) return
  const href = linkUrlInput.value.trim()
  if (!href) {
    if (editorMode.value === 'wysiwyg') editor.value.chain().focus().extendMarkRange('link').unsetLink().run()
    linkModalOpen.value = false
    return
  }
  if (!/^https?:\/\//i.test(href)) {
    message.warning('仅支持 http:// 或 https:// 链接')
    return
  }
  if (editorMode.value === 'source') {
    handleSourceFormat('link', {href})
  } else {
    editor.value.chain().focus().extendMarkRange('link').setLink({href}).run()
  }
  linkModalOpen.value = false
}

function handleMoreAction(key: string): void {
  if (key !== 'clear') return
  const hasContent = Boolean(
    props.draft.title.trim()
    || props.draft.body.trim()
    || props.draft.coverJpeg
    || props.draft.coverPreset
    || attachmentItems.value.length > 0,
  )
  if (!hasContent) {
    emit('reset')
    return
  }
  clearConfirmOpen.value = true
}

function confirmClearDraft(): void {
  clearConfirmOpen.value = false
  clearStash()
  emit('reset')
}

function focusBodyTail(): void {
  if (props.draft.submitting || isPlainMode.value) return
  editor.value?.commands.focus('end')
}

function resourceKindLabel(type: ForumResource['type']): string {
  if (type === 'blueprint') return '蓝图'
  if (type === 'mod') return '模组'
  if (type === 'save') return '存档'
  if (type === 'video') return '视频'
  return '图片'
}

// =============== 键盘快捷键（Ctrl+S 存草稿）与生命周期 ===============
// 仅在组件处于活跃状态、根节点真实挂载可见且未处于退场 inert 冻结态时才接管 Ctrl+S，防止 KeepAlive 切页后误拦截。
function isEditorShortcutActive(): boolean {
  if (!isActive.value) return false
  const root = studioRootRef.value
  if (!root || !root.isConnected || root.offsetParent === null) return false
  if (root.closest('[inert]')) return false
  return true
}

function handleKeydown(event: KeyboardEvent): void {
  if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === 's') {
    if (!isEditorShortcutActive()) return
    event.preventDefault()
    if (!isEditing.value && !props.draft.submitting && !props.draft.croppingCover) {
      emit('save-draft')
    }
  }
}

// =============== 草稿封面更新 ===============
// 说明：工具栏与发布设置共用封面操作，草稿记录替换、移除和恢复的结果。
function applyCroppedCover(jpeg: string): void {
  changeForumPostCover(props.draft, {jpeg})
}

function removeCover(): void {
  if (!props.draft.submitting) changeForumPostCover(props.draft, {})
}

function restoreCover(): void {
  if (props.draft.submitting || !canRestoreCover.value) return
  props.draft.coverJpeg = ''
  props.draft.coverPreset = props.draft.editingOriginalCoverPreset
  props.draft.coverAction = 'keep'
}

function handleSubmitClick(): void {
  if (quotaPreflight.value.exceeded) {
    rightOpen.value = true
    rightUserToggled.value = true
    quotaHighlightToken.value += 1
  }
  emit('submit')
}

function isEditablePasteTarget(target: EventTarget | null): boolean {
  if (!(target instanceof Element)) return false
  if (target.closest('.n-modal, .n-modal-container, .n-dialog, [role="dialog"]')) return true
  const tag = target.tagName
  if (tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT') return true
  if (target instanceof HTMLElement && target.isContentEditable) return true
  return Boolean(target.closest('[contenteditable="true"], [contenteditable=""]'))
}

function handleWindowPaste(event: ClipboardEvent): void {
  if (event.defaultPrevented || !isEditorShortcutActive()) return
  if (isEditablePasteTarget(event.target)) return
  if (document.querySelector('.n-modal-mask, .n-modal-container')) return
  const target: ForumImageInsertTarget | null = editorMode.value === 'source'
    ? {sourceRange: readSourceSelection()}
    : null
  handleCanvasImagePaste(event, target)
}

const isMounted = ref(false)
const resolvedTeleportTarget = computed<HTMLElement | null>(() => {
  const raw = props.actionsTeleportTarget
  if (!raw) return null
  if (typeof raw !== 'string') return raw
  if (!isMounted.value || typeof document === 'undefined') return null
  return document.querySelector<HTMLElement>(raw)
})

onMounted(() => {
  isMounted.value = true
  isActive.value = true
  void nextTick(autoResizeTitle)
  window.addEventListener('keydown', handleKeydown)
  window.addEventListener('paste', handleWindowPaste)
  const root = studioRootRef.value
  if (root && typeof ResizeObserver !== 'undefined') {
    studioWidth.value = root.clientWidth || 1440
    syncAutoPanelVisibility(studioWidth.value)
    resizeObserver = new ResizeObserver((entries) => {
      // 退场动画期间节点已冻结为 inert，跳过宽度回调以避免退场画面抖动。
      if (root.closest('[inert]')) return
      const width = entries[0]?.contentRect.width
      if (!width) return
      studioWidth.value = width
      syncAutoPanelVisibility(width)
    })
    resizeObserver.observe(root)
  }
})

onActivated(() => {
  isActive.value = true
  const width = studioRootRef.value?.clientWidth
  if (width) {
    studioWidth.value = width
    syncAutoPanelVisibility(width)
  }
})

onDeactivated(() => {
  isActive.value = false
})

onBeforeUnmount(() => {
  isMounted.value = false
  isActive.value = false
  window.removeEventListener('keydown', handleKeydown)
  window.removeEventListener('paste', handleWindowPaste)
  resizeObserver?.disconnect()
  resizeObserver = null
  if (headingHighlightTimer) clearTimeout(headingHighlightTimer)
  editor.value?.destroy()
})
</script>

<template>
  <!-- ~ 金山文档风宽屏发帖与编辑工作台 -->
  <!-- * 说明：全幅无外边距铺满工作区；顶部由「文档标题操作栏 + 固定单行格式工具条」构成，主体为「左目录/附件 + 中无框纸面画布 + 右发布设置检查器」三栏 -->
  <!-- * 交互：支持可视化文档写作、标准/宽幅页宽切换、目录折叠跳转、弹窗裁剪封面、Ctrl+S 存草稿与实时发布检查 -->
  <!-- * 边界：窄容器下左右辅助栏自动退让为浮层或收起，保证居中画布写作舒适；加载编辑原稿或裁剪封面期间禁用提交 -->
  <div ref="studioRootRef" class="doc-studio">
    <!-- ~ 顶层一：独立模式渲染完整文档顶栏；嵌入创作台单行顶栏时隐藏并通过 Teleport 注入右侧操作控件 -->
    <header v-if="!embeddedInStudio" class="doc-topbar">
      <div class="topbar-left">
        <button
          type="button"
          class="topbar-back-btn"
          :disabled="draft.submitting"
          :title="backLabel"
          @click="emit('back')"
        >
          <ArrowLeft :size="15" :stroke-width="2" />
          <span class="back-label">{{ backLabel }}</span>
        </button>

        <span class="topbar-sep" aria-hidden="true" />

        <span class="doc-live-title" :class="{'is-placeholder': !draft.title.trim()}" :title="draft.title.trim() || '无标题帖子'">
          {{ draft.title.trim() || '无标题帖子' }}
        </span>

        <span class="status-pill" :class="`tone-${statusBadge.tone}`">
          {{ statusBadge.text }}
        </span>
      </div>

      <div class="topbar-right">
        <!-- 页宽模式切换（标准 / 宽幅） -->
        <n-tooltip placement="bottom">
          <template #trigger>
            <button
              type="button"
              class="topbar-icon-btn"
              :class="{'is-active': widthMode === 'wide'}"
              :aria-label="widthMode === 'wide' ? '切换为标准阅读宽度' : '切换为宽幅写作宽度'"
              @click="toggleWidthMode"
            >
              <Maximize2 v-if="widthMode === 'standard'" :size="15" :stroke-width="1.85" />
              <Columns2 v-else :size="15" :stroke-width="1.85" />
            </button>
          </template>
          {{ widthMode === 'wide' ? '当前宽幅模式，点击切回标准页宽' : '当前标准页宽，点击切换宽幅模式' }}
        </n-tooltip>

        <!-- 右侧发布设置栏开关 -->
        <n-tooltip placement="bottom">
          <template #trigger>
            <button
              type="button"
              class="topbar-icon-btn"
              :class="{'is-active': rightOpen}"
              :aria-label="rightOpen ? '收起发布设置栏' : '展开发布设置栏'"
              @click="toggleRightPanel"
            >
              <PanelRight :size="15" :stroke-width="1.85" />
              <i v-if="hasCheckError && !rightOpen" class="btn-alert-dot" aria-hidden="true" />
            </button>
          </template>
          {{ rightOpen ? '收起发布设置' : '发布设置与检查' }}
        </n-tooltip>

        <span class="topbar-sep" aria-hidden="true" />

        <template v-if="!isEditing">
          <n-button
            quaternary
            size="small"
            :disabled="draft.submitting || draft.croppingCover"
            :loading="draft.savingDraft"
            @click="emit('save-draft')"
          >
            <template #icon><Save :size="14" /></template>
            存草稿
          </n-button>

          <n-dropdown trigger="click" :options="moreMenuOptions" @select="handleMoreAction">
            <button
              type="button"
              class="topbar-icon-btn"
              title="更多操作"
              aria-label="更多操作"
              :disabled="draft.submitting"
            >
              <MoreHorizontal :size="16" :stroke-width="1.9" />
            </button>
          </n-dropdown>
        </template>

        <n-button
          type="primary"
          size="small"
          class="publish-cta-btn"
          :disabled="draft.croppingCover || draft.loadingEditDetail || Boolean(draft.editLoadError)"
          :loading="draft.submitting"
          @click="handleSubmitClick"
        >
          <template #icon><Send :size="13" /></template>
          {{ submitLabel }}
        </n-button>
      </div>
    </header>

    <Teleport
      v-if="embeddedInStudio && studioActive && resolvedTeleportTarget"
      :to="resolvedTeleportTarget"
    >
      <div class="studio-merged-actions">
        <n-tooltip placement="bottom">
          <template #trigger>
            <button
              type="button"
              class="topbar-icon-btn is-compact"
              :class="{'is-active': widthMode === 'wide'}"
              :aria-label="widthMode === 'wide' ? '切换为标准阅读宽度' : '切换为宽幅写作宽度'"
              @click="toggleWidthMode"
            >
              <Maximize2 v-if="widthMode === 'standard'" :size="14.5" :stroke-width="1.85" />
              <Columns2 v-else :size="14.5" :stroke-width="1.85" />
            </button>
          </template>
          {{ widthMode === 'wide' ? '当前宽幅模式，点击切回标准页宽' : '当前标准页宽，点击切换宽幅模式' }}
        </n-tooltip>

        <n-tooltip placement="bottom">
          <template #trigger>
            <button
              type="button"
              class="topbar-icon-btn is-compact"
              :class="{'is-active': rightOpen}"
              :aria-label="rightOpen ? '收起发布设置栏' : '展开发布设置栏'"
              @click="toggleRightPanel"
            >
              <PanelRight :size="14.5" :stroke-width="1.85" />
              <i v-if="hasCheckError && !rightOpen" class="btn-alert-dot" aria-hidden="true" />
            </button>
          </template>
          {{ rightOpen ? '收起发布设置' : '发布设置与检查' }}
        </n-tooltip>

        <span class="topbar-sep" aria-hidden="true" />

        <template v-if="!isEditing">
          <n-button
            quaternary
            size="small"
            class="studio-merged-draft-btn"
            :disabled="draft.submitting || draft.croppingCover"
            :loading="draft.savingDraft"
            title="暂存草稿（Ctrl+S）"
            @click="emit('save-draft')"
          >
            <template #icon><Save :size="13.5" /></template>
            存草稿
          </n-button>

          <n-dropdown trigger="click" :options="moreMenuOptions" @select="handleMoreAction">
            <button
              type="button"
              class="topbar-icon-btn is-compact"
              title="更多操作"
              aria-label="更多操作"
              :disabled="draft.submitting"
            >
              <MoreHorizontal :size="15" :stroke-width="1.9" />
            </button>
          </n-dropdown>
        </template>

        <n-button
          type="primary"
          size="small"
          class="publish-cta-btn is-compact"
          :disabled="draft.croppingCover || draft.loadingEditDetail || Boolean(draft.editLoadError)"
          :loading="draft.submitting"
          @click="handleSubmitClick"
        >
          <template #icon><Send :size="13" /></template>
          {{ submitLabel }}
        </n-button>
      </div>
    </Teleport>

    <!-- ~ 顶层二：固定全宽居中格式与插入工具条（加载原稿期间渲染同高骨架防止画布跳动） -->
    <div
      v-if="!isPlainMode && draft.loadingEditDetail"
      class="toolbar-skeleton-bar"
      :class="{'is-two-row': skeletonTwoRow}"
      aria-hidden="true"
    >
      <div class="toolbar-skeleton-rail">
        <div class="toolbar-skeleton-band">
          <span class="ds-skel ds-skel-soft ds-skel-round" style="width: 26px; height: 24px;" />
          <span class="ds-skel ds-skel-soft ds-skel-round" style="width: 26px; height: 24px;" />
          <span class="toolbar-skeleton-sep" />
          <span class="ds-skel ds-skel-soft ds-skel-round" style="width: 82px; height: 26px;" />
          <span class="toolbar-skeleton-sep" />
          <span class="ds-skel ds-skel-soft ds-skel-round" style="width: 76px; height: 26px;" />
          <span class="ds-skel ds-skel-soft ds-skel-round" style="width: 26px; height: 24px;" />
          <span class="ds-skel ds-skel-soft ds-skel-round" style="width: 26px; height: 24px;" />
          <span class="ds-skel ds-skel-soft ds-skel-round" style="width: 26px; height: 24px;" />
          <span class="toolbar-skeleton-sep" />
          <span class="ds-skel ds-skel-soft ds-skel-round" style="width: 26px; height: 24px;" />
          <span class="ds-skel ds-skel-soft ds-skel-round" style="width: 26px; height: 24px;" />
          <span class="ds-skel ds-skel-soft ds-skel-round" style="width: 26px; height: 24px;" />
        </div>
        <span v-if="!skeletonTwoRow" class="toolbar-skeleton-sep" />
        <div class="toolbar-skeleton-band is-actions">
          <span class="ds-skel ds-skel-soft ds-skel-round" style="width: 66px; height: 26px;" />
          <span class="ds-skel ds-skel-soft ds-skel-round" style="width: 58px; height: 26px;" />
          <span class="ds-skel ds-skel-soft ds-skel-round" style="width: 58px; height: 26px;" />
          <span class="ds-skel ds-skel-soft ds-skel-round" style="width: 64px; height: 26px;" />
          <span class="ds-skel ds-skel-soft ds-skel-round" style="width: 58px; height: 26px;" />
          <span class="toolbar-skeleton-sep" />
          <span class="ds-skel ds-skel-soft ds-skel-round" style="width: 82px; height: 26px;" />
          <span class="toolbar-skeleton-sep" />
          <span class="ds-skel ds-skel-soft ds-skel-round" style="width: 86px; height: 26px;" />
        </div>
      </div>
    </div>
    <ForumEditorToolbar
      v-else-if="!isPlainMode && !draft.editLoadError"
      :editor="editor"
      :editor-mode="editorMode"
      :show-source-preview="showSourcePreview"
      :text-style="textStyle"
      :disabled="draft.submitting"
      :image-count="imageCount"
      :max-images="maxImages"
      :video-count="videoCount"
      :blueprint-count="blueprintCount"
      :mod-count="modCount"
      :save-count="saveCount"
      :has-video="hasVideo"
      :has-blueprint="hasBlueprint"
      :has-mod="hasMod"
      :has-save="hasSave"
      :show-embed="attachmentLimits.maxEmbeds > 0"
      :show-survey="attachmentLimits.maxSurveys > 0"
      :show-codex="attachmentLimits.maxCodexRefs > 0"
      :embed-count="embedCount"
      :max-embeds="attachmentLimits.maxEmbeds"
      :survey-count="surveyCount"
      :max-surveys="attachmentLimits.maxSurveys"
      :codex-count="codexCount"
      :max-codex-refs="attachmentLimits.maxCodexRefs"
      :active-cover-url="activeCoverUrl"
      :resolved-cover-state="resolvedCoverState"
      :has-cover-presets="coverPresets.length > 0"
      :can-restore-cover="canRestoreCover"
      :emoji-count="emojiCount"
      :max-emojis="maxEmojis"
      @open-link="openLinkModal"
      @trigger-mention="handleTriggerMention"
      @select-emoji="handleSelectEmoji"
      @insert-images="handleInsertImages"
      @insert-video="openVideoPicker"
      @insert-blueprint="openBlueprintPicker"
      @insert-mod="openModPicker"
      @insert-save="openSavePicker"
      @insert-embed="openEmbedModal"
      @insert-survey="openSurveyModal"
      @insert-codex="openCodexModal"
      @pick-cover="coverPickerRef?.openFilePicker()"
      @open-cover-presets="coverPresetModalOpen = true"
      @drop-cover-file="(file) => coverPickerRef?.openCropFile(file)"
      @restore-cover="restoreCover"
      @remove-cover="removeCover"
      @toggle-editor-mode="toggleEditorMode"
      @toggle-source-preview="showSourcePreview = !showSourcePreview"
      @source-format="handleSourceFormat"
      @text-style="handleTextStyle"
    />

    <!-- ~ 自适应写作主舞台 -->
    <div class="doc-workspace">
      <!-- 窄容器右侧发布面板遮罩 -->
      <Transition name="inspector-backdrop">
        <div
          v-if="rightOpen && rightIsOverlay"
          class="drawer-backdrop"
          @click="rightOpen = false"
        />
      </Transition>

      <!-- 居中无框文档纸面画布 -->
      <main
        ref="canvasHostRef"
        class="doc-canvas-host"
        @dragenter="handleCanvasDragEnter"
        @dragover="handleCanvasDragOver"
        @dragleave="handleCanvasDragLeave"
        @drop="handleCanvasDrop"
      >
        <!-- 左侧常驻目录栏（贴边通高滑出，零阴影浮窗违和感；展开时同步右移编辑内容区不遮挡正文） -->
        <Transition name="outline-pop">
          <div v-if="leftOpen" class="outline-floating-shell">
            <ForumEditorOutline
              :headings="outlineHeadings"
              :active-heading-id="activeHeadingId"
              :attachments="attachmentItems"
              :active-tab="outlineTab"
              :is-plain-mode="isPlainMode"
              :disabled="draft.submitting"
              :image-count="imageCount"
              :max-images="maxImages"
              @update:active-tab="outlineTab = $event"
              @collapse="leftOpen = false"
              @jump-heading="jumpToHeading"
              @insert-heading="insertQuickHeading"
              @locate-attachment="locateAttachmentInBody"
              @remove-attachment="handleRemoveAttachmentItem"
            />
          </div>
        </Transition>

        <!-- 左下角悬浮目录切换按钮（收起时轻量悬浮不占位，展开时平顺融入侧栏左下角） -->
        <n-tooltip placement="right">
          <template #trigger>
            <button
              type="button"
              class="outline-floating-fab"
              :class="{'is-open': leftOpen}"
              :aria-expanded="leftOpen"
              :aria-label="leftOpen ? '收起目录与附件' : '打开目录与附件'"
              @click="toggleLeftPanel"
            >
              <ListTree :size="16" :stroke-width="1.85" />
              <i v-if="warningAttachmentCount > 0 && !leftOpen" class="btn-alert-dot is-warn" aria-hidden="true" />
            </button>
          </template>
          {{ leftOpen ? '收起目录与附件' : '目录与附件' }}
        </n-tooltip>

        <!-- 右侧发布设置收起时在画布右上角保留快捷拉出按钮 -->
        <Transition name="inspector-fab-fade">
          <div v-if="!rightOpen" class="inspector-fab-transition-root">
            <n-tooltip placement="left">
              <template #trigger>
                <button
                  type="button"
                  class="inspector-floating-fab"
                  :aria-expanded="rightOpen"
                  aria-label="展开发布设置"
                  @click="toggleRightPanel"
                >
                  <ChevronsLeft :size="15" :stroke-width="1.9" />
                  <i v-if="hasCheckError" class="btn-alert-dot" aria-hidden="true" />
                </button>
              </template>
              展开发布设置
            </n-tooltip>
          </div>
        </Transition>
        <!-- ~ 正文画布图片拖入提示层 -->
        <!-- * 说明：拖入本机图片经过写作画布时展示平铺虚线落点与剩余配额提示，pointer-events 透传不遮断拖放 -->
        <Transition name="canvas-drop-fade">
          <div
            v-if="isCanvasImageDragOver"
            class="canvas-drop-overlay"
            :class="{'is-limit': isCanvasImageLimitReached}"
            aria-hidden="true"
          >
            <div class="canvas-drop-card">
              <div class="canvas-drop-icon">
                <AlertCircle v-if="isCanvasImageLimitReached" :size="20" :stroke-width="1.75" />
                <ImagePlus v-else :size="20" :stroke-width="1.75" />
              </div>
              <div class="canvas-drop-copy">
                <strong>
                  {{ isCanvasImageLimitReached ? `正文图片已达上限（${imageCount}/${maxImages}）` : '松开将图片插入正文' }}
                </strong>
                <span>
                  <template v-if="isCanvasImageLimitReached">
                    请先移除已有图片后再继续拖入
                  </template>
                  <template v-else>
                    支持 JPEG、PNG、GIF、WebP<span v-if="!forumLimits.files.unlimitedSingleFileSize">，单张不超过 {{ maxImageSizeLabel }}</span> ·
                    <em class="type-mono">{{ attachmentLimits.unlimitedResources ? '按剩余配额上传' : `还可添加 ${canvasImageRemainingSlots} 张` }}</em>
                  </template>
                </span>
              </div>
            </div>
          </div>
        </Transition>
        <!-- 选区悬浮快捷格式条（划词或键盘选中文本时就近浮现） -->
        <ForumEditorBubbleMenu
          v-if="!isPlainMode && !draft.loadingEditDetail && !draft.editLoadError"
          :editor="editor"
          :editor-mode="editorMode"
          :host-el="canvasHostRef"
          :scroll-el="canvasScrollRef"
          :source-textarea="sourceTextarea"
          :text-style="textStyle"
          :disabled="draft.submitting"
          :active="isActive"
          @source-format="handleSourceFormat"
          @text-style="handleTextStyle"
        />
        <!-- 金山文档风格表格控制条与悬浮操作栏（悬停或光标位于表格内时呈现） -->
        <ForumTableControls
          v-if="!isPlainMode && !draft.loadingEditDetail && !draft.editLoadError"
          :editor="editor"
          :editor-mode="editorMode"
          :host-el="canvasHostRef"
          :scroll-el="canvasScrollRef"
          :disabled="draft.submitting"
          :active="isActive"
        />

        <div
          ref="canvasScrollRef"
          class="doc-canvas-scroll"
          :class="{'is-outline-pushed': leftOpen}"
          @scroll.passive="handleCanvasScroll"
        >
          <div
            class="doc-paper"
            :class="{
              'is-wide': widthMode === 'wide',
            }"
          >
            <!-- 加载编辑原稿实景骨架（复刻大标题、元信息行与文档正文结构） -->
            <div v-if="draft.loadingEditDetail" class="paper-loading" role="status" aria-label="正在读取帖子原稿">
              <div class="doc-title-block" aria-hidden="true">
                <span class="ds-skel ds-skel-strong" style="width: 64%; height: 34px;" />
              </div>

              <div class="doc-meta-row" aria-hidden="true">
                <div class="meta-left">
                  <span class="meta-avatar ds-skel ds-skel-circle" />
                  <span class="ds-skel" style="width: 64px; height: 13px;" />
                  <span class="ds-skel ds-skel-soft" style="width: 26px; height: 12px;" />
                  <span class="meta-divider">|</span>
                  <span class="skel-meta-cat ds-skel ds-skel-soft ds-skel-round" />
                  <span class="meta-dot">·</span>
                  <span class="ds-skel ds-skel-soft" style="width: 108px; height: 12px;" />
                </div>
                <div class="meta-right">
                  <span class="ds-skel ds-skel-soft ds-skel-round" style="width: 74px; height: 24px;" />
                  <span class="ds-skel ds-skel-soft" style="width: 66px; height: 12px;" />
                </div>
              </div>

              <div class="paper-skel-body" aria-hidden="true">
                <div class="paper-skel-paragraph">
                  <span class="ds-skel" style="width: 96%; height: 15px;" />
                  <span class="ds-skel" style="width: 92%; height: 15px;" />
                  <span class="ds-skel" style="width: 68%; height: 15px;" />
                </div>

                <span class="ds-skel ds-skel-strong" style="width: 34%; height: 21px; margin-top: 8px;" />

                <div class="paper-skel-paragraph">
                  <span class="ds-skel" style="width: 100%; height: 15px;" />
                  <span class="ds-skel" style="width: 88%; height: 15px;" />
                </div>

                <div class="paper-skel-quote">
                  <span class="ds-skel ds-skel-soft" style="width: 86%; height: 14px;" />
                  <span class="ds-skel ds-skel-soft" style="width: 62%; height: 14px;" />
                </div>

                <div class="paper-skel-list">
                  <div class="paper-skel-li">
                    <span class="paper-skel-bullet" />
                    <span class="ds-skel" style="width: 72%; height: 14px;" />
                  </div>
                  <div class="paper-skel-li">
                    <span class="paper-skel-bullet" />
                    <span class="ds-skel" style="width: 58%; height: 14px;" />
                  </div>
                </div>
              </div>
            </div>

            <!-- 加载编辑原稿失败 -->
            <div v-else-if="draft.editLoadError" class="paper-error-state">
              <p class="state-title">读取帖子原稿失败</p>
              <p class="state-desc">{{ draft.editLoadError }}</p>
              <div class="state-actions">
                <n-button size="small" secondary @click="emit('retry-load')">重新加载</n-button>
                <n-button size="small" @click="emit('back')">{{ backLabel }}</n-button>
              </div>
            </div>

            <template v-else>
              <!-- 无框文档大标题（参考金山文档标题区，支持自动换行增高与回车直达正文） -->
              <div class="doc-title-block">
                <textarea
                  ref="titleTextareaRef"
                  v-model="draft.title"
                  rows="1"
                  :maxlength="maxTitleChars"
                  class="doc-title-input"
                  placeholder="请输入帖子标题…"
                  :disabled="draft.submitting"
                  aria-label="帖子标题"
                  @input="autoResizeTitle"
                  @keydown.enter.prevent="handleTitleEnter"
                />
              </div>

              <!-- 金山文档风标题下方文档元信息条（作者、板块直选、字数阅读时长、快捷加封面） -->
              <div class="doc-meta-row">
                <div class="meta-left">
                  <img class="meta-avatar" :src="authorAvatarUrl" alt="" @error="handleAvatarError" />
                  <span class="meta-author">{{ authorDisplayName }}</span>
                  <span class="meta-verb">{{ isEditing ? '编辑' : '创建' }}</span>
                  <span class="meta-divider" aria-hidden="true">|</span>

                  <n-dropdown
                    trigger="click"
                    :options="categoryDropdownOptions"
                    :disabled="draft.submitting"
                    @select="(id: number) => (draft.categoryId = id)"
                  >
                    <button
                      type="button"
                      class="meta-category-btn"
                      :class="{'is-unset': !selectedCategory}"
                      :disabled="draft.submitting"
                      title="切换发布板块"
                    >
                      <i
                        class="meta-cat-mark"
                        :class="resolveForumCategoryTone(selectedCategory)"
                        aria-hidden="true"
                      />
                      <span>{{ selectedCategory?.name || '选择发布板块' }}</span>
                      <ChevronDown :size="12" :stroke-width="2" />
                    </button>
                  </n-dropdown>

                  <span class="meta-dot" aria-hidden="true">·</span>
                  <span class="meta-stat type-mono">
                    {{ bodyCharCount }} 字<template v-if="estimatedReadMinutes > 0"> · 约 {{ estimatedReadMinutes }} 分钟阅读</template>
                  </span>
                </div>

                <div class="meta-right">
                  <button
                    v-if="!activeCoverUrl"
                    type="button"
                    class="meta-ghost-btn"
                    :disabled="draft.submitting"
                    @click="coverPickerRef?.openFilePicker()"
                  >
                    <ImagePlus :size="13" :stroke-width="1.85" />
                    <span>添加封面</span>
                  </button>
                  <span v-else-if="isPlainMode" class="meta-stat">已设封面</span>

                  <span
                    class="meta-title-count type-mono"
                    :class="{'is-over': titleCharCount > maxTitleChars, 'is-near': titleCharCount >= Math.floor(maxTitleChars * 0.85)}"
                  >
                    标题 {{ titleCharCount }}/{{ maxTitleChars }}
                  </span>
                </div>
              </div>

              <!-- ~ 文档正文编辑区 -->
              <!-- 模式切换采用仅入场过渡（离场即时隐藏），保证 nextTick 聚焦与排版零延迟 -->
              <Transition name="doc-mode-enter">
                <!-- 所见即所得无框文档画布 -->
                <div v-if="!isPlainMode && editorMode === 'wysiwyg'" key="wysiwyg" class="doc-body-wysiwyg">
                  <EditorContent v-if="editor" :editor="editor" class="doc-prosemirror" />
                  <div class="doc-canvas-tail" aria-hidden="true" @click="focusBodyTail" />
                </div>

                <!-- 源码与只读预览共享帖子正文语法，窄画布下顺序排列。 -->
                <div v-else-if="!isPlainMode" key="source" class="doc-body-source" :class="{'has-preview': showSourcePreview}">
                  <textarea
                    ref="sourceTextarea"
                    v-model="draft.body"
                    class="plain-textarea source-textarea"
                    :disabled="draft.submitting"
                    aria-label="正文 Markdown 源码"
                    placeholder="输入 Markdown 正文，支持拖入或粘贴图片…"
                    @select="readSourceSelection"
                    @click="readSourceSelection"
                    @keyup="readSourceSelection"
                    @paste="handleSourcePaste"
                  />
                  <Transition name="source-preview-slide">
                    <section v-if="showSourcePreview" class="source-preview" aria-label="正文实时预览">
                      <ForumBodyRenderer
                        :body="draft.body"
                        body-format="markdown"
                        :mentions="draft.editingMentions"
                        :preview-bindings="draft.bindings"
                        allow-text-style
                      />
                    </section>
                  </Transition>
                </div>

                <!-- 兼容旧版纯文本帖无框编辑 -->
                <div v-else key="plain" class="doc-body-plain">
                  <textarea
                    v-model="draft.body"
                    class="plain-textarea"
                    :disabled="draft.submitting"
                    placeholder="请输入帖子正文…"
                    :maxlength="maxBodyChars"
                  />

                  <div v-if="draft.plainKeepResources.length > 0" class="plain-attachments">
                    <div class="plain-att-head">已附带资源（旧版纯文本帖）</div>
                    <div v-for="res in draft.plainKeepResources" :key="res.id" class="plain-att-row">
                      <FileCode2 v-if="res.type === 'blueprint'" :size="15" />
                      <Package v-else-if="res.type === 'mod'" :size="15" />
                      <FileArchive v-else :size="15" />
                      <span class="plain-att-name">{{ res.name || resourceKindLabel(res.type) }}</span>
                      <span v-if="(res.size ?? 0) > 0" class="plain-att-size type-mono">{{ formatFileSize(res.size ?? 0) }}</span>
                      <button
                        type="button"
                        class="plain-att-remove"
                        :disabled="draft.submitting"
                        @click="emit('remove-plain-resource', res.id)"
                      >
                        <Trash2 :size="13" />移除
                      </button>
                    </div>
                  </div>
                </div>
              </Transition>
            </template>
          </div>
        </div>
      </main>

      <!-- 官方 15 款微浮雕预选封面选盘（宽屏紧邻右侧检查器展开，窄屏自动居中弹层） -->
      <ForumCoverPresetModal
        v-model:show="coverPresetModalOpen"
        :presets="coverPresets"
        :selected-preset-id="draft.coverPreset"
        :auto-preset-id="autoCoverPresetId"
        :recommended-group="recommendedCoverGroup"
        :disabled="draft.submitting"
        :docked="rightOpen && !rightIsOverlay"
        @select="(id) => changeForumPostCover(draft, {preset: id})"
        @restore-auto="removeCover"
      />

      <!-- 右侧发布设置与检查面板（宽屏停靠平滑收放，窄屏覆盖抽屉侧滑） -->
      <Transition name="inspector-slide">
        <ForumEditorInspector
          v-if="rightOpen"
          :draft="draft"
          :selectable-categories="selectableCategories"
          :active-cover-url="activeCoverUrl"
          :resolved-cover-state="resolvedCoverState"
          :recommended-group="recommendedCoverGroup"
          :cover-preset-modal-open="coverPresetModalOpen"
          :can-restore-cover="canRestoreCover"
          :image-count="imageCount"
          :max-images="maxImages"
          :attachments="attachmentItems"
          :thunderstore-count="thunderstoreCount"
          :max-thunderstore-mods="attachmentLimits.maxThunderstoreMods"
          :quota-highlight-token="quotaHighlightToken"
          :video-label="videoLabel"
          :blueprint-label="blueprintLabel"
          :mod-label="modLabel"
          :save-label="saveLabel"
          :checks="publishChecks"
          :quota-preflight="quotaPreflight"
          :moderation-feedback="props.moderationFeedback"
          :live-precheck="livePrecheck"
          :revision-feedback="effectiveRevisionFeedback"
          :mute-status="muteStatus"
          :is-editing="isEditing"
          :is-overlay="rightIsOverlay"
          @close="toggleRightPanel"
          @select-category="(id) => (draft.categoryId = id)"
          @pick-cover="coverPickerRef?.openFilePicker()"
          @open-cover-presets="coverPresetModalOpen = !coverPresetModalOpen"
          @select-cover-preset="changeForumPostCover(draft, {preset: $event})"
          @change-cover-theme="draft.autoBlueprintCoverTheme = $event"
          @drop-cover-file="(file) => coverPickerRef?.openCropFile(file)"
          @drop-cover-path="(path) => coverPickerRef?.openCropPath(path)"
          @restore-cover="restoreCover"
          @remove-cover="removeCover"
          @insert-images="handleInsertImages"
          @insert-video="openVideoPicker"
          @insert-blueprint="openBlueprintPicker"
          @insert-mod="openModPicker"
          @insert-save="openSavePicker"
          @locate-attachment="locateAttachmentInBody"
          @remove-attachment="handleRemoveAttachmentItem"
          @save-draft="emit('save-draft')"
        />
      </Transition>
    </div>

    <!-- ~ 底部静默文档状态条 -->
    <footer class="doc-statusbar">
      <div class="status-left">
        <span>{{ isPlainMode ? '旧版纯文本' : editorMode === 'source' ? 'Markdown 源码' : '可视化文档' }}</span>
        <span class="status-sep" aria-hidden="true">·</span>
        <button
          type="button"
          class="status-link-btn type-mono"
          :class="{'is-active': leftOpen && outlineTab === 'outline'}"
          @click="openOutlineTab('outline')"
        >
          {{ outlineHeadings.length }} 个标题
        </button>
        <span class="status-sep" aria-hidden="true">·</span>
        <button
          type="button"
          class="status-link-btn type-mono"
          :class="{'is-active': leftOpen && outlineTab === 'attachments'}"
          @click="openOutlineTab('attachments')"
        >
          {{ attachmentItems.length }} 项附件
        </button>
        <template v-if="!isPlainMode && mentionedUserIds.length > 0">
          <span class="status-sep" aria-hidden="true">·</span>
          <span class="type-mono" :class="{'is-over': mentionedUserIds.length > maxMentions}">
            提及 {{ mentionedUserIds.length }}/{{ maxMentions }}
          </span>
        </template>
        <template v-if="!isPlainMode && emojiCount > 0">
          <span class="status-sep" aria-hidden="true">·</span>
          <span class="type-mono" :class="{'is-over': emojiCount > maxEmojis}">
            表情 {{ emojiCount }}/{{ maxEmojis }}
          </span>
        </template>
        <template v-if="!isPlainMode && styleCount > 0">
          <span class="status-sep" aria-hidden="true">·</span>
          <span class="type-mono" :class="{'is-over': styleCount > maxStyles}">
            样式 {{ styleCount }}/{{ maxStyles }}
          </span>
        </template>
      </div>

      <div class="status-right">
        <template v-if="isCanvasImageImporting">
          <span class="status-hint" role="status">正在导入图片…</span>
          <span class="status-sep" aria-hidden="true">·</span>
        </template>
        <span v-if="!isEditing" class="status-hint">Ctrl+S 存草稿</span>
        <span class="status-sep" v-if="!isEditing" aria-hidden="true">·</span>
        <span class="type-mono" :class="{'is-over': bodyCharCount > maxBodyChars}">
          正文 {{ bodyCharCount }} / {{ maxBodyChars }}
        </span>
      </div>
    </footer>

    <!-- ~ 封面裁剪弹窗 -->
    <!-- * 交互：从工具栏或发布设置选图，确认取景后更新草稿封面 -->
    <ForumCoverPicker
      v-if="!draft.loadingEditDetail && !draft.editLoadError"
      ref="coverPickerRef"
      :key="pickerResetKey"
      :disabled="draft.submitting"
      @confirm="applyCroppedCover"
      @editing="draft.croppingCover = $event"
    />

    <!-- ~ 附属业务弹窗（蓝图选择 / 存档选择 / 模组市场 / 超链接 / 清空确认 / 内联 @ 检索器 / `/` 快捷指令浮层） -->
    <ForumMentionPicker
      ref="mentionPickerRef"
      :open="!isPlainMode && editorMode === 'wysiwyg' && !draft.submitting && mentionSuggest.active"
      :query="mentionSuggest.query"
      :coords="mentionSuggest.coords"
      :post-id="draft.editingStatus === 'published' ? draft.editingPostId : 0"
      :max-mentions="maxMentions"
      :selected-user-ids="mentionedUserIds"
      @select="handleSelectMention"
      @close="mentionSuggest = {...mentionSuggest, active: false}"
    />
    <ForumSlashMenu
      ref="slashMenuRef"
      :open="!isPlainMode && editorMode === 'wysiwyg' && !draft.submitting && slashSuggest.active && !mentionSuggest.active"
      :query="slashSuggest.query"
      :coords="slashSuggest.coords"
      :text-style="textStyle"
      :image-count="imageCount"
      :max-images="maxImages"
      :emoji-count="emojiCount"
      :max-emojis="maxEmojis"
      :has-video="hasVideo"
      :has-blueprint="hasBlueprint"
      :has-mod="hasMod"
      :has-save="hasSave"
      @command="handleSlashCommand"
      @select-emoji="handleSlashEmoji"
      @select-style="handleSlashTextStyle"
      @close="handleDismissSlash"
    />
    <ForumImagePickerModal
      :show="imageModalOpen"
      :max-count="Math.max(1, maxImages - imageCount)"
      :max-image-bytes="maxImageBytes"
      :disabled="draft.submitting"
      :editing-file="croppingImageFile"
      @update:show="handleImageModalShow"
      @confirm="handleConfirmImages"
    />
    <ForumVideoPickerModal
      v-model:show="videoModalOpen"
      :disabled="draft.submitting"
      @confirm="handleConfirmVideo"
    />
    <ForumBlueprintModal v-model:show="blueprintModalOpen" @confirm="handleConfirmBlueprint" />
    <ForumSavePickerModal v-model:show="saveModalOpen" @confirm="handleConfirmSave" />
    <ForumModPickerModal v-model:show="modModalOpen" @confirm="handleConfirmMod" />
    <ForumEmbedModal
      v-model:show="embedModalOpen"
      :initial-value="editingEmbedInitial"
      :editing-slot="editingEmbedSlot"
      :disabled="draft.submitting"
      @confirm="handleConfirmEmbed"
    />
    <ForumSurveyModal
      v-model:show="surveyModalOpen"
      :initial-value="editingSurveyInitial"
      :editing-slot="editingSurveySlot"
      :locked-response-count="editingSurveyLockedResponses"
      :disabled="draft.submitting"
      @confirm="handleConfirmSurvey"
    />
    <ForumCodexModal
      v-model:show="codexModalOpen"
      :used-count="codexCount"
      :max-count="attachmentLimits.maxCodexRefs"
      :disabled="draft.submitting"
      @select="handleSelectCodex"
    />

    <n-modal v-model:show="linkModalOpen" preset="card" title="设置链接" style="width: min(90vw, 440px);">
      <n-input v-model:value="linkUrlInput" placeholder="https://example.com" clearable @keyup.enter="applyLink" />
      <template #footer>
        <div class="modal-footer-row">
          <n-button secondary @click="linkModalOpen = false">取消</n-button>
          <n-button type="primary" @click="applyLink">确定</n-button>
        </div>
      </template>
    </n-modal>

    <n-modal v-model:show="clearConfirmOpen" preset="card" title="清空当前草稿" style="width: min(90vw, 400px);">
      <p class="confirm-text">确定要清空当前编辑中的标题、正文、封面与已选附件吗？此操作无法撤销。</p>
      <template #footer>
        <div class="modal-footer-row">
          <n-button secondary @click="clearConfirmOpen = false">取消</n-button>
          <n-button type="error" @click="confirmClearDraft">确认清空</n-button>
        </div>
      </template>
    </n-modal>
  </div>
</template>

<style scoped lang="scss">
@use "../../styles/studio-document" as doc;
@use "../../styles/studio-inspector" as inspector;

@include inspector.studio-inspector-shell-transitions;

.doc-studio {
  display: flex;
  flex-direction: column;
  width: 100%;
  height: 100%;
  min-height: 0;
  min-width: 0;
  background: var(--ds-bg-panel-elevated);
  color: var(--ds-text-primary);
}

// =============== 顶层一：文档标题与发布栏 ===============
.doc-topbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 14px;
  height: 48px;
  padding: 0 16px;
  border-bottom: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-panel);
  flex-shrink: 0;
}

.topbar-left,
.topbar-right {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
}

.topbar-left {
  flex: 1 1 auto;
}

.topbar-right {
  flex: 0 0 auto;
}

.topbar-back-btn {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 30px;
  padding: 0 8px 0 6px;
  border: none;
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-secondary);
  font: inherit;
  font-size: 13px;
  font-weight: 500;
  white-space: nowrap;
  cursor: pointer;
  flex-shrink: 0;
  transition: background-color 140ms ease, color 140ms ease;

  &:hover:not(:disabled) {
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }

  &:disabled {
    opacity: 0.45;
    cursor: not-allowed;
  }
}

.topbar-sep {
  width: 1px;
  height: 15px;
  background: var(--ds-border-default);
  flex-shrink: 0;
}

.doc-live-title {
  min-width: 0;
  max-width: 360px;
  font-size: 13.5px;
  font-weight: 600;
  color: var(--ds-text-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;

  &.is-placeholder {
    color: var(--ds-text-muted);
    font-weight: 500;
  }
}

.status-pill {
  display: inline-flex;
  align-items: center;
  height: 20px;
  padding: 0 7px;
  border-radius: 3px;
  font-size: 11px;
  font-weight: 600;
  white-space: nowrap;
  flex-shrink: 0;

  &.tone-neutral {
    background: var(--ds-hover-bg);
    color: var(--ds-text-muted);
  }

  &.tone-brand {
    background: var(--ds-active-bg);
    color: var(--ds-brand);
  }

  &.tone-warn {
    background: var(--ds-warning-bg);
    color: var(--ds-warning);
  }

  &.tone-error {
    background: var(--ds-error-bg);
    color: var(--ds-error);
  }
}

.studio-merged-actions {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  flex: 0 0 auto;
  min-width: 0;

  .topbar-sep {
    margin: 0 2px;
  }
}

.topbar-icon-btn {
  position: relative;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 30px;
  height: 30px;
  padding: 0;
  border: 1px solid transparent;
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-secondary);
  cursor: pointer;
  flex-shrink: 0;
  transition: background-color 140ms ease, color 140ms ease, border-color 140ms ease;

  &.is-compact {
    width: 28px;
    height: 28px;
    border-radius: 6px;
  }

  &:hover:not(:disabled) {
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }

  &.is-active {
    border-color: var(--ds-border-subtle);
    background: var(--ds-active-bg);
    color: var(--ds-brand);
  }

  &:disabled {
    opacity: 0.4;
    cursor: not-allowed;
  }
}

.btn-alert-dot {
  position: absolute;
  top: 4px;
  right: 4px;
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: var(--ds-error);

  &.is-warn {
    background: var(--ds-warning);
  }
}

.studio-merged-draft-btn {
  height: 28px;
  padding-inline: 8px;
  border-radius: 6px;
  font-size: 12px;
  flex-shrink: 0;
}

.publish-cta-btn {
  padding-inline: 14px;
  font-weight: 600;
  flex-shrink: 0;

  &.is-compact {
    height: 28px;
    padding-inline: 11px;
    border-radius: 6px;
    font-size: 12px;
  }
}

// =============== 三栏工作区 ===============
.doc-workspace {
  position: relative;
  display: flex;
  flex: 1;
  min-height: 0;
  min-width: 0;
  overflow: hidden;
}

.drawer-backdrop {
  position: absolute;
  inset: 0;
  z-index: 20;
  background: rgb(0 0 0 / 0.24);
}

.doc-canvas-host {
  position: relative;
  flex: 1;
  min-width: 0;
  min-height: 0;
  display: flex;
  flex-direction: column;
  background: var(--ds-bg-panel-elevated);
}

.outline-floating-shell {
  position: absolute;
  top: 0;
  left: 0;
  bottom: 0;
  z-index: 22;
  display: flex;
  flex-direction: column;
}

.inspector-floating-fab {
  position: absolute;
  top: 10px;
  right: 12px;
  z-index: 24;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 32px;
  height: 32px;
  padding: 0;
  border: 1px solid var(--ds-border-default);
  border-radius: 4px;
  background: var(--ds-bg-panel);
  color: var(--ds-text-secondary);
  box-shadow: 0 1px 4px rgb(0 0 0 / 0.06);
  cursor: pointer;
  transition: border-color 140ms ease, background-color 140ms ease, color 140ms ease;

  &:hover {
    border-color: var(--ds-border-strong);
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }
}

.inspector-fab-fade-enter-active {
  transition: opacity 180ms cubic-bezier(0.23, 1, 0.32, 1), transform 180ms cubic-bezier(0.23, 1, 0.32, 1);
}

.inspector-fab-fade-leave-active {
  transition: opacity 130ms cubic-bezier(0.23, 1, 0.32, 1), transform 130ms cubic-bezier(0.23, 1, 0.32, 1);
}

.inspector-fab-fade-enter-from,
.inspector-fab-fade-leave-to {
  opacity: 0;
  transform: translateX(10px);
}

.outline-floating-fab {
  position: absolute;
  left: 14px;
  bottom: 14px;
  z-index: 24;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 34px;
  height: 34px;
  padding: 0;
  border: 1px solid var(--ds-border-default);
  border-radius: 4px;
  background: var(--ds-bg-panel);
  color: var(--ds-text-secondary);
  box-shadow: 0 1px 4px rgb(0 0 0 / 0.06);
  cursor: pointer;
  transition: border-color 140ms ease, background-color 140ms ease, color 140ms ease, box-shadow 140ms ease;

  &:hover {
    border-color: var(--ds-border-strong);
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }

  &.is-open {
    border-color: transparent;
    background: transparent;
    color: var(--ds-text-primary);
    box-shadow: none;

    &:hover {
      border-color: var(--ds-border-subtle);
      background: var(--ds-hover-bg);
    }
  }
}

.outline-pop-enter-active {
  transition:
    opacity 200ms cubic-bezier(0.23, 1, 0.32, 1),
    transform 220ms cubic-bezier(0.23, 1, 0.32, 1);
}

.outline-pop-leave-active {
  transition:
    opacity 150ms cubic-bezier(0.23, 1, 0.32, 1),
    transform 180ms cubic-bezier(0.23, 1, 0.32, 1);
}

.outline-pop-enter-from,
.outline-pop-leave-to {
  opacity: 0;
  transform: translateX(-24px);
}

.doc-mode-enter-enter-active {
  transition:
    opacity 170ms cubic-bezier(0.23, 1, 0.32, 1),
    transform 170ms cubic-bezier(0.23, 1, 0.32, 1);
}

.doc-mode-enter-leave-active {
  display: none;
}

.doc-mode-enter-enter-from {
  opacity: 0;
  transform: translateY(5px);
}

.source-preview-slide-enter-active {
  transition:
    opacity 200ms cubic-bezier(0.23, 1, 0.32, 1),
    transform 200ms cubic-bezier(0.23, 1, 0.32, 1);
}

.source-preview-slide-leave-active {
  transition:
    opacity 140ms cubic-bezier(0.23, 1, 0.32, 1),
    transform 140ms cubic-bezier(0.23, 1, 0.32, 1);
}

.source-preview-slide-enter-from,
.source-preview-slide-leave-to {
  opacity: 0;
  transform: translateX(12px);
}

@media (prefers-reduced-motion: reduce) {
  .outline-pop-enter-active,
  .outline-pop-leave-active,
  .inspector-fab-fade-enter-active,
  .inspector-fab-fade-leave-active,
  .doc-mode-enter-enter-active,
  .source-preview-slide-enter-active,
  .source-preview-slide-leave-active {
    transition: opacity 110ms ease;
  }

  .outline-pop-enter-from,
  .outline-pop-leave-to,
  .inspector-fab-fade-enter-from,
  .inspector-fab-fade-leave-to,
  .doc-mode-enter-enter-from,
  .source-preview-slide-enter-from,
  .source-preview-slide-leave-to {
    transform: none;
  }
}

:global(.ds-page-animations-off) .outline-pop-enter-active,
:global(.ds-page-animations-off) .outline-pop-leave-active,
:global(.ds-page-animations-off) .inspector-fab-fade-enter-active,
:global(.ds-page-animations-off) .inspector-fab-fade-leave-active,
:global(.ds-page-animations-off) .doc-mode-enter-enter-active,
:global(.ds-page-animations-off) .source-preview-slide-enter-active,
:global(.ds-page-animations-off) .source-preview-slide-leave-active {
  transition: none;
}

.canvas-drop-overlay {
  position: absolute;
  inset: 12px;
  z-index: 18;
  display: flex;
  align-items: center;
  justify-content: center;
  border-radius: 6px;
  border: 1.5px dashed var(--ds-brand);
  background: color-mix(in srgb, var(--ds-bg-panel-elevated) 84%, transparent);
  backdrop-filter: blur(3px);
  pointer-events: none;

  &.is-limit {
    border-color: var(--ds-warning-border);
  }
}

.canvas-drop-card {
  display: flex;
  align-items: center;
  gap: 12px;
  max-width: min(460px, calc(100% - 32px));
  padding: 14px 18px;
  border-radius: 6px;
  border: 1px solid var(--ds-border-default);
  background: var(--ds-bg-panel);
  color: var(--ds-text-primary);
  box-shadow: 0 8px 24px rgb(0 0 0 / 0.08);
}

.canvas-drop-overlay.is-limit .canvas-drop-card {
  border-color: var(--ds-warning-border);
}

.canvas-drop-icon {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 36px;
  height: 36px;
  border-radius: 4px;
  background: var(--ds-active-bg);
  color: var(--ds-brand);
  flex-shrink: 0;
}

.canvas-drop-overlay.is-limit .canvas-drop-icon {
  background: var(--ds-warning-bg);
  color: var(--ds-warning);
}

.canvas-drop-copy {
  display: flex;
  flex-direction: column;
  gap: 3px;
  min-width: 0;

  strong {
    font-size: 13.5px;
    font-weight: 600;
    line-height: 1.35;
    color: var(--ds-text-primary);
  }

  span {
    font-size: 12px;
    line-height: 1.45;
    color: var(--ds-text-muted);
  }

  em {
    font-style: normal;
    color: var(--ds-text-secondary);
    font-variant-numeric: tabular-nums;
  }
}

.canvas-drop-overlay.is-limit .canvas-drop-copy strong {
  color: var(--ds-warning);
}

.canvas-drop-fade-enter-active,
.canvas-drop-fade-leave-active {
  transition: opacity 140ms cubic-bezier(0.23, 1, 0.32, 1), transform 140ms cubic-bezier(0.23, 1, 0.32, 1);
}

.canvas-drop-fade-enter-from,
.canvas-drop-fade-leave-to {
  opacity: 0;
  transform: scale(0.99);
}

@media (prefers-reduced-motion: reduce) {
  .canvas-drop-fade-enter-active,
  .canvas-drop-fade-leave-active {
    transition: opacity 120ms ease;
  }

  .canvas-drop-fade-enter-from,
  .canvas-drop-fade-leave-to {
    transform: none;
  }
}

:global(.ds-page-animations-off) .canvas-drop-fade-enter-active,
:global(.ds-page-animations-off) .canvas-drop-fade-leave-active {
  transition: none;
}

.doc-canvas-scroll {
  @include doc.studio-document-canvas-scroll;
}

@media (prefers-reduced-motion: reduce) {
  .doc-canvas-scroll,
  .doc-paper {
    transition: none;
  }
}

:global(.ds-page-animations-off) .doc-canvas-scroll,
:global(.ds-page-animations-off) .doc-paper {
  transition: none;
}

.doc-paper {
  @include doc.studio-document-paper;
}

.toolbar-skeleton-bar {
  flex-shrink: 0;
  border-bottom: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-panel-elevated);
  padding: 0 16px;
  overflow: hidden;

  &.is-two-row {
    padding: 0;

    .toolbar-skeleton-rail {
      flex-direction: column;
      align-items: stretch;
      gap: 0;
      min-height: 0;
    }

    .toolbar-skeleton-band {
      width: 100%;
      min-height: 36px;
      padding: 4px 12px;

      &.is-actions {
        border-top: 1px solid var(--ds-border-subtle);
      }
    }
  }
}

.toolbar-skeleton-rail {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 5px;
  min-height: 40px;
}

.toolbar-skeleton-band {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 5px;
  box-sizing: border-box;
}

.toolbar-skeleton-sep {
  width: 1px;
  height: 16px;
  margin: 0 5px;
  background: var(--ds-border-default);
  flex-shrink: 0;
}

.paper-loading {
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.skel-meta-cat {
  width: 92px;
  height: 24px;
  border: 1px solid var(--ds-border-subtle);
}

.paper-skel-body {
  display: flex;
  flex-direction: column;
  gap: 16px;
  padding-top: 6px;
}

.paper-skel-paragraph {
  display: flex;
  flex-direction: column;
  gap: 11px;
}

.paper-skel-quote {
  display: flex;
  flex-direction: column;
  gap: 9px;
  padding: 12px 16px;
  border-radius: 4px;
  border: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-panel);
}

.paper-skel-list {
  display: flex;
  flex-direction: column;
  gap: 10px;
  padding-left: 8px;
}

.paper-skel-li {
  display: flex;
  align-items: center;
  gap: 10px;
}

.paper-skel-bullet {
  width: 5px;
  height: 5px;
  border-radius: 50%;
  background: var(--ds-border-strong);
  opacity: 0.55;
  flex-shrink: 0;
}

.paper-error-state {
  padding: 64px 20px;
  text-align: center;
}

.state-title {
  margin: 0 0 8px;
  font-size: 16px;
  font-weight: 700;
}

.state-desc {
  margin: 0 0 16px;
  font-size: 13px;
  color: var(--ds-text-muted);
}

.state-actions {
  display: inline-flex;
  gap: 8px;
}

// =============== 无框大标题、元信息行与可视化文档正文（与资源编辑器共用 _studio-document.scss） ===============
@include doc.studio-document-editor-content;

.meta-category-btn {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 24px;
  padding: 0 8px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 4px;
  background: var(--ds-bg-panel);
  color: var(--ds-text-primary);
  font: inherit;
  font-size: 12px;
  font-weight: 500;
  cursor: pointer;
  transition: border-color 140ms ease, background-color 140ms ease;

  &:hover:not(:disabled) {
    border-color: var(--ds-border-strong);
    background: var(--ds-hover-bg);
  }

  &.is-unset {
    border-style: dashed;
    color: var(--ds-warning);
    border-color: var(--ds-warning-border);
  }
}

.meta-cat-mark {
  width: 3px;
  height: 10px;
  border-radius: 1px;
  flex-shrink: 0;

  &.tone-brand { background: var(--ds-brand); }
  &.tone-emerald { background: var(--ds-res-on); }
  &.tone-gold { background: var(--ds-folder-accent); }
  &.tone-muted { background: var(--ds-text-muted); }
}

.meta-ghost-btn {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 24px;
  padding: 0 8px;
  border: 1px solid transparent;
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-secondary);
  font: inherit;
  font-size: 12px;
  cursor: pointer;
  transition: background-color 140ms ease, color 140ms ease, border-color 140ms ease;

  &:hover:not(:disabled) {
    border-color: var(--ds-border-subtle);
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }
}

.doc-prosemirror {
  :deep(.ProseMirror) {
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
  }
}

.doc-body-source {
  display: grid;
  align-items: start;
  gap: 16px;
  padding-bottom: 38px;

  &.has-preview { grid-template-columns: repeat(auto-fit, minmax(min(100%, 264px), 1fr)); }
}

.plain-textarea.source-textarea {
  padding: 8px 10px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 6px;
  font-family: var(--ds-font-mono);
  font-size: 13px;

  &:focus-visible { outline: 2px solid var(--ds-focus-ring); }
}

.source-preview {
  min-width: 0;
  min-height: 80px;
  padding: 8px 10px;
  border-left: 1px solid var(--ds-border-subtle);
  overflow-wrap: anywhere;
}

// =============== 旧版纯文本帖无框编辑 ===============
.doc-body-plain {
  display: flex;
  flex-direction: column;
  gap: 20px;
  padding-bottom: 80px;
}

.plain-textarea {
  width: 100%;
  min-height: 380px;
  padding: 4px 0;
  border: none;
  outline: none;
  resize: vertical;
  background: transparent;
  color: var(--ds-text-primary);
  font: inherit;
  font-size: 15px;
  line-height: 1.85;
}

.plain-attachments {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding-top: 14px;
  border-top: 1px solid var(--ds-border-subtle);
}

.plain-att-head {
  font-size: 12.5px;
  font-weight: 600;
  color: var(--ds-text-secondary);
}

.plain-att-row {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 8px 10px;
  border-radius: 4px;
  border: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-panel);
  font-size: 13px;
}

.plain-att-name {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.plain-att-size {
  font-size: 12px;
  color: var(--ds-text-muted);
}

.plain-att-remove {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 24px;
  padding: 0 8px;
  border-radius: 4px;
  border: 1px solid var(--ds-border-subtle);
  background: transparent;
  color: var(--ds-text-secondary);
  font: inherit;
  font-size: 12px;
  cursor: pointer;

  &:hover:enabled {
    border-color: var(--ds-error-border);
    background: var(--ds-error-bg);
    color: var(--ds-error);
  }
}

// =============== 底部静默文档状态条 ===============
.doc-statusbar {
  @include doc.studio-document-statusbar;
}

.status-left,
.status-right {
  display: flex;
  align-items: center;
  gap: 7px;
  white-space: nowrap;
}

.status-sep {
  opacity: 0.45;
}

.status-link-btn {
  padding: 1px 4px;
  border: none;
  border-radius: 3px;
  background: transparent;
  color: inherit;
  font: inherit;
  cursor: pointer;
  transition: background-color 140ms ease, color 140ms ease;

  &:hover,
  &.is-active {
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }
}

.status-right .is-over {
  color: var(--ds-error);
  font-weight: 600;
}

.modal-footer-row {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
}

.confirm-text {
  margin: 0;
  font-size: 13.5px;
  line-height: 1.65;
  color: var(--ds-text-secondary);
}

@media (max-width: 900px) {
  .doc-topbar {
    padding: 0 10px;
    gap: 8px;
  }

  .back-label,
  .doc-live-title,
  .status-hint {
    display: none;
  }
}
</style>

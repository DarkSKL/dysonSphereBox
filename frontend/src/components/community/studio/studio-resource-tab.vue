<script setup lang="ts">
import {createEmptyBindings} from '../../../composables/forum/useForumDraftResources'
import {
  AlertCircle,
  ArrowLeft,
  Eye,
  History,
  PencilLine,
  Save,
  Send,
} from '@lucide/vue'
import {checkMarketPrecheck, countEffectiveChars} from '../../../utils/moderation-feedback'
import Link from '@tiptap/extension-link'
import Placeholder from '@tiptap/extension-placeholder'
import StarterKit from '@tiptap/starter-kit'
import {EditorContent, useEditor} from '@tiptap/vue-3'
import {useMessage} from 'naive-ui'
import {computed, nextTick, onActivated, onBeforeUnmount, onDeactivated, onMounted, ref, watch} from 'vue'
import {useRouter} from 'vue-router'
import {
  activateStudioTab,
  closeStudioTab,
  reviseRejectedStudioTab,
  openStudioNewResource,
  setStudioWidthMode,
  studioWidthMode,
  updateStudioTab,
  useCreatorStudio,
  type CreatorStudioReceipt,
  type CreatorStudioTab,
} from '../../../composables/community/useCreatorStudio'
import {useStudioResourceSession} from '../../../composables/community/useStudioResourceSession'
import type {EnvironmentTabId} from '../../../composables/dysonSphere/useEnvironmentState'
import {useForumImageDrop, type ForumImageInsertTarget} from '../../../composables/forum/useForumImageDrop'
import {usePageAnimations} from '../../../composables/usePageAnimations'
import {registerStudioResourceTourController} from '../../../tutorials/studio-tour-bridge'
import type {environment} from '../../../../wailsjs/go/models'
import {accountUser, defaultAvatarUrl, resolveAvatarUrl} from '../../../services/system/account'
import {inspectModPackage} from '../../../services/dysonSphere/environment'
import {serverAddressReady, serverEffectiveAddress} from '../../../services/system/server'
import {releaseForumLocalPreviews} from '../../../services/forum/forum'
import {
  checkInlineContentMatchesSHA256,
  collectMarketVersionLabels,
  evaluateMarketVersionChange,
  isReleasedMarketResource,
  marketActions,
  marketAttachmentLimit,
  marketContentLimit,
  measureMarketText,
  pendingMarketTarget,
  selectMarketImages,
  suggestNextVersionLabel,
  type MarketVersionEvaluation,
} from '../../../services/community/market'
import {hasDraggedFiles} from '../../../services/wails-file-drop'
import type {ForumDraftBindings, ForumResource, ForumSelectedLocalFile} from '../../../types/forum'
import type {MarketLocalImage, MarketMediaDTO, ResourceType} from '../../../types/market'
import {formatForumEmojiToken, type ForumEmojiItem} from '../../../utils/forum/forum-emojis'
import {
  countForumEmojis,
  extractReferencedResourceSlots,
  markdownToTiptapHtml,
  tiptapDocToMarkdown,
} from '../../../utils/forum/forum-markdown'
import {countForumStyles} from '../../../utils/forum/forum-source-style'
import {normalizeForumTextStyle, type ForumTextStyleChange} from '../../../utils/forum/forum-text-style'
import {formatErrorMessage, formatFileSize} from '../../../utils/format'
import CommunityEmojiText from '../../common/community-emoji-text.vue'
import OrbitalLoader from '../../common/orbital-loader.vue'
import ResourceTabIcon from '../../dysonSphere/environment/resource-tab-icon.vue'
import {
  buildMarketDescriptionBlocks,
  candidateFileExtension,
  limitBytesFor,
  limitExtensionsFor,
  mapMarketMediaToForumResources,
  resourceTypeMeta,
} from '../../dysonSphere/market/market-helpers'
import MarketLibraryPickerModal from '../../dysonSphere/market/market-library-picker-modal.vue'
import ForumBodyRenderer from '../../forum/content/forum-body-renderer.vue'
import ForumCoverPicker from '../../forum/media/forum-cover-picker.vue'
import ForumCoverPresetModal from '../../forum/media/forum-cover-preset-modal.vue'
import ForumEditorBubbleMenu from '../../forum/editor/forum-editor-bubble-menu.vue'
import {forumColumnsExtensions} from '../../forum/editor/extensions/forum-editor-columns'
import ForumEditorOutline from '../../forum/editor/forum-editor-outline.vue'
import {forumTableExtensions, pasteForumMarkdownTable} from '../../forum/editor/extensions/forum-editor-table'
import ForumEditorToolbar from '../../forum/editor/forum-editor-toolbar.vue'
import {extractOutlineFromProseMirrorDoc, type DocOutlineHeading} from '../../../utils/forum/forum-outline'
import type {DocAttachmentItem, DocOutlineTab, DocPublishCheckItem} from '../../../types/forum-editor'
import {ForumEmojiNode} from '../../forum/editor/extensions/forum-emoji-node'
import ForumImagePickerModal from '../../forum/picker/forum-image-picker-modal.vue'
import {ForumResourceNode} from '../../forum/editor/extensions/forum-resource-node'
import type {ForumSlashActionId} from '../../forum/editor/forum-slash-commands'
import {ForumSlashExtension, type ForumSlashSuggestState} from '../../forum/editor/extensions/forum-slash-extension'
import ForumSlashMenu from '../../forum/editor/forum-slash-menu.vue'
import ForumTableControls from '../../forum/editor/forum-table-controls.vue'
import {ForumStyledCode, ForumTextStyleMark} from '../../forum/editor/extensions/forum-text-style-mark'
import CreatorStudioReceiptView from './creator-studio-receipt-view.vue'
import DocStudioShell from './doc-studio-shell.vue'
import StudioResourceInspector, {
  type ContentHashStatus,
  type ResourceFieldTarget,
} from './studio-resource-inspector.vue'

// =============== 创作台「5 类社区资源」临时标签适配器 ===============
// 说明：复用共用三栏壳 DocStudioShell 与论坛富文本工具链，为单个资源标签提供独立的 MarketDraft、
//       5 类类型切换、本机资源库挑选、16:9 封面、带表情的卡片简介与更新日志、正文插图与实时渲染预览。
// 交互：支持多标签并行创作与实时同步标签标题/未保存点；提交后展示清晰审核回执，支持直达市场查看或续写下一份作品。
// 边界：由 /community/studio 通过 KeepAlive 按 tab.id 保活，失活时自动暂停全局快捷键与粘贴监听，关闭时回收预览令牌。

const props = withDefaults(defineProps<{
  readonly tab: CreatorStudioTab
  readonly pageActive?: boolean
  readonly actionsTeleportTarget?: string | HTMLElement | null
}>(), {
  pageActive: true,
  actionsTeleportTarget: '#creator-studio-header-actions',
})

const message = useMessage()
const router = useRouter()
const {activeTabId} = useCreatorStudio()
const {pageAnimationsEnabled} = usePageAnimations()

const session = useStudioResourceSession({
  resourceId: props.tab.resourceId,
  revisionFeedback: () => props.tab.revisionFeedback,
  resourceType: props.tab.resourceType,
  restoreLocalDraft: props.tab.restoreLocalDraft,
  tourDemo: props.tab.isTourDemo,
})

const TYPE_ICON_MAP: Record<ResourceType, EnvironmentTabId> = {
  mod: 'mods',
  blueprint: 'blueprints',
  save: 'saves',
  mecha: 'mechas',
  shell: 'shells',
}

const HIDDEN_SLASH_COMMANDS: readonly ForumSlashActionId[] = [
  'insert-blueprint',
  'insert-mod',
  'insert-save',
  'insert-video',
  'insert-mention',
]

// =============== 布局与交互状态 ===============
const shellRef = ref<InstanceType<typeof DocStudioShell> | null>(null)
const inspectorRef = ref<InstanceType<typeof StudioResourceInspector> | null>(null)
const titleTextareaRef = ref<HTMLTextAreaElement | null>(null)
const slashMenuRef = ref<InstanceType<typeof ForumSlashMenu> | null>(null)
const coverPickerRef = ref<InstanceType<typeof ForumCoverPicker> | null>(null)

const isActive = ref(true)
const studioActionsActive = computed(() => (
  isActive.value && props.pageActive && !props.tab.receipt && activeTabId.value === props.tab.id
))
const widthMode = computed({
  get: () => studioWidthMode.value,
  set: (mode) => setStudioWidthMode(mode),
})
const previewMode = ref(false)
const leftOpen = ref(false)
const rightUserToggled = ref(false)
const rightOpen = ref(true)
const outlineTab = ref<DocOutlineTab>('outline')
const studioWidth = ref(1440)

function handleStudioWidthChange(width: number): void {
  studioWidth.value = width
  if (!rightUserToggled.value) {
    rightOpen.value = width >= 1120
  }
}

function handleRightOpenUpdate(open: boolean): void {
  rightUserToggled.value = true
  rightOpen.value = open
}
const reviewNoticeDismissed = ref(false)
const styleTransaction = ref(0)
const avatarLoadFailed = ref(false)
const coverCropping = ref(false)
const coverPresetModalOpen = ref(false)

const imageModalOpen = ref(false)
const croppingImageSlot = ref('')
const croppingImageFile = ref<ForumSelectedLocalFile | null>(null)
const linkModalOpen = ref(false)
const linkUrlInput = ref('')

const outlineHeadings = ref<DocOutlineHeading[]>([])
const activeHeadingId = ref('')
const slashSuggest = ref<ForumSlashSuggestState>({
  active: false,
  query: '',
  from: 0,
  to: 0,
  coords: {left: 0, top: 0, bottom: 0},
})

let syncingFromEditor = false
let headingHighlightTimer: ReturnType<typeof setTimeout> | null = null
let titleResizeTimer: number | undefined

// =============== 响应式业务派生 ===============
const draft = session.draft
const limits = session.limits
const overview = session.overview
const localDraft = session.localDraft
const editingResource = session.editingDetail
const submitting = computed(() => session.busy.value.has('publish'))
const isEditMode = computed(() => draft.value.id > 0 || Boolean(props.tab.resourceId))
const currentType = computed<ResourceType>(() => draft.value.meta.resourceType)
const typeMeta = computed(() => resourceTypeMeta(currentType.value))

const authorDisplayName = computed(() => (
  accountUser.value?.nickName?.trim() || accountUser.value?.userName?.trim() || '社区作者'
))

const authorAvatarUrl = computed(() => {
  if (avatarLoadFailed.value) return defaultAvatarUrl
  const raw = accountUser.value?.headerImg?.trim()
  if (!raw) return defaultAvatarUrl
  return resolveAvatarUrl(raw, serverEffectiveAddress.value, serverAddressReady.value) || defaultAvatarUrl
})

const maxTitleChars = 80
const maxVersionLabelChars = 32
const maxGameVersionChars = 40
const maxTags = 5
const maxTagChars = 24
const maxSummaryLogical = 200
const maxSummaryRaw = 400
const maxChangelogLogical = 1000
const maxChangelogRaw = 1500
const maxDescriptionChars = computed(() => marketContentLimit(limits.value, 'maxDescriptionChars'))
const maxDescriptionImages = computed(() => marketContentLimit(limits.value, 'maxDescriptionImages'))
const maxDescriptionImageBytes = computed(() => marketAttachmentLimit(limits.value, 'image'))
const maxDescriptionEmojis = computed(() => marketContentLimit(limits.value, 'maxDescriptionEmojis'))
const maxDescriptionStyles = computed(() => marketContentLimit(limits.value, 'maxDescriptionStyles'))
const maxSummaryEmojis = computed(() => marketContentLimit(limits.value, 'maxSummaryEmojis'))
const maxChangelogEmojis = computed(() => marketContentLimit(limits.value, 'maxChangelogEmojis'))
const maxFileBytes = computed(() => limitBytesFor(limits.value, currentType.value))
const allowedExtensions = computed(() => limitExtensionsFor(limits.value, currentType.value))
const maxCoverBytes = computed(() => limitBytesFor(limits.value, 'cover'))
const fileBusy = computed(() => session.busy.value.has('file'))
const coverBusy = computed(() => session.busy.value.has('cover'))
const {coverPreviewUrl, coverPreset, autoCoverPresetId, coverPresets, recommendedCoverGroup, removedCoverBytes} = session
watch([studioActionsActive, rightOpen], ([active, open]) => {
  if (!active || !open) coverPresetModalOpen.value = false
})

const matchingResourceCategories = computed(() => {
  const kind = currentType.value
  return session.resourceCategories.value
    .filter((cat) => cat.enabled && (!cat.resourceType || cat.resourceType === kind))
    .sort((a, b) => a.sort - b.sort || a.id - b.id)
    .map((cat) => ({label: cat.name, value: cat.id}))
})

const inlineCodeBytes = computed(() => new TextEncoder().encode(draft.value.meta.blueprintCode || '').length)
const inlineCodeLimitBytes = computed(() => (
  currentType.value === 'shell'
    ? limitBytesFor(limits.value, 'shell')
    : marketAttachmentLimit(limits.value, 'blueprintSingle')
))
const effectiveFileLimitBytes = computed(() => {
  const file = draft.value.file
  if (currentType.value === 'blueprint' && file && candidateFileExtension(file) === '.txt') {
    return marketAttachmentLimit(limits.value, 'blueprintSingle')
  }
  return maxFileBytes.value
})
const selectedFileInvalidExt = computed(() => {
  const file = draft.value.file
  if (!file || file.directory) return false
  const ext = candidateFileExtension(file)
  return !ext || !allowedExtensions.value.includes(ext)
})

const inlineSwitchLabels = computed(() => {
  if (currentType.value === 'shell') {
    return {
      upload: '上传 .txt 文件',
      inline: '粘贴球壳码',
      placeholder: '粘贴以 DYBP: 开头的戴森球壳编码…',
      label: '内联球壳编码',
    }
  }
  return {
    upload: '上传 .txt / .zip',
    inline: '粘贴蓝图码',
    placeholder: '粘贴以 BLUEPRINT: 开头的单蓝图编码…',
    label: '内联蓝图编码',
  }
})

const hasExistingCover = computed(() => Boolean(
  isEditMode.value && editingResource.value?.hasCover && !draft.value.meta.removeCover && !draft.value.cover && !coverPreset.value,
))
const canRestoreCover = computed(() => {
  const original = editingResource.value
  if (!isEditMode.value || !original || (!original.hasCover && !original.coverPreset)) return false
  return Boolean(draft.value.cover || draft.value.meta.removeCover || coverPreset.value !== (original.coverPreset ?? ''))
})

const titleCharCount = computed(() => Array.from(draft.value.meta.title.trim()).length)
const descriptionCharCount = computed(() => Array.from(draft.value.meta.description || '').length)
const descriptionEmojiCount = computed(() => countForumEmojis(draft.value.meta.description || ''))
const descriptionStyleCount = computed(() => countForumStyles(draft.value.meta.description || ''))
const descriptionImageCount = computed(() => draft.value.descriptionImages.length)
const summaryMetrics = computed(() => measureMarketText(draft.value.meta.summary || ''))
const changelogMetrics = computed(() => measureMarketText(draft.value.meta.changelog || ''))

// =============== 已上架资源版本自动判定与实时审验 ===============
// 说明：已上架资源（visible 或已有历史版本）不再使用手动模式切换，而是按填写版本号与当前线上版本的比较结果自动分流：
//       与当前线上版本一致时允许仅改说明或直接重新上传覆盖当前文件；严格高于当前线上版本时自动进入发新版本流
//       （新文件必填、本机 SHA-256 重复拦截与更新日志 ≥2 字实时审验）；低于/等效/重复历史/非法格式时阻断提交。
const contentHashStatus = ref<ContentHashStatus>('idle')
let initialOnlineChangelog = ''
let savedMetaChangelog = ''
let savedNewVersionChangelog = ''
let hasEnteredNewVersion = false
let hashCheckSeq = 0
let inlineHashTimer: number | undefined

const isReleasedEdit = computed(() => (
  isEditMode.value && isReleasedMarketResource(editingResource.value)
))
const versionEvaluation = computed<MarketVersionEvaluation>(() => (
  isReleasedEdit.value
    ? evaluateMarketVersionChange(draft.value.meta.versionLabel, editingResource.value)
    : 'same'
))
const isNewVersionMode = computed(() => (
  isReleasedEdit.value && versionEvaluation.value === 'higher'
))
const hasStagedNewContent = computed(() => Boolean(
  draft.value.file
  || (draft.value.meta.source === 'inline' && typeMeta.value.supportsInlineCode && draft.value.meta.blueprintCode.trim()),
))
const suggestedVersionLabel = computed(() => {
  const item = editingResource.value
  if (!item) return ''
  return suggestNextVersionLabel(item.versionLabel || '', collectMarketVersionLabels(item))
})
const versionErrorMessage = computed<string>(() => {
  if (Array.from(draft.value.meta.versionLabel || '').length > maxVersionLabelChars) {
    return `版本号不能超过 ${maxVersionLabelChars} 字`
  }
  if (!isReleasedEdit.value) return ''
  const onlineVer = editingResource.value?.versionLabel?.trim() || ''
  switch (versionEvaluation.value) {
    case 'empty':
      return '请填写版本号'
    case 'invalid':
      return onlineVer
        ? `版本号格式无效，请保持 ${onlineVer} 或填写更高的数字版本号`
        : '版本号格式无效，请使用数字版本号（如 1.0.2）'
    case 'lower':
      return onlineVer
        ? `版本号不能低于当前线上版本（当前 ${onlineVer}）`
        : '版本号不能低于当前线上版本'
    case 'equivalent':
      return '版本号与当前线上版本等效，发布新版本请提高版本号'
    case 'duplicate':
      return '版本号与历史版本重复，请填写更高的版本号'
    default:
      return ''
  }
})
const gameVersionErrorMessage = computed<string>(() => (
  Array.from(draft.value.meta.gameVersion || '').length > maxGameVersionChars
    ? `游戏版本号不能超过 ${maxGameVersionChars} 字`
    : ''
))
const modCategoryErrorMessage = computed<string>(() => {
  if (currentType.value !== 'mod') return ''
  const ids = draft.value.meta.modCategoryIds
  if (ids.length > 2) return '模组分类最多选择 2 个'
  if (new Set(ids).size !== ids.length) return '模组分类不能重复'
  if (ids.length > 0 && session.modCategories.value.length > 0) {
    const validIds = new Set(session.modCategories.value.map((cat) => cat.id))
    if (ids.some((id) => !validIds.has(id))) {
      return '所选模组分类已停用或无效，请重新选择'
    }
  }
  return ''
})
const selectedModCategoryNames = computed<string[]>(() => {
  const byId = new Map(session.modCategories.value.map((cat) => [cat.id, cat.name]))
  return draft.value.meta.modCategoryIds.map((id) => byId.get(id)).filter((name): name is string => Boolean(name))
})
const categoryErrorMessage = computed<string>(() => {
  if (currentType.value === 'mod') return ''
  const id = draft.value.meta.categoryId
  if (!id || session.resourceCategories.value.length === 0) return ''
  const valid = matchingResourceCategories.value.some((cat) => cat.value === id)
  return valid ? '' : '所选细分分类已停用或与当前类型不匹配，请重新选择'
})
const selectedResourceCategoryName = computed<string>(() => {
  if (currentType.value === 'mod' || !draft.value.meta.categoryId) return ''
  return matchingResourceCategories.value.find((cat) => cat.value === draft.value.meta.categoryId)?.label || ''
})
const tagsErrorMessage = computed<string>(() => {
  const tags = draft.value.meta.tags
  if (tags.length > maxTags) return `自定义标签最多添加 ${maxTags} 个`
  if (tags.some((tag) => !tag.trim())) return '自定义标签不能为空'
  if (tags.some((tag) => Array.from(tag).length > maxTagChars)) {
    return `单个自定义标签不能超过 ${maxTagChars} 字`
  }
  return ''
})
const summaryErrorMessage = computed<string>(() => {
  const raw = draft.value.meta.summary || ''
  if (raw.includes('[[resource:')) return '卡片简介不可包含正文图片占位标记'
  if (summaryMetrics.value.emojiCount > maxSummaryEmojis.value) {
    return `卡片简介最多使用 ${maxSummaryEmojis.value} 个表情`
  }
  if (summaryMetrics.value.logicalLength > maxSummaryLogical) {
    return `卡片简介不能超过 ${maxSummaryLogical} 字`
  }
  if (summaryMetrics.value.rawLength > maxSummaryRaw) {
    return `卡片简介编码长度超过 ${maxSummaryRaw} 字符上限，请精简文本或表情`
  }
  return ''
})
const changelogTrimmedLogicalLength = computed(() => countEffectiveChars(draft.value.meta.changelog))
const changelogTooShort = computed(() => (
  isNewVersionMode.value && changelogTrimmedLogicalLength.value < session.precheckLimits.value.changelogMinCharsOnUpdate
))
const changelogErrorMessage = computed<string>(() => {
  const raw = draft.value.meta.changelog || ''
  if (raw.includes('[[resource:')) return '更新日志不可包含正文图片占位标记'
  if (changelogMetrics.value.emojiCount > maxChangelogEmojis.value) {
    return `更新日志最多使用 ${maxChangelogEmojis.value} 个表情`
  }
  if (changelogMetrics.value.logicalLength > maxChangelogLogical) {
    return `更新日志不能超过 ${maxChangelogLogical} 字`
  }
  if (changelogMetrics.value.rawLength > maxChangelogRaw) {
    return `更新日志编码长度超过 ${maxChangelogRaw} 字符上限，请精简文本或表情`
  }
  if (changelogTooShort.value) return `发布新版本请填写更新日志（至少 ${session.precheckLimits.value.changelogMinCharsOnUpdate} 个有效字符）`
  return ''
})
const coverErrorMessage = computed<string>(() => {
  if (draft.value.cover && coverPreset.value) return '上传封面和官方预选封面只能选择一种'
  if (draft.value.cover && draft.value.cover.size > maxCoverBytes.value) {
    return `封面图超过 ${formatFileSize(maxCoverBytes.value)} 上限`
  }
  if (draft.value.meta.removeCover && (!isEditMode.value || Boolean(draft.value.cover))) {
    return '封面移除标记冲突，请重新选择或恢复封面'
  }
  return ''
})

// =============== 托管配额预检与上传遮罩文案 ===============
// 说明：按服务端配额口径估算本次待上传资源文件、封面图与本地正文插图增量；
//       新建与发新版本叠加全量体积，同版本覆盖扣除被替换的旧主文件体积，避免误拦截又能在超额前及时提示。
const quotaLimitBytes = computed(() => overview.value?.quotaBytes || limits.value?.quotaBytes || 0)
const quotaUsedBytes = computed(() => overview.value?.usedBytes ?? 0)
const localDescriptionImagesBytes = computed(() => (
  draft.value.descriptionImages.reduce(
    (sum, img) => sum + (img.kind === 'local' ? Math.max(0, img.size) : 0),
    0,
  )
))
const pendingUploadBytes = computed(() => {
  const meta = draft.value.meta
  let fileBytes = 0
  if (meta.source === 'inline' && typeMeta.value.supportsInlineCode) {
    fileBytes = meta.blueprintCode.trim() ? inlineCodeBytes.value : 0
  } else if (draft.value.file && !draft.value.file.directory) {
    fileBytes = Math.max(0, draft.value.file.size)
  }
  const coverBytes = !coverPreset.value && draft.value.cover ? Math.max(0, draft.value.cover.size) : 0
  if (isEditMode.value && !isNewVersionMode.value) {
    const replacedFileDelta = fileBytes > 0
      ? Math.max(0, fileBytes - (editingResource.value?.fileSize ?? 0))
      : 0
    return replacedFileDelta + coverBytes + localDescriptionImagesBytes.value
  }
  return fileBytes + coverBytes + localDescriptionImagesBytes.value
})
// 预选封面自身占用为零，替换或清除旧独立封面后先归还其实际文件字节。
const retainedBytes = computed(() => Math.max(0, quotaUsedBytes.value - removedCoverBytes.value))
const quotaErrorMessage = computed<string>(() => {
  if (!overview.value || quotaLimitBytes.value <= 0) return ''
  const projected = retainedBytes.value + pendingUploadBytes.value
  if (projected > quotaLimitBytes.value) {
    const remaining = Math.max(0, quotaLimitBytes.value - retainedBytes.value)
    return `预计超出托管配额（剩余 ${formatFileSize(remaining)}，本次约需 ${formatFileSize(pendingUploadBytes.value)}）`
  }
  return ''
})

const hasUploadingFilePayload = computed(() => Boolean(
  !isEditMode.value
  || draft.value.file
  || draft.value.cover
  || draft.value.descriptionImages.some((img) => img.kind === 'local')
  || (draft.value.meta.source === 'inline' && typeMeta.value.supportsInlineCode && draft.value.meta.blueprintCode.trim()),
))
const uploadingHeadline = computed(() => (
  hasUploadingFilePayload.value ? '上传文件中，请勿关闭盒子' : '正在提交修改，请勿关闭盒子'
))
const uploadingDetailSummary = computed(() => {
  const parts: string[] = []
  const title = draft.value.meta.title.trim()
  if (title) parts.push(title)
  if (draft.value.file) {
    parts.push(
      draft.value.file.directory
        ? `${draft.value.file.name}（目录打包上传）`
        : `${draft.value.file.name} (${formatFileSize(draft.value.file.size)})`,
    )
  } else if (draft.value.meta.source === 'inline' && typeMeta.value.supportsInlineCode && draft.value.meta.blueprintCode.trim()) {
    parts.push(`${inlineSwitchLabels.value.label} (${formatFileSize(inlineCodeBytes.value)})`)
  }
  const localImagesCount = draft.value.descriptionImages.filter((img) => img.kind === 'local').length
  if (draft.value.cover) parts.push('含封面图')
  if (localImagesCount > 0) parts.push(`含 ${localImagesCount} 张插图`)
  return parts.join(' · ')
})
const submitCtaLabel = computed(() => {
  if (!isEditMode.value) return '发布资源'
  if (isNewVersionMode.value) return '发布新版本'
  if (isReleasedEdit.value) return '保存修改'
  return '提交修订'
})

watch(editingResource, (detail) => {
  contentHashStatus.value = 'idle'
  hashCheckSeq += 1
  if (inlineHashTimer !== undefined) {
    window.clearTimeout(inlineHashTimer)
    inlineHashTimer = undefined
  }
  initialOnlineChangelog = detail?.changelog || ''
  savedMetaChangelog = initialOnlineChangelog
  savedNewVersionChangelog = ''
  hasEnteredNewVersion = false
}, {immediate: true})

// 说明：版本号跨过当前线上版本进入或退出「发新版本」态时自动切换/暂存更新日志，不清空已选新文件以支持覆盖与发版无缝过渡。
watch(isNewVersionMode, (entering, previous) => {
  if (!isReleasedEdit.value || entering === previous) return
  if (entering) {
    savedMetaChangelog = draft.value.meta.changelog
    if (!hasEnteredNewVersion) {
      hasEnteredNewVersion = true
      if (draft.value.meta.changelog === initialOnlineChangelog) {
        draft.value.meta.changelog = ''
      }
    } else {
      draft.value.meta.changelog = savedNewVersionChangelog
    }
    return
  }
  savedNewVersionChangelog = draft.value.meta.changelog
  draft.value.meta.changelog = savedMetaChangelog
})

function applySuggestedVersion(): void {
  if (submitting.value || !suggestedVersionLabel.value) return
  draft.value.meta.versionLabel = suggestedVersionLabel.value
}

function restoreCurrentVersion(): void {
  if (submitting.value || !editingResource.value?.versionLabel) return
  draft.value.meta.versionLabel = editingResource.value.versionLabel
}

async function runCurrentContentHashCheck(): Promise<void> {
  const detail = editingResource.value
  if (!isNewVersionMode.value || !detail?.sha256) {
    contentHashStatus.value = 'idle'
    return
  }
  const meta = draft.value.meta
  if (meta.source === 'inline' && typeMeta.value.supportsInlineCode) {
    const code = meta.blueprintCode.trim()
    const prefix = currentType.value === 'shell' ? 'DYBP:' : 'BLUEPRINT:'
    if (!code || !code.startsWith(prefix)) {
      contentHashStatus.value = 'idle'
      return
    }
    const seq = ++hashCheckSeq
    contentHashStatus.value = 'checking'
    const matched = await checkInlineContentMatchesSHA256(meta.resourceType, code, detail.sha256)
    if (seq !== hashCheckSeq) return
    contentHashStatus.value = matched ? 'duplicate' : 'unique'
    return
  }
  const file = draft.value.file
  if (!file || file.directory || !file.path) {
    contentHashStatus.value = 'idle'
    return
  }
  const seq = ++hashCheckSeq
  contentHashStatus.value = 'checking'
  const matched = await marketActions.checkFileMatchesSHA256(file.path, detail.sha256)
  if (seq !== hashCheckSeq) return
  contentHashStatus.value = matched ? 'duplicate' : 'unique'
}

watch(
  () => [
    isNewVersionMode.value,
    draft.value.meta.source,
    draft.value.file?.path ?? '',
    Boolean(draft.value.file?.directory),
    draft.value.meta.blueprintCode,
    editingResource.value?.sha256 ?? '',
    draft.value.meta.resourceType,
  ] as const,
  ([active, source, filePath, isDir, code, expectedSha]) => {
    if (inlineHashTimer !== undefined) {
      window.clearTimeout(inlineHashTimer)
      inlineHashTimer = undefined
    }
    hashCheckSeq += 1
    if (!active || !expectedSha) {
      contentHashStatus.value = 'idle'
      return
    }
    if (source === 'inline' && typeMeta.value.supportsInlineCode) {
      const trimmed = code.trim()
      const prefix = currentType.value === 'shell' ? 'DYBP:' : 'BLUEPRINT:'
      if (!trimmed || !trimmed.startsWith(prefix)) {
        contentHashStatus.value = 'idle'
        return
      }
      contentHashStatus.value = 'checking'
      inlineHashTimer = window.setTimeout(() => {
        inlineHashTimer = undefined
        void runCurrentContentHashCheck()
      }, 240)
      return
    }
    if (!filePath || isDir) {
      contentHashStatus.value = 'idle'
      return
    }
    void runCurrentContentHashCheck()
  },
)

// =============== 模组包 BepInEx 5 上传前实时透视与强校验 ===============
// 说明：当资源类型为 mod 且选中本机包/目录时（含同版本覆盖与发新版本），自动调用后端 InspectModPackage 透视落位结构；
//       检验失败（如含 BepInEx 框架本体、winhttp.dll 或缺少 .dll）时阻断提交并标红文件校验项。
const modInspection = ref<environment.ModPackageInspection | null>(null)
const modInspectionLoading = ref(false)
const modInspectionError = ref('')
let modInspectSeq = 0
let modInspectPromise: Promise<void> | null = null

function resetModInspection(): void {
  modInspectSeq += 1
  modInspectPromise = null
  modInspection.value = null
  modInspectionLoading.value = false
  modInspectionError.value = ''
}

function runModPackageInspection(filePath: string): Promise<void> {
  const seq = ++modInspectSeq
  modInspection.value = null
  modInspectionError.value = ''
  modInspectionLoading.value = true
  const task = inspectModPackage(filePath)
    .then((result) => {
      if (seq !== modInspectSeq) return
      modInspection.value = result
    })
    .catch((error) => {
      if (seq !== modInspectSeq) return
      modInspection.value = null
      modInspectionError.value = formatErrorMessage(error) || '模组包结构校验未通过，请检查压缩包内容'
    })
    .finally(() => {
      if (seq === modInspectSeq) {
        modInspectionLoading.value = false
        modInspectPromise = null
      }
    })
  modInspectPromise = task
  return task
}

watch(
  () => [currentType.value, draft.value.file?.path ?? ''] as const,
  ([kind, filePath]) => {
    if (kind !== 'mod' || !filePath) {
      resetModInspection()
      return
    }
    void runModPackageInspection(filePath)
  },
  {immediate: true},
)

const referencedSlots = computed(() => new Set(extractReferencedResourceSlots(draft.value.meta.description || '')))
const boundSlotSet = computed(() => new Set(draft.value.descriptionImages.map((img) => session.descriptionImageSlot(img))))
const missingReferencedSlots = computed(() => (
  Array.from(referencedSlots.value).filter((slot) => !boundSlotSet.value.has(slot))
))

// 说明：对齐客户端 Go 与服务端 Markdown 校验，识别非代码块内未独立成行的 [[resource:...]] 占位标记。
function hasMalformedDescriptionResourceToken(description: string): boolean {
  let fence = ''
  for (const line of description.replace(/\r\n/g, '\n').split('\n')) {
    const trimmed = line.replace(/^ +/, '')
    if (line.length - trimmed.length >= 4 || trimmed.startsWith('\t')) continue
    if (fence) {
      if (trimmed.startsWith(fence) && !trimmed.slice(fence.length).replace(new RegExp(`^${fence[0]}+`), '').trim()) {
        fence = ''
      }
      continue
    }
    const fenceMatch = trimmed.match(/^(`{3,}|~{3,})/)
    if (fenceMatch) {
      fence = fenceMatch[1]
      continue
    }
    const match = line.match(/\[\[resource:([^\]\r\n]*)\]\]/)
    if (match && match[0] !== line) return true
  }
  return false
}

const malformedDescriptionResourceToken = computed(() => (
  hasMalformedDescriptionResourceToken(draft.value.meta.description || '')
))
const oversizedDescriptionImage = computed(() => (
  draft.value.descriptionImages.some((img) => img.kind === 'local' && img.size > maxDescriptionImageBytes.value)
))

const statusBadge = computed<{text: string; tone: 'neutral' | 'brand' | 'warn' | 'error'}>(() => {
  if (submitting.value) return {text: '正在提交…', tone: 'brand'}
  if (isEditMode.value) {
    if (isNewVersionMode.value) return {text: '发布新版本', tone: 'brand'}
    if (isReleasedEdit.value && hasStagedNewContent.value) return {text: '覆盖当前文件', tone: 'warn'}
    if (isReleasedEdit.value) return {text: '修订当前版本', tone: 'neutral'}
    if (editingResource.value?.state === 'rejected') return {text: '修改重提', tone: 'error'}
    return {text: '编辑修订', tone: 'brand'}
  }
  const saved = localDraft.savedDraftSummary.value
  if (saved?.savedAt) {
    const date = new Date(saved.savedAt)
    const time = Number.isNaN(date.getTime())
      ? ''
      : `${String(date.getHours()).padStart(2, '0')}:${String(date.getMinutes()).padStart(2, '0')}`
    return {text: time ? `已自动暂存 · ${time}` : '已自动暂存', tone: 'neutral'}
  }
  return {text: '新建资源', tone: 'neutral'}
})

// 同步当前标签标题、资源类型与未保存状态至工作台顶部标签栏。
watch(
  () => [draft.value.meta.title, currentType.value, session.loadingDetail.value, session.isDirty.value, submitting.value] as const,
  ([title, kind, loading, dirty, busy]) => {
    if (props.tab.isTourDemo) {
      updateStudioTab(props.tab.id, {
        title: `引导示例 · ${resourceTypeMeta(kind).shortLabel}`,
        resourceType: kind,
        dirty: false,
        submitting: false,
      })
      return
    }
    const trimmed = title.trim()
    const resolvedTitle = trimmed || (
      loading ? '读取资源中…' : isEditMode.value ? `编辑${resourceTypeMeta(kind).shortLabel}` : `未命名${resourceTypeMeta(kind).shortLabel}`
    )
    updateStudioTab(props.tab.id, {
      title: resolvedTitle,
      resourceType: kind,
      dirty: props.tab.receipt ? false : dirty,
      submitting: busy,
    })
  },
  {immediate: true, flush: 'post'},
)

function inferFileExt(name: string): string {
  const idx = name.lastIndexOf('.')
  return idx >= 0 ? name.slice(idx).toLowerCase() : '.png'
}

const editorBindings = computed<ForumDraftBindings>(() => {
  const images: Record<string, ForumSelectedLocalFile> = {}
  const remote: Record<string, ForumResource> = {}
  for (const img of draft.value.descriptionImages) {
    if (img.kind === 'local') {
      images[img.slot] = {
        path: img.filePath,
        name: img.name,
        size: img.size,
        ext: inferFileExt(img.name),
        previewUrl: img.previewUrl,
        previewToken: img.previewToken,
        contentType: '',
      }
    } else {
      remote[String(img.mediaId)] = {
        id: img.mediaId,
        type: 'image',
        source: 'upload',
        name: img.name || `图片 #${img.mediaId}`,
        size: img.byteSize,
        contentType: img.contentType,
      }
    }
  }
  return {...createEmptyBindings(), images, remote}
})

const outlineImageItems = computed<DocAttachmentItem[]>(() => {
  const items: DocAttachmentItem[] = []
  for (const img of draft.value.descriptionImages) {
    const slot = session.descriptionImageSlot(img)
    if (img.kind === 'local') {
      items.push({
        slot,
        kind: 'image',
        label: img.name || '本地图片',
        detail: img.size > 0 ? `待上传 · ${formatFileSize(img.size)}` : '待上传图片',
        referenced: referencedSlots.value.has(slot),
        isRemote: false,
        previewUrl: img.previewUrl,
      })
    } else {
      items.push({
        slot,
        kind: 'image',
        label: img.name || `图片 #${img.mediaId}`,
        detail: img.byteSize > 0 ? `已上传 · ${formatFileSize(img.byteSize)}` : '已上传图片',
        referenced: referencedSlots.value.has(slot),
        isRemote: true,
        previewUrl: session.buildMarketMediaUrl(img.mediaId),
      })
    }
  }
  return items
})

const previewPayload = computed(() => {
  const localUrlById = new Map<number, string>()
  const slotToSynthId = new Map<string, number>()
  const mediaList: MarketMediaDTO[] = []
  let synthSeq = 900_000_000

  for (const [sortOrder, img] of draft.value.descriptionImages.entries()) {
    if (img.kind === 'existing') {
      mediaList.push({
        id: img.mediaId,
        name: img.name || `图片 #${img.mediaId}`,
        contentType: img.contentType,
        byteSize: img.byteSize,
        sha256: '',
        sortOrder,
      })
    } else {
      synthSeq += 1
      slotToSynthId.set(img.slot, synthSeq)
      localUrlById.set(synthSeq, img.previewUrl)
      mediaList.push({
        id: synthSeq,
        name: img.name || '本地插图',
        contentType: 'image/png',
        byteSize: img.size,
        sha256: '',
        sortOrder,
      })
    }
  }

  const raw = draft.value.meta.description || ''
  const transformed = raw.replace(
    /^\[\[resource:([A-Za-z0-9_-]+)\]\]$/gm,
    (line, slot: string) => {
      const synth = slotToSynthId.get(slot)
      return synth ? `[[resource:${synth}]]` : line
    },
  )

  return {
    markdown: transformed,
    resources: mapMarketMediaToForumResources(mediaList),
    blocks: buildMarketDescriptionBlocks(transformed, mediaList),
    resolveUrl: (id: number) => localUrlById.get(id) ?? session.buildMarketMediaUrl(id),
  }
})

// =============== 审核修改指引与发布前实时自检 ===============
// 说明：承接驳回回执或作品详情带入的 editingReviewFeedback，并结合服务端 precheck 阈值实时计算发布底线；
//       草稿暂存完全不拦截，编辑标题/简介/正文/更新日志时自动清除上次提交拦截提示。
watch(
  () => [
    draft.value.meta.title,
    draft.value.meta.summary,
    draft.value.meta.description,
    draft.value.meta.changelog,
  ] as const,
  () => {
    if (session.moderationFeedback.value) session.moderationFeedback.value = null
  },
)

watch(() => session.editingReviewFeedback.value, (next) => {
  if (next) reviewNoticeDismissed.value = false
})

const effectiveRevisionFeedback = computed(() => {
  const carried = session.editingReviewFeedback.value
  if (carried && (carried.reviewReason?.trim() || carried.suggestions?.length || carried.issueTags?.length)) {
    return carried
  }
  if (isEditMode.value && editingResource.value?.state === 'rejected') {
    return {
      reviewReason: editingResource.value.reviewReason?.trim() || '请根据审核提示修改后重新提交。',
      rejectKind: carried?.rejectKind,
      suggestions: carried?.suggestions ?? [],
      issueTags: carried?.issueTags ?? [],
    }
  }
  return null
})

watch(() => session.moderationFeedback.value, (next) => {
  if (next) handleRightOpenUpdate(true)
})

const livePrecheck = computed(() => checkMarketPrecheck({
  title: draft.value.meta.title.trim(),
  summary: draft.value.meta.summary || '',
  description: draft.value.meta.description || '',
  changelog: draft.value.meta.changelog || '',
  newVersion: isNewVersionMode.value,
}, session.precheckLimits.value))

// =============== 发布前检查清单（与客户端 Go 及服务端校验逐项对齐） ===============
const publishChecks = computed<DocPublishCheckItem[]>(() => {
  const meta = draft.value.meta
  const precheck = session.precheckLimits.value
  const blockedFields = session.moderationFeedback.value?.fields ?? []
  const checks: DocPublishCheckItem[] = []

  const titleEff = countEffectiveChars(meta.title.trim())
  if (!meta.title.trim()) {
    checks.push({key: 'title', label: '资源标题', detail: `请填写标题（至少 ${precheck.titleMinChars} 个有效字符）`, status: blockedFields.includes('title') ? 'error' : 'pending'})
  } else if (titleCharCount.value > maxTitleChars) {
    checks.push({key: 'title', label: '资源标题', detail: `已超出上限（${titleCharCount.value}/${maxTitleChars}）`, status: 'error'})
  } else if (titleEff < precheck.titleMinChars) {
    checks.push({
      key: 'title',
      label: '资源标题',
      detail: `还需 ${precheck.titleMinChars - titleEff} 个有效字符（当前 ${titleEff}/${precheck.titleMinChars}）`,
      status: blockedFields.includes('title') ? 'error' : 'pending',
    })
  } else {
    checks.push({key: 'title', label: '资源标题', detail: `已填写 ${titleCharCount.value}/${maxTitleChars} 字`, status: 'ok'})
  }

  if (currentType.value === 'mod') {
    if (modCategoryErrorMessage.value) {
      checks.push({key: 'modCategory', label: '模组分类', detail: modCategoryErrorMessage.value, status: 'error'})
    } else if (meta.modCategoryIds.length === 0) {
      checks.push({key: 'modCategory', label: '模组分类', detail: '请至少选择 1 个模组分类（最多 2 个）', status: 'pending'})
    } else {
      checks.push({
        key: 'modCategory',
        label: '模组分类',
        detail: selectedModCategoryNames.value.join(' · ') || `已选 ${meta.modCategoryIds.length} 项`,
        status: 'ok',
      })
    }
  }

  if (meta.source === 'inline' && typeMeta.value.supportsInlineCode) {
    const code = meta.blueprintCode.trim()
    const prefix = currentType.value === 'shell' ? 'DYBP:' : 'BLUEPRINT:'
    const mustProvide = !isEditMode.value || isNewVersionMode.value
    if (mustProvide && !code) {
      checks.push({
        key: 'file',
        label: isNewVersionMode.value ? '新版本编码' : inlineSwitchLabels.value.label,
        detail: isNewVersionMode.value ? `请粘贴新版本 ${prefix} 编码` : `请粘贴 ${prefix} 编码`,
        status: isNewVersionMode.value ? 'error' : 'pending',
      })
    } else if (code && !code.startsWith(prefix)) {
      checks.push({key: 'file', label: inlineSwitchLabels.value.label, detail: `需以 ${prefix} 开头`, status: 'error'})
    } else if (code && inlineCodeBytes.value > inlineCodeLimitBytes.value) {
      checks.push({key: 'file', label: inlineSwitchLabels.value.label, detail: `超出 ${formatFileSize(inlineCodeLimitBytes.value)} 上限`, status: 'error'})
    } else if (isNewVersionMode.value && contentHashStatus.value === 'duplicate') {
      checks.push({key: 'file', label: '新版本编码', detail: '内容与当前版本完全一致', status: 'error'})
    } else if (isNewVersionMode.value && contentHashStatus.value === 'checking') {
      checks.push({key: 'file', label: '新版本编码', detail: '正在校验 SHA-256 摘要…', status: 'pending'})
    } else {
      checks.push({
        key: 'file',
        label: isNewVersionMode.value ? '新版本编码' : inlineSwitchLabels.value.label,
        detail: code
          ? (isReleasedEdit.value && !isNewVersionMode.value
            ? `覆盖当前版本 · ${formatFileSize(inlineCodeBytes.value)}`
            : `已填写 ${formatFileSize(inlineCodeBytes.value)}`)
          : '保持当前线上文件不变',
        status: 'ok',
      })
    }
  } else if (draft.value.file) {
    const oversized = !draft.value.file.directory && draft.value.file.size > effectiveFileLimitBytes.value
    if (selectedFileInvalidExt.value) {
      checks.push({
        key: 'file',
        label: isNewVersionMode.value ? '新版本文件' : '资源文件',
        detail: `仅支持 ${allowedExtensions.value.join(' / ')} 文件`,
        status: 'error',
      })
    } else if (oversized) {
      checks.push({
        key: 'file',
        label: isNewVersionMode.value ? '新版本文件' : '资源文件',
        detail: `超过 ${formatFileSize(effectiveFileLimitBytes.value)} 上限`,
        status: 'error',
      })
    } else if (currentType.value === 'mod' && modInspectionError.value) {
      checks.push({
        key: 'file',
        label: isNewVersionMode.value ? '新版本文件' : '资源文件',
        detail: modInspectionError.value,
        status: 'error',
      })
    } else if (currentType.value === 'mod' && modInspectionLoading.value) {
      checks.push({
        key: 'file',
        label: isNewVersionMode.value ? '新版本文件' : '资源文件',
        detail: '正在解析 BepInEx 5 包结构…',
        status: 'pending',
      })
    } else if (isNewVersionMode.value && contentHashStatus.value === 'duplicate') {
      checks.push({
        key: 'file',
        label: '新版本文件',
        detail: '文件内容与当前版本完全一致',
        status: 'error',
      })
    } else if (isNewVersionMode.value && contentHashStatus.value === 'checking') {
      checks.push({
        key: 'file',
        label: '新版本文件',
        detail: '正在校验 SHA-256 摘要…',
        status: 'pending',
      })
    } else {
      checks.push({
        key: 'file',
        label: isNewVersionMode.value ? '新版本文件' : '资源文件',
        detail: isReleasedEdit.value && !isNewVersionMode.value
          ? `覆盖 · ${draft.value.file.name} (${formatFileSize(draft.value.file.size)})`
          : `${draft.value.file.name} (${formatFileSize(draft.value.file.size)})`,
        status: 'ok',
      })
    }
  } else if (isNewVersionMode.value) {
    checks.push({key: 'file', label: '新版本文件', detail: '请上传新版本文件或粘贴新编码', status: 'error'})
  } else if (isEditMode.value) {
    checks.push({key: 'file', label: '资源文件', detail: '保持当前线上文件不变', status: 'ok'})
  } else {
    checks.push({key: 'file', label: '资源文件', detail: `待选择 ${allowedExtensions.value.join(' / ')} 文件`, status: 'pending'})
  }

  if (versionErrorMessage.value) {
    checks.push({key: 'version', label: '版本号', detail: versionErrorMessage.value, status: 'error'})
  } else if (gameVersionErrorMessage.value) {
    checks.push({key: 'version', label: '游戏版本', detail: gameVersionErrorMessage.value, status: 'error'})
  } else if (isReleasedEdit.value) {
    if (isNewVersionMode.value) {
      checks.push({key: 'version', label: '新版本号', detail: meta.versionLabel.trim(), status: 'ok'})
    } else {
      checks.push({key: 'version', label: '版本号', detail: meta.versionLabel.trim() || '沿用当前版本', status: 'ok'})
    }
  } else {
    const attachingNew = Boolean(draft.value.file || meta.blueprintCode.trim())
    if ((!isEditMode.value || attachingNew) && !meta.versionLabel.trim()) {
      checks.push({key: 'version', label: '版本号', detail: '请填写版本号（如 1.0.0）', status: 'pending'})
    } else {
      checks.push({key: 'version', label: '版本号', detail: meta.versionLabel.trim() || '沿用当前版本', status: 'ok'})
    }
  }

  if (coverErrorMessage.value) {
    checks.push({key: 'cover', label: '封面图', detail: coverErrorMessage.value, status: 'error'})
  }

  const summaryEff = countEffectiveChars(meta.summary || '')
  const descEff = countEffectiveChars(meta.description || '')
  const meetsDescOrSummary = summaryEff >= precheck.summaryMinChars || descEff >= precheck.descriptionMinChars

  if (descriptionCharCount.value > maxDescriptionChars.value) {
    checks.push({key: 'desc', label: '正文说明', detail: `超出 ${maxDescriptionChars.value} 字上限`, status: 'error'})
  } else if (malformedDescriptionResourceToken.value) {
    checks.push({key: 'desc', label: '正文插图', detail: '图片占位标记必须独立成行', status: 'error'})
  } else if (missingReferencedSlots.value.length > 0) {
    checks.push({key: 'desc', label: '正文插图', detail: `存在 ${missingReferencedSlots.value.length} 处缺失图片占位`, status: 'error'})
  } else if (descriptionImageCount.value > maxDescriptionImages.value) {
    checks.push({key: 'desc', label: '正文插图', detail: `超过 ${maxDescriptionImages.value} 张上限`, status: 'error'})
  } else if (oversizedDescriptionImage.value) {
    checks.push({key: 'desc', label: '正文插图', detail: `存在超过 ${formatFileSize(maxDescriptionImageBytes.value)} 的本地图片`, status: 'error'})
  } else if (descriptionEmojiCount.value > maxDescriptionEmojis.value) {
    checks.push({key: 'desc', label: '正文表情', detail: `超过 ${maxDescriptionEmojis.value} 个上限`, status: 'error'})
  } else if (descriptionStyleCount.value > maxDescriptionStyles.value) {
    checks.push({key: 'desc', label: '文字样式', detail: `超过 ${maxDescriptionStyles.value} 处上限`, status: 'error'})
  } else if (!meetsDescOrSummary) {
    checks.push({
      key: 'desc',
      label: '正文说明',
      detail: `简介 ≥ ${precheck.summaryMinChars} 字或正文 ≥ ${precheck.descriptionMinChars} 字（当前 ${descEff} 字）`,
      status: blockedFields.includes('description') ? 'error' : 'pending',
    })
  } else {
    checks.push({
      key: 'desc',
      label: '正文说明',
      detail: descriptionCharCount.value > 0
        ? `${descriptionCharCount.value} 字 · ${descriptionImageCount.value}/${maxDescriptionImages.value} 图`
        : '已由卡片简介满足发布说明要求',
      status: 'ok',
    })
  }

  if (summaryErrorMessage.value) {
    checks.push({key: 'summary', label: '卡片简介', detail: summaryErrorMessage.value, status: 'error'})
  } else if (!meetsDescOrSummary) {
    checks.push({
      key: 'summary',
      label: '卡片简介',
      detail: `简介 ≥ ${precheck.summaryMinChars} 字或正文 ≥ ${precheck.descriptionMinChars} 字（当前 ${summaryEff} 字）`,
      status: blockedFields.includes('summary') ? 'error' : 'pending',
    })
  } else {
    checks.push({
      key: 'summary',
      label: '卡片简介',
      detail: summaryMetrics.value.logicalLength > 0
        ? `已填写 ${summaryMetrics.value.logicalLength}/${maxSummaryLogical} 字`
        : '已由正文说明满足发布要求',
      status: 'ok',
    })
  }

  if (currentType.value !== 'mod' && (matchingResourceCategories.value.length > 0 || categoryErrorMessage.value)) {
    if (categoryErrorMessage.value) {
      checks.push({key: 'category', label: '细分分类', detail: categoryErrorMessage.value, status: 'error'})
    } else {
      checks.push({
        key: 'category',
        label: '细分分类',
        detail: selectedResourceCategoryName.value || '选填',
        status: 'ok',
      })
    }
  }

  if (tagsErrorMessage.value) {
    checks.push({key: 'tags', label: '自定义标签', detail: tagsErrorMessage.value, status: 'error'})
  } else {
    checks.push({
      key: 'tags',
      label: '自定义标签',
      detail: meta.tags.length > 0
        ? `已添加 ${meta.tags.length}/${maxTags} 个`
        : `选填（最多 ${maxTags} 个）`,
      status: 'ok',
    })
  }

  const changelogLabel = isNewVersionMode.value
    ? '更新日志'
    : isEditMode.value
      ? '版本更新说明'
      : '版本说明'
  if (changelogErrorMessage.value) {
    checks.push({key: 'changelog', label: changelogLabel, detail: changelogErrorMessage.value, status: 'error'})
  } else if (isNewVersionMode.value) {
    checks.push({key: 'changelog', label: changelogLabel, detail: `已填写 ${changelogTrimmedLogicalLength.value} 字`, status: 'ok'})
  } else {
    checks.push({
      key: 'changelog',
      label: changelogLabel,
      detail: changelogMetrics.value.logicalLength > 0
        ? `已填写 ${changelogMetrics.value.logicalLength}/${maxChangelogLogical} 字`
        : '选填（记录版本亮点与改动）',
      status: 'ok',
    })
  }

  if (quotaErrorMessage.value) {
    checks.push({key: 'quota', label: '托管配额', detail: quotaErrorMessage.value, status: 'error'})
  } else if (quotaLimitBytes.value > 0) {
    const usageText = `${formatFileSize(quotaUsedBytes.value)} / ${formatFileSize(quotaLimitBytes.value)}`
    checks.push({
      key: 'quota',
      label: '托管配额',
      detail: pendingUploadBytes.value > 0
        ? `${usageText} · 本次约 ${formatFileSize(pendingUploadBytes.value)}`
        : usageText,
      status: 'ok',
    })
  } else {
    checks.push({key: 'quota', label: '托管配额', detail: '正在读取托管配额…', status: 'ok'})
  }

  return checks
})

const hasCheckError = computed(() => publishChecks.value.some((item) => item.status === 'error'))

// =============== TipTap 编辑器与图片拖放/粘贴 ===============
function getFreeImageSlots(): string[] {
  const used = new Set(draft.value.descriptionImages.map((img) => session.descriptionImageSlot(img)))
  const remaining = Math.max(0, maxDescriptionImages.value - draft.value.descriptionImages.length)
  const slots: string[] = []
  for (let i = 1; i <= maxDescriptionImages.value && slots.length < remaining; i += 1) {
    const candidate = `image${i}`
    if (!used.has(candidate)) slots.push(candidate)
  }
  return slots
}

function insertImageSlotsAt(slots: string[], insertTarget?: ForumImageInsertTarget | null): void {
  const validSlots = slots.filter(Boolean)
  if (!validSlots.length) return
  const ed = editor.value
  if (ed) {
    const contentNodes = validSlots.flatMap((slot) => [
      {type: 'forumResource', attrs: {slot}},
      {type: 'paragraph'},
    ])
    const docSize = ed.state.doc.content.size
    const hasExplicitPos = typeof insertTarget?.pos === 'number'
    const from = hasExplicitPos
      ? Math.max(0, Math.min(insertTarget.pos!, docSize))
      : ed.state.selection.from
    const to = typeof insertTarget?.to === 'number'
      ? Math.max(from, Math.min(insertTarget.to, docSize))
      : hasExplicitPos
        ? from
        : ed.state.selection.to
    const $from = ed.state.doc.resolve(from)
    for (let depth = $from.depth; depth >= 1; depth -= 1) {
      if ($from.node(depth).type.name === 'table') {
        ed.chain().focus().insertContentAt($from.after(depth), contentNodes).run()
        return
      }
    }
    const chain = ed.chain().focus()
    if (hasExplicitPos) chain.setTextSelection(from === to ? from : {from, to})
    chain.insertContent(contentNodes).run()
    return
  }
  const tagBlock = validSlots.map((slot) => `[[resource:${slot}]]`).join('\n\n')
  const current = draft.value.meta.description || ''
  draft.value.meta.description = current.trimEnd() ? `${current.trimEnd()}\n\n${tagBlock}\n` : `${tagBlock}\n`
}

function handleInsertLocalFiles(files: ForumSelectedLocalFile[], target?: ForumImageInsertTarget | null): void {
  if (!files.length) return
  try {
    const added = session.addDescriptionImages(files, false)
    if (added.length) insertImageSlotsAt(added.map((img) => img.slot), target)
  } catch (error) {
    message.error(error instanceof Error ? error.message : '插入图片失败')
  }
}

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
    isActive.value
    && !props.tab.receipt
    && !submitting.value
    && !previewMode.value
    && !imageModalOpen.value
    && !linkModalOpen.value
    && !coverCropping.value
    && !session.libraryVisible.value
  ),
  getFreeSlots: getFreeImageSlots,
  getMaxImages: () => maxDescriptionImages.value,
  getMaxImageBytes: () => maxDescriptionImageBytes.value,
  selectImages: selectMarketImages,
  onInsertFiles: (files, target) => handleInsertLocalFiles(files, target),
  resolveDropPos: (clientX, clientY) => {
    const ed = editor.value
    if (!ed) return null
    const hit = ed.view.posAtCoords({left: clientX, top: clientY})
    return hit ? hit.pos : null
  },
})

function refreshOutline(): void {
  if (!editor.value) {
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
    if (typeof item.pos === 'number' && item.pos <= cursorPos) matched = item.id
    else if (typeof item.pos === 'number' && item.pos > cursorPos) break
  }
  activeHeadingId.value = matched
}

function removeSlotNodeFromEditor(slot: string): void {
  const ed = editor.value
  if (!ed) return
  const {state, view} = ed
  const tr = state.tr
  const positions: Array<{from: number; to: number}> = []
  state.doc.descendants((node, pos) => {
    if (node.type.name === 'forumResource' && node.attrs.slot === slot) {
      positions.push({from: pos, to: pos + node.nodeSize})
    }
  })
  if (positions.length) {
    for (let i = positions.length - 1; i >= 0; i -= 1) tr.delete(positions[i].from, positions[i].to)
    view.dispatch(tr)
  }
}

function handleRemoveOutlineAttachment(item: DocAttachmentItem): void {
  removeSlotNodeFromEditor(item.slot)
  session.removeDescriptionImage(item.slot)
}

function handleCropLocalImage(slot: string): void {
  if (submitting.value) return
  const found = draft.value.descriptionImages.find(
    (entry): entry is MarketLocalImage => entry.kind === 'local' && entry.slot === slot,
  )
  if (!found) return
  croppingImageSlot.value = slot
  croppingImageFile.value = {
    path: found.filePath,
    name: found.name,
    size: found.size,
    ext: inferFileExt(found.name),
    previewUrl: found.previewUrl,
    previewToken: found.previewToken,
    contentType: '',
  }
  imageModalOpen.value = true
}

const editor = useEditor({
  content: markdownToTiptapHtml(draft.value.meta.description || '', undefined, true),
  editable: !submitting.value,
  editorProps: {
    transformPastedHTML(html: string): string {
      return html
        .replace(/<img\b[^>]*>/gi, '')
        .replace(/\sdata-forum-resource(?:\s*=\s*(?:"[^"]*"|'[^']*'|[^\s>]+))?/gi, '')
        .replace(/\sdata-forum-mention(?:\s*=\s*(?:"[^"]*"|'[^']*'|[^\s>]+))?/gi, '')
    },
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
      return pasteForumMarkdownTable(view, event, true)
    },
  },
  extensions: [
    StarterKit.configure({heading: {levels: [1, 2, 3, 4]}, code: false}),
    ForumStyledCode,
    ForumTextStyleMark,
    ...forumTableExtensions,
    ...forumColumnsExtensions,
    Link.configure({
      openOnClick: false,
      autolink: true,
      protocols: ['http', 'https'],
      HTMLAttributes: {rel: 'noopener noreferrer'},
    }),
    Placeholder.configure({
      placeholder: '开始撰写资源说明，输入 / 唤起快捷指令，支持拖入或粘贴图片，可使用表格、双栏排版与社区表情…',
    }),
    ForumResourceNode.configure({
      getBindings: () => editorBindings.value,
      onRemoveSlot: (slot) => session.removeDescriptionImage(slot),
      onCropSlot: handleCropLocalImage,
      resolveImageUrl: (id) => session.buildMarketMediaUrl(id),
    }),
    ForumSlashExtension.configure({
      onSuggestChange: (state) => { slashSuggest.value = state },
      onSuggestKeyDown: (event) => slashMenuRef.value?.handleKeyDown(event) ?? false,
    }),
    ForumEmojiNode,
  ],
  onCreate: () => refreshOutline(),
  onTransaction: () => { styleTransaction.value += 1 },
  onUpdate: ({editor: instance}) => {
    syncingFromEditor = true
    draft.value.meta.description = tiptapDocToMarkdown(instance.getJSON(), true)
    outlineHeadings.value = extractOutlineFromProseMirrorDoc(instance.state.doc)
    syncActiveHeadingFromSelection()
    void nextTick(() => { syncingFromEditor = false })
  },
  onSelectionUpdate: () => syncActiveHeadingFromSelection(),
})

const textStyle = computed(() => {
  void styleTransaction.value
  const ed = editor.value
  return ed ? normalizeForumTextStyle(ed.getAttributes('forumTextStyle')) : {}
})

watch(submitting, (disabled) => {
  editor.value?.setEditable(!disabled)
  if (disabled) slashSuggest.value = {...slashSuggest.value, active: false}
})

watch(
  () => [draft.value.meta.description, session.loadingDetail.value] as const,
  ([nextBody, loading]) => {
    if (loading || syncingFromEditor) return
    const ed = editor.value
    if (!ed) return
    const currentMarkdown = tiptapDocToMarkdown(ed.getJSON(), true)
    if (currentMarkdown !== (nextBody || '')) {
      ed.commands.setContent(markdownToTiptapHtml(nextBody || '', undefined, true), false)
    }
    refreshOutline()
  },
)

// =============== 工具栏与指令操作 ===============
function handleTextStyle(change: ForumTextStyleChange): void {
  if (submitting.value || previewMode.value) return
  editor.value?.chain().focus().updateForumTextStyle(change).run()
}

function handleSelectEmoji(emoji: ForumEmojiItem): void {
  if (submitting.value || previewMode.value) return
  if (descriptionEmojiCount.value >= maxDescriptionEmojis.value) {
    message.warning(`正文最多使用 ${maxDescriptionEmojis.value} 个表情`)
    return
  }
  if (!formatForumEmojiToken(emoji.key)) return
  editor.value?.chain().focus().insertForumEmoji(emoji.key).run()
}

function openImageModal(): void {
  if (submitting.value || previewMode.value) return
  if (descriptionImageCount.value >= maxDescriptionImages.value) {
    message.warning(`正文最多插入 ${maxDescriptionImages.value} 张图片`)
    return
  }
  croppingImageSlot.value = ''
  croppingImageFile.value = null
  imageModalOpen.value = true
}

function handleImageModalShow(open: boolean): void {
  imageModalOpen.value = open
  if (!open) {
    croppingImageSlot.value = ''
    croppingImageFile.value = null
  }
}

function handleConfirmImages(files: ForumSelectedLocalFile[]): void {
  if (!files.length) return
  const editSlot = croppingImageSlot.value
  if (editSlot) {
    const replaced = files[0]
    const idx = draft.value.descriptionImages.findIndex((entry) => entry.kind === 'local' && entry.slot === editSlot)
    if (idx >= 0) {
      const prev = draft.value.descriptionImages[idx] as MarketLocalImage
      if (prev.previewToken && prev.previewToken !== replaced.previewToken) {
        void releaseForumLocalPreviews([prev.previewToken])
      }
      draft.value.descriptionImages.splice(idx, 1, {
        kind: 'local',
        slot: editSlot,
        filePath: replaced.path,
        previewUrl: replaced.previewUrl ?? prev.previewUrl,
        previewToken: replaced.previewToken ?? prev.previewToken,
        name: replaced.name,
        size: replaced.size,
      })
    }
    croppingImageSlot.value = ''
    croppingImageFile.value = null
    return
  }
  handleInsertLocalFiles(files)
}

function openLinkModal(): void {
  if (submitting.value || previewMode.value) return
  linkUrlInput.value = String(editor.value?.getAttributes('link')?.href || '')
  linkModalOpen.value = true
}

function applyLink(): void {
  const ed = editor.value
  if (!ed) { linkModalOpen.value = false; return }
  const href = linkUrlInput.value.trim()
  if (!href) {
    ed.chain().focus().extendMarkRange('link').unsetLink().run()
    linkModalOpen.value = false
    return
  }
  if (!/^https?:\/\//i.test(href)) {
    message.warning('仅支持 http:// 或 https:// 链接')
    return
  }
  ed.chain().focus().extendMarkRange('link').setLink({href}).run()
  linkModalOpen.value = false
}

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
  const ed = editor.value
  if (!ed || submitting.value) return
  if (descriptionEmojiCount.value >= maxDescriptionEmojis.value) {
    message.warning(`正文最多使用 ${maxDescriptionEmojis.value} 个表情`)
    return
  }
  const range = consumeSlashRange()
  if (range) ed.chain().focus().deleteRange(range).insertContent({type: 'forumEmoji', attrs: {key: emoji.key}}).run()
  else ed.chain().focus().insertForumEmoji(emoji.key).run()
}

function handleSlashTextStyle(change: ForumTextStyleChange): void {
  const ed = editor.value
  if (!ed || submitting.value) return
  const range = consumeSlashRange()
  const chain = ed.chain().focus()
  if (range) chain.deleteRange(range)
  chain.updateForumTextStyle(change).run()
}

function handleSlashCommand(id: ForumSlashActionId): void {
  const ed = editor.value
  if (!ed || submitting.value) return
  const range = consumeSlashRange()
  const deleteSlashOnly = (): void => { if (range) ed.chain().focus().deleteRange(range).run() }
  const chain = () => {
    const c = ed.chain().focus()
    if (range) c.deleteRange(range)
    return c
  }

  switch (id) {
    case 'insert-image': deleteSlashOnly(); openImageModal(); return
    case 'insert-table':
      deleteSlashOnly()
      if (ed.isActive('table')) { message.info('当前已在表格内，暂不支持嵌套表格'); return }
      ed.chain().focus().insertTable({rows: 3, cols: 3, withHeaderRow: true}).run()
      return
    case 'insert-columns':
      deleteSlashOnly()
      if (ed.isActive('forumColumns')) { message.info('当前已在双栏排版内，暂不支持嵌套分栏'); return }
      ed.chain().focus().insertForumColumns().run()
      return
    case 'insert-link': deleteSlashOnly(); openLinkModal(); return
    case 'clear-style': chain().updateForumTextStyle(null).run(); return
    case 'h1':
    case 'h2':
    case 'h3':
    case 'h4': chain().setHeading({level: Number(id.slice(1)) as 1 | 2 | 3 | 4}).run(); return
    case 'bullet-list': chain().toggleBulletList().run(); return
    case 'ordered-list': chain().toggleOrderedList().run(); return
    case 'blockquote': chain().toggleBlockquote().run(); return
    case 'code-block': chain().setCodeBlock().run(); return
    case 'hr': chain().setHorizontalRule().run(); return
    case 'bold': chain().toggleBold().run(); return
    case 'italic': chain().toggleItalic().run(); return
    case 'strike': chain().toggleStrike().run(); return
    case 'inline-code': chain().toggleCode().run(); return
    default: deleteSlashOnly()
  }
}

// =============== 标题自适应高度、大纲跳转与滚动同步 ===============
function autoResizeTitle(): void {
  const el = titleTextareaRef.value
  if (!el) return
  el.style.height = 'auto'
  el.style.height = `${Math.max(42, el.scrollHeight)}px`
}

function scheduleAutoResizeTitle(): void {
  void nextTick(autoResizeTitle)
  if (titleResizeTimer !== undefined) window.clearTimeout(titleResizeTimer)
  titleResizeTimer = window.setTimeout(() => {
    titleResizeTimer = undefined
    autoResizeTitle()
  }, 210)
}

watch(
  [() => draft.value.meta.title, leftOpen, rightOpen, widthMode, studioWidth, previewMode],
  () => scheduleAutoResizeTitle(),
)

function handleTitleEnter(): void {
  if (!previewMode.value) editor.value?.commands.focus('start')
}

function focusBodyTail(): void {
  if (!submitting.value && !previewMode.value) editor.value?.commands.focus('end')
}

function flashElement(el: HTMLElement): void {
  el.classList.remove('is-outline-flash')
  void el.offsetWidth
  el.classList.add('is-outline-flash')
  if (headingHighlightTimer) clearTimeout(headingHighlightTimer)
  headingHighlightTimer = setTimeout(() => el.classList.remove('is-outline-flash'), 1100)
}

function handleCanvasScroll(): void {
  const container = shellRef.value?.canvasScrollRef
  if (previewMode.value || !outlineHeadings.value.length || !container) return
  const headingEls = container.querySelectorAll<HTMLElement>(
    '.doc-prosemirror .ProseMirror h1, .doc-prosemirror .ProseMirror h2, .doc-prosemirror .ProseMirror h3, .doc-prosemirror .ProseMirror h4',
  )
  if (!headingEls.length) return
  const containerTop = container.getBoundingClientRect().top
  let activeIdx = 0
  headingEls.forEach((el, idx) => {
    if (el.getBoundingClientRect().top - containerTop <= 112) activeIdx = idx
  })
  const matched = outlineHeadings.value[activeIdx]
  if (matched) activeHeadingId.value = matched.id
}

function jumpToHeading(heading: DocOutlineHeading): void {
  activeHeadingId.value = heading.id
  if (previewMode.value) {
    previewMode.value = false
    void nextTick(() => jumpToHeading(heading))
    return
  }
  const container = shellRef.value?.canvasScrollRef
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
  if (submitting.value) return
  if (previewMode.value) previewMode.value = false
  void nextTick(() => editor.value?.chain().focus().toggleHeading({level: 2}).run())
}

function locateAttachmentInBody(slot: string): void {
  if (previewMode.value) {
    previewMode.value = false
    void nextTick(() => locateAttachmentInBody(slot))
    return
  }
  const container = shellRef.value?.canvasScrollRef
  if (!container) return
  const escaped = slot.replace(/"/g, '\\"')
  const targetEl = container.querySelector<HTMLElement>(`[data-slot="${escaped}"]`)
  if (targetEl) {
    targetEl.scrollIntoView({behavior: 'smooth', block: 'center'})
    flashElement(targetEl)
  }
}

function openOutlineTab(tab: DocOutlineTab): void {
  outlineTab.value = tab
  leftOpen.value = true
}

// =============== 右侧资源检查器操作与字段定位 ===============
// 说明：承接资源类型切换、封面裁剪触发、分类选择、草稿暂存/恢复与提交前校验定位。
// 边界：校验提示统一走非阻塞浮层 toast 并自动定位到对应字段，绝不在正文画布顶部插入挤占排版的警告条。
function selectType(kind: ResourceType): void {
  if (isEditMode.value || draft.value.meta.resourceType === kind) return
  draft.value.meta.resourceType = kind
}

function openCoverPicker(): void {
  if (submitting.value || coverBusy.value) return
  coverPickerRef.value?.openFilePicker()
}

function handleDropCoverFile(file: File): void {
  if (submitting.value || coverBusy.value) return
  coverPickerRef.value?.openCropFile(file)
}

function handleDropCoverPath(path: string): void {
  if (submitting.value || coverBusy.value) return
  void coverPickerRef.value?.openCropPath(path)
}

function handleConfirmCover(jpeg: string): void {
  void session.stageCoverImage(jpeg)
}

function toggleModCategory(id: number): void {
  const list = draft.value.meta.modCategoryIds
  if (list.includes(id)) {
    draft.value.meta.modCategoryIds = list.filter((item) => item !== id)
    return
  }
  draft.value.meta.modCategoryIds = list.length >= 2 ? [list[1], id] : [...list, id]
}

function focusCanvasField(target: 'title' | 'desc'): void {
  if (previewMode.value) previewMode.value = false
  void nextTick(() => {
    if (target === 'title') {
      titleTextareaRef.value?.scrollIntoView({behavior: 'smooth', block: 'center'})
      titleTextareaRef.value?.focus()
      return
    }
    editor.value?.commands.focus('end')
  })
}

function jumpToValidationTarget(target: ResourceFieldTarget): void {
  if (target === 'title' || target === 'desc') {
    focusCanvasField(target)
    return
  }
  rightUserToggled.value = true
  rightOpen.value = true
  void nextTick(() => {
    void inspectorRef.value?.focusField(target)
  })
}

function handleSaveDraft(): void {
  if (isEditMode.value || submitting.value) return
  const saved = localDraft.saveNow()
  if (saved) message.success('草稿已暂存到本机')
  else if (localDraft.storageError.value) message.warning(localDraft.storageError.value)
}

function validateBeforeSubmit(): {target: ResourceFieldTarget; message: string} | null {
  const meta = draft.value.meta
  const title = meta.title.trim()
  if (!title || Array.from(title).length > maxTitleChars) {
    return {target: 'title', message: `请填写资源标题（1 至 ${maxTitleChars} 字）`}
  }
  if (currentType.value === 'mod') {
    if (modCategoryErrorMessage.value) {
      return {target: 'modCategory', message: modCategoryErrorMessage.value}
    }
    if (meta.modCategoryIds.length === 0) {
      return {target: 'modCategory', message: '发布模组请至少选择 1 个模组分类（最多 2 个）'}
    }
  }
  if (categoryErrorMessage.value) {
    return {target: 'category', message: categoryErrorMessage.value}
  }
  if (tagsErrorMessage.value) {
    return {target: 'tags', message: tagsErrorMessage.value}
  }
  if (summaryErrorMessage.value) {
    return {target: 'summary', message: summaryErrorMessage.value}
  }
  if (changelogErrorMessage.value && !isNewVersionMode.value) {
    return {target: 'changelog', message: changelogErrorMessage.value}
  }
  if (coverErrorMessage.value) {
    return {target: 'cover', message: coverErrorMessage.value}
  }
  if (quotaErrorMessage.value) {
    return {target: 'quota', message: quotaErrorMessage.value}
  }
  if (descriptionCharCount.value > maxDescriptionChars.value) {
    return {target: 'desc', message: `正文说明不能超过 ${maxDescriptionChars.value} 字`}
  }
  if (malformedDescriptionResourceToken.value) {
    return {target: 'desc', message: '正文图片占位标记必须独立成行，请检查后重试'}
  }
  if (descriptionEmojiCount.value > maxDescriptionEmojis.value) {
    return {target: 'desc', message: `正文说明最多使用 ${maxDescriptionEmojis.value} 个表情`}
  }
  if (descriptionStyleCount.value > maxDescriptionStyles.value) {
    return {target: 'desc', message: `正文说明最多使用 ${maxDescriptionStyles.value} 处文字样式`}
  }
  if (descriptionImageCount.value > maxDescriptionImages.value) {
    return {target: 'desc', message: `正文最多插入 ${maxDescriptionImages.value} 张图片`}
  }
  if (oversizedDescriptionImage.value) {
    return {target: 'desc', message: `正文插图单张不能超过 ${formatFileSize(maxDescriptionImageBytes.value)}`}
  }
  if (missingReferencedSlots.value.length > 0) {
    return {target: 'desc', message: '正文存在未重新附加的图片占位，请重新插图或从正文移除后再提交'}
  }
  if (versionErrorMessage.value) {
    return {target: 'version', message: versionErrorMessage.value}
  }
  if (gameVersionErrorMessage.value) {
    return {target: 'version', message: gameVersionErrorMessage.value}
  }
  if (meta.source === 'inline' && typeMeta.value.supportsInlineCode) {
    const code = meta.blueprintCode.trim()
    const mustProvide = !isEditMode.value || isNewVersionMode.value
    if (meta.resourceType === 'shell') {
      if (mustProvide && !code) return {target: 'file', message: '请粘贴以 DYBP: 开头的球壳编码'}
      if (code && !code.startsWith('DYBP:')) return {target: 'file', message: '球壳内联编码必须以 DYBP: 开头'}
    } else {
      if (mustProvide && !code) return {target: 'file', message: '请粘贴以 BLUEPRINT: 开头的单蓝图编码'}
      if (code && !code.startsWith('BLUEPRINT:')) return {target: 'file', message: '蓝图内联编码必须以 BLUEPRINT: 开头'}
    }
    if (code && inlineCodeBytes.value > inlineCodeLimitBytes.value) {
      return {target: 'file', message: `编码体积超过上限（${formatFileSize(inlineCodeLimitBytes.value)}）`}
    }
    if (isNewVersionMode.value && contentHashStatus.value === 'duplicate') {
      return {target: 'file', message: '所填编码内容与当前版本完全一致，请更换新版本编码或恢复当前版本号'}
    }
  } else if ((!isEditMode.value || isNewVersionMode.value) && !draft.value.file) {
    return {
      target: 'file',
      message: isNewVersionMode.value
        ? '发布新版本需上传新版本文件或粘贴新编码'
        : '请拖入或选择待上传文件，或从本机资源库挑选',
    }
  }
  if (selectedFileInvalidExt.value) {
    return {target: 'file', message: `当前资源类型仅支持 ${allowedExtensions.value.join(' / ')} 文件`}
  }
  if (draft.value.file && !draft.value.file.directory && draft.value.file.size > effectiveFileLimitBytes.value) {
    return {target: 'file', message: `所选文件超过上限（${formatFileSize(effectiveFileLimitBytes.value)}）`}
  }
  if (currentType.value === 'mod' && draft.value.file) {
    if (modInspectionLoading.value) {
      return {target: 'file', message: '正在解析模组包结构，请稍候片刻再提交'}
    }
    if (modInspectionError.value) {
      return {target: 'file', message: modInspectionError.value}
    }
  }
  if (isNewVersionMode.value && contentHashStatus.value === 'duplicate') {
    return {target: 'file', message: '所选文件内容与当前版本完全一致，请更换新版本文件或恢复当前版本号'}
  }
  if (isNewVersionMode.value) {
    if (changelogErrorMessage.value) {
      return {target: 'changelog', message: changelogErrorMessage.value}
    }
    return null
  }
  const attachingNewContent = Boolean(draft.value.file || meta.blueprintCode.trim())
  if (isEditMode.value && attachingNewContent && !meta.versionLabel.trim()) {
    return {target: 'version', message: '上传资源文件时请填写版本号（如 1.0.0）'}
  }
  if (!isEditMode.value && !meta.versionLabel.trim()) {
    return {target: 'version', message: '请填写初始版本号（如 1.0.0）'}
  }
  return null
}

async function handleSubmit(): Promise<void> {
  if (submitting.value) return
  if (coverBusy.value || coverCropping.value) {
    message.info('请等待封面处理完成后再提交')
    return
  }
  inspectorRef.value?.flushPendingTag()
  // 对齐跨类型分类字段，避免历史草稿残留污染服务端校验。
  if (currentType.value === 'mod') {
    if (draft.value.meta.categoryId !== 0) draft.value.meta.categoryId = 0
  } else if (draft.value.meta.modCategoryIds.length > 0) {
    draft.value.meta.modCategoryIds = []
  }

  if (isNewVersionMode.value && (contentHashStatus.value === 'checking' || inlineHashTimer !== undefined)) {
    if (inlineHashTimer !== undefined) {
      window.clearTimeout(inlineHashTimer)
      inlineHashTimer = undefined
    }
    await runCurrentContentHashCheck()
  }
  if (currentType.value === 'mod' && draft.value.file?.path && modInspectPromise) {
    await modInspectPromise
  }

  const slotsInBody = new Set(extractReferencedResourceSlots(draft.value.meta.description || ''))
  const orphanedLocalTokens: string[] = []
  const cleanedImages = draft.value.descriptionImages.filter((entry) => {
    if (entry.kind === 'local' && !slotsInBody.has(entry.slot)) {
      if (entry.previewToken) orphanedLocalTokens.push(entry.previewToken)
      return false
    }
    return true
  })
  if (cleanedImages.length !== draft.value.descriptionImages.length) {
    draft.value.descriptionImages = cleanedImages
    if (orphanedLocalTokens.length) void releaseForumLocalPreviews(orphanedLocalTokens)
  }

  // 仅当原图大小可能改变超额判定时等待已有的封面请求，避免提前误拦。
  if (quotaErrorMessage.value && editingResource.value?.hasCover && (draft.value.meta.removeCover || draft.value.cover)) {
    await session.waitForCoverMeasurement()
  }
  const issue = validateBeforeSubmit()
  if (issue) {
    message.warning(issue.message)
    jumpToValidationTarget(issue.target)
    return
  }
  const receipt = await session.submitPublish()
  if (receipt) {
    updateStudioTab(props.tab.id, {
      title: receipt.title || props.tab.title,
      dirty: false,
      receipt,
    })
  }
}

// =============== 提交回执动作 ===============
function handleOpenTarget(): void {
  const receipt = props.tab.receipt
  if (!receipt) return
  if (receipt.state === 'visible' && receipt.targetId > 0) {
    pendingMarketTarget.value = {
      resourceId: receipt.targetId,
      resourceType: receipt.resourceType ?? currentType.value,
      title: receipt.title,
      shareCode: '',
      authorUsername: accountUser.value?.userName || '',
    }
    void router.push('/community/market')
    return
  }
  void router.push({path: '/community/profile', query: {tab: 'resources'}})
}

function handleReceiptUpdated(next: CreatorStudioReceipt): void {
  updateStudioTab(props.tab.id, {
    title: next.title || props.tab.title,
    dirty: false,
    receipt: next,
  })
}

function handleReviseRejected(): void {
  reviseRejectedStudioTab(props.tab.id)
}

function handleCreateAnother(): void {
  const nextKind = currentType.value
  closeStudioTab(props.tab.id)
  openStudioNewResource(nextKind)
}

// =============== 快捷键与失活暂停 ===============
function isShortcutActive(): boolean {
  if (!isActive.value || props.tab.receipt || submitting.value) return false
  const root = shellRef.value?.rootRef
  if (!root || !root.isConnected || root.offsetParent === null) return false
  if (root.closest('[inert]')) return false
  return true
}

function handleKeydown(event: KeyboardEvent): void {
  if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === 's') {
    if (!isShortcutActive()) return
    event.preventDefault()
    if (!isEditMode.value && !submitting.value) handleSaveDraft()
  }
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
  if (event.defaultPrevented || !isShortcutActive() || previewMode.value) return
  if (isEditablePasteTarget(event.target)) return
  if (document.querySelector('.n-modal-mask, .n-modal-container')) return
  handleCanvasImagePaste(event, null)
}

onMounted(() => {
  isActive.value = true
  scheduleAutoResizeTitle()
  window.addEventListener('keydown', handleKeydown)
  window.addEventListener('paste', handleWindowPaste)
})

onActivated(() => {
  isActive.value = true
  scheduleAutoResizeTitle()
})

onDeactivated(() => {
  isActive.value = false
  slashSuggest.value = {...slashSuggest.value, active: false}
})

let unregisterResourceTourController: (() => void) | null = null

const syncResourceTourRegistration = (active: boolean): void => {
  unregisterResourceTourController?.()
  unregisterResourceTourController = null
  if (!active) return
  unregisterResourceTourController = registerStudioResourceTourController({
    setLeftOpen: (open) => {
      leftOpen.value = open
    },
    setRightOpen: (open) => {
      rightOpen.value = open
    },
    setPreviewMode: (preview) => {
      previewMode.value = preview
    },
    scrollCanvasToTop: () => {
      shellRef.value?.canvasScrollRef?.scrollTo({top: 0, behavior: 'instant'})
    },
    scrollInspectorTo: async (key) => {
      await inspectorRef.value?.scrollToAnchor(key)
    },
    isRightOverlay: () => Boolean(shellRef.value?.rightIsOverlay ?? studioWidth.value < 1120),
    isLoadingOrError: () => Boolean(session.loadingDetail.value || session.loadDetailError.value),
    getSnapshot: () => ({
      leftOpen: leftOpen.value,
      rightOpen: rightOpen.value,
      previewMode: previewMode.value,
    }),
    restoreSnapshot: (snapshot) => {
      leftOpen.value = snapshot.leftOpen
      rightOpen.value = snapshot.rightOpen
      previewMode.value = snapshot.previewMode
    },
  })
}

watch(studioActionsActive, (active) => {
  syncResourceTourRegistration(active)
}, {immediate: true})

onBeforeUnmount(() => {
  unregisterResourceTourController?.()
  unregisterResourceTourController = null
  isActive.value = false
  window.removeEventListener('keydown', handleKeydown)
  window.removeEventListener('paste', handleWindowPaste)
  if (headingHighlightTimer) clearTimeout(headingHighlightTimer)
  if (titleResizeTimer !== undefined) window.clearTimeout(titleResizeTimer)
  if (inlineHashTimer !== undefined) window.clearTimeout(inlineHashTimer)
  editor.value?.destroy()
})
</script>

<template>
  <!-- ~ 稳定根容器：避免 KeepAlive 直接托管根级 Transition 导致切入审核回执时首帧渲染延迟 -->
  <div class="studio-tab-stage">
    <CreatorStudioReceiptView
      v-if="tab.receipt"
      :receipt="tab.receipt"
      @open-target="handleOpenTarget"
      @create-another="handleCreateAnother"
      @revise-rejected="handleReviseRejected"
      @receipt-updated="handleReceiptUpdated"
      @close-tab="closeStudioTab(tab.id)"
    />

    <DocStudioShell
      v-else
      ref="shellRef"
    v-model:width-mode="widthMode"
    v-model:left-open="leftOpen"
    :right-open="rightOpen"
    inspector-title="资源设置"
    :render-inspector-frame="false"
    :hide-topbar="true"
    :teleport-active="studioActionsActive"
    :actions-teleport-target="actionsTeleportTarget"
    canvas-tour-id="studio-resource-canvas"
    :has-right-alert="hasCheckError"
    :is-drag-over="isCanvasImageDragOver"
    :is-drag-limit="isCanvasImageLimitReached"
    :drag-title="isCanvasImageLimitReached ? `正文插图已达上限（${descriptionImageCount}/${maxDescriptionImages}）` : '松开将图片插入正文'"
    :drag-subtitle="isCanvasImageLimitReached
      ? '请先移除已有插图后再继续添加'
      : `支持 PNG、JPEG、WebP、GIF，单张不超过 ${formatFileSize(maxDescriptionImageBytes)} · 还可添加 ${canvasImageRemainingSlots} 张`"
    @update:right-open="handleRightOpenUpdate"
    @studio-width-change="handleStudioWidthChange"
    @canvas-scroll="handleCanvasScroll"
    @canvas-dragenter="handleCanvasDragEnter"
    @canvas-dragover="handleCanvasDragOver"
    @canvas-dragleave="handleCanvasDragLeave"
    @canvas-drop="handleCanvasDrop"
  >
    <template #topbar-left>
      <button
        type="button"
        class="topbar-back-btn"
        :disabled="submitting"
        title="返回创作台首页"
        @click="activateStudioTab('home')"
      >
        <ArrowLeft :size="15" :stroke-width="2" />
        <span class="back-label">创作台首页</span>
      </button>

      <span class="topbar-sep" aria-hidden="true" />

      <span
        class="studio-live-title"
        :class="{'is-placeholder': !draft.meta.title.trim()}"
        :title="draft.meta.title.trim() || '无标题资源'"
      >
        {{ draft.meta.title.trim() || '无标题资源' }}
      </span>

      <span class="status-pill" :class="`tone-${statusBadge.tone}`">
        {{ statusBadge.text }}
      </span>
    </template>

    <template #topbar-extra>
      <button
        type="button"
        class="topbar-preview-btn"
        :class="{'is-active': previewMode}"
        :aria-pressed="previewMode"
        @click="previewMode = !previewMode"
      >
        <PencilLine v-if="previewMode" :size="13.5" :stroke-width="1.9" />
        <Eye v-else :size="13.5" :stroke-width="1.9" />
        <span>{{ previewMode ? '返回编辑' : '实时预览' }}</span>
      </button>
    </template>

    <template #topbar-actions>
      <n-button
        v-if="!isEditMode"
        quaternary
        size="small"
        class="topbar-draft-btn"
        :disabled="submitting"
        title="暂存本机草稿（Ctrl+S）"
        @click="handleSaveDraft"
      >
        <template #icon><Save :size="13.5" /></template>
        暂存
      </n-button>

      <n-button
        type="primary"
        size="small"
        class="publish-cta-btn"
        :disabled="session.loadingDetail.value || Boolean(session.loadDetailError.value)"
        :loading="submitting"
        @click="handleSubmit"
      >
        <template #icon><Send :size="13" /></template>
        {{ submitCtaLabel }}
      </n-button>
    </template>

    <template #toolbar>
      <Transition name="mode-bar-enter">
        <ForumEditorToolbar
          v-if="!previewMode && !session.loadingDetail.value && !session.loadDetailError.value"
          key="toolbar"
          :editor="editor"
          editor-mode="wysiwyg"
          :text-style="textStyle"
          :disabled="submitting"
          :image-count="descriptionImageCount"
          :max-images="maxDescriptionImages"
          :emoji-count="descriptionEmojiCount"
          :max-emojis="maxDescriptionEmojis"
          :show-mention="false"
          :show-video="false"
          :show-game-resources="false"
          :show-cover="false"
          :show-mode-toggle="false"
          @open-link="openLinkModal"
          @select-emoji="handleSelectEmoji"
          @insert-images="openImageModal"
          @text-style="handleTextStyle"
        />
        <div v-else-if="previewMode" key="preview-bar" class="preview-mode-bar" role="status">
          <Eye :size="14" :stroke-width="1.85" aria-hidden="true" />
          <span>当前为实时渲染预览模式，与玩家打开资源详情时的排版效果一致。</span>
          <button type="button" class="preview-back-link" @click="previewMode = false">返回编辑</button>
        </div>
      </Transition>
    </template>

    <template #outline>
      <ForumEditorOutline
        :headings="outlineHeadings"
        :active-heading-id="activeHeadingId"
        :attachments="outlineImageItems"
        :active-tab="outlineTab"
        :is-plain-mode="false"
        :disabled="submitting"
        :image-count="descriptionImageCount"
        :max-images="maxDescriptionImages"
        attachments-tab-label="插图"
        empty-attachments-hint="可直接拖入、粘贴图片，或点击上方工具栏「图片」按钮插入正文插图。"
        @update:active-tab="outlineTab = $event"
        @collapse="leftOpen = false"
        @jump-heading="jumpToHeading"
        @insert-heading="insertQuickHeading"
        @locate-attachment="locateAttachmentInBody"
        @remove-attachment="handleRemoveOutlineAttachment"
      />
    </template>

    <template #canvas-overlays>
      <ForumEditorBubbleMenu
        v-if="!previewMode && !session.loadingDetail.value && !session.loadDetailError.value"
        :editor="editor"
        editor-mode="wysiwyg"
        :host-el="shellRef?.canvasHostRef ?? null"
        :scroll-el="shellRef?.canvasScrollRef ?? null"
        :source-textarea="null"
        :text-style="textStyle"
        :disabled="submitting"
        :active="isActive && !previewMode"
        @text-style="handleTextStyle"
      />
      <ForumTableControls
        v-if="!previewMode && !session.loadingDetail.value && !session.loadDetailError.value"
        :editor="editor"
        editor-mode="wysiwyg"
        :host-el="shellRef?.canvasHostRef ?? null"
        :scroll-el="shellRef?.canvasScrollRef ?? null"
        :disabled="submitting"
        :active="isActive && !previewMode"
      />
    </template>

    <template #canvas>
      <!-- 加载编辑原稿状态 -->
      <div v-if="session.loadingDetail.value" class="canvas-state-box">
        <OrbitalLoader size="md" label="正在读取资源原稿…" />
      </div>

      <div v-else-if="session.loadDetailError.value" class="canvas-state-box is-error" role="alert">
        <AlertCircle :size="24" :stroke-width="1.8" />
        <p>{{ session.loadDetailError.value }}</p>
        <div class="state-actions">
          <n-button size="small" secondary @click="tab.resourceId && session.loadEditResource(tab.resourceId)">重新加载</n-button>
          <n-button size="small" quaternary @click="closeStudioTab(tab.id)">关闭标签</n-button>
        </div>
      </div>

      <template v-else>
        <!-- 实时渲染预览 / 可视化编辑画布切换（仅入场淡入上浮，离场即时隐藏确保标题与编辑器聚焦零延迟） -->
        <Transition name="canvas-mode-enter">
          <div v-if="previewMode" key="preview" class="canvas-mode-pane">
            <div class="preview-doc-header">
              <div class="preview-type-line">
                <ResourceTabIcon :kind="TYPE_ICON_MAP[currentType]" :size="15" />
                <span>{{ typeMeta.label }}</span>
                <span v-if="draft.meta.versionLabel.trim()" class="type-mono preview-ver">{{ draft.meta.versionLabel.trim() }}</span>
                <span v-if="draft.meta.gameVersion.trim()" class="preview-game-ver">适配游戏 {{ draft.meta.gameVersion.trim() }}</span>
              </div>
              <h1 class="preview-doc-title">{{ draft.meta.title.trim() || '无标题资源' }}</h1>
              <p v-if="draft.meta.summary.trim()" class="preview-doc-summary">
                <CommunityEmojiText :text="draft.meta.summary" :allow-large="false" />
              </p>
            </div>

            <div class="preview-body-stage">
              <ForumBodyRenderer
                v-if="previewPayload.markdown.trim()"
                :body="previewPayload.markdown"
                body-format="markdown"
                :body-blocks="previewPayload.blocks"
                :resources="previewPayload.resources"
                :allow-text-style="true"
                :resolve-image-url="previewPayload.resolveUrl"
                :hide-report-button="true"
              />
              <p v-else class="preview-empty-hint">暂未填写详细说明正文。</p>
            </div>

            <div v-if="draft.meta.changelog.trim()" class="preview-changelog">
              <div class="preview-changelog__head">
                <History :size="13" :stroke-width="1.85" aria-hidden="true" />
                <span>更新日志</span>
                <span v-if="draft.meta.versionLabel.trim()" class="type-mono">{{ draft.meta.versionLabel.trim() }}</span>
              </div>
              <div class="preview-changelog__body">
                <CommunityEmojiText :text="draft.meta.changelog" :allow-large="false" />
              </div>
            </div>
          </div>

          <div v-else key="edit" class="canvas-mode-pane">
            <div class="doc-title-block">
              <textarea
                ref="titleTextareaRef"
                v-model="draft.meta.title"
                rows="1"
                :maxlength="maxTitleChars"
                class="doc-title-input"
                placeholder="请输入资源标题…"
                :disabled="submitting"
                aria-label="资源标题"
                @input="autoResizeTitle"
                @keydown.enter.prevent="handleTitleEnter"
              />
            </div>

            <div class="doc-meta-row">
              <div class="meta-left">
                <img class="meta-avatar" :src="authorAvatarUrl" alt="" @error="avatarLoadFailed = true" />
                <span class="meta-author">{{ authorDisplayName }}</span>
                <span class="meta-verb">{{ isEditMode ? '修订' : '发布' }}</span>
                <span class="meta-divider" aria-hidden="true">|</span>
                <span class="meta-type-chip">
                  <ResourceTabIcon :kind="TYPE_ICON_MAP[currentType]" :size="13.5" />
                  <span>{{ typeMeta.label }}</span>
                </span>
                <span v-if="draft.meta.versionLabel.trim()" class="meta-stat type-mono">{{ draft.meta.versionLabel.trim() }}</span>
                <span class="meta-dot" aria-hidden="true">·</span>
                <span class="meta-stat type-mono">正文 {{ descriptionCharCount }} 字</span>
              </div>

              <div class="meta-right">
                <span
                  class="meta-title-count type-mono"
                  :class="{'is-over': titleCharCount > maxTitleChars, 'is-near': titleCharCount >= Math.floor(maxTitleChars * 0.85)}"
                >
                  标题 {{ titleCharCount }}/{{ maxTitleChars }}
                </span>
              </div>
            </div>

            <div class="doc-body-wysiwyg">
              <EditorContent v-if="editor" :editor="editor" class="doc-prosemirror" />
              <div class="doc-canvas-tail" aria-hidden="true" @click="focusBodyTail" />
            </div>
          </div>
        </Transition>
      </template>
    </template>

    <!-- 右侧分段式资源设置检查器 -->
    <template #inspector="{isOverlay}">
      <StudioResourceInspector
        ref="inspectorRef"
        :draft="draft"
        :editing-resource="editingResource"
        :limits="limits"
        :overview="overview"
        :mod-categories="session.modCategories.value"
        :matching-resource-categories="matchingResourceCategories"
        :is-edit-mode="isEditMode"
        :is-released-edit="isReleasedEdit"
        :is-new-version-mode="isNewVersionMode"
        :version-evaluation="versionEvaluation"
        :version-error-message="versionErrorMessage"
        :game-version-error-message="gameVersionErrorMessage"
        :mod-category-error-message="modCategoryErrorMessage"
        :category-error-message="categoryErrorMessage"
        :tags-error-message="tagsErrorMessage"
        :summary-error-message="summaryErrorMessage"
        :changelog-error-message="changelogErrorMessage"
        :cover-error-message="coverErrorMessage"
        :quota-error-message="quotaErrorMessage"
        :suggested-version-label="suggestedVersionLabel"
        :content-hash-status="contentHashStatus"
        :mod-inspection="modInspection"
        :mod-inspection-loading="modInspectionLoading"
        :mod-inspection-error="modInspectionError"
        :changelog-too-short="changelogTooShort"
        :is-overlay="isOverlay"
        :submitting="submitting"
        :file-busy="fileBusy"
        :cover-busy="coverBusy"
        :cover-preview-url="coverPreviewUrl"
        :cover-preset="coverPreset"
        :auto-cover-preset-id="autoCoverPresetId"
        :cover-presets="coverPresets"
        :recommended-group="recommendedCoverGroup"
        :cover-preset-modal-open="coverPresetModalOpen"
        :has-cover-presets="coverPresets.length > 0"
        :has-existing-cover="hasExistingCover"
        :can-restore-cover="canRestoreCover"
        :max-file-bytes="maxFileBytes"
        :effective-file-limit-bytes="effectiveFileLimitBytes"
        :selected-file-invalid-ext="selectedFileInvalidExt"
        :allowed-extensions="allowedExtensions"
        :max-cover-bytes="maxCoverBytes"
        :inline-code-bytes="inlineCodeBytes"
        :inline-code-limit-bytes="inlineCodeLimitBytes"
        :summary-metrics="summaryMetrics"
        :changelog-metrics="changelogMetrics"
        :max-summary-logical="maxSummaryLogical"
        :max-summary-raw="maxSummaryRaw"
        :max-summary-emojis="maxSummaryEmojis"
        :max-changelog-logical="maxChangelogLogical"
        :max-changelog-raw="maxChangelogRaw"
        :max-changelog-emojis="maxChangelogEmojis"
        :checks="publishChecks"
        :revision-feedback="effectiveRevisionFeedback"
        :moderation-feedback="session.moderationFeedback.value"
        :live-precheck="livePrecheck"
        :needs-reattach="localDraft.needsReattach.value"
        :restore-hint="localDraft.restoreHint.value"
        :missing-attachments="localDraft.missingAttachments.value"
        :review-notice-dismissed="reviewNoticeDismissed"
        :get-cover-url="session.getCoverURL"
        @close="handleRightOpenUpdate(false)"
        @select-type="selectType"
        @apply-suggested-version="applySuggestedVersion"
        @restore-current-version="restoreCurrentVersion"
        @select-file="session.selectUploadFile()"
        @drop-file="(path) => void session.dropUploadFile(path)"
        @clear-file="draft.file = null"
        @open-library="session.openLibrary()"
        @pick-cover="openCoverPicker()"
        @open-cover-presets="coverPresetModalOpen = !coverPresetModalOpen"
        @select-cover-preset="session.selectCoverPreset"
        @drop-cover-file="handleDropCoverFile"
        @drop-cover-path="handleDropCoverPath"
        @restore-cover="session.restoreCover()"
        @remove-cover="session.removeCover()"
        @toggle-mod-category="toggleModCategory"
        @dismiss-review-notice="reviewNoticeDismissed = true"
        @open-image-modal="openImageModal"
        @focus-canvas-field="focusCanvasField"
      />
    </template>

    <template #status-left>
      <span>{{ previewMode ? '实时预览' : '可视化编辑' }}</span>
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
        :class="{'is-active': leftOpen && outlineTab === 'attachments', 'is-over': descriptionImageCount > maxDescriptionImages}"
        @click="openOutlineTab('attachments')"
      >
        插图 {{ descriptionImageCount }}/{{ maxDescriptionImages }}
      </button>
      <template v-if="descriptionEmojiCount > 0">
        <span class="status-sep" aria-hidden="true">·</span>
        <span class="type-mono" :class="{'is-over': descriptionEmojiCount > maxDescriptionEmojis}">
          表情 {{ descriptionEmojiCount }}/{{ maxDescriptionEmojis }}
        </span>
      </template>
      <template v-if="descriptionStyleCount > 0">
        <span class="status-sep" aria-hidden="true">·</span>
        <span class="type-mono" :class="{'is-over': descriptionStyleCount > maxDescriptionStyles}">
          样式 {{ descriptionStyleCount }}/{{ maxDescriptionStyles }}
        </span>
      </template>
    </template>

    <template #status-right>
      <template v-if="isCanvasImageImporting">
        <span class="status-hint" role="status">正在处理图片…</span>
        <span class="status-sep" aria-hidden="true">·</span>
      </template>
      <template v-if="!isEditMode">
        <span class="status-hint">Ctrl+S 暂存草稿</span>
        <span class="status-sep" aria-hidden="true">·</span>
      </template>
      <span class="type-mono" :class="{'is-over': descriptionCharCount > maxDescriptionChars}">
        正文 {{ descriptionCharCount }} / {{ maxDescriptionChars }}
      </span>
    </template>

    <template #modals>
      <ForumSlashMenu
        ref="slashMenuRef"
        :open="!previewMode && !submitting && slashSuggest.active"
        :query="slashSuggest.query"
        :coords="slashSuggest.coords"
        :text-style="textStyle"
        :image-count="descriptionImageCount"
        :max-images="maxDescriptionImages"
        :emoji-count="descriptionEmojiCount"
        :max-emojis="maxDescriptionEmojis"
        :hidden-command-ids="HIDDEN_SLASH_COMMANDS"
        @command="handleSlashCommand"
        @select-emoji="handleSlashEmoji"
        @select-style="handleSlashTextStyle"
        @close="handleDismissSlash"
      />

      <ForumImagePickerModal
        :show="imageModalOpen"
        :max-count="Math.max(1, maxDescriptionImages - descriptionImageCount)"
        :max-image-bytes="maxDescriptionImageBytes"
        :select-images="selectMarketImages"
        :disabled="submitting"
        :editing-file="croppingImageFile"
        @update:show="handleImageModalShow"
        @confirm="handleConfirmImages"
      />

      <!-- 复用论坛官方封面清单和选盘，清除时回到市场的无封面状态。 -->
      <ForumCoverPresetModal
        v-model:show="coverPresetModalOpen"
        :presets="coverPresets"
        :selected-preset-id="coverPreset"
        :auto-preset-id="autoCoverPresetId"
        :recommended-group="recommendedCoverGroup"
        recommended-note="契合当前作品类型"
        empty-status-text="未选用官方预设 · 选用后随查看者昼/夜主题自动切换"
        clear-action-label="清除预设"
        :disabled="submitting || coverBusy || coverCropping"
        :docked="rightOpen && studioWidth >= 1120"
        @select="session.selectCoverPreset"
        @restore-auto="session.removeCover"
      />
      <ForumCoverPicker
        ref="coverPickerRef"
        kind="resourceCover"
        :max-bytes="maxCoverBytes"
        :disabled="submitting || coverBusy"
        @confirm="handleConfirmCover"
        @editing="coverCropping = $event"
      />

      <MarketLibraryPickerModal
        :show="session.libraryVisible.value"
        :resource-type="draft.meta.resourceType"
        :candidates="session.libraryCandidates.value"
        :loading="session.libraryLoading.value"
        :error="session.libraryError.value"
        @update:show="session.libraryVisible.value = $event"
        @select="session.selectCandidate($event)"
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

      <!-- ~ 资源发布全页上传遮罩 -->
      <!-- * 说明：发布资源或提交修订上传文件期间覆盖整窗，明确提示用户正在上传且勿关闭盒子，阻断误操作与切页 -->
      <!-- * 依赖：OrbitalLoader、submitting 与 usePageAnimations -->
      <!-- * 边界：通过 Teleport 挂载至 body 顶层；关闭页面动画时跳过过渡直接显隐，提交成功或失败后自动解除 -->
      <Teleport to="body">
        <Transition name="upload-lock-fade" :css="pageAnimationsEnabled">
          <div
            v-if="submitting"
            class="studio-upload-overlay"
            role="dialog"
            aria-modal="true"
            aria-busy="true"
            aria-live="polite"
            :aria-label="uploadingHeadline"
            @wheel.prevent.stop
          >
            <div class="studio-upload-card">
              <OrbitalLoader size="lg" />
              <h3 class="studio-upload-title">{{ uploadingHeadline }}</h3>
              <p v-if="uploadingDetailSummary" class="studio-upload-meta type-mono" :title="uploadingDetailSummary">
                {{ uploadingDetailSummary }}
              </p>
              <p class="studio-upload-desc">
                正在上传资源并执行安全与内容校验，大文件可能需要片刻，请耐心等待。
              </p>
            </div>
          </div>
        </Transition>
      </Teleport>
    </template>
  </DocStudioShell>
  </div>
</template>

<style scoped lang="scss">
@use "../../../styles/studio-document" as doc;

.studio-tab-stage {
  display: flex;
  flex: 1 1 auto;
  min-height: 0;
  height: 100%;
  width: 100%;
  flex-direction: column;
  overflow: hidden;
}

.topbar-back-btn {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 28px;
  padding: 0 8px 0 6px;
  border: none;
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-secondary);
  font: inherit;
  font-size: 12.5px;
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
  height: 14px;
  background: var(--ds-border-default);
  flex-shrink: 0;
}

.studio-live-title {
  min-width: 0;
  max-width: 340px;
  font-size: 13px;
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

  &.tone-neutral { background: var(--ds-hover-bg); color: var(--ds-text-muted); }
  &.tone-brand { background: var(--ds-active-bg); color: var(--ds-brand); }
  &.tone-warn { background: var(--ds-warning-bg); color: var(--ds-warning); }
  &.tone-error { background: var(--ds-error-bg); color: var(--ds-error); }
}

.topbar-preview-btn {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 28px;
  padding: 0 9px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 6px;
  background: transparent;
  color: var(--ds-text-secondary);
  font: inherit;
  font-size: 12px;
  font-weight: 500;
  white-space: nowrap;
  flex-shrink: 0;
  cursor: pointer;
  transition: background-color 140ms ease, color 140ms ease, border-color 140ms ease;

  &:hover {
    border-color: var(--ds-border-strong);
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }

  &.is-active {
    border-color: var(--ds-brand);
    background: var(--ds-active-bg);
    color: var(--ds-brand);
    font-weight: 600;
  }
}

.topbar-draft-btn {
  height: 28px;
  padding-inline: 8px;
  border-radius: 6px;
  font-size: 12px;
  flex-shrink: 0;
}

.publish-cta-btn {
  height: 28px;
  padding-inline: 11px;
  border-radius: 6px;
  font-size: 12px;
  font-weight: 600;
  flex-shrink: 0;
}

.preview-mode-bar {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  min-height: 40px;
  padding: 0 16px;
  border-bottom: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-panel);
  color: var(--ds-text-secondary);
  font-size: 12.5px;
  flex-shrink: 0;
}

.preview-back-link {
  border: none;
  background: transparent;
  color: var(--ds-brand);
  font: inherit;
  font-weight: 600;
  cursor: pointer;
  padding: 2px 6px;
  border-radius: 3px;

  &:hover { background: var(--ds-active-bg); }
}

.canvas-state-box {
  display: flex;
  min-height: 280px;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 12px;
  color: var(--ds-text-muted);
  font-size: 13px;

  &.is-error { color: var(--ds-error); }

  p { margin: 0; }
}

.state-actions {
  display: flex;
  gap: 8px;
}

@include doc.studio-document-editor-content;

.meta-type-chip {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 24px;
  color: var(--ds-text-primary);
  font-weight: 500;
}

.preview-doc-header {
  display: flex;
  flex-direction: column;
  gap: 10px;
  padding-bottom: 16px;
  border-bottom: 1px solid var(--ds-border-subtle);
}

.preview-type-line { display: inline-flex; align-items: center; gap: 7px; font-size: 12px; color: var(--ds-text-muted); }
.preview-ver,
.preview-game-ver { padding-left: 6px; border-left: 1px solid var(--ds-border-default); }
.preview-doc-title { margin: 0; font-size: 26px; font-weight: 700; line-height: 1.35; color: var(--ds-text-primary); }
.preview-doc-summary { margin: 0; font-size: 13.5px; line-height: 1.68; color: var(--ds-text-secondary); }
.preview-body-stage { padding: 6px 0 24px; }
.preview-empty-hint { margin: 0; padding: 28px 0; color: var(--ds-text-muted); font-size: 13px; }

.preview-changelog {
  margin-bottom: 40px;
  padding-left: 12px;
  border-left: 2px solid var(--ds-border-strong);
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.preview-changelog__head {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-size: 12.5px;
  font-weight: 600;
  color: var(--ds-text-primary);
  .type-mono { color: var(--ds-text-muted); font-size: 11.5px; font-weight: 400; }
}

.preview-changelog__body { font-size: 13px; line-height: 1.65; color: var(--ds-text-secondary); }

.status-sep { opacity: 0.45; }

.status-link-btn {
  padding: 1px 4px;
  border: none;
  border-radius: 3px;
  background: transparent;
  color: inherit;
  font: inherit;
  cursor: pointer;
  &:hover, &.is-active { background: var(--ds-hover-bg); color: var(--ds-text-primary); }
}

.is-over { color: var(--ds-error); font-weight: 600; }
.modal-footer-row { display: flex; justify-content: flex-end; gap: 8px; }

.canvas-mode-pane {
  display: flex;
  flex-direction: column;
  gap: 16px;
  flex: 1;
  min-width: 0;
}

.canvas-mode-enter-enter-active {
  transition:
    opacity 170ms cubic-bezier(0.23, 1, 0.32, 1),
    transform 170ms cubic-bezier(0.23, 1, 0.32, 1);
}

.mode-bar-enter-enter-active {
  transition: opacity 150ms cubic-bezier(0.23, 1, 0.32, 1);
}

.canvas-mode-enter-leave-active,
.mode-bar-enter-leave-active {
  display: none;
}

.canvas-mode-enter-enter-from {
  opacity: 0;
  transform: translateY(5px);
}

.mode-bar-enter-enter-from {
  opacity: 0;
}

@media (prefers-reduced-motion: reduce) {
  .canvas-mode-enter-enter-active,
  .mode-bar-enter-enter-active {
    transition: opacity 110ms ease;
  }

  .canvas-mode-enter-enter-from {
    transform: none;
  }
}

.ds-page-animations-off .canvas-mode-enter-enter-active,
.ds-page-animations-off .mode-bar-enter-enter-active {
  transition: none;
}

// =============== 全页资源上传锁定遮罩 ===============
.studio-upload-overlay {
  position: fixed;
  inset: 0;
  z-index: 2350;
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 24px;
  background: var(--ds-overlay-bg);
  backdrop-filter: blur(8px);
  user-select: none;
}

.studio-upload-card {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 12px;
  width: min(400px, 90vw);
  padding: 28px 26px 24px;
  border: 1px solid var(--ds-border-default);
  border-radius: 6px;
  background: var(--ds-bg-panel-elevated);
  box-shadow: 0 20px 56px rgb(0 0 0 / 0.18);
  text-align: center;
}

:root[data-theme='dark'] .studio-upload-card {
  box-shadow: 0 24px 64px rgb(0 0 0 / 0.62);
}

.studio-upload-title {
  margin: 4px 0 0;
  font-size: 16px;
  font-weight: 700;
  line-height: 1.4;
  color: var(--ds-text-primary);
}

.studio-upload-meta {
  max-width: 100%;
  margin: 0;
  padding: 4px 10px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 4px;
  background: var(--ds-bg-panel);
  color: var(--ds-text-secondary);
  font-size: 11.5px;
  line-height: 1.45;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.studio-upload-desc {
  margin: 0;
  font-size: 12.5px;
  line-height: 1.65;
  color: var(--ds-text-muted);
}

.upload-lock-fade-enter-active,
.upload-lock-fade-leave-active {
  transition: opacity 160ms ease;
}

.upload-lock-fade-enter-from,
.upload-lock-fade-leave-to {
  opacity: 0;
}

@media (prefers-reduced-motion: reduce) {
  .upload-lock-fade-enter-active,
  .upload-lock-fade-leave-active {
    transition: none;
  }
}

@media (max-width: 900px) {
  .back-label,
  .studio-live-title,
  .status-hint { display: none; }
}
</style>

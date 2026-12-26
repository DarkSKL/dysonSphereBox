<script setup lang="ts">
import {
  AlertCircle,
  AlertTriangle,
  Check,
  CheckCircle2,
  ChevronDown,
  ChevronUp,
  ChevronsRight,
  Circle,
  FileCode2,
  FolderOpen,
  HardDrive,
  RotateCcw,
  ShieldCheck,
  Trash2,
  Upload,
  X,
} from '@lucide/vue'
import {useMessage} from 'naive-ui'
import {computed, nextTick, onBeforeUnmount, onDeactivated, ref, watch} from 'vue'
import type {environment} from '../../../../wailsjs/go/models'
import {
  resolveInspectorAnchorCheck,
  useInspectorSectionNav,
  type InspectorAnchorItem,
} from '../../../composables/community/useInspectorSectionNav'
import type {EnvironmentTabId} from '../../../composables/dysonSphere/useEnvironmentState'
import type {MarketVersionEvaluation} from '../../../services/community/market'
import {claimDomFileDrop, hasDraggedFiles} from '../../../services/wails-file-drop'
import type {
  MarketAttachmentHints,
  MarketCategory,
  MarketDraft,
  MarketLimits,
  ResourceDetail,
  ResourceSummary,
  ResourceType,
} from '../../../types/market'
import {formatFileSize} from '../../../utils/format'
import type {ModerationFeedback} from '../../../utils/moderation-feedback'
import type {StudioRevisionFeedback} from '../../../composables/community/useCreatorStudio'
import CommunityEmojiEditor from '../../common/community-emoji-editor.vue'
import ResourceTabIcon from '../../dysonSphere/environment/resource-tab-icon.vue'
import {
  RESOURCE_TYPES,
  resourceTypeMeta,
} from '../../dysonSphere/market/market-helpers'
import type {ForumCoverPresetItem} from '../../../types/forum'
import type {DocPublishCheckItem} from '../../../types/forum-editor'
import StudioCheckAlertRows from './studio-check-alert-rows.vue'
import StudioCoverCarousel from './studio-cover-carousel.vue'
import StudioInspectorAnchorRail from './studio-inspector-anchor-rail.vue'

// =============== 创作台「5 类资源」右侧设置检查器 ===============
// 说明：与帖子发布检查器共用同一套骨架（左侧 36px 竖向分段锚点轨 + 右侧 300px 合并单列滚动区 + 底部折叠发布检查条），
//       将「发布」与「详情」合并为连贯单列，通过左侧竖向分段器一键平滑滚动定位各设置分区。
// 交互：支持竖向分段点击定位与滚动高亮跟随、资源文件与封面拖放、本机资源库挑选、内联标签回车输入与检查项点击定位。
// 边界：不持有业务持久化或提交逻辑；草稿恢复、待重选附件与审核驳回提醒收拢在检查器内，绝不挤压正文画布。

export type ResourceFieldTarget =
  | 'title'
  | 'modCategory'
  | 'file'
  | 'version'
  | 'desc'
  | 'summary'
  | 'changelog'
  | 'cover'
  | 'category'
  | 'tags'
  | 'quota'
export type ContentHashStatus = 'idle' | 'checking' | 'duplicate' | 'unique'

interface TextMetrics {
  readonly rawLength: number
  readonly logicalLength: number
  readonly emojiCount: number
}

interface ResourceOverview {
  readonly usedBytes: number
  readonly quotaBytes: number
}

const props = defineProps<{
  readonly draft: MarketDraft
  readonly editingResource: ResourceDetail | null
  readonly limits?: MarketLimits | null
  readonly overview?: ResourceOverview | null
  readonly modCategories: readonly MarketCategory[]
  readonly matchingResourceCategories: ReadonlyArray<{readonly label: string; readonly value: number}>
  readonly isEditMode: boolean
  readonly isReleasedEdit: boolean
  readonly isNewVersionMode: boolean
  readonly versionEvaluation: MarketVersionEvaluation
  readonly versionErrorMessage: string
  readonly gameVersionErrorMessage: string
  readonly modCategoryErrorMessage: string
  readonly categoryErrorMessage: string
  readonly tagsErrorMessage: string
  readonly summaryErrorMessage: string
  readonly changelogErrorMessage: string
  readonly coverErrorMessage: string
  readonly quotaErrorMessage: string
  readonly suggestedVersionLabel: string
  readonly contentHashStatus: ContentHashStatus
  readonly modInspection?: environment.ModPackageInspection | null
  readonly modInspectionLoading?: boolean
  readonly modInspectionError?: string
  readonly changelogTooShort: boolean
  readonly isOverlay: boolean
  readonly submitting: boolean
  readonly fileBusy: boolean
  readonly coverBusy: boolean
  readonly coverPreviewUrl: string
  readonly coverPreset: string
  readonly autoCoverPresetId?: string
  readonly coverPresets?: readonly ForumCoverPresetItem[]
  readonly recommendedGroup?: string
  readonly coverPresetModalOpen?: boolean
  readonly hasCoverPresets: boolean
  readonly hasExistingCover: boolean
  readonly canRestoreCover: boolean
  readonly maxFileBytes: number
  readonly effectiveFileLimitBytes: number
  readonly selectedFileInvalidExt: boolean
  readonly allowedExtensions: readonly string[]
  readonly maxCoverBytes: number
  readonly inlineCodeBytes: number
  readonly inlineCodeLimitBytes: number
  readonly summaryMetrics: TextMetrics
  readonly changelogMetrics: TextMetrics
  readonly maxSummaryLogical: number
  readonly maxSummaryRaw: number
  readonly maxSummaryEmojis: number
  readonly maxChangelogLogical: number
  readonly maxChangelogRaw: number
  readonly maxChangelogEmojis: number
  readonly checks: readonly DocPublishCheckItem[]
  readonly revisionFeedback?: StudioRevisionFeedback | null
  readonly moderationFeedback?: ModerationFeedback | null
  readonly livePrecheck?: ModerationFeedback | null
  readonly needsReattach: boolean
  readonly restoreHint: string
  readonly missingAttachments: MarketAttachmentHints | null
  readonly reviewNoticeDismissed: boolean
  readonly getCoverUrl: (item: ResourceSummary) => Promise<string>
}>()

const emit = defineEmits<{
  (event: 'close'): void
  (event: 'select-type', kind: ResourceType): void
  (event: 'apply-suggested-version'): void
  (event: 'restore-current-version'): void
  (event: 'select-file'): void
  (event: 'drop-file', path: string): void
  (event: 'clear-file'): void
  (event: 'open-library'): void
  (event: 'pick-cover'): void
  (event: 'open-cover-presets'): void
  (event: 'select-cover-preset', id: string): void
  (event: 'drop-cover-file', file: File): void
  (event: 'drop-cover-path', path: string): void
  (event: 'restore-cover'): void
  (event: 'remove-cover'): void
  (event: 'toggle-mod-category', id: number): void
  (event: 'dismiss-review-notice'): void
  (event: 'open-image-modal'): void
  (event: 'focus-canvas-field', target: 'title' | 'desc'): void
}>()

const TYPE_ICON_MAP: Record<ResourceType, EnvironmentTabId> = {
  mod: 'mods',
  blueprint: 'blueprints',
  save: 'saves',
  mecha: 'mechas',
  shell: 'shells',
}

const message = useMessage()

// =============== 分区引用与交互状态 ===============
const checklistExpanded = ref(false)
const modPreviewExpanded = ref(false)
const fileDragOver = ref(false)
const tagInput = ref('')

const scrollRef = ref<HTMLElement | null>(null)
const resourceTypeSectionRef = ref<HTMLElement | null>(null)
const modCategorySectionRef = ref<HTMLElement | null>(null)
const fileSectionRef = ref<HTMLElement | null>(null)
const versionSectionRef = ref<HTMLElement | null>(null)
const publishChangelogRef = ref<HTMLElement | null>(null)
const coverCarouselRef = ref<InstanceType<typeof StudioCoverCarousel> | null>(null)
const summarySectionRef = ref<HTMLElement | null>(null)
const categorySectionRef = ref<HTMLElement | null>(null)
const tagsSectionRef = ref<HTMLElement | null>(null)
const detailsChangelogRef = ref<HTMLElement | null>(null)
const quotaSectionRef = ref<HTMLElement | null>(null)
const tagInputRef = ref<HTMLInputElement | null>(null)

let cancelFileDropClaim: (() => void) | null = null

// =============== 派生状态 ===============
const currentType = computed<ResourceType>(() => props.draft.meta.resourceType)
const typeMeta = computed(() => resourceTypeMeta(currentType.value))

const inlineSwitchLabels = computed(() => {
  if (currentType.value === 'shell') {
    return {
      upload: '文件',
      inline: '球壳码',
      placeholder: '粘贴以 DYBP: 开头的戴森球壳编码…',
    }
  }
  return {
    upload: '文件',
    inline: '蓝图码',
    placeholder: '粘贴以 BLUEPRINT: 开头的单蓝图编码…',
  }
})

const fileAcceptHint = computed(() => {
  const ext = props.allowedExtensions.join(' / ')
  return currentType.value === 'blueprint' ? `${ext}（含整合包）` : ext
})

const selectedFileOversized = computed(() => (
  Boolean(props.draft.file && !props.draft.file.directory && props.draft.file.size > props.effectiveFileLimitBytes)
))

const fileCardHasError = computed(() => (
  selectedFileOversized.value
  || props.selectedFileInvalidExt
  || (props.isNewVersionMode && props.contentHashStatus === 'duplicate')
  || (currentType.value === 'mod' && Boolean(props.modInspectionError))
))

// =============== 模组 BepInEx 5 包结构透视派生 ===============
const BUCKET_ORDER = ['plugins', 'patchers', 'monomod', 'core', 'config'] as const

const orderedModBuckets = computed<Array<{bucket: string; count: number}>>(() => {
  const info = props.modInspection
  if (!info) return []
  const counts = info.bucketCounts ?? {}
  const set = new Set<string>(info.buckets ?? [])
  for (const [key, val] of Object.entries(counts)) {
    if (val > 0) set.add(key)
  }
  const ordered: string[] = []
  for (const bucket of BUCKET_ORDER) {
    if (set.has(bucket)) {
      ordered.push(bucket)
      set.delete(bucket)
    }
  }
  for (const rest of set) {
    ordered.push(rest)
  }
  return ordered.map((bucket) => ({bucket, count: counts[bucket] ?? 0}))
})

const modShapeLabel = computed(() => {
  const info = props.modInspection
  if (!info) return ''
  return info.isMultiMod ? `多模组合集 · ${info.subModCount || 0} 项` : '标准模组'
})

const modDependencies = computed(() => (
  (props.modInspection?.dependencies ?? []).map((item) => item.trim()).filter(Boolean)
))

const modPreviewEntries = computed(() => props.modInspection?.previewEntries ?? [])

watch(
  () => [props.draft.file?.path ?? '', props.modInspection],
  () => {
    modPreviewExpanded.value = false
  },
)

const canToggleInlineSource = computed(() => typeMeta.value.supportsInlineCode)

const isNewVersionMissingContent = computed(() => {
  if (!props.isNewVersionMode) return false
  if (props.draft.meta.source === 'inline' && typeMeta.value.supportsInlineCode) {
    return !props.draft.meta.blueprintCode.trim()
  }
  return !props.draft.file
})

const versionInputError = computed(() => Boolean(props.versionErrorMessage))
const gameVersionInputError = computed(() => Boolean(props.gameVersionErrorMessage))

const canRestoreCurrentVersion = computed(() => (
  props.isReleasedEdit
  && Boolean(props.editingResource?.versionLabel?.trim())
  && props.versionEvaluation !== 'same'
))

const currentArchiveLabel = computed(() => {
  const item = props.editingResource
  if (!item) return '沿用当前线上文件'
  if (item.fileName?.trim()) return item.fileName.trim()
  return item.source === 'inline' ? '当前内联编码' : '当前线上资源文件'
})

const currentArchiveMeta = computed(() => {
  const item = props.editingResource
  if (!item) return ''
  const parts: string[] = []
  const ver = item.versionLabel?.trim() || (item.versionNumber ? `v${item.versionNumber}` : '')
  if (ver) parts.push(ver)
  if (item.fileSize > 0) parts.push(formatFileSize(item.fileSize))
  else if (item.source === 'inline') parts.push('内联文本')
  return parts.join(' · ')
})

const hasActiveCover = computed(() => Boolean(props.coverPreviewUrl || props.coverPreset || props.draft.cover || props.hasExistingCover))

const selectedPresetItem = computed<ForumCoverPresetItem | null>(() => {
  if (!props.coverPreset) return null
  return (props.coverPresets ?? []).find((item) => item.id === props.coverPreset) ?? null
})

const coverModeBadge = computed(() => {
  if (props.coverPreset) return '官方预选'
  if (props.draft.cover || props.hasExistingCover || props.coverPreviewUrl) return '自定义'
  return props.hasCoverPresets ? '默认推荐' : '16:9'
})

const coverStatusLine = computed(() => {
  if (props.coverPreset) {
    const label = selectedPresetItem.value?.name || props.coverPreset
    return `官方预选 · ${label} · 不占配额`
  }
  if (props.draft.cover) {
    return props.draft.cover.size > 0
      ? `独立封面 · ${formatFileSize(props.draft.cover.size)}`
      : `独立封面 · ${props.draft.cover.name}`
  }
  if (props.hasExistingCover) {
    return '当前线上封面 · 16:9'
  }
  return ''
})

const summaryOver = computed(() => Boolean(props.summaryErrorMessage))
const changelogOver = computed(() => Boolean(props.changelogErrorMessage))

const hasSubCategorySection = computed(() => (
  currentType.value !== 'mod' && (props.matchingResourceCategories.length > 0 || Boolean(props.categoryErrorMessage))
))

const anchorItems = computed<InspectorAnchorItem[]>(() => {
  const list: InspectorAnchorItem[] = [
    {
      key: 'cover',
      label: '封面',
      tooltip: '封面图',
      ...resolveInspectorAnchorCheck(props.checks, 'cover', Boolean(props.coverErrorMessage), props.coverErrorMessage),
    },
    {key: 'type', label: '类型', tooltip: '资源类型'},
  ]
  if (currentType.value === 'mod') {
    list.push({
      key: 'modCategory',
      label: '分类',
      tooltip: '模组分类（必选）',
      ...resolveInspectorAnchorCheck(
        props.checks,
        'modCategory',
        Boolean(props.modCategoryErrorMessage),
        props.modCategoryErrorMessage,
      ),
    })
  }
  list.push(
    {
      key: 'file',
      label: '文件',
      tooltip: props.isNewVersionMode ? '新版本文件' : props.isEditMode ? '当前线上文件' : '资源文件',
      ...resolveInspectorAnchorCheck(
        props.checks,
        'file',
        fileCardHasError.value || isNewVersionMissingContent.value,
        isNewVersionMissingContent.value ? '请上传新版本文件或粘贴新编码' : '资源文件校验未通过',
      ),
    },
    {
      key: 'version',
      label: '版本',
      tooltip: props.isNewVersionMode ? '新版本与适配' : '版本与适配',
      ...resolveInspectorAnchorCheck(
        props.checks,
        'version',
        Boolean(props.versionErrorMessage || props.gameVersionErrorMessage),
        props.versionErrorMessage || props.gameVersionErrorMessage,
      ),
    },
  )
  if (props.isNewVersionMode) {
    list.push({
      key: 'changelog',
      label: '日志',
      tooltip: '新版本更新日志（必填）',
      ...resolveInspectorAnchorCheck(
        props.checks,
        'changelog',
        Boolean(props.changelogErrorMessage),
        props.changelogErrorMessage,
      ),
    })
  }
  list.push({
    key: 'summary',
    label: '简介',
    tooltip: '卡片简介',
    ...resolveInspectorAnchorCheck(
      props.checks,
      'summary',
      Boolean(props.summaryErrorMessage),
      props.summaryErrorMessage,
    ),
  })
  if (hasSubCategorySection.value) {
    list.push({
      key: 'category',
      label: '分类',
      tooltip: '细分分类',
      ...resolveInspectorAnchorCheck(
        props.checks,
        'category',
        Boolean(props.categoryErrorMessage),
        props.categoryErrorMessage,
      ),
    })
  }
  list.push({
    key: 'tags',
    label: '标签',
    tooltip: '自定义标签',
    ...resolveInspectorAnchorCheck(props.checks, 'tags', Boolean(props.tagsErrorMessage), props.tagsErrorMessage),
  })
  if (!props.isNewVersionMode) {
    list.push({
      key: 'changelog',
      label: '说明',
      tooltip: props.isEditMode ? '版本更新说明' : '版本说明',
      ...resolveInspectorAnchorCheck(
        props.checks,
        'changelog',
        Boolean(props.changelogErrorMessage),
        props.changelogErrorMessage,
      ),
    })
  }
  list.push({
    key: 'quota',
    label: '配额',
    tooltip: '托管配额与审核',
    ...resolveInspectorAnchorCheck(props.checks, 'quota', Boolean(props.quotaErrorMessage), props.quotaErrorMessage),
  })
  return list
})

function resolveAnchorElement(key: string): HTMLElement | null {
  if (key === 'cover') return coverCarouselRef.value?.sectionRef ?? null
  if (key === 'type') return resourceTypeSectionRef.value
  if (key === 'modCategory') return modCategorySectionRef.value
  if (key === 'file') return fileSectionRef.value
  if (key === 'version') return versionSectionRef.value
  if (key === 'changelog') return props.isNewVersionMode ? publishChangelogRef.value : detailsChangelogRef.value
  if (key === 'summary') return summarySectionRef.value
  if (key === 'category') return categorySectionRef.value
  if (key === 'tags') return tagsSectionRef.value
  if (key === 'quota') return quotaSectionRef.value
  return null
}

const {
  activeKey: activeAnchorKey,
  pulsedKey: pulsedAnchorKey,
  scrollToAnchor,
} = useInspectorSectionNav({
  scrollContainer: scrollRef,
  anchors: anchorItems,
  resolveTarget: resolveAnchorElement,
})

function handleSelectAnchor(key: string): void {
  void scrollToAnchor(key)
}

const quotaBytes = computed(() => props.overview?.quotaBytes || props.limits?.quotaBytes || 0)
const usedBytes = computed(() => props.overview?.usedBytes || 0)
const quotaPercent = computed(() => {
  if (quotaBytes.value <= 0) return 0
  return Math.min(100, Math.round((usedBytes.value / quotaBytes.value) * 100))
})

const passedCount = computed(() => props.checks.filter((item) => item.status === 'ok').length)
const hasErrorCheck = computed(() => props.checks.some((item) => item.status === 'error'))
const showInspectorRevisionNotice = computed(() => (
  Boolean(props.revisionFeedback) && !props.reviewNoticeDismissed
))
const showLivePrecheckHint = computed(() => (
  !props.moderationFeedback
  && Boolean(props.livePrecheck?.suggestions.length)
  && Boolean(
    props.draft.meta.title.trim()
    || props.draft.meta.summary.trim()
    || props.draft.meta.description.trim()
    || props.isEditMode,
  )
))
const checkTrayAlertsCount = computed(() => (
  Number(showInspectorRevisionNotice.value)
  + Number(Boolean(props.moderationFeedback))
  + Number(showLivePrecheckHint.value)
  + Number(props.needsReattach)
))
const hasBlockingTrayAlert = computed(() => (
  Boolean(props.moderationFeedback)
  || (showInspectorRevisionNotice.value && props.revisionFeedback?.rejectKind !== 'quality')
))
const footerTone = computed<'ok' | 'pending' | 'warn' | 'error'>(() => {
  if (hasErrorCheck.value || hasBlockingTrayAlert.value) return 'error'
  if (checkTrayAlertsCount.value > 0) return 'warn'
  return passedCount.value === props.checks.length ? 'ok' : 'pending'
})

watch(() => props.moderationFeedback, (next) => {
  if (next) checklistExpanded.value = true
})

// =============== 资源文件与封面拖放处理 ===============
function onFileDragOver(event: DragEvent): void {
  if (!hasDraggedFiles(event)) return
  const disabled = props.submitting || props.fileBusy
  fileDragOver.value = !disabled
  if (event.dataTransfer) {
    event.dataTransfer.dropEffect = disabled ? 'none' : 'copy'
  }
}

function onFileDragLeave(event: DragEvent): void {
  const current = event.currentTarget as HTMLElement | null
  const related = event.relatedTarget as Node | null
  if (!related || (current && !current.contains(related))) {
    fileDragOver.value = false
  }
}

// 说明：故意不调用 stopPropagation，让事件冒泡到 Wails window drop 监听器完成真实本机路径解析。
function onFileDrop(event: DragEvent): void {
  fileDragOver.value = false
  if (props.submitting || props.fileBusy || !hasDraggedFiles(event)) return
  cancelFileDropClaim?.()
  cancelFileDropClaim = claimDomFileDrop(event, (payload) => {
    cancelFileDropClaim = null
    const firstPath = payload.paths[0]
    if (!firstPath) {
      message.warning('未能获取本地文件路径，请点击区域从电脑选择')
      return
    }
    if (payload.paths.length > 1) {
      message.info('每次仅支持上传 1 个资源文件，已优先尝试首个文件')
    }
    emit('drop-file', firstPath)
  })
}

// =============== 内联自定义标签输入 ===============
function commitTagInput(): void {
  const raw = tagInput.value.trim()
  if (!raw) return
  const segments = raw.split(/[,，]/).map((item) => item.trim().replace(/^#+/, '').slice(0, 24)).filter(Boolean)
  if (!segments.length) {
    tagInput.value = ''
    return
  }
  let next = [...props.draft.meta.tags]
  let overflow = false
  for (const segment of segments) {
    if (next.includes(segment)) continue
    if (next.length >= 5) {
      overflow = true
      break
    }
    next = [...next, segment]
  }
  if (next.length !== props.draft.meta.tags.length) {
    props.draft.meta.tags = next
  }
  tagInput.value = ''
  if (overflow) {
    message.warning('最多添加 5 个自定义标签')
  }
}

function handleTagKeydown(event: KeyboardEvent): void {
  if (event.key === 'Enter' || event.key === ',' || event.key === '，') {
    event.preventDefault()
    commitTagInput()
    return
  }
  if (event.key === 'Backspace' && !tagInput.value && props.draft.meta.tags.length > 0) {
    props.draft.meta.tags = props.draft.meta.tags.slice(0, -1)
  }
}

function removeTag(tag: string): void {
  if (props.submitting) return
  props.draft.meta.tags = props.draft.meta.tags.filter((item) => item !== tag)
}

function focusTagInput(): void {
  if (props.submitting || props.draft.meta.tags.length >= 5) return
  tagInputRef.value?.focus()
}

function toggleResourceCategory(id: number): void {
  if (props.submitting) return
  props.draft.meta.categoryId = props.draft.meta.categoryId === id ? 0 : id
}

// =============== 字段定位跳转 ===============
async function focusField(target: ResourceFieldTarget): Promise<void> {
  checklistExpanded.value = false
  if (target === 'title' || target === 'desc') {
    emit('focus-canvas-field', target)
    return
  }
  await nextTick()
  if (target === 'modCategory' && modCategorySectionRef.value) {
    await scrollToAnchor('modCategory')
    modCategorySectionRef.value.querySelector<HTMLButtonElement>('button')?.focus()
  } else if (target === 'file' && fileSectionRef.value) {
    await scrollToAnchor('file')
    fileSectionRef.value.querySelector<HTMLTextAreaElement>('textarea')?.focus()
  } else if (target === 'version' && versionSectionRef.value) {
    await scrollToAnchor('version')
    const inputs = versionSectionRef.value.querySelectorAll<HTMLInputElement>('input')
    const input = !props.versionErrorMessage && props.gameVersionErrorMessage ? inputs[1] : inputs[0]
    input?.focus()
  } else if (target === 'cover' && coverCarouselRef.value?.sectionRef) {
    await scrollToAnchor('cover')
  } else if (target === 'summary' && summarySectionRef.value) {
    await scrollToAnchor('summary')
    summarySectionRef.value.querySelector<HTMLElement>('[contenteditable="true"], textarea')?.focus()
  } else if (target === 'category' && categorySectionRef.value) {
    await scrollToAnchor('category')
  } else if (target === 'tags' && tagsSectionRef.value) {
    await scrollToAnchor('tags')
    tagInputRef.value?.focus()
  } else if (target === 'changelog') {
    const section = props.isNewVersionMode ? publishChangelogRef.value : detailsChangelogRef.value
    if (section) {
      await scrollToAnchor('changelog')
      section.querySelector<HTMLElement>('[contenteditable="true"], textarea')?.focus()
    }
  } else if (target === 'quota' && quotaSectionRef.value) {
    await scrollToAnchor('quota')
  } else {
    await scrollToAnchor('cover')
  }
}

function handleCheckClick(item: DocPublishCheckItem): void {
  void focusField(item.key as ResourceFieldTarget)
}

// =============== 失活与卸载清理 ===============
function resetTransient(): void {
  fileDragOver.value = false
  cancelFileDropClaim?.()
  cancelFileDropClaim = null
}

onDeactivated(resetTransient)
onBeforeUnmount(resetTransient)

defineExpose({
  focusField,
  scrollToAnchor,
  flushPendingTag: commitTagInput,
})
</script>

<template>
  <!-- ~ 右侧资源设置检查器 -->
  <!-- * 说明：与帖子检查器完全对齐的统一骨架（左侧 36px 竖向分段锚点轨 + 右侧 300px 合并单列滚动区 + 底部折叠发布检查条） -->
  <!-- * 交互：支持竖向分段一键平滑定位与滚动高亮跟随、资源文件与封面拖放、本机资源库挑选、内联标签回车输入与检查项点击定位 -->
  <!-- * 依赖：依赖 _studio-inspector.scss、StudioInspectorAnchorRail、MarketDraft、MarketCover 与 publishChecks -->
  <!-- * 边界：所有草稿恢复、附件重选与审核驳回提示均收拢在检查器内，不挤压正文画布 -->
  <aside
    class="studio-inspector-rail"
    :class="{'is-overlay': isOverlay}"
    aria-label="资源设置面板"
  >
    <StudioInspectorAnchorRail
      :items="anchorItems"
      :active-key="activeAnchorKey"
      aria-label="资源设置分区导航"
      @select="handleSelectAnchor"
    />

    <div class="inspector-main">
      <header class="inspector-head">
        <span class="inspector-title">资源设置</span>

        <n-tooltip placement="left">
          <template #trigger>
            <button
              type="button"
              class="inspector-close-btn"
              :aria-label="isOverlay ? '关闭资源设置' : '收起资源设置栏'"
              @click="emit('close')"
            >
              <X v-if="isOverlay" :size="15" :stroke-width="1.9" />
              <ChevronsRight v-else :size="15" :stroke-width="1.9" />
            </button>
          </template>
          {{ isOverlay ? '关闭面板' : '收起资源设置' }}
        </n-tooltip>
      </header>

      <div ref="scrollRef" class="inspector-scroll">
        <!-- ~ 置顶封面静态轮播区（与帖子发布检查器共用组件并像素级对齐） -->
        <StudioCoverCarousel
          ref="coverCarouselRef"
          :class="{'is-anchor-pulse': pulsedAnchorKey === 'cover'}"
          :presets="coverPresets ?? []"
          :recommended-group="recommendedGroup ?? 'general'"
          :selected-preset-id="coverPreset"
          :auto-preset-id="autoCoverPresetId ?? ''"
          :custom-cover-url="coverPreset ? '' : coverPreviewUrl"
          :custom-file-name="!coverPreset && !coverPreviewUrl && !hasExistingCover ? (draft.cover?.name ?? '') : ''"
          :existing-market-resource="!coverPreset && !coverPreviewUrl && hasExistingCover ? editingResource : null"
          :get-market-cover-url="getCoverUrl"
          :is-custom-cover="Boolean(!coverPreset && (coverPreviewUrl || draft.cover || hasExistingCover))"
          :badge-text="coverModeBadge"
          :badge-highlight="hasActiveCover"
          :status-line="coverStatusLine"
          :show-clear-button="hasActiveCover"
          clear-label="清除"
          clear-icon="trash"
          :can-restore-cover="canRestoreCover"
          restore-label="恢复原线上封面"
          :error-message="coverErrorMessage"
          :disabled="submitting || coverBusy"
          :busy-text="coverBusy ? '正在处理封面…' : ''"
          :preset-modal-open="Boolean(coverPresetModalOpen)"
          @pick-cover="emit('pick-cover')"
          @drop-cover-file="emit('drop-cover-file', $event)"
          @drop-cover-path="emit('drop-cover-path', $event)"
          @select-preset="emit('select-cover-preset', $event)"
          @open-all-presets="emit('open-cover-presets')"
          @clear-cover="emit('remove-cover')"
          @restore-cover="emit('restore-cover')"
        />

        <!-- 资源类型：编辑态已锁定，收束为紧凑单行并保持与其他分区一致的 16px 左右留白；新建态展示完整 5 类宫格 -->
        <section
          ref="resourceTypeSectionRef"
          class="inspector-section"
          :class="{'is-locked-type': isEditMode, 'is-anchor-pulse': pulsedAnchorKey === 'type'}"
          aria-label="资源类型"
          data-tour="studio-resource-type"
        >
          <template v-if="isEditMode">
            <div class="locked-type-row">
              <span class="locked-type-label">资源类型</span>
              <span class="locked-type-value">
                <ResourceTabIcon :kind="TYPE_ICON_MAP[currentType]" :size="13.5" />
                <span>{{ typeMeta.label }}</span>
                <em class="locked-type-tag">编辑锁定</em>
              </span>
            </div>
          </template>
          <template v-else>
            <div class="section-head">
              <h3>资源类型</h3>
              <span class="section-hint">必选</span>
            </div>
            <div class="type-grid" role="radiogroup" aria-label="选择资源类型">
              <button
                v-for="item in RESOURCE_TYPES"
                :key="item.value"
                type="button"
                role="radio"
                class="type-tile"
                :class="{'is-active': currentType === item.value}"
                :aria-checked="currentType === item.value"
                :disabled="submitting"
                @click="emit('select-type', item.value)"
              >
                <ResourceTabIcon :kind="TYPE_ICON_MAP[item.value]" :size="14" />
                <span>{{ item.label }}</span>
              </button>
            </div>
          </template>
        </section>

        <!-- ~ 模组分类（模组类型必选，前置在「发布」页确保可见） -->
        <!-- * 说明：服务端强制模组资源至少选择 1 个模组分类（最多 2 个），置于发布交付流中避免遗漏导致提交报错 -->
        <!-- * 交互：点击芯片可多选或取消，超过 2 项自动保留最近两项 -->
        <!-- * 依赖：依赖 modCategories、draft.meta.modCategoryIds 与 modCategoryErrorMessage -->
        <!-- * 边界：字典为空时给出明确提示；未选时显示待选提醒，异常时显示错误文案 -->
        <section
          v-if="currentType === 'mod'"
          ref="modCategorySectionRef"
          class="inspector-section"
          :class="{'is-anchor-pulse': pulsedAnchorKey === 'modCategory'}"
          aria-label="模组分类"
        >
          <div class="section-head">
            <h3>模组分类 *</h3>
            <span class="section-hint type-mono" :class="{'is-over': Boolean(modCategoryErrorMessage)}">
              必选 · {{ draft.meta.modCategoryIds.length }}/2
            </span>
          </div>
          <div v-if="modCategories.length > 0" class="chip-grid">
            <button
              v-for="cat in modCategories"
              :key="cat.id"
              type="button"
              class="select-chip"
              :class="{'is-active': draft.meta.modCategoryIds.includes(cat.id)}"
              :disabled="submitting"
              @click="emit('toggle-mod-category', cat.id)"
            >
              <Check v-if="draft.meta.modCategoryIds.includes(cat.id)" :size="11" :stroke-width="2.4" />
              <span>{{ cat.name }}</span>
            </button>
          </div>
          <div v-else class="field-audit-line is-warn" role="status">
            <AlertCircle :size="12.5" aria-hidden="true" />
            <span>暂未加载到模组分类列表，请检查连接后刷新重试</span>
          </div>
          <div v-if="modCategoryErrorMessage" class="field-audit-line is-error" role="alert">
            <AlertCircle :size="12.5" aria-hidden="true" />
            <span>{{ modCategoryErrorMessage }}</span>
          </div>
          <div v-else-if="draft.meta.modCategoryIds.length === 0" class="field-audit-line is-warn">
            <AlertCircle :size="12.5" aria-hidden="true" />
            <span>发布模组请至少选择 1 个分类（最多 2 个）</span>
          </div>
        </section>

        <!-- ~ 资源文件区：新建上传 / 当前线上文件直接覆盖 / 高版本发新版本上传 -->
        <!-- * 说明：编辑态默认展示当前线上文件卡片并支持直接拖入、重新上传或本机库替换覆盖；当版本号高于当前线上版本时自动进入发新版本必传态 -->
        <!-- * 交互：蓝图与球壳支持文件与内联编码随时切换；覆盖后可随时点击恢复原文件撤销替换 -->
        <!-- * 边界：仅在自动进入发新版本态时启用 SHA-256 重复拦截与文件必传校验，同版本允许原地覆盖 -->
        <section
          ref="fileSectionRef"
          class="inspector-section"
          :class="{'is-anchor-pulse': pulsedAnchorKey === 'file'}"
          aria-label="资源文件"
          data-tour="studio-resource-file"
        >
          <div class="section-head">
            <h3>{{ isNewVersionMode ? '新版本文件 *' : isEditMode ? '当前线上文件' : '资源文件' }}</h3>
            <div v-if="canToggleInlineSource" class="inline-mode-pills">
              <button
                type="button"
                class="mode-pill"
                :class="{'is-active': draft.meta.source === 'upload'}"
                :disabled="submitting"
                @click="draft.meta.source = 'upload'"
              >
                {{ inlineSwitchLabels.upload }}
              </button>
              <button
                type="button"
                class="mode-pill"
                :class="{'is-active': draft.meta.source === 'inline'}"
                :disabled="submitting"
                @click="draft.meta.source = 'inline'"
              >
                {{ inlineSwitchLabels.inline }}
              </button>
            </div>
            <span v-else class="section-hint type-mono">≤ {{ formatFileSize(maxFileBytes) }}</span>
          </div>

          <template v-if="draft.meta.source === 'inline' && typeMeta.supportsInlineCode">
            <div v-if="isEditMode && !isNewVersionMode && editingResource" class="current-archive-strip">
              <FileCode2 :size="13.5" :stroke-width="1.85" class="current-archive-icon" aria-hidden="true" />
              <span class="current-archive-name" :title="currentArchiveLabel">{{ currentArchiveLabel }}</span>
              <span v-if="currentArchiveMeta" class="current-archive-meta type-mono">{{ currentArchiveMeta }}</span>
            </div>
            <n-input
              v-model:value="draft.meta.blueprintCode"
              class="type-mono"
              type="textarea"
              size="small"
              :status="isNewVersionMode && contentHashStatus === 'duplicate' ? 'error' : undefined"
              :disabled="submitting"
              :autosize="{minRows: 3, maxRows: 6}"
              :placeholder="isEditMode && !isNewVersionMode ? `留空保持现有文件，${inlineSwitchLabels.placeholder}` : inlineSwitchLabels.placeholder"
            />
            <div class="field-caption type-mono">
              {{ formatFileSize(inlineCodeBytes) }} / {{ formatFileSize(inlineCodeLimitBytes) }}
            </div>
          </template>

          <template v-else>
            <Transition name="inspector-swap" mode="out-in">
              <div
                v-if="draft.file"
                key="file-selected"
                class="inspector-media-card"
                :class="{'is-over': fileDragOver, 'is-error': fileCardHasError}"
                @dragover.prevent="onFileDragOver"
                @dragleave="onFileDragLeave"
                @drop.prevent="onFileDrop"
              >
                <div class="selected-file-body">
                  <FileCode2
                    :size="14"
                    :stroke-width="1.8"
                    class="selected-file-icon"
                    :class="{'is-error': fileCardHasError}"
                    aria-hidden="true"
                  />
                  <div class="selected-file-copy">
                    <strong :title="draft.file.name">{{ draft.file.name }}</strong>
                    <span class="type-mono" :class="{'is-over': fileCardHasError}">
                      {{ formatFileSize(draft.file.size) }}
                      <template v-if="draft.file.directory"> · 自动打包 ZIP</template>
                      <template v-else-if="selectedFileInvalidExt"> · 不支持的后缀</template>
                      <template v-else-if="selectedFileOversized"> · 超出上限</template>
                      <template v-else-if="currentType === 'mod' && modInspectionError"> · 校验未通过</template>
                      <template v-else-if="isNewVersionMode && contentHashStatus === 'duplicate'"> · SHA-256 重复</template>
                      <template v-else-if="isNewVersionMode && contentHashStatus === 'checking'"> · 校验中</template>
                      <template v-else-if="isNewVersionMode && contentHashStatus === 'unique'"> · 摘要通过</template>
                      <template v-else-if="isEditMode && !isNewVersionMode"> · 覆盖当前文件</template>
                    </span>
                  </div>
                </div>
                <div class="inspector-mini-bar">
                  <button
                    type="button"
                    class="mini-action-btn"
                    :disabled="submitting || fileBusy"
                    @click="emit('select-file')"
                  >
                    <HardDrive :size="12" />
                    <span>更换</span>
                  </button>
                  <button
                    v-if="typeMeta.supportsLibraryPicker"
                    type="button"
                    class="mini-action-btn"
                    :disabled="submitting || fileBusy"
                    @click="emit('open-library')"
                  >
                    <FolderOpen :size="12" />
                    <span>本机库</span>
                  </button>
                  <button
                    type="button"
                    class="mini-action-btn"
                    :class="{'is-danger': !isEditMode || isNewVersionMode}"
                    :disabled="submitting || fileBusy"
                    @click="emit('clear-file')"
                  >
                    <RotateCcw v-if="isEditMode && !isNewVersionMode" :size="12" />
                    <Trash2 v-else :size="12" />
                    <span>{{ isEditMode && !isNewVersionMode ? '恢复原文件' : '移除' }}</span>
                  </button>
                </div>
              </div>

              <div
                v-else-if="isEditMode && !isNewVersionMode && editingResource"
                key="file-current"
                class="upload-slot-stack"
              >
                <div
                  class="inspector-media-card"
                  :class="{'is-over': fileDragOver}"
                  @dragover.prevent="onFileDragOver"
                  @dragleave="onFileDragLeave"
                  @drop.prevent="onFileDrop"
                >
                  <div class="selected-file-body">
                    <FileCode2
                      :size="14"
                      :stroke-width="1.8"
                      class="selected-file-icon"
                      aria-hidden="true"
                    />
                    <div class="selected-file-copy">
                      <strong :title="currentArchiveLabel">{{ currentArchiveLabel }}</strong>
                      <span class="type-mono">
                        {{
                          fileBusy
                            ? '正在读取文件…'
                            : fileDragOver
                              ? '松开以重新上传覆盖'
                              : currentArchiveMeta
                                ? `${currentArchiveMeta} · 保持不变`
                                : '保持当前线上文件'
                        }}
                      </span>
                    </div>
                  </div>
                  <div class="inspector-mini-bar">
                    <button
                      type="button"
                      class="mini-action-btn"
                      :disabled="submitting || fileBusy"
                      @click="emit('select-file')"
                    >
                      <Upload :size="12" />
                      <span>重新上传</span>
                    </button>
                    <button
                      v-if="typeMeta.supportsLibraryPicker"
                      type="button"
                      class="mini-action-btn"
                      :disabled="submitting || fileBusy"
                      @click="emit('open-library')"
                    >
                      <FolderOpen :size="12" />
                      <span>本机库</span>
                    </button>
                  </div>
                </div>
                <div class="field-caption">
                  拖入或重新上传可直接覆盖当前版本文件；不上传则保留现有文件。
                </div>
              </div>

              <div v-else key="file-empty" class="upload-slot-stack">
                <button
                  type="button"
                  class="inspector-dropzone"
                  :class="{'is-over': fileDragOver, 'is-required-empty': isNewVersionMode}"
                  :disabled="submitting || fileBusy"
                  @click="emit('select-file')"
                  @dragover.prevent="onFileDragOver"
                  @dragleave="onFileDragLeave"
                  @drop.prevent="onFileDrop"
                >
                  <Upload :size="18" :stroke-width="1.65" />
                  <span>{{ fileBusy ? '正在读取文件…' : fileDragOver ? '松开以附加文件' : (isNewVersionMode ? '点击或拖入新版本文件' : '点击或拖入资源文件') }}</span>
                  <small>
                    支持 <code class="type-mono">{{ fileAcceptHint }}</code> · ≤ {{ formatFileSize(maxFileBytes) }}
                  </small>
                </button>

                <button
                  v-if="typeMeta.supportsLibraryPicker"
                  type="button"
                  class="inspector-library-btn"
                  :disabled="submitting || fileBusy"
                  @click="emit('open-library')"
                >
                  <FolderOpen :size="13" :stroke-width="1.8" />
                  <span>从本机库挑选</span>
                </button>
              </div>
            </Transition>
          </template>

          <!-- 模组类型：BepInEx 5 包结构实时透视与强校验反馈 -->
          <template v-if="currentType === 'mod' && draft.file">
            <div v-if="modInspectionLoading" class="field-audit-line is-muted" role="status">
              正在解析 BepInEx 5 模组包结构…
            </div>
            <div v-else-if="modInspectionError" class="field-audit-box is-error" role="alert">
              <div class="field-audit-row">
                <AlertCircle :size="13" class="audit-icon" aria-hidden="true" />
                <div class="mod-inspect-error-copy">
                  <strong>模组包结构校验未通过</strong>
                  <span>{{ modInspectionError }}</span>
                  <small>请确认压缩包内含有效 .dll 插件，且未混入 BepInEx 框架本体或 winhttp.dll。</small>
                </div>
              </div>
            </div>
            <div v-else-if="modInspection" class="mod-inspect-panel" aria-label="BepInEx 5 落位透视">
              <div class="mod-inspect-head">
                <span class="mod-inspect-shape" :class="{'is-multi': modInspection.isMultiMod}">
                  {{ modShapeLabel }}
                </span>
                <span class="mod-inspect-dll type-mono">{{ modInspection.dllCount }} 个 DLL</span>
              </div>
              <div v-if="orderedModBuckets.length > 0" class="mod-inspect-spec type-mono">
                落位 {{ orderedModBuckets.map((entry) => (entry.count > 0 ? `${entry.bucket} (${entry.count})` : entry.bucket)).join(' / ') }}
              </div>
              <div
                v-if="modInspection.unwrappedDepth > 0 || modInspection.hasConfig"
                class="mod-inspect-meta-note"
              >
                <template v-if="modInspection.unwrappedDepth > 0">
                  已自动剥离 {{ modInspection.unwrappedDepth }} 层外壳目录
                </template>
                <template v-if="modInspection.unwrappedDepth > 0 && modInspection.hasConfig"> · </template>
                <template v-if="modInspection.hasConfig">
                  默认配置不覆盖已有设置
                </template>
              </div>
              <div v-if="modInspection.bepinexRequired || modDependencies.length > 0" class="mod-inspect-deps">
                <div class="mod-inspect-subhead">运行框架与前置</div>
                <div v-if="modInspection.bepinexRequired" class="mod-inspect-dep-line">
                  <code class="mod-inspect-dep-code type-mono" :title="modInspection.bepinexRequired">
                    {{ modInspection.bepinexRequired }}
                  </code>
                  <span class="mod-inspect-dep-role">框架</span>
                </div>
                <div v-for="dep in modDependencies" :key="dep" class="mod-inspect-dep-line">
                  <code class="mod-inspect-dep-code type-mono" :title="dep">{{ dep }}</code>
                </div>
              </div>
              <div v-if="modPreviewEntries.length > 0" class="mod-inspect-preview">
                <button
                  type="button"
                  class="mod-inspect-toggle"
                  :aria-expanded="modPreviewExpanded"
                  @click="modPreviewExpanded = !modPreviewExpanded"
                >
                  <span>落位路径预览 ({{ modPreviewEntries.length }})</span>
                  <ChevronDown
                    :size="12.5"
                    class="mod-inspect-chevron"
                    :class="{'is-open': modPreviewExpanded}"
                    aria-hidden="true"
                  />
                </button>
                <ul v-if="modPreviewExpanded" class="mod-preview-list">
                  <li
                    v-for="(entry, idx) in modPreviewEntries"
                    :key="`${entry.target}-${idx}`"
                    class="mod-preview-item"
                    :title="`${entry.source} → BepInEx/${entry.target}`"
                  >
                    <div class="mod-preview-top">
                      <span class="mod-preview-dst type-mono">BepInEx/{{ entry.target }}</span>
                      <span v-if="!entry.tracked || entry.bucket === 'config'" class="mod-preview-flag">
                        保留旧配置
                      </span>
                    </div>
                    <span class="mod-preview-src type-mono">{{ entry.source }}</span>
                  </li>
                </ul>
              </div>
            </div>
          </template>

          <!-- 发新版本模式：本机 SHA-256 重复拦截 / 校验态 / 缺失即时提示 -->
          <div
            v-if="isNewVersionMode && contentHashStatus === 'duplicate'"
            class="field-audit-box is-error"
            role="alert"
          >
            <div class="field-audit-row">
              <AlertCircle :size="13" class="audit-icon" aria-hidden="true" />
              <span>
                {{
                  draft.meta.source === 'inline' && typeMeta.supportsInlineCode
                    ? '所填编码内容与当前版本完全一致，请更换新版本编码或恢复当前版本号'
                    : '所选文件内容与当前版本完全一致，请更换新版本文件或恢复当前版本号'
                }}
              </span>
            </div>
            <div v-if="canRestoreCurrentVersion" class="field-audit-actions">
              <button
                type="button"
                class="audit-quick-btn"
                :disabled="submitting"
                @click="emit('restore-current-version')"
              >
                恢复当前版本 {{ editingResource?.versionLabel }}
              </button>
            </div>
          </div>
          <div
            v-else-if="isNewVersionMode && contentHashStatus === 'checking'"
            class="field-audit-line is-muted"
            role="status"
          >
            正在核对本机 SHA-256 摘要…
          </div>
          <div
            v-else-if="isNewVersionMode && contentHashStatus === 'unique'"
            class="field-audit-line is-ok"
            role="status"
          >
            <CheckCircle2 :size="12.5" aria-hidden="true" />
            <span>SHA-256 摘要已校验，与当前线上版本无重复</span>
          </div>
          <div
            v-else-if="isNewVersionMissingContent"
            class="field-audit-line is-warn"
          >
            <AlertCircle :size="12.5" aria-hidden="true" />
            <span>发布新版本需上传新版本文件或粘贴新编码</span>
          </div>
        </section>

        <!-- ~ 版本信息区：根据填写版本号自动判定原地修订或发布新版本 -->
        <!-- * 说明：版本号等于当前线上版本时为修改/覆盖当前版本，严格高于当前线上版本时自动进入发新版本流 -->
        <!-- * 边界：低于当前线上版本、等效不同写法、历史重复或非法格式时阻断提交并提供恢复/建议快捷按钮 -->
        <section
          ref="versionSectionRef"
          class="inspector-section"
          :class="{'is-anchor-pulse': pulsedAnchorKey === 'version'}"
          aria-label="版本信息"
          data-tour="studio-resource-version"
        >
          <div class="section-head">
            <h3>{{ isNewVersionMode ? '新版本与适配' : '版本' }}</h3>
            <span
              class="section-hint"
              :class="{
                'type-mono': isReleasedEdit && Boolean(editingResource?.versionLabel),
                'is-brand': isNewVersionMode,
              }"
            >
              {{
                isNewVersionMode
                  ? (editingResource?.versionLabel ? `发新版 · 线上 ${editingResource.versionLabel}` : '发布新版本')
                  : isReleasedEdit
                    ? (editingResource?.versionLabel ? `线上 ${editingResource.versionLabel}` : '当前版本')
                    : '版本号必填'
              }}
            </span>
          </div>
          <div class="two-col-fields">
            <div class="inspector-field">
              <label class="mini-label">
                {{ isNewVersionMode ? '新版本号 *' : '版本号 *' }}
              </label>
              <n-input
                v-model:value="draft.meta.versionLabel"
                class="type-mono"
                size="small"
                :status="versionInputError ? 'error' : undefined"
                :maxlength="32"
                :disabled="submitting"
                :placeholder="suggestedVersionLabel || '1.0.0'"
              />
            </div>
            <div class="inspector-field">
              <label class="mini-label">游戏版本</label>
              <n-input
                v-model:value="draft.meta.gameVersion"
                class="type-mono"
                size="small"
                :status="gameVersionInputError ? 'error' : undefined"
                :maxlength="40"
                :disabled="submitting"
                placeholder="0.10.31"
              />
            </div>
          </div>

          <div
            v-if="versionErrorMessage"
            class="field-audit-box is-error"
            role="alert"
          >
            <div class="field-audit-row">
              <AlertCircle :size="13" class="audit-icon" aria-hidden="true" />
              <span>{{ versionErrorMessage }}</span>
            </div>
            <div v-if="canRestoreCurrentVersion || (isReleasedEdit && suggestedVersionLabel)" class="field-audit-actions">
              <button
                v-if="canRestoreCurrentVersion"
                type="button"
                class="audit-quick-btn"
                :disabled="submitting"
                @click="emit('restore-current-version')"
              >
                保持当前 {{ editingResource?.versionLabel }}
              </button>
              <button
                v-if="isReleasedEdit && suggestedVersionLabel"
                type="button"
                class="audit-quick-btn is-brand"
                :disabled="submitting"
                @click="emit('apply-suggested-version')"
              >
                使用新版 {{ suggestedVersionLabel }}
              </button>
            </div>
          </div>
          <div
            v-else-if="isReleasedEdit && isNewVersionMode"
            class="field-audit-line is-ok"
            role="status"
          >
            <CheckCircle2 :size="12.5" aria-hidden="true" />
            <span>
              {{
                editingResource?.versionLabel
                  ? `高于线上 ${editingResource.versionLabel}，本次提交将发布新版本`
                  : '本次提交将发布新版本'
              }}
            </span>
          </div>
          <div
            v-else-if="isReleasedEdit"
            class="field-caption"
          >
            {{
              editingResource?.versionLabel
                ? `填写高于 ${editingResource.versionLabel} 的版本号将自动作为新版本发布`
                : '填写更高版本号将自动作为新版本发布'
            }}
          </div>
          <div
            v-if="gameVersionErrorMessage"
            class="field-audit-line is-error"
            role="alert"
          >
            <AlertCircle :size="12.5" aria-hidden="true" />
            <span>{{ gameVersionErrorMessage }}</span>
          </div>
        </section>

        <!-- 发新版本模式：更新日志必填区紧随版本区，便于一站完成发版填写 -->
        <section
          v-if="isNewVersionMode"
          ref="publishChangelogRef"
          class="inspector-section"
          :class="{'is-anchor-pulse': pulsedAnchorKey === 'changelog'}"
          aria-label="更新日志"
        >
          <div class="section-head">
            <h3>更新日志 *</h3>
            <span class="section-hint type-mono" :class="{'is-over': changelogOver || changelogTooShort}">
              {{ changelogMetrics.logicalLength }}/{{ maxChangelogLogical }} 字
            </span>
          </div>

          <CommunityEmojiEditor
            v-model="draft.meta.changelog"
            :compact="true"
            :allow-images="false"
            :disabled="submitting"
            :min-height="46"
            :max-height="128"
            :max-length="maxChangelogRaw"
            :max-emojis="maxChangelogEmojis"
            :invalid="changelogOver || changelogTooShort"
            placeholder="说明本次新版本改动、修复项或兼容变化（必填，至少 2 个字）…"
            aria-label="新版本更新日志"
            emoji-placement="top-start"
          />

          <div v-if="changelogErrorMessage" class="field-audit-line is-error" role="alert">
            <AlertCircle :size="12.5" aria-hidden="true" />
            <span>{{ changelogErrorMessage }}</span>
          </div>
        </section>

        <!-- ~ 详情设置区块（卡片简介、细分分类、自定义标签与常规版本说明，与发布流合并单列） -->
        <section
          ref="summarySectionRef"
          class="inspector-section"
          :class="{'is-anchor-pulse': pulsedAnchorKey === 'summary'}"
          aria-label="卡片简介"
          data-tour="studio-resource-details"
        >
          <div class="section-head">
            <h3>卡片简介</h3>
            <span class="section-hint type-mono" :class="{'is-over': summaryOver}">
              {{ summaryMetrics.logicalLength }}/{{ maxSummaryLogical }} 字
            </span>
          </div>

          <CommunityEmojiEditor
            v-model="draft.meta.summary"
            :compact="true"
            :allow-images="false"
            :disabled="submitting"
            :min-height="54"
            :max-height="112"
            :max-length="maxSummaryRaw"
            :max-emojis="maxSummaryEmojis"
            :invalid="summaryOver"
            placeholder="展示在市场卡片中的简短摘要…"
            aria-label="卡片简介"
            emoji-placement="top-start"
          />

          <div v-if="summaryErrorMessage" class="field-audit-line is-error" role="alert">
            <AlertCircle :size="12.5" aria-hidden="true" />
            <span>{{ summaryErrorMessage }}</span>
          </div>
        </section>

        <section
          v-if="currentType !== 'mod' && (matchingResourceCategories.length > 0 || categoryErrorMessage)"
          ref="categorySectionRef"
          class="inspector-section"
          :class="{'is-anchor-pulse': pulsedAnchorKey === 'category'}"
          aria-label="细分分类"
        >
          <div class="section-head">
            <h3>细分分类</h3>
            <span class="section-hint" :class="{'is-over': Boolean(categoryErrorMessage)}">选填</span>
          </div>
          <div v-if="matchingResourceCategories.length > 0 && matchingResourceCategories.length <= 8" class="chip-grid">
            <button
              v-for="cat in matchingResourceCategories"
              :key="cat.value"
              type="button"
              class="select-chip"
              :class="{'is-active': draft.meta.categoryId === cat.value}"
              :disabled="submitting"
              @click="toggleResourceCategory(cat.value)"
            >
              <Check v-if="draft.meta.categoryId === cat.value" :size="11" :stroke-width="2.4" />
              <span>{{ cat.label }}</span>
            </button>
          </div>
          <n-select
            v-else-if="matchingResourceCategories.length > 8"
            :value="draft.meta.categoryId || null"
            size="small"
            clearable
            :disabled="submitting"
            :options="matchingResourceCategories as Array<{label: string; value: number}>"
            placeholder="选择细分分类"
            @update:value="draft.meta.categoryId = $event || 0"
          />
          <div v-if="categoryErrorMessage" class="field-audit-line is-error" role="alert">
            <AlertCircle :size="12.5" aria-hidden="true" />
            <span>{{ categoryErrorMessage }}</span>
          </div>
        </section>

        <section
          ref="tagsSectionRef"
          class="inspector-section"
          :class="{'is-anchor-pulse': pulsedAnchorKey === 'tags'}"
          aria-label="自定义标签"
        >
          <div class="section-head">
            <h3>自定义标签</h3>
            <span class="section-hint type-mono" :class="{'is-over': Boolean(tagsErrorMessage)}">{{ draft.meta.tags.length }}/5</span>
          </div>
          <div
            class="inline-tag-box"
            :class="{'is-disabled': submitting, 'is-error': Boolean(tagsErrorMessage)}"
            @click="focusTagInput"
          >
            <span v-for="tag in draft.meta.tags" :key="tag" class="tag-pill">
              <span class="tag-pill__text">#{{ tag }}</span>
              <button
                type="button"
                aria-label="移除标签"
                :disabled="submitting"
                @click.stop="removeTag(tag)"
              >
                <X :size="10.5" />
              </button>
            </span>
            <input
              v-if="draft.meta.tags.length < 5"
              ref="tagInputRef"
              v-model="tagInput"
              type="text"
              class="inline-tag-input"
              maxlength="24"
              :disabled="submitting"
              :placeholder="draft.meta.tags.length ? '继续输入…' : '输入后回车添加'"
              @keydown="handleTagKeydown"
              @blur="commitTagInput"
            />
          </div>
          <div v-if="tagsErrorMessage" class="field-audit-line is-error" role="alert">
            <AlertCircle :size="12.5" aria-hidden="true" />
            <span>{{ tagsErrorMessage }}</span>
          </div>
        </section>

        <section
          v-if="!isNewVersionMode"
          ref="detailsChangelogRef"
          class="inspector-section"
          :class="{'is-anchor-pulse': pulsedAnchorKey === 'changelog'}"
          aria-label="版本说明"
        >
          <div class="section-head">
            <h3>{{ isEditMode ? '版本更新说明' : '版本说明' }}</h3>
            <span class="section-hint type-mono" :class="{'is-over': changelogOver}">
              {{ changelogMetrics.logicalLength }}/{{ maxChangelogLogical }} 字
            </span>
          </div>

          <CommunityEmojiEditor
            v-model="draft.meta.changelog"
            :compact="true"
            :allow-images="false"
            :disabled="submitting"
            :min-height="64"
            :max-height="150"
            :max-length="maxChangelogRaw"
            :max-emojis="maxChangelogEmojis"
            :invalid="changelogOver"
            placeholder="记录本次版本亮点与改动（选填）…"
            aria-label="更新日志"
            emoji-placement="top-start"
          />

          <div v-if="changelogErrorMessage" class="field-audit-line is-error" role="alert">
            <AlertCircle :size="12.5" aria-hidden="true" />
            <span>{{ changelogErrorMessage }}</span>
          </div>
        </section>

        <section
          ref="quotaSectionRef"
          class="inspector-section"
          :class="{'is-anchor-pulse': pulsedAnchorKey === 'quota'}"
          aria-label="配额与审核"
        >
          <div v-if="overview" class="quota-block">
            <div class="section-head">
              <h3>托管配额</h3>
              <span class="section-hint type-mono" :class="{'is-over': Boolean(quotaErrorMessage)}">
                {{ formatFileSize(usedBytes) }} / {{ formatFileSize(quotaBytes) }}
              </span>
            </div>
            <div class="quota-bar">
              <div
                class="quota-bar__fill"
                :class="{'is-high': quotaPercent >= 85 && !quotaErrorMessage, 'is-over': Boolean(quotaErrorMessage)}"
                :style="{width: `${quotaErrorMessage ? 100 : quotaPercent}%`}"
              />
            </div>
            <div v-if="quotaErrorMessage" class="field-audit-line is-error" role="alert">
              <AlertCircle :size="12.5" aria-hidden="true" />
              <span>{{ quotaErrorMessage }}</span>
            </div>
          </div>

          <div class="review-footnote">
            <ShieldCheck :size="13.5" :stroke-width="1.85" aria-hidden="true" />
            <span>
              {{
                limits?.reviewBeforePublish === false
                  ? '提交后将校验文件安全与 SHA-256 摘要，校验通过即刻上架。'
                  : '提交后将执行内容与封面审核，低风险自动上架，中风险转人工复核。'
              }}
            </span>
          </div>
        </section>
      </div>

      <!-- 底部固定发布检查折叠条（与检查项共用同一套平铺行样式，收拢自检、提示、警告与审核回复） -->
      <footer class="inspector-check-footer" data-tour="studio-resource-check-footer">
        <div
          class="check-tray-collapse"
          :class="{'is-open': checklistExpanded}"
          :aria-hidden="!checklistExpanded"
        >
          <div class="check-tray-inner">
            <div class="check-tray">
              <StudioCheckAlertRows
                :show-revision-notice="showInspectorRevisionNotice"
                :revision-feedback="revisionFeedback"
                :fallback-revision-reason="editingResource?.reviewReason"
                :moderation-feedback="moderationFeedback"
                :show-live-precheck="showLivePrecheckHint"
                :live-precheck="livePrecheck"
                :needs-reattach="needsReattach"
                :restore-hint="restoreHint"
                :missing-attachments="missingAttachments"
                @dismiss-revision="emit('dismiss-review-notice')"
                @select-file="emit('select-file')"
                @pick-cover="emit('pick-cover')"
                @open-image-modal="emit('open-image-modal')"
              />

              <ul class="check-tray-list">
                <li v-for="item in checks" :key="item.key">
                  <button
                    type="button"
                    class="check-tray-row is-clickable"
                    :class="`is-${item.status}`"
                    :tabindex="checklistExpanded ? 0 : -1"
                    @click="handleCheckClick(item)"
                  >
                    <CheckCircle2 v-if="item.status === 'ok'" :size="13.5" class="check-icon" aria-hidden="true" />
                    <AlertCircle v-else-if="item.status === 'error'" :size="13.5" class="check-icon" aria-hidden="true" />
                    <Circle v-else :size="13.5" class="check-icon" aria-hidden="true" />
                    <div class="check-copy">
                      <span class="check-label">{{ item.label }}</span>
                      <span class="check-detail" :title="item.detail">{{ item.detail }}</span>
                    </div>
                  </button>
                </li>
              </ul>
            </div>
          </div>
        </div>

        <button
          type="button"
          class="check-footer-trigger"
          :aria-expanded="checklistExpanded"
          @click="checklistExpanded = !checklistExpanded"
        >
          <span class="check-footer-left" :class="`is-${footerTone}`">
            <CheckCircle2 v-if="footerTone === 'ok'" :size="14" aria-hidden="true" />
            <AlertCircle v-else-if="footerTone === 'error'" :size="14" aria-hidden="true" />
            <AlertTriangle v-else-if="footerTone === 'warn'" :size="14" aria-hidden="true" />
            <Circle v-else :size="14" aria-hidden="true" />
            <span>发布检查</span>
            <span
              v-if="checkTrayAlertsCount > 0"
              class="check-footer-alert-note"
              :class="hasBlockingTrayAlert ? 'is-error' : 'is-warn'"
            >
              · {{ checkTrayAlertsCount }} 条提醒
            </span>
          </span>
          <span class="check-footer-right type-mono">
            <span>{{ passedCount }}/{{ checks.length }}</span>
            <ChevronUp
              :size="14"
              class="check-footer-arrow"
              :class="{'is-open': checklistExpanded}"
              aria-hidden="true"
            />
          </span>
        </button>
      </footer>
    </div>
  </aside>
</template>

<style scoped lang="scss">
@use "../../../styles/studio-inspector" as inspector;

@include inspector.studio-inspector-base;

.type-grid {
  display: grid;
  grid-template-columns: repeat(5, minmax(0, 1fr));
  gap: 5px;
}

.type-tile {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 4px;
  padding: 7px 4px;
  border: 1px solid var(--ds-border-default);
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-secondary);
  font: inherit;
  font-size: 11.5px;
  cursor: pointer;
  transition: border-color 140ms ease, background-color 140ms ease, color 140ms ease;

  &:hover:not(:disabled) {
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

  &:disabled {
    cursor: not-allowed;
    opacity: 0.65;
  }
}

// =============== 编辑态锁态类型行（严格对齐 16px 左右留白） ===============
.inspector-section.is-locked-type {
  padding: 11px 16px;
}

.section-hint.is-brand {
  color: var(--ds-brand);
  font-weight: 600;
}

.locked-type-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.locked-type-label {
  font-size: 12.5px;
  font-weight: 600;
  color: var(--ds-text-primary);
}

.locked-type-value {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font-size: 12px;
  font-weight: 600;
  color: var(--ds-text-primary);
}

.locked-type-tag {
  font-style: normal;
  font-size: 11px;
  font-weight: 400;
  color: var(--ds-text-muted);
  margin-left: 2px;
}

.current-archive-strip {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
  padding: 7px 9px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 4px;
  background: var(--ds-bg-panel-elevated);
}

.current-archive-card {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding: 9px 10px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 4px;
  background: var(--ds-bg-panel-elevated);
}

.current-archive-icon {
  color: var(--ds-text-muted);
  flex-shrink: 0;
}

.current-archive-name {
  flex: 1;
  min-width: 0;
  font-size: 12px;
  font-weight: 600;
  color: var(--ds-text-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.current-archive-meta {
  flex-shrink: 0;
  font-size: 11px;
  color: var(--ds-text-muted);
  white-space: nowrap;
}

.current-archive-hint {
  margin: 0;
  font-size: 11.5px;
  line-height: 1.5;
  color: var(--ds-text-muted);
}

.inline-switch-link {
  display: inline;
  padding: 0;
  border: none;
  background: transparent;
  color: var(--ds-brand);
  font: inherit;
  font-weight: 600;
  cursor: pointer;

  &:hover:not(:disabled) {
    text-decoration: underline;
  }

  &:disabled {
    opacity: 0.5;
    cursor: not-allowed;
  }
}

// =============== 实时客户端审验反馈（字段下方即时提示 + 一键操作） ===============
.field-audit-box {
  display: flex;
  flex-direction: column;
  gap: 5px;
  padding: 6px 8px;
  border: 1px solid var(--ds-error-border);
  border-radius: 4px;
  background: var(--ds-error-bg);
  font-size: 11.5px;
  line-height: 1.42;
  color: var(--ds-error);
}

.field-audit-row {
  display: flex;
  align-items: flex-start;
  gap: 6px;

  .audit-icon {
    flex-shrink: 0;
    margin-top: 2px;
  }
}

.field-audit-actions {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
  padding-left: 19px;
}

.audit-quick-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  height: 24px;
  padding: 0 9px;
  border: 1px solid var(--ds-border-default);
  border-radius: 4px;
  background: var(--ds-bg-panel-elevated);
  color: var(--ds-text-primary);
  font: inherit;
  font-size: 11.5px;
  font-weight: 600;
  cursor: pointer;
  white-space: nowrap;
  transition: border-color 140ms ease, background-color 140ms ease, color 140ms ease;

  &:hover:not(:disabled) {
    border-color: var(--ds-border-strong);
    background: var(--ds-hover-bg);
  }

  &.is-brand {
    border-color: color-mix(in srgb, var(--ds-brand) 48%, var(--ds-border-default));
    background: var(--ds-active-bg);
    color: var(--ds-brand);

    &:hover:not(:disabled) {
      border-color: var(--ds-brand);
    }
  }

  &:disabled {
    opacity: 0.5;
    cursor: not-allowed;
  }
}

.field-audit-line {
  display: flex;
  align-items: flex-start;
  gap: 5px;
  font-size: 11.5px;
  line-height: 1.45;

  svg {
    flex-shrink: 0;
    margin-top: 2px;
  }

  &.is-error { color: var(--ds-error); }
  &.is-warn { color: var(--ds-warning); }
  &.is-ok { color: var(--ds-res-on); }
  &.is-muted { color: var(--ds-text-muted); }
}

.inspector-dropzone.is-required-empty {
  border-color: color-mix(in srgb, var(--ds-warning) 55%, var(--ds-border-default));
}

.selected-file-icon.is-error {
  color: var(--ds-error);
}

// =============== BepInEx 5 模组包上传前透视区（去套框平铺排版） ===============
.mod-inspect-error-copy {
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 0;

  strong {
    font-size: 11.5px;
    font-weight: 600;
    color: var(--ds-error);
  }

  small {
    font-size: 11px;
    line-height: 1.45;
    color: var(--ds-text-muted);
  }
}

.mod-inspect-panel {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding-top: 8px;
  border-top: 1px solid var(--ds-border-subtle);
}

.mod-inspect-head {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 8px;
}

.mod-inspect-shape {
  font-size: 11.5px;
  font-weight: 600;
  color: var(--ds-text-primary);

  &.is-multi {
    color: var(--ds-brand);
  }
}

.mod-inspect-dll {
  font-size: 11px;
  color: var(--ds-text-muted);
  white-space: nowrap;
}

.mod-inspect-spec {
  font-size: 11px;
  line-height: 1.45;
  color: var(--ds-text-secondary);
  word-break: break-word;
}

.mod-inspect-meta-note {
  font-size: 11px;
  line-height: 1.45;
  color: var(--ds-text-muted);
}

.mod-inspect-deps {
  display: flex;
  flex-direction: column;
  gap: 0;
  padding-top: 6px;
  border-top: 1px solid var(--ds-border-subtle);
}

.mod-inspect-subhead {
  margin-bottom: 4px;
  font-size: 11px;
  font-weight: 600;
  color: var(--ds-text-secondary);
}

.mod-inspect-dep-line {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 8px;
  min-width: 0;
  padding: 4px 0;

  & + & {
    border-top: 1px solid color-mix(in srgb, var(--ds-border-subtle) 65%, transparent);
  }
}

.mod-inspect-dep-role {
  flex-shrink: 0;
  color: var(--ds-text-muted);
  font-size: 10.5px;
  white-space: nowrap;
}

.mod-inspect-dep-code {
  min-width: 0;
  flex: 1;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 11px;
  color: var(--ds-text-primary);
}

.mod-inspect-preview {
  padding-top: 6px;
  border-top: 1px solid var(--ds-border-subtle);
}

.mod-inspect-toggle {
  display: flex;
  align-items: center;
  justify-content: space-between;
  width: 100%;
  padding: 2px 0;
  border: none;
  background: transparent;
  color: var(--ds-text-secondary);
  font: inherit;
  font-size: 11px;
  font-weight: 500;
  cursor: pointer;
  transition: color 140ms ease;

  &:hover {
    color: var(--ds-text-primary);
  }
}

.mod-inspect-chevron {
  flex-shrink: 0;
  transition: transform 150ms ease;

  &.is-open {
    transform: rotate(180deg);
  }
}

.mod-preview-list {
  margin: 6px 0 0;
  padding: 4px 0 0;
  list-style: none;
  max-height: 152px;
  overflow-y: auto;
  border-top: 1px solid var(--ds-border-subtle);
  display: flex;
  flex-direction: column;
}

.mod-preview-item {
  display: flex;
  flex-direction: column;
  gap: 1px;
  min-width: 0;
  padding: 4px 0;

  & + & {
    border-top: 1px solid color-mix(in srgb, var(--ds-border-subtle) 60%, transparent);
  }
}

.mod-preview-top {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 8px;
  min-width: 0;
}

.mod-preview-dst {
  min-width: 0;
  flex: 1;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 10.5px;
  line-height: 1.4;
  color: var(--ds-text-primary);
}

.mod-preview-src {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 10px;
  line-height: 1.35;
  color: var(--ds-text-muted);
}

.mod-preview-flag {
  flex-shrink: 0;
  color: var(--ds-warning);
  font-size: 10px;
  line-height: 1.3;
  white-space: nowrap;
}

// =============== 紧凑单行发布检查托盘（展开时不遮挡上方交付与版本审验区） ===============
.check-tray {
  padding: 5px 8px;
}

.check-tray-list {
  gap: 2px;
}

.check-tray-row {
  align-items: center;
  padding: 4px 6px;
  border-radius: 5px;
}

.check-copy {
  flex-direction: row;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  min-width: 0;
}

.check-label {
  flex-shrink: 0;
  font-size: 11.5px;
}

.check-detail {
  text-align: right;
  font-size: 11px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.inline-mode-pills {
  display: inline-flex;
  padding: 2px;
  gap: 2px;
  border-radius: 4px;
  background: var(--ds-hover-bg);
}

.mode-pill {
  height: 20px;
  padding: 0 7px;
  border: none;
  border-radius: 3px;
  background: transparent;
  color: var(--ds-text-muted);
  font: inherit;
  font-size: 11px;
  cursor: pointer;

  &.is-active {
    background: var(--ds-bg-panel-elevated);
    color: var(--ds-text-primary);
    font-weight: 600;
  }
}

.inspector-library-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 6px;
  width: 100%;
  height: 30px;
  padding: 0 10px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 4px;
  background: var(--ds-bg-panel-elevated);
  color: var(--ds-text-secondary);
  font: inherit;
  font-size: 12px;
  font-weight: 500;
  cursor: pointer;
  transition: border-color 140ms ease, background-color 140ms ease, color 140ms ease;

  &:hover:not(:disabled) {
    border-color: var(--ds-border-default);
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }

  &:disabled {
    opacity: 0.45;
    cursor: not-allowed;
  }
}

.selected-file-body {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 9px 10px;
}

.selected-file-icon {
  color: var(--ds-text-secondary);
  flex-shrink: 0;
}

.selected-file-copy {
  display: flex;
  flex: 1;
  min-width: 0;
  flex-direction: column;
  gap: 2px;

  strong {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: 12px;
    font-weight: 600;
    color: var(--ds-text-primary);
  }

  span {
    font-size: 11px;
    color: var(--ds-text-muted);
  }
}

.two-col-fields {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 8px;
}

.inspector-field {
  display: flex;
  flex-direction: column;
  gap: 5px;
}

.mini-label {
  font-size: 11.5px;
  font-weight: 500;
  color: var(--ds-text-secondary);
}

.field-caption {
  font-size: 11px;
  line-height: 1.5;
  color: var(--ds-text-muted);
}

.chip-grid {
  display: flex;
  flex-wrap: wrap;
  gap: 5px;
}

.select-chip {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 25px;
  padding: 0 8px;
  border: 1px solid var(--ds-border-default);
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-secondary);
  font: inherit;
  font-size: 11.5px;
  cursor: pointer;
  transition: border-color 140ms ease, background-color 140ms ease, color 140ms ease;

  &:hover:not(:disabled) {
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

  &:disabled {
    opacity: 0.45;
    cursor: not-allowed;
  }
}

.inline-tag-box {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 5px;
  min-height: 34px;
  padding: 5px 8px;
  border: 1px solid var(--ds-border-default);
  border-radius: 4px;
  background: var(--ds-bg-panel-elevated);
  cursor: text;
  transition: border-color 140ms ease;

  &:focus-within {
    border-color: var(--ds-brand);
  }

  &.is-error {
    border-color: var(--ds-error);
  }

  &.is-disabled {
    opacity: 0.55;
    cursor: not-allowed;
  }
}

.tag-pill {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  max-width: 100%;
  height: 22px;
  padding: 0 6px;
  border-radius: 3px;
  border: 1px solid var(--ds-border-subtle);
  background: var(--ds-hover-bg);
  color: var(--ds-text-primary);
  font-size: 11.5px;

  button {
    display: inline-flex;
    padding: 0;
    border: none;
    background: transparent;
    color: var(--ds-text-muted);
    cursor: pointer;
    &:hover { color: var(--ds-error); }
  }
}

.tag-pill__text {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.inline-tag-input {
  flex: 1;
  min-width: 84px;
  height: 22px;
  padding: 0;
  border: none;
  outline: none;
  background: transparent;
  color: var(--ds-text-primary);
  font: inherit;
  font-size: 12px;

  &::placeholder {
    color: var(--ds-text-disabled);
  }
}

.quota-block {
  display: flex;
  flex-direction: column;
  gap: 7px;
}

.quota-bar {
  height: 4px;
  border-radius: 2px;
  background: var(--ds-hover-bg);
  overflow: hidden;
}

.quota-bar__fill {
  height: 100%;
  border-radius: 2px;
  background: var(--ds-brand);

  &.is-high {
    background: var(--ds-warning);
  }

  &.is-over {
    background: var(--ds-error);
  }
}

.review-footnote {
  display: flex;
  align-items: flex-start;
  gap: 6px;
  color: var(--ds-text-muted);
  font-size: 11px;
  line-height: 1.55;

  svg {
    margin-top: 2px;
    color: var(--ds-text-secondary);
    flex-shrink: 0;
  }
}

.is-over {
  color: var(--ds-error);
  font-weight: 600;
}
</style>

<script setup lang="ts">
import {
  AlertCircle,
  Camera,
  Check,
  CheckCircle2,
  ChevronDown,
  ChevronUp,
  ChevronsRight,
  Circle,
  FileCode2,
  FolderOpen,
  HardDrive,
  ImagePlus,
  RotateCcw,
  ShieldCheck,
  Trash2,
  Upload,
  X,
} from '@lucide/vue'
import {useMessage} from 'naive-ui'
import {computed, nextTick, onBeforeUnmount, onDeactivated, ref, watch} from 'vue'
import type {environment} from '../../../../wailsjs/go/models'
import type {EnvironmentTabId} from '../../../composables/dysonSphere/useEnvironmentState'
import {claimDomFileDrop, hasDraggedFiles} from '../../../services/wails-file-drop'
import type {
  MarketAttachmentHints,
  MarketCategory,
  MarketDraft,
  MarketDraftSummary,
  MarketLimits,
  ResourceDetail,
  ResourceSummary,
  ResourceType,
} from '../../../types/market'
import {formatFileSize} from '../../../utils/format'
import CommunityEmojiEditor from '../../common/community-emoji-editor.vue'
import ResourceTabIcon from '../../dysonSphere/environment/resource-tab-icon.vue'
import MarketCover from '../../dysonSphere/market/market-cover.vue'
import {
  formatMarketDate,
  RESOURCE_TYPES,
  resourceTypeMeta,
} from '../../dysonSphere/market/market-helpers'
import type {DocPublishCheckItem} from '../../forum/forum-editor-types'

// =============== 创作台「5 类资源」右侧设置检查器 ===============
// 说明：与帖子发布检查器共用同一套骨架（300px 宽度、42px 嵌入式两段分段器、统一拖放槽与底部折叠发布检查条），
//       将资源设置按「发布 / 详情」两段平铺拆分，避免冗长单列堆叠与装饰性噪音。
// 交互：「发布」承载类型、文件、封面与版本；「详情」承载简介、分类、标签、版本说明与配额；底部发布检查支持点击定位字段。
// 边界：不持有业务持久化或提交逻辑；草稿恢复、待重选附件与审核驳回提醒收拢在检查器内，绝不挤压正文画布。

export type ResourceInspectorTab = 'publish' | 'details'
export type ResourceFieldTarget = 'title' | 'file' | 'version' | 'desc' | 'summary' | 'changelog' | 'cover'
export type ResourceEditMode = 'meta' | 'newVersion'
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
  readonly editReleaseMode: ResourceEditMode
  readonly isNewVersionMode: boolean
  readonly isMetaOnlyEdit: boolean
  readonly suggestedVersionLabel: string
  readonly isVersionDuplicate: boolean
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
  readonly hasExistingCover: boolean
  readonly canRestoreCover: boolean
  readonly maxFileBytes: number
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
  readonly showSavedDraftBanner: boolean
  readonly savedDraftSummary: MarketDraftSummary | null
  readonly needsReattach: boolean
  readonly restoreHint: string
  readonly missingAttachments: MarketAttachmentHints | null
  readonly reviewNoticeDismissed: boolean
  readonly getCoverUrl: (item: ResourceSummary) => Promise<string>
}>()

const emit = defineEmits<{
  (event: 'close'): void
  (event: 'select-type', kind: ResourceType): void
  (event: 'update:editReleaseMode', mode: ResourceEditMode): void
  (event: 'apply-suggested-version'): void
  (event: 'select-file'): void
  (event: 'drop-file', path: string): void
  (event: 'clear-file'): void
  (event: 'open-library'): void
  (event: 'pick-cover'): void
  (event: 'drop-cover-file', file: File): void
  (event: 'restore-cover'): void
  (event: 'remove-cover'): void
  (event: 'toggle-mod-category', id: number): void
  (event: 'restore-draft'): void
  (event: 'discard-draft'): void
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

// =============== 分段状态与交互引用 ===============
const activeTab = ref<ResourceInspectorTab>('publish')
const checklistExpanded = ref(false)
const modPreviewExpanded = ref(false)
const fileDragOver = ref(false)
const coverDragOver = ref(false)
const tagInput = ref('')

const scrollRef = ref<HTMLElement | null>(null)
const fileSectionRef = ref<HTMLElement | null>(null)
const versionSectionRef = ref<HTMLElement | null>(null)
const publishChangelogRef = ref<HTMLElement | null>(null)
const detailsChangelogRef = ref<HTMLElement | null>(null)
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
  Boolean(props.draft.file && !props.draft.file.directory && props.draft.file.size > props.maxFileBytes)
))

const fileCardHasError = computed(() => (
  selectedFileOversized.value
  || (props.isNewVersionMode && props.contentHashStatus === 'duplicate')
  || (currentType.value === 'mod' && !props.isMetaOnlyEdit && Boolean(props.modInspectionError))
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

const canToggleInlineSource = computed(() => (
  typeMeta.value.supportsInlineCode && (!props.isEditMode || props.isNewVersionMode || !props.isReleasedEdit)
))

const isNewVersionMissingContent = computed(() => {
  if (!props.isNewVersionMode) return false
  if (props.draft.meta.source === 'inline' && typeMeta.value.supportsInlineCode) {
    return !props.draft.meta.blueprintCode.trim()
  }
  return !props.draft.file
})

const versionInputError = computed(() => (
  props.isVersionDuplicate || (props.isNewVersionMode && !props.draft.meta.versionLabel.trim())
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

const hasActiveCover = computed(() => Boolean(props.coverPreviewUrl || props.draft.cover || props.hasExistingCover))

const summaryOver = computed(() => (
  props.summaryMetrics.logicalLength > props.maxSummaryLogical
  || props.summaryMetrics.rawLength > props.maxSummaryRaw
  || props.summaryMetrics.emojiCount > props.maxSummaryEmojis
))

const changelogOver = computed(() => (
  props.changelogMetrics.logicalLength > props.maxChangelogLogical
  || props.changelogMetrics.rawLength > props.maxChangelogRaw
  || props.changelogMetrics.emojiCount > props.maxChangelogEmojis
))

const publishTabHasError = computed(() => {
  const keys = props.isNewVersionMode ? ['file', 'version', 'changelog'] : ['file', 'version']
  return props.checks.some((item) => keys.includes(item.key) && item.status === 'error')
})
const detailsTabHasError = computed(() => (
  summaryOver.value || (!props.isNewVersionMode && changelogOver.value)
))

const quotaBytes = computed(() => props.overview?.quotaBytes || props.limits?.quotaBytes || 0)
const usedBytes = computed(() => props.overview?.usedBytes || 0)
const quotaPercent = computed(() => {
  if (quotaBytes.value <= 0) return 0
  return Math.min(100, Math.round((usedBytes.value / quotaBytes.value) * 100))
})

const passedCount = computed(() => props.checks.filter((item) => item.status === 'ok').length)
const hasErrorCheck = computed(() => props.checks.some((item) => item.status === 'error'))
const footerTone = computed<'ok' | 'pending' | 'error'>(() => {
  if (hasErrorCheck.value) return 'error'
  return passedCount.value === props.checks.length ? 'ok' : 'pending'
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

function onCoverDragOver(event: DragEvent): void {
  if (!hasDraggedFiles(event)) return
  const disabled = props.submitting || props.coverBusy
  coverDragOver.value = !disabled
  if (event.dataTransfer) {
    event.dataTransfer.dropEffect = disabled ? 'none' : 'copy'
  }
}

function onCoverDragLeave(event: DragEvent): void {
  const current = event.currentTarget as HTMLElement | null
  const related = event.relatedTarget as Node | null
  if (!related || (current && !current.contains(related))) {
    coverDragOver.value = false
  }
}

function onCoverDrop(event: DragEvent): void {
  coverDragOver.value = false
  if (props.submitting || props.coverBusy) return
  const file = event.dataTransfer?.files?.[0]
  if (file) emit('drop-cover-file', file)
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
  if (target === 'summary') {
    activeTab.value = 'details'
  } else if (target === 'changelog') {
    activeTab.value = props.isNewVersionMode ? 'publish' : 'details'
  } else {
    activeTab.value = 'publish'
  }
  await nextTick()
  if (target === 'file' && fileSectionRef.value) {
    fileSectionRef.value.scrollIntoView({behavior: 'smooth', block: 'center'})
    fileSectionRef.value.querySelector<HTMLTextAreaElement>('textarea')?.focus()
  } else if (target === 'version' && versionSectionRef.value) {
    versionSectionRef.value.scrollIntoView({behavior: 'smooth', block: 'center'})
    versionSectionRef.value.querySelector<HTMLInputElement>('input')?.focus()
  } else if (target === 'changelog') {
    const section = props.isNewVersionMode ? publishChangelogRef.value : detailsChangelogRef.value
    if (section) {
      section.scrollIntoView({behavior: 'smooth', block: 'center'})
      section.querySelector<HTMLElement>('[contenteditable="true"], textarea')?.focus()
    }
  } else if (scrollRef.value) {
    scrollRef.value.scrollTo({top: 0, behavior: 'smooth'})
  }
}

function handleCheckClick(item: DocPublishCheckItem): void {
  void focusField(item.key as ResourceFieldTarget)
}

// =============== 失活与卸载清理 ===============
function resetTransient(): void {
  fileDragOver.value = false
  coverDragOver.value = false
  cancelFileDropClaim?.()
  cancelFileDropClaim = null
}

onDeactivated(resetTransient)
onBeforeUnmount(resetTransient)

defineExpose({
  focusField,
  flushPendingTag: commitTagInput,
})
</script>

<template>
  <!-- ~ 右侧资源设置检查器 -->
  <!-- * 说明：与帖子检查器完全对齐的 300px 侧栏，顶部单层分段器切换「发布 / 详情」，底部常驻可折叠发布检查 -->
  <!-- * 交互：支持资源文件与封面拖放、本机资源库挑选、内联标签回车输入与检查项点击定位 -->
  <!-- * 依赖：依赖 _studio-inspector.scss、MarketDraft、MarketCover 与 publishChecks -->
  <!-- * 边界：所有草稿恢复、附件重选与审核驳回提示均收拢在检查器内，不挤压正文画布 -->
  <aside
    class="studio-inspector-rail"
    :class="{'is-overlay': isOverlay}"
    aria-label="资源设置面板"
  >
    <header class="inspector-head">
      <div class="inspector-tabs" role="tablist" aria-label="资源设置视图">
        <button
          type="button"
          role="tab"
          class="inspector-tab"
          :class="{'is-active': activeTab === 'publish'}"
          :aria-selected="activeTab === 'publish'"
          @click="activeTab = 'publish'"
        >
          <span>发布</span>
          <i v-if="publishTabHasError" class="inspector-tab-error-dot" aria-hidden="true" />
        </button>

        <button
          type="button"
          role="tab"
          class="inspector-tab"
          :class="{'is-active': activeTab === 'details'}"
          :aria-selected="activeTab === 'details'"
          @click="activeTab = 'details'"
        >
          <span>详情</span>
          <i v-if="detailsTabHasError" class="inspector-tab-error-dot" aria-hidden="true" />
        </button>
      </div>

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
      <!-- 检查器内收拢的上下文提示 -->
      <Transition name="inspector-notice-fade">
        <div
          v-if="
            (isEditMode && editingResource?.state === 'rejected' && !reviewNoticeDismissed)
              || (showSavedDraftBanner && savedDraftSummary)
              || needsReattach
          "
          class="inspector-notices"
        >
        <div
          v-if="isEditMode && editingResource?.state === 'rejected' && !reviewNoticeDismissed"
          class="inspector-notice is-error"
          role="status"
        >
          <div class="notice-head">
            <AlertCircle :size="13.5" class="notice-icon" aria-hidden="true" />
            <strong>上次审核未通过</strong>
            <button
              type="button"
              class="notice-close"
              aria-label="收起提示"
              @click="emit('dismiss-review-notice')"
            >
              <X :size="12.5" />
            </button>
          </div>
          <p>{{ editingResource.reviewReason || '请根据审核提示修改后重新提交。' }}</p>
        </div>

        <div
          v-if="showSavedDraftBanner && savedDraftSummary"
          class="inspector-notice is-brand"
          role="status"
        >
          <div class="notice-head">
            <RotateCcw :size="13" class="notice-icon" aria-hidden="true" />
            <strong>发现未提交草稿</strong>
          </div>
          <p>
            「{{ savedDraftSummary.title || '无标题资源' }}」· {{ formatMarketDate(savedDraftSummary.savedAt) }}
          </p>
          <div class="notice-actions">
            <n-button size="tiny" type="primary" secondary @click="emit('restore-draft')">恢复草稿</n-button>
            <n-button size="tiny" quaternary @click="emit('discard-draft')">放弃</n-button>
          </div>
        </div>

        <div
          v-if="needsReattach"
          class="inspector-notice is-warn"
          role="status"
        >
          <div class="notice-head">
            <AlertCircle :size="13.5" class="notice-icon" aria-hidden="true" />
            <strong>请重新附加本机文件</strong>
          </div>
          <p>{{ restoreHint || '草稿正文已恢复，需重新选择本地文件与图片。' }}</p>
          <div class="notice-actions">
            <n-button v-if="missingAttachments?.fileName" size="tiny" secondary @click="emit('select-file')">重选文件</n-button>
            <n-button v-if="missingAttachments?.coverName" size="tiny" secondary @click="emit('pick-cover')">重选封面</n-button>
            <n-button v-if="missingAttachments?.images?.length" size="tiny" secondary @click="emit('open-image-modal')">重新插图</n-button>
          </div>
        </div>
        </div>
      </Transition>

      <!-- ==================== 分段一：发布（必选交付项） ==================== -->
      <Transition name="inspector-pane">
        <div v-show="activeTab === 'publish'" :class="{'is-compact-release': isNewVersionMode}" role="tabpanel">
        <!-- 资源类型：编辑态已锁定，收束为紧凑单行释放垂直空间；新建态展示完整 5 类宫格 -->
        <section class="inspector-section" :class="{'is-locked-type': isEditMode}" aria-label="资源类型">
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

        <!-- ~ 已上架资源编辑分流：仅修改说明 / 发布新版本 -->
        <!-- * 说明：紧接资源类型下方呈现 6px 原生二段切换，修改图文与发布新版本职责清晰分离 -->
        <!-- * 边界：仅已上架或已有多版本的资源展示；未过审首稿保持原编辑流不拦截 -->
        <section v-if="isReleasedEdit" class="inspector-section" aria-label="更新方式">
          <div class="section-head">
            <h3>更新方式</h3>
            <span v-if="editingResource?.versionLabel" class="section-hint type-mono">
              线上 {{ editingResource.versionLabel }}
            </span>
          </div>
          <div class="release-mode-switch" role="tablist" aria-label="选择更新方式">
            <button
              type="button"
              role="tab"
              class="release-mode-btn"
              :class="{'is-active': editReleaseMode === 'meta'}"
              :aria-selected="editReleaseMode === 'meta'"
              :disabled="submitting"
              @click="emit('update:editReleaseMode', 'meta')"
            >
              仅修改说明
            </button>
            <button
              type="button"
              role="tab"
              class="release-mode-btn is-release"
              :class="{'is-active': editReleaseMode === 'newVersion'}"
              :aria-selected="editReleaseMode === 'newVersion'"
              :disabled="submitting"
              @click="emit('update:editReleaseMode', 'newVersion')"
            >
              发布新版本
            </button>
          </div>
        </section>

        <section ref="fileSectionRef" class="inspector-section" aria-label="资源文件">
          <div class="section-head">
            <h3>{{ isMetaOnlyEdit ? '当前线上文件' : isNewVersionMode ? '新版本文件 *' : isEditMode ? '更新文件' : '资源文件' }}</h3>
            <div v-if="!isMetaOnlyEdit && canToggleInlineSource" class="inline-mode-pills">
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
            <span v-else-if="!isMetaOnlyEdit" class="section-hint type-mono">≤ {{ formatFileSize(maxFileBytes) }}</span>
            <span v-else class="section-hint">保持不变</span>
          </div>

          <!-- 仅修改说明态：简洁一行当前线上文件档案，隐藏上传区防误发新版 -->
          <template v-if="isMetaOnlyEdit">
            <div class="current-archive-card">
              <div class="current-archive-row">
                <FileCode2 :size="14" :stroke-width="1.85" class="current-archive-icon" aria-hidden="true" />
                <span class="current-archive-name" :title="currentArchiveLabel">{{ currentArchiveLabel }}</span>
                <span v-if="currentArchiveMeta" class="current-archive-meta type-mono">{{ currentArchiveMeta }}</span>
              </div>
              <p class="current-archive-hint">
                本次仅修改图文与展示信息，保留现有文件；如需发版请切换至
                <button
                  type="button"
                  class="inline-switch-link"
                  :disabled="submitting"
                  @click="emit('update:editReleaseMode', 'newVersion')"
                >
                  发布新版本
                </button>
                。
              </p>
            </div>
          </template>

          <template v-else-if="draft.meta.source === 'inline' && typeMeta.supportsInlineCode">
            <n-input
              v-model:value="draft.meta.blueprintCode"
              class="type-mono"
              type="textarea"
              size="small"
              :status="isNewVersionMode && contentHashStatus === 'duplicate' ? 'error' : undefined"
              :disabled="submitting"
              :autosize="{minRows: 3, maxRows: 6}"
              :placeholder="inlineSwitchLabels.placeholder"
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
                    <template v-else-if="selectedFileOversized"> · 超出上限</template>
                    <template v-else-if="currentType === 'mod' && modInspectionError"> · 校验未通过</template>
                    <template v-else-if="isNewVersionMode && contentHashStatus === 'duplicate'"> · SHA-256 重复</template>
                    <template v-else-if="isNewVersionMode && contentHashStatus === 'checking'"> · 校验中</template>
                    <template v-else-if="isNewVersionMode && contentHashStatus === 'unique'"> · 摘要通过</template>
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
                  class="mini-action-btn is-danger"
                  :disabled="submitting || fileBusy"
                  @click="emit('clear-file')"
                >
                  <Trash2 :size="12" />
                  <span>移除</span>
                </button>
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
                  <span>{{ fileBusy ? '正在读取文件…' : fileDragOver ? '松开以附加文件' : (isEditMode ? '点击或拖入新版本文件' : '点击或拖入资源文件') }}</span>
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
          <template v-if="currentType === 'mod' && !isMetaOnlyEdit && draft.file">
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
              <div v-if="modInspection.unwrappedDepth > 0" class="mod-inspect-meta-note">
                已自动剥离 {{ modInspection.unwrappedDepth }} 层外壳目录
              </div>
              <div v-if="orderedModBuckets.length > 0" class="mod-bucket-row">
                <span
                  v-for="entry in orderedModBuckets"
                  :key="entry.bucket"
                  class="mod-bucket-badge type-mono"
                  :class="`is-${entry.bucket}`"
                >
                  {{ entry.bucket }}<template v-if="entry.count > 0"> · {{ entry.count }}</template>
                </span>
              </div>
              <div v-if="modInspection.hasConfig" class="mod-inspect-config-note">
                含默认配置（config），不覆盖已有设置
              </div>
              <div v-if="modInspection.bepinexRequired || modDependencies.length > 0" class="mod-inspect-deps">
                <div class="mod-inspect-subhead">前置与框架要求</div>
                <div v-if="modInspection.bepinexRequired" class="mod-inspect-dep-line">
                  <span class="mod-inspect-dep-tag">框架</span>
                  <code class="mod-inspect-dep-code type-mono" :title="modInspection.bepinexRequired">
                    {{ modInspection.bepinexRequired }}
                  </code>
                </div>
                <div v-for="dep in modDependencies" :key="dep" class="mod-inspect-dep-line">
                  <span class="mod-inspect-dep-tag">前置</span>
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
                  <span>查看落位路径预览（{{ modPreviewEntries.length }} 条）</span>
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
                        不覆旧配置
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
                    ? '所填编码内容与当前版本完全一致，请更换新版本编码或切回「仅修改说明」'
                    : '所选文件内容与当前版本完全一致，请更换新版本文件或切回「仅修改说明」'
                }}
              </span>
            </div>
            <div class="field-audit-actions">
              <button
                type="button"
                class="audit-quick-btn"
                :disabled="submitting"
                @click="emit('update:editReleaseMode', 'meta')"
              >
                切回仅修改说明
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

        <!-- 版本信息（紧随文件下方，发新版时直出冲突防重与建议递增） -->
        <section ref="versionSectionRef" class="inspector-section" aria-label="版本信息">
          <div class="section-head">
            <h3>{{ isNewVersionMode ? '新版本与适配' : '版本' }}</h3>
            <span class="section-hint" :class="{'type-mono': isNewVersionMode && Boolean(editingResource?.versionLabel)}">
              {{
                isNewVersionMode
                  ? (editingResource?.versionLabel ? `当前 ${editingResource.versionLabel}` : '新版本号必填')
                  : isMetaOnlyEdit
                    ? '沿用当前版本'
                    : '版本号必填'
              }}
            </span>
          </div>
          <div class="two-col-fields">
            <div class="inspector-field">
              <label class="mini-label">
                {{ isNewVersionMode ? '新版本号 *' : isMetaOnlyEdit ? '版本号' : '版本号 *' }}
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
                :maxlength="40"
                :disabled="submitting"
                placeholder="0.10.31"
              />
            </div>
          </div>

          <div
            v-if="isVersionDuplicate"
            class="field-audit-box is-error"
            role="alert"
          >
            <div class="field-audit-row">
              <AlertCircle :size="13" class="audit-icon" aria-hidden="true" />
              <span>版本号与当前或历史版本重复</span>
            </div>
            <div v-if="suggestedVersionLabel" class="field-audit-actions">
              <button
                type="button"
                class="audit-quick-btn is-brand"
                :disabled="submitting"
                @click="emit('apply-suggested-version')"
              >
                使用建议版本 {{ suggestedVersionLabel }}
              </button>
            </div>
          </div>
          <div
            v-else-if="isNewVersionMode && !draft.meta.versionLabel.trim()"
            class="field-audit-box is-error"
            role="status"
          >
            <div class="field-audit-row">
              <AlertCircle :size="13" class="audit-icon" aria-hidden="true" />
              <span>发布新版本请填写新的版本号</span>
            </div>
            <div v-if="suggestedVersionLabel" class="field-audit-actions">
              <button
                type="button"
                class="audit-quick-btn is-brand"
                :disabled="submitting"
                @click="emit('apply-suggested-version')"
              >
                使用建议版本 {{ suggestedVersionLabel }}
              </button>
            </div>
          </div>
        </section>

        <!-- 发新版本模式：更新日志必填区前置至发布流，无需跨页切换 -->
        <section
          v-if="isNewVersionMode"
          ref="publishChangelogRef"
          class="inspector-section"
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

          <div v-if="changelogTooShort" class="field-audit-line is-error" role="alert">
            <AlertCircle :size="12.5" aria-hidden="true" />
            <span>发布新版本请填写更新日志（至少 2 个字）</span>
          </div>
          <div v-else-if="changelogOver" class="field-audit-line is-error" role="alert">
            <AlertCircle :size="12.5" aria-hidden="true" />
            <span>超出 {{ maxChangelogLogical }} 字或 {{ maxChangelogEmojis }} 个表情上限</span>
          </div>
        </section>

        <section class="inspector-section" aria-label="资源封面">
          <div class="section-head">
            <h3>封面图</h3>
            <span class="section-hint type-mono">16:9</span>
          </div>

          <Transition name="inspector-swap" mode="out-in">
            <div
              v-if="hasActiveCover"
              key="cover-preview"
              class="inspector-media-card"
              :class="{'is-over': coverDragOver}"
              @dragover.prevent.stop="onCoverDragOver"
              @dragleave="onCoverDragLeave"
              @drop.prevent.stop="onCoverDrop"
            >
            <div class="inspector-cover-stage">
              <img
                v-if="coverPreviewUrl"
                :src="coverPreviewUrl"
                alt="资源封面预览"
                class="inspector-cover-img"
                :draggable="false"
              />
              <MarketCover
                v-else-if="hasExistingCover && editingResource"
                :resource="editingResource"
                :get-cover-url="getCoverUrl"
                compact
              />
              <div v-else-if="draft.cover" class="inspector-cover-fallback">
                <ImagePlus :size="16" :stroke-width="1.7" />
                <span :title="draft.cover.name">{{ draft.cover.name }}</span>
              </div>
            </div>
            <div class="inspector-mini-bar">
              <button
                type="button"
                class="mini-action-btn"
                :disabled="submitting || coverBusy"
                @click="emit('pick-cover')"
              >
                <Camera :size="12" />
                <span>更换</span>
              </button>
              <button
                v-if="canRestoreCover"
                type="button"
                class="mini-action-btn"
                :disabled="submitting || coverBusy"
                @click="emit('restore-cover')"
              >
                <RotateCcw :size="12" />
                <span>恢复</span>
              </button>
              <button
                type="button"
                class="mini-action-btn is-danger"
                :disabled="submitting || coverBusy"
                @click="emit('remove-cover')"
              >
                <Trash2 :size="12" />
                <span>移除</span>
              </button>
            </div>
          </div>

            <div v-else key="cover-empty" class="upload-slot-stack">
            <button
              type="button"
              class="inspector-dropzone"
              :class="{'is-over': coverDragOver}"
              :disabled="submitting || coverBusy"
              @click="emit('pick-cover')"
              @dragover.prevent.stop="onCoverDragOver"
              @dragleave="onCoverDragLeave"
              @drop.prevent.stop="onCoverDrop"
            >
              <ImagePlus :size="18" :stroke-width="1.65" />
              <span>{{ coverBusy ? '正在处理封面…' : coverDragOver ? '松开以裁剪封面' : '点击或拖入封面图' }}</span>
              <small>自动裁剪为 960 × 540 横版</small>
            </button>

            <button
              v-if="canRestoreCover"
              type="button"
              class="restore-cover-link"
              :disabled="submitting || coverBusy"
              @click="emit('restore-cover')"
            >
              <RotateCcw :size="12" />
              <span>已标记移除，点此恢复原封面</span>
            </button>
          </div>
          </Transition>
        </section>
        </div>
      </Transition>

      <!-- ==================== 分段二：详情（选填展示与日志） ==================== -->
      <Transition name="inspector-pane">
        <div v-show="activeTab === 'details'" role="tabpanel">
        <section class="inspector-section" aria-label="卡片简介">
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
        </section>

        <section v-if="currentType === 'mod'" class="inspector-section" aria-label="模组分类">
          <div class="section-head">
            <h3>模组分类</h3>
            <span class="section-hint type-mono">{{ draft.meta.modCategoryIds.length }}/2</span>
          </div>
          <div class="chip-grid">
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
        </section>

        <section
          v-else-if="matchingResourceCategories.length > 0"
          class="inspector-section"
          aria-label="细分分类"
        >
          <div class="section-head">
            <h3>细分分类</h3>
            <span class="section-hint">选填</span>
          </div>
          <div v-if="matchingResourceCategories.length <= 8" class="chip-grid">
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
            v-else
            :value="draft.meta.categoryId || null"
            size="small"
            clearable
            :disabled="submitting"
            :options="matchingResourceCategories as Array<{label: string; value: number}>"
            placeholder="选择细分分类"
            @update:value="draft.meta.categoryId = $event || 0"
          />
        </section>

        <section class="inspector-section" aria-label="自定义标签">
          <div class="section-head">
            <h3>自定义标签</h3>
            <span class="section-hint type-mono">{{ draft.meta.tags.length }}/5</span>
          </div>
          <div
            class="inline-tag-box"
            :class="{'is-disabled': submitting}"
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
        </section>

        <section v-if="isNewVersionMode" class="inspector-section" aria-label="更新日志快捷提示">
          <div class="section-head">
            <h3>更新日志 *</h3>
            <span class="section-hint">已前置至「发布」</span>
          </div>
          <div class="current-archive-card">
            <p class="current-archive-hint">
              发布新版本时，更新日志已随新版本号一并前置在「发布」页填写。
              <button
                type="button"
                class="inline-switch-link"
                @click="void focusField('changelog')"
              >
                前往填写
              </button>
            </p>
          </div>
        </section>

        <section v-else ref="detailsChangelogRef" class="inspector-section" aria-label="版本说明">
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
        </section>

        <section class="inspector-section" aria-label="配额与审核">
          <div v-if="overview" class="quota-block">
            <div class="section-head">
              <h3>托管配额</h3>
              <span class="section-hint type-mono">
                {{ formatFileSize(usedBytes) }} / {{ formatFileSize(quotaBytes) }}
              </span>
            </div>
            <div class="quota-bar">
              <div
                class="quota-bar__fill"
                :class="{'is-high': quotaPercent >= 85}"
                :style="{width: `${quotaPercent}%`}"
              />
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
      </Transition>
    </div>

    <!-- 底部固定发布检查折叠条 -->
    <footer class="inspector-check-footer">
      <div
        class="check-tray-collapse"
        :class="{'is-open': checklistExpanded}"
        :aria-hidden="!checklistExpanded"
      >
        <div class="check-tray-inner">
          <div class="check-tray">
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
          <Circle v-else :size="14" aria-hidden="true" />
          <span>发布检查</span>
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

// =============== 编辑态紧凑锁态类型行 & 发新版紧凑节拍 ===============
.inspector-section.is-locked-type {
  padding: 9px 0;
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

.is-compact-release {
  .inspector-section {
    padding: 9px 0;
    gap: 6px;
  }

  .selected-file-body {
    padding: 7px 9px;
  }

  .inspector-mini-bar {
    padding: 3px 6px;
  }
}

// =============== 已上架资源编辑二段切换（6px 锐利工业风） ===============
.release-mode-switch {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 2px;
  padding: 2px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 6px;
  background: var(--ds-bg-shell);
}

.release-mode-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  height: 26px;
  padding: 0 8px;
  border: 1px solid transparent;
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-muted);
  font: inherit;
  font-size: 12px;
  font-weight: 500;
  cursor: pointer;
  white-space: nowrap;
  transition: background-color 140ms ease, color 140ms ease, border-color 140ms ease;

  &:hover:not(:disabled):not(.is-active) {
    color: var(--ds-text-primary);
  }

  &.is-active {
    border-color: var(--ds-border-default);
    background: var(--ds-bg-panel-elevated);
    color: var(--ds-text-primary);
    font-weight: 600;
  }

  &.is-release.is-active {
    border-color: color-mix(in srgb, var(--ds-brand) 42%, var(--ds-border-default));
    color: var(--ds-brand);
  }

  &:disabled {
    opacity: 0.5;
    cursor: not-allowed;
  }
}

.current-archive-card {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding: 9px 10px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 6px;
  background: var(--ds-bg-panel-elevated);
}

.current-archive-row {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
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
  border-radius: 6px;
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
  border-radius: 6px;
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

// =============== BepInEx 5 模组包上传前透视卡片（工业克制 6px / 4px 等宽微标） ===============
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
  gap: 7px;
  padding: 8px 9px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 6px;
  background: var(--ds-bg-panel-elevated);
}

.mod-inspect-head {
  display: flex;
  align-items: center;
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

.mod-inspect-meta-note {
  font-size: 11px;
  line-height: 1.4;
  color: var(--ds-text-muted);
}

.mod-bucket-row {
  display: flex;
  flex-wrap: wrap;
  gap: 4px;
}

.mod-bucket-badge {
  display: inline-flex;
  align-items: center;
  height: 20px;
  padding: 0 6px;
  border: 1px solid var(--ds-border-default);
  border-radius: 4px;
  background: var(--ds-bg-shell);
  color: var(--ds-text-secondary);
  font-size: 10.5px;
  line-height: 1;
  white-space: nowrap;

  &.is-plugins {
    border-color: color-mix(in srgb, var(--ds-brand) 36%, var(--ds-border-default));
    background: color-mix(in srgb, var(--ds-brand) 9%, transparent);
    color: var(--ds-brand);
  }

  &.is-patchers,
  &.is-monomod,
  &.is-core {
    border-color: color-mix(in srgb, var(--ds-info) 38%, var(--ds-border-default));
    background: color-mix(in srgb, var(--ds-info) 10%, transparent);
    color: var(--ds-info);
  }

  &.is-config {
    border-color: var(--ds-warning-border);
    background: var(--ds-warning-bg);
    color: var(--ds-warning);
  }
}

.mod-inspect-config-note {
  font-size: 11px;
  line-height: 1.45;
  color: var(--ds-text-muted);
}

.mod-inspect-deps {
  display: flex;
  flex-direction: column;
  gap: 4px;
  padding-top: 6px;
  border-top: 1px solid var(--ds-border-subtle);
}

.mod-inspect-subhead {
  font-size: 11px;
  font-weight: 600;
  color: var(--ds-text-secondary);
}

.mod-inspect-dep-line {
  display: flex;
  align-items: center;
  gap: 5px;
  min-width: 0;
}

.mod-inspect-dep-tag {
  flex-shrink: 0;
  padding: 1px 4px;
  border-radius: 3px;
  border: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-shell);
  color: var(--ds-text-muted);
  font-size: 10px;
  line-height: 1.3;
}

.mod-inspect-dep-code {
  min-width: 0;
  flex: 1;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 10.5px;
  color: var(--ds-text-secondary);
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
  padding: 5px 6px;
  list-style: none;
  max-height: 152px;
  overflow-y: auto;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 4px;
  background: var(--ds-bg-shell);
  display: flex;
  flex-direction: column;
  gap: 5px;
}

.mod-preview-item {
  display: flex;
  flex-direction: column;
  gap: 1px;
  min-width: 0;

  & + & {
    padding-top: 4px;
    border-top: 1px dashed var(--ds-border-subtle);
  }
}

.mod-preview-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 5px;
  min-width: 0;
}

.mod-preview-dst {
  min-width: 0;
  flex: 1;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 10px;
  line-height: 1.4;
  color: var(--ds-text-primary);
}

.mod-preview-src {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 9.5px;
  line-height: 1.35;
  color: var(--ds-text-muted);
}

.mod-preview-flag {
  flex-shrink: 0;
  padding: 1px 4px;
  border-radius: 3px;
  border: 1px solid var(--ds-warning-border);
  background: var(--ds-warning-bg);
  color: var(--ds-warning);
  font-size: 9.5px;
  line-height: 1.25;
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

.inspector-cover-img {
  display: block;
  width: 100%;
  height: 100%;
  object-fit: cover;
}

.inspector-cover-fallback {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 6px;
  width: 100%;
  height: 100%;
  padding: 0 12px;
  color: var(--ds-text-muted);
  font-size: 12px;

  span {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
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

<script setup lang="ts">
import {
  AlertCircle,
  ArrowUpRight,
  Check,
  Copy,
  Download,
  Edit3,
  Eye,
  EyeOff,
  Flag,
  FolderDown,
  Heart,
  History,
  Maximize2,
  MessageSquare,
  MoreHorizontal,
  RefreshCw,
  Share2,
  ShieldCheck,
  Star,
  Trash2,
  X,
} from '@lucide/vue'
import type {DropdownOption} from 'naive-ui'
import {useMessage} from 'naive-ui'
import {computed, h, nextTick, onBeforeUnmount, ref, watch, type Component, type VNode} from 'vue'
import {useRouter} from 'vue-router'
import type {environment, market} from '../../../../wailsjs/go/models'
import {checkModDependencies} from '../../../pages/services/dysonSphere/environment'
import {buildMarketMediaUrl, isBlueprintPack} from '../../../services/market'
import type {ForumResource} from '../../../types/forum'
import type {
  MarketImportRecord,
  MarketLimits,
  MarketReviewImageDraft,
  ResourceDetail,
  ResourceReviewDTO,
  ResourceSummary,
  ResourceVersionDTO,
  ReviewSort,
} from '../../../types/market'
import {defineResilientAsyncComponent} from '../../../utils/async-component'
import {formatErrorMessage, formatFileSize} from '../../../utils/format'
import CommunityEmojiText from '../../common/community-emoji-text.vue'
import OrbitalLoader from '../../common/orbital-loader.vue'
import ForumBodyRenderer from '../../forum/forum-body-renderer.vue'
import MarketCover from './market-cover.vue'
import MarketReviewSection from './market-review-section.vue'
import {
  authorDisplayName,
  buildMarketDescriptionBlocks,
  formatCompactCount,
  formatMarketDate,
  formatRating,
  handleMarketAvatarError,
  mapMarketMediaToForumResources,
  resolveMarketAvatar,
  resourceImportLabel,
  resourceStateInfo,
  resourceTypeMeta,
} from './market-helpers'

// =============== 戴森球原生工业极简 · 资源详情弹窗 ===============
// 说明：沿用戴森球盒子锐利建筑感（8px 弹窗圆角、6px 利落按钮、原生 2px 底线页签、52px 吸底固定操作栏），
//       彻底去除胶囊堆砌、玻璃气泡与发光晕染；顶部 ~210px 干净封面线性融汇，标题区纯粹无按钮打断，
//       页签提供「说明 / 评价 / 更新日志」三段独立阅读视图，主操作常驻吸底栏随时可达。
// 交互：点击高清封面呼出原图灯箱（捕获阶段拦截 Esc）；点击吸底栏评论按钮直达评价页签并聚焦输入框；
//       更新日志页签按版本倒序展示垂直时间线，同步高亮「当前」与「本机已导入」版本；展示快照解耦至 @after-leave 防退场塌陷。
// 边界：所有写操作通过 emit 委托给 useResourceMarket；蓝图预览保留 ForumBlueprintPreview 的 isolate() 主题隔离。

export type {MarketImportRecord}

const ForumBlueprintPreview = defineResilientAsyncComponent(
  () => import('../../forum/forum-blueprint-preview.vue'),
)

const props = withDefaults(defineProps<{
  readonly show: boolean
  readonly detail: ResourceDetail | null
  readonly loading: boolean
  readonly error?: unknown
  readonly previewVisible: boolean
  readonly preview?: market.BlueprintPreview
  readonly previewLoading: boolean
  readonly previewError?: unknown
  readonly reviews: readonly ResourceReviewDTO[]
  readonly reviewTotal: number
  readonly reviewPage: number
  readonly reviewPageSize: number
  readonly reviewSort: ReviewSort
  readonly reviewsLoading: boolean
  readonly myReview: ResourceReviewDTO | null
  readonly reviewImages?: readonly MarketReviewImageDraft[]
  readonly limits?: MarketLimits
  readonly loggedIn: boolean
  readonly showOwnerActions?: boolean
  readonly busyKeys?: ReadonlySet<string>
  readonly importRecord?: MarketImportRecord | null
  readonly getCoverUrl?: (item: ResourceSummary) => Promise<string>
  readonly buildMediaUrl?: (mediaId: number) => string
}>(), {
  loading: false,
  previewVisible: false,
  previewLoading: false,
  reviewsLoading: false,
  reviewImages: () => [],
  loggedIn: false,
  showOwnerActions: false,
  importRecord: null,
})

const emit = defineEmits<{
  (event: 'update:show', value: boolean): void
  (event: 'refresh'): void
  (event: 'open-preview'): void
  (event: 'close-preview'): void
  (event: 'import', item: ResourceDetail): void
  (event: 'copy-blueprint-code', item: ResourceDetail): void
  (event: 'copy-shell-code', item: ResourceDetail): void
  (event: 'save', id: number): void
  (event: 'toggle-like', item: ResourceDetail): void
  (event: 'share', item: ResourceDetail): void
  (event: 'report-resource', item: ResourceDetail): void
  (event: 'report-review', review: ResourceReviewDTO): void
  (event: 'edit', item: ResourceDetail): void
  (event: 'take-down', id: number): void
  (event: 'reviews-visible', visible: boolean): void
  (event: 'update:reviewPage', page: number): void
  (event: 'update:reviewSort', sort: ReviewSort): void
  (event: 'select-review-images', source?: string[] | Array<{name: string; contentBase64: string}>): void
  (event: 'remove-review-image', index: number): void
  (event: 'reset-review-images'): void
  (event: 'submit-review', payload: {rating: number; body: string}): void
  (event: 'delete-review'): void
  (event: 'reply-review', payload: {reviewId: number; reply: string}): void
  (event: 'delete-reply', reviewId: number): void
}>()

const message = useMessage()
const router = useRouter()

// =============== 展示快照解耦（关闭退场零塌陷） ===============
const renderedDetail = ref<ResourceDetail | null>(null)
const activeTab = ref<'overview' | 'reviews' | 'changelog'>('overview')
watch(() => props.show && activeTab.value === 'reviews', visible => emit('reviews-visible', visible), {flush: 'post'})
const scrollBodyRef = ref<HTMLElement | null>(null)
const reviewSectionRef = ref<{focusComposer: () => void} | null>(null)
const scrolledPastHero = ref(false)
const heroCoverSrc = ref('')
const heroHasVisibleCover = ref(false)
const coverLightboxOpen = ref(false)
const takeDownConfirmOpen = ref(false)
const copiedSha = ref(false)
const likeAnimating = ref(false)
let shaTimer: number | undefined
let likeTimer: number | undefined

watch(
  () => [props.show, props.detail] as const,
  ([visible, nextDetail], prev) => {
    const [prevVisible, prevDetail] = prev ?? [false, null]
    if (nextDetail) {
      const switchedResource = Boolean(prevDetail && prevDetail.id !== nextDetail.id)
      renderedDetail.value = nextDetail
      if (switchedResource || (!prevVisible && visible)) {
        activeTab.value = 'overview'
        scrolledPastHero.value = false
        if (scrollBodyRef.value) scrollBodyRef.value.scrollTop = 0
      }
    } else if (visible && !props.loading) {
      renderedDetail.value = null
    }
  },
  {immediate: true},
)

function handleAfterLeave(): void {
  if (!props.show && !props.detail) {
    renderedDetail.value = null
  }
  activeTab.value = 'overview'
  scrolledPastHero.value = false
  coverLightboxOpen.value = false
  takeDownConfirmOpen.value = false
  heroCoverSrc.value = ''
  heroHasVisibleCover.value = false
  modDepSeq += 1
  modDepReport.value = null
  modDepLoading.value = false
  if (scrollBodyRef.value) scrollBodyRef.value.scrollTop = 0
}

function handleBodyScroll(event: Event): void {
  const el = event.target as HTMLElement | null
  scrolledPastHero.value = (el?.scrollTop ?? 0) > 170
}

function handleCoverChange(payload: {src: string; visible: boolean}): void {
  heroCoverSrc.value = payload.src
  heroHasVisibleCover.value = payload.visible
}

function openCoverLightbox(): void {
  if (!heroHasVisibleCover.value || !heroCoverSrc.value) return
  coverLightboxOpen.value = true
}

function closeCoverLightbox(): void {
  coverLightboxOpen.value = false
}

// 捕获阶段拦截 Esc：灯箱打开时仅关闭灯箱，绝不穿透关闭外层详情弹窗。
function handleWindowKeydown(event: KeyboardEvent): void {
  if (event.key === 'Escape' && coverLightboxOpen.value) {
    event.preventDefault()
    event.stopPropagation()
    closeCoverLightbox()
  }
}

watch(coverLightboxOpen, (open) => {
  if (open) {
    window.addEventListener('keydown', handleWindowKeydown, true)
  } else {
    window.removeEventListener('keydown', handleWindowKeydown, true)
  }
})

onBeforeUnmount(() => {
  window.removeEventListener('keydown', handleWindowKeydown, true)
  window.clearTimeout(shaTimer)
  window.clearTimeout(likeTimer)
})

// =============== 衍生语义与智能去重 ===============
const detail = computed(() => renderedDetail.value)
const typeMeta = computed(() => resourceTypeMeta(detail.value?.resourceType))
const isPack = computed(() => Boolean(detail.value && isBlueprintPack(detail.value)))
const isSingleBlueprint = computed(() => Boolean(detail.value && detail.value.resourceType === 'blueprint' && !isPack.value))
const isShell = computed(() => Boolean(detail.value && detail.value.resourceType === 'shell'))
const defaultImportLabel = computed(() => (detail.value ? resourceImportLabel(detail.value) : '一键导入'))

// =============== 模组 BepInEx 5 兼容与本机前置依赖检测 ===============
// 说明：仅当资源类型为 mod 且具备 modPackage 元数据时展示兼容与依赖区块；打开详情时静默调用本机只读检测。
// 边界：非桌面环境或调用失败时降级为静态结构与原始依赖清单，不弹出错误提示，也不阻断底部一键导入。
const BUCKET_ORDER = ['plugins', 'patchers', 'monomod', 'core', 'config'] as const
const MOD_DEP_SOURCE_LABELS: Record<string, string> = {
  thunderstore: 'Thunderstore',
  library: '本机库',
  game: '游戏目录',
}

const modDepReport = ref<environment.ModDependencyReport | null>(null)
const modDepLoading = ref(false)
let modDepSeq = 0

const modPackage = computed(() => (
  detail.value?.resourceType === 'mod' ? (detail.value.modPackage ?? null) : null
))

const orderedModBuckets = computed<string[]>(() => {
  const pkg = modPackage.value
  if (!pkg?.buckets?.length) return []
  const set = new Set(pkg.buckets)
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
  return ordered
})

const modPackageDeps = computed<string[]>(() => (
  (modPackage.value?.dependencies ?? []).map((item) => item.trim()).filter(Boolean)
))

const hasModDepSpecs = computed(() => Boolean(
  modPackage.value && (modPackage.value.bepinexRequired?.trim() || modPackageDeps.value.length > 0),
))

function depSourceLabel(source?: string): string {
  return source ? (MOD_DEP_SOURCE_LABELS[source] ?? '') : ''
}

function searchModDependency(query: string): void {
  const trimmed = query.trim()
  if (!trimmed) return
  emit('update:show', false)
  void router.push({path: '/dysonSphere/mod', query: {q: trimmed}})
}

watch(
  () => [
    props.show,
    detail.value?.id ?? 0,
    detail.value?.resourceType ?? '',
    modPackage.value?.bepinexRequired ?? '',
    modPackageDeps.value.join('\n'),
  ] as const,
  ([visible, id, kind, required, depsJoined]) => {
    modDepSeq += 1
    if (!visible || !id || kind !== 'mod' || !modPackage.value || (!required.trim() && !depsJoined)) {
      modDepReport.value = null
      modDepLoading.value = false
      return
    }
    const seq = modDepSeq
    const deps = depsJoined ? depsJoined.split('\n') : []
    modDepLoading.value = true
    modDepReport.value = null
    void checkModDependencies(required.trim(), deps)
      .then((report) => {
        if (seq !== modDepSeq) return
        modDepReport.value = report
      })
      .catch(() => {
        if (seq !== modDepSeq) return
        modDepReport.value = null
      })
      .finally(() => {
        if (seq === modDepSeq) {
          modDepLoading.value = false
        }
      })
  },
  {immediate: true},
)

const stateInfo = computed(() => resourceStateInfo(detail.value?.state))
const revisionInfo = computed(() => (
  detail.value?.pendingRevision ? resourceStateInfo(detail.value.pendingRevision.state) : null
))

const resolveMediaUrl = (mediaId: number): string => (
  props.buildMediaUrl ? props.buildMediaUrl(mediaId) : buildMarketMediaUrl(mediaId)
)

const descriptionResources = computed(() => (
  mapMarketMediaToForumResources(detail.value?.descriptionImages)
))

const descriptionBlocks = computed(() => (
  buildMarketDescriptionBlocks(detail.value?.description || '', detail.value?.descriptionImages)
))

const categoriesDisplay = computed<string[]>(() => {
  const item = detail.value
  if (!item) return []
  if (item.resourceType === 'mod' && item.modCategoryNames?.length) {
    return item.modCategoryNames.map((n) => n.trim()).filter(Boolean)
  }
  return item.categoryName?.trim() ? [item.categoryName.trim()] : []
})

// 纯文字智能去重元信息：模组 / 界面与视觉 · v1.8.2 · 1.6w 下载（体积片段单独作为气泡触发器）。
const pureMetaPrefix = computed<string>(() => {
  const item = detail.value
  if (!item) return ''
  const parts: string[] = []
  const cats = categoriesDisplay.value

  if (isPack.value) {
    const packCat = cats.find((cat) => cat.includes('整合包'))
    if (packCat) {
      const rest = cats.filter((cat) => cat !== packCat)
      parts.push(rest.length > 0 ? `${packCat} / ${rest.join(' / ')}` : packCat)
    } else {
      parts.push(cats.length > 0 ? `蓝图整合包 / ${cats.join(' / ')}` : '蓝图整合包')
    }
  } else {
    const baseLabel = typeMeta.value.shortLabel
    const filteredCats = cats.filter((cat) => cat !== baseLabel && cat !== typeMeta.value.label)
    parts.push(filteredCats.length > 0 ? `${baseLabel} / ${filteredCats.join(' / ')}` : baseLabel)
  }

  const versionLabel = item.versionLabel?.trim() || ''
  if (versionLabel) {
    parts.push(versionLabel)
  } else if ((item.versionNumber || 1) > 1) {
    parts.push(`第 ${item.versionNumber} 版`)
  }

  parts.push(`${formatCompactCount(item.downloadCount)} 下载`)
  return parts.join(' · ')
})

const sizeMetaText = computed(() => {
  const item = detail.value
  if (!item) return ''
  if (item.fileSize > 0) return formatFileSize(item.fileSize)
  return item.source === 'inline' ? '内联编码' : '文件信息'
})

function normalizeForDedupe(raw?: string): string {
  if (!raw) return ''
  return raw
    .replace(/[#>*_`~[\]()!]/g, '')
    .replace(/\s+/g, '')
    .trim()
    .toLowerCase()
}

const visibleSummary = computed(() => {
  const item = detail.value
  const summary = item?.summary?.trim() || ''
  if (!summary) return ''
  const normSummary = normalizeForDedupe(summary)
  if (!normSummary) return ''
  const normDesc = normalizeForDedupe(item?.description)
  if (normDesc && normDesc.includes(normSummary)) return ''
  return summary
})

const reviewTabCount = computed(() => (
  Math.max(detail.value?.ratingCount ?? 0, props.reviewTotal ?? 0)
))

// =============== 多版本更新日志时间线 ===============
// 说明：优先读取后端已倒序去重的 detail.versions；若为空则以当前详情兜底合成 1 条版本记录，确保单版资源页签也完整可用。
const versionTimeline = computed<readonly ResourceVersionDTO[]>(() => {
  const item = detail.value
  if (!item) return []
  if (item.versions && item.versions.length > 0) {
    return item.versions
  }
  return [{
    versionNumber: item.versionNumber || 1,
    versionLabel: item.versionLabel?.trim() || '',
    changelog: item.changelog || '',
    gameVersion: item.gameVersion?.trim() || '',
    fileName: item.fileName?.trim() || '',
    fileSize: item.fileSize || 0,
    publishedAt: item.updatedAt || item.createdAt || '',
  }]
})

function isImportedVersion(version: ResourceVersionDTO): boolean {
  const rec = props.importRecord
  if (!rec) return false
  if (rec.versionNumber && rec.versionNumber > 0) {
    return rec.versionNumber === version.versionNumber
  }
  const recLabel = rec.versionLabel?.trim()
  const verLabel = version.versionLabel?.trim()
  return Boolean(recLabel && verLabel && recLabel === verLabel)
}

function versionDisplayTitle(version: ResourceVersionDTO): string {
  const label = version.versionLabel?.trim()
  if (label) return label
  return `第 ${version.versionNumber || 1} 版`
}

// =============== 本机导入同步态计算 ===============
const importStatus = computed<'none' | 'imported' | 'updatable'>(() => (
  props.importRecord?.status ?? 'none'
))

const importActionLabel = computed(() => {
  if (isImporting.value) return '正在导入…'
  if (importStatus.value === 'imported') return '重新导入'
  if (importStatus.value === 'updatable') {
    const targetVer = detail.value?.versionLabel?.trim()
    return targetVer ? `更新至 ${targetVer}` : '更新至新版'
  }
  return defaultImportLabel.value
})

const importStatusTooltip = computed(() => {
  const rec = props.importRecord
  if (!rec) return ''
  const lines: string[] = []
  const ver = rec.versionLabel?.trim() || (rec.versionNumber ? `第 ${rec.versionNumber} 版` : '')
  if (rec.status === 'updatable') {
    lines.push(ver ? `本机当前版本：${ver}（远程已有新版本）` : '本机已导入旧版本，远程已有新版本')
  } else {
    lines.push(ver ? `已导入版本：${ver}` : '已导入至本机目录')
  }
  if (rec.importedAt) {
    lines.push(`导入时间：${formatMarketDate(rec.importedAt)}`)
  }
  if (rec.targetPath) {
    lines.push(`位置：${rec.targetPath}`)
  }
  return lines.join('\n')
})

const isImporting = computed(() => Boolean(detail.value && props.busyKeys?.has(`import:${detail.value.id}`)))
const isCopyingCode = computed(() => Boolean(detail.value && props.busyKeys?.has(`copyCode:${detail.value.id}`)))
const isSaving = computed(() => Boolean(detail.value && props.busyKeys?.has(`save:${detail.value.id}`)))
const isLiking = computed(() => Boolean(detail.value && props.busyKeys?.has(`like:${detail.value.id}`)))
const isTakingDown = computed(() => Boolean(detail.value && props.busyKeys?.has(`takeDown:${detail.value.id}`)))

const canShowPreview = computed(() => Boolean(
  detail.value
  && detail.value.blueprintPreviewAvailable
  && (isSingleBlueprint.value || isShell.value),
))

const previewForumResource = computed<ForumResource | null>(() => {
  const item = detail.value
  const code = props.preview?.blueprintCode?.trim()
  if (!item || !isSingleBlueprint.value || !code) return null
  return {
    id: item.id,
    type: 'blueprint',
    source: 'inline',
    name: props.preview?.name || item.title,
    blueprintCode: code,
    size: item.fileSize,
    sha256: item.sha256,
  }
})

const shellPreviewCode = computed(() => (isShell.value ? (props.preview?.blueprintCode?.trim() || '') : ''))

// =============== 吸底栏「⋯」更多菜单（收敛低频操作） ===============
function renderMenuIcon(icon: Component): () => VNode {
  return () => h(icon, {size: 14, strokeWidth: 1.85})
}

const moreMenuOptions = computed<DropdownOption[]>(() => {
  const item = detail.value
  if (!item) return []
  const options: DropdownOption[] = []

  if (item.state === 'visible') {
    options.push({
      key: 'save',
      label: isSaving.value ? '正在另存到本地…' : '另存到本地',
      icon: renderMenuIcon(Download),
      disabled: isSaving.value,
    })
  }
  if (item.sha256) {
    options.push({
      key: 'copySha',
      label: '复制完整 SHA-256 校验值',
      icon: renderMenuIcon(ShieldCheck),
    })
  }
  if (props.showOwnerActions && item.isOwner) {
    if (options.length > 0) options.push({type: 'divider', key: 'div-owner'})
    options.push({
      key: 'edit',
      label: '编辑 / 发新版本',
      icon: renderMenuIcon(Edit3),
    })
    if (item.state !== 'takenDown') {
      options.push({
        key: 'takeDown',
        label: '下架资源',
        icon: renderMenuIcon(Trash2),
        disabled: isTakingDown.value,
        props: {style: 'color: var(--ds-error);'},
      })
    }
  }
  if (item.state === 'visible' && !item.isOwner) {
    if (options.length > 0) options.push({type: 'divider', key: 'div-report'})
    options.push({
      key: 'report',
      label: '举报资源',
      icon: renderMenuIcon(Flag),
    })
  }
  return options
})

function handleMoreMenuSelect(key: string): void {
  const item = detail.value
  if (!item) return
  switch (key) {
    case 'save':
      emit('save', item.id)
      break
    case 'copySha':
      void copySha256()
      break
    case 'edit':
      emit('edit', item)
      break
    case 'takeDown':
      takeDownConfirmOpen.value = true
      break
    case 'report':
      emit('report-resource', item)
      break
  }
}

function confirmTakeDown(): void {
  const item = detail.value
  takeDownConfirmOpen.value = false
  if (item) emit('take-down', item.id)
}

async function copySha256(): Promise<void> {
  const hash = detail.value?.sha256?.trim()
  if (!hash) return
  try {
    await navigator.clipboard.writeText(hash)
    copiedSha.value = true
    window.clearTimeout(shaTimer)
    shaTimer = window.setTimeout(() => { copiedSha.value = false }, 1800)
    message.success('已复制完整 SHA-256 校验值')
  } catch {
    message.error('复制校验值失败')
  }
}

function handleToggleLike(): void {
  const item = detail.value
  if (!item || isLiking.value || item.state !== 'visible') return
  likeAnimating.value = true
  window.clearTimeout(likeTimer)
  likeTimer = window.setTimeout(() => { likeAnimating.value = false }, 240)
  emit('toggle-like', item)
}

function jumpToReviewsAndFocus(): void {
  activeTab.value = 'reviews'
  void nextTick(() => {
    reviewSectionRef.value?.focusComposer()
  })
}

function togglePreview(): void {
  if (props.previewVisible) {
    emit('close-preview')
  } else {
    activeTab.value = 'overview'
    emit('open-preview')
  }
}
</script>

<template>
  <!-- ~ 戴森球原生工业极简 · 资源详情弹窗 -->
  <!-- * 说明：8px 锐利建筑圆角、干净 ~210px 封面线性融汇、原生 2px 底线页签与 52px 吸底固定操作栏 -->
  <!-- * 交互：上方封面与标题零按钮打断；底部常驻互动、同步状态与主操作；关闭保持快照至 @after-leave 防塌陷 -->
  <!-- * 依赖：依赖 MarketCover、ForumBodyRenderer、ForumBlueprintPreview 与 MarketReviewSection -->
  <!-- * 边界：全部头像接入 handleMarketAvatarError 防裂图；灯箱在捕获阶段独占 Esc -->
  <n-modal
    :show="show"
    :auto-focus="false"
    @update:show="emit('update:show', $event)"
    @after-leave="handleAfterLeave"
  >
    <div
      class="market-detail-shell"
      role="dialog"
      aria-modal="true"
      :aria-label="detail?.title || '资源详情'"
    >
      <!-- 右上角极简 28px 方形关闭按钮（吸顶栏未出现时显示） -->
      <button
        type="button"
        class="detail-close-float"
        :class="{
          'is-hidden': scrolledPastHero && Boolean(detail),
          'is-on-cover': heroHasVisibleCover && Boolean(detail),
        }"
        title="关闭"
        aria-label="关闭弹窗"
        @click="emit('update:show', false)"
      >
        <X :size="16" :stroke-width="1.9" />
      </button>

      <!-- 滚动吸顶单行轻标题栏（仅标题 + 关闭，主操作常驻吸底栏） -->
      <header
        v-if="detail"
        class="detail-sticky-bar"
        :class="{'is-visible': scrolledPastHero}"
        :aria-hidden="!scrolledPastHero"
      >
        <span class="detail-sticky-bar__title">{{ detail.title }}</span>
        <button
          type="button"
          class="detail-sticky-bar__close"
          title="关闭"
          aria-label="关闭弹窗"
          @click="emit('update:show', false)"
        >
          <X :size="15" :stroke-width="1.9" />
        </button>
      </header>

      <!-- 中部独立滚动内容区 -->
      <div ref="scrollBodyRef" class="detail-scroll" @scroll.passive="handleBodyScroll">
        <div v-if="loading && !detail" class="detail-center-state">
          <OrbitalLoader size="md" label="正在加载资源详情…" />
        </div>

        <div v-else-if="error && !detail" class="detail-center-state is-error" role="alert">
          <AlertCircle :size="24" :stroke-width="1.7" />
          <p>{{ formatErrorMessage(error) }}</p>
          <n-button size="small" type="error" secondary @click="emit('refresh')">重试</n-button>
        </div>

        <template v-else-if="detail">
          <!-- 干净克制的 ~210px 顶部封面与线性融汇 -->
          <div
            class="detail-hero"
            :class="{'is-clickable': heroHasVisibleCover}"
            :role="heroHasVisibleCover ? 'button' : undefined"
            :tabindex="heroHasVisibleCover ? 0 : undefined"
            :aria-label="heroHasVisibleCover ? '点击查看大图封面' : undefined"
            @click="openCoverLightbox"
            @keydown.enter.prevent="openCoverLightbox"
          >
            <MarketCover
              :resource="detail"
              :get-cover-url="getCoverUrl"
              fill
              @cover-change="handleCoverChange"
            />
            <div v-if="heroHasVisibleCover" class="detail-hero__top-scrim" aria-hidden="true" />
            <div class="detail-hero__blend" aria-hidden="true" />
            <span v-if="heroHasVisibleCover" class="detail-hero__zoom-hint" aria-hidden="true">
              <Maximize2 :size="12" :stroke-width="1.9" />
              <span>查看原图</span>
            </span>
          </div>

          <!-- 标题与元信息区（零操作按钮干扰） -->
          <div class="detail-header">
            <div v-if="detail.state !== 'visible'" class="detail-status-banner" :class="`is-${stateInfo.tone}`" role="status">
              <AlertCircle :size="13.5" :stroke-width="1.9" class="shrink-0" aria-hidden="true" />
              <div class="min-w-0 flex-1">
                <strong>{{ stateInfo.label }}</strong>
                <span> · {{ stateInfo.hint }}</span>
                <p v-if="detail.reviewReason" class="detail-status-banner__reason">
                  审核说明：{{ detail.reviewReason }}
                </p>
              </div>
            </div>

            <div
              v-if="detail.pendingRevision && revisionInfo"
              class="detail-status-banner"
              :class="`is-${revisionInfo.tone}`"
              role="status"
            >
              <History :size="13.5" :stroke-width="1.9" class="shrink-0" aria-hidden="true" />
              <div class="min-w-0 flex-1">
                <strong>修订{{ revisionInfo.label }}</strong>
                <span v-if="detail.pendingRevision.updatedAt" class="type-mono">
                  · {{ formatMarketDate(detail.pendingRevision.updatedAt) }}
                </span>
                <p v-if="detail.pendingRevision.reason" class="detail-status-banner__reason">
                  审核说明：{{ detail.pendingRevision.reason }}
                </p>
              </div>
            </div>

            <!-- 纯文字去重元信息行（点击文件大小弹出规格与 SHA-256） -->
            <div class="detail-meta-line">
              <span>{{ pureMetaPrefix }}</span>
              <span class="detail-meta-sep" aria-hidden="true">·</span>
              <n-popover trigger="click" placement="bottom-start">
                <template #trigger>
                  <button
                    type="button"
                    class="detail-size-trigger"
                    title="点击查看文件详情与 SHA-256 校验值"
                  >
                    {{ sizeMetaText }}
                  </button>
                </template>
                <div class="detail-spec-popover">
                  <div class="spec-row">
                    <span class="spec-row__key">文件名</span>
                    <span class="spec-row__val type-mono" :title="detail.fileName || '内联编码'">
                      {{ detail.fileName || '内联编码' }}
                    </span>
                  </div>
                  <div class="spec-row">
                    <span class="spec-row__key">文件大小</span>
                    <span class="spec-row__val type-mono">
                      {{ detail.fileSize > 0 ? formatFileSize(detail.fileSize) : '内联文本' }}
                    </span>
                  </div>
                  <div class="spec-row">
                    <span class="spec-row__key">当前版本</span>
                    <span class="spec-row__val type-mono">
                      {{ detail.versionLabel || `第 ${detail.versionNumber || 1} 版` }}
                    </span>
                  </div>
                  <div class="spec-row">
                    <span class="spec-row__key">累计下载</span>
                    <span class="spec-row__val type-mono">{{ detail.downloadCount.toLocaleString('zh-CN') }} 次</span>
                  </div>
                  <div v-if="detail.sha256" class="spec-sha">
                    <div class="spec-sha__head">
                      <span>SHA-256</span>
                      <button type="button" class="spec-sha__copy" @click="copySha256">
                        <Check v-if="copiedSha" :size="12" />
                        <Copy v-else :size="12" />
                        <span>{{ copiedSha ? '已复制' : '复制完整校验值' }}</span>
                      </button>
                    </div>
                    <code class="spec-sha__code type-mono">{{ detail.sha256.slice(0, 28) }}…</code>
                  </div>
                </div>
              </n-popover>
            </div>

            <!-- 锐利光学主标题 -->
            <h1 class="detail-title">{{ detail.title }}</h1>

            <!-- 去重副标题（仅当未与正文重复时展示） -->
            <div v-if="visibleSummary" class="detail-subtitle">
              <CommunityEmojiText :text="visibleSummary" :allow-large="false" />
            </div>

            <!-- 单行作者签名 -->
            <div class="detail-byline">
              <img
                class="detail-byline__avatar"
                :src="resolveMarketAvatar(detail.author?.avatar)"
                :alt="authorDisplayName(detail.author)"
                @error="handleMarketAvatarError"
              />
              <span class="detail-byline__name">{{ authorDisplayName(detail.author) }}</span>
              <span class="detail-byline__sep" aria-hidden="true">·</span>
              <time class="detail-byline__meta">{{ formatMarketDate(detail.updatedAt || detail.createdAt) }}</time>
              <template v-if="detail.gameVersion">
                <span class="detail-byline__sep" aria-hidden="true">·</span>
                <span class="detail-byline__meta">游戏 {{ detail.gameVersion }}</span>
              </template>
            </div>

            <!-- 戴森球原生 2px 细底线页签：说明 | 评价 | 更新日志 -->
            <nav class="detail-tabs" role="tablist" aria-label="资源详情分页">
              <button
                type="button"
                role="tab"
                class="detail-tab"
                :class="{'is-active': activeTab === 'overview'}"
                :aria-selected="activeTab === 'overview'"
                @click="activeTab = 'overview'"
              >
                <span>说明</span>
              </button>
              <button
                type="button"
                role="tab"
                class="detail-tab"
                :class="{'is-active': activeTab === 'reviews'}"
                :aria-selected="activeTab === 'reviews'"
                @click="activeTab = 'reviews'"
              >
                <span>评价</span>
                <span v-if="reviewTabCount > 0 || detail.ratingCount > 0" class="detail-tab__meta">
                  <span class="type-display">{{ reviewTabCount }}</span>
                  <template v-if="detail.ratingCount > 0">
                    <span class="detail-tab__dot">·</span>
                    <Star :size="10.5" :stroke-width="2" fill="currentColor" class="detail-tab__star" aria-hidden="true" />
                    <span class="type-display">{{ formatRating(detail.ratingAvg, detail.ratingCount) }}</span>
                  </template>
                </span>
              </button>
              <button
                type="button"
                role="tab"
                class="detail-tab"
                :class="{'is-active': activeTab === 'changelog'}"
                :aria-selected="activeTab === 'changelog'"
                @click="activeTab = 'changelog'"
              >
                <span>更新日志</span>
                <span v-if="versionTimeline.length > 1" class="detail-tab__meta type-display">
                  {{ versionTimeline.length }}
                </span>
              </button>
            </nav>
          </div>

          <!-- 页签一：纯净说明区 -->
          <section v-if="activeTab === 'overview'" class="detail-pane" role="tabpanel">
            <!-- 单份蓝图多视图预览舞台（保留 isolate() 主题隔离） -->
            <div v-if="isSingleBlueprint && canShowPreview && previewVisible" class="detail-preview-stage">
              <div class="detail-preview-stage__bar">
                <span>蓝图多视图预览 · 工程图 / 平面 / 立体</span>
                <button type="button" class="detail-text-btn" @click="emit('close-preview')">收起</button>
              </div>

              <div v-if="previewLoading && !previewForumResource" class="detail-preview-stage__state">
                <OrbitalLoader size="sm" label="正在读取蓝图编码…" />
              </div>

              <div v-else-if="previewError && !previewForumResource" class="detail-preview-stage__state is-error">
                <AlertCircle :size="17" />
                <span>{{ formatErrorMessage(previewError) }}</span>
                <n-button size="tiny" secondary @click="emit('open-preview')">重试预览</n-button>
              </div>

              <ForumBlueprintPreview
                v-else-if="previewForumResource"
                :resource="previewForumResource"
              />
            </div>

            <!-- 球壳码预览区 -->
            <div v-else-if="isShell && canShowPreview && previewVisible" class="detail-preview-stage">
              <div class="detail-preview-stage__bar">
                <span>戴森球壳编码预览 · DYBP</span>
                <div class="detail-preview-stage__ops">
                  <button
                    type="button"
                    class="detail-text-btn"
                    :disabled="isCopyingCode"
                    @click="emit('copy-shell-code', detail)"
                  >
                    复制球壳码
                  </button>
                  <button type="button" class="detail-text-btn" @click="emit('close-preview')">收起</button>
                </div>
              </div>

              <div v-if="previewLoading && !shellPreviewCode" class="detail-preview-stage__state">
                <OrbitalLoader size="sm" label="正在读取球壳编码…" />
              </div>

              <div v-else-if="previewError && !shellPreviewCode" class="detail-preview-stage__state is-error">
                <AlertCircle :size="17" />
                <span>{{ formatErrorMessage(previewError) }}</span>
                <n-button size="tiny" secondary @click="emit('open-preview')">重试读取</n-button>
              </div>

              <pre v-else-if="shellPreviewCode" class="detail-shell-code type-mono">{{ shellPreviewCode }}</pre>
            </div>

            <!-- 模组 BepInEx 5 兼容与本机前置依赖检测（仅 mod 且携带 modPackage 时显示） -->
            <div v-if="modPackage" class="detail-mod-compat" aria-label="BepInEx 5 兼容与前置依赖">
              <div class="detail-mod-compat__head">
                <div class="detail-mod-compat__title-row">
                  <span class="detail-mod-compat__title">BepInEx 5 兼容与前置依赖</span>
                  <span class="detail-mod-compat__shape" :class="{'is-multi': modPackage.isMultiMod}">
                    {{ modPackage.isMultiMod ? `多模组合集 · ${modPackage.subModCount || 0} 项` : '单模组' }}
                  </span>
                </div>
                <div class="detail-mod-compat__stats type-mono">
                  <span v-if="modPackage.dllCount > 0">共 {{ modPackage.dllCount }} 个 DLL</span>
                  <template v-if="modPackage.unwrappedDepth > 0">
                    <span class="detail-mod-compat__sep" aria-hidden="true">·</span>
                    <span>自动剥离 {{ modPackage.unwrappedDepth }} 层外壳</span>
                  </template>
                </div>
              </div>

              <div v-if="orderedModBuckets.length > 0 || modPackage.hasConfig" class="detail-mod-compat__buckets">
                <span
                  v-for="bucket in orderedModBuckets"
                  :key="bucket"
                  class="compat-bucket-badge type-mono"
                  :class="`is-${bucket}`"
                >
                  {{ bucket }}
                </span>
                <span v-if="modPackage.hasConfig" class="detail-mod-compat__config-hint">
                  默认配置不覆盖已有设置
                </span>
              </div>

              <div v-if="hasModDepSpecs" class="detail-mod-compat__deps">
                <!-- BepInEx 框架检测行 -->
                <div v-if="modPackage.bepinexRequired?.trim()" class="compat-dep-row">
                  <div class="compat-dep-row__main">
                    <span class="compat-dep-kind">框架</span>
                    <code class="compat-dep-name type-mono">{{ modPackage.bepinexRequired.trim() }}</code>
                  </div>
                  <div class="compat-dep-row__status">
                    <span v-if="modDepLoading" class="compat-status is-muted">检测中…</span>
                    <template v-else-if="modDepReport">
                      <span v-if="modDepReport.bepinexInstalled" class="compat-status is-ok">
                        <i class="compat-status__dot" aria-hidden="true" />
                        <span>已就绪</span>
                        <em v-if="modDepReport.bepinexVersion" class="compat-status__src type-mono">
                          {{ modDepReport.bepinexVersion }}
                        </em>
                      </span>
                      <span v-else class="compat-status is-missing">
                        <i class="compat-status__dot" aria-hidden="true" />
                        <span>未检测到 BepInEx</span>
                      </span>
                    </template>
                    <span v-else class="compat-status is-muted">需 BepInEx 5</span>
                  </div>
                </div>

                <!-- 实时前置依赖比对结果 -->
                <template v-if="modDepReport && modDepReport.items?.length">
                  <div
                    v-for="dep in modDepReport.items"
                    :key="dep.raw"
                    class="compat-dep-row"
                  >
                    <div class="compat-dep-row__main">
                      <span class="compat-dep-kind">前置</span>
                      <code class="compat-dep-name type-mono" :title="dep.raw">{{ dep.raw }}</code>
                    </div>
                    <div class="compat-dep-row__status">
                      <span v-if="dep.status === 'installed'" class="compat-status is-ok">
                        <i class="compat-status__dot" aria-hidden="true" />
                        <span>已安装</span>
                        <em v-if="depSourceLabel(dep.source)" class="compat-status__src">
                          {{ depSourceLabel(dep.source) }}
                        </em>
                      </span>
                      <span v-else-if="dep.status === 'disabled'" class="compat-status is-disabled">
                        <i class="compat-status__dot" aria-hidden="true" />
                        <span>库中未启用</span>
                      </span>
                      <template v-else>
                        <span class="compat-status is-missing">
                          <i class="compat-status__dot" aria-hidden="true" />
                          <span>缺少前置</span>
                        </span>
                        <button
                          type="button"
                          class="compat-search-link"
                          @click="searchModDependency(dep.name || dep.raw)"
                        >
                          <span>去模组页搜</span>
                          <ArrowUpRight :size="11.5" :stroke-width="2" aria-hidden="true" />
                        </button>
                      </template>
                    </div>
                  </div>
                </template>

                <!-- 静态降级依赖清单 -->
                <template v-else>
                  <div
                    v-for="rawDep in modPackageDeps"
                    :key="rawDep"
                    class="compat-dep-row"
                  >
                    <div class="compat-dep-row__main">
                      <span class="compat-dep-kind">前置</span>
                      <code class="compat-dep-name type-mono" :title="rawDep">{{ rawDep }}</code>
                    </div>
                    <div class="compat-dep-row__status">
                      <span class="compat-status is-muted">{{ modDepLoading ? '检测中…' : '前置依赖' }}</span>
                    </div>
                  </div>
                </template>
              </div>
            </div>

            <!-- 纯净正文（无多余「资源说明」标题） -->
            <div class="detail-prose">
              <ForumBodyRenderer
                v-if="detail.description?.trim() || descriptionResources.length > 0"
                class="detail-rich-body"
                :body="detail.description || ''"
                body-format="markdown"
                :body-blocks="descriptionBlocks"
                :resources="descriptionResources"
                :allow-text-style="true"
                :resolve-image-url="resolveMediaUrl"
                :hide-report-button="true"
              />
              <p v-else-if="!visibleSummary" class="detail-empty-prose">
                作者暂未填写更多说明。
              </p>
            </div>

            <!-- 底部极轻文字标签 -->
            <div v-if="detail.tags?.length" class="detail-tags">
              <span v-for="tag in detail.tags" :key="tag" class="detail-tag">#{{ tag }}</span>
            </div>
          </section>

          <!-- 页签二：极简评价区 -->
          <section v-else-if="activeTab === 'reviews'" class="detail-pane" role="tabpanel">
            <MarketReviewSection
              v-if="detail.state === 'visible'"
              ref="reviewSectionRef"
              :detail="detail"
              :reviews="reviews"
              :review-total="reviewTotal"
              :review-page="reviewPage"
              :review-page-size="reviewPageSize"
              :review-sort="reviewSort"
              :reviews-loading="reviewsLoading"
              :my-review="myReview"
              :review-images="reviewImages"
              :limits="limits"
              :logged-in="loggedIn"
              :busy-keys="busyKeys"
              :build-media-url="resolveMediaUrl"
              @update:review-page="emit('update:reviewPage', $event)"
              @update:review-sort="emit('update:reviewSort', $event)"
              @select-review-images="emit('select-review-images', $event)"
              @remove-review-image="emit('remove-review-image', $event)"
              @reset-review-images="emit('reset-review-images')"
              @submit-review="emit('submit-review', $event)"
              @delete-review="emit('delete-review')"
              @reply-review="emit('reply-review', $event)"
              @delete-reply="emit('delete-reply', $event)"
              @report-review="emit('report-review', $event)"
            />
            <div v-else class="detail-review-unavailable">
              资源公开上架后即可开放玩家评分与评价。
            </div>
          </section>

          <!-- 页签三：多版本更新日志垂直时间线 -->
          <section v-else class="detail-pane" role="tabpanel" aria-label="版本更新日志">
            <ol class="detail-timeline">
              <li
                v-for="(ver, index) in versionTimeline"
                :key="`${ver.versionNumber}-${ver.versionLabel || index}`"
                class="timeline-entry"
                :class="{
                  'is-latest': index === 0,
                  'is-imported': isImportedVersion(ver),
                }"
              >
                <span class="timeline-entry__dot" aria-hidden="true" />
                <div class="timeline-entry__head">
                  <div class="timeline-entry__title-group">
                    <span class="timeline-entry__ver type-mono">{{ versionDisplayTitle(ver) }}</span>
                    <span v-if="index === 0" class="timeline-entry__flag is-current">当前</span>
                    <span v-if="isImportedVersion(ver)" class="timeline-entry__flag is-imported">本机已导入</span>
                  </div>
                  <div class="timeline-entry__meta">
                    <time v-if="ver.publishedAt">{{ formatMarketDate(ver.publishedAt) }}</time>
                    <template v-if="ver.gameVersion?.trim()">
                      <span class="timeline-entry__sep" aria-hidden="true">·</span>
                      <span>游戏 {{ ver.gameVersion.trim() }}</span>
                    </template>
                    <template v-if="ver.fileSize > 0">
                      <span class="timeline-entry__sep" aria-hidden="true">·</span>
                      <span class="type-mono">{{ formatFileSize(ver.fileSize) }}</span>
                    </template>
                  </div>
                </div>
                <div class="timeline-entry__body">
                  <CommunityEmojiText v-if="ver.changelog?.trim()" :text="ver.changelog" />
                  <span v-else class="timeline-entry__empty">作者未填写该版本更新说明</span>
                </div>
              </li>
            </ol>
          </section>
        </template>
      </div>

      <!-- 底部固定 52px 吸底操作栏（原生面板底色 + 1px 顶部细线） -->
      <footer v-if="detail" class="detail-dock">
        <div class="detail-dock__left">
          <button
            type="button"
            class="dock-ghost-btn"
            :class="{'is-liked': detail.likedByMe, 'is-popping': likeAnimating}"
            :disabled="isLiking || detail.state !== 'visible'"
            :aria-pressed="detail.likedByMe"
            :title="detail.likedByMe ? `取消点赞（${detail.likeCount}）` : `点赞（${detail.likeCount}）`"
            @click="handleToggleLike"
          >
            <Heart
              :size="14.5"
              :stroke-width="2"
              class="dock-heart-icon"
              :fill="detail.likedByMe ? 'currentColor' : 'none'"
              aria-hidden="true"
            />
            <span class="type-display">{{ formatCompactCount(detail.likeCount) }}</span>
          </button>

          <button
            type="button"
            class="dock-ghost-btn"
            :class="{'is-active-tab': activeTab === 'reviews'}"
            :disabled="detail.state !== 'visible'"
            title="查看评价或发表评论"
            @click="jumpToReviewsAndFocus"
          >
            <MessageSquare :size="14.5" :stroke-width="1.9" aria-hidden="true" />
            <span class="type-display">{{ reviewTabCount }}</span>
          </button>

          <button
            v-if="detail.state === 'visible'"
            type="button"
            class="dock-ghost-btn"
            title="分享短链与卡片"
            @click="emit('share', detail)"
          >
            <Share2 :size="14" :stroke-width="1.9" aria-hidden="true" />
            <span>分享</span>
          </button>

          <n-dropdown
            v-if="moreMenuOptions.length > 0"
            trigger="click"
            placement="top-start"
            :options="moreMenuOptions"
            @select="handleMoreMenuSelect"
          >
            <button
              type="button"
              class="dock-ghost-btn is-icon-only"
              title="更多操作（另存、SHA-256 校验、举报）"
              aria-label="更多操作"
            >
              <MoreHorizontal :size="15.5" :stroke-width="1.9" />
            </button>
          </n-dropdown>
        </div>

        <div class="detail-dock__right">
          <!-- 单蓝图 / 球壳轻次按钮 -->
          <template v-if="isSingleBlueprint">
            <button
              v-if="canShowPreview"
              type="button"
              class="dock-secondary-btn"
              :class="{'is-active': previewVisible}"
              @click="togglePreview"
            >
              <EyeOff v-if="previewVisible" :size="13.5" :stroke-width="1.9" aria-hidden="true" />
              <Eye v-else :size="13.5" :stroke-width="1.9" aria-hidden="true" />
              <span>{{ previewVisible ? '收起预览' : '预览' }}</span>
            </button>

            <button
              type="button"
              class="dock-secondary-btn"
              :disabled="isCopyingCode || (detail.state !== 'visible' && !detail.isOwner)"
              @click="emit('copy-blueprint-code', detail)"
            >
              <Copy :size="13.5" :stroke-width="1.9" aria-hidden="true" />
              <span>{{ isCopyingCode ? '复制中…' : '复制蓝图码' }}</span>
            </button>
          </template>

          <template v-else-if="isShell">
            <button
              v-if="canShowPreview"
              type="button"
              class="dock-secondary-btn"
              :class="{'is-active': previewVisible}"
              @click="togglePreview"
            >
              <EyeOff v-if="previewVisible" :size="13.5" :stroke-width="1.9" aria-hidden="true" />
              <Eye v-else :size="13.5" :stroke-width="1.9" aria-hidden="true" />
              <span>{{ previewVisible ? '收起球壳码' : '预览' }}</span>
            </button>

            <button
              type="button"
              class="dock-secondary-btn"
              :disabled="isCopyingCode || (detail.state !== 'visible' && !detail.isOwner)"
              @click="emit('copy-shell-code', detail)"
            >
              <Copy :size="13.5" :stroke-width="1.9" aria-hidden="true" />
              <span>{{ isCopyingCode ? '复制中…' : '复制球壳码' }}</span>
            </button>
          </template>

          <!-- 本机导入同步态微文字 -->
          <n-tooltip v-if="importStatus !== 'none'" placement="top">
            <template #trigger>
              <span class="dock-sync-state" :class="`is-${importStatus}`">
                <i class="dock-sync-state__dot" aria-hidden="true" />
                <span>{{ importStatus === 'updatable' ? '有新版' : '已导入' }}</span>
              </span>
            </template>
            <span class="dock-sync-tooltip">{{ importStatusTooltip }}</span>
          </n-tooltip>

          <!-- 决断性 6px 主操作按钮（已导入当前版本时降权为克制次态「重新导入」） -->
          <button
            type="button"
            class="dock-primary-btn"
            :class="{'is-reimport': importStatus === 'imported'}"
            :disabled="detail.state !== 'visible' || isImporting"
            @click="emit('import', detail)"
          >
            <RefreshCw v-if="importStatus === 'imported'" :size="13.5" :stroke-width="2" aria-hidden="true" />
            <FolderDown v-else :size="14" :stroke-width="2" aria-hidden="true" />
            <span>{{ importActionLabel }}</span>
          </button>
        </div>
      </footer>
    </div>
  </n-modal>

  <!-- 下架资源二次确认弹窗 -->
  <n-modal
    v-model:show="takeDownConfirmOpen"
    preset="dialog"
    type="warning"
    title="确认下架该资源"
    content="下架后其他玩家将无法访问，公开分享短链也会同步失效。确认下架？"
    positive-text="确认下架"
    negative-text="取消"
    @positive-click="confirmTakeDown"
  />

  <!-- 封面原图灯箱 -->
  <Teleport to="body">
    <Transition name="detail-lightbox-fade">
      <div
        v-if="coverLightboxOpen && heroCoverSrc"
        class="detail-cover-lightbox"
        role="dialog"
        aria-modal="true"
        :aria-label="`${detail?.title || '资源'} 封面原图`"
        @click.self="closeCoverLightbox"
      >
        <button
          type="button"
          class="detail-cover-lightbox__close"
          title="关闭大图"
          aria-label="关闭大图"
          @click="closeCoverLightbox"
        >
          <X :size="17" :stroke-width="2" />
        </button>
        <img
          class="detail-cover-lightbox__img"
          :src="heroCoverSrc"
          :alt="detail?.title || '资源封面'"
        />
      </div>
    </Transition>
  </Teleport>
</template>

<style scoped lang="scss">
.market-detail-shell {
  --detail-surface: var(--ds-bg-panel-elevated);
  --detail-dock-bg: var(--ds-bg-panel);
  --detail-like-rose: #d9385a;
  --detail-amber: #c68314;

  position: relative;
  display: flex;
  flex-direction: column;
  width: min(860px, 92vw);
  max-height: min(88vh, 840px);
  overflow: hidden;
  border-radius: 8px;
  border: 1px solid var(--ds-border-default);
  background: var(--detail-surface);
  color: var(--ds-text-primary);
  box-shadow: 0 20px 56px -14px rgb(0 0 0 / 0.22);
}

:root[data-theme='dark'] .market-detail-shell {
  --detail-surface: #0c121e;
  --detail-dock-bg: #090e18;
  --detail-like-rose: #f25f7f;
  --detail-amber: #eab349;

  border-color: rgb(255 255 255 / 0.1);
  box-shadow: 0 24px 64px -12px rgb(0 0 0 / 0.66);
}

/* =============== 右上角极简 28px 方形关闭按钮 =============== */
.detail-close-float {
  position: absolute;
  top: 12px;
  right: 12px;
  z-index: 16;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 28px;
  height: 28px;
  padding: 0;
  border: 1px solid transparent;
  border-radius: 6px;
  background: transparent;
  color: var(--ds-text-secondary);
  cursor: pointer;
  transition: background-color 140ms ease, color 140ms ease, opacity 160ms ease, transform 100ms ease-out;

  &:hover {
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }

  &:active {
    transform: scale(0.95);
  }

  &.is-on-cover {
    background: rgb(8 12 22 / 0.48);
    color: rgb(245 247 255 / 0.92);

    &:hover {
      background: rgb(8 12 22 / 0.72);
      color: #fff;
    }
  }

  &.is-hidden {
    opacity: 0;
    pointer-events: none;
  }
}

/* =============== 滚动吸顶单行轻标题栏 =============== */
.detail-sticky-bar {
  position: absolute;
  inset: 0 0 auto 0;
  z-index: 20;
  height: 46px;
  padding: 0 12px 0 28px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  background: var(--detail-dock-bg);
  border-bottom: 1px solid var(--ds-border-subtle);
  opacity: 0;
  transform: translateY(-4px);
  pointer-events: none;
  transition: opacity 180ms ease, transform 180ms ease;

  &.is-visible {
    opacity: 1;
    transform: translateY(0);
    pointer-events: auto;
  }
}

.detail-sticky-bar__title {
  min-width: 0;
  flex: 1 1 auto;
  color: var(--ds-text-primary);
  font-size: 13.5px;
  font-weight: 600;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.detail-sticky-bar__close {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 28px;
  height: 28px;
  padding: 0;
  border: none;
  border-radius: 6px;
  background: transparent;
  color: var(--ds-text-secondary);
  cursor: pointer;

  &:hover {
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }
}

/* =============== 中部滚动舞台 =============== */
.detail-scroll {
  position: relative;
  flex: 1 1 auto;
  min-height: 0;
  overflow-y: auto;
  overflow-x: hidden;
  overscroll-behavior: contain;
}

.detail-center-state {
  display: flex;
  flex-direction: column;
  min-height: 320px;
  align-items: center;
  justify-content: center;
  gap: 12px;
  padding: 44px 24px;
  color: var(--ds-text-muted);
  font-size: 13px;

  p {
    margin: 0;
  }

  &.is-error {
    color: var(--ds-error);
  }
}

/* =============== 顶部 ~210px 干净封面线性融汇 =============== */
.detail-hero {
  position: relative;
  width: 100%;
  height: clamp(188px, 25vw, 214px);
  overflow: hidden;
  background: var(--ds-bg-panel);

  &.is-clickable {
    cursor: zoom-in;

    &:hover .detail-hero__zoom-hint {
      opacity: 1;
    }

    &:hover :deep(.market-cover__img) {
      transform: scale(1.018);
    }
  }

  :deep(.market-cover__img) {
    transition: opacity 220ms ease-out, transform 420ms cubic-bezier(0.22, 1, 0.36, 1);
  }
}

.detail-hero__top-scrim {
  position: absolute;
  inset: 0 0 auto 0;
  height: 60px;
  z-index: 2;
  background: linear-gradient(to bottom, rgb(0 0 0 / 0.24) 0%, transparent 100%);
  pointer-events: none;
}

.detail-hero__blend {
  position: absolute;
  inset: 0;
  z-index: 2;
  background: linear-gradient(
    to bottom,
    transparent 0%,
    color-mix(in srgb, var(--detail-surface) 30%, transparent) 55%,
    color-mix(in srgb, var(--detail-surface) 86%, transparent) 84%,
    var(--detail-surface) 100%
  );
  pointer-events: none;
}

.detail-hero__zoom-hint {
  position: absolute;
  left: 14px;
  top: 12px;
  z-index: 3;
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 24px;
  padding: 0 8px;
  border-radius: 5px;
  background: rgb(8 12 22 / 0.54);
  color: rgb(245 247 255 / 0.92);
  font-size: 11px;
  font-weight: 500;
  opacity: 0;
  pointer-events: none;
  transition: opacity 160ms ease;
}

/* =============== 标题与元信息区 =============== */
.detail-header {
  position: relative;
  z-index: 3;
  margin-top: -28px;
  padding: 0 28px;
  display: flex;
  flex-direction: column;
}

.detail-status-banner {
  display: flex;
  align-items: flex-start;
  gap: 8px;
  margin-bottom: 12px;
  padding: 8px 12px;
  border-radius: 4px;
  border-left: 2px solid var(--ds-border-strong);
  background: var(--ds-bg-panel);
  color: var(--ds-text-secondary);
  font-size: 12px;
  line-height: 1.5;

  strong {
    color: var(--ds-text-primary);
    font-weight: 600;
  }

  &.is-info {
    border-left-color: var(--ds-brand);
  }

  &.is-warning {
    border-left-color: var(--ds-warning);
    background: var(--ds-warning-bg);
    color: var(--ds-warning);

    strong { color: var(--ds-warning); }
  }

  &.is-error {
    border-left-color: var(--ds-error);
    background: var(--ds-error-bg);
    color: var(--ds-error);

    strong { color: var(--ds-error); }
  }
}

.detail-status-banner__reason {
  margin: 3px 0 0;
  font-weight: 600;
}

.detail-meta-line {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 5px;
  margin-bottom: 6px;
  color: var(--ds-text-muted);
  font-size: 12px;
  line-height: 1.4;
  font-variant-numeric: tabular-nums;
}

.detail-meta-sep {
  opacity: 0.55;
}

.detail-size-trigger {
  padding: 0;
  border: none;
  border-bottom: 1px dashed var(--ds-border-default);
  background: transparent;
  color: var(--ds-text-muted);
  font: inherit;
  cursor: pointer;
  transition: color 140ms ease, border-color 140ms ease;

  &:hover {
    color: var(--ds-text-primary);
    border-bottom-color: var(--ds-text-secondary);
  }
}

.detail-title {
  margin: 0;
  color: var(--ds-text-primary);
  font-size: 22px;
  font-weight: 700;
  line-height: 1.28;
  letter-spacing: -0.02em;
  word-break: break-word;
}

.detail-subtitle {
  margin-top: 7px;
  color: var(--ds-text-secondary);
  font-size: 13.5px;
  line-height: 1.58;
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow: hidden;
  word-break: break-word;

  :deep(.community-emoji-text) {
    display: inline;
    white-space: normal;
  }

  :deep(.community-emoji) {
    width: 18px;
    height: 18px;
    vertical-align: -3.5px;
  }
}

.detail-byline {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 7px;
  margin-top: 11px;
  font-size: 12.5px;
  line-height: 1.3;
}

.detail-byline__avatar {
  width: 20px;
  height: 20px;
  border-radius: 4px;
  object-fit: cover;
  flex-shrink: 0;
  background: var(--ds-bg-panel);
  border: 1px solid var(--ds-border-subtle);
}

.detail-byline__name {
  color: var(--ds-text-primary);
  font-weight: 600;
}

.detail-byline__sep {
  color: var(--ds-text-muted);
  opacity: 0.55;
}

.detail-byline__meta {
  color: var(--ds-text-muted);
  font-variant-numeric: tabular-nums;
}

/* =============== 原生 2px 细底线页签 =============== */
.detail-tabs {
  display: flex;
  align-items: stretch;
  gap: 22px;
  margin-top: 18px;
  border-bottom: 1px solid var(--ds-border-subtle);
}

.detail-tab {
  position: relative;
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 36px;
  padding: 0 2px;
  border: none;
  background: transparent;
  color: var(--ds-text-secondary);
  font: inherit;
  font-size: 13px;
  font-weight: 500;
  cursor: pointer;
  transition: color 140ms ease;

  &::after {
    content: '';
    position: absolute;
    left: 0;
    right: 0;
    bottom: -1px;
    height: 2px;
    background: transparent;
    transition: background-color 140ms ease;
  }

  &:hover:not(.is-active) {
    color: var(--ds-text-primary);
  }

  &.is-active {
    color: var(--ds-text-primary);
    font-weight: 600;

    &::after {
      background: var(--ds-brand);
    }
  }
}

.detail-tab__meta {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  color: var(--ds-text-muted);
  font-size: 12px;
  font-weight: 500;
}

.detail-tab__dot {
  opacity: 0.55;
}

.detail-tab__star {
  color: var(--detail-amber);
}

/* =============== 内容区（纯净阅读与评价） =============== */
.detail-pane {
  padding: 20px 28px 28px;
  display: flex;
  flex-direction: column;
  gap: 18px;
}

.detail-preview-stage {
  padding-bottom: 18px;
  border-bottom: 1px solid var(--ds-border-subtle);
}

.detail-preview-stage__bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 10px;
  color: var(--ds-text-muted);
  font-size: 12px;
}

.detail-preview-stage__ops {
  display: inline-flex;
  align-items: center;
  gap: 10px;
}

.detail-text-btn {
  padding: 2px 6px;
  border: none;
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-secondary);
  font: inherit;
  font-size: 12px;
  cursor: pointer;

  &:hover:not(:disabled) {
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }
}

.detail-preview-stage__state {
  display: flex;
  min-height: 112px;
  align-items: center;
  justify-content: center;
  gap: 8px;
  color: var(--ds-text-muted);
  font-size: 12.5px;

  &.is-error {
    color: var(--ds-error);
  }
}

.detail-shell-code {
  margin: 0;
  max-height: 220px;
  overflow: auto;
  padding: 12px 14px;
  border-radius: 6px;
  border: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-panel);
  color: var(--ds-text-secondary);
  font-size: 11.5px;
  line-height: 1.55;
  white-space: pre-wrap;
  word-break: break-all;
}

.detail-prose {
  min-width: 0;
}

/* =============== 模组 BepInEx 5 兼容与前置依赖检测区（平面分区 · 工业克制） =============== */
.detail-mod-compat {
  display: flex;
  flex-direction: column;
  gap: 10px;
  padding: 12px 14px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 6px;
  background: var(--ds-bg-panel);
}

.detail-mod-compat__head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 6px 12px;
}

.detail-mod-compat__title-row {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
}

.detail-mod-compat__title {
  color: var(--ds-text-primary);
  font-size: 12.5px;
  font-weight: 600;
}

.detail-mod-compat__shape {
  padding: 1px 6px;
  border: 1px solid var(--ds-border-default);
  border-radius: 4px;
  background: var(--ds-bg-shell);
  color: var(--ds-text-secondary);
  font-size: 11px;
  font-weight: 500;
  line-height: 1.45;

  &.is-multi {
    border-color: color-mix(in srgb, var(--ds-brand) 38%, var(--ds-border-default));
    background: color-mix(in srgb, var(--ds-brand) 9%, transparent);
    color: var(--ds-brand);
    font-weight: 600;
  }
}

.detail-mod-compat__stats {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  color: var(--ds-text-muted);
  font-size: 11.5px;
}

.detail-mod-compat__sep {
  opacity: 0.55;
}

.detail-mod-compat__buckets {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 5px 6px;
}

.compat-bucket-badge {
  display: inline-flex;
  align-items: center;
  height: 20px;
  padding: 0 7px;
  border: 1px solid var(--ds-border-default);
  border-radius: 4px;
  background: var(--ds-bg-shell);
  color: var(--ds-text-secondary);
  font-size: 11px;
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

.detail-mod-compat__config-hint {
  margin-left: 2px;
  color: var(--ds-text-muted);
  font-size: 11.5px;
}

.detail-mod-compat__deps {
  display: flex;
  flex-direction: column;
  padding-top: 8px;
  border-top: 1px solid var(--ds-border-subtle);
}

.compat-dep-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 6px 12px;
  padding: 5px 0;

  & + & {
    border-top: 1px dashed var(--ds-border-subtle);
  }
}

.compat-dep-row__main {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  min-width: 0;
  flex: 1 1 240px;
}

.compat-dep-kind {
  flex-shrink: 0;
  padding: 1px 5px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 3px;
  background: var(--ds-bg-shell);
  color: var(--ds-text-muted);
  font-size: 10.5px;
  line-height: 1.35;
}

.compat-dep-name {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--ds-text-primary);
  font-size: 12px;
}

.compat-dep-row__status {
  display: inline-flex;
  align-items: center;
  gap: 10px;
  flex-shrink: 0;
}

.compat-status {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font-size: 12px;
  font-weight: 500;
  white-space: nowrap;

  &.is-ok {
    color: var(--ds-res-on);
  }

  &.is-disabled {
    color: var(--ds-text-secondary);
  }

  &.is-missing {
    color: var(--ds-warning);
  }

  &.is-muted {
    color: var(--ds-text-muted);
    font-weight: 400;
  }
}

.compat-status__dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: currentColor;
  flex-shrink: 0;
}

.compat-status__src {
  font-style: normal;
  font-size: 11px;
  font-weight: 400;
  color: var(--ds-text-muted);
}

.compat-search-link {
  display: inline-flex;
  align-items: center;
  gap: 2px;
  padding: 2px 6px;
  border: 1px solid color-mix(in srgb, var(--ds-brand) 36%, var(--ds-border-default));
  border-radius: 4px;
  background: transparent;
  color: var(--ds-brand);
  font: inherit;
  font-size: 11.5px;
  font-weight: 500;
  cursor: pointer;
  white-space: nowrap;
  transition: background-color 140ms ease, border-color 140ms ease;

  &:hover {
    border-color: var(--ds-brand);
    background: var(--ds-active-bg);
  }
}

.detail-rich-body {
  font-size: 13.5px;
  line-height: 1.72;
}

.detail-empty-prose {
  margin: 0;
  color: var(--ds-text-muted);
  font-size: 13px;
  line-height: 1.65;
}

/* =============== 多版本更新日志垂直时间线（去卡片套框 · 工业极简） =============== */
.detail-timeline {
  margin: 0;
  padding: 2px 0 0;
  list-style: none;
  display: flex;
  flex-direction: column;
}

.timeline-entry {
  position: relative;
  padding: 0 0 24px 22px;

  &:last-child {
    padding-bottom: 4px;
  }

  &:not(:last-child)::before {
    content: '';
    position: absolute;
    left: 3px;
    top: 15px;
    bottom: 0;
    width: 1px;
    background: var(--ds-border-subtle);
  }
}

.timeline-entry__dot {
  position: absolute;
  left: 0;
  top: 7px;
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: var(--ds-border-strong);

  .timeline-entry.is-imported:not(.is-latest) & {
    background: var(--ds-res-on);
  }

  .timeline-entry.is-latest & {
    background: var(--ds-brand);
    box-shadow: 0 0 0 3px color-mix(in srgb, var(--ds-brand) 16%, transparent);
  }
}

.timeline-entry__head {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 4px 12px;
}

.timeline-entry__title-group {
  display: inline-flex;
  align-items: baseline;
  flex-wrap: wrap;
  gap: 8px;
  min-width: 0;
}

.timeline-entry__ver {
  color: var(--ds-text-primary);
  font-size: 14px;
  font-weight: 700;
  letter-spacing: -0.01em;
  line-height: 1.35;
}

.timeline-entry__flag {
  font-size: 11.5px;
  font-weight: 600;
  line-height: 1.2;
  white-space: nowrap;

  &.is-current {
    color: var(--ds-brand);
  }

  &.is-imported {
    color: var(--ds-res-on);
  }
}

.timeline-entry__meta {
  display: inline-flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 5px;
  color: var(--ds-text-muted);
  font-size: 12px;
  line-height: 1.4;
  font-variant-numeric: tabular-nums;
}

.timeline-entry__sep {
  opacity: 0.55;
}

.timeline-entry__body {
  margin-top: 7px;
  color: var(--ds-text-secondary);
  font-size: 13px;
  line-height: 1.72;
  white-space: pre-wrap;
  word-break: break-word;

  :deep(.community-emoji-text) {
    display: inline;
    white-space: pre-wrap;
  }

  :deep(.community-emoji) {
    width: 18px;
    height: 18px;
    vertical-align: -3.5px;
  }
}

.timeline-entry__empty {
  color: var(--ds-text-muted);
  font-size: 12.5px;
}

.detail-tags {
  display: flex;
  flex-wrap: wrap;
  gap: 6px 12px;
  padding-top: 2px;
}

.detail-tag {
  color: var(--ds-text-muted);
  font-size: 12px;
}

.detail-review-unavailable {
  padding: 32px 0;
  color: var(--ds-text-muted);
  font-size: 13px;
  text-align: center;
}

/* =============== 文件规格与校验 Popover =============== */
.detail-spec-popover {
  width: 264px;
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 2px;
}

.spec-row {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 12px;
  font-size: 12px;
}

.spec-row__key {
  color: var(--ds-text-muted);
  flex-shrink: 0;
}

.spec-row__val {
  color: var(--ds-text-primary);
  text-align: right;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.spec-sha {
  margin-top: 4px;
  padding-top: 8px;
  border-top: 1px solid var(--ds-border-subtle);
  display: flex;
  flex-direction: column;
  gap: 5px;
}

.spec-sha__head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  font-size: 11px;
  color: var(--ds-text-muted);
}

.spec-sha__copy {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 2px 6px;
  border: none;
  border-radius: 4px;
  background: transparent;
  color: var(--ds-brand);
  font: inherit;
  font-size: 11px;
  font-weight: 500;
  cursor: pointer;

  &:hover {
    background: var(--ds-hover-bg);
  }
}

.spec-sha__code {
  color: var(--ds-text-secondary);
  font-size: 11px;
  word-break: break-all;
}

/* =============== 底部固定 52px 吸底操作栏 =============== */
.detail-dock {
  flex-shrink: 0;
  height: 52px;
  padding: 0 20px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  border-top: 1px solid var(--ds-border-subtle);
  background: var(--detail-dock-bg);
}

.detail-dock__left,
.detail-dock__right {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
}

.dock-ghost-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 5px;
  height: 32px;
  padding: 0 9px;
  border: none;
  border-radius: 6px;
  background: transparent;
  color: var(--ds-text-secondary);
  font: inherit;
  font-size: 12.5px;
  font-weight: 500;
  cursor: pointer;
  white-space: nowrap;
  transition: background-color 140ms ease, color 140ms ease, transform 100ms ease-out;

  &:hover:not(:disabled) {
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }

  &:active:not(:disabled) {
    transform: scale(0.96);
  }

  &.is-icon-only {
    width: 32px;
    padding: 0;
  }

  &.is-active-tab {
    color: var(--ds-text-primary);
    background: var(--ds-hover-bg);
  }

  &.is-liked {
    color: var(--detail-like-rose);
  }

  &.is-popping .dock-heart-icon {
    animation: dock-heart-pop 240ms cubic-bezier(0.22, 1, 0.36, 1);
  }

  &:disabled {
    opacity: 0.45;
    cursor: not-allowed;
  }
}

@keyframes dock-heart-pop {
  0% { transform: scale(1); }
  45% { transform: scale(1.24); }
  100% { transform: scale(1); }
}

.dock-secondary-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 5px;
  height: 32px;
  padding: 0 11px;
  border: 1px solid var(--ds-border-default);
  border-radius: 6px;
  background: transparent;
  color: var(--ds-text-secondary);
  font: inherit;
  font-size: 12.5px;
  font-weight: 500;
  cursor: pointer;
  white-space: nowrap;
  transition: background-color 140ms ease, border-color 140ms ease, color 140ms ease, transform 100ms ease-out;

  &:hover:not(:disabled) {
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }

  &.is-active {
    border-color: color-mix(in srgb, var(--ds-brand) 42%, var(--ds-border-default));
    color: var(--ds-brand);
  }

  &:active:not(:disabled) {
    transform: scale(0.97);
  }

  &:disabled {
    opacity: 0.45;
    cursor: not-allowed;
  }
}

.dock-sync-state {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  margin-right: 4px;
  font-size: 12px;
  font-weight: 500;
  color: var(--ds-res-on);
  cursor: default;
  white-space: nowrap;

  &.is-updatable {
    color: var(--ds-warning);
  }
}

.dock-sync-state__dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: currentColor;
  flex-shrink: 0;
}

.dock-sync-tooltip {
  white-space: pre-line;
  font-size: 12px;
  line-height: 1.5;
}

.dock-primary-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 6px;
  height: 34px;
  padding: 0 16px;
  border: 1px solid var(--ds-brand);
  border-radius: 6px;
  background: var(--ds-brand);
  color: var(--ds-brand-contrast-text);
  font: inherit;
  font-size: 13px;
  font-weight: 600;
  cursor: pointer;
  white-space: nowrap;
  transition: background-color 140ms ease, border-color 140ms ease, color 140ms ease, transform 100ms ease-out, opacity 140ms ease;

  &:hover:not(:disabled) {
    background: var(--ds-brand-hover);
    border-color: var(--ds-brand-hover);
  }

  &:active:not(:disabled) {
    transform: scale(0.97);
  }

  &.is-reimport {
    background: transparent;
    border-color: var(--ds-border-default);
    color: var(--ds-text-primary);
    font-weight: 500;

    &:hover:not(:disabled) {
      background: var(--ds-hover-bg);
      border-color: var(--ds-border-strong);
    }
  }

  &:disabled {
    opacity: 0.48;
    cursor: not-allowed;
  }
}

/* =============== 封面原图灯箱 =============== */
.detail-cover-lightbox {
  position: fixed;
  inset: 0;
  z-index: 4200;
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 32px;
  background: rgb(4 7 14 / 0.84);
  cursor: zoom-out;
}

.detail-cover-lightbox__close {
  position: fixed;
  top: 18px;
  right: 18px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 34px;
  height: 34px;
  padding: 0;
  border: 1px solid rgb(255 255 255 / 0.18);
  border-radius: 6px;
  background: rgb(12 16 26 / 0.72);
  color: #fff;
  cursor: pointer;

  &:hover {
    background: rgb(12 16 26 / 0.92);
  }
}

.detail-cover-lightbox__img {
  max-width: min(92vw, 1280px);
  max-height: 86vh;
  border-radius: 6px;
  object-fit: contain;
  box-shadow: 0 24px 68px rgb(0 0 0 / 0.62);
  cursor: default;
}

.detail-lightbox-fade-enter-active,
.detail-lightbox-fade-leave-active {
  transition: opacity 180ms ease;
}

.detail-lightbox-fade-enter-from,
.detail-lightbox-fade-leave-to {
  opacity: 0;
}

@media (max-width: 720px) {
  .detail-header {
    padding: 0 18px;
  }

  .detail-pane {
    padding: 18px 18px 24px;
  }

  .detail-dock {
    padding: 0 12px;
  }

  .detail-title {
    font-size: 19px;
  }
}

@media (prefers-reduced-motion: reduce) {
  .detail-close-float,
  .detail-sticky-bar,
  .dock-ghost-btn,
  .dock-secondary-btn,
  .dock-primary-btn,
  .detail-changelog__chevron {
    transition: none;
  }

  .dock-ghost-btn.is-popping .dock-heart-icon {
    animation: none;
  }
}
</style>

<script setup lang="ts">
import {
  AlertCircle,
  AlertTriangle,
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  ChevronUp,
  ChevronsRight,
  Circle,
  FileArchive,
  FileCode2,
  Film,
  Image as ImageIcon,
  LocateFixed,
  Package,
  Plus,
  Save,
  Trash2,
  X,
} from '@lucide/vue'
import {computed, nextTick, onBeforeUnmount, ref, watch} from 'vue'
import {
  resolveInspectorAnchorCheck,
  useInspectorSectionNav,
  type InspectorAnchorItem,
} from '../../../composables/community/useInspectorSectionNav'
import {useForumCoverPresets} from '../../../composables/forum/useForumCoverPresets'
import type {
  ForumCoverTheme,
  ForumQuotaPreflight,
  ForumResolvedCoverState,
} from '../../../types/forum'
import {formatFileSize} from '../../../utils/format'
import type {MuteStatus} from '../../../types/cocreator'
import type {ModerationFeedback} from '../../../utils/moderation-feedback'
import type {StudioRevisionFeedback} from '../../../composables/community/useCreatorStudio'
import StudioCheckAlertRows from '../../community/studio/studio-check-alert-rows.vue'
import StudioCoverCarousel from '../../community/studio/studio-cover-carousel.vue'
import StudioInspectorAnchorRail from '../../community/studio/studio-inspector-anchor-rail.vue'
import type {
  DocAttachmentItem,
  DocPublishCheckItem,
  DocResourceKind,
  DocSelectableCategory,
  ForumPostDraftModel,
} from '../../../types/forum-editor'
import {resolveForumCategoryTone} from '../../../utils/forum/forum-interaction-meta'

// =============== 帖子编辑器右侧发布设置检查器 ===============
// 说明：与资源发布检查器共用同一套骨架（_studio-inspector.scss：左侧 36px 竖向分段锚点轨 + 右侧 300px 合并单列滚动区 + 底部折叠发布检查条）。
// 交互：将封面、板块、存储配额、附带资源台账与本地草稿合并在同一垂直滚动列中，通过左侧竖向分段器一键平滑滚动定位与滚动跟随；
//       封面区完整呈现 5 种封面状态并提供「上传裁剪 / 选官方预设 / 恢复自动」与蓝图深浅图纸一键切换。
// 边界：不捏造不存在的后端字段，每项配置和检查规则严格对齐 submitPost 校验逻辑；超额提交时自动滚动定位并高亮配额区。

type PostInspectorTab = 'publish' | 'attachments'
type LedgerGroupKey = Exclude<DocResourceKind, 'unknown'>

const props = withDefaults(defineProps<{
  readonly draft: ForumPostDraftModel
  readonly selectableCategories: DocSelectableCategory[]
  readonly activeCoverUrl: string
  readonly resolvedCoverState: ForumResolvedCoverState
  readonly recommendedGroup?: string
  readonly coverPresetModalOpen?: boolean
  readonly canRestoreCover: boolean
  readonly imageCount: number
  readonly maxImages: number
  readonly attachments?: DocAttachmentItem[]
  readonly quotaPreflight?: ForumQuotaPreflight
  readonly thunderstoreCount?: number
  readonly maxThunderstoreMods?: number
  readonly quotaHighlightToken?: number
  readonly videoLabel?: string
  readonly blueprintLabel?: string
  readonly modLabel?: string
  readonly saveLabel?: string
  readonly checks: DocPublishCheckItem[]
  readonly moderationFeedback?: ModerationFeedback | null
  readonly livePrecheck?: ModerationFeedback | null
  readonly revisionFeedback?: StudioRevisionFeedback | null
  readonly muteStatus?: MuteStatus | null
  readonly isEditing: boolean
  readonly isOverlay: boolean
}>(), {
  recommendedGroup: 'general',
  coverPresetModalOpen: false,
  attachments: () => [],
  thunderstoreCount: 0,
  maxThunderstoreMods: 100,
  quotaHighlightToken: 0,
  videoLabel: '',
  blueprintLabel: '',
  modLabel: '',
  saveLabel: '',
  moderationFeedback: null,
  livePrecheck: null,
  revisionFeedback: null,
  muteStatus: null,
})

const emit = defineEmits<{
  (event: 'close'): void
  (event: 'select-category', categoryId: number): void
  (event: 'pick-cover'): void
  (event: 'open-cover-presets'): void
  (event: 'select-cover-preset', id: string): void
  (event: 'change-cover-theme', theme: ForumCoverTheme): void
  (event: 'drop-cover-file', file: File): void
  (event: 'drop-cover-path', path: string): void
  (event: 'restore-cover'): void
  (event: 'remove-cover'): void
  (event: 'insert-images'): void
  (event: 'insert-video'): void
  (event: 'insert-blueprint'): void
  (event: 'insert-mod'): void
  (event: 'insert-save'): void
  (event: 'locate-attachment', slot: string): void
  (event: 'remove-attachment', item: DocAttachmentItem): void
  (event: 'save-draft'): void
}>()

// =============== 封面状态解析与 5 态展示文案 ===============
const {coverPresets} = useForumCoverPresets()

const activePresetItem = computed(() => {
  const id = props.resolvedCoverState.presetId
  if (!id) return null
  return coverPresets.value.find((item) => item.id === id) ?? null
})

const isManualCover = computed(() => (
  props.resolvedCoverState.mode === 'manual-upload' || props.resolvedCoverState.mode === 'manual-preset'
))

const coverSectionBadge = computed(() => {
  switch (props.resolvedCoverState.mode) {
    case 'manual-upload':
      return '自定义'
    case 'manual-preset':
      return '官方预选'
    case 'auto-first-image':
      return '自动 · 首图'
    case 'auto-blueprint':
      return props.resolvedCoverState.generating ? '绘制中…' : '自动 · 工程图'
    default:
      return '自动 · 官方'
  }
})

const coverStatusLine = computed(() => {
  const state = props.resolvedCoverState
  const presetName = activePresetItem.value?.name
  switch (state.mode) {
    case 'manual-upload':
      return state.bytes > 0
        ? `独立上传封面 · 约 ${formatFileSize(state.bytes)}`
        : '已保留原独立上传封面'
    case 'manual-preset':
      return presetName
        ? `官方预选 · ${presetName} · 不占空间`
        : '已选官方预选封面 · 不占空间'
    case 'auto-first-image':
      return '自动取自正文首图 · 不占额外空间'
    case 'auto-blueprint':
      if (state.generating) return '正在根据首份蓝图绘制 960×540 工程图…'
      return state.bytes > 0
        ? `自动取自蓝图工程图 · 约 ${formatFileSize(state.bytes)}`
        : '自动取自蓝图工程图'
    default:
      return presetName
        ? `自动套用 · ${presetName} · 不占空间`
        : '自动套用官方封面 · 不占空间'
  }
})

// =============== 面板状态、配额定位高亮、竖向锚点与分组折叠状态 ===============
const checklistExpanded = ref(false)
const reviewNoticeDismissed = ref(false)
const scrollRef = ref<HTMLElement | null>(null)
const coverCarouselRef = ref<InstanceType<typeof StudioCoverCarousel> | null>(null)
const categorySectionRef = ref<HTMLElement | null>(null)
const quotaSectionRef = ref<HTMLElement | null>(null)
const attachmentsSectionRef = ref<HTMLElement | null>(null)
const draftSectionRef = ref<HTMLElement | null>(null)
const quotaFlashActive = ref(false)
let quotaFlashTimer: ReturnType<typeof setTimeout> | null = null

const collapsedGroups = ref<Record<LedgerGroupKey, boolean>>({
  image: false,
  video: false,
  blueprint: false,
  mod: false,
  save: false,
})

watch(() => props.draft.editingPostId, () => {
  reviewNoticeDismissed.value = false
})

watch(() => props.quotaHighlightToken, (next, prev) => {
  if (next && next !== prev) {
    void focusQuotaSection()
  }
})

onBeforeUnmount(() => {
  if (quotaFlashTimer) clearTimeout(quotaFlashTimer)
})

const hasAttachmentsTab = computed(() => props.draft.bodyFormat === 'markdown')
const showMuteNotice = computed(() => Boolean(props.muteStatus?.muted))
const showInspectorRevisionNotice = computed(() => (
  Boolean(props.revisionFeedback) && !reviewNoticeDismissed.value
))
const showLivePrecheckHint = computed(() => (
  !props.moderationFeedback
  && Boolean(props.livePrecheck?.suggestions.length)
  && Boolean(props.draft.title.trim() || props.draft.body.trim() || props.isEditing)
))

watch(() => props.revisionFeedback, (next) => {
  if (next) reviewNoticeDismissed.value = false
})

watch(() => props.moderationFeedback, (next) => {
  if (next) checklistExpanded.value = true
})

const categorySelectOptions = computed(() => props.selectableCategories.map((item) => ({
  label: item.name,
  value: item.id,
})))

// =============== 存储配额派生指标 ===============
const hasQuota = computed(() => Boolean(props.quotaPreflight && props.quotaPreflight.limitBytes > 0))
const quotaExceeded = computed(() => Boolean(props.quotaPreflight?.exceeded))
const quotaOverBytes = computed(() => {
  const q = props.quotaPreflight
  if (!q || !q.exceeded) return 0
  return Math.max(0, q.projectedBytes - q.limitBytes)
})
const quotaPercent = computed(() => {
  const q = props.quotaPreflight
  if (!q || q.limitBytes <= 0) return 0
  return Math.min(100, Math.max(0, Math.round((q.projectedBytes / q.limitBytes) * 100)))
})

// =============== 附带资源分组台账 ===============
interface LedgerGroupView {
  readonly key: LedgerGroupKey
  readonly label: string
  readonly items: DocAttachmentItem[]
  readonly totalBytes: number
  readonly countText: string
  readonly canAdd: boolean
}

const takenDownAttachments = computed(() => (
  props.attachments.filter((item) => item.isTakenDown)
))

const ledgerGroups = computed<LedgerGroupView[]>(() => {
  const byKind: Record<LedgerGroupKey, DocAttachmentItem[]> = {
    image: [],
    video: [],
    blueprint: [],
    mod: [],
    save: [],
  }
  for (const item of props.attachments) {
    if (item.isTakenDown) continue
    if (item.kind !== 'unknown') {
      byKind[item.kind].push(item)
    }
  }

  const sumBytes = (list: DocAttachmentItem[]): number => (
    list.reduce((total, item) => total + (item.quotaFree ? 0 : Math.max(0, item.sizeBytes ?? 0)), 0)
  )

  const finiteImages = Number.isFinite(props.maxImages)

  return [
    {
      key: 'image',
      label: '图片',
      items: byKind.image,
      totalBytes: sumBytes(byKind.image),
      countText: finiteImages ? `${props.imageCount}/${props.maxImages}` : `${byKind.image.length}`,
      canAdd: !finiteImages || props.imageCount < props.maxImages,
    },
    {
      key: 'video',
      label: '视频',
      items: byKind.video,
      totalBytes: sumBytes(byKind.video),
      countText: `${byKind.video.length}`,
      canAdd: true,
    },
    {
      key: 'blueprint',
      label: '蓝图',
      items: byKind.blueprint,
      totalBytes: sumBytes(byKind.blueprint),
      countText: `${byKind.blueprint.length}`,
      canAdd: true,
    },
    {
      key: 'mod',
      label: '模组',
      items: byKind.mod,
      totalBytes: sumBytes(byKind.mod),
      countText: `${byKind.mod.length}`,
      canAdd: true,
    },
    {
      key: 'save',
      label: '存档',
      items: byKind.save,
      totalBytes: sumBytes(byKind.save),
      countText: `${byKind.save.length}`,
      canAdd: true,
    },
  ]
})

const totalAttachmentCount = computed(() => props.attachments.length)

function toggleLedgerGroup(key: LedgerGroupKey): void {
  collapsedGroups.value = {
    ...collapsedGroups.value,
    [key]: !collapsedGroups.value[key],
  }
}

function emitInsertByKind(key: LedgerGroupKey): void {
  if (props.draft.submitting) return
  if (key === 'image') emit('insert-images')
  else if (key === 'video') emit('insert-video')
  else if (key === 'blueprint') emit('insert-blueprint')
  else if (key === 'mod') emit('insert-mod')
  else if (key === 'save') emit('insert-save')
}

function formatAttachmentSize(item: DocAttachmentItem): string {
  if (item.quotaFree) return '不占空间'
  if (typeof item.sizeBytes === 'number' && item.sizeBytes > 0) {
    return formatFileSize(item.sizeBytes)
  }
  return ''
}

// =============== 发布检查摘要、竖向分段导航与定位跳转 ===============
const passedCount = computed(() => props.checks.filter((item) => item.status === 'ok').length)
const hasErrorCheck = computed(() => props.checks.some((item) => item.status === 'error'))
const checkTrayAlertsCount = computed(() => (
  Number(showMuteNotice.value)
  + Number(showInspectorRevisionNotice.value)
  + Number(Boolean(props.moderationFeedback))
  + Number(showLivePrecheckHint.value)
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

const anchorItems = computed<InspectorAnchorItem[]>(() => {
  const list: InspectorAnchorItem[] = [
    {
      key: 'cover',
      label: '封面',
      tooltip: '封面图',
      ...resolveInspectorAnchorCheck(props.checks, 'cover'),
    },
    {
      key: 'category',
      label: '板块',
      tooltip: '发布板块',
      ...resolveInspectorAnchorCheck(props.checks, 'category'),
    },
  ]
  if (hasAttachmentsTab.value && hasQuota.value && props.quotaPreflight) {
    list.push({
      key: 'quota',
      label: '配额',
      tooltip: '存储配额',
      ...resolveInspectorAnchorCheck(props.checks, 'quota', quotaExceeded.value, '存储空间已超出上限'),
    })
  }
  if (hasAttachmentsTab.value) {
    list.push({
      key: 'attachments',
      label: '附带',
      tooltip: '附带资源台账',
      badge: totalAttachmentCount.value > 0 ? totalAttachmentCount.value : undefined,
      ...resolveInspectorAnchorCheck(
        props.checks,
        'resources',
        takenDownAttachments.value.length > 0,
        `包含 ${takenDownAttachments.value.length} 项已下架资源，需移除后再提交`,
      ),
    })
  }
  if (!props.isEditing) {
    list.push({key: 'draft', label: '草稿', tooltip: '本地草稿'})
  }
  if (props.draft.loadingEditDetail) {
    return list.map(({key, label, tooltip}) => ({key, label, tooltip}))
  }
  return list
})

function resolveAnchorElement(key: string): HTMLElement | null {
  if (key === 'cover') return coverCarouselRef.value?.sectionRef ?? null
  if (key === 'category') return categorySectionRef.value
  if (key === 'quota') return quotaSectionRef.value
  if (key === 'attachments') return attachmentsSectionRef.value
  if (key === 'draft') return draftSectionRef.value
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

async function focusQuotaSection(): Promise<void> {
  const key = hasQuota.value && props.quotaPreflight ? 'quota' : 'attachments'
  await scrollToAnchor(key, {pulse: false})
  quotaFlashActive.value = false
  await nextTick()
  quotaFlashActive.value = true
  if (quotaFlashTimer) clearTimeout(quotaFlashTimer)
  quotaFlashTimer = setTimeout(() => {
    quotaFlashActive.value = false
  }, 1500)
}

function handleCheckRowClick(item: DocPublishCheckItem): void {
  checklistExpanded.value = false
  if (item.key === 'quota') {
    void focusQuotaSection()
    return
  }
  if (item.key === 'resources') {
    void scrollToAnchor('attachments')
    return
  }
  if (item.key === 'category') {
    void scrollToAnchor('category')
  }
}

defineExpose({
  focusQuotaSection,
  scrollToAnchor,
  setActiveTab: (tab: PostInspectorTab) => {
    void scrollToAnchor(tab === 'attachments' ? 'attachments' : 'cover')
  },
})
</script>

<template>
  <!-- ~ 右侧帖子发布设置检查器 -->
  <!-- * 说明：与资源设置检查器保持统一骨架（左侧 36px 竖向分段锚点轨 + 右侧 300px 合并单列滚动区 + 底部折叠发布检查条） -->
  <!-- * 交互：支持竖向分段一键平滑滚动与滚动高亮跟随、切换板块、拖拽或选官方预设封面、切换蓝图工程图深浅底色、查看实时存储配额与附带资源台账 -->
  <!-- * 依赖：_studio-inspector.scss、StudioInspectorAnchorRail、ForumPostDraftModel、ForumResolvedCoverState 与 ForumQuotaPreflight -->
  <!-- * 边界：窄窗口以浮层模式展示；旧版纯文本帖隐藏「配额」与「附带」分区；超配额时提供醒目告警与一键定位高亮 -->
  <aside
    class="studio-inspector-rail"
    :class="{'is-overlay': isOverlay}"
    aria-label="发布设置面板"
    data-tour="studio-post-inspector"
  >
    <StudioInspectorAnchorRail
      :items="anchorItems"
      :active-key="draft.loadingEditDetail ? 'cover' : activeAnchorKey"
      :inert="draft.loadingEditDetail"
      aria-label="帖子设置分区导航"
      @select="handleSelectAnchor"
    />

    <div class="inspector-main">
      <header class="inspector-head">
        <span class="inspector-title">发布设置</span>

        <n-tooltip placement="left">
          <template #trigger>
            <button
              type="button"
              class="inspector-close-btn"
              :aria-label="isOverlay ? '关闭发布设置' : '收起发布设置栏'"
              @click="emit('close')"
            >
              <X v-if="isOverlay" :size="15" :stroke-width="1.9" />
              <ChevronsRight v-else :size="15" :stroke-width="1.9" />
            </button>
          </template>
          {{ isOverlay ? '关闭面板' : '收起发布设置' }}
        </n-tooltip>
      </header>

      <div ref="scrollRef" class="inspector-scroll" :aria-busy="draft.loadingEditDetail">
        <!-- ~ 置顶封面静态轮播区（与资源发布检查器共用组件并像素级对齐） -->
        <section v-if="draft.loadingEditDetail" class="inspector-section cover-placeholder" aria-hidden="true">
          <div class="section-head">
            <h3>封面图</h3>
            <span class="ds-skel ds-skel-soft h-[19px] w-14" />
          </div>
          <div class="cover-placeholder-frame ds-skel ds-skel-soft ds-skel-round" />
          <span class="ds-skel ds-skel-soft my-0.5 h-3 w-24" />
        </section>
        <StudioCoverCarousel
          v-else
          ref="coverCarouselRef"
          :class="{'is-anchor-pulse': pulsedAnchorKey === 'cover'}"
          :presets="coverPresets"
          :recommended-group="recommendedGroup"
          :selected-preset-id="resolvedCoverState.mode === 'manual-preset' ? resolvedCoverState.presetId : ''"
          :auto-preset-id="resolvedCoverState.mode === 'auto-preset' ? resolvedCoverState.presetId : ''"
          :custom-cover-url="resolvedCoverState.mode === 'manual-preset' || resolvedCoverState.mode === 'auto-preset' ? '' : activeCoverUrl"
          :is-custom-cover="resolvedCoverState.mode === 'manual-upload'"
          :badge-text="coverSectionBadge"
          :badge-highlight="isManualCover"
          :status-line="coverStatusLine"
          :generating="resolvedCoverState.mode === 'auto-blueprint' && resolvedCoverState.generating"
          :show-blueprint-theme-switch="resolvedCoverState.mode === 'auto-blueprint'"
          :blueprint-theme="draft.autoBlueprintCoverTheme"
          :show-clear-button="isManualCover"
          clear-label="恢复自动"
          clear-icon="reset"
          :can-restore-cover="canRestoreCover"
          restore-label="恢复帖子原有封面"
          :disabled="draft.submitting"
          :preset-modal-open="coverPresetModalOpen"
          @pick-cover="emit('pick-cover')"
          @drop-cover-file="emit('drop-cover-file', $event)"
          @drop-cover-path="emit('drop-cover-path', $event)"
          @select-preset="emit('select-cover-preset', $event)"
          @open-all-presets="emit('open-cover-presets')"
          @clear-cover="emit('remove-cover')"
          @restore-cover="emit('restore-cover')"
          @change-blueprint-theme="emit('change-cover-theme', $event)"
        />

        <section
          ref="categorySectionRef"
          class="inspector-section"
          :class="{'is-anchor-pulse': pulsedAnchorKey === 'category'}"
          aria-label="发布板块"
        >
          <div class="section-head">
            <h3>发布板块</h3>
            <span class="section-req">必选</span>
          </div>

          <div
            v-if="draft.loadingEditDetail"
            class="category-grid"
            aria-hidden="true"
          >
            <span v-if="selectableCategories.length > 8" class="ds-skel ds-skel-soft h-7 w-full" />
            <span
              v-for="index in selectableCategories.length <= 8 ? selectableCategories.length || 4 : 0"
              :key="index"
              class="ds-skel ds-skel-soft ds-skel-round h-7 w-14"
            />
          </div>

          <div
            v-else-if="selectableCategories.length <= 8"
            class="category-grid"
            role="radiogroup"
            aria-label="选择帖子发布板块"
          >
            <button
              v-for="cat in selectableCategories"
              :key="cat.id"
              type="button"
              role="radio"
              class="cat-option"
              :class="{
                'is-selected': draft.categoryId === cat.id,
                'is-disabled-orig': cat.disabledHint,
              }"
              :aria-checked="draft.categoryId === cat.id"
              :disabled="draft.submitting"
              @click="emit('select-category', cat.id)"
            >
              <i class="cat-dot" :class="resolveForumCategoryTone(cat)" aria-hidden="true" />
              <span class="cat-name">{{ cat.name }}</span>
            </button>
          </div>

          <n-select
            v-else
            :value="draft.categoryId"
            :options="categorySelectOptions"
            size="small"
            placeholder="选择发布板块"
            :disabled="draft.submitting"
            @update:value="(val: number) => emit('select-category', val)"
          />
        </section>

        <!-- ~ 存储配额进度条与超额告警区块（仅 Markdown 帖子，与资源发布统一合并在单列中） -->
        <section
          v-if="hasAttachmentsTab && hasQuota && quotaPreflight"
          ref="quotaSectionRef"
          class="inspector-section quota-section"
          :class="{
            'is-flash': quotaFlashActive && !draft.loadingEditDetail,
            'is-exceeded': quotaExceeded && !draft.loadingEditDetail,
            'is-anchor-pulse': pulsedAnchorKey === 'quota',
          }"
          aria-label="存储配额"
        >
          <div class="quota-block">
            <div class="section-head">
              <h3>存储配额</h3>
              <span v-if="draft.loadingEditDetail" class="ds-skel ds-skel-soft h-3 w-24" aria-hidden="true" />
              <span v-else class="section-hint type-mono" :class="{'is-over': quotaExceeded}">
                {{ formatFileSize(quotaPreflight.projectedBytes) }} / {{ formatFileSize(quotaPreflight.limitBytes) }}
              </span>
            </div>

            <div v-if="draft.loadingEditDetail" class="quota-bar ds-skel ds-skel-soft" aria-hidden="true" />
            <div v-else class="quota-bar" role="progressbar" :aria-valuenow="quotaPercent" aria-valuemin="0" aria-valuemax="100">
              <div
                class="quota-bar__fill"
                :class="{'is-high': quotaPercent >= 85 && !quotaExceeded, 'is-over': quotaExceeded}"
                :style="{width: `${quotaExceeded ? 100 : quotaPercent}%`}"
              />
            </div>

            <div v-if="draft.loadingEditDetail" class="quota-breakdown" aria-hidden="true">
              <span class="ds-skel ds-skel-soft h-3 w-20" />
              <span class="ds-skel ds-skel-soft h-3 w-24" />
            </div>
            <div v-else class="quota-breakdown type-mono">
              <span class="quota-chip">已用 {{ formatFileSize(quotaPreflight.usedBytes) }}</span>
              <span v-if="quotaPreflight.pendingBytes > 0" class="quota-chip is-add">
                本次 +{{ formatFileSize(quotaPreflight.pendingBytes) }}
              </span>
              <span v-if="quotaPreflight.removedBytes > 0" class="quota-chip is-free">
                释放 -{{ formatFileSize(quotaPreflight.removedBytes) }}
              </span>
              <span v-if="quotaExceeded" class="quota-chip is-over">
                超出 {{ formatFileSize(quotaOverBytes) }}
              </span>
              <span v-else class="quota-chip is-remain">
                剩余 {{ formatFileSize(quotaPreflight.remainingBytes) }}
              </span>
            </div>

            <div v-if="quotaExceeded && !draft.loadingEditDetail" class="field-audit-line is-error" role="alert">
              <AlertCircle :size="12.5" aria-hidden="true" />
              <span>
                预计超出存储空间 {{ formatFileSize(quotaOverBytes) }}，请移除下方部分附件或清理旧帖后再提交。
              </span>
            </div>
          </div>
        </section>

        <!-- ~ 附带资源分组台账（仅 Markdown 帖子，图片 / 视频 / 蓝图 / 模组 / 存档可展开清单） -->
        <section
          v-if="hasAttachmentsTab"
          ref="attachmentsSectionRef"
          class="inspector-section"
          :class="{'is-anchor-pulse': pulsedAnchorKey === 'attachments'}"
          aria-label="正文附带资源台账"
        >
          <div class="section-head">
            <h3>附带资源台账</h3>
            <span v-if="draft.loadingEditDetail" class="ds-skel ds-skel-soft h-3 w-10" aria-hidden="true" />
            <span v-else class="section-hint type-mono">共 {{ totalAttachmentCount }} 项</span>
          </div>

          <!-- 已下架占位警示分组 -->
          <div v-if="!draft.loadingEditDetail && takenDownAttachments.length > 0" class="ledger-takedown-box">
            <div class="takedown-head">
              <AlertTriangle :size="12.5" aria-hidden="true" />
              <span>待移除的已下架资源（{{ takenDownAttachments.length }}）</span>
            </div>
            <ul class="ledger-item-list">
              <li v-for="item in takenDownAttachments" :key="item.slot" class="ledger-item-row is-warning">
                <div class="ledger-item-body" @click="emit('locate-attachment', item.slot)">
                  <span class="ledger-item-name" :title="item.label">{{ item.label }}</span>
                  <span class="ledger-item-meta">需移除后再提交</span>
                </div>
                <div class="ledger-item-ops">
                  <button
                    type="button"
                    class="ledger-op-btn"
                    title="定位到正文"
                    aria-label="定位到正文"
                    @click="emit('locate-attachment', item.slot)"
                  >
                    <LocateFixed :size="12" />
                  </button>
                  <button
                    type="button"
                    class="ledger-op-btn is-danger"
                    title="移除"
                    aria-label="移除"
                    :disabled="draft.submitting"
                    @click="emit('remove-attachment', item)"
                  >
                    <Trash2 :size="12" />
                  </button>
                </div>
              </li>
            </ul>
          </div>

          <div v-if="draft.loadingEditDetail" class="resource-ledger" aria-hidden="true">
            <div v-for="group in ledgerGroups" :key="group.key" class="ledger-group">
              <div class="ledger-group-head ledger-placeholder-row">
                <div class="flex min-w-0 items-center gap-2">
                  <span class="ds-skel ds-skel-soft size-3.5" />
                  <span class="ds-skel h-3 w-9" />
                </div>
                <span class="ds-skel ds-skel-soft h-3 w-8" />
              </div>
            </div>
          </div>
          <div v-else class="resource-ledger">
            <div
              v-for="group in ledgerGroups"
              :key="group.key"
              class="ledger-group"
              :class="{'has-items': group.items.length > 0}"
            >
              <div class="ledger-group-head">
                <button
                  type="button"
                  class="ledger-group-toggle"
                  :disabled="group.items.length === 0"
                  :aria-expanded="group.items.length > 0 && !collapsedGroups[group.key]"
                  @click="group.items.length > 0 && toggleLedgerGroup(group.key)"
                >
                  <span class="group-chevron" aria-hidden="true">
                    <template v-if="group.items.length > 0">
                      <ChevronRight v-if="collapsedGroups[group.key]" :size="12" />
                      <ChevronDown v-else :size="12" />
                    </template>
                  </span>
                  <ImageIcon v-if="group.key === 'image'" :size="13.5" class="ledger-icon" />
                  <Film v-else-if="group.key === 'video'" :size="13.5" class="ledger-icon" />
                  <FileCode2 v-else-if="group.key === 'blueprint'" :size="13.5" class="ledger-icon" />
                  <Package v-else-if="group.key === 'mod'" :size="13.5" class="ledger-icon" />
                  <FileArchive v-else :size="13.5" class="ledger-icon" />
                  <span class="ledger-label">{{ group.label }}</span>
                  <span class="ledger-count type-mono" :class="{'is-active': group.items.length > 0}">
                    {{ group.countText }}
                  </span>
                  <span v-if="group.totalBytes > 0" class="ledger-group-size type-mono">
                    {{ formatFileSize(group.totalBytes) }}
                  </span>
                </button>

                <button
                  type="button"
                  class="ledger-btn"
                  :disabled="draft.submitting || !group.canAdd"
                  @click="emitInsertByKind(group.key)"
                >
                  <Plus :size="11.5" aria-hidden="true" />
                  <span>添加</span>
                </button>
              </div>

              <ul
                v-if="group.items.length > 0 && !collapsedGroups[group.key]"
                class="ledger-item-list"
              >
                <li
                  v-for="item in group.items"
                  :key="item.slot"
                  class="ledger-item-row"
                >
                  <div
                    class="ledger-item-body"
                    :title="`点击定位：${item.label}`"
                    @click="emit('locate-attachment', item.slot)"
                  >
                    <div v-if="item.kind === 'image' && item.previewUrl" class="ledger-item-thumb">
                      <img :src="item.previewUrl" :alt="item.label" draggable="false" />
                    </div>
                    <div class="ledger-item-copy">
                      <span class="ledger-item-name">{{ item.label }}</span>
                      <div class="ledger-item-meta">
                        <span class="ledger-source-tag">{{ item.sourceLabel || (item.isRemote ? '已上传' : '本地') }}</span>
                        <span v-if="formatAttachmentSize(item)" class="ledger-size-text type-mono">
                          {{ formatAttachmentSize(item) }}
                        </span>
                      </div>
                    </div>
                  </div>

                  <div class="ledger-item-ops">
                    <button
                      v-if="item.referenced"
                      type="button"
                      class="ledger-op-btn"
                      title="定位到正文对应块"
                      aria-label="定位到正文对应块"
                      @click="emit('locate-attachment', item.slot)"
                    >
                      <LocateFixed :size="12" />
                    </button>
                    <button
                      type="button"
                      class="ledger-op-btn is-danger"
                      title="移除此附件"
                      aria-label="移除此附件"
                      :disabled="draft.submitting"
                      @click="emit('remove-attachment', item)"
                    >
                      <Trash2 :size="12" />
                    </button>
                  </div>
                </li>
              </ul>
            </div>
          </div>

          <p v-if="!draft.loadingEditDetail && thunderstoreCount > 0" class="ts-limit-note type-mono">
            Thunderstore 引用 {{ thunderstoreCount }} / {{ maxThunderstoreMods }} · 不占存储空间
          </p>
        </section>

        <section
          v-if="!isEditing && !draft.loadingEditDetail"
          ref="draftSectionRef"
          class="inspector-section"
          :class="{'is-anchor-pulse': pulsedAnchorKey === 'draft'}"
          aria-label="本地草稿状态"
        >
          <div class="section-head">
            <h3>本地草稿</h3>
            <span v-if="draft.localDraftId > 0" class="section-hint type-mono">#{{ draft.localDraftId }}</span>
          </div>
          <p class="draft-note">
            {{ draft.localDraftId > 0 ? '已关联本地草稿箱条目，按 Ctrl+S 可随时更新保存。' : '草稿仅保存在本机，不占用社区托管配额。' }}
          </p>
          <n-button
            size="small"
            secondary
            block
            :loading="draft.savingDraft"
            :disabled="draft.submitting || draft.croppingCover"
            @click="emit('save-draft')"
          >
            <template #icon><Save :size="13" /></template>
            {{ draft.localDraftId > 0 ? '更新本地草稿' : '保存到草稿箱' }}
          </n-button>
        </section>
      </div>

      <!-- 底部固定发布检查折叠条（与检查项共用同一套平铺行样式，收拢自检、提示、警告、禁言与审核回复） -->
      <footer class="inspector-check-footer" data-tour="studio-post-check-footer">
        <div
          v-if="!draft.loadingEditDetail"
          class="check-tray-collapse"
          :class="{'is-open': checklistExpanded}"
          :aria-hidden="!checklistExpanded"
        >
          <div class="check-tray-inner">
            <div class="check-tray">
              <StudioCheckAlertRows
                :mute-status="muteStatus"
                :show-revision-notice="showInspectorRevisionNotice"
                :revision-feedback="revisionFeedback"
                :fallback-revision-reason="draft.editingReviewReason"
                :moderation-feedback="moderationFeedback"
                :show-live-precheck="showLivePrecheckHint"
                :live-precheck="livePrecheck"
                @dismiss-revision="reviewNoticeDismissed = true"
              />

              <ul class="check-tray-list">
                <li v-for="item in checks" :key="item.key">
                  <button
                    type="button"
                    class="check-tray-row is-clickable"
                    :class="`is-${item.status}`"
                    :tabindex="checklistExpanded ? 0 : -1"
                    @click="handleCheckRowClick(item)"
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

        <div v-if="draft.loadingEditDetail" class="check-footer-trigger check-footer-placeholder" aria-hidden="true">
          <span class="check-footer-left">
            <span class="ds-skel ds-skel-circle size-3.5" />
            <span>发布检查</span>
          </span>
          <span class="ds-skel ds-skel-soft h-3 w-9" />
        </div>
        <button
          v-else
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

.studio-inspector-rail.is-overlay {
  max-width: 100%;
}

.cover-placeholder {
  gap: 8px;
}

.cover-placeholder-frame {
  width: 100%;
  aspect-ratio: 16 / 9;
  border: 1px solid var(--ds-border-subtle);
}

.check-footer-placeholder {
  cursor: default;
  pointer-events: none;
}

.ledger-placeholder-row {
  min-height: 32px;
  padding-inline: 18px 6px;
}

.tab-badge-count {
  font-size: 10.5px;
  color: var(--ds-text-muted);
  font-variant-numeric: tabular-nums;
}

.category-grid {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.cat-option {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 28px;
  max-width: 100%;
  padding: 0 10px;
  border-radius: 4px;
  border: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-panel-elevated);
  color: var(--ds-text-secondary);
  font: inherit;
  font-size: 12.5px;
  cursor: pointer;
  transition: border-color 140ms ease, background-color 140ms ease, color 140ms ease;

  &:hover:not(:disabled) {
    border-color: var(--ds-border-default);
    color: var(--ds-text-primary);
  }

  &.is-selected {
    border-color: var(--ds-brand);
    background: var(--ds-active-bg);
    color: var(--ds-brand);
    font-weight: 600;
  }

  &.is-disabled-orig {
    border-style: dashed;
  }

  &:disabled {
    opacity: 0.45;
    cursor: not-allowed;
  }
}

.cat-dot {
  width: 3px;
  height: 11px;
  border-radius: 1px;
  flex-shrink: 0;

  &.tone-brand { background: var(--ds-brand); }
  &.tone-emerald { background: var(--ds-res-on); }
  &.tone-gold { background: var(--ds-folder-accent); }
  &.tone-muted { background: var(--ds-text-muted); }
}

.cat-name {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.draft-note {
  margin: 0;
  font-size: 11.5px;
  line-height: 1.55;
  color: var(--ds-text-muted);
}

// =============== 存储配额区块（复用 studio-resource-inspector.vue 视觉模式） ===============
.quota-section {
  transition: background-color 220ms ease, box-shadow 220ms ease;

  &.is-exceeded {
    background: color-mix(in srgb, var(--ds-error-bg) 42%, transparent);
  }

  &.is-flash {
    animation: quota-focus-flash 1.4s ease;
  }
}

@keyframes quota-focus-flash {
  0% {
    box-shadow: inset 0 0 0 1.5px var(--ds-error);
    background: var(--ds-error-bg);
  }
  100% {
    box-shadow: inset 0 0 0 1.5px transparent;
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
  transition: width 180ms ease, background-color 160ms ease;

  &.is-high {
    background: var(--ds-warning);
  }

  &.is-over {
    background: var(--ds-error);
  }
}

.quota-breakdown {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 4px 10px;
  font-size: 10.5px;
  color: var(--ds-text-muted);
  font-variant-numeric: tabular-nums;
}

.quota-chip {
  white-space: nowrap;

  &.is-add {
    color: var(--ds-text-primary);
    font-weight: 500;
  }

  &.is-free {
    color: var(--ds-success);
    font-weight: 500;
  }

  &.is-over {
    color: var(--ds-error);
    font-weight: 600;
  }
}

.field-audit-line {
  display: flex;
  align-items: flex-start;
  gap: 6px;
  padding: 7px 9px;
  border-radius: 4px;
  border: 1px solid var(--ds-error-border);
  background: var(--ds-error-bg);
  color: var(--ds-error);
  font-size: 11px;
  line-height: 1.5;

  svg {
    margin-top: 2px;
    flex-shrink: 0;
  }
}

.audit-copy {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 3px;
}

.inline-jump-link {
  padding: 0;
  border: none;
  background: transparent;
  color: var(--ds-error);
  font: inherit;
  font-size: 11px;
  font-weight: 600;
  text-decoration: underline;
  cursor: pointer;

  &:hover {
    opacity: 0.85;
  }
}

// =============== 分组附带资源台账 ===============
.ledger-takedown-box {
  display: flex;
  flex-direction: column;
  gap: 4px;
  padding: 7px 8px;
  border-radius: 4px;
  border: 1px solid var(--ds-warning-border);
  background: var(--ds-warning-bg);
}

.takedown-head {
  display: flex;
  align-items: center;
  gap: 5px;
  font-size: 11.5px;
  font-weight: 600;
  color: var(--ds-warning);
}

.resource-ledger {
  display: flex;
  flex-direction: column;
}

.ledger-group {
  border-bottom: 1px solid var(--ds-border-subtle);
  padding: 5px 0;

  &:first-child {
    padding-top: 0;
  }

  &:last-child {
    border-bottom: none;
    padding-bottom: 0;
  }
}

.ledger-group-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 6px;
  min-height: 28px;
}

.ledger-group-toggle {
  flex: 1;
  min-width: 0;
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 2px 0;
  border: none;
  background: transparent;
  color: var(--ds-text-primary);
  font: inherit;
  text-align: left;
  cursor: pointer;

  &:disabled {
    cursor: default;
  }

  &:hover:not(:disabled) .ledger-label {
    color: var(--ds-brand);
  }
}

.group-chevron {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 12px;
  color: var(--ds-text-muted);
  flex-shrink: 0;
}

.ledger-icon {
  color: var(--ds-text-secondary);
  flex-shrink: 0;
}

.ledger-label {
  font-size: 12px;
  font-weight: 600;
  color: var(--ds-text-primary);
  flex-shrink: 0;
  transition: color 130ms ease;
}

.ledger-count {
  font-size: 11px;
  color: var(--ds-text-muted);
  font-variant-numeric: tabular-nums;

  &.is-active {
    color: var(--ds-brand);
    font-weight: 600;
  }
}

.ledger-group-size {
  margin-left: auto;
  font-size: 10.5px;
  color: var(--ds-text-muted);
  font-variant-numeric: tabular-nums;
  white-space: nowrap;
}

.ledger-btn {
  display: inline-flex;
  align-items: center;
  gap: 2px;
  height: 22px;
  padding: 0 6px;
  border: 1px solid transparent;
  border-radius: 3px;
  background: transparent;
  color: var(--ds-text-secondary);
  font: inherit;
  font-size: 11px;
  font-weight: 500;
  cursor: pointer;
  flex-shrink: 0;
  transition: border-color 140ms ease, background-color 140ms ease, color 140ms ease;

  &:hover:not(:disabled) {
    border-color: var(--ds-border-subtle);
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }

  &:disabled {
    opacity: 0.4;
    cursor: not-allowed;
  }
}

.ledger-item-list {
  list-style: none;
  margin: 4px 0 2px;
  padding: 0 0 0 12px;
  display: flex;
  flex-direction: column;
  gap: 3px;
  max-height: 168px;
  overflow-y: auto;
  scrollbar-width: thin;
  scrollbar-color: var(--ds-border-default) transparent;
}

.ledger-item-row {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 4px 5px;
  border-radius: 3px;
  background: var(--ds-bg-panel-elevated);
  border: 1px solid var(--ds-border-subtle);
  transition: border-color 130ms ease, background-color 130ms ease;

  &:hover {
    border-color: var(--ds-border-default);
    background: var(--ds-hover-bg);
  }

  &.is-warning {
    border-color: var(--ds-warning-border);
    background: var(--ds-bg-panel-elevated);
  }
}

.ledger-item-body {
  flex: 1;
  min-width: 0;
  display: flex;
  align-items: center;
  gap: 6px;
  cursor: pointer;
}

.ledger-item-thumb {
  width: 24px;
  height: 24px;
  border-radius: 2px;
  overflow: hidden;
  flex-shrink: 0;
  background: var(--ds-bg-panel);

  img {
    display: block;
    width: 100%;
    height: 100%;
    object-fit: cover;
  }
}

.ledger-item-copy {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 1px;
}

.ledger-item-name {
  font-size: 11.5px;
  font-weight: 500;
  line-height: 1.3;
  color: var(--ds-text-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.ledger-item-meta {
  display: flex;
  align-items: center;
  gap: 5px;
  font-size: 10px;
  line-height: 1.25;
  color: var(--ds-text-muted);
}

.ledger-source-tag {
  padding: 0 4px;
  border-radius: 2px;
  background: var(--ds-hover-bg);
  color: var(--ds-text-secondary);
  white-space: nowrap;
}

.ledger-size-text {
  white-space: nowrap;
  font-variant-numeric: tabular-nums;
}

.ledger-item-ops {
  display: inline-flex;
  align-items: center;
  gap: 2px;
  flex-shrink: 0;
}

.ledger-op-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 20px;
  height: 20px;
  padding: 0;
  border: none;
  border-radius: 3px;
  background: transparent;
  color: var(--ds-text-muted);
  cursor: pointer;
  transition: background-color 120ms ease, color 120ms ease;

  &:hover:not(:disabled) {
    background: var(--ds-bg-panel);
    color: var(--ds-text-primary);
  }

  &.is-danger:hover:not(:disabled) {
    background: var(--ds-error-bg);
    color: var(--ds-error);
  }

  &:disabled {
    opacity: 0.4;
    cursor: not-allowed;
  }
}

.ts-limit-note {
  margin: 0;
  font-size: 10.5px;
  color: var(--ds-text-muted);
}
</style>

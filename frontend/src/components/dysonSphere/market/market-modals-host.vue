<script setup lang="ts">
import {computed, ref, watch} from 'vue'
import type {useResourceMarket} from '../../../composables/dysonSphere/useResourceMarket'
import {useForumModeration} from '../../../composables/forum/useForumModeration'
import type {
  MarketModerationReviewTarget,
  ResourceDetail,
  ResourceReviewDTO,
  ResourceSummary,
} from '../../../types/market'
import MarketDetailModal from './market-detail-modal.vue'
import MarketGovernanceModal, {type MarketGovernanceIntent} from './market-governance-modal.vue'
import MarketLibraryPickerModal from './market-library-picker-modal.vue'
import MarketReportModal, {type MarketReportTarget} from './market-report-modal.vue'
import MarketShareCodeModal from './market-share-code-modal.vue'
import MarketShareModal from './market-share-modal.vue'
import {authorDisplayName} from './market-helpers'

// =============== 资源市场弹窗统一宿主 ===============
// 说明：集中挂载资源详情、本机库快选、分享卡片、举报、治理确认与分享码直达弹窗，
//       供「戴森球 → 模组」「社区 → 资源市场」与「社区 → 个人 → 我的资源」按需复用同一套完整交互链路。
// 边界：通过 showOwnerActions 控制仅创作者入口暴露编辑与下架操作；治理入口严格由服务端下发的 capabilities 驱动，无权限者完全不渲染。

type ResourceMarketInstance = ReturnType<typeof useResourceMarket>

const props = withDefaults(defineProps<{
  readonly market: ResourceMarketInstance
  readonly showOwnerActions?: boolean
  readonly shareCodeModalVisible?: boolean
}>(), {
  showOwnerActions: false,
  shareCodeModalVisible: false,
})

const emit = defineEmits<{
  (event: 'update:shareCodeModalVisible', value: boolean): void
}>()

// =============== 治理能力权限门禁 ===============
// 说明：统一读取服务端实时下发的论坛/市场治理能力投影，透传给详情与评价区组件。
const {capabilities} = useForumModeration()
const canTakeDownResource = computed(() => (
  props.market.loggedIn.value && Boolean(capabilities.value?.canTakeDownMarketResource)
))
const canHideReview = computed(() => (
  props.market.loggedIn.value && Boolean(capabilities.value?.canHideMarketReview)
))

const shareResource = ref<ResourceDetail | ResourceSummary | null>(null)
const shareModalVisible = computed({
  get: () => shareResource.value !== null,
  set: (open: boolean) => {
    if (!open) shareResource.value = null
  },
})

const reportTarget = ref<MarketReportTarget | null>(null)
const reportModalVisible = computed({
  get: () => reportTarget.value !== null,
  set: (show: boolean) => {
    if (!show) reportTarget.value = null
  },
})

// =============== 市场治理确认弹窗状态 ===============
// 说明：承接资源下架、评价隐藏与作者回复隐藏三种意图，提交态绑定 market.busy 防重复点击。
const governanceIntent = ref<MarketGovernanceIntent | null>(null)
const governanceError = ref('')
const governanceModalVisible = computed({
  get: () => governanceIntent.value !== null,
  set: (show: boolean) => {
    if (!show) {
      governanceIntent.value = null
      governanceError.value = ''
    }
  },
})

const governanceBusyKey = computed(() => {
  const intent = governanceIntent.value
  if (!intent) return ''
  if (intent.kind === 'take-down-resource') return `moderateTakeDownResource:${intent.resourceId}`
  if (intent.kind === 'hide-review') return `moderateHideReview:review:${intent.reviewId}`
  return `moderateHideReview:reply:${intent.reviewId}`
})

const governanceSubmitting = computed(() => (
  Boolean(governanceBusyKey.value && props.market.busy.value.has(governanceBusyKey.value))
))

watch(() => props.market.detailVisible.value, (open) => {
  if (!open && shareResource.value && shareResource.value.id === props.market.detail.value?.id) {
    shareResource.value = null
  }
  if (!open && governanceIntent.value) {
    governanceIntent.value = null
    governanceError.value = ''
  }
})

function summarizeExcerpt(raw?: string): string {
  const clean = (raw || '').replace(/\s+/g, ' ').trim()
  if (!clean) return '（无文字内容）'
  const chars = Array.from(clean)
  return chars.length > 80 ? `${chars.slice(0, 80).join('')}…` : clean
}

function openShareFor(item: ResourceDetail | ResourceSummary): void {
  if (!props.market.requireLogin()) return
  shareResource.value = item
  if (!props.market.share.value || props.market.selectedResourceId.value !== item.id) {
    props.market.share.value = undefined
    void props.market.createShare(item.id)
  }
}

function handleEditFromDetail(item: ResourceDetail): void {
  props.market.closeDetail()
  void props.market.beginEdit(item)
}

function handleOpenReportResource(item: ResourceDetail): void {
  if (!props.market.requireLogin()) return
  reportTarget.value = {type: 'resource', id: item.id, title: item.title}
}

function handleOpenReportReview(review: ResourceReviewDTO): void {
  if (!props.market.requireLogin()) return
  reportTarget.value = {
    type: 'review',
    id: review.id,
    title: `${authorDisplayName(review.author)} 的评价`,
  }
}

function handleOpenModerateTakeDown(item: ResourceDetail): void {
  if (!props.market.requireLogin() || !canTakeDownResource.value) return
  if (item.isOwner || item.state !== 'visible') return
  governanceError.value = ''
  governanceIntent.value = {
    kind: 'take-down-resource',
    resourceId: item.id,
    title: item.title,
    authorName: authorDisplayName(item.author),
  }
}

function handleOpenModerateHideReview(payload: {review: ResourceReviewDTO; target: MarketModerationReviewTarget}): void {
  if (!props.market.requireLogin() || !canHideReview.value) return
  const detail = props.market.detail.value
  const {review, target} = payload
  governanceError.value = ''
  if (target === 'reply') {
    if (!detail || detail.isOwner || !review.authorReply || review.authorReplyState !== 'visible') return
    governanceIntent.value = {
      kind: 'hide-reply',
      reviewId: review.id,
      authorName: authorDisplayName(detail.author),
      excerpt: summarizeExcerpt(review.authorReply),
    }
    return
  }
  if (review.isMine || review.state !== 'visible') return
  governanceIntent.value = {
    kind: 'hide-review',
    reviewId: review.id,
    authorName: authorDisplayName(review.author),
    excerpt: summarizeExcerpt(review.body),
  }
}

async function handleSubmitGovernance(payload: {intent: MarketGovernanceIntent; reason: string}): Promise<void> {
  if (governanceSubmitting.value || !props.market.requireLogin()) return
  governanceError.value = ''
  const {intent, reason} = payload
  let ok = false
  if (intent.kind === 'take-down-resource') {
    ok = await props.market.moderateTakeDownResource(intent.resourceId, reason)
  } else if (intent.kind === 'hide-review') {
    ok = await props.market.moderateHideReview({reviewId: intent.reviewId, target: 'review', reason})
  } else {
    ok = await props.market.moderateHideReview({reviewId: intent.reviewId, target: 'reply', reason})
  }
  if (ok) {
    governanceIntent.value = null
    governanceError.value = ''
    return
  }
  governanceError.value = props.market.actionError.value || '治理操作未能完成，请检查权限或稍后重试'
}

async function handleSubmitReport(payload: {type: 'resource' | 'review'; id: number; reason: string}): Promise<void> {
  const result = await props.market.reportTarget(payload.type, payload.id, payload.reason)
  if (result) {
    reportTarget.value = null
  }
}

function handleSaveShareCard(payload: {name: string; canvas: HTMLCanvasElement}): void {
  void props.market.saveShareCardImage(payload.name, payload.canvas)
}

defineExpose({
  openShareFor,
})
</script>

<template>
  <!-- ~ 资源市场业务弹窗宿主 -->
  <!-- * 说明：常驻挂载详情、本地库挑选、分享卡片、举报、治理确认与分享码弹窗 -->
  <!-- * 交互：确保深链、站内通知与社区创作台在任意时机都能即时拉起对应弹窗 -->
  <!-- * 依赖：依赖父级创建的 useResourceMarket 实例与 useForumModeration 实时权限投影 -->
  <!-- * 边界：不渲染多余 DOM 容器，各弹窗仅在激活时通过 Naive UI teleport 渲染；无治理权限者不展示治理操作 -->
  <MarketDetailModal
    :show="market.detailVisible.value"
    :detail="market.detail.value"
    :import-record="market.getImportRecord(market.detail.value)"
    :loading="market.detailLoading.value"
    :error="market.detailError.value"
    :preview-visible="market.previewVisible.value"
    :preview="market.preview.value"
    :preview-loading="market.previewLoading.value"
    :preview-error="market.previewError.value"
    :reviews="market.reviews.value"
    :review-total="market.reviewTotal.value"
    :review-page="market.reviewPage.value"
    :review-page-size="market.reviewPageSize.value"
    :review-sort="market.reviewSort.value"
    :reviews-loading="market.reviewsLoading.value"
    :my-review="market.myReview.value"
    :review-images="market.reviewImages.value"
    :limits="market.limits.value"
    :logged-in="market.loggedIn.value"
    :show-owner-actions="showOwnerActions"
    :can-take-down-resource="canTakeDownResource"
    :can-hide-review="canHideReview"
    :busy-keys="market.busy.value"
    :get-cover-url="market.getCoverURL"
    :build-media-url="market.buildMarketMediaUrl"
    @update:show="market.detailVisible.value = $event"
    @refresh="market.refresh()"
    @open-preview="market.openPreview()"
    @close-preview="market.previewVisible.value = false"
    @import="market.importResource($event)"
    @copy-blueprint-code="market.copyBlueprintCode($event)"
    @copy-shell-code="market.copyShellCode($event)"
    @save="market.saveResourceFile($event)"
    @toggle-like="market.toggleLike($event)"
    @share="openShareFor($event)"
    @report-resource="handleOpenReportResource($event)"
    @report-review="handleOpenReportReview($event)"
    @moderate-take-down="handleOpenModerateTakeDown($event)"
    @moderate-hide-review="handleOpenModerateHideReview($event)"
    @edit="handleEditFromDetail($event)"
    @withdraw="market.withdrawResource($event)"
    @restore="market.restoreResource($event)"
    @delete="market.deleteResource($event)"
    @reviews-visible="market.reviewsVisible.value = $event"
    @update:review-page="market.reviewPage.value = $event"
    @update:review-sort="market.reviewSort.value = $event"
    @select-review-images="market.selectReviewImages($event)"
    @remove-review-image="market.removeReviewImage($event)"
    @reset-review-images="market.resetReviewImages(true)"
    @submit-review="market.submitReview($event.rating, $event.body)"
    @delete-review="market.deleteMyReview()"
    @reply-review="market.replyReview($event.reviewId, $event.reply)"
    @delete-reply="market.deleteReviewReply($event)"
  />

  <MarketLibraryPickerModal
    v-if="showOwnerActions"
    :show="market.libraryVisible.value"
    :resource-type="market.draft.value.meta.resourceType"
    :candidates="market.libraryCandidates.value"
    :loading="market.libraryLoading.value"
    :error="market.libraryError.value"
    @update:show="market.libraryVisible.value = $event"
    @select="market.selectCandidate($event)"
  />

  <MarketShareModal
    :show="shareModalVisible"
    :resource="shareResource"
    :share="market.share.value"
    :loading-share="market.busy.value.has('share')"
    :saving-card="market.busy.value.has('card')"
    :get-cover-url="market.getCoverURL"
    @update:show="shareModalVisible = $event"
    @request-share="market.createShare($event)"
    @copy-share="market.copyShare()"
    @save-card="handleSaveShareCard($event)"
  />

  <MarketReportModal
    :show="reportModalVisible"
    :target="reportTarget"
    :submitting="market.busy.value.has('report')"
    @update:show="reportModalVisible = $event"
    @submit="handleSubmitReport($event)"
  />

  <MarketGovernanceModal
    :show="governanceModalVisible"
    :intent="governanceIntent"
    :submitting="governanceSubmitting"
    :error-message="governanceError"
    @update:show="governanceModalVisible = $event"
    @submit="handleSubmitGovernance($event)"
  />

  <MarketShareCodeModal
    v-if="showOwnerActions"
    :show="shareCodeModalVisible"
    @update:show="emit('update:shareCodeModalVisible', $event)"
    @open-share="market.openShare($event)"
  />
</template>

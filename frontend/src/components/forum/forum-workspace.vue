<script setup lang="ts">
import {
  AlertCircle,
  ArrowUp,
  ArrowUpDown,
  Bookmark,
  ChevronDown,
  ChevronUp,
  Clock,
  CornerUpLeft,
  Eye,
  EyeOff,
  FileText,
  Flag,
  LayoutGrid,
  LayoutList,
  ListTree,
  MessageSquare,
  Package,
  Pencil,
  PenLine,
  PenSquare,
  RefreshCw,
  RotateCcw,
  Search,
  Share2,
  Star,
  ThumbsUp,
  Trash2,
  Undo2,
  X,
  ZoomIn,
} from '@lucide/vue'
import {useMessage} from 'naive-ui'
import {computed, nextTick, onBeforeUnmount, onDeactivated, ref, watch} from 'vue'
import {useRoute} from 'vue-router'
import {
  MAX_CREATOR_STUDIO_TABS,
  openStudioEditPost,
  openStudioNewPost,
} from '../../composables/community/useCreatorStudio'
import ForumMuteBanner from './moderation/forum-mute-banner.vue'
import ForumGovernanceModal, {type GovernanceModalIntent} from './moderation/forum-governance-modal.vue'
import {useForumModeration} from '../../composables/forum/useForumModeration'
import ForumAuthorView from './author/forum-author-view.vue'
import ForumBodyRenderer from './content/forum-body-renderer.vue'
import ForumCodexDetailHost from './detail/forum-codex-detail-host.vue'
import ForumDetailRecentTabs from './detail/forum-detail-recent-tabs.vue'
import ForumEmbedCard from './content/forum-embed-card.vue'
import ForumSurveyCard from './content/forum-survey-card.vue'
import ForumDetailSidebar from './detail/forum-detail-sidebar.vue'
import ForumDetailToc from './detail/forum-detail-toc.vue'
import ForumEditor from './editor/forum-editor.vue'
import ForumFeaturedBadge from './feed/forum-featured-badge.vue'
import {
  formatForumCount,
  formatForumDateTime as formatDateTime,
  formatForumExactCount,
  resolveForumPrimaryMetric,
} from '../../utils/forum/forum-interaction-meta'
import CommunityImageLightbox from '../common/community-image-lightbox.vue'
import ForumPostCard from './feed/forum-post-card.vue'
import ForumPostCoverThumb from './feed/forum-post-cover-thumb.vue'
import ForumQuietPostList from './feed/forum-quiet-post-list.vue'
import ForumReplyTransitionList from './detail/forum-reply-transition-list.vue'
import ForumPostEditorView from './editor/forum-post-editor-view.vue'
import ForumReportModal from './moderation/forum-report-modal.vue'
import ForumShareCopyButton from './share/forum-share-copy-button.vue'
import ForumShareModal from './share/forum-share-modal.vue'
import UserTitleBadge from '../common/user-title-badge.vue'
import ForumTitleDrawer from './author/forum-title-drawer.vue'
import OrbitalLoader from '../common/orbital-loader.vue'
import PageTransition from '../layout/page-transition.vue'
import {useForumArticleSummary} from '../../composables/forum/useForumArticleSummary'
import {useForumDetailCover} from '../../composables/forum/useForumDetailCover'
import {useForumFeedControls} from '../../composables/forum/useForumFeedControls'
import {useForumReading} from '../../composables/forum/useForumReading'
import type {ForumRecentPostTab} from '../../composables/forum/useForumRecentPosts'
import {useForumState, type ForumEntryMode} from '../../composables/forum/useForumState'
import {accountUser, defaultAvatarUrl, resolveAvatarUrl} from '../../services/system/account'
import {serverAddressReady, serverEffectiveAddress} from '../../services/system/server'
import type {ForumCodexRef, ForumMyPostSummary, ForumPostDetail, ForumReply} from '../../types/forum'
import {useForumAuthor} from '../../services/forum/forum-repository'
import {useForumAuthorCover} from '../../composables/forum/useForumAuthorCover'
import {replaceForumMentionsWithPlainText} from '../../utils/forum/forum-markdown'
import {communityCategoryToneClass as categoryToneClass, formatCompactPostTime as formatChronicleTime} from '../../utils/community'
import {formatFileSize} from '../../utils/format'

// =============== 社区论坛与个人主页共享工作区 ===============
// 说明：按 entry 模式分别承接社区「论坛」与「个人」两个侧边栏子页，共享详情阅读、发帖编辑与作者主页视图。
// 边界：不在页面顶部渲染重复子导航；两个页面通过 KeepAlive 各自保活，并订阅同一论坛仓库。
const props = defineProps<{
  readonly entry: ForumEntryMode
}>()

const listStageRef = ref<HTMLElement | null>(null)
const listScroll = () => listStageRef.value?.querySelector<HTMLElement>('.chronicle-list')
const forum = useForumState(props.entry, () => listScroll()?.scrollTop ?? 0)
const {
  viewMode,
  backButtonLabel,
  showAuthorBack,
  isAuthenticated,
  currentUserId,
  isOwnPostDetail,
  isOwnAuthorProfile,
  categories,
  categoriesLoading,
  enabledCategories,
  selectedCategoryId,
  postsSearch,
  postsOnlyFeatured,
  postsSort,
  posts,
  postsTotal,
  postsPage,
  postsPageSize,
  postsLoading,
  postsError,
  pendingPostsUpdate,
  animatePosts,
  animateAuthorPosts,
  animateMyPosts,
  animateReplies,
  animateChildReplies,
  detailRemoved,
  currentPostId,
  recentPosts,
  postDetail,
  postLikePending,
  postFavoritePending,
  replyLikePendingIds,
  detailPrivateMeta,
  detailReviewWaiting,
  detailLoading,
  detailError,
  replies,
  repliesTotal,
  repliesPage,
  repliesPageSize,
  repliesLoading,
  repliesError,
  focusedReplyId,
  childThreads,
  mentionLocalParticipants,
  authorProfile,
  authorProfileLoading,
  authorProfileError,
  authorPosts,
  authorPostsTotal,
  authorPostsPage,
  authorPostsPageSize,
  authorPostsLoading,
  authorPostsError,
  authorSearch,
  authorSort,
  authorBannerMutating,
  mySection,
  myStatus,
  mySearch,
  myPosts,
  myPostsTotal,
  myPostsPage,
  myPostsPageSize,
  myPostsLoading,
  myPostsError,
  myOverview,
  myOverviewLoading,
  myFavorites,
  myFavoritesTotal,
  myFavoritesPage,
  myFavoritesPageSize,
  myFavoritesLoading,
  myFavoritesError,
  myFavoritesSearch,
  myFavoritesCategoryId,
  withdrawingPostId,
  restoringPostId,
  deletingPostId,
  deletingReplyId,
  myTitleCenter,
  myTitlesLoading,
  myTitlesError,
  myTitlesUnsupported,
  titleDrawerOpen,
  equippingTitleCode,
  postDraft,
  resolvedCoverState,
  replyDraft,
  inlineReplyDraft,
  replyQuotaPreflight,
  inlineReplyQuotaPreflight,
  busyResourceAction,
  reportModalOpen,
  reportTarget,
  reportSubmitting,
} = forum

// =============== 论坛广场交互 ===============
// 说明：复用当前工作区的筛选与分页状态，切换布局时不重建列表查询。
const {
  postsLayout,
  setPostsLayout,
  primaryMetricKey,
  currentPostsSortLabel,
  postsSortMenuOptions,
  handlePostsSortSelect,
  handlePostsSearchInput,
  handlePostsSearchPaste,
  handlePostsSearchSubmit,
  applyListUpdate,
} = useForumFeedControls(forum, listScroll)

// =============== 详情确认弹窗、社区治理与头像解析 ===============
const route = useRoute()
const message = useMessage()

// =============== 跳转统一社区创作工作台（临时标签） ===============
function notifyStudioLimit(result: {opened: boolean; limitReached?: boolean}): void {
  if (result.limitReached) {
    message.warning(`工作台最多同时打开 ${MAX_CREATOR_STUDIO_TABS} 个临时编辑标签，请先关闭不需要的标签。`)
  }
}

function handleOpenStudioCompose(): void {
  const categoryId = selectedCategoryId.value > 0 ? selectedCategoryId.value : undefined
  notifyStudioLimit(openStudioNewPost({categoryId, returnTo: route.fullPath}))
}

function handleOpenStudioEditPost(postId: number): void {
  notifyStudioLimit(openStudioEditPost(postId, route.fullPath))
}
const moderation = useForumModeration()
const governanceCapabilities = moderation.capabilities
const selfMuteStatus = moderation.muteStatus
const governanceModalOpen = ref(false)
const governanceIntent = ref<GovernanceModalIntent | null>(null)
const detailWithdrawConfirmOpen = ref(false)
const detailDeleteConfirmOpen = ref(false)
const withdrawConfirmReplyId = ref(0)
const codexDetailHostRef = ref<InstanceType<typeof ForumCodexDetailHost> | null>(null)

function handleOpenCodex(refItem: ForumCodexRef): void {
  void codexDetailHostRef.value?.open(refItem)
}

watch(viewMode, (mode) => {
  if (mode !== 'detail') {
    codexDetailHostRef.value?.close()
  }
})

const canWithdrawCurrentDetail = computed(() => Boolean(
  isOwnPostDetail.value
  && postDetail.value
  && !detailRemoved.value
  && !detailReviewWaiting.value
  && (!detailPrivateMeta.value || detailPrivateMeta.value.canWithdraw),
))

const canRestoreCurrentDetail = computed(() => Boolean(
  isOwnPostDetail.value
  && postDetail.value
  && !detailRemoved.value
  && !detailReviewWaiting.value
  && detailPrivateMeta.value?.canRestore,
))

const canFeatureCurrentPost = computed(() => Boolean(
  governanceCapabilities.value?.canFeaturePost
  && postDetail.value
  && !detailPrivateMeta.value
  && !detailReviewWaiting.value,
))

const canHideCurrentPost = computed(() => Boolean(
  governanceCapabilities.value?.canHideContent
  && postDetail.value
  && !detailPrivateMeta.value
  && !detailReviewWaiting.value
  && !isOwnPostDetail.value,
))

const canWithdrawOtherReply = computed(() => Boolean(governanceCapabilities.value?.canWithdrawReply))
const canHideOtherReply = computed(() => Boolean(governanceCapabilities.value?.canHideContent))

function summarizeReplyBody(reply: ForumReply): string {
  const plain = replaceForumMentionsWithPlainText(reply.body || '', reply.mentions)
    .replace(/\[\[resource:[^\]]+\]\]/g, '[附件]')
    .replace(/\s+/g, ' ')
    .trim()
  return plain.length > 80 ? `${plain.slice(0, 80)}…` : plain
}

async function handleTogglePostFeatured(): Promise<void> {
  const detail = postDetail.value
  if (!detail || detailRemoved.value || !canFeatureCurrentPost.value || moderation.loading.value) return
  const nextFeatured = !detail.isFeatured
  try {
    await moderation.setPostFeatured(detail.id, nextFeatured)
    message.success(nextFeatured ? '已将帖子设为官方精华' : '已取消该帖的精华标记')
  } catch (error) {
    message.error(error instanceof Error ? error.message : String(error))
  }
}

function openPostHideModal(): void {
  const detail = postDetail.value
  if (!detail || detailRemoved.value || !canHideCurrentPost.value) return
  governanceIntent.value = {
    kind: 'hide-post',
    postId: detail.id,
    title: detail.title,
  }
  governanceModalOpen.value = true
}

function openReplyGovernanceModal(kind: 'withdraw-reply' | 'hide-reply', reply: ForumReply): void {
  const postId = currentPostId.value
  if (!postId || detailRemoved.value || isOwnReply(reply)) return
  governanceIntent.value = {
    kind,
    postId,
    replyId: reply.id,
    authorName: resolveReplyAuthorDisplay(reply).name || reply.authorName,
    excerpt: summarizeReplyBody(reply),
    subReplyCount: !reply.rootReplyId ? getReplySubCount(reply) : 0,
  }
  governanceModalOpen.value = true
}

function handleGovernanceDone(intent: GovernanceModalIntent): void {
  if (intent.kind === 'hide-post') {
    void forum.closeRecentPost(intent.postId)
    return
  }
  if (intent.kind === 'hide-reply' || intent.kind === 'withdraw-reply') {
    void forum.refreshCurrentDetail()
  }
}

function isOwnReply(reply: ForumReply): boolean {
  return currentUserId.value > 0 && reply.authorId === currentUserId.value
}

function getReplySubCount(reply: ForumReply): number {
  const thread = childThreads[reply.id]
  if (thread?.expanded) return thread.total
  return Math.max(reply.subReplyCount ?? 0, reply.subReplies?.length ?? 0)
}

function getWithdrawConfirmText(reply: ForumReply): string {
  if (!reply.rootReplyId) {
    const subCount = getReplySubCount(reply)
    if (subCount > 0) {
      return `撤回后该楼层及楼下 ${subCount} 条回复将一并移除且不可恢复，确定撤回吗？`
    }
  }
  return '确定撤回这条评论吗？撤回后将不可恢复。'
}

function setWithdrawConfirmOpen(replyId: number, open: boolean): void {
  if (open) {
    withdrawConfirmReplyId.value = replyId
  } else if (withdrawConfirmReplyId.value === replyId) {
    withdrawConfirmReplyId.value = 0
  }
}

async function handleConfirmWithdrawReply(reply: ForumReply): Promise<void> {
  try {
    await forum.deleteReply(reply)
  } finally {
    if (withdrawConfirmReplyId.value === reply.id) {
      withdrawConfirmReplyId.value = 0
    }
  }
}

function resolveUserAvatar(raw?: string): string {
  if (!raw) return defaultAvatarUrl
  return resolveAvatarUrl(raw, serverEffectiveAddress.value, serverAddressReady.value) || defaultAvatarUrl
}

function handleAvatarError(event: Event): void {
  const img = event.currentTarget as HTMLImageElement | null
  if (img && img.src !== defaultAvatarUrl) {
    img.src = defaultAvatarUrl
  }
}

function openAuthor(authorId?: number): void {
  if (!authorId || authorId <= 0) return
  void forum.openAuthorProfile(authorId)
}

// 判定某条回复是否属于楼主：实名账号优先按正整数 authorId 核对，示例/未绑定账号的旧帖回退按作者昵称比对。
function isPostAuthorReply(reply: ForumReply, detail: ForumPostDetail): boolean {
  if (detail.authorId > 0 && reply.authorId > 0) {
    return reply.authorId === detail.authorId
  }
  return Boolean(detail.authorName && reply.authorName && reply.authorName === detail.authorName)
}

// =============== 上下层子回复展示与隐式楼层回复 ===============
const inlineReplyEditors = new Map<number, InstanceType<typeof ForumEditor>>()

const totalVisibleRepliesCount = computed(() => Math.max(postDetail.value?.replyCount ?? 0, repliesTotal.value))

const hasReplyDraftContent = computed(() => (
  Boolean(replyDraft.body.trim())
  || Object.keys(replyDraft.bindings.images).length > 0
  || Object.keys(replyDraft.bindings.blueprints).length > 0
))

function resolveReplyAuthorDisplay(reply: ForumReply): {name: string; avatar?: string} {
  if (accountUser.value && reply.authorId === accountUser.value.ID) {
    return {
      name: accountUser.value.nickName || reply.authorName,
      avatar: accountUser.value.headerImg ?? reply.authorAvatar,
    }
  }
  return {name: reply.authorName, avatar: reply.authorAvatar}
}

// 折叠状态下每个主楼最多展示 3 条子回复，超出部分隐藏并由点击展开。
const COLLAPSED_CHILD_PREVIEW_LIMIT = 3

function getVisibleChildReplies(root: ForumReply): ForumReply[] {
  const thread = childThreads[root.id]
  if (thread?.expanded) return thread.list
  return (root.subReplies ?? []).slice(0, COLLAPSED_CHILD_PREVIEW_LIMIT)
}

function getRemainingCollapsedChildren(root: ForumReply): number {
  const shown = Math.min(root.subReplies?.length ?? 0, COLLAPSED_CHILD_PREVIEW_LIMIT)
  const total = Math.max(root.subReplyCount ?? 0, root.subReplies?.length ?? 0)
  return Math.max(0, total - shown)
}

function hasChildThreadSection(root: ForumReply): boolean {
  return Boolean(
    (root.subReplyCount ?? 0) > 0
    || (root.subReplies?.length ?? 0) > 0
    || childThreads[root.id]?.expanded
    || inlineReplyDraft.rootReplyId === root.id,
  )
}

function bindInlineReplyEditor(rootId: number, el: unknown): void {
  if (el) {
    inlineReplyEditors.set(rootId, el as InstanceType<typeof ForumEditor>)
  } else {
    inlineReplyEditors.delete(rootId)
  }
}

function handleTriggerReply(target: ForumReply): void {
  const opened = forum.openInlineReply(target)
  if (!opened) return
  void nextTick(() => {
    inlineReplyEditors.get(opened.rootReplyId)?.applyReplyTarget({
      userId: opened.userId,
      label: opened.label,
      replyToReplyId: opened.replyToReplyId,
    })
  })
}

function openMyPostItem(item: ForumMyPostSummary): void {
  if (item.status === 'published') {
    void forum.openPostDetail(item.id)
  } else {
    void forum.openPrivatePostDetail(item.id)
  }
}

function handleSelectRecentTab(tab: ForumRecentPostTab): void {
  tocDrawerOpen.value = false
  void forum.switchRecentPost(tab)
}

function handleCloseRecentTab(postId: number): void {
  void forum.closeRecentPost(postId)
}

function handleCloseOtherRecentTabs(): void {
  forum.closeOtherRecentTabs()
}

async function confirmWithdrawCurrentDetail(): Promise<void> {
  if (detailRemoved.value) {
    detailWithdrawConfirmOpen.value = false
    return
  }
  const targetId = postDetail.value?.id
  if (!targetId) {
    detailWithdrawConfirmOpen.value = false
    return
  }
  const ok = await forum.withdrawMyPost(targetId)
  if (ok) {
    detailWithdrawConfirmOpen.value = false
  }
}

async function confirmDeleteCurrentDetail(): Promise<void> {
  if (detailRemoved.value) {
    detailDeleteConfirmOpen.value = false
    return
  }
  const targetId = postDetail.value?.id
  detailDeleteConfirmOpen.value = false
  if (targetId) {
    await forum.deleteMyPost(targetId)
  }
}

watch(detailRemoved, (removed) => {
  if (removed) {
    detailWithdrawConfirmOpen.value = false
    detailDeleteConfirmOpen.value = false
    reportModalOpen.value = false
  }
})

// =============== 详情封面与分享 ===============
const detailCoverImgRef = ref<HTMLImageElement | null>(null)
const {
  detailCoverUrl,
  detailCoverIsPreset,
  detailCoverFailed,
  detailCoverLoaded,
  detailCoverRenderKey,
  detailCoverLightboxOpen,
  detailCoverLightboxImages,
  retryDetailCover,
} = useForumDetailCover(postDetail, detailCoverImgRef)

const detailShareModalOpen = ref(false)

function handleRefreshCurrentDetail(): void {
  retryDetailCover()
  void forum.refreshCurrentDetail()
}

async function handleUploadAuthorBanner(payload: {fileName: string; contentBase64: string; done: (ok: boolean) => void}): Promise<void> {
  const ok = await forum.uploadMyProfileBanner(payload.fileName, payload.contentBase64)
  payload.done(ok)
}

// 篇首署名和页尾博主卡共用作者档案与封面回退规则。
const {profile: detailAuthor} = useForumAuthor(() => viewMode.value === 'detail' ? postDetail.value?.authorId : undefined, () => false)
const {coverUrl: detailAuthorCoverUrl, onError: onDetailCoverError} = useForumAuthorCover(
  () => postDetail.value?.authorId,
  () => detailAuthor.value?.banner,
  () => postDetail.value?.authorTitle?.coverImage,
)

const privateStatusCopy = computed(() => {
  const meta = detailPrivateMeta.value
  if (!meta) return null
  if (meta.status === 'pending') {
    return {
      tone: 'is-pending',
      title: '该帖子正在审核中',
      desc: '审核通过前仅你本人可见，可继续修改内容或等待审核完成。',
    }
  }
  if (meta.status === 'rejected') {
    return {
      tone: 'is-rejected',
      title: '审核未通过',
      desc: meta.reviewReason || '请根据审核建议修改帖子内容后重新提交。',
    }
  }
  if (meta.status === 'withdrawn') {
    return {
      tone: 'is-withdrawn',
      title: '该帖子已由你下架',
      desc: '目前已从公开列表隐藏，已有分享短链也会同步失效；云端空间暂不释放，你可以随时重新上架或修改内容。',
    }
  }
  return {
    tone: 'is-hidden',
    title: '该帖子已被版务隐藏',
    desc: meta.moderationReason || '目前仅你本人可查看原内容，不可编辑或自行恢复，如有需要可自行删除。',
  }
})

// =============== 实景骨架节奏配置 ===============
// 说明：为广场列表、分类命令轨与回复流骨架提供错落有致的宽度节奏，贴近真实内容密度。
const categoryTabSkeletonWidths = [46, 58, 52, 60] as const

const chronicleSkeletonRows = [
  {tone: 'tone-brand', catWidth: '56px', timeWidth: '70px', titleWidth: '68%', excerptWidth: '88%', authorWidth: '74px'},
  {tone: 'tone-emerald', catWidth: '64px', timeWidth: '76px', titleWidth: '54%', excerptWidth: '78%', authorWidth: '88px'},
  {tone: 'tone-gold', catWidth: '48px', timeWidth: '66px', titleWidth: '76%', excerptWidth: '92%', authorWidth: '64px'},
  {tone: 'tone-muted', catWidth: '58px', timeWidth: '72px', titleWidth: '62%', excerptWidth: '82%', authorWidth: '80px'},
  {tone: 'tone-brand', catWidth: '52px', timeWidth: '70px', titleWidth: '70%', excerptWidth: '74%', authorWidth: '68px'},
] as const

const forumGridSkeletonCards = [
  {titleWidth: '72%', excerptWidth: '90%', authorWidth: '58px', timeWidth: '48px'},
  {titleWidth: '58%', excerptWidth: '82%', authorWidth: '68px', timeWidth: '52px'},
  {titleWidth: '80%', excerptWidth: '74%', authorWidth: '54px', timeWidth: '46px'},
  {titleWidth: '64%', excerptWidth: '86%', authorWidth: '64px', timeWidth: '50px'},
  {titleWidth: '76%', excerptWidth: '68%', authorWidth: '60px', timeWidth: '48px'},
  {titleWidth: '62%', excerptWidth: '84%', authorWidth: '66px', timeWidth: '52px'},
  {titleWidth: '70%', excerptWidth: '78%', authorWidth: '56px', timeWidth: '46px'},
  {titleWidth: '56%', excerptWidth: '88%', authorWidth: '62px', timeWidth: '50px'},
  {titleWidth: '74%', excerptWidth: '76%', authorWidth: '60px', timeWidth: '48px'},
  {titleWidth: '66%', excerptWidth: '82%', authorWidth: '58px', timeWidth: '50px'},
] as const

const replySkeletonRows = [
  {authorWidth: '78px', timeWidth: '104px', lines: ['92%', '64%']},
  {authorWidth: '96px', timeWidth: '104px', lines: ['86%', '94%', '48%']},
  {authorWidth: '66px', timeWidth: '104px', lines: ['78%', '54%']},
] as const

// =============== 详情阅读与目录导航 ===============
// 说明：统计直接使用当前帖子，目录和进度按实际挂载的阅读区同步。
const {
  articleWordCount,
  articleReadMinutes,
  articleResourceSummary,
  articleResourceBannerText,
  articleResourceNavItems,
  postBlueprintCount,
} = useForumArticleSummary(postDetail)

const detailScrollRef = ref<HTMLElement | null>(null)
const editorialStageRef = ref<HTMLElement | null>(null)
const detailMainContentRef = ref<HTMLElement | null>(null)
const articleHeader = ref<HTMLElement | null>(null)
const articleBodyRef = ref<HTMLElement | null>(null)
const repliesHeading = ref<HTMLHeadingElement | null>(null)
const composerSectionRef = ref<HTMLElement | null>(null)
const readingElements = {
  detailScrollRef, editorialStageRef, detailMainContentRef,
  articleHeader, articleBodyRef, repliesHeading, composerSectionRef,
}

const {
  isCompactDetail,
  tocDrawerOpen,
  isDetailScrollable,
  showBackToTop,
  titlePinned,
  articleHeadings,
  activeTocAnchorId,
  readingProgress,
  handleDetailScroll,
  scrollDetailToTop,
  jumpToReplies,
  jumpToArticleHeading,
  jumpToDetailResource,
  jumpToDetailSection,
  clearReadingEffects,
} = useForumReading(forum, readingElements, () => articleResourceSummary.value.length > 0)

// =============== 切帖和页面失活时收起浮层 ===============
// 说明：阅读、审核与回复控件共享视图生命周期，切帖时保留退场内容的滚动位置。
watch([viewMode, currentPostId], () => {
  showBackToTop.value = false
  tocDrawerOpen.value = false
  detailWithdrawConfirmOpen.value = false
  detailDeleteConfirmOpen.value = false
  withdrawConfirmReplyId.value = 0
  governanceModalOpen.value = false
  governanceIntent.value = null
  detailCoverLightboxOpen.value = false
  detailShareModalOpen.value = false
  codexDetailHostRef.value?.close()
  titlePinned.value = false
  activeTocAnchorId.value = 'article-top'
  readingProgress.value = 0
})

watch(detailRemoved, (removed) => {
  if (removed) {
    detailShareModalOpen.value = false
    governanceModalOpen.value = false
  }
})

onDeactivated(() => {
  reportModalOpen.value = false
  governanceModalOpen.value = false
  tocDrawerOpen.value = false
  detailWithdrawConfirmOpen.value = false
  detailDeleteConfirmOpen.value = false
  withdrawConfirmReplyId.value = 0
  detailCoverLightboxOpen.value = false
  detailShareModalOpen.value = false
  codexDetailHostRef.value?.close()
  clearReadingEffects()
})

onBeforeUnmount(clearReadingEffects)
</script>

<template>
  <!-- ~ 社区论坛与个人主页主容器 -->
  <!-- * 说明：承接广场列表、帖子阅读/私读、作者主页（本人主页集成帖子管理与本地草稿箱）、发帖与编辑重提四大视图 -->
  <!-- * 交互：论坛广场与个人主页由社区侧边栏分Tab承载；列表与详情所有作者署名均可点击进入对应主页 -->
  <!-- * 边界：未验证账号会话时仅显示登录提示态；退出登录自动销毁受限视图并清空本地草稿内存引用 -->
  <section
    class="forum-view-host"
    :class="{'is-forum-entry': props.entry === 'forum'}"
    :aria-label="props.entry === 'profile' ? '社区个人主页' : '社区论坛'"
  >
    <div v-if="!isAuthenticated" class="forum-page is-padded">
      <div class="forum-empty-gate">
        <h2>{{ props.entry === 'profile' ? '登录后查看个人主页' : '登录后进入社区论坛' }}</h2>
        <p>点击左侧栏头像登录戴森球盒子账号，即可浏览讨论、分享蓝图与模组，或管理你的创作内容。</p>
      </div>
    </div>

    <div v-else class="forum-page">
      <PageTransition>
        <!-- ~ 视图一：论坛广场列表 -->
        <div v-if="props.entry === 'forum' && viewMode === 'list'" key="list" class="forum-stage-frame is-plaza-frame">
          <div class="forum-stage-view">
          <header class="forum-command-rail">
            <div class="rail-filters">
              <nav class="category-tabs" role="tablist" aria-label="论坛分类">
                <button
                  type="button"
                  role="tab"
                  class="category-tab"
                  :class="{'is-active': selectedCategoryId === 0}"
                  :aria-selected="selectedCategoryId === 0"
                  @click="forum.selectCategory(0)"
                >
                  <span>全部</span>
                </button>
                <button
                  v-for="cat in categories"
                  :key="cat.id"
                  type="button"
                  role="tab"
                  class="category-tab"
                  :class="{'is-active': selectedCategoryId === cat.id}"
                  :aria-selected="selectedCategoryId === cat.id"
                  @click="forum.selectCategory(cat.id)"
                >
                  <span>{{ cat.name }}</span>
                </button>
                <template v-if="categoriesLoading && categories.length === 0">
                  <span
                    v-for="(width, idx) in categoryTabSkeletonWidths"
                    :key="`tab-skel-${idx}`"
                    class="category-tab is-skeleton"
                    aria-hidden="true"
                  >
                    <span class="ds-skel" :style="{width: `${width}px`, height: '14px'}" />
                  </span>
                </template>
              </nav>

              <span class="rail-divider" aria-hidden="true" />

              <!-- ~ 只看精华筛选开关 -->
              <!-- * 说明：紧随分类标签并置左侧筛选区，默认无框融入命令轨，激活时以克制金标提示仅看官方精华帖 -->
              <!-- * 交互：点击切换激活态，与分类和关键词自由组合并使用独立分页缓存分桶 -->
              <!-- * 依赖：postsOnlyFeatured 与 forum.togglePostsOnlyFeatured -->
              <button
                type="button"
                class="featured-filter-btn"
                :class="{'is-active': postsOnlyFeatured}"
                :aria-pressed="postsOnlyFeatured"
                :title="postsOnlyFeatured ? '当前仅看精华帖，点击查看全部帖子' : '仅筛选官方精华帖'"
                @click="forum.togglePostsOnlyFeatured()"
              >
                <Star class="featured-filter-icon" :size="13" :stroke-width="1.9" aria-hidden="true" />
                <span>只看精华</span>
              </button>
            </div>

            <div class="rail-actions">
              <!-- ~ 广场帖子搜索框 -->
              <!-- * 说明：按标题与正文关键词实时筛选当前分类下的公开帖子 -->
              <!-- * 交互：输入防抖触发搜索，支持回车立即查询、Esc 清空及右侧清空按钮 -->
              <!-- * 依赖：postsSearch、forum.setPostsSearch 与 forum.submitPostsSearch -->
              <!-- * 边界：关键词限 120 字符；完整分享文案优先识别短链，回车后直接打开帖子。 -->
              <div class="forum-search-pill">
                <Search :size="13" :stroke-width="1.9" class="forum-search-icon" aria-hidden="true" />
                <input
                  :value="postsSearch"
                  type="text"
                  maxlength="120"
                  placeholder="搜索帖子或粘贴分享链接…"
                  aria-label="搜索论坛帖子"
                  @input="handlePostsSearchInput"
                  @paste="handlePostsSearchPaste"
                  @keydown.enter="handlePostsSearchSubmit"
                  @keydown.esc.prevent="postsSearch && forum.setPostsSearch('')"
                />
                <button
                  v-if="postsSearch"
                  type="button"
                  class="forum-search-clear"
                  aria-label="清空搜索"
                  @click="forum.setPostsSearch('')"
                >
                  <X :size="13" />
                </button>
              </div>
              <!-- ~ 广场排序下拉选择器（6 项排序：最新 / 热门 / 点赞最多 / 收藏最多 / 浏览最多 / 回复最多） -->
              <!-- * 说明：置于搜索框与列表/网格视图切换之间，统一 30px 控件高度，保持顶栏单行命令轨紧凑直观 -->
              <!-- * 交互：点击弹出 6 项排序菜单，非默认排序时以主题强调色标识当前排序口径 -->
              <!-- * 依赖：FORUM_POST_SORT_OPTIONS、postsSort、postsSortMenuOptions 与 handlePostsSortSelect -->
              <n-dropdown
                trigger="click"
                placement="bottom-end"
                :options="postsSortMenuOptions"
                @select="handlePostsSortSelect"
              >
                <button
                  type="button"
                  class="rail-sort-btn"
                  :class="{'is-active': postsSort !== 'latest'}"
                  :aria-label="`排序方式：${currentPostsSortLabel}`"
                  :title="`排序方式：${currentPostsSortLabel}`"
                >
                  <ArrowUpDown :size="13" :stroke-width="1.9" aria-hidden="true" />
                  <span class="rail-sort-label">{{ currentPostsSortLabel }}</span>
                  <ChevronDown :size="12" :stroke-width="2" class="rail-sort-caret" aria-hidden="true" />
                </button>
              </n-dropdown>
              <!-- ~ 广场帖子视图切换（列表 / 网格） -->
              <!-- * 说明：内嵌式无双框分段切换，与搜索框、刷新按钮统一 30px 桌面控件高度并居中对齐基线 -->
              <!-- * 交互：单选按钮组点击即生效并写入本地存储，支持键盘焦点与悬浮提示 -->
              <!-- * 依赖：postsLayout 与 setPostsLayout -->
              <!-- * 边界：切换仅调整前端布局，不重置分类、关键词或当前分页 -->
              <div class="layout-view-switch" role="radiogroup" aria-label="帖子展示视图">
                <n-tooltip>
                  <template #trigger>
                    <button
                      type="button"
                      role="radio"
                      class="layout-switch-btn"
                      :class="{'is-active': postsLayout === 'list'}"
                      :aria-checked="postsLayout === 'list'"
                      aria-label="列表视图"
                      @click="setPostsLayout('list')"
                    >
                      <LayoutList :size="14" :stroke-width="1.85" aria-hidden="true" />
                    </button>
                  </template>
                  列表视图
                </n-tooltip>
                <n-tooltip>
                  <template #trigger>
                    <button
                      type="button"
                      role="radio"
                      class="layout-switch-btn"
                      :class="{'is-active': postsLayout === 'grid'}"
                      :aria-checked="postsLayout === 'grid'"
                      aria-label="网格视图"
                      @click="setPostsLayout('grid')"
                    >
                      <LayoutGrid :size="14" :stroke-width="1.85" aria-hidden="true" />
                    </button>
                  </template>
                  网格视图
                </n-tooltip>
              </div>
              <n-tooltip>
                <template #trigger>
                  <button
                    type="button"
                    class="rail-refresh-btn"
                    :class="{'is-loading': postsLoading}"
                    :disabled="postsLoading"
                    aria-label="刷新帖子列表"
                    @click="forum.refreshList()"
                  >
                    <RefreshCw :size="14" :stroke-width="1.85" aria-hidden="true" />
                  </button>
                </template>
                刷新列表
              </n-tooltip>
            </div>
          </header>

          <ForumMuteBanner
            v-if="selfMuteStatus?.muted"
            class="forum-list-mute-banner"
            variant="self"
            compact
            :mute="selfMuteStatus"
          />

          <div ref="listStageRef" class="chronicle-stage">
            <Transition name="forum-cache-notice">
              <button
                v-if="pendingPostsUpdate"
                type="button"
                class="forum-list-update"
                @click="applyListUpdate"
              >
                <RefreshCw :size="13" aria-hidden="true" />
                发现新动态 · 点击更新
              </button>
            </Transition>
            <div v-if="postsError" class="forum-state-box is-error">
              <p>{{ postsError }}</p>
              <n-button size="small" secondary @click="forum.refreshList()">重新加载</n-button>
            </div>

            <ul
              v-else-if="postsLoading && posts.length === 0"
              class="chronicle-loading"
              :class="{'is-grid': postsLayout === 'grid'}"
              role="status"
              aria-label="正在读取帖子列表"
            >
              <template v-if="postsLayout === 'grid'">
                <li
                  v-for="(card, index) in forumGridSkeletonCards"
                  :key="`grid-skel-${index}`"
                  class="forum-grid-skeleton"
                  aria-hidden="true"
                >
                  <div class="forum-grid-skeleton__media">
                    <span class="forum-grid-skeleton__cover ds-skel ds-skel-soft" />
                  </div>
                  <div class="forum-grid-skeleton__body">
                    <span class="ds-skel ds-skel-strong" :style="{width: card.titleWidth, height: '14px'}" />
                    <div class="forum-grid-skeleton__meta">
                      <span class="forum-grid-skeleton__author">
                        <span class="forum-grid-skeleton__avatar ds-skel ds-skel-round" />
                        <span class="ds-skel" :style="{width: card.authorWidth, height: '11px'}" />
                      </span>
                      <span class="ds-skel ds-skel-soft" :style="{width: card.timeWidth, height: '10px'}" />
                    </div>
                  </div>
                </li>
              </template>
              <template v-else>
                <li v-for="(row, index) in chronicleSkeletonRows" :key="index" class="chronicle-row is-skeleton" aria-hidden="true">
                  <div class="row-cover">
                    <span class="row-cover-skel ds-skel ds-skel-soft" />
                  </div>
                  <div class="row-left">
                    <span class="cat-tag">
                      <i class="cat-bar-mark" :class="row.tone" />
                      <span class="ds-skel" :style="{width: row.catWidth, height: '13px'}" />
                    </span>
                    <span class="ds-skel ds-skel-soft" :style="{width: row.timeWidth, height: '11px'}" />
                  </div>
                  <div class="row-center">
                    <span class="skel-row-title ds-skel ds-skel-strong" :style="{width: row.titleWidth}" />
                    <span class="skel-row-excerpt ds-skel ds-skel-soft" :style="{width: row.excerptWidth}" />
                    <div class="row-sub">
                      <span class="row-inline-cat">
                        <i class="cat-bar-mark" :class="row.tone" />
                        <span class="ds-skel" :style="{width: row.catWidth, height: '12px'}" />
                      </span>
                      <span class="author-link-inline is-static">
                        <span class="mini-avatar ds-skel ds-skel-round" />
                        <span class="ds-skel" :style="{width: row.authorWidth, height: '12px'}" />
                      </span>
                      <span class="row-inline-time">
                        <span class="ds-skel ds-skel-soft" :style="{width: row.timeWidth, height: '11px'}" />
                      </span>
                      <span class="row-metrics is-skeleton">
                        <span class="ds-skel ds-skel-soft" style="width: 34px; height: 11px;" />
                        <span class="ds-skel ds-skel-soft" style="width: 28px; height: 11px;" />
                        <span class="ds-skel ds-skel-soft" style="width: 28px; height: 11px;" />
                      </span>
                    </div>
                  </div>
                  <div class="row-right">
                    <div class="row-telemetry is-skeleton">
                      <span class="skel-telemetry-num ds-skel ds-skel-strong" />
                      <span class="skel-telemetry-unit ds-skel ds-skel-soft" />
                    </div>
                    <span class="ds-skel ds-skel-soft ds-skel-round" style="width: 24px; height: 24px;" />
                  </div>
                </li>
              </template>
            </ul>

            <ForumQuietPostList
              v-else
              :key="postsLayout"
              class="chronicle-list"
              :class="{'is-grid': postsLayout === 'grid'}"
              :layout="postsLayout"
              :animate="animatePosts"
            >
              <li v-if="posts.length === 0" key="empty" class="forum-state-box is-empty">
                <template v-if="postsOnlyFeatured && postsSearch.trim()">
                  <h3>没有找到与「{{ postsSearch.trim() }}」相关的精华帖</h3>
                  <p>可尝试清空关键词、切换到全部分类，或关闭「只看精华」查看全部讨论。</p>
                  <div class="state-actions">
                    <n-button size="small" secondary @click="forum.setPostsSearch('')">清空搜索</n-button>
                    <n-button size="small" type="primary" secondary @click="forum.setPostsOnlyFeatured(false)">
                      查看全部帖子
                    </n-button>
                    <n-button
                      v-if="selectedCategoryId !== 0"
                      size="small"
                      secondary
                      @click="forum.selectCategory(0)"
                    >
                      在全部分类中搜索
                    </n-button>
                  </div>
                </template>
                <template v-else-if="postsOnlyFeatured">
                  <h3>{{ selectedCategoryId === 0 ? '目前还没有官方精华帖' : '当前分类下还没有精华帖' }}</h3>
                  <p>
                    {{
                      selectedCategoryId === 0
                        ? '高质量蓝图、深度攻略与社区推荐讨论经管理员设精后会置顶展示于此。'
                        : '可以查看全部分类的精华推荐，或关闭筛选浏览该分类的全部帖子。'
                    }}
                  </p>
                  <div class="state-actions">
                    <n-button size="small" type="primary" secondary @click="forum.setPostsOnlyFeatured(false)">
                      查看全部帖子
                    </n-button>
                    <n-button
                      v-if="selectedCategoryId !== 0"
                      size="small"
                      secondary
                      @click="forum.selectCategory(0)"
                    >
                      查看全部分类精华
                    </n-button>
                  </div>
                </template>
                <template v-else-if="postsSearch.trim()">
                  <h3>没有找到与「{{ postsSearch.trim() }}」相关的帖子</h3>
                  <p>换个关键词试试，或切换到「全部」分类查看更多讨论。</p>
                  <div class="state-actions">
                    <n-button size="small" secondary @click="forum.setPostsSearch('')">清空搜索</n-button>
                    <n-button
                      v-if="selectedCategoryId !== 0"
                      size="small"
                      type="primary"
                      secondary
                      @click="forum.selectCategory(0)"
                    >
                      在全部分类中搜索
                    </n-button>
                  </div>
                </template>
                <template v-else>
                  <h3>当前分类下还没有讨论</h3>
                  <p>发布第一篇帖子，支持在正文中插入截图、视频、蓝图、模组与主存档。</p>
                  <n-button type="primary" secondary @click="handleOpenStudioCompose()">
                    <template #icon><PenSquare :size="15" /></template>
                    发布第一篇帖子
                  </n-button>
                </template>
              </li>
              <template v-else-if="postsLayout === 'grid'">
                <li
                  v-for="item in posts"
                  :key="item.id"
                  class="chronicle-grid-item"
                >
                  <ForumPostCard
                    :post="item"
                    :server-address="serverEffectiveAddress"
                    :server-address-ready="serverAddressReady"
                    @open="forum.openPostDetail"
                    @open-author="openAuthor"
                  />
                </li>
              </template>
              <template v-else>
                <li
                  v-for="item in posts"
                  :key="item.id"
                  class="chronicle-row ds-bracket-hover"
                  :class="{'is-featured': Boolean(item.isFeatured)}"
                  tabindex="0"
                  @click="forum.openPostDetail(item.id)"
                  @keydown.enter.prevent="forum.openPostDetail(item.id)"
                >
                  <div class="row-cover" aria-hidden="true">
                    <ForumPostCoverThumb :resource-id="item.coverResourceId" :cover-preset="item.coverPreset" />
                  </div>
                  <div class="row-left">
                    <span class="cat-tag">
                      <i class="cat-bar-mark" :class="categoryToneClass(item.category)" aria-hidden="true" />
                      <span class="cat-name">{{ item.category?.name || '未分类' }}</span>
                    </span>
                    <time class="row-time type-mono" :title="formatDateTime(item.createdAt)">
                      {{ formatChronicleTime(item.createdAt) }}
                    </time>
                  </div>

                  <div class="row-center">
                    <div class="row-title-line">
                      <ForumFeaturedBadge
                        v-if="item.isFeatured"
                        size="sm"
                        :featured-at="item.featuredAt"
                      />
                      <h2 class="row-title" :title="item.title">{{ item.title }}</h2>
                    </div>
                    <p v-if="item.excerpt" class="row-excerpt">{{ item.excerpt }}</p>
                    <div class="row-sub">
                      <span class="row-inline-cat">
                        <i class="cat-bar-mark" :class="categoryToneClass(item.category)" aria-hidden="true" />
                        {{ item.category?.name || '未分类' }}
                      </span>
                      <button
                        type="button"
                        class="author-link-inline"
                        @click.stop="openAuthor(item.authorId)"
                      >
                        <img
                          class="mini-avatar"
                          :src="resolveUserAvatar(item.authorAvatar)"
                          alt=""
                          loading="lazy"
                          @error="handleAvatarError"
                        />
                        <span>{{ item.authorName }}</span>
                        <UserTitleBadge v-if="item.authorTitle" :title="item.authorTitle" size="xs" />
                      </button>
                      <span class="row-inline-time type-mono">{{ formatChronicleTime(item.createdAt) }}</span>
                      <!-- ~ 列表行次要互动计数（自动避开右上角当前排序主指标，零重复展示） -->
                      <span class="row-metrics" aria-label="帖子次要互动数据">
                        <span
                          v-if="primaryMetricKey !== 'views'"
                          class="row-metric"
                          :class="{'is-zero': !item.viewCount}"
                          :title="`浏览 ${formatForumExactCount(item.viewCount)}`"
                        >
                          <Eye :size="12.5" :stroke-width="1.85" aria-hidden="true" />
                          <span class="type-display">{{ formatForumCount(item.viewCount) }}</span>
                        </span>
                        <span
                          v-if="primaryMetricKey !== 'likes'"
                          class="row-metric"
                          :class="{'is-liked': Boolean(item.liked), 'is-zero': !item.likeCount}"
                          :title="`${item.liked ? '已赞 · ' : ''}点赞 ${formatForumExactCount(item.likeCount)}`"
                        >
                          <ThumbsUp :size="12" :stroke-width="1.9" :fill="item.liked ? 'currentColor' : 'none'" aria-hidden="true" />
                          <span class="type-display">{{ formatForumCount(item.likeCount) }}</span>
                        </span>
                        <span
                          v-if="primaryMetricKey !== 'favorites'"
                          class="row-metric"
                          :class="{'is-favorited': Boolean(item.favorited), 'is-zero': !item.favoriteCount}"
                          :title="`${item.favorited ? '已收藏 · ' : ''}收藏 ${formatForumExactCount(item.favoriteCount)}`"
                        >
                          <Bookmark :size="12" :stroke-width="1.9" :fill="item.favorited ? 'currentColor' : 'none'" aria-hidden="true" />
                          <span class="type-display">{{ formatForumCount(item.favoriteCount) }}</span>
                        </span>
                        <span
                          v-if="primaryMetricKey !== 'replies'"
                          class="row-metric"
                          :class="{'is-zero': !item.replyCount}"
                          :title="`回复 ${formatForumExactCount(item.replyCount)}`"
                        >
                          <MessageSquare :size="12" :stroke-width="1.85" aria-hidden="true" />
                          <span class="type-display">{{ formatForumCount(item.replyCount) }}</span>
                        </span>
                      </span>
                    </div>
                  </div>
                  <!-- ~ 列表行右侧机械仪表主指标与快捷分享（纯展示，随排序口径动态切换） -->
                  <div class="row-right">
                    <div
                      v-for="metric in [resolveForumPrimaryMetric(item, postsSort)]"
                      :key="metric.key"
                      class="row-telemetry"
                      :class="{
                        'is-zero': metric.count === 0,
                        'is-liked': metric.count > 0 && metric.activeTone === 'liked',
                        'is-favorited': metric.count > 0 && metric.activeTone === 'favorited',
                      }"
                      :title="metric.title"
                      :aria-label="metric.ariaLabel"
                    >
                      <span class="telemetry-value type-display">{{ metric.formatted }}</span>
                      <span class="telemetry-unit">{{ metric.label }}</span>
                    </div>
                    <!-- ~ 广场公开帖一键复制分享 -->
                    <ForumShareCopyButton :post-id="item.id" />
                  </div>
                </li>
              </template>
            </ForumQuietPostList>

            <footer v-if="postsTotal > postsPageSize" class="chronicle-pager">
              <n-pagination
                :page="postsPage"
                :page-size="postsPageSize"
                :item-count="postsTotal"
                @update:page="forum.changePostsPage"
              />
            </footer>
          </div>

          <!-- ~ 广场右下角悬浮发布入口 -->
          <!-- * 说明：将「发布帖子」固定在论坛广场右下角，释放顶部命令轨用于分类切换与关键词搜索 -->
          <!-- * 交互：点击进入发帖工作台，采用主题品牌主色与轻浮阴影保持高辨识度 -->
          <!-- * 依赖：forum.openCompose -->
          <!-- * 边界：仅在广场列表视图显示，列表底部与分页栏右侧已预留安全留白避免遮挡 -->
          <button
            type="button"
            class="forum-compose-fab"
            aria-label="发布帖子"
            @click="handleOpenStudioCompose()"
          >
            <PenSquare :size="16" aria-hidden="true" />
            <span>发布帖子</span>
          </button>
          </div>
        </div>

        <!-- ~ 视图二：自适应文章阅读与作者私读（宽屏双栏 + 窄屏正文优先单栏与按需目录抽屉） -->
        <!-- * 说明：宽屏左侧粘性承接博主资料卡、目录导航卡与最近打开标签卡，右侧展示完整正文与回复；窄容器下隐藏独立侧栏，切换为正文优先的单栏阅读流，按需提供正文前单行目录条与右侧滑出目录抽屉 -->
        <!-- * 交互：滚动阅读同步更新目录高亮、阅读进度与吸顶精简栏；点击目录项、最近打开标签或作者名可即时定位/切换 -->
        <!-- * 依赖：postDetail、detailPrivateMeta、recentPosts、ForumDetailSidebar、ForumDetailToc、ForumDetailRecentTabs、ForumBodyRenderer 与 ForumEditor -->
        <!-- * 边界：窄屏下短帖无分级标题时不展示空目录占位，正文结束直接衔接回复讨论区 -->
        <div v-else-if="viewMode === 'detail'" key="detail" class="forum-stage-frame is-detail-frame">
          <div class="forum-stage-view">
          <div v-if="detailRemoved && postDetail" class="forum-detail-unavailable">
            <span role="status">这篇帖子已不可见，你仍可阅读当前打开的内容。</span>
            <n-button text size="small" @click="forum.leaveRemovedDetail()">返回列表</n-button>
          </div>
          <div ref="detailScrollRef" class="editorial-scroll" @scroll.passive="handleDetailScroll">
            <div ref="editorialStageRef" class="editorial-stage">
              <div class="editorial-layout">
                <!-- 宽屏左侧常驻栏：博主卡与目录卡随 currentPostId 走 PageTransition，底部「最近打开」常驻可操作 -->
                <ForumDetailSidebar
                  v-if="!isCompactDetail"
                  :post="postDetail"
                  :loading="detailLoading"
                  :is-own-post="isOwnPostDetail"
                  :is-private="Boolean(detailPrivateMeta)"
                  :headings="articleHeadings"
                  :active-anchor-id="activeTocAnchorId"
                  :reading-progress="readingProgress"
                  :is-scrollable="isDetailScrollable"
                  :word-count="articleWordCount"
                  :replies-total="totalVisibleRepliesCount"
                  :resource-summary="articleResourceSummary"
                  :resource-items="articleResourceNavItems"
                  :recent-tabs="recentPosts"
                  :active-post-id="currentPostId"
                  @open-author="openAuthor"
                  @open-post="forum.openPostDetail($event)"
                  @jump-heading="jumpToArticleHeading"
                  @jump-section="jumpToDetailSection"
                  @jump-resource="jumpToDetailResource"
                  @select-recent-tab="handleSelectRecentTab"
                  @close-recent-tab="handleCloseRecentTab"
                  @close-other-recent-tabs="handleCloseOtherRecentTabs"
                />

                <!-- 主阅读列：按 currentPostId 走 Nuxt 4 风格 PageTransition（ds-page / out-in），与左栏同步退场与入场 -->
                <div class="editorial-main-shell">
                  <PageTransition>
                    <div :key="currentPostId" ref="detailMainContentRef" class="editorial-main">
                      <!-- ~ 发帖后审核等待与队列态 -->
                      <!-- * 说明：新帖发布后可能进入审核流程导致公开详情暂不可见；优先展示加载态并自动轮询结果，超时后提供私读预览、待审列表与返回入口 -->
                      <!-- * 交互：自动检测通过后直达公开详情；任意时刻可前往待审帖子或返回来源页，不阻塞用户继续浏览 -->
                      <!-- * 依赖：detailReviewWaiting、OrbitalLoader、forum.openPrivatePostDetail、forum.openSelfProfile 与 forum.retryPostReviewCheck -->
                      <!-- * 边界：切换页面或离开详情时自动停止轮询，不遗留后台定时器 -->
                      <div
                        v-if="detailReviewWaiting && !postDetail"
                        class="editorial-surface forum-state-box forum-review-wait-card"
                        :class="{'is-timeout': detailReviewWaiting.phase === 'timeout'}"
                        role="status"
                        aria-live="polite"
                      >
                        <OrbitalLoader v-if="detailReviewWaiting.phase === 'polling'" size="md" />
                        <span v-else class="review-wait-icon" aria-hidden="true">
                          <Clock :size="24" />
                        </span>

                        <h3>
                          {{ detailReviewWaiting.phase === 'polling' ? '帖子已提交，正在等待审核结果' : '帖子已进入审核队列' }}
                        </h3>
                        <p v-if="detailReviewWaiting.postTitle" class="review-wait-title">
                          《{{ detailReviewWaiting.postTitle }}》
                        </p>
                        <p>
                          <template v-if="detailReviewWaiting.phase === 'polling'">
                            正在自动查询审核状态（第 {{ detailReviewWaiting.attempt }} / {{ detailReviewWaiting.maxAttempts }} 次），通过后将自动进入帖子详情；你也可以先返回继续浏览。
                          </template>
                          <template v-else>
                            当前审核尚未完成，通过后将自动公开发布。你可以先查看帖子私读预览、前往待审列表跟进进度，或返回继续浏览。
                          </template>
                        </p>

                        <div class="state-actions">
                          <n-button
                            v-if="detailReviewWaiting.phase === 'timeout'"
                            size="small"
                            type="primary"
                            @click="forum.openPrivatePostDetail(detailReviewWaiting.postId, false)"
                          >
                            查看帖子预览
                          </n-button>
                          <n-button
                            size="small"
                            secondary
                            @click="forum.openSelfProfile({section: 'posts', status: 'pending', resetStack: true, force: true})"
                          >
                            前往待审帖子
                          </n-button>
                          <n-button
                            v-if="detailReviewWaiting.phase === 'timeout'"
                            size="small"
                            secondary
                            @click="forum.retryPostReviewCheck()"
                          >
                            重新检测
                          </n-button>
                          <n-button size="small" secondary @click="forum.goBack(true)">
                            {{ backButtonLabel }}
                          </n-button>
                        </div>
                      </div>

                      <div v-else-if="detailError && !postDetail" class="editorial-surface forum-state-box is-error">
                        <p>{{ detailError }}</p>
                        <n-button size="small" secondary @click="forum.goBack(true)">{{ backButtonLabel }}</n-button>
                      </div>

                      <div v-else-if="detailLoading && !postDetail" role="status" aria-label="正在读取帖子详情">
                        <section class="editorial-surface editorial-article-surface" aria-hidden="true">
                          <header class="article-header">
                            <div class="article-top-strip">
                              <div class="article-category">
                                <i class="cat-bar-mark tone-brand" />
                                <span class="ds-skel" style="width: 60px; height: 13px;" />
                              </div>
                              <div class="article-reading-stats">
                                <span class="ds-skel ds-skel-soft" style="width: 56px; height: 12px;" />
                                <span class="meta-sep">·</span>
                                <span class="ds-skel ds-skel-soft" style="width: 68px; height: 12px;" />
                                <span class="meta-sep">·</span>
                                <span class="ds-skel ds-skel-soft" style="width: 62px; height: 12px;" />
                              </div>
                            </div>

                            <div class="skel-article-title-block">
                              <span class="ds-skel ds-skel-strong" style="width: 78%; height: 26px;" />
                              <span class="ds-skel ds-skel-strong" style="width: 44%; height: 24px;" />
                            </div>

                            <div class="article-meta">
                              <span class="author-link-inline is-article is-static">
                                <span class="mini-avatar is-md ds-skel ds-skel-round" />
                                <span class="ds-skel" style="width: 78px; height: 13px;" />
                              </span>
                              <span class="meta-sep">·</span>
                              <span class="ds-skel ds-skel-soft" style="width: 118px; height: 12px;" />
                              <div class="article-meta-right">
                                <span class="ds-skel ds-skel-soft ds-skel-round" style="width: 52px; height: 24px;" />
                                <span class="ds-skel ds-skel-soft ds-skel-round" style="width: 74px; height: 24px;" />
                              </div>
                            </div>
                          </header>

                          <div class="editorial-article skel-prose-flow">
                            <div class="skel-prose-group">
                              <span class="ds-skel" style="width: 96%; height: 15px;" />
                              <span class="ds-skel" style="width: 91%; height: 15px;" />
                              <span class="ds-skel" style="width: 66%; height: 15px;" />
                            </div>

                            <div class="skel-prose-h2">
                              <span class="ds-skel ds-skel-strong" style="width: 34%; height: 19px;" />
                            </div>

                            <div class="skel-prose-group">
                              <span class="ds-skel" style="width: 100%; height: 15px;" />
                              <span class="ds-skel" style="width: 89%; height: 15px;" />
                              <span class="ds-skel" style="width: 74%; height: 15px;" />
                            </div>

                            <div class="skel-resource-card">
                              <span class="skel-resource-icon ds-skel ds-skel-round" />
                              <div class="skel-resource-info">
                                <span class="ds-skel ds-skel-strong" style="width: 44%; height: 14px;" />
                                <span class="ds-skel ds-skel-soft" style="width: 62%; height: 12px;" />
                              </div>
                              <span class="ds-skel ds-skel-round" style="width: 84px; height: 28px;" />
                            </div>

                            <div class="skel-prose-group">
                              <span class="ds-skel" style="width: 88%; height: 15px;" />
                              <span class="ds-skel" style="width: 52%; height: 15px;" />
                            </div>
                          </div>

                          <footer class="article-end-strip">
                            <div class="article-end-meta">
                              <span class="ds-skel ds-skel-soft" style="width: 156px; height: 12px;" />
                              <span class="meta-sep">·</span>
                              <span class="ds-skel ds-skel-soft" style="width: 72px; height: 12px;" />
                            </div>
                            <div class="article-end-actions">
                              <span class="ds-skel ds-skel-soft ds-skel-round" style="width: 74px; height: 24px;" />
                            </div>
                          </footer>
                        </section>

                        <section class="editorial-surface editorial-discussion-surface" aria-hidden="true">
                          <div class="section-rule-head">
                            <h2>评论</h2>
                            <span class="ds-skel ds-skel-soft" style="width: 20px; height: 13px;" />
                          </div>
                          <ul class="reply-stream">
                            <li v-for="(row, idx) in replySkeletonRows.slice(0, 2)" :key="idx" class="reply-entry is-skeleton">
                              <span class="reply-avatar-skel ds-skel ds-skel-round" />
                              <div class="reply-main">
                                <div class="reply-head">
                                  <span class="ds-skel ds-skel-strong" :style="{width: row.authorWidth, height: '13px'}" />
                                </div>
                                <div class="reply-body skel-reply-body">
                                  <span
                                    v-for="(lineWidth, lineIdx) in row.lines"
                                    :key="lineIdx"
                                    class="ds-skel"
                                    :style="{width: lineWidth, height: '14px'}"
                                  />
                                </div>
                                <div class="reply-meta-foot">
                                  <span class="ds-skel ds-skel-soft" :style="{width: row.timeWidth, height: '11px'}" />
                                </div>
                              </div>
                            </li>
                          </ul>
                        </section>
                      </div>

                      <template v-else-if="postDetail">
                        <!-- 非公开状态私读横幅（审核中 / 未通过 / 已下架） -->
                        <div v-if="privateStatusCopy && detailPrivateMeta" class="private-status-banner" :class="privateStatusCopy.tone">
                    <AlertCircle :size="16" class="private-status-icon" aria-hidden="true" />
                    <div class="private-status-text">
                      <strong>{{ privateStatusCopy.title }}</strong>
                      <p>{{ privateStatusCopy.desc }}</p>
                    </div>
                    <div class="private-status-actions">
                      <n-button
                        v-if="detailPrivateMeta.canRestore"
                        size="small"
                        type="primary"
                        :disabled="detailRemoved || Boolean(withdrawingPostId || deletingPostId)"
                        :loading="restoringPostId === postDetail.id"
                        @click="forum.restoreMyPost(postDetail.id)"
                      >
                        重新上架
                      </n-button>
                      <n-button
                        v-if="detailPrivateMeta.canEdit"
                        size="small"
                        :type="detailPrivateMeta.canRestore ? undefined : 'primary'"
                        :secondary="Boolean(detailPrivateMeta.canRestore)"
                        :disabled="detailRemoved"
                        @click="handleOpenStudioEditPost(postDetail.id)"
                      >
                        {{ detailPrivateMeta.status === 'rejected' ? '修改并重提' : '修改内容' }}
                      </n-button>
                      <n-button
                        v-if="detailPrivateMeta.canDelete"
                        size="small"
                        secondary
                        type="error"
                        :disabled="detailRemoved || Boolean(restoringPostId)"
                        :loading="deletingPostId === postDetail.id"
                        @click="detailDeleteConfirmOpen = true"
                      >
                        删除
                      </n-button>
                    </div>
                  </div>

                  <!-- 吸顶层保持零占位，让切换和回滚不会改变正文位置。 -->
                  <div class="reading-bar-slot">
                    <Transition name="reading-bar">
                      <div v-if="titlePinned" class="reading-bar" :class="{'is-featured': Boolean(postDetail.isFeatured)}">
                        <i class="cat-bar-mark" :class="categoryToneClass(postDetail.category)" aria-hidden="true" />
                        <ForumFeaturedBadge
                          v-if="postDetail.isFeatured"
                          size="xs"
                          :featured-at="postDetail.featuredAt"
                        />
                        <span class="reading-title" :title="postDetail.title">{{ postDetail.title }}</span>
                        <button type="button" class="reading-author-btn" @click="openAuthor(postDetail.authorId)">
                          {{ postDetail.authorName }}
                        </button>
                        <button
                          v-if="isCompactDetail"
                          type="button"
                          class="reading-toc-btn"
                          :class="{'is-active': tocDrawerOpen}"
                          :aria-expanded="tocDrawerOpen"
                          :aria-label="articleHeadings.length > 0 ? '打开文章目录' : '打开页面导航'"
                          @click="tocDrawerOpen = !tocDrawerOpen"
                        >
                          <ListTree :size="14" aria-hidden="true" />
                          <span class="reading-toc-label">{{ articleHeadings.length > 0 ? '目录' : '导航' }}</span>
                        </button>
                        <button v-if="!detailPrivateMeta" type="button" class="reading-replies" aria-label="跳至全部回复" @click="jumpToReplies">
                          <MessageSquare :size="15" aria-hidden="true" />
                          <span>{{ postDetail.replyCount }} 条回复</span>
                        </button>
                        <span
                          v-if="isDetailScrollable"
                          class="reading-bar-progress"
                          :style="{width: `${readingProgress}%`}"
                          aria-hidden="true"
                        />
                      </div>
                    </Transition>
                  </div>

                  <section class="editorial-surface editorial-article-surface">
                    <header
                      ref="articleHeader"
                      class="article-header"
                      :class="{
                        'is-featured': Boolean(postDetail.isFeatured),
                        'has-cover': Boolean(detailCoverUrl && !detailCoverFailed),
                      }"
                    >
                      <!-- ~ 帖子详情定高全幅封面横幅 -->
                      <!-- * 说明：全幅铺满正文面板顶部并严格限制最大高度；官方预选封面不纳入灯箱且随昼夜主题无缝切换，独立实景封面支持点击放大查看原图 -->
                      <!-- * 交互：独立实景封面点击或回车打开原图大图预览；加载中展示哑光底板并平滑淡入，失败时自动折叠不留空白 -->
                      <div
                        v-if="detailCoverUrl && !detailCoverFailed && detailCoverIsPreset"
                        class="article-cover-hero is-preset"
                        aria-hidden="true"
                      >
                        <span
                          class="ds-media-placeholder"
                          :class="{'is-loading': !detailCoverLoaded, 'is-loaded': detailCoverLoaded}"
                        />
                        <img
                          :key="detailCoverRenderKey"
                          ref="detailCoverImgRef"
                          class="article-cover-image"
                          :class="{'is-loaded': detailCoverLoaded}"
                          :src="detailCoverUrl"
                          alt=""
                          decoding="async"
                          @load="detailCoverLoaded = true"
                          @error="detailCoverFailed = true"
                        />
                      </div>
                      <button
                        v-else-if="detailCoverUrl && !detailCoverFailed"
                        type="button"
                        class="article-cover-hero ds-bracket-hover"
                        aria-label="查看完整封面原图"
                        @click="detailCoverLightboxOpen = true"
                      >
                        <span
                          class="ds-media-placeholder"
                          :class="{'is-loading': !detailCoverLoaded, 'is-loaded': detailCoverLoaded}"
                          aria-hidden="true"
                        />
                        <img
                          :key="detailCoverRenderKey"
                          ref="detailCoverImgRef"
                          class="article-cover-image"
                          :class="{'is-loaded': detailCoverLoaded}"
                          :src="detailCoverUrl"
                          alt="文章封面"
                          decoding="async"
                          @load="detailCoverLoaded = true"
                          @error="detailCoverFailed = true"
                        />
                        <span class="article-cover-scrim" aria-hidden="true" />
                        <span class="article-cover-zoom" aria-hidden="true">
                          <ZoomIn :size="12.5" />
                          <span>查看原图</span>
                        </span>
                      </button>

                      <div class="article-top-strip">
                        <div class="article-category">
                          <i class="cat-bar-mark" :class="categoryToneClass(postDetail.category)" aria-hidden="true" />
                          <span>{{ postDetail.category?.name || '未分类' }}</span>
                          <ForumFeaturedBadge
                            v-if="postDetail.isFeatured"
                            size="sm"
                            :featured-at="postDetail.featuredAt"
                          />
                          <n-tag v-if="postDetail.category && !postDetail.category.enabled" size="small" type="warning">原分类已停用</n-tag>
                        </div>

                        <div class="article-reading-stats" aria-label="阅读信息">
                          <span class="stat-pill" :title="`浏览量 ${formatForumExactCount(postDetail.viewCount)}`">
                            <Eye :size="12.5" aria-hidden="true" />
                            <span><span class="type-display">{{ formatForumCount(postDetail.viewCount) }}</span> 次浏览</span>
                          </span>
                          <span class="meta-sep" aria-hidden="true">·</span>
                          <span class="stat-pill">
                            <FileText :size="12" aria-hidden="true" />
                            <span>约 {{ articleWordCount }} 字</span>
                          </span>
                          <span class="meta-sep" aria-hidden="true">·</span>
                          <span class="stat-pill">
                            <Clock :size="12" aria-hidden="true" />
                            <span>{{ articleReadMinutes }} 分钟阅读</span>
                          </span>
                          <template v-if="articleResourceBannerText">
                            <span class="meta-sep" aria-hidden="true">·</span>
                            <button type="button" class="stat-pill is-link" @click="jumpToDetailSection('resources')">
                              <Package :size="12" aria-hidden="true" />
                              <span>{{ articleResourceBannerText }}</span>
                            </button>
                          </template>
                        </div>
                      </div>

                      <h1 class="article-title">{{ postDetail.title }}</h1>

                      <div class="article-meta" :class="{'has-title-cover': Boolean(detailAuthorCoverUrl)}">
                        <div v-if="detailAuthorCoverUrl" class="article-meta-backdrop" aria-hidden="true">
                          <img
                            :key="detailAuthorCoverUrl"
                            :src="detailAuthorCoverUrl"
                            alt=""
                            loading="lazy"
                            @error="onDetailCoverError"
                          />
                        </div>
                        <button type="button" class="author-link-inline is-article" @click="openAuthor(postDetail.authorId)">
                          <img
                            class="mini-avatar is-md"
                            :src="resolveUserAvatar(postDetail.authorAvatar)"
                            alt=""
                            @error="handleAvatarError"
                          />
                          <span class="meta-author">{{ postDetail.authorName }}</span>
                          <UserTitleBadge v-if="postDetail.authorTitle" :title="postDetail.authorTitle" size="sm" />
                        </button>
                        <span class="meta-sep" aria-hidden="true">·</span>
                        <time class="type-mono">{{ formatDateTime(postDetail.createdAt) }}</time>

                        <div class="article-meta-right">
                          <!-- ~ 公开帖分享卡片入口 -->
                          <!-- * 交互：点击弹出知乎风分享卡片弹窗，支持图片复制/保存与短链一键复制。 -->
                          <!-- * 边界：审核中、私有或已下架帖子不提供分享入口。 -->
                          <button
                            v-if="!detailPrivateMeta && !detailRemoved && !detailReviewWaiting"
                            type="button"
                            class="meta-action-btn"
                            :aria-expanded="detailShareModalOpen"
                            @click="detailShareModalOpen = true"
                          >
                            <Share2 :size="13" aria-hidden="true" />
                            <span>分享</span>
                          </button>
                          <!-- ~ 原生权限驱动的帖子精华与隐藏治理控件 -->
                          <!-- * 边界：严格受服务端 governanceCapabilities 门禁控制，无权限者完全不渲染 -->
                          <button
                            v-if="canFeatureCurrentPost"
                            type="button"
                            class="meta-action-btn"
                            :class="{'is-featured-active': Boolean(postDetail.isFeatured)}"
                            :disabled="detailRemoved || moderation.loading.value"
                            @click="handleTogglePostFeatured"
                          >
                            <Star :size="13" aria-hidden="true" />
                            <span>{{ postDetail.isFeatured ? '取消精华' : '设为精华' }}</span>
                          </button>
                          <button
                            v-if="canHideCurrentPost"
                            type="button"
                            class="meta-action-btn is-danger"
                            :disabled="detailRemoved || moderation.loading.value"
                            @click="openPostHideModal"
                          >
                            <EyeOff :size="13" aria-hidden="true" />
                            <span>隐藏帖子</span>
                          </button>
                          <template v-if="isOwnPostDetail && !detailPrivateMeta">
                            <button type="button" class="meta-action-btn" :disabled="detailRemoved" @click="handleOpenStudioEditPost(postDetail.id)">
                              <Pencil :size="13" aria-hidden="true" />
                              <span>编辑</span>
                            </button>
                            <button
                              v-if="canWithdrawCurrentDetail"
                              type="button"
                              class="meta-action-btn"
                              :disabled="detailRemoved || withdrawingPostId === postDetail.id"
                              @click="detailWithdrawConfirmOpen = true"
                            >
                              <EyeOff :size="13" aria-hidden="true" />
                              <span>{{ withdrawingPostId === postDetail.id ? '下架中…' : '下架' }}</span>
                            </button>
                            <button type="button" class="meta-action-btn is-danger" :disabled="detailRemoved" @click="detailDeleteConfirmOpen = true">
                              <Trash2 :size="13" aria-hidden="true" />
                              <span>删除</span>
                            </button>
                          </template>
                          <button
                            v-else-if="!detailPrivateMeta"
                            type="button"
                            class="meta-action-btn is-danger"
                            :disabled="detailRemoved"
                            @click="forum.openReport({targetType: 'post', targetId: postDetail.id, title: postDetail.title})"
                          >
                            <Flag :size="12.5" aria-hidden="true" />
                            <span>举报</span>
                          </button>
                          <button v-if="!detailPrivateMeta" type="button" class="reading-replies" @click="jumpToReplies">
                            <MessageSquare :size="14" aria-hidden="true" />
                            <span>{{ postDetail.replyCount }} 条回复</span>
                          </button>
                        </div>
                      </div>
                    </header>

                    <!-- 窄屏正文前单行可折叠目录条（仅正文存在分级标题时渲染） -->
                    <ForumDetailToc
                      v-if="isCompactDetail"
                      variant="inline"
                      :post-id="postDetail.id"
                      :is-private="Boolean(detailPrivateMeta)"
                      :headings="articleHeadings"
                      :active-anchor-id="activeTocAnchorId"
                      :reading-progress="readingProgress"
                      :is-scrollable="isDetailScrollable"
                      :replies-total="totalVisibleRepliesCount"
                      :resource-summary="articleResourceSummary"
                      :resource-items="articleResourceNavItems"
                      @jump-heading="jumpToArticleHeading"
                      @jump-section="jumpToDetailSection"
                      @jump-resource="jumpToDetailResource"
                    />

                    <article class="editorial-article" :aria-label="postDetail.title">
                      <div ref="articleBodyRef" class="article-body">
                        <ForumBodyRenderer
                          :body="postDetail.body"
                          :body-format="postDetail.bodyFormat"
                          allow-text-style
                          :body-blocks="postDetail.bodyBlocks"
                          :resources="postDetail.resources"
                          :embeds="postDetail.embeds"
                          :surveys="postDetail.surveys"
                          :mentions="postDetail.mentions"
                          :current-user-id="currentUserId"
                          :busy-action="busyResourceAction"
                          :collapsible-blueprint-preview="postBlueprintCount >= 2"
                          @open-codex="handleOpenCodex"
                          @open-author="openAuthor"
                          @copy-blueprint="forum.handleCopyBlueprint"
                          @import-blueprint="forum.handleImportBlueprint"
                          @import-save="forum.handleImportSave"
                          @import-mod="forum.handleImportMod"
                          @open-thunderstore="forum.handleOpenThunderstore"
                          @report-resource="(res) => forum.openReport({targetType: 'resource', targetId: res.id, title: res.name || `资源 #${res.id}`})"
                        >
                          <template #embed="{segment}">
                            <ForumEmbedCard
                              :state="'state' in segment ? segment.state : 'visible'"
                              :embed="segment.embed"
                            />
                          </template>
                          <template #survey="{segment}">
                            <ForumSurveyCard
                              :state="'state' in segment ? segment.state : 'visible'"
                              :survey="'surveyId' in segment ? segment.survey : undefined"
                              :is-author="isOwnPostDetail"
                              :pending="'surveyId' in segment && segment.survey ? forum.surveyPending(segment.survey.id) : false"
                              @submit="(surveyId, choices) => void forum.submitSurveyResponse(surveyId, choices)"
                              @toggle-state="(surveyId, nextState) => void forum.setSurveyState(surveyId, nextState)"
                            />
                          </template>
                        </ForumBodyRenderer>
                      </div>
                    </article>

                    <!-- ~ 未公开私读帖只读统计条（公开帖点赞与收藏统一收拢至右下角悬浮操作坞） -->
                    <div
                      v-if="detailPrivateMeta"
                      class="article-interaction-bar is-private"
                      aria-label="只读互动统计"
                    >
                      <div class="interaction-readonly-metrics">
                        <span class="readonly-metric" :title="`浏览 ${formatForumExactCount(postDetail.viewCount)}`">
                          <Eye :size="13" aria-hidden="true" />
                          <span>浏览 <strong class="type-display">{{ formatForumCount(postDetail.viewCount) }}</strong></span>
                        </span>
                        <span class="meta-sep" aria-hidden="true">·</span>
                        <span class="readonly-metric" :title="`获赞 ${formatForumExactCount(postDetail.likeCount)}`">
                          <ThumbsUp :size="12.5" aria-hidden="true" />
                          <span>获赞 <strong class="type-display">{{ formatForumCount(postDetail.likeCount) }}</strong></span>
                        </span>
                        <span class="meta-sep" aria-hidden="true">·</span>
                        <span class="readonly-metric" :title="`收藏 ${formatForumExactCount(postDetail.favoriteCount)}`">
                          <Bookmark :size="12.5" aria-hidden="true" />
                          <span>收藏 <strong class="type-display">{{ formatForumCount(postDetail.favoriteCount) }}</strong></span>
                        </span>
                      </div>
                      <span class="interaction-private-hint">未公开帖子仅展示只读统计</span>
                    </div>

                    <footer class="article-end-strip">
                      <div class="article-end-meta">
                        <span>发布于 <time class="type-mono">{{ formatDateTime(postDetail.createdAt) }}</time></span>
                        <span class="meta-sep" aria-hidden="true">·</span>
                        <span>板块：{{ postDetail.category?.name || '未分类' }}</span>
                      </div>

                      <div class="article-end-actions">
                        <button
                          v-if="!detailPrivateMeta"
                          type="button"
                          class="meta-action-btn"
                          :disabled="detailRemoved"
                          @click="jumpToDetailSection('composer')"
                        >
                          <PenLine :size="13" aria-hidden="true" />
                          <span>参与讨论</span>
                        </button>
                        <button
                          v-if="isOwnPostDetail && (!detailPrivateMeta || detailPrivateMeta.canEdit)"
                          type="button"
                          class="meta-action-btn"
                          :disabled="detailRemoved"
                          @click="handleOpenStudioEditPost(postDetail.id)"
                        >
                          <Pencil :size="13" aria-hidden="true" />
                          <span>编辑帖子</span>
                        </button>
                      </div>
                    </footer>
                  </section>

                  <!-- 非公开帖暂不展示回复区 -->
                  <div v-if="detailPrivateMeta" class="editorial-surface private-replies-note">
                    帖子公开后将正常开放社区回复。
                  </div>

                  <section v-else class="editorial-surface editorial-discussion-surface" aria-label="帖子讨论区">
                    <div class="editorial-replies" aria-label="回复列表">
                      <div class="section-rule-head">
                        <h2 ref="repliesHeading" tabindex="-1">评论</h2>
                        <span v-if="totalVisibleRepliesCount > 0" class="section-count type-display">{{ totalVisibleRepliesCount }}</span>
                      </div>

                      <div v-if="repliesError" class="forum-state-box is-error">
                        <p>{{ repliesError }}</p>
                        <n-button size="small" secondary :disabled="detailRemoved" @click="forum.loadReplies()">重试</n-button>
                      </div>

                      <ul v-else-if="repliesLoading && replies.length === 0" class="reply-stream" role="status" aria-label="正在加载回复">
                        <li v-for="(row, idx) in replySkeletonRows" :key="idx" class="reply-entry is-skeleton" aria-hidden="true">
                          <span class="reply-avatar-skel ds-skel ds-skel-round" />
                          <div class="reply-main">
                            <div class="reply-head">
                              <span class="ds-skel ds-skel-strong" :style="{width: row.authorWidth, height: '13px'}" />
                            </div>
                            <div class="reply-body skel-reply-body">
                              <span
                                v-for="(lineWidth, lineIdx) in row.lines"
                                :key="lineIdx"
                                class="ds-skel"
                                :style="{width: lineWidth, height: '14px'}"
                              />
                            </div>
                            <div class="reply-meta-foot">
                              <span class="ds-skel ds-skel-soft" :style="{width: row.timeWidth, height: '11px'}" />
                            </div>
                          </div>
                        </li>
                      </ul>

                      <ForumReplyTransitionList v-else class="reply-stream" :animate="animateReplies">
                        <li v-if="replies.length === 0" key="empty-replies" class="replies-hint">
                          还没有评论，在下方写下第一条讨论。
                        </li>
                        <li
                          v-for="reply in replies"
                          :key="reply.id"
                          class="reply-entry"
                          :data-reply-id="reply.id"
                          :class="{'is-review-target': focusedReplyId === reply.id}"
                          tabindex="-1"
                        >
                          <button
                            type="button"
                            class="reply-avatar-btn"
                            :aria-label="`查看 ${reply.authorName} 的主页`"
                            @click="openAuthor(reply.authorId)"
                          >
                            <img
                              class="reply-avatar"
                              :src="resolveUserAvatar(reply.authorAvatar)"
                              alt=""
                              loading="lazy"
                              @error="handleAvatarError"
                            />
                          </button>

                          <div class="reply-main">
                            <div class="reply-head">
                              <div class="reply-author">
                                <button type="button" class="reply-author-name" @click="openAuthor(reply.authorId)">
                                  {{ reply.authorName }}
                                </button>
                                <UserTitleBadge v-if="reply.authorTitle" :title="reply.authorTitle" size="xs" />
                                <span v-if="isPostAuthorReply(reply, postDetail)" class="reply-op-badge">楼主</span>
                              </div>
                            </div>

                            <div class="reply-body">
                              <ForumBodyRenderer
                                :body="reply.body"
                                :body-format="reply.bodyFormat"
                                :body-blocks="reply.bodyBlocks"
                                :resources="reply.resources"
                                :mentions="reply.mentions"
                                :current-user-id="currentUserId"
                                :busy-action="busyResourceAction"
                                collapsible-blueprint-preview
                                @open-codex="handleOpenCodex"
                                @open-author="openAuthor"
                                @copy-blueprint="forum.handleCopyBlueprint"
                                @import-blueprint="forum.handleImportBlueprint"
                                @report-resource="(res) => forum.openReport({targetType: 'resource', targetId: res.id, title: res.name || `资源 #${res.id}`})"
                              />
                            </div>

                            <div class="reply-meta-foot">
                              <time class="reply-time type-mono" :title="formatDateTime(reply.createdAt)">
                                {{ formatChronicleTime(reply.createdAt) }}
                              </time>
                              <button
                                type="button"
                                class="reply-like-btn"
                                :class="{
                                  'is-liked': Boolean(reply.liked),
                                  'is-zero': !reply.likeCount,
                                  'is-pending': replyLikePendingIds.has(reply.id),
                                }"
                                :disabled="detailRemoved || replyLikePendingIds.has(reply.id)"
                                :aria-pressed="Boolean(reply.liked)"
                                :aria-busy="replyLikePendingIds.has(reply.id)"
                                :aria-label="reply.liked ? `取消点赞，当前 ${formatForumExactCount(reply.likeCount)} 赞` : `点赞回复，当前 ${formatForumExactCount(reply.likeCount)} 赞`"
                                :title="reply.liked ? `已赞 · ${formatForumExactCount(reply.likeCount)}` : `点赞 · ${formatForumExactCount(reply.likeCount)}`"
                                @click="forum.toggleReplyLike(reply.id, reply.rootReplyId)"
                              >
                                <ThumbsUp
                                  :size="12"
                                  :stroke-width="1.9"
                                  :fill="reply.liked ? 'currentColor' : 'none'"
                                  aria-hidden="true"
                                />
                                <span class="type-display">{{ formatForumCount(reply.likeCount) }}</span>
                              </button>
                              <button
                                type="button"
                                class="reply-action-btn"
                                :disabled="detailRemoved || deletingReplyId === reply.id"
                                @click="handleTriggerReply(reply)"
                              >
                                回复
                              </button>
                              <n-popconfirm
                                v-if="isOwnReply(reply)"
                                :show="withdrawConfirmReplyId === reply.id"
                                positive-text="确认撤回"
                                negative-text="取消"
                                :positive-button-props="{type: 'error', loading: deletingReplyId === reply.id}"
                                @update:show="(open: boolean) => setWithdrawConfirmOpen(reply.id, open)"
                                @positive-click="handleConfirmWithdrawReply(reply)"
                              >
                                <template #trigger>
                                  <button
                                    type="button"
                                    class="reply-withdraw-btn"
                                    :class="{'is-active': withdrawConfirmReplyId === reply.id || deletingReplyId === reply.id}"
                                    :disabled="detailRemoved || deletingReplyId > 0"
                                  >
                                    {{ deletingReplyId === reply.id ? '撤回中…' : '撤回' }}
                                  </button>
                                </template>
                                {{ getWithdrawConfirmText(reply) }}
                              </n-popconfirm>
                              <button
                                v-else
                                type="button"
                                class="reply-report-btn"
                                :disabled="detailRemoved"
                                @click="forum.openReport({targetType: 'reply', targetId: reply.id, title: `${reply.authorName} 的回复`})"
                              >
                                举报
                              </button>
                              <template v-if="!isOwnReply(reply)">
                                <button
                                  v-if="canWithdrawOtherReply"
                                  type="button"
                                  class="reply-mod-btn is-warning"
                                  :disabled="detailRemoved || moderation.loading.value"
                                  @click="openReplyGovernanceModal('withdraw-reply', reply)"
                                >
                                  <Undo2 :size="11.5" aria-hidden="true" />
                                  <span>版务撤回</span>
                                </button>
                                <button
                                  v-if="canHideOtherReply"
                                  type="button"
                                  class="reply-mod-btn is-danger"
                                  :disabled="detailRemoved || moderation.loading.value"
                                  @click="openReplyGovernanceModal('hide-reply', reply)"
                                >
                                  <EyeOff :size="11.5" aria-hidden="true" />
                                  <span>隐藏回复</span>
                                </button>
                              </template>
                            </div>

                            <!-- ~ 主楼下层子回复线程轨与行内回复框 -->
                            <!-- * 说明：去除嵌套灰框与多余横向分割线，改以克制的左侧 2px 线程导轨组织二级讨论 -->
                            <!-- * 交互：折叠态最多展示 3 条子回复，超出部分隐藏并支持点击展开（10 条/页）与收起；30 秒轮询静默同步并附带进出动效 -->
                            <!-- * 依赖：childThreads、inlineReplyDraft、animateChildReplies、ForumReplyTransitionList 与 ForumEditor -->
                            <!-- * 边界：删除自动填入的初始 @ 胶囊后自动解除 replyToReplyId，允许按主楼发表或随时取消 -->
                            <div v-if="hasChildThreadSection(reply)" class="reply-children-shell">
                              <ForumReplyTransitionList
                                v-if="getVisibleChildReplies(reply).length > 0"
                                class="reply-children-list"
                                :animate="animateChildReplies"
                                stagger
                              >
                                <li
                                  v-for="child in getVisibleChildReplies(reply)"
                                  :key="child.id"
                                  class="reply-child-entry"
                                  :data-reply-id="child.id"
                                  :class="{'is-review-target': focusedReplyId === child.id}"
                                  tabindex="-1"
                                >
                                  <button
                                    type="button"
                                    class="reply-avatar-btn is-child"
                                    :aria-label="`查看 ${resolveReplyAuthorDisplay(child).name} 的主页`"
                                    @click="openAuthor(child.authorId)"
                                  >
                                    <img
                                      class="reply-avatar is-child"
                                      :src="resolveUserAvatar(resolveReplyAuthorDisplay(child).avatar)"
                                      alt=""
                                      loading="lazy"
                                      @error="handleAvatarError"
                                    />
                                  </button>

                                  <div class="reply-main">
                                    <div class="reply-head is-child">
                                      <div class="reply-author">
                                        <button type="button" class="reply-author-name" @click="openAuthor(child.authorId)">
                                          {{ resolveReplyAuthorDisplay(child).name }}
                                        </button>
                                        <UserTitleBadge v-if="child.authorTitle" :title="child.authorTitle" size="xs" />
                                        <span v-if="isPostAuthorReply(child, postDetail)" class="reply-op-badge">楼主</span>
                                      </div>
                                    </div>

                                    <div class="reply-body is-child">
                                      <ForumBodyRenderer
                                        :body="child.body"
                                        :body-format="child.bodyFormat"
                                        :body-blocks="child.bodyBlocks"
                                        :resources="child.resources"
                                        :mentions="child.mentions"
                                        :current-user-id="currentUserId"
                                        :busy-action="busyResourceAction"
                                        collapsible-blueprint-preview
                                        @open-codex="handleOpenCodex"
                                        @open-author="openAuthor"
                                        @copy-blueprint="forum.handleCopyBlueprint"
                                        @import-blueprint="forum.handleImportBlueprint"
                                        @report-resource="(res) => forum.openReport({targetType: 'resource', targetId: res.id, title: res.name || `资源 #${res.id}`})"
                                      />
                                    </div>

                                    <div class="reply-meta-foot is-child">
                                      <time class="reply-time type-mono" :title="formatDateTime(child.createdAt)">
                                        {{ formatChronicleTime(child.createdAt) }}
                                      </time>
                                      <button
                                        type="button"
                                        class="reply-like-btn"
                                        :class="{
                                          'is-liked': Boolean(child.liked),
                                          'is-zero': !child.likeCount,
                                          'is-pending': replyLikePendingIds.has(child.id),
                                        }"
                                        :disabled="detailRemoved || replyLikePendingIds.has(child.id)"
                                        :aria-pressed="Boolean(child.liked)"
                                        :aria-busy="replyLikePendingIds.has(child.id)"
                                        :aria-label="child.liked ? `取消点赞，当前 ${formatForumExactCount(child.likeCount)} 赞` : `点赞回复，当前 ${formatForumExactCount(child.likeCount)} 赞`"
                                        :title="child.liked ? `已赞 · ${formatForumExactCount(child.likeCount)}` : `点赞 · ${formatForumExactCount(child.likeCount)}`"
                                        @click="forum.toggleReplyLike(child.id, child.rootReplyId || reply.id)"
                                      >
                                        <ThumbsUp
                                          :size="11.5"
                                          :stroke-width="1.9"
                                          :fill="child.liked ? 'currentColor' : 'none'"
                                          aria-hidden="true"
                                        />
                                        <span class="type-display">{{ formatForumCount(child.likeCount) }}</span>
                                      </button>
                                      <button
                                        type="button"
                                        class="reply-action-btn"
                                        :disabled="detailRemoved || deletingReplyId === child.id"
                                        @click="handleTriggerReply(child)"
                                      >
                                        回复
                                      </button>
                                      <n-popconfirm
                                        v-if="isOwnReply(child)"
                                        :show="withdrawConfirmReplyId === child.id"
                                        positive-text="确认撤回"
                                        negative-text="取消"
                                        :positive-button-props="{type: 'error', loading: deletingReplyId === child.id}"
                                        @update:show="(open: boolean) => setWithdrawConfirmOpen(child.id, open)"
                                        @positive-click="handleConfirmWithdrawReply(child)"
                                      >
                                        <template #trigger>
                                          <button
                                            type="button"
                                            class="reply-withdraw-btn"
                                            :class="{'is-active': withdrawConfirmReplyId === child.id || deletingReplyId === child.id}"
                                            :disabled="detailRemoved || deletingReplyId > 0"
                                          >
                                            {{ deletingReplyId === child.id ? '撤回中…' : '撤回' }}
                                          </button>
                                        </template>
                                        {{ getWithdrawConfirmText(child) }}
                                      </n-popconfirm>
                                      <button
                                        v-else
                                        type="button"
                                        class="reply-report-btn"
                                        :disabled="detailRemoved"
                                        @click="forum.openReport({targetType: 'reply', targetId: child.id, title: `${child.authorName} 的回复`})"
                                      >
                                        举报
                                      </button>
                                      <template v-if="!isOwnReply(child)">
                                        <button
                                          v-if="canWithdrawOtherReply"
                                          type="button"
                                          class="reply-mod-btn is-warning"
                                          :disabled="detailRemoved || moderation.loading.value"
                                          @click="openReplyGovernanceModal('withdraw-reply', child)"
                                        >
                                          <Undo2 :size="11.5" aria-hidden="true" />
                                          <span>版务撤回</span>
                                        </button>
                                        <button
                                          v-if="canHideOtherReply"
                                          type="button"
                                          class="reply-mod-btn is-danger"
                                          :disabled="detailRemoved || moderation.loading.value"
                                          @click="openReplyGovernanceModal('hide-reply', child)"
                                        >
                                          <EyeOff :size="11.5" aria-hidden="true" />
                                          <span>隐藏回复</span>
                                        </button>
                                      </template>
                                    </div>
                                  </div>
                                </li>
                              </ForumReplyTransitionList>

                              <div v-if="childThreads[reply.id]?.loading" class="reply-children-status">
                                <OrbitalLoader size="xs" inline label="加载中…" />
                              </div>
                              <div v-else-if="childThreads[reply.id]?.error" class="reply-children-status is-error">
                                <span>{{ childThreads[reply.id].error }}</span>
                                <button
                                  type="button"
                                  class="reply-children-toggle"
                                  @click="forum.loadReplyChildren(reply.id, childThreads[reply.id].page, true)"
                                >
                                  重试
                                </button>
                              </div>

                              <div
                                v-if="!childThreads[reply.id]?.expanded && getRemainingCollapsedChildren(reply) > 0"
                                class="reply-children-footer"
                              >
                                <button
                                  type="button"
                                  class="reply-children-toggle"
                                  :disabled="detailRemoved"
                                  @click="forum.loadReplyChildren(reply.id, 1)"
                                >
                                  <ChevronDown :size="13" aria-hidden="true" />
                                  <span>展开其余 {{ getRemainingCollapsedChildren(reply) }} 条回复</span>
                                </button>
                              </div>

                              <div v-else-if="childThreads[reply.id]?.expanded" class="reply-children-footer is-expanded">
                                <n-pagination
                                  v-if="childThreads[reply.id].total > childThreads[reply.id].pageSize"
                                  size="small"
                                  :page="childThreads[reply.id].page"
                                  :page-size="childThreads[reply.id].pageSize"
                                  :item-count="childThreads[reply.id].total"
                                  :disabled="detailRemoved || childThreads[reply.id].loading"
                                  @update:page="(page) => forum.changeReplyChildrenPage(reply.id, page)"
                                />
                                <button
                                  type="button"
                                  class="reply-children-toggle"
                                  :disabled="childThreads[reply.id].loading"
                                  @click="forum.collapseReplyChildren(reply.id)"
                                >
                                  <ChevronUp :size="13" aria-hidden="true" />
                                  <span>收起</span>
                                </button>
                              </div>

                              <div v-if="inlineReplyDraft.rootReplyId === reply.id" class="reply-inline-composer">
                                <ForumEditor
                                  :ref="(el) => bindInlineReplyEditor(reply.id, el)"
                                  v-model="inlineReplyDraft.body"
                                  v-model:reply-to-reply-id="inlineReplyDraft.replyToReplyId"
                                  :bindings="inlineReplyDraft.bindings"
                                  :quota-preflight="inlineReplyQuotaPreflight"
                                  mode="reply"
                                  compact
                                  :post-id="currentPostId"
                                  :local-participants="mentionLocalParticipants"
                                  :min-height="58"
                                  :disabled="inlineReplyDraft.submitting || detailRemoved"
                                  placeholder="写下回复，输入 @ 可提及他人…"
                                >
                                  <template #actions>
                                    <span v-if="inlineReplyDraft.lastError" class="composer-error">{{ inlineReplyDraft.lastError }}</span>
                                    <n-button
                                      quaternary
                                      size="small"
                                      :disabled="inlineReplyDraft.submitting"
                                      @click="forum.closeInlineReply()"
                                    >
                                      取消
                                    </n-button>
                                    <n-button
                                      type="primary"
                                      size="small"
                                      :loading="inlineReplyDraft.submitting"
                                      :disabled="detailRemoved"
                                      @click="forum.submitInlineReply()"
                                    >
                                      {{ inlineReplyDraft.lastError ? '重试' : '回复' }}
                                    </n-button>
                                  </template>
                                </ForumEditor>
                              </div>
                            </div>
                          </div>
                        </li>
                      </ForumReplyTransitionList>

                      <footer v-if="repliesTotal > repliesPageSize" class="chronicle-pager">
                        <n-pagination
                          :page="repliesPage"
                          :page-size="repliesPageSize"
                          :item-count="repliesTotal"
                          :disabled="detailRemoved"
                          @update:page="forum.changeRepliesPage"
                        />
                      </footer>
                    </div>

                    <section ref="composerSectionRef" class="editorial-composer" aria-label="发表回复">
                      <ForumMuteBanner
                        v-if="selfMuteStatus?.muted"
                        class="composer-mute-banner"
                        variant="self"
                        compact
                        :mute="selfMuteStatus"
                      />
                      <p v-if="replyDraft.lastError" class="composer-error is-block">{{ replyDraft.lastError }}</p>

                      <ForumEditor
                        v-model="replyDraft.body"
                        :bindings="replyDraft.bindings"
                        :quota-preflight="replyQuotaPreflight"
                        mode="reply"
                        compact
                        :post-id="currentPostId"
                        :local-participants="mentionLocalParticipants"
                        :min-height="72"
                        :disabled="replyDraft.submitting || detailRemoved"
                        placeholder="写下你的想法，输入 @ 可提及他人…"
                      >
                        <template #actions>
                          <n-button
                            v-if="hasReplyDraftContent"
                            quaternary
                            size="small"
                            :disabled="replyDraft.submitting || detailRemoved"
                            @click="forum.resetReplyDraft()"
                          >
                            清空
                          </n-button>
                          <n-button
                            type="primary"
                            size="small"
                            :loading="replyDraft.submitting"
                            :disabled="detailRemoved"
                            @click="forum.submitReply()"
                          >
                            {{ replyDraft.lastError ? '重试' : '回复' }}
                          </n-button>
                        </template>
                      </ForumEditor>
                    </section>
                  </section>
                      </template>
                    </div>
                  </PageTransition>
                </div>
              </div>
            </div>
          </div>

          <!-- ~ 详情页右下角悬浮操作坞 -->
          <!-- * 说明：采用「回到顶部（动态顶槽，避免下方按钮位移） / 互动三联（点赞·收藏·分享） / 工具与管理（目录·刷新·编辑·删除或举报） / 返回」分组排序 -->
          <aside class="detail-floating-dock" aria-label="帖子操作">
            <Transition name="float-btn">
              <n-tooltip v-if="showBackToTop" placement="left">
                <template #trigger>
                  <button
                    type="button"
                    class="floating-icon-btn ds-bracket-hover"
                    aria-label="回到顶部"
                    @click="scrollDetailToTop"
                  >
                    <ArrowUp :size="16" :stroke-width="1.75" aria-hidden="true" />
                  </button>
                </template>
                回到顶部
              </n-tooltip>
            </Transition>

            <!-- ~ 互动三联：点赞 / 收藏 / 分享（仅公开可见且未移除的帖子展示） -->
            <template v-if="postDetail && !detailPrivateMeta && !detailRemoved && !detailReviewWaiting">
              <n-tooltip placement="left">
                <template #trigger>
                  <button
                    type="button"
                    class="floating-icon-btn ds-bracket-hover"
                    :class="{'is-liked': Boolean(postDetail.liked), 'is-pending': postLikePending}"
                    :disabled="detailRemoved || postLikePending"
                    :aria-pressed="Boolean(postDetail.liked)"
                    :aria-busy="postLikePending"
                    :aria-label="postDetail.liked ? '取消点赞' : '点赞帖子'"
                    @click="forum.togglePostLike(postDetail.id)"
                  >
                    <ThumbsUp
                      :size="16"
                      :stroke-width="1.75"
                      :fill="postDetail.liked ? 'currentColor' : 'none'"
                      aria-hidden="true"
                    />
                  </button>
                </template>
                {{ postDetail.liked ? `已赞 · 取消点赞（${formatForumExactCount(postDetail.likeCount)}）` : `点赞帖子（${formatForumExactCount(postDetail.likeCount)}）` }}
              </n-tooltip>

              <n-tooltip placement="left">
                <template #trigger>
                  <button
                    type="button"
                    class="floating-icon-btn ds-bracket-hover"
                    :class="{'is-favorited': Boolean(postDetail.favorited), 'is-pending': postFavoritePending}"
                    :disabled="detailRemoved || postFavoritePending"
                    :aria-pressed="Boolean(postDetail.favorited)"
                    :aria-busy="postFavoritePending"
                    :aria-label="postDetail.favorited ? '取消收藏' : '收藏帖子'"
                    @click="forum.togglePostFavorite(postDetail.id)"
                  >
                    <Bookmark
                      :size="16"
                      :stroke-width="1.75"
                      :fill="postDetail.favorited ? 'currentColor' : 'none'"
                      aria-hidden="true"
                    />
                  </button>
                </template>
                {{ postDetail.favorited ? `已收藏 · 取消收藏（${formatForumExactCount(postDetail.favoriteCount)}）` : `收藏帖子（${formatForumExactCount(postDetail.favoriteCount)}）` }}
              </n-tooltip>

              <n-tooltip placement="left">
                <template #trigger>
                  <button
                    type="button"
                    class="floating-icon-btn ds-bracket-hover"
                    :class="{'is-active': detailShareModalOpen}"
                    :aria-expanded="detailShareModalOpen"
                    aria-label="分享帖子"
                    @click="detailShareModalOpen = true"
                  >
                    <Share2 :size="16" :stroke-width="1.75" aria-hidden="true" />
                  </button>
                </template>
                分享帖子
              </n-tooltip>

              <span class="floating-dock-divider" aria-hidden="true" />
            </template>

            <!-- ~ 阅读工具与帖子管理：目录 / 刷新 / 编辑 / 删除或举报 -->
            <n-tooltip v-if="isCompactDetail && postDetail" placement="left">
              <template #trigger>
                <button
                  type="button"
                  class="floating-icon-btn ds-bracket-hover"
                  :class="{'is-active': tocDrawerOpen}"
                  :aria-expanded="tocDrawerOpen"
                  :aria-label="articleHeadings.length > 0 ? '打开文章目录' : '打开页面导航'"
                  @click="tocDrawerOpen = !tocDrawerOpen"
                >
                  <ListTree :size="16" :stroke-width="1.75" aria-hidden="true" />
                </button>
              </template>
              {{ articleHeadings.length > 0 ? '文章目录' : '页面导航' }}
            </n-tooltip>

            <n-tooltip placement="left">
              <template #trigger>
                <button
                  type="button"
                  class="floating-icon-btn ds-bracket-hover"
                  :class="{'is-spinning': detailLoading || repliesLoading || detailReviewWaiting?.phase === 'polling'}"
                  :disabled="detailRemoved || detailLoading || repliesLoading || detailReviewWaiting?.phase === 'polling'"
                  aria-label="刷新帖子"
                  @click="handleRefreshCurrentDetail"
                >
                  <RefreshCw :size="16" :stroke-width="1.75" aria-hidden="true" />
                </button>
              </template>
              刷新帖子
            </n-tooltip>

            <n-tooltip v-if="postDetail && isOwnPostDetail && (!detailPrivateMeta || detailPrivateMeta.canEdit)" placement="left">
              <template #trigger>
                <button
                  type="button"
                  class="floating-icon-btn ds-bracket-hover"
                  :disabled="detailRemoved"
                  aria-label="编辑帖子"
                  @click="handleOpenStudioEditPost(postDetail.id)"
                >
                  <Pencil :size="16" :stroke-width="1.75" aria-hidden="true" />
                </button>
              </template>
              编辑帖子
            </n-tooltip>

            <n-tooltip v-if="canWithdrawCurrentDetail" placement="left">
              <template #trigger>
                <button
                  type="button"
                  class="floating-icon-btn ds-bracket-hover"
                  :disabled="detailRemoved || withdrawingPostId === postDetail?.id"
                  aria-label="下架帖子"
                  @click="detailWithdrawConfirmOpen = true"
                >
                  <EyeOff :size="16" :stroke-width="1.75" aria-hidden="true" />
                </button>
              </template>
              下架帖子
            </n-tooltip>

            <n-tooltip v-else-if="canRestoreCurrentDetail" placement="left">
              <template #trigger>
                <button
                  type="button"
                  class="floating-icon-btn ds-bracket-hover"
                  :disabled="detailRemoved || restoringPostId === postDetail?.id"
                  aria-label="重新上架"
                  @click="postDetail && forum.restoreMyPost(postDetail.id)"
                >
                  <RotateCcw :size="16" :stroke-width="1.75" aria-hidden="true" />
                </button>
              </template>
              重新上架
            </n-tooltip>

            <n-tooltip v-if="postDetail && isOwnPostDetail" placement="left">
              <template #trigger>
                <button
                  type="button"
                  class="floating-icon-btn is-danger ds-bracket-hover"
                  :disabled="detailRemoved"
                  aria-label="删除帖子"
                  @click="detailDeleteConfirmOpen = true"
                >
                  <Trash2 :size="16" :stroke-width="1.75" aria-hidden="true" />
                </button>
              </template>
              删除帖子
            </n-tooltip>

            <n-tooltip v-else-if="postDetail && !detailPrivateMeta" placement="left">
              <template #trigger>
                <button
                  type="button"
                  class="floating-icon-btn is-danger ds-bracket-hover"
                  :disabled="detailRemoved"
                  aria-label="举报帖子"
                  @click="forum.openReport({targetType: 'post', targetId: postDetail.id, title: postDetail.title})"
                >
                  <Flag :size="16" :stroke-width="1.75" aria-hidden="true" />
                </button>
              </template>
              举报帖子
            </n-tooltip>

            <span class="floating-dock-divider" aria-hidden="true" />

            <!-- ~ 底部固定锚点：返回 -->
            <n-tooltip placement="left">
              <template #trigger>
                <button
                  type="button"
                  class="floating-icon-btn ds-bracket-hover"
                  :aria-label="backButtonLabel"
                  @click="forum.goBack(false)"
                >
                  <CornerUpLeft :size="16" :stroke-width="1.75" aria-hidden="true" />
                </button>
              </template>
              {{ backButtonLabel }}
            </n-tooltip>
          </aside>

          <!-- ~ 窄屏侧滑目录、导航与最近打开抽屉 -->
          <!-- * 说明：在窄屏单栏模式下提供随时可唤出的完整目录树、页面结构锚点与最近打开标签切换列表，避免将侧栏卡片堆叠在正文上方 -->
          <!-- * 交互：点击悬浮坞或吸顶阅读栏目录按钮滑出；点击遮罩、按 Escape 或选择任意跳转项/最近标签后自动收起 -->
          <!-- * 依赖：isCompactDetail、tocDrawerOpen、postDetail、recentPosts、ForumDetailToc 与 ForumDetailRecentTabs -->
          <!-- * 边界：切回宽屏双栏、切换帖子或离开详情视图时自动关闭 -->
          <Transition name="toc-backdrop">
            <div
              v-if="isCompactDetail && tocDrawerOpen && postDetail"
              class="detail-toc-backdrop"
              aria-hidden="true"
              @click="tocDrawerOpen = false"
            />
          </Transition>
          <Transition name="toc-drawer">
            <aside
              v-if="isCompactDetail && tocDrawerOpen && postDetail"
              class="detail-toc-drawer"
              role="dialog"
              aria-modal="true"
              :aria-label="articleHeadings.length > 0 ? '文章目录' : '页面导航'"
            >
              <ForumDetailToc
                variant="drawer"
                :post-id="postDetail.id"
                :is-private="Boolean(detailPrivateMeta)"
                :headings="articleHeadings"
                :active-anchor-id="activeTocAnchorId"
                :reading-progress="readingProgress"
                :is-scrollable="isDetailScrollable"
                :replies-total="repliesTotal || postDetail.replyCount"
                :resource-summary="articleResourceSummary"
                :resource-items="articleResourceNavItems"
                @jump-heading="jumpToArticleHeading"
                @jump-section="jumpToDetailSection"
                @jump-resource="jumpToDetailResource"
                @close="tocDrawerOpen = false"
              />
              <ForumDetailRecentTabs
                variant="drawer"
                :tabs="recentPosts"
                :active-post-id="currentPostId"
                @select-tab="handleSelectRecentTab"
                @close-tab="handleCloseRecentTab"
                @close-others="handleCloseOtherRecentTabs"
              />
            </aside>
          </Transition>
          </div>
        </div>

        <!-- ~ 视图三：作者主页（本人主页集成帖子管理与本地草稿箱，访客视角展示公开帖子流） -->
        <div v-else-if="viewMode === 'author'" key="author" class="forum-stage-frame">
          <div class="forum-stage-view">
          <ForumAuthorView
            :profile="authorProfile"
            :profile-loading="authorProfileLoading"
            :profile-error="authorProfileError"
            :posts="authorPosts"
            :posts-total="authorPostsTotal"
            :posts-page="authorPostsPage"
            :posts-page-size="authorPostsPageSize"
            :posts-loading="authorPostsLoading"
            :animate-posts="animateAuthorPosts"
            :posts-error="authorPostsError"
            :search="authorSearch"
            :sort="authorSort"
            :is-self="isOwnAuthorProfile"
            :overview="myOverview"
            :overview-loading="myOverviewLoading"
            :my-section="mySection"
            :my-status="myStatus"
            :my-search="mySearch"
            :my-posts="myPosts"
            :my-posts-total="myPostsTotal"
            :my-posts-page="myPostsPage"
            :my-posts-page-size="myPostsPageSize"
            :my-posts-loading="myPostsLoading"
            :animate-my-posts="animateMyPosts"
            :my-posts-error="myPostsError"
            :withdrawing-post-id="withdrawingPostId"
            :restoring-post-id="restoringPostId"
            :deleting-post-id="deletingPostId"
            :categories="categories"
            :my-favorites="myFavorites"
            :my-favorites-total="myFavoritesTotal"
            :my-favorites-page="myFavoritesPage"
            :my-favorites-page-size="myFavoritesPageSize"
            :my-favorites-loading="myFavoritesLoading"
            :my-favorites-error="myFavoritesError"
            :my-favorites-search="myFavoritesSearch"
            :my-favorites-category-id="myFavoritesCategoryId"
            :back-label="backButtonLabel"
            :show-back="showAuthorBack"
            :banner-uploading="authorBannerMutating"
            @back="forum.goBack(false)"
            @retry-profile="forum.loadAuthorProfile(undefined, true)"
            @retry-posts="forum.loadAuthorPosts(authorPostsPage, true)"
            @update:search="forum.setAuthorSearch"
            @update:sort="forum.setAuthorSort"
            @change-page="forum.changeAuthorPostsPage"
            @open-post="forum.openPostDetail($event)"
            @open-author="openAuthor"
            @update:my-section="forum.setMySection"
            @update:my-status="forum.setMyStatus"
            @update:my-search="forum.setMySearch"
            @change-my-page="forum.changeMyPostsPage"
            @refresh-self="forum.refreshSelfStudio()"
            @open-my-post="openMyPostItem"
            @edit-post="handleOpenStudioEditPost($event)"
            @withdraw-post="forum.withdrawMyPost($event)"
            @restore-post="forum.restoreMyPost($event)"
            @delete-post="forum.deleteMyPost($event)"
            @update:my-favorites-search="forum.setMyFavoritesSearch"
            @update:my-favorites-category="forum.setMyFavoritesCategoryId"
            @change-my-favorites-page="forum.changeMyFavoritesPage"
            @refresh-my-favorites="forum.refreshMyFavorites()"
            @remove-my-favorite="forum.removeMyFavorite"
            @select-studio-filter="(status, section) => forum.selectSelfStudioFilter(status, section)"
            @open-compose="handleOpenStudioCompose()"
            @upload-banner="handleUploadAuthorBanner"
            @delete-banner="forum.deleteMyProfileBanner()"
            @open-titles="forum.openTitleDrawer()"
          />
          </div>
        </div>

        <!-- ~ 视图四：金山文档风宽屏发帖与编辑工作台 -->
        <div v-else key="compose" class="forum-stage-view">
          <ForumPostEditorView
            :draft="postDraft"
            :resolved-cover-state="resolvedCoverState"
            :enabled-categories="enabledCategories"
            :back-label="backButtonLabel"
            :mute-status="selfMuteStatus"
            :moderation-feedback="forum.postModerationFeedback.value"
            @back="forum.goBack(false)"
            @reset="forum.resetPostDraft()"
            @save-draft="forum.saveCurrentDraft()"
            @submit="forum.submitPost()"
            @retry-load="forum.openEditPost(postDraft.editingPostId)"
            @remove-plain-resource="forum.removePlainKeepResource($event)"
          />
        </div>
      </PageTransition>
    </div>

    <ForumReportModal
      v-model:show="reportModalOpen"
      :target="reportTarget"
      :submitting="reportSubmitting"
      @submit="forum.submitReport"
    />

    <ForumGovernanceModal
      v-model:show="governanceModalOpen"
      :intent="governanceIntent"
      @done="handleGovernanceDone"
    />

    <ForumShareModal
      v-model:show="detailShareModalOpen"
      :post="postDetail"
    />

    <!-- 帖子与回复中游戏图鉴详情抽屉（EntryDetail）及成就详情弹窗 -->
    <ForumCodexDetailHost ref="codexDetailHostRef" />

    <ForumTitleDrawer
      v-model:show="titleDrawerOpen"
      :center="myTitleCenter"
      :loading="myTitlesLoading"
      :error="myTitlesError"
      :unsupported="myTitlesUnsupported"
      :equipping-code="equippingTitleCode"
      :display-name="accountUser?.nickName?.trim() || '戴森球玩家'"
      :avatar-source="accountUser?.headerImg ?? ''"
      @refresh="forum.loadMyTitles(true)"
      @equip="forum.equipTitle"
    />

    <!-- 详情页封面原图缩放灯箱 -->
    <CommunityImageLightbox
      v-model:show="detailCoverLightboxOpen"
      :images="detailCoverLightboxImages"
    />

    <!-- 详情页下架确认弹窗 -->
    <n-modal
      v-model:show="detailWithdrawConfirmOpen"
      preset="card"
      title="确认下架帖子"
      style="width: min(92vw, 430px);"
    >
      <div v-if="postDetail" class="detail-delete-body">
        <p>确定要下架帖子<strong>「{{ postDetail.title }}」</strong>吗？</p>
        <p class="detail-delete-note">
          下架后将从公开列表隐藏，已有分享短链也会同步失效；云端空间暂不释放，你可以随时在创作台或个人页重新上架或编辑。
        </p>
      </div>
      <template #footer>
        <div class="detail-delete-footer">
          <n-button secondary :disabled="Boolean(withdrawingPostId)" @click="detailWithdrawConfirmOpen = false">取消</n-button>
          <n-button type="warning" :loading="Boolean(withdrawingPostId)" @click="confirmWithdrawCurrentDetail">确认下架</n-button>
        </div>
      </template>
    </n-modal>

    <!-- 详情页删帖确认弹窗 -->
    <n-modal
      v-model:show="detailDeleteConfirmOpen"
      preset="card"
      title="确认删除帖子"
      style="width: min(92vw, 430px);"
    >
      <div v-if="postDetail" class="detail-delete-body">
        <p>确定要永久删除帖子<strong>「{{ postDetail.title }}」</strong>吗？</p>
        <p class="detail-delete-note">
          删除后内容无法恢复
          <template v-if="postDetail.replyCount > 0">，该帖下的 {{ postDetail.replyCount }} 条回复也会一并移除</template>
          <template v-if="detailPrivateMeta && detailPrivateMeta.storageBytes > 0">，并立即释放 {{ formatFileSize(detailPrivateMeta.storageBytes) }} 托管空间</template>
          。
        </p>
      </div>
      <template #footer>
        <div class="detail-delete-footer">
          <n-button secondary @click="detailDeleteConfirmOpen = false">取消</n-button>
          <n-button type="error" :loading="Boolean(deletingPostId)" @click="confirmDeleteCurrentDetail">确认删除</n-button>
        </div>
      </template>
    </n-modal>
  </section>
</template>

<style scoped lang="scss">
@use '../../styles/forum/workspace-feed';
@use '../../styles/forum/workspace-reading';
@use '../../styles/forum/workspace-replies';

// 工作区弹窗和跨区域的窄窗覆盖规则保留在各分区样式之后。
.detail-delete-body {
  font-size: 13.5px;
  line-height: 1.65;

  p {
    margin: 0;
  }
}

.detail-delete-note {
  margin-top: 8px !important;
  font-size: 12.5px;
  color: var(--ds-text-muted);
}

.detail-delete-footer {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
}

// =============== 阅读舞台容器宽度响应与窄窗自适应 ===============
// 说明：按阅读舞台实际可用宽度切换宽屏双栏与窄屏单栏；窄屏正文优先展示，隐藏侧栏与骨架占位，避免双卡压在标题上方。
@container editorial-stage (max-width: 1060px) {
  .editorial-layout {
    grid-template-columns: 248px minmax(0, 1fr);
    gap: 16px;
  }
}

@container editorial-stage (max-width: 900px) {
  .editorial-layout {
    grid-template-columns: minmax(0, 1fr);
    gap: 0;
    max-width: 780px;
    margin: 0 auto;
  }

  .editorial-layout > :deep(.detail-sidebar) {
    display: none;
  }

  .editorial-article-surface {
    --article-pad-top: 20px;
    --article-pad-x: 22px;
    padding: var(--article-pad-top) var(--article-pad-x) 18px;
  }

  .editorial-discussion-surface {
    margin-top: 14px;
    padding: 18px 22px 22px;
  }
}

@container editorial-stage (max-width: 640px) {
  .reading-author-btn {
    display: none;
  }

  .reading-bar {
    gap: 8px;
    padding-inline: 10px 6px;
  }

  .article-title {
    font-size: 20px;
  }

  .editorial-article-surface {
    --article-pad-top: 16px;
    --article-pad-x: 16px;
    padding: var(--article-pad-top) var(--article-pad-x) 14px;
  }

  .article-cover-hero {
    height: clamp(152px, 42cqi, 196px);
    max-height: 196px;
    margin-bottom: 14px;
  }

  .editorial-discussion-surface {
    padding: 16px 16px 20px;
  }

  .reply-entry {
    grid-template-columns: 26px minmax(0, 1fr);
    column-gap: 10px;
  }

  .reply-avatar-btn,
  .reply-avatar-skel {
    width: 26px;
    height: 26px;
  }

  .reply-children-shell {
    padding-left: 10px;
  }
}

@container editorial-stage (max-width: 480px) {
  .reading-toc-label {
    display: none;
  }
}

@media (max-width: 760px) {
  .editorial-scroll {
    padding: 0 42px 0 0;
  }

  .detail-floating-dock {
    right: 0;
    bottom: 14px;
  }

  .forum-view-host.is-forum-entry .forum-stage-frame.is-detail-frame {
    .editorial-scroll {
      padding:
        0
        calc(max(calc(var(--ds-scrollbar-size) + 10px), var(--ds-page-padding-x)) - var(--ds-scrollbar-size) + 42px)
        0
        var(--ds-page-padding-x);
    }

    .detail-floating-dock {
      right: max(calc(var(--ds-scrollbar-size) + 10px), var(--ds-page-padding-x));
      bottom: 14px;
    }
  }

  .floating-icon-btn {
    width: 34px;
    height: 34px;
  }

  .forum-command-rail {
    flex-wrap: wrap;
    align-items: center;
    gap: 0 12px;
  }

  .rail-filters {
    width: 100%;
    min-height: 40px;
    gap: 10px;
  }

  .category-tab {
    min-height: 40px;
  }

  .rail-actions {
    width: 100%;
    padding: 4px 0 10px;
  }

  .forum-search-pill {
    flex: 1;
    width: auto;
    min-width: 0;
  }

  .forum-compose-fab {
    bottom: 14px;
    height: 36px;
    padding: 0 13px;
  }

  .chronicle-stage > .chronicle-pager {
    padding-right: 118px;
  }

  .category-tabs {
    gap: 16px;
  }

  .chronicle-row {
    grid-template-columns: 80px minmax(0, 1fr) 68px;
    gap: 12px;
    padding: 15px 10px;
  }

  .telemetry-value {
    font-size: 18px;
  }

  .row-metrics {
    margin-left: 0;
    gap: 10px;
  }

  .row-left {
    display: none;
  }

  .row-inline-cat {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    color: var(--ds-text-secondary);
    font-weight: 500;
  }

  .row-inline-time {
    display: inline;
  }
}
</style>

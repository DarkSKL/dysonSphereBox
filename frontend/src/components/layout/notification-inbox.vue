<script setup lang="ts">
import {
  ArrowUpRight,
  AtSign,
  Award,
  Check,
  CheckCircle2,
  ChevronDown,
  CircleAlert,
  ClipboardCheck,
  Clock3,
  Eraser,
  FilePlus2,
  Flag,
  Heart,
  ListChecks,
  Mail,
  MailOpen,
  MailX,
  MessageSquare,
  MessageSquareReply,
  Minus,
  PencilLine,
  ShieldAlert,
  ShieldCheck,
  SlidersHorizontal,
  Sparkles,
  Trash2,
  UserCheck,
  UserRound,
} from '@lucide/vue'
import {type DropdownOption, useMessage} from 'naive-ui'
import {computed, h, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch} from 'vue'
import {isNavigationFailure, NavigationFailureType, useRouter} from 'vue-router'
import type {forum as forumModels} from '../../../wailsjs/go/models'
import appIconUrl from '../../assets/images/appicon.png'
import {openStudioEditPost, type StudioRevisionFeedback} from '../../composables/community/useCreatorStudio'
import {useForumTitleStylesheet} from '../../composables/forum/useForumTitleStylesheet'
import {useNotifications} from '../../composables/useNotifications'
import {usePageAnimations} from '../../composables/usePageAnimations'
import {accountSessionKey, defaultAvatarUrl, requestOpenAccountModal, resolveAvatarUrl} from '../../pages/services/account'
import {loadServerAddress, serverAddressReady, serverEffectiveAddress} from '../../pages/services/server'
import {reopenFeedbackDeepLink} from '../../services/feedback'
import {fetchForumPublicationReview, forumReviewTarget, forumSelfStudioTarget} from '../../services/forum'
import {marketRepository} from '../../services/market'
import type {InboxEntry} from '../../services/notifications'
import {formatDate, formatErrorMessage} from '../../utils/format'
import {moderationIssueTagLabel, readAuthorReviewFeedback} from '../../utils/moderation-feedback'
import {isForumPublicationReview, isMarketReviewNotification} from '../../utils/notification-inbox-compat'
import {
  buildInboxOrbitView,
  formatInboxCompactTime,
  formatInboxFullTime,
  isCoCreatorEntry,
  isSponsorWelcomeEntry,
  parseFeedbackBizTarget,
  resolveInboxCategoryLabel,
  resolveInboxSnippet,
  resolveInboxTone,
  type InboxActorStamp,
  type InboxEntryTone,
  type InboxOrbitView,
} from '../../utils/notification-inbox'
import OrbitalLoader from '../common/orbital-loader.vue'
import UserTitleBadge from '../common/user-title-badge.vue'
import NotificationFeed from './notification-feed.vue'

interface InlineReviewState {
  loading: boolean
  data: forumModels.PublicationReview | null
  error: string
  token: number
}

const props = withDefaults(defineProps<{
  readonly batchMode?: boolean
  readonly batchBusy?: boolean
}>(), {
  batchMode: false,
  batchBusy: false,
})
const emit = defineEmits<{
  (event: 'navigate'): void
  (event: 'enter-batch'): void
  (event: 'exit-batch'): void
  (event: 'request-batch-delete', ids: string[]): void
  (event: 'request-clear-read'): void
}>()
const router = useRouter()
const message = useMessage()
const {pageAnimationsEnabled} = usePageAnimations()
const {syncForumTitleStylesheet} = useForumTitleStylesheet()
const {
  inbox,
  listRevision,
  hasMore,
  moreError,
  listLoading,
  listError,
  actionError,
  markingAllRead,
  deletingIDs,
  removingRead,
  hasReadLoaded,
  hasDeletableRead,
  refresh,
  loadMore,
  markRead,
  removeEntries,
} = useNotifications()

// =============== 站内信手风琴展开状态 ===============
// 说明：同一时间仅展开一条站内信；点击未读条目时立即展开并自动提交已读回执，不额外提供标读按钮。
const expandedID = ref('')
const reviewStates = reactive<Record<string, InlineReviewState>>({})
const failedActorAvatars = reactive<Record<string, boolean>>({})
let reviewSeq = 0
let scrollTimer: ReturnType<typeof setTimeout> | undefined

const isUnread = (entry: InboxEntry): boolean => !entry.readAt && !entry.recalledAt
const isDeletable = (entry: InboxEntry): boolean => Boolean(entry.readAt)
const isDeleting = (entry: InboxEntry): boolean => deletingIDs.value.has(entry.ID)
const isExpanded = (entry: InboxEntry): boolean => !props.batchMode && !entry.recalledAt && expandedID.value === entry.ID
const panelID = (entry: InboxEntry): string => `inbox-entry-panel-${entry.ID}`

// =============== 批量选择状态 ===============
// 说明：仅已读站内信（含已撤回留痕）可被勾选；列表变更或条目进入删除态时自动剔除无效 ID。
const selectedIDs = ref<Set<string>>(new Set())

const deletableEntries = computed(() => (
  (inbox.value?.list ?? []).filter((entry) => isDeletable(entry) && !isDeleting(entry))
))
const deletableCount = computed(() => deletableEntries.value.length)
const selectedCount = computed(() => selectedIDs.value.size)
const isAllSelected = computed(() => deletableCount.value > 0 && selectedCount.value === deletableCount.value)
const isIndeterminate = computed(() => selectedCount.value > 0 && selectedCount.value < deletableCount.value)
const isSelected = (entry: InboxEntry): boolean => selectedIDs.value.has(entry.ID)

const clearSelection = (): void => {
  if (selectedIDs.value.size > 0) selectedIDs.value = new Set()
}

const pruneSelection = (): void => {
  if (selectedIDs.value.size === 0) return
  const valid = new Set(deletableEntries.value.map((entry) => entry.ID))
  const next = new Set<string>()
  let changed = false
  for (const id of selectedIDs.value) {
    if (valid.has(id)) next.add(id)
    else changed = true
  }
  if (changed) selectedIDs.value = next
}

const toggleSelectEntry = (entry: InboxEntry): void => {
  if (!isDeletable(entry) || isDeleting(entry) || props.batchBusy || removingRead.value) return
  const next = new Set(selectedIDs.value)
  if (next.has(entry.ID)) next.delete(entry.ID)
  else next.add(entry.ID)
  selectedIDs.value = next
}

const toggleSelectAllRead = (): void => {
  if (props.batchBusy || removingRead.value || deletableCount.value === 0) return
  if (isAllSelected.value) {
    selectedIDs.value = new Set()
    return
  }
  selectedIDs.value = new Set(deletableEntries.value.map((entry) => entry.ID))
}

const requestBatchDelete = (): void => {
  if (props.batchBusy || removingRead.value || selectedCount.value === 0) return
  emit('request-batch-delete', [...selectedIDs.value])
}

// =============== 右键上下文菜单 ===============
// 说明：绑定在每条 .inbox-item 上，确保已撤回留痕也能右击删除；
//       已读条目直接执行单条删除不弹窗，未读条目禁删并提供标为已读入口。
const contextMenu = reactive<{visible: boolean; x: number; y: number; entryID: string}>({
  visible: false,
  x: 0,
  y: 0,
  entryID: '',
})
let menuOpenToken = 0

const contextMenuEntry = computed<InboxEntry | null>(() => {
  if (!contextMenu.entryID) return null
  return inbox.value?.list.find((entry) => entry.ID === contextMenu.entryID) ?? null
})

const isContextTarget = (entry: InboxEntry): boolean => (
  contextMenu.visible && contextMenu.entryID === entry.ID
)

const closeContextMenu = (): void => {
  menuOpenToken += 1
  contextMenu.visible = false
  contextMenu.entryID = ''
}

const openContextMenu = (entry: InboxEntry, event: MouseEvent): void => {
  if (isDeleting(entry) || props.batchBusy || removingRead.value) return
  const token = ++menuOpenToken
  contextMenu.visible = false
  contextMenu.entryID = entry.ID
  contextMenu.x = event.clientX
  contextMenu.y = event.clientY
  void nextTick(() => {
    if (menuOpenToken !== token) return
    contextMenu.visible = true
  })
}

const contextMenuProps = () => ({
  'data-notification-context-menu': 'true',
  class: 'notification-inbox-context-menu',
  role: 'menu',
  'aria-label': '站内信操作',
  style: 'min-width: 164px',
})

const contextMenuNodeProps = () => ({
  role: 'menuitem',
})

const contextMenuOptions = computed<DropdownOption[]>(() => {
  const entry = contextMenuEntry.value
  if (!entry) return []
  const busy = props.batchBusy || removingRead.value
  if (isDeletable(entry)) {
    return [
      {
        key: 'delete',
        label: '删除',
        disabled: isDeleting(entry) || busy,
        icon: () => h(Trash2, {size: 15, strokeWidth: 1.8, style: 'color: var(--ds-error)', 'aria-hidden': 'true'}),
        props: {
          style: 'color: var(--ds-error)',
        },
      },
      {type: 'divider', key: 'divider-read'},
      {
        key: 'batch',
        label: '批量删除',
        disabled: busy,
        icon: () => h(ListChecks, {size: 15, strokeWidth: 1.8, 'aria-hidden': 'true'}),
      },
      {
        key: 'clear-read',
        label: '清理全部已读',
        disabled: !hasDeletableRead.value || busy,
        icon: () => h(Eraser, {size: 15, strokeWidth: 1.8, 'aria-hidden': 'true'}),
      },
    ]
  }
  return [
    {
      key: 'mark-read',
      label: '标为已读',
      disabled: markingAllRead.value || busy,
      icon: () => h(MailOpen, {size: 15, strokeWidth: 1.8, 'aria-hidden': 'true'}),
    },
    {
      key: 'delete-disabled',
      label: '删除（需先阅读）',
      disabled: true,
      icon: () => h(Trash2, {size: 15, strokeWidth: 1.8, 'aria-hidden': 'true'}),
    },
    {type: 'divider', key: 'divider-unread'},
    {
      key: 'batch',
      label: '批量删除',
      disabled: !hasReadLoaded.value || busy,
      icon: () => h(ListChecks, {size: 15, strokeWidth: 1.8, 'aria-hidden': 'true'}),
    },
  ]
})

// 执行右键单条直接删除，不弹二次确认；若条目正展开则立刻收起。
const handleDeleteSingle = async (entry: InboxEntry): Promise<void> => {
  if (!isDeletable(entry) || isDeleting(entry)) return
  if (expandedID.value === entry.ID) {
    clearTimeout(scrollTimer)
    expandedID.value = ''
  }
  const result = await removeEntries([entry.ID])
  if (result.ok) {
    message.success('已删除站内信')
    return
  }
  if (result.error) {
    message.error(result.error)
  }
}

const handleContextMenuSelect = (key: string | number): void => {
  const entry = contextMenuEntry.value
  closeContextMenu()
  if (!entry) return
  if (key === 'delete') {
    void handleDeleteSingle(entry)
    return
  }
  if (key === 'mark-read') {
    void markRead(entry)
    return
  }
  if (key === 'batch') {
    if (isDeletable(entry) && !isDeleting(entry)) {
      const next = props.batchMode ? new Set(selectedIDs.value) : new Set<string>()
      next.add(entry.ID)
      selectedIDs.value = next
    }
    emit('enter-batch')
    return
  }
  if (key === 'clear-read') {
    emit('request-clear-read')
  }
}

// 展开前即按已拉取的审核结果、结构化动作或业务语义确定条目色系，展开后再与接口权威状态保持一致。
const entryTone = (entry: InboxEntry): InboxEntryTone => resolveInboxTone(entry, getReviewState(entry)?.data?.status)

const isProfileReviewNotification = (entry: InboxEntry): boolean => (
  entry.templateCode === 'box_profile_review' || entry.bizType === 'profile.avatar'
)

const entryIcon = (entry: InboxEntry) => {
  if (entry.recalledAt) return MailX
  if (isSponsorWelcomeEntry(entry)) return Heart
  const tone = entryTone(entry)
  if (isCoCreatorEntry(entry)) {
    if (entry.detail?.action === 'update') return SlidersHorizontal
    if (tone === 'rejected') return ShieldAlert
    return Award
  }
  if (entry.templateCode === 'box_forum_post_featured') return Sparkles
  if (entry.templateCode === 'box_forum_title_changed' || entry.bizType === 'forum.title') {
    return tone === 'rejected' ? ShieldAlert : Award
  }
  if (
    entry.templateCode === 'box_account_mute_changed'
    || entry.templateCode === 'box_account_status_changed'
    || entry.templateCode === 'box_forum_content_moderated'
    || entry.bizType === 'community.mute'
    || entry.bizType === 'community.account'
    || entry.bizType === 'forum.moderation'
  ) {
    return tone === 'approved' ? ShieldCheck : ShieldAlert
  }
  if (entry.templateCode === 'box_forum_report_handled' || entry.bizType === 'forum.report') return Flag
  if (isProfileReviewNotification(entry)) {
    if (tone === 'approved') return UserCheck
    if (tone === 'revision') return PencilLine
    if (tone === 'rejected') return CircleAlert
    return UserRound
  }
  if (isForumPublicationReview(entry) || isMarketReviewNotification(entry)) {
    if (tone === 'revision') return PencilLine
    if (tone === 'rejected') return CircleAlert
    if (tone === 'approved') return CheckCircle2
    if (tone === 'pending') return Clock3
    return ClipboardCheck
  }
  if (entry.templateCode === 'box_feedback_review') {
    if (tone === 'revision') return PencilLine
    if (tone === 'rejected') return CircleAlert
    if (tone === 'approved') return CheckCircle2
    if (tone === 'pending') return Clock3
    return ClipboardCheck
  }
  if (entry.templateCode === 'box_feedback_interaction' || entry.bizType === 'feedback') {
    const action = entry.detail?.action
    if (action === 'reply') return MessageSquareReply
    if (action === 'supplement') return FilePlus2
    if (action === 'respond') return ShieldCheck
    if (action === 'accept' || action === 'implement') return Sparkles
    if (action === 'remove') return ShieldAlert
    if (action === 'like' || entry.templateCode === 'box_feedback_likes') return Heart
    return MessageSquare
  }
  if (entry.bizType === 'forum.post.mention' || entry.bizType === 'forum.reply.mention') return AtSign
  if (entry.bizType === 'forum.reply' || entry.bizType === 'forum.post') return MessageSquare
  if (tone === 'revision') return PencilLine
  if (tone === 'rejected') return CircleAlert
  if (tone === 'approved') return CheckCircle2
  if (tone === 'pending') return Clock3
  return Mail
}

const bizLabel = (entry: InboxEntry): string => resolveInboxCategoryLabel(entry)
const entrySnippet = (entry: InboxEntry): string => resolveInboxSnippet(entry)
const formatTime = (value: string): string => formatInboxFullTime(value)
const formatCompactTime = (value: string): string => formatInboxCompactTime(value)

// 缓存列表的展开投影；审核详情返回说明后合并重复的历史正文说明。
const projectOrbitView = (entry: InboxEntry): InboxOrbitView => buildInboxOrbitView(
  entry,
  canLoadReview(entry) ? getReviewState(entry)?.data ?? undefined : undefined,
)
const orbitViewMap = computed(() => {
  const map = new Map<string, InboxOrbitView>()
  for (const entry of inbox.value?.list ?? []) {
    map.set(entry.ID, projectOrbitView(entry))
  }
  return map
})

const getOrbitView = (entry: InboxEntry): InboxOrbitView => (
  orbitViewMap.value.get(entry.ID) ?? projectOrbitView(entry)
)

// =============== 站内信审核标签与修正建议派生 ===============
// 说明：当站内信或实时拉取的论坛审核处于待完善/未通过态时合并问题标签与最多 3 条修正建议；
//       审核通过态（action === 'approve' 或 review.status === 'approved'）严禁渲染修正建议与问题标签。
const isEntryApproved = (entry: InboxEntry): boolean => {
  const review = getReviewState(entry)?.data
  return entry.detail?.action === 'approve' || review?.status === 'approved'
}

const orbitIssueTags = (entry: InboxEntry): readonly {raw: string; label: string}[] => {
  if (isEntryApproved(entry)) return []
  const orbit = getOrbitView(entry)
  const review = getReviewState(entry)?.data
  const merged = orbit.issueTags.length > 0
    ? orbit.issueTags
    : (review?.status === 'rejected' ? readAuthorReviewFeedback(review).issueTags : [])
  return merged
    .map((tag) => tag.trim())
    .filter(Boolean)
    .slice(0, 8)
    .map((tag) => ({raw: tag, label: moderationIssueTagLabel(tag)}))
}

const orbitSuggestions = (entry: InboxEntry): readonly string[] => {
  if (isEntryApproved(entry)) return []
  const orbit = getOrbitView(entry)
  const review = getReviewState(entry)?.data
  const merged = orbit.suggestions.length > 0
    ? orbit.suggestions
    : (review?.status === 'rejected' ? readAuthorReviewFeedback(review).suggestions : [])
  return merged
    .map((item) => item.trim())
    .filter(Boolean)
    .slice(0, 3)
}

const hasOrbitTimeline = (entry: InboxEntry): boolean => {
  const orbit = getOrbitView(entry)
  return Boolean(
    orbit.leadText
    || orbit.target
    || orbit.reason
    || orbitIssueTags(entry).length > 0
    || orbitSuggestions(entry).length > 0
    || orbit.hasSignoffNode
    || canLoadReview(entry),
  )
}

// =============== 审核人头衔样式表保底同步 ===============
// 说明：在非论坛页面打开消息中心时，只要登录态下收件箱存在佩戴头衔的条目即同步服务端自定义头衔 CSS；
//       底层复用 forumRepository.titleStyles 缓存，初始化、翻页或刷新时均不会造成冗余请求。
const hasActorTitle = (entry: InboxEntry): boolean => Boolean(getOrbitView(entry).actor?.title?.name?.trim())
const hasActorTitleOrnament = (entry: InboxEntry): boolean => Boolean(
  hasActorTitle(entry) && getOrbitView(entry).actor?.title?.ornamentImage?.trim(),
)

const syncActorTitleStylesheetIfNeeded = (entries?: readonly InboxEntry[]): void => {
  if (!accountSessionKey.value || !entries?.length) return
  if (entries.some((entry) => Boolean(entry.detail?.actorTitle?.name?.trim()))) {
    void syncForumTitleStylesheet()
  }
}

// =============== 执行人头像解析与失败隔离 ===============
// 说明：复用全站安全头像解析器，按条目与解析后地址隔离加载失败态；
//       系统自动审核无有效远端头像时展示戴森球盒子品牌图标，普通执行人保持默认头像回退。
const SYSTEM_AUTO_REVIEW_ACTOR = '系统自动审核'

const clearFailedActorAvatars = (): void => {
  for (const key of Object.keys(failedActorAvatars)) delete failedActorAvatars[key]
}

const isSystemAutoReviewBrandAvatar = (entry: InboxEntry, actor: InboxActorStamp): boolean => {
  if (actor.name !== SYSTEM_AUTO_REVIEW_ACTOR) return false
  const resolved = resolveAvatarUrl(actor.avatarSource, serverEffectiveAddress.value, serverAddressReady.value)
  return !resolved || Boolean(failedActorAvatars[`${entry.ID}:${resolved}`])
}

const resolveActorAvatar = (entry: InboxEntry, actor: InboxActorStamp): string => {
  const resolved = resolveAvatarUrl(actor.avatarSource, serverEffectiveAddress.value, serverAddressReady.value)
  if (!resolved || failedActorAvatars[`${entry.ID}:${resolved}`]) {
    return actor.name === SYSTEM_AUTO_REVIEW_ACTOR ? appIconUrl : defaultAvatarUrl
  }
  return resolved
}

const handleActorAvatarError = (entry: InboxEntry, raw?: string): void => {
  const resolved = resolveAvatarUrl(raw, serverEffectiveAddress.value, serverAddressReady.value)
  if (resolved) failedActorAvatars[`${entry.ID}:${resolved}`] = true
}

const clearReviewStates = (): void => {
  reviewSeq += 1
  for (const key of Object.keys(reviewStates)) delete reviewStates[key]
}

const prefersReducedMotion = (): boolean => (
  !pageAnimationsEnabled.value ||
  (typeof window !== 'undefined' && window.matchMedia('(prefers-reduced-motion: reduce)').matches)
)

const scheduleScrollIntoView = (entryID: string, trigger: EventTarget | null): void => {
  clearTimeout(scrollTimer)
  if (!(trigger instanceof HTMLElement)) return
  const item = trigger.closest<HTMLElement>('.inbox-item')
  if (!item) return
  const reduced = prefersReducedMotion()
  scrollTimer = setTimeout(() => {
    if (expandedID.value !== entryID) return
    item.scrollIntoView({block: 'nearest', behavior: reduced ? 'auto' : 'smooth'})
  }, reduced ? 0 : 230)
}

// =============== 业务能力与审核内联查询 ===============
// 说明：合法的业务 ID 可跳转反馈星系、直达论坛帖子/指定回复或原地加载论坛审核详情；通过的审核记录支持直接前往论坛定位。
const canOpenFeedback = (entry: InboxEntry): boolean => (
  !entry.recalledAt
  && entry.bizType === 'feedback'
  && Boolean(parseFeedbackBizTarget(entry.bizID))
)
const canLoadReview = (entry: InboxEntry): boolean => !entry.recalledAt && isForumPublicationReview(entry) && /^[1-9]\d*$/.test(entry.bizID)

// 说明：解析论坛直达通知的帖子与回复坐标：兼容历史 forum.post、帖子提及 forum.post.mention 以及回复/提及 forum.reply / forum.reply.mention。
const parseForumDirectTarget = (entry: InboxEntry): {postId: number; replyId: number} | null => {
  if (entry.recalledAt) return null
  if (entry.bizType === 'forum.post' || entry.bizType === 'forum.post.mention') {
    if (!/^[1-9]\d*$/.test(entry.bizID)) return null
    const postId = Number(entry.bizID)
    return Number.isSafeInteger(postId) && postId > 0 ? {postId, replyId: 0} : null
  }
  if (entry.bizType === 'forum.reply' || entry.bizType === 'forum.reply.mention') {
    const match = /^([1-9]\d*):([1-9]\d*)$/.exec(entry.bizID)
    if (!match) return null
    const postId = Number(match[1])
    const replyId = Number(match[2])
    if (!Number.isSafeInteger(postId) || !Number.isSafeInteger(replyId) || postId <= 0 || replyId <= 0) return null
    return {postId, replyId}
  }
  return null
}

const canOpenForumDirect = (entry: InboxEntry): boolean => Boolean(parseForumDirectTarget(entry))

// 说明：资源市场审核通知（market.review）按审核结果提供快速跳转——通过直达资源市场最新列表，待完善/未通过提供「前往修改」直达「个人 → 我的资源」修订处理。
const canOpenMarketReview = (entry: InboxEntry): boolean => (
  !entry.recalledAt && isMarketReviewNotification(entry)
)

const isMarketReviewNeedsEdit = (entry: InboxEntry): boolean => {
  const tone = entryTone(entry)
  return tone === 'revision' || tone === 'rejected'
}

const marketReviewActionLabel = (entry: InboxEntry): string => {
  const tone = entryTone(entry)
  if (tone === 'approved') return '前往资源市场'
  if (tone === 'revision' || tone === 'rejected') return '前往修改'
  return '前往我的资源'
}

// 说明：论坛帖子审核处于待完善或未通过时提供「前往修改」快捷入口，已拿到帖子 ID 时直达创作台编辑并自动带入本次审核建议。
const canReviseForumReview = (entry: InboxEntry): boolean => {
  if (entry.recalledAt || !isForumPublicationReview(entry)) return false
  if (canNavigateApprovedReview(entry)) return false
  const tone = entryTone(entry)
  if (tone !== 'revision' && tone !== 'rejected') return false
  const review = getReviewState(entry)?.data
  if (review && review.targetType === 'reply') return false
  return true
}

const canOpenProfileAvatarEdit = (entry: InboxEntry): boolean => {
  if (entry.recalledAt || !isProfileReviewNotification(entry)) return false
  const tone = entryTone(entry)
  return tone === 'rejected' || tone === 'revision'
}

const getReviewState = (entry: InboxEntry): InlineReviewState | undefined => reviewStates[entry.bizID]

const hasValidApprovedTarget = (review: forumModels.PublicationReview): boolean => {
  if (review.status !== 'approved') return false
  const replyId = review.targetType === 'reply' ? review.targetId : 0
  return Number.isSafeInteger(review.postId) && review.postId > 0 &&
    (review.targetType === 'post' || (Number.isSafeInteger(replyId) && replyId > 0))
}

const canNavigateApprovedReview = (entry: InboxEntry): boolean => {
  if (!canLoadReview(entry)) return false
  const data = getReviewState(entry)?.data
  return !!data && hasValidApprovedTarget(data)
}

const isInlineReviewRevision = (entry: InboxEntry): boolean => {
  const review = getReviewState(entry)?.data
  if (!review || review.status !== 'rejected') return false
  return review.rejectKind === 'quality' || entry.detail?.action === 'revise' || entry.detail?.rejectKind === 'quality'
}

const reviewStatusLabel = (entry: InboxEntry, status: string): string => {
  if (status === 'approved') return '审核已通过'
  if (status === 'rejected') return isInlineReviewRevision(entry) ? '需要补充完善' : '审核未通过'
  return '审核中'
}

const reviewStatusIcon = (entry: InboxEntry, status: string) => {
  if (status === 'approved') return CheckCircle2
  if (status === 'rejected') return isInlineReviewRevision(entry) ? PencilLine : CircleAlert
  return Clock3
}

const reviewToneClass = (entry: InboxEntry): string => {
  const status = getReviewState(entry)?.data?.status
  if (status === 'approved') return 'is-approved'
  if (status === 'rejected') return isInlineReviewRevision(entry) ? 'is-revision' : 'is-rejected'
  if (status) return 'is-pending'
  return ''
}

const itemToneClass = (entry: InboxEntry): string => {
  const tone = entryTone(entry)
  if (tone === 'neutral') return ''
  return `is-toned is-tone-${tone}`
}

// 展开论坛审核站内信时懒加载审核结果，避免再关闭抽屉弹出二级弹窗；切号或过期响应自动丢弃。
async function loadReview(entry: InboxEntry, force = false): Promise<void> {
  if (!canLoadReview(entry)) return
  const sessionKey = accountSessionKey.value
  if (!sessionKey) return
  const existing = reviewStates[entry.bizID]
  if (!force && existing && (existing.loading || existing.data)) return
  const token = ++reviewSeq
  reviewStates[entry.bizID] = {
    loading: true,
    data: force ? null : (existing?.data ?? null),
    error: '',
    token,
  }
  try {
    const review = await fetchForumPublicationReview(entry.bizID)
    if (accountSessionKey.value !== sessionKey || reviewStates[entry.bizID]?.token !== token) return
    if (review.status === 'approved' && !hasValidApprovedTarget(review)) {
      reviewStates[entry.bizID] = {loading: false, data: null, error: '审核已通过，但无法定位发布内容。', token}
      return
    }
    reviewStates[entry.bizID] = {loading: false, data: review, error: '', token}
  } catch (cause) {
    if (accountSessionKey.value !== sessionKey || reviewStates[entry.bizID]?.token !== token) return
    reviewStates[entry.bizID] = {loading: false, data: null, error: formatErrorMessage(cause), token}
  }
}

const isRowDisabled = (entry: InboxEntry): boolean => {
  if (isDeleting(entry) || props.batchBusy || removingRead.value) return true
  if (props.batchMode) return !isDeletable(entry)
  return Boolean(entry.recalledAt)
}

// 点击条目时在常规模式下原地展开或收起，在批量模式下切换已读条目勾选状态。
function handleRowClick(entry: InboxEntry, event: MouseEvent): void {
  if (props.batchMode) {
    toggleSelectEntry(entry)
    return
  }
  if (entry.recalledAt || isDeleting(entry) || props.batchBusy || removingRead.value) return
  if (expandedID.value === entry.ID) {
    clearTimeout(scrollTimer)
    expandedID.value = ''
    return
  }
  expandedID.value = entry.ID
  if (isUnread(entry)) void markRead(entry)
  if (canLoadReview(entry)) void loadReview(entry)
  scheduleScrollIntoView(entry.ID, event.currentTarget)
}

// 打开反馈星系深链，支持 <starId> 与 <starId>:<entryId> 精准定位，并同步推进重开信号确保同星重开必然命中。
async function openFeedback(entry: InboxEntry): Promise<void> {
  const target = !entry.recalledAt && entry.bizType === 'feedback' ? parseFeedbackBizTarget(entry.bizID) : null
  const key = accountSessionKey.value
  if (!target || !key) return
  const query = target.entryId ? {star: target.starId, entry: target.entryId} : {star: target.starId}
  try {
    const failure = await router.push({name: '/community/feedback', query})
    if (accountSessionKey.value !== key) return
    if (failure && !isNavigationFailure(failure, NavigationFailureType.duplicated)) throw failure
    reopenFeedbackDeepLink()
    emit('navigate')
  } catch {
    if (accountSessionKey.value === key) message.error('无法打开反馈详情，请重试。')
  }
}

// 审核通过的帖子或回复直接导航到社区论坛并定位目标内容。
async function openApprovedForumTarget(entry: InboxEntry): Promise<void> {
  const review = getReviewState(entry)?.data
  const key = accountSessionKey.value
  if (!review || !key || !hasValidApprovedTarget(review)) return
  const replyId = review.targetType === 'reply' ? review.targetId : 0
  try {
    const failure = await router.push({name: '/community/forum'})
    if (accountSessionKey.value !== key) return
    if (failure && !isNavigationFailure(failure, NavigationFailureType.duplicated)) throw failure
    forumReviewTarget.value = {sessionKey: key, postId: review.postId, replyId}
    emit('navigate')
  } catch {
    if (accountSessionKey.value === key) message.error('无法打开论坛，请重试。')
  }
}

// 论坛提及与回复类站内信直达对应帖子，并按需定位高亮指定回复（支持主楼与二级子回复）。
async function openForumDirectTarget(entry: InboxEntry): Promise<void> {
  const target = parseForumDirectTarget(entry)
  const key = accountSessionKey.value
  if (!target || !key) return
  try {
    const failure = await router.push({name: '/community/forum'})
    if (accountSessionKey.value !== key) return
    if (failure && !isNavigationFailure(failure, NavigationFailureType.duplicated)) throw failure
    forumReviewTarget.value = {sessionKey: key, postId: target.postId, replyId: target.replyId}
    emit('navigate')
  } catch {
    if (accountSessionKey.value === key) message.error('无法打开论坛，请重试。')
  }
}

// 市场审核通知快速跳转：通过直达资源市场并静默刷新，驳回/下架直达个人主页「我的资源」便于即时修订。
async function openMarketReviewTarget(entry: InboxEntry): Promise<void> {
  const key = accountSessionKey.value
  if (!key || !canOpenMarketReview(entry)) return
  const isApproved = entryTone(entry) === 'approved'
  const destination = isApproved
    ? {path: '/community/market'}
    : {path: '/community/profile', query: {tab: 'resources'}}
  try {
    const failure = await router.push(destination)
    if (accountSessionKey.value !== key) return
    if (failure && !isNavigationFailure(failure, NavigationFailureType.duplicated)) throw failure
    void Promise.allSettled([marketRepository.home.refresh(), marketRepository.mine.refresh(), marketRepository.overview.refresh()])
    emit('navigate')
  } catch {
    if (accountSessionKey.value === key) message.error('无法打开目标页面，请重试。')
  }
}

// 论坛待完善/未通过审核快捷跳转：有帖子 ID 时直达创作台编辑并注入本次修正建议，否则前往个人「我的帖子」待修订列表。
async function openRejectedForumEditTarget(entry: InboxEntry): Promise<void> {
  const key = accountSessionKey.value
  if (!key || !canReviseForumReview(entry)) return
  const review = getReviewState(entry)?.data
  const orbit = getOrbitView(entry)
  const feedback: StudioRevisionFeedback = {
    reviewReason: review?.reason?.trim() || orbit.reason?.value || undefined,
    rejectKind: orbit.rejectKind ?? (isInlineReviewRevision(entry) ? 'quality' : 'violation'),
    suggestions: orbitSuggestions(entry),
    issueTags: orbitIssueTags(entry).map((tag) => tag.raw),
  }
  if (review && review.targetType === 'post' && Number.isSafeInteger(review.postId) && review.postId > 0) {
    const opened = openStudioEditPost(review.postId, '/community/studio', feedback)
    if (opened.limitReached) {
      message.warning('创作台已打开过多临时标签，请先关闭部分标签再试。')
      return
    }
    emit('navigate')
    return
  }
  try {
    const failure = await router.push({path: '/community/profile'})
    if (accountSessionKey.value !== key) return
    if (failure && !isNavigationFailure(failure, NavigationFailureType.duplicated)) throw failure
    forumSelfStudioTarget.value = {
      sessionKey: key,
      section: 'posts',
      status: 'rejected',
      force: true,
    }
    emit('navigate')
  } catch {
    if (accountSessionKey.value === key) message.error('无法打开修改页面，请重试。')
  }
}

// 头像资料审核未通过时快捷打开账号弹窗，方便用户重新裁剪上传或切换官方预设头像。
function openProfileAvatarEdit(): void {
  requestOpenAccountModal()
  emit('navigate')
}

// =============== 会话与列表同步 ===============
// 说明：切换账号或服务器地址时清空展开态、选中态、右键菜单、审核缓存与头像失败态；
//       列表变化或进入批量模式时同步收敛展开态与已选集合。
watch(() => props.batchMode, (active) => {
  closeContextMenu()
  if (active) {
    clearTimeout(scrollTimer)
    expandedID.value = ''
    pruneSelection()
    return
  }
  clearSelection()
})

watch(accountSessionKey, () => {
  clearTimeout(scrollTimer)
  expandedID.value = ''
  clearSelection()
  closeContextMenu()
  clearReviewStates()
  clearFailedActorAvatars()
  syncActorTitleStylesheetIfNeeded(inbox.value?.list)
})

watch(serverEffectiveAddress, () => {
  clearFailedActorAvatars()
})

watch(inbox, (current) => {
  pruneSelection()
  if (contextMenu.visible && !contextMenuEntry.value) closeContextMenu()
  syncActorTitleStylesheetIfNeeded(current?.list)
  if (!expandedID.value) return
  const active = current?.list.find((entry) => entry.ID === expandedID.value)
  if (!active || active.recalledAt) expandedID.value = ''
}, {immediate: true})

watch(deletingIDs, (ids) => {
  pruneSelection()
  if (contextMenu.visible && contextMenu.entryID && ids.has(contextMenu.entryID)) {
    closeContextMenu()
  }
})

watch(listRevision, (revision, previous) => {
  if (!revision || revision === previous) return
  clearReviewStates()
  clearFailedActorAvatars()
  if (!expandedID.value) return
  const active = inbox.value?.list.find((entry) => entry.ID === expandedID.value)
  if (active && canLoadReview(active)) void loadReview(active, true)
})

onMounted(() => {
  void loadServerAddress()
})

onBeforeUnmount(() => {
  clearTimeout(scrollTimer)
  closeContextMenu()
})

defineExpose({
  closeContextMenu,
  isContextMenuOpen: () => contextMenu.visible,
  clearSelection,
})
</script>

<template>
  <div
    class="inbox-panel"
    :class="{'is-batch-mode': props.batchMode}"
    @scroll.capture.passive="closeContextMenu"
  >
    <!-- ~ 吸顶批量选择操作栏 -->
    <!-- * 说明：批量删除模式下固定在列表上方，提供全选当前已读、已选计数、删除触发与退出入口 -->
    <!-- * 交互：全选框支持全选/半选/取消；无选中或提交中禁用删除按钮 -->
    <!-- * 依赖：deletableCount、selectedCount、isAllSelected、isIndeterminate 与父层 batchBusy -->
    <!-- * 边界：仅统计当前已加载的已读条目（含已撤回），未读条目永远不计入勾选范围 -->
    <Transition name="inbox-batch-bar">
      <div v-if="props.batchMode" class="inbox-batch-bar" role="region" aria-label="批量删除站内信操作栏">
        <div class="inbox-batch-bar-left">
          <button
            type="button"
            class="inbox-batch-toggle-all"
            role="checkbox"
            :aria-checked="isAllSelected ? 'true' : isIndeterminate ? 'mixed' : 'false'"
            :disabled="deletableCount === 0 || props.batchBusy || removingRead"
            @click="toggleSelectAllRead"
          >
            <span
              class="inbox-select-box"
              :class="{
                'is-checked': isAllSelected || isIndeterminate,
                'is-disabled': deletableCount === 0 || props.batchBusy || removingRead,
              }"
              aria-hidden="true"
            >
              <Check v-if="isAllSelected" :size="11" :stroke-width="2.6" />
              <Minus v-else-if="isIndeterminate" :size="11" :stroke-width="2.6" />
            </span>
            <span>全选</span>
          </button>
          <span class="inbox-batch-count">
            已选 <strong class="type-display">{{ selectedCount }}</strong> / <span class="type-display">{{ deletableCount }}</span>
          </span>
        </div>
        <div class="inbox-batch-bar-actions">
          <button
            type="button"
            class="inbox-batch-btn is-danger"
            :disabled="selectedCount === 0 || props.batchBusy || removingRead"
            @click="requestBatchDelete"
          >
            {{ selectedCount > 0 ? `删除 (${selectedCount})` : '删除' }}
          </button>
          <button
            type="button"
            class="inbox-batch-btn is-cancel"
            :disabled="props.batchBusy || removingRead"
            @click="emit('exit-batch')"
          >
            取消
          </button>
        </div>
      </div>
    </Transition>

    <!-- ~ 站内信手风琴列表 -->
    <!-- * 说明：采用左侧轨道连接线方案，常规模式点击原地平滑展开，批量模式点击整行勾选已读条目 -->
    <!-- * 交互：单条互斥展开；点击未读自动标读；右键任一条目弹出上下文菜单 -->
    <!-- * 依赖：账号收件箱、自动标读、批量选中集合与右键上下文菜单 -->
    <!-- * 边界：常规模式下已撤回条目禁展开但允许右键删除；批量模式下未读条目不可勾选并提示需先阅读 -->
    <NotificationFeed
      :loading="listLoading"
      :error="listError"
      :empty="!inbox?.list.length"
      empty-label="暂无站内信"
      :has-more="hasMore"
      :more-error="moreError"
      @more="loadMore"
      @retry="refresh()"
    >
      <li
        v-for="entry in inbox?.list"
        :key="entry.ID"
        class="inbox-item"
        :class="[
          {
            'is-unread': isUnread(entry),
            'is-expanded': isExpanded(entry),
            'is-recalled': !!entry.recalledAt,
            'is-selected': props.batchMode && isSelected(entry),
            'is-batch-disabled': props.batchMode && !isDeletable(entry),
            'is-deleting': isDeleting(entry),
            'is-context-target': isContextTarget(entry),
          },
          itemToneClass(entry),
        ]"
        @contextmenu.prevent.stop="openContextMenu(entry, $event)"
      >
        <button
          type="button"
          class="notification-row inbox-row-trigger"
          :class="{'is-row-disabled': isRowDisabled(entry)}"
          :aria-disabled="isRowDisabled(entry) || undefined"
          :role="props.batchMode ? 'checkbox' : undefined"
          :aria-checked="props.batchMode && isDeletable(entry) ? isSelected(entry) : undefined"
          :aria-expanded="props.batchMode || entry.recalledAt ? undefined : isExpanded(entry)"
          :aria-controls="props.batchMode || entry.recalledAt ? undefined : panelID(entry)"
          :title="props.batchMode && !isDeletable(entry) ? '需先阅读后再删除' : undefined"
          @click="handleRowClick(entry, $event)"
        >
          <span
            v-if="props.batchMode"
            class="inbox-select-box inbox-row-checkbox"
            :class="{
              'is-checked': isSelected(entry),
              'is-disabled': !isDeletable(entry) || isDeleting(entry),
            }"
            aria-hidden="true"
          >
            <Check v-if="isSelected(entry)" :size="11" :stroke-width="2.6" />
          </span>
          <span class="notification-row-icon inbox-row-icon" aria-hidden="true">
            <component :is="entryIcon(entry)" :size="18" :stroke-width="1.7" />
            <span v-if="!entry.recalledAt" class="notification-row-dot inbox-row-dot" :class="{'is-hidden': !isUnread(entry)}" />
          </span>
          <span class="notification-row-content">
            <span class="notification-row-heading">
              <span class="notification-row-title">{{ entry.recalledAt ? '消息已撤回' : entry.title }}</span>
              <time
                v-if="entry.recalledAt || !isExpanded(entry)"
                class="notification-row-time"
                :datetime="entry.createdAt"
                :title="formatTime(entry.createdAt)"
              >{{ formatDate(entry.createdAt) }}</time>
              <ChevronDown v-if="!entry.recalledAt && !props.batchMode" class="inbox-row-chevron" :size="14" :stroke-width="2" aria-hidden="true" />
            </span>
            <span v-if="!entry.recalledAt" class="inbox-row-subline">
              <span class="notification-row-meta inbox-row-snippet" :aria-hidden="isExpanded(entry)">{{ entrySnippet(entry) }}</span>
              <span class="inbox-row-expanded-meta" :aria-hidden="!isExpanded(entry)">
                <span class="inbox-biz-label">{{ bizLabel(entry) }}</span>
                <span v-if="formatCompactTime(entry.createdAt)" class="inbox-meta-sep" aria-hidden="true">·</span>
                <time
                  v-if="formatCompactTime(entry.createdAt)"
                  class="type-display"
                  :datetime="entry.createdAt"
                  :title="formatTime(entry.createdAt)"
                >{{ formatCompactTime(entry.createdAt) }}</time>
              </span>
            </span>
            <span v-if="isUnread(entry)" class="sr-only">未读</span>
          </span>
        </button>

        <!-- ~ 节点星轨展开内容 -->
        <!-- * 说明：以左侧 1px 渐变星轨串联主文结论（实心点）、关联对象/原因（菱形节点）、操作人落款（终端环节点）与审核详情 -->
        <!-- * 交互：CSS Grid 高度展开配合节点缩放就位，支持快速点击打断重定目标 -->
        <!-- * 依赖：expandedID、orbitViewMap、reviewStates 与业务跳转校验 -->
        <!-- * 边界：收起时 inert 隔离焦点；无结构化明细的历史消息仅渲染主文节点；减弱动态时关闭位移与缩放 -->
        <div
          v-if="!entry.recalledAt"
          :id="panelID(entry)"
          class="inbox-collapse"
          :inert="!isExpanded(entry)"
          :aria-hidden="!isExpanded(entry)"
        >
          <div class="inbox-collapse-inner">
            <div class="inbox-detail">
              <div
                v-if="hasOrbitTimeline(entry)"
                class="inbox-orbit-timeline"
              >
                <div v-if="getOrbitView(entry).leadText || orbitIssueTags(entry).length > 0" class="inbox-orbit-node is-lead">
                  <p v-if="getOrbitView(entry).leadText" class="inbox-entry-body">{{ getOrbitView(entry).leadText }}</p>
                  <div v-if="orbitIssueTags(entry).length > 0" class="inbox-orbit-tags" aria-label="问题标签">
                    <span v-for="tag in orbitIssueTags(entry)" :key="tag.raw" class="inbox-issue-tag">{{ tag.label }}</span>
                  </div>
                </div>

                <div v-if="getOrbitView(entry).target" class="inbox-orbit-node is-target">
                  <div class="inbox-orbit-field">
                    <span class="inbox-orbit-label">{{ getOrbitView(entry).target!.label }}</span>
                    <p class="inbox-orbit-target-text">{{ getOrbitView(entry).target!.value }}</p>
                  </div>
                </div>

                <div v-if="getOrbitView(entry).reason" class="inbox-orbit-node is-reason">
                  <div class="inbox-orbit-field">
                    <span class="inbox-orbit-label">{{ getOrbitView(entry).reason!.label }}</span>
                    <p class="inbox-orbit-reason-text">{{ getOrbitView(entry).reason!.value }}</p>
                  </div>
                </div>

                <div v-if="orbitSuggestions(entry).length > 0" class="inbox-orbit-node is-suggestions">
                  <div class="inbox-orbit-field">
                    <span class="inbox-orbit-label">修正建议</span>
                    <ol class="inbox-orbit-suggestions">
                      <li
                        v-for="(item, idx) in orbitSuggestions(entry)"
                        :key="`${idx}-${item}`"
                        class="inbox-orbit-suggestion-item"
                      >
                        <span
                          v-if="orbitSuggestions(entry).length > 1"
                          class="inbox-suggestion-num type-display"
                          aria-hidden="true"
                        >{{ idx + 1 }}</span>
                        <span class="inbox-suggestion-text">{{ item }}</span>
                      </li>
                    </ol>
                  </div>
                </div>

                <div
                  v-if="getOrbitView(entry).hasSignoffNode"
                  class="inbox-orbit-node is-signoff"
                  :class="{
                    'has-actor-title': hasActorTitle(entry),
                    'has-title-ornament': hasActorTitleOrnament(entry),
                  }"
                >
                  <div class="inbox-orbit-signoff">
                    <span v-if="getOrbitView(entry).actor" class="inbox-orbit-actor">
                      <img
                        class="inbox-orbit-avatar"
                        :class="{'is-brand-icon': isSystemAutoReviewBrandAvatar(entry, getOrbitView(entry).actor!)}"
                        :src="resolveActorAvatar(entry, getOrbitView(entry).actor!)"
                        alt=""
                        loading="lazy"
                        draggable="false"
                        referrerpolicy="no-referrer"
                        @error="handleActorAvatarError(entry, getOrbitView(entry).actor!.avatarSource)"
                      />
                      <span class="inbox-orbit-actor-name">{{ getOrbitView(entry).actor!.name }}</span>
                      <UserTitleBadge v-if="getOrbitView(entry).actor!.title" :title="getOrbitView(entry).actor!.title" size="xs" />
                      <span class="inbox-orbit-actor-role">{{ getOrbitView(entry).actor!.roleCaption }}</span>
                    </span>
                    <span
                      v-if="getOrbitView(entry).badge"
                      class="inbox-orbit-chip"
                      :class="{
                        'is-danger': getOrbitView(entry).badge!.emphasis === 'danger',
                        'type-display': getOrbitView(entry).badge!.emphasis === 'tabular',
                      }"
                      :title="getOrbitView(entry).badge!.title"
                    >{{ getOrbitView(entry).badge!.label }}</span>
                  </div>
                </div>

                <div v-if="canLoadReview(entry)" class="inbox-orbit-node is-review">
                  <div class="inbox-review-panel" :class="reviewToneClass(entry)">
                    <div v-if="getReviewState(entry)?.loading" class="inbox-review-loading">
                      <OrbitalLoader size="xs" inline label="正在读取审核详情…" />
                    </div>
                    <div v-else-if="getReviewState(entry)?.error" class="inbox-review-error" role="alert">
                      <CircleAlert :size="14" class="inbox-review-icon" aria-hidden="true" />
                      <span class="inbox-review-error-text">{{ getReviewState(entry)?.error }}</span>
                      <button type="button" class="inbox-inline-retry" @click="loadReview(entry, true)">重试</button>
                    </div>
                    <template v-else-if="getReviewState(entry)?.data">
                      <div class="inbox-review-head">
                        <component :is="reviewStatusIcon(entry, getReviewState(entry)!.data!.status)" :size="14" class="inbox-review-icon" aria-hidden="true" />
                        <span class="inbox-review-status">{{ reviewStatusLabel(entry, getReviewState(entry)!.data!.status) }}</span>
                      </div>
                      <p v-if="getReviewState(entry)!.data!.reason?.trim()" class="inbox-review-reason">{{ getReviewState(entry)!.data!.reason }}</p>
                      <p v-else-if="getReviewState(entry)!.data!.status === 'rejected' && !getOrbitView(entry).reason" class="inbox-review-reason is-muted">未附带具体审核说明。</p>
                    </template>
                  </div>
                </div>
              </div>

              <div v-if="canOpenFeedback(entry) || canNavigateApprovedReview(entry) || canReviseForumReview(entry) || canOpenForumDirect(entry) || canOpenMarketReview(entry) || canOpenProfileAvatarEdit(entry)" class="inbox-entry-actions">
                <n-button
                  v-if="canNavigateApprovedReview(entry)"
                  secondary
                  size="small"
                  icon-placement="right"
                  class="inbox-action-btn"
                  @click="openApprovedForumTarget(entry)"
                >
                  前往论坛查看
                  <template #icon><ArrowUpRight :size="14" aria-hidden="true" /></template>
                </n-button>
                <n-button
                  v-else-if="canReviseForumReview(entry)"
                  secondary
                  size="small"
                  class="inbox-action-btn"
                  @click="openRejectedForumEditTarget(entry)"
                >
                  <template #icon><PencilLine :size="13.5" aria-hidden="true" /></template>
                  前往修改
                </n-button>
                <n-button
                  v-else-if="canOpenMarketReview(entry)"
                  secondary
                  size="small"
                  :icon-placement="isMarketReviewNeedsEdit(entry) ? 'left' : 'right'"
                  class="inbox-action-btn"
                  @click="openMarketReviewTarget(entry)"
                >
                  {{ marketReviewActionLabel(entry) }}
                  <template #icon>
                    <PencilLine v-if="isMarketReviewNeedsEdit(entry)" :size="13.5" aria-hidden="true" />
                    <ArrowUpRight v-else :size="14" aria-hidden="true" />
                  </template>
                </n-button>
                <n-button
                  v-else-if="canOpenProfileAvatarEdit(entry)"
                  secondary
                  size="small"
                  class="inbox-action-btn"
                  @click="openProfileAvatarEdit"
                >
                  <template #icon><PencilLine :size="13.5" aria-hidden="true" /></template>
                  更换头像
                </n-button>
                <n-button
                  v-else-if="canOpenForumDirect(entry)"
                  secondary
                  size="small"
                  icon-placement="right"
                  class="inbox-action-btn"
                  @click="openForumDirectTarget(entry)"
                >
                  前往论坛查看
                  <template #icon><ArrowUpRight :size="14" aria-hidden="true" /></template>
                </n-button>
                <n-button
                  v-else-if="canOpenFeedback(entry)"
                  secondary
                  size="small"
                  icon-placement="right"
                  class="inbox-action-btn"
                  @click="openFeedback(entry)"
                >
                  前往反馈星系
                  <template #icon><ArrowUpRight :size="14" aria-hidden="true" /></template>
                </n-button>
              </div>
            </div>
          </div>
        </div>
      </li>
    </NotificationFeed>
    <p v-if="actionError" class="inbox-action-error" role="alert">{{ actionError }}</p>

    <!-- ~ 站内信右键上下文菜单 -->
    <!-- * 说明：为已读/已撤回条目提供单条删除、批量删除与清理全部已读，为未读条目提供标为已读与禁删提示 -->
    <!-- * 交互：点击菜单项执行操作并关闭菜单；点击外部、列表滚动或按 Esc 关闭菜单 -->
    <!-- * 依赖：contextMenu 状态、contextMenuOptions 与 usePageAnimations -->
    <!-- * 边界：通过 data-notification-context-menu 标识由外层抽屉协同豁免，点击菜单绝不触发 dismissFromOutside 误关消息中心 -->
    <n-dropdown
      trigger="manual"
      placement="bottom-start"
      :show="contextMenu.visible && contextMenuOptions.length > 0"
      :animated="pageAnimationsEnabled"
      :x="contextMenu.x"
      :y="contextMenu.y"
      :options="contextMenuOptions"
      :keyboard="false"
      :menu-props="contextMenuProps"
      :node-props="contextMenuNodeProps"
      @clickoutside="closeContextMenu"
      @update:show="(shown: boolean) => !shown && closeContextMenu()"
      @select="handleContextMenuSelect"
    />
  </div>
</template>

<style scoped lang="scss">
.inbox-panel {
  --inbox-ease-out: cubic-bezier(0.23, 1, 0.32, 1);
  display: flex;
  min-height: 0;
  flex: 1 1 0;
  flex-direction: column;
}

// =============== 吸顶批量选择操作栏 ===============
// 说明：贴合页签底缘的紧凑工具条，统一承载全选已读、选中计数、批量删除与退出。
.inbox-batch-bar {
  display: flex;
  min-height: 42px;
  flex: 0 0 auto;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 0 14px 0 20px;
  border-bottom: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-panel);
}

.inbox-batch-bar-enter-active,
.inbox-batch-bar-leave-active {
  overflow: hidden;
  transition:
    opacity 160ms var(--inbox-ease-out),
    transform 160ms var(--inbox-ease-out);
}

.inbox-batch-bar-enter-from,
.inbox-batch-bar-leave-to {
  opacity: 0;
  transform: translateY(-4px);
}

.inbox-batch-bar-left {
  display: flex;
  min-width: 0;
  align-items: center;
  gap: 10px;
}

.inbox-batch-toggle-all {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  padding: 4px 4px 4px 0;
  border: 0;
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-primary);
  font: inherit;
  font-size: 12.5px;
  font-weight: 600;
  line-height: 1;
  cursor: pointer;
  white-space: nowrap;
  transition: color 140ms ease, opacity 140ms ease;
}

.inbox-batch-toggle-all:disabled {
  color: var(--ds-text-disabled);
  cursor: default;
}

.inbox-batch-toggle-all:focus-visible {
  outline: 2px solid var(--ds-brand);
  outline-offset: 2px;
}

.inbox-batch-count {
  color: var(--ds-text-secondary);
  font-size: 12px;
  line-height: 1;
  white-space: nowrap;

  strong {
    color: var(--ds-text-primary);
    font-weight: 700;
  }
}

.inbox-batch-bar-actions {
  display: flex;
  flex: 0 0 auto;
  align-items: center;
  gap: 6px;
}

.inbox-batch-btn {
  display: inline-flex;
  height: 26px;
  align-items: center;
  justify-content: center;
  padding: 0 10px;
  border-radius: 4px;
  font: inherit;
  font-size: 12px;
  font-variant-numeric: tabular-nums;
  font-weight: 600;
  line-height: 1;
  white-space: nowrap;
  cursor: pointer;
  transition:
    background-color 140ms ease,
    border-color 140ms ease,
    color 140ms ease,
    opacity 140ms ease,
    transform 120ms var(--inbox-ease-out);
}

.inbox-batch-btn.is-danger {
  border: 1px solid var(--ds-error-border);
  background: var(--ds-error-bg);
  color: var(--ds-error);
}

@media (hover: hover) and (pointer: fine) {
  .inbox-batch-btn.is-danger:hover:not(:disabled) {
    border-color: var(--ds-error);
    background: color-mix(in srgb, var(--ds-error) 16%, transparent);
  }
}

.inbox-batch-btn.is-cancel {
  border: 1px solid var(--ds-border-default);
  background: transparent;
  color: var(--ds-text-secondary);
}

@media (hover: hover) and (pointer: fine) {
  .inbox-batch-btn.is-cancel:hover:not(:disabled) {
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }
}

.inbox-batch-btn:active:not(:disabled) {
  transform: scale(0.97);
}

.inbox-batch-btn:disabled {
  opacity: 0.44;
  cursor: default;
}

.inbox-batch-btn:focus-visible {
  outline: 2px solid var(--ds-brand);
  outline-offset: 1px;
}

// =============== 精致复选框 ===============
// 说明：用于批量操作栏全选框与列表行首勾选框，保持 16×16、4px 圆角与昼夜高对比。
.inbox-select-box {
  display: inline-grid;
  width: 16px;
  height: 16px;
  flex: none;
  place-items: center;
  box-sizing: border-box;
  border: 1.5px solid var(--ds-border-default);
  border-radius: 4px;
  background: transparent;
  color: var(--ds-brand-contrast-text);
  transition:
    background-color 140ms var(--inbox-ease-out),
    border-color 140ms var(--inbox-ease-out),
    opacity 140ms ease,
    transform 140ms var(--inbox-ease-out);
}

.inbox-select-box.is-checked {
  border-color: var(--ds-brand);
  background: var(--ds-brand);
  color: var(--ds-brand-contrast-text);
}

.inbox-select-box.is-disabled {
  border-color: var(--ds-border-default);
  border-style: dashed;
  background: var(--ds-hover-bg);
  opacity: 0.56;
}

.inbox-row-checkbox {
  margin-top: 12px;
}

.inbox-item {
  --inbox-accent: var(--ds-brand);
  --inbox-accent-border: var(--ds-border-default);
  --inbox-accent-bg: var(--ds-active-bg);
  --inbox-row-wash: var(--ds-hover-bg);
  position: relative;
}

.inbox-item.is-tone-rejected {
  --inbox-accent: var(--ds-error);
  --inbox-accent-border: var(--ds-error-border);
  --inbox-accent-bg: var(--ds-error-bg);
  --inbox-row-wash: color-mix(in srgb, var(--ds-error-bg) 52%, transparent);
}

// 待完善暖琥珀色系：与警示红「未通过」与青绿「已通过」形成清晰三元区分，日间偏暖铜琥珀、夜间偏恒星琥珀金。
.inbox-item.is-tone-revision {
  --inbox-accent: #b26b14;
  --inbox-accent-border: rgb(176 104 14 / 0.42);
  --inbox-accent-bg: rgb(186 116 20 / 0.11);
  --inbox-row-wash: rgb(186 116 20 / 0.065);
}

:root[data-theme='dark'] .inbox-item.is-tone-revision {
  --inbox-accent: #ffb84d;
  --inbox-accent-border: rgb(255 184 77 / 0.44);
  --inbox-accent-bg: rgb(255 184 77 / 0.14);
  --inbox-row-wash: rgb(255 184 77 / 0.075);
}

.inbox-item.is-tone-approved {
  --inbox-accent: var(--ds-success);
  --inbox-accent-border: var(--ds-success-border);
  --inbox-accent-bg: var(--ds-success-bg);
  --inbox-row-wash: color-mix(in srgb, var(--ds-success-bg) 50%, transparent);
}

.inbox-item.is-tone-pending {
  --inbox-accent: var(--ds-warning);
  --inbox-accent-border: var(--ds-warning-border);
  --inbox-accent-bg: var(--ds-warning-bg);
  --inbox-row-wash: color-mix(in srgb, var(--ds-warning-bg) 50%, transparent);
}

.inbox-item.is-tone-feedback {
  --inbox-accent: var(--ds-brand);
  --inbox-accent-border: var(--ds-border-strong);
  --inbox-accent-bg: var(--ds-active-bg);
  --inbox-row-wash: var(--ds-hover-bg);
}

.inbox-panel .inbox-item .inbox-row-trigger {
  align-items: flex-start;
  padding-top: 11px;
  padding-bottom: 11px;
}

.inbox-panel.is-batch-mode .inbox-item .inbox-row-trigger {
  grid-template-columns: 16px var(--notification-icon-size) minmax(0, 1fr);
  gap: 10px;
}

.inbox-panel .inbox-item .inbox-row-trigger.is-row-disabled {
  color: var(--ds-text-secondary);
  cursor: default;
}

.inbox-panel .inbox-item .inbox-row-trigger.is-row-disabled:hover,
.inbox-panel .inbox-item .inbox-row-trigger.is-row-disabled:active {
  background: transparent;
}

.inbox-panel.is-batch-mode .inbox-item.is-batch-disabled .inbox-row-trigger {
  cursor: not-allowed;
}

.inbox-panel.is-batch-mode .inbox-item.is-batch-disabled .inbox-row-icon,
.inbox-panel.is-batch-mode .inbox-item.is-batch-disabled .notification-row-content {
  opacity: 0.56;
}

.inbox-panel.is-batch-mode .inbox-item.is-selected .inbox-row-trigger {
  background: var(--ds-active-bg);
}

.inbox-panel .inbox-item.is-deleting {
  opacity: 0.48;
  pointer-events: none;
}

// 右键菜单打开期间突出当前目标条目，避免多条相近消息混淆。
.inbox-panel .inbox-item.is-context-target > .inbox-row-trigger {
  background: var(--ds-active-bg);
  box-shadow: inset 0 0 0 1px var(--ds-border-strong);
}

// 展开态保持行头通透无色块隔断，让图标外环与下方节点星轨自然衔接。
.inbox-panel .inbox-item.is-expanded .inbox-row-trigger {
  background: transparent;
}

@media (hover: hover) and (pointer: fine) {
  .inbox-panel .inbox-item.is-expanded .inbox-row-trigger:hover:not(.is-row-disabled) {
    background: var(--ds-hover-bg);
  }

  .inbox-panel:not(.is-batch-mode) .inbox-item.is-toned .inbox-row-trigger:hover:not(.is-row-disabled) {
    background: var(--inbox-row-wash);
  }

  .inbox-panel:not(.is-batch-mode) .inbox-item.is-toned .inbox-row-trigger:hover:not(.is-row-disabled) .inbox-row-chevron {
    color: var(--inbox-accent);
  }

  .inbox-panel.is-batch-mode .inbox-item.is-selected .inbox-row-trigger:hover:not(.is-row-disabled) {
    background: color-mix(in srgb, var(--ds-active-bg) 82%, var(--ds-brand) 8%);
  }

  .inbox-panel.is-batch-mode .inbox-item:not(.is-batch-disabled) .inbox-row-trigger:hover:not(.is-row-disabled) .inbox-select-box:not(.is-checked) {
    border-color: var(--ds-brand);
  }
}

.inbox-panel .inbox-item .inbox-row-icon {
  margin-top: 1px;
}

// 展开时在圆形图标外缘浮现 1px 极细同心星环，作为节点星轨的起点锚定。
.inbox-panel .inbox-item .inbox-row-icon::after {
  content: '';
  position: absolute;
  inset: -4px;
  border: 1px solid color-mix(in srgb, var(--inbox-accent-border) 50%, transparent);
  border-radius: 50%;
  opacity: 0;
  transform: scale(0.88);
  pointer-events: none;
  transition:
    opacity 200ms var(--inbox-ease-out),
    transform 220ms var(--inbox-ease-out),
    border-color 200ms ease;
}

.inbox-panel .inbox-item.is-expanded .inbox-row-icon::after {
  opacity: 1;
  transform: scale(1);
}

// 展开前即呈现对应业务/审核色系；已读收起态略微收敛边框对比，未读或展开态保持清晰高亮。
.inbox-panel .inbox-item.is-toned .inbox-row-icon {
  border-color: color-mix(in srgb, var(--inbox-accent-border) 72%, transparent);
  background: color-mix(in srgb, var(--inbox-accent-bg) 78%, transparent);
  color: var(--inbox-accent);
}

.inbox-panel .inbox-item.is-toned.is-unread .inbox-row-icon,
.inbox-panel .inbox-item.is-expanded .inbox-row-icon {
  border-color: var(--inbox-accent-border);
  background: var(--inbox-accent-bg);
  color: var(--inbox-accent);
}

.inbox-panel .inbox-item .inbox-row-dot {
  transform: scale(1);
  opacity: 1;
  transition:
    transform 180ms var(--inbox-ease-out),
    opacity 160ms ease,
    background-color 180ms ease;
}

.inbox-panel .inbox-item.is-toned .inbox-row-dot {
  background: var(--inbox-accent);
}

.inbox-panel .inbox-item .inbox-row-dot.is-hidden {
  transform: scale(0.5);
  opacity: 0;
  pointer-events: none;
}

.inbox-panel .inbox-item.is-toned .inbox-biz-label {
  color: var(--inbox-accent);
  font-weight: 600;
}

.inbox-panel .notification-row-heading .notification-row-time {
  margin-inline-start: auto;
}

.inbox-row-chevron {
  flex: none;
  align-self: center;
  margin-inline-start: auto;
  color: var(--ds-text-muted);
  transition:
    transform 200ms var(--inbox-ease-out),
    color 160ms ease;
}

.inbox-panel .notification-row-heading .notification-row-time + .inbox-row-chevron {
  margin-inline-start: 0;
}

.inbox-item.is-expanded .inbox-row-chevron {
  color: var(--inbox-accent);
  transform: rotate(180deg);
}

.inbox-panel .inbox-item.is-expanded .notification-row-title {
  white-space: normal;
  overflow-wrap: anywhere;
}

// 摘要与展开元信息共享同一网格单元，避免行头在切换瞬间发生高度抖动。
.inbox-row-subline {
  display: grid;
  min-width: 0;
}

.inbox-row-snippet,
.inbox-row-expanded-meta {
  grid-area: 1 / 1;
  min-width: 0;
  transition: opacity 150ms ease;
}

.inbox-row-snippet {
  opacity: 1;
}

.inbox-row-expanded-meta {
  display: flex;
  align-items: center;
  gap: 5px;
  overflow: hidden;
  color: var(--ds-text-muted);
  font-size: 12px;
  font-variant-numeric: tabular-nums;
  line-height: 1.5;
  white-space: nowrap;
  opacity: 0;
  pointer-events: none;
}

.inbox-row-expanded-meta time {
  overflow: hidden;
  text-overflow: ellipsis;
}

.inbox-meta-sep {
  opacity: 0.45;
}

.inbox-item.is-expanded .inbox-row-snippet {
  opacity: 0;
  pointer-events: none;
}

.inbox-item.is-expanded .inbox-row-expanded-meta {
  opacity: 1;
  pointer-events: auto;
}

// CSS Grid 高度展开：自动适应异步审核详情高度变化，且快速切换条目时可中断过渡。
.inbox-collapse {
  display: grid;
  grid-template-rows: 0fr;
  transition: grid-template-rows 220ms var(--inbox-ease-out);
}

.inbox-item.is-expanded .inbox-collapse {
  grid-template-rows: 1fr;
}

.inbox-collapse-inner {
  position: relative;
  min-height: 0;
  overflow: hidden;
}

.inbox-detail {
  padding: 6px 14px 16px calc(var(--notification-row-padding) + var(--notification-icon-size) + var(--notification-row-gap));
  transform: translateY(-4px);
  opacity: 0;
  transition:
    opacity 120ms var(--inbox-ease-out),
    transform 180ms var(--inbox-ease-out);
}

.inbox-item.is-expanded .inbox-detail {
  transform: translateY(0);
  opacity: 1;
  transition:
    opacity 190ms var(--inbox-ease-out) 30ms,
    transform 210ms var(--inbox-ease-out);
}

// =============== 节点星轨 ===============
// 说明：沿 38px 圆形图标圆心向下延展 1px 星轨，按节点类型挂靠实心点、菱形节点与终端环节点；
//       仅非末节点绘制向下连线，确保轨道精确收束于最后一个节点圆心而不产生悬空拖尾。
.inbox-orbit-timeline {
  --orbit-x: calc(-1 * (var(--notification-icon-size) / 2 + var(--notification-row-gap)));
  --orbit-gap: 11px;
  position: relative;
  display: flex;
  flex-direction: column;
  gap: var(--orbit-gap);
}

// 顶段桥接线：从图标外环下方衔接至首节点顶部。
.inbox-orbit-timeline::before {
  content: '';
  position: absolute;
  top: -6px;
  left: var(--orbit-x);
  width: 1px;
  height: 6px;
  transform: translateX(-50%);
  background: color-mix(in srgb, var(--inbox-accent-border) 84%, transparent);
  pointer-events: none;
}

.inbox-orbit-node {
  --orbit-node-y: 11px;
  position: relative;
}

.inbox-orbit-node.is-target,
.inbox-orbit-node.is-reason,
.inbox-orbit-node.is-suggestions {
  --orbit-node-y: 7px;
}

.inbox-orbit-node.is-signoff {
  --orbit-node-y: 10px;
}

.inbox-orbit-node.is-signoff.has-actor-title {
  --orbit-node-y: 12px;
}

.inbox-orbit-node.is-signoff.has-title-ornament {
  --orbit-node-y: 14px;
}

.inbox-orbit-node.is-review {
  --orbit-node-y: 16px;
}

// 节点星轨连线：非末节点贯通整段高度与间距，末节点精确收束于自身几何圆心。
.inbox-orbit-node::after {
  content: '';
  position: absolute;
  top: 0;
  left: var(--orbit-x);
  z-index: 0;
  width: 1px;
  transform: translateX(-50%);
  background: color-mix(in srgb, var(--inbox-accent-border) 64%, transparent);
  pointer-events: none;
}

.inbox-orbit-node:not(:last-child)::after {
  bottom: calc(-1 * var(--orbit-gap));
}

.inbox-orbit-node:last-child::after {
  height: var(--orbit-node-y);
  background: linear-gradient(
    180deg,
    color-mix(in srgb, var(--inbox-accent-border) 64%, transparent) 0%,
    color-mix(in srgb, var(--inbox-accent-border) 42%, transparent) 100%
  );
}

// 节点几何标记：通过背景同色外描边在轨道上留出细微呼吸间隙。
.inbox-orbit-node::before {
  content: '';
  position: absolute;
  top: var(--orbit-node-y);
  left: var(--orbit-x);
  z-index: 1;
  box-sizing: border-box;
  transform: translate(-50%, -50%) scale(0.65);
  opacity: 0;
  pointer-events: none;
  transition:
    transform 200ms var(--inbox-ease-out) 45ms,
    opacity 160ms ease 45ms,
    border-color 200ms ease,
    background-color 200ms ease;
}

.inbox-item.is-expanded .inbox-orbit-node::before {
  transform: translate(-50%, -50%) scale(1);
  opacity: 1;
}

.inbox-orbit-node.is-lead::before {
  width: 5px;
  height: 5px;
  border-radius: 50%;
  background: var(--inbox-accent);
  box-shadow: 0 0 0 3px var(--ds-bg-panel-elevated);
}

// 仅有单段正文的历史/简单站内信以空心终端环收尾，延续星轨完整性。
.inbox-orbit-node.is-lead:last-child::before {
  width: 6px;
  height: 6px;
  border: 1.5px solid var(--inbox-accent-border);
  background: var(--ds-bg-panel-elevated);
}

.inbox-orbit-node.is-target::before {
  width: 5px;
  height: 5px;
  border: 1.5px solid var(--inbox-accent-border);
  border-radius: 1px;
  background: var(--ds-bg-panel-elevated);
  box-shadow: 0 0 0 2.5px var(--ds-bg-panel-elevated);
}

.inbox-orbit-node.is-reason::before {
  width: 6px;
  height: 6px;
  border: 1.5px solid var(--inbox-accent-border);
  background: var(--ds-bg-panel-elevated);
  box-shadow: 0 0 0 2px var(--ds-bg-panel-elevated);
  transform: translate(-50%, -50%) rotate(45deg) scale(0.65);
}

.inbox-item.is-expanded .inbox-orbit-node.is-reason::before {
  transform: translate(-50%, -50%) rotate(45deg) scale(1);
}

// 修正建议独立星轨节点：实心核心 + 轻描边光环，引导作者直接扫视可执行条目。
.inbox-orbit-node.is-suggestions::before {
  width: 7px;
  height: 7px;
  border: 1.5px solid var(--inbox-accent);
  border-radius: 2px;
  background: var(--inbox-accent-bg);
  box-shadow: 0 0 0 2.5px var(--ds-bg-panel-elevated);
}

.inbox-orbit-node.is-signoff::before {
  width: 7px;
  height: 7px;
  border: 1.5px solid var(--inbox-accent);
  border-radius: 50%;
  background: var(--inbox-accent-bg);
  box-shadow: 0 0 0 3px var(--ds-bg-panel-elevated);
}

.inbox-orbit-node.is-review::before {
  width: 6px;
  height: 6px;
  border: 1.5px solid var(--inbox-accent-border);
  border-radius: 50%;
  background: var(--ds-bg-panel-elevated);
  box-shadow: 0 0 0 2.5px var(--ds-bg-panel-elevated);
}

.inbox-entry-body {
  margin: 0;
  color: var(--ds-text-primary);
  font-size: 13px;
  line-height: 1.68;
  overflow-wrap: anywhere;
  white-space: pre-wrap;
}

.inbox-orbit-field {
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.inbox-orbit-label {
  color: var(--ds-text-muted);
  font-size: 11px;
  line-height: 1.35;
  user-select: none;
}

.inbox-orbit-target-text,
.inbox-orbit-reason-text {
  margin: 0;
  font-size: 12.5px;
  line-height: 1.65;
  overflow-wrap: anywhere;
  white-space: pre-wrap;
}

.inbox-orbit-target-text {
  color: var(--ds-text-primary);
  font-weight: 700;
}

.inbox-orbit-reason-text {
  color: var(--ds-text-secondary);
}

.inbox-orbit-tags {
  display: flex;
  flex-wrap: wrap;
  gap: 5px;
  margin-top: 7px;
}

.inbox-issue-tag {
  display: inline-flex;
  align-items: center;
  padding: 1px 6px;
  border: 1px solid color-mix(in srgb, var(--inbox-accent-border) 70%, transparent);
  border-radius: 3px;
  background: color-mix(in srgb, var(--inbox-accent-bg) 82%, transparent);
  color: var(--inbox-accent);
  font-size: 11px;
  font-weight: 600;
  line-height: 1.45;
  white-space: nowrap;
}

.inbox-orbit-suggestions {
  display: flex;
  flex-direction: column;
  gap: 5px;
  margin: 3px 0 0;
  padding: 0;
  list-style: none;
}

.inbox-orbit-suggestion-item {
  display: flex;
  align-items: flex-start;
  gap: 7px;
  color: var(--ds-text-primary);
  font-size: 12.5px;
  line-height: 1.58;
}

.inbox-suggestion-num {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 16px;
  height: 16px;
  margin-top: 2px;
  flex: none;
  border: 1px solid color-mix(in srgb, var(--inbox-accent-border) 78%, transparent);
  border-radius: 3px;
  background: color-mix(in srgb, var(--inbox-accent-bg) 88%, transparent);
  color: var(--inbox-accent);
  font-size: 10.5px;
  font-weight: 700;
  line-height: 1;
}

.inbox-suggestion-text {
  min-width: 0;
  flex: 1 1 auto;
  overflow-wrap: anywhere;
}

.inbox-orbit-signoff {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px 8px;
  font-size: 12px;
  line-height: 1.5;
}

.inbox-orbit-node.is-signoff.has-actor-title .inbox-orbit-signoff {
  padding-top: 2px;
}

.inbox-orbit-node.is-signoff.has-title-ornament .inbox-orbit-signoff {
  padding-top: 4px;
}

.inbox-orbit-actor {
  display: inline-flex;
  max-width: 100%;
  min-width: 0;
  flex-wrap: wrap;
  align-items: center;
  gap: 4px 6px;
}

.inbox-orbit-node.is-signoff.has-title-ornament .inbox-orbit-actor {
  row-gap: 7px;
}

// 执行人头像：与论坛作者头像共用 4px 轻圆角，附极细语义描边并在加载失败时回退盒子默认头像。
.inbox-orbit-avatar {
  display: block;
  width: 20px;
  height: 20px;
  flex: none;
  box-sizing: border-box;
  border: 1px solid color-mix(in srgb, var(--inbox-accent-border) 55%, var(--ds-border-subtle));
  border-radius: 4px;
  background: var(--ds-bg-panel);
  object-fit: cover;
  user-select: none;
}

// 系统自动审核品牌图标：以曜石黑底色承接 appicon.png 透明圆角，消除浅色主题四角透白发虚并保持昼夜锐利边缘。
.inbox-orbit-avatar.is-brand-icon {
  border-color: color-mix(in srgb, var(--inbox-accent-border) 48%, rgb(15 20 28 / 0.24));
  background: #0a0d12;
  object-fit: cover;
}

:root[data-theme='dark'] .inbox-orbit-avatar.is-brand-icon {
  border-color: color-mix(in srgb, var(--inbox-accent-border) 62%, rgb(255 255 255 / 0.14));
  background: #0a0d12;
}

.inbox-orbit-actor-name {
  min-width: 0;
  color: var(--ds-text-primary);
  font-weight: 700;
  overflow-wrap: anywhere;
}

.inbox-orbit-actor-role {
  flex: none;
  color: var(--ds-text-muted);
  font-size: 11px;
}

.inbox-orbit-chip {
  display: inline-flex;
  align-items: center;
  padding: 1px 6px;
  border: 1px solid color-mix(in srgb, var(--inbox-accent-border) 52%, transparent);
  border-radius: 3px;
  background: color-mix(in srgb, var(--inbox-accent-bg) 72%, transparent);
  color: var(--inbox-accent);
  font-size: 11px;
  font-weight: 600;
  line-height: 1.45;
  white-space: nowrap;
}

.inbox-orbit-chip.is-danger {
  border-color: var(--ds-error-border);
  background: var(--ds-error-bg);
  color: var(--ds-error);
  font-weight: 700;
}

.inbox-entry-actions:first-child {
  margin-top: 0;
}

.inbox-review-panel {
  margin-top: 0;
  padding: 9px 11px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 4px;
  background: var(--ds-bg-panel);
  font-size: 12px;
  line-height: 1.65;
  transition: border-color 180ms ease, background-color 180ms ease;
}

.inbox-review-panel.is-rejected {
  border-color: var(--ds-error-border);
  background: var(--ds-error-bg);
}

.inbox-review-panel.is-revision {
  border-color: rgb(176 104 14 / 0.42);
  background: rgb(186 116 20 / 0.11);
}

:root[data-theme='dark'] .inbox-review-panel.is-revision {
  border-color: rgb(255 184 77 / 0.44);
  background: rgb(255 184 77 / 0.14);
}

.inbox-review-panel.is-approved {
  border-color: var(--ds-success-border);
  background: var(--ds-success-bg);
}

.inbox-review-panel.is-pending {
  border-color: var(--ds-warning-border);
  background: var(--ds-warning-bg);
}

.inbox-review-loading,
.inbox-review-head,
.inbox-review-error {
  display: flex;
  align-items: center;
  gap: 6px;
}

.inbox-review-loading {
  color: var(--ds-text-muted);
}

.inbox-review-icon {
  flex: none;
}

.inbox-review-head {
  font-weight: 700;
  color: var(--ds-text-primary);
}

.inbox-review-panel.is-rejected .inbox-review-head {
  color: var(--ds-error);
}

.inbox-review-panel.is-revision .inbox-review-head {
  color: #b26b14;
}

:root[data-theme='dark'] .inbox-review-panel.is-revision .inbox-review-head {
  color: #ffb84d;
}

.inbox-review-panel.is-approved .inbox-review-head {
  color: var(--ds-success);
}

.inbox-review-panel.is-pending .inbox-review-head {
  color: var(--ds-warning);
}

.inbox-review-reason {
  margin: 4px 0 0;
  color: var(--ds-text-primary);
  overflow-wrap: anywhere;
  white-space: pre-wrap;
}

.inbox-review-reason.is-muted {
  color: var(--ds-text-secondary);
}

.inbox-review-error {
  color: var(--ds-error);
  align-items: flex-start;
}

.inbox-review-error-text {
  min-width: 0;
  flex: 1 1 auto;
  overflow-wrap: anywhere;
}

.inbox-inline-retry {
  flex: none;
  padding: 0 6px;
  border: 1px solid var(--ds-error-border);
  border-radius: 4px;
  background: transparent;
  color: var(--ds-error);
  font: inherit;
  font-size: 11px;
  line-height: 20px;
  cursor: pointer;
  transition: background-color 140ms ease, transform 140ms var(--inbox-ease-out);
}

@media (hover: hover) and (pointer: fine) {
  .inbox-inline-retry:hover {
    background: var(--ds-error-bg);
  }
}

.inbox-inline-retry:active {
  transform: scale(0.97);
}

.inbox-entry-actions {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
  margin-top: 12px;
}

.inbox-action-btn {
  transition: transform 150ms var(--inbox-ease-out);
}

.inbox-action-btn:active:not(:disabled) {
  transform: scale(0.97);
}

.inbox-action-error {
  margin: 0;
  padding: 8px 20px;
  border-top: 1px solid var(--ds-border-subtle);
  color: var(--ds-error);
  font-size: 12px;
  overflow-wrap: anywhere;
}

.ds-page-animations-off .inbox-collapse,
.ds-page-animations-off .inbox-detail,
.ds-page-animations-off .inbox-row-icon::after,
.ds-page-animations-off .inbox-orbit-node::before,
.ds-page-animations-off .inbox-row-chevron,
.ds-page-animations-off .inbox-row-dot,
.ds-page-animations-off .inbox-batch-bar-enter-active,
.ds-page-animations-off .inbox-batch-bar-leave-active,
.ds-page-animations-off .inbox-select-box,
.ds-page-animations-off .inbox-batch-btn {
  transition-duration: 0.01ms !important;
  transition-delay: 0ms !important;
}

@media (prefers-reduced-motion: reduce) {
  .inbox-collapse,
  .inbox-row-icon::after,
  .inbox-orbit-node::before,
  .inbox-row-chevron,
  .inbox-row-dot,
  .inbox-batch-bar-enter-active,
  .inbox-batch-bar-leave-active,
  .inbox-select-box,
  .inbox-batch-btn {
    transition-duration: 0.01ms;
    transition-delay: 0ms;
  }

  .inbox-batch-bar-enter-from,
  .inbox-batch-bar-leave-to {
    transform: none;
  }

  .inbox-detail {
    transform: none;
    transition: opacity 120ms ease;
  }
}
</style>

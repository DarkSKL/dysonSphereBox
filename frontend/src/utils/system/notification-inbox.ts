import type {ForumTitleBadge} from '../../types/forum'
import {readAuthorReviewFeedback, type ModerationRejectKind} from '../moderation-feedback'
import {isForumPublicationReview, isMarketReviewNotification, type InboxEntry} from './notification-inbox-compat'

// =============== 站内信展示语义与星轨节点投影 ===============
// 说明：集中维护模板编码、业务类型、语义色系与「节点星轨」展开态的结构化投影，
//       确保共用 bizType 的多模板消息不串类，并兼容无结构化明细的历史纯文本消息。

export type InboxEntryTone = 'rejected' | 'revision' | 'approved' | 'pending' | 'feedback' | 'gift' | 'neutral'

// 星与发言均为正 uint64 字符串，避免 Number 溢出或把非法复合键降级到另一颗星。
export function parseFeedbackBizTarget(bizId: string): {starId: string; entryId?: string} | null {
  if (typeof bizId !== 'string' || !bizId || bizId.length > 41) return null
  const parts = bizId.split(':')
  if (parts.length > 2 || parts.some(id => !/^[1-9]\d{0,19}$/.test(id) ||
    (id.length === 20 && id > '18446744073709551615'))) return null
  return parts.length === 1 ? {starId: parts[0]} : {starId: parts[0], entryId: parts[1]}
}

// 仅反馈使用这些动作名，避免论坛消息中同名 reply 误套反馈节点。
const feedbackActions: Readonly<Record<string, {label: string; actor: string}>> = {
  comment: {label: '反馈留言', actor: '留言人'},
  reply: {label: '反馈回复', actor: '回复人'},
  supplement: {label: '反馈追评', actor: '追评人'},
}

export interface InboxActorStamp {
  readonly name: string
  readonly avatarSource: string
  readonly title?: ForumTitleBadge | null
  readonly roleCaption: string
}

export interface InboxStatusBadge {
  readonly label: string
  readonly title?: string
  readonly emphasis: 'accent' | 'danger' | 'tabular'
}

export interface InboxTargetMeta {
  readonly label: string
  readonly value: string
}

export interface InboxReasonMeta {
  readonly label: string
  readonly value: string
}

export interface InboxOrbitView {
  readonly leadText: string
  readonly target: InboxTargetMeta | null
  readonly reason: InboxReasonMeta | null
  readonly actor: InboxActorStamp | null
  readonly badge: InboxStatusBadge | null
  readonly rejectKind?: ModerationRejectKind
  readonly suggestions: readonly string[]
  readonly issueTags: readonly string[]
  readonly hasSignoffNode: boolean
}

const APPROVED_ACTIONS = new Set(['grant', 'restore', 'approve', 'unmute', 'unban', 'feature'])
const REJECTED_ACTIONS = new Set(['revoke', 'reject', 'mute', 'ban', 'hide', 'takeDown', 'takedown', 'delete', 'withdraw', 'remove'])
const BRAND_ACTIONS = new Set(['update', 'handle', 'handled'])

const REVIEW_TEMPLATES = new Set([
  'box_cocreator_application_reviewed',
  'box_feedback_review',
  'box_profile_review',
])

const ACTION_BADGE_LABELS: Readonly<Record<string, string>> = {
  grant: '已授予',
  revoke: '已撤销',
  restore: '已恢复',
  update: '已更新',
  approve: '已通过',
  reject: '未通过',
  revise: '待完善',
  mute: '已禁言',
  unmute: '已解禁',
  ban: '已封禁',
  unban: '已解封',
  feature: '已设精',
  hide: '已隐藏',
  takeDown: '已下架',
  takedown: '已下架',
  delete: '已删除',
  withdraw: '已撤回',
  handle: '已处理',
  handled: '已处理',
}

// 格式化带时分的紧凑中文时间，供展开元信息与限时处置截止时间共用。
export function formatInboxCompactTime(value: string): string {
  const time = new Date(value)
  if (Number.isNaN(time.getTime())) return ''
  return time.toLocaleString('zh-CN', {
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    hour12: false,
  })
}

// 格式化完整本地时间，供原生 title 悬浮提示使用。
export function formatInboxFullTime(value: string): string {
  const time = new Date(value)
  return Number.isNaN(time.getTime()) ? '' : time.toLocaleString('zh-CN', {hour12: false})
}

// 识别是否为核心共创类站内信。
export function isCoCreatorEntry(entry: InboxEntry): boolean {
  return entry.bizType === 'cocreator' || Boolean(entry.templateCode?.startsWith('box_cocreator_'))
}

// 识别是否为赞助会员生效致谢站内信。
export function isSponsorWelcomeEntry(entry: Pick<InboxEntry, 'templateCode' | 'bizType'>): boolean {
  return entry.templateCode === 'box_sponsor_welcome' || entry.bizType === 'sponsor.membership'
}

// 识别是否为赞助订单同步 AI 额度（发放或退款回收）站内信。
export function isSponsorTokenEntry(entry: Pick<InboxEntry, 'templateCode' | 'bizType'>): boolean {
  return entry.templateCode === 'box_sponsor_token' || entry.bizType === 'sponsor.token_recharge'
}

// 识别是否为运营站内信或附带 Token 礼包的官方消息。
export function isOpsGiftEntry(entry: Pick<InboxEntry, 'templateCode' | 'bizType'>): boolean {
  return entry.templateCode === 'box_ops_gift' || entry.bizType === 'ops.gift' || entry.bizType === 'ops.notice'
}

// 判断该站内信展开时是否需要异步加载并渲染 Token 礼包卡片。
export function hasOpsGiftCard(entry: Pick<InboxEntry, 'recalledAt' | 'bizType' | 'bizID'>): boolean {
  return !entry.recalledAt && entry.bizType === 'ops.gift' && /^[1-9]\d*$/.test(entry.bizID)
}

// 优先按模板编码映射精准的场景标签，避免共享 bizType 或共享模板的不同业务误标类别。
export function resolveInboxCategoryLabel(entry: InboxEntry): string {
  if (entry.templateCode === 'box_profile_review' || entry.bizType === 'profile.avatar') return '资料审核'
  if (isMarketReviewNotification(entry)) return '市场审核'
  if (isSponsorWelcomeEntry(entry)) return '赞助致谢'
  if (isSponsorTokenEntry(entry)) {
    return entry.detail?.action === 'revoke' ? '额度回收' : '赞助额度'
  }
  if (entry.templateCode === 'box_ops_gift') {
    if (entry.detail?.action === 'revoke') return '安全提醒'
    return entry.bizType === 'ops.gift' || entry.detail?.action === 'grant' ? '官方礼包' : '官方消息'
  }
  switch (entry.templateCode) {
    case 'box_cocreator_status_changed':
    case 'box_cocreator_privileges_updated':
    case 'box_cocreator_application_reviewed':
      return '核心共创'
    case 'box_forum_post_featured':
      return '帖子加精'
    case 'box_account_mute_changed':
    case 'box_account_status_changed':
      return '账号治理'
    case 'box_forum_title_changed':
      return '论坛头衔'
    case 'box_forum_content_moderated':
      return '社区治理'
    case 'box_forum_report_handled':
      return '举报回执'
    case 'box_forum_publication_review':
      return '论坛审核'
    case 'box_feedback_review':
      return '反馈审核'
    case 'box_feedback_interaction':
      return feedbackActions[entry.detail?.action ?? '']?.label ?? '反馈互动'
    case 'box_feedback_comment':
      return '反馈留言'
    case 'box_feedback_likes':
      return '反馈点赞'
    case 'box_feedback_progress':
      return '反馈星系'
  }
  if (entry.bizType === 'cocreator') return '核心共创'
  if (entry.bizType === 'community.mute' || entry.bizType === 'community.account') return '账号治理'
  if (entry.bizType === 'forum.title') return '论坛头衔'
  if (entry.bizType === 'forum.moderation') return '社区治理'
  if (entry.bizType === 'forum.report') return '举报回执'
  if (entry.bizType === 'forum.review') return '论坛审核'
  if (entry.bizType === 'forum.post.mention') return '帖子提及'
  if (entry.bizType === 'forum.reply.mention') return '回复提及'
  if (entry.bizType === 'forum.reply') return '论坛回复'
  if (entry.bizType === 'forum.post') return '帖子回复'
  if (entry.bizType === 'ops.gift') return '官方礼包'
  if (entry.bizType === 'ops.notice') return '官方消息'
  if (entry.bizType === 'feedback') return feedbackActions[entry.detail?.action ?? '']?.label ?? '反馈星系'
  return '站内信'
}

// 按审核权威状态、结构化动作枚举和业务语义确定条目色系。
export function resolveInboxTone(entry: InboxEntry, liveReviewStatus?: string): InboxEntryTone {
  if (entry.recalledAt) return 'neutral'
  if (isSponsorWelcomeEntry(entry)) return 'approved'
  if (isSponsorTokenEntry(entry)) {
    return entry.detail?.action === 'revoke' ? 'rejected' : 'gift'
  }
  if (isOpsGiftEntry(entry)) {
    if (entry.detail?.action === 'revoke') return 'rejected'
    return entry.bizType === 'ops.gift' || entry.detail?.action === 'grant' ? 'gift' : 'feedback'
  }
  const action = entry.detail?.action
  const revision = action === 'revise' || (action !== 'approve' && entry.detail?.rejectKind === 'quality')
  if (isForumPublicationReview(entry) || isMarketReviewNotification(entry)) {
    if (liveReviewStatus === 'rejected') return revision ? 'revision' : 'rejected'
    if (liveReviewStatus === 'approved') return 'approved'
    if (liveReviewStatus) return 'pending'
    if (revision) return 'revision'
    if (action === 'reject' || action === 'takeDown' || action === 'takedown') return 'rejected'
    if (action === 'approve') return 'approved'
    const summary = `${entry.title} ${entry.summary}`
    if (/待完善/.test(summary)) return 'revision'
    if (/未通过|驳回|拒绝|失败|下架/.test(summary)) return 'rejected'
    if (/通过/.test(summary)) return 'approved'
    if (/审核中|待审核/.test(summary)) return 'pending'
    return 'neutral'
  }
  if (revision) return 'revision'
  if (action) {
    if (APPROVED_ACTIONS.has(action)) return 'approved'
    if (REJECTED_ACTIONS.has(action)) return 'rejected'
    if (BRAND_ACTIONS.has(action)) return 'feedback'
  }
  if (isCoCreatorEntry(entry)) {
    const text = `${entry.title} ${entry.summary}`
    if (/撤销|未通过|驳回|拒绝/.test(text)) return 'rejected'
    if (/授予|恢复|通过/.test(text)) return 'approved'
    return 'feedback'
  }
  if (
    entry.bizType === 'feedback'
    || entry.bizType === 'forum.post'
    || entry.bizType === 'forum.post.mention'
    || entry.bizType === 'forum.reply'
    || entry.bizType === 'forum.reply.mention'
  ) {
    return 'feedback'
  }
  return 'neutral'
}

// 折叠态单行摘要将换行折叠为空格，避免多行正文产生多余空白；展开态由 buildInboxOrbitView 保留原始换行。
export function resolveInboxSnippet(entry: InboxEntry): string {
  const collapsed = entry.summary?.replace(/\s*\r?\n\s*/g, ' ').trim()
  return collapsed || resolveInboxCategoryLabel(entry)
}

// 审核卡片提供状态与说明时省略重复节点，缺失的说明沿用适配后的通知内容。
export function buildInboxOrbitView(entry: InboxEntry, review?: {reason?: string}): InboxOrbitView {
  const leadText = entry.summary
  const detail = entry.detail
  const templateCode = entry.templateCode ?? ''
  const isForumReview = isForumPublicationReview(entry)
  const isMarketReview = isMarketReviewNotification(entry)
  const isSponsorWelcome = isSponsorWelcomeEntry(entry)
  const isSponsorToken = isSponsorTokenEntry(entry)
  const isReviewTemplate = isForumReview || isMarketReview || REVIEW_TEMPLATES.has(templateCode) || entry.bizType === 'profile.avatar'
  const isFeedback = entry.bizType === 'feedback' || templateCode.startsWith('box_feedback_')
  const interaction = isFeedback ? feedbackActions[detail?.action ?? ''] : undefined
  const isReportTemplate = templateCode === 'box_forum_report_handled' || entry.bizType === 'forum.report'

  let target: InboxTargetMeta | null = null
  const skipGiftTarget = hasOpsGiftCard(entry)
  if (detail?.targetTitle?.trim() && !skipGiftTarget) {
    let label = '关联内容'
    if (isSponsorWelcome) label = '解锁档位'
    else if (isSponsorToken) label = detail?.action === 'revoke' ? '回收额度' : '获赠额度'
    else if (isOpsGiftEntry(entry)) label = detail?.action === 'revoke' ? '关联密钥' : '附赠额度'
    else if (isFeedback) label = '关联反馈'
    else if (templateCode === 'box_forum_title_changed' || entry.bizType === 'forum.title') label = '头衔名称'
    else if (templateCode === 'box_forum_post_featured' || templateCode === 'box_forum_content_moderated') label = '关联帖子'
    target = {label, value: detail.targetTitle.trim()}
  }

  let reason: InboxReasonMeta | null = null
  const reasonText = detail?.reason?.trim()
  if (reasonText && !review?.reason?.trim() && !(templateCode === 'box_feedback_review' && detail?.action === 'approve')) {
    reason = {
      label: isReviewTemplate ? '审核说明' : isReportTemplate ? '处理说明' : '原因说明',
      value: reasonText,
    }
  }

  let actor: InboxActorStamp | null = null
  if (detail?.actorName?.trim()) {
    const roleCaption = interaction?.actor ?? (isReviewTemplate ? '审核签署' : isReportTemplate ? '经办处理' : '执行操作')
    actor = {
      name: detail.actorName.trim(),
      avatarSource: detail.actorAvatar?.trim() ?? '',
      title: detail.actorTitle?.name?.trim() ? detail.actorTitle : null,
      roleCaption,
    }
  }

  let badge: InboxStatusBadge | null = null
  if (detail?.permanent) {
    badge = {label: '永久生效', emphasis: 'danger'}
  } else if (detail?.expiresAt?.trim()) {
    const raw = detail.expiresAt.trim()
    const compact = formatInboxCompactTime(raw)
    badge = {
      label: compact ? `至 ${compact}` : raw,
      title: formatInboxFullTime(raw) || undefined,
      emphasis: 'tabular',
    }
  } else if (interaction) {
    badge = {label: interaction.label, emphasis: 'accent'}
  } else if (isSponsorToken) {
    badge = detail?.action === 'revoke'
      ? {label: '已回收', emphasis: 'danger'}
      : {label: '已到账', emphasis: 'accent'}
  } else if (!skipGiftTarget && (!review || detail?.action === 'revise') && detail?.action?.trim() && ACTION_BADGE_LABELS[detail.action.trim()]) {
    badge = {
      label: ACTION_BADGE_LABELS[detail.action.trim()],
      emphasis: 'accent',
    }
  }

  const feedback = readAuthorReviewFeedback(detail?.action === 'approve' ? undefined : detail)
  return {
    leadText,
    rejectKind: feedback.rejectKind ?? (detail?.action === 'revise' ? 'quality' : undefined),
    suggestions: feedback.suggestions ?? [],
    issueTags: feedback.issueTags ?? [],
    target,
    reason,
    actor,
    badge,
    hasSignoffNode: Boolean(actor || badge),
  }
}

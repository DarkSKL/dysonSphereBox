import type {EncyclopediaKind} from './encyclopedia'
import type {AuthorReviewFeedback, DEFAULT_FORUM_PRECHECK} from '../utils/moderation-feedback'
import type {
  AuthorGovernanceTarget, CoCreatorDirection, CoCreatorPrivilege, CoCreatorProfile, GovernanceCapabilities, MuteStatus,
} from './cocreator'

// =============== 社区论坛类型定义 ===============
// 说明：集中声明论坛分类、帖子、作者档案、我的帖子、配额概览、回复、资源块、草稿绑定、本地草稿与举报参数，严格对齐服务端 forum-api.md 与 Wails 绑定。
// 边界：服务端返回的动态分类与资源状态不做硬编码假设。

export type ForumBodyFormat = 'plain' | 'markdown'

export type ForumMySection = 'posts' | 'favorites'

export type ForumPostSort = 'latest' | 'hot' | 'likes' | 'favorites' | 'views' | 'replies'

export type ForumAuthorSort = 'latest' | 'likes' | 'replies' | 'views'

export type ForumPostStatus = 'published' | 'pending' | 'rejected' | 'withdrawn' | 'hidden'

export type ForumMyPostFilterStatus = 'all' | ForumPostStatus

export type ForumCoverAction = 'keep' | 'replace' | 'remove'

export type ForumCoverTheme = 'light' | 'dark'
export type ForumCoverMode = 'manual-upload' | 'manual-preset' | 'auto-first-image' | 'auto-blueprint' | 'auto-preset'

export interface ForumCoverPresetItem {
  id: string
  group: string
  groupName: string
  name: string
  lightUrl: string
  darkUrl: string
}

/** 编辑器展示与实际提交分开，自动选中的预设只用于预览。 */
export interface ForumResolvedCoverState {
  mode: ForumCoverMode
  previewUrl: string
  presetId: string
  theme: ForumCoverTheme
  generating: boolean
  bytes: number
  coverAction: ForumCoverAction
  coverJpeg?: string
  coverPreset?: string
}

export type ForumPostResourceKind = 'blueprint' | 'save' | 'mod' | 'video'

export type ForumResourceType = 'blueprint' | 'save' | 'mod' | 'image' | 'video'

export type ForumResourceSource = 'upload' | 'inline' | 'thunderstore'

export type ForumBlockState = 'visible' | 'closed' | 'takenDown' | 'unavailable'

export type ForumReportTargetType = 'post' | 'reply' | 'resource'

export type ForumTitleCategory = 'level' | 'achievement' | 'sponsor' | 'official' | 'custom'

export type ForumTitleStyle = 'basic' | 'advanced' | 'rare' | 'sponsor' | 'official'

export type ForumTitleIcon = '' | 'none' | 'star' | 'shield' | 'crown' | 'spark' | 'orbit'

export type ForumTitleOrnamentPosition = '' | 'top-left' | 'top-right' | 'left' | 'right'

export type ForumTitleEquipMode = 'auto' | 'manual'

export interface ForumPostLimits {
  maxEmbeds: number
  maxSurveys: number
  maxCodexRefs: number
  unlimitedResources: boolean
  maxThunderstoreMods: number
  titleMaxChars: number
  bodyMaxChars: number
  maxImages: number
  maxEmojis: number
  maxMentions: number
  maxStyles: number
}

export interface ForumReplyLimits {
  maxCodexRefs: number
  unlimitedResources: boolean
  bodyMaxChars: number
  maxImages: number
  maxEmojis: number
  maxMentions: number
}

export interface ForumFileLimits {
  unlimitedSingleFileSize: boolean
  inlineBlueprintCountsQuota: boolean
  maxImageBytes: number
  maxVideoBytes: number
  maxBlueprintBytes: number
  maxModBytes: number
  maxSaveBytes: number
  maxCoverBytes: number
  maxAuthorBannerBytes: number
  quotaBytes: number
}

export interface ForumLimits {
  precheck?: Partial<typeof DEFAULT_FORUM_PRECHECK>
  quota?: ForumMyQuota
  post: ForumPostLimits
  reply: ForumReplyLimits
  files: ForumFileLimits
  coCreatorPrivileges?: CoCreatorPrivilege[]
  governanceCapabilities?: GovernanceCapabilities
  muteStatus?: MuteStatus
}

export interface ForumTitleBadge {
  code: string
  name: string
  category: ForumTitleCategory | string
  style: ForumTitleStyle | string
  icon?: ForumTitleIcon | string
  description?: string
  grantedAt?: string
  coverImage?: string
  ornamentImage?: string
  ornamentPosition?: ForumTitleOrnamentPosition | string
}

export interface ForumAuthorLevelSummary {
  level: number
  exp: number
  currentLevelExp: number
  nextLevelExp: number
  titleCode: string
  titleName: string
  isMax: boolean
}

export interface ForumAuthorTitleItem {
  code: string
  name: string
  category: ForumTitleCategory | string
  style: ForumTitleStyle | string
  icon?: ForumTitleIcon | string
  description: string
  grantedAt: string
  coverImage?: string
  ornamentImage?: string
  ornamentPosition?: ForumTitleOrnamentPosition | string
}

export interface ForumExpRuleItem {
  key: string
  label: string
  exp: number
  note: string
}

export interface ForumMyTitleItem {
  code: string
  name: string
  category: ForumTitleCategory | string
  style: ForumTitleStyle | string
  icon?: ForumTitleIcon | string
  description: string
  unlocked: boolean
  equipped: boolean
  grantedAt?: string
  coverImage?: string
  ornamentImage?: string
  ornamentPosition?: ForumTitleOrnamentPosition | string
  progressCurrent: number
  progressTarget: number
  progressUnit?: string
  sort: number
}

export interface ForumMyTitleCenter {
  equipMode: ForumTitleEquipMode | string
  equippedTitleCode: string
  equippedTitle?: ForumTitleBadge | null
  level: ForumAuthorLevelSummary
  expRules: ForumExpRuleItem[]
  items: ForumMyTitleItem[]
}

export interface ForumTitleStylesheet {
  version: string
  css: string
}

export interface ForumCategory {
  id: number
  code: string
  name: string
  sort: number
  enabled: boolean
}

export interface ForumPublicationReview extends AuthorReviewFeedback {
  id: number
  status: string
  postId: number
  targetType: string
  targetId: number
  reason?: string
}

export interface ForumPostSummary {
  viewCount: number
  likeCount: number
  favoriteCount: number
  liked: boolean
  favorited: boolean
  coverResourceId?: number
  coverPreset?: string
  coverSource?: string
  coverMode?: string
  id: number
  category: ForumCategory
  title: string
  isFeatured?: boolean
  featuredAt?: string
  authorId: number
  authorName: string
  authorAvatar?: string
  authorTitle?: ForumTitleBadge | null
  excerpt?: string
  createdAt: string
  replyCount: number
  resourceTypes?: ForumPostResourceKind[]
}

export interface ForumBodyBlock {
  type: 'markdown' | 'resource' | 'embed' | 'survey' | string
  text?: string
  resourceId?: number
  embedId?: number
  surveyId?: number
  state?: ForumBlockState | string
}

export interface ForumResource {
  id: number
  type: ForumResourceType | string
  source: ForumResourceSource | string
  name: string
  blueprintCode?: string
  size?: number
  sha256?: string
  namespace?: string
  packageName?: string
  version?: string
  url?: string
  contentType?: string
}

export interface ForumMentionUser {
  userId: number
  nickName: string
  avatar?: string
  equippedTitle?: ForumTitleBadge | null
}

export interface ForumMentionCandidate {
  userId: number
  nickName: string
  avatar?: string
  equippedTitle?: ForumTitleBadge | null
  isPostAuthor: boolean
  isParticipant: boolean
}

export interface ForumMentionSearchPage {
  page: number
  pageSize: number
  total: number
  hasMore: boolean
  list: ForumMentionCandidate[]
}

export interface ForumReplyLocation {
  postId: number
  replyId: number
  rootReplyId: number
  page: number
  childPage: number
}

export interface ForumDeleteReplyResult {
  id: number
  postId: number
  rootReplyId: number
}

export interface ForumPostDetail extends ForumPostSummary {
  embeds?: ForumPostEmbed[]
  surveys?: ForumPostSurvey[]
  body: string
  bodyFormat: ForumBodyFormat | string
  bodyBlocks?: ForumBodyBlock[]
  resources: ForumResource[]
  mentions?: ForumMentionUser[]
}

export interface ForumReply {
  likeCount: number
  liked: boolean
  id: number
  postId: number
  rootReplyId?: number
  replyToReplyId?: number
  authorId: number
  authorName: string
  authorAvatar?: string
  authorTitle?: ForumTitleBadge | null
  createdAt: string
  body: string
  bodyFormat: ForumBodyFormat | string
  bodyBlocks?: ForumBodyBlock[]
  resources: ForumResource[]
  mentions?: ForumMentionUser[]
  subReplyCount?: number
  subReplies?: ForumReply[]
  review?: ForumPublicationReview
}

export interface ForumAuthorStats {
  likeCount: number
  postCount: number
  replyCount: number
  resourceCount: number
}

// =============== 共创计划及作者主页 ===============
export interface AuthorCoCreator {
  active: boolean
  directions: CoCreatorDirection[]
  grantedAt: string
  profile: CoCreatorProfile | null
  pinnedPosts: ForumPostSummary[]
}

export interface ForumAuthorProfile {
  authorId: number
  nickName: string
  avatar: string
  banner?: string
  joinedAt: string
  stats: ForumAuthorStats
  equippedTitle?: ForumTitleBadge | null
  level?: ForumAuthorLevelSummary | null
  titles?: ForumAuthorTitleItem[]
  coCreator?: AuthorCoCreator
  governanceTarget?: AuthorGovernanceTarget
}

export interface ForumMyPostSummary extends ForumPostSummary {
  status: ForumPostStatus | string
  review?: ForumPublicationReview
  reviewReason?: string
  moderationReason?: string
  storageBytes: number
  updatedAt: string
  canEdit: boolean
  canWithdraw?: boolean
  canRestore?: boolean
  canDelete: boolean
}

export interface ForumMyPostDetail extends ForumMyPostSummary {
  embeds?: ForumPostEmbed[]
  surveys?: ForumPostSurvey[]
  body: string
  bodyFormat: ForumBodyFormat | string
  bodyBlocks?: ForumBodyBlock[]
  resources: ForumResource[]
  mentions?: ForumMentionUser[]
}

export interface ForumMyQuota {
  usedBytes: number
  limitBytes: number
}

export interface ForumMyPostCounts {
  all: number
  published: number
  pending: number
  rejected: number
  withdrawn?: number
  hidden: number
}

export interface ForumMyOverview {
  favoriteCount: number
  quota: ForumMyQuota
  postCounts: ForumMyPostCounts
}

export interface ForumPublishPostResult {
  id: number
  review?: ForumPublicationReview
}

export interface ForumUpdatePostResult {
  id: number
  status: ForumPostStatus | string
  review?: ForumPublicationReview
}

/** 已验证会话反查到的公开帖子位置，短码大小写保持不变。 */
export interface ForumShareResolveResult {
  readonly shareCode: string
  readonly postId: number
  readonly authorUsername: string
}

/** 服务端签发的规范短链及可直接复制的分享文案。 */
export interface ForumPostShareResult extends ForumShareResolveResult {
  readonly sharePath: string
  readonly shareUrl: string
  readonly title: string
  readonly categoryName: string
  readonly copyText: string
}

export interface ForumPage<T> {
  page: number
  pageSize: number
  total: number
  list: T[]
}

export interface ForumSelectedLocalFile {
  path: string
  name: string
  size: number
  ext: string
  contentType: string
  previewUrl?: string
  previewToken?: string
}

export interface ForumBlueprintDraft {
  mode: 'file' | 'inline'
  name: string
  file?: ForumSelectedLocalFile
  blueprintCode?: string
}

export interface ForumModDraft {
  mode: 'file' | 'thunderstore'
  label: string
  file?: ForumSelectedLocalFile
  namespace?: string
  packageName?: string
  version?: string
  url?: string
}

export interface ForumTakenDownBinding {
  resourceId: number
  state: ForumBlockState
}

export interface ForumQuotaPreflight extends ForumMyQuota {
  pendingBytes: number
  removedBytes: number
  projectedBytes: number
  exceeded: boolean
  remainingBytes: number
}

export interface ForumDraftBindings {
  /** 本地绑定以正文中的原始槽位为键，兼容历史无编号草稿。 */
  images: Record<string, ForumSelectedLocalFile>
  videos: Record<string, ForumSelectedLocalFile>
  blueprints: Record<string, ForumBlueprintDraft>
  mods: Record<string, ForumModDraft>
  saves: Record<string, ForumSelectedLocalFile>
  /** 新配置按本地槽位索引。修改网页时创建新槽位。 */
  embeds: Record<string, ForumEmbedDraft>
  surveys: Record<string, ForumSurveyDraft>
  /** 已发布块以数字 ID 保留，已有答案随收集表保留。 */
  remoteEmbeds: Record<string, ForumPostEmbed>
  remoteSurveys: Record<string, ForumPostSurvey>
  /** 记录版务下架且仍可保留的旧块 ID，编辑态不给这些块补全私有数据。 */
  takenDownRichBlocks?: ForumBodyBlock[]
  surveyUpdates: ForumUpdateSurveyInput[]
  /** 原封面只用于替换或移除时扣减配额，不能作为正文资源。 */
  originalCover?: ForumResource
  /** 编辑已有帖子时，key 为服务端数字资源 ID 字符串（如 "412"），保留即免重传 */
  remote?: Record<string, ForumResource>
  /** 编辑已有帖子时，已被版务下架/不可用的历史资源块占位，提交前需从正文移除 */
  takenDown?: Record<string, ForumTakenDownBinding>
}

export interface ForumLocalDraftSummary {
  id: number
  categoryId: number
  title: string
  excerpt: string
  hasCover: boolean
  resourceSummary: string
  updatedAt: string
}

export interface ForumLocalDraftDetail {
  coverPreset?: string
  autoBlueprintCoverTheme?: ForumCoverTheme
  id: number
  categoryId: number
  title: string
  body: string
  coverJpeg?: string
  bindingsJson: string
  missingFiles: string[]
  updatedAt: string
}

/** 从论坛模组卡跳转到模组市场时的定位目标 */
export interface PendingForumModTarget {
  namespace: string
  packageName: string
  version?: string
  url?: string
}

export interface ForumReportTarget {
  targetType: ForumReportTargetType
  targetId: number
  title: string
}

/** 收藏记录可保留已删除或下架的帖子占位。 */
export interface ForumFavoritePostItem {
  postId: number
  favoritedAt: string
  available: boolean
  unavailableReason: '' | 'deleted' | 'unavailable'
  post?: ForumPostSummary
}

export type ForumFavoritePostPage = ForumPage<ForumFavoritePostItem>


export interface ForumPostLikeResult {
  postId: number
  liked: boolean
  likeCount: number
}

export interface ForumPostFavoriteResult {
  postId: number
  favorited: boolean
  favoriteCount: number
}

export interface ForumReplyLikeResult extends ForumPostLikeResult {
  replyId: number
}

// =============== 论坛富交互协议 ===============
// 网页和收集表属于主帖正文块，图鉴引用属于主帖及回复的行内标记。
export type ForumCodexKind = EncyclopediaKind | 'achievement'
export type ForumCodexMode = 'badge' | 'icon'
export interface ForumCodexRef {
  kind: ForumCodexKind
  id: string
  mode: ForumCodexMode
  label: string
}

export interface ForumEmbedDraft {
  url: string
  title: string
  widthMode: 'full' | 'compact' | 'ratio16x9'
  height: number
}

export interface ForumPublishEmbedInput extends ForumEmbedDraft {
  slot: string
}

export interface ForumPostEmbed extends ForumEmbedDraft {
  id: number
  state: 'visible' | 'takenDown'
}

export type ForumSurveyChart = 'pie' | 'line' | 'bar'
export type ForumSurveyState = 'visible' | 'closed'
export interface ForumSurveyOption {
  key: string
  label: string
}

export interface ForumSurveyDraft {
  title: string
  description: string
  questionType: 'single' | 'multi' | 'numeric'
  maxChoices: number
  defaultChart: ForumSurveyChart
  options: ForumSurveyOption[]
  allowChange: boolean
  resultVisibility: 'always' | 'afterSubmit'
  deadline?: string | null
}

export interface ForumPublishSurveyInput extends ForumSurveyDraft {
  slot: string
}

export interface ForumUpdateSurveyInput extends Partial<ForumSurveyDraft> {
  id: number
  state?: ForumSurveyState
}

export interface ForumSurveyStats {
  totalResponses: number
  totalSelections: number
  optionCounts: {key: string; label: string; count: number; percent: number}[]
  dailySeries: {date: string; count: number; optionCounts: Record<string, number>}[]
}

export interface ForumPostSurvey extends ForumSurveyDraft {
  id: number
  state: ForumSurveyState | 'takenDown'
  isExpired: boolean
  responseCount: number
  hasSubmitted: boolean
  myChoices: string[]
  canSubmit: boolean
  canViewResults: boolean
  stats: ForumSurveyStats | null
}

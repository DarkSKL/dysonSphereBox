import type {AuthorReviewFeedback, DEFAULT_FEEDBACK_PRECHECK} from '../utils/moderation-feedback'

export interface FeedbackLimits {
  precheck?: Partial<typeof DEFAULT_FEEDBACK_PRECHECK>
}

import {FORUM_EMOJI_KEY_PATTERN, FORUM_EMOJI_UNKNOWN_FALLBACK} from '../utils/forum-emojis'

/** 星图、详情与我的星星共享的业务字段。标识与版本全程保留字符串。 */
export type StarProgress = 'feedback' | 'accepted' | 'implemented'
export type ReviewState = 'pending' | 'manual' | 'approved' | 'rejected'
export type EntryKind = 'star' | 'comment' | 'supplement' | 'official'

export interface Bounds {
  minX: number
  minY: number
  maxX: number
  maxY: number
}

export interface Coordinates {
  x: number
  y: number
}

/** 星图世界坐标。z 为沿盘面法向的高度，缺省时按 0 投影。 */
export interface GalaxyPosition extends Coordinates {
  z?: number
}

export interface StarPoint extends GalaxyPosition {
  starId: string
  previewVersion?: string
  progress: StarProgress
  brightness: number
  count?: number
}

/** 可见星的首行与服务端署名。旧响应省略署名。 */
export interface StarPreview {
  starId: string
  preview: string
  displayName?: string
}

/** 当前账号可见的反馈星；作者待审的星同时携带审核状态。 */
export interface DisplayStar extends StarPoint {
  privateLabel?: string
}

export interface MapSnapshot {
  version: string
  bounds: Bounds
  unchanged: boolean
  points?: StarPoint[] | null
}

export interface Page<T> {
  page: number
  pageSize: number
  total: number
  list?: T[] | null
}

export interface PageRequest {
  page?: number
  pageSize?: number
}

// =============== 附件与回复关系 ===============
// 本机图片的预览令牌随编辑器释放。远端附件只通过鉴权代理读取。
export interface ImageAttachment {
  id: string
  contentType: string
  width: number
  height: number
  size: number
}

export interface SelectedImage {
  path: string
  name: string
  size: number
  ext: string
  contentType: string
  previewUrl: string
  previewToken: string
}

export interface DroppedImageInput {
  name: string
  contentBase64: string
}

export type DraftFeedbackImage =
  | ({kind: 'existing'; previewUrl: string} & ImageAttachment)
  | ({kind: 'local'} & SelectedImage)

export interface ReplyTarget {
  id: string
  kind: Exclude<EntryKind, 'star'>
  displayName: string
  preview: string
  unavailable: boolean
}

export interface Entry extends AuthorReviewFeedback {
  id: string
  kind: EntryKind
  body: string
  displayName: string
  avatar?: string
  isAuthor?: boolean
  replyTo?: ReplyTarget | null
  images?: ImageAttachment[] | null
  headerImg?: string
  createdAt: string
  reviewState: ReviewState
  bodyVersion: string
  reviewVersion: string
  reviewReason?: string
}

export interface StarDetail extends AuthorReviewFeedback, GalaxyPosition {
  starId: string
  original: Entry
  progress: StarProgress
  releaseVersion?: string
  likeCount: number
  liked: boolean
  owned: boolean
  canEdit: boolean
  withdrawn: boolean
  reviewReason?: string
  replies: Page<Entry>
  officialReplies?: Entry[] | null
  supplements?: Entry[] | null
}

export interface MyStar extends AuthorReviewFeedback, GalaxyPosition, StarPreview {
  reviewState: ReviewState
  bodyVersion: string
  reviewReason?: string
  progress: StarProgress
  withdrawn: boolean
  newComment: boolean
  createdAt: string
}

export interface StarWrite extends AuthorReviewFeedback, GalaxyPosition {
  starId: string
  reviewState: ReviewState
  bodyVersion: string
  withdrawn: boolean
}

export const progressLabels: Record<StarProgress, string> = {
  feedback: '玩家反馈',
  accepted: '已采纳',
  implemented: '已实现',
}

export const reviewLabels: Record<ReviewState, string> = {
  pending: '审核中',
  manual: '待人工复核',
  approved: '已通过',
  rejected: '未通过',
}

// =============== 反馈摘要和媒体地址 ===============
// 使用论坛键语法，尚未安装的合法表情仍计入配额，摘要先替换再按码点截断。
const feedbackEmojiPattern = new RegExp('\\[\\[emoji:' + FORUM_EMOJI_KEY_PATTERN.source.slice(1, -1) + '\\]\\]', 'g')

export function countFeedbackEmojis(text: string): number {
  return text.match(feedbackEmojiPattern)?.length ?? 0
}

export function feedbackPreview(text: string, limit = 60): string {
  const plain = text.replace(feedbackEmojiPattern, FORUM_EMOJI_UNKNOWN_FALLBACK).trim()
  return [...plain].slice(0, limit).join('')
}

export function feedbackImageUrl(imageId: string, generation: string | number): string {
  if (!/^[1-9]\d*$/.test(imageId) || !/^\d+$/.test(String(generation))) return ''
  return `/__dsbox/feedback/media/${imageId}?g=${generation}`
}

export function formatFeedbackTime(value: string): string {
  return value ? new Date(value).toLocaleString('zh-CN', {dateStyle: 'medium', timeStyle: 'short'}) : ''
}

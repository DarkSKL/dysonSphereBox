import type {community} from '../../wailsjs/go/models'
import type {ForumTitleBadge} from './forum'
import type {ResourceType} from './market'
import type {AuthorReviewFeedback} from '../utils/moderation-feedback'

// 创作台聚合契约与视图类型，作品逐日指标沿用服务端日期和计数。
export type StudioAnalyticsRange = '6m' | '30d'
export type StudioWorkKind = 'post' | ResourceType
export type StudioKindFilter = 'all' | StudioWorkKind

export interface StudioWorksQuery {
  readonly page: number
  readonly pageSize: number
  readonly kind: StudioKindFilter
  readonly keyword: string
}

export interface StudioOverviewQuery extends StudioWorksQuery {
  readonly includeOverview: boolean
}

type BridgeData<T, K extends keyof T = never> = Readonly<Omit<T, K | 'convertValues'>>

export type StudioWorkDailyPoint = BridgeData<community.StudioWorkDailyPoint>
export type StudioTimelinePoint = BridgeData<community.StudioTimelinePoint>
export type StudioStorageConsumer = BridgeData<community.StudioStorageConsumer>

export interface StudioWorkItem extends BridgeData<community.StudioWorkItem, 'kind' | 'resourceType' | 'statusKey' | 'daily7d' | keyof AuthorReviewFeedback>, AuthorReviewFeedback {
  readonly kind: 'post' | 'resource'
  readonly resourceType?: ResourceType
  readonly statusKey: 'published' | 'pending' | 'rejected' | 'archived'
  // archived 同时包含作者下架和版务处置，菜单资格以服务端返回的能力字段为准。
  readonly rawStatus: string
  readonly canWithdraw: boolean
  readonly canRestore: boolean
  readonly canDelete: boolean
  readonly daily7d: readonly StudioWorkDailyPoint[]
  // 过渡字段供现有作品行使用，七日曲线由 daily7d 驱动。
  readonly impactScore: number
}

export type StudioRejectedItem = BridgeData<community.StudioRejectedItem, 'kind' | keyof AuthorReviewFeedback> & AuthorReviewFeedback & {readonly kind: StudioWorkItem['kind']}
export type StudioTypeBreakdown = BridgeData<community.StudioTypeMetric, 'key'> & {readonly key: StudioWorkKind}
export type StudioTypeMetric = StudioTypeBreakdown & {readonly engagement: number}

export type StudioLevelDetail = BridgeData<community.StudioLevelProgress, 'equippedTitle'> & {
  readonly equippedTitle: ForumTitleBadge | null
}
export type StudioLevelProgress = StudioLevelDetail & {readonly percent: number}

export type StudioOverviewDetail = BridgeData<community.StudioOverviewDetail, 'levelProgress' | 'typeBreakdown' | 'rejectedQueue'> & {
  readonly levelProgress: StudioLevelDetail
  readonly typeBreakdown: readonly StudioTypeBreakdown[]
  readonly rejectedQueue: readonly StudioRejectedItem[]
}

export type StudioWorksView = BridgeData<community.StudioWorksPage, 'list'> & {
  readonly dates7d: readonly string[]
  readonly list: readonly StudioWorkItem[]
}

export interface StudioOverviewResult {
  readonly overview?: StudioOverviewDetail
  readonly works: StudioWorksView
}

export interface StudioAuditSegment {
  readonly key: 'published' | 'pending' | 'rejected' | 'archived'
  readonly label: string
  readonly count: number
  readonly share: number
}

export interface StudioQuotaRow {
  readonly key: 'market' | 'forum'
  readonly label: string
  readonly usedBytes: number
  readonly limitBytes: number
  readonly percent: number
  readonly tone: '' | 'is-high' | 'is-full'
}

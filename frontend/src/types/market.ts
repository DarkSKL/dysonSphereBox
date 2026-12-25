import type {environment, market, modDependence} from '../../wailsjs/go/models'

// =============== 资源市场契约 ===============
// 说明：复用生成的字段，收窄协议枚举并保留空审核对象。Wails 实际交付普通 JSON。
type DTO<T> = Omit<T, 'convertValues'>
export type ResourceType = 'mod' | 'blueprint' | 'save' | 'mecha' | 'shell'
export type ResourceMarketMode = 'all' | 'resource' | 'community' | 'creator'
export type AllResourceFilter = ResourceType | ''
export type ResourceFilter = Exclude<ResourceType, 'mod'> | ''
export type ResourceSource = 'inline' | 'upload'
export type ResourceState = 'pending' | 'manual' | 'visible' | 'rejected' | 'withdrawn' | 'takenDown'
export type ReviewState = 'pending' | 'manual' | 'visible' | 'rejected' | 'hidden'
export type MarketModerationReviewTarget = 'review' | 'reply'
export type MarketHideReviewResult = DTO<market.ModerateHideReviewResult> & {
  target: MarketModerationReviewTarget
  state: 'hidden'
}
export type ResourceSort = 'latest' | 'downloads' | 'likes' | 'rating'
export type ModSort = Exclude<ResourceSort, 'rating'>
export type ReviewSort = 'latest' | 'ratingDesc' | 'ratingAsc'
export type MarketTab = 'thunderstore' | 'community'
export type MarketCategory = DTO<market.CategoryDTO>
export type MarketPrecheck = DTO<market.MarketPrecheck>
export type MarketLimits = DTO<market.LimitsDTO>
export type MarketMediaDTO = DTO<market.MediaDTO>
export interface MarketExistingImage {
  kind: 'existing'
  mediaId: number
  name: string
  byteSize: number
  contentType: string
}
export interface MarketLocalImage {
  kind: 'local'
  slot: string
  filePath: string
  previewUrl: string
  previewToken: string
  name: string
  size: number
}
export type MarketDraftImage = MarketExistingImage | MarketLocalImage
export type MarketReviewImageDraft = MarketExistingImage | Omit<MarketLocalImage, 'slot'>
export type MarketReviewSubmitInput = DTO<market.ReviewSubmitInput>
export interface MarketDraftSummary {
  title: string
  resourceType: ResourceType
  savedAt: string
  imageCount: number
  hasFile: boolean
  hasCover: boolean
}
export interface MarketAttachmentHints {
  fileName: string
  coverName: string
  images: Array<{slot: string, name: string}>
}
export type ModPack = modDependence.RemoteModPackageDTO
export type ModMetaItem = DTO<market.ModMetaItemDTO>
export type ResourceQuery = DTO<market.ResourceQuery> & {sort: ResourceSort}
export type ResourceSummary = DTO<market.ResourceSummaryDTO> & {
  coverPreset?: string
  resourceType: ResourceType
  source: ResourceSource
  state: ResourceState
  canWithdraw?: boolean
  canRestore?: boolean
  canDelete?: boolean
}
// 旧版聚合结果可能缺少作者下架计数。
export type MarketOverview = Omit<DTO<market.Overview>, 'withdrawnCount'> & {
  withdrawnCount?: number
}
export type ModPackageDTO = DTO<market.ModPackageDTO>
export type ResourceReviewDTO = Omit<DTO<market.ResourceReviewDTO>, 'state' | 'authorReplyState' | 'images'> & {
  images: MarketMediaDTO[]
  state?: ReviewState
  reviewReason?: string
  authorReplyState?: Exclude<ReviewState, 'hidden'> | ''
  authorReplyReviewReason?: string
}
export type MarketRevisionStatus = DTO<market.RevisionStatusDTO>
export type ResourceVersionDTO = DTO<market.ResourceVersionDTO>
export type ResourceDetail = ResourceSummary & Omit<DTO<market.ResourceDetailDTO>, 'myReview' | 'pendingRevision' | 'descriptionImages' | 'versions'> & {
  versions?: ResourceVersionDTO[]
  descriptionImages: MarketMediaDTO[]
  myReview?: ResourceReviewDTO | null
  pendingRevision?: MarketRevisionStatus | null
}
export type MarketShare = DTO<market.ShareResult>
export type MarketTarget = DTO<market.ShareTarget> & {resourceType: ResourceType}
export type LibraryCandidate = DTO<environment.LibraryCandidate>
export type MarketImport = DTO<market.ImportResult>
export type MarketLocalImportRecord = DTO<market.LocalImportRecord> & {resourceType: ResourceType}
export type MarketImportStatus = 'none' | 'imported' | 'updatable'
export interface MarketImportRecord {
  readonly status: Exclude<MarketImportStatus, 'none'>
  readonly versionNumber?: number
  readonly versionLabel?: string
  readonly importedAt?: string
  readonly targetPath?: string
}
export type PublishResult = DTO<market.PublishResult>
export type DeleteResourceResult = DTO<market.DeleteResourceResult>
export type PublishMeta = DTO<market.PublishMeta> & {
  coverPreset?: string
  resourceType: ResourceType
  source: ResourceSource
}
export interface MarketDraft {
  id: number
  /** 编辑器只保存一份预设标识，提交时由服务层合入发布与修订共用的 meta。 */
  coverPreset: string
  meta: Omit<PublishMeta, 'coverPreset'>
  file: LibraryCandidate | null
  cover: LibraryCandidate | null
  descriptionImages: MarketDraftImage[]
  /** 本机草稿只持久化附件提示，恢复时不信任过期路径和预览令牌。 */
  missingAttachments?: MarketAttachmentHints
}
export interface MarketPage<T> {
  list: T[]
  total: number
  page: number
  pageSize: number
}
export interface ReviewsQuery {
  id: number
  page: number
  pageSize: number
  sort: ReviewSort
}
export interface MyResourcesQuery {
  state: ResourceState | ''
  keyword?: string
  page: number
  pageSize: number
}

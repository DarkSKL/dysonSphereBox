import type {
  ForumCategory,
  ForumCoverAction,
  ForumCoverTheme,
  ForumDraftBindings,
  ForumMentionUser,
  ForumPostStatus,
  ForumResource,
} from './forum'

// =============== 发帖编辑器共享类型 ===============
// 说明：定义工作台、工具栏和发布检查器共用的编辑模式、附件摘要、可选分类与草稿结构。

export type DocEditorMode = 'wysiwyg' | 'source'
export type DocWidthMode = 'standard' | 'wide'
export type DocOutlineTab = 'outline' | 'attachments'
export type DocResourceKind = 'image' | 'video' | 'blueprint' | 'mod' | 'save' | 'unknown'

export interface ForumPostDraftModel {
  editingPostId: number
  editingStatus: '' | ForumPostStatus
  editingReviewReason: string
  editingOriginalCategory: ForumCategory | null
  editingOriginalCoverId: number
  editingOriginalCoverPreset: string
  coverPreset: string
  autoBlueprintCoverTheme: ForumCoverTheme
  coverAction: ForumCoverAction
  bodyFormat: 'markdown' | 'plain'
  plainKeepResources: ForumResource[]
  localDraftId: number
  categoryId: number | null
  title: string
  coverJpeg: string
  croppingCover: boolean
  body: string
  editingMentions?: ForumMentionUser[]
  bindings: ForumDraftBindings
  requestId: string
  submitting: boolean
  savingDraft: boolean
  loadingEditDetail: boolean
  editLoadError: string
  lastError: string
}

export interface DocAttachmentItem {
  slot: string
  kind: DocResourceKind
  label: string
  detail: string
  /** 来源标签（如 本地图片 / 内联编码 / 蓝图文件 / Thunderstore / ZIP 压缩包 / 已上传） */
  sourceLabel?: string
  /** 计入或展示的占用字节数（Thunderstore 引用为 0） */
  sizeBytes?: number
  /** 为 true 表示不占用账号存储空间（例如 Thunderstore 市场链接） */
  quotaFree?: boolean
  referenced: boolean
  isRemote: boolean
  isTakenDown?: boolean
  previewUrl?: string
}

export interface DocSelectableCategory {
  id: number
  name: string
  code?: string
  sort?: number
  disabledHint?: boolean
}

export interface DocPublishCheckItem {
  key: string
  label: string
  detail: string
  status: 'ok' | 'pending' | 'error'
}

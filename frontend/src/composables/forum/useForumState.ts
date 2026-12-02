import {useMessage} from 'naive-ui'
import {computed, onActivated, onBeforeUnmount, onDeactivated, onMounted, reactive, ref, watch} from 'vue'
import {useRouter} from 'vue-router'
import {accountSessionKey, accountUser, verifiedAccountSession} from '../../pages/services/account'
import {
  createForumRequestId,
  deleteForumLocalDraft,
  deleteForumMyBanner,
  deleteForumPost,
  equipForumMyTitle,
  fetchForumAuthorProfile,
  fetchForumBlueprintCode,
  fetchForumCategories,
  fetchForumMyOverview,
  fetchForumMyPostDetail,
  fetchForumMyPosts,
  fetchForumMyTitles,
  fetchForumPostDetail,
  fetchForumPosts,
  fetchForumReplies,
  ForumError,
  forumAuthorTarget,
  forumMutationRevision,
  forumReviewTarget,
  forumSelfStudioTarget,
  getForumLocalDraft,
  importForumBlueprint,
  importForumMod,
  importForumSave,
  listForumLocalDrafts,
  markForumDataMutated,
  publishForumPost,
  publishForumReply,
  releaseForumLocalPreviews,
  reportForumTarget,
  saveForumLocalDraft,
  setPendingForumModTarget,
  updateForumPost,
  uploadForumMyBanner,
  verifyForumResource,
} from '../../services/forum'
import type {
  ForumAuthorProfile,
  ForumCategory,
  ForumCoverAction,
  ForumDraftBindings,
  ForumLocalDraftSummary,
  ForumMyOverview,
  ForumMyPostDetail,
  ForumMyPostFilterStatus,
  ForumMyPostSummary,
  ForumMyTitleCenter,
  ForumPage,
  ForumPostDetail,
  ForumPostStatus,
  ForumPostSummary,
  ForumReply,
  ForumReportTarget,
  ForumResource,
  ForumSelectedLocalFile,
  ForumTitleBadge,
} from '../../types/forum'
import {
  buildThunderstorePackageUrl,
  extractReferencedResourceSlots,
  isNumericResourceSlot,
  isTakenDownSlot,
  summarizeDraftResources,
} from '../../utils/forum-markdown'
import {formatErrorMessage} from '../../utils/format'
import {useForumRecentPosts, type ForumRecentPostTab} from './useForumRecentPosts'
import {useForumTitleStylesheet} from './useForumTitleStylesheet'

// =============== 社区论坛页面状态组合 ===============
// 说明：集中维护论坛广场、帖子详情/回复、作者主页、我的帖子与草稿箱、发帖/编辑重提、举报和资源导入等完整状态流。
// 边界：所有远端请求与本地草稿读写均绑定当前已验证账号会话；账号切换或注销时自动清理全部状态并释放本地预览令牌。

export type ForumViewMode = 'list' | 'detail' | 'compose' | 'author'
export type ForumMySection = 'posts' | 'drafts'
export type ForumAuthorSort = 'latest' | 'replies'
export type ForumEntryMode = 'forum' | 'profile'

export interface ForumDetailPrivateMeta {
  status: ForumPostStatus
  reviewReason?: string
  moderationReason?: string
  canEdit: boolean
  canDelete: boolean
  storageBytes: number
}

export interface ForumDetailReviewWaiting {
  readonly postId: number
  readonly phase: 'polling' | 'timeout'
  readonly attempt: number
  readonly maxAttempts: number
  readonly postTitle: string
}

// 发帖后审核结果轮询节拍（毫秒）：第 1 次立即查询，随后按温和退避持续检测约 16.5 秒，兼顾快速机审与人工审核队列。
const POST_REVIEW_POLL_DELAYS_MS = [1500, 2000, 2000, 2500, 2500, 3000, 3000] as const
const POST_REVIEW_MAX_ATTEMPTS = POST_REVIEW_POLL_DELAYS_MS.length + 1

type NavHistoryEntry =
  | {mode: 'list'}
  | {mode: 'author'; authorId: number}
  | {mode: 'detail'; postId: number; isPrivate?: boolean}

function normalizePostStatus(raw?: string): ForumPostStatus {
  if (raw === 'published' || raw === 'pending' || raw === 'rejected' || raw === 'hidden') return raw
  return 'pending'
}

// 每个分类按「分类 ID + 仅看精华状态」分桶保留最近浏览页供切换时立即显示，避免全量与精华列表串页；数据新鲜度仍由 Go 请求层判断。
const retainedPagesPerCategory = 5
interface CategoryPostPages {
  lastPage: number
  pages: Map<number, ForumPage<ForumPostSummary>>
}

function buildCategoryPageCacheKey(categoryId: number, onlyFeatured: boolean): string {
  return `${categoryId}:${onlyFeatured ? 'featured' : 'all'}`
}

// 我的帖子按状态分桶保留最近浏览页供切回主页或切换状态时立即无感显示；数据新鲜度仍由 Go 请求层判断。
const retainedPagesPerMyStatus = 5
interface MyStatusPostPages {
  lastPage: number
  pages: Map<number, ForumPage<ForumMyPostSummary>>
}

function buildMyPostsQueryKey(status: ForumMyPostFilterStatus, keyword: string, page: number): string {
  return `${status}\n${keyword}\n${page}`
}

function createEmptyBindings(): ForumDraftBindings {
  return {
    images: {},
    video: null,
    blueprint: null,
    mod: null,
    save: null,
    remote: {},
    takenDown: {},
  }
}

function collectPreviewTokens(bindings: ForumDraftBindings): string[] {
  const tokens: string[] = []
  for (const file of Object.values(bindings.images)) {
    if (file?.previewToken) tokens.push(file.previewToken)
  }
  if (bindings.video?.previewToken) {
    tokens.push(bindings.video.previewToken)
  }
  return tokens
}

function clearBindings(bindings: ForumDraftBindings): void {
  const tokens = collectPreviewTokens(bindings)
  for (const key of Object.keys(bindings.images)) {
    delete bindings.images[key]
  }
  bindings.video = null
  bindings.blueprint = null
  bindings.mod = null
  bindings.save = null
  bindings.remote = {}
  bindings.takenDown = {}
  if (tokens.length) {
    void releaseForumLocalPreviews(tokens)
  }
}

// 序列化本地草稿绑定，仅保留持久路径与元信息，不保存会失效的预览令牌。
function serializeLocalBindings(bindings: ForumDraftBindings): string {
  const stripFile = (file?: ForumSelectedLocalFile | null) => (
    file ? {path: file.path, name: file.name, size: file.size, ext: file.ext, contentType: file.contentType} : null
  )
  const images: Record<string, {path: string; name: string; size: number; ext: string; contentType: string}> = {}
  for (const [slot, file] of Object.entries(bindings.images)) {
    if (file?.path) {
      images[slot] = {path: file.path, name: file.name, size: file.size, ext: file.ext, contentType: file.contentType}
    }
  }
  return JSON.stringify({
    images,
    video: stripFile(bindings.video),
    blueprint: bindings.blueprint
      ? {
          mode: bindings.blueprint.mode,
          name: bindings.blueprint.name,
          blueprintCode: bindings.blueprint.blueprintCode || undefined,
          file: stripFile(bindings.blueprint.file),
        }
      : null,
    mod: bindings.mod
      ? {
          mode: bindings.mod.mode,
          label: bindings.mod.label,
          namespace: bindings.mod.namespace || undefined,
          packageName: bindings.mod.packageName || undefined,
          version: bindings.mod.version || undefined,
          url: bindings.mod.url || undefined,
          file: stripFile(bindings.mod.file),
        }
      : null,
    save: stripFile(bindings.save),
  })
}

function buildPostDraftSignature(params: {
  editingPostId: number
  coverAction: ForumCoverAction
  coverJpeg: string
  categoryId: number | null
  title: string
  body: string
  bodyFormat: 'markdown' | 'plain'
  plainKeepIds: number[]
  bindings: ForumDraftBindings
}): string {
  return JSON.stringify({
    editingPostId: params.editingPostId,
    coverAction: params.coverAction,
    categoryId: params.categoryId,
    coverJpeg: params.coverJpeg,
    title: params.title.trim(),
    body: params.body,
    bodyFormat: params.bodyFormat,
    plainKeepIds: params.plainKeepIds,
    images: Object.keys(params.bindings.images).sort().map((slot) => [slot, params.bindings.images[slot]?.path]),
    video: params.bindings.video?.path ?? '',
    blueprint: params.bindings.blueprint
      ? [params.bindings.blueprint.mode, params.bindings.blueprint.name, params.bindings.blueprint.file?.path ?? '', params.bindings.blueprint.blueprintCode ?? '']
      : null,
    mod: params.bindings.mod
      ? [params.bindings.mod.mode, params.bindings.mod.file?.path ?? '', params.bindings.mod.namespace ?? '', params.bindings.mod.packageName ?? '', params.bindings.mod.version ?? '', params.bindings.mod.url ?? '']
      : null,
    save: params.bindings.save?.path ?? '',
  })
}

function buildReplyDraftSignature(postId: number, body: string, bindings: ForumDraftBindings): string {
  return JSON.stringify({
    postId,
    body,
    images: Object.keys(bindings.images).sort().map((slot) => [slot, bindings.images[slot]?.path]),
  })
}

export function useForumState(entry: ForumEntryMode = 'forum') {
  const router = useRouter()
  const message = useMessage()
  const {
    recentPosts,
    recordRecentPost,
    removeRecentPost,
    closeOtherRecentPosts,
  } = useForumRecentPosts()
  const {syncForumTitleStylesheet} = useForumTitleStylesheet()

  const viewMode = ref<ForumViewMode>(entry === 'profile' ? 'author' : 'list')
  const navStack = ref<NavHistoryEntry[]>([])
  const isAuthenticated = computed(() => Boolean(verifiedAccountSession.value && accountSessionKey.value))
  const currentUserId = computed(() => accountUser.value?.ID ?? 0)

  // =============== 分类与广场列表状态 ===============
  const categories = ref<ForumCategory[]>([])
  const categoriesLoading = ref(false)
  const selectedCategoryId = ref<number>(0)
  const postsSearch = ref('')
  const postsOnlyFeatured = ref(false)
  const posts = ref<ForumPostSummary[]>([])
  const postsTotal = ref(0)
  const postsPage = ref(1)
  const postsPageSize = 20
  const categoryPostPages = new Map<string, CategoryPostPages>()
  const postsLoading = ref(false)
  const postsError = ref('')

  // =============== 详情与回复状态 ===============
  const currentPostId = ref<number>(0)
  const postDetail = ref<ForumPostDetail | null>(null)
  const detailPrivateMeta = ref<ForumDetailPrivateMeta | null>(null)
  const detailReviewWaiting = ref<ForumDetailReviewWaiting | null>(null)
  const detailLoading = ref(false)
  const detailError = ref('')
  const replies = ref<ForumReply[]>([])
  const repliesTotal = ref(0)
  const repliesPage = ref(1)
  const repliesPageSize = ref(20)
  const repliesLoading = ref(false)
  const repliesError = ref('')
  const focusedReplyId = ref(0)

  // =============== 作者主页状态 ===============
  const currentAuthorId = ref<number>(0)
  const authorProfile = ref<ForumAuthorProfile | null>(null)
  const authorProfileSnapshots = new Map<number, ForumAuthorProfile>()
  const authorProfileLoading = ref(false)
  const authorProfileError = ref('')
  const authorPosts = ref<ForumPostSummary[]>([])
  const authorPostsTotal = ref(0)
  const authorPostsPage = ref(1)
  const authorPostsPageSize = 20
  const authorPostsLoading = ref(false)
  const authorPostsError = ref('')
  const authorSearch = ref('')
  const authorSort = ref<ForumAuthorSort>('latest')
  const authorBannerMutating = ref(false)

  // =============== 我的帖子与本地草稿箱状态 ===============
  const mySection = ref<ForumMySection>('posts')
  const myStatus = ref<ForumMyPostFilterStatus>('all')
  const mySearch = ref('')
  const myPosts = ref<ForumMyPostSummary[]>([])
  const myPostsTotal = ref(0)
  const myPostsPage = ref(1)
  const myPostsPageSize = 20
  const myStatusPostPages = new Map<ForumMyPostFilterStatus, MyStatusPostPages>()
  const myPostsLoading = ref(false)
  const myPostsError = ref('')
  const myOverview = ref<ForumMyOverview | null>(null)
  const myOverviewLoading = ref(false)
  const deletingPostId = ref(0)

  const localDrafts = ref<ForumLocalDraftSummary[]>([])
  const localDraftsLoading = ref(false)

  // =============== 我的头衔与成长状态 ===============
  const myTitleCenter = ref<ForumMyTitleCenter | null>(null)
  const myTitlesLoading = ref(false)
  const myTitlesError = ref('')
  const myTitlesUnsupported = ref(false)
  const titleDrawerOpen = ref(false)
  const equippingTitleCode = ref<string | null>(null)

  // 请求代次、缓存状态与防抖定时器
  let categoriesSequence = 0
  let postsSequence = 0
  let detailSequence = 0
  let repliesSequence = 0
  let authorProfileSequence = 0
  let authorPostsSequence = 0
  let myPostsSequence = 0
  let myOverviewSequence = 0
  let localDraftsSequence = 0
  let editDetailSequence = 0
  let myTitlesSequence = 0
  let reviewPollSequence = 0
  let myPostsRenderedKey = ''
  let myPostsLoadedQueryKey = ''
  let localDraftsLoaded = false
  let postsSearchTimer: ReturnType<typeof setTimeout> | null = null
  let authorSearchTimer: ReturnType<typeof setTimeout> | null = null
  let mySearchTimer: ReturnType<typeof setTimeout> | null = null
  let reviewPollTimer: ReturnType<typeof setTimeout> | null = null
  let active = false
  let lastSyncedMutationRevision = forumMutationRevision.value

  function notifyForumMutation(): void {
    markForumDataMutated()
    lastSyncedMutationRevision = forumMutationRevision.value
  }

  // =============== 发帖与编辑草稿状态 ===============
  const postDraft = reactive({
    editingPostId: 0,
    editingStatus: '' as '' | ForumPostStatus,
    editingReviewReason: '',
    editingOriginalCategory: null as ForumCategory | null,
    editingOriginalCoverId: 0,
    coverAction: 'keep' as ForumCoverAction,
    bodyFormat: 'markdown' as 'markdown' | 'plain',
    plainKeepResources: [] as ForumResource[],
    localDraftId: 0,
    categoryId: null as number | null,
    title: '',
    coverJpeg: '',
    croppingCover: false,
    body: '',
    bindings: createEmptyBindings(),
    requestId: createForumRequestId(),
    lastSubmittedSignature: '',
    submitting: false,
    savingDraft: false,
    loadingEditDetail: false,
    editLoadError: '',
    lastError: '',
  })

  // 回复草稿状态（保留重试 requestId 与已选图片）
  const replyDraft = reactive({
    body: '',
    bindings: createEmptyBindings(),
    requestId: createForumRequestId(),
    lastSubmittedSignature: '',
    submitting: false,
    lastError: '',
  })

  // 资源操作与举报弹窗状态
  const busyResourceAction = ref('')
  const reportModalOpen = ref(false)
  const reportTarget = ref<ForumReportTarget | null>(null)
  const reportSubmitting = ref(false)

  const enabledCategories = computed(() => categories.value.filter((item) => item.enabled))
  const isOwnPostDetail = computed(() => Boolean(
    postDetail.value && currentUserId.value > 0 && postDetail.value.authorId === currentUserId.value,
  ))
  const isOwnAuthorProfile = computed(() => Boolean(
    currentUserId.value > 0 && (authorProfile.value?.authorId ?? currentAuthorId.value) === currentUserId.value,
  ))
  const hasRejectedPosts = computed(() => (myOverview.value?.postCounts.rejected ?? 0) > 0)

  const showAuthorBack = computed(() => (
    entry === 'profile'
      ? !isOwnAuthorProfile.value || navStack.value.length > 0
      : true
  ))

  const backButtonLabel = computed(() => {
    const prev = navStack.value[navStack.value.length - 1]
    if (!prev) return entry === 'profile' ? '返回我的主页' : '返回论坛'
    if (prev.mode === 'author') return prev.authorId === currentUserId.value ? '返回我的主页' : '返回作者主页'
    if (prev.mode === 'detail') return '返回帖子'
    return entry === 'profile' ? '返回我的主页' : '返回论坛'
  })

  function clearReviewPollTimer(): void {
    if (reviewPollTimer) {
      clearTimeout(reviewPollTimer)
      reviewPollTimer = null
    }
  }

  function stopReviewPolling(clearState = true): void {
    reviewPollSequence++
    clearReviewPollTimer()
    if (clearState) {
      detailReviewWaiting.value = null
    }
  }

  function clearDebounceTimers(): void {
    if (postsSearchTimer) {
      clearTimeout(postsSearchTimer)
      postsSearchTimer = null
    }
    if (authorSearchTimer) {
      clearTimeout(authorSearchTimer)
      authorSearchTimer = null
    }
    if (mySearchTimer) {
      clearTimeout(mySearchTimer)
      mySearchTimer = null
    }
    clearReviewPollTimer()
  }

  function snapshotCurrentView(): NavHistoryEntry | null {
    if (viewMode.value === 'compose') return null
    if (viewMode.value === 'author' && currentAuthorId.value > 0) {
      return {mode: 'author', authorId: currentAuthorId.value}
    }
    if (viewMode.value === 'detail' && currentPostId.value > 0) {
      if (detailReviewWaiting.value) return null
      return {mode: 'detail', postId: currentPostId.value, isPrivate: Boolean(detailPrivateMeta.value)}
    }
    return {mode: 'list'}
  }

  function pushNavHistory(): void {
    const snap = snapshotCurrentView()
    if (!snap) return
    const last = navStack.value[navStack.value.length - 1]
    if (last && JSON.stringify(last) === JSON.stringify(snap)) return
    navStack.value.push(snap)
    if (navStack.value.length > 20) navStack.value.shift()
  }

  function invalidatePublicPostCaches(): void {
    postsSequence++
    postsLoading.value = false
    for (const category of categoryPostPages.values()) category.pages.clear()
  }

  // 清除「我的帖子」内存分页快照，保留各状态上次浏览页码；数据发生变更后由后续读取拉取最新内容。
  function invalidateMyPostCaches(): void {
    myPostsSequence++
    myPostsLoading.value = false
    myPostsLoadedQueryKey = ''
    for (const bucket of myStatusPostPages.values()) bucket.pages.clear()
  }

  // =============== 广场分类与帖子列表加载 ===============
  async function loadCategories(force = false): Promise<void> {
    if (!isAuthenticated.value) return
    const sessionKey = accountSessionKey.value
    const sequence = ++categoriesSequence
    const current = () => sessionKey === accountSessionKey.value && sequence === categoriesSequence
    categoriesLoading.value = true
    try {
      const list = await fetchForumCategories(force)
      if (!current()) return
      categories.value = list
      for (const cacheKey of categoryPostPages.keys()) {
        const id = Number(cacheKey.split(':')[0])
        if (id !== 0 && !list.some((item) => item.id === id)) categoryPostPages.delete(cacheKey)
      }
      if (selectedCategoryId.value > 0 && !list.some((item) => item.id === selectedCategoryId.value)) {
        selectCategory(0)
      }
      if (postDraft.editingPostId === 0 && postDraft.categoryId === null && enabledCategories.value.length > 0) {
        postDraft.categoryId = enabledCategories.value[0].id
      }
    } catch (error) {
      if (current()) message.error(formatErrorMessage(error))
    } finally {
      if (current()) categoriesLoading.value = false
    }
  }

  async function loadPosts(page = postsPage.value, force = false): Promise<void> {
    if (!isAuthenticated.value) return
    const categoryId = selectedCategoryId.value
    const onlyFeatured = postsOnlyFeatured.value
    const keyword = postsSearch.value.trim().slice(0, 120)
    const useCategoryCache = keyword === ''
    const cacheKey = buildCategoryPageCacheKey(categoryId, onlyFeatured)
    let category: CategoryPostPages | undefined
    let snapshot: ForumPage<ForumPostSummary> | undefined
    if (useCategoryCache) {
      category = categoryPostPages.get(cacheKey)
      if (!category) {
        category = {lastPage: page, pages: new Map()}
        categoryPostPages.set(cacheKey, category)
      }
      category.lastPage = page
      snapshot = category.pages.get(page)
    }
    postsPage.value = page
    if (useCategoryCache) {
      posts.value = snapshot?.list ?? []
      postsTotal.value = snapshot?.total ?? 0
    }
    postsLoading.value = force || !snapshot
    postsError.value = ''

    const sessionKey = accountSessionKey.value
    const sequence = ++postsSequence
    const current = () => sessionKey === accountSessionKey.value && sequence === postsSequence
    try {
      const result = await fetchForumPosts({categoryId, keyword, onlyFeatured, page, pageSize: postsPageSize, force})
      if (!current()) return
      const lastPage = Math.max(1, Math.ceil(result.total / postsPageSize))
      if (page > lastPage) {
        category?.pages.delete(page)
        await loadPosts(lastPage, force)
        return
      }
      const resultPage = result.page || page
      if (category) {
        category.lastPage = resultPage
        category.pages.delete(resultPage)
        category.pages.set(resultPage, result)
        if (category.pages.size > retainedPagesPerCategory) {
          const oldestPage = category.pages.keys().next().value
          if (oldestPage !== undefined) category.pages.delete(oldestPage)
        }
      }
      posts.value = result.list ?? []
      postsTotal.value = result.total ?? 0
      postsPage.value = resultPage
    } catch (error) {
      if (current()) {
        category?.pages.delete(page)
        postsError.value = formatErrorMessage(error)
      }
    } finally {
      if (current()) postsLoading.value = false
    }
  }

  async function refreshList(force = true): Promise<void> {
    if (force) {
      void syncForumTitleStylesheet(true)
    }
    await Promise.all([loadCategories(force), loadPosts(postsPage.value, force), loadMyOverview(force)])
  }

  function selectCategory(categoryId: number): void {
    if (selectedCategoryId.value === categoryId) return
    selectedCategoryId.value = categoryId
    const cacheKey = buildCategoryPageCacheKey(categoryId, postsOnlyFeatured.value)
    const targetPage = postsSearch.value.trim() ? 1 : (categoryPostPages.get(cacheKey)?.lastPage ?? 1)
    void loadPosts(targetPage)
  }

  // 切换广场「只看精华」筛选：与全量列表使用独立分桶键，切换时可按需复用该分桶页码，绝不与全量缓存串页。
  function setPostsOnlyFeatured(onlyFeatured: boolean): void {
    if (postsOnlyFeatured.value === onlyFeatured) return
    postsOnlyFeatured.value = onlyFeatured
    const cacheKey = buildCategoryPageCacheKey(selectedCategoryId.value, onlyFeatured)
    const targetPage = postsSearch.value.trim() ? 1 : (categoryPostPages.get(cacheKey)?.lastPage ?? 1)
    void loadPosts(targetPage, false)
  }

  function togglePostsOnlyFeatured(): void {
    setPostsOnlyFeatured(!postsOnlyFeatured.value)
  }

  // 更新广场帖子搜索关键词：输入过程防抖触发服务端搜索，清空为空时立即恢复当前分类列表。
  function setPostsSearch(keyword: string): void {
    const prevTrimmed = postsSearch.value.trim()
    postsSearch.value = keyword
    if (postsSearchTimer) {
      clearTimeout(postsSearchTimer)
      postsSearchTimer = null
    }
    const nextTrimmed = keyword.trim()
    if (nextTrimmed === prevTrimmed) return
    if (nextTrimmed === '') {
      const cacheKey = buildCategoryPageCacheKey(selectedCategoryId.value, postsOnlyFeatured.value)
      void loadPosts(categoryPostPages.get(cacheKey)?.lastPage ?? 1, false)
      return
    }
    postsSearchTimer = setTimeout(() => {
      postsSearchTimer = null
      void loadPosts(1, false)
    }, 260)
  }

  // 回车立即触发广场帖子搜索，跳过等待防抖窗口。
  function submitPostsSearch(): void {
    if (postsSearchTimer) {
      clearTimeout(postsSearchTimer)
      postsSearchTimer = null
    }
    const cacheKey = buildCategoryPageCacheKey(selectedCategoryId.value, postsOnlyFeatured.value)
    const targetPage = postsSearch.value.trim() ? 1 : (categoryPostPages.get(cacheKey)?.lastPage ?? 1)
    void loadPosts(targetPage, false)
  }

  function changePostsPage(page: number): void {
    void loadPosts(page)
  }

  function openList(force = false): void {
    stopReviewPolling()
    navStack.value = []
    viewMode.value = 'list'
    void loadPosts(postsPage.value, force)
  }

  // =============== 帖子详情与私读预览 ===============
  function applyPrivateDetail(detail: ForumMyPostDetail): ForumPostStatus {
    const normalizedStatus = normalizePostStatus(detail.status)
    detailPrivateMeta.value = {
      status: normalizedStatus,
      reviewReason: detail.reviewReason || detail.review?.reason || '',
      moderationReason: detail.moderationReason || '',
      canEdit: detail.canEdit,
      canDelete: detail.canDelete,
      storageBytes: detail.storageBytes ?? 0,
    }
    postDetail.value = detail
    recordRecentPost(detail, normalizedStatus)
    return normalizedStatus
  }

  async function openPostDetail(postId: number, replyId = 0, pushHistory = true): Promise<void> {
    if (!postId || !isAuthenticated.value) return
    if (pushHistory && !(viewMode.value === 'detail' && currentPostId.value === postId && !detailPrivateMeta.value && !detailReviewWaiting.value)) {
      pushNavHistory()
    }
    stopReviewPolling()
    if (currentPostId.value !== postId || detailPrivateMeta.value) {
      resetReplyDraft()
      postDetail.value = null
      replies.value = []
    }
    if (replyId) replies.value = []
    detailPrivateMeta.value = null
    currentPostId.value = postId
    viewMode.value = 'detail'
    repliesPage.value = 1
    await Promise.all([loadPostDetail(postId), loadReplies(postId, 1, replyId)])
  }

  async function openPrivatePostDetail(postId: number, pushHistory = true): Promise<void> {
    if (!postId || !isAuthenticated.value) return
    if (pushHistory) {
      pushNavHistory()
    }
    stopReviewPolling()
    resetReplyDraft()
    postDetail.value = null
    replies.value = []
    repliesTotal.value = 0
    repliesError.value = ''
    currentPostId.value = postId
    viewMode.value = 'detail'

    const key = accountSessionKey.value
    const sequence = ++detailSequence
    const current = () => key === accountSessionKey.value && sequence === detailSequence && postId === currentPostId.value
    detailLoading.value = true
    detailError.value = ''
    try {
      const detail = await fetchForumMyPostDetail(postId, true)
      if (!current()) return
      if (detail.status === 'published') {
        detailPrivateMeta.value = null
        postDetail.value = detail
        recordRecentPost(detail, null)
        detailLoading.value = false
        await loadReplies(postId, 1, 0)
        return
      }
      applyPrivateDetail(detail)
    } catch (error) {
      if (!current()) return
      detailError.value = formatErrorMessage(error)
      if (error instanceof ForumError && error.reason === 'notFound') {
        removeRecentPost(postId)
      }
      postDetail.value = null
    } finally {
      if (current()) detailLoading.value = false
    }
  }

  // =============== 发帖后审核结果轮询 ===============
  // 说明：新帖发布后服务端可能进入机审或人工审核队列，公开详情会返回 notFound；先展示审核等待加载态并轮询作者私有详情，
  // 通过后自动进入公开详情，驳回则展示原因与重提入口，超时则转入审核队列提示并允许私读预览或返回主页。
  async function pollPostReviewStatus(
    postId: number,
    postTitle: string,
    attempt: number,
    sequence: number,
    sessionKey: string,
  ): Promise<void> {
    const isCurrent = () => (
      sessionKey === accountSessionKey.value
      && sequence === reviewPollSequence
      && postId === currentPostId.value
      && viewMode.value === 'detail'
    )
    if (!isCurrent()) return

    detailReviewWaiting.value = {
      postId,
      phase: 'polling',
      attempt,
      maxAttempts: POST_REVIEW_MAX_ATTEMPTS,
      postTitle,
    }

    const scheduleNextOrTimeout = (): void => {
      if (!isCurrent()) return
      if (attempt < POST_REVIEW_MAX_ATTEMPTS) {
        const delay = POST_REVIEW_POLL_DELAYS_MS[attempt - 1] ?? 3000
        clearReviewPollTimer()
        if (!active) return
        reviewPollTimer = setTimeout(() => {
          reviewPollTimer = null
          void pollPostReviewStatus(postId, postTitle, attempt + 1, sequence, sessionKey)
        }, delay)
        return
      }
      clearReviewPollTimer()
      detailReviewWaiting.value = {
        postId,
        phase: 'timeout',
        attempt,
        maxAttempts: POST_REVIEW_MAX_ATTEMPTS,
        postTitle,
      }
      invalidateMyPostCaches()
      if (entry === 'profile') {
        void loadMyOverview(true)
      }
    }

    const finishAsPublished = async (detail: ForumPostDetail): Promise<void> => {
      if (!isCurrent()) return
      stopReviewPolling(true)
      detailPrivateMeta.value = null
      detailError.value = ''
      detailLoading.value = false
      postDetail.value = detail
      recordRecentPost(detail, null)
      notifyForumMutation()
      invalidatePublicPostCaches()
      invalidateMyPostCaches()
      authorProfileSnapshots.delete(currentUserId.value)
      if (entry === 'profile') {
        void loadMyOverview(true)
      } else {
        void loadPosts(1, true)
      }
      if (attempt > 1) {
        message.success('审核通过，帖子已公开发布')
      }
      await loadReplies(postId, 1, 0)
    }

    try {
      const detail = await fetchForumMyPostDetail(postId, true)
      if (!isCurrent()) return

      if (detail.status === 'published') {
        await finishAsPublished(detail)
        return
      }

      if (detail.status === 'rejected' || detail.status === 'hidden') {
        stopReviewPolling(true)
        detailError.value = ''
        detailLoading.value = false
        applyPrivateDetail(detail)
        invalidateMyPostCaches()
        if (entry === 'profile') {
          void loadMyOverview(true)
        }
        message.warning(
          detail.status === 'rejected'
            ? '帖子审核未通过，请查看原因并修改后重新提交'
            : '该帖子当前已隐藏，仅你本人可见',
        )
        return
      }

      scheduleNextOrTimeout()
    } catch (error) {
      if (!isCurrent()) return
      // 兼容旧版服务端未提供私有详情接口的情况：尝试读取公开详情，若已发布直接展示。
      if (error instanceof ForumError && error.reason === 'notFound') {
        try {
          const publicDetail = await fetchForumPostDetail(postId, true)
          if (!isCurrent()) return
          await finishAsPublished(publicDetail)
          return
        } catch {
          if (!isCurrent()) return
        }
      }
      scheduleNextOrTimeout()
    }
  }

  async function openPublishedPostWithReview(postId: number, postTitle = ''): Promise<void> {
    if (!postId || !isAuthenticated.value) return
    stopReviewPolling(false)
    resetReplyDraft()
    postDetail.value = null
    detailPrivateMeta.value = null
    detailLoading.value = false
    detailError.value = ''
    replies.value = []
    repliesTotal.value = 0
    repliesError.value = ''
    currentPostId.value = postId
    viewMode.value = 'detail'
    repliesPage.value = 1

    const sequence = ++reviewPollSequence
    const sessionKey = accountSessionKey.value
    await pollPostReviewStatus(postId, postTitle.trim(), 1, sequence, sessionKey)
  }

  async function retryPostReviewCheck(): Promise<void> {
    const waiting = detailReviewWaiting.value
    if (!waiting || !isAuthenticated.value) return
    await openPublishedPostWithReview(waiting.postId, waiting.postTitle)
  }

  async function refreshCurrentDetail(): Promise<void> {
    if (!currentPostId.value) return
    if (detailReviewWaiting.value && detailReviewWaiting.value.postId === currentPostId.value) {
      await retryPostReviewCheck()
      return
    }
    if (detailPrivateMeta.value) {
      await openPrivatePostDetail(currentPostId.value, false)
      return
    }
    await Promise.all([loadPostDetail(currentPostId.value, true), loadReplies(currentPostId.value, repliesPage.value)])
  }

  async function loadPostDetail(postId = currentPostId.value, force = false): Promise<void> {
    if (!postId || !isAuthenticated.value) return
    const key = accountSessionKey.value
    const sequence = ++detailSequence
    const current = () => key === accountSessionKey.value && sequence === detailSequence && postId === currentPostId.value
    detailLoading.value = true
    detailError.value = ''
    try {
      const result = await fetchForumPostDetail(postId, force)
      if (current()) {
        postDetail.value = result
        recordRecentPost(result, null)
      }
    } catch (error) {
      if (!current()) return
      detailError.value = formatErrorMessage(error)
      if (error instanceof ForumError && error.reason === 'notFound') {
        postDetail.value = null
        removeRecentPost(postId)
      }
    } finally {
      if (current()) detailLoading.value = false
    }
  }

  // =============== 最近打开标签切换与关闭 ===============
  // 说明：复用浏览器标签页交互模型，切换标签时不额外压入返回栈；关闭激活标签自动切至相邻标签，关闭最后一张标签则退回非详情入口。
  async function switchRecentPost(tab: ForumRecentPostTab): Promise<void> {
    if (!tab?.id || !isAuthenticated.value) return
    if (viewMode.value === 'detail' && currentPostId.value === tab.id) return
    if (tab.isPrivate) {
      await openPrivatePostDetail(tab.id, false)
    } else {
      await openPostDetail(tab.id, 0, false)
    }
  }

  async function closeRecentPost(postId: number): Promise<void> {
    if (!postId) return
    const currentIndex = recentPosts.value.findIndex((item) => item.id === postId)
    removeRecentPost(postId)
    navStack.value = navStack.value.filter((item) => !(item.mode === 'detail' && item.postId === postId))
    if (viewMode.value !== 'detail' || currentPostId.value !== postId) return

    const remaining = recentPosts.value
    if (remaining.length > 0) {
      const nextIndex = currentIndex >= 0 ? Math.min(currentIndex, remaining.length - 1) : 0
      const nextTab = remaining[nextIndex]
      if (nextTab) {
        await switchRecentPost(nextTab)
        return
      }
    }

    while (navStack.value.length > 0 && navStack.value[navStack.value.length - 1].mode === 'detail') {
      navStack.value.pop()
    }
    await goBack(false)
  }

  function closeOtherRecentTabs(): void {
    if (!currentPostId.value) return
    closeOtherRecentPosts(currentPostId.value)
  }

  // 服务端只提供回复分页，先按最大页块找出可见顺序，再换算为界面页码。
  async function findReplyPage(postId: number, replyId: number, current: () => boolean): Promise<number | null> {
    for (let page = 1; current() && active; page++) {
      const result = await fetchForumReplies(postId, page, 100)
      const list = result.list ?? []
      const index = list.findIndex((reply) => reply.id === replyId)
      const size = result.pageSize || 100
      if (index >= 0) return Math.floor(((page - 1) * size + index) / repliesPageSize.value) + 1
      if (!list.length || page * size >= result.total) break
    }
    return null
  }

  async function loadReplies(postId = currentPostId.value, page = repliesPage.value, replyId = 0): Promise<void> {
    if (!postId || !isAuthenticated.value || detailPrivateMeta.value) return
    const key = accountSessionKey.value
    const sequence = ++repliesSequence
    const current = () => key === accountSessionKey.value && sequence === repliesSequence && postId === currentPostId.value && viewMode.value === 'detail'
    repliesLoading.value = true
    repliesError.value = ''
    focusedReplyId.value = 0
    try {
      if (replyId) {
        page = await findReplyPage(postId, replyId, current) ?? page
        if (!current() || !active) return
      }
      const result = await fetchForumReplies(postId, page, repliesPageSize.value)
      if (!current()) return
      replies.value = result.list ?? []
      repliesTotal.value = result.total ?? 0
      repliesPage.value = result.page || page
      if (replyId && active) {
        if (replies.value.some((reply) => reply.id === replyId)) focusedReplyId.value = replyId
        else message.warning('该回复当前不可见，已打开所属帖子。')
      }
    } catch (error) {
      if (current()) repliesError.value = formatErrorMessage(error)
    } finally {
      if (current()) repliesLoading.value = false
    }
  }

  function changeRepliesPage(page: number): void {
    repliesPage.value = page
    void loadReplies(currentPostId.value, page)
  }

  // =============== 作者主页 ===============
  async function loadAuthorProfile(authorId = currentAuthorId.value, force = false): Promise<void> {
    if (!authorId || !isAuthenticated.value) return
    const key = accountSessionKey.value
    const sequence = ++authorProfileSequence
    const current = () => key === accountSessionKey.value && sequence === authorProfileSequence && authorId === currentAuthorId.value
    const cachedProfile = authorProfileSnapshots.get(authorId) ?? null
    if (!authorProfile.value && cachedProfile) {
      authorProfile.value = cachedProfile
    }
    const hasSnapshot = Boolean(authorProfile.value && authorProfile.value.authorId === authorId)
    authorProfileLoading.value = force || !hasSnapshot
    authorProfileError.value = ''
    try {
      const profile = await fetchForumAuthorProfile(authorId, force)
      if (current()) {
        authorProfile.value = profile
        authorProfileSnapshots.set(authorId, profile)
      }
    } catch (error) {
      if (current()) {
        authorProfileError.value = formatErrorMessage(error)
        if (error instanceof ForumError && error.reason === 'notFound') {
          authorProfile.value = null
          authorProfileSnapshots.delete(authorId)
        }
      }
    } finally {
      if (current()) authorProfileLoading.value = false
    }
  }

  async function loadAuthorPosts(page = authorPostsPage.value, force = false): Promise<void> {
    const authorId = currentAuthorId.value
    if (!authorId || !isAuthenticated.value) return
    const key = accountSessionKey.value
    const sequence = ++authorPostsSequence
    const current = () => key === accountSessionKey.value && sequence === authorPostsSequence && authorId === currentAuthorId.value
    authorPostsPage.value = page
    authorPostsLoading.value = true
    authorPostsError.value = ''
    try {
      const keyword = authorSearch.value.trim().slice(0, 120)
      const result = await fetchForumPosts({
        authorId,
        keyword,
        sort: authorSort.value,
        page,
        pageSize: authorPostsPageSize,
        force,
      })
      if (!current()) return
      authorPosts.value = result.list ?? []
      authorPostsTotal.value = result.total ?? 0
      authorPostsPage.value = result.page || page
    } catch (error) {
      if (current()) authorPostsError.value = formatErrorMessage(error)
    } finally {
      if (current()) authorPostsLoading.value = false
    }
  }

  async function openAuthorProfile(authorId: number, resetStack = false, force = false): Promise<void> {
    if (!authorId || !isAuthenticated.value) return
    // 说明：论坛页点击本人署名时直接切到社区侧边栏「个人」子页，避免与个人入口重复呈现本人主页。
    if (entry === 'forum' && authorId === currentUserId.value) {
      stopReviewPolling()
      await router.push('/community/profile')
      return
    }
    const effectiveResetStack = resetStack || (entry === 'profile' && authorId === currentUserId.value)
    if (effectiveResetStack) {
      navStack.value = []
    } else if (!(viewMode.value === 'author' && currentAuthorId.value === authorId)) {
      pushNavHistory()
    }
    stopReviewPolling()
    const switchedAuthor = currentAuthorId.value !== authorId
    currentAuthorId.value = authorId
    if (switchedAuthor) {
      authorProfile.value = authorProfileSnapshots.get(authorId) ?? null
      authorPosts.value = []
      authorPostsTotal.value = 0
      authorSearch.value = ''
      authorSort.value = 'latest'
      authorPostsPage.value = 1
    }
    viewMode.value = 'author'
    if (authorId === currentUserId.value) {
      await Promise.all([
        loadAuthorProfile(authorId, force),
        loadMyOverview(force),
        loadLocalDrafts(force),
        mySection.value === 'posts' ? loadMyPosts(myPostsPage.value, force) : Promise.resolve(),
      ])
      return
    }
    await Promise.all([
      loadAuthorProfile(authorId, force),
      loadAuthorPosts(switchedAuthor ? 1 : authorPostsPage.value, force),
    ])
  }

  async function openSelfProfile(options?: {
    section?: ForumMySection
    status?: ForumMyPostFilterStatus
    resetStack?: boolean
    force?: boolean
  }): Promise<void> {
    if (!currentUserId.value || !isAuthenticated.value) return
    stopReviewPolling()
    if (entry === 'forum') {
      forumSelfStudioTarget.value = {
        sessionKey: accountSessionKey.value,
        section: options?.section,
        status: options?.status,
        force: options?.force ?? true,
      }
      await router.push('/community/profile')
      return
    }
    if (options?.section) {
      mySection.value = options.section
    }
    if (options?.status) {
      myStatus.value = options.status
      myPostsPage.value = 1
    }
    await openAuthorProfile(currentUserId.value, options?.resetStack ?? true, options?.force ?? false)
  }

  function setAuthorSearch(keyword: string): void {
    authorSearch.value = keyword
    if (authorSearchTimer) clearTimeout(authorSearchTimer)
    authorSearchTimer = setTimeout(() => {
      authorSearchTimer = null
      void loadAuthorPosts(1, false)
    }, 260)
  }

  function setAuthorSort(sort: ForumAuthorSort): void {
    if (authorSort.value === sort) return
    authorSort.value = sort
    void loadAuthorPosts(1, false)
  }

  function changeAuthorPostsPage(page: number): void {
    void loadAuthorPosts(page, false)
  }

  async function uploadMyProfileBanner(fileName: string, contentBase64: string): Promise<boolean> {
    if (!isAuthenticated.value || authorBannerMutating.value) return false
    const key = accountSessionKey.value
    const selfId = currentUserId.value
    authorBannerMutating.value = true
    try {
      const result = await uploadForumMyBanner(fileName, contentBase64)
      if (key !== accountSessionKey.value) return false
      if (authorProfile.value && authorProfile.value.authorId === selfId) {
        const updatedProfile = {...authorProfile.value, banner: result.banner}
        authorProfile.value = updatedProfile
        authorProfileSnapshots.set(selfId, updatedProfile)
      } else {
        authorProfileSnapshots.delete(selfId)
      }
      notifyForumMutation()
      message.success('个人主页封面已更新')
      return true
    } catch (error) {
      if (key === accountSessionKey.value) {
        message.error(formatErrorMessage(error))
      }
      return false
    } finally {
      if (key === accountSessionKey.value) {
        authorBannerMutating.value = false
      }
    }
  }

  async function deleteMyProfileBanner(): Promise<boolean> {
    if (!isAuthenticated.value || authorBannerMutating.value) return false
    const key = accountSessionKey.value
    const selfId = currentUserId.value
    authorBannerMutating.value = true
    try {
      const result = await deleteForumMyBanner()
      if (key !== accountSessionKey.value) return false
      if (authorProfile.value && authorProfile.value.authorId === selfId) {
        const updatedProfile = {...authorProfile.value, banner: result.banner || ''}
        authorProfile.value = updatedProfile
        authorProfileSnapshots.set(selfId, updatedProfile)
      } else {
        authorProfileSnapshots.delete(selfId)
      }
      notifyForumMutation()
      message.success('已恢复默认主页封面')
      return true
    } catch (error) {
      if (key === accountSessionKey.value) {
        message.error(formatErrorMessage(error))
      }
      return false
    } finally {
      if (key === accountSessionKey.value) {
        authorBannerMutating.value = false
      }
    }
  }

  function handleSelfProfileUpdated(): void {
    const user = accountUser.value
    if (user && authorProfile.value && authorProfile.value.authorId === user.ID) {
      const updatedProfile = {
        ...authorProfile.value,
        nickName: user.nickName || authorProfile.value.nickName,
        avatar: user.headerImg ?? authorProfile.value.avatar,
      }
      authorProfile.value = updatedProfile
      authorProfileSnapshots.set(user.ID, updatedProfile)
    } else if (user) {
      authorProfileSnapshots.delete(user.ID)
    }
    notifyForumMutation()
  }

  // =============== 我的头衔与成长管理 ===============
  // 说明：负责拉取本人头衔库与等级进度、切换佩戴或恢复自动跟随等级，并即时同步当前视图中所有本人署名头衔。
  function patchOwnAuthorTitle(userId: number, badge: ForumTitleBadge | null | undefined): void {
    if (!userId) return
    const nextTitle = badge ?? null
    if (authorProfile.value && authorProfile.value.authorId === userId) {
      const updatedProfile = {
        ...authorProfile.value,
        equippedTitle: nextTitle,
      }
      authorProfile.value = updatedProfile
      authorProfileSnapshots.set(userId, updatedProfile)
    } else {
      const cached = authorProfileSnapshots.get(userId)
      if (cached) {
        authorProfileSnapshots.set(userId, {...cached, equippedTitle: nextTitle})
      }
    }
    posts.value = posts.value.map((item) => (
      item.authorId === userId ? {...item, authorTitle: nextTitle} : item
    ))
    authorPosts.value = authorPosts.value.map((item) => (
      item.authorId === userId ? {...item, authorTitle: nextTitle} : item
    ))
    myPosts.value = myPosts.value.map((item) => (
      item.authorId === userId ? {...item, authorTitle: nextTitle} : item
    ))
    if (postDetail.value && postDetail.value.authorId === userId) {
      postDetail.value = {...postDetail.value, authorTitle: nextTitle}
    }
    replies.value = replies.value.map((item) => (
      item.authorId === userId ? {...item, authorTitle: nextTitle} : item
    ))
    categoryPostPages.clear()
    invalidateMyPostCaches()
  }

  async function loadMyTitles(force = false): Promise<void> {
    if (!isAuthenticated.value) return
    const key = accountSessionKey.value
    const sequence = ++myTitlesSequence
    const current = () => key === accountSessionKey.value && sequence === myTitlesSequence
    myTitlesLoading.value = force || !myTitleCenter.value
    myTitlesError.value = ''
    try {
      if (force) {
        void syncForumTitleStylesheet(true)
      }
      const center = await fetchForumMyTitles(force)
      if (!current()) return
      myTitlesUnsupported.value = false
      myTitleCenter.value = center
      if (authorProfile.value && authorProfile.value.authorId === currentUserId.value) {
        const updatedProfile = {
          ...authorProfile.value,
          equippedTitle: center.equippedTitle ?? null,
          level: center.level,
        }
        authorProfile.value = updatedProfile
        authorProfileSnapshots.set(currentUserId.value, updatedProfile)
      }
    } catch (error) {
      if (!current()) return
      if (error instanceof ForumError && (error.reason === 'unsupported' || error.reason === 'notFound')) {
        myTitlesUnsupported.value = true
        myTitlesError.value = ''
      } else {
        myTitlesUnsupported.value = false
        myTitlesError.value = formatErrorMessage(error)
      }
    } finally {
      if (current()) myTitlesLoading.value = false
    }
  }

  function openTitleDrawer(): void {
    if (!isAuthenticated.value) return
    titleDrawerOpen.value = true
    void loadMyTitles(false)
  }

  async function equipTitle(titleCode: string): Promise<void> {
    if (!isAuthenticated.value || equippingTitleCode.value !== null) return
    const key = accountSessionKey.value
    const selfId = currentUserId.value
    equippingTitleCode.value = titleCode
    try {
      const center = await equipForumMyTitle(titleCode)
      if (key !== accountSessionKey.value) return
      myTitlesUnsupported.value = false
      myTitleCenter.value = center
      patchOwnAuthorTitle(selfId, center.equippedTitle)
      if (authorProfile.value && authorProfile.value.authorId === selfId) {
        const updatedProfile = {
          ...authorProfile.value,
          equippedTitle: center.equippedTitle ?? null,
          level: center.level,
          titles: center.items
            .filter((item) => item.unlocked)
            .map((item) => ({
              code: item.code,
              name: item.name,
              category: item.category,
              style: item.style,
              icon: item.icon,
              description: item.description,
              grantedAt: item.grantedAt || '',
              coverImage: item.coverImage,
              ornamentImage: item.ornamentImage,
              ornamentPosition: item.ornamentPosition,
            })),
        }
        authorProfile.value = updatedProfile
        authorProfileSnapshots.set(selfId, updatedProfile)
      }
      void syncForumTitleStylesheet(true)
      notifyForumMutation()
      message.success(titleCode ? `已佩戴头衔「${center.equippedTitle?.name || ''}」` : '已恢复自动跟随当前最高等级头衔')
    } catch (error) {
      if (key === accountSessionKey.value) {
        message.error(formatErrorMessage(error))
      }
    } finally {
      if (key === accountSessionKey.value) {
        equippingTitleCode.value = null
      }
    }
  }

  // =============== 我的帖子与本地草稿箱 ===============
  async function loadMyOverview(force = false): Promise<void> {
    if (!isAuthenticated.value) return
    const key = accountSessionKey.value
    const sequence = ++myOverviewSequence
    const current = () => key === accountSessionKey.value && sequence === myOverviewSequence
    myOverviewLoading.value = force || !myOverview.value
    try {
      const overview = await fetchForumMyOverview(force)
      if (current()) myOverview.value = overview
    } catch {
      // 概览静默失败不干扰当前浏览，可在我的帖子页手动刷新
    } finally {
      if (current()) myOverviewLoading.value = false
    }
  }

  async function loadMyPosts(page = myPostsPage.value, force = false): Promise<void> {
    if (!isAuthenticated.value) return
    const status = myStatus.value
    const keyword = mySearch.value.trim().slice(0, 120)
    const useStatusCache = keyword === ''
    const currentQueryKey = buildMyPostsQueryKey(status, keyword, page)
    let statusBucket: MyStatusPostPages | undefined
    let snapshot: ForumPage<ForumMyPostSummary> | undefined
    if (useStatusCache) {
      statusBucket = myStatusPostPages.get(status)
      if (!statusBucket) {
        statusBucket = {lastPage: page, pages: new Map()}
        myStatusPostPages.set(status, statusBucket)
      }
      statusBucket.lastPage = page
      snapshot = statusBucket.pages.get(page)
    }
    myPostsPage.value = page
    if (useStatusCache) {
      if (snapshot) {
        myPosts.value = snapshot.list ?? []
        myPostsTotal.value = snapshot.total ?? 0
        myPostsRenderedKey = currentQueryKey
      } else if (myPostsRenderedKey !== currentQueryKey) {
        myPosts.value = []
        myPostsTotal.value = 0
        myPostsRenderedKey = ''
      }
    }
    const hasWarmView = Boolean(snapshot) || (!useStatusCache && myPostsLoadedQueryKey === currentQueryKey)
    myPostsLoading.value = force || !hasWarmView
    myPostsError.value = ''

    const key = accountSessionKey.value
    const sequence = ++myPostsSequence
    const current = () => key === accountSessionKey.value && sequence === myPostsSequence
    try {
      const result = await fetchForumMyPosts({
        status,
        keyword,
        page,
        pageSize: myPostsPageSize,
        force,
      })
      if (!current()) return
      const lastPage = Math.max(1, Math.ceil(result.total / myPostsPageSize))
      if (page > lastPage) {
        statusBucket?.pages.delete(page)
        await loadMyPosts(lastPage, force)
        return
      }
      const resultPage = result.page || page
      const resolvedKey = buildMyPostsQueryKey(status, keyword, resultPage)
      if (statusBucket) {
        statusBucket.lastPage = resultPage
        statusBucket.pages.delete(resultPage)
        statusBucket.pages.set(resultPage, result)
        if (statusBucket.pages.size > retainedPagesPerMyStatus) {
          const oldestPage = statusBucket.pages.keys().next().value
          if (oldestPage !== undefined) statusBucket.pages.delete(oldestPage)
        }
      }
      myPosts.value = result.list ?? []
      myPostsTotal.value = result.total ?? 0
      myPostsPage.value = resultPage
      myPostsRenderedKey = resolvedKey
      myPostsLoadedQueryKey = resolvedKey
    } catch (error) {
      if (current()) {
        statusBucket?.pages.delete(page)
        myPostsLoadedQueryKey = ''
        myPostsError.value = formatErrorMessage(error)
      }
    } finally {
      if (current()) myPostsLoading.value = false
    }
  }

  async function loadLocalDrafts(force = false): Promise<void> {
    if (!isAuthenticated.value) return
    const key = accountSessionKey.value
    const sequence = ++localDraftsSequence
    const current = () => key === accountSessionKey.value && sequence === localDraftsSequence
    localDraftsLoading.value = force || !localDraftsLoaded
    try {
      const list = await listForumLocalDrafts()
      if (current()) {
        localDrafts.value = list ?? []
        localDraftsLoaded = true
      }
    } catch (error) {
      if (current()) message.error(formatErrorMessage(error))
    } finally {
      if (current()) localDraftsLoading.value = false
    }
  }

  async function refreshSelfStudio(): Promise<void> {
    if (!isAuthenticated.value || !currentUserId.value) return
    void syncForumTitleStylesheet(true)
    await Promise.all([
      loadAuthorProfile(currentUserId.value, true),
      loadMyOverview(true),
      loadLocalDrafts(true),
      mySection.value === 'posts' ? loadMyPosts(myPostsPage.value, true) : Promise.resolve(),
    ])
  }

  function selectSelfStudioFilter(status: ForumMyPostFilterStatus, section: ForumMySection): void {
    mySection.value = section
    if (section === 'posts') {
      myStatus.value = status
      const targetPage = mySearch.value.trim() ? 1 : (myStatusPostPages.get(status)?.lastPage ?? 1)
      void loadMyPosts(targetPage, false)
    } else {
      void loadLocalDrafts(false)
    }
  }

  function setMySection(section: ForumMySection): void {
    mySection.value = section
    if (section === 'posts') {
      const targetPage = mySearch.value.trim() ? myPostsPage.value : (myStatusPostPages.get(myStatus.value)?.lastPage ?? myPostsPage.value)
      void loadMyPosts(targetPage, false)
    } else {
      void loadLocalDrafts(false)
    }
  }

  function setMyStatus(status: ForumMyPostFilterStatus): void {
    if (myStatus.value === status) return
    myStatus.value = status
    const targetPage = mySearch.value.trim() ? 1 : (myStatusPostPages.get(status)?.lastPage ?? 1)
    void loadMyPosts(targetPage, false)
  }

  // 更新「我的帖子」搜索关键词：输入防抖检索，清空为空时立即恢复当前状态分桶缓存页。
  function setMySearch(keyword: string): void {
    const prevTrimmed = mySearch.value.trim()
    mySearch.value = keyword
    if (mySearchTimer) {
      clearTimeout(mySearchTimer)
      mySearchTimer = null
    }
    const nextTrimmed = keyword.trim()
    if (nextTrimmed === prevTrimmed) return
    if (nextTrimmed === '') {
      void loadMyPosts(myStatusPostPages.get(myStatus.value)?.lastPage ?? 1, false)
      return
    }
    mySearchTimer = setTimeout(() => {
      mySearchTimer = null
      void loadMyPosts(1, false)
    }, 260)
  }

  function changeMyPostsPage(page: number): void {
    void loadMyPosts(page, false)
  }

  async function deleteMyPost(postId: number): Promise<boolean> {
    if (!postId || deletingPostId.value) return false
    const key = accountSessionKey.value
    deletingPostId.value = postId
    try {
      await deleteForumPost(postId)
      if (accountSessionKey.value !== key) return false
      notifyForumMutation()
      removeRecentPost(postId)
      navStack.value = navStack.value.filter((item) => !(item.mode === 'detail' && item.postId === postId))
      message.success('帖子已删除')
      invalidatePublicPostCaches()
      invalidateMyPostCaches()
      authorProfileSnapshots.delete(currentUserId.value)
      if (entry === 'profile') {
        await loadMyOverview(true)
      }

      if (viewMode.value === 'author') {
        if (isOwnAuthorProfile.value) {
          await Promise.all([loadAuthorProfile(currentAuthorId.value, true), loadMyPosts(myPostsPage.value, true)])
        } else {
          await Promise.all([loadAuthorProfile(currentAuthorId.value, true), loadAuthorPosts(authorPostsPage.value, true)])
        }
      } else if (viewMode.value === 'detail' && currentPostId.value === postId) {
        postDetail.value = null
        detailPrivateMeta.value = null
        await goBack(true)
      }
      return true
    } catch (error) {
      if (accountSessionKey.value === key) message.error(formatErrorMessage(error))
      return false
    } finally {
      if (accountSessionKey.value === key) deletingPostId.value = 0
    }
  }

  // =============== 本地草稿保存与恢复 ===============
  async function saveCurrentDraft(): Promise<void> {
    if (postDraft.editingPostId > 0 || postDraft.savingDraft || postDraft.submitting || postDraft.croppingCover) return
    const hasContent = Boolean(
      postDraft.title.trim()
      || postDraft.body.trim()
      || postDraft.coverJpeg
      || Object.keys(postDraft.bindings.images).length
      || postDraft.bindings.video
      || postDraft.bindings.blueprint
      || postDraft.bindings.mod
      || postDraft.bindings.save,
    )
    if (!hasContent) {
      message.warning('还没有可保存的内容')
      return
    }
    const key = accountSessionKey.value
    postDraft.savingDraft = true
    try {
      const saved = await saveForumLocalDraft({
        id: postDraft.localDraftId || 0,
        categoryId: postDraft.categoryId ?? 0,
        title: postDraft.title.trim(),
        body: postDraft.body,
        coverJpeg: postDraft.coverJpeg || '',
        bindingsJson: serializeLocalBindings(postDraft.bindings),
        resourceSummary: summarizeDraftResources(postDraft.bindings),
      })
      if (accountSessionKey.value !== key) return
      postDraft.localDraftId = saved.id
      notifyForumMutation()
      message.success('已保存到本地草稿箱')
      void loadLocalDrafts()
    } catch (error) {
      if (accountSessionKey.value === key) message.error(formatErrorMessage(error))
    } finally {
      if (accountSessionKey.value === key) postDraft.savingDraft = false
    }
  }

  async function openLocalDraft(draftId: number): Promise<void> {
    if (!draftId || !isAuthenticated.value) return
    if (!categories.value.length) void loadCategories(false)
    const key = accountSessionKey.value
    try {
      const detail = await getForumLocalDraft(draftId)
      if (accountSessionKey.value !== key) return
      pushNavHistory()
      resetPostDraft()
      postDraft.localDraftId = detail.id
      postDraft.categoryId = detail.categoryId > 0
        ? detail.categoryId
        : (enabledCategories.value[0]?.id ?? null)
      postDraft.title = detail.title || ''
      postDraft.body = detail.body || ''
      postDraft.coverJpeg = detail.coverJpeg || ''
      if (detail.bindingsJson) {
        try {
          const parsed = JSON.parse(detail.bindingsJson) as Partial<ForumDraftBindings>
          if (parsed.images && typeof parsed.images === 'object') {
            for (const [slot, file] of Object.entries(parsed.images)) {
              if (file) postDraft.bindings.images[slot] = file
            }
          }
          if (parsed.video) postDraft.bindings.video = parsed.video
          if (parsed.blueprint) postDraft.bindings.blueprint = parsed.blueprint
          if (parsed.mod) postDraft.bindings.mod = parsed.mod
          if (parsed.save) postDraft.bindings.save = parsed.save
        } catch {
          // 历史损坏 JSON 忽略附件绑定，仍保留正文与标题
        }
      }
      if (detail.missingFiles?.length) {
        message.warning(`部分本地文件已移动或删除，已跳过：${detail.missingFiles.join('、')}`)
      }
      viewMode.value = 'compose'
    } catch (error) {
      if (accountSessionKey.value === key) message.error(formatErrorMessage(error))
    }
  }

  async function deleteDraft(draftId: number): Promise<void> {
    if (!draftId) return
    const key = accountSessionKey.value
    try {
      await deleteForumLocalDraft(draftId)
      if (accountSessionKey.value !== key) return
      localDrafts.value = localDrafts.value.filter((item) => item.id !== draftId)
      if (postDraft.localDraftId === draftId) {
        postDraft.localDraftId = 0
      }
      notifyForumMutation()
      message.success('草稿已删除')
    } catch (error) {
      if (accountSessionKey.value === key) message.error(formatErrorMessage(error))
    }
  }

  // =============== 发帖与编辑入口、返回导航 ===============
  function openCompose(): void {
    pushNavHistory()
    stopReviewPolling()
    if (postDraft.editingPostId > 0) {
      resetPostDraft()
    }
    if (!categories.value.length && isAuthenticated.value) {
      void loadCategories()
    } else if (postDraft.categoryId === null && enabledCategories.value.length > 0) {
      postDraft.categoryId = enabledCategories.value[0].id
    }
    viewMode.value = 'compose'
  }

  async function openEditPost(postId: number): Promise<void> {
    if (!postId || !isAuthenticated.value) return
    if (!categories.value.length) void loadCategories(false)
    pushNavHistory()
    stopReviewPolling()
    resetPostDraft()
    postDraft.editingPostId = postId
    postDraft.loadingEditDetail = true
    postDraft.editLoadError = ''
    viewMode.value = 'compose'

    const key = accountSessionKey.value
    const sequence = ++editDetailSequence
    const current = () => key === accountSessionKey.value && sequence === editDetailSequence && postDraft.editingPostId === postId
    try {
      const detail: ForumMyPostDetail = await fetchForumMyPostDetail(postId, true)
      if (!current()) return
      if (detail.status === 'hidden' || !detail.canEdit) {
        message.warning('该帖子当前不可编辑')
        resetPostDraft()
        await goBack(false)
        return
      }
      postDraft.editingPostId = detail.id
      postDraft.editingStatus = normalizePostStatus(detail.status)
      postDraft.editingReviewReason = detail.reviewReason || detail.review?.reason || ''
      postDraft.editingOriginalCategory = detail.category || null
      postDraft.editingOriginalCoverId = detail.coverResourceId ?? 0
      postDraft.coverAction = 'keep'
      postDraft.coverJpeg = ''
      postDraft.categoryId = detail.category?.id ?? enabledCategories.value[0]?.id ?? null
      postDraft.title = detail.title || ''
      postDraft.body = detail.body || ''
      postDraft.bodyFormat = detail.bodyFormat === 'plain' ? 'plain' : 'markdown'
      postDraft.requestId = createForumRequestId()
      postDraft.lastSubmittedSignature = ''
      postDraft.lastError = ''

      const remoteMap: Record<string, ForumResource> = {}
      const keepPlain: ForumResource[] = []
      for (const res of detail.resources ?? []) {
        if (detail.coverResourceId && res.id === detail.coverResourceId) continue
        remoteMap[String(res.id)] = res
        if (postDraft.bodyFormat === 'plain') {
          keepPlain.push(res)
        }
      }
      postDraft.bindings.remote = remoteMap
      postDraft.plainKeepResources = keepPlain

      const takenDownMap: Record<string, {resourceId: number; state: 'takenDown' | 'unavailable'}> = {}
      for (const block of detail.bodyBlocks ?? []) {
        if (block.type === 'resource' && block.resourceId && (block.state === 'takenDown' || block.state === 'unavailable')) {
          takenDownMap[String(block.resourceId)] = {resourceId: block.resourceId, state: block.state}
        }
      }
      postDraft.bindings.takenDown = takenDownMap
    } catch (error) {
      if (!current()) return
      postDraft.editLoadError = formatErrorMessage(error)
    } finally {
      if (current()) postDraft.loadingEditDetail = false
    }
  }

  function removePlainKeepResource(resourceId: number): void {
    postDraft.plainKeepResources = postDraft.plainKeepResources.filter((item) => item.id !== resourceId)
  }

  function backToList(force = false): void {
    stopReviewPolling()
    navStack.value = []
    viewMode.value = 'list'
    void loadPosts(postsPage.value, force)
  }

  async function goBack(forceRefresh = false): Promise<void> {
    stopReviewPolling()
    const target = navStack.value.pop()
    if (!target || target.mode === 'list') {
      if (entry === 'profile') {
        await openSelfProfile({resetStack: true, force: forceRefresh})
        return
      }
      viewMode.value = 'list'
      void loadPosts(postsPage.value, forceRefresh)
      return
    }
    if (target.mode === 'author') {
      const switchedBackAuthor = currentAuthorId.value !== target.authorId
      currentAuthorId.value = target.authorId
      if (switchedBackAuthor) {
        authorProfile.value = authorProfileSnapshots.get(target.authorId) ?? null
      }
      viewMode.value = 'author'
      if (target.authorId === currentUserId.value) {
        await Promise.all([
          loadAuthorProfile(target.authorId, forceRefresh),
          loadMyOverview(forceRefresh),
          loadLocalDrafts(forceRefresh),
          mySection.value === 'posts' ? loadMyPosts(myPostsPage.value, forceRefresh) : Promise.resolve(),
        ])
      } else if (forceRefresh || switchedBackAuthor) {
        await Promise.all([
          loadAuthorProfile(target.authorId, forceRefresh),
          loadAuthorPosts(authorPostsPage.value, forceRefresh),
        ])
      }
      return
    }
    if (target.mode === 'detail') {
      if (target.isPrivate) {
        await openPrivatePostDetail(target.postId, false)
      } else {
        await openPostDetail(target.postId, 0, false)
      }
    }
  }

  function resetPostDraft(): void {
    postDraft.editingPostId = 0
    postDraft.editingStatus = ''
    postDraft.editingReviewReason = ''
    postDraft.editingOriginalCategory = null
    postDraft.editingOriginalCoverId = 0
    postDraft.coverAction = 'keep'
    postDraft.bodyFormat = 'markdown'
    postDraft.plainKeepResources = []
    postDraft.localDraftId = 0
    postDraft.title = ''
    postDraft.coverJpeg = ''
    postDraft.croppingCover = false
    postDraft.body = ''
    clearBindings(postDraft.bindings)
    postDraft.requestId = createForumRequestId()
    postDraft.lastSubmittedSignature = ''
    postDraft.loadingEditDetail = false
    postDraft.editLoadError = ''
    postDraft.lastError = ''
    postDraft.categoryId = enabledCategories.value[0]?.id ?? null
  }

  function resetReplyDraft(): void {
    replyDraft.body = ''
    clearBindings(replyDraft.bindings)
    replyDraft.requestId = createForumRequestId()
    replyDraft.lastSubmittedSignature = ''
    replyDraft.lastError = ''
  }

  // =============== 提交前资源标签与配额校验 ===============
  function validateDraftBindings(body: string, bindings: ForumDraftBindings, allowPostOnlyResources: boolean): string | null {
    const referenced = new Set(extractReferencedResourceSlots(body))
    const boundLocalSlots = new Set<string>()

    for (const slot of Object.keys(bindings.images)) {
      if (bindings.images[slot]) boundLocalSlots.add(slot)
    }
    if (allowPostOnlyResources) {
      if (bindings.video) boundLocalSlots.add('video')
      if (bindings.blueprint) boundLocalSlots.add('blueprint')
      if (bindings.mod) boundLocalSlots.add('mod')
      if (bindings.save) boundLocalSlots.add('save')
    }

    for (const slot of referenced) {
      if (isTakenDownSlot(slot, bindings)) {
        return '正文中包含已被下架的资源，请先移除后再提交。'
      }
    }

    for (const slot of boundLocalSlots) {
      if (!referenced.has(slot)) {
        return '存在已选择但尚未插入正文的附件，请点击底部托盘「插入正文」或先移除。'
      }
    }

    let remoteImages = 0
    let remoteVideos = 0
    let remoteBlueprints = 0
    let remoteMods = 0
    let remoteSaves = 0

    for (const slot of referenced) {
      if (boundLocalSlots.has(slot)) continue
      if (allowPostOnlyResources && isNumericResourceSlot(slot) && bindings.remote?.[slot]) {
        const type = bindings.remote[slot].type
        if (type === 'image') remoteImages++
        else if (type === 'video') remoteVideos++
        else if (type === 'blueprint') remoteBlueprints++
        else if (type === 'mod') remoteMods++
        else if (type === 'save') remoteSaves++
        continue
      }
      return `正文中存在未关联附件的标记（${slot}），请重新选择对应附件或删除该占位。`
    }

    if (allowPostOnlyResources) {
      const totalImages = Object.keys(bindings.images).length + remoteImages
      if (totalImages > 8) return '帖子最多支持 8 张图片，请移除多余图片后再提交。'
      if ((bindings.video ? 1 : 0) + remoteVideos > 1) return '每篇帖子最多附带 1 个视频。'
      if ((bindings.blueprint ? 1 : 0) + remoteBlueprints > 1) return '每篇帖子最多附带 1 份蓝图。'
      if ((bindings.mod ? 1 : 0) + remoteMods > 1) return '每篇帖子最多附带 1 个模组。'
      if ((bindings.save ? 1 : 0) + remoteSaves > 1) return '每篇帖子最多附带 1 份存档。'
    }

    return null
  }

  function buildModPayload() {
    if (postDraft.bindings.mod?.mode !== 'thunderstore') return undefined
    if (postDraft.bindings.mod.url) {
      return {
        url: postDraft.bindings.mod.url,
        version: postDraft.bindings.mod.version || undefined,
      }
    }
    if (postDraft.bindings.mod.version) {
      return {
        namespace: postDraft.bindings.mod.namespace,
        packageName: postDraft.bindings.mod.packageName,
        version: postDraft.bindings.mod.version,
      }
    }
    return {
      url: buildThunderstorePackageUrl(
        postDraft.bindings.mod.namespace || '',
        postDraft.bindings.mod.packageName || '',
      ),
    }
  }

  // =============== 发帖与编辑重提提交 ===============
  async function submitPost(): Promise<void> {
    if (postDraft.submitting || postDraft.croppingCover || postDraft.loadingEditDetail) return
    if (!postDraft.categoryId) {
      message.warning('请选择帖子分类')
      return
    }
    const title = postDraft.title.trim()
    if (!title) {
      message.warning('请输入帖子标题')
      return
    }
    if (Array.from(title).length > 120) {
      message.warning('帖子标题不能超过 120 个字符')
      return
    }
    if (!postDraft.body.trim()) {
      message.warning('请输入帖子正文')
      return
    }
    if (Array.from(postDraft.body).length > 10000) {
      message.warning('帖子正文不能超过 10,000 个字符')
      return
    }
    if (postDraft.bodyFormat !== 'plain') {
      const bindingError = validateDraftBindings(postDraft.body, postDraft.bindings, true)
      if (bindingError) {
        message.warning(bindingError)
        return
      }
    }

    const editingId = postDraft.editingPostId
    const wasRejected = postDraft.editingStatus === 'rejected'
    const effectiveCoverAction: ForumCoverAction = postDraft.coverJpeg
      ? 'replace'
      : postDraft.coverAction === 'remove'
        ? 'remove'
        : 'keep'
    const plainKeepIds = postDraft.bodyFormat === 'plain'
      ? postDraft.plainKeepResources.map((item) => item.id)
      : []

    const signature = buildPostDraftSignature({
      editingPostId: editingId,
      coverAction: effectiveCoverAction,
      coverJpeg: postDraft.coverJpeg,
      categoryId: postDraft.categoryId,
      title,
      body: postDraft.body,
      bodyFormat: postDraft.bodyFormat,
      plainKeepIds,
      bindings: postDraft.bindings,
    })
    if (postDraft.lastSubmittedSignature && postDraft.lastSubmittedSignature !== signature) {
      postDraft.requestId = createForumRequestId()
    }
    postDraft.lastSubmittedSignature = signature
    const sessionKey = accountSessionKey.value
    postDraft.submitting = true
    postDraft.lastError = ''

    try {
      const media: Array<{slot: string; path: string}> = []
      for (const [slot, file] of Object.entries(postDraft.bindings.images)) {
        if (file?.path) media.push({slot, path: file.path})
      }
      if (postDraft.bindings.video?.path) {
        media.push({slot: 'video', path: postDraft.bindings.video.path})
      }

      const categoryId = postDraft.categoryId
      const blueprint = postDraft.bindings.blueprint?.mode === 'inline'
        ? {name: postDraft.bindings.blueprint.name, blueprintCode: postDraft.bindings.blueprint.blueprintCode || ''}
        : undefined
      const blueprintFilePath = postDraft.bindings.blueprint?.mode === 'file'
        ? postDraft.bindings.blueprint.file?.path
        : undefined
      const mod = buildModPayload()
      const modFilePath = postDraft.bindings.mod?.mode === 'file'
        ? postDraft.bindings.mod.file?.path
        : undefined
      const saveFilePath = postDraft.bindings.save?.path

      if (editingId > 0) {
        const result = await updateForumPost({
          postId: editingId,
          requestId: postDraft.requestId,
          categoryId,
          title,
          body: postDraft.body,
          bodyFormat: postDraft.bodyFormat,
          coverAction: effectiveCoverAction,
          coverJpeg: effectiveCoverAction === 'replace' ? postDraft.coverJpeg : undefined,
          blueprint,
          blueprintFilePath,
          mod,
          modFilePath,
          saveFilePath,
          keepResourceIds: plainKeepIds.length ? plainKeepIds : undefined,
          media,
        })
        if (accountSessionKey.value !== sessionKey) return
        notifyForumMutation()
        invalidatePublicPostCaches()
        invalidateMyPostCaches()
        authorProfileSnapshots.delete(currentUserId.value)
        if (entry === 'profile') {
          void loadMyOverview(true)
        }
        if (result.status === 'published') {
          message.success('修改已保存并生效')
          resetPostDraft()
          await openPostDetail(result.id || editingId, 0, false)
        } else {
          message.success(wasRejected ? '已重新提交审核，通过后将自动恢复公开' : '修改已提交审核，审核期间帖子暂不对其他用户显示')
          resetPostDraft()
          await openSelfProfile({section: 'posts', status: 'pending', resetStack: true, force: true})
        }
        return
      }

      const linkedDraftId = postDraft.localDraftId
      const result = await publishForumPost({
        requestId: postDraft.requestId,
        coverJpeg: postDraft.coverJpeg || undefined,
        categoryId,
        title,
        body: postDraft.body,
        bodyFormat: 'markdown',
        blueprint,
        blueprintFilePath,
        mod,
        modFilePath,
        saveFilePath,
        media,
      })

      if (accountSessionKey.value !== sessionKey) return
      notifyForumMutation()
      invalidateMyPostCaches()
      authorProfileSnapshots.delete(currentUserId.value)
      message.success('帖子已提交')
      if (linkedDraftId > 0) {
        void deleteForumLocalDraft(linkedDraftId).then(() => loadLocalDrafts(false)).catch(() => undefined)
      }
      if (result.id > 0) {
        categoryPostPages.get(buildCategoryPageCacheKey(0, false))?.pages.clear()
        categoryPostPages.get(buildCategoryPageCacheKey(categoryId, false))?.pages.clear()
        categoryPostPages.get(buildCategoryPageCacheKey(0, true))?.pages.clear()
        categoryPostPages.get(buildCategoryPageCacheKey(categoryId, true))?.pages.clear()
      }
      if (entry === 'profile') {
        void loadMyOverview(true)
        resetPostDraft()
        if (result.id > 0) {
          await openPublishedPostWithReview(result.id, title)
        } else {
          await openSelfProfile({resetStack: true, force: true})
        }
        return
      }
      resetPostDraft()
      selectedCategoryId.value = 0
      postsOnlyFeatured.value = false
      if (result.id > 0) {
        await openPublishedPostWithReview(result.id, title)
      } else {
        await loadPosts(1, true)
        if (accountSessionKey.value !== sessionKey) return
        openList(false)
      }
    } catch (error) {
      if (accountSessionKey.value !== sessionKey) return
      const text = formatErrorMessage(error)
      postDraft.lastError = text
      if (error instanceof ForumError && error.reason === 'conflict') {
        postDraft.requestId = createForumRequestId()
      }
      if (error instanceof ForumError && error.reason === 'categoryDisabled') {
        void loadCategories(true)
      }
      message.error(text)
    } finally {
      if (accountSessionKey.value === sessionKey) postDraft.submitting = false
    }
  }

  // =============== 回复提交与失败重试 ===============
  async function submitReply(): Promise<void> {
    const postId = currentPostId.value
    if (!postId || replyDraft.submitting || detailPrivateMeta.value) return
    if (!replyDraft.body.trim()) {
      message.warning('请输入回复内容')
      return
    }
    if (Array.from(replyDraft.body).length > 2000) {
      message.warning('回复正文不能超过 2,000 个字符')
      return
    }
    const bindingError = validateDraftBindings(replyDraft.body, replyDraft.bindings, false)
    if (bindingError) {
      message.warning(bindingError)
      return
    }

    const signature = buildReplyDraftSignature(postId, replyDraft.body, replyDraft.bindings)
    if (replyDraft.lastSubmittedSignature && replyDraft.lastSubmittedSignature !== signature) {
      replyDraft.requestId = createForumRequestId()
    }
    replyDraft.lastSubmittedSignature = signature
    replyDraft.submitting = true
    replyDraft.lastError = ''

    try {
      const images = Object.entries(replyDraft.bindings.images)
        .filter(([, file]) => Boolean(file?.path))
        .map(([slot, file]) => ({slot, path: file.path}))

      const reply = await publishForumReply({
        postId,
        requestId: replyDraft.requestId,
        body: replyDraft.body,
        bodyFormat: 'markdown',
        images,
      })

      message.success('回复已发送')
      if (reply.id > 0) {
        notifyForumMutation()
        invalidatePublicPostCaches()
        invalidateMyPostCaches()
        authorProfileSnapshots.delete(currentUserId.value)
        if (entry === 'forum' && viewMode.value === 'list') void loadPosts()
      }
      resetReplyDraft()
      await Promise.all([loadPostDetail(postId, true), loadReplies(postId, repliesPage.value)])
    } catch (error) {
      const text = formatErrorMessage(error)
      replyDraft.lastError = text
      if (error instanceof ForumError && error.reason === 'conflict') {
        replyDraft.requestId = createForumRequestId()
      }
      message.error(text)
    } finally {
      replyDraft.submitting = false
    }
  }

  // =============== 举报处理 ===============
  function openReport(target: ForumReportTarget): void {
    reportTarget.value = target
    reportModalOpen.value = true
  }

  async function submitReport(reason: string): Promise<void> {
    if (!reportTarget.value || reportSubmitting.value) return
    reportSubmitting.value = true
    try {
      await reportForumTarget(reportTarget.value.targetType, reportTarget.value.targetId, reason)
      message.success('举报已提交，感谢你的反馈')
      reportModalOpen.value = false
      reportTarget.value = null
    } catch (error) {
      message.error(formatErrorMessage(error))
    } finally {
      reportSubmitting.value = false
    }
  }

  // =============== 游戏资源复用（蓝图/存档/模组） ===============
  async function handleResourceError(error: unknown): Promise<void> {
    if (error instanceof ForumError && error.reason === 'notFound') {
      message.warning('该资源已下架或不可用，已为你刷新最新状态。')
      if (currentPostId.value > 0) {
        await refreshCurrentDetail()
      }
      return
    }
    if (error instanceof ForumError && error.reason === 'importConflict') {
      message.warning(error.message)
      return
    }
    message.error(formatErrorMessage(error))
  }

  async function handleCopyBlueprint(resource: ForumResource): Promise<void> {
    const key = `${resource.id}:copy-blueprint`
    if (busyResourceAction.value) return
    busyResourceAction.value = key
    try {
      const result = await fetchForumBlueprintCode(resource.id)
      await navigator.clipboard.writeText(result.blueprintCode)
      message.success(`已复制蓝图「${result.name}」的编码`)
    } catch (error) {
      await handleResourceError(error)
    } finally {
      busyResourceAction.value = ''
    }
  }

  async function handleImportBlueprint(resource: ForumResource): Promise<void> {
    const key = `${resource.id}:import-blueprint`
    if (busyResourceAction.value) return
    busyResourceAction.value = key
    try {
      const result = await importForumBlueprint(resource.id)
      message.success(result.message || `蓝图「${result.name}」已导入资源库`)
    } catch (error) {
      await handleResourceError(error)
    } finally {
      busyResourceAction.value = ''
    }
  }

  async function handleImportSave(resource: ForumResource): Promise<void> {
    const key = `${resource.id}:import-save`
    if (busyResourceAction.value) return
    busyResourceAction.value = key
    try {
      const result = await importForumSave(resource.id)
      message.success(result.message || `存档「${result.name}」已导入`)
    } catch (error) {
      await handleResourceError(error)
    } finally {
      busyResourceAction.value = ''
    }
  }

  async function handleImportMod(resource: ForumResource): Promise<void> {
    const key = `${resource.id}:import-mod`
    if (busyResourceAction.value) return
    busyResourceAction.value = key
    try {
      const result = await importForumMod(resource.id)
      message.success(result.message || `模组「${result.name}」已导入本地库`)
    } catch (error) {
      await handleResourceError(error)
    } finally {
      busyResourceAction.value = ''
    }
  }

  async function handleOpenThunderstore(resource: ForumResource): Promise<void> {
    const key = `${resource.id}:open-thunderstore`
    if (busyResourceAction.value) return
    busyResourceAction.value = key
    try {
      const latest = await verifyForumResource(resource.id)
      if (!latest.namespace || !latest.packageName) {
        message.warning('该模组资源缺少 Thunderstore 包坐标信息')
        return
      }
      setPendingForumModTarget({
        namespace: latest.namespace,
        packageName: latest.packageName,
        version: latest.version || undefined,
        url: latest.url || undefined,
      })
      await router.push('/dysonSphere/mod')
    } catch (error) {
      await handleResourceError(error)
    } finally {
      busyResourceAction.value = ''
    }
  }

  // =============== 会话与外部导航协同 ===============
  function consumeReviewTarget(): boolean {
    if (entry !== 'forum') return false
    const target = forumReviewTarget.value
    if (!active || !target) return false
    forumReviewTarget.value = null
    if (target.sessionKey === accountSessionKey.value) {
      void openPostDetail(target.postId, target.replyId)
      return true
    }
    return false
  }

  function consumeAuthorTarget(): boolean {
    if (entry !== 'forum') return false
    const target = forumAuthorTarget.value
    if (!active || !target) return false
    forumAuthorTarget.value = null
    if (target.sessionKey === accountSessionKey.value) {
      void openAuthorProfile(target.authorId)
      return true
    }
    return false
  }

  function consumeSelfStudioTarget(): boolean {
    if (entry !== 'profile') return false
    const target = forumSelfStudioTarget.value
    if (!active || !target) return false
    forumSelfStudioTarget.value = null
    if (target.sessionKey === accountSessionKey.value) {
      void openSelfProfile({
        section: target.section,
        status: target.status,
        resetStack: true,
        force: target.force ?? true,
      })
      return true
    }
    return false
  }

  watch(forumReviewTarget, consumeReviewTarget, {flush: 'post'})
  watch(forumAuthorTarget, consumeAuthorTarget, {flush: 'post'})
  watch(forumSelfStudioTarget, consumeSelfStudioTarget, {flush: 'post'})

  onMounted(() => {
    active = true
  })

  onActivated(() => {
    active = true
    const mutated = lastSyncedMutationRevision !== forumMutationRevision.value
    if (mutated) {
      lastSyncedMutationRevision = forumMutationRevision.value
      invalidatePublicPostCaches()
      invalidateMyPostCaches()
      authorProfileSnapshots.clear()
    }

    if (entry === 'forum') {
      const handledReview = consumeReviewTarget()
      const handledAuthor = consumeAuthorTarget()
      if (handledReview || handledAuthor) return
      if (viewMode.value === 'detail' && detailReviewWaiting.value && detailReviewWaiting.value.postId === currentPostId.value && detailReviewWaiting.value.phase === 'polling') {
        void retryPostReviewCheck()
        return
      }
      if (viewMode.value === 'list' && (mutated || (!categoriesLoading.value && !postsLoading.value))) {
        void refreshList(mutated)
      } else if (mutated && viewMode.value === 'detail' && currentPostId.value > 0) {
        void refreshCurrentDetail()
      } else if (mutated && viewMode.value === 'author' && currentAuthorId.value > 0) {
        void Promise.all([
          loadAuthorProfile(currentAuthorId.value, true),
          loadAuthorPosts(authorPostsPage.value, true),
        ])
      }
      return
    }

    const handledSelfTarget = consumeSelfStudioTarget()
    if (handledSelfTarget) return
    if (viewMode.value === 'detail' && detailReviewWaiting.value && detailReviewWaiting.value.postId === currentPostId.value && detailReviewWaiting.value.phase === 'polling') {
      void retryPostReviewCheck()
      return
    }
    if (viewMode.value === 'author' && isOwnAuthorProfile.value) {
      if (mutated) {
        void refreshSelfStudio()
      } else if (!authorProfileLoading.value && !myOverviewLoading.value && !myPostsLoading.value && !localDraftsLoading.value) {
        if (!authorProfile.value && currentUserId.value > 0) {
          void openSelfProfile({resetStack: true, force: false})
        } else {
          void Promise.all([
            loadAuthorProfile(currentUserId.value, false),
            loadMyOverview(false),
            loadLocalDrafts(false),
            mySection.value === 'posts' ? loadMyPosts(myPostsPage.value, false) : Promise.resolve(),
          ])
        }
      }
    } else if (mutated && viewMode.value === 'detail' && currentPostId.value > 0) {
      void refreshCurrentDetail()
    } else if (mutated && viewMode.value === 'author' && currentAuthorId.value > 0) {
      void Promise.all([
        loadAuthorProfile(currentAuthorId.value, true),
        loadAuthorPosts(authorPostsPage.value, true),
      ])
    }
  })
  onDeactivated(() => {
    active = false
    clearReviewPollTimer()
  })

  watch(accountSessionKey, (nextKey, prevKey) => {
    if (nextKey === prevKey) return
    stopReviewPolling(true)
    clearDebounceTimers()
    categoryPostPages.clear()
    authorProfileSnapshots.clear()
    myStatusPostPages.clear()
    myPostsRenderedKey = ''
    myPostsLoadedQueryKey = ''
    localDraftsLoaded = false
    postsSequence++
    detailSequence++
    repliesSequence++
    authorProfileSequence++
    authorPostsSequence++
    myPostsSequence++
    myOverviewSequence++
    localDraftsSequence++
    editDetailSequence++
    myTitlesSequence++
    navStack.value = []

    categories.value = []
    categoriesLoading.value = false
    posts.value = []
    postsLoading.value = false
    postsTotal.value = 0
    postsError.value = ''
    postDetail.value = null
    detailPrivateMeta.value = null
    detailLoading.value = false
    detailError.value = ''
    replies.value = []
    repliesTotal.value = 0
    repliesError.value = ''
    repliesLoading.value = false
    focusedReplyId.value = 0
    selectedCategoryId.value = 0
    postsSearch.value = ''
    postsOnlyFeatured.value = false
    postsPage.value = 1
    currentPostId.value = 0

    currentAuthorId.value = 0
    authorProfile.value = null
    authorProfileLoading.value = false
    authorProfileError.value = ''
    authorPosts.value = []
    authorPostsTotal.value = 0
    authorPostsPage.value = 1
    authorPostsLoading.value = false
    authorPostsError.value = ''
    authorSearch.value = ''
    authorSort.value = 'latest'
    authorBannerMutating.value = false

    mySection.value = 'posts'
    myStatus.value = 'all'
    mySearch.value = ''
    myPosts.value = []
    myPostsTotal.value = 0
    myPostsPage.value = 1
    myPostsLoading.value = false
    myPostsError.value = ''
    myOverview.value = null
    myOverviewLoading.value = false
    deletingPostId.value = 0
    localDrafts.value = []
    localDraftsLoading.value = false
    myTitleCenter.value = null
    myTitlesLoading.value = false
    myTitlesError.value = ''
    myTitlesUnsupported.value = false
    titleDrawerOpen.value = false
    equippingTitleCode.value = null

    reportModalOpen.value = false
    reportTarget.value = null
    viewMode.value = entry === 'profile' ? 'author' : 'list'
    postDraft.submitting = false
    postDraft.savingDraft = false
    resetPostDraft()
    resetReplyDraft()
    lastSyncedMutationRevision = forumMutationRevision.value
    if (nextKey) {
      if (entry === 'profile') {
        const hasPendingTarget = forumSelfStudioTarget.value?.sessionKey === nextKey
        if (!hasPendingTarget && currentUserId.value > 0) {
          void openSelfProfile({resetStack: true, force: false})
        }
      } else {
        void refreshList(false)
      }
    }
  }, {immediate: true})

  // 说明：当账号昵称或头像在主页行内或账号弹窗更新时，同步刷新当前本人档案缓存，避免远端视图缓存短暂显示旧资料。
  watch(
    () => [accountUser.value?.ID, accountUser.value?.nickName, accountUser.value?.headerImg] as const,
    ([userId, nickName, headerImg]) => {
      if (!userId) return
      const currentProfile = authorProfile.value && authorProfile.value.authorId === userId
        ? authorProfile.value
        : authorProfileSnapshots.get(userId) ?? null
      if (!currentProfile) return
      const nextNick = nickName || currentProfile.nickName
      const nextAvatar = headerImg ?? currentProfile.avatar
      if (nextNick !== currentProfile.nickName || nextAvatar !== currentProfile.avatar) {
        const updatedProfile = {
          ...currentProfile,
          nickName: nextNick,
          avatar: nextAvatar,
        }
        authorProfileSnapshots.set(userId, updatedProfile)
        if (authorProfile.value && authorProfile.value.authorId === userId) {
          authorProfile.value = updatedProfile
        }
      }
    },
  )

  if (entry === 'profile') {
    watch(currentUserId, (userId) => {
      if (userId > 0 && isAuthenticated.value && viewMode.value === 'author' && currentAuthorId.value === 0) {
        void openSelfProfile({resetStack: true, force: false})
      }
    })
  }

  onBeforeUnmount(() => {
    stopReviewPolling(true)
    clearDebounceTimers()
    clearBindings(postDraft.bindings)
    clearBindings(replyDraft.bindings)
  })

  return {
    viewMode,
    backButtonLabel,
    showAuthorBack,
    isAuthenticated,
    currentUserId,
    isOwnPostDetail,
    isOwnAuthorProfile,
    hasRejectedPosts,
    categories,
    enabledCategories,
    categoriesLoading,
    selectedCategoryId,
    postsSearch,
    postsOnlyFeatured,
    posts,
    postsTotal,
    postsPage,
    postsPageSize,
    postsLoading,
    postsError,
    currentPostId,
    recentPosts,
    postDetail,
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
    currentAuthorId,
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
    deletingPostId,
    localDrafts,
    localDraftsLoading,
    myTitleCenter,
    myTitlesLoading,
    myTitlesError,
    myTitlesUnsupported,
    titleDrawerOpen,
    equippingTitleCode,
    postDraft,
    replyDraft,
    busyResourceAction,
    reportModalOpen,
    reportTarget,
    reportSubmitting,
    refreshList,
    selectCategory,
    setPostsOnlyFeatured,
    togglePostsOnlyFeatured,
    setPostsSearch,
    submitPostsSearch,
    changePostsPage,
    openList,
    openPostDetail,
    openPrivatePostDetail,
    retryPostReviewCheck,
    switchRecentPost,
    closeRecentPost,
    closeOtherRecentTabs,
    refreshCurrentDetail,
    loadReplies,
    changeRepliesPage,
    openAuthorProfile,
    openSelfProfile,
    loadAuthorProfile,
    loadAuthorPosts,
    setAuthorSearch,
    setAuthorSort,
    changeAuthorPostsPage,
    uploadMyProfileBanner,
    deleteMyProfileBanner,
    handleSelfProfileUpdated,
    loadMyTitles,
    openTitleDrawer,
    equipTitle,
    refreshSelfStudio,
    selectSelfStudioFilter,
    loadMyOverview,
    loadMyPosts,
    loadLocalDrafts,
    setMySection,
    setMyStatus,
    setMySearch,
    changeMyPostsPage,
    deleteMyPost,
    saveCurrentDraft,
    openLocalDraft,
    deleteDraft,
    openCompose,
    openEditPost,
    removePlainKeepResource,
    backToList,
    goBack,
    resetPostDraft,
    resetReplyDraft,
    submitPost,
    submitReply,
    openReport,
    submitReport,
    handleCopyBlueprint,
    handleImportBlueprint,
    handleImportSave,
    handleImportMod,
    handleOpenThunderstore,
  }
}

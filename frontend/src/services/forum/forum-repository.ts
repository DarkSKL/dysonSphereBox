import {fetchCommunityProfile} from '../community/community'
import {marketRepository} from '../community/market'
import {useMutation, useQueries} from '@tanstack/vue-query'
import {computed, reactive, shallowRef, watch} from 'vue'
import {accountSessionKey, accountUser} from '../system/account'
import type {ForumModerationTargetType} from '../../types/cocreator'
import type {
  ForumAuthorProfile, ForumFavoritePostPage, ForumMyOverview, ForumMyPostDetail, ForumMyPostSummary,
  ForumPage, ForumPostDetail, ForumPostShareResult, ForumPostSummary, ForumPostSurvey, ForumReply, ForumTitleBadge,
} from '../../types/forum'
import * as api from './forum'
import {queryClient, scopedQueries} from '../query'
import {refreshStudioOverview} from '../community/studio-repository'

// 查询键包含已验证会话，公共帖子与作者私读详情各有独立条目。
const resource = scopedQueries('forum', accountSessionKey, true)

export type PostsKey = readonly [categoryId: number, authorId: number, keyword: string, featured: boolean,
  sort: '' | NonNullable<api.FetchForumPostsInput['sort']>, page: number, size: number]
export type MyPostsKey = readonly [status: NonNullable<api.FetchForumMyPostsInput['status']>,
  keyword: string, page: number, size: number]
export type MyFavoritesKey = readonly [page: number, pageSize: number, categoryId: number, keyword: string]
export type PostBundleKey = readonly [postId: number, page: number, size: number, recordView: boolean]
export type RepliesKey = readonly [postId: number, page: number, size: number]
export type ReplyChildrenKey = readonly [postId: number, replyId: number, page: number, size: number]

/** 论坛实体和分页视图的共享查询，查询键保留完整筛选与分页语义。 */
export const forumRepository = {
  bundle: resource('bundle', ([id, page, size, recordView]: PostBundleKey, force, snapshotOnly) =>
    api.fetchForumPostBundle(id, page, size, recordView, force, snapshotOnly)),
  recentByPost: resource('recent-by-post', (_: number): Promise<ForumPostSummary[]> => Promise.resolve([])),
  profileOverview: resource('profile-overview', ([status, , page, size]: MyPostsKey, force, snapshotOnly) =>
    fetchCommunityProfile(page, size, status, force, snapshotOnly)),
  categories: resource('categories', (_: true, force, snapshotOnly) => api.fetchForumCategories(force, snapshotOnly)),
  coverPresets: resource('cover-presets', (_: true, force, snapshotOnly) => api.fetchForumCoverPresets(force, snapshotOnly)),
  limits: resource('limits', (_: true, force, snapshotOnly) => api.fetchForumLimits(force, snapshotOnly)),
  authors: resource('author', api.fetchForumAuthorProfile),
  posts: resource('posts', ([categoryId, authorId, keyword, onlyFeatured, sort, page, pageSize]: PostsKey, force, snapshotOnly) =>
    api.fetchForumPosts({categoryId, authorId, keyword, onlyFeatured, sort: sort || undefined, page, pageSize, force, snapshotOnly})),
  detail: resource('detail', api.fetchForumPostDetail),
  replies: resource('replies', ([postId, page, size]: RepliesKey, force, snapshotOnly) => api.fetchForumReplies(postId, page, size, force, snapshotOnly)),
  replyChildren: resource('reply-children', ([postId, replyId, page, size]: ReplyChildrenKey, force, snapshotOnly) =>
    api.fetchForumReplyChildren(postId, replyId, page, size, force, snapshotOnly)),
  myPosts: resource('my-posts', ([status, keyword, page, pageSize]: MyPostsKey, force, snapshotOnly) =>
    api.fetchForumMyPosts({status, keyword, page, pageSize, force, snapshotOnly})),
  myFavorites: resource('my-favorites', ([page, pageSize, categoryId, keyword]: MyFavoritesKey, force, snapshotOnly) =>
    api.fetchForumMyFavorites({page, pageSize, categoryId, keyword, force, snapshotOnly})),
  myDetail: resource('my-detail', api.fetchForumMyPostDetail),
  overview: resource('overview', (_: true, force, snapshotOnly) => api.fetchForumMyOverview(force, snapshotOnly)),
  titles: resource('titles', (_: true, force, snapshotOnly) => api.fetchForumMyTitles(force, snapshotOnly)),
  titleStyles: resource('title-styles', (_: true, force, snapshotOnly) => api.fetchForumTitleStylesheet(force, snapshotOnly)),
  drafts: resource('drafts', (_: true) => api.listForumLocalDrafts()),
}

/** 提取事件中的实际分页筛选，按 Go 的默认值归一化当前查询键。 */
export function matchesForumPage(
  target: string, key: PostsKey | MyPostsKey | MyFavoritesKey | RepliesKey,
): boolean {
  const [id, query] = target.split('?', 2)
  const current = new URLSearchParams(query)
  const expected = new URLSearchParams()
  if (key.length === 7) {
    const [category, author, keyword, featured, sort, page, size] = key
    if (category) expected.set('categoryId', String(category))
    if (author) expected.set('authorId', String(author))
    if (keyword) expected.set('keyword', keyword)
    if (featured) expected.set('onlyFeatured', 'true')
    if (sort && sort !== 'latest') expected.set('sort', sort)
    expected.set('page', String(page))
    expected.set('pageSize', String(size))
  } else if (key.length === 4) {
    if (typeof key[0] === 'number') {
      const [page, size, categoryId, keyword] = key
      if (categoryId) expected.set('categoryId', String(categoryId))
      if (keyword) expected.set('keyword', keyword)
      expected.set('page', String(page))
      expected.set('pageSize', String(size))
    } else {
      const [status, keyword, page, size] = key
      if (status !== 'all') expected.set('status', status)
      if (keyword) expected.set('keyword', keyword)
      expected.set('page', String(page))
      expected.set('pageSize', String(size))
    }
  } else {
    const [post, page, size] = key
    if (id !== String(post)) return false
    expected.set('page', String(page))
    expected.set('pageSize', String(size))
  }
  current.sort()
  expected.sort()
  return current.toString() === expected.toString()
}

/** 已打开的阅读视图可以保留下架前的正文，后续访问使用共享查询的正常结果。 */
export function useRetainedForumDetail() {
  const retained = shallowRef<ForumPostDetail | null>(null)
  const retainedPrivate = shallowRef<ForumMyPostDetail | null>(null)
  const release = () => {
    retained.value = null
    retainedPrivate.value = null
  }
  watch(accountSessionKey, release, {flush: 'sync'})
  return {
    data: computed(() => retainedPrivate.value ?? retained.value),
    privateData: computed(() => retainedPrivate.value),
    retainPrivate(detail: ForumMyPostDetail) { retainedPrivate.value = detail },
    retain(detail: ForumPostDetail) { retained.value = detail },
    release,
  }
}

/** 从共享查询移除已确认不可见的详情，避免后来打开该详情时复用旧数据。 */
export function forgetForumDetail(postId: number, privateDetail: boolean): void {
  queryClient.removeQueries((privateDetail ? forumRepository.myDetail : forumRepository.detail).filter(postId))
}

interface Attribution {
  authorId: number
  authorName: string
  authorAvatar?: string
  authorTitle?: ForumTitleBadge | null
}

function authorIdentity(authorId: number, profile?: ForumAuthorProfile, ownTitle?: ForumTitleBadge | null) {
  const user = accountUser.value?.ID === authorId ? accountUser.value : null
  return {
    name: user?.nickName || profile?.nickName,
    avatar: user?.headerImg ?? profile?.avatar,
    title: user && ownTitle !== undefined ? ownTitle : profile ? profile.equippedTitle ?? null : undefined,
  }
}

/** 头像、昵称和佩戴头衔由作者档案派生，本人账号资料以已验证会话为准。 */
export function useForumAuthor(authorId: () => number | undefined, enabled?: () => boolean) {
  const query = forumRepository.authors.use(() => authorId() || undefined, enabled)
  const titles = forumRepository.titles.use(() => true, () => false)
  const profile = computed(() => {
    const data = query.data.value
    if (!data || data.authorId !== authorId()) return null
    const center = data.authorId === accountUser.value?.ID ? titles.data.value : undefined
    const identity = authorIdentity(data.authorId, data, center ? center.equippedTitle ?? null : undefined)
    return {...data, nickName: identity.name ?? data.nickName, avatar: identity.avatar ?? data.avatar,
      equippedTitle: identity.title, level: center?.level ?? data.level}
  })
  return {profile, loading: query.isLoading, error: query.error}
}

/** 将页面上的署名关联到共享作者实体。观察已有档案，列表读取不会逐作者发请求。 */
export function useForumAttribution<T extends Attribution>(rows: () => readonly T[]) {
  const ids = computed(() => [...new Set(rows().map((row) => row.authorId).filter((id) => id > 0))])
  const queries = useQueries({queries: computed(() => ids.value.map((id) => forumRepository.authors.options(id, false)))}, queryClient)
  const titles = forumRepository.titles.use(() => true, () => false)
  return computed<T[]>(() => {
    const profiles = new Map(queries.value.flatMap(({data}) => data ? [[data.authorId, data] as const] : []))
    const center = titles.data.value
    return rows().map((row) => {
      const identity = authorIdentity(row.authorId, profiles.get(row.authorId), center ? center.equippedTitle ?? null : undefined)
      return {...row, authorName: identity.name || row.authorName, authorAvatar: identity.avatar ?? row.authorAvatar,
        authorTitle: identity.title === undefined ? row.authorTitle : identity.title}
    })
  })
}

/** 发帖审核状态或内容变化会影响列表成员、统计、成长和目标详情。 */
export function refreshForumContent(postId = 0, visibility: 'unchanged' | 'private' | 'deleted' = 'unchanged'): void {
  const repo = forumRepository
  refreshStudioOverview()
  if (visibility !== 'unchanged') {
    void hidePublicPost(postId)
  } else {
    void repo.posts.refresh()
  }
  void repo.myFavorites.refresh()
  // 本人主页的分页与统计由聚合接口投影，禁用自动请求的已订阅视图也需要写后回读。
  void repo.profileOverview.refresh()
  void repo.myPosts.refresh(undefined, query => query.queryKey[3] !== undefined, true)
  void repo.overview.refresh(true, undefined, true)
  void repo.titles.refresh()
  const self = accountUser.value?.ID
  if (self) void repo.authors.refresh(self, undefined, true)
  if (postId > 0) {
    // 只使旧聚合查询失效，不因作者操作重放计次阅读。
    void repo.bundle.refresh(undefined, query => (query.queryKey[3] as PostBundleKey | undefined)?.[0] === postId)
    if (visibility === 'unchanged') void repo.detail.refresh(postId, undefined, true)
    if (visibility === 'deleted') void queryClient.resetQueries(repo.myDetail.filter(postId))
    else void repo.myDetail.refresh(postId)
    const scope = accountSessionKey.value
    void repo.replies.refresh(undefined, (query) => {
      const key = query.queryKey[3]
      return query.queryKey[1] === scope && Array.isArray(key) && key[0] === postId
    }, true)
    void repo.replyChildren.refresh(undefined, (query) => {
      const key = query.queryKey[3]
      return query.queryKey[1] === scope && Array.isArray(key) && key[0] === postId
    })
  }
}

/** 封面、佩戴和内容写入在服务成功后统一更新仓库。 */
export const forumActions = {
  report: api.reportForumTarget,
  createShare: createShare,
  async uploadBanner(fileName: string, content: string): Promise<void> {
    const scope = accountSessionKey.value
    const result = await api.uploadForumMyBanner(fileName, content)
    if (scope === accountSessionKey.value) await syncBanner(result.banner)
  },
  async deleteBanner(): Promise<void> {
    const scope = accountSessionKey.value
    const result = await api.deleteForumMyBanner()
    if (scope === accountSessionKey.value) await syncBanner(result.banner || '')
  },
  async equipTitle(code: string) {
    const titles = forumRepository.titles
    const key = titles.keyOf(true)
    const result = await api.equipForumMyTitle(code)
    if (key[1] !== accountSessionKey.value) return result
    await queryClient.cancelQueries(titles.filter(true))
    if (key[1] === accountSessionKey.value) {
      queryClient.setQueryData(key, result)
      const id = accountUser.value?.ID
      if (id) void forumRepository.authors.refresh(id)
      void forumRepository.titleStyles.refresh()
      refreshStudioOverview()
    }
    return result
  },
  async publishPost(payload: api.PublishForumPostPayload) {
    const scope = accountSessionKey.value
    const result = await api.publishForumPost(payload)
    if (scope === accountSessionKey.value) refreshForumContent()
    return result
  },
  async updatePost(payload: api.UpdateForumPostPayload) {
    const scope = accountSessionKey.value
    const result = await api.updateForumPost(payload)
    if (scope === accountSessionKey.value) {
      refreshForumContent(payload.postId, result.status === 'published' ? 'unchanged' : 'private')
    }
    return result
  },
  /** 下架立即移除公开投影，保留作者详情及编辑权限。 */
  async withdrawPost(id: number): Promise<void> {
    const scope = accountSessionKey.value
    await api.withdrawForumPost(id)
    if (scope === accountSessionKey.value) refreshForumContent(id, 'private')
  },
  /** 重新上架后回读公开列表、作者视图与创作台。 */
  async restorePost(id: number): Promise<void> {
    const scope = accountSessionKey.value
    await api.restoreForumPost(id)
    if (scope === accountSessionKey.value) refreshForumContent(id)
  },
  /** 删除成功后同时清空公开与私有详情。 */
  async deletePost(id: number): Promise<void> {
    const scope = accountSessionKey.value
    await api.deleteForumPost(id)
    if (scope === accountSessionKey.value) refreshForumContent(id, 'deleted')
  },
  async publishReply(payload: api.PublishForumReplyPayload) {
    const scope = accountSessionKey.value
    const result = await api.publishForumReply(payload)
    const pendingReview = !result.id || (Boolean(result.review?.status) && result.review?.status !== 'approved')
    if (scope === accountSessionKey.value && !pendingReview) {
      refreshForumContent(payload.postId)
    }
    return result
  },
  async deleteReply(postId: number, replyId: number) {
    const scope = accountSessionKey.value
    const result = await api.deleteForumReply(postId, replyId)
    if (scope === accountSessionKey.value) refreshForumContent(postId)
    return result
  },
  async setPostFeatured(postId: number, featured: boolean): Promise<void> {
    const scope = accountSessionKey.value
    await api.setForumPostFeatured(postId, featured)
    if (scope === accountSessionKey.value) {
      // 成功回执后先同步本地详情投影，避免后台刷新完成前按钮先解锁导致按旧 isFeatured 重发同方向操作。
      queryClient.setQueryData<ForumPostDetail | undefined>(
        forumRepository.detail.keyOf(postId),
        (prev) => (prev ? {...prev, isFeatured: featured} : prev),
      )
      queryClient.setQueryData<ForumMyPostDetail | undefined>(
        forumRepository.myDetail.keyOf(postId),
        (prev) => (prev ? {...prev, isFeatured: featured} : prev),
      )
      void forumRepository.posts.refresh()
      void forumRepository.detail.refresh(postId)
      void forumRepository.myDetail.refresh(postId)
      void forumRepository.myPosts.refresh()
      void forumRepository.authors.refresh()
      refreshStudioOverview()
    }
  },
  async hideTarget(targetType: ForumModerationTargetType, targetId: number, reason: string, postId?: number): Promise<void> {
    const scope = accountSessionKey.value
    await api.hideForumTarget(targetType, targetId, reason)
    if (scope !== accountSessionKey.value) return
    if (targetType === 'post') {
      refreshForumContent(targetId, 'private')
    } else if (postId) {
      refreshForumContent(postId)
    } else {
      // 单独的回复条目可能只有回复 ID，交给活动查询重读父帖与回复。
      refreshForumContent()
      void forumRepository.detail.refresh()
      void forumRepository.replies.refresh()
      void forumRepository.replyChildren.refresh()
    }
    void forumRepository.authors.refresh()
  },
  async withdrawReplyByModerator(postId: number, replyId: number, reason: string): Promise<void> {
    const scope = accountSessionKey.value
    await api.withdrawForumReplyByModerator(postId, replyId, reason)
    if (scope === accountSessionKey.value) {
      refreshForumContent(postId)
      void forumRepository.authors.refresh()
    }
  },
  async saveDraft(payload: api.SaveForumLocalDraftPayload) {
    const scope = accountSessionKey.value
    const draft = await api.saveForumLocalDraft(payload)
    if (scope === accountSessionKey.value) void forumRepository.drafts.refresh()
    return draft
  },
  async deleteDraft(id: number): Promise<void> {
    const scope = accountSessionKey.value
    await api.deleteForumLocalDraft(id)
    if (scope === accountSessionKey.value) void forumRepository.drafts.refresh()
  },
}

// =============== 分享写入 ===============
// 说明：同一会话同一帖子只复用已在途的请求，每次重新开启分享时仍由服务端复核可见性。
const pendingShares = new Map<string, Promise<ForumPostShareResult>>()

function createShare(postId: number): Promise<ForumPostShareResult> {
  const key = JSON.stringify([accountSessionKey.value, postId])
  const previous = pendingShares.get(key)
  if (previous) return previous
  const request = api.createForumPostShare(postId).finally(() => pendingShares.delete(key))
  pendingShares.set(key, request)
  return request
}

/** 分享浮层订阅写入状态，关闭时释放其当前回执。 */
export function useForumPostShare() {
  return useMutation({mutationFn: forumActions.createShare, gcTime: 0, networkMode: 'always'}, queryClient)
}

async function syncBanner(banner: string): Promise<void> {
  const id = accountUser.value?.ID
  if (!id) return
  const authors = forumRepository.authors
  const key = authors.keyOf(id)
  await queryClient.cancelQueries(authors.filter(id))
  if (key[1] !== accountSessionKey.value) return
  queryClient.setQueryData<ForumAuthorProfile>(key, (current) => current && {...current, banner})
  void authors.refresh(id)
}

async function hidePublicPost(id: number): Promise<void> {
  const publicLists = forumRepository.posts.filter()
  const detail = forumRepository.detail.filter(id)
  const scope = accountSessionKey.value
  // 下架回执已确认公开不可见，先清除该帖，再由服务端重新计算分页和总数。
  void queryClient.resetQueries(detail)
  await queryClient.cancelQueries(publicLists)
  if (scope !== accountSessionKey.value) return
  queryClient.setQueriesData<ForumPage<ForumPostSummary>>(publicLists, (page) => {
    if (!page?.list?.some((post) => post.id === id)) return page
    return {...page, list: page.list.filter((post) => post.id !== id)}
  })
  await forumRepository.posts.refresh()
}


// 互动按会话、目标和操作防止重复提交；不同目标仍可独立请求。
type InteractionKind = 'post-like' | 'favorite' | 'reply-like' | 'survey'
const pendingInteractions = reactive(new Set<string>())
function interactionKey(kind: InteractionKind, id: number, scope = accountSessionKey.value): string {
  return JSON.stringify([scope, kind, id])
}

export function forumInteractionPending(kind: InteractionKind, id: number): boolean {
  return pendingInteractions.has(interactionKey(kind, id))
}

/** 只更新命中目标的行，保留各页筛选成员和排序。 */
function updateRow<T extends {id: number}>(row: T, id: number, update: (row: T) => T): T {
  return row.id === id ? update(row) : row
}

type PostInteractionPatch = Partial<Pick<ForumPostSummary, 'viewCount' | 'likeCount' | 'liked' | 'favoriteCount' | 'favorited'>>
type ReplyLikePatch = Pick<ForumReply, 'liked' | 'likeCount'>

function patchPost(postId: number, patch: (row: ForumPostSummary) => PostInteractionPatch): void {
  const repo = forumRepository
  const update = <T extends ForumPostSummary>(row: T): T => updateRow(row, postId, (value) => ({...value, ...patch(value)}))
  queryClient.setQueriesData<ForumPostDetail>(repo.detail.filter(postId), (row) => row && update(row))
  queryClient.setQueriesData<ForumMyPostDetail>(repo.myDetail.filter(postId), (row) => row && update(row))
  queryClient.setQueriesData<ForumPage<ForumPostSummary>>(repo.posts.filter(), (page) => page && ({...page, list: page.list.map(update)}))
  queryClient.setQueriesData<ForumPage<ForumMyPostSummary>>(repo.myPosts.filter(), (page) => page && ({...page, list: page.list.map(update)}))
  queryClient.setQueriesData<ForumFavoritePostPage>(repo.myFavorites.filter(), (page) => page && ({
    ...page, list: page.list.map((item) => item.post?.id === postId ? {...item, post: update(item.post)} : item),
  }))
  queryClient.setQueriesData<ForumAuthorProfile>(repo.authors.filter(), (profile) => profile?.coCreator ? ({
    ...profile, coCreator: {...profile.coCreator, pinnedPosts: profile.coCreator.pinnedPosts.map(update)},
  }) : profile)
}

/** 串行化同一个收集表的填报与开关，回执只更新命中的共享详情对象。 */
export async function writeForumSurvey(
  postId: number, surveyId: number, submit: () => Promise<ForumPostSurvey>,
): Promise<boolean> {
  const scope = accountSessionKey.value
  const key = interactionKey('survey', surveyId, scope)
  if (!scope || pendingInteractions.has(key)) return false
  pendingInteractions.add(key)
  const repo = forumRepository
  const detail = repo.detail.filter(postId)
  const myDetail = repo.myDetail.filter(postId)
  const bundle = {
    ...repo.bundle.filter(),
    predicate: ({queryKey}: {queryKey: readonly unknown[]}) => (queryKey[3] as PostBundleKey | undefined)?.[0] === postId,
  }
  try {
    const result = await submit()
    if (scope !== accountSessionKey.value || result.id !== surveyId) return false
    await Promise.all([queryClient.cancelQueries(detail), queryClient.cancelQueries(myDetail), queryClient.cancelQueries(bundle)])
    if (scope !== accountSessionKey.value) return false
    const patch = <T extends ForumPostDetail | ForumMyPostDetail>(row: T): T => {
      if (!row.surveys?.some(survey => survey.id === surveyId)) return row
      return {
        ...row,
        surveys: row.surveys.map(survey => survey.id === surveyId ? result : survey),
        bodyBlocks: row.bodyBlocks?.map(block => block.type === 'survey' && block.surveyId === surveyId
          ? {...block, state: result.state} : block),
      }
    }
    queryClient.setQueriesData<ForumPostDetail>(detail, row => row && patch(row))
    queryClient.setQueriesData<ForumMyPostDetail>(myDetail, row => row && patch(row))
    queryClient.setQueriesData<Awaited<ReturnType<typeof api.fetchForumPostBundle>>>(bundle, row => row && {...row, post: patch(row.post)})
    return true
  } finally {
    pendingInteractions.delete(key)
  }
}

/** 读取现有缓存中的帖子互动状态，供详情外的收藏或点赞入口使用。 */
export function findCachedForumPost(postId: number): ForumPostSummary | undefined {
  const repo = forumRepository
  return queryClient.getQueryData<ForumPostSummary>(repo.detail.keyOf(postId))
    ?? queryClient.getQueriesData<ForumPage<ForumPostSummary>>(repo.posts.filter())
      .flatMap(([, page]) => page?.list ?? []).find((post) => post.id === postId)
    ?? queryClient.getQueriesData<ForumFavoritePostPage>(repo.myFavorites.filter())
      .flatMap(([, page]) => page?.list ?? []).find((item) => item.postId === postId)?.post
    ?? queryClient.getQueryData<ForumMyPostDetail>(repo.myDetail.keyOf(postId))
    ?? queryClient.getQueriesData<ForumPage<ForumMyPostSummary>>(repo.myPosts.filter())
      .flatMap(([, page]) => page?.list ?? []).find((post) => post.id === postId)
    ?? queryClient.getQueriesData<ForumAuthorProfile>(repo.authors.filter())
      .flatMap(([, profile]) => profile?.coCreator?.pinnedPosts ?? []).find((post) => post.id === postId)
}

function patchAuthorLikes(authorId: number, delta: number): void {
  if (!delta || !authorId) return
  queryClient.setQueriesData<ForumAuthorProfile>(forumRepository.authors.filter(authorId), (profile) => profile && ({
    ...profile, stats: {...profile.stats, likeCount: Math.max(0, profile.stats.likeCount + delta)},
  }))
}

function patchMyFavoriteCount(delta: number): void {
  if (!delta) return
  queryClient.setQueriesData<ForumMyOverview>(forumRepository.overview.filter(true), (overview) => overview && ({
    ...overview, favoriteCount: Math.max(0, overview.favoriteCount + delta),
  }))
}

function repliesForPost(postId: number) {
  const matchesPost = (query: {queryKey: readonly unknown[]}) => {
    const key = query.queryKey[3]
    return Array.isArray(key) && key[0] === postId
  }
  return [forumRepository.replies, forumRepository.replyChildren].map((node) => ({
    ...node.filter(), predicate: matchesPost,
  }))
}

function patchReply(postId: number, replyId: number, patch: ReplyLikePatch): void {
  const update = (row: ForumReply) => updateRow(row, replyId, (value) => ({...value, ...patch}))
  for (const filter of repliesForPost(postId)) {
    queryClient.setQueriesData<ForumPage<ForumReply>>(filter, (page) => page && ({
      ...page,
      list: page.list.map((row) => row.id === replyId ? update(row) :
        row.subReplies?.some((child) => child.id === replyId)
          ? {...row, subReplies: row.subReplies.map(update)}
          : row),
    }))
  }
}

type InteractionFilter = Parameters<typeof queryClient.cancelQueries>[0]
function postFilters(postId: number): InteractionFilter[] {
  const repo = forumRepository
  return [repo.detail.filter(postId), repo.myDetail.filter(postId), repo.posts.filter(),
    repo.myPosts.filter(), repo.authors.filter()]
}

/** 取消旧读后应用乐观值，再以回执校准或按当前实体回滚，其他实体的更新保留。 */
async function mutateInteraction<T>(
  kind: InteractionKind,
  id: number,
  filters: InteractionFilter[],
  optimistic: () => void,
  send: () => Promise<T>,
  settle: (result?: T) => void | Promise<void>,
): Promise<boolean> {
  const scope = accountSessionKey.value
  const key = interactionKey(kind, id, scope)
  if (!scope || pendingInteractions.has(key)) return false

  const cancelReads = () => Promise.all(filters.map((filter) => queryClient.cancelQueries(filter)))
  pendingInteractions.add(key)
  try {
    await cancelReads()
    if (scope !== accountSessionKey.value) return false
    optimistic()
    let result: T
    try {
      result = await send()
    } catch (error) {
      if (scope === accountSessionKey.value) {
        await cancelReads()
        if (scope === accountSessionKey.value) await settle()
      }
      throw error
    }
    if (scope === accountSessionKey.value) {
      await cancelReads()
      if (scope === accountSessionKey.value) {
        await settle(result)
        return scope === accountSessionKey.value
      }
    }
    return false
  } finally {
    pendingInteractions.delete(key)
  }
}

/** 服务端回执同步帖子、回复及对应的衍生计数，收藏成员由服务器重新分页。 */
export const forumInteractions = {
  async setPostLike(post: ForumPostSummary, liked: boolean): Promise<void> {
    const delta = Number(liked) - Number(post.liked)
    await mutateInteraction('post-like', post.id, [...postFilters(post.id), forumRepository.myFavorites.filter()],
      () => {
        patchPost(post.id, () => ({liked, likeCount: Math.max(0, post.likeCount + delta)}))
        patchAuthorLikes(post.authorId, delta)
      },
      () => api.setForumPostLike(post.id, liked),
      (result) => {
        patchPost(post.id, () => ({liked: result?.liked ?? post.liked, likeCount: result?.likeCount ?? post.likeCount}))
        patchAuthorLikes(post.authorId, Number(result?.liked ?? post.liked) - Number(liked))
      })
  },

  async setPostFavorite(postId: number, post: ForumPostSummary | undefined, favorited: boolean, wasFavorited: boolean): Promise<void> {
    const repo = forumRepository
    const scope = accountSessionKey.value
    const count = post?.favoriteCount ?? 0
    const delta = Number(favorited) - Number(wasFavorited)
    const changed = await mutateInteraction('favorite', postId,
      [...postFilters(postId), repo.overview.filter(true)],
      () => {
        patchPost(postId, () => ({favorited, favoriteCount: Math.max(0, count + delta)}))
        patchMyFavoriteCount(delta)
      },
      () => api.setForumPostFavorite(postId, favorited),
      async (result) => {
        // 只在写入成功后取消收藏分页的旧读，失败的移除不会中断其他移除触发的补页。
        if (result) {
          await queryClient.cancelQueries(repo.myFavorites.filter())
          if (scope !== accountSessionKey.value) return
        }
        const actual = result?.favorited ?? wasFavorited
        patchPost(postId, () => ({favorited: actual, favoriteCount: result?.favoriteCount ?? count}))
        patchMyFavoriteCount(Number(actual) - Number(favorited))
        if (result && !actual) {
          queryClient.setQueriesData<ForumFavoritePostPage>(repo.myFavorites.filter(), (page) =>
            page?.list.some((item) => item.postId === postId)
              ? {...page, total: Math.max(0, page.total - 1), list: page.list.filter((item) => item.postId !== postId)}
              : page)
        }
      })
    if (changed && scope === accountSessionKey.value) await repo.myFavorites.refresh()
  },

  async setReplyLike(postId: number, reply: ForumReply, liked: boolean, patchVisibleChild: (patch: ReplyLikePatch) => void): Promise<void> {
    const delta = Number(liked) - Number(reply.liked)
    const apply = (patch: ReplyLikePatch) => {
      patchReply(postId, reply.id, patch)
      patchVisibleChild(patch)
    }
    await mutateInteraction('reply-like', reply.id, [
      ...repliesForPost(postId), forumRepository.authors.filter(reply.authorId),
    ],
      () => {
        apply({liked, likeCount: Math.max(0, reply.likeCount + delta)})
        patchAuthorLikes(reply.authorId, delta)
      },
      () => api.setForumReplyLike(postId, reply.id, liked),
      (result) => {
        const actual = result?.liked ?? reply.liked
        apply({liked: actual, likeCount: result?.likeCount ?? reply.likeCount})
        patchAuthorLikes(reply.authorId, Number(actual) - Number(liked))
      })
  },
}


/** 将聚合结果同步到共享实体与分页条目，供详情卡片、翻页和交互回执复用。 */
export async function loadForumPostBundle(selection: PostBundleKey, force = false, snapshotOnly = false) {
  const [id, page, size, recordView] = selection
  const scope = accountSessionKey.value
  const repo = forumRepository
  const result = snapshotOnly
    ? await repo.bundle.sync(selection, {snapshotOnly: true})
    : await repo.bundle.load(selection, force || recordView)
  if (!result || scope !== accountSessionKey.value) return
  const postKey = repo.detail.keyOf(id)
  const current = queryClient.getQueryData<ForumPostDetail>(postKey)
  const post = {...result.post, viewCount: Math.max(current?.viewCount ?? 0, result.post.viewCount)}
  queryClient.setQueryData(postKey, post)
  queryClient.setQueryData(repo.replies.keyOf([id, page, size]), result.replies)
  queryClient.setQueryData(repo.authors.keyOf(result.author.authorId), result.author)
  queryClient.setQueryData(repo.recentByPost.keyOf(id), result.authorRecentPosts)
  patchPost(id, row => ({viewCount: Math.max(row.viewCount, post.viewCount)}))
  return post
}

/** 投影本人首屏数据；搜索仍走本人帖子独立接口。 */
export async function loadForumProfileOverview(selection: MyPostsKey, force = false, snapshotOnly = false) {
  const scope = accountSessionKey.value
  const repo = forumRepository
  const result = snapshotOnly
    ? await repo.profileOverview.sync(selection, {snapshotOnly: true})
    : await repo.profileOverview.load(selection, force)
  if (!result || scope !== accountSessionKey.value) return
  queryClient.setQueryData(repo.authors.keyOf(result.author.authorId), api.normalizeForumAuthor(result.author))
  queryClient.setQueryData(repo.overview.keyOf(true), result.forumOverview)
  queryClient.setQueryData(repo.myPosts.keyOf(selection), {...result.myPosts, list: result.myPosts.list ?? []})
  queryClient.setQueryData(marketRepository.overview.keyOf(true), result.marketOverview)
  return result
}

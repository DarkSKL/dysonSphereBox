import {useQueries} from '@tanstack/vue-query'
import {computed} from 'vue'
import {accountSessionKey, accountUser} from '../pages/services/account'
import type {ForumAuthorProfile, ForumPage, ForumPostSummary, ForumTitleBadge} from '../types/forum'
import * as api from './forum'
import {queryClient, refreshQueries as refresh, scopedQueries} from './query'

// 查询键包含已验证会话，公共帖子与作者私读详情各有独立条目。
const resource = scopedQueries('forum', accountSessionKey)

type PostsKey = readonly [categoryId: number, authorId: number, keyword: string, featured: boolean,
  sort: '' | NonNullable<api.FetchForumPostsInput['sort']>, page: number, size: number]
type MyPostsKey = readonly [status: NonNullable<api.FetchForumMyPostsInput['status']>,
  keyword: string, page: number, size: number]
type RepliesKey = readonly [postId: number, page: number, size: number]

/** 论坛实体和分页视图的共享查询，查询键保留完整筛选与分页语义。 */
export const forumRepository = {
  categories: resource('categories', (_: true, force) => api.fetchForumCategories(force)),
  authors: resource('author', api.fetchForumAuthorProfile),
  posts: resource('posts', ([categoryId, authorId, keyword, onlyFeatured, sort, page, pageSize]: PostsKey, force) =>
    api.fetchForumPosts({categoryId, authorId, keyword, onlyFeatured, sort: sort || undefined, page, pageSize, force})),
  detail: resource('detail', api.fetchForumPostDetail),
  replies: resource('replies', ([postId, page, size]: RepliesKey) => api.fetchForumReplies(postId, page, size)),
  myPosts: resource('my-posts', ([status, keyword, page, pageSize]: MyPostsKey, force) =>
    api.fetchForumMyPosts({status, keyword, page, pageSize, force})),
  myDetail: resource('my-detail', api.fetchForumMyPostDetail),
  overview: resource('overview', (_: true, force) => api.fetchForumMyOverview(force)),
  titles: resource('titles', (_: true, force) => api.fetchForumMyTitles(force)),
  titleStyles: resource('title-styles', (_: true, force) => api.fetchForumTitleStylesheet(force)),
  drafts: resource('drafts', (_: true) => api.listForumLocalDrafts()),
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
export function useForumAuthor(authorId: () => number | undefined) {
  const query = forumRepository.authors.use(() => authorId() || undefined)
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
  if (visibility !== 'unchanged') {
    void hidePublicPost(postId)
  } else {
    void refresh(repo.posts.filter())
  }
  void refresh(repo.myPosts.filter())
  void refresh(repo.overview.filter())
  void refresh(repo.titles.filter())
  const self = accountUser.value?.ID
  if (self) void refresh(repo.authors.filter(self))
  if (postId > 0) {
    if (visibility === 'unchanged') void refresh(repo.detail.filter(postId))
    if (visibility === 'deleted') void queryClient.resetQueries(repo.myDetail.filter(postId))
    else void refresh(repo.myDetail.filter(postId))
    const scope = accountSessionKey.value
    void refresh({...repo.replies.filter(), predicate: (query) => {
      const key = query.queryKey[3]
      return query.queryKey[1] === scope && Array.isArray(key) && key[0] === postId
    }})
  }
}

/** 封面、佩戴和内容写入在服务成功后统一更新仓库。 */
export const forumActions = {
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
      if (id) void refresh(forumRepository.authors.filter(id))
      void refresh(forumRepository.titleStyles.filter())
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
  async deletePost(id: number): Promise<void> {
    const scope = accountSessionKey.value
    await api.deleteForumPost(id)
    if (scope === accountSessionKey.value) refreshForumContent(id, 'deleted')
  },
  async publishReply(payload: api.PublishForumReplyPayload) {
    const scope = accountSessionKey.value
    const result = await api.publishForumReply(payload)
    if (scope === accountSessionKey.value) refreshForumContent(payload.postId)
    return result
  },
  async saveDraft(payload: api.SaveForumLocalDraftPayload) {
    const scope = accountSessionKey.value
    const draft = await api.saveForumLocalDraft(payload)
    if (scope === accountSessionKey.value) void refresh(forumRepository.drafts.filter())
    return draft
  },
  async deleteDraft(id: number): Promise<void> {
    const scope = accountSessionKey.value
    await api.deleteForumLocalDraft(id)
    if (scope === accountSessionKey.value) void refresh(forumRepository.drafts.filter())
  },
}

async function syncBanner(banner: string): Promise<void> {
  const id = accountUser.value?.ID
  if (!id) return
  const authors = forumRepository.authors
  const key = authors.keyOf(id)
  await queryClient.cancelQueries(authors.filter(id))
  if (key[1] !== accountSessionKey.value) return
  queryClient.setQueryData<ForumAuthorProfile>(key, (current) => current && {...current, banner})
  void queryClient.invalidateQueries(authors.filter(id))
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
  await queryClient.invalidateQueries(publicLists)
}

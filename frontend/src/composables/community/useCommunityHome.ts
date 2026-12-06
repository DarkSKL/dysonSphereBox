import {isCancelledError, useQueries} from '@tanstack/vue-query'
import {useMessage} from 'naive-ui'
import {computed, onActivated, onBeforeUnmount, onDeactivated, onMounted, onScopeDispose, ref, watch} from 'vue'
import {useRouter} from 'vue-router'
import {BrowserOpenURL} from '../../../wailsjs/runtime/runtime'
import {accountSessionKey, verifiedAccountSession} from '../../pages/services/account'
import {serverAddressReady, serverEffectiveAddress} from '../../pages/services/server'
import {CommunityError} from '../../services/community'
import {
  ForumError,
  forumReviewTarget,
} from '../../services/forum'
import type {CommunityBannerItem} from '../../types/community'
import {forumRepository, matchesForumPage, useForumAttribution} from '../../services/forum-repository'
import {queryClient} from '../../services/query'
import {communityRepository} from '../../services/community-repository'
import {onCommunityCacheUpdate} from '../../services/community-cache-updates'
import {useForegroundRefresh} from './useForegroundRefresh'
import {isSafeExternalHttpsUrl} from '../../utils/community'
import {formatErrorMessage} from '../../utils/format'
import {useForumTitleStylesheet} from '../forum/useForumTitleStylesheet'
import {useAnnouncements} from '../useAnnouncements'

// =============== 社区首页组合状态 ===============
// 说明：编排社区首页两层视图（顶部 3D 景深轮播 + 下方「大家正在聊」双行横滑讨论墙）的数据加载、排期刷新与点击跳转。
// 边界：轮播与帖子各自独立请求和容错；所有快照仅在当前已验证账号作用域内生效，切号或登出立即清空状态与定时器。

const discussionPageSize = 12

export function useCommunityHome() {
  const router = useRouter()
  const message = useMessage()
  const announcements = useAnnouncements()
  useForumTitleStylesheet()

  const isAuthenticated = computed(() => Boolean(verifiedAccountSession.value && accountSessionKey.value))
  const active = ref(false)
  const nowMono = ref(performance.now())

  // =============== 轮播状态与排期边界 ===============
  const bannerRepo = communityRepository.banners
  const bannerQuery = bannerRepo.use(() => true, () => false)
  const bannersLoading = bannerQuery.isFetching
  const bannersUnsupported = computed(() => bannerQuery.error.value instanceof CommunityError
    && bannerQuery.error.value.reason === 'unsupported')
  const bannersLoaded = computed(() => bannerQuery.data.value !== undefined || bannersUnsupported.value)
  const bannersError = computed(() => bannerQuery.error.value && !bannersUnsupported.value
    ? formatErrorMessage(bannerQuery.error.value) : '')
  const activeBannerIndex = ref(0)
  const busyBannerId = ref(0)
  let scheduleTimer: ReturnType<typeof setTimeout> | undefined
  let expiryTickTimer: ReturnType<typeof setInterval> | undefined

  function toMonotonic(raw?: string): number {
    const data = bannerQuery.data.value
    const time = raw ? Date.parse(raw) : NaN
    return data && Number.isFinite(time)
      ? data.serverTimeMono + time - Date.parse(data.serverTime)
      : Number.POSITIVE_INFINITY
  }

  const nextChangeAt = computed(() => {
    const snapshot = bannerQuery.data.value
    const next = toMonotonic(snapshot?.nextChangeAt)
    return snapshot && next > snapshot.serverTimeMono ? next : Number.POSITIVE_INFINITY
  })
  const visibleBanners = computed<CommunityBannerItem[]>(() =>
    (bannerQuery.data.value?.items ?? []).filter((banner) => toMonotonic(banner.endsAt) > nowMono.value))

  watch(visibleBanners, (list) => {
    if (!list.length) {
      activeBannerIndex.value = 0
    } else if (activeBannerIndex.value >= list.length) {
      activeBannerIndex.value = 0
    }
  })

  // =============== 大家正在聊状态 ===============
  const postsPage = ref(1)
  const discussionKey = (page: number) => [0, 0, '', false, 'hot', page, discussionPageSize] as const
  const discussionQueries = useQueries({queries: computed(() => Array.from({length: postsPage.value}, (_, index) =>
    forumRepository.posts.options(discussionKey(index + 1), false),
  ))}, queryClient)
  const posts = useForumAttribution(() => {
    const seen = new Set<number>()
    return discussionQueries.value.flatMap(({data}) => (data?.list ?? []).filter((post) => {
      if (seen.has(post.id)) return false
      seen.add(post.id)
      return true
    }))
  })
  const lastDiscussionPage = computed(() => discussionQueries.value.at(-1)?.data)
  const postsTotal = computed(() => discussionQueries.value[0]?.data?.total ?? 0)
  const postsLoading = computed(() => Boolean(discussionQueries.value[0]?.isFetching))
  const postsLoadingMore = computed(() => postsPage.value > 1 && Boolean(discussionQueries.value.at(-1)?.isFetching))
  const postsError = computed(() => {
    const error = discussionQueries.value[0]?.error
    return error ? formatErrorMessage(error) : ''
  })
  const postsHasMore = computed(() => {
    const last = lastDiscussionPage.value
    return !!last && (last.list?.length ?? 0) >= discussionPageSize
      && postsPage.value * discussionPageSize < postsTotal.value
  })

  let postsSequence = 0
  let lastLoadMoreErrorAt = 0
  const loadMoreErrorCooldownMs = 3000

  // =============== 排期定时器管理 ===============
  function clearBannerTimers(): void {
    clearTimeout(scheduleTimer)
    scheduleTimer = undefined
    clearInterval(expiryTickTimer)
    expiryTickTimer = undefined
  }

  function armBannerTimers(): void {
    clearBannerTimers()
    if (!active.value || !isAuthenticated.value || bannersUnsupported.value) return

    // 有到期时间窗时定期推进本地单调时钟，确保离线或静置时过期条目及时收起。
    const hasExpiringBanner = bannerQuery.data.value?.items.some((item) => Boolean(item.endsAt))
    if (hasExpiringBanner) {
      expiryTickTimer = setInterval(() => {
        nowMono.value = performance.now()
      }, 15_000)
    }

    if (Number.isFinite(nextChangeAt.value)) {
      const delay = Math.max(500, Math.round(nextChangeAt.value - performance.now()) + 250)
      scheduleTimer = setTimeout(() => {
        if (canRefresh()) refreshBannerSchedule()
      }, Math.min(delay, 2_147_483_647))
    }
  }

  watch(bannerQuery.data, () => {
    nowMono.value = performance.now()
    armBannerTimers()
  })

  function refreshBannerSchedule(): void {
    clearTimeout(scheduleTimer)
    nowMono.value = performance.now()
    void bannerRepo.sync(true, {force: true}).catch(() => undefined)
  }

  async function loadBanners(force = false): Promise<void> {
    if (!isAuthenticated.value) return
    try {
      await bannerRepo.load(true, force)
    } catch (error) {
      if (force && bannerQuery.data.value && !isCancelledError(error)) {
        message.error(formatErrorMessage(error))
      }
    }
  }

  async function loadPosts(reset = true, force = false): Promise<void> {
    if (!isAuthenticated.value || (!force && (postsLoading.value || postsLoadingMore.value))) return
    if (!reset && (!postsHasMore.value || performance.now() - lastLoadMoreErrorAt < loadMoreErrorCooldownMs && lastLoadMoreErrorAt > 0)) return
    const targetPage = reset ? 1 : postsPage.value + 1
    const sessionKey = accountSessionKey.value
    const sequence = ++postsSequence
    const isCurrent = () => sessionKey === accountSessionKey.value && sequence === postsSequence
    if (!reset) postsPage.value = targetPage

    try {
      await forumRepository.posts.load(discussionKey(targetPage), force)
      if (!isCurrent()) return
      postsPage.value = targetPage
      lastLoadMoreErrorAt = 0
    } catch (error) {
      if (!isCurrent() || isCancelledError(error)) return
      if (!reset) {
        postsPage.value = targetPage - 1
        lastLoadMoreErrorAt = performance.now()
      }
      if (!reset || (force && posts.value.length)) message.error(formatErrorMessage(error))
    }
  }

  // =============== 用户交互：追加分页、刷新与点击分发 ===============
  function loadMorePosts(): void {
    void loadPosts(false, false)
  }

  async function refreshAll(): Promise<void> {
    await Promise.all([
      loadBanners(true),
      loadPosts(true, true),
    ])
  }

  async function openPost(postId: number): Promise<void> {
    if (!postId || !isAuthenticated.value) return
    forumReviewTarget.value = {
      sessionKey: accountSessionKey.value,
      postId,
      replyId: 0,
    }
    await router.push('/community/forum')
  }

  async function openForum(): Promise<void> {
    await router.push('/community/forum')
  }

  // 处理轮播受控点击动作：对帖子和公告做实时可用性核验，若目标已下架或失效立即提示并刷新轮播。
  async function handleBannerSelect(banner: CommunityBannerItem): Promise<void> {
    if (!isAuthenticated.value || busyBannerId.value) return
    const {action} = banner
    if (action.type === 'none') return

    if (action.type === 'url') {
      if (!isSafeExternalHttpsUrl(action.url)) {
        message.warning('该轮播链接无效，已阻止打开')
        return
      }
      BrowserOpenURL(action.url!)
      return
    }

    if (action.type === 'post') {
      const postId = action.postId ?? 0
      if (!postId) return
      const sessionKey = accountSessionKey.value
      busyBannerId.value = banner.id
      try {
        await forumRepository.detail.load(postId, true)
        if (sessionKey !== accountSessionKey.value) return
        forumReviewTarget.value = {
          sessionKey,
          postId,
          replyId: 0,
        }
        await router.push('/community/forum')
      } catch (error) {
        if (sessionKey !== accountSessionKey.value) return
        if (error instanceof ForumError && error.reason === 'notFound') {
          message.warning('该轮播关联的帖子不存在或已下架')
          void loadBanners(true)
        } else {
          message.error(formatErrorMessage(error))
        }
      } finally {
        if (busyBannerId.value === banner.id) busyBannerId.value = 0
      }
      return
    }

    if (action.type === 'announcement') {
      const announcementId = action.announcementId?.trim() ?? ''
      if (!announcementId) return
      const sessionKey = accountSessionKey.value
      busyBannerId.value = banner.id
      try {
        const result = await announcements.openDirectDetail(announcementId)
        if (sessionKey !== accountSessionKey.value) return
        if (!result.ok && result.reason !== 'stale') {
          if (result.reason === 'announcementUnavailable') {
            message.warning(result.message || '公告不存在或已失效')
            void loadBanners(true)
          } else if (result.message) {
            message.error(result.message)
          }
        }
      } finally {
        if (busyBannerId.value === banner.id) busyBannerId.value = 0
      }
    }
  }

  // =============== 前台恢复、缓存页激活与账号切换 ===============
  function canRefresh(): boolean {
    return active.value && isAuthenticated.value && document.visibilityState === 'visible'
  }

  function refreshVisible(): void {
    if (!canRefresh()) return
    nowMono.value = performance.now()
    if (!bannersUnsupported.value) {
      if (!bannersLoaded.value) {
        if (!bannersLoading.value) void loadBanners()
      } else if (nowMono.value >= nextChangeAt.value) {
        if (!bannersLoading.value) refreshBannerSchedule()
      } else {
        armBannerTimers()
        void bannerRepo.sync(true).catch(() => undefined)
      }
    }
    if (!discussionQueries.value[0]?.data) {
      if (!postsLoading.value) void loadPosts()
    } else {
      for (let page = 1; page <= postsPage.value; page++) {
        if (discussionQueries.value[page - 1]?.data) {
          void forumRepository.posts.sync(discussionKey(page)).catch(() => undefined)
        }
      }
    }
    void forumRepository.titleStyles.sync(true).catch(() => undefined)
  }

  const stopUpdates = onCommunityCacheUpdate(({api, target, removed}) => {
    if (!canRefresh() || removed) return
    if (api === 'community.banners') {
      void bannerRepo.sync(true, {snapshotOnly: true}).catch(() => undefined)
    } else if (api === 'forum.posts') {
      for (let page = 1; page <= postsPage.value; page++) {
        const key = discussionKey(page)
        if (matchesForumPage(target, key)) void forumRepository.posts.sync(key, {snapshotOnly: true}).catch(() => undefined)
      }
    }
  })
  onScopeDispose(stopUpdates)
  useForegroundRefresh(canRefresh, refreshVisible)

  function activatePage(): void {
    if (active.value) return
    active.value = true
    refreshVisible()
  }

  function deactivatePage(): void {
    active.value = false
    clearBannerTimers()
  }

  watch(accountSessionKey, () => {
    clearBannerTimers()
    postsSequence++
    activeBannerIndex.value = 0
    busyBannerId.value = 0
    postsPage.value = 1
    lastLoadMoreErrorAt = 0
    refreshVisible()
  })

  onMounted(activatePage)
  onActivated(activatePage)
  onDeactivated(deactivatePage)
  onBeforeUnmount(deactivatePage)

  return {
    active,
    isAuthenticated,
    serverAddress: serverEffectiveAddress,
    serverAddressReady,
    visibleBanners,
    bannersLoading,
    bannersLoaded,
    bannersError,
    bannersUnsupported,
    activeBannerIndex,
    busyBannerId,
    posts,
    postsTotal,
    postsHasMore,
    postsLoading,
    postsLoadingMore,
    postsError,
    loadBanners,
    loadPosts,
    loadMorePosts,
    refreshAll,
    openPost,
    openForum,
    handleBannerSelect,
  }
}

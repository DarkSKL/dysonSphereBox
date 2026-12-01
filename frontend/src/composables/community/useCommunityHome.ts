import {useMessage} from 'naive-ui'
import {computed, onActivated, onBeforeUnmount, onDeactivated, onMounted, ref, watch} from 'vue'
import {useRouter} from 'vue-router'
import {BrowserOpenURL} from '../../../wailsjs/runtime/runtime'
import {accountSessionKey, verifiedAccountSession} from '../../pages/services/account'
import {serverAddressReady, serverEffectiveAddress} from '../../pages/services/server'
import {CommunityError, fetchCommunityBanners} from '../../services/community'
import {
  fetchForumCategories,
  fetchForumPostDetail,
  fetchForumPosts,
  ForumError,
  forumReviewTarget,
} from '../../services/forum'
import type {CommunityBannerItem} from '../../types/community'
import type {ForumCategory, ForumPostSort, ForumPostSummary} from '../../types/forum'
import {isSafeExternalHttpsUrl} from '../../utils/community'
import {formatErrorMessage} from '../../utils/format'
import {useForumTitleStylesheet} from '../forum/useForumTitleStylesheet'
import {useAnnouncements} from '../useAnnouncements'

// =============== 社区首页组合状态 ===============
// 说明：编排社区首页两层视图（顶部 3D 景深轮播 + 下方「大家正在聊」双行横滑讨论墙）的数据加载、排期刷新与点击跳转。
// 边界：轮播与帖子各自独立请求和容错；所有快照仅在当前已验证账号作用域内生效，切号或登出立即清空状态与定时器。

interface TrackedBanner {
  readonly item: CommunityBannerItem
  readonly endsAtMono: number
}

const defaultBannerTtlMs = 3 * 60 * 1000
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
  const trackedBanners = ref<TrackedBanner[]>([])
  const bannersLoading = ref(false)
  const bannersLoaded = ref(false)
  const bannersError = ref('')
  const bannersUnsupported = ref(false)
  const activeBannerIndex = ref(0)
  const busyBannerId = ref(0)

  let bannersSequence = 0
  let bannersFetchedAtMono = 0
  let nextChangeAtMono = Number.POSITIVE_INFINITY
  let effectiveExpiresAtMono = 0
  let scheduleTimer: ReturnType<typeof setTimeout> | undefined
  let expiryTickTimer: ReturnType<typeof setInterval> | undefined

  // 过滤掉本地单调时钟判定已过期的轮播条目，离线时也能自动收起到期项。
  const visibleBanners = computed<CommunityBannerItem[]>(() => (
    trackedBanners.value
      .filter((entry) => entry.endsAtMono > nowMono.value)
      .map((entry) => entry.item)
  ))

  watch(visibleBanners, (list) => {
    if (!list.length) {
      activeBannerIndex.value = 0
    } else if (activeBannerIndex.value >= list.length) {
      activeBannerIndex.value = 0
    }
  })

  // =============== 大家正在聊状态 ===============
  const categories = ref<ForumCategory[]>([])
  const categoriesLoading = ref(false)
  const selectedCategoryId = ref(0)
  const sortMode = ref<ForumPostSort>('hot')
  const posts = ref<ForumPostSummary[]>([])
  const postsTotal = ref(0)
  const postsPage = ref(1)
  const postsServerExhausted = ref(false)
  const postsLoading = ref(false)
  const postsLoadingMore = ref(false)
  const postsError = ref('')
  const postsLoaded = ref(false)

  let categoriesSequence = 0
  let postsSequence = 0
  let lastLoadMoreErrorAt = 0

  const loadMoreErrorCooldownMs = 3000
  const enabledCategories = computed(() => categories.value.filter((item) => item.enabled))
  const postsHasMore = computed(() => !postsServerExhausted.value && posts.value.length < postsTotal.value)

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
    const hasExpiringBanner = trackedBanners.value.some((entry) => Number.isFinite(entry.endsAtMono))
    if (hasExpiringBanner) {
      expiryTickTimer = setInterval(() => {
        nowMono.value = performance.now()
      }, 15_000)
    }

    if (Number.isFinite(nextChangeAtMono)) {
      const delay = Math.max(500, Math.round(nextChangeAtMono - performance.now()) + 250)
      scheduleTimer = setTimeout(() => {
        if (!active.value || !isAuthenticated.value) return
        if (document.visibilityState === 'visible') {
          void loadBanners(true)
        }
      }, Math.min(delay, 2_147_483_647))
    }
  }

  // =============== 数据请求：轮播 ===============
  async function loadBanners(force = false): Promise<void> {
    if (!isAuthenticated.value) return
    const sessionKey = accountSessionKey.value
    const sequence = ++bannersSequence
    const isCurrent = () => sessionKey === accountSessionKey.value && sequence === bannersSequence
    if (!bannersLoaded.value || force) {
      bannersLoading.value = true
    }
    bannersError.value = ''
    const requestStartedAt = performance.now()

    try {
      const result = await fetchCommunityBanners(force)
      if (!isCurrent()) return
      const serverNowMs = Date.parse(result.serverTime)
      const validServerClock = Number.isFinite(serverNowMs)

      trackedBanners.value = (result.items ?? []).map((item) => {
        let endsAtMono = Number.POSITIVE_INFINITY
        if (validServerClock && item.endsAt) {
          const endMs = Date.parse(item.endsAt)
          if (Number.isFinite(endMs)) {
            endsAtMono = requestStartedAt + (endMs - serverNowMs)
          }
        }
        return {item, endsAtMono}
      })

      nextChangeAtMono = Number.POSITIVE_INFINITY
      if (validServerClock && result.nextChangeAt) {
        const nextMs = Date.parse(result.nextChangeAt)
        if (Number.isFinite(nextMs) && nextMs > serverNowMs) {
          nextChangeAtMono = requestStartedAt + (nextMs - serverNowMs)
        }
      }
      bannersFetchedAtMono = requestStartedAt
      effectiveExpiresAtMono = Math.min(requestStartedAt + defaultBannerTtlMs, nextChangeAtMono)
      nowMono.value = performance.now()
      bannersUnsupported.value = false
      bannersLoaded.value = true
      armBannerTimers()
    } catch (error) {
      if (!isCurrent()) return
      if (error instanceof CommunityError && error.reason === 'unsupported') {
        trackedBanners.value = []
        bannersUnsupported.value = true
        bannersLoaded.value = true
        bannersError.value = ''
        clearBannerTimers()
        return
      }
      bannersError.value = formatErrorMessage(error)
    } finally {
      if (isCurrent()) bannersLoading.value = false
    }
  }

  // =============== 数据请求：论坛分类与大家正在聊 ===============
  async function loadCategories(force = false): Promise<void> {
    if (!isAuthenticated.value) return
    const sessionKey = accountSessionKey.value
    const sequence = ++categoriesSequence
    const isCurrent = () => sessionKey === accountSessionKey.value && sequence === categoriesSequence
    categoriesLoading.value = true
    try {
      const list = await fetchForumCategories(force)
      if (!isCurrent()) return
      categories.value = list
      if (selectedCategoryId.value > 0 && !list.some((item) => item.enabled && item.id === selectedCategoryId.value)) {
        selectedCategoryId.value = 0
        void loadPosts(true, force)
      }
    } catch {
      // 分类加载失败时不阻断全部帖子的默认展示，保留“全部”选项。
    } finally {
      if (isCurrent()) categoriesLoading.value = false
    }
  }

  async function loadPosts(reset = true, force = false): Promise<void> {
    if (!isAuthenticated.value) return
    if (!reset && (postsLoading.value || postsLoadingMore.value || !postsHasMore.value)) return
    const targetPage = reset ? 1 : postsPage.value + 1
    const sessionKey = accountSessionKey.value
    const sequence = ++postsSequence
    const isCurrent = () => sessionKey === accountSessionKey.value && sequence === postsSequence

    if (reset) {
      postsLoading.value = true
      postsError.value = ''
      postsServerExhausted.value = false
      lastLoadMoreErrorAt = 0
    } else {
      if (lastLoadMoreErrorAt > 0 && performance.now() - lastLoadMoreErrorAt < loadMoreErrorCooldownMs) {
        return
      }
      postsLoadingMore.value = true
    }

    try {
      const result = await fetchForumPosts({
        categoryId: selectedCategoryId.value,
        page: targetPage,
        pageSize: discussionPageSize,
        sort: sortMode.value,
        force,
      })
      if (!isCurrent()) return
      const incoming = result.list ?? []
      if (reset) {
        posts.value = incoming
      } else {
        // 热度排序会随新回复变化，横滑追加分页按帖子 ID 去重避免重复卡片。
        const existingIds = new Set(posts.value.map((item) => item.id))
        const appended = incoming.filter((item) => !existingIds.has(item.id))
        posts.value = [...posts.value, ...appended]
      }
      const nextTotal = result.total ?? posts.value.length
      const nextPage = result.page || targetPage
      postsTotal.value = nextTotal
      postsPage.value = nextPage
      postsServerExhausted.value = (
        incoming.length === 0
        || incoming.length < discussionPageSize
        || nextPage * discussionPageSize >= nextTotal
      )
      lastLoadMoreErrorAt = 0
      postsLoaded.value = true
      postsError.value = ''
    } catch (error) {
      if (!isCurrent()) return
      const text = formatErrorMessage(error)
      if (reset) {
        postsError.value = text
      } else {
        lastLoadMoreErrorAt = performance.now()
        message.error(text)
      }
    } finally {
      if (isCurrent()) {
        postsLoading.value = false
        postsLoadingMore.value = false
      }
    }
  }

  // =============== 用户交互：筛选、排序与点击分发 ===============
  function selectCategory(categoryId: number): void {
    if (selectedCategoryId.value === categoryId) return
    selectedCategoryId.value = categoryId
    void loadPosts(true, false)
  }

  function selectSort(mode: ForumPostSort): void {
    if (sortMode.value === mode) return
    sortMode.value = mode
    void loadPosts(true, false)
  }

  function loadMorePosts(): void {
    void loadPosts(false, false)
  }

  async function refreshAll(): Promise<void> {
    await Promise.all([
      loadBanners(true),
      loadCategories(true),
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
        await fetchForumPostDetail(postId, true)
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
  function checkBannerFreshness(): void {
    if (!active.value || !isAuthenticated.value || bannersUnsupported.value) return
    nowMono.value = performance.now()
    if (!bannersLoaded.value) {
      void loadBanners(false)
      return
    }
    if (nowMono.value >= effectiveExpiresAtMono || (bannersFetchedAtMono > 0 && nowMono.value - bannersFetchedAtMono >= defaultBannerTtlMs)) {
      void loadBanners(true)
    } else {
      armBannerTimers()
    }
  }

  function handleForegroundResume(): void {
    if (document.visibilityState === 'visible') {
      checkBannerFreshness()
    }
  }

  function resetAllState(): void {
    clearBannerTimers()
    bannersSequence++
    categoriesSequence++
    postsSequence++
    trackedBanners.value = []
    bannersLoading.value = false
    bannersLoaded.value = false
    bannersError.value = ''
    bannersUnsupported.value = false
    activeBannerIndex.value = 0
    busyBannerId.value = 0
    bannersFetchedAtMono = 0
    nextChangeAtMono = Number.POSITIVE_INFINITY
    effectiveExpiresAtMono = 0
    categories.value = []
    categoriesLoading.value = false
    selectedCategoryId.value = 0
    sortMode.value = 'hot'
    posts.value = []
    postsTotal.value = 0
    postsPage.value = 1
    postsServerExhausted.value = false
    postsLoading.value = false
    postsLoadingMore.value = false
    postsError.value = ''
    postsLoaded.value = false
    lastLoadMoreErrorAt = 0
  }

  function activatePage(): void {
    active.value = true
    window.addEventListener('focus', handleForegroundResume)
    document.addEventListener('visibilitychange', handleForegroundResume)
    if (!isAuthenticated.value) return
    checkBannerFreshness()
    if (!categories.value.length && !categoriesLoading.value) {
      void loadCategories(false)
    }
    if (!postsLoaded.value && !postsLoading.value) {
      void loadPosts(true, false)
    }
  }

  function deactivatePage(): void {
    active.value = false
    clearBannerTimers()
    window.removeEventListener('focus', handleForegroundResume)
    document.removeEventListener('visibilitychange', handleForegroundResume)
  }

  watch(accountSessionKey, (nextKey, prevKey) => {
    if (nextKey === prevKey) return
    resetAllState()
    if (nextKey && active.value) {
      void Promise.all([
        loadBanners(false),
        loadCategories(false),
        loadPosts(true, false),
      ])
    }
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
    categoriesLoading,
    enabledCategories,
    selectedCategoryId,
    sortMode,
    posts,
    postsTotal,
    postsHasMore,
    postsLoading,
    postsLoadingMore,
    postsError,
    loadBanners,
    loadPosts,
    loadMorePosts,
    selectCategory,
    selectSort,
    refreshAll,
    openPost,
    openForum,
    handleBannerSelect,
  }
}

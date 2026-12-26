import {computed, onScopeDispose, ref, shallowRef, watch, type Ref} from 'vue'
import {accountSessionKey} from '../../services/system/account'
import {onCommunityCacheUpdate} from '../../services/community/community-cache-updates'
import {deleteForumLocalDraft} from '../../services/forum/forum'
import {forumActions, forumRepository} from '../../services/forum/forum-repository'
import {marketActions} from '../../services/community/market'
import {studioRepository} from '../../services/community/studio-repository'
import type {
  StudioAuditSegment, StudioKindFilter, StudioLevelProgress, StudioOverviewQuery, StudioQuotaRow, StudioTypeMetric, StudioWorkItem,
} from '../../types/studio'
import {refreshForumQuota} from '../forum/useForumLimits'
import {removeRecentPost} from '../forum/useForumRecentPosts'
import {closeStudioTabByTarget} from './useCreatorStudio'
import {useForegroundRefresh} from './useForegroundRefresh'

export type {
  StudioAnalyticsRange, StudioAuditSegment, StudioKindFilter, StudioLevelProgress, StudioQuotaRow, StudioRejectedItem,
  StudioStorageConsumer, StudioTimelinePoint, StudioTypeMetric, StudioWorkDailyPoint, StudioWorkItem, StudioWorkKind,
} from '../../types/studio'

const WORKS_PAGE_SIZE = 12
const SEARCH_DELAY_MS = 280

type WorkTarget = Pick<StudioWorkItem, 'kind' | 'targetId' | 'key'>
const workActions = {
  post: {withdraw: forumActions.withdrawPost, restore: forumActions.restorePost, delete: forumActions.deletePost},
  resource: {withdraw: marketActions.withdrawResource, restore: marketActions.restoreResource, delete: marketActions.deleteResource},
}

// 创作台只保存交互条件；概览和已读取的作品页来自会话隔离的共享仓库。
export function useCreatorStudioAnalytics(active: Readonly<Ref<boolean>>) {
  const loggedIn = computed(() => Boolean(accountSessionKey.value))
  const canQuery = () => active.value && loggedIn.value

  const searchKeyword = ref('')
  const submittedKeyword = ref('')
  const kind = ref<StudioKindFilter>('all')
  const page = ref(1)
  const criteria = computed(() => ({
    kind: kind.value, keyword: submittedKeyword.value, page: page.value, pageSize: WORKS_PAGE_SIZE,
  }))
  const request = shallowRef<StudioOverviewQuery>()
  let searchTimer: ReturnType<typeof setTimeout> | undefined
  let seenRevision = studioRepository.revision.value

  const overviewQuery = studioRepository.useOverview()
  const worksQuery = studioRepository.useWorks(() => criteria.value)
  const requestQuery = studioRepository.useRequest(() => request.value)
  const overview = computed(() => overviewQuery.data.value)
  const worksTotal = computed(() => worksQuery.data.value?.total ?? 0)
  const unifiedWorks = computed(() => worksQuery.data.value?.list ?? [])
  const dates7d = computed(() => worksQuery.data.value?.dates7d ?? [])
  const isWorksLoading = computed(() => requestQuery.isFetching.value)

  const forumDraftsQuery = forumRepository.drafts.use(() => true, canQuery)
  const forumDrafts = computed(() => forumDraftsQuery.data.value ?? [])
  const forumDraftsLoading = forumDraftsQuery.isLoading
  const deletingDraftId = ref(0)
  const busyWorkKey = ref('')

  function cancelSearch(): void {
    clearTimeout(searchTimer)
    searchTimer = undefined
  }

  async function load(includeOverview: boolean, force = false): Promise<void> {
    if (!canQuery()) return
    const query = {...criteria.value, includeOverview}
    request.value = query
    const result = await studioRepository.read(query, {force}).catch(() => undefined)
    if (!result || request.value !== query || !canQuery()) return
    const lastPage = Math.max(1, Math.ceil(result.total / WORKS_PAGE_SIZE))
    const validPage = Math.min(query.page, lastPage)
    if (result.page !== query.page) {
      page.value = result.page
    } else if (validPage !== query.page) {
      // 删除本页最后一项后回到最新有效页，复用已读到的概览。
      page.value = validPage
      await load(false)
    }
  }

  watch([active, accountSessionKey, studioRepository.revision], ([enabled, sessionKey], previous) => {
    const previousSession = previous?.[1]
    if (previousSession && previousSession !== sessionKey) {
      cancelSearch()
      busyWorkKey.value = ''
      searchKeyword.value = ''
      submittedKeyword.value = ''
      kind.value = 'all'
      page.value = 1
      request.value = undefined
    }
    if (!enabled || !sessionKey) {
      cancelSearch()
      return
    }
    // 本页操作在清理编辑标签后统一强刷，避免仓库的写入通知抢先重复读取。
    if (busyWorkKey.value && enabled === previous?.[0] && sessionKey === previousSession) return
    const keyword = searchKeyword.value.trim()
    if (submittedKeyword.value !== keyword) {
      cancelSearch()
      submittedKeyword.value = keyword
      page.value = 1
    }
    const force = seenRevision !== studioRepository.revision.value
    seenRevision = studioRepository.revision.value
    void load(true, force)
  }, {immediate: true})

  function submitSearch(): void {
    cancelSearch()
    const keyword = searchKeyword.value.trim()
    if (keyword === submittedKeyword.value && page.value === 1) return
    submittedKeyword.value = keyword
    page.value = 1
    void load(false)
  }

  function setSearchKeyword(value: string): void {
    searchKeyword.value = value
    cancelSearch()
    searchTimer = setTimeout(submitSearch, SEARCH_DELAY_MS)
  }

  function clearSearch(): void {
    searchKeyword.value = ''
    submitSearch()
  }

  function setKindFilter(value: StudioKindFilter): void {
    if (kind.value === value) return
    cancelSearch()
    submittedKeyword.value = searchKeyword.value.trim()
    kind.value = value
    page.value = 1
    void load(false)
  }

  function setWorksPage(nextPage: number): void {
    if (!Number.isInteger(nextPage)) return
    const lastPage = Math.max(1, Math.ceil(worksTotal.value / WORKS_PAGE_SIZE))
    const validPage = Math.max(1, Math.min(nextPage, lastPage))
    if (validPage === page.value) return
    page.value = validPage
    void load(false)
  }

  const stopUpdates = onCommunityCacheUpdate(({api, target, removed}) => {
    const query = request.value
    if (!canQuery() || removed || api !== 'community.studioOverview' || !query) return
    if (studioRepository.matchesSnapshot(target, query)) {
      void studioRepository.read(query, {snapshotOnly: true}).catch(() => undefined)
    }
  })
  onScopeDispose(() => {
    stopUpdates()
    cancelSearch()
  })
  useForegroundRefresh(() => canQuery() && !isWorksLoading.value && searchTimer === undefined, () => void load(true))

  // 概览来自服务端全量统计，视图层只派生展示格式和比例。
  const publishedPostCount = computed(() => overview.value?.publishedPostCount ?? 0)
  const visibleResourceCount = computed(() => overview.value?.visibleResourceCount ?? 0)
  const totalPublishedWorks = computed(() => publishedPostCount.value + visibleResourceCount.value)
  const totalAllWorks = computed(() => overview.value?.totalAllWorks ?? 0)
  const totalPendingCount = computed(() => overview.value?.totalPendingCount ?? 0)
  const totalRejectedCount = computed(() => overview.value?.totalRejectedCount ?? 0)
  const featuredPostCount = computed(() => overview.value?.featuredPostCount ?? 0)
  const weightedRating = computed(() => overview.value?.weightedRating ?? {avg: 0, count: 0})
  const typeBreakdown = computed<StudioTypeMetric[]>(() => (overview.value?.typeBreakdown ?? []).map(entry => ({
    ...entry, engagement: entry.downloads + entry.likes * 3 + entry.replies * 2,
  })))
  const totalDownloads = computed(() => typeBreakdown.value.reduce((sum, entry) => sum + entry.downloads, 0))
  const totalLikes = computed(() => typeBreakdown.value.reduce((sum, entry) => sum + (entry.key === 'post' ? 0 : entry.likes), 0))
  const totalPostReplies = computed(() => typeBreakdown.value.find(entry => entry.key === 'post')?.replies ?? 0)
  const avgDownloadsPerResource = computed(() => {
    const count = visibleResourceCount.value || overview.value?.resourceTotalCount || 0
    return count ? Math.round(totalDownloads.value / count) : 0
  })

  const auditSegments = computed<StudioAuditSegment[]>(() => {
    const total = totalAllWorks.value
    const share = (count: number) => total > 0 ? Math.round(count / total * 100) : 0
    const archived = overview.value?.archivedCount ?? 0
    return [
      {key: 'published', label: '已公开', count: totalPublishedWorks.value, share: share(totalPublishedWorks.value)},
      {key: 'pending', label: '审核中', count: totalPendingCount.value, share: share(totalPendingCount.value)},
      {key: 'rejected', label: '待修订', count: totalRejectedCount.value, share: share(totalRejectedCount.value)},
      {key: 'archived', label: '隐藏/下架', count: archived, share: share(archived)},
    ]
  })
  const levelProgress = computed<StudioLevelProgress | null>(() => {
    const level = overview.value?.levelProgress
    if (!level) return null
    const span = Math.max(1, level.nextLevelExp - level.currentLevelExp)
    const gained = Math.max(0, level.exp - level.currentLevelExp)
    return {
      ...level,
      percent: level.isMax ? 100 : Math.min(100, Math.round(gained / span * 100)),
      titleName: level.equippedTitle?.name || level.titleName || `Lv.${level.level}`,
    }
  })
  const quotaRows = computed<StudioQuotaRow[]>(() => {
    const data = overview.value
    if (!data) return []
    const quotas = [
      {...data.marketQuota, key: 'market', label: '资源市场托管'},
      {...data.forumQuota, key: 'forum', label: '论坛附件托管'},
    ] as const
    return quotas.filter(row => row.limitBytes > 0).map(row => {
      const percent = Math.min(100, Math.max(0, Math.round(row.usedBytes / row.limitBytes * 100)))
      return {...row, percent, tone: percent >= 96 ? 'is-full' : percent >= 85 ? 'is-high' : ''}
    })
  })
  const combinedQuota = computed(() => {
    const usedBytes = quotaRows.value.reduce((sum, row) => sum + row.usedBytes, 0)
    const limitBytes = quotaRows.value.reduce((sum, row) => sum + row.limitBytes, 0)
    const percent = limitBytes > 0 ? Math.min(100, Math.round(usedBytes / limitBytes * 100)) : 0
    return {usedBytes, limitBytes, percent}
  })

  async function refreshAll(): Promise<void> {
    cancelSearch()
    const keyword = searchKeyword.value.trim()
    if (submittedKeyword.value !== keyword) {
      submittedKeyword.value = keyword
      page.value = 1
    }
    await Promise.allSettled([load(true, true), forumRepository.drafts.refresh()])
  }

  // =============== 作品管理 ===============
  // 说明：作品列表与待修订队列共享操作锁。先写入所属仓库，确认仍属原会话后再清理标签与回读分页。
  async function manageWork(item: WorkTarget, action: 'withdraw' | 'restore' | 'delete'): Promise<boolean> {
    if (busyWorkKey.value) throw new Error('正在处理作品，请稍后再试')
    const session = accountSessionKey.value
    const {kind, targetId, key} = item
    if (!session || !key || !Number.isSafeInteger(targetId) || targetId <= 0) throw new Error('作品信息无效，请刷新后重试')
    busyWorkKey.value = key
    try {
      await workActions[kind][action](targetId)
      if (session !== accountSessionKey.value) throw new Error('账号会话已切换')
      const closedEditorTab = action === 'delete' && closeStudioTabByTarget(kind, targetId)
      if (kind === 'post') {
        removeRecentPost(targetId)
        if (action === 'delete') void refreshForumQuota()
      }
      if (canQuery()) {
        seenRevision = studioRepository.revision.value
        await load(true, true)
      }
      return closedEditorTab
    } finally {
      if (session === accountSessionKey.value) {
        busyWorkKey.value = ''
        // 操作期间如又发生其他写入，补读新的版本。离开页面时交给激活监听处理。
        if (canQuery() && seenRevision !== studioRepository.revision.value) {
          seenRevision = studioRepository.revision.value
          void load(true, true)
        }
      }
    }
  }

  /** 作者下架不关闭编辑标签，仍可继续修订。 */
  async function withdrawWork(item: WorkTarget): Promise<void> {
    await manageWork(item, 'withdraw')
  }

  /** 恢复作者下架的作品，服务端拒绝时由调用方提示原因。 */
  async function restoreWork(item: WorkTarget): Promise<void> {
    await manageWork(item, 'restore')
  }

  /** 删除完成后返回标签清理结果，供确认弹窗展示反馈。 */
  async function deleteWork(item: WorkTarget): Promise<{closedEditorTab: boolean}> {
    return {closedEditorTab: await manageWork(item, 'delete')}
  }

  async function removeForumDraft(draftId: number): Promise<void> {
    if (deletingDraftId.value) return
    deletingDraftId.value = draftId
    try {
      await deleteForumLocalDraft(draftId)
      await forumRepository.drafts.refresh()
    } finally {
      deletingDraftId.value = 0
    }
  }

  return {
    loggedIn,
    isRefreshing: computed(() => isWorksLoading.value || forumDraftsQuery.isFetching.value),
    // 过渡兼容旧模板的采样提示，聚合接口返回全量概览。
    isSampled: false,
    forumDrafts,
    forumDraftsLoading,
    deletingDraftId,
    busyWorkKey,
    withdrawWork,
    restoreWork,
    deleteWork,
    publishedPostCount,
    visibleResourceCount,
    totalPublishedWorks,
    totalAllWorks,
    totalPendingCount,
    totalRejectedCount,
    totalDownloads,
    totalLikes,
    totalPostReplies,
    featuredPostCount,
    avgDownloadsPerResource,
    weightedRating,
    levelProgress,
    quotaRows,
    combinedQuota,
    topStorageConsumers: computed(() => overview.value?.topStorageConsumers ?? []),
    typeBreakdown,
    auditSegments,
    timeline6m: computed(() => overview.value?.timeline6m ?? []),
    timeline30d: computed(() => overview.value?.timeline30d ?? []),
    rejectedQueue: computed(() => overview.value?.rejectedQueue ?? []),
    unifiedWorks,
    dates7d,
    worksTotal,
    worksPage: computed(() => page.value),
    worksPageSize: WORKS_PAGE_SIZE,
    isWorksLoading,
    searchKeyword: computed(() => searchKeyword.value),
    kindFilter: computed({get: () => kind.value, set: setKindFilter}),
    setSearchKeyword,
    submitSearch,
    clearSearch,
    setKindFilter,
    setWorksPage,
    refreshAll,
    removeForumDraft,
  }
}

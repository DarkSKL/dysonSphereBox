import {useQuery} from '@tanstack/vue-query'
import {ref} from 'vue'
import {StudioOverview} from '../../../wailsjs/go/community/CommunityService'
import {community as communityModels} from '../../../wailsjs/go/models'
import {accountSessionKey, syncAccountSessionFromBackend} from '../system/account'
import type {
  StudioOverviewDetail, StudioOverviewQuery, StudioRejectedItem, StudioOverviewResult, StudioWorkItem, StudioWorksQuery, StudioWorksView,
} from '../../types/studio'
import {CommunityError, hasCommunityBridgeMethod, normalizeCommunityError} from './community'
import {queryClient, scopedQueries} from '../query'
import {readAuthorReviewFeedback} from '../../utils/moderation-feedback'

// 创作台按账号会话共享服务端结果，作品筛选变化时保留独立的全量概览投影。
const resource = scopedQueries('studio', accountSessionKey, true)
const revision = ref(0)
let latestWorksRead = 0
let latestOverviewRead = 0

const overviewKey = () => ['studio', accountSessionKey.value, 'overview'] as const
const worksKey = ({kind, keyword}: StudioWorksQuery) => ['studio', accountSessionKey.value, 'works', kind, keyword] as const

const view = resource('response', async (query: StudioOverviewQuery, force, snapshotOnly): Promise<StudioOverviewResult> => {
  const sessionKey = accountSessionKey.value
  if (!hasCommunityBridgeMethod('StudioOverview')) throw new CommunityError('unsupported', '当前桌面进程尚未提供创作台聚合查询。')
  try {
    const result = await StudioOverview(communityModels.StudioOverviewRequest.createFrom({
      ...query, sessionKey, force, snapshotOnly,
    }))
    if (sessionKey !== accountSessionKey.value) throw new CommunityError('stale', '账号会话已切换。')
    const list = result.works.list.map((item): StudioWorkItem => ({
      ...item,
      ...readAuthorReviewFeedback(item.statusKey === 'rejected' ? item : undefined),
      kind: item.kind as StudioWorkItem['kind'],
      resourceType: (item.resourceType || undefined) as StudioWorkItem['resourceType'],
      statusKey: item.statusKey as StudioWorkItem['statusKey'],
      impactScore: item.kind === 'post'
        ? Math.round(item.views * 0.2) + item.likes * 3 + item.favorites * 3 + item.replies * 4 + (item.isFeatured ? 20 : 0)
        : item.downloads + item.likes * 4 + item.ratingCount * 3,
    }))
    const overview = result.overview && {
      ...result.overview,
      rejectedQueue: (result.overview.rejectedQueue ?? []).map((item): StudioRejectedItem => ({
        ...item,
        ...readAuthorReviewFeedback(item),
        kind: item.kind === 'post' ? 'post' : 'resource',
      })),
    } as StudioOverviewDetail | undefined
    return {overview, works: {...result.works, dates7d: result.dates7d, list}}
  } catch (error) {
    if (sessionKey !== accountSessionKey.value) throw new CommunityError('stale', '账号会话已切换。')
    const failure = normalizeCommunityError(error)
    if (failure.reason === 'unauthorized' || failure.reason === 'passwordRequired' || failure.reason === 'stale') {
      void syncAccountSessionFromBackend(failure.reason, failure.message)
    }
    throw failure
  }
})

/** 仅投影原会话的最新读取。作品和概览可分别接纳较早启动的全量查询。 */
async function read(query: StudioOverviewQuery, options: {force?: boolean; snapshotOnly?: boolean} = {}): Promise<StudioWorksView | undefined> {
  const scope = accountSessionKey.value
  if (!scope) return
  const sequence = options.snapshotOnly ? latestWorksRead : ++latestWorksRead
  if (query.includeOverview && !options.snapshotOnly) latestOverviewRead = sequence
  const result = options.snapshotOnly
    ? await view.sync(query, {snapshotOnly: true})
    : await view.load(query, options.force)
  if (!result || scope !== accountSessionKey.value) return
  if (sequence === latestOverviewRead && result.overview) queryClient.setQueryData(overviewKey(), result.overview)
  if (sequence === latestWorksRead) {
    queryClient.setQueryData(worksKey(query), result.works)
    return result.works
  }
}

/** 只回读与当前查询完全匹配的 Go 快照，参数顺序及编码差异由 URLSearchParams 消除。 */
function matchesSnapshot(target: string, query: StudioOverviewQuery): boolean {
  const actual = new URLSearchParams(target.slice(1))
  const expected = new URLSearchParams({
    page: String(query.page), pageSize: String(query.pageSize), kind: query.kind, includeOverview: String(query.includeOverview),
  })
  if (query.keyword) expected.set('keyword', query.keyword)
  actual.sort()
  expected.sort()
  return target.startsWith('?') && actual.toString() === expected.toString()
}

export const studioRepository = {
  read,
  matchesSnapshot,
  revision,
  useRequest: (query: () => StudioOverviewQuery | undefined) => view.use(query, () => false),
  useOverview: () => useQuery<StudioOverviewDetail>(() => ({queryKey: overviewKey(), enabled: false}), queryClient),
  useWorks: (query: () => StudioWorksQuery) => useQuery<StudioWorksView>(() => ({queryKey: worksKey(query()), enabled: false}), queryClient),
}

/** 写后由已打开的创作台重读概览和当前作品页；编辑期间延至切回总览时读取。 */
export function refreshStudioOverview(): void {
  revision.value++
}

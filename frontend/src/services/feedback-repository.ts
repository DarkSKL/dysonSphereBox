import {ref} from 'vue'
import {accountSessionKey} from '../pages/services/account'
import type {StarDetail} from '../types/feedback'
import {FeedbackError, feedbackCall, fetchFeedbackLimits} from './feedback'
import {checkFeedbackStarPrecheck} from '../utils/moderation-feedback'
import {queryClient, refreshQueries, scopedQueries} from './query'

const resource = scopedQueries('feedback', accountSessionKey)
type PageKey = readonly [page: number, pageSize: number]
type DetailKey = readonly [starId: string, page: number, pageSize: number, locateEntryId?: string]

/** 星星详情与个人分页按账号共享，星图增量流继续使用服务端版本协议。 */
export const feedbackRepository = {
  limits: resource('limits', (_: true) => fetchFeedbackLimits()),
  detail: resource('detail', ([starId, page, pageSize, locateEntryId]: DetailKey) =>
    feedbackCall('Detail', {starId, page, pageSize, locateEntryId})),
  mine: resource('mine', ([page, pageSize]: PageKey) => feedbackCall('Mine', {page, pageSize})),
}

type FeedbackWrite = 'Publish' | 'Edit' | 'Reply' | 'Like' | 'Withdraw' | 'Seen'

// SSE 由全局消息中心按会话接收。星图使用版本增量协议，通过代次同步重读，避免每个缓存页面重复订阅。
const updateRevision = ref(0)
export const feedbackUpdateRevision = (): number => updateRevision.value

export function invalidateFeedbackQueries(): void {
  if (!accountSessionKey.value) return
  updateRevision.value++
  void refreshQueries({queryKey: ['feedback', accountSessionKey.value]})
}

// 定位键包含目标发言，不能覆盖默认第一页。后续常规查询直接复用服务器实际返回的分页。
export function projectLocatedDetail(detail: StarDetail, pageSize: number): number {
  const page = detail.replies.page || 1
  queryClient.setQueryData(feedbackRepository.detail.keyOf([detail.starId, page, pageSize]), detail)
  return page
}

// =============== 详情查询过滤器 ===============
// 说明：按星 ID 精准定位当前账号下所有讨论分页的详情缓存，用于写入后中止旧请求与即时投影。
function detailFilterForStar(starId: string) {
  return {
    ...feedbackRepository.detail.filter(),
    predicate: ({queryKey}: {queryKey: readonly unknown[]}) => {
      const key = queryKey[3]
      return Array.isArray(key) && key[0] === starId
    },
  }
}

// =============== 反馈写入与缓存校准 ===============
// 说明：写入前先中止在途旧查询，防止旧响应覆写新态；点赞结果立即投影到本地详情缓存，发布仅标失效交由上层拉取首页避免竞态。
export async function commitFeedback<K extends FeedbackWrite>(operation: K, input: Parameters<typeof feedbackCall<K>>[1]) {
  const scope = accountSessionKey.value
  if (scope && (operation === 'Publish' || operation === 'Edit') && 'body' in input) {
    const limits = await feedbackRepository.limits.load(true).catch(() => undefined)
    if (scope !== accountSessionKey.value) throw new FeedbackError('stale', '账号会话已切换。')
    const keepIDs = 'keepImageIds' in input ? input.keepImageIds : undefined
    const hasNewImage = Boolean(input.imagePaths?.length)
    // 编辑调用如未声明保留列表，仍由服务器裁定已有附件和正文的组合。
    if (operation === 'Publish' || hasNewImage || keepIDs != null) {
      const blocked = checkFeedbackStarPrecheck(input.body, hasNewImage || Boolean(keepIDs?.length), limits?.precheck)
      if (blocked) throw new FeedbackError(blocked.errorCode, blocked.reason, undefined, blocked)
    }
  }
  const result = await feedbackCall(operation, input)
  if (scope !== accountSessionKey.value) return result
  if (operation === 'Publish') {
    const mineFilter = feedbackRepository.mine.filter()
    await queryClient.cancelQueries(mineFilter)
    if (scope !== accountSessionKey.value) return result
    // 发布后由页面编排同步切换至「我的星星」第 1 页并触发拉取；此处仅取消旧请求并标失效，避免与 loadMine(1) 互相取消。
    await queryClient.invalidateQueries({...mineFilter, refetchType: 'none'})
    return result
  }
  if (operation !== 'Like') {
    const mineFilter = feedbackRepository.mine.filter()
    await queryClient.cancelQueries(mineFilter)
    if (scope !== accountSessionKey.value) return result
    void queryClient.invalidateQueries(mineFilter)
  }
  if (operation !== 'Seen' && 'starId' in input) {
    const detailFilter = detailFilterForStar(input.starId)
    await queryClient.cancelQueries(detailFilter)
    if (scope !== accountSessionKey.value) return result
    if (operation === 'Like') {
      const likeResult = result as {liked: boolean; likeCount: number}
      // 点赞成功后立即把服务端权威结果投影到当前星的所有详情缓存，避免按钮解锁瞬间仍显示旧态导致连点重发同一值。
      queryClient.setQueriesData<StarDetail>(detailFilter, (current) => (
        current && current.starId === input.starId
          ? {...current, liked: likeResult.liked, likeCount: likeResult.likeCount}
          : current
      ))
    }
    void queryClient.invalidateQueries(detailFilter)
  }
  return result
}

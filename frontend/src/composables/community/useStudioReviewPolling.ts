import {onBeforeUnmount, ref, watch, type Ref} from 'vue'
import {accountSessionKey} from '../../services/system/account'
import {serverEffectiveAddress} from '../../services/system/server'
import {fetchForumMyPostDetail, fetchForumPublicationReview} from '../../services/forum/forum'
import {forumRepository} from '../../services/forum/forum-repository'
import {marketRepository} from '../../services/community/market'
import {refreshStudioOverview} from '../../services/community/studio-repository'
import {readAuthorReviewFeedback} from '../../utils/moderation-feedback'
import type {ForumPublicationReview} from '../../types/forum'
import type {ResourceDetail} from '../../types/market'
import type {CreatorStudioReceipt} from './useCreatorStudio'

// =============== 创作台投稿审核结果实时轮询 ===============
// 说明：在帖子或资源提交进入自动审核（pending）后，按渐进节奏强制穿透缓存查询服务端最新状态；
//       一旦检测到审核通过、转人工或驳回，立即回写当前标签回执并静默刷新对应列表与创作台统计。
// 边界：单轮最多查询 24 次（约 90 秒）后转入静默等待态并提供手动立即查询；切号、切服或关闭标签时彻底清理定时器。

const FAST_POLL_COUNT = 8
const FAST_INTERVAL_MS = 2500
const SLOW_INTERVAL_MS = 4500
const MAX_POLL_ATTEMPTS = 24

function nextPollDelay(attempt: number): number {
  return attempt < FAST_POLL_COUNT ? FAST_INTERVAL_MS : SLOW_INTERVAL_MS
}

function resolvePostReceiptUpdate(
  current: CreatorStudioReceipt,
  status: string,
  reason?: string,
  review?: Pick<ForumPublicationReview, 'rejectKind' | 'suggestions' | 'issueTags'>,
): CreatorStudioReceipt | null {
  if (status === 'published' || status === 'approved') {
    return {
      ...current,
      state: 'published',
      reviewReason: undefined,
      message: current.isEdit
        ? '帖子修订已通过审核并同步生效，现在可以前往论坛查看最新内容。'
        : '帖子已通过审核并公开发布，现在可以直达论坛查看或继续创作。',
    }
  }
  if (status === 'manual') {
    return {...current, state: 'manual', reviewReason: reason, message: '帖子已转入人工复核，复核结果将通过站内信通知。'}
  }
  if (status === 'rejected') {
    const trimmed = reason?.trim() || ''
    return {
      ...current,
      state: 'rejected',
      ...readAuthorReviewFeedback(review),
      reviewReason: trimmed || undefined,
      message: trimmed || '帖子未能通过自动审核，请根据说明修改后重新提交。',
    }
  }
  return null
}

function resolveResourceReceiptUpdate(
  current: CreatorStudioReceipt,
  detail: ResourceDetail,
): CreatorStudioReceipt | null {
  const {state, reviewReason, pendingRevision} = detail
  // 已上架资源的修订/发新版：审核状态记录在 pendingRevision，通过后 pendingRevision 会清空且主状态保持 visible。
  if (current.isEdit && state === 'visible') {
    const revState = pendingRevision?.state || ''
    if (!revState || revState === 'visible') {
      return {
        ...current,
        state: 'visible',
        reviewReason: undefined,
        message: '资源修订已通过审核并生效，现在可以在资源市场查看最新版本。',
      }
    }
    if (revState === 'manual') {
      return {
        ...current,
        state: 'manual',
        reviewReason: pendingRevision?.reason?.trim() || undefined,
        message: '资源修订已转入人工复核队列，复核完成后将通过站内信通知。',
      }
    }
    if (revState === 'rejected') {
      const trimmed = pendingRevision?.reason?.trim() || reviewReason?.trim() || ''
      return {
        ...current,
        state: 'rejected',
        ...readAuthorReviewFeedback(pendingRevision),
        reviewReason: trimmed || undefined,
        message: trimmed || '资源修订未能通过自动审核，请查看原因并修改后重新提交。',
      }
    }
    return null
  }

  if (state === 'visible') {
    return {
      ...current,
      state: 'visible',
      reviewReason: undefined,
      message: '资源已通过审核并公开上架，现在可以直达资源市场查看详情。',
    }
  }
  if (state === 'manual') {
    return {
      ...current,
      state: 'manual',
      reviewReason: reviewReason?.trim() || undefined,
      message: '资源已转入人工复核队列，复核完成后将通过站内信告知。',
    }
  }
  if (state === 'rejected') {
    const trimmed = reviewReason?.trim() || ''
    return {
      ...current,
      state: 'rejected',
      ...readAuthorReviewFeedback(detail),
      reviewReason: trimmed || undefined,
      message: trimmed || '资源未能通过自动审核，请查看原因并修改后重新提交。',
    }
  }
  return null
}

export function useStudioReviewPolling(
  receipt: Ref<CreatorStudioReceipt>,
  onResolved: (next: CreatorStudioReceipt) => void,
) {
  const isPolling = ref(false)
  const isChecking = ref(false)
  const timedOut = ref(false)
  const attemptCount = ref(0)
  const elapsedSeconds = ref(0)
  const pollTick = ref(0)

  let pollTimer: number | undefined
  let clockTimer: number | undefined
  let runSeq = 0
  let startedAt = 0

  function clearTimers(): void {
    if (pollTimer !== undefined) {
      window.clearTimeout(pollTimer)
      pollTimer = undefined
    }
    if (clockTimer !== undefined) {
      window.clearInterval(clockTimer)
      clockTimer = undefined
    }
  }

  function stop(): void {
    runSeq += 1
    clearTimers()
    isPolling.value = false
    isChecking.value = false
  }

  function startClock(): void {
    if (clockTimer !== undefined) return
    startedAt = Date.now()
    elapsedSeconds.value = 0
    clockTimer = window.setInterval(() => {
      elapsedSeconds.value = Math.max(0, Math.floor((Date.now() - startedAt) / 1000))
    }, 1000)
  }

  async function syncRepositoriesAfterResolve(kind: CreatorStudioReceipt['kind']): Promise<void> {
    refreshStudioOverview()
    if (kind === 'post') {
      void Promise.allSettled([
        forumRepository.posts.refresh(),
        forumRepository.myPosts.refresh(),
        forumRepository.overview.refresh(),
      ])
    } else {
      void Promise.allSettled([
        marketRepository.home.refresh(),
        marketRepository.mine.refresh(),
        marketRepository.overview.refresh(),
      ])
    }
  }

  async function probeOnce(seq: number): Promise<boolean> {
    const current = receipt.value
    const session = accountSessionKey.value
    if (seq !== runSeq || !session || current.state !== 'pending' || (!current.targetId && !current.reviewId)) {
      return true
    }

    isChecking.value = true
    attemptCount.value += 1
    pollTick.value += 1
    try {
      let nextReceipt: CreatorStudioReceipt | null = null
      if (current.kind === 'post') {
        if (current.reviewId) {
          const review = await fetchForumPublicationReview(String(current.reviewId))
          if (seq !== runSeq || session !== accountSessionKey.value) return true
          nextReceipt = resolvePostReceiptUpdate(
            {...current, targetId: review.postId || current.targetId}, review.status, review.reason, readAuthorReviewFeedback(review),
          )
        } else {
          const detail = await fetchForumMyPostDetail(current.targetId, true)
          if (seq !== runSeq || session !== accountSessionKey.value) return true
          const reason = detail.reviewReason || detail.moderationReason || detail.review?.reason
          const status = detail.review?.status === 'manual' ? 'manual' : detail.status
          nextReceipt = resolvePostReceiptUpdate(current, status, reason, detail.review)
        }
      } else {
        const detail = await marketRepository.detail.load(current.targetId, true)
        if (seq !== runSeq || session !== accountSessionKey.value) return true
        if (detail) {
          nextReceipt = resolveResourceReceiptUpdate(current, detail)
        }
      }

      if (nextReceipt) {
        stop()
        void syncRepositoriesAfterResolve(current.kind)
        onResolved(nextReceipt)
        return true
      }
      return false
    } catch {
      // 网络短暂抖动或服务端尚未落库时继续后续轮询，不向用户抛打断性报错。
      return false
    } finally {
      if (seq === runSeq) {
        isChecking.value = false
      }
    }
  }

  function scheduleNext(seq: number): void {
    if (seq !== runSeq) return
    if (attemptCount.value >= MAX_POLL_ATTEMPTS) {
      clearTimers()
      isPolling.value = false
      timedOut.value = true
      return
    }
    const delay = nextPollDelay(attemptCount.value)
    pollTimer = window.setTimeout(async () => {
      pollTimer = undefined
      const resolved = await probeOnce(seq)
      if (!resolved && seq === runSeq) {
        scheduleNext(seq)
      }
    }, delay)
  }

  function begin(immediate = false): void {
    stop()
    const current = receipt.value
    if (current.state !== 'pending' || (!current.targetId && !current.reviewId) || !accountSessionKey.value) {
      timedOut.value = false
      return
    }
    const seq = ++runSeq
    isPolling.value = true
    timedOut.value = false
    attemptCount.value = 0
    startClock()

    if (immediate) {
      void probeOnce(seq).then((resolved) => {
        if (!resolved && seq === runSeq) {
          scheduleNext(seq)
        }
      })
      return
    }
    // 首次提交后等待 1.8s 再发起首次轮询，避开服务端异步任务尚未入队的瞬间窗口。
    pollTimer = window.setTimeout(async () => {
      pollTimer = undefined
      const resolved = await probeOnce(seq)
      if (!resolved && seq === runSeq) {
        scheduleNext(seq)
      }
    }, 1800)
  }

  function checkNow(): void {
    if (receipt.value.state !== 'pending' || isChecking.value) return
    if (timedOut.value) {
      begin(true)
      return
    }
    if (pollTimer !== undefined) {
      window.clearTimeout(pollTimer)
      pollTimer = undefined
    }
    const seq = runSeq
    void probeOnce(seq).then((resolved) => {
      if (!resolved && seq === runSeq) {
        scheduleNext(seq)
      }
    })
  }

  watch(
    () => [receipt.value.kind, receipt.value.targetId, receipt.value.reviewId, receipt.value.state, accountSessionKey.value, serverEffectiveAddress.value] as const,
    ([, targetId, reviewId, state, session]) => {
      if (state === 'pending' && (targetId > 0 || reviewId) && session) {
        begin(false)
      } else {
        stop()
        timedOut.value = false
      }
    },
    {immediate: true},
  )

  onBeforeUnmount(() => {
    stop()
  })

  return {
    isPolling,
    isChecking,
    timedOut,
    attemptCount,
    elapsedSeconds,
    pollTick,
    checkNow,
    stop,
  }
}

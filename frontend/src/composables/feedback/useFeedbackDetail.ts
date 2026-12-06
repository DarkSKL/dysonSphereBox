import {computed, onScopeDispose, ref, watch, type Ref} from 'vue'

import {accountSessionKey} from '../../pages/services/account'
import {isCancelledError} from '@tanstack/vue-query'
import {FeedbackError} from '../../services/feedback'
import {commitFeedback, feedbackRepository} from '../../services/feedback-repository'
import type {StarDetail} from '../../types/feedback'

const DISCUSSION_PAGE_SIZE = 20

// =============== 独立详情与可见性 ===============
// 说明：星图移动不切换阅读目标，重新取数只更新当前目标、页码和会话。
export function useFeedbackDetail(foreground: Ref<boolean>, onUnavailable: (starId: string) => void) {
  const target = ref('')
  const highlightedEntry = ref('')
  const page = ref(1)
  const busy = ref(false)
  const unavailable = ref(false)
  const query = feedbackRepository.detail.use(() => target.value
    ? [target.value, page.value, DISCUSSION_PAGE_SIZE] : undefined,
    () => foreground.value && !unavailable.value)
  const detail = computed(() => {
    const data = query.data.value
    return !unavailable.value && data?.starId === target.value && !data.withdrawn ? data : null
  })
  const error = computed(() => {
    if (unavailable.value) return '这颗星已不可用。'
    const failure = query.error.value
    if (!failure || isCancelledError(failure)) return ''
    return failure instanceof Error ? failure.message : '详情加载失败。'
  })
  let selection = 0
  let lastSeenVersion = ''

  function close(): void {
    selection++
    target.value = ''
    highlightedEntry.value = ''
    page.value = 1
    busy.value = false
    unavailable.value = false
    lastSeenVersion = ''
  }

  function open(starId: string, contentId = ''): void {
    close()
    target.value = starId
    highlightedEntry.value = contentId
    void refresh()
  }

  // 仅推进到当前页实际收到的已公开玩家留言，审核游标使用精确的十进制字符串。
  async function markSeen(snapshot: StarDetail, scope: number): Promise<void> {
    if (!foreground.value || !snapshot.owned || snapshot.withdrawn) return
    const entries = snapshot.replies.list ?? []
    const newest = entries.reduce((latest, entry) => {
      const version = entry.reviewVersion
      if (entry.kind !== 'comment' || entry.reviewState !== 'approved' || !/^\d+$/.test(version)) return latest
      return version.length > latest.length || (version.length === latest.length && version > latest) ? version : latest
    }, '')
    if (!newest || newest.length < lastSeenVersion.length ||
      (newest.length === lastSeenVersion.length && newest <= lastSeenVersion)) return
    try {
      await commitFeedback('Seen', {starId: snapshot.starId, reviewVersion: newest})
      if (scope === selection) {
        if (newest.length > lastSeenVersion.length || (newest.length === lastSeenVersion.length && newest > lastSeenVersion)) {
          lastSeenVersion = newest
        }
      }
    } catch {
      // 游标失败不影响阅读，下次详情同步继续尝试。
    }
  }

  function clearUnavailable(starId: string): void {
    if (target.value !== starId || unavailable.value) return
    selection++
    busy.value = false
    unavailable.value = true
    onUnavailable(starId)
  }

  async function refresh(quiet = false, force = false): Promise<void> {
    if (!target.value || (unavailable.value && quiet)) return
    const scope = ++selection
    const starId = target.value
    busy.value = !quiet
    unavailable.value = false
    try {
      await feedbackRepository.detail.load([starId, page.value, DISCUSSION_PAGE_SIZE], force || quiet)
    } catch {
      // 当前目标的查询错误由详情面板展示。
    } finally {
      if (scope === selection) busy.value = false
    }
  }

  watch([query.data, query.dataUpdatedAt, query.error], ([data, , failure]) => {
    if (!target.value) return
    if (data?.withdrawn || (failure instanceof FeedbackError && failure.reason === 'unavailable')) {
      clearUnavailable(target.value)
    } else if (data?.starId === target.value) {
      void markSeen(data, selection)
    }
  })

  function changePage(next: number): void {
    page.value = next
    void refresh(false, true)
  }

  watch(accountSessionKey, close, {flush: 'sync'})
  onScopeDispose(close)

  return {target, detail, highlightedEntry, busy, error, unavailable, refresh, open, close, changePage, clearUnavailable}
}


import {isCancelledError} from '@tanstack/vue-query'
import {computed, ref, watch, type Ref} from 'vue'
import {accountSessionKey} from '../../services/system/account'
import {feedbackRepository} from '../../services/community/feedback-repository'
import type {MyStar, Page} from '../../types/feedback'

const PERSONAL_PAGE_SIZE = 12

function emptyPage<T>(page: number): Page<T> {
  return {page, pageSize: PERSONAL_PAGE_SIZE, total: 0, list: []}
}

function errorText(error: unknown, fallback: string): string {
  if (!error || isCancelledError(error)) return ''
  return error instanceof Error ? error.message : fallback
}

// 我的星星保留 newComment 提示，站内信和已读操作由全局消息中心负责。
export function useFeedbackPersonal(foreground: Ref<boolean>) {
  const minePage = ref(0)
  const mineQuery = feedbackRepository.mine.use(() => minePage.value ? [minePage.value, PERSONAL_PAGE_SIZE] : undefined,
    () => foreground.value)

  const mine = computed(() => ({
    page: mineQuery.data.value ?? emptyPage<MyStar>(minePage.value || 1),
    busy: mineQuery.isLoading.value,
    error: errorText(mineQuery.error.value, '无法读取我的星星。'),
  }))

  async function loadMine(page = minePage.value || 1, _quiet = false): Promise<void> {
    if (!accountSessionKey.value) return
    minePage.value = page
    try {
      await feedbackRepository.mine.load([page, PERSONAL_PAGE_SIZE])
    } catch {
      // 查询失败由面板展示，静默轮询保留已加载数据。
    }
  }

  watch(accountSessionKey, () => { minePage.value = 0 }, {flush: 'sync'})

  return {mine, loadMine}
}

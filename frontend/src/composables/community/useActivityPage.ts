import {computed, onActivated, onBeforeUnmount, onDeactivated, ref, watch, type Ref} from 'vue'
import {accountNeedsPasswordChange, accountSessionKey, accountSessionReady} from '../../services/system/account'
import {ActivityError} from '../../services/community/activity'
import {activityRepository} from '../../services/community/activity-repository'
import {queryClient} from '../../services/query'
import {isValidActivitySlug} from '../../types/activity'

// 活动详情按账号和活动共享一次读取，输入仍由各视图维护。最后一份视图离开才清理私有快照。
const activityReaders = new Map<string, Set<Ref<boolean>>>()

/** 每个工作区路由实例只订阅自己的标识，失活立即释放私人视图及未完成的读取。 */
export function useActivityDetail(slug: string) {
  const active = ref(true)
  const validSlug = isValidActivitySlug(slug) ? slug : undefined
  const leader = ref(false)
  watch([active, accountSessionKey], ([current, account], _, cleanup) => {
    if (!current || !account || !validSlug) return
    const key = JSON.stringify([account, validSlug])
    const filter = activityRepository.filter(validSlug)
    const readers = activityReaders.get(key) ?? new Set<Ref<boolean>>()
    activityReaders.set(key, readers)
    leader.value = readers.size === 0
    readers.add(leader)
    cleanup(() => {
      readers.delete(leader)
      leader.value = false
      const next = readers.values().next().value
      if (next) next.value = true
      else {
        activityReaders.delete(key)
        queryClient.removeQueries(filter)
      }
    })
  }, {immediate: true, flush: 'sync'})
  const query = activityRepository.use(() => active.value ? validSlug : undefined, () => leader.value)
  const reason = computed(() => {
    if (!validSlug) return 'invalid'
    if (!accountSessionKey.value && accountSessionReady.value) return accountNeedsPasswordChange.value ? 'passwordRequired' : 'unauthorized'
    if (!query.error.value) return ''
    return query.error.value instanceof ActivityError ? query.error.value.reason : 'requestFailed'
  })
  const activity = computed(() => {
    const entry = query.data.value
    if (!active.value || !entry || entry.sessionKey !== accountSessionKey.value || entry.detail.slug !== validSlug
      || ['notFound', 'unsupported', 'bridgeUnsupported', 'forbidden', 'unauthorized', 'passwordRequired'].includes(reason.value)) return null
    return entry.detail
  })
  const loading = computed(() => Boolean(validSlug && !activity.value
    && (!accountSessionReady.value || query.isFetching.value)))
  async function reload(): Promise<void> {
    if (!active.value || !accountSessionKey.value || !validSlug) return
    await activityRepository.load(validSlug, true).catch(() => undefined)
  }
  function release(): void {
    active.value = false
  }
  onActivated(() => { active.value = true })
  onDeactivated(release)
  onBeforeUnmount(release)
  return {activity, active, loading, reload, reason, leader, fetching: query.isFetching}
}

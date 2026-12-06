import {computed, readonly, ref, watch} from 'vue'
import {accountSessionKey, verifiedAccountSession} from '../../pages/services/account'
import {SponsorError, verifySponsor} from '../../services/sponsor'
import type {SponsorVerification} from '../../types/sponsor'

// =============== 赞助权益实时核验共享状态 ===============
// 说明：集中缓存当前已验证账号的赞助核验快照，向首页戴森球定制等赞助专享功能提供统一鉴权入口；
//       与账号会话键严格绑定，并在赞助卡片完成核验或订单认领时即时同步，避免重复请求与跨号串态。
// 使用：页面调用 useSponsorAccess() 读取登录/赞助状态并调用 checkSponsorAccess() 执行单飞核验；
//       useSponsorCard 在拿到最新 verify/claim 结果后调用 syncSponsorVerification() 同步缓存。
// 边界：不持有账号凭据，未登录时直接返回 unauthenticated；网络或服务异常返回 error，绝不误判为非赞助用户。

export type SponsorAccessCheckResult =
  | {readonly status: 'unauthenticated'}
  | {readonly status: 'allowed'; readonly verification: SponsorVerification}
  | {readonly status: 'not_sponsor'; readonly verification: SponsorVerification}
  | {readonly status: 'error'; readonly reason: string; readonly message: string}

const ACTIVE_SPONSOR_CACHE_TTL_MS = 5 * 60 * 1000

const cachedSessionKey = ref('')
const cachedVerification = ref<SponsorVerification | null>(null)
const cachedAt = ref(0)
const checking = ref(false)

let verifySequence = 0
let inflightSessionKey = ''
let inflightPromise: Promise<SponsorAccessCheckResult> | null = null

/** 判断一份赞助核验快照是否具备有效赞助身份。 */
export function isSponsorMemberActive(data: SponsorVerification | null): boolean {
  return Boolean(data && data.membership.state === 'unlocked' && data.membership.isActive)
}

function clearSponsorAccessCache(): void {
  verifySequence += 1
  cachedSessionKey.value = ''
  cachedVerification.value = null
  cachedAt.value = 0
  checking.value = false
  inflightSessionKey = ''
  inflightPromise = null
}

// 账号切换、退出登录或切服导致 sessionKey 变化时立即清空旧账号的赞助缓存，防止跨号串权。
watch(accountSessionKey, (nextKey, prevKey) => {
  if (nextKey !== prevKey) {
    clearSponsorAccessCache()
  }
}, {immediate: true})

/** 将赞助卡片或认领流程取得的最新核验结果同步至共享缓存。 */
export function syncSponsorVerification(sessionKey: string, data: SponsorVerification): void {
  if (!sessionKey || sessionKey !== accountSessionKey.value) return
  cachedSessionKey.value = sessionKey
  cachedVerification.value = data
  cachedAt.value = Date.now()
}

export function useSponsorAccess() {
  const isLoggedIn = computed(() => Boolean(verifiedAccountSession.value && accountSessionKey.value))

  const sponsorVerification = computed<SponsorVerification | null>(() => {
    const key = accountSessionKey.value
    if (!key || cachedSessionKey.value !== key) return null
    return cachedVerification.value
  })

  const isActiveSponsor = computed(() => isSponsorMemberActive(sponsorVerification.value))

  /**
   * 核验当前账号是否具备有效赞助身份。
   * - 已确认生效且在缓存有效期内的赞助用户直接放行（force=true 时强制回源刷新）。
   * - 尚未生效或未查询过时实时请求服务端 /client/sponsor/verify，确保刚赞助/认领即可立即解锁。
   */
  const checkSponsorAccess = async (options: {readonly force?: boolean} = {}): Promise<SponsorAccessCheckResult> => {
    const currentKey = accountSessionKey.value
    if (!verifiedAccountSession.value || !currentKey) {
      return {status: 'unauthenticated'}
    }

    const currentSnapshot = sponsorVerification.value
    if (
      !options.force
      && currentSnapshot
      && isSponsorMemberActive(currentSnapshot)
      && Date.now() - cachedAt.value < ACTIVE_SPONSOR_CACHE_TTL_MS
    ) {
      return {status: 'allowed', verification: currentSnapshot}
    }

    if (inflightPromise && inflightSessionKey === currentKey) {
      return inflightPromise
    }

    const seq = ++verifySequence
    checking.value = true
    inflightSessionKey = currentKey

    const task = (async (): Promise<SponsorAccessCheckResult> => {
      try {
        const data = await verifySponsor()
        if (seq !== verifySequence || currentKey !== accountSessionKey.value) {
          return {status: 'error', reason: 'stale', message: '账号会话已切换。'}
        }
        cachedSessionKey.value = currentKey
        cachedVerification.value = data
        cachedAt.value = Date.now()
        return isSponsorMemberActive(data)
          ? {status: 'allowed', verification: data}
          : {status: 'not_sponsor', verification: data}
      } catch (error) {
        if (seq !== verifySequence || currentKey !== accountSessionKey.value) {
          return {status: 'error', reason: 'stale', message: '账号会话已切换。'}
        }
        const err = error instanceof SponsorError
          ? error
          : new SponsorError('requestFailed', '无法验证赞助状态，请稍后重试。')
        if (err.reason === 'unauthorized') {
          return {status: 'unauthenticated'}
        }
        return {status: 'error', reason: err.reason, message: err.message}
      } finally {
        if (seq === verifySequence) {
          checking.value = false
          inflightSessionKey = ''
          inflightPromise = null
        }
      }
    })()

    inflightPromise = task
    return task
  }

  return {
    isLoggedIn,
    sponsorVerification,
    isActiveSponsor,
    checkingSponsor: readonly(checking),
    checkSponsorAccess,
  }
}

import {isCancelledError} from '@tanstack/vue-query'
import {computed} from 'vue'
import {accountSessionKey, verifiedAccountSession} from '../../pages/services/account'
import {SponsorError} from '../../services/sponsor'
import {sponsorRepository} from '../../services/sponsor-repository'
import type {SponsorVerification} from '../../types/sponsor'

// 赞助入口订阅同一权益查询。只有仍在有效期内的已核验权益可以直接用于放行。
export type SponsorAccessCheckResult =
  | {readonly status: 'unauthenticated'}
  | {readonly status: 'allowed'; readonly verification: SponsorVerification}
  | {readonly status: 'not_sponsor'; readonly verification: SponsorVerification}
  | {readonly status: 'error'; readonly reason: string; readonly message: string}

const ACTIVE_SPONSOR_CACHE_TTL_MS = 5 * 60 * 1000

/** 判断一份赞助核验快照是否具备有效赞助身份。 */
export function isSponsorMemberActive(data: SponsorVerification | null): boolean {
  return Boolean(data && data.membership.state === 'unlocked' && data.membership.isActive)
}

export function useSponsorAccess() {
  const isLoggedIn = computed(() => Boolean(verifiedAccountSession.value && accountSessionKey.value))
  const query = sponsorRepository.verification.use(() => true, () => false)
  const sponsorVerification = computed(() => query.data.value ?? null)
  const isActiveSponsor = computed(() => isSponsorMemberActive(sponsorVerification.value))

  async function checkSponsorAccess(options: {readonly force?: boolean} = {}): Promise<SponsorAccessCheckResult> {
    const key = accountSessionKey.value
    if (!isLoggedIn.value || !key) return {status: 'unauthenticated'}
    const current = sponsorVerification.value
    if (!options.force && current && isActiveSponsor.value
      && Date.now() - query.dataUpdatedAt.value < ACTIVE_SPONSOR_CACHE_TTL_MS) {
      return {status: 'allowed', verification: current}
    }
    try {
      const data = await sponsorRepository.verification.load(true, true)
      return isSponsorMemberActive(data)
        ? {status: 'allowed', verification: data}
        : {status: 'not_sponsor', verification: data}
    } catch (error) {
      if (key !== accountSessionKey.value || isCancelledError(error)) {
        return {status: 'error', reason: 'stale', message: '赞助状态已变化，请重试。'}
      }
      const err = error instanceof SponsorError
        ? error : new SponsorError('requestFailed', '无法验证赞助状态，请稍后重试。')
      if (err.reason === 'unauthorized') return {status: 'unauthenticated'}
      return {status: 'error', reason: err.reason, message: err.message}
    }
  }

  return {isLoggedIn, sponsorVerification, isActiveSponsor, checkingSponsor: query.isFetching, checkSponsorAccess}
}

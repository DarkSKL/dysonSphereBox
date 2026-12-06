import {accountSessionKey} from '../pages/services/account'
import type {CommunityBannerListResult} from '../types/community'
import {fetchCommunityBanners} from './community'
import {scopedQueries} from './query'

const resource = scopedQueries('community', accountSessionKey, true)

/** 轮播结果和服务端时间锚点随会话存放在响应式仓库。 */
export const communityRepository = {
  banners: resource('banners', async (
    _: true, force, snapshotOnly,
  ): Promise<CommunityBannerListResult & {serverTimeMono: number}> => {
    const result = await fetchCommunityBanners(force, snapshotOnly)
    return {...result, serverTimeMono: performance.now() - result.snapshotAgeMs}
  }),
}

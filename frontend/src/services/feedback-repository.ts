import {accountSessionKey} from '../pages/services/account'
import {feedbackCall} from './feedback'
import {refreshQueries, scopedQueries} from './query'

const resource = scopedQueries('feedback', accountSessionKey)
type PageKey = readonly [page: number, pageSize: number]
type DetailKey = readonly [starId: string, page: number, pageSize: number]

/** 星星详情与个人分页按账号共享，星图增量流继续使用服务端版本协议。 */
export const feedbackRepository = {
  detail: resource('detail', ([starId, page, pageSize]: DetailKey) => feedbackCall('Detail', {starId, page, pageSize})),
  mine: resource('mine', ([page, pageSize]: PageKey) => feedbackCall('Mine', {page, pageSize})),
  notices: resource('notices', ([page, pageSize]: PageKey) => feedbackCall('Notices', {page, pageSize})),
}

type FeedbackWrite = 'Publish' | 'Edit' | 'Reply' | 'Like' | 'Withdraw' | 'Seen' | 'ReadNotice'

/** 写入后按星星与个人索引的依赖刷新查询。 */
export async function commitFeedback<K extends FeedbackWrite>(operation: K, input: Parameters<typeof feedbackCall<K>>[1]) {
  const scope = accountSessionKey.value
  const result = await feedbackCall(operation, input)
  if (scope !== accountSessionKey.value) return result
  if (operation === 'ReadNotice') {
    void refreshQueries(feedbackRepository.notices.filter())
    return result
  }
  if (operation !== 'Like') void refreshQueries(feedbackRepository.mine.filter())
  if (operation !== 'Seen' && 'starId' in input) {
    void refreshQueries({...feedbackRepository.detail.filter(), predicate: ({queryKey}) => {
      const key = queryKey[3]
      return Array.isArray(key) && key[0] === input.starId
    }})
  }
  return result
}

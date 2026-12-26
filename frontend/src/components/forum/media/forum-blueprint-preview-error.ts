import {ForumError} from '../../../services/forum/forum'

// 说明：平面、工程图和立体预览统一解释资源状态与账号切换错误，解析异常保留原始提示。
export function formatPreviewError(error: unknown): string {
  if (error instanceof ForumError) {
    if (error.reason === 'notFound') return '该蓝图资源暂不可用或已下架'
    if (error.reason === 'stale' || error.reason === 'unauthorized') return '账号会话已变更，请重新登录后重试'
    return error.message
  }
  if (error instanceof Error && error.message.trim()) return error.message.trim()
  return '蓝图解析失败，请稍后重试'
}

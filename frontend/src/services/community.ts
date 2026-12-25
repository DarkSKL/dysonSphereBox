import * as communityBindings from '../../wailsjs/go/community/CommunityService'
import {forum as forumModels} from '../../wailsjs/go/models'
import {accountSessionKey, syncAccountSessionFromBackend} from '../pages/services/account'
import type {NoticeLatest} from '../pages/services/announcement'
import type {CommunityBannerActionType, CommunityBannerKind, CommunityBannerListResult} from '../types/community'
import type {ForumPage, ForumPostSummary} from '../types/forum'
import {queryClient, scopedQueries} from './query'

// =============== 社区首页 Wails 服务封装 ===============
// 说明：统一注入已验证账号 sessionKey、校验并发切号与标准化错误原因。
// 边界：不保存敏感令牌，不直接访问应用服务器；遇到登录失效或强制改密时同步重置前端会话。

export class CommunityError extends Error {
  constructor(readonly reason: string, message: string) {
    super(message)
  }
}

const errorLabels: Record<string, string> = {
  invalid: '社区首页请求参数无效。',
  unsupported: '当前服务器暂未提供社区首页轮播功能。',
  timeout: '社区首页请求超时，请稍后重试。',
  stale: '账号会话已切换。',
  canceled: '请求已取消。',
  unauthorized: '登录已失效，请重新登录。',
  passwordRequired: '请先在账号窗口修改密码。',
}

export function normalizeCommunityError(error: unknown): CommunityError {
  if (error instanceof CommunityError) return error
  const messageField = error && typeof error === 'object' && 'message' in error ? error.message : ''
  const raw = typeof error === 'string' ? error : typeof messageField === 'string' ? messageField : ''
  let payload: {reason?: string; message?: string} = {}
  try {
    const parsed: unknown = JSON.parse(raw)
    if (parsed && typeof parsed === 'object') payload = parsed as {reason?: string; message?: string}
  } catch {
    // 非结构化异常走默认错误映射
  }
  const reason = typeof payload.reason === 'string' ? payload.reason : 'requestFailed'
  const message = typeof payload.message === 'string' && payload.message.trim()
    ? payload.message.trim()
    : Object.hasOwn(errorLabels, reason) ? errorLabels[reason] : '读取社区首页轮播失败，请稍后重试。'
  return new CommunityError(reason, message)
}

export function hasCommunityBridgeMethod(name: keyof typeof communityBindings): boolean {
  const bridge = (window as Window & {go?: {community?: {CommunityService?: Record<string, unknown>}}}).go?.community?.CommunityService
  return typeof bridge?.[name] === 'function'
}

/** 已验证会话的聚合桥接统一处理切号和认证失败。 */
async function call<T>(name: keyof typeof communityBindings, read: (sessionKey: string) => Promise<T>): Promise<T> {
  const sessionKey = accountSessionKey.value
  if (!sessionKey) throw new CommunityError('stale', errorLabels.stale)
  if (!hasCommunityBridgeMethod(name)) throw new CommunityError('unsupported', errorLabels.unsupported)
  try {
    const result = await read(sessionKey)
    if (sessionKey !== accountSessionKey.value) throw new CommunityError('stale', errorLabels.stale)
    return result
  } catch (error) {
    if (sessionKey !== accountSessionKey.value) throw new CommunityError('stale', errorLabels.stale)
    const failure = normalizeCommunityError(error)
    if (failure.reason === 'unauthorized' || failure.reason === 'passwordRequired' || failure.reason === 'stale') {
      void syncAccountSessionFromBackend(failure.reason, failure.message)
    }
    throw failure
  }
}

const bootstrap = scopedQueries('community-bootstrap', accountSessionKey, true)('bootstrap',
  (_: true, force, snapshotOnly) => call('Bootstrap', (sessionKey) =>
    communityBindings.Bootstrap(forumModels.SessionRequest.createFrom({sessionKey, force, snapshotOnly})),
  ),
)

/** 引导结果由本会话首次读取共享，只有明确刷新才重验。 */
export async function loadCommunityBootstrap(force = false) {
  const result = force ? undefined : queryClient.getQueryData<Awaited<ReturnType<typeof bootstrap.load>>>(bootstrap.keyOf(true))
  return result ?? bootstrap.load(true, force)
}

export function readBootstrapNotice(result: Awaited<ReturnType<typeof loadCommunityBootstrap>>) {
  return result.noticeSessionId ? {
    sessionId: result.noticeSessionId,
    latest: result.latestNotice as unknown as NoticeLatest,
    sampledAt: performance.now() - result.snapshotAgeMs,
  } : undefined
}

/** 一次读取轮播与热门帖分页，保留服务端排期锚点。 */
export async function fetchCommunityHome(page: number, force = false, snapshotOnly = false): Promise<CommunityBannerListResult & {
  hotPosts: ForumPage<ForumPostSummary>
}> {
  const result = await call('Home', (sessionKey) =>
    communityBindings.Home(forumModels.SessionRequest.createFrom({sessionKey, force, snapshotOnly}), page, 12),
  )
  return {
    serverTime: result.serverTime,
    snapshotAgeMs: result.snapshotAgeMs ?? 0,
    nextChangeAt: result.nextChangeAt || undefined,
    items: (result.banners ?? []).map(item => ({
      ...item,
      kind: item.kind as CommunityBannerKind,
      action: {
        type: item.action.type as CommunityBannerActionType,
        postId: item.action.postId,
        announcementId: item.action.announcementId,
        activitySlug: item.action.activitySlug,
        url: item.action.url,
      },
    })),
    hotPosts: {...result.hotPosts, list: result.hotPosts.list as ForumPostSummary[]},
  }
}

export function fetchCommunityProfile(page: number, pageSize: number, status: string, force = false, snapshotOnly = false) {
  return call('ProfileOverview', (sessionKey) => communityBindings.ProfileOverview(
    forumModels.MyPostListRequest.createFrom({sessionKey, page, pageSize, status, force, snapshotOnly}),
  ))
}

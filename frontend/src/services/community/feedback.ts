import {ref} from 'vue'
import {parseModerationFeedback, type AuthorReviewFeedback, type ModerationFeedback, DEFAULT_FEEDBACK_PRECHECK, resolveModerationThresholds} from '../../utils/moderation-feedback'
import * as feedbackBindings from '../../../wailsjs/go/feedback/FeedbackService'
import {accountSessionKey, syncAccountSessionFromBackend} from '../system/account'
import {readUserMutedDetails, type UserMutedDetails} from '../../types/cocreator'
import type {
  DroppedImageInput, FeedbackLimits, MapSnapshot, MyStar, Page, ReviewState, SelectedImage, StarDetail, StarPreview, StarWrite,
} from '../../types/feedback'

interface FeedbackResponses {
  Map: MapSnapshot
  Preview: StarPreview
  Previews: {items?: StarPreview[] | null}
  Detail: StarDetail
  Mine: Page<MyStar>
  Publish: StarWrite
  Edit: StarWrite
  Reply: AuthorReviewFeedback & {id: string; reviewState: ReviewState; bodyVersion: string}
  Like: {liked: boolean; likeCount: number}
  Withdraw: {starId: string; withdrawn: boolean}
  Seen: {ok: boolean}
}

type Operation = keyof FeedbackResponses
type Request<K extends Operation> = Parameters<typeof feedbackBindings[K]>[0]
type NativeResponse<K extends Operation> = Awaited<ReturnType<typeof feedbackBindings[K]>>
type FeedbackBridge = Partial<Record<Operation, unknown>>

// =============== 星系深链 ===============
// 说明：已处于同一详情地址时，用户从消息中心再次选择可重新打开已关闭的详情。
const deepLinkRevision = ref(0)
export const feedbackDeepLinkRevision = (): number => deepLinkRevision.value
export function reopenFeedbackDeepLink(): void {
  deepLinkRevision.value++
}

export class FeedbackError extends Error {
  constructor(readonly reason: string, message: string, readonly details?: UserMutedDetails, readonly moderation?: ModerationFeedback) {
    super(message)
  }
}

const errorLabels: Record<string, string> = {
  unavailable: '这颗星已不可用。',
  versionChanged: '正文已更新。请阅读当前版本后再操作，草稿已保留。',
  editLocked: '正文已锁定，可以把当前草稿作为追评提交。',
  requestConflict: '这次提交与原请求不一致，请核对草稿后重新提交。',
  unsupported: '当前服务器暂未提供反馈星系。',
  timeout: '连接超时，请重试。已输入的内容会保留。',
  stale: '账号会话已切换。',
  canceled: '请求已取消。',
  unauthorized: '登录已过期，请重新登录。',
  passwordRequired: '请先在账号窗口修改密码。',
}

function normalizeError(error: unknown): FeedbackError {
  const blocked = parseModerationFeedback(error)
  if (blocked) return new FeedbackError(blocked.errorCode, blocked.reason, undefined, blocked)
  const messageField = error && typeof error === 'object' && 'message' in error ? error.message : ''
  const raw = typeof error === 'string' ? error : typeof messageField === 'string' ? messageField : ''
  let payload: Record<string, unknown> = {}
  try {
    const parsed: unknown = JSON.parse(raw)
    if (parsed && typeof parsed === 'object') payload = parsed as Record<string, unknown>
  } catch {
    // Wails 普通异常统一显示连接失败，避免将底层诊断内容带进业务界面。
  }
  const reason = typeof payload.reason === 'string' ? payload.reason : 'requestFailed'
  const message = typeof payload.message === 'string' ? payload.message : ''
  if (reason === 'userMuted') {
    return new FeedbackError(reason, message || '当前账号处于禁言状态，暂时无法提交。', readUserMutedDetails(payload))
  }
  return new FeedbackError(reason, errorLabels[reason] || message || '连接反馈星系失败，请重试。')
}

// 读取当前会话的发布门槛。无此端点的旧服务端自动使用默认阈值。
export async function fetchFeedbackLimits(): Promise<FeedbackLimits> {
  const key = accountSessionKey.value
  if (!key) throw new FeedbackError('stale', errorLabels.stale)
  try {
    const native = (window as Window & {go?: {feedback?: {FeedbackService?: {Limits?: unknown}}}}).go?.feedback?.FeedbackService
    if (typeof native?.Limits !== 'function') return {precheck: DEFAULT_FEEDBACK_PRECHECK}
    const result = await feedbackBindings.Limits(key)
    if (key !== accountSessionKey.value) throw new FeedbackError('stale', errorLabels.stale)
    return {precheck: resolveModerationThresholds(DEFAULT_FEEDBACK_PRECHECK, result.precheck)}
  } catch (error) {
    if (key !== accountSessionKey.value) throw new FeedbackError('stale', errorLabels.stale)
    const failure = error instanceof FeedbackError ? error : normalizeError(error)
    if (failure.reason === 'unsupported') return {precheck: DEFAULT_FEEDBACK_PRECHECK}
    if (failure.reason === 'unauthorized' || failure.reason === 'passwordRequired' || failure.reason === 'stale') {
      void syncAccountSessionFromBackend(failure.reason, failure.message)
    }
    throw failure
  }
}

// =============== 本地选图桥接 ===============
// 不经远端请求封装。令牌释放允许在切号后调用，晚到的选图结果也必须回收。
async function readImages(invoke: () => Promise<SelectedImage[]>): Promise<SelectedImage[]> {
  const key = accountSessionKey.value
  if (!key) throw new FeedbackError('stale', errorLabels.stale)
  try {
    const images = await invoke()
    if (key !== accountSessionKey.value) {
      await releaseLocalPreviews(images.map(image => image.previewToken))
      throw new FeedbackError('stale', errorLabels.stale)
    }
    return images
  } catch (error) {
    throw error instanceof FeedbackError ? error : normalizeError(error)
  }
}

export function selectImages(maxCount: number): Promise<SelectedImage[]> {
  return readImages(() => feedbackBindings.SelectImages(maxCount))
}

export function prepareImages(paths: string[], maxCount: number): Promise<SelectedImage[]> {
  return readImages(() => feedbackBindings.PrepareImages(paths, maxCount))
}

export function stageDroppedImages(items: DroppedImageInput[], maxCount: number): Promise<SelectedImage[]> {
  return readImages(() => feedbackBindings.StageDroppedImages(items, maxCount))
}

// 粘贴、裁剪和虚拟拖入没有磁盘路径，先限制读入量再交给 Go 校验魔数。路径拖入走 prepareImages。
export async function stageImageFiles(files: readonly File[], maxCount: number): Promise<SelectedImage[]> {
  const session = accountSessionKey.value
  if (files.length > Math.min(4, maxCount)) throw new FeedbackError('invalidInput', '图片数量超过剩余名额。')
  if (files.some(file => !file.size || file.size > 5 * 1024 * 1024)) {
    throw new FeedbackError('invalidInput', '图片不能为空，单张不能超过 5 MiB。')
  }
  const items = await Promise.all(files.map(file => new Promise<DroppedImageInput>((resolve, reject) => {
    const reader = new FileReader()
    const fail = () => reject(new FeedbackError('invalidInput', '无法读取图片，请重新选择。'))
    reader.onerror = reader.onabort = fail
    reader.onload = () => {
      if (typeof reader.result !== 'string') return fail()
      const extension = file.type === 'image/jpeg' ? 'jpg' : file.type === 'image/webp' ? 'webp' : 'png'
      const name = file.name.includes('.') ? file.name : `image.${extension}`
      resolve({name, contentBase64: reader.result.slice(reader.result.indexOf(',') + 1)})
    }
    reader.readAsDataURL(file)
  })))
  if (session !== accountSessionKey.value) throw new FeedbackError('stale', errorLabels.stale)
  return stageDroppedImages(items, maxCount)
}

export async function releaseLocalPreviews(tokens: string[]): Promise<void> {
  if (!tokens.length) return
  try {
    await feedbackBindings.ReleaseLocalPreviews(tokens)
  } catch {
    // 关闭窗口时桥可能已销毁，清理失败不能覆盖原有提交反馈。
  }
}

// =============== 桌面传输 ===============
// 说明：固定在调用开始时的已验证会话，收回旧会话回执。读取和写入均交给 Wails。
export async function feedbackCall<K extends Operation>(
  operation: K,
  input: Request<K>,
): Promise<FeedbackResponses[K]> {
  const sessionKey = accountSessionKey.value
  if (!sessionKey) throw new FeedbackError('stale', errorLabels.stale)
  try {
    const bridge = (window as Window & {go?: {feedback?: {FeedbackService?: FeedbackBridge}}}).go?.feedback?.FeedbackService
    if (typeof bridge?.[operation] !== 'function') throw new FeedbackError('unsupported', errorLabels.unsupported)
    const invoke = feedbackBindings[operation] as (request: Request<K>) => Promise<NativeResponse<K>>
    const result = await invoke({...input, sessionKey})
    if (sessionKey !== accountSessionKey.value) throw new FeedbackError('stale', errorLabels.stale)
    // 生成绑定把审核与处理的契约枚举声明为 string，并将可空列表声明为数组。
    return result as NativeResponse<K> & FeedbackResponses[K]
  } catch (error) {
    if (sessionKey !== accountSessionKey.value) throw new FeedbackError('stale', errorLabels.stale)
    const failure = error instanceof FeedbackError ? error : normalizeError(error)
    if (failure.reason === 'unauthorized' || failure.reason === 'passwordRequired' || failure.reason === 'stale') {
      void syncAccountSessionFromBackend(failure.reason, failure.message)
    }
    throw failure
  }
}

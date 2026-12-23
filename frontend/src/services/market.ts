import {loadCommunityBootstrap} from './community'
import {parseModerationFeedback, type ModerationFeedback, DEFAULT_MARKET_PRECHECK, checkMarketPrecheck, resolveModerationThresholds} from '../utils/moderation-feedback'
import {computed, ref, shallowRef, watch} from 'vue'
import * as bridge from '../../wailsjs/go/market/MarketService'
import {market as marketModels} from '../../wailsjs/go/models'
import {ListMechas, ListShells} from '../../wailsjs/go/environment/EnvironmentManagerService'
import {GetThunderstoreCatalog} from '../../wailsjs/go/modDependence/MarketplaceService'
import {accountSessionKey, requestOpenAccountModal, syncAccountSessionFromBackend} from '../pages/services/account'
import {serverAddressReady, serverEffectiveAddress} from '../pages/services/server'
import {FORUM_EMOJI_KEY_PATTERN} from '../utils/forum-emojis'
export {formatForumEmojiToken as formatMarketEmoji} from '../utils/forum-emojis'
import type {ForumSelectedLocalFile} from '../types/forum'
import type {
  DeleteResourceResult, LibraryCandidate, MarketCategory, MarketDraft, MarketImport, MarketOverview, MarketPage, MarketShare, MarketTarget,
  MarketDraftImage, MarketExistingImage, MarketLocalImage, MarketMediaDTO, MarketReviewImageDraft,
  MarketHideReviewResult, MarketLimits, MarketLocalImportRecord, MarketModerationReviewTarget, MarketReviewSubmitInput,
  ModMetaItem, ModPack, MyResourcesQuery, PublishResult, ResourceDetail, ResourceQuery, ResourceReviewDTO,
  ResourceSummary, ResourceType, ReviewsQuery,
} from '../types/market'
import {copyForumShareText, createForumRequestId, releaseForumLocalPreviews} from './forum'
import {queryClient, scopedQueries} from './query'
import {refreshStudioOverview} from './studio-repository'
import {checkModDependencies as checkEnvironmentModDependencies, inspectModPackage as inspectEnvironmentModPackage} from '../pages/services/dysonSphere/environment'

// =============== 模组包检查桥接 ===============
// 说明：市场创作台复用环境服务的统一 BepInEx 包解析和依赖检查。
export const inspectModPackage = inspectEnvironmentModPackage
export const checkModDependencies = checkEnvironmentModDependencies

// =============== 桌面桥与身份边界 ===============
// 说明：公开查询同样按服务器分区，登录或切服立即移除旧身份下的缓存与未完成请求。
export const marketScope = computed(() => serverAddressReady.value
  ? JSON.stringify([serverEffectiveAddress.value, accountSessionKey.value]) : '')
const resource = scopedQueries('market', marketScope, true)
const device = scopedQueries('market-device', ref('local'))
const key = (): string => accountSessionKey.value
let homeMetaScope = ''
watch(marketScope, () => { homeMetaScope = '' }, {flush: 'sync'})

/** 轻量文本按 Unicode 字符计长，每个合法的论坛表情只计一个字。 */
export function measureMarketText(value: string): {rawLength: number, logicalLength: number, emojiCount: number} {
  const tokens = new RegExp('\\[\\[emoji:' + FORUM_EMOJI_KEY_PATTERN.source.slice(1, -1) + '\\]\\]', 'g')
  const rawLength = [...value].length
  let logicalLength = rawLength
  let emojiCount = 0
  for (const [token] of value.matchAll(tokens)) {
    logicalLength -= token.length - 1
    emojiCount++
  }
  return {rawLength, logicalLength, emojiCount}
}

export function normalizeMarketVersionLabel(raw: string): string {
  const value = raw.trim()
  return (value[0] === 'v' || value[0] === 'V' ? value.slice(1) : value).toLowerCase()
}

export function isReleasedMarketResource(detail?: Pick<ResourceDetail, 'state' | 'versionNumber'> | null): boolean {
  return Boolean(detail && (detail.state === 'visible' || (detail.versionNumber ?? 0) > 1))
}

export function collectMarketVersionLabels(detail?: Pick<ResourceDetail, 'versionLabel' | 'versions'> | null): string[] {
  if (!detail) return []
  return [detail.versionLabel, ...(detail.versions ?? []).map(version => version.versionLabel)].filter(Boolean)
}

export type MarketVersionEvaluation =
  | 'same'
  | 'higher'
  | 'lower'
  | 'equivalent'
  | 'duplicate'
  | 'empty'
  | 'invalid'

interface ParsedMarketVersion {
  readonly core: readonly string[]
  readonly pre: readonly string[]
}

function parseComparableMarketVersion(raw: string): ParsedMarketVersion | null {
  let s = normalizeMarketVersionLabel(raw)
  if (!s) return null
  const plusIdx = s.indexOf('+')
  if (plusIdx >= 0) {
    if (plusIdx === s.length - 1) return null
    s = s.slice(0, plusIdx)
  }
  let corePart = s
  let pre: string[] = []
  const dashIdx = s.indexOf('-')
  if (dashIdx >= 0) {
    corePart = s.slice(0, dashIdx)
    const prePart = s.slice(dashIdx + 1)
    if (!prePart) return null
    const parts = prePart.split('.')
    if (parts.some(part => !/^[a-z0-9-]+$/.test(part))) return null
    pre = parts
  }
  const core = corePart.split('.')
  if (!core.length || core.some(seg => !/^\d+$/.test(seg))) return null
  return {core, pre}
}

function compareUnsignedIntStr(a: string, b: string): number {
  const na = a.replace(/^0+/, '') || '0'
  const nb = b.replace(/^0+/, '') || '0'
  if (na.length !== nb.length) return na.length < nb.length ? -1 : 1
  return na < nb ? -1 : na > nb ? 1 : 0
}

function compareComparableMarketVersions(a: ParsedMarketVersion, b: ParsedMarketVersion): number {
  const n = Math.max(a.core.length, b.core.length)
  for (let i = 0; i < n; i++) {
    const cmp = compareUnsignedIntStr(a.core[i] ?? '0', b.core[i] ?? '0')
    if (cmp !== 0) return cmp
  }
  if (!a.pre.length && !b.pre.length) return 0
  if (!a.pre.length) return 1
  if (!b.pre.length) return -1
  const m = Math.min(a.pre.length, b.pre.length)
  for (let i = 0; i < m; i++) {
    const ai = a.pre[i]
    const bi = b.pre[i]
    const aNum = /^\d+$/.test(ai)
    const bNum = /^\d+$/.test(bi)
    if (aNum && bNum) {
      const cmp = compareUnsignedIntStr(ai, bi)
      if (cmp !== 0) return cmp
    } else if (aNum !== bNum) {
      return aNum ? -1 : 1
    } else if (ai !== bi) {
      return ai < bi ? -1 : 1
    }
  }
  return a.pre.length < b.pre.length ? -1 : a.pre.length > b.pre.length ? 1 : 0
}

/** 比较填写版本号与已上架资源当前线上及历史版本，与客户端 Go 及 Slim 服务端保持完全一致的判定语义。 */
export function evaluateMarketVersionChange(
  candidate: string,
  detail?: Pick<ResourceDetail, 'versionLabel' | 'versions'> | null,
): MarketVersionEvaluation {
  const candNorm = normalizeMarketVersionLabel(candidate)
  const currRaw = detail?.versionLabel ?? ''
  const currNorm = normalizeMarketVersionLabel(currRaw)
  if (!candNorm) return currNorm ? 'empty' : 'same'
  if (candNorm === currNorm) return 'same'
  const candVer = parseComparableMarketVersion(candidate)
  if (!candVer) return 'invalid'
  const currVer = parseComparableMarketVersion(currRaw)
  if (currVer) {
    const cmp = compareComparableMarketVersions(candVer, currVer)
    if (cmp < 0) return 'lower'
    if (cmp === 0) return 'equivalent'
  }
  for (const version of detail?.versions ?? []) {
    const hNorm = normalizeMarketVersionLabel(version.versionLabel)
    if (hNorm && hNorm !== currNorm && hNorm === candNorm) return 'duplicate'
  }
  return 'higher'
}

export function isDuplicateMarketVersion(candidate: string, detail?: Pick<ResourceDetail, 'versionLabel' | 'versions'> | null): boolean {
  const normalized = normalizeMarketVersionLabel(candidate)
  return normalized !== '' && collectMarketVersionLabels(detail).some(label => normalizeMarketVersionLabel(label) === normalized)
}

export function suggestNextVersionLabel(current: string, history: readonly string[] = []): string {
  const used = new Set(history.map(normalizeMarketVersionLabel))
  let value = current.trim()
  const match = value.match(/^(.*?)(\d+)([^\d]*)$/)
  if (match) {
    const prefix = match[1]
    const suffix = match[3]
    let number = Number(match[2]) + 1
    value = `${prefix}${number}${suffix}`
    while (used.has(normalizeMarketVersionLabel(value))) value = `${prefix}${++number}${suffix}`
    return value
  }
  value = current.trim() ? `${current.trim()}.1` : 'v1.0.1'
  while (used.has(normalizeMarketVersionLabel(value))) {
    const matchNext = value.match(/^(.*?)(\d+)([^\d]*)$/)
    if (!matchNext) return `${value}.1`
    value = `${matchNext[1]}${Number(matchNext[2]) + 1}${matchNext[3]}`
  }
  return value
}

export async function checkInlineContentMatchesSHA256(resourceType: ResourceType, code: string, expectedSHA256?: string): Promise<boolean> {
  if (!expectedSHA256 || !/^[\da-f]{64}$/i.test(expectedSHA256)) return false
  if (resourceType !== 'blueprint' && resourceType !== 'shell') return false
  const normalized = code.trim().replace(/^\uFEFF/, '').replace(/\r\n/g, '\n')
  const digest = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(normalized))
  const actual = [...new Uint8Array(digest)].map(byte => byte.toString(16).padStart(2, '0')).join('')
  return actual.toLowerCase() === expectedSHA256.toLowerCase()
}

/** 只生成本机 Wails 图片地址，查询参数用于核对当前服务器与会话，不包含账号令牌。 */
export function buildMarketMediaUrl(mediaId: number): string {
  if (!Number.isSafeInteger(mediaId) || mediaId <= 0) return ''
  const query = new URLSearchParams()
  if (key()) query.set('session', key())
  query.set('server', serverEffectiveAddress.value)
  return `/__market_media__/${mediaId}?${query.toString()}`
}

export class MarketError extends Error {
  constructor(readonly reason: string, message: string, readonly moderation?: ModerationFeedback) { super(message) }
}

/** 解析市场服务的拒绝值，保留可供视觉层判断的服务状态、鉴权和审核原因。 */
export function marketError(error: unknown): MarketError {
  if (error instanceof MarketError) return error
  const blocked = parseModerationFeedback(error)
  if (blocked) return new MarketError(blocked.errorCode, blocked.reason, blocked)
  const raw = error instanceof Error ? error.message : String(error)
  try {
    const value: unknown = JSON.parse(raw)
    if (value && typeof value === 'object' && 'message' in value && typeof value.message === 'string') {
      return new MarketError('reason' in value ? String(value.reason) : 'requestFailed', value.message)
    }
  } catch { /* 本地导入错误是普通字符串。 */ }
  return new MarketError('requestFailed', raw || '市场请求失败，请重试')
}

/** 游客在发起交互时才引导登录，读取操作不会等待账号验证。 */
export function requireMarketLogin(): string {
  if (key()) return key()
  requestOpenAccountModal()
  throw new MarketError('unauthorized', '请先登录账号后再操作')
}

async function call<T>(action: () => Promise<T>): Promise<T> {
  const scope = marketScope.value
  try {
    const result = await action()
    if (scope !== marketScope.value) throw new MarketError('stale', '账号或服务器已切换')
    return result
  } catch (error) {
    const failure = marketError(error)
    const reason = failure.reason
    if (scope === marketScope.value && (reason === 'unauthorized' || reason === 'passwordRequired' || reason === 'stale')) {
      void syncAccountSessionFromBackend(reason, failure.message)
    }
    if (reason === 'unauthorized' && (!key() || scope === marketScope.value)) requestOpenAccountModal()
    throw failure
  }
}

function authenticated<T>(action: (key: string) => Promise<T>): Promise<T> {
  const session = requireMarketLogin()
  return call(() => action(session))
}

/** 预览键随详情版本切换，旧请求只更新自己的条目。 */
export function marketPreviewKey(item: ResourceSummary) {
  const digest = item.sha256?.trim().toLowerCase() ?? ''
  return {
    id: item.id, version: item.versionNumber, kind: item.resourceType, source: item.source, digest,
    legacy: digest ? undefined : [item.versionLabel, item.updatedAt, item.fileSize],
  }
}

// =============== 共享查询与写后同步 ===============
// 说明：声明式查询使用完整的筛选键。市场接口按协议实时读取，封面字节交由 Go 按版本缓存。
export const marketRepository = {
  dictionary: resource('categories', async (_: true) => key() ? (await loadCommunityBootstrap()).marketCategories : call(() => bridge.Categories(''))),
  limits: resource('limits', async (_: true) => key() ? (await loadCommunityBootstrap()).marketLimits : call(() => bridge.Limits(''))),
  home: resource('home', fetchMarketHome),
  detail: resource('detail', async (id: number, force): Promise<ResourceDetail> => {
    const hasRefresh = typeof window !== 'undefined'
      && typeof (window as Window & {go?: {market?: {MarketService?: Partial<typeof bridge>}}}).go?.market?.MarketService?.RefreshResourceDetail === 'function'
    const item = await call(() => (
      force && hasRefresh
        ? bridge.RefreshResourceDetail(key(), id)
        : bridge.GetResourceDetail(key(), id)
    )) as ResourceDetail
    return {...item, versions: item.versions ?? []}
  }),
  preview: resource('preview', (item: ReturnType<typeof marketPreviewKey>) => call(() => bridge.GetBlueprintPreview(key(), item.id))),
  reviews: resource('reviews', (q: ReviewsQuery) =>
    call(() => bridge.ListReviews(key(), q.id, q.page, q.pageSize, q.sort)) as Promise<MarketPage<ResourceReviewDTO>>),
  mine: resource('mine', (q: MyResourcesQuery) =>
    authenticated(session => bridge.MyResources(session, q.page, q.pageSize, q.state, q.keyword ?? '')) as Promise<MarketPage<ResourceSummary>>),
  overview: resource('overview', (_: true, force): Promise<MarketOverview> => {
    // 未打开的主页只会被标记失效，下次进入不能继续复用写入前的配额与计数。
    const state = queryClient.getQueryState<MarketOverview>(['market', marketScope.value, 'overview', true])
    const cached = force || state?.isInvalidated ? undefined : state?.data
    return cached ? Promise.resolve(cached) : authenticated(session => bridge.MyOverview(session))
  }),
  modMeta: resource('mods', (_: true) => call(() => bridge.GetModMarketMeta(key()))),
  candidates: resource('candidates', (kind: ResourceType) => authenticated(() => bridge.ListLocalLibraryCandidates(kind))),
  mechas: device('mechas', async (keyword: string) => (await ListMechas(keyword)) ?? []),
  shells: device('shells', async (keyword: string) => (await ListShells(keyword)) ?? []),
  thunderstore: device('catalog', async (keyword: string, force) => (await GetThunderstoreCatalog(keyword, force)) ?? []),
}
const repo = marketRepository

/** 按资源编号移除所有版本的预览，避免下架后复用旧正文。 */
function removeResourcePreviews(id: number): void {
  queryClient.removeQueries({...repo.preview.filter(), predicate: query => (
    (query.queryKey[3] as ReturnType<typeof marketPreviewKey> | undefined)?.id === id
  )})
}

/** 刷新已订阅的列表和统计，治理下架后不再请求已不可见的详情。 */
async function refreshResourceLists(): Promise<void> {
  refreshStudioOverview()
  await Promise.all([repo.home.refresh(), repo.mine.refresh(), repo.overview.refresh()])
}

/** 在操作回执仍属于当前账号时刷新已订阅的列表、统计和详情。 */
async function refreshResource(id: number, reviews = false): Promise<void> {
  await Promise.all([
    refreshResourceLists(), repo.detail.refresh(id),
    ...(reviews ? [repo.reviews.refresh(undefined, q => (q.queryKey[3] as ReviewsQuery | undefined)?.id === id)] : []),
  ])
}

// =============== 作者作品管理 ===============
// 说明：下架和恢复保留作者详情。删除及版务处置直接清空不可见的查询，避免再次请求已移除的内容。
function removeResourceDetail(id: number): void {
  queryClient.removeQueries(repo.detail.filter(id))
  removeResourcePreviews(id)
  queryClient.removeQueries({...repo.reviews.filter(), predicate: q => (q.queryKey[3] as ReviewsQuery | undefined)?.id === id})
}

/** 只在原会话写入成功后刷新作品、配额、市场统计及对应的资源详情。 */
async function changeResourceVisibility(id: number, action: typeof bridge.WithdrawResource): Promise<PublishResult> {
  const result = await authenticated(session => action(session, id))
  removeResourcePreviews(id)
  await Promise.all([refreshResource(id), repo.modMeta.refresh()])
  return result
}

/** 旧版下架入口也只使用可恢复的作者下架接口。 */
function withdrawResource(id: number): Promise<PublishResult> {
  return changeResourceVisibility(id, bridge.WithdrawResource)
}

/** 彻底删除由桌面服务校验回执，成功后清空该资源各版本的本地预览与详情。 */
async function deleteResource(id: number): Promise<DeleteResourceResult> {
  const result = await authenticated(session => bridge.DeleteResource(session, id))
  removeResourceDetail(id)
  await Promise.all([refreshResourceLists(), repo.modMeta.refresh()])
  return result
}

/** 以会话和资源编号投影待审回执，避免仅可见评价的公开分页覆盖本人的审核状态。 */
async function saveReview(id: number, input?: MarketReviewSubmitInput) {
  const scope = marketScope.value
  const result = await authenticated(session => input
    ? bridge.UpsertReview(session, id, {...input, body: input.body.trim()})
    : bridge.DeleteMyReview(session, id))
  await refreshResource(id, true)
  if (scope === marketScope.value) {
    const {review, ratingAvg, ratingCount, ratingDist} = result
    queryClient.setQueryData<ResourceDetail>(repo.detail.keyOf(id), previous => {
      if (!previous) return
      const fresh = previous.myReview
      if (review?.state === 'pending' && fresh?.id === review.id && fresh.images?.map(i => i.id).join() === review.images?.map(i => i.id).join() &&
        fresh.body === review.body && fresh.rating === review.rating && fresh.updatedAt >= review.updatedAt) return previous
      return {...previous, ratingAvg, ratingCount, ratingDist, myReview: (review as ResourceReviewDTO | undefined) ?? null}
    })
  }
  return result
}

async function saveReply(id: number, reviewId: number, body?: string): Promise<ResourceReviewDTO> {
  const scope = marketScope.value
  const result = await authenticated(session => body === undefined
    ? bridge.DeleteReviewReply(session, reviewId)
    : bridge.ReplyReview(session, reviewId, body.trim())) as ResourceReviewDTO
  await repo.reviews.refresh(undefined, q => (q.queryKey[3] as ReviewsQuery | undefined)?.id === id)
  if (scope === marketScope.value) {
    queryClient.setQueriesData<MarketPage<ResourceReviewDTO>>(repo.reviews.filter(), old => old && ({
      ...old, list: (old.list ?? []).map(review => review.id === reviewId ? result : review),
    }))
  }
  return result
}

// =============== 市场治理 ===============
// 说明：治理操作由桌面进程捕获已验证会话，网页预览及旧版客户端不回落到作者自助接口。
function requireModerationBridge(method: 'ModerateTakeDownResource' | 'ModerateHideReview'): void {
  const service = typeof window === 'undefined' ? undefined
    : (window as Window & {go?: {market?: {MarketService?: Partial<typeof bridge>}}}).go?.market?.MarketService
  if (typeof service?.[method] !== 'function') {
    throw new MarketError('bridgeUnsupported', '当前预览环境或客户端不支持资源市场治理，请使用最新版桌面客户端')
  }
}

/** 清除已下架资源的本地详情、预览和评价，保留其他资源的查询。 */
export async function moderateTakeDownResource(id: number, reason: string): Promise<marketModels.ResourceState> {
  requireModerationBridge('ModerateTakeDownResource')
  const result = await authenticated(() => bridge.ModerateTakeDownResource(id, reason.trim()))
  if (result?.id !== id || result.state !== 'takenDown') {
    throw new MarketError('invalidData', '未能确认资源下架状态，请刷新后重试')
  }
  removeResourceDetail(id)
  await refreshResourceLists()
  return result
}

/** 按回执中的资源编号立即同步评分，再回读关联评价分页，避免切换详情后误改其他资源。 */
export async function moderateHideReview(
  reviewId: number, target: MarketModerationReviewTarget, reason: string,
): Promise<MarketHideReviewResult> {
  requireModerationBridge('ModerateHideReview')
  const scope = marketScope.value
  const result = await authenticated(() => bridge.ModerateHideReview(reviewId, target, reason.trim()))
  if (result?.reviewId !== reviewId || result.target !== target || result.state !== 'hidden' || !result.resourceId || !result.rating) {
    throw new MarketError('invalidData', '未能确认隐藏结果，请刷新后重试')
  }
  const {resourceId, rating} = result
  await queryClient.cancelQueries(repo.detail.filter(resourceId))
  if (scope === marketScope.value) {
    queryClient.setQueryData<ResourceDetail>(repo.detail.keyOf(resourceId), old => old && ({...old, ...rating}))
    await Promise.all([
      refreshResourceLists(),
      repo.reviews.refresh(undefined, q => (q.queryKey[3] as ReviewsQuery | undefined)?.id === resourceId),
    ])
  }
  return {...result, target, state: 'hidden'}
}

// 在当前市场作用域合并默认值，允许服务端把单项门槛设为零。
export function marketPrecheckLimits(limits?: MarketLimits | null) {
  return resolveModerationThresholds(DEFAULT_MARKET_PRECHECK, limits?.precheck)
}

/** 仅序列化草稿 meta，文件和封面路径单独交给本机 Go 服务处理。 */
async function publish(draft: MarketDraft): Promise<PublishResult> {
  const {id, meta, file, cover, coverPreset, descriptionImages} = draft
  const session = requireMarketLogin()
  const [limits, current] = await Promise.all([
    marketRepository.limits.load(true).catch(() => undefined),
    id ? marketRepository.detail.load(id).catch(() => undefined) : undefined,
  ])
  if (session !== key()) throw new MarketError('stale', '账号或服务器已切换')
  const newVersion = Boolean(current && (current.state === 'visible' || current.versions?.length) &&
    (file || meta.blueprintCode?.trim()) && evaluateMarketVersionChange(meta.versionLabel, current) === 'higher')
  const blocked = checkMarketPrecheck({...meta, newVersion}, marketPrecheckLimits(limits))
  if (blocked) throw new MarketError(blocked.errorCode, blocked.reason, blocked)
  const images = descriptionImages.filter((image): image is MarketLocalImage => image.kind === 'local')
  const input = new marketModels.PublishInput({
    meta: {...meta, coverPreset}, filePath: file?.path ?? '', coverPath: cover?.path ?? '',
    descriptionImages: images.map(({slot, filePath}) => ({slot, filePath})),
  })
  const result = await authenticated(session => id
    ? bridge.UpdateResource(session, id, input)
    : bridge.PublishResource(session, input))
  // 详情刷新后已打开的预览随版本键重读，不在发布时提前请求旧版正文。
  void refreshResource(result.id).catch(() => undefined)
  return result
}

/** 当前运行的桌面进程可能尚未加载新绑定。已有方法的读盘错误仍交由状态层处理。 */
async function listImportRecords(): Promise<MarketLocalImportRecord[]> {
  if (typeof window === 'undefined') return []
  const service = (window as Window & {go?: {market?: {MarketService?: Partial<typeof bridge>}}}).go?.market?.MarketService
  if (typeof service?.ListImportRecords !== 'function') return []
  return (await bridge.ListImportRecords() ?? []) as MarketLocalImportRecord[]
}

async function importResource(item: ResourceSummary): Promise<MarketImport> {
  const run = {blueprint: bridge.ImportBlueprint, mod: bridge.ImportMod, save: bridge.ImportSave,
    mecha: bridge.ImportMecha, shell: bridge.ImportShell}[item.resourceType]
  if (!run) throw new MarketError('invalid', '该资源类型不受支持')
  const result = await authenticated(session => run(session, item.id))
  // 内联导入已在 Go 强刷详情，回读该快照即可。上传型下载需要更新服务端计数。
  const refreshMarket = item.source === 'inline'
    ? Promise.all([refreshResourceLists(), repo.detail.sync(item.id).catch(() => undefined)])
    : refreshResource(item.id)
  await Promise.all([refreshMarket, repo.candidates.refresh(item.resourceType),
    item.resourceType === 'mecha' ? repo.mechas.refresh() : undefined,
    item.resourceType === 'shell' ? repo.shells.refresh() : undefined])
  return result
}

/** 复制公开文本使用预览接口，整合包只能按文件导入，不计入文本预览。 */
async function copyResourceCode(item: ResourceSummary, kind: 'blueprint' | 'shell'): Promise<void> {
  if (item.resourceType !== kind || (kind === 'blueprint' && isBlueprintPack(item))) {
    throw new MarketError('invalid', '仅支持复制单份蓝图或球壳编码')
  }
  const scope = marketScope.value
  const cached = queryClient.getQueryData<ResourceDetail>(repo.detail.keyOf(item.id))
  const digest = item.sha256?.trim().toLowerCase()
  const matches = (detail: ResourceDetail): boolean => detail.versionNumber > item.versionNumber ||
    (detail.versionNumber === item.versionNumber && (!digest || detail.sha256?.trim().toLowerCase() === digest))
  // 列表先更新时，让 Go 确认详情版本后再读取复制正文。
  const detail = cached && matches(cached) ? cached : await repo.detail.load(item.id, true)
  if (scope !== marketScope.value) throw new MarketError('stale', '账号或服务器已切换')
  if (!matches(detail)) throw new MarketError('requestConflict', '资源版本已变化，请刷新后重试')
  const {blueprintCode} = await repo.preview.load(marketPreviewKey(detail))
  const code = blueprintCode?.trim()
  if (!code || (kind === 'shell' ? !code.startsWith('DYBP:') : code.startsWith('DYBP:'))) {
    throw new MarketError('invalidFile', '资源编码格式无效')
  }
  if (scope !== marketScope.value) throw new MarketError('stale', '账号或服务器已切换')
  await copyForumShareText(code)
}

/** 整合包沿用蓝图类型，只有上传的 ZIP 才使用文件夹导入。 */
export function isBlueprintPack(item: Pick<ResourceSummary, 'resourceType' | 'fileName' | 'source'>): boolean {
  return item.resourceType === 'blueprint' && item.source === 'upload' && /\.zip$/i.test(item.fileName)
}

/** 桌面写入入口，服务端只接收幂等目标值和用户明确提交的字段。 */
export const marketActions = {
  publish, saveReview, saveReply, importResource, listImportRecords,
  moderateTakeDownResource, moderateHideReview,
  copyBlueprintCode: (item: ResourceSummary): Promise<void> => copyResourceCode(item, 'blueprint'),
  copyShellCode: (item: ResourceSummary): Promise<void> => copyResourceCode(item, 'shell'),
  selectUploadFile: (type: ResourceType): Promise<LibraryCandidate | null> => authenticated(() => bridge.SelectUploadFile(type)),
  prepareDroppedUploadFile: (type: ResourceType, path: string): Promise<LibraryCandidate | null> => authenticated(() => bridge.PrepareDroppedUploadFile(type, path)),
  selectCoverImage: (): Promise<LibraryCandidate | null> => authenticated(() => bridge.SelectCoverImage()),
  stageCoverImage: (jpegBase64: string): Promise<LibraryCandidate | null> => authenticated(() => bridge.StageCoverImage(jpegBase64)),
  releaseStagedCover: (path: string): Promise<void> => {
    if (!path || typeof window === 'undefined') return Promise.resolve()
    const service = (window as Window & {go?: {market?: {MarketService?: Partial<typeof bridge>}}}).go?.market?.MarketService
    if (typeof service?.ReleaseStagedCover !== 'function') return Promise.resolve()
    return bridge.ReleaseStagedCover(path).catch(() => undefined)
  },
  checkFileMatchesSHA256: async (filePath: string, expectedSHA256?: string): Promise<boolean> => {
    if (!expectedSHA256 || !filePath || typeof window === 'undefined') return false
    const service = (window as Window & {go?: {market?: {MarketService?: Partial<typeof bridge>}}}).go?.market?.MarketService
    if (typeof service?.CheckFileMatchesSHA256 !== 'function') return false
    return bridge.CheckFileMatchesSHA256(filePath, expectedSHA256).catch(() => false)
  },
  getCoverURL: (item: ResourceSummary): Promise<string> => item.hasCover
    ? call(() => bridge.GetCoverURL(key(), item.id, item.coverVersion ?? '')) : Promise.resolve(''),
  withdrawResource, deleteResource,
  restoreResource: (id: number): Promise<PublishResult> => changeResourceVisibility(id, bridge.RestoreResource),
  takeDownResource: withdrawResource,
  async setResourceLike(id: number, liked: boolean) {
    const scope = marketScope.value
    const result = await authenticated(session => bridge.SetResourceLike(session, id, liked))
    if (scope === marketScope.value) await Promise.all([
      queryClient.cancelQueries(repo.home.filter()),
      queryClient.cancelQueries(repo.mine.filter()),
      queryClient.cancelQueries(repo.detail.filter(id)),
    ])
    if (scope === marketScope.value) {
      const patch = <T extends ResourceSummary>(item: T): T => item.id === id
        ? {...item, likedByMe: result.liked, likeCount: result.likeCount} : item
      for (const list of [repo.home, repo.mine]) {
        queryClient.setQueriesData<MarketPage<ResourceSummary>>(list.filter(), old => old && ({...old, list: old.list.map(patch)}))
      }
      queryClient.setQueryData<ResourceDetail>(repo.detail.keyOf(id), old => old && patch(old))
    }
    return result
  },
  async saveResourceFile(id: number): Promise<string> {
    const result = await authenticated(session => bridge.SaveResourceFile(session, id))
    await refreshResource(id)
    return result
  },
  createShare: (id: number): Promise<MarketShare> => authenticated(session => bridge.CreateShare(session, id)),
  reportTarget: (type: 'resource' | 'review', id: number, reason: string) =>
    authenticated(session => bridge.ReportTarget(session, type, id, reason.trim())),
  async setModLike(pack: ModPack, liked: boolean) {
    const scope = marketScope.value
    const result = await authenticated(session => bridge.SetModLike(session, modKey(pack), pack.displayName || pack.name, liked))
    if (scope === marketScope.value) await queryClient.cancelQueries(repo.modMeta.filter(true))
    if (scope === marketScope.value) patchModMeta(result.modKey || modKey(pack), {likeCount: result.likeCount, likedByMe: result.liked})
    return result
  },
  async voteModCategories(pack: ModPack, ids: number[]) {
    const scope = marketScope.value
    const result = await authenticated(session => bridge.VoteModCategories(session, modKey(pack), pack.displayName || pack.name, ids))
    if (scope === marketScope.value) await queryClient.cancelQueries(repo.modMeta.filter(true))
    if (scope === marketScope.value) patchModMeta(result.modKey, result)
    return result
  },
}

// =============== 跨版本模组归类 ===============
export function modKey(pack: ModPack): string {
  return `thunderstore:${pack.namespace.trim().toLowerCase()}:${pack.name.trim().toLowerCase()}`
}

/** 锁定结果（含空集合）不可补充其他分类。投票按阈值取前两名，再回退标签与其他。 */
export function classifyMod(pack: ModPack, categories: MarketCategory[], item: ModMetaItem | undefined, threshold: number): MarketCategory[] {
  categories = categories.filter(c => c.enabled && c.scope === 'mod')
  const byId = (ids: number[]) => ids.flatMap(id => categories.filter(c => c.id === id))
  if (item?.locked || item?.categorySource === 'locked') return byId(item.categoryIds ?? [])
  if (item?.categorySource === 'voted' && item.categoryIds?.length) {
    const voted = byId(item.categoryIds.slice(0, 2))
    if (voted.length) return voted
  }
  const votes = item?.voteCounts ?? {}
  const ranked = categories.filter(c => votes[c.id] >= (threshold > 0 ? threshold : 3))
    .sort((a, b) => votes[b.id] - votes[a.id] || a.sort - b.sort || a.id - b.id)
  if (ranked.length) return ranked.slice(0, 2)
  const tags = new Set((pack.tags ?? []).map(tag => tag.trim().toLowerCase()))
  const mapped = categories.filter(c => c.code !== 'other' && c.thunderstoreTags?.some(tag => tags.has(tag.trim().toLowerCase())))
  return mapped.length ? mapped : categories.filter(c => c.code === 'other')
}

// =============== 创作图片与本机预览 ===============
export function existingMarketImage(image: MarketMediaDTO): MarketExistingImage {
  const {id: mediaId, name, byteSize, contentType} = image
  return {kind: 'existing', mediaId, name, byteSize, contentType}
}

export function marketImageSlot(image: MarketDraftImage): string {
  return image.kind === 'existing' ? String(image.mediaId) : image.slot
}

// 仅用于缺项的兼容默认值，工作台、市场和评价编辑器共用同一份计数与字节限制。
const fallbackContentLimits = {
  maxDescriptionChars: 20000,
  maxDescriptionImages: 9,
  maxReviewImages: 3,
  maxDescriptionEmojis: 60,
  maxDescriptionStyles: 30,
  maxSummaryEmojis: 6,
  maxChangelogEmojis: 15,
  maxReviewEmojis: 12,
  maxReplyEmojis: 8,
} as const
const fallbackAttachmentBytes = {image: 20 << 20, reviewImage: 10 << 20, blueprintSingle: 4 << 20} as const

export function marketContentLimit(limits: MarketLimits | null | undefined, field: keyof typeof fallbackContentLimits): number {
  const value = limits?.[field]
  return value && Number.isSafeInteger(value) && value > 0 ? value : fallbackContentLimits[field]
}

export function marketAttachmentLimit(limits: MarketLimits | null | undefined, kind: keyof typeof fallbackAttachmentBytes): number {
  const value = limits?.maxBytes?.[kind]
  return value && Number.isSafeInteger(value) && value > 0 ? value : fallbackAttachmentBytes[kind]
}

/** 选图、路径拖入与剪贴板暂存均按当前市场限额校验，切换会话后释放未交付的预览。 */
export async function selectMarketImages(
  remaining: number, source?: string[] | Array<{name: string, contentBase64: string}>,
  kind: 'image' | 'reviewImage' = 'image',
): Promise<ForumSelectedLocalFile[]> {
  const session = requireMarketLogin()
  if (remaining <= 0) throw new MarketError('invalid', '图片数量已达上限')
  if (source && !source.length) return []
  const paths = source && typeof source[0] === 'string' ? source as string[] : []
  const files = source && typeof source[0] !== 'string' ? source as Array<{name: string, contentBase64: string}> : []
  const scope = marketScope.value
  return call(async () => {
    const selected = await bridge.SelectImages(session, kind, remaining, paths, files)
    if (scope !== marketScope.value) {
      await releaseForumLocalPreviews(selected.map(f => f.previewToken || '').filter(Boolean))
    }
    return selected
  })
}

/** 映射论坛预览对象，拒绝已失效的预览或超限文件。 */
export function localMarketImage(file: ForumSelectedLocalFile, slot: string, maxBytes: number): MarketLocalImage {
  if (!file.previewToken || !file.previewUrl || !file.path) throw new MarketError('invalidFile', '请重新附加本地图片')
  if (file.size <= 0 || file.size > maxBytes) throw new MarketError('fileTooLarge', `单张图片上限为 ${maxBytes / 1048576} MiB`)
  return {kind: 'local', slot, filePath: file.path, name: file.name, size: file.size,
    previewUrl: file.previewUrl, previewToken: file.previewToken}
}

/** 已发布图片没有本机令牌。 */
export function releaseMarketImages(images: readonly MarketReviewImageDraft[]): Promise<void> {
  return releaseForumLocalPreviews(images.flatMap(image => image.kind === 'local' ? [image.previewToken] : []))
}

// =============== 发布草稿与分享工具 ===============
export function createMarketDraft(kind: ResourceType, item?: ResourceDetail): MarketDraft {
  return {id: item?.id ?? 0, file: null, cover: null, coverPreset: item?.hasCover ? '' : item?.coverPreset ?? '', descriptionImages: (item?.descriptionImages ?? []).map(existingMarketImage), meta: {
    requestId: createForumRequestId(), resourceType: item?.resourceType ?? kind, source: item?.source ?? 'upload',
    title: item?.title ?? '', summary: item?.summary ?? '', description: item?.description ?? '',
    categoryId: item?.categoryId ?? 0, modCategoryIds: [...(item?.modCategoryIds ?? [])], tags: [...(item?.tags ?? [])],
    versionLabel: item?.versionLabel ?? '', changelog: item?.changelog ?? '', gameVersion: item?.gameVersion ?? '',
    blueprintCode: '', removeCover: false,
  }}
}

export function extractMarketShareCode(text: string): string | undefined {
  const raw = text.trim()
  if (/^[A-Za-z0-9]{8}$/.test(raw)) return raw
  const links = /(?<![\w:/@%+.-])(?:[Dd][Ss][Bb][Oo][Xx]:\/\/market\/share\/|https?:\/\/[^/\s?#]+\/resource\/[^/\s?#]+\/)([a-zA-Z0-9]{8})(?=$|[\s"'<>()[\]{}，。！？、；：）】》」』]|[.,;!](?=$|\s))/g
  for (const [link, code] of raw.matchAll(links)) {
    try {
      const url = new URL(link)
      if (url.hostname && !url.username && !url.password) return code
    } catch { /* 跳过无效网址。 */ }
  }
  return undefined
}

/** 桌面唤起强制走公开短码解析，详情读取仍使用页面当前会话。 */
export async function resolveMarketShare(text: string, publicOnly = false): Promise<MarketTarget> {
  const code = extractMarketShareCode(text)
  if (!code) throw new MarketError('invalid', '请输入有效的资源分享链接或八位分享码')
  const target = await bridge.ResolveShareCode(publicOnly ? '' : key(), code).catch(error => { throw marketError(error) })
  if (!target.resourceId || target.shareCode !== code) throw new MarketError('notFound', '分享资源不存在或已下架')
  return target as MarketTarget
}

export const pendingMarketTarget = shallowRef<MarketTarget>()
watch(serverEffectiveAddress, () => { pendingMarketTarget.value = undefined }, {flush: 'sync'})

export function copyMarketShare(share: MarketShare): Promise<void> {
  return copyForumShareText(share.shareUrl || share.deepLink)
}

/** 接受视觉层已绘制的画布或 PNG 文本，复用论坛编码与桌面原生保存。 */
export async function saveMarketShareCard(name: string, image: HTMLCanvasElement | string): Promise<string> {
  const data = typeof image === 'string' ? image : await (await import('../utils/forum-share-card')).shareCardCanvasToBase64(image)
  return call(() => bridge.SaveShareCardImage(name, data))
}


/** 同步站内已加载的市场字典和规则，仅首次读取市场聚合时携带元数据。 */
async function fetchMarketHome(q: ResourceQuery, force: boolean, snapshotOnly = false): Promise<MarketPage<ResourceSummary>> {
  const scope = marketScope.value
  const includeMeta = homeMetaScope !== scope
  const result = await call(() => bridge.MarketHome(key(), q, includeMeta, force, snapshotOnly))
  if (scope === marketScope.value && includeMeta && result.categories && result.limits) {
    homeMetaScope = scope
    queryClient.setQueryData(repo.dictionary.keyOf(true), result.categories)
    queryClient.setQueryData(repo.limits.keyOf(true), result.limits)
  }
  return {...result.resources, list: (result.resources.list ?? []) as ResourceSummary[]}
}

function patchModMeta(id: string, patch: Partial<marketModels.ModMetaItemDTO>): void {
  queryClient.setQueryData<Omit<marketModels.ModMarketMeta, 'convertValues'>>(repo.modMeta.keyOf(true), old => {
    if (!old) return old
    const items = old.items ?? []
    const updated = new marketModels.ModMetaItemDTO({
      modKey: id, categoryIds: [], voteCounts: {}, myCategoryIds: [], ...items.find(item => item.modKey === id), ...patch,
    })
    return {...old, items: items.some(item => item.modKey === id)
      ? items.map(item => item.modKey === id ? updated : item) : [...items, updated]}
  })
}

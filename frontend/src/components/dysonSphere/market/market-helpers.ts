import appIconUrl from '../../../assets/images/appicon.png'
import {accountSessionKey, defaultAvatarUrl, resolveAvatarUrl} from '../../../services/system/account'
import {serverAddressReady, serverEffectiveAddress} from '../../../services/system/server'
import {MAX_SPHERE_BLUEPRINT_TEXT_BYTES} from '../../../packages/dyson-sphere/src/blueprint'
import {buildForumAvatarProxyUrl} from '../../../services/forum/forum'
import {isBlueprintPack} from '../../../services/community/market'
import type {ForumBodyBlock, ForumResource} from '../../../types/forum'
import type {
  LibraryCandidate,
  MarketLimits,
  MarketMediaDTO,
  ResourceDetail,
  ResourceSort,
  ResourceState,
  ResourceSummary,
  ResourceType,
  ReviewState,
} from '../../../types/market'
import {
  drawCanvasEmojiLines,
  layoutCanvasEmojiText,
  preloadCanvasEmojiImages,
} from '../../../utils/canvas-emoji-text'
import {parseForumMarkdown} from '../../../utils/forum/forum-markdown'
import {formatDate, formatFileSize} from '../../../utils/format'
import {createQrCodeMatrix} from '../../../utils/qrcode'

// =============== 资源市场展示元信息与工具集（严格 5 类） ===============
// 说明：集中维护 5 类原生资源（模组、蓝图、存档、机甲、球壳）文案与导入标签、审核状态语义、封面内存缓存与 2× Canvas 资源分享卡绘制。
// 边界：只做展示格式化、上传候选处理与前端画布绘制，不发起 Wails 业务写请求，也不包含外链图片资源；彻底不包含 blueprint_pack / other 类型。

export interface ResourceTypeMeta {
  readonly value: ResourceType
  readonly label: string
  readonly shortLabel: string
  readonly importLabel: string
  readonly supportsLibraryPicker: boolean
  readonly supportsInlineCode: boolean
  readonly defaultMaxBytes: number
  readonly defaultExtensions: readonly string[]
  readonly codeTag: string
}

export const RESOURCE_TYPES: readonly ResourceTypeMeta[] = [
  {
    value: 'mod',
    label: '模组',
    shortLabel: '模组',
    importLabel: '一键导入本地模组库',
    supportsLibraryPicker: true,
    supportsInlineCode: false,
    defaultMaxBytes: 512 * 1024 * 1024,
    defaultExtensions: ['.zip'],
    codeTag: 'MOD',
  },
  {
    value: 'blueprint',
    label: '蓝图',
    shortLabel: '蓝图',
    importLabel: '一键导入蓝图库',
    supportsLibraryPicker: true,
    supportsInlineCode: true,
    defaultMaxBytes: 128 * 1024 * 1024,
    defaultExtensions: ['.txt', '.zip'],
    codeTag: 'BP',
  },
  {
    value: 'save',
    label: '存档',
    shortLabel: '存档',
    importLabel: '一键导入游戏存档',
    supportsLibraryPicker: true,
    supportsInlineCode: false,
    defaultMaxBytes: 1024 * 1024 * 1024,
    defaultExtensions: ['.dsv'],
    codeTag: 'DSV',
  },
  {
    value: 'mecha',
    label: '机甲',
    shortLabel: '机甲',
    importLabel: '一键导入机甲目录',
    supportsLibraryPicker: true,
    supportsInlineCode: false,
    defaultMaxBytes: 64 * 1024 * 1024,
    defaultExtensions: ['.mecha'],
    codeTag: 'MECHA',
  },
  {
    value: 'shell',
    label: '球壳',
    shortLabel: '球壳',
    importLabel: '一键导入球壳库',
    supportsLibraryPicker: true,
    supportsInlineCode: true,
    defaultMaxBytes: MAX_SPHERE_BLUEPRINT_TEXT_BYTES,
    defaultExtensions: ['.txt'],
    codeTag: 'DYBP',
  },
] as const

export const RESOURCE_TYPE_MAP: Record<ResourceType, ResourceTypeMeta> = Object.fromEntries(
  RESOURCE_TYPES.map((item) => [item.value, item]),
) as Record<ResourceType, ResourceTypeMeta>

export const RESOURCE_SORT_OPTIONS: ReadonlyArray<{readonly label: string; readonly value: ResourceSort}> = [
  {label: '最新更新', value: 'latest'},
  {label: '最多下载', value: 'downloads'},
  {label: '最多点赞', value: 'likes'},
  {label: '最高评分', value: 'rating'},
]

export const REVIEW_SORT_OPTIONS = [
  {label: '最新评价', value: 'latest'},
  {label: '评分最高', value: 'ratingDesc'},
  {label: '评分最低', value: 'ratingAsc'},
] as const

export interface StateBadgeInfo {
  readonly label: string
  readonly tone: 'info' | 'warning' | 'success' | 'error' | 'muted'
  readonly hint: string
}

export const RESOURCE_STATE_MAP: Record<ResourceState, StateBadgeInfo> = {
  pending: {label: '审核中', tone: 'info', hint: '正在执行 AI 文本与封面视觉审核，通过后将自动上架。'},
  manual: {label: '待人工复核', tone: 'warning', hint: '已转入人工审核队列，审核完成后将通过站内通知告知。'},
  visible: {label: '已上架', tone: 'success', hint: '当前已公开展示，所有玩家均可浏览与下载。'},
  rejected: {label: '已驳回', tone: 'error', hint: '审核未通过，请查看驳回理由并修改后重新提交。'},
  withdrawn: {label: '已下架', tone: 'muted', hint: '资源已由作者下架，可重新上架。原分享短链已失效，托管空间仍保留。'},
  takenDown: {label: '版务下架', tone: 'error', hint: '资源已被版务下架，作者无法自行编辑或重新上架。'},
}

export const REVIEW_STATE_MAP: Record<ReviewState, StateBadgeInfo> = {
  pending: {label: '审核中', tone: 'info', hint: '内容正在 AI 审核中，通过后将公开显示。'},
  manual: {label: '待人工复核', tone: 'warning', hint: '内容已转人工复核，审核通过后公开显示。'},
  visible: {label: '已发布', tone: 'success', hint: '内容已通过审核并公开显示。'},
  rejected: {label: '已驳回', tone: 'error', hint: '内容未通过审核，未公开展示。'},
  hidden: {label: '已隐藏', tone: 'muted', hint: '该内容已被管理员隐藏。'},
}

export function resourceTypeMeta(type?: string): ResourceTypeMeta {
  if (type && type in RESOURCE_TYPE_MAP) {
    return RESOURCE_TYPE_MAP[type as ResourceType]
  }
  return RESOURCE_TYPE_MAP.blueprint
}

export function resourceImportLabel(item: Pick<ResourceSummary, 'resourceType' | 'fileName' | 'source'>): string {
  if (isBlueprintPack(item)) return '一键全部导入蓝图库'
  return resourceTypeMeta(item.resourceType).importLabel
}

export function resourceStateInfo(state?: string): StateBadgeInfo {
  if (state && state in RESOURCE_STATE_MAP) {
    return RESOURCE_STATE_MAP[state as ResourceState]
  }
  return RESOURCE_STATE_MAP.pending
}

export function reviewStateInfo(state?: string): StateBadgeInfo | null {
  if (state && state in REVIEW_STATE_MAP) {
    return REVIEW_STATE_MAP[state as ReviewState]
  }
  return null
}

export function formatCompactCount(value?: number): string {
  const num = Number.isFinite(value) && (value ?? 0) > 0 ? Math.floor(value ?? 0) : 0
  if (num >= 10000) return `${(num / 10000).toFixed(num >= 100000 ? 0 : 1)}w`
  if (num >= 1000) return `${(num / 1000).toFixed(num >= 10000 ? 0 : 1)}k`
  return String(num)
}

export function formatRating(avg?: number, count?: number): string {
  if (!count || count <= 0 || !Number.isFinite(avg)) return '暂无'
  return Number(avg).toFixed(1)
}

export function formatMarketDate(raw?: string): string {
  if (!raw) return '—'
  const text = formatDate(raw)
  return text === '未知时间' ? '—' : text
}

export function authorDisplayName(author?: {nickName?: string; username?: string}): string {
  return (author?.nickName || author?.username || '').trim() || '社区作者'
}

export function resolveMarketAvatar(raw?: string): string {
  if (!raw) return defaultAvatarUrl
  const trimmed = raw.trim()
  if (!trimmed) return defaultAvatarUrl
  if (trimmed.startsWith('data:') || trimmed.startsWith('blob:')) return trimmed
  return resolveAvatarUrl(trimmed, serverEffectiveAddress.value, serverAddressReady.value) || defaultAvatarUrl
}

/** 头像加载失败时无缝回退至内置默认头像，并加标记防止反复触发 error。 */
export function handleMarketAvatarError(event: Event): void {
  const img = event.currentTarget as HTMLImageElement | null
  if (!img || img.dataset.avatarFallback === '1') return
  img.dataset.avatarFallback = '1'
  img.src = defaultAvatarUrl
}

// =============== 上传候选与限制 ===============
// 说明：创作台和资源市场共用文件识别与标题回填规则，上传限制优先采用服务端配置。

/** 本机库展示名可能不含后缀，校验时只取真实路径的末段。路径为空时回退到名称，目录没有后缀。 */
export function candidateFileExtension(file: Pick<LibraryCandidate, 'name' | 'path' | 'directory'>): string {
  if (file.directory) return ''
  const path = file.path.trim() || (file.name || '').trim()
  const base = path.split(/[\\/]/).pop() || ''
  const idx = base.lastIndexOf('.')
  return idx > 0 ? base.slice(idx).toLowerCase() : ''
}

/** 默认标题仅去掉与实际文件匹配的后缀，保留目录名和展示名中的版本号。 */
export function candidateDefaultTitle(file: Pick<LibraryCandidate, 'name' | 'path' | 'directory'>): string {
  if (file.directory) return file.name
  const ext = candidateFileExtension(file)
  if (ext && file.name.toLowerCase().endsWith(ext) && file.name.length > ext.length) {
    return file.name.slice(0, -ext.length)
  }
  return file.name
}

export function limitBytesFor(limits: MarketLimits | undefined, kind: ResourceType | 'cover'): number {
  const remote = limits?.maxBytes?.[kind]
  if (remote && remote > 0) return kind === 'shell' ? Math.min(remote, MAX_SPHERE_BLUEPRINT_TEXT_BYTES) : remote
  if (kind === 'cover') return 5 * 1024 * 1024
  return resourceTypeMeta(kind).defaultMaxBytes
}

/** 统一远端后缀的大小写并忽略空项，未提供有效后缀时沿用对应类型的默认值。 */
export function limitExtensionsFor(limits: MarketLimits | undefined, kind: ResourceType | 'cover'): readonly string[] {
  const remote = limits?.extensions?.[kind]?.map((item) => item.trim().toLowerCase()).filter(Boolean)
  if (remote && remote.length > 0) return remote
  if (kind === 'cover') return ['.jpg', '.jpeg', '.png', '.webp']
  return resourceTypeMeta(kind).defaultExtensions
}

// =============== 封面数据地址轻量缓存 ===============
const COVER_CACHE_LIMIT = 96
const coverUrlCache = new Map<string, string>()
const coverUrlInflight = new Map<string, Promise<string>>()
const coverQueue: Array<() => void> = []
let activeCoverLoads = 0

/** 同一渲染进程内最多执行四个封面读取。 */
function queueCoverLoad(load: () => Promise<string>): Promise<string> {
  return new Promise(resolve => {
    const run = () => {
      activeCoverLoads++
      void Promise.resolve().then(load).then(resolve, () => resolve('')).finally(() => {
        activeCoverLoads--
        coverQueue.shift()?.()
      })
    }
    if (activeCoverLoads < 4) run()
    else coverQueue.push(run)
  })
}

export function coverCacheKey(item: Pick<ResourceSummary, 'id' | 'coverVersion'>): string {
  return JSON.stringify([serverEffectiveAddress.value, accountSessionKey.value, item.id, item.coverVersion || 'v0'])
}

export function peekCachedCoverUrl(item: Pick<ResourceSummary, 'id' | 'coverVersion' | 'hasCover'>): string {
  if (!item.hasCover) return ''
  return coverUrlCache.get(coverCacheKey(item)) ?? ''
}

export async function loadCachedCoverUrl(
  item: ResourceSummary,
  fetcher: (item: ResourceSummary) => Promise<string>,
): Promise<string> {
  if (!item.hasCover) return ''
  const key = coverCacheKey(item)
  const hit = coverUrlCache.get(key)
  if (hit) {
    coverUrlCache.delete(key)
    coverUrlCache.set(key, hit)
    return hit
  }
  const existing = coverUrlInflight.get(key)
  if (existing) return existing
  const task = queueCoverLoad(() => key === coverCacheKey(item) ? fetcher(item) : Promise.resolve(''))
    .then((url) => {
      const clean = (url || '').trim()
      if (clean) {
        if (coverUrlCache.has(key)) coverUrlCache.delete(key)
        coverUrlCache.set(key, clean)
        while (coverUrlCache.size > COVER_CACHE_LIMIT) {
          const oldest = coverUrlCache.keys().next().value
          if (oldest === undefined) break
          coverUrlCache.delete(oldest)
        }
      }
      return clean
    })
    .catch(() => '')
    .finally(() => {
      coverUrlInflight.delete(key)
    })
  coverUrlInflight.set(key, task)
  return task
}

// =============== 2× 高清资源分享卡片 Canvas 渲染器 ===============
// 说明：复用应用字体与本地二维码编码器绘制无外链全出血资源分享海报（日间纸墨 / 夜间深空双版）。
// 边界：仅加载 data URL / 同源静态资源，远端不可用时自动退回自绘星环几何视觉封面板，不阻断导出。

export type MarketShareTheme = 'paper' | 'cosmos'

export interface MarketShareCardInput {
  readonly resource: ResourceDetail | ResourceSummary
  readonly coverDataUrl?: string
  readonly shareUrl?: string
  readonly shareCode?: string
}

const CARD_W = 400
const CARD_DPR = 2
const CARD_PAD = 26
const CARD_CONTENT_W = CARD_W - CARD_PAD * 2
const CARD_COVER_H = 212
const CARD_FOOTER_H = 114
const CARD_RADIUS = 8
const FONT_UI = '"Source Han Sans SC", "Microsoft YaHei", "PingFang SC", sans-serif'
const FONT_DISPLAY = '"Oxanium", "Source Han Sans SC", sans-serif'
const FONT_MONO = '"JetBrains Mono", "Source Han Sans SC", monospace'

interface MarketCardPalette {
  readonly bg: string
  readonly textPrimary: string
  readonly textBody: string
  readonly textMuted: string
  readonly accent: string
  readonly star: string
  readonly avatarRing: string
  readonly hairline: string
  readonly footerBg: string
  readonly footerSeam: string
  readonly footerTitle: string
  readonly footerSub: string
  readonly footerCode: string
  readonly footerMuted: string
  readonly outerBorder: string
}

const MARKET_CARD_PALETTES: Record<MarketShareTheme, MarketCardPalette> = {
  paper: {
    bg: '#FAFAF8',
    textPrimary: '#16171A',
    textBody: '#444850',
    textMuted: '#7E828C',
    accent: '#1C1C1E',
    star: '#B57B27',
    avatarRing: 'rgba(20, 22, 26, 0.14)',
    hairline: '#E3E4E8',
    footerBg: '#11141B',
    footerSeam: '#E3A455',
    footerTitle: '#F4F6FA',
    footerSub: '#9EA8BA',
    footerCode: '#E3A455',
    footerMuted: '#838FA4',
    outerBorder: 'rgba(20, 22, 26, 0.1)',
  },
  cosmos: {
    bg: '#0C1220',
    textPrimary: '#EEF2FA',
    textBody: '#B4C1D6',
    textMuted: '#7385A3',
    accent: '#4CC2FF',
    star: '#FFC15A',
    avatarRing: 'rgba(255, 255, 255, 0.16)',
    hairline: '#1D2C47',
    footerBg: '#060A12',
    footerSeam: '#4CC2FF',
    footerTitle: '#EEF2FA',
    footerSub: '#92A3BE',
    footerCode: '#6AD0FF',
    footerMuted: '#7487A8',
    outerBorder: 'rgba(140, 170, 230, 0.2)',
  },
}

function hasDesktopAvatarProxy(): boolean {
  return Boolean((window as Window & {go?: {forum?: {ForumService?: Record<string, unknown>}}}).go?.forum?.ForumService)
}

// 说明：Canvas 2D 绘制跨域作者头像会触发 CORS 拦阻或污染导出，桌面端统一经 Wails 同源头像代理读取真实头像。
function resolveMarketCanvasAvatarUrl(raw?: string): string {
  const resolved = resolveMarketAvatar(raw)
  if (!resolved || resolved === defaultAvatarUrl) return defaultAvatarUrl
  if (resolved.startsWith('data:') || resolved.startsWith('blob:') || resolved.startsWith('/') || resolved.startsWith('./')) {
    return resolved
  }
  if (hasDesktopAvatarProxy()) {
    return buildForumAvatarProxyUrl(resolved) || defaultAvatarUrl
  }
  return resolved
}

function loadCanvasImage(src?: string, timeoutMs = 2600): Promise<HTMLImageElement | null> {
  const clean = (src || '').trim()
  if (!clean) return Promise.resolve(null)
  return new Promise((resolve) => {
    const img = new Image()
    img.decoding = 'async'
    if (!clean.startsWith('data:') && !clean.startsWith('blob:') && !clean.startsWith('/') && !clean.startsWith('./')) {
      img.crossOrigin = 'anonymous'
    }
    let settled = false
    const finish = (result: HTMLImageElement | null) => {
      if (settled) return
      settled = true
      window.clearTimeout(timer)
      resolve(result)
    }
    const timer = window.setTimeout(() => finish(null), timeoutMs)
    img.onload = () => {
      if (img.naturalWidth <= 0 || img.naturalHeight <= 0) {
        finish(null)
        return
      }
      if (typeof img.decode === 'function') {
        void img.decode().catch(() => undefined).finally(() => finish(img))
      } else {
        finish(img)
      }
    }
    img.onerror = () => finish(null)
    img.src = clean
  })
}

function roundedRect(ctx: CanvasRenderingContext2D, x: number, y: number, w: number, h: number, r: number): void {
  ctx.beginPath()
  ctx.moveTo(x + r, y)
  ctx.lineTo(x + w - r, y)
  ctx.quadraticCurveTo(x + w, y, x + w, y + r)
  ctx.lineTo(x + w, y + h - r)
  ctx.quadraticCurveTo(x + w, y + h, x + w - r, y + h)
  ctx.lineTo(x + r, y + h)
  ctx.quadraticCurveTo(x, y + h, x, y + h - r)
  ctx.lineTo(x, y + r)
  ctx.quadraticCurveTo(x, y, x + r, y)
  ctx.closePath()
}

function wrapCanvasText(ctx: CanvasRenderingContext2D, text: string, maxW: number, maxLines: number): string[] {
  const chars = Array.from((text || '').trim().replace(/\s+/g, ' '))
  if (!chars.length) return []
  const lines: string[] = []
  let line = ''
  for (const ch of chars) {
    const next = line + ch
    if (ctx.measureText(next).width <= maxW) {
      line = next
      continue
    }
    if (lines.length === maxLines - 1) {
      let clipped = line.trimEnd()
      while (clipped.length > 1 && ctx.measureText(`${clipped}…`).width > maxW) {
        clipped = Array.from(clipped).slice(0, -1).join('')
      }
      lines.push(`${clipped}…`)
      return lines
    }
    lines.push(line.trimEnd())
    line = ch === ' ' ? '' : ch
  }
  if (line.trim() && lines.length < maxLines) lines.push(line.trimEnd())
  return lines
}

function truncateCanvasLine(ctx: CanvasRenderingContext2D, text: string, maxW: number): string {
  const clean = (text || '').trim()
  if (!clean || maxW <= 0) return ''
  if (ctx.measureText(clean).width <= maxW) return clean
  let clipped = clean
  while (clipped.length > 1 && ctx.measureText(`${clipped}…`).width > maxW) {
    clipped = Array.from(clipped).slice(0, -1).join('')
  }
  return `${clipped}…`
}

function drawInlineSeparatorDot(
  ctx: CanvasRenderingContext2D,
  x: number,
  midY: number,
  color: string,
  gap = 8,
): number {
  ctx.save()
  ctx.fillStyle = color
  ctx.globalAlpha = 0.55
  ctx.beginPath()
  ctx.arc(x + gap, midY, 1.35, 0, Math.PI * 2)
  ctx.fill()
  ctx.restore()
  return x + gap * 2
}

function drawProceduralMarketCover(
  ctx: CanvasRenderingContext2D,
  w: number,
  h: number,
  kind: ResourceType,
  theme: MarketShareTheme,
): void {
  const dark = theme === 'cosmos'
  const accentMap: Record<ResourceType, string> = dark
    ? {mod: '#3EE0B0', blueprint: '#4CC2FF', save: '#6AA8FF', mecha: '#FFC15A', shell: '#A78BFA'}
    : {mod: '#0E8A7C', blueprint: '#2B5B84', save: '#2878C4', mecha: '#A66A12', shell: '#5B4B8A'}
  const accent = accentMap[kind]
  const grad = ctx.createLinearGradient(0, 0, w, h)
  if (dark) {
    grad.addColorStop(0, '#081022')
    grad.addColorStop(1, '#0F1B33')
  } else {
    grad.addColorStop(0, '#F1F2F4')
    grad.addColorStop(1, '#E5E7EC')
  }
  ctx.fillStyle = grad
  ctx.fillRect(0, 0, w, h)

  ctx.save()
  ctx.strokeStyle = dark ? 'rgba(140, 175, 235, 0.08)' : 'rgba(20, 24, 32, 0.06)'
  ctx.lineWidth = 1
  for (let gx = 24; gx < w; gx += 24) {
    ctx.beginPath()
    ctx.moveTo(gx, 0)
    ctx.lineTo(gx, h)
    ctx.stroke()
  }
  for (let gy = 24; gy < h; gy += 24) {
    ctx.beginPath()
    ctx.moveTo(0, gy)
    ctx.lineTo(w, gy)
    ctx.stroke()
  }

  const cx = w * 0.56
  const cy = h * 0.52
  ctx.strokeStyle = accent
  ctx.globalAlpha = dark ? 0.28 : 0.22
  ctx.lineWidth = 1.5
  ctx.beginPath()
  ctx.arc(cx, cy, 58, 0, Math.PI * 2)
  ctx.stroke()

  ctx.globalAlpha = dark ? 0.55 : 0.42
  ctx.beginPath()
  ctx.ellipse(cx, cy, 88, 28, -0.26, 0, Math.PI * 2)
  ctx.stroke()

  ctx.globalAlpha = dark ? 0.85 : 0.72
  ctx.fillStyle = accent
  ctx.beginPath()
  ctx.arc(cx, cy, 10, 0, Math.PI * 2)
  ctx.fill()

  ctx.globalAlpha = 1
  ctx.fillStyle = accent
  ctx.font = `700 11px ${FONT_MONO}`
  ctx.textBaseline = 'bottom'
  ctx.fillText(`DSBOX // ${resourceTypeMeta(kind).codeTag}`, CARD_PAD, h - 16)
  ctx.restore()
}

export async function renderMarketShareCard(
  input: MarketShareCardInput,
  theme: MarketShareTheme,
): Promise<HTMLCanvasElement> {
  const res = input.resource
  const canvasAvatarSrc = resolveMarketCanvasAvatarUrl(res.author?.avatar)
  const [coverImg, appIconImg, remoteAvatarImg, fallbackAvatarImg, emojiImages] = await Promise.all([
    loadCanvasImage(input.coverDataUrl),
    loadCanvasImage(appIconUrl),
    canvasAvatarSrc !== defaultAvatarUrl ? loadCanvasImage(canvasAvatarSrc, 2600) : Promise.resolve(null),
    loadCanvasImage(defaultAvatarUrl),
    preloadCanvasEmojiImages(res.summary),
  ])
  const avatarImg = remoteAvatarImg ?? fallbackAvatarImg
  const palette = MARKET_CARD_PALETTES[theme]
  const typeMeta = resourceTypeMeta(res.resourceType)

  const measure = document.createElement('canvas').getContext('2d')
  if (!measure) throw new Error('无法初始化分享卡片画布')

  const cleanTitle = (res.title || '资源市场作品').trim()
  const titleCharLen = Array.from(cleanTitle).length
  const titleSize = titleCharLen <= 14 ? 22 : 19.5
  const titleLineH = titleCharLen <= 14 ? 30 : 28
  const titleFont = `700 ${titleSize}px ${FONT_UI}`
  measure.font = titleFont
  const titleLines = wrapCanvasText(measure, cleanTitle, CARD_CONTENT_W, 2)

  const summaryFont = `400 13px ${FONT_UI}`
  const summaryLineH = 22
  measure.font = summaryFont
  const summaryLayout = res.summary
    ? layoutCanvasEmojiText(measure, res.summary, emojiImages, {
      maxWidth: CARD_CONTENT_W,
      maxLines: 3,
      lineHeight: summaryLineH,
      emojiSize: 19,
      emojiPadX: 2,
      allowLarge: true,
      largeEmojiSize: 30,
      largeEmojiGap: 6,
      largeLineHeight: 34,
    })
    : {lines: [], lineHeight: summaryLineH, isLarge: false}

  // 提炼最多 4 枚有效自定义标签，采用无框编辑刊物排印，避免在正文区堆砌标签胶囊或数据方框
  const cleanTags = (res.tags ?? [])
    .map((tag) => tag.trim().replace(/^#+/, ''))
    .filter(Boolean)
    .slice(0, 4)

  const bodyTop = CARD_COVER_H
  const folioH = 20
  const titleBlockH = Math.max(1, titleLines.length) * titleLineH
  const summaryBlockH = summaryLayout.lines.length > 0
    ? 11 + summaryLayout.lines.length * summaryLayout.lineHeight
    : 0
  const tagsBlockH = cleanTags.length > 0 ? 14 + 18 : 0
  const authorTopGap = cleanTags.length > 0 ? 18 : 22
  const authorBlockH = 24
  const bodyH = 20 + folioH + 8 + 14 + titleBlockH + summaryBlockH + tagsBlockH + authorTopGap + authorBlockH + 24
  const totalH = bodyTop + bodyH + CARD_FOOTER_H

  const canvas = document.createElement('canvas')
  canvas.width = CARD_W * CARD_DPR
  canvas.height = totalH * CARD_DPR
  const ctx = canvas.getContext('2d')
  if (!ctx) throw new Error('无法初始化分享卡片绘制上下文')
  ctx.scale(CARD_DPR, CARD_DPR)

  ctx.save()
  roundedRect(ctx, 0, 0, CARD_W, totalH, CARD_RADIUS)
  ctx.clip()

  if (coverImg) {
    const scale = Math.max(CARD_W / coverImg.naturalWidth, CARD_COVER_H / coverImg.naturalHeight)
    const dw = coverImg.naturalWidth * scale
    const dh = coverImg.naturalHeight * scale
    ctx.drawImage(coverImg, (CARD_W - dw) / 2, (CARD_COVER_H - dh) / 2, dw, dh)
  } else {
    drawProceduralMarketCover(ctx, CARD_W, CARD_COVER_H, res.resourceType, theme)
  }
  ctx.fillStyle = palette.hairline
  ctx.fillRect(0, CARD_COVER_H - 1, CARD_W, 1)

  if (res.versionLabel) {
    ctx.save()
    ctx.font = `600 11px ${FONT_MONO}`
    const vw = ctx.measureText(res.versionLabel).width + 16
    roundedRect(ctx, CARD_W - CARD_PAD - vw, 14, vw, 22, 4)
    ctx.fillStyle = 'rgba(8, 11, 20, 0.78)'
    ctx.fill()
    ctx.strokeStyle = 'rgba(255, 255, 255, 0.24)'
    ctx.lineWidth = 1
    ctx.stroke()
    ctx.fillStyle = '#F2F5FC'
    ctx.textBaseline = 'middle'
    ctx.textAlign = 'center'
    ctx.fillText(res.versionLabel, CARD_W - CARD_PAD - vw / 2, 25)
    ctx.restore()
  }

  ctx.fillStyle = palette.bg
  ctx.fillRect(0, bodyTop, CARD_W, bodyH)

  // 1. 顶部眉题（资源类型 · 分类 / 整合包 + 右侧体积）
  let y = bodyTop + 20
  const folioMidY = y + folioH / 2
  ctx.textBaseline = 'middle'

  let sizeReservedW = 0
  if (res.fileSize > 0) {
    const sizeText = formatFileSize(res.fileSize)
    ctx.font = `500 11px ${FONT_MONO}`
    sizeReservedW = ctx.measureText(sizeText).width + 12
    ctx.fillStyle = palette.textMuted
    ctx.textAlign = 'right'
    ctx.fillText(sizeText, CARD_W - CARD_PAD, folioMidY)
  }

  ctx.textAlign = 'left'
  const categoryText = res.resourceType === 'mod' && res.modCategoryNames?.length
    ? res.modCategoryNames.slice(0, 2).join(' / ')
    : (res.categoryName || '')
  const packHint = isBlueprintPack(res) ? '整合包' : ''
  const folioLeft = [typeMeta.label, categoryText, packHint].filter(Boolean).join(' · ')
  ctx.font = `700 12px ${FONT_UI}`
  ctx.fillStyle = palette.accent
  ctx.fillText(truncateCanvasLine(ctx, folioLeft, CARD_CONTENT_W - sizeReservedW), CARD_PAD, folioMidY)

  // 2. 刊物主分隔线（左侧 28px 强调短段 + 通栏发丝线）
  y += folioH + 8
  ctx.fillStyle = palette.hairline
  ctx.fillRect(CARD_PAD, y, CARD_CONTENT_W, 1)
  ctx.fillStyle = palette.accent
  ctx.fillRect(CARD_PAD, y - 0.5, 28, 2)

  // 3. 标题与简介
  y += 14
  ctx.font = titleFont
  ctx.fillStyle = palette.textPrimary
  ctx.textBaseline = 'top'
  titleLines.forEach((line, idx) => ctx.fillText(line, CARD_PAD, y + idx * titleLineH))
  y += titleBlockH

  if (summaryLayout.lines.length > 0) {
    y += 11
    ctx.font = summaryFont
    ctx.fillStyle = palette.textBody
    drawCanvasEmojiLines(ctx, summaryLayout, CARD_PAD, y)
    y += summaryLayout.lines.length * summaryLayout.lineHeight
  }

  // 4. 可选无框轻标签行（#标签1  #标签2）
  if (cleanTags.length > 0) {
    y += 14
    const tagMidY = y + 9
    let tx = CARD_PAD
    const maxTagX = CARD_W - CARD_PAD
    ctx.textBaseline = 'middle'
    ctx.textAlign = 'left'
    for (const tag of cleanTags) {
      ctx.font = `600 11px ${FONT_UI}`
      const hashW = ctx.measureText('#').width
      ctx.font = `400 11.5px ${FONT_UI}`
      const labelW = ctx.measureText(tag).width
      const itemW = hashW + 2 + labelW
      if (tx > CARD_PAD && tx + itemW > maxTagX) break
      const drawLabel = tx + itemW > maxTagX
        ? truncateCanvasLine(ctx, tag, maxTagX - tx - hashW - 2)
        : tag
      if (!drawLabel) break

      ctx.save()
      ctx.font = `600 11px ${FONT_UI}`
      ctx.fillStyle = palette.accent
      ctx.globalAlpha = 0.72
      ctx.fillText('#', tx, tagMidY)
      ctx.restore()

      ctx.font = `400 11.5px ${FONT_UI}`
      ctx.fillStyle = palette.textMuted
      ctx.fillText(drawLabel, tx + hashW + 2, tagMidY)
      tx += hashW + 2 + ctx.measureText(drawLabel).width + 12
    }
    y += 18
  }

  // 5. 创作者署名行（圆形头像 + 昵称 + 刊物点分日期）
  y += authorTopGap
  const authorMidY = y + authorBlockH / 2
  const avatarSize = 22
  const avatarX = CARD_PAD
  const avatarY = Math.round(authorMidY - avatarSize / 2)

  if (avatarImg) {
    ctx.save()
    ctx.beginPath()
    ctx.arc(avatarX + avatarSize / 2, avatarY + avatarSize / 2, avatarSize / 2, 0, Math.PI * 2)
    ctx.clip()
    const scale = Math.max(avatarSize / avatarImg.naturalWidth, avatarSize / avatarImg.naturalHeight)
    const dw = avatarImg.naturalWidth * scale
    const dh = avatarImg.naturalHeight * scale
    ctx.drawImage(
      avatarImg,
      avatarX + (avatarSize - dw) / 2,
      avatarY + (avatarSize - dh) / 2,
      dw,
      dh,
    )
    ctx.restore()

    ctx.save()
    ctx.beginPath()
    ctx.arc(avatarX + avatarSize / 2, avatarY + avatarSize / 2, avatarSize / 2 - 0.5, 0, Math.PI * 2)
    ctx.strokeStyle = palette.avatarRing
    ctx.lineWidth = 1
    ctx.stroke()
    ctx.restore()
  }

  const editorialDate = formatMarketDate(res.updatedAt || res.createdAt).replace(/\//g, '.')
  ctx.textBaseline = 'middle'
  ctx.font = `400 11px ${FONT_MONO}`
  const dateW = ctx.measureText(editorialDate).width + 12
  ctx.fillStyle = palette.textMuted
  ctx.textAlign = 'right'
  ctx.fillText(editorialDate, CARD_W - CARD_PAD, authorMidY)

  const nameX = CARD_PAD + (avatarImg ? avatarSize + 9 : 0)
  const nameMaxW = CARD_W - CARD_PAD - dateW - nameX
  ctx.textAlign = 'left'
  ctx.font = `600 12.5px ${FONT_UI}`
  ctx.fillStyle = palette.textPrimary
  ctx.fillText(truncateCanvasLine(ctx, authorDisplayName(res.author), nameMaxW), nameX, authorMidY)

  // 6. 曜石黑品牌底栏与二维码
  const footerY = bodyTop + bodyH
  ctx.fillStyle = palette.footerBg
  ctx.fillRect(0, footerY, CARD_W, CARD_FOOTER_H)
  ctx.fillStyle = palette.footerSeam
  ctx.fillRect(CARD_PAD, footerY, 34, 2)

  const qrSize = 76
  const qrX = CARD_W - CARD_PAD - qrSize
  const qrY = footerY + Math.round((CARD_FOOTER_H - qrSize) / 2)

  roundedRect(ctx, qrX, qrY, qrSize, qrSize, 4)
  ctx.fillStyle = input.shareUrl ? '#FFFFFF' : 'rgba(255,255,255,0.1)'
  ctx.fill()
  if (input.shareUrl) {
    try {
      const matrix = createQrCodeMatrix(input.shareUrl)
      const modules = matrix.length
      const physPlate = qrSize * CARD_DPR
      const cell = Math.max(1, Math.floor(physPlate / (modules + 8)))
      const offset = Math.floor((physPlate - cell * modules) / 2)
      ctx.save()
      ctx.setTransform(1, 0, 0, 1, 0, 0)
      ctx.fillStyle = '#11141B'
      const ox = Math.round(qrX * CARD_DPR) + offset
      const oy = Math.round(qrY * CARD_DPR) + offset
      for (let r = 0; r < modules; r++) {
        for (let c = 0; c < modules; c++) {
          if (matrix[r][c]) ctx.fillRect(ox + c * cell, oy + r * cell, cell, cell)
        }
      }
      ctx.restore()
    } catch {
      // 超长 URL 时跳过二维码绘制
    }
  }

  const iconSize = 30
  const brandY = qrY + 4
  if (appIconImg) {
    ctx.save()
    roundedRect(ctx, CARD_PAD, brandY, iconSize, iconSize, 6)
    ctx.clip()
    ctx.drawImage(appIconImg, CARD_PAD, brandY, iconSize, iconSize)
    ctx.restore()
  }
  const bx = CARD_PAD + (appIconImg ? iconSize + 10 : 0)
  ctx.textBaseline = 'top'
  ctx.font = `700 14px ${FONT_UI}`
  ctx.fillStyle = palette.footerTitle
  ctx.fillText('戴森球盒子 · 资源市场', bx, brandY + 1)
  ctx.font = `400 11px ${FONT_UI}`
  ctx.fillStyle = palette.footerSub
  ctx.fillText('扫码预览或复制短码在盒子内直达', bx, brandY + 20)

  // 底栏尾注行：短码 + 轻量真实指标（评分/下载无数据时自动隐去，不留空数字）
  const metaMidY = qrY + qrSize - 8
  const metaMaxX = qrX - 14
  let mx = CARD_PAD
  ctx.textBaseline = 'middle'
  ctx.textAlign = 'left'

  if (input.shareCode) {
    const codeText = `/${input.shareCode}`
    ctx.font = `600 11.5px ${FONT_MONO}`
    ctx.fillStyle = palette.footerCode
    ctx.fillText(codeText, mx, metaMidY)
    mx += ctx.measureText(codeText).width
  }

  if (res.ratingCount > 0 && res.ratingAvg > 0) {
    const starText = `★ ${res.ratingAvg.toFixed(1)}`
    ctx.font = `600 11.5px ${FONT_DISPLAY}`
    const starW = ctx.measureText(starText).width
    const dotPad = mx > CARD_PAD ? 16 : 0
    if (mx + dotPad + starW <= metaMaxX) {
      if (mx > CARD_PAD) mx = drawInlineSeparatorDot(ctx, mx, metaMidY, palette.footerMuted, 8)
      ctx.fillStyle = palette.star
      ctx.fillText(starText, mx, metaMidY)
      mx += starW
    }
  }

  const secondaryMetric = res.downloadCount > 0
    ? `${formatCompactCount(res.downloadCount)} 下载`
    : res.likeCount > 0
      ? `${formatCompactCount(res.likeCount)} 赞`
      : ''
  if (secondaryMetric) {
    ctx.font = `400 11px ${FONT_UI}`
    const metricW = ctx.measureText(secondaryMetric).width
    const dotPad = mx > CARD_PAD ? 16 : 0
    if (mx + dotPad + metricW <= metaMaxX) {
      if (mx > CARD_PAD) mx = drawInlineSeparatorDot(ctx, mx, metaMidY, palette.footerMuted, 8)
      ctx.fillStyle = palette.footerMuted
      ctx.fillText(secondaryMetric, mx, metaMidY)
    }
  }

  ctx.restore()

  ctx.save()
  roundedRect(ctx, 0.5, 0.5, CARD_W - 1, totalH - 1, CARD_RADIUS - 0.5)
  ctx.strokeStyle = palette.outerBorder
  ctx.lineWidth = 1
  ctx.stroke()
  ctx.restore()

  return canvas
}

// =============== 富文本资源说明媒体映射与块级确认 ===============
// 说明：将市场资源详情或预览中的插图清单映射为 ForumBodyRenderer 所需资源列表与确认块序，
//       确保正文插图按 Markdown 实际块级位置渲染（代码块内字面标记保持原样）。
// 边界：不发起任何网络请求，仅做纯内存结构映射；未在正文提及的已有图片按序追加兜底展示。

export function mapMarketMediaToForumResources(images?: readonly MarketMediaDTO[]): ForumResource[] {
  if (!images?.length) return []
  return images.map((img) => ({
    id: img.id,
    type: 'image',
    source: 'upload',
    name: img.name || `图片 #${img.id}`,
    size: img.byteSize,
    contentType: img.contentType,
  }))
}

export function buildMarketDescriptionBlocks(
  markdown: string,
  images?: readonly MarketMediaDTO[],
): ForumBodyBlock[] {
  if (!images?.length) return []
  const validIds = new Set(images.map((img) => img.id))
  const blocks: ForumBodyBlock[] = []
  const seen = new Set<number>()
  const tokens = parseForumMarkdown(markdown || '', {allowTextStyle: true})
  const walk = (list: typeof tokens): void => {
    for (const token of list) {
      if (token.type === 'forum_resource_slot') {
        const key = String(token.meta?.key ?? '')
        const id = /^\d+$/.test(key) ? Number(key) : 0
        if (id > 0 && validIds.has(id)) {
          blocks.push({type: 'resource', resourceId: id, state: 'visible'})
          seen.add(id)
        }
      }
      if (token.children?.length) {
        walk(token.children)
      }
    }
  }
  walk(tokens)
  for (const img of images) {
    if (!seen.has(img.id)) {
      blocks.push({type: 'resource', resourceId: img.id, state: 'visible'})
    }
  }
  return blocks
}

export async function readImageFilesAsBase64(files: readonly File[]): Promise<Array<{name: string; contentBase64: string}>> {
  const results: Array<{name: string; contentBase64: string}> = []
  for (const file of files) {
    const base64 = await new Promise<string>((resolve) => {
      const reader = new FileReader()
      reader.onload = () => {
        const raw = typeof reader.result === 'string' ? reader.result : ''
        const idx = raw.indexOf(',')
        resolve(idx >= 0 ? raw.slice(idx + 1) : raw)
      }
      reader.onerror = () => resolve('')
      reader.readAsDataURL(file)
    })
    if (base64) {
      results.push({name: file.name || 'image.png', contentBase64: base64})
    }
  }
  return results
}

import appIconUrl from '../assets/images/appicon.png'
import {defaultAvatarUrl} from '../pages/services/account'
import {createQrCodeMatrix} from './qrcode'

// =============== 论坛帖子分享卡片（编辑刊物风海报）渲染器 ===============
// 说明：以 2× 高清 Canvas 2D 直接绘制全出血编辑海报（纸墨 / 深空双版），采用「留白纸面正文 + 曜石黑品牌底栏」对比构图，
//       融合官方盒子图标的曜石黑、钛银环与戴森金配色语言，所见即导出与复制的 PNG 位图。
// 使用：由 ForumShareModal 在拉取规范短链后调用。
// 边界：远端头像/封面仅在同源或允许匿名跨域时绘制，跨域受限时安全回退内置资源；二维码按整数物理像素严格对齐绘制。

export type ShareCardTheme = 'paper' | 'cosmos'

export interface ForumShareCardInput {
  readonly postId: number
  readonly title: string
  readonly categoryName: string
  readonly categoryCode?: string
  readonly isFeatured?: boolean
  readonly authorName: string
  readonly authorTitle?: string
  readonly authorAvatarUrl?: string
  readonly createdAtText: string
  readonly excerpt: string
  readonly replyCount: number
  readonly resourceLabels: readonly string[]
  readonly coverUrl?: string
  readonly shareUrl: string
  readonly shareCode: string
}

export interface RenderedShareCard {
  readonly canvas: HTMLCanvasElement
  readonly width: number
  readonly height: number
  readonly previewUrl: string
}

interface PosterPalette {
  readonly bodyBg: string
  readonly textPrimary: string
  readonly textBody: string
  readonly textMuted: string
  readonly accentRule: string
  readonly hairline: string
  readonly featuredInk: string
  readonly avatarRing: string
  readonly footerBg: string
  readonly footerSeam: string
  readonly footerTitle: string
  readonly footerSub: string
  readonly footerCode: string
  readonly footerMuted: string
  readonly qrPlateBorder: string
}

const FONT_UI = '"Source Han Sans SC", "Microsoft YaHei", "PingFang SC", sans-serif'
const FONT_MONO = '"JetBrains Mono", "Source Han Sans SC", monospace'

const POSTER_W = 380
const POSTER_DPR = 2
const PAD_X = 28
const CONTENT_W = POSTER_W - PAD_X * 2
const COVER_H = 204
const FOOTER_H = 116
const QR_PLATE_SIZE = 78

const PALETTES: Record<ShareCardTheme, PosterPalette> = {
  paper: {
    bodyBg: '#FAFAF8',
    textPrimary: '#14161A',
    textBody: '#3E424A',
    textMuted: '#8B909B',
    accentRule: '#14161A',
    hairline: '#E4E5E9',
    featuredInk: '#B57B27',
    avatarRing: 'rgba(20, 22, 26, 0.12)',
    footerBg: '#11141B',
    footerSeam: '#E3A455',
    footerTitle: '#F4F6FA',
    footerSub: '#9EA8BA',
    footerCode: '#E3A455',
    footerMuted: '#838FA4',
    qrPlateBorder: 'rgba(255, 255, 255, 0.14)',
  },
  cosmos: {
    bodyBg: '#0D1422',
    textPrimary: '#F0F3FA',
    textBody: '#B3C0D4',
    textMuted: '#6E7F9B',
    accentRule: '#4CC2FF',
    hairline: '#1C2B45',
    featuredInk: '#F0BA63',
    avatarRing: 'rgba(255, 255, 255, 0.14)',
    footerBg: '#070B13',
    footerSeam: '#4CC2FF',
    footerTitle: '#EEF2FA',
    footerSub: '#92A3BE',
    footerCode: '#6AD0FF',
    footerMuted: '#7789A8',
    qrPlateBorder: 'rgba(76, 194, 255, 0.22)',
  },
}

// =============== 正文摘录清洗 ===============
// 说明：剥离 Markdown 标记、资源槽位与表情短码，保留纯净可读的摘录句子。
// 边界：若正文仅重复标题或仅有附件无文字，返回空串，由版式优雅省略摘录段。
export function extractShareCardExcerpt(body: string, fallbackExcerpt = '', title = ''): string {
  const source = (body || fallbackExcerpt || '').trim()
  if (!source) return ''
  const cleaned = source
    .replace(/```[\s\S]*?```/g, ' ')
    .replace(/\[\[resource:[^\]]+\]\]/g, ' ')
    .replace(/\[\[mention:\d+\|([^\]]+)\]\]/g, '@$1')
    .replace(/\[\[emoji:[a-z][a-z0-9_-]{0,23}:[a-z][a-z0-9_-]{0,31}\]\]/g, '[表情]')
    .replace(/!\[[^\]]*\]\([^)]*\)/g, ' ')
    .replace(/\[([^\]]+)\]\([^)]*\)/g, '$1')
    .replace(/^#{1,6}\s+/gm, '')
    .replace(/^>\s?/gm, '')
    .replace(/^[-*+]\s+/gm, '')
    .replace(/^\d+\.\s+/gm, '')
    .replace(/[*_~`]+/g, '')
    .replace(/\r?\n+/g, ' ')
    .replace(/\s{2,}/g, ' ')
    .trim()

  if (!cleaned) return ''
  const normalizedTitle = title.trim()
  if (normalizedTitle && cleaned === normalizedTitle) return ''
  return cleaned
}

// =============== 安全图片加载 ===============
function isSameOriginUrl(url: string): boolean {
  if (!url) return false
  if (url.startsWith('/') || url.startsWith('./') || url.startsWith('../') || url.startsWith('data:') || url.startsWith('blob:')) {
    return true
  }
  try {
    return new URL(url, window.location.href).origin === window.location.origin
  } catch {
    return false
  }
}

function loadSafeImage(url: string | undefined, timeoutMs = 4500): Promise<HTMLImageElement | null> {
  const src = (url || '').trim()
  if (!src) return Promise.resolve(null)
  return new Promise((resolve) => {
    const img = new Image()
    let settled = false
    const done = (result: HTMLImageElement | null) => {
      if (settled) return
      settled = true
      window.clearTimeout(timer)
      resolve(result)
    }
    const timer = window.setTimeout(() => done(null), timeoutMs)
    if (!isSameOriginUrl(src)) {
      img.crossOrigin = 'anonymous'
    }
    img.onload = () => {
      if (img.naturalWidth > 0 && img.naturalHeight > 0) done(img)
      else done(null)
    }
    img.onerror = () => done(null)
    img.src = src
  })
}

// =============== 排版测量与绘图基元 ===============
function wrapLines(
  ctx: CanvasRenderingContext2D,
  text: string,
  maxWidth: number,
  maxLines: number,
): string[] {
  const chars = Array.from(text.trim())
  if (!chars.length || maxLines <= 0) return []
  const lines: string[] = []
  let current = ''

  for (let i = 0; i < chars.length; i++) {
    const ch = chars[i]
    const candidate = current + ch
    if (ctx.measureText(candidate).width <= maxWidth) {
      current = candidate
      continue
    }
    if (!current) {
      lines.push(ch)
      if (lines.length >= maxLines) break
      continue
    }
    if (lines.length === maxLines - 1) {
      let clipped = current.trimEnd()
      while (clipped.length > 1 && ctx.measureText(`${clipped}…`).width > maxWidth) {
        clipped = Array.from(clipped).slice(0, -1).join('')
      }
      lines.push(`${clipped}…`)
      return lines
    }
    lines.push(current.trimEnd())
    current = ch === ' ' ? '' : ch
  }

  if (current.trim() && lines.length < maxLines) {
    lines.push(current.trimEnd())
  }
  return lines
}

function truncateLine(ctx: CanvasRenderingContext2D, text: string, maxWidth: number): string {
  const trimmed = text.trim()
  if (!trimmed || ctx.measureText(trimmed).width <= maxWidth) return trimmed
  const chars = Array.from(trimmed)
  let acc = ''
  for (const ch of chars) {
    if (ctx.measureText(`${acc}${ch}…`).width > maxWidth) break
    acc += ch
  }
  return `${acc}…`
}

function roundedRectPath(
  ctx: CanvasRenderingContext2D,
  x: number,
  y: number,
  w: number,
  h: number,
  r: number,
): void {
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

function drawCoverCrop(
  ctx: CanvasRenderingContext2D,
  img: HTMLImageElement,
  x: number,
  y: number,
  w: number,
  h: number,
): void {
  const scale = Math.max(w / img.naturalWidth, h / img.naturalHeight)
  const drawW = img.naturalWidth * scale
  const drawH = img.naturalHeight * scale
  ctx.drawImage(img, x + (w - drawW) / 2, y + (h - drawH) / 2, drawW, drawH)
}

function drawCircularAvatar(
  ctx: CanvasRenderingContext2D,
  img: HTMLImageElement,
  x: number,
  y: number,
  size: number,
  ringColor: string,
): void {
  const cx = x + size / 2
  const cy = y + size / 2
  const r = size / 2
  ctx.save()
  ctx.beginPath()
  ctx.arc(cx, cy, r, 0, Math.PI * 2)
  ctx.closePath()
  ctx.clip()
  drawCoverCrop(ctx, img, x, y, size, size)
  ctx.restore()

  ctx.save()
  ctx.beginPath()
  ctx.arc(cx, cy, r - 0.5, 0, Math.PI * 2)
  ctx.strokeStyle = ringColor
  ctx.lineWidth = 1
  ctx.stroke()
  ctx.restore()
}

function drawAppIconMark(
  ctx: CanvasRenderingContext2D,
  img: HTMLImageElement,
  x: number,
  y: number,
  size: number,
): void {
  ctx.save()
  roundedRectPath(ctx, x, y, size, size, 7)
  ctx.clip()
  drawCoverCrop(ctx, img, x, y, size, size)
  ctx.restore()
}

// 在两段同行文字之间绘制左右对称的间隔中点，返回下一段文本的起点 X 坐标。
function drawInlineDot(
  ctx: CanvasRenderingContext2D,
  x: number,
  midY: number,
  color: string,
  gap = 7,
): number {
  ctx.save()
  ctx.fillStyle = color
  ctx.beginPath()
  ctx.arc(x + gap, midY, 1.35, 0, Math.PI * 2)
  ctx.fill()
  ctx.restore()
  return x + gap * 2
}

function drawQrCodePlate(
  ctx: CanvasRenderingContext2D,
  x: number,
  y: number,
  size: number,
  shareUrl: string,
  borderColor: string,
): void {
  ctx.save()
  roundedRectPath(ctx, x, y, size, size, 5)
  ctx.fillStyle = '#FFFFFF'
  ctx.fill()
  ctx.strokeStyle = borderColor
  ctx.lineWidth = 1
  ctx.stroke()

  let matrix: number[][] | null = null
  try {
    matrix = createQrCodeMatrix(shareUrl)
  } catch {
    matrix = null
  }

  if (!matrix) {
    ctx.fillStyle = '#6B707C'
    ctx.font = `500 10px ${FONT_UI}`
    ctx.textAlign = 'center'
    ctx.textBaseline = 'middle'
    ctx.fillText('请复制短链', x + size / 2, y + size / 2)
    ctx.restore()
    return
  }

  // 在 2× 物理像素上按整数倍率落点，保证任意设备扫码锐利无糊边，保留 ≥ 4 模块白底静区。
  const modules = matrix.length
  const physicalPlate = size * POSTER_DPR
  const physicalCell = Math.max(1, Math.floor(physicalPlate / (modules + 8)))
  const physicalCode = physicalCell * modules
  const physicalOffset = Math.floor((physicalPlate - physicalCode) / 2)

  ctx.setTransform(1, 0, 0, 1, 0, 0)
  ctx.fillStyle = '#11141B'
  const originX = Math.round(x * POSTER_DPR) + physicalOffset
  const originY = Math.round(y * POSTER_DPR) + physicalOffset
  for (let row = 0; row < modules; row++) {
    const line = matrix[row]
    for (let col = 0; col < modules; col++) {
      if (line[col]) {
        ctx.fillRect(
          originX + col * physicalCell,
          originY + row * physicalCell,
          physicalCell,
          physicalCell,
        )
      }
    }
  }
  ctx.restore()
}

function formatEditorialDate(raw: string): string {
  return (raw || '').replace(/\//g, '.')
}

// =============== 主海报绘制流程 ===============
// 逻辑流：1. 等待本地字体与图片资源就绪 => 2. 预计算标题与摘录精确折行确定海报总高 =>
//         3. 绘制全出血纸面/深空正文与封面 => 4. 绘制曜石黑品牌底栏、官方盒子图标与锐利二维码。
export async function renderForumShareCard(
  input: ForumShareCardInput,
  theme: ShareCardTheme,
): Promise<RenderedShareCard> {
  if (typeof document !== 'undefined' && document.fonts?.ready) {
    try {
      await document.fonts.ready
    } catch {
      // 忽略字体就绪异常，沿用系统回退字体
    }
  }

  const [coverImg, avatarLoaded, defaultAvatarImg, appIconImg] = await Promise.all([
    loadSafeImage(input.coverUrl),
    loadSafeImage(input.authorAvatarUrl),
    loadSafeImage(defaultAvatarUrl),
    loadSafeImage(appIconUrl),
  ])
  const avatarImg = avatarLoaded ?? defaultAvatarImg
  const palette = PALETTES[theme]
  const hasCover = Boolean(coverImg)

  const measureCanvas = document.createElement('canvas')
  const measureCtx = measureCanvas.getContext('2d')
  if (!measureCtx) {
    throw new Error('当前环境无法创建分享卡片画布')
  }

  // 短标题用更沉稳大气的刊物字号，长标题自动收紧保持视觉平衡。
  const cleanTitle = (input.title || '无标题帖子').trim()
  const titleCharLen = Array.from(cleanTitle).length
  const titleSize = titleCharLen <= 12 ? 25 : 21
  const titleLineHeight = titleCharLen <= 12 ? 34 : 30
  const titleFont = `700 ${titleSize}px ${FONT_UI}`
  measureCtx.font = titleFont
  const titleLines = wrapLines(measureCtx, cleanTitle, CONTENT_W, 3)

  const excerptFont = `400 14px ${FONT_UI}`
  const excerptLineHeight = 24
  measureCtx.font = excerptFont
  const excerptLines = input.excerpt
    ? wrapLines(measureCtx, input.excerpt, CONTENT_W, hasCover ? 4 : 5)
    : []

  // 动态纵高：无封面时保持充裕呼吸留白，拒绝局促堆叠。
  const bodyTopStart = hasCover ? COVER_H : 0
  const folioTopPad = hasCover ? 22 : 28
  const folioRowH = 18
  const ruleGap = hasCover ? 14 : 16
  const titleTopGap = hasCover ? 18 : 24
  const titleBlockH = Math.max(1, titleLines.length) * titleLineHeight
  const excerptGap = excerptLines.length > 0 ? 16 : 0
  const excerptBlockH = excerptLines.length > 0 ? excerptLines.length * excerptLineHeight : 0
  const authorTopGap = excerptLines.length > 0 ? 24 : 26
  const authorRowH = 26
  const bodyBottomPad = 28

  const bodySectionH =
    bodyTopStart
    + folioTopPad
    + folioRowH
    + ruleGap
    + 1
    + titleTopGap
    + titleBlockH
    + excerptGap
    + excerptBlockH
    + authorTopGap
    + authorRowH
    + bodyBottomPad

  const totalH = bodySectionH + FOOTER_H

  const canvas = document.createElement('canvas')
  canvas.width = POSTER_W * POSTER_DPR
  canvas.height = totalH * POSTER_DPR
  const ctx = canvas.getContext('2d')
  if (!ctx) {
    throw new Error('当前环境无法初始化分享卡片绘制上下文')
  }
  ctx.scale(POSTER_DPR, POSTER_DPR)

  // 1. 全出血主纸面 / 深空底色
  ctx.fillStyle = palette.bodyBg
  ctx.fillRect(0, 0, POSTER_W, bodySectionH)

  // 2. 顶部封面（无封面时保持纯净留白纸面）
  if (coverImg) {
    ctx.save()
    ctx.beginPath()
    ctx.rect(0, 0, POSTER_W, COVER_H)
    ctx.clip()
    drawCoverCrop(ctx, coverImg, 0, 0, POSTER_W, COVER_H)
    ctx.restore()

    // 封面底端极细边界线
    ctx.fillStyle = palette.hairline
    ctx.fillRect(0, COVER_H - 1, POSTER_W, 1)
  }

  // 3. 顶部刊物眉题行（分类 · 精华 · 资源类型）—— 留白克制，无右上角杂饰
  let y = bodyTopStart + folioTopPad
  const folioMidY = y + folioRowH / 2
  let fx = PAD_X
  const folioMaxX = POSTER_W - PAD_X

  const catText = input.categoryName || '社区讨论'
  ctx.font = `700 12px ${FONT_UI}`
  ctx.fillStyle = palette.textPrimary
  ctx.textBaseline = 'middle'
  ctx.fillText(catText, fx, folioMidY)
  fx += ctx.measureText(catText).width

  if (input.isFeatured && fx + 44 < folioMaxX) {
    fx = drawInlineDot(ctx, fx, folioMidY, palette.textMuted, 8)
    ctx.font = `600 11.5px ${FONT_UI}`
    ctx.fillStyle = palette.featuredInk
    ctx.fillText('精华', fx, folioMidY)
    fx += ctx.measureText('精华').width
  }

  if (input.resourceLabels.length > 0 && fx + 44 < folioMaxX) {
    fx = drawInlineDot(ctx, fx, folioMidY, palette.textMuted, 8)
    const cleanedKinds = input.resourceLabels
      .map((item) => item.replace(/^含/, ''))
      .slice(0, 3)
      .join(' / ')
    ctx.font = `400 11.5px ${FONT_UI}`
    ctx.fillStyle = palette.textMuted
    ctx.fillText(truncateLine(ctx, cleanedKinds, folioMaxX - fx), fx, folioMidY)
  }

  // 4. 刊物主分隔线（左侧 28px 强调短段 + 通栏发丝线）
  y += folioRowH + ruleGap
  ctx.fillStyle = palette.hairline
  ctx.fillRect(PAD_X, y, CONTENT_W, 1)
  ctx.fillStyle = palette.accentRule
  ctx.fillRect(PAD_X, y - 0.5, 28, 2)

  // 5. 标题区
  y += 1 + titleTopGap
  ctx.font = titleFont
  ctx.fillStyle = palette.textPrimary
  ctx.textBaseline = 'top'
  titleLines.forEach((line, idx) => {
    ctx.fillText(line, PAD_X, y + idx * titleLineHeight)
  })
  y += titleBlockH

  // 6. 正文摘录（干净无框、舒展行距）
  if (excerptLines.length > 0) {
    y += excerptGap
    ctx.font = excerptFont
    ctx.fillStyle = palette.textBody
    ctx.textBaseline = 'top'
    excerptLines.forEach((line, idx) => {
      ctx.fillText(line, PAD_X, y + idx * excerptLineHeight)
    })
    y += excerptBlockH
  }

  // 7. 作者署名与日期（克制无胶囊，右对齐等宽日期）
  y += authorTopGap
  const authorMidY = y + authorRowH / 2
  let ax = PAD_X
  if (avatarImg) {
    drawCircularAvatar(ctx, avatarImg, ax, authorMidY - 12, 24, palette.avatarRing)
    ax += 32
  }

  const dateStr = formatEditorialDate(input.createdAtText)
  ctx.font = `400 11px ${FONT_MONO}`
  const dateW = dateStr ? ctx.measureText(dateStr).width + 12 : 0
  const authorRightLimit = POSTER_W - PAD_X - dateW

  ctx.font = `600 12.5px ${FONT_UI}`
  const authorTitle = (input.authorTitle || '').trim()
  const reserveTitleW = authorTitle ? Math.min(92, ctx.measureText(authorTitle).width + 14) : 0
  const authorNameText = truncateLine(ctx, input.authorName || '社区成员', Math.max(64, authorRightLimit - ax - reserveTitleW))
  ctx.fillStyle = palette.textPrimary
  ctx.textBaseline = 'middle'
  ctx.fillText(authorNameText, ax, authorMidY)
  ax += ctx.measureText(authorNameText).width

  if (authorTitle && ax + 24 < authorRightLimit) {
    ax = drawInlineDot(ctx, ax, authorMidY, palette.textMuted, 8)
    ctx.font = `400 11.5px ${FONT_UI}`
    ctx.fillStyle = palette.textMuted
    ctx.fillText(truncateLine(ctx, authorTitle, authorRightLimit - ax), ax, authorMidY)
  }

  if (dateStr) {
    ctx.font = `400 11px ${FONT_MONO}`
    ctx.fillStyle = palette.textMuted
    ctx.textAlign = 'right'
    ctx.fillText(dateStr, POSTER_W - PAD_X, authorMidY)
    ctx.textAlign = 'left'
  }

  // 8. 底部曜石黑品牌底栏（与官方 appicon.png 曜石底色无缝融合）
  const footerY = bodySectionH
  ctx.fillStyle = palette.footerBg
  ctx.fillRect(0, footerY, POSTER_W, FOOTER_H)

  // 底栏顶部 2px 品牌识别短线（纸墨版取自图标戴森金，深空版取自主题天青）
  ctx.fillStyle = palette.footerSeam
  ctx.fillRect(PAD_X, footerY, 32, 2)

  // 右侧高对比度白底二维码
  const qrX = POSTER_W - PAD_X - QR_PLATE_SIZE
  const qrY = footerY + Math.round((FOOTER_H - QR_PLATE_SIZE) / 2)
  drawQrCodePlate(ctx, qrX, qrY, QR_PLATE_SIZE, input.shareUrl, palette.qrPlateBorder)

  // 左侧：官方盒子 ICON（仅在底栏出现一次，不重复）+ 品牌名 + 引导与短码
  const leftMaxW = qrX - PAD_X - 18
  const iconSize = 30
  const brandRowY = qrY + 4

  if (appIconImg) {
    drawAppIconMark(ctx, appIconImg, PAD_X, brandRowY, iconSize)
  }

  const brandTextX = PAD_X + (appIconImg ? iconSize + 10 : 0)
  ctx.textBaseline = 'top'
  ctx.font = `700 14px ${FONT_UI}`
  ctx.fillStyle = palette.footerTitle
  ctx.fillText('戴森球盒子', brandTextX, brandRowY + 1)

  ctx.font = `400 11px ${FONT_UI}`
  ctx.fillStyle = palette.footerSub
  ctx.fillText('社区分享 · 扫码阅读全文', brandTextX, brandRowY + 19)

  // 底行：短码与回复数（纯等宽排版，左右对称间距）
  const metaMidY = qrY + QR_PLATE_SIZE - 8
  ctx.textBaseline = 'middle'
  ctx.font = `500 11px ${FONT_MONO}`
  ctx.fillStyle = palette.footerCode
  const codeText = `/${input.shareCode}`
  ctx.fillText(codeText, PAD_X, metaMidY)

  const codeEndX = PAD_X + ctx.measureText(codeText).width
  const replyText = `${input.replyCount} 条回复`
  if (codeEndX + 54 < PAD_X + leftMaxW) {
    const replyX = drawInlineDot(ctx, codeEndX, metaMidY, palette.footerMuted, 8)
    ctx.font = `400 11px ${FONT_UI}`
    ctx.fillStyle = palette.footerMuted
    ctx.fillText(truncateLine(ctx, replyText, PAD_X + leftMaxW - replyX), replyX, metaMidY)
  }

  return {
    canvas,
    width: POSTER_W,
    height: totalH,
    previewUrl: canvas.toDataURL('image/png'),
  }
}

/** 将已渲染的分享卡片 Canvas 导出为 PNG Blob，用于一键写入剪贴板。 */
export function shareCardCanvasToBlob(canvas: HTMLCanvasElement): Promise<Blob> {
  return new Promise((resolve, reject) => {
    canvas.toBlob((blob) => {
      if (blob) resolve(blob)
      else reject(new Error('生成分享卡片图片失败，请重试'))
    }, 'image/png')
  })
}

/** 将已渲染的分享卡片 Canvas 导出为纯 PNG Base64 字符串，供 Go 保存对话框写盘。 */
export function shareCardCanvasToBase64(canvas: HTMLCanvasElement): string {
  const dataUrl = canvas.toDataURL('image/png')
  const prefix = 'data:image/png;base64,'
  if (!dataUrl.startsWith(prefix)) {
    throw new Error('生成分享卡片图片失败，请重试')
  }
  return dataUrl.slice(prefix.length)
}

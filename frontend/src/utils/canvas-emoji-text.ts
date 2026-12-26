import {
  FORUM_EMOJI_KEY_PATTERN,
  FORUM_EMOJI_UNKNOWN_FALLBACK,
  getForumEmojiByKey,
  isSafeForumEmojiSrc,
  type ForumEmojiItem,
} from './forum/forum-emojis'

// =============== 分享卡片 Canvas 内联表情包排版与绘制 ===============
// 说明：统一解析社区文本中的 [[emoji:<pack>:<id>]] 短码，预加载并缓存客户端本地受控 /emojis/<pack>/<id>.webp 资源，
//       在 2× Canvas 分享海报中完成图文混排精确折行、末行省略号截断与高分居中绘制（纯 1–3 个表情时适度放大展示）。
// 使用：由论坛帖子分享卡片（utils/forum/forum-share-card.ts）与资源市场分享卡片（market-helpers.ts）共同调用。
// 边界：仅加载白名单内的同源本地静态表情路径，避免污染 Canvas 导出权限；未知或加载失败的表情优雅回退为 [表情]。

export interface CanvasEmojiLayoutOptions {
  readonly maxWidth: number
  readonly maxLines: number
  readonly lineHeight: number
  /** 行内图文混排时的表情边长（逻辑像素）。 */
  readonly emojiSize: number
  /** 行内表情左右留白（逻辑像素）。 */
  readonly emojiPadX?: number
  /** 纯 1–3 个已知表情且无其他非空文字时是否适度放大渲染。 */
  readonly allowLarge?: boolean
  readonly largeEmojiSize?: number
  readonly largeEmojiGap?: number
  readonly largeLineHeight?: number
}

export type CanvasEmojiRun =
  | {readonly kind: 'text'; readonly text: string}
  | {
    readonly kind: 'emoji'
    readonly image: HTMLImageElement
    readonly size: number
    readonly padLeft: number
    readonly padRight: number
  }

export interface CanvasEmojiLayoutResult {
  readonly lines: ReadonlyArray<readonly CanvasEmojiRun[]>
  readonly lineHeight: number
  readonly isLarge: boolean
}

type ParsedEmojiAtom =
  | {readonly kind: 'char'; readonly value: string}
  | {readonly kind: 'emoji'; readonly key: string; readonly emoji: ForumEmojiItem}

const EMOJI_TOKEN_SOURCE = '\\[\\[emoji:(' + FORUM_EMOJI_KEY_PATTERN.source.slice(1, -1) + ')\\]\\]'
const EMOJI_LOAD_TIMEOUT_MS = 1800

// 本地静态表情包数量固定（37 款）且随客户端内嵌打包，常驻缓存以避免重复解码。
const emojiImageCache = new Map<string, HTMLImageElement>()
const inflightEmojiLoads = new Map<string, Promise<HTMLImageElement | null>>()

function createEmojiTokenRegex(): RegExp {
  return new RegExp(EMOJI_TOKEN_SOURCE, 'g')
}

function loadLocalEmojiImage(src: string): Promise<HTMLImageElement | null> {
  if (!isSafeForumEmojiSrc(src)) return Promise.resolve(null)
  const cached = emojiImageCache.get(src)
  if (cached) return Promise.resolve(cached)

  const inflight = inflightEmojiLoads.get(src)
  if (inflight) return inflight

  const task = new Promise<HTMLImageElement | null>((resolve) => {
    const img = new Image()
    img.decoding = 'async'
    let settled = false
    const finish = (result: HTMLImageElement | null) => {
      if (settled) return
      settled = true
      window.clearTimeout(timer)
      if (result) emojiImageCache.set(src, result)
      resolve(result)
    }

    const timer = window.setTimeout(() => finish(null), EMOJI_LOAD_TIMEOUT_MS)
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
    img.src = src
  }).finally(() => {
    inflightEmojiLoads.delete(src)
  })

  inflightEmojiLoads.set(src, task)
  return task
}

/** 提取文本中涉及的已知本地表情路径并并行预热解码，返回已就绪的表情键到图片映射。 */
export async function preloadCanvasEmojiImages(
  ...texts: ReadonlyArray<string | undefined>
): Promise<ReadonlyMap<string, HTMLImageElement>> {
  const toLoad = new Map<string, string>()
  for (const raw of texts) {
    if (!raw || !raw.includes('[[emoji:')) continue
    const pattern = createEmojiTokenRegex()
    let match = pattern.exec(raw)
    while (match !== null) {
      const key = match[1]
      if (!toLoad.has(key)) {
        const emoji = getForumEmojiByKey(key)
        if (emoji && isSafeForumEmojiSrc(emoji.src)) {
          toLoad.set(key, emoji.src)
        }
      }
      match = pattern.exec(raw)
    }
  }

  const resolved = new Map<string, HTMLImageElement>()
  if (toLoad.size === 0) return resolved

  await Promise.all(
    Array.from(toLoad.entries()).map(async ([key, src]) => {
      const img = await loadLocalEmojiImage(src)
      if (img) resolved.set(key, img)
    }),
  )
  return resolved
}

function measureRunsWidth(ctx: CanvasRenderingContext2D, runs: readonly CanvasEmojiRun[]): number {
  let width = 0
  for (const run of runs) {
    if (run.kind === 'text') {
      width += ctx.measureText(run.text).width
    } else {
      width += run.padLeft + run.size + run.padRight
    }
  }
  return width
}

function appendTextRun(runs: CanvasEmojiRun[], text: string): void {
  if (!text) return
  const last = runs[runs.length - 1]
  if (last && last.kind === 'text') {
    runs[runs.length - 1] = {kind: 'text', text: last.text + text}
  } else {
    runs.push({kind: 'text', text})
  }
}

function trimRunsEnd(runs: CanvasEmojiRun[]): CanvasEmojiRun[] {
  const next = runs.slice()
  while (next.length > 0) {
    const last = next[next.length - 1]
    if (last.kind !== 'text') break
    const trimmed = last.text.trimEnd()
    if (!trimmed) {
      next.pop()
    } else {
      next[next.length - 1] = {kind: 'text', text: trimmed}
      break
    }
  }
  return next
}

function countLineAtoms(runs: readonly CanvasEmojiRun[]): number {
  let count = 0
  for (const run of runs) {
    count += run.kind === 'text' ? Array.from(run.text).length : 1
  }
  return count
}

function popLastAtom(runs: CanvasEmojiRun[]): void {
  while (runs.length > 0) {
    const last = runs[runs.length - 1]
    if (last.kind === 'emoji') {
      runs.pop()
      return
    }
    const chars = Array.from(last.text)
    if (chars.length <= 1) {
      runs.pop()
      return
    }
    runs[runs.length - 1] = {kind: 'text', text: chars.slice(0, -1).join('')}
    return
  }
}

function collapseRunsWhitespace(text: string): string {
  return (text || '').replace(/\r?\n+/g, ' ').replace(/\s{2,}/g, ' ').trim()
}

/**
 * 将含 [[emoji:<pack>:<id>]] 的文本按指定宽度与最大行数折行排版；
 * 要求调用方在调用前已为 ctx 设置好目标 font。
 */
export function layoutCanvasEmojiText(
  ctx: CanvasRenderingContext2D,
  rawText: string,
  emojiImages: ReadonlyMap<string, HTMLImageElement>,
  options: CanvasEmojiLayoutOptions,
): CanvasEmojiLayoutResult {
  const normalized = collapseRunsWhitespace(rawText)
  if (!normalized || options.maxLines <= 0 || options.maxWidth <= 0) {
    return {lines: [], lineHeight: options.lineHeight, isLarge: false}
  }

  const pattern = createEmojiTokenRegex()
  const atoms: ParsedEmojiAtom[] = []
  let cursor = 0
  let knownCount = 0
  let unknownCount = 0
  let hasNonWhitespaceText = false

  const pushTextChars = (segment: string): void => {
    for (const ch of Array.from(segment)) {
      if (ch.trim().length > 0) hasNonWhitespaceText = true
      atoms.push({kind: 'char', value: ch})
    }
  }

  let match = pattern.exec(normalized)
  while (match !== null) {
    if (match.index > cursor) {
      pushTextChars(normalized.slice(cursor, match.index))
    }
    const key = match[1]
    const emoji = getForumEmojiByKey(key)
    const img = emoji ? emojiImages.get(key) : undefined
    if (emoji && img) {
      knownCount += 1
      atoms.push({kind: 'emoji', key, emoji})
    } else {
      unknownCount += 1
      pushTextChars(FORUM_EMOJI_UNKNOWN_FALLBACK)
    }
    cursor = match.index + match[0].length
    match = pattern.exec(normalized)
  }

  if (cursor < normalized.length) {
    pushTextChars(normalized.slice(cursor))
  }

  if (atoms.length === 0) {
    return {lines: [], lineHeight: options.lineHeight, isLarge: false}
  }

  // 纯 1–3 个已知表情且无文字时，适度放大展示避免单枚贴纸在分享卡上显得局促。
  const allowLarge = options.allowLarge !== false
  if (allowLarge && knownCount >= 1 && knownCount <= 3 && unknownCount === 0 && !hasNonWhitespaceText) {
    const largeSize = options.largeEmojiSize ?? Math.max(options.emojiSize + 10, 30)
    const largeGap = options.largeEmojiGap ?? 6
    const largeLineHeight = options.largeLineHeight ?? (largeSize + 4)
    const emojiRuns: CanvasEmojiRun[] = []
    for (const atom of atoms) {
      if (atom.kind !== 'emoji') continue
      const img = emojiImages.get(atom.key)
      if (!img) continue
      emojiRuns.push({
        kind: 'emoji',
        image: img,
        size: largeSize,
        padLeft: emojiRuns.length > 0 ? largeGap : 0,
        padRight: 0,
      })
    }
    if (emojiRuns.length > 0) {
      return {lines: [emojiRuns], lineHeight: largeLineHeight, isLarge: true}
    }
  }

  const emojiSize = options.emojiSize
  const emojiPadX = options.emojiPadX ?? 2
  const ellipsisW = ctx.measureText('…').width
  const lines: CanvasEmojiRun[][] = []
  let current: CanvasEmojiRun[] = []

  const pushAtom = (target: CanvasEmojiRun[], atom: ParsedEmojiAtom): void => {
    if (atom.kind === 'char') {
      appendTextRun(target, atom.value)
      return
    }
    const img = emojiImages.get(atom.key)
    if (!img) return
    target.push({
      kind: 'emoji',
      image: img,
      size: emojiSize,
      padLeft: target.length > 0 ? emojiPadX : 0,
      padRight: emojiPadX,
    })
  }

  for (let i = 0; i < atoms.length; i += 1) {
    const atom = atoms[i]
    if (current.length === 0 && atom.kind === 'char' && atom.value === ' ') {
      continue
    }

    const candidate = current.slice()
    pushAtom(candidate, atom)
    if (measureRunsWidth(ctx, candidate) <= options.maxWidth) {
      current = candidate
      continue
    }

    if (current.length === 0) {
      // 单原子宽度超出容器时强制落下，防止死循环。
      lines.push(candidate)
      if (lines.length >= options.maxLines) return {lines, lineHeight: options.lineHeight, isLarge: false}
      continue
    }

    if (lines.length === options.maxLines - 1) {
      let clipped = trimRunsEnd(current)
      while (countLineAtoms(clipped) > 1 && measureRunsWidth(ctx, clipped) + ellipsisW > options.maxWidth) {
        popLastAtom(clipped)
        clipped = trimRunsEnd(clipped)
      }
      appendTextRun(clipped, '…')
      lines.push(clipped)
      return {lines, lineHeight: options.lineHeight, isLarge: false}
    }

    lines.push(trimRunsEnd(current))
    current = []
    if (!(atom.kind === 'char' && atom.value === ' ')) {
      pushAtom(current, atom)
    }
  }

  const tail = trimRunsEnd(current)
  if (tail.length > 0 && lines.length < options.maxLines) {
    lines.push(tail)
  }

  return {lines, lineHeight: options.lineHeight, isLarge: false}
}

/**
 * 将排版后的图文混排行绘制到 2D 画布，文本与表情在同一行高内精确垂直中轴对齐。
 */
export function drawCanvasEmojiLines(
  ctx: CanvasRenderingContext2D,
  layout: CanvasEmojiLayoutResult,
  x: number,
  startY: number,
): void {
  if (layout.lines.length === 0) return

  ctx.save()
  ctx.textAlign = 'left'
  ctx.textBaseline = 'middle'
  ctx.imageSmoothingEnabled = true
  ctx.imageSmoothingQuality = 'high'

  for (let lineIdx = 0; lineIdx < layout.lines.length; lineIdx += 1) {
    const runs = layout.lines[lineIdx]
    const lineMidY = startY + lineIdx * layout.lineHeight + layout.lineHeight / 2
    let cursorX = x

    for (const run of runs) {
      if (run.kind === 'text') {
        ctx.fillText(run.text, cursorX, lineMidY)
        cursorX += ctx.measureText(run.text).width
      } else {
        const nw = run.image.naturalWidth || run.size
        const nh = run.image.naturalHeight || run.size
        const scale = Math.min(run.size / nw, run.size / nh)
        const dw = nw * scale
        const dh = nh * scale
        const dx = cursorX + run.padLeft + (run.size - dw) / 2
        const dy = lineMidY - dh / 2
        ctx.drawImage(run.image, dx, dy, dw, dh)
        cursorX += run.padLeft + run.size + run.padRight
      }
    }
  }

  ctx.restore()
}

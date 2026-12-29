import type {CSSProperties} from 'vue'
import {homePage} from './catalog'
import {effectiveLayout, frameStyle, layoutStyles, paint} from './layout'
import {mediaUrl} from './surface'
import {asTheme, readWork, type Summary} from './theme-repository'
import type {Backdrop, Layer, Surface, Theme} from './types'

// =============== 主题缩略图 ===============
// 仅在主题库打开期间缓存小图。队列在读取作品之前检查可见性，最多同时解码两份本地素材。
// 保留首页色板、布局和导航方向。图片取静帧，视频优先使用封面，不挂载业务页面、播放器或三维场景。
export interface Thumbnail {
  base: CSSProperties
  cover?: string
  treatment?: CSSProperties
  overlay?: string
  video: boolean
  bar?: string
  dock?: string
  page: CSSProperties
  blocks: {kind: string; style: CSSProperties; text?: string}[]
  original: boolean
}
function background(surface?: Surface) {
  const s = surface?.style
  return paint({backgroundColor:s?.backgroundColor, gradientTo:s?.gradientTo, angle:s?.angle, backgroundOpacity:s?.backgroundOpacity})
}
function illustration(doc: Theme) {
  const home = homePage(doc)
  const visible = (s?: Surface) => s?.style?.backgroundOpacity !== 0 && (s?.background?.opacity ?? 1) > 0
  const page = home?.background && visible(home) || doc.background && visible(doc) ? home
    : doc.pages?.find(p => p.background && visible(p)) ?? home
  const layers = page?.children?.filter(n => !n.hidden && n.opacity !== 0) ?? []
  const picture = layers.find(n => n.type === 'image' && n.props?.source)?.props?.source
  const media = (visible(page) && page?.background) || (visible(doc) && doc.background) ||
    layers.find(n => n.background && visible(n))?.background || (picture ? {source:picture} as Backdrop : undefined)
  return {page, layers, media}
}
function kind(n: Layer) {
  if (n.type === 'game.home.results' || n.type === 'game.home.scene') return 'sphere'
  if (n.type === 'game.control.results') return 'chat'
  if (n.type === 'text' || n.type.endsWith('.title')) return 'text'
  if (n.type === 'image') return 'image'
  return n.type === 'button' ? 'button' : 'box'
}
export function miniature(doc: Theme) {
  const {page, layers, media} = illustration(doc)
  const layout = effectiveLayout(page ?? {})
  const pos = `${media?.x ?? 50}% ${media?.y ?? 50}%`
  const thumb: Thumbnail = {
    base: {...background(doc), ...background(page), color:page?.style?.color ?? doc.style?.color},
    bar: doc.titleBar?.backgroundColor,
    dock: doc.navigation ? (doc.navigation.dock ?? 'left') : !page || (doc.pages?.length ?? 0) > 1 ? 'left' : 'hidden',
    video: !!media?.source.endsWith('.mp4'),
    original: !page,
    page: layoutStyles(layout),
    treatment: {objectFit: media?.fit === 'contain' ? 'contain' : media?.fit === 'stretch' ? 'fill' : 'cover',
      objectPosition: pos, transformOrigin: pos, transform: `scale(${(media?.zoom ?? 100) / 100})`,
      opacity: media?.opacity, filter: `brightness(${media?.brightness ?? 1})`},
    overlay: media?.overlay,
    blocks: layers.slice(0, 18).map(n => ({kind:kind(n), text:n.props?.text?.slice(0,28),
      style:{...frameStyle(n,layout), ...background(n), opacity:n.opacity, color:n.style?.color,
        zIndex:n.z, rotate:(n.rotation ?? 0) + 'deg', borderRadius:n.style?.radius == null ? undefined : n.style.radius + 'px'}})),
  }
  return {thumb, media}
}

// 只保留缩小后的像素。失败、滚出列表或关闭弹窗时立即解除视频资源绑定。
function still(url: string, signal: AbortSignal): Promise<string> {
  if (!url || signal.aborted) return Promise.resolve('')
  return new Promise(resolve => {
    const video = url.split('?')[0].endsWith('.mp4')
    const source = video ? document.createElement('video') : new Image()
    const timer = window.setTimeout(stop, 5000)
    function stop() { finish('') }
    function finish(value: string) {
      window.clearTimeout(timer)
      signal.removeEventListener('abort',stop)
      source.onerror = source.onload = source.onloadeddata = null
      source.removeAttribute('src')
      if (source instanceof HTMLVideoElement) source.load()
      resolve(value)
    }
    function draw() {
      try {
        const w = source instanceof HTMLVideoElement ? source.videoWidth : source.naturalWidth
        const h = source instanceof HTMLVideoElement ? source.videoHeight : source.naturalHeight
        if (!w || !h) return stop()
        const scale = Math.min(1, 256 / Math.max(w, h))
        const canvas = document.createElement('canvas')
        canvas.width = Math.max(1, Math.round(w * scale))
        canvas.height = Math.max(1, Math.round(h * scale))
        const ctx = canvas.getContext('2d')
        if (!ctx) return stop()
        ctx.drawImage(source, 0, 0, canvas.width, canvas.height)
        finish(canvas.toDataURL('image/webp',.88))
      } catch { stop() }
    }
    signal.addEventListener('abort',stop,{once:true})
    source.onerror = stop
    if (source instanceof HTMLVideoElement) {
      source.muted = true
      source.preload = 'auto'
      source.onloadeddata = draw
    } else source.onload = draw
    source.src = url
  })
}

export function createThumbnailLoader() {
  const cache = new Map<string, Thumbnail>()
  const waiting: (() => void)[] = []
  let active = 0
  return async (session: string, item: Summary, signal: AbortSignal) => {
    const key = [session,item.id,item.revision].join('/')
    if (cache.has(key)) return cache.get(key)
    if (active >= 2) await new Promise<void>(resolve => waiting.push(resolve))
    else active++
    try {
      if (signal.aborted) return
      if (cache.has(key)) return cache.get(key)
      const file = await readWork(session,item.id)
      if (signal.aborted || file.revision !== item.revision) return
      const {thumb,media} = miniature(asTheme(file))
      const location = {session,work:item.id}
      if (media) {
        if (thumb.video && media.poster) thumb.cover = await still(mediaUrl(location,media.poster),signal)
        if (!thumb.cover) thumb.cover = await still(mediaUrl(location,media.source),signal)
      }
      if (signal.aborted) return
      if (cache.size >= 100) cache.delete(cache.keys().next().value!)
      cache.set(key,thumb)
      return thumb
    } finally {
      const next = waiting.shift()
      if (next) next()
      else active--
    }
  }
}

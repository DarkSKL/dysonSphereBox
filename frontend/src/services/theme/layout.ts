import type {CSSProperties} from 'vue'
import {byType, containers, defaultBox} from './catalog'
import {tint} from './background'
import type {Appearance, Frame, Layout, Layer, Navigation, Surface} from './types'

// =============== 统一布局换算 ===============
// 设计、预览、使用三种状态只传入有效尺寸，不修改原文档。自由定位以父容器为原点。
export function paint(style?: Appearance): CSSProperties {
  if (!style) return {}
  const s: CSSProperties = {}
  if (style.color) {
    s.color = style.color
    s['--theme-chosen-color'] = style.color
    s['--ds-text-primary'] = style.color
    s['--ds-text-secondary'] = `color-mix(in srgb, ${style.color} 78%, transparent)`
    s['--ds-text-muted'] = `color-mix(in srgb, ${style.color} 68%, transparent)`
  }
  if (style.accent) {
    s['--ds-brand'] = style.accent
    s['--ds-brand-hover'] = style.accent
    s['--ds-brand-pressed'] = style.accent
  }
  if (style.backgroundColor) s.backgroundColor = tint(style.backgroundColor, style.backgroundOpacity)
  if (style.gradientTo) s.backgroundImage = `linear-gradient(${style.angle ?? 120}deg, ${s.backgroundColor ?? 'transparent'}, ${tint(style.gradientTo, style.backgroundOpacity)})`
  if (style.fontFamily) s.fontFamily = `var(--ds-font-${style.fontFamily})`
  if (style.fontSize != null) s.fontSize = style.fontSize + 'px'
  if (style.fontWeight) s.fontWeight = style.fontWeight
  if (style.lineHeight) s.lineHeight = style.lineHeight
  if (style.textAlign) s.textAlign = style.textAlign
  if (style.radius != null) s.borderRadius = style.radius + 'px'
  if (style.padding != null) s.padding = style.padding + 'px'
  if (style.borderWidth != null || style.borderColor) {
    s.border = `${style.borderWidth ?? 1}px ${style.borderStyle || 'solid'} ${style.borderColor ?? 'currentColor'}`
  }
  if (style.shadow) s.boxShadow = `0 ${style.shadow / 4}px ${style.shadow}px #0004`
  return s
}

// 全窗底色和图片只在壁纸层绘制，页面保留文字、边距和边框。否则不透明底色会重复覆盖同一张壁纸。
export function contentPaint(style?: Appearance): CSSProperties {
  const result = paint(style)
  delete result.backgroundColor
  delete result.backgroundImage
  return result
}

export function effectiveLayout(surface: Surface): Layout {
  if (surface.layout) return surface.layout
  const kind = 'type' in surface && typeof surface.type === 'string' ? surface.type : 'free'
  return {type: kind === 'column' || kind === 'row' || kind === 'grid' ? kind : 'free'}
}

export function layoutStyles(layout: Layout): CSSProperties {
  if (layout.type === 'free') return {display: 'block'}
  const gap = layout.gap ?? 8
  const s: CSSProperties = {
    gap: gap + 'px', alignItems: layout.align === 'space-between' ? 'start' : layout.align ?? 'stretch',
    justifyContent: layout.justify ?? 'start',
  }
  if (layout.type === 'grid') {
    // 列数为上限，空间不足时整列换行。即使窄于最小列宽也允许放下一列。
    const count = layout.columns ?? 2
    const width = `max(${layout.minColumnWidth ?? 220}px, (100% - ${gap * (count - 1)}px) / ${count})`
    return {...s, display: 'grid', gridTemplateColumns: `repeat(auto-fit, minmax(min(100%, ${width}), 1fr))`, gridAutoRows: 'minmax(min-content, 1fr)'}
  }
  return {...s, display: 'flex', flexDirection: layout.type, flexWrap: layout.wrap ? 'wrap' : 'nowrap'}
}

export function anchored(box: Frame, width?: number, height?: number): CSSProperties {
  const x = box.anchorX === 'center' ? 50 : box.anchorX === 'end' ? 100 : 0
  const y = box.anchorY === 'center' ? 50 : box.anchorY === 'end' ? 100 : 0
  const unit = box.unit ?? 'px'
  return {
    position: 'absolute',
    left: `calc(${x}% + ${box.x ?? 0}${unit})`,
    top: `calc(${y}% + ${box.y ?? 0}${unit})`,
    translate: `${-x}% ${-y}%`,
    width: box.width == null ? (width ?? 0) + 'px' : box.width + unit,
    height: box.height == null ? (height ?? 0) + 'px' : box.height + unit,
  }
}

// 与 CSS 百分比定位、设计器的反向换算共用。没有显式尺寸时仍沿用控件的像素默认值。
export function frameUnits(box: Frame, width: number, height: number) {
  return box.unit === '%' ? {x: width / 100, y: height / 100} : {x: 1, y: 1}
}

export const absolute = (node: Layer, layout: Layout) => layout.type === 'free' || node.frame?.position === 'absolute'
export function frameStyle(node: Layer, parent: Layout): CSSProperties {
  const box = node.frame ?? {}
  const [width, height] = defaultBox(node.type)
  if (absolute(node, parent)) return anchored(box, width, height)
  const column = parent.type === 'column'
  const horizontal = parent.type === 'row'
  const remaining = byType.get(node.type)?.part.kind === 'results'
  const grow = box.grow ?? (remaining ? 1 : 0)
  const flexible = containers.has(node.type)
  const style: CSSProperties = {position: 'relative', flex: `${grow} ${grow ? 1 : 0} auto`}
  if (box.width != null) style.width = box.width + 'px'
  else if (horizontal && !grow) style.width = width + 'px'
  if (box.height != null) style.height = box.height + 'px'
  else if (!flexible && !remaining && (!column || !grow)) style.height = height + 'px'
  if (remaining) {
    style.minHeight = Math.min(320, box.height ?? 320) + 'px'
    if (grow && (column && box.height == null || horizontal && box.width == null)) style.flexBasis = '0px'
  }
  if (box.x || box.y) style.translate = `${box.x ?? 0}px ${box.y ?? 0}px`
  return style
}

// 让菜单在导航自定义控件之间最长的空白区滚动。按逻辑尺寸计算，预览缩放和主窗口高 DPI 下保持相同的点击位置。
// 隐藏或穿透的装饰不占用区域，自由图层的实际位置和顺序保持不变。
export function navTrack(nav: Navigation, vertical: boolean, width: number, height: number): CSSProperties {
  if (!width || !height || !nav.children?.length || !nav.items?.length) return {}
  const span = vertical ? height : width
  const cross = vertical ? width : height
  const layout = effectiveLayout(nav)
  const blocks: [number, number][] = []
  for (const node of nav.children) {
    if (node.hidden || node.passThrough || !absolute(node, layout)) continue
    const frame = node.frame ?? {}
    const [w, h] = defaultBox(node.type)
    const unit = frameUnits(frame, width, height)
    const boxWidth = frame.width == null ? w : frame.width * unit.x
    const boxHeight = frame.height == null ? h : frame.height * unit.y
    const anchor = (value?: Frame['anchorX']) => value === 'end' ? 1 : value === 'center' ? .5 : 0
    const x = (width - boxWidth) * anchor(frame.anchorX) + (frame.x ?? 0) * unit.x + boxWidth / 2
    const y = (height - boxHeight) * anchor(frame.anchorY) + (frame.y ?? 0) * unit.y + boxHeight / 2
    const angle = (node.rotation ?? 0) * Math.PI / 180
    const cos = Math.abs(Math.cos(angle)), sin = Math.abs(Math.sin(angle))
    const rx = (boxWidth * cos + boxHeight * sin) / 2
    const ry = (boxHeight * cos + boxWidth * sin) / 2
    const [main, side, half, depth] = vertical ? [y, x, ry, rx] : [x, y, rx, ry]
    if (side + depth <= 0 || side - depth >= cross || main + half <= 0 || main - half >= span) continue
    blocks.push([Math.max(0, main - half), Math.min(span, main + half)])
  }
  if (!blocks.length) return {}
  let cursor = 0, offset = 0, size = 0
  blocks.sort((a, b) => a[0] - b[0])
  blocks.push([span, span])
  for (const [start, end] of blocks) {
    if (start - cursor > size) { offset = cursor; size = start - cursor }
    cursor = Math.max(cursor, end)
  }
  if (size < 32) return {}
  const before = Math.max(0, offset - (nav.style?.padding ?? 0))
  const after = Math.max(0, span - offset - size - (nav.style?.padding ?? 0))
  const available = `calc(100% - ${before + after}px)`
  return vertical ? {marginTop: before + 'px', height: available} : {marginLeft: before + 'px', width: available}
}

export function navStyle(nav: Navigation): CSSProperties {
  const {dock = 'left', width, height, frame = {}} = nav
  const vertical = dock === 'left' || dock === 'right'
  const position: CSSProperties = dock === 'free' ? anchored(frame, width ?? 500, height ?? 62)
    : {width: width == null ? (vertical ? '180px' : '100%') : width + 'px',
      height: height == null ? (vertical ? '100%' : '58px') : height + 'px'}
  const glass = nav.style?.backgroundOpacity
  const base = glass != null && glass < 1
    ? {backgroundColor: tint('var(--ds-bg-sidebar)', glass), backdropFilter: 'none'} : {}
  return {...base, ...paint(nav.style), ...position, order: dock === 'bottom' || dock === 'right' ? 1 : -1}
}

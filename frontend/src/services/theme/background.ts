import type {CSSProperties} from 'vue'
import type {Appearance, Layer, Surface} from './types'

// 用户自己的底色或图片优先于原生面板与首页场景。明确指定的背景明暗不会改变前景的不透明度。
export const hasPaint = (s?: Surface) => !!(s?.background || s?.style?.backgroundColor || s?.style?.gradientTo)
// 透明页透出全局背景，顶部栏和导航据此选择透明或原版底色。
export const windowPainted = (theme?: Surface, page?: Surface) =>
  [theme,page].some(s => hasPaint(s) && s?.style?.backgroundOpacity !== 0)
// 背景图、原生面板、戴森球是三个独立的层。即使用户手动调过场景强度，页面的“透明”也要生效。
export interface BackgroundLevel {
  panel: number
  opacity: number
  custom: boolean
}
export function innerLevel(surface?: Surface, inherited?: BackgroundLevel): BackgroundLevel {
  const painted = hasPaint(surface)
  const opacity = surface?.style?.backgroundOpacity
  return {
    panel: painted ? 0 : opacity ?? inherited?.panel ?? 1,
    opacity: opacity ?? (painted ? 1 : inherited?.opacity ?? 1),
    custom: painted || !!inherited?.custom,
  }
}
export function homeLevel(node: Layer, inherited?: BackgroundLevel) {
  const level = innerLevel(node, inherited)
  return (node.props?.sceneOpacity ?? (level.custom ? 0 : 1)) * level.opacity
}
export function tint(color: string, opacity = 1): string {
  return opacity === 1 ? color : `color-mix(in srgb, ${color} ${opacity * 100}%, transparent)`
}
export function backdropStyle(style?: Appearance) {
  return style?.backgroundOpacity == null ? undefined : {opacity: style.backgroundOpacity}
}

// 壁纸上方没有自定义底色的页面或完整模块可以单独铺底。颜色跟随日夜模式，避免固化当前色板。
export function readingSurface(surface?: Surface, inherited?: BackgroundLevel): CSSProperties {
  const value = surface?.style?.backgroundOpacity
  if (value == null || !inherited?.custom || hasPaint(surface)) return {}
  return {backgroundColor:tint('var(--theme-base-app)', value)}
}

// 色板值在画布根部解析，再在官方模块内部派生透明面板；不会把文字、按钮、卡片内容一起变淡。
export function panelPaint(opacity: number): CSSProperties {
  if (opacity === 1) return {}
  const override: CSSProperties = {}
  for (const token of ['app', 'shell', 'panel', 'panel-elevated', 'sidebar', 'header', 'rail']) {
    override[`--ds-bg-${token}`] = tint('var(--theme-base-' + token + ')', opacity)
  }
  return override
}

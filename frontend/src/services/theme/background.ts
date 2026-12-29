import type {CSSProperties} from 'vue'
import type {Appearance, Layer, Surface} from './types'

// 用户自己的底色或图片优先于原生面板和内置星空。
export const hasPaint = (s?: Surface) => !!(s?.background || s?.style?.backgroundColor || s?.style?.gradientTo)
// 透明页透出全局背景，顶部栏和导航据此选择透明或原版底色。
export const windowPainted = (theme?: Surface, page?: Surface) =>
  [theme,page].some(s => hasPaint(s) && s?.style?.backgroundOpacity !== 0)
// 每层分别继承面板底色、原生背景透明度和外部壁纸状态。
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
// =============== 首页球体与星空 ===============
// 原版首页、设计画布和正式模块共用。换壁纸只替换星空，球体由用户单独控制。
// 没有外部壁纸时保留原有场景整体淡出效果。单独放置的球体沿用其图层透明度。
export interface HomeScene {
  opacity: number
  overWallpaper: boolean
  /** 独立球体未铺自定义壁纸时，背景透明度只影响内置星空。 */
  skyOpacity?: number
}
export function homeScene(node?: Layer, inherited?: BackgroundLevel): HomeScene {
  const level = innerLevel(node, inherited)
  const strength = node?.props?.sceneOpacity ?? 1
  const standalone = node?.type === 'game.home.scene'
  const scene: HomeScene = {
    opacity: level.custom || standalone ? strength : strength * level.opacity,
    overWallpaper: level.custom,
  }
  if (standalone && !level.custom) scene.skyOpacity = level.opacity
  return scene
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

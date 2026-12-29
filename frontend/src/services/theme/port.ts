import {inject, type InjectionKey} from 'vue'
import type {Layer} from './types'
import type {HomeScene} from './background'

// 每份实例独享投放位置，选择器永远不会来自配置文件。
export type ThemePort = (key: string) => HTMLElement | undefined
export const themePortKey: InjectionKey<ThemePort> = Symbol('theme-port')
export const useThemePort = () => inject(themePortKey, () => undefined)
export const useInTheme = () => Boolean(inject(themePortKey, null))

// 仅传入由主题规范校验过的配置，真实业务的事件、读写和权限判断不在这里定义。
export type ThemeParts = ReadonlyMap<string, Layer>
export const themePartsKey: InjectionKey<() => ThemeParts> = Symbol('theme-parts')
export const useThemeParts = () => inject(themePartsKey, () => new Map<string, Layer>())

// 同屏多份页面只有最近交互的副本可以响应窗口级的快捷操作，官方路由沿用原规则。
export const ownsKeysKey: InjectionKey<() => boolean> = Symbol('theme-keys')
export const useOwnsThemeKeys = () => inject(ownsKeysKey, () => true)

// 每个首页实例单独决定球体可见度和星空来源。只放了标题等零件的实例不创建渲染器。
export const homeSceneKey: InjectionKey<() => HomeScene | undefined> = Symbol('theme-home-scene')
export const useThemeHomeScene = () => inject(homeSceneKey, () => ({opacity: 1, overWallpaper: false}))

// 单独放置的个人列表或发帖按钮会进入二级视图。没有原内容区时临时显示同一个实例，返回沿用原业务处理。
interface ContextView {
  title: string
  back?: () => void
}
export const contextViewKey: InjectionKey<(view?: ContextView) => void> = Symbol('theme-context-view')
export const useContextView = () => inject(contextViewKey, undefined)
export type {ContextView}

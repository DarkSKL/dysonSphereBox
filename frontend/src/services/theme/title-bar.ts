import type {Theme, TitleBar, TitleBarItem, TitleBarKind, TitleBarZone} from './types'

// =============== 顶部栏目录 ===============
// 默认栏仅按需读取。旧作品未声明 titleBar 时不会因为切页、打开面板或预览而改写配置。
export const titleLabels = {
  brand:'盒子标题', pageTitle:'页面名称', version:'版本与更新', notifications:'消息中心', themes:'我的主题',
  toggleMode:'日夜模式', account:'账号', settings:'全局设置', sponsor:'赞助',
} as const
export const titleKinds = Object.keys(titleLabels) as TitleBarKind[]
export const titleZones: TitleBarZone[] = ['left','center','right']
export const titleZoneLabels = {left:'左侧', center:'中间', right:'右侧'} as const
export function titleZone(item: TitleBarItem): TitleBarZone {
  return item.align ?? (item.type === 'brand' || item.type === 'pageTitle' ? 'left' : 'right')
}
export function isTitleAction(type: TitleBarKind) {
  return type !== 'brand' && type !== 'pageTitle' && type !== 'version'
}
export function titleSize(type: TitleBarKind) {
  if (type === 'brand' || type === 'version') return 10
  if (type === 'pageTitle') return 12
  return type === 'themes' ? 17 : 16
}
export function defaultTitleBar(): TitleBar {
  return {items: [
    {type:'brand'}, {type:'pageTitle'}, {type:'version'}, {type:'notifications'}, {type:'themes'}, {type:'toggleMode'},
  ]}
}
export const titleHeight = (bar?: TitleBar) => bar?.height ?? 54
export function titleOpacity(bar?: TitleBar, wallpaper = false) {
  return bar?.backgroundOpacity ?? (bar?.backgroundColor || !wallpaper ? 1 : 0)
}
export const titleWarning = '顶部栏必须保留可见的「我的主题」按钮'
export function titleIssue(theme: Theme): string {
  if (theme.titleBar === undefined) return ''
  const items = theme.titleBar?.items
  if (!Array.isArray(items) || !items.some(i => i?.type === 'themes' && !i.hidden)) return titleWarning
  if (new Set(items.map(i => i?.type)).size !== items.length) return '顶部栏里有重复的控件，每种只能保留一个'
  return ''
}

// 只修复缺少的入口，保留原位置和其他控件的外观。
export function restoreThemeButton(bar: TitleBar) {
  const item = bar.items.find(i => i.type === 'themes')
  if (item) delete item.hidden
  else bar.items.push({type:'themes', align:'right'})
}

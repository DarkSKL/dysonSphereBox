// 主题文件 v1。外部文档先在 Go 端按同一份 Schema、组件目录和素材边界校验。
// 这里仅定义可以描述的界面。动作和业务组件必须在内置目录内，不能携带脚本。
export interface Appearance {
  color?: string
  backgroundColor?: string
  backgroundOpacity?: number
  accent?: string
  fontFamily?: 'ui' | 'display' | 'mono'
  fontSize?: number
  fontWeight?: 'normal' | 'bold'
  lineHeight?: number
  textAlign?: 'left' | 'center' | 'right'
  borderColor?: string
  borderWidth?: number
  borderStyle?: 'solid' | 'dashed' | 'dotted'
  radius?: number
  padding?: number
  shadow?: number
  gradientTo?: string
  angle?: number
}

export interface Backdrop {
  source: string
  poster?: string
  fit?: 'cover' | 'contain' | 'stretch' | 'tile' | 'free'
  opacity?: number
  zoom?: number
  x?: number
  y?: number
  brightness?: number
  blur?: number
  overlay?: string
}

export interface Frame {
  unit?: '%'
  x?: number
  y?: number
  width?: number
  height?: number
  grow?: number
  position?: 'flow' | 'absolute'
  anchorX?: 'start' | 'center' | 'end'
  anchorY?: 'start' | 'center' | 'end'
}

export type Alignment = 'start' | 'center' | 'end' | 'stretch' | 'space-between'
export interface Layout {
  type: 'free' | 'row' | 'column' | 'grid'
  gap?: number
  columns?: number
  minColumnWidth?: number
  wrap?: boolean
  align?: Alignment
  justify?: Alignment
}

export type Action = 'themes' | 'account' | 'sponsor' | 'toggleMode' | 'blueprints' | 'mods' | 'settings' |
  'encyclopedia' | 'notifications' | 'logs' | 'community' | 'headless' | 'tools' | 'industry' | 'seed' | 'resources' | 'home'

export interface Target {
  page?: string
  route?: string
  slug?: string
  action?: Action
}

export interface Surface {
  background?: Backdrop
  style?: Appearance
  layout?: Layout
  children?: Layer[]
}

// 一份模板描述同一列表中每个条目的外观，不接触条目数据和事件。
export interface ItemPart extends Pick<Frame, 'x' | 'y' | 'width' | 'height'> {
  z?: number
  rotation?: number
  opacity?: number
  passThrough?: boolean
  hidden?: boolean
  style?: Appearance
}
export interface ItemTemplate {
  minWidth?: number
  gap?: number
  parts?: Record<string, ItemPart>
}

export interface Layer extends Surface, Target {
  id: string
  type: string
  items?: ItemTemplate
  title?: string
  instance?: string
  props?: {
    text?: string
    hideBrand?: boolean
    hideProgress?: boolean
    sceneOpacity?: number
    textPosition?: 'top-left' | 'top' | 'top-right' | 'left' | 'center' | 'right' | 'bottom-left' | 'bottom' | 'bottom-right'
    titleSize?: number
    icon?: string
    tooltip?: string
    slug?: string
    source?: string
    fit?: 'cover' | 'contain' | 'stretch'
    placeholder?: string
  }
  frame?: Frame
  z?: number
  rotation?: number
  opacity?: number
  locked?: boolean
  hidden?: boolean
  passThrough?: boolean
}

export interface ThemePage extends Surface {
  id: string
  title: string
  icon?: string
  adapt?: 'reflow' | 'scale'
  width?: number
  height?: number
}

export interface NavItem extends Target {
  id: string
  title: string
  icon?: string
  hidden?: boolean
  children?: NavItem[]
}

export interface Navigation extends Surface {
  dock?: 'top' | 'bottom' | 'left' | 'right' | 'free' | 'hidden'
  direction?: 'horizontal' | 'vertical'
  width?: number
  height?: number
  frame?: Frame
  items?: NavItem[]
}

// 顶部栏始终位于页面之外。入口使用固定行为，任意标题文字和自定义导航都不能充当「我的主题」。
export type TitleBarKind = 'brand' | 'pageTitle' | 'version' | 'notifications' | 'themes' | 'toggleMode' | 'account' | 'settings' | 'sponsor'
export type TitleBarZone = 'left' | 'center' | 'right'
export type TitleSelection = TitleBarKind | 'window' | 'bar'
export type TitleCommand = TitleBarKind | 'minimize' | 'maximize' | 'close' | 'task'
export interface TitleBarItem {
  type: TitleBarKind
  align?: TitleBarZone
  hidden?: boolean
  text?: string
  display?: 'icon' | 'text' | 'both'
  color?: string
  size?: number
}
export interface TitleBar {
  items: TitleBarItem[]
  height?: number
  gap?: number
  radius?: number
  color?: string
  backgroundColor?: string
  backgroundOpacity?: number
  windowSide?: 'left' | 'right'
  divider?: boolean
}

export interface Theme {
  version: 1
  name?: string
  home?: string
  titleBar?: TitleBar
  style?: Appearance
  background?: Backdrop
  instances?: Record<string, string>
  navigation?: Navigation
  pages?: ThemePage[]
}

export interface OfficialPart {
  key: string
  name: string
  kind: string
  target: string
  alternatives?: string[]
  hint?: string
  from?: string
  panel?: string
}
export interface OfficialModule {
  id: string
  label: string
  path: string
  template: string[][]
  parts: OfficialPart[]
}
export type SurfaceMode = 'live' | 'preview' | 'design'
export interface MediaScope { session: string; ticket?: string; work?: string }

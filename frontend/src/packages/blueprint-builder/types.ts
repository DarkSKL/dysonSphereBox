import type {blueprint} from '../../../wailsjs/go/models'
import type {BlueprintCover, Site, Link, Planning, CameraState} from './api/contract'
export type {
  Site,
  Link,
  CameraState,
  Spray,
  StorageLogic,
  Planning,
  Settings,
  Part,
  Recipe,
  MaterialRate,
  Diagnostic,
  PerformanceInfo,
  Example,
} from './api/contract'

// =============== 球面编辑文档 ===============
// 经纬度用赤道一格对应的圆心角作单位。x 向东，y 向北，h 是层数。跨回归线只改变网格密度，不缩放建筑。
export type GameData = Omit<blueprint.Document, 'buildings' | 'convertValues'> & {
  buildings: Omit<blueprint.Building, 'convertValues'>[]
}
export interface Entity extends Site {
  id: number
  item: number
  model: number
  yaw: number
  tilt: number
  recipe: number
  filter: number
  params: readonly number[]
  input?: Link
  output?: Link
  parent?: number
  plan?: Planning
  content?: string
  // 编辑 ID 与蓝图 index 独立。导入记录在几何未变化时保留两端的原始姿态、布局和扩展。
  original?: blueprint.Building
  // 原生蓝图复制后失去原始编号，保留同次粘贴关系供密铺预检使用。只写入工程文件。
  pasteGroup?: number
}
export interface Design {
  /** 新建工程的创建时间，毫秒。原版图纸优先沿用导入信封中的完整游戏时间。 */
  createdAt?: number
  /** 仅在显式替换封面时记录。未编辑的游戏蓝图从原始信封取图标。 */
  cover?: BlueprintCover
  name: string
  description: string
  entities: Entity[]
  origin?: ImportOrigin
}
export interface ImportOrigin {
  header: Omit<blueprint.Document, 'buildings' | 'convertValues'>
  anchor: Site
  code?: string
}
export interface Draft extends Design {
  format: 'dsbox-builder/2'
  camera?: CameraState
  updated: number
}

// =============== 临时操作 ===============
// 预览和提交共享同一批替换记录。负编号仅在预览阶段表示本批的新对象，入库时统一解引用。
export interface Delta {
  /** 仅修改工程显示位时跳过生产与物流统计。 */
  displayOnly?: boolean
  put: Entity[]
  remove: number[]
  label: string
  name?: string
  description?: string
  cover?: BlueprintCover | null
}
export interface Change {
  displayOnly?: boolean
  undo?: boolean
  before: Entity[]
  after: Entity[]
  label: string
  touched: Set<number>
}
export type BuildMode = 'select' | 'place' | 'belt' | 'arm' | 'remove' | 'upgrade' | 'box' | 'paste' | 'move'
export type Scope = 'single' | 'area' | 'chain'
export type Family = 'building' | 'belt' | 'arm'
export interface Tool {
  mode: BuildMode
  item: number
  yaw: number
  variant: number
  spacing: number
  level: number
  tilt: number
  path: number
  late: boolean
  scope: Scope
  size: number
  grade: 1 | -1
  include: Record<Family, boolean>
  filter: number
  source?: Entity
}
export interface AssetInfo {
  id: number
  name: string
  icon?: {x: number; y: number}
  work: number
  idle: number
  speed: number
  radius: number
  reach: number
  properties: Record<string, number>
}
export interface Slot extends Site {
  id: number
  slot: number
  port: boolean
  direction: number
  owner?: Site
}
export interface RoutePoint extends Site {
  port?: number
  slot?: number
  belt?: number
}

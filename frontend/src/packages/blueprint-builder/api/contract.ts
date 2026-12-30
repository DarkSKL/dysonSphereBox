// =============== 蓝图建造接口 v1 ===============
// 参数和结果只含可复制的数据，不依赖 Vue、Three.js、Wails 或编辑器内部类。
// 坐标 x 向东、y 向北，赤道一格等于 0.36°，h 为高度层。功率 W，能量 J，物流量为件/分钟。
export interface Site {
  x: number
  y: number
  h: number
}
export interface Link {
  id: number
  slot: number
  own?: number
  offset?: number
  /** 游戏分拣器可以接在两个带节点之间。保存真实端点，货物采样偏移 offset 不能代替几何位置。 */
  pin?: Site
}
export interface CameraState {
  x: number
  y: number
  azimuth: number
  pitch: number
  distance: number
  elevation: number
}
export type Spray = 0 | 1 | 2 | 4
export type StorageLogic = 'supply' | 'demand' | 'none'
/** 本机显示、产能与物流规划独立于游戏库存。原生机器设置使用 parameters。 */
export interface Planning {
  /** 关闭的建筑显示位，随本机工程、复制与撤销保存。 */
  hidden?: number
  spray?: Spray
  acceleration?: boolean
  utilization?: number
  target?: number
  cargo?: number
  power?: number
  fuel?: number
  boost?: boolean
  alarm?: boolean
  battery?: 0 | 1 | 2
  fieldRate?: number
  note?: string
  storageBonus?: number
  /** 目标存档的物流站集装科技层数。原生输出限制仍在 params[328]。 */
  pilerLevel?: number
  resource?: number
  veins?: number
  flow?: number
  stack?: number
  active?: boolean
}
export interface Settings {
  pan: number
  orbit: number
  zoom: number
  inverse: boolean
  night: boolean
  landscape: boolean
  clouds: boolean
  grid: boolean
  power: boolean
  stock: boolean
  labels: boolean
  materials: boolean
  uiAnimations: boolean
  animations: boolean
  enhancements: boolean
  quality: 'auto' | 'high' | 'fast'
  tips: boolean
  stats: boolean
}
export type Part = {id: number; n: number}
export interface Recipe {
  id: number
  name: string
  seconds: number
  machines: number[]
  inputs: Part[]
  outputs: Part[]
  spray: number
}
export interface MaterialRate extends Part {
  input: number
  output: number
}
export interface Diagnostic {
  id: number
  message: string
  kind: 'error' | 'warning'
}
export interface PerformanceInfo {
  calls: number
  triangles: number
  frameMs: number
  ratio: number
  visible: number
}
export type Example = 'line' | 'connect' | 'sorter' | 'ramp' | 'station' | 'polar' | 'new'

// =============== 物流站配置 ===============
// 槽号、端口从零起算。filter 使用原生货物编号，0 不过滤，1 表示第一栏。
export interface CargoPatch {
  slot: number
  itemId?: number
  local?: StorageLogic
  remote?: StorageLogic
  max?: number
  keep?: boolean
}
export interface StationPatch {
  storage?: CargoPatch[]
  ports?: {slot: number; filter: number}[]
  chargePower?: number
  includeOrbitCollector?: boolean
  pilerCount?: number
  pilerLevel?: number
  storageBonus?: number
}
export interface StationReading {
  energy?: number
  capacity?: number
  powered?: boolean
  storage?: {slot: number; itemId: number; current?: number; transit?: number}[]
}
export interface Capacity {
  recipe?: Recipe
  cycles: number
  seconds: number
  inputs: Part[]
  outputs: Part[]
  full: number
  target: number
  machines: number
  draw: number
  supply: number
  extra: number
  speed: number
  spray?: Part
}

// =============== 只读快照与操作 ===============
export interface BlueprintCover {
  /** 游戏图标布局编号。读取时保留导入蓝图的编号与空槽。 */
  layout: number
  icons: readonly number[]
}
export interface ProjectInfo {
  cover: BlueprintCover
  customCover: boolean
  revision: number
  name: string
  description: string
  count: number
  dirty: boolean
  canUndo: boolean
  canRedo: boolean
}
export type PanelName = 'none' | 'file' | 'stats' | 'help' | 'options' | 'entity' | 'inventory' | 'planet' | 'find'
export interface PanelInfo {
  panel: PanelName
  inspector: number
  stationTab: 'settings' | 'ports'
  inventory: boolean
  tab?: string
}
export interface SyncInfo {
  mode: 'desktop' | 'browser' | 'download'
  phase: 'idle' | 'choosing' | 'confirm' | 'linked' | 'pending' | 'writing' | 'saved' | 'blocked' | 'error'
  savedAt: string
  pending: boolean
}
export interface ToolInfo {
  mode: 'select' | 'place' | 'arm' | 'belt' | 'remove' | 'upgrade' | 'box' | 'paste' | 'move'
  item: number
  yaw: number
  level: number
  spacing: number
  variant: number
  path: number
  tilt: number
  late: boolean
  /** 只在分拣器工具启用时提供。端点按点击顺序，slot 从 0 开始，-1 表示传送带。 */
  sorter?: {
    phase: 'free' | 'aim' | 'locked' | 'ready' | 'blocked'
    first?: PortRef
    target?: PortRef
    reversed: boolean
    filter: number
    reason?: string
  }
}
export interface EditorInfo extends ProjectInfo {
  isolated: boolean
  selected: number[]
  camera: CameraState
  tool: ToolInfo
  ui: PanelInfo
  sync: SyncInfo
  width: number
  height: number
  performance: PerformanceInfo
}
export interface EntitySummary extends Site {
  id: number
  item: number
  model: number
  name: string
  yaw: number
  recipe: number
}
export type DisplayOptions = Pick<Settings, 'animations' | 'enhancements' | 'labels'>
/** 对应建筑设置面板。格子、优先口从 0 计数，功率单位 W，监测周期单位秒。 */
export type DeviceSettings =
  | {kind: 'belt'; markerCount: number; lineStack: number | null}
  | {kind: 'splitter'; priorityInput: number | null; priorityOutput: number | null}
  | {kind: 'storage'; automatedSlots: number; filters: {slot: number; itemId: number}[]}
  | {kind: 'tank'; allowInput: boolean; allowOutput: boolean}
  | {kind: 'monitor'; amount: number; seconds: number; compare: number; alarm: number; sandbox: number}
  | {kind: 'distributor'; chargePower: number; warehouse: number; delivery: number}
  | {
      kind: 'base'
      automatedSlots: number
      filters: {slot: number; itemId: number}[]
      chargePower: number
      collect: boolean
      combat: boolean
      rebuild: boolean
    }
  | {kind: 'ejector'; orbit: number; boost: boolean}
  | {kind: 'beacon'; text: string}
/** 仅修改指定的字段和格子。传入 itemId 0 取消对应格子的筛选，优先口和整线手动层数用 null 清除。 */
export type DevicePatch = {
  [K in DeviceSettings['kind']]: {kind: K} & Partial<Omit<Extract<DeviceSettings, {kind: K}>, 'kind'>>
}[DeviceSettings['kind']]
export interface EntityInfo extends EntitySummary {
  device?: DeviceSettings
  tilt: number
  filter: number
  params: readonly number[]
  plan?: Planning
  input?: Link
  output?: Link
  parent?: number
  display: DisplayOptions
  capacity: Capacity
}
export interface EntityPatch
  extends Partial<
    Pick<
      Planning,
      | 'active'
      | 'alarm'
      | 'acceleration'
      | 'spray'
      | 'utilization'
      | 'target'
      | 'fuel'
      | 'boost'
      | 'battery'
      | 'fieldRate'
      | 'veins'
      | 'flow'
      | 'cargo'
      | 'note'
    >
  > {
  recipe?: number
  miningSpeed?: number
  /** 规划发电或接收功率，单位 W，null 恢复图鉴功率。 */
  power?: number | null
  /** 按目标主产物的每分钟产量反算负荷，与 target 一起传入。 */
  matchTarget?: boolean
  research?: boolean
  filter?: number
  device?: DevicePatch
}
export interface StationInfo {
  id: number
  item: number
  chargePower: number
  includeOrbitCollector: boolean
  pilerCount: number
  pilerLevel: number
  effectiveStack: number
  storageBonus: number
  capacity: number
  storage: ({itemId: number; max: number; local: StorageLogic; remote: StorageLogic; keep: boolean} | null)[]
  ports: {slot: number; belt?: number; dir: '输入' | '输出' | '空闲'; filter: number}[]
  reading: StationReading | null
}
export interface GridInfo extends Site {
  longitude: number
  latitude: number
  cells: number
  coords: string
}
export interface PortRef {
  id: number
  slot: number
}
export type Coordinate = {x: number; y: number; h?: number}
export type RouteEnd = Coordinate | PortRef | {belt: number}
export interface BuildResult {
  valid: boolean
  error: string
  committed: boolean
  revision: number
  created: number[]
  updated: number[]
  removed: number[]
  preview: (Site & {item: number; yaw: number; invalid: boolean})[]
}
export interface ProductionInfo {
  balance: MaterialRate[]
  draw: number
  supply: number
  idle: number
  research: number
  producers: number
  researchers: number
  unset: number
}

export interface BuilderEvents {
  change: ProjectInfo & {
    label: string
    undo: boolean
    displayOnly: boolean
    /** 新增时 from 为 0，删除时 to 为 0。关联端点也包含在内。换图或超过 256 个对象时为 null。 */
    affected: {id: number; from: number; to: number}[] | null
  }
  selection: number[]
  camera: CameraState
  tool: ToolInfo
  panel: PanelInfo
  settings: Settings
  sync: SyncInfo
  resize: {width: number; height: number}
  telemetry: {id: number; reading: StationReading | null}
}
export type BuilderEvent = keyof BuilderEvents
export interface CallOptions {
  /** 使用 editor.state 或 change 返回的 revision，在实际执行时检查。 */
  ifRevision?: number
}
type Empty = Record<string, never>
type ById = {id: number}
type Multiple = {ids: number[]}
type Preview = {preview?: boolean}
type BeltOptions = {item: 2001 | 2002 | 2003; path?: 0 | 1 | 2; late?: boolean; tilt?: number}
type PlacementOptions = {item: number; yaw?: number; variant?: number; spacing?: number}
type CatalogItem = {id: number; name: string}
type ToolInput =
  | {mode: 'select' | 'box' | 'remove' | 'upgrade'}
  | (PlacementOptions & {mode: 'build'; level?: number; path?: 0 | 1 | 2; tilt?: number; late?: boolean})

/** 每个元组第一项为输入对象，第二项为 Promise 的结果。 */
export interface BuilderCommands {
  'editor.state': [Empty, EditorInfo]
  'project.new': [{example?: Example}, ProjectInfo]
  'project.open': [{data: string | Blob}, ProjectInfo]
  'project.validate': [{data: string | Blob}, {name: string; description: string; count: number; game: boolean}]
  'project.set': [{name?: string; description?: string; cover?: {icons: number[]; layout?: number} | null}, ProjectInfo]
  'project.export': [Empty, string]
  'project.file': [Empty, Blob]
  'project.save': [Empty, ProjectInfo]
  'blueprint.export': [{selection?: boolean}, string]
  'history.undo': [Empty, ProjectInfo]
  'history.redo': [Empty, ProjectInfo]
  'catalog.buildings': [Empty, (CatalogItem & {model: number; group: string})[]]
  'catalog.items': [Empty, CatalogItem[]]
  'catalog.recipes': [{item?: number}, Recipe[]]
  'entity.list': [
    {offset?: number; limit?: number; item?: number; selection?: boolean},
    {total: number; rows: EntitySummary[]},
  ]
  'entity.get': [ById, EntityInfo]
  'entity.ports': [
    ById,
    (Site & {slot: number; kind: 'belt' | 'sorter'; direction: number; occupied: boolean; exit?: Site})[],
  ]
  'entity.place': [
    PlacementOptions & Preview & {at: Coordinate; start?: Coordinate; attachTo?: number; free?: boolean},
    BuildResult,
  ]
  'entity.configure': [ById & {patch: EntityPatch}, EntityInfo]
  'entity.display': [Multiple & {patch: Partial<DisplayOptions>}, ProjectInfo]
  'entity.copySettings': [Multiple & {from: number}, ProjectInfo]
  'entity.upgrade': [Multiple & Preview & {step: 1 | -1}, BuildResult]
  'entity.reverse': [ById & Preview, BuildResult]
  'entity.delete': [Multiple & Preview, BuildResult]
  'belt.build': [BeltOptions & Preview & {from: RouteEnd; to: RouteEnd}, BuildResult]
  'sorter.connect': [
    Preview & {item: 2011 | 2012 | 2013 | 2014; from: PortRef; to: PortRef; filter?: number},
    BuildResult,
  ]
  'station.get': [ById, StationInfo]
  'station.update': [ById & {patch: StationPatch}, StationInfo]
  'station.telemetry': [ById & {reading: StationReading | null}, StationInfo]
  'selection.get': [Empty, number[]]
  'selection.set': [Multiple & {inspect?: boolean}, number[]]
  'tool.get': [Empty, ToolInfo]
  'tool.set': [ToolInput, ToolInfo]
  'view.get': [Empty, CameraState]
  'view.set': [{camera: Partial<CameraState>; instant?: boolean}, CameraState]
  'view.focus': [{ids?: number[]; instant?: boolean}, CameraState]
  'view.globe': [{instant?: boolean}, CameraState]
  'view.settle': [{timeout?: number}, CameraState]
  'view.capture': [Empty, Blob]
  'grid.snap': [Coordinate, GridInfo]
  'grid.fromDegrees': [{longitude: number; latitude: number; h?: number; snap?: boolean}, GridInfo]
  'grid.pick': [{x: number; y: number; h?: number; snap?: boolean}, GridInfo | null]
  'grid.project': [Coordinate, {x: number; y: number; visible: boolean}]
  'stats.production': [Empty, ProductionInfo]
  'stats.inspect': [{limit?: number}, Diagnostic[]]
  'settings.get': [Empty, Settings]
  'settings.set': [Partial<Settings>, Settings]
  'ui.open': [
    (
      | {panel: Exclude<PanelName, 'entity' | 'file' | 'stats'>}
      | {panel: 'entity'; id: number; stationTab?: 'settings' | 'ports'; inventory?: boolean}
      | {panel: 'file'; tab?: 'open' | 'cover' | 'local' | 'import' | 'export'}
      | {panel: 'stats'; tab?: 'all' | 'io' | 'items' | 'power' | 'audit'}
    ),
    PanelInfo,
  ]
  'sync.status': [Empty, SyncInfo]
  'sync.flush': [Empty, SyncInfo]
}
export type BuilderCommand = keyof BuilderCommands
export type BuilderArgs<K extends BuilderCommand> = {} extends BuilderCommands[K][0]
  ? [params?: BuilderCommands[K][0], options?: CallOptions]
  : [params: BuilderCommands[K][0], options?: CallOptions]
export type BuilderErrorCode =
  | 'INVALID'
  | 'UNKNOWN'
  | 'CONFLICT'
  | 'BUSY'
  | 'INACTIVE'
  | 'DISPOSED'
  | 'INIT'
  | 'TIMEOUT'
  | 'CLOSED'
export interface BuilderError extends Error {
  code: BuilderErrorCode
}
export interface BuilderAPI {
  readonly version: 1
  readonly commands: readonly BuilderCommand[]
  readonly events: readonly BuilderEvent[]
  readonly ready: Promise<void>
  call<K extends BuilderCommand>(command: K, ...args: BuilderArgs<K>): Promise<BuilderCommands[K][1]>
  on<K extends BuilderEvent>(event: K, listener: (data: BuilderEvents[K]) => void): () => void
}
export interface BuilderClient extends BuilderAPI {
  close(): void
}
declare global {
  interface Window {
    DysonBlueprintBuilder?: BuilderAPI
  }
}

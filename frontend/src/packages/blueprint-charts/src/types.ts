import type {BuildingKind} from '../../algorithm-viz/src/catalog'

/** Area 内的局部格坐标，Y 向北，Z 为建筑或带节点所在高度。 */
export interface GridPoint { readonly x: number; readonly y: number; readonly z: number }
export interface GridRect { readonly x: number; readonly y: number; readonly width: number; readonly height: number }
export interface ChartSegment {
  readonly entityIndex: number
  readonly itemId: number
  readonly inputIndex: number
  readonly outputIndex: number
  readonly from: GridPoint
  readonly to: GridPoint
  readonly highlighted: boolean
  readonly yaw: readonly [number, number]
}
export interface ChartBuilding {
  readonly index: number
  readonly itemId: number
  readonly name: string
  readonly modelIndex: number
  readonly recipeId: number
  readonly position: GridPoint
  readonly yaw: number
  /** 当地经向和纬向的格长不同时，将模型的东西投影换算为 Area 局部格。 */
  readonly eastScale: number
  readonly kind: BuildingKind
  readonly modelKey: string | null
  readonly stationNumber?: number
  readonly manufacturing: boolean
  readonly highlighted: boolean
  /** 水平建造盒，逐个凸多边形按 [x0,y0,x1,y1,…] 排列。 */
  readonly polygons: readonly (readonly number[])[]
}
/** 同一物品类型在选区中的实体数、投影格面积和功率。功率统一用瓦；缺少原型的数据单独计数。 */
export interface BuildingInventoryRow {
  readonly itemId: number
  readonly name: string
  count: number
  footprintGrid2: number
  missingFootprints: number
  generationWatts: number
  demandWatts: number
  missingPower: number
  chargeWatts: number
  dischargeWatts: number
  selfPoweredWatts: number
}
export interface BuildingInventory {
  readonly rows: readonly BuildingInventoryRow[]
  /** 区内跨类型去重，多 Area 分别测量后相加。 */
  readonly footprintGrid2: number
}
/** 单区按已配置生产设施统计的理论毛输入/毛输出速率（件/分，未喷涂基础满载）与物流站边界配置。 */
export interface AreaProductionData {
  readonly grossInputs: Readonly<Record<number, number>>
  readonly grossOutputs: Readonly<Record<number, number>>
  readonly stationDemands: readonly number[]
  readonly stationSupplies: readonly number[]
  readonly configuredMachines: number
  readonly unratedMachines: number
}
/** 汇总后的单种物料净输入或净输出条目。 */
export interface ProductionFlowRow {
  readonly itemId: number
  readonly name: string
  /** 净流量绝对值（件/分）。 */
  readonly ratePerMinute: number
  /** 毛输入与毛输出（件/分），用于区分纯外部原料、主产物与整数机台差额。 */
  readonly grossInput: number
  readonly grossOutput: number
  /** primary: 主产物；boundary: 纯外部原料/纯最终产出/物流塔明确配置项；residual: 机台取整造成的中间品微差。 */
  readonly tier: 'primary' | 'boundary' | 'residual'
  readonly stationLinked: boolean
}
/** 所选 Area 合并后的理论产能平衡结果。 */
export interface ProductionBalance {
  readonly inputs: readonly ProductionFlowRow[]
  readonly outputs: readonly ProductionFlowRow[]
  readonly totalInputRate: number
  readonly totalOutputRate: number
  readonly configuredMachines: number
  readonly unratedMachines: number
}
export interface FloorplanArea {
  readonly index: number
  readonly width: number
  readonly height: number
  /** 含越出编码矩形的可见建筑和连接端点。 */
  readonly bounds: GridRect
  readonly buildings: readonly ChartBuilding[]
  readonly belts: readonly ChartSegment[]
  readonly sorters: readonly ChartSegment[]
  readonly isolatedBelts: readonly {entityIndex: number; position: GridPoint; itemId: number; yaw: number; highlighted: boolean}[]
  readonly transfers: readonly {position: GridPoint; otherArea: number; highlighted: boolean}[]
  readonly emptyRects: readonly GridRect[]
  readonly occupancyCellSize: number
  readonly occupiedGridArea: number
  readonly footprintScale: 'latitude' | 'nominal'
  /** 旧版本持久化的场景可能没有此字段。 */
  readonly inventory?: BuildingInventory
  /** 单区理论产能基础数据，供多区合并或单区净流分析复用。 */
  readonly production?: AreaProductionData
}
export interface FloorplanScene {
  readonly title: string
  readonly gameVersion: string
  readonly checksum: string
  readonly primaryAreaIndex: number
  readonly occupancy: 'production' | 'facilities'
  readonly areas: readonly FloorplanArea[]
  readonly stats: {
    readonly entities: number; readonly machines: number; readonly stations: number
    readonly belts: number; readonly sorters: number; readonly crossAreaBelts: number
    readonly itemCounts: Readonly<Record<number, number>>
    readonly recipeCounts: Readonly<Record<number, number>>
  }
  readonly product: {readonly id: number; readonly name: string; readonly baseProductionPerMinute: number | null} | null
  /** 当前原版建造盒目录中没有匹配项的模型。 */
  readonly unknownModels: readonly number[]
}
export interface AnalysisOptions {
  /** 默认在蓝图图标中寻找确实由已配置机器生产的物品。传 null 关闭高亮。 */
  readonly itemId?: number | null
  /** 各 Area 的局部 y=0 对应的纬度（度）。未提供时，识别盒子单区蓝图的建议位置，否则按标称格距估算足迹。 */
  readonly areaLatitudes?: Readonly<Record<number, number>>
  /** production 复现布局图的生产设备与塔口径；facilities 将仓储、供电、战斗等全部固定建筑计入空框分析。 */
  readonly occupancy?: FloorplanScene['occupancy']
  readonly signal?: AbortSignal
}
export type FloorplanLayer = 'grid' | 'emptyRects' | 'belts' | 'sorters' | 'buildings' | 'footprints' | 'stations' | 'product' | 'directions'
export type FloorplanTheme = 'light' | 'dark'
export interface FloorplanOverlay {
  /** 每个可见 Area 绘制一次。画布已裁剪至地图，使用 CSS 像素，project 将局部格坐标转成画布坐标。 */
  draw(ctx: CanvasRenderingContext2D, area: FloorplanArea, scene: FloorplanScene,
       project: (x: number, y: number) => {x: number; y: number}, pixelsPerGrid: number): void
}
export interface RenderOptions {
  readonly title?: string
  /** 图表日夜配色主题；默认沿用日间工程制图风格。 */
  readonly theme?: FloorplanTheme
  /** 在图的右侧绘制当前所选 Area 的建筑清单，与布局图一起导出。 */
  readonly buildingList?: boolean
  readonly width?: number
  readonly height?: number
  /** 指定单区；默认分区绘制完整蓝图。 */
  readonly areaIndex?: number
  readonly layers?: Partial<Record<FloorplanLayer, boolean>>
  readonly overlays?: readonly FloorplanOverlay[]
  /** 在建筑原点及其实际 yaw 坐标系中绘制图标（像素单位，北向上）。返回 true 使用该图标。 */
  readonly drawBuilding?: (ctx: CanvasRenderingContext2D, building: ChartBuilding, pixelsPerGrid: number) => boolean
}

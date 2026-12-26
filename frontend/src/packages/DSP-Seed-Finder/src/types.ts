// 文件职责：定义地图种子查找器的输入、规则、投影结果、引擎控制器与搜索快照类型。
// 使用：本地算法包、Worker 协议、前端仓库与页面组件均以这里的类型作为公开契约。
// 边界：只声明数据形状与稳定枚举，不包含业务计算、Worker 调用或 Vue 响应式状态。

// =============== 游戏枚举 ===============
// 说明：仅收录固定版本预构建引擎实际输出或接受的枚举值；界面展示标签由页面目录提供。
export const STAR_TYPES = ['MainSeqStar', 'GiantStar', 'WhiteDwarf', 'NeutronStar', 'BlackHole'] as const
export type StarType = typeof STAR_TYPES[number]

export const SPECTR_TYPES = ['M', 'K', 'G', 'F', 'A', 'B', 'O', 'X'] as const
export type SpectrType = typeof SPECTR_TYPES[number]

export const VEIN_TYPES = [
  'None', 'Iron', 'Copper', 'Silicium', 'Titanium', 'Stone', 'Coal', 'Oil',
  'Fireice', 'Diamond', 'Fractal', 'Crysrub', 'Grat', 'Bamboo', 'Mag',
] as const
export type VeinType = typeof VEIN_TYPES[number]

export const PLANET_TYPES = ['Vocano', 'Desert', 'Gas', 'Ocean', 'Ice', 'None'] as const
export type PlanetType = typeof PLANET_TYPES[number]

export const GAS_TYPES = {Fireice: 1011, Hydrogen: 1120, Deuterium: 1121} as const
export type GasItemId = typeof GAS_TYPES[keyof typeof GAS_TYPES]

export const OCEAN_TYPES = {None: 0, Ice: -2, Lava: -1, Water: 1000, Sulfur: 1116} as const
export type OceanItemId = typeof OCEAN_TYPES[keyof typeof OCEAN_TYPES]

// =============== 查询参数与区间 ===============
// 说明：种子与四项生成参数须显式传递；星系查看的资源详情使用估算口径。
export interface SeedParams {
  readonly starCount: number
  readonly resourceMultiplier: number
  readonly hiveInitialColonize: number
  readonly hiveMaxDensity: number
}

export interface SeedQueryInput extends SeedParams {
  readonly seed: number
}

/** 含首尾的种子区间，对外输入与展示使用；调度器内部转换为左闭右开区间。 */
export interface SeedRange {
  readonly start: number
  readonly end: number
}

export const MAX_RULE_LEAVES = 16
export const MAX_RULE_DEPTH = 3

export const DEFAULT_SEED_PARAMS: SeedParams = {
  starCount: 64,
  resourceMultiplier: 1,
  hiveInitialColonize: 1,
  hiveMaxDensity: 1,
}

export const DEFAULT_BATCH_SIZE = 32
export const MAX_BATCH_SIZE = 256
export const MAX_SEED_VALUE = 99_999_999
export const MAX_RANGE_LENGTH = MAX_SEED_VALUE + 1
export const MAX_RETAINED_HITS = 1_000

// =============== 规则草稿与引擎规则 ===============
// 说明：草稿中的阈值保持界面展示单位（原油为每秒产量），转换函数只在提交前转换一次。
export type ScalarComparison = 'Eq' | 'Neq' | 'Lt' | 'Lte' | 'Gt' | 'Gte'
export type RangeComparison = 'Between' | 'NotBetween'
export type ConditionComparison = ScalarComparison | RangeComparison

export type ConditionDraft =
  | {readonly type: ScalarComparison; value: number}
  | {readonly type: RangeComparison; min: number; max: number}

export type RuleCombineMode = 'And' | 'Or'

export type RuleDraftLeaf =
  | {readonly kind: 'Unselected'}
  | {readonly kind: 'StarType'; starTypes: readonly StarType[]}
  | {readonly kind: 'Spectr'; spectrs: readonly SpectrType[]}
  | {readonly kind: 'Luminosity'; condition: ConditionDraft}
  | {readonly kind: 'DysonRadius'; condition: ConditionDraft}
  | {readonly kind: 'AverageVeinAmount'; vein: VeinType; condition: ConditionDraft}
  | {readonly kind: 'VeinAmount'; vein: VeinType; condition: ConditionDraft}
  | {readonly kind: 'PlanetCount'; excludeGiant: boolean; condition: ConditionDraft}
  | {readonly kind: 'SatelliteCount'; condition: ConditionDraft}
  | {readonly kind: 'TidalLockCount'; condition: ConditionDraft}
  | {readonly kind: 'PlanetInDysonCount'; includeGiant: boolean; condition: ConditionDraft}
  | {readonly kind: 'GasCount'; iceMode: 'all' | 'ice' | 'nonIce'; condition: ConditionDraft}
  | {readonly kind: 'GasRate'; gasType: GasItemId; condition: ConditionDraft}
  | {readonly kind: 'OceanType'; oceanType: OceanItemId}
  | {readonly kind: 'ThemeId'; themeIds: readonly number[]; negate?: boolean}
  | {readonly kind: 'Birth'}
  | {readonly kind: 'BirthDistance'; condition: ConditionDraft}
  | {readonly kind: 'XDistance'; condition: ConditionDraft; all: boolean}
  | {readonly kind: 'SpectrDistance'; spectr: SpectrType; countCondition: ConditionDraft; distanceCondition: ConditionDraft}
  | {readonly kind: 'HiveCount'; initial: boolean; condition: ConditionDraft}

export type RuleDraftLeafKind = Exclude<RuleDraftLeaf['kind'], 'Unselected'>

export interface RuleDraftGroup {
  combine: RuleCombineMode
  conditions: RuleDraftNode[]
}

export type RuleDraftNode = RuleDraftLeaf | RuleDraftGroup

export type RuleDraft = RuleDraftGroup

export type EngineCondition =
  | {readonly type: ScalarComparison; readonly value: number}
  | {readonly type: RangeComparison; readonly value: readonly [number, number]}

export type EngineRule =
  | {readonly type: 'And'; readonly rules: readonly EngineRule[]}
  | {readonly type: 'Or'; readonly rules: readonly EngineRule[]}
  | {readonly type: 'StarType'; readonly starType: readonly StarType[]}
  | {readonly type: 'Spectr'; readonly spectr: readonly SpectrType[]}
  | {readonly type: 'Luminosity'; readonly condition: EngineCondition}
  | {readonly type: 'DysonRadius'; readonly condition: EngineCondition}
  | {readonly type: 'AverageVeinAmount'; readonly vein: Exclude<VeinType, 'None'>; readonly condition: EngineCondition}
  | {readonly type: 'VeinAmount'; readonly vein: Exclude<VeinType, 'None'>; readonly useActual: boolean; readonly condition: EngineCondition}
  | {readonly type: 'PlanetCount'; readonly excludeGiant: boolean; readonly condition: EngineCondition}
  | {readonly type: 'SatelliteCount'; readonly condition: EngineCondition}
  | {readonly type: 'TidalLockCount'; readonly condition: EngineCondition}
  | {readonly type: 'PlanetInDysonCount'; readonly includeGiant: boolean; readonly condition: EngineCondition}
  | {readonly type: 'GasCount'; readonly ice?: boolean; readonly condition: EngineCondition}
  | {readonly type: 'GasRate'; readonly gasType: GasItemId; readonly condition: EngineCondition}
  | {readonly type: 'OceanType'; readonly oceanType: OceanItemId}
  | {readonly type: 'ThemeId'; readonly themeIds: readonly number[]; readonly negate?: boolean}
  | {readonly type: 'Birth'}
  | {readonly type: 'BirthDistance'; readonly condition: EngineCondition}
  | {readonly type: 'XDistance'; readonly condition: EngineCondition; readonly all: boolean}
  | {readonly type: 'SpectrDistance'; readonly spectr: SpectrType; readonly countCondition: EngineCondition; readonly distanceCondition: EngineCondition}
  | {readonly type: 'HiveCount'; readonly initial: boolean; readonly condition: EngineCondition}

// =============== 星系投影结果 ===============
// 说明：Worker 将引擎原始输出校验并转换为有界投影，主线程只接收该结构，不直接接触原始 WASM 对象。
export interface ThemeView {
  readonly id: number
  readonly name: string
  readonly wind: number
  readonly waterItemId: number
}

export interface VeinView {
  readonly veinType: VeinType
  readonly minGroup: number
  readonly maxGroup: number
  readonly minPatch: number
  readonly maxPatch: number
  readonly minAmount: number
  readonly maxAmount: number
  readonly minTotal: number
  readonly maxTotal: number
  readonly avgTotal: number
}

export interface GasView {
  readonly gasType: number
  readonly rate: number
}

export interface PlanetView {
  readonly index: number
  readonly orbitAround: number | null
  readonly orbitIndex: number
  readonly orbitRadius: number
  readonly orbitInclination: number
  readonly orbitLongitude: number
  readonly orbitalPeriod: number
  readonly orbitPhase: number
  readonly obliquity: number
  readonly rotationPeriod: number
  readonly rotationPhase: number
  readonly type: PlanetType
  readonly luminosity: number
  readonly theme: ThemeView
  readonly veins: readonly VeinView[]
  readonly gases: readonly GasView[]
}

export interface VeinSummary {
  readonly veinType: Exclude<VeinType, 'None'>
  readonly min: number
  readonly avg: number
  readonly max: number
}

export interface StarView {
  readonly index: number
  readonly position: readonly [number, number, number]
  readonly name: string
  readonly mass: number
  readonly lifetime: number
  readonly age: number
  readonly temperature: number
  readonly type: StarType
  readonly spectr: SpectrType
  readonly luminosity: number
  readonly radius: number
  readonly dysonRadius: number
  readonly planets: readonly PlanetView[]
  readonly resources: readonly VeinSummary[]
}

export interface GalaxyView {
  readonly seed: number
  readonly params: SeedParams
  readonly engineVersion: string
  readonly ruleVersion: number
  readonly resourceMode: 'estimate'
  readonly stars: readonly StarView[]
  readonly totals: readonly VeinSummary[]
}

export interface StarFilterResult {
  readonly seed: number
  readonly params: SeedParams
  readonly rule: EngineRule
  readonly indexes: readonly number[]
  readonly engineVersion: string
  readonly ruleVersion: number
}

// =============== 批量搜索快照 ===============
// 说明：命中按匹配种子去重，并保留该种子内命中的恒星零基索引；快照为不可变普通对象。
export interface SearchHit {
  readonly seed: number
  readonly indexes: readonly number[]
}

export type SearchStatus = 'running' | 'pausing' | 'paused' | 'completed' | 'cancelled' | 'failed'

export interface SearchSnapshot {
  readonly taskId: number
  readonly range: SeedRange
  readonly params: SeedParams
  readonly rule: EngineRule
  readonly batchSize: number
  readonly engineVersion: string
  readonly ruleVersion: number
  readonly status: SearchStatus
  readonly nextSeed: number
  readonly queried: number
  readonly total: number
  readonly hitCount: number
  readonly hits: readonly SearchHit[]
  readonly truncated: boolean
  readonly error?: SeedFinderErrorInfo
  readonly startedAt: number
  readonly finishedAt?: number
}

export interface EngineInfo {
  readonly engineVersion: string
  readonly protocolVersion: number
  readonly ruleVersion: number
}

export interface SeedFinderErrorInfo {
  readonly code: string
  readonly message: string
  readonly stage?: string
}

export type SearchListener = (snapshot: SearchSnapshot) => void

/** 区间搜索控制器接口：只在合法状态间转换，取消与故障使用不同终态。 */
export interface RangeSearchTask {
  readonly id: number
  readonly done: Promise<SearchSnapshot>
  snapshot(): SearchSnapshot
  subscribe(listener: SearchListener): () => void
  pause(): void
  resume(): void
  cancel(): void
  dispose(): void
}

export interface RangeSearchOptions {
  readonly batchSize?: number
}

/** 应用侧唯一计算入口；每个实例惰性维护一个串行 Worker。 */
export interface SeedEngine {
  ready(): Promise<EngineInfo>
  generate(input: SeedQueryInput): Promise<GalaxyView>
  searchStar(input: SeedQueryInput, rule: EngineRule): Promise<StarFilterResult>
  findRange(range: SeedRange, params: SeedParams, rule: EngineRule, options?: RangeSearchOptions): RangeSearchTask
  dispose(): void
}

export interface SeedEngineOptions {
  readonly initTimeoutMs?: number
  readonly queryTimeoutMs?: number
  readonly batchTimeoutMs?: number
  readonly endCleanupTimeoutMs?: number
}

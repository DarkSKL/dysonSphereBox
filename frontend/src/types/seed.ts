// 文件职责：定义观测台和原生种子服务间的 JSON 契约。
// 使用：页面保留输入草稿与显示快照。边界：引擎和扫描状态由 Go 维护。

// =============== 游戏枚举 ===============
// 说明：仅收录原生引擎实际输出或接受的枚举值；界面展示标签由页面目录提供。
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
// 说明：种子与四项生成参数须显式传递。
export interface SeedParams {
  readonly starCount: number
  readonly resourceMultiplier: number
  readonly hiveInitialColonize: number
  readonly hiveMaxDensity: number
}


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
// 说明：精确投影同时携带估算区间供即时对照。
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
  readonly actualVeins?: readonly ActualVeinView[]
  readonly singularity: number
  readonly singularities: readonly PlanetSingularity[]
  readonly landPercent?: number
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
  readonly color: number
  readonly initialHiveCount: number
  readonly maxHiveCount: number
  readonly planets: readonly PlanetView[]
  readonly actualResources?: readonly ActualVeinView[]
  readonly resources: readonly VeinSummary[]
}

export interface GalaxyView {
  readonly seed: number
  readonly params: SeedParams
  readonly engineVersion: string
  readonly ruleVersion: number
  readonly resourceMode: ResourceMode
  readonly wasmCompatible: boolean
  readonly actualTotals?: readonly ActualVeinView[]
  readonly stars: readonly StarView[]
  readonly totals: readonly VeinSummary[]
}


// =============== 枚举选项与精确投影 ===============
export const SCALAR_COMPARISONS = ['Eq', 'Neq', 'Lt', 'Lte', 'Gt', 'Gte'] as const
export const RANGE_COMPARISONS = ['Between', 'NotBetween'] as const
export const RULE_DRAFT_LEAF_KINDS: readonly Exclude<RuleDraftLeaf['kind'], 'Unselected'>[] = [
  'StarType', 'Spectr', 'Luminosity', 'DysonRadius', 'AverageVeinAmount', 'VeinAmount',
  'PlanetCount', 'SatelliteCount', 'TidalLockCount', 'PlanetInDysonCount',
  'GasCount', 'GasRate', 'OceanType', 'ThemeId', 'Birth', 'BirthDistance', 'XDistance', 'SpectrDistance', 'HiveCount',
]

export const RESOURCE_VEINS = VEIN_TYPES.filter((value): value is Exclude<VeinType,'None'> => value !== 'None')
export const THEME_IDS = Array.from({length: 25}, (_, index) => index + 1)
export type ResourceMode = 'actual' | 'estimate'
export type PlanetSingularity = 'TidalLocked' | 'TidalLocked2' | 'TidalLocked4' | 'LaySide' | 'ClockwiseRotate' | 'MultipleSatellites'
export interface ActualVeinView {
  readonly veinType: Exclude<VeinType, 'None'>
  readonly amount: number
  readonly groupCount: number
  readonly patchCount: number
  readonly oilRate?: number
}

export interface SeedMeta {
  engineVersion: string
  ruleVersion: number
  protocolVersion: number
  defaultConcurrency: number
  maxConcurrency: number
  defaultParams: SeedParams
  starCounts: number[]
  resourceMultipliers: number[]
  hiveInitialColonies: number[]
  hiveMaxDensities: number[]
  pageSize: number
  maxSeed: number
  maxSeedListLength: number
  maxRuleDepth: number
  maxRuleLeaves: number
  maxRuleNodes: number
  maxSearchGroups: number
}

// =============== 扫描草稿、档案与进度 ===============
export type Mode = 'star' | 'galaxy'
export interface SearchGroup {
  draft: RuleDraft
  compare: 'Gte' | 'Eq' | 'Lte'
  count: number
}
export interface SearchPlan {
  mode: Mode
  start: number
  end: number
  hasSeedList: boolean
  seedCount: number
  conditionGroups: SearchGroup[][]
  params: SeedParams
}
export interface ProfileDTO {
  id: string
  name: string
  mode: Mode
  plan: SearchPlan
  engineVersion: string
  ruleVersion: number
  concurrency: number
  nextPosition: number
  totalCount: number
  totalHits: number
  status: string
  cancelled: boolean
  lastError: string
  updatedAtMs: number
}
export interface SaveProfileRequest {
  profileId?: string
  name: string
  concurrency: number
  plan: SearchPlan
  seedListToken?: string
  sourceProfileId?: string
}
export interface StartSearchRequest extends Omit<SaveProfileRequest, 'plan'> {
  resume: boolean
  plan?: SearchPlan
}
export interface SearchProgressEvent {
  profileId: string
  mode: Mode | ''
  status: string
  nextPosition: number
  total: number
  totalHits: number
  scanRate: number
  rateHistory: number[] | null
  etaSeconds: number | null
  error: string
  done: boolean
}
export interface SearchHit {position: number; seed: number; indexes: number[]}
export interface HitPage {profileId: string; page: number; pageSize: number; totalHits: number; items: SearchHit[]}
export interface RuleImport {mode: Mode; conditionGroups: SearchGroup[][]; canceled: boolean}
export interface SeedListImport {token: string; count: number; start: number; end: number; canceled: boolean}
export interface ExportFile {path: string; count: number; canceled: boolean}
export interface StarLand {starIndex: number; landPercents: number[]}
export interface StarFilterResult {seed: number; params: SeedParams; indexes: number[]; engineVersion: string; ruleVersion: number}
export interface LegacyImport {
  profile: Record<string, unknown>
  seedOffset: number
  seedCount: number
  seeds?: number[]
  offset: number
  hits: SearchHit[]
  final: boolean
}

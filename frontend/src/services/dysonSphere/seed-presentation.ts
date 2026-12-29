// 文件职责：集中维护种子查找器页面使用的中文标签、下拉选项、规则草稿默认值、规则描述和数值展示格式。
// 使用：页面、规则编辑器、星系列表与资源摘要仅通过本模块把领域值映射为中文展示，不改变计算口径。
// 边界：只展示原生服务返回的字段，不持有页面状态。

import {
  GAS_TYPES,
  OCEAN_TYPES,
  RESOURCE_VEINS,
  RULE_DRAFT_LEAF_KINDS,
  SCALAR_COMPARISONS,
  RANGE_COMPARISONS,
  SPECTR_TYPES,
  STAR_TYPES,
  THEME_IDS,
  type ConditionComparison,
  type ConditionDraft,
  type EngineCondition,
  type EngineRule,
  type GasItemId,
  type OceanItemId,
  type PlanetView,
  type PlanetSingularity,
  type RuleDraft,
  type RuleDraftGroup,
  type RuleDraftLeaf,
  type RuleDraftLeafKind,
  type RuleDraftNode,
  type SearchGroup,
  type SeedParams,
  type SpectrType,
  type StarType,
  type StarView,
  type ThemeView,
  type VeinType,
} from '../../types/seed'

// =============== 枚举与选项标签 ===============
// 说明：选项顺序沿用包内白名单顺序，界面不自行扩展不受支持的枚举或规则。
export const starTypeLabels: Readonly<Record<StarType, string>> = {
  MainSeqStar: '主序星',
  GiantStar: '巨星',
  WhiteDwarf: '白矮星',
  NeutronStar: '中子星',
  BlackHole: '黑洞',
}

export const spectrLabels: Readonly<Record<SpectrType, string>> = {
  M: 'M', K: 'K', G: 'G', F: 'F', A: 'A', B: 'B', O: 'O', X: 'X（特殊）',
}

/** 根据恒星类型和光谱展示具体名称，规则筛选仍使用引擎的原始恒星类型。 */
export function describeStarType(type: StarType, spectr: SpectrType): string {
  switch (type) {
    case 'GiantStar':
      switch (spectr) {
        case 'M':
        case 'K':
          return '红巨星'
        case 'G':
        case 'F':
          return '黄巨星'
        case 'A':
          return '白巨星'
        default:
          return '蓝巨星'
      }
    case 'WhiteDwarf':
    case 'NeutronStar':
    case 'BlackHole':
      return starTypeLabels[type]
    default:
      return `${spectr}型恒星`
  }
}

export const veinLabels: Readonly<Record<VeinType, string>> = {
  None: '',
  Iron: '铁矿',
  Copper: '铜矿',
  Silicium: '硅石',
  Titanium: '钛石',
  Stone: '石矿',
  Coal: '煤矿',
  Oil: '原油',
  Fireice: '可燃冰',
  Diamond: '金伯利矿石',
  Fractal: '分形硅石',
  Crysrub: '有机晶体',
  Grat: '光栅石',
  Bamboo: '刺笋结晶',
  Mag: '单极磁石',
}

export const gasTypeLabels: Readonly<Record<GasItemId | 0, string>> = {
  0: '',
  [GAS_TYPES.Fireice]: '可燃冰',
  [GAS_TYPES.Hydrogen]: '氢',
  [GAS_TYPES.Deuterium]: '重氢',
}

// 同名主题仍按编号区分，保证规则可精确选择对应的引擎主题。
export const themeLabels: Readonly<Partial<Record<number, string>>> = {
  1: '地中海',
  2: '气态巨星',
  3: '气态巨星',
  4: '冰巨星',
  5: '冰巨星',
  6: '干旱荒漠',
  7: '灰烬冻土',
  8: '海洋丛林',
  9: '熔岩',
  10: '冰原冻土',
  11: '贫瘠荒漠',
  12: '戈壁',
  13: '火山灰',
  14: '红石',
  15: '草原',
  16: '水世界',
  17: '黑石盐滩',
  18: '樱林海',
  19: '飓风石林',
  20: '猩红冰湖',
  21: '气态巨星',
  22: '热带草原',
  23: '橙晶荒漠',
  24: '极寒冻土',
  25: '潘多拉沼泽',
}

function describeThemeId(id: number, fallback = '未知主题'): string {
  return `${themeLabels[id] ?? fallback}（主题 ${id}）`
}

export const oceanTypeLabels: Readonly<Record<OceanItemId, string>> = {
  [OCEAN_TYPES.None]: '无海洋',
  [OCEAN_TYPES.Ice]: '冰',
  [OCEAN_TYPES.Lava]: '熔岩',
  [OCEAN_TYPES.Water]: '水',
  [OCEAN_TYPES.Sulfur]: '硫酸',
}

export const ruleKindLabels: Readonly<Record<RuleDraftLeafKind, string>> = {
  StarType: '恒星类型',
  Spectr: '光谱类型',
  Luminosity: '恒星光度',
  DysonRadius: '戴森球半径',
  AverageVeinAmount: '恒星系估算矿量(速度快，不准确)',
  VeinAmount: '恒星系模拟矿量(速度慢，准确)',
  PlanetCount: '行星数量',
  SatelliteCount: '卫星数量',
  TidalLockCount: '潮汐锁定行星数',
  PlanetInDysonCount: '戴森球内行星数',
  GasCount: '气体行星数量',
  GasRate: '气体产量',
  OceanType: '海洋类型',
  ThemeId: '星球主题',
  Birth: '出生恒星',
  BirthDistance: '距出生恒星距离',
  XDistance: '距黑洞或中子星的距离',
  SpectrDistance: '周围恒星光谱与距离',
  HiveCount: '黑雾巢穴数量',
}

export const comparisonLabels: Readonly<Record<ConditionComparison, string>> = {
  Eq: '等于',
  Neq: '不等于',
  Lt: '小于',
  Lte: '小于等于',
  Gt: '大于',
  Gte: '大于等于',
  Between: '介于',
  NotBetween: '不介于',
}

export const gasCountModeLabels = {
  all: '全部气体行星',
  ice: '仅冰巨星',
  nonIce: '仅非冰巨星',
} as const

export const starTypeOptions = STAR_TYPES.map((value) => ({label: starTypeLabels[value], value}))
export const spectrOptions = SPECTR_TYPES.map((value) => ({label: spectrLabels[value], value}))
export const veinOptions = RESOURCE_VEINS.map((value) => ({label: veinLabels[value], value}))
export const gasTypeOptions = Object.values(GAS_TYPES).map((value) => ({label: gasTypeLabels[value], value}))
export const oceanTypeOptions = Object.values(OCEAN_TYPES).map((value) => ({label: oceanTypeLabels[value], value}))
export const themeOptions = THEME_IDS.map((value) => ({label: describeThemeId(value), value}))
export const ruleKindOptions = RULE_DRAFT_LEAF_KINDS.map((value) => ({label: ruleKindLabels[value], value}))
export const conditionTypeOptions = [...SCALAR_COMPARISONS, ...RANGE_COMPARISONS].map((value) => ({
  label: comparisonLabels[value],
  value,
}))
export const gasCountModeOptions = Object.entries(gasCountModeLabels).map(([value, label]) => ({label, value}))


// =============== 规则草稿默认值与更新辅助 ===============
// 说明：界面草稿保持展示单位；规则编译时再由原生引擎统一转换原油阈值。
export function createDefaultCondition(): ConditionDraft {
  return {type: 'Gte', value: 0}
}

export function createDefaultLeaf(kind: RuleDraftLeafKind): RuleDraftLeaf {
  switch (kind) {
    case 'StarType':
      return {kind: 'StarType', starTypes: [STAR_TYPES[0]]}
    case 'Spectr':
      return {kind: 'Spectr', spectrs: [SPECTR_TYPES[0]]}
    case 'Luminosity':
      return {kind: 'Luminosity', condition: createDefaultCondition()}
    case 'DysonRadius':
      return {kind: 'DysonRadius', condition: createDefaultCondition()}
    case 'AverageVeinAmount':
    case 'VeinAmount':
      return {kind, vein: 'Iron', condition: createDefaultCondition()}
    case 'PlanetCount':
      return {kind: 'PlanetCount', excludeGiant: false, condition: createDefaultCondition()}
    case 'SatelliteCount':
      return {kind: 'SatelliteCount', condition: createDefaultCondition()}
    case 'TidalLockCount':
      return {kind: 'TidalLockCount', condition: createDefaultCondition()}
    case 'PlanetInDysonCount':
      return {kind: 'PlanetInDysonCount', includeGiant: false, condition: createDefaultCondition()}
    case 'GasCount':
      return {kind: 'GasCount', iceMode: 'all', condition: createDefaultCondition()}
    case 'GasRate':
      return {kind: 'GasRate', gasType: GAS_TYPES.Fireice, condition: createDefaultCondition()}
    case 'OceanType':
      return {kind: 'OceanType', oceanType: OCEAN_TYPES.Water}
    case 'ThemeId':
      return {kind: 'ThemeId', themeIds: [THEME_IDS[0]]}
    case 'Birth':
      return {kind: 'Birth'}
    case 'BirthDistance':
      return {kind: 'BirthDistance', condition: createDefaultCondition()}
    case 'XDistance':
      return {kind: 'XDistance', all: true, condition: createDefaultCondition()}
    case 'SpectrDistance':
      return {kind, spectr: 'O', countCondition: {type: 'Gte', value: 1}, distanceCondition: {type: 'Lte', value: 4}}
    case 'HiveCount':
      return {kind, initial: true, condition: {type: 'Lte', value: 1}}
  }
}

export function createEmptyRuleDraft(): RuleDraft {
  return {combine: 'And', conditions: []}
}

export function isRuleDraftGroup(node: RuleDraftNode): node is RuleDraftGroup {
  return 'conditions' in node
}

export function countRuleLeaves(draft: RuleDraft): number {
  return draft.conditions.reduce((total, node) => total + (isRuleDraftGroup(node) ? countRuleLeaves(node) : 1), 0)
}

export type ConditionLeaf = Extract<RuleDraftLeaf, {condition: ConditionDraft}>

export function isConditionLeaf(leaf: RuleDraftLeaf): leaf is ConditionLeaf {
  return 'condition' in leaf
}

export function isRangeCondition(condition: ConditionDraft | null): condition is Extract<ConditionDraft, {min: number; max: number}> {
  return Boolean(condition && (condition.type === 'Between' || condition.type === 'NotBetween'))
}

export function isOilVeinLeaf(leaf: RuleDraftLeaf | null): boolean {
  return Boolean(leaf && (leaf.kind === 'AverageVeinAmount' || leaf.kind === 'VeinAmount') && leaf.vein === 'Oil')
}

// =============== 条件与规则描述 ===============
// 说明：描述只用于界面摘要；原油等展示单位在这里换算，不反向写回引擎规则。
const comparisonSymbols: Readonly<Record<Exclude<ConditionComparison, 'Between' | 'NotBetween'>, string>> = {
  Eq: '=', Neq: '≠', Lt: '<', Lte: '≤', Gt: '>', Gte: '≥',
}

const integerFormatter = new Intl.NumberFormat('zh-CN', {maximumFractionDigits: 0})
const decimalFormatter = new Intl.NumberFormat('zh-CN', {maximumFractionDigits: 4})
const oilFormatter = new Intl.NumberFormat('zh-CN', {maximumFractionDigits: 5})

/** 展示种子的固定八位编号。 */
export function formatSeed(value: number): string { return String(value).padStart(8, '0') }

export function formatInteger(value: number): string {
  return integerFormatter.format(value)
}

export function formatDecimal(value: number, digits = 2): string {
  return new Intl.NumberFormat('zh-CN', {maximumFractionDigits: digits}).format(value)
}

/** 原油内部值按 0.00004 换算为每秒产量，其余矿脉保持内部数量并显示千分位。 */
export function formatVeinValue(veinType: VeinType, value: number): string {
  if (veinType === 'Oil') return `${oilFormatter.format(value * 0.00004)}/s`
  return formatInteger(value)
}

export function formatVeinCompact(veinType: VeinType, value: number): string {
  if (veinType === 'Oil') return `${oilFormatter.format(value * 0.00004)}/s`
  if (Math.abs(value) >= 1e8) return `${formatDecimal(value / 1e8, 2)} 亿`
  if (Math.abs(value) >= 1e4) return `${formatDecimal(value / 1e4, 2)} 万`
  return formatDecimal(value, 1)
}

export function describeConditionDraft(condition: ConditionDraft, unit = ''): string {
  if (isRangeCondition(condition)) {
    return `${comparisonLabels[condition.type]} ${decimalFormatter.format(condition.min)}${unit} 和 ${decimalFormatter.format(condition.max)}${unit}`
  }
  return `${comparisonSymbols[condition.type]} ${decimalFormatter.format(condition.value)}${unit}`
}

function isRangeEngineCondition(condition: EngineCondition): condition is Extract<EngineCondition, {readonly value: readonly [number, number]}> {
  return condition.type === 'Between' || condition.type === 'NotBetween'
}

export function describeEngineCondition(condition: EngineCondition, oil = false): string {
  const scale = oil ? 0.00004 : 1
  const unit = oil ? '/s' : ''
  if (isRangeEngineCondition(condition)) {
    const [min, max] = condition.value
    return `${comparisonLabels[condition.type]} ${decimalFormatter.format(min * scale)}${unit} 和 ${decimalFormatter.format(max * scale)}${unit}`
  }
  return `${comparisonSymbols[condition.type]} ${decimalFormatter.format(condition.value * scale)}${unit}`
}

export function describeRuleLeaf(leaf: RuleDraftLeaf): string {
  switch (leaf.kind) {
    case 'Unselected':
      return '未选择条件'
    case 'StarType':
      return `恒星类型：${leaf.starTypes.map((item) => starTypeLabels[item]).join('、')}`
    case 'Spectr':
      return `光谱类型：${leaf.spectrs.map((item) => spectrLabels[item]).join('、')}`
    case 'Luminosity':
      return `恒星光度 ${describeConditionDraft(leaf.condition)}`
    case 'DysonRadius':
      return `戴森球半径 ${describeConditionDraft(leaf.condition)}`
    case 'AverageVeinAmount':
    case 'VeinAmount': {
      const unit = leaf.vein === 'Oil' ? '/s' : ''
      return `${ruleKindLabels[leaf.kind]}（${veinLabels[leaf.vein]}）${describeConditionDraft(leaf.condition, unit)}`
    }
    case 'PlanetCount':
      return `${leaf.excludeGiant ? '非气态行星' : '行星'}数量 ${describeConditionDraft(leaf.condition)}`
    case 'SatelliteCount':
      return `卫星数量 ${describeConditionDraft(leaf.condition)}`
    case 'TidalLockCount':
      return `潮汐锁定行星数 ${describeConditionDraft(leaf.condition)}`
    case 'PlanetInDysonCount':
      return `${leaf.includeGiant ? '含气态行星' : '不含气态行星'}的戴森球内行星数 ${describeConditionDraft(leaf.condition)}`
    case 'GasCount':
      return `${gasCountModeLabels[leaf.iceMode]}数量 ${describeConditionDraft(leaf.condition)}`
    case 'GasRate':
      return `${gasTypeLabels[leaf.gasType]}产量 ${describeConditionDraft(leaf.condition)}`
    case 'OceanType':
      return `海洋类型：${oceanTypeLabels[leaf.oceanType]}`
    case 'ThemeId':
      return `${leaf.negate ? '不存在' : '存在'}以下任一主题：${leaf.themeIds.map((id) => describeThemeId(id)).join('、')}`
    case 'Birth':
      return '需包含出生恒星'
    case 'BirthDistance':
      return `距出生恒星距离 ${describeConditionDraft(leaf.condition)}`
    case 'XDistance':
      return `距${leaf.all ? '所有' : '任一'}黑洞或中子星 ${describeConditionDraft(leaf.condition)}`
    case 'SpectrDistance':
      return `距离 ${describeConditionDraft(leaf.distanceCondition, ' 光年')}的 ${leaf.spectr} 型恒星 ${describeConditionDraft(leaf.countCondition, ' 颗')}`
    case 'HiveCount':
      return `${leaf.initial ? '初始' : '最大'}黑雾巢穴数量 ${describeConditionDraft(leaf.condition)}`
  }
}

function describeRuleNode(node: RuleDraftNode, nested: boolean): string {
  if (isRuleDraftGroup(node)) {
    if (node.conditions.length === 0) return '未添加规则'
    const joiner = node.combine === 'And' ? ' 且 ' : ' 或 '
    const text = node.conditions.map((child) => describeRuleNode(child, true)).join(joiner)
    return nested && node.conditions.length > 1 ? `（${text}）` : text
  }
  return describeRuleLeaf(node)
}

export function describeRuleDraft(draft: RuleDraft): string {
  if (draft.conditions.length === 0) return '未添加规则'
  return describeRuleNode(draft, false)
}

export function describeEngineRule(rule: EngineRule): string {
  const walk = (node: EngineRule, nested: boolean): string => {
    switch (node.type) {
      case 'And':
      case 'Or': {
        const joiner = node.type === 'And' ? ' 且 ' : ' 或 '
        const text = node.rules.map((child) => walk(child, true)).join(joiner)
        return nested && node.rules.length > 1 ? `（${text}）` : text
      }
      case 'StarType':
        return `恒星类型：${node.starType.map((item) => starTypeLabels[item]).join('、')}`
      case 'Spectr':
        return `光谱类型：${node.spectr.map((item) => spectrLabels[item]).join('、')}`
      case 'Luminosity':
        return `恒星光度 ${describeEngineCondition(node.condition)}`
      case 'DysonRadius':
        return `戴森球半径 ${describeEngineCondition(node.condition)}`
      case 'AverageVeinAmount':
      case 'VeinAmount': {
        const kind = node.type === 'VeinAmount' && node.useActual ? 'VeinAmount' : 'AverageVeinAmount'
        return `${ruleKindLabels[kind]}（${veinLabels[node.vein]}）${describeEngineCondition(node.condition, node.vein === 'Oil')}`
      }
      case 'PlanetCount':
        return `${node.excludeGiant ? '非气态行星' : '行星'}数量 ${describeEngineCondition(node.condition)}`
      case 'SatelliteCount':
        return `卫星数量 ${describeEngineCondition(node.condition)}`
      case 'TidalLockCount':
        return `潮汐锁定行星数 ${describeEngineCondition(node.condition)}`
      case 'PlanetInDysonCount':
        return `${node.includeGiant ? '含气态行星' : '不含气态行星'}的戴森球内行星数 ${describeEngineCondition(node.condition)}`
      case 'GasCount': {
        const mode = node.ice === undefined ? '全部气体行星' : node.ice ? '仅冰巨星' : '仅非冰巨星'
        return `${mode}数量 ${describeEngineCondition(node.condition)}`
      }
      case 'GasRate':
        return `${gasTypeLabels[node.gasType]}产量 ${describeEngineCondition(node.condition)}`
      case 'OceanType':
        return `海洋类型：${oceanTypeLabels[node.oceanType]}`
      case 'ThemeId':
        return `${node.negate ? '不存在' : '存在'}以下任一主题：${node.themeIds.map((id) => describeThemeId(id)).join('、')}`
      case 'Birth':
        return '需包含出生恒星'
      case 'BirthDistance':
        return `距出生恒星距离 ${describeEngineCondition(node.condition)}`
      case 'XDistance':
        return `距${node.all ? '所有' : '任一'}黑洞或中子星 ${describeEngineCondition(node.condition)}`
      case 'SpectrDistance':
        return `距离 ${describeEngineCondition(node.distanceCondition)} 光年的 ${node.spectr} 型恒星 ${describeEngineCondition(node.countCondition)} 颗`
      case 'HiveCount':
        return `${node.initial ? '初始' : '最大'}黑雾巢穴数量 ${describeEngineCondition(node.condition)}`
    }
  }
  return walk(rule, false)
}

export function describeParams(params: SeedParams): string {
  return `${params.starCount} 恒星 · 资源 ×${params.resourceMultiplier} · 初始殖民 ${params.hiveInitialColonize} · 巢穴密度 ${params.hiveMaxDensity}`
}

export function describeTheme(theme: ThemeView): string {
  return describeThemeId(theme.id, theme.name)
}

// =============== 规则分类选项与代价评估 ===============
// 说明：将 19 类规则按游戏语义分为五组，便于在紧凑侧栏中快速检索；代价分级与 search-plan.ts 中引擎剪枝优先级一致。
export interface GroupedRuleKindOption {
  readonly type: 'group'
  readonly label: string
  readonly key: string
  readonly children: readonly {readonly label: string; readonly value: RuleDraftLeafKind}[]
}

const RULE_KIND_GROUPS: readonly {readonly key: string; readonly label: string; readonly kinds: readonly RuleDraftLeafKind[]}[] = [
  {key: 'star', label: '恒星天体', kinds: ['StarType', 'Spectr', 'Luminosity', 'DysonRadius', 'Birth']},
  {key: 'topology', label: '空间拓扑', kinds: ['BirthDistance', 'XDistance', 'SpectrDistance']},
  {key: 'planet', label: '行星结构', kinds: ['PlanetCount', 'SatelliteCount', 'TidalLockCount', 'PlanetInDysonCount', 'OceanType', 'ThemeId']},
  {key: 'resource', label: '矿脉与气体', kinds: ['AverageVeinAmount', 'VeinAmount', 'GasCount', 'GasRate']},
  {key: 'darkfog', label: '黑雾威胁', kinds: ['HiveCount']},
]

export const groupedRuleKindOptions: readonly GroupedRuleKindOption[] = RULE_KIND_GROUPS.map((group) => ({
  type: 'group',
  key: group.key,
  label: group.label,
  children: group.kinds.map((kind) => ({label: ruleKindLabels[kind], value: kind})),
}))

export type RuleCostTier = 'fast' | 'medium' | 'slow'

export interface RuleCostInfo {
  readonly score: number
  readonly tier: RuleCostTier
  readonly label: string
}

/** 映射叶子规则在引擎内部的剪枝优先级，向玩家直观展示扫描开销。 */
export function describeLeafCost(leaf: RuleDraftLeaf): RuleCostInfo {
  if (leaf.kind === 'Unselected') return {score: 0, tier: 'fast', label: '待选'}
  let score = 20
  switch (leaf.kind) {
    case 'Birth': score = 10; break
    case 'StarType': score = 11; break
    case 'BirthDistance': score = 12; break
    case 'XDistance': score = 13; break
    case 'SpectrDistance': score = 14; break
    case 'Luminosity': score = 20; break
    case 'Spectr': score = 21; break
    case 'DysonRadius': score = 22; break
    case 'HiveCount': score = 23; break
    case 'PlanetCount': score = 30; break
    case 'SatelliteCount': score = 31; break
    case 'GasCount': score = leaf.iceMode === 'all' ? 32 : 41; break
    case 'TidalLockCount': score = 33; break
    case 'PlanetInDysonCount': score = 34; break
    case 'ThemeId': score = 40; break
    case 'OceanType': score = 42; break
    case 'GasRate': score = 50; break
    case 'AverageVeinAmount': score = 51; break
    case 'VeinAmount': score = 101; break
  }
  if (score <= 25) return {score, tier: 'fast', label: '极快'}
  if (score <= 55) return {score, tier: 'medium', label: '标准'}
  return {score, tier: 'slow', label: '较慢'}
}

// =============== 玩家常用规则预设 ===============
// 说明：提供典型开局/后期筛选配方，点击后直接写入当前搜索模式草稿，不修改生成参数与档案范围。
export interface SeedRulePreset {
  readonly id: string
  readonly label: string
  readonly description: string
  readonly mode: 'star' | 'galaxy' | 'both'
  readonly build: (mode: 'star' | 'galaxy') => SearchGroup[][]
}

export const SEED_RULE_PRESETS: readonly SeedRulePreset[] = [
  {
    id: 'o-tidal',
    label: '高光 O 星 · 潮汐',
    description: '高光度 O 型主序星且含潮汐锁定行星',
    mode: 'both',
    build: (mode) => [[{
      compare: 'Gte',
      count: mode === 'galaxy' ? 2 : 1,
      draft: {
        combine: 'And',
        conditions: [
          {kind: 'Spectr', spectrs: ['O']},
          {kind: 'Luminosity', condition: {type: 'Gte', value: 2.0}},
          {kind: 'TidalLockCount', condition: {type: 'Gte', value: 1}},
        ],
      },
    }]],
  },
  {
    id: 'dyson-envelope',
    label: '戴森球包络行星',
    description: '高光度且至少一颗非气态行星位于戴森球壳内',
    mode: 'both',
    build: () => [[{
      compare: 'Gte',
      count: 1,
      draft: {
        combine: 'And',
        conditions: [
          {kind: 'Luminosity', condition: {type: 'Gte', value: 1.8}},
          {kind: 'PlanetInDysonCount', includeGiant: false, condition: {type: 'Gte', value: 1}},
        ],
      },
    }]],
  },
  {
    id: 'blue-giants',
    label: '双蓝巨星集群',
    description: '星系内至少包含 2 颗 B/O 光谱巨星',
    mode: 'galaxy',
    build: () => [[{
      compare: 'Gte',
      count: 2,
      draft: {
        combine: 'And',
        conditions: [
          {kind: 'StarType', starTypes: ['GiantStar']},
          {kind: 'Spectr', spectrs: ['B', 'O']},
        ],
      },
    }]],
  },
  {
    id: 'monopole-rich',
    label: '单极磁石富矿',
    description: '单恒星系估算单极磁石不低于 2000 万',
    mode: 'both',
    build: () => [[{
      compare: 'Gte',
      count: 1,
      draft: {
        combine: 'And',
        conditions: [
          {kind: 'AverageVeinAmount', vein: 'Mag', condition: {type: 'Gte', value: 20_000_000}},
        ],
      },
    }]],
  },
  {
    id: 'birth-ice-calm',
    label: '母星冰巨 · 低黑雾',
    description: '出生恒星含冰巨星且初始黑雾巢穴不高于 1 座',
    mode: 'both',
    build: () => [[{
      compare: 'Gte',
      count: 1,
      draft: {
        combine: 'And',
        conditions: [
          {kind: 'Birth'},
          {kind: 'GasCount', iceMode: 'ice', condition: {type: 'Gte', value: 1}},
          {kind: 'HiveCount', initial: true, condition: {type: 'Lte', value: 1}},
        ],
      },
    }]],
  },
]

// =============== 天体与行星玩法特征解算 ===============
// 说明：基于引擎真实数值（1 AU = 40,000 m）展示星图距离和包络，奇观标签直接采用引擎返回的特性。
export const DSP_METERS_PER_AU = 40_000

export const RARE_VEIN_SET: ReadonlySet<VeinType> = new Set<VeinType>([
  'Fireice', 'Diamond', 'Fractal', 'Crysrub', 'Grat', 'Bamboo', 'Mag',
])

export function starDistanceToBirth(star: StarView): number {
  const [x, y, z] = star.position
  return Math.hypot(x, y, z)
}

export function dysonRadiusAU(star: StarView): number {
  return star.dysonRadius / DSP_METERS_PER_AU
}

export function planetEffectiveOrbitAU(planet: PlanetView, star: StarView): number {
  if (planet.orbitAround === null) return planet.orbitRadius
  const host = star.planets.find((item) => item.index === planet.orbitAround)
  return host ? host.orbitRadius : planet.orbitRadius
}

export function isPlanetInsideDyson(planet: PlanetView, star: StarView): boolean {
  return planetEffectiveOrbitAU(planet, star) * DSP_METERS_PER_AU < star.dysonRadius
}

export function isPlanetTidallyLocked(planet: PlanetView): boolean {
  return planet.singularities.includes('TidalLocked')
}

const singularityLabels: Record<PlanetSingularity, string> = {
  TidalLocked: '潮汐锁定', TidalLocked2: '1:2 轨道共振', TidalLocked4: '1:4 轨道共振',
  LaySide: '横转行星', ClockwiseRotate: '逆向自转', MultipleSatellites: '多卫星',
}

export interface PlanetTraitBadge {
  readonly key: string
  readonly label: string
  readonly tone: 'brand' | 'warning' | 'success' | 'neutral'
}

/** 提取戴森球计划玩家最关注的行星核心玩法特质徽章。 */
export function describePlanetTraits(planet: PlanetView, star: StarView): readonly PlanetTraitBadge[] {
  const traits: PlanetTraitBadge[] = []
  if (planet.type === 'Gas') {
    const isIce = planet.theme.id === 4 || planet.theme.id === 5
    traits.push({key: 'gas', label: isIce ? '冰巨星' : '气态巨星', tone: 'brand'})
  }
  if (planet.orbitAround !== null) {
    traits.push({key: 'moon', label: `行星 #${planet.orbitAround + 1} 卫星`, tone: 'neutral'})
  }
  if (isPlanetInsideDyson(planet, star)) {
    traits.push({key: 'dyson', label: '戴森球包络内', tone: 'warning'})
  }
  for (const key of planet.singularities) {
    traits.push({key, label: singularityLabels[key], tone: key === 'TidalLocked' ? 'success' : 'brand'})
  }
  const ocean = planet.theme.waterItemId as OceanItemId
  if (ocean === OCEAN_TYPES.Sulfur) traits.push({key: 'sulfur', label: '硫酸海洋', tone: 'warning'})
  else if (ocean === OCEAN_TYPES.Water) traits.push({key: 'water', label: '水海洋', tone: 'brand'})
  else if (ocean === OCEAN_TYPES.Lava) traits.push({key: 'lava', label: '熔岩海', tone: 'warning'})
  else if (ocean === OCEAN_TYPES.Ice) traits.push({key: 'ice', label: '冰面海洋', tone: 'neutral'})
  return traits
}

/** 根据恒星类型与光谱映射用于列表点标与轨道仪的显示色，兼容日/夜高对比度。 */
export function starIndicatorColor(star: Pick<StarView, 'type' | 'spectr'>, dark: boolean): string {
  if (star.type === 'BlackHole') return dark ? '#b894ff' : '#4a356e'
  if (star.type === 'NeutronStar') return dark ? '#7ee4ff' : '#1f6a82'
  if (star.type === 'WhiteDwarf') return dark ? '#e4f2ff' : '#4b5563'
  switch (star.spectr) {
    case 'O': return dark ? '#63b8ff' : '#225d99'
    case 'B': return dark ? '#98d2ff' : '#356ea6'
    case 'A': return dark ? '#e8f1ff' : '#58606d'
    case 'F': return dark ? '#fff1cc' : '#856d38'
    case 'G': return dark ? '#ffd06b' : '#966c1a'
    case 'K': return dark ? '#ff9b52' : '#9c5221'
    case 'M': return dark ? '#ff6a57' : '#9e382e'
    default: return dark ? '#c2b4ff' : '#5a4e8c'
  }
}

const PLANET_THEME_COLORS: Readonly<Record<number, string>> = {
  1: '#3b8ec4', 2: '#d4a66a', 3: '#c78c52', 4: '#66bfd9', 5: '#53acc9',
  6: '#c49b66', 7: '#8398ad', 8: '#459e88', 9: '#d95838', 10: '#9cbcd6',
  11: '#9c8b78', 12: '#b38b5d', 13: '#877a72', 14: '#b85a4a', 15: '#6d9c68',
  16: '#2d7ab8', 17: '#6e7682', 18: '#cf8ca8', 19: '#7e8c99', 20: '#b34b68',
  21: '#ba8b54', 22: '#89a35d', 23: '#cf8442', 24: '#7fa4c4', 25: '#66876d',
}

export function planetThemeColor(themeId: number): string {
  return PLANET_THEME_COLORS[themeId] ?? '#7e8fa6'
}

// =============== 戴森球原版矿物/海洋/气体图标与格式 ===============
// 说明：复用 frontend/public/blueprint/img/item_recipe/ 已打包的原生游戏图标，还原游戏内星图信息面板质感。
const VEIN_ICON_MAP: Readonly<Record<Exclude<VeinType, 'None'>, string>> = {
  Iron: 'iron-ore',
  Copper: 'copper-ore',
  Silicium: 'silicium-ore',
  Titanium: 'titanium-ore',
  Stone: 'stone-ore',
  Coal: 'coal-ore',
  Oil: 'oil',
  Fireice: 'gas-hydrate',
  Diamond: 'diamond-ore',
  Fractal: 'fractal-silica',
  Crysrub: 'crystal-rubber',
  Grat: 'grating-ore',
  Bamboo: 'bamboo-crystal',
  Mag: 'mono-mag-ore',
}

export function veinIconUrl(veinType: VeinType): string | null {
  if (veinType === 'None') return null
  const name = VEIN_ICON_MAP[veinType]
  return name ? `/blueprint/img/item_recipe/${name}.png` : null
}

export function oceanIconUrl(waterItemId: number): string | null {
  if (waterItemId === OCEAN_TYPES.Water) return '/blueprint/img/item_recipe/water.png'
  if (waterItemId === OCEAN_TYPES.Sulfur) return '/blueprint/img/item_recipe/sulphuric-acid.png'
  return null
}

export function gasIconUrl(gasType: number): string | null {
  if (gasType === GAS_TYPES.Fireice) return '/blueprint/img/item_recipe/gas-hydrate.png'
  if (gasType === GAS_TYPES.Hydrogen) return '/blueprint/img/item_recipe/hydrogen.png'
  if (gasType === GAS_TYPES.Deuterium) return '/blueprint/img/item_recipe/deuterium.png'
  return null
}

/** 按游戏内度分格式展示轨道倾角、升交点经度与地轴倾角（如 12° 32'、-10° 17'）。 */
export function formatAngleDegMin(degrees: number): string {
  if (!Number.isFinite(degrees)) return '0° 00\''
  const sign = degrees < 0 ? '-' : ''
  const abs = Math.abs(degrees)
  let deg = Math.floor(abs)
  let min = Math.round((abs - deg) * 60)
  if (min >= 60) {
    deg += 1
    min = 0
  }
  return `${sign}${deg}° ${String(min).padStart(2, '0')}'`
}

/** 按游戏内口径将恒星年龄系数与百万年寿命换算为亿年（如 102.56 亿年）。 */
export function formatStarAgeBillion(age: number, lifetime: number): string {
  if (!Number.isFinite(age) || !Number.isFinite(lifetime)) return '—'
  const billionYears = (age * lifetime) / 100
  return `${formatDecimal(billionYears, 2)} 亿年`
}

export function formatScanRate(seedsPerSec: number): string {
  if (!Number.isFinite(seedsPerSec) || seedsPerSec <= 0) return '0 /s'
  if (seedsPerSec >= 10_000) return `${(seedsPerSec / 1000).toFixed(1)}k /s`
  if (seedsPerSec >= 1000) return `${(seedsPerSec / 1000).toFixed(2)}k /s`
  return `${Math.round(seedsPerSec)} /s`
}

export function formatEtaDuration(seconds: number | null): string {
  if (seconds === null || !Number.isFinite(seconds) || seconds < 0) return '—'
  if (seconds < 60) return `${Math.max(1, Math.round(seconds))} 秒`
  const mins = Math.floor(seconds / 60)
  if (mins < 60) return `${mins} 分 ${Math.round(seconds % 60)} 秒`
  const hours = Math.floor(mins / 60)
  if (hours < 48) return `${hours} 时 ${mins % 60} 分`
  const days = Math.floor(hours / 24)
  return `约 ${days} 天`
}
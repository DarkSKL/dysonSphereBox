// 文件职责：集中维护种子查找器页面使用的中文标签、下拉选项、规则草稿默认值、规则描述和数值展示格式。
// 使用：页面、规则编辑器、星系列表与资源摘要仅通过本模块把领域值映射为中文展示，不改变计算口径。
// 边界：不加载 WASM、不发送 Worker 消息、不保存页面状态；所有枚举展示标签必须与包内受支持枚举一致。

import {
  BATCH_SIZE_VALUES,
  GAS_TYPES,
  HIVE_INITIAL_COLONIZE_VALUES,
  HIVE_MAX_DENSITY_VALUES,
  OCEAN_TYPES,
  RESOURCE_MULTIPLIER_VALUES,
  RESOURCE_VEINS,
  RULE_DRAFT_LEAF_KINDS,
  SCALAR_COMPARISONS,
  RANGE_COMPARISONS,
  SPECTR_TYPES,
  STAR_COUNT_VALUES,
  STAR_TYPES,
  THEME_IDS,
  type ConditionComparison,
  type ConditionDraft,
  type EngineCondition,
  type EngineRule,
  type GasItemId,
  type OceanItemId,
  type RuleDraft,
  type RuleDraftGroup,
  type RuleDraftLeaf,
  type RuleDraftLeafKind,
  type RuleDraftNode,
  type SeedParams,
  type SpectrType,
  type StarType,
  type ThemeView,
  type VeinType,
} from '../../../packages/DSP-Seed-Finder/index'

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

export const starCountOptions = STAR_COUNT_VALUES.map((value) => ({label: `${value} 颗`, value}))
export const resourceMultiplierOptions = RESOURCE_MULTIPLIER_VALUES.map((value) => ({label: `× ${value}`, value}))
export const hiveInitialColonizeOptions = HIVE_INITIAL_COLONIZE_VALUES.map((value) => ({label: String(value), value}))
export const hiveMaxDensityOptions = HIVE_MAX_DENSITY_VALUES.map((value) => ({label: String(value), value}))
export const batchSizeOptions = BATCH_SIZE_VALUES.map((value) => ({label: `${value} 个 / 批`, value}))

// =============== 规则草稿默认值与更新辅助 ===============
// 说明：界面草稿保持展示单位；规则编译时再由包内 compileRuleDraft 统一转换原油阈值。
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
const oilFormatter = new Intl.NumberFormat('zh-CN', {maximumFractionDigits: 4})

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

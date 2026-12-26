// 文件职责：实现种子查找器的输入约束、规则草稿编译、规则运行时校验与矿量汇总公式。
// 使用：主线程仓库、Worker、协议校验和构建测试共享这些纯函数，确保两侧口径一致。
// 边界：不加载 WASM、不访问 DOM/Worker，也不保存页面状态。

import {SeedFinderError} from './errors'
import {
  DEFAULT_BATCH_SIZE,
  DEFAULT_SEED_PARAMS,
  GAS_TYPES,
  MAX_BATCH_SIZE,
  MAX_RANGE_LENGTH,
  MAX_RULE_DEPTH,
  MAX_RULE_LEAVES,
  MAX_SEED_VALUE,
  OCEAN_TYPES,
  SPECTR_TYPES,
  STAR_TYPES,
  VEIN_TYPES,
  type ConditionDraft,
  type EngineCondition,
  type EngineRule,
  type GasItemId,
  type OceanItemId,
  type RuleCombineMode,
  type RuleDraftLeaf,
  type RuleDraftNode,
  type ScalarComparison,
  type RangeComparison,
  type SeedParams,
  type SeedQueryInput,
  type SeedRange,
  type SpectrType,
  type StarType,
  type VeinType,
} from './types'

// =============== 选项白名单 ===============
// 说明：参数与枚举只接受锁定构建实际输出的值；界面选项与校验共用同一份常量。
export const RESOURCE_VEINS = VEIN_TYPES.filter((vein): vein is Exclude<VeinType, 'None'> => vein !== 'None')
export const GAS_ITEM_IDS: readonly GasItemId[] = Object.values(GAS_TYPES)
export const OCEAN_ITEM_IDS: readonly OceanItemId[] = Object.values(OCEAN_TYPES)
export const THEME_IDS: readonly number[] = Array.from({length: 25}, (_, index) => index + 1)
export const STAR_COUNT_VALUES: readonly number[] = Array.from({length: 33}, (_, index) => index + 32)
export const RESOURCE_MULTIPLIER_VALUES: readonly number[] = [0.1, 0.5, 0.8, 1, 1.5, 2, 3, 5, 8, 100]
export const HIVE_INITIAL_COLONIZE_VALUES: readonly number[] = [0.01, 0.25, 0.5, 0.75, 1, 1.5, 2]
export const HIVE_MAX_DENSITY_VALUES: readonly number[] = [1, 1.5, 2, 2.5, 3]
export const SCALAR_COMPARISONS = ['Eq', 'Neq', 'Lt', 'Lte', 'Gt', 'Gte'] as const
export const RANGE_COMPARISONS = ['Between', 'NotBetween'] as const
export const RULE_COMBINE_MODES: readonly RuleCombineMode[] = ['And', 'Or']
export const RULE_DRAFT_LEAF_KINDS: readonly Exclude<RuleDraftLeaf['kind'], 'Unselected'>[] = [
  'StarType', 'Spectr', 'Luminosity', 'DysonRadius', 'AverageVeinAmount', 'VeinAmount',
  'PlanetCount', 'SatelliteCount', 'TidalLockCount', 'PlanetInDysonCount',
  'GasCount', 'GasRate', 'OceanType', 'ThemeId', 'Birth', 'BirthDistance', 'XDistance', 'SpectrDistance', 'HiveCount',
]
export const BATCH_SIZE_VALUES: readonly number[] = [16, 32, 64, 128, 256]

const OIL_RULE_MULTIPLIER = 25_000
const MAX_RULE_NODES = 40

const STAR_TYPE_SET = new Set<string>(STAR_TYPES)
const SPECTR_TYPE_SET = new Set<string>(SPECTR_TYPES)
const VEIN_TYPE_SET = new Set<string>(VEIN_TYPES)
const RESOURCE_VEIN_SET = new Set<string>(RESOURCE_VEINS)
const GAS_ITEM_SET = new Set<number>(GAS_ITEM_IDS)
const OCEAN_ITEM_SET = new Set<number>(OCEAN_ITEM_IDS)
const SCALAR_COMPARISON_SET = new Set<string>(SCALAR_COMPARISONS)
const RANGE_COMPARISON_SET = new Set<string>(RANGE_COMPARISONS)

// =============== 基础校验工具 ===============
// 说明：协议与输入校验都拒绝未知字段、非有限数、越界数组和非法类型。
export function isPlainRecord(value: unknown): value is Record<string, unknown> {
  if (typeof value !== 'object' || value === null || Array.isArray(value)) return false
  const proto = Object.getPrototypeOf(value)
  return proto === Object.prototype || proto === null
}

export function invalidInput(message: string): SeedFinderError {
  return new SeedFinderError('INVALID_INPUT', message)
}

export function assertRecord(value: unknown, label: string, code: 'INVALID_INPUT' | 'INVALID_RESULT' = 'INVALID_INPUT'): Record<string, unknown> {
  if (!isPlainRecord(value)) {
    throw new SeedFinderError(code, undefined, {stage: label})
  }
  return value
}

export function assertAllowedKeys(
  record: Record<string, unknown>,
  allowed: readonly string[],
  required: readonly string[],
  label: string,
  code: 'INVALID_INPUT' | 'INVALID_RESULT' = 'INVALID_INPUT',
): void {
  const allowedSet = new Set(allowed)
  for (const key of Object.keys(record)) {
    if (!allowedSet.has(key)) {
      throw new SeedFinderError(code, undefined, {stage: `${label}.${key}`})
    }
  }
  for (const key of required) {
    if (!(key in record)) {
      throw new SeedFinderError(code, undefined, {stage: `${label}.${key}`})
    }
  }
}

export function assertFiniteNumber(value: unknown, label: string, code: 'INVALID_INPUT' | 'INVALID_RESULT' = 'INVALID_INPUT', options: {min?: number; max?: number; integer?: boolean} = {}): number {
  if (typeof value !== 'number' || !Number.isFinite(value)) {
    throw new SeedFinderError(code, undefined, {stage: label})
  }
  if (options.integer && !Number.isInteger(value)) {
    throw new SeedFinderError(code, undefined, {stage: label})
  }
  if (options.min !== undefined && value < options.min) {
    throw new SeedFinderError(code, undefined, {stage: label})
  }
  if (options.max !== undefined && value > options.max) {
    throw new SeedFinderError(code, undefined, {stage: label})
  }
  return value
}

function assertBoolean(value: unknown, label: string): boolean {
  if (typeof value !== 'boolean') throw invalidInput(`字段 ${label} 必须为布尔值`)
  return value
}

function assertOneOfNumber(value: unknown, options: readonly number[], label: string): number {
  if (typeof value !== 'number' || !Number.isFinite(value) || !options.includes(value)) {
    throw invalidInput(`${label} 不在支持范围内`)
  }
  return value
}

export function freezeDeep<T>(value: T): T {
  if (Array.isArray(value)) {
    for (const item of value) freezeDeep(item)
    return Object.freeze(value)
  }
  if (typeof value === 'object' && value !== null) {
    for (const item of Object.values(value as Record<string, unknown>)) freezeDeep(item)
    return Object.freeze(value)
  }
  return value
}

// =============== 种子文本与查询参数 ===============
// 说明：种子先按文本校验再转数值，拒绝符号、小数、指数与九位数；展示统一补齐八位。
export function parseSeedText(raw: unknown): number {
  if (typeof raw !== 'string') throw invalidInput('种子须为 1 至 8 位十进制数字')
  const text = raw.trim()
  if (!/^\d{1,8}$/.test(text)) throw invalidInput('种子须为 0–99,999,999 的 1 至 8 位整数，不接受负数、小数或指数')
  const seed = Number(text)
  if (!Number.isSafeInteger(seed) || seed < 0 || seed > MAX_SEED_VALUE) {
    throw invalidInput('种子超出 0–99,999,999 范围')
  }
  return seed
}

export function formatSeed(seed: number): string {
  const checked = assertFiniteNumber(seed, 'seed', 'INVALID_INPUT', {min: 0, max: MAX_SEED_VALUE, integer: true})
  return String(checked).padStart(8, '0')
}

export function randomSeedValue(): number {
  return Math.floor(Math.random() * (MAX_SEED_VALUE + 1))
}

export function validateSeedParams(value: unknown, code: 'INVALID_INPUT' | 'INVALID_RESULT' = 'INVALID_INPUT'): SeedParams {
  const record = assertRecord(value, 'params', code)
  assertAllowedKeys(record, ['starCount', 'resourceMultiplier', 'hiveInitialColonize', 'hiveMaxDensity'], ['starCount', 'resourceMultiplier', 'hiveInitialColonize', 'hiveMaxDensity'], 'params', code)
  const starCount = assertFiniteNumber(record.starCount, 'params.starCount', code, {min: 32, max: 64, integer: true})
  const resourceMultiplier = assertFiniteNumber(record.resourceMultiplier, 'params.resourceMultiplier', code)
  const hiveInitialColonize = assertFiniteNumber(record.hiveInitialColonize, 'params.hiveInitialColonize', code)
  const hiveMaxDensity = assertFiniteNumber(record.hiveMaxDensity, 'params.hiveMaxDensity', code)
  if (!RESOURCE_MULTIPLIER_VALUES.includes(resourceMultiplier)) throw new SeedFinderError(code, undefined, {stage: 'params.resourceMultiplier'})
  if (!HIVE_INITIAL_COLONIZE_VALUES.includes(hiveInitialColonize)) throw new SeedFinderError(code, undefined, {stage: 'params.hiveInitialColonize'})
  if (!HIVE_MAX_DENSITY_VALUES.includes(hiveMaxDensity)) throw new SeedFinderError(code, undefined, {stage: 'params.hiveMaxDensity'})
  return Object.freeze({starCount, resourceMultiplier, hiveInitialColonize, hiveMaxDensity})
}

export function validateSeedQueryInput(value: unknown, code: 'INVALID_INPUT' | 'INVALID_RESULT' = 'INVALID_INPUT'): SeedQueryInput {
  const record = assertRecord(value, 'input', code)
  assertAllowedKeys(record, ['seed', 'starCount', 'resourceMultiplier', 'hiveInitialColonize', 'hiveMaxDensity'], ['seed', 'starCount', 'resourceMultiplier', 'hiveInitialColonize', 'hiveMaxDensity'], 'input', code)
  const seed = assertFiniteNumber(record.seed, 'input.seed', code, {min: 0, max: MAX_SEED_VALUE, integer: true})
  if (code === 'INVALID_RESULT') return Object.freeze({seed, ...validateSeedParams({starCount: record.starCount, resourceMultiplier: record.resourceMultiplier, hiveInitialColonize: record.hiveInitialColonize, hiveMaxDensity: record.hiveMaxDensity}, code)})
  const params = validateSeedParams({starCount: record.starCount, resourceMultiplier: record.resourceMultiplier, hiveInitialColonize: record.hiveInitialColonize, hiveMaxDensity: record.hiveMaxDensity}, code)
  return Object.freeze({seed, ...params})
}

export function validateSeedRange(value: unknown): SeedRange {
  const record = assertRecord(value, 'range')
  assertAllowedKeys(record, ['start', 'end'], ['start', 'end'], 'range')
  const start = assertFiniteNumber(record.start, 'range.start', 'INVALID_INPUT', {min: 0, max: MAX_SEED_VALUE, integer: true})
  const end = assertFiniteNumber(record.end, 'range.end', 'INVALID_INPUT', {min: 0, max: MAX_SEED_VALUE, integer: true})
  if (start > end) throw invalidInput('区间起点不能大于终点')
  if (end - start + 1 > MAX_RANGE_LENGTH) {
    throw new SeedFinderError('LIMIT_EXCEEDED', undefined, {stage: 'range'})
  }
  return Object.freeze({start, end})
}

export function validateBatchSize(value: unknown): number {
  return assertFiniteNumber(value, 'batchSize', 'INVALID_INPUT', {min: 1, max: MAX_BATCH_SIZE, integer: true})
}

export function defaultSeedParams(): SeedParams {
  return DEFAULT_SEED_PARAMS
}

export function defaultBatchSize(): number {
  return DEFAULT_BATCH_SIZE
}

// =============== 条件与规则草稿编译 ===============
// 说明：草稿阈值保持界面单位；原油规则只在 compileRuleDraft 中乘一次 25000。
function validateConditionDraft(value: unknown): ConditionDraft {
  const record = assertRecord(value, 'condition')
  const type = record.type
  if (typeof type !== 'string') throw invalidInput('条件比较符无效')
  if (SCALAR_COMPARISON_SET.has(type)) {
    assertAllowedKeys(record, ['type', 'value'], ['type', 'value'], 'condition')
    const scalar = assertFiniteNumber(record.value, 'condition.value')
    return Object.freeze({type: type as ScalarComparison, value: scalar})
  }
  if (RANGE_COMPARISON_SET.has(type)) {
    assertAllowedKeys(record, ['type', 'min', 'max'], ['type', 'min', 'max'], 'condition')
    const min = assertFiniteNumber(record.min, 'condition.min')
    const max = assertFiniteNumber(record.max, 'condition.max')
    if (min > max) throw invalidInput('区间条件的最小值不能大于最大值')
    return Object.freeze({type: type as RangeComparison, min, max})
  }
  throw invalidInput('条件比较符不在支持范围内')
}

function isRangeDraft(condition: ConditionDraft): condition is Extract<ConditionDraft, {readonly type: RangeComparison}> {
  return condition.type === 'Between' || condition.type === 'NotBetween'
}

function scaleConditionDraft(condition: ConditionDraft, factor: number): ConditionDraft {
  if (isRangeDraft(condition)) {
    return {type: condition.type, min: condition.min * factor, max: condition.max * factor}
  }
  return {type: condition.type, value: condition.value * factor}
}

function compileConditionDraft(draft: ConditionDraft, oilConversion: boolean): EngineCondition {
  const effective = oilConversion ? scaleConditionDraft(draft, OIL_RULE_MULTIPLIER) : draft
  if (isRangeDraft(effective)) {
    const min = assertFiniteNumber(effective.min, 'condition.min')
    const max = assertFiniteNumber(effective.max, 'condition.max')
    if (min > max) throw invalidInput('区间条件的最小值不能大于最大值')
    return Object.freeze({type: effective.type, value: Object.freeze([min, max] as const)})
  }
  const value = assertFiniteNumber(effective.value, 'condition.value')
  return Object.freeze({type: effective.type, value})
}

function validateUniqueStringArray(value: unknown, allowed: Set<string>, label: string): string[] {
  if (!Array.isArray(value) || value.length === 0 || value.length > allowed.size) {
    throw invalidInput(`${label} 需要至少一项且不能重复`)
  }
  const result: string[] = []
  const seen = new Set<string>()
  for (const item of value) {
    if (typeof item !== 'string' || !allowed.has(item) || seen.has(item)) {
      throw invalidInput(`${label} 含未知或重复选项`)
    }
    seen.add(item)
    result.push(item)
  }
  return result
}

// 周围恒星数量使用非负整数，距离可使用非负小数；区间条件的两端使用同一约束。
function validateThreshold(condition: EngineCondition, label: string, integer: boolean): EngineCondition {
  const numbers = typeof condition.value === 'number' ? [condition.value] : condition.value
  numbers.forEach((value) => assertFiniteNumber(value, label, 'INVALID_INPUT', {min: 0, integer}))
  return condition
}

function validateSpectr(value: unknown): SpectrType {
  if (typeof value !== 'string' || !SPECTR_TYPE_SET.has(value)) throw invalidInput('请选择有效的周围恒星光谱')
  return value as SpectrType
}

function validateThemeIds(value: unknown): number[] {
  if (!Array.isArray(value) || value.length === 0 || value.length > THEME_IDS.length) {
    throw invalidInput('主题需要至少一项且不能重复')
  }
  const result: number[] = []
  const seen = new Set<number>()
  for (const item of value) {
    if (typeof item !== 'number' || !Number.isInteger(item) || item < 1 || item > 25 || seen.has(item)) {
      throw invalidInput('主题编号须为 1 至 25 的不重复整数')
    }
    seen.add(item)
    result.push(item)
  }
  return result
}

function compileRuleDraftLeaf(value: unknown): EngineRule {
  const record = assertRecord(value, 'rule')
  const kind = record.kind
  if (typeof kind !== 'string') throw invalidInput('规则类型无效')
  switch (kind) {
    case 'Unselected':
      throw invalidInput('请为每条规则选择条件类型')
    case 'StarType': {
      assertAllowedKeys(record, ['kind', 'starTypes'], ['kind', 'starTypes'], 'rule.StarType')
      const starTypes = validateUniqueStringArray(record.starTypes, STAR_TYPE_SET, '恒星类型') as StarType[]
      return Object.freeze({type: 'StarType', starType: Object.freeze(starTypes)})
    }
    case 'Spectr': {
      assertAllowedKeys(record, ['kind', 'spectrs'], ['kind', 'spectrs'], 'rule.Spectr')
      const spectrs = validateUniqueStringArray(record.spectrs, SPECTR_TYPE_SET, '光谱类型') as SpectrType[]
      return Object.freeze({type: 'Spectr', spectr: Object.freeze(spectrs)})
    }
    case 'Luminosity':
    case 'DysonRadius':
    case 'SatelliteCount':
    case 'TidalLockCount':
    case 'BirthDistance': {
      assertAllowedKeys(record, ['kind', 'condition'], ['kind', 'condition'], `rule.${kind}`)
      const condition = compileConditionDraft(validateConditionDraft(record.condition), false)
      return Object.freeze({type: kind, condition})
    }
    case 'AverageVeinAmount':
    case 'VeinAmount': {
      assertAllowedKeys(record, ['kind', 'vein', 'condition'], ['kind', 'vein', 'condition'], `rule.${kind}`)
      if (typeof record.vein !== 'string' || !RESOURCE_VEIN_SET.has(record.vein)) throw invalidInput('矿脉类型无效')
      const vein = record.vein as Exclude<VeinType, 'None'>
      const condition = compileConditionDraft(validateConditionDraft(record.condition), vein === 'Oil')
      return kind === 'VeinAmount'
        ? Object.freeze({type: kind, vein, useActual: true, condition})
        : Object.freeze({type: kind, vein, condition})
    }
    case 'PlanetCount': {
      assertAllowedKeys(record, ['kind', 'excludeGiant', 'condition'], ['kind', 'excludeGiant', 'condition'], 'rule.PlanetCount')
      const excludeGiant = assertBoolean(record.excludeGiant, 'excludeGiant')
      const condition = compileConditionDraft(validateConditionDraft(record.condition), false)
      return Object.freeze({type: 'PlanetCount', excludeGiant, condition})
    }
    case 'PlanetInDysonCount': {
      assertAllowedKeys(record, ['kind', 'includeGiant', 'condition'], ['kind', 'includeGiant', 'condition'], 'rule.PlanetInDysonCount')
      const includeGiant = assertBoolean(record.includeGiant, 'includeGiant')
      const condition = compileConditionDraft(validateConditionDraft(record.condition), false)
      return Object.freeze({type: 'PlanetInDysonCount', includeGiant, condition})
    }
    case 'GasCount': {
      assertAllowedKeys(record, ['kind', 'iceMode', 'condition'], ['kind', 'iceMode', 'condition'], 'rule.GasCount')
      if (record.iceMode !== 'all' && record.iceMode !== 'ice' && record.iceMode !== 'nonIce') throw invalidInput('气体筛选模式无效')
      const condition = compileConditionDraft(validateConditionDraft(record.condition), false)
      return record.iceMode === 'all'
        ? Object.freeze({type: 'GasCount', condition})
        : Object.freeze({type: 'GasCount', ice: record.iceMode === 'ice', condition})
    }
    case 'GasRate': {
      assertAllowedKeys(record, ['kind', 'gasType', 'condition'], ['kind', 'gasType', 'condition'], 'rule.GasRate')
      const gasType = assertOneOfNumber(record.gasType, GAS_ITEM_IDS, '气体类型') as GasItemId
      const condition = compileConditionDraft(validateConditionDraft(record.condition), false)
      return Object.freeze({type: 'GasRate', gasType, condition})
    }
    case 'OceanType': {
      assertAllowedKeys(record, ['kind', 'oceanType'], ['kind', 'oceanType'], 'rule.OceanType')
      const oceanType = assertOneOfNumber(record.oceanType, OCEAN_ITEM_IDS, '海洋类型') as OceanItemId
      return Object.freeze({type: 'OceanType', oceanType})
    }
    case 'ThemeId': {
      assertAllowedKeys(record, ['kind', 'themeIds', 'negate'], ['kind', 'themeIds'], 'rule.ThemeId')
      const themeIds = validateThemeIds(record.themeIds)
      const negate = 'negate' in record ? assertBoolean(record.negate, 'negate') : false
      return Object.freeze({type: 'ThemeId', themeIds: Object.freeze(themeIds), negate})
    }
    case 'HiveCount': {
      assertAllowedKeys(record, ['kind', 'initial', 'condition'], ['kind', 'initial', 'condition'], 'rule.HiveCount')
      const condition = validateThreshold(compileConditionDraft(validateConditionDraft(record.condition), false), '巢穴数量', true)
      return Object.freeze({type: 'HiveCount', initial: assertBoolean(record.initial, 'initial'), condition})
    }
    case 'SpectrDistance': {
      assertAllowedKeys(record, ['kind', 'spectr', 'countCondition', 'distanceCondition'], ['kind', 'spectr', 'countCondition', 'distanceCondition'], 'rule.SpectrDistance')
      const countCondition = validateThreshold(compileConditionDraft(validateConditionDraft(record.countCondition), false), '周围恒星数量', true)
      const distanceCondition = validateThreshold(compileConditionDraft(validateConditionDraft(record.distanceCondition), false), '周围恒星距离', false)
      return Object.freeze({type: 'SpectrDistance', spectr: validateSpectr(record.spectr), countCondition, distanceCondition})
    }
    case 'Birth': {
      assertAllowedKeys(record, ['kind'], ['kind'], 'rule.Birth')
      return Object.freeze({type: 'Birth'})
    }
    case 'XDistance': {
      assertAllowedKeys(record, ['kind', 'all', 'condition'], ['kind', 'all', 'condition'], 'rule.XDistance')
      const all = assertBoolean(record.all, 'all')
      const condition = compileConditionDraft(validateConditionDraft(record.condition), false)
      return Object.freeze({type: 'XDistance', all, condition})
    }
    default:
      throw invalidInput('规则类型不在支持范围内')
  }
}

function compileRuleDraftNode(value: unknown, depth: number): EngineRule {
  const record = assertRecord(value, 'ruleDraft')
  if ('kind' in record) return compileRuleDraftLeaf(value)
  assertAllowedKeys(record, ['combine', 'conditions'], ['combine', 'conditions'], 'ruleDraft')
  if (record.combine !== 'And' && record.combine !== 'Or') throw invalidInput('规则组合方式无效')
  if (!Array.isArray(record.conditions) || record.conditions.length === 0) throw invalidInput('至少添加一条筛选规则')
  if (record.conditions.length > MAX_RULE_LEAVES) throw invalidInput(`单次规则最多包含 ${MAX_RULE_LEAVES} 条叶子条件`)
  if (depth > MAX_RULE_DEPTH) throw invalidInput('规则嵌套层数过多')
  const children = record.conditions.map((child) => compileRuleDraftNode(child, depth + 1))
  if (children.length === 1) return children[0]
  return Object.freeze({type: record.combine, rules: Object.freeze(children)})
}

export function compileRuleDraft(value: unknown): EngineRule {
  return validateEngineRule(compileRuleDraftNode(value, 1))
}

// =============== 规则运行时校验 ===============
// 说明：主线程发送与 Worker 接收前都按同一结构校验，拒绝未知字段、超深嵌套与非法枚举。
function validateEngineCondition(value: unknown): EngineCondition {
  const record = assertRecord(value, 'condition', 'INVALID_INPUT')
  const type = record.type
  if (typeof type === 'string' && SCALAR_COMPARISON_SET.has(type)) {
    assertAllowedKeys(record, ['type', 'value'], ['type', 'value'], 'condition')
    const scalar = assertFiniteNumber(record.value, 'condition.value')
    return Object.freeze({type: type as 'Eq' | 'Neq' | 'Lt' | 'Lte' | 'Gt' | 'Gte', value: scalar})
  }
  if (typeof type === 'string' && RANGE_COMPARISON_SET.has(type)) {
    assertAllowedKeys(record, ['type', 'value'], ['type', 'value'], 'condition')
    if (!Array.isArray(record.value) || record.value.length !== 2) throw invalidInput('区间条件值须为两个数字')
    const min = assertFiniteNumber(record.value[0], 'condition.value[0]')
    const max = assertFiniteNumber(record.value[1], 'condition.value[1]')
    if (min > max) throw invalidInput('区间条件的最小值不能大于最大值')
    return Object.freeze({type: type as 'Between' | 'NotBetween', value: Object.freeze([min, max] as const)})
  }
  throw invalidInput('条件比较符不在支持范围内')
}

function validateEngineRuleNode(value: unknown, depth: number, state: {leaves: number; nodes: number}): EngineRule {
  if (depth > MAX_RULE_DEPTH) throw invalidInput('规则嵌套层数过多')
  state.nodes += 1
  if (state.nodes > MAX_RULE_NODES) throw invalidInput('规则节点总数过多')
  const record = assertRecord(value, 'rule')
  const type = record.type
  if (typeof type !== 'string') throw invalidInput('规则类型无效')
  switch (type) {
    case 'And':
    case 'Or': {
      assertAllowedKeys(record, ['type', 'rules'], ['type', 'rules'], `rule.${type}`)
      if (!Array.isArray(record.rules) || record.rules.length === 0 || record.rules.length > MAX_RULE_LEAVES) {
        throw invalidInput('组合规则数量须在 1 至 16 之间')
      }
      const rules = record.rules.map((child) => validateEngineRuleNode(child, depth + 1, state))
      return Object.freeze({type, rules: Object.freeze(rules)})
    }
    case 'StarType': {
      assertAllowedKeys(record, ['type', 'starType'], ['type', 'starType'], 'rule.StarType')
      state.leaves += 1
      const starType = validateUniqueStringArray(record.starType, STAR_TYPE_SET, '恒星类型') as StarType[]
      return Object.freeze({type, starType: Object.freeze(starType)})
    }
    case 'Spectr': {
      assertAllowedKeys(record, ['type', 'spectr'], ['type', 'spectr'], 'rule.Spectr')
      state.leaves += 1
      const spectr = validateUniqueStringArray(record.spectr, SPECTR_TYPE_SET, '光谱类型') as SpectrType[]
      return Object.freeze({type, spectr: Object.freeze(spectr)})
    }
    case 'Luminosity':
    case 'DysonRadius':
    case 'SatelliteCount':
    case 'TidalLockCount':
    case 'BirthDistance': {
      assertAllowedKeys(record, ['type', 'condition'], ['type', 'condition'], `rule.${type}`)
      state.leaves += 1
      return Object.freeze({type, condition: validateEngineCondition(record.condition)})
    }
    case 'AverageVeinAmount':
    case 'VeinAmount': {
      const keys = type === 'VeinAmount' ? ['type', 'vein', 'condition', 'useActual'] : ['type', 'vein', 'condition']
      assertAllowedKeys(record, keys, keys, `rule.${type}`)
      state.leaves += 1
      if (typeof record.vein !== 'string' || !RESOURCE_VEIN_SET.has(record.vein)) throw invalidInput('矿脉类型无效')
      const vein = record.vein as Exclude<VeinType, 'None'>
      const condition = validateEngineCondition(record.condition)
      return type === 'VeinAmount'
        ? Object.freeze({type, vein, useActual: assertBoolean(record.useActual, 'useActual'), condition})
        : Object.freeze({type, vein, condition})
    }
    case 'PlanetCount': {
      assertAllowedKeys(record, ['type', 'excludeGiant', 'condition'], ['type', 'excludeGiant', 'condition'], 'rule.PlanetCount')
      state.leaves += 1
      return Object.freeze({type, excludeGiant: assertBoolean(record.excludeGiant, 'excludeGiant'), condition: validateEngineCondition(record.condition)})
    }
    case 'PlanetInDysonCount': {
      assertAllowedKeys(record, ['type', 'includeGiant', 'condition'], ['type', 'includeGiant', 'condition'], 'rule.PlanetInDysonCount')
      state.leaves += 1
      return Object.freeze({type, includeGiant: assertBoolean(record.includeGiant, 'includeGiant'), condition: validateEngineCondition(record.condition)})
    }
    case 'GasCount': {
      // 未指定冰巨星时只检查行星列表；显式 true 和 false 都需要计算主题温度。
      assertAllowedKeys(record, ['type', 'condition', 'ice'], ['type', 'condition'], 'rule.GasCount')
      state.leaves += 1
      const condition = validateEngineCondition(record.condition)
      return 'ice' in record
        ? Object.freeze({type, ice: assertBoolean(record.ice, 'ice'), condition})
        : Object.freeze({type, condition})
    }
    case 'GasRate': {
      assertAllowedKeys(record, ['type', 'gasType', 'condition'], ['type', 'gasType', 'condition'], 'rule.GasRate')
      state.leaves += 1
      const gasType = assertOneOfNumber(record.gasType, GAS_ITEM_IDS, '气体类型') as GasItemId
      return Object.freeze({type, gasType, condition: validateEngineCondition(record.condition)})
    }
    case 'OceanType': {
      assertAllowedKeys(record, ['type', 'oceanType'], ['type', 'oceanType'], 'rule.OceanType')
      state.leaves += 1
      const oceanType = assertOneOfNumber(record.oceanType, OCEAN_ITEM_IDS, '海洋类型') as OceanItemId
      return Object.freeze({type, oceanType})
    }
    case 'ThemeId': {
      assertAllowedKeys(record, ['type', 'themeIds', 'negate'], ['type', 'themeIds'], 'rule.ThemeId')
      state.leaves += 1
      const themeIds = validateThemeIds(record.themeIds)
      const negate = 'negate' in record ? assertBoolean(record.negate, 'negate') : false
      return Object.freeze({type, themeIds: Object.freeze(themeIds), negate})
    }
    case 'HiveCount': {
      assertAllowedKeys(record, ['type', 'initial', 'condition'], ['type', 'initial', 'condition'], 'rule.HiveCount')
      state.leaves += 1
      const condition = validateThreshold(validateEngineCondition(record.condition), '巢穴数量', true)
      return Object.freeze({type, initial: assertBoolean(record.initial, 'initial'), condition})
    }
    case 'SpectrDistance': {
      assertAllowedKeys(record, ['type', 'spectr', 'countCondition', 'distanceCondition'], ['type', 'spectr', 'countCondition', 'distanceCondition'], 'rule.SpectrDistance')
      state.leaves += 1
      const countCondition = validateThreshold(validateEngineCondition(record.countCondition), '周围恒星数量', true)
      const distanceCondition = validateThreshold(validateEngineCondition(record.distanceCondition), '周围恒星距离', false)
      return Object.freeze({type, spectr: validateSpectr(record.spectr), countCondition, distanceCondition})
    }
    case 'Birth': {
      assertAllowedKeys(record, ['type'], ['type'], 'rule.Birth')
      state.leaves += 1
      return Object.freeze({type})
    }
    case 'XDistance': {
      assertAllowedKeys(record, ['type', 'all', 'condition'], ['type', 'all', 'condition'], 'rule.XDistance')
      state.leaves += 1
      return Object.freeze({type, all: assertBoolean(record.all, 'all'), condition: validateEngineCondition(record.condition)})
    }
    default:
      throw invalidInput('规则类型不在支持范围或与当前引擎版本不匹配')
  }
}

export function validateEngineRule(value: unknown): EngineRule {
  const state = {leaves: 0, nodes: 0}
  const rule = validateEngineRuleNode(value, 1, state)
  if (state.leaves === 0) throw invalidInput('规则至少需要一条叶子条件')
  if (state.leaves > MAX_RULE_LEAVES) throw invalidInput('单次规则最多包含 16 条叶子条件')
  return rule
}

export function cloneEngineRule(value: unknown): EngineRule {
  return validateEngineRule(value)
}

export function cloneConditionDraft(value: unknown): ConditionDraft {
  return validateConditionDraft(value)
}

// =============== 矿量汇总 ===============
// 说明：与上游 statVein 保持一致，min/max 为区间端点的乘积，avg 为组数、矿脉数与单矿量中点乘积。
export interface VeinComputationInput {
  readonly minGroup: number
  readonly maxGroup: number
  readonly minPatch: number
  readonly maxPatch: number
  readonly minAmount: number
  readonly maxAmount: number
}

export function computeVeinTotals(vein: VeinComputationInput): {minTotal: number; maxTotal: number; avgTotal: number} {
  const {minGroup, maxGroup, minPatch, maxPatch, minAmount, maxAmount} = vein
  const minTotal = minGroup * minPatch * minAmount
  const maxTotal = maxGroup * maxPatch * maxAmount
  const avgTotal = ((minGroup + maxGroup) * (minPatch + maxPatch) * (minAmount + maxAmount)) / 8
  if (!Number.isFinite(minTotal) || !Number.isFinite(maxTotal) || !Number.isFinite(avgTotal)) {
    throw new SeedFinderError('INVALID_RESULT', undefined, {stage: 'projection.veinTotals'})
  }
  if (!Number.isSafeInteger(minTotal) || !Number.isSafeInteger(maxTotal)) {
    throw new SeedFinderError('INVALID_RESULT', undefined, {stage: 'projection.veinTotalsSafeInteger'})
  }
  return {minTotal, maxTotal, avgTotal}
}

export function isSupportedEngineRule(value: unknown): value is EngineRule {
  try {
    validateEngineRule(value)
    return true
  } catch {
    return false
  }
}

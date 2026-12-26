// 页面与 MCP 区间搜索共用星系统计规则语法；旧规则仍由 rules.ts 校验，新增组合逐层严格校验。
import {compileRuleDraft, validateEngineRule, validateSeedParams, validateSeedRange} from './rules'
import type {EngineRule, RuleDraft, SeedParams, SpectrType} from './types'

export interface SearchGroup {
  draft: RuleDraft
  compare: 'Gte' | 'Eq' | 'Lte'
  count: number
  nearby?: {spectr: SpectrType; distance: number; count: number}
}
interface SearchPlanBase {
  mode: 'star' | 'galaxy'
  params: SeedParams
  start: number
  end: number
  seeds?: readonly number[]
}

export type SearchPlan = SearchPlanBase & (
  | {conditionGroups: SearchGroup[][]; combine?: never; groups?: never}
  | {conditionGroups?: never; combine: 'And' | 'Or'; groups: SearchGroup[]}
)

// 新档案使用外层且、内层或；旧档案的单一连接符可以无损映射到这两层。
export function searchGroupRows(plan: SearchPlan): SearchGroup[][] {
  if (plan.conditionGroups) return plan.conditionGroups
  return plan.combine === 'Or' ? [plan.groups] : plan.groups.map((group) => [group])
}

export const MAX_SEARCH_GROUPS = 16

export type SearchRule = EngineRule
  | {type: 'And' | 'Or' | 'CompositeAnd' | 'CompositeOr'; rules: SearchRule[]}
  | {type: 'Composite'; rule: SearchRule; condition: {type: SearchGroup['compare']; value: number}}

// Wiki 6.4：仅调整同级执行顺序，组合取最昂贵子项的优先级，不改变用户草稿。
export function priority(rule: SearchRule): number {
  if ('rules' in rule) return Math.max(...rule.rules.map(priority))
  if (rule.type === 'Composite') return priority(rule.rule)
  if (rule.type === 'GasCount') return rule.ice === undefined ? 32 : 41
  if (rule.type === 'VeinAmount') return rule.useActual ? 101 : 51
  return {
    Birth: 10, StarType: 11, BirthDistance: 12, XDistance: 13, SpectrDistance: 14,
    Luminosity: 20, Spectr: 21, DysonRadius: 22, PlanetCount: 30, SatelliteCount: 31,
    TidalLockCount: 33, PlanetInDysonCount: 34, ThemeId: 40, OceanType: 42,
    GasRate: 50, AverageVeinAmount: 51, HiveCount: 23,
  }[rule.type]
}

function ordered(a: SearchRule, b: SearchRule): number {
  return priority(a) - priority(b)
}

export const MAX_SEED_LIST_LENGTH = 1_000_000

// 连续区间档案的游标是种子值，列表档案的游标是去重排序后的下标。
export function scanBounds(plan: Pick<SearchPlan, 'seeds' | 'start' | 'end'>): {start: number; end: number} {
  return plan.seeds ? {start: 0, end: plan.seeds.length - 1} : {start: plan.start, end: plan.end}
}

// 旧档案把周围恒星条件单独存储，新档案统一按规则叶子编辑、编译和导出。
export function upgradeSearchGroup(group: SearchGroup): SearchGroup {
  const {nearby, draft, ...count} = group
  if (!nearby) return group
  return {...count, draft: {...draft, conditions: [...draft.conditions, {
    kind: 'SpectrDistance', spectr: nearby.spectr,
    distanceCondition: {type: 'Lte', value: nearby.distance},
    countCondition: {type: 'Gte', value: nearby.count},
  }]}}
}

export function compileSearch(plan: SearchPlan): SearchRule {
  validateSeedParams(plan.params)
  validateSeedRange({start: plan.start, end: plan.end})
  if (plan.seeds !== undefined) {
    if (!Array.isArray(plan.seeds) || !plan.seeds.length || plan.seeds.length > MAX_SEED_LIST_LENGTH
      || plan.seeds[0] !== plan.start || plan.seeds.at(-1) !== plan.end
      || plan.seeds.some((seed, i, list) => !Number.isInteger(seed) || (i > 0 && seed <= list[i - 1]))) {
      throw Error('种子列表必须包含 1 至 100 万个不重复、按升序排列的有效种子')
    }
  }
  const rows = searchGroupRows(plan)
  const groupCount = rows.reduce((total, row) => total + row.length, 0)
  if (!['star', 'galaxy'].includes(plan.mode) || (plan.conditionGroups === undefined && !['And', 'Or'].includes(plan.combine))
    || rows.some((row) => row.length === 0) || groupCount < 1 || groupCount > (plan.mode === 'star' ? 1 : MAX_SEARCH_GROUPS)) {
    throw Error('请检查搜索模式和条件组数')
  }
  const compileGroup = (group: SearchGroup): SearchRule => {
    const {count, compare} = group
    const rule = compileRuleDraft(upgradeSearchGroup(group).draft)
    if (plan.mode === 'star') return rule
    if (!Number.isInteger(count) || count < 0 || count > plan.params.starCount || !['Eq', 'Gte', 'Lte'].includes(compare)) {
      throw Error(`每组匹配数量应在 0 至 ${plan.params.starCount} 之间`)
    }
    return {type: 'Composite', rule, condition: {type: compare, value: count}}
  }
  const groups = rows.map((row): SearchRule => {
    const rules = row.map(compileGroup)
    return rules.length === 1 ? rules[0] : {type: 'CompositeOr', rules}
  })
  return groups.length === 1 ? groups[0] : {type: 'CompositeAnd', rules: groups}
}

function recordOf(value: unknown, label: string): Record<string, unknown> {
  if (!value || typeof value !== 'object' || Array.isArray(value)) throw Error(`${label} 必须为对象`)
  return value as Record<string, unknown>
}

function checkKeys(record: Record<string, unknown>, allowed: readonly string[], label: string): void {
  for (const key of Object.keys(record)) if (!allowed.includes(key)) throw Error(`${label} 含不支持的字段 ${key}`)
}

function finiteNumber(value: unknown, label: string): number {
  if (typeof value !== 'number' || !Number.isFinite(value)) throw Error(`${label} 必须为有限数字`)
  return value
}

function validateCondition(value: unknown, label: string, composite = false): {type: string; value: number | [number, number]} {
  const record = recordOf(value, label)
  checkKeys(record, ['type', 'value'], label)
  const type = record.type
  const allowed = composite ? ['Eq', 'Gte', 'Lte'] : ['Eq', 'Neq', 'Lt', 'Lte', 'Gt', 'Gte', 'Between', 'NotBetween']
  if (typeof type !== 'string' || !allowed.includes(type)) throw Error(`${label}.type 不在支持范围内`)
  if (type === 'Between' || type === 'NotBetween') {
    if (!Array.isArray(record.value) || record.value.length !== 2) throw Error(`${label}.value 必须为两个数字的数组`)
    const low = finiteNumber(record.value[0], label)
    const high = finiteNumber(record.value[1], label)
    if (low > high) throw Error(`${label}.value 最小值不能大于最大值`)
    return {type, value: [low, high]}
  }
  const numeric = finiteNumber(record.value, label)
  if (composite && (!Number.isInteger(numeric) || numeric < 0)) throw Error(`${label}.value 必须为非负整数`)
  return {type, value: numeric}
}

/** 运行时按优先级排序；编辑器导入时保留文件中的显示顺序。 */
export function validateSearchRule(value: unknown, preserveOrder = false): SearchRule {
  return validateSearchRuleNode(value, 1, {leaves: 0, composite: false, preserveOrder})
}

function validateSearchRuleNode(value: unknown, depth: number, state: {leaves: number; composite: boolean; preserveOrder: boolean}): SearchRule {
  const record = recordOf(value, 'rule')
  const type = record.type
  if (typeof type !== 'string' || !type) throw Error('rule.type 必须为非空字符串')
  if (type.startsWith('Composite')) state.composite = true
  // 统计规则允许外层且、内层或、单条计数，再进入恒星条件集的三层。
  const maxDepth = state.composite ? 6 : 3
  if (depth > maxDepth) throw Error('规则嵌套层数过多')
  const countLeaf = () => {
    state.leaves += 1
    if (state.leaves > (state.composite ? 256 : 16)) throw Error('规则叶节点数量超过上限')
  }
  if (type === 'And' || type === 'Or' || type === 'CompositeAnd' || type === 'CompositeOr') {
    checkKeys(record, ['type', 'rules'], 'rule')
    if (!Array.isArray(record.rules) || record.rules.length === 0 || record.rules.length > 16) throw Error('rule.rules 必须为 1 至 16 项的数组')
    const rules = record.rules.map((child) => validateSearchRuleNode(child, depth + 1, state))
    if (!state.preserveOrder) rules.sort(ordered)
    return {type, rules}
  }
  if (type === 'Composite') {
    checkKeys(record, ['type', 'rule', 'condition'], 'rule.Composite')
    const inner = validateSearchRuleNode(record.rule, depth + 1, state)
    const condition = validateCondition(record.condition, 'rule.Composite.condition', true) as {type: 'Eq' | 'Gte' | 'Lte'; value: number}
    return {type: 'Composite', rule: inner, condition}
  }
  countLeaf()
  return validateEngineRule(record) as SearchRule
}

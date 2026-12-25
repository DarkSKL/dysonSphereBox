// 页面与 MCP 区间搜索共用星系统计规则语法；旧规则仍由 rules.ts 校验，新增组合逐层严格校验。
import {compileRuleDraft, validateEngineRule, validateSeedParams, validateSeedRange} from './rules'
import type {EngineRule, RuleDraft, SeedParams, SpectrType} from './types'
import {SPECTR_TYPES} from './types'

export interface SearchGroup {
  draft: RuleDraft
  compare: 'Gte' | 'Eq' | 'Lte'
  count: number
  nearby?: {spectr: SpectrType; distance: number; count: number}
}
export interface SearchPlan {
  mode: 'star' | 'galaxy'
  params: SeedParams
  start: number
  end: number
  combine: 'And' | 'Or'
  groups: SearchGroup[]
}

type Distance = {
  type: 'SpectrDistance'
  spectr: SpectrType
  distanceCondition: {type: 'Lte'; value: number}
  countCondition: {type: 'Gte'; value: number}
}
export type SearchRule = EngineRule | Distance
  | {type: 'And' | 'Or' | 'CompositeAnd' | 'CompositeOr'; rules: SearchRule[]}
  | {type: 'Composite'; rule: SearchRule; condition: {type: SearchGroup['compare']; value: number}}

// Wiki 6.4：仅调整同级执行顺序，组合取最昂贵子项的优先级，不改变用户草稿。
export function priority(rule: SearchRule): number {
  if ('rules' in rule) return Math.max(...rule.rules.map(priority))
  if (rule.type === 'Composite') return priority(rule.rule)
  if (rule.type === 'GasCount') return rule.ice === undefined ? 32 : 41
  return {
    Birth: 10, StarType: 11, BirthDistance: 12, XDistance: 13, SpectrDistance: 14,
    Luminosity: 20, Spectr: 21, DysonRadius: 22, PlanetCount: 30, SatelliteCount: 31,
    TidalLockCount: 33, PlanetInDysonCount: 34, ThemeId: 40, OceanType: 42,
    GasRate: 50, AverageVeinAmount: 51,
  }[rule.type]
}

function ordered(a: SearchRule, b: SearchRule): number {
  return priority(a) - priority(b)
}

export function compileSearch(plan: SearchPlan): SearchRule {
  validateSeedParams(plan.params)
  validateSeedRange({start: plan.start, end: plan.end})
  if (!['star', 'galaxy'].includes(plan.mode) || !['And', 'Or'].includes(plan.combine)
    || !plan.groups.length || plan.groups.length > (plan.mode === 'star' ? 1 : 16)) throw Error('请检查搜索模式和条件组数')
  const groups = plan.groups.map((group): SearchRule => {
    const {draft, nearby, count, compare} = group
    const rules: SearchRule[] = []
    if (draft.conditions.length || !nearby) {
      const compiled = compileRuleDraft(draft)
      if ('rules' in compiled) rules.push(...compiled.rules)
      else rules.push(compiled)
    }
    if (nearby) {
      if (!SPECTR_TYPES.includes(nearby.spectr) || !Number.isFinite(nearby.distance) || nearby.distance <= 0
        || !Number.isInteger(nearby.count) || nearby.count < 1 || nearby.count > plan.params.starCount
        || !['And', 'Or'].includes(draft.combine)) throw Error('请检查周围恒星的光谱、距离与数量')
      rules.push({type: 'SpectrDistance', spectr: nearby.spectr, distanceCondition: {type: 'Lte', value: nearby.distance},
        countCondition: {type: 'Gte', value: nearby.count}})
    }
    const rule: SearchRule = rules.length === 1 ? rules[0] : {type: draft.combine, rules: rules.sort(ordered)}
    if (plan.mode === 'star') return rule
    if (!Number.isInteger(count) || count < 0 || count > plan.params.starCount || !['Eq', 'Gte', 'Lte'].includes(compare)) {
      throw Error(`每组匹配数量应在 0 至 ${plan.params.starCount} 之间`)
    }
    return {type: 'Composite', rule, condition: {type: compare, value: count}}
  })
  return groups.length === 1 ? groups[0] : {type: plan.combine === 'And' ? 'CompositeAnd' : 'CompositeOr', rules: groups.sort(ordered)}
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

/** 校验 MCP/桥接传入的完整规则；支持前端新增的 Composite 统计与 SpectrDistance 周围恒星规则。 */
export function validateSearchRule(value: unknown, depth = 1, state = {leaves: 0, composite: false}): SearchRule {
  const record = recordOf(value, 'rule')
  const type = record.type
  if (typeof type !== 'string' || !type) throw Error('rule.type 必须为非空字符串')
  if (type.startsWith('Composite')) state.composite = true
  const maxDepth = state.composite ? 5 : 3
  if (depth > maxDepth) throw Error('规则嵌套层数过多')
  const countLeaf = () => {
    state.leaves += 1
    if (state.leaves > (state.composite ? 256 : 16)) throw Error('规则叶节点数量超过上限')
  }
  if (type === 'And' || type === 'Or' || type === 'CompositeAnd' || type === 'CompositeOr') {
    checkKeys(record, ['type', 'rules'], 'rule')
    if (!Array.isArray(record.rules) || record.rules.length === 0 || record.rules.length > 16) throw Error('rule.rules 必须为 1 至 16 项的数组')
    const rules = record.rules.map((child) => validateSearchRule(child, depth + 1, state))
    rules.sort(ordered)
    return {type, rules}
  }
  if (type === 'Composite') {
    checkKeys(record, ['type', 'rule', 'condition'], 'rule.Composite')
    const inner = validateSearchRule(record.rule, depth + 1, state)
    const condition = validateCondition(record.condition, 'rule.Composite.condition', true) as {type: 'Eq' | 'Gte' | 'Lte'; value: number}
    return {type: 'Composite', rule: inner, condition}
  }
  if (type === 'SpectrDistance') {
    checkKeys(record, ['type', 'spectr', 'countCondition', 'distanceCondition'], 'rule.SpectrDistance')
    if (typeof record.spectr !== 'string' || !SPECTR_TYPES.includes(record.spectr as SpectrType)) throw Error('rule.SpectrDistance.spectr 不在支持范围内')
    const countCondition = validateCondition(record.countCondition, 'rule.SpectrDistance.countCondition') as {type: 'Gte'; value: number}
    const distanceCondition = validateCondition(record.distanceCondition, 'rule.SpectrDistance.distanceCondition') as {type: 'Lte'; value: number}
    countLeaf()
    return {type: 'SpectrDistance', spectr: record.spectr as SpectrType, countCondition, distanceCondition}
  }
  countLeaf()
  return validateEngineRule(record) as SearchRule
}

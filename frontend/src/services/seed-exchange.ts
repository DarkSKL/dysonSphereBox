// 职责：在搜索规则草稿、引擎 JSON 和种子列表文件之间转换。
// 使用：地图种子的扫描面板导入、导出时调用；边界：不修改档案或启动扫描。
import {
  MAX_SEED_LIST_LENGTH, formatSeed, isPlainRecord, parseSeedText, validateSearchRule,
  type ConditionDraft, type EngineCondition, type RuleDraft, type RuleDraftNode, type SearchGroup, type SearchPlan, type SearchRule,
} from '../packages/DSP-Seed-Finder/index'

const FILE_LIMIT = 10 * 1024 * 1024
const RULE_FORMAT = 'dsbox-seed-rules-v1'

export async function readSeedFiles(files: readonly File[]): Promise<number[]> {
  if (files.reduce((bytes, file) => bytes + file.size, 0) > FILE_LIMIT) throw Error('种子列表文件合计不能超过 10 MiB')
  const seeds = new Set<number>()
  for (const file of files) {
    const extension = file.name.split('.').at(-1)?.toLowerCase()
    if (extension !== 'txt' && extension !== 'csv' && extension !== 'tsv') throw Error('请选择 TXT、CSV 或 TSV 文件')
    const delimiter = extension === 'csv' ? ',' : extension === 'tsv' ? '\t' : null
    const lines = (await file.text()).split(/\r\n?|\n/)
    let first = true
    for (const [index, raw] of lines.entries()) {
      if (!raw.trim()) continue
      const cell = (delimiter ? raw.split(delimiter, 1)[0] : raw).trim().replace(/^"([^"]*)"$/, '$1').trim()
      const header = first && delimiter && /^(?:seeds?|seed[_ ]?(?:code|id)|种子(?:号|编号)?|地图种子)$/i.test(cell)
      first = false
      if (header) continue
      try {
        seeds.add(parseSeedText(cell))
      } catch {
        throw Error(`${file.name} 第 ${index + 1} 行的种子无效（应为 1–8 位数字）`)
      }
      if (seeds.size > MAX_SEED_LIST_LENGTH) throw Error('种子列表去重后不能超过 100 万个')
    }
  }
  if (!seeds.size) throw Error('没有可扫描的种子')
  return [...seeds].sort((a, b) => a - b)
}

export function seedListText(seeds: readonly number[]): string {
  return seeds.map(formatSeed).join('\r\n') + '\r\n'
}

export function exportSeedRule(mode: SearchPlan['mode'], rule: SearchRule): object {
  return {format: RULE_FORMAT, mode, rule}
}

// 上游示例的冰巨星选项允许 null；客户端用缺省字段表达相同含义。
function normalizeUpstreamRule(value: unknown, depth = 1): unknown {
  if (!isPlainRecord(value) || depth > 6) return value
  if (Array.isArray(value.rules) && value.rules.length <= 16) {
    return {...value, rules: value.rules.map((child) => normalizeUpstreamRule(child, depth + 1))}
  }
  if (value.type === 'Composite') return {...value, rule: normalizeUpstreamRule(value.rule, depth + 1)}
  if (value.type === 'GasCount' && value.ice === null) {
    const {ice: _, ...rule} = value
    return rule
  }
  return value
}

function draftCondition(condition: EngineCondition, oil = false): ConditionDraft {
  const factor = oil ? 25_000 : 1
  if (typeof condition.value !== 'number' && (condition.type === 'Between' || condition.type === 'NotBetween')) {
    const [min, max] = condition.value
    return {type: condition.type, min: min / factor, max: max / factor}
  }
  if (typeof condition.value !== 'number' || condition.type === 'Between' || condition.type === 'NotBetween') {
    throw Error('规则比较符与阈值格式不一致')
  }
  return {type: condition.type, value: condition.value / factor}
}

function ruleNode(rule: SearchRule): RuleDraftNode {
  switch (rule.type) {
    case 'And':
    case 'Or':
      return {combine: rule.type, conditions: rule.rules.map(ruleNode)}
    case 'Composite':
    case 'CompositeAnd':
    case 'CompositeOr':
      throw Error('星系数量统计只能放在规则顶层')
    case 'Birth':
      return {kind: rule.type}
    case 'StarType':
      return {kind: rule.type, starTypes: rule.starType}
    case 'Spectr':
      return {kind: rule.type, spectrs: rule.spectr}
    case 'SpectrDistance':
      return {kind: rule.type, spectr: rule.spectr, countCondition: draftCondition(rule.countCondition),
        distanceCondition: draftCondition(rule.distanceCondition)}
    case 'AverageVeinAmount':
    case 'VeinAmount':
      return {kind: rule.type === 'VeinAmount' && rule.useActual ? 'VeinAmount' : 'AverageVeinAmount',
        vein: rule.vein, condition: draftCondition(rule.condition, rule.vein === 'Oil')}
    case 'GasCount':
      return {kind: rule.type, iceMode: rule.ice === undefined ? 'all' : rule.ice ? 'ice' : 'nonIce',
        condition: draftCondition(rule.condition)}
    case 'PlanetCount':
      return {kind: rule.type, excludeGiant: rule.excludeGiant, condition: draftCondition(rule.condition)}
    case 'PlanetInDysonCount':
      return {kind: rule.type, includeGiant: rule.includeGiant, condition: draftCondition(rule.condition)}
    case 'GasRate':
      return {kind: rule.type, gasType: rule.gasType, condition: draftCondition(rule.condition)}
    case 'OceanType':
      return {kind: rule.type, oceanType: rule.oceanType}
    case 'ThemeId':
      return {kind: rule.type, themeIds: rule.themeIds, negate: rule.negate ?? false}
    case 'XDistance':
      return {kind: rule.type, all: rule.all, condition: draftCondition(rule.condition)}
    case 'HiveCount':
      return {kind: rule.type, initial: rule.initial, condition: draftCondition(rule.condition)}
    case 'Luminosity':
    case 'DysonRadius':
    case 'BirthDistance':
    case 'SatelliteCount':
    case 'TidalLockCount':
      return {kind: rule.type, condition: draftCondition(rule.condition)}
  }
}

function ruleDraft(rule: SearchRule): RuleDraft {
  const node = ruleNode(rule)
  return 'conditions' in node ? node : {combine: 'And', conditions: [node]}
}

export async function readSeedRule(file: File, mode: SearchPlan['mode']): Promise<{conditionGroups: SearchGroup[][]}> {
  if (file.size > FILE_LIMIT) throw Error('规则 JSON 不能超过 10 MiB')
  const data: unknown = JSON.parse((await file.text()).replace(/^\uFEFF/, ''))
  if (!isPlainRecord(data)) throw Error('请选择包含规则对象的 JSON 文件')
  let rawRule: unknown = data
  if ('format' in data) {
    if (data.format !== RULE_FORMAT) throw Error('规则文件版本不受支持')
    if (data.mode !== mode) throw Error(`请在「${data.mode === 'galaxy' ? '找星系' : '找恒星'}」中导入该规则`)
    rawRule = data.rule
  } else if ('engineGalaxyRule' in data || 'engineStarRule' in data) {
    rawRule = mode === 'galaxy' ? data.engineGalaxyRule : data.engineStarRule
  }
  const rule = validateSearchRule(normalizeUpstreamRule(rawRule), true)
  if (mode === 'star') return {conditionGroups: [[{draft: ruleDraft(rule), compare: 'Gte', count: 1}]]}
  const rows = rule.type === 'CompositeAnd' ? rule.rules : [rule]
  const conditionGroups = rows.map((row) => {
    const alternatives = row.type === 'CompositeOr' ? row.rules : [row]
    return alternatives.map((group): SearchGroup => {
      if (group.type !== 'Composite') throw Error('找星系规则需要按「块之间且、块内或」组合恒星数量条件')
      return {draft: ruleDraft(group.rule), compare: group.condition.type, count: group.condition.value}
    })
  })
  return {conditionGroups}
}

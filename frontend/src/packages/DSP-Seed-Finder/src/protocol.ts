// 文件职责：定义主线程与 Worker 之间的严格消息契约，并运行时校验请求、回包与投影星图。
// 使用：调度器、Worker 入口与测试通过 parseMainMessage / parseWorkerMessage 双向校验消息。
// 边界：只做结构与范围校验，不执行规则计算、不访问 DOM 或保存任务状态。

import {
  SeedFinderError,
  errorFromInfo,
  isSeedFinderErrorCode,
} from './errors'
import {
  assertAllowedKeys,
  assertFiniteNumber,
  assertRecord,
  computeVeinTotals,
  isPlainRecord,
  validateBatchSize,
  validateEngineRule,
  validateSeedParams,
  validateSeedQueryInput,
} from './rules'
import {
  ENGINE_VERSION,
  PROTOCOL_VERSION,
  RULE_VERSION,
} from './version'
import {
  GAS_TYPES,
  MAX_BATCH_SIZE,
  MAX_RANGE_LENGTH,
  MAX_SEED_VALUE,
  OCEAN_TYPES,
  PLANET_TYPES,
  SPECTR_TYPES,
  STAR_TYPES,
  VEIN_TYPES,
  type EngineRule,
  type GalaxyView,
  type GasItemId,
  type GasView,
  type OceanItemId,
  type PlanetView,
  type SeedFinderErrorInfo,
  type SeedParams,
  type SeedQueryInput,
  type SeedRange,
  type SearchHit,
  type StarFilterResult,
  type StarView,
  type ThemeView,
  type VeinSummary,
  type VeinView,
} from './types'

const REQUEST_ID_PATTERN = /^[A-Za-z0-9:_-]{1,80}$/
const STAGE_PATTERN = /^[A-Za-z0-9._:-]{1,80}$/
const PLANET_TYPE_SET = new Set<string>(PLANET_TYPES)
const STAR_TYPE_SET = new Set<string>(STAR_TYPES)
const SPECTR_TYPE_SET = new Set<string>(SPECTR_TYPES)
const VEIN_TYPE_SET = new Set<string>(VEIN_TYPES)
const RESOURCE_VEIN_SET = new Set<string>(VEIN_TYPES.filter((vein) => vein !== 'None'))
const GAS_ITEM_SET = new Set<number>(Object.values(GAS_TYPES))
const OCEAN_ITEM_SET = new Set<number>(Object.values(OCEAN_TYPES))

// =============== 消息类型 ===============
export interface MessageBase {
  readonly protocolVersion: number
  readonly engineVersion: string
  readonly generation: number
  readonly requestId: string
  readonly kind: string
}

export interface BatchRange {
  readonly start: number
  readonly endExclusive: number
}

export interface InitMessage extends MessageBase {
  readonly kind: 'init'
}

export interface GenerateMessage extends MessageBase {
  readonly kind: 'generate'
  readonly input: SeedQueryInput
}

export interface SearchStarMessage extends MessageBase {
  readonly kind: 'searchStar'
  readonly input: SeedQueryInput
  readonly rule: EngineRule
}

export interface StartMessage extends MessageBase {
  readonly kind: 'start'
  readonly taskId: number
  readonly range: BatchRange
  readonly params: SeedParams
  readonly rule: EngineRule
  readonly batchSize: number
}

export interface NextMessage extends MessageBase {
  readonly kind: 'next'
  readonly taskId: number
  readonly batchId: number
  readonly range: BatchRange
}

export interface EndMessage extends MessageBase {
  readonly kind: 'end'
  readonly taskId: number
  readonly batchId: number
}

export type MainMessage =
  | InitMessage
  | GenerateMessage
  | SearchStarMessage
  | StartMessage
  | NextMessage
  | EndMessage

export interface ReadyMessage extends MessageBase {
  readonly kind: 'ready'
  readonly ruleVersion: number
}

export interface GenerateResultMessage extends MessageBase {
  readonly kind: 'result'
  readonly operation: 'generate'
  readonly data: GalaxyView
}

export interface SearchResultMessage extends MessageBase {
  readonly kind: 'result'
  readonly operation: 'searchStar'
  readonly data: StarFilterResult
}

export type ResultMessage = GenerateResultMessage | SearchResultMessage

export interface BatchMessage extends MessageBase {
  readonly kind: 'batch'
  readonly taskId: number
  readonly batchId: number
  readonly range: BatchRange
  readonly hits: readonly SearchHit[]
}

export interface EndedMessage extends MessageBase {
  readonly kind: 'ended'
  readonly taskId: number
  readonly batchId: number
}

export interface ErrorMessage extends MessageBase {
  readonly kind: 'error'
  readonly error: SeedFinderErrorInfo
}

export type WorkerMessage =
  | ReadyMessage
  | ResultMessage
  | BatchMessage
  | EndedMessage
  | ErrorMessage

// =============== 公共字段校验 ===============
function parseBase(value: unknown, allowedKinds: readonly string[]): {record: Record<string, unknown>; kind: string} {
  const record = assertRecord(value, 'message', 'INVALID_RESULT')
  if (record.protocolVersion !== PROTOCOL_VERSION || record.engineVersion !== ENGINE_VERSION) {
    throw new SeedFinderError('VERSION_MISMATCH', undefined, {stage: 'message.version'})
  }
  if (typeof record.kind !== 'string' || !allowedKinds.includes(record.kind)) {
    throw new SeedFinderError('INVALID_RESULT', undefined, {stage: 'message.kind'})
  }
  if (typeof record.requestId !== 'string' || !REQUEST_ID_PATTERN.test(record.requestId)) {
    throw new SeedFinderError('INVALID_RESULT', undefined, {stage: 'message.requestId'})
  }
  const generation = assertFiniteNumber(record.generation, 'message.generation', 'INVALID_RESULT', {min: 1, integer: true})
  if (generation > Number.MAX_SAFE_INTEGER) {
    throw new SeedFinderError('INVALID_RESULT', undefined, {stage: 'message.generation'})
  }
  return {record, kind: record.kind}
}

function parseIds(record: Record<string, unknown>): {taskId: number; batchId: number} {
  const taskId = assertFiniteNumber(record.taskId, 'message.taskId', 'INVALID_RESULT', {min: 1, integer: true})
  const batchId = assertFiniteNumber(record.batchId, 'message.batchId', 'INVALID_RESULT', {min: 1, integer: true})
  return {taskId, batchId}
}

export function validateBatchRange(value: unknown, label = 'range'): BatchRange {
  const record = assertRecord(value, label, 'INVALID_RESULT')
  assertAllowedKeys(record, ['start', 'endExclusive'], ['start', 'endExclusive'], label, 'INVALID_RESULT')
  const start = assertFiniteNumber(record.start, `${label}.start`, 'INVALID_RESULT', {min: 0, max: MAX_SEED_VALUE, integer: true})
  const endExclusive = assertFiniteNumber(record.endExclusive, `${label}.endExclusive`, 'INVALID_RESULT', {min: 1, max: MAX_SEED_VALUE + 1, integer: true})
  if (endExclusive <= start || endExclusive - start > MAX_RANGE_LENGTH) {
    throw new SeedFinderError('INVALID_RESULT', undefined, {stage: label})
  }
  return Object.freeze({start, endExclusive})
}

// =============== 主线程消息校验 ===============
export function parseMainMessage(value: unknown): MainMessage {
  const allowedKinds = ['init', 'generate', 'searchStar', 'start', 'next', 'end'] as const
  const {record, kind} = parseBase(value, allowedKinds)
  switch (kind) {
    case 'init': {
      assertAllowedKeys(record, ['protocolVersion', 'engineVersion', 'generation', 'requestId', 'kind'], ['protocolVersion', 'engineVersion', 'generation', 'requestId', 'kind'], 'message.init', 'INVALID_INPUT')
      return record as unknown as InitMessage
    }
    case 'generate': {
      assertAllowedKeys(record, ['protocolVersion', 'engineVersion', 'generation', 'requestId', 'kind', 'input'], ['protocolVersion', 'engineVersion', 'generation', 'requestId', 'kind', 'input'], 'message.generate', 'INVALID_INPUT')
      const input = validateSeedQueryInput(record.input, 'INVALID_INPUT')
      return Object.freeze({...record, input} as unknown as GenerateMessage)
    }
    case 'searchStar': {
      assertAllowedKeys(record, ['protocolVersion', 'engineVersion', 'generation', 'requestId', 'kind', 'input', 'rule'], ['protocolVersion', 'engineVersion', 'generation', 'requestId', 'kind', 'input', 'rule'], 'message.searchStar', 'INVALID_INPUT')
      const input = validateSeedQueryInput(record.input, 'INVALID_INPUT')
      const rule = validateEngineRule(record.rule)
      return Object.freeze({...record, input, rule} as unknown as SearchStarMessage)
    }
    case 'start': {
      assertAllowedKeys(record, ['protocolVersion', 'engineVersion', 'generation', 'requestId', 'kind', 'taskId', 'range', 'params', 'rule', 'batchSize'], ['protocolVersion', 'engineVersion', 'generation', 'requestId', 'kind', 'taskId', 'range', 'params', 'rule', 'batchSize'], 'message.start', 'INVALID_INPUT')
      const taskId = assertFiniteNumber(record.taskId, 'message.taskId', 'INVALID_INPUT', {min: 1, integer: true})
      const rangeRecord = assertRecord(record.range, 'message.start.range', 'INVALID_INPUT')
      assertAllowedKeys(rangeRecord, ['start', 'endExclusive'], ['start', 'endExclusive'], 'message.start.range', 'INVALID_INPUT')
      const rangeStart = assertFiniteNumber(rangeRecord.start, 'message.start.range.start', 'INVALID_INPUT', {min: 0, max: MAX_SEED_VALUE, integer: true})
      const rangeEnd = assertFiniteNumber(rangeRecord.endExclusive, 'message.start.range.endExclusive', 'INVALID_INPUT', {min: 1, max: MAX_SEED_VALUE + 1, integer: true})
      if (rangeEnd <= rangeStart || rangeEnd - rangeStart > MAX_RANGE_LENGTH) throw new SeedFinderError('INVALID_INPUT', undefined, {stage: 'message.start.range'})
      const range = Object.freeze({start: rangeStart, endExclusive: rangeEnd})
      const params = validateSeedParams(record.params, 'INVALID_INPUT')
      const rule = validateEngineRule(record.rule)
      const batchSize = validateBatchSize(record.batchSize)
      return Object.freeze({...record, taskId, range, params, rule, batchSize} as unknown as StartMessage)
    }
    case 'next': {
      assertAllowedKeys(record, ['protocolVersion', 'engineVersion', 'generation', 'requestId', 'kind', 'taskId', 'batchId', 'range'], ['protocolVersion', 'engineVersion', 'generation', 'requestId', 'kind', 'taskId', 'batchId', 'range'], 'message.next', 'INVALID_INPUT')
      const {taskId, batchId} = parseIdsWithCode(record, 'INVALID_INPUT')
      const range = validateBatchRangeWithCode(record.range, 'message.next.range', 'INVALID_INPUT')
      return Object.freeze({...record, taskId, batchId, range} as unknown as NextMessage)
    }
    case 'end': {
      assertAllowedKeys(record, ['protocolVersion', 'engineVersion', 'generation', 'requestId', 'kind', 'taskId', 'batchId'], ['protocolVersion', 'engineVersion', 'generation', 'requestId', 'kind', 'taskId', 'batchId'], 'message.end', 'INVALID_INPUT')
      const {taskId, batchId} = parseIdsWithCode(record, 'INVALID_INPUT')
      return Object.freeze({...record, taskId, batchId} as unknown as EndMessage)
    }
    default:
      throw new SeedFinderError('INVALID_INPUT', undefined, {stage: 'message.kind'})
  }
}

function parseIdsWithCode(record: Record<string, unknown>, code: 'INVALID_INPUT' | 'INVALID_RESULT'): {taskId: number; batchId: number} {
  const taskId = assertFiniteNumber(record.taskId, 'message.taskId', code, {min: 1, integer: true})
  const batchId = assertFiniteNumber(record.batchId, 'message.batchId', code, {min: 1, integer: true})
  return {taskId, batchId}
}

function validateBatchRangeWithCode(value: unknown, label: string, code: 'INVALID_INPUT' | 'INVALID_RESULT'): BatchRange {
  const record = assertRecord(value, label, code)
  assertAllowedKeys(record, ['start', 'endExclusive'], ['start', 'endExclusive'], label, code)
  const start = assertFiniteNumber(record.start, `${label}.start`, code, {min: 0, max: MAX_SEED_VALUE, integer: true})
  const endExclusive = assertFiniteNumber(record.endExclusive, `${label}.endExclusive`, code, {min: 1, max: MAX_SEED_VALUE + 1, integer: true})
  if (endExclusive <= start || endExclusive - start > MAX_RANGE_LENGTH) throw new SeedFinderError(code, undefined, {stage: label})
  return Object.freeze({start, endExclusive})
}

// =============== 投影结果校验 ===============
function validateBoundedString(value: unknown, label: string, maxLength: number, allowEmpty = false): string {
  if (typeof value !== 'string' || value.length > maxLength || (!allowEmpty && value.length === 0)) {
    throw new SeedFinderError('INVALID_RESULT', undefined, {stage: label})
  }
  if (/[\u0000-\u0008\u000b\u000c\u000e-\u001f]/.test(value)) {
    throw new SeedFinderError('INVALID_RESULT', undefined, {stage: label})
  }
  return value
}

function validateTheme(value: unknown): ThemeView {
  const record = assertRecord(value, 'theme', 'INVALID_RESULT')
  assertAllowedKeys(record, ['id', 'name', 'wind', 'waterItemId'], ['id', 'name', 'wind', 'waterItemId'], 'theme', 'INVALID_RESULT')
  const id = assertFiniteNumber(record.id, 'theme.id', 'INVALID_RESULT', {min: 1, max: 25, integer: true})
  const name = validateBoundedString(record.name, 'theme.name', 64)
  const wind = assertFiniteNumber(record.wind, 'theme.wind', 'INVALID_RESULT')
  const waterItemId = assertFiniteNumber(record.waterItemId, 'theme.waterItemId', 'INVALID_RESULT', {integer: true})
  if (!OCEAN_ITEM_SET.has(waterItemId)) throw new SeedFinderError('INVALID_RESULT', undefined, {stage: 'theme.waterItemId'})
  return {id, name, wind, waterItemId}
}

function validateVein(value: unknown): VeinView {
  const record = assertRecord(value, 'vein', 'INVALID_RESULT')
  assertAllowedKeys(record, ['veinType', 'minGroup', 'maxGroup', 'minPatch', 'maxPatch', 'minAmount', 'maxAmount', 'minTotal', 'maxTotal', 'avgTotal'], ['veinType', 'minGroup', 'maxGroup', 'minPatch', 'maxPatch', 'minAmount', 'maxAmount', 'minTotal', 'maxTotal', 'avgTotal'], 'vein', 'INVALID_RESULT')
  if (typeof record.veinType !== 'string' || !RESOURCE_VEIN_SET.has(record.veinType)) {
    throw new SeedFinderError('INVALID_RESULT', undefined, {stage: 'vein.veinType'})
  }
  const minGroup = assertFiniteNumber(record.minGroup, 'vein.minGroup', 'INVALID_RESULT', {min: 0, integer: true})
  const maxGroup = assertFiniteNumber(record.maxGroup, 'vein.maxGroup', 'INVALID_RESULT', {min: 0, integer: true})
  const minPatch = assertFiniteNumber(record.minPatch, 'vein.minPatch', 'INVALID_RESULT', {min: 0, integer: true})
  const maxPatch = assertFiniteNumber(record.maxPatch, 'vein.maxPatch', 'INVALID_RESULT', {min: 0, integer: true})
  const minAmount = assertFiniteNumber(record.minAmount, 'vein.minAmount', 'INVALID_RESULT', {min: 0, integer: true})
  const maxAmount = assertFiniteNumber(record.maxAmount, 'vein.maxAmount', 'INVALID_RESULT', {min: 0, integer: true})
  if (minGroup > maxGroup || minPatch > maxPatch || minAmount > maxAmount) {
    throw new SeedFinderError('INVALID_RESULT', undefined, {stage: 'vein.range'})
  }
  const minTotal = assertFiniteNumber(record.minTotal, 'vein.minTotal', 'INVALID_RESULT', {min: 0})
  const maxTotal = assertFiniteNumber(record.maxTotal, 'vein.maxTotal', 'INVALID_RESULT', {min: 0})
  const avgTotal = assertFiniteNumber(record.avgTotal, 'vein.avgTotal', 'INVALID_RESULT', {min: 0})
  const expected = computeVeinTotals({minGroup, maxGroup, minPatch, maxPatch, minAmount, maxAmount})
  if (minTotal !== expected.minTotal || maxTotal !== expected.maxTotal || Math.abs(avgTotal - expected.avgTotal) > 1e-6 * Math.max(1, Math.abs(expected.avgTotal))) {
    throw new SeedFinderError('INVALID_RESULT', undefined, {stage: 'vein.totals'})
  }
  return {
    veinType: record.veinType as VeinView['veinType'],
    minGroup, maxGroup, minPatch, maxPatch, minAmount, maxAmount,
    minTotal, maxTotal, avgTotal,
  }
}

function validateGas(value: unknown): GasView {
  const record = assertRecord(value, 'gas', 'INVALID_RESULT')
  assertAllowedKeys(record, ['gasType', 'rate'], ['gasType', 'rate'], 'gas', 'INVALID_RESULT')
  const gasType = assertFiniteNumber(record.gasType, 'gas.gasType', 'INVALID_RESULT', {integer: true})
  if (!GAS_ITEM_SET.has(gasType)) throw new SeedFinderError('INVALID_RESULT', undefined, {stage: 'gas.gasType'})
  const rate = assertFiniteNumber(record.rate, 'gas.rate', 'INVALID_RESULT', {min: 0})
  return {gasType: gasType as GasItemId, rate}
}

function validatePlanet(value: unknown, expectedIndex: number, planetCount: number): PlanetView {
  const record = assertRecord(value, 'planet', 'INVALID_RESULT')
  assertAllowedKeys(record, [
    'index', 'orbitAround', 'orbitIndex', 'orbitRadius', 'orbitInclination', 'orbitLongitude',
    'orbitalPeriod', 'orbitPhase', 'obliquity', 'rotationPeriod', 'rotationPhase',
    'type', 'luminosity', 'theme', 'veins', 'gases',
  ], [
    'index', 'orbitAround', 'orbitIndex', 'orbitRadius', 'orbitInclination', 'orbitLongitude',
    'orbitalPeriod', 'orbitPhase', 'obliquity', 'rotationPeriod', 'rotationPhase',
    'type', 'luminosity', 'theme', 'veins', 'gases',
  ], 'planet', 'INVALID_RESULT')
  const index = assertFiniteNumber(record.index, 'planet.index', 'INVALID_RESULT', {min: 0, integer: true})
  if (index !== expectedIndex) throw new SeedFinderError('INVALID_RESULT', undefined, {stage: 'planet.index'})
  let orbitAround: number | null = null
  if (record.orbitAround !== null) {
    orbitAround = assertFiniteNumber(record.orbitAround, 'planet.orbitAround', 'INVALID_RESULT', {min: 0, integer: true})
    if (orbitAround >= planetCount) throw new SeedFinderError('INVALID_RESULT', undefined, {stage: 'planet.orbitAround'})
  }
  const orbitIndex = assertFiniteNumber(record.orbitIndex, 'planet.orbitIndex', 'INVALID_RESULT', {min: 0, integer: true})
  const orbitRadius = assertFiniteNumber(record.orbitRadius, 'planet.orbitRadius', 'INVALID_RESULT')
  const orbitInclination = assertFiniteNumber(record.orbitInclination, 'planet.orbitInclination', 'INVALID_RESULT')
  const orbitLongitude = assertFiniteNumber(record.orbitLongitude, 'planet.orbitLongitude', 'INVALID_RESULT')
  const orbitalPeriod = assertFiniteNumber(record.orbitalPeriod, 'planet.orbitalPeriod', 'INVALID_RESULT')
  const orbitPhase = assertFiniteNumber(record.orbitPhase, 'planet.orbitPhase', 'INVALID_RESULT')
  const obliquity = assertFiniteNumber(record.obliquity, 'planet.obliquity', 'INVALID_RESULT')
  const rotationPeriod = assertFiniteNumber(record.rotationPeriod, 'planet.rotationPeriod', 'INVALID_RESULT')
  const rotationPhase = assertFiniteNumber(record.rotationPhase, 'planet.rotationPhase', 'INVALID_RESULT')
  if (typeof record.type !== 'string' || !PLANET_TYPE_SET.has(record.type)) {
    throw new SeedFinderError('INVALID_RESULT', undefined, {stage: 'planet.type'})
  }
  const luminosity = assertFiniteNumber(record.luminosity, 'planet.luminosity', 'INVALID_RESULT')
  const theme = validateTheme(record.theme)
  if (!Array.isArray(record.veins) || record.veins.length > 16) throw new SeedFinderError('INVALID_RESULT', undefined, {stage: 'planet.veins'})
  const veins = record.veins.map(validateVein)
  if (!Array.isArray(record.gases) || record.gases.length > 4) throw new SeedFinderError('INVALID_RESULT', undefined, {stage: 'planet.gases'})
  const gases = record.gases.map(validateGas)
  if (new Set(gases.map((gas) => gas.gasType)).size !== gases.length) {
    throw new SeedFinderError('INVALID_RESULT', undefined, {stage: 'planet.gases.duplicate'})
  }
  return {
    index, orbitAround, orbitIndex, orbitRadius, orbitInclination, orbitLongitude,
    orbitalPeriod, orbitPhase, obliquity, rotationPeriod, rotationPhase,
    type: record.type as PlanetView['type'], luminosity, theme, veins, gases,
  }
}

function validateVeinSummary(value: unknown, label: string): VeinSummary {
  const record = assertRecord(value, label, 'INVALID_RESULT')
  assertAllowedKeys(record, ['veinType', 'min', 'avg', 'max'], ['veinType', 'min', 'avg', 'max'], label, 'INVALID_RESULT')
  if (typeof record.veinType !== 'string' || !RESOURCE_VEIN_SET.has(record.veinType)) {
    throw new SeedFinderError('INVALID_RESULT', undefined, {stage: `${label}.veinType`})
  }
  const min = assertFiniteNumber(record.min, `${label}.min`, 'INVALID_RESULT', {min: 0})
  const avg = assertFiniteNumber(record.avg, `${label}.avg`, 'INVALID_RESULT', {min: 0})
  const max = assertFiniteNumber(record.max, `${label}.max`, 'INVALID_RESULT', {min: 0})
  if (min > max || avg < min - 1e-6 || avg > max + 1e-6) {
    throw new SeedFinderError('INVALID_RESULT', undefined, {stage: label})
  }
  return {veinType: record.veinType as VeinSummary['veinType'], min, avg, max}
}

function validateVeinSummaries(value: unknown, label: string, allowEmpty: boolean): VeinSummary[] {
  if (!Array.isArray(value) || (!allowEmpty && value.length === 0) || value.length > VEIN_TYPES.length) {
    throw new SeedFinderError('INVALID_RESULT', undefined, {stage: label})
  }
  const seen = new Set<string>()
  const result: VeinSummary[] = []
  for (const item of value) {
    const summary = validateVeinSummary(item, label)
    if (seen.has(summary.veinType)) throw new SeedFinderError('INVALID_RESULT', undefined, {stage: `${label}.duplicate`})
    seen.add(summary.veinType)
    result.push(summary)
  }
  return result
}

function validateStar(value: unknown, expectedIndex: number): StarView {
  const record = assertRecord(value, 'star', 'INVALID_RESULT')
  assertAllowedKeys(record, [
    'index', 'position', 'name', 'mass', 'lifetime', 'age', 'temperature', 'type',
    'spectr', 'luminosity', 'radius', 'dysonRadius', 'planets', 'resources',
  ], [
    'index', 'position', 'name', 'mass', 'lifetime', 'age', 'temperature', 'type',
    'spectr', 'luminosity', 'radius', 'dysonRadius', 'planets', 'resources',
  ], 'star', 'INVALID_RESULT')
  const index = assertFiniteNumber(record.index, 'star.index', 'INVALID_RESULT', {min: 0, integer: true})
  if (index !== expectedIndex) throw new SeedFinderError('INVALID_RESULT', undefined, {stage: 'star.index'})
  if (!Array.isArray(record.position) || record.position.length !== 3) throw new SeedFinderError('INVALID_RESULT', undefined, {stage: 'star.position'})
  const position = record.position.map((item, axis) => assertFiniteNumber(item, `star.position[${axis}]`, 'INVALID_RESULT', {min: -1e12, max: 1e12})) as [number, number, number]
  const name = validateBoundedString(record.name, 'star.name', 128)
  const mass = assertFiniteNumber(record.mass, 'star.mass', 'INVALID_RESULT', {min: 0})
  const lifetime = assertFiniteNumber(record.lifetime, 'star.lifetime', 'INVALID_RESULT', {min: 0})
  const age = assertFiniteNumber(record.age, 'star.age', 'INVALID_RESULT', {min: 0})
  const temperature = assertFiniteNumber(record.temperature, 'star.temperature', 'INVALID_RESULT', {min: 0})
  if (typeof record.type !== 'string' || !STAR_TYPE_SET.has(record.type)) throw new SeedFinderError('INVALID_RESULT', undefined, {stage: 'star.type'})
  if (typeof record.spectr !== 'string' || !SPECTR_TYPE_SET.has(record.spectr)) throw new SeedFinderError('INVALID_RESULT', undefined, {stage: 'star.spectr'})
  const luminosity = assertFiniteNumber(record.luminosity, 'star.luminosity', 'INVALID_RESULT', {min: 0})
  const radius = assertFiniteNumber(record.radius, 'star.radius', 'INVALID_RESULT', {min: 0})
  const dysonRadius = assertFiniteNumber(record.dysonRadius, 'star.dysonRadius', 'INVALID_RESULT', {min: 0})
  if (!Array.isArray(record.planets) || record.planets.length > 24) throw new SeedFinderError('INVALID_RESULT', undefined, {stage: 'star.planets'})
  const rawPlanets = record.planets
  const planets = rawPlanets.map((planet, planetIndex) => validatePlanet(planet, planetIndex, rawPlanets.length))
  const resources = validateVeinSummaries(record.resources, 'star.resources', true)
  return {
    index, position, name, mass, lifetime, age, temperature,
    type: record.type as StarView['type'], spectr: record.spectr as StarView['spectr'],
    luminosity, radius, dysonRadius, planets, resources,
  }
}

export function validateGalaxyView(value: unknown): GalaxyView {
  const record = assertRecord(value, 'galaxy', 'INVALID_RESULT')
  assertAllowedKeys(record, ['seed', 'params', 'engineVersion', 'ruleVersion', 'resourceMode', 'stars', 'totals'], ['seed', 'params', 'engineVersion', 'ruleVersion', 'resourceMode', 'stars', 'totals'], 'galaxy', 'INVALID_RESULT')
  if (record.engineVersion !== ENGINE_VERSION || record.ruleVersion !== RULE_VERSION) {
    throw new SeedFinderError('VERSION_MISMATCH', undefined, {stage: 'galaxy.version'})
  }
  if (record.resourceMode !== 'estimate') throw new SeedFinderError('INVALID_RESULT', undefined, {stage: 'galaxy.resourceMode'})
  const params = validateSeedParams(record.params, 'INVALID_RESULT')
  const seed = assertFiniteNumber(record.seed, 'galaxy.seed', 'INVALID_RESULT', {min: 0, max: MAX_SEED_VALUE, integer: true})
  if (!Array.isArray(record.stars) || record.stars.length !== params.starCount) {
    throw new SeedFinderError('INVALID_RESULT', undefined, {stage: 'galaxy.stars'})
  }
  const rawStars = record.stars
  const stars = rawStars.map((star, index) => validateStar(star, index))
  const totals = validateVeinSummaries(record.totals, 'galaxy.totals', true)
  return {
    seed, params, engineVersion: ENGINE_VERSION, ruleVersion: RULE_VERSION,
    resourceMode: 'estimate', stars, totals,
  }
}

export function validateStarFilterResult(value: unknown): StarFilterResult {
  const record = assertRecord(value, 'filterResult', 'INVALID_RESULT')
  assertAllowedKeys(record, ['seed', 'params', 'rule', 'indexes', 'engineVersion', 'ruleVersion'], ['seed', 'params', 'rule', 'indexes', 'engineVersion', 'ruleVersion'], 'filterResult', 'INVALID_RESULT')
  if (record.engineVersion !== ENGINE_VERSION || record.ruleVersion !== RULE_VERSION) {
    throw new SeedFinderError('VERSION_MISMATCH', undefined, {stage: 'filterResult.version'})
  }
  const params = validateSeedParams(record.params, 'INVALID_RESULT')
  const seed = assertFiniteNumber(record.seed, 'filterResult.seed', 'INVALID_RESULT', {min: 0, max: MAX_SEED_VALUE, integer: true})
  const rule = validateEngineRule(record.rule)
  if (!Array.isArray(record.indexes) || record.indexes.length > params.starCount) {
    throw new SeedFinderError('INVALID_RESULT', undefined, {stage: 'filterResult.indexes'})
  }
  const indexes: number[] = []
  for (const item of record.indexes) {
    const index = assertFiniteNumber(item, 'filterResult.indexes', 'INVALID_RESULT', {min: 0, max: params.starCount - 1, integer: true})
    if (indexes.length > 0 && index <= indexes[indexes.length - 1]) {
      throw new SeedFinderError('INVALID_RESULT', undefined, {stage: 'filterResult.indexes.order'})
    }
    indexes.push(index)
  }
  return {seed, params, rule, indexes, engineVersion: ENGINE_VERSION, ruleVersion: RULE_VERSION}
}

export function validateBatchHits(value: unknown): readonly SearchHit[] {
  if (!Array.isArray(value) || value.length > MAX_BATCH_SIZE) {
    throw new SeedFinderError('INVALID_RESULT', undefined, {stage: 'batch.hits'})
  }
  const hits: SearchHit[] = []
  let previousSeed = -1
  for (const item of value) {
    const record = assertRecord(item, 'batch.hit', 'INVALID_RESULT')
    assertAllowedKeys(record, ['seed', 'indexes'], ['seed', 'indexes'], 'batch.hit', 'INVALID_RESULT')
    const seed = assertFiniteNumber(record.seed, 'batch.hit.seed', 'INVALID_RESULT', {min: 0, max: MAX_SEED_VALUE, integer: true})
    if (seed <= previousSeed) throw new SeedFinderError('INVALID_RESULT', undefined, {stage: 'batch.hit.seed'})
    if (!Array.isArray(record.indexes) || record.indexes.length === 0 || record.indexes.length > 64) {
      throw new SeedFinderError('INVALID_RESULT', undefined, {stage: 'batch.hit.indexes'})
    }
    const indexes: number[] = []
    for (const rawIndex of record.indexes) {
      const index = assertFiniteNumber(rawIndex, 'batch.hit.indexes', 'INVALID_RESULT', {min: 0, max: 63, integer: true})
      if (indexes.length > 0 && index <= indexes[indexes.length - 1]) {
        throw new SeedFinderError('INVALID_RESULT', undefined, {stage: 'batch.hit.indexes.order'})
      }
      indexes.push(index)
    }
    previousSeed = seed
    hits.push({seed, indexes})
  }
  return hits
}

function validateErrorInfo(value: unknown): SeedFinderErrorInfo {
  const record = assertRecord(value, 'message.error', 'INVALID_RESULT')
  assertAllowedKeys(record, ['code', 'message', 'stage'], ['code', 'message'], 'message.error', 'INVALID_RESULT')
  if (typeof record.code !== 'string' || !isSeedFinderErrorCode(record.code)) {
    throw new SeedFinderError('INVALID_RESULT', undefined, {stage: 'message.error.code'})
  }
  if (typeof record.message !== 'string' || record.message.length === 0 || record.message.length > 200) {
    throw new SeedFinderError('INVALID_RESULT', undefined, {stage: 'message.error.message'})
  }
  let stage: string | undefined
  if ('stage' in record && record.stage !== undefined) {
    if (typeof record.stage !== 'string' || !STAGE_PATTERN.test(record.stage)) {
      throw new SeedFinderError('INVALID_RESULT', undefined, {stage: 'message.error.stage'})
    }
    stage = record.stage
  }
  return {code: record.code, message: record.message, ...(stage ? {stage} : {})}
}

// =============== Worker 回包校验 ===============
export function parseWorkerMessage(value: unknown): WorkerMessage {
  const allowedKinds = ['ready', 'result', 'batch', 'ended', 'error'] as const
  const {record, kind} = parseBase(value, allowedKinds)
  switch (kind) {
    case 'ready': {
      assertAllowedKeys(record, ['protocolVersion', 'engineVersion', 'generation', 'requestId', 'kind', 'ruleVersion'], ['protocolVersion', 'engineVersion', 'generation', 'requestId', 'kind', 'ruleVersion'], 'message.ready', 'INVALID_RESULT')
      const ruleVersion = assertFiniteNumber(record.ruleVersion, 'message.ready.ruleVersion', 'INVALID_RESULT', {min: 1, integer: true})
      if (ruleVersion !== RULE_VERSION) throw new SeedFinderError('VERSION_MISMATCH', undefined, {stage: 'message.ready.ruleVersion'})
      return Object.freeze({...record, ruleVersion} as unknown as ReadyMessage)
    }
    case 'result': {
      const operation = record.operation
      if (operation === 'generate') {
        assertAllowedKeys(record, ['protocolVersion', 'engineVersion', 'generation', 'requestId', 'kind', 'operation', 'data'], ['protocolVersion', 'engineVersion', 'generation', 'requestId', 'kind', 'operation', 'data'], 'message.result', 'INVALID_RESULT')
        return Object.freeze({...record, operation, data: validateGalaxyView(record.data)} as unknown as GenerateResultMessage)
      }
      if (operation === 'searchStar') {
        assertAllowedKeys(record, ['protocolVersion', 'engineVersion', 'generation', 'requestId', 'kind', 'operation', 'data'], ['protocolVersion', 'engineVersion', 'generation', 'requestId', 'kind', 'operation', 'data'], 'message.result', 'INVALID_RESULT')
        return Object.freeze({...record, operation, data: validateStarFilterResult(record.data)} as unknown as SearchResultMessage)
      }
      throw new SeedFinderError('INVALID_RESULT', undefined, {stage: 'message.result.operation'})
    }
    case 'batch': {
      assertAllowedKeys(record, ['protocolVersion', 'engineVersion', 'generation', 'requestId', 'kind', 'taskId', 'batchId', 'range', 'hits'], ['protocolVersion', 'engineVersion', 'generation', 'requestId', 'kind', 'taskId', 'batchId', 'range', 'hits'], 'message.batch', 'INVALID_RESULT')
      const {taskId, batchId} = parseIdsWithCode(record, 'INVALID_RESULT')
      const range = validateBatchRangeWithCode(record.range, 'message.batch.range', 'INVALID_RESULT')
      const hits = validateBatchHits(record.hits)
      for (const hit of hits) {
        if (hit.seed < range.start || hit.seed >= range.endExclusive) {
          throw new SeedFinderError('INVALID_RESULT', undefined, {stage: 'message.batch.hits.bounds'})
        }
      }
      if (hits.length > range.endExclusive - range.start) {
        throw new SeedFinderError('INVALID_RESULT', undefined, {stage: 'message.batch.hits.count'})
      }
      return Object.freeze({...record, taskId, batchId, range, hits} as unknown as BatchMessage)
    }
    case 'ended': {
      assertAllowedKeys(record, ['protocolVersion', 'engineVersion', 'generation', 'requestId', 'kind', 'taskId', 'batchId'], ['protocolVersion', 'engineVersion', 'generation', 'requestId', 'kind', 'taskId', 'batchId'], 'message.ended', 'INVALID_RESULT')
      const {taskId, batchId} = parseIdsWithCode(record, 'INVALID_RESULT')
      return Object.freeze({...record, taskId, batchId} as unknown as EndedMessage)
    }
    case 'error': {
      assertAllowedKeys(record, ['protocolVersion', 'engineVersion', 'generation', 'requestId', 'kind', 'error'], ['protocolVersion', 'engineVersion', 'generation', 'requestId', 'kind', 'error'], 'message.error', 'INVALID_RESULT')
      const error = validateErrorInfo(record.error)
      return Object.freeze({...record, error} as unknown as ErrorMessage)
    }
    default:
      throw new SeedFinderError('INVALID_RESULT', undefined, {stage: 'message.kind'})
  }
}

const MAIN_KINDS = ['init', 'generate', 'searchStar', 'start', 'next', 'end'] as const
export function isMainMessageKind(kind: unknown): kind is MainMessage['kind'] {
  return typeof kind === 'string' && (MAIN_KINDS as readonly string[]).includes(kind)
}

export function parseWorkerError(value: unknown): SeedFinderError {
  const message = parseWorkerMessage(value)
  if (message.kind !== 'error') {
    return new SeedFinderError('INVALID_RESULT', undefined, {stage: 'message.kind'})
  }
  return errorFromInfo(message.error)
}

export function isObjectRecord(value: unknown): value is Record<string, unknown> {
  return isPlainRecord(value)
}

export function validateBatchRangeEnd(value: unknown): BatchRange {
  const range = validateBatchRange(value)
  return range
}

export type {SeedRange}

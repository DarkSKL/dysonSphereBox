// 文件职责：加载随包 WASM，调用上游导出入口，并将原始星图与筛选结果校验投影为有界数据。
// 使用：仅由设计为模块 Worker 的 worldgen.worker.ts 引用，不进入页面主线程包。
// 边界：不接收 DOM、Wails 或用户脚本；所有数值在离开 Worker 前都经过形状、枚举与范围校验。

import init, {scanStarIndexes, generate as rawGenerate} from '../dsp_seed_finder.js'
import wasmUrl from '../dsp_seed_finder_bg.wasm?url'
import {SeedFinderError} from './errors'
import {
  assertAllowedKeys,
  assertFiniteNumber,
  assertRecord,
  computeVeinTotals,
  isPlainRecord,
  validateEngineRule,
  validateSeedQueryInput,
} from './rules'
import {
  GAS_TYPES,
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
  type PlanetType,
  type PlanetView,
  type RuleDraftLeaf,
  type SeedParams,
  type SeedQueryInput,
  type SpectrType,
  type StarFilterResult,
  type StarType,
  type StarView,
  type ThemeView,
  type VeinSummary,
  type VeinType,
  type VeinView,
} from './types'
import {ENGINE_VERSION, RULE_VERSION} from './version'

const MAX_WASM_BYTES = 8 * 1024 * 1024
const VALID_STAR_TYPES = new Set<string>(STAR_TYPES)
const VALID_SPECTR_TYPES = new Set<string>(SPECTR_TYPES)
const VALID_PLANET_TYPES = new Set<string>(PLANET_TYPES)
const VALID_RESOURCE_VEINS = new Set<string>(VEIN_TYPES.filter((vein) => vein !== 'None'))
const VALID_GAS_ITEMS = new Set<number>(Object.values(GAS_TYPES))
const VALID_OCEAN_ITEMS = new Set<number>(Object.values(OCEAN_TYPES))
const VEIN_ORDER = new Map<string, number>(VEIN_TYPES.map((vein, index) => [vein, index]))

let engineLoadPromise: Promise<void> | null = null

// =============== 本地资源加载 ===============
// 说明：只从 Vite 解析出的同源本地 URL 读取完整字节，并检查 HTTP 状态、长度上限与 WASM 文件头。
async function readCheckedLocalBytes(url: string): Promise<Uint8Array> {
  const base = typeof globalThis.location !== 'undefined' && globalThis.location?.href
    ? globalThis.location.href
    : 'http://localhost/'
  let resolved: URL
  try {
    resolved = new URL(url, base)
  } catch {
    throw new SeedFinderError('LOAD_FAILED', undefined, {stage: 'load.url'})
  }
  // 只接受与当前页面同源的本地资源；兼容开发服务器的 http、Wails 自定义协议及末端哈希资源 URL。
  const current = new URL(base)
  if (resolved.username || resolved.password || resolved.protocol !== current.protocol || resolved.host !== current.host) {
    throw new SeedFinderError('LOAD_FAILED', undefined, {stage: 'load.origin'})
  }

  let response: Response
  try {
    response = await fetch(resolved.href)
  } catch {
    throw new SeedFinderError('LOAD_FAILED', undefined, {stage: 'load.fetch'})
  }
  if (!response.ok) {
    throw new SeedFinderError('LOAD_FAILED', undefined, {stage: 'load.status'})
  }
  const contentLength = response.headers.get('content-length')
  if (contentLength !== null) {
    const length = Number(contentLength)
    if (!Number.isFinite(length) || length <= 8 || length > MAX_WASM_BYTES) {
      throw new SeedFinderError('LOAD_FAILED', undefined, {stage: 'load.length'})
    }
  }
  let buffer: ArrayBuffer
  try {
    buffer = await response.arrayBuffer()
  } catch {
    throw new SeedFinderError('LOAD_FAILED', undefined, {stage: 'load.body'})
  }
  if (buffer.byteLength <= 8 || buffer.byteLength > MAX_WASM_BYTES) {
    throw new SeedFinderError('LOAD_FAILED', undefined, {stage: 'load.length'})
  }
  const bytes = new Uint8Array(buffer)
  // WASM 魔数 \0asm 与版本 1；若服务错误返回 HTML 页面，这里会直接拒绝。
  if (bytes[0] !== 0x00 || bytes[1] !== 0x61 || bytes[2] !== 0x73 || bytes[3] !== 0x6d || bytes[4] !== 0x01 || bytes[5] !== 0x00 || bytes[6] !== 0x00 || bytes[7] !== 0x00) {
    throw new SeedFinderError('LOAD_FAILED', undefined, {stage: 'load.magic'})
  }
  return bytes
}

export function ensureEngineLoaded(): Promise<void> {
  if (!engineLoadPromise) {
    engineLoadPromise = (async () => {
      const bytes = await readCheckedLocalBytes(wasmUrl)
      try {
        await init({module_or_path: bytes})
      } catch {
        throw new SeedFinderError('LOAD_FAILED', undefined, {stage: 'load.init'})
      }
    })().catch((error) => {
      engineLoadPromise = null
      if (error instanceof SeedFinderError) throw error
      throw new SeedFinderError('LOAD_FAILED', undefined, {stage: 'load.init'})
    })
  }
  return engineLoadPromise
}

// =============== 上游回调桥接 ===============
// 说明：上游绑定通过全局 worldgen.found 回传单恒星结果；具体请求分发由 Worker 入口管理。
export type FoundCallback = (rawResult: unknown) => unknown | Promise<unknown>

export function installFoundCallback(callback: FoundCallback): void {
  const target = globalThis as unknown as {worldgen?: {found: FoundCallback}}
  target.worldgen = {found: callback}
}

function toGameDesc(input: SeedQueryInput): SeedParams {
  return {
    starCount: input.starCount,
    resourceMultiplier: input.resourceMultiplier,
    hiveInitialColonize: input.hiveInitialColonize,
    hiveMaxDensity: input.hiveMaxDensity,
  }
}

// 保留旧档案和调用方的估算规则名，传给新版上游时显式选择估算模式。
function toUpstreamRule(rule: import('./search-plan').SearchRule): unknown {
  if ('rules' in rule) return {...rule, rules: rule.rules.map(toUpstreamRule)}
  if (rule.type === 'Composite') return {...rule, rule: toUpstreamRule(rule.rule)}
  if (rule.type === 'AverageVeinAmount') return {...rule, type: 'VeinAmount', useActual: false}
  if (rule.type === 'ThemeId') return {...rule, negate: rule.negate ?? false}
  return rule
}

export function callFindStars(input: SeedQueryInput, rule: import('./search-plan').SearchRule): void {
  scanStarIndexes(input.seed, toGameDesc(input), toUpstreamRule(rule))
}

// =============== 原始结果校验与投影 ===============
function rawObject(value: unknown, label: string, keys: readonly string[]): Record<string, unknown> {
  const record = assertRecord(value, label, 'INVALID_RESULT')
  assertAllowedKeys(record, keys, keys, label, 'INVALID_RESULT')
  return record
}

function rawFinite(value: unknown, label: string, options: {min?: number; max?: number; integer?: boolean} = {}): number {
  return assertFiniteNumber(value, label, 'INVALID_RESULT', options)
}

function rawNonEmptyString(value: unknown, label: string, maxLength: number): string {
  if (typeof value !== 'string' || value.length === 0 || value.length > maxLength || /[\u0000-\u0008\u000b\u000c\u000e-\u001f]/.test(value)) {
    throw new SeedFinderError('INVALID_RESULT', undefined, {stage: label})
  }
  return value
}

function projectTheme(value: unknown): ThemeView {
  const record = rawObject(value, 'raw.theme', ['id', 'name', 'wind', 'waterItemId'])
  const id = rawFinite(record.id, 'raw.theme.id', {min: 1, max: 25, integer: true})
  const name = rawNonEmptyString(record.name, 'raw.theme.name', 64)
  const wind = rawFinite(record.wind, 'raw.theme.wind')
  const waterItemId = rawFinite(record.waterItemId, 'raw.theme.waterItemId', {integer: true})
  if (!VALID_OCEAN_ITEMS.has(waterItemId)) throw new SeedFinderError('INVALID_RESULT', undefined, {stage: 'raw.theme.waterItemId'})
  return {id, name, wind, waterItemId: waterItemId as OceanItemId}
}

function projectVein(value: unknown): VeinView {
  const record = rawObject(value, 'raw.vein', ['veinType', 'minGroup', 'maxGroup', 'minPatch', 'maxPatch', 'minAmount', 'maxAmount'])
  if (typeof record.veinType !== 'string' || !VALID_RESOURCE_VEINS.has(record.veinType)) {
    throw new SeedFinderError('INVALID_RESULT', undefined, {stage: 'raw.vein.veinType'})
  }
  const minGroup = rawFinite(record.minGroup, 'raw.vein.minGroup', {min: 0, integer: true})
  const maxGroup = rawFinite(record.maxGroup, 'raw.vein.maxGroup', {min: 0, integer: true})
  const minPatch = rawFinite(record.minPatch, 'raw.vein.minPatch', {min: 0, integer: true})
  const maxPatch = rawFinite(record.maxPatch, 'raw.vein.maxPatch', {min: 0, integer: true})
  const minAmount = rawFinite(record.minAmount, 'raw.vein.minAmount', {min: 0, integer: true})
  const maxAmount = rawFinite(record.maxAmount, 'raw.vein.maxAmount', {min: 0, integer: true})
  if (minGroup > maxGroup || minPatch > maxPatch || minAmount > maxAmount) {
    throw new SeedFinderError('INVALID_RESULT', undefined, {stage: 'raw.vein.range'})
  }
  const totals = computeVeinTotals({minGroup, maxGroup, minPatch, maxPatch, minAmount, maxAmount})
  return {
    veinType: record.veinType as Exclude<VeinType, 'None'>,
    minGroup, maxGroup, minPatch, maxPatch, minAmount, maxAmount,
    ...totals,
  }
}

function projectGas(value: unknown): GasView {
  if (!Array.isArray(value) || value.length !== 2) {
    throw new SeedFinderError('INVALID_RESULT', undefined, {stage: 'raw.gas'})
  }
  const gasType = rawFinite(value[0], 'raw.gas[0]', {integer: true})
  if (!VALID_GAS_ITEMS.has(gasType)) throw new SeedFinderError('INVALID_RESULT', undefined, {stage: 'raw.gas.gasType'})
  const rate = rawFinite(value[1], 'raw.gas[1]', {min: 0})
  return {gasType: gasType as GasItemId, rate}
}

function projectPlanet(value: unknown, expectedIndex: number, planetCount: number): PlanetView {
  const record = rawObject(value, 'raw.planet', [
    'index', 'orbitAround', 'orbitIndex', 'orbitRadius', 'orbitInclination', 'orbitLongitude',
    'orbitalPeriod', 'orbitPhase', 'obliquity', 'rotationPeriod', 'rotationPhase',
    'type', 'luminosity', 'theme', 'veins', 'gases',
  ])
  const index = rawFinite(record.index, 'raw.planet.index', {min: 0, integer: true})
  if (index !== expectedIndex) throw new SeedFinderError('INVALID_RESULT', undefined, {stage: 'raw.planet.index'})
  let orbitAround: number | null = null
  if (record.orbitAround !== null) {
    orbitAround = rawFinite(record.orbitAround, 'raw.planet.orbitAround', {min: 0, integer: true})
    if (orbitAround >= planetCount) throw new SeedFinderError('INVALID_RESULT', undefined, {stage: 'raw.planet.orbitAround'})
  }
  const orbitIndex = rawFinite(record.orbitIndex, 'raw.planet.orbitIndex', {min: 0, integer: true})
  const orbitRadius = rawFinite(record.orbitRadius, 'raw.planet.orbitRadius')
  const orbitInclination = rawFinite(record.orbitInclination, 'raw.planet.orbitInclination')
  const orbitLongitude = rawFinite(record.orbitLongitude, 'raw.planet.orbitLongitude')
  const orbitalPeriod = rawFinite(record.orbitalPeriod, 'raw.planet.orbitalPeriod')
  const orbitPhase = rawFinite(record.orbitPhase, 'raw.planet.orbitPhase')
  const obliquity = rawFinite(record.obliquity, 'raw.planet.obliquity')
  const rotationPeriod = rawFinite(record.rotationPeriod, 'raw.planet.rotationPeriod')
  const rotationPhase = rawFinite(record.rotationPhase, 'raw.planet.rotationPhase')
  // 上游修正了枚举拼写，页面与 MCP 的既有行星类型仍沿用原协议值。
  const planetType = record.type === 'Volcano' ? 'Vocano' : record.type
  if (typeof planetType !== 'string' || !VALID_PLANET_TYPES.has(planetType)) {
    throw new SeedFinderError('INVALID_RESULT', undefined, {stage: 'raw.planet.type'})
  }
  const luminosity = rawFinite(record.luminosity, 'raw.planet.luminosity')
  const theme = projectTheme(record.theme)
  if (!Array.isArray(record.veins) || record.veins.length > 16) throw new SeedFinderError('INVALID_RESULT', undefined, {stage: 'raw.planet.veins'})
  const veins = record.veins.map(projectVein)
  if (!Array.isArray(record.gases) || record.gases.length > 4) throw new SeedFinderError('INVALID_RESULT', undefined, {stage: 'raw.planet.gases'})
  const gases = record.gases.map(projectGas)
  if (new Set(gases.map((gas) => gas.gasType)).size !== gases.length) {
    throw new SeedFinderError('INVALID_RESULT', undefined, {stage: 'raw.planet.gases.duplicate'})
  }
  return {
    index, orbitAround, orbitIndex, orbitRadius, orbitInclination, orbitLongitude,
    orbitalPeriod, orbitPhase, obliquity, rotationPeriod, rotationPhase,
    type: planetType as PlanetType, luminosity, theme, veins, gases,
  }
}

function addVeinSummary(map: Map<string, {min: number; avg: number; max: number}>, vein: VeinView): void {
  const current = map.get(vein.veinType) || {min: 0, avg: 0, max: 0}
  current.min += vein.minTotal
  current.avg += vein.avgTotal
  current.max += vein.maxTotal
  if (!Number.isFinite(current.min) || !Number.isFinite(current.avg) || !Number.isFinite(current.max)) {
    throw new SeedFinderError('INVALID_RESULT', undefined, {stage: 'projection.resourceSummary'})
  }
  map.set(vein.veinType, current)
}

function summariesFromMap(map: Map<string, {min: number; avg: number; max: number}>): VeinSummary[] {
  return [...map.entries()]
    .sort(([a], [b]) => (VEIN_ORDER.get(a) ?? 0) - (VEIN_ORDER.get(b) ?? 0))
    .map(([veinType, value]) => ({
      veinType: veinType as VeinSummary['veinType'],
      min: value.min,
      avg: value.avg,
      max: value.max,
    }))
}

function projectStar(value: unknown, expectedIndex: number, galaxyTotals: Map<string, {min: number; avg: number; max: number}>): StarView {
  const fields = [
    'index', 'position', 'mass', 'lifetime', 'age', 'temperature',
    'type', 'spectr', 'luminosity', 'radius', 'dysonRadius', 'planets', 'name',
  ]
  const record = assertRecord(value, 'raw.star', 'INVALID_RESULT')
  assertAllowedKeys(record, [...fields, 'initialHiveCount', 'maxHiveCount', 'color'], fields, 'raw.star', 'INVALID_RESULT')
  const index = rawFinite(record.index, 'raw.star.index', {min: 0, integer: true})
  if (index !== expectedIndex) throw new SeedFinderError('INVALID_RESULT', undefined, {stage: 'raw.star.index'})
  if (!Array.isArray(record.position) || record.position.length !== 3) {
    throw new SeedFinderError('INVALID_RESULT', undefined, {stage: 'raw.star.position'})
  }
  const position = record.position.map((item, axis) => rawFinite(item, `raw.star.position[${axis}]`, {min: -1e12, max: 1e12})) as [number, number, number]
  const name = rawNonEmptyString(record.name, 'raw.star.name', 128)
  const mass = rawFinite(record.mass, 'raw.star.mass', {min: 0})
  const lifetime = rawFinite(record.lifetime, 'raw.star.lifetime', {min: 0})
  const age = rawFinite(record.age, 'raw.star.age', {min: 0})
  const temperature = rawFinite(record.temperature, 'raw.star.temperature', {min: 0})
  if (typeof record.type !== 'string' || !VALID_STAR_TYPES.has(record.type)) {
    throw new SeedFinderError('INVALID_RESULT', undefined, {stage: 'raw.star.type'})
  }
  if (typeof record.spectr !== 'string' || !VALID_SPECTR_TYPES.has(record.spectr)) {
    throw new SeedFinderError('INVALID_RESULT', undefined, {stage: 'raw.star.spectr'})
  }
  const luminosity = rawFinite(record.luminosity, 'raw.star.luminosity', {min: 0})
  const radius = rawFinite(record.radius, 'raw.star.radius', {min: 0})
  const dysonRadius = rawFinite(record.dysonRadius, 'raw.star.dysonRadius', {min: 0})
  if (!Array.isArray(record.planets) || record.planets.length > 24) {
    throw new SeedFinderError('INVALID_RESULT', undefined, {stage: 'raw.star.planets'})
  }
  const rawPlanets = record.planets
  const planets = rawPlanets.map((planet, planetIndex) => projectPlanet(planet, planetIndex, rawPlanets.length))
  const starTotals = new Map<string, {min: number; avg: number; max: number}>()
  for (const planet of planets) {
    for (const vein of planet.veins) {
      addVeinSummary(starTotals, vein)
      addVeinSummary(galaxyTotals, vein)
    }
  }
  return {
    index, position, name, mass, lifetime, age, temperature,
    type: record.type as StarType, spectr: record.spectr as SpectrType,
    luminosity, radius, dysonRadius, planets,
    resources: summariesFromMap(starTotals),
  }
}

export function generateGalaxy(input: SeedQueryInput): GalaxyView {
  const validated = validateSeedQueryInput(input)
  let raw: unknown
  try {
    raw = rawGenerate(validated.seed, toGameDesc(validated))
  } catch (error) {
    if (error instanceof SeedFinderError) throw error
    throw new SeedFinderError('ENGINE_FAILED', undefined, {stage: 'generate'})
  }
  const record = assertRecord(raw, 'raw.galaxy', 'INVALID_RESULT')
  if (!Array.isArray(record.stars) || record.stars.length !== validated.starCount) {
    throw new SeedFinderError('INVALID_RESULT', undefined, {stage: 'raw.galaxy.stars'})
  }
  const galaxyTotals = new Map<string, {min: number; avg: number; max: number}>()
  const rawStars = record.stars
  const stars = rawStars.map((star, index) => projectStar(star, index, galaxyTotals))
  return {
    seed: validated.seed,
    params: Object.freeze({
      starCount: validated.starCount,
      resourceMultiplier: validated.resourceMultiplier,
      hiveInitialColonize: validated.hiveInitialColonize,
      hiveMaxDensity: validated.hiveMaxDensity,
    } satisfies SeedParams),
    engineVersion: ENGINE_VERSION,
    ruleVersion: RULE_VERSION,
    resourceMode: 'estimate',
    stars,
    totals: summariesFromMap(galaxyTotals),
  }
}

// =============== 单星结果校验 ===============
// 说明：上游回调对象只含 seed 与 indexes；此处规范化排序并检查唯一性与范围。
export function validateRawFoundResult(value: unknown, expectedSeed: number, starCount: number): {seed: number; indexes: number[]} {
  const record = rawObject(value, 'raw.found', ['seed', 'indexes'])
  const seed = rawFinite(record.seed, 'raw.found.seed', {min: 0, max: 99_999_999, integer: true})
  if (seed !== expectedSeed) throw new SeedFinderError('INVALID_RESULT', undefined, {stage: 'raw.found.seed'})
  if (!Array.isArray(record.indexes) || record.indexes.length > starCount) {
    throw new SeedFinderError('INVALID_RESULT', undefined, {stage: 'raw.found.indexes'})
  }
  const unique = new Set<number>()
  for (const rawIndex of record.indexes) {
    const index = rawFinite(rawIndex, 'raw.found.indexes', {min: 0, max: starCount - 1, integer: true})
    if (unique.has(index)) throw new SeedFinderError('INVALID_RESULT', undefined, {stage: 'raw.found.indexes.duplicate'})
    unique.add(index)
  }
  return {seed, indexes: [...unique].sort((a, b) => a - b)}
}

export function projectStarFilterResult(rawResult: unknown, input: SeedQueryInput, rule: EngineRule): StarFilterResult {
  const validatedInput = validateSeedQueryInput(input)
  const validatedRule = validateEngineRule(rule)
  const found = validateRawFoundResult(rawResult, validatedInput.seed, validatedInput.starCount)
  return {
    seed: validatedInput.seed,
    params: Object.freeze({
      starCount: validatedInput.starCount,
      resourceMultiplier: validatedInput.resourceMultiplier,
      hiveInitialColonize: validatedInput.hiveInitialColonize,
      hiveMaxDensity: validatedInput.hiveMaxDensity,
    }),
    rule: validatedRule,
    indexes: found.indexes,
    engineVersion: ENGINE_VERSION,
    ruleVersion: RULE_VERSION,
  }
}

// 类型导出让 Worker 在解析规则草稿时不直接依赖主线程模块。
export type {RuleDraftLeaf}

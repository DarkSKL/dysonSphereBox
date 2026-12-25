// 文件职责：实现地图种子 MCP 异步任务的前端执行器：规则换算、区间搜索/单种子查询、筛选投影与摘要生成。
// 使用：services/seed-mcp-bridge.ts 接收 Go 事件后调用；边界：每次调用创建独立临时 SeedEngine，不访问页面仓库/Worker 或 Wails 状态。

import {
  ENGINE_VERSION,
  RULE_VERSION,
  createSeedEngine,
  formatSeed,
  maxConcurrency,
  startRulePool,
  validateEngineRule,
  validateSearchRule,
  validateSeedParams,
  validateSeedRange,
  type EngineRule,
  type GasView,
  type GalaxyView,
  type PlanetView,
  type SearchRule,
  type SeedParams,
  type SeedQueryInput,
  type SeedEngine,
  type SeedRange,
  type SearchHit,
  type StarView,
  type VeinSummary,
  type VeinView,
} from '../../../packages/DSP-Seed-Finder/index'
import {
  gasTypeLabels,
  planetTypeLabels,
  starTypeLabels,
  veinLabels,
} from './seed-presentation'

const OIL_RULE_MULTIPLIER = 25_000
const OIL_DISPLAY_FACTOR = 0.00004

export interface SeedMcpParamsPayload {
  starCount: number
  resourceMultiplier: number
  hiveInitialColonize: number
  hiveMaxDensity: number
}

export interface SeedSearchTaskPayload {
  kind: 'seedSearch'
  mode?: 'star' | 'galaxy'
  startSeed: number
  endSeed: number
  startCode: string
  endCode: string
  params: SeedMcpParamsPayload
  rule: unknown
  maxHits: number
  maxStarsPerSeed: number
  includeMatchedStars: boolean
  batchSize: number
  concurrency?: number
}

export interface SeedStarSelectorPayload {
  starNumbers?: number[]
  rule?: unknown
}

export interface SeedPlanetFilterPayload {
  all?: boolean
  planetNumbers?: number[]
  types?: string[]
  themeIds?: number[]
  oceanTypes?: number[]
  gasTypes?: number[]
  veinTypes?: string[]
}

export interface SeedLimitsPayload {
  maxStars: number
  maxPlanetsPerStar: number
  maxVeinsPerPlanet: number
  maxResourceItems: number
}

export interface SeedQueryTaskPayload {
  kind: 'seedQuery'
  seed: number
  seedCode: string
  params: SeedMcpParamsPayload
  starSelector: SeedStarSelectorPayload
  include: string[]
  planetFilter?: SeedPlanetFilterPayload | null
  limits: SeedLimitsPayload
}

export interface SeedTaskProgressPayload {
  stage?: string
  startSeed?: string
  endSeed?: string
  nextSeed?: string
  queried?: number
  total?: number
  matchedSeedCount?: number
  retainedHitCount?: number
  truncated?: boolean
}

export interface SeedTaskExecutionCallbacks {
  onProgress?: (progress: SeedTaskProgressPayload) => void
  registerCancel?: (cancel: () => void) => void
}

export class SeedMcpCanceledError extends Error {
  constructor() {
    super('种子任务已取消')
    this.name = 'SeedMcpCanceledError'
  }
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return Boolean(value) && typeof value === 'object' && !Array.isArray(value)
}

function scaleOilCondition(condition: unknown): unknown {
  if (!isRecord(condition)) return condition
  const value = condition.value
  if (typeof value === 'number') {
    return {...condition, value: value * OIL_RULE_MULTIPLIER}
  }
  if (Array.isArray(value) && value.length === 2 && typeof value[0] === 'number' && typeof value[1] === 'number') {
    return {...condition, value: [value[0] * OIL_RULE_MULTIPLIER, value[1] * OIL_RULE_MULTIPLIER]}
  }
  return condition
}

function transformUserRule(value: unknown): unknown {
  if (!isRecord(value)) return value
  const type = value.type
  if ((type === 'And' || type === 'Or' || type === 'CompositeAnd' || type === 'CompositeOr') && Array.isArray(value.rules)) {
    return {...value, rules: value.rules.map((child) => transformUserRule(child))}
  }
  if (type === 'Composite') {
    return {...value, rule: transformUserRule(value.rule)}
  }
  if (type === 'AverageVeinAmount' && value.vein === 'Oil') {
    return {...value, condition: scaleOilCondition(value.condition)}
  }
  return value
}

/** 将工具输入规则（原油每秒阈值）换算成引擎规则，兼容星系统计与周围恒星规则。 */
export function compileMcpRule(raw: unknown): SearchRule {
  return validateSearchRule(transformUserRule(raw))
}

function normalizeParams(params: SeedMcpParamsPayload): SeedParams {
  return validateSeedParams(params)
}

function roundNumber(value: number, digits = 4): number {
  const factor = 10 ** digits
  return Math.round(value * factor) / factor
}

function mapResourceSummary(item: VeinSummary): Record<string, unknown> {
  if (item.veinType === 'Oil') {
    return {
      veinType: item.veinType,
      veinName: veinLabels[item.veinType],
      avg: roundNumber(item.avg * OIL_DISPLAY_FACTOR),
      min: roundNumber(item.min * OIL_DISPLAY_FACTOR),
      max: roundNumber(item.max * OIL_DISPLAY_FACTOR),
      unit: 'perSecond',
    }
  }
  return {
    veinType: item.veinType,
    veinName: veinLabels[item.veinType],
    avg: item.avg,
    min: item.min,
    max: item.max,
    unit: 'amount',
  }
}

function mapPlanetVein(vein: VeinView): Record<string, unknown> {
  if (vein.veinType === 'Oil') {
    return {
      veinType: vein.veinType,
      veinName: veinLabels[vein.veinType],
      avg: roundNumber(vein.avgTotal * OIL_DISPLAY_FACTOR),
      min: roundNumber(vein.minTotal * OIL_DISPLAY_FACTOR),
      max: roundNumber(vein.maxTotal * OIL_DISPLAY_FACTOR),
      unit: 'perSecond',
    }
  }
  return {
    veinType: vein.veinType,
    veinName: veinLabels[vein.veinType],
    avg: vein.avgTotal,
    min: vein.minTotal,
    max: vein.maxTotal,
    unit: 'amount',
  }
}

function mapPlanetGas(gas: GasView): Record<string, unknown> {
  return {
    gasType: gas.gasType,
    gasName: gasTypeLabels[gas.gasType as keyof typeof gasTypeLabels] ?? `气体 ${gas.gasType}`,
    rate: gas.rate,
  }
}

function buildSearchSummary(result: Record<string, unknown>): string {
  const range = result.range as {startSeed: string; endSeed: string}
  const matched = Number(result.matchedSeedCount) || 0
  const returned = Number(result.returnedSeedCount) || 0
  const candidates = Array.isArray(result.candidates) ? result.candidates as Record<string, unknown>[] : []
  const first = candidates[0]
  const galaxyMode = result.mode === 'galaxy'
  const firstText = first
    ? galaxyMode
      ? `；种子 ${String(first.seed)} 星系符合条件`
      : `；种子 ${String(first.seed)} 有 ${Number(first.matchedStarCount) || 0} 颗恒星符合条件`
    : ''
  return `区间 ${range.startSeed}–${range.endSeed} 命中 ${matched} 个${galaxyMode ? '符合条件的星系' : ''}种子，返回 ${returned} 个${firstText}`
}

function buildQuerySummary(result: Record<string, unknown>): string {
  const seed = String(result.seed ?? '')
  const matchedStars = Number(result.matchedStarCount) || 0
  const returnedStars = Number(result.returnedStarCount) || 0
  const stars = Array.isArray(result.stars) ? result.stars as Record<string, unknown>[] : []
  const planetTotal = stars.reduce((sum, star) => sum + (Number(star.returnedPlanetCount) || 0), 0)
  if (result.stars === undefined) {
    return `种子 ${seed} 星系资源已按条件筛选`
  }
  return `种子 ${seed} 共 ${matchedStars} 颗恒星符合条件，返回 ${returnedStars} 颗${planetTotal > 0 ? `；共返回 ${planetTotal} 颗行星` : ''}`
}

function finalizeSearchResult(input: Record<string, unknown>): Record<string, unknown> {
  const result: Record<string, unknown> = {...input, candidates: Array.isArray(input.candidates) ? [...input.candidates as Record<string, unknown>[]] : []}
  const candidates = result.candidates as Record<string, unknown>[]
  result.returnedSeedCount = candidates.length
  result.truncated = result.truncated === true
    || candidates.length < (Number(result.matchedSeedCount) || 0)
    || candidates.some((candidate) => candidate.matchedStarsTruncated === true)
  result.summary = buildSearchSummary(result)
  return result
}

function finalizeQueryResult(input: Record<string, unknown>): Record<string, unknown> {
  const result: Record<string, unknown> = {...input}
  const stars = result.stars as Record<string, unknown>[] | undefined
  if (stars) {
    result.returnedStarCount = stars.length
    const planetDetailTruncated = stars.some((star) => star.planetsTruncated === true
      || (Array.isArray(star.planets) && (star.planets as Record<string, unknown>[]).some((planet) => planet.veinsTruncated === true || planet.gasesTruncated === true)))
    result.truncated = result.truncated === true
      || stars.length < (Number(result.matchedStarCount) || 0)
      || planetDetailTruncated
  }
  result.summary = buildQuerySummary(result)
  return result
}

/** 执行种子区间搜索任务，返回模型可见的受限 JSON 结果。 */
export async function executeSeedSearchTask(
  payload: SeedSearchTaskPayload,
  callbacks: SeedTaskExecutionCallbacks = {},
): Promise<Record<string, unknown>> {
  const params = normalizeParams(payload.params)
  const rule = compileMcpRule(payload.rule)
  const range: SeedRange = validateSeedRange({start: payload.startSeed, end: payload.endSeed})
  const mode = payload.mode === 'galaxy' ? 'galaxy' : 'star'
  const concurrency = Math.min(maxConcurrency, Math.max(1, Math.floor(payload.concurrency || 4)))
  let engine: SeedEngine | null = null
  let stop: (() => void) | null = null
  let canceled = false
  let finished = false
  let queried = 0
  let matchedSeedCount = 0
  const retained: SearchHit[] = []
  let resolveDone: (value: {queried: number}) => void
  let rejectDone: (reason: unknown) => void
  const done = new Promise<{queried: number}>((resolve, reject) => { resolveDone = resolve; rejectDone = reject })
  const release = () => {
    try {
      stop?.()
    } catch {
      // 忽略重复停止异常。
    }
    stop = null
    try {
      engine?.dispose()
    } catch {
      // 忽略重复释放异常。
    }
    engine = null
  }
  callbacks.registerCancel?.(() => {
    if (finished) return
    canceled = true
    finished = true
    release()
    rejectDone(new SeedMcpCanceledError())
  })
  try {
    const total = range.end - range.start + 1
    stop = startRulePool(rule, params, mode, range.start, range.end, range.start, concurrency, (next, hits) => {
      if (finished) return
      queried = Math.min(total, next - range.start)
      matchedSeedCount += hits.length
      for (const hit of hits) {
        if (retained.length < payload.maxHits) retained.push(hit)
      }
      const truncated = matchedSeedCount > payload.maxHits
      callbacks.onProgress?.({
        stage: next > range.end ? 'completed' : 'searching',
        startSeed: formatSeed(range.start),
        endSeed: formatSeed(range.end),
        nextSeed: next <= range.end ? formatSeed(next) : '',
        queried,
        total,
        matchedSeedCount,
        retainedHitCount: retained.length,
        truncated,
      })
      if (next > range.end && !finished) {
        finished = true
        release()
        resolveDone({queried})
      }
    }, (error) => {
      if (finished) return
      finished = true
      release()
      rejectDone(error)
    })
    if (canceled) {
      stop?.()
      stop = null
    }
    await done
    if (canceled) throw new SeedMcpCanceledError()

    const candidates: Record<string, unknown>[] = []
    let anyStarsTruncated = false
    engine = createSeedEngine()
    for (const hit of retained) {
      if (canceled) throw new SeedMcpCanceledError()
      const candidate: Record<string, unknown> = {
        seed: formatSeed(hit.seed),
        seedValue: hit.seed,
        matchedStarCount: hit.indexes.length,
      }
      if (mode === 'galaxy') {
        candidate.mode = 'galaxy'
        candidate.galaxyMatched = true
        candidates.push(candidate)
        continue
      }
      if (payload.includeMatchedStars) {
        const indexes = hit.indexes.slice(0, payload.maxStarsPerSeed)
        const starsTruncated = hit.indexes.length > indexes.length
        anyStarsTruncated = anyStarsTruncated || starsTruncated
        let galaxy: GalaxyView | null = null
        if (indexes.length > 0) {
          const input: SeedQueryInput = {seed: hit.seed, ...params}
          galaxy = await engine.generate(input)
          if (canceled) throw new SeedMcpCanceledError()
        }
        candidate.matchedStars = indexes.flatMap((index) => {
          const star = galaxy?.stars.find((item) => item.index === index)
          if (!star) return []
          return [{
            starNumber: star.index + 1,
            name: star.name,
            type: star.type,
            typeLabel: starTypeLabels[star.type],
            spectr: star.spectr,
            luminosity: star.luminosity,
            dysonRadius: star.dysonRadius,
            mass: star.mass,
            temperature: star.temperature,
            planetCount: star.planets.length,
          }]
        })
        candidate.matchedStarsTruncated = starsTruncated
      }
      candidates.push(candidate)
    }
    const result = {
      summary: '',
      mode,
      range: {startSeed: payload.startCode, endSeed: payload.endCode},
      params,
      resourceMode: 'estimate',
      engineVersion: ENGINE_VERSION,
      ruleVersion: RULE_VERSION,
      scannedSeeds: queried,
      matchedSeedCount,
      returnedSeedCount: candidates.length,
      truncated: matchedSeedCount > candidates.length || anyStarsTruncated,
      candidates,
    }
    result.summary = buildSearchSummary(result)
    return finalizeSearchResult(result)
  } finally {
    finished = true
    release()
  }
}

function matchesPlanetFilter(planet: PlanetView, filter: SeedPlanetFilterPayload | null | undefined): boolean {
  if (!filter || filter.all) return true
  if (filter.planetNumbers?.length && !filter.planetNumbers.includes(planet.index + 1)) return false
  if (filter.types?.length && !filter.types.includes(planet.type)) return false
  if (filter.themeIds?.length && !filter.themeIds.includes(planet.theme.id)) return false
  if (filter.oceanTypes?.length && !filter.oceanTypes.includes(planet.theme.waterItemId)) return false
  if (filter.gasTypes?.length && !planet.gases.some((gas) => filter.gasTypes?.includes(gas.gasType))) return false
  if (filter.veinTypes?.length && !planet.veins.some((vein) => filter.veinTypes?.includes(vein.veinType))) return false
  return true
}

function projectPlanet(
  planet: PlanetView,
  includeSet: ReadonlySet<string>,
  limits: SeedLimitsPayload,
): Record<string, unknown> {
  const output: Record<string, unknown> = {
    planetNumber: planet.index + 1,
    type: planet.type,
    typeLabel: planetTypeLabels[planet.type],
    theme: {...planet.theme},
    orbitAround: planet.orbitAround === null ? null : planet.orbitAround + 1,
    orbitIndex: planet.orbitIndex,
    orbitRadius: planet.orbitRadius,
    orbitalPeriod: planet.orbitalPeriod,
    obliquity: planet.obliquity,
    rotationPeriod: planet.rotationPeriod,
    luminosity: planet.luminosity,
  }
  if (includeSet.has('veins')) {
    const veins = planet.veins.slice(0, limits.maxVeinsPerPlanet)
    output.veins = veins.map(mapPlanetVein)
    output.veinsTruncated = planet.veins.length > veins.length
  }
  if (includeSet.has('gases')) {
    output.gases = planet.gases.map(mapPlanetGas)
  }
  return output
}

/** 执行单种子星系查询任务，返回按详细筛选条件裁剪后的受限 JSON 结果。 */
export async function executeSeedQueryTask(
  payload: SeedQueryTaskPayload,
  callbacks: SeedTaskExecutionCallbacks = {},
): Promise<Record<string, unknown>> {
  const params = normalizeParams(payload.params)
  const input: SeedQueryInput = {seed: payload.seed, ...params}
  const includeSet = new Set(payload.include)
  const withStars = includeSet.has('stars') || includeSet.has('planets') || includeSet.has('veins') || includeSet.has('gases')
  const engine: SeedEngine = createSeedEngine()
  let canceled = false
  callbacks.registerCancel?.(() => {
    canceled = true
    try {
      engine.dispose()
    } catch {
      // 重复释放忽略。
    }
  })
  try {
    callbacks.onProgress?.({stage: 'generating'})
    const galaxy = await engine.generate(input)
    if (canceled) throw new SeedMcpCanceledError()
    let allowedIndexes: number[] | null = null
    const rule = payload.starSelector.rule
    if (rule !== undefined && rule !== null) {
      callbacks.onProgress?.({stage: 'filtering'})
      const filterResult = await engine.searchStar(input, validateEngineRule(transformUserRule(rule)) as EngineRule)
      if (canceled) throw new SeedMcpCanceledError()
      allowedIndexes = [...filterResult.indexes]
    }
    if (payload.starSelector.starNumbers?.length) {
      const requested = payload.starSelector.starNumbers.map((number) => number - 1)
      const requestedSet = new Set(requested)
      allowedIndexes = allowedIndexes === null
        ? requested.filter((index) => index >= 0 && index < params.starCount)
        : allowedIndexes.filter((index) => requestedSet.has(index))
    }
    const selectedIndexes = [...new Set(allowedIndexes ?? [])].sort((left, right) => left - right)
    const selectedStars = selectedIndexes
      .map((index) => galaxy.stars.find((star) => star.index === index))
      .filter((star): star is StarView => Boolean(star))

    const result: Record<string, unknown> = {
      summary: '',
      seed: payload.seedCode,
      seedValue: payload.seed,
      params,
      resourceMode: 'estimate',
      engineVersion: ENGINE_VERSION,
      ruleVersion: RULE_VERSION,
      matchedStarCount: selectedStars.length,
      returnedStarCount: 0,
      truncated: false,
    }
    if (includeSet.has('galaxyResources')) {
      const resources = galaxy.totals.slice(0, payload.limits.maxResourceItems)
      result.galaxyResources = resources.map(mapResourceSummary)
      result.resourcesTruncated = galaxy.totals.length > resources.length
      if (result.resourcesTruncated) result.truncated = true
    }
    if (withStars) {
      const returnedStars = selectedStars.slice(0, payload.limits.maxStars)
      result.returnedStarCount = returnedStars.length
      result.truncated = selectedStars.length > returnedStars.length
      result.stars = returnedStars.map((star) => {
        const hasPlanetDetails = includeSet.has('planets') || includeSet.has('veins') || includeSet.has('gases')
        const matchedPlanets = hasPlanetDetails
          ? star.planets.filter((planet) => matchesPlanetFilter(planet, payload.planetFilter))
          : []
        const returnedPlanets = matchedPlanets.slice(0, payload.limits.maxPlanetsPerStar)
        const output: Record<string, unknown> = {
          starNumber: star.index + 1,
          name: star.name,
          type: star.type,
          typeLabel: starTypeLabels[star.type],
          spectr: star.spectr,
          position: [...star.position],
          mass: star.mass,
          lifetime: star.lifetime,
          age: star.age,
          temperature: star.temperature,
          luminosity: star.luminosity,
          radius: star.radius,
          dysonRadius: star.dysonRadius,
          planetCount: star.planets.length,
        }
        if (hasPlanetDetails) {
          output.matchedPlanetCount = matchedPlanets.length
          output.returnedPlanetCount = returnedPlanets.length
          output.planetsTruncated = matchedPlanets.length > returnedPlanets.length
          output.planets = returnedPlanets.map((planet) => projectPlanet(planet, includeSet, payload.limits))
        }
        return output
      })
    }
    result.summary = buildQuerySummary(result)
    return finalizeQueryResult(result)
  } finally {
    engine.dispose()
  }
}

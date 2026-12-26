// 文件职责：承载地图种子查找器的设备作用域查询、唯一引擎实例与区间搜索任务/重试所有权。
// 使用：composables/dysonSphere/useSeedFinder.ts 只调用本仓库；页面与组件不得直接接触 Worker 或 WASM。
// 边界：不保存页面草稿、DOM 或弹窗状态；停用/卸载时由调用方释放引擎与缓存，查询键固定包含引擎与规则版本。

import {ref} from 'vue'
import {
  ENGINE_VERSION,
  MAX_RETAINED_HITS,
  RULE_VERSION,
  SeedFinderError,
  createSeedEngine,
  validateBatchSize,
  validateEngineRule,
  validateSeedParams,
  validateSeedQueryInput,
  validateSeedRange,
  type EngineRule,
  type GalaxyView,
  type RangeSearchTask,
  type SeedEngine,
  type SeedParams,
  type SeedQueryInput,
  type SeedRange,
  type SearchHit,
  type SearchSnapshot,
  type SearchStatus,
  type StarFilterResult,
} from '../packages/DSP-Seed-Finder/index'
import {queryClient, scopedQueries} from './query'

// =============== 设备作用域与规范化查询键 ===============
// 说明：查询复用 services/query.ts 的设备作用域；键内包含引擎、规则版本及完整参数，升级后旧键不会复用。
const deviceScope = ref('device')
const scoped = scopedQueries('seed-finder', deviceScope)
const QUERY_DOMAIN = 'seed-finder'

export interface SeedGalaxyQueryKey {
  readonly kind: 'generate'
  readonly input: SeedQueryInput
  readonly engineVersion: string
  readonly ruleVersion: number
}

export interface SeedFilterQueryKey {
  readonly kind: 'searchStar'
  readonly input: SeedQueryInput
  readonly rule: EngineRule
  readonly engineVersion: string
  readonly ruleVersion: number
}

function freezeParams(params: SeedParams): SeedParams {
  return Object.freeze({
    starCount: params.starCount,
    resourceMultiplier: params.resourceMultiplier,
    hiveInitialColonize: params.hiveInitialColonize,
    hiveMaxDensity: params.hiveMaxDensity,
  })
}

function freezeInput(input: SeedQueryInput): SeedQueryInput {
  const checked = validateSeedQueryInput(input)
  return Object.freeze({seed: checked.seed, ...freezeParams(checked)})
}

export function createGalaxyQueryKey(input: SeedQueryInput): SeedGalaxyQueryKey {
  return Object.freeze({
    kind: 'generate',
    input: freezeInput(input),
    engineVersion: ENGINE_VERSION,
    ruleVersion: RULE_VERSION,
  })
}

export function createFilterQueryKey(input: SeedQueryInput, rule: EngineRule): SeedFilterQueryKey {
  const checkedRule = validateEngineRule(rule)
  return Object.freeze({
    kind: 'searchStar',
    input: freezeInput(input),
    rule: checkedRule,
    engineVersion: ENGINE_VERSION,
    ruleVersion: RULE_VERSION,
  })
}

function assertQueryVersion(key: {engineVersion: string; ruleVersion: number}): void {
  if (key.engineVersion !== ENGINE_VERSION || key.ruleVersion !== RULE_VERSION) {
    throw new SeedFinderError('VERSION_MISMATCH', undefined, {stage: 'repository.queryVersion'})
  }
}

// =============== 引擎实例与查询 ===============
// 说明：引擎惰性创建并由仓库独占；每次释放后下一次查询重新创建 Worker，避免残留旧版本结果。
let engine: SeedEngine | null = null

function activeEngine(): SeedEngine {
  if (!engine) engine = createSeedEngine()
  return engine
}

const galaxyQueries = scoped('galaxy', async (key: SeedGalaxyQueryKey): Promise<GalaxyView> => {
  assertQueryVersion(key)
  return activeEngine().generate(key.input)
})

const filterQueries = scoped('filter', async (key: SeedFilterQueryKey): Promise<StarFilterResult> => {
  assertQueryVersion(key)
  return activeEngine().searchStar(key.input, key.rule)
})

// =============== 区间搜索控制器 ===============
// 说明：控制器包装底层任务，在失败重试时从首个未确认种子续查，并合并已确认命中、计数与覆盖范围。
export interface SeedRangeController {
  readonly range: SeedRange
  snapshot(): SearchSnapshot
  subscribe(listener: (snapshot: SearchSnapshot) => void): () => void
  pause(): void
  resume(): void
  cancel(): void
  retry(): boolean
  dispose(): void
}

interface SearchCarry {
  readonly hits: readonly SearchHit[]
  readonly hitCount: number
  readonly queried: number
  readonly truncated: boolean
  readonly startedAt: number
}

function isTerminalStatus(status: SearchStatus): boolean {
  return status === 'completed' || status === 'cancelled' || status === 'failed'
}

function mergeRetrySnapshot(base: SearchCarry, sub: SearchSnapshot, full: SearchSnapshot): SearchSnapshot {
  const room = Math.max(0, MAX_RETAINED_HITS - base.hits.length)
  const accepted = sub.hits.slice(0, room).map((hit) => Object.freeze({
    seed: hit.seed,
    indexes: Object.freeze([...hit.indexes]),
  }))
  const hits = accepted.length > 0
    ? Object.freeze([...base.hits, ...accepted])
    : base.hits
  const hitCount = base.hitCount + sub.hitCount
  const truncated = base.truncated || sub.truncated || accepted.length < sub.hits.length || hitCount > hits.length
  return Object.freeze({
    taskId: sub.taskId,
    range: full.range,
    params: full.params,
    rule: full.rule,
    batchSize: full.batchSize,
    engineVersion: full.engineVersion,
    ruleVersion: full.ruleVersion,
    status: sub.status,
    nextSeed: sub.nextSeed,
    queried: base.queried + sub.queried,
    total: full.total,
    hitCount,
    hits,
    truncated,
    ...(sub.error ? {error: Object.freeze({...sub.error})} : {}),
    startedAt: base.startedAt,
    ...(sub.finishedAt !== undefined ? {finishedAt: sub.finishedAt} : {}),
  })
}

class RangeControllerImpl implements SeedRangeController {
  readonly range: SeedRange
  private readonly params: SeedParams
  private readonly rule: EngineRule
  private readonly batchSize: number
  private task: RangeSearchTask
  private detachTask: (() => void) | null = null
  private listeners = new Set<(snapshot: SearchSnapshot) => void>()
  private current: SearchSnapshot
  private carry: SearchCarry | null = null
  private disposed = false

  constructor(range: SeedRange, params: SeedParams, rule: EngineRule, batchSize: number) {
    this.range = range
    this.params = params
    this.rule = rule
    this.batchSize = batchSize
    this.task = this.createTask(range)
    this.current = this.task.snapshot()
    this.bindTask(this.task)
  }

  snapshot(): SearchSnapshot {
    return this.current
  }

  subscribe(listener: (snapshot: SearchSnapshot) => void): () => void {
    this.listeners.add(listener)
    return () => {
      this.listeners.delete(listener)
    }
  }

  pause(): void {
    if (!this.disposed) this.task.pause()
  }

  resume(): void {
    if (!this.disposed) this.task.resume()
  }

  cancel(): void {
    if (this.disposed) return
    this.task.cancel()
  }

  retry(): boolean {
    if (this.disposed) return false
    const snapshot = this.current
    if (snapshot.status !== 'failed' || snapshot.nextSeed > this.range.end) return false
    if (snapshot.engineVersion !== ENGINE_VERSION || snapshot.ruleVersion !== RULE_VERSION) return false
    const remaining = validateSeedRange({start: snapshot.nextSeed, end: this.range.end})
    const nextTask = this.createTask(remaining)
    const carry: SearchCarry = {
      hits: snapshot.hits,
      hitCount: snapshot.hitCount,
      queried: snapshot.queried,
      truncated: snapshot.truncated,
      startedAt: snapshot.startedAt,
    }
    this.detachTask?.()
    this.detachTask = null
    this.carry = carry
    this.task = nextTask
    this.bindTask(nextTask)
    return true
  }

  dispose(): void {
    if (this.disposed) return
    this.disposed = true
    this.detachTask?.()
    this.detachTask = null
    try {
      this.task.dispose()
    } catch {
      // 终止清理失败不向退出流程抛错。
    }
    this.listeners.clear()
  }

  private createTask(range: SeedRange): RangeSearchTask {
    return activeEngine().findRange(range, this.params, this.rule, {batchSize: this.batchSize})
  }

  private bindTask(task: RangeSearchTask): void {
    const fullSnapshot = task.snapshot()
    this.current = this.carry ? mergeRetrySnapshot(this.carry, fullSnapshot, this.baseSnapshot(fullSnapshot)) : fullSnapshot
    const unsubscribe = task.subscribe((next) => {
      if (this.disposed || this.task !== task) return
      this.current = this.carry
        ? mergeRetrySnapshot(this.carry, next, this.baseSnapshot(next))
        : next
      this.emit()
    })
    this.detachTask = unsubscribe
  }

  private baseSnapshot(snapshot: SearchSnapshot): SearchSnapshot {
    return {
      taskId: snapshot.taskId,
      range: this.range,
      params: this.params,
      rule: this.rule,
      batchSize: this.batchSize,
      engineVersion: ENGINE_VERSION,
      ruleVersion: RULE_VERSION,
      status: snapshot.status,
      nextSeed: snapshot.nextSeed,
      queried: snapshot.queried,
      total: this.range.end - this.range.start + 1,
      hitCount: snapshot.hitCount,
      hits: snapshot.hits,
      truncated: snapshot.truncated,
      ...(snapshot.error ? {error: snapshot.error} : {}),
      startedAt: snapshot.startedAt,
      ...(snapshot.finishedAt !== undefined ? {finishedAt: snapshot.finishedAt} : {}),
    }
  }

  private emit(): void {
    const snapshot = this.current
    for (const listener of this.listeners) {
      try {
        listener(snapshot)
      } catch {
        // 单个订阅者异常不影响仓库状态和其他监听者。
      }
    }
  }
}

let activeRange: RangeControllerImpl | null = null

function hasActiveRange(): boolean {
  return Boolean(activeRange && !isTerminalStatus(activeRange.snapshot().status))
}

function createRangeController(range: SeedRange, params: SeedParams, rule: EngineRule, batchSize: number): SeedRangeController {
  if (hasActiveRange()) {
    throw new SeedFinderError('LIMIT_EXCEEDED', '已有批量搜索正在进行，请先等待或取消', {stage: 'repository.rangeBusy'})
  }
  // 旧任务已处于终态时仅释放其监听包装，底层 Worker 已由任务释放流程回收。
  activeRange?.dispose()
  const controller = new RangeControllerImpl(range, params, rule, batchSize)
  activeRange = controller
  return controller
}

// =============== 公开仓库接口 ===============
export const seedRepository = {
  /** 生成单星系；显式提交默认强制刷新，避免命中过期缓存。 */
  async generate(input: SeedQueryInput, force = true): Promise<GalaxyView> {
    return galaxyQueries.load(createGalaxyQueryKey(input), force)
  },

  /** 筛选当前星系命中的恒星索引；规则必须先通过包内校验与编译。 */
  async searchStar(input: SeedQueryInput, rule: EngineRule, force = true): Promise<StarFilterResult> {
    return filterQueries.load(createFilterQueryKey(input, rule), force)
  },

  /** 创建并启动区间搜索；活动搜索存在时拒绝重复启动。 */
  createRangeSearch(
    range: SeedRange,
    params: SeedParams,
    rule: EngineRule,
    options: {batchSize?: number} = {},
  ): SeedRangeController {
    const checkedRange = validateSeedRange(range)
    const checkedParams = validateSeedParams(params)
    const checkedRule = validateEngineRule(rule)
    const batchSize = validateBatchSize(options.batchSize ?? 32)
    return createRangeController(checkedRange, checkedParams, checkedRule, batchSize)
  },

  hasActiveRange,

  /** 页面停用或卸载时终止当前任务与 Worker；重复调用无副作用。 */
  disposeEngine(): void {
    const controller = activeRange
    activeRange = null
    if (controller) {
      try {
        controller.cancel()
      } catch {
        // 取消失败继续执行资源回收。
      }
      controller.dispose()
    }
    const current = engine
    engine = null
    current?.dispose()
  },

  clearCache(): void {
    void queryClient.cancelQueries({queryKey: [QUERY_DOMAIN]})
    queryClient.removeQueries({queryKey: [QUERY_DOMAIN]})
  },

  /** 卸载页面时同时释放计算资源与查询大对象。 */
  disposeAll(): void {
    seedRepository.disposeEngine()
    seedRepository.clearCache()
  },
}

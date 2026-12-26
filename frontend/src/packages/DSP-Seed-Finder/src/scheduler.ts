// 文件职责：实现主线程唯一计算入口、Worker 生命周期、单查串行化与区间搜索任务状态机。
// 使用：仓库通过 createSeedEngine() 获取实例；页面只读取快照与任务句柄，不直接操作 Worker。
// 边界：不解析星图原始对象，不持有 DOM/Wails 状态；所有校验失败、超时、取消和旧消息都走统一清理。

import {SeedFinderError, errorFromInfo, toSeedFinderError} from './errors'
import {
  type BatchMessage,
  type BatchRange,
  type EndMessage,
  type EndedMessage,
  type ErrorMessage,
  type MainMessage,
  type NextMessage,
  type ReadyMessage,
  type ResultMessage,
  type StartMessage,
  parseWorkerMessage,
} from './protocol'
import {
  compileRuleDraft,
  validateBatchSize,
  validateEngineRule,
  validateSeedParams,
  validateSeedQueryInput,
  validateSeedRange,
} from './rules'
import {
  DEFAULT_BATCH_SIZE,
  MAX_RETAINED_HITS,
  type EngineInfo,
  type EngineRule,
  type GalaxyView,
  type RangeSearchOptions,
  type RangeSearchTask,
  type SeedEngine,
  type SeedEngineOptions,
  type SeedFinderErrorInfo,
  type SeedParams,
  type SeedQueryInput,
  type SeedRange,
  type SearchHit,
  type SearchListener,
  type SearchSnapshot,
  type SearchStatus,
  type StarFilterResult,
} from './types'
import {ENGINE_VERSION, PROTOCOL_VERSION, RULE_VERSION} from './version'

const DEFAULT_TIMEOUTS = {
  initTimeoutMs: 10_000,
  queryTimeoutMs: 30_000,
  batchTimeoutMs: 30_000,
  endCleanupTimeoutMs: 5_000,
} as const

interface ResolvedTimeouts {
  readonly initTimeoutMs: number
  readonly queryTimeoutMs: number
  readonly batchTimeoutMs: number
  readonly endCleanupTimeoutMs: number
}

interface TaskHost {
  nextRequestId(prefix: string): string
  ensureReady(): Promise<EngineInfo>
  sendStartMessage(task: RangeTaskImpl): void
  sendNextMessage(task: RangeTaskImpl, range: BatchRange): void
  sendEndMessage(task: RangeTaskImpl): void
  faultTask(task: RangeTaskImpl, error: SeedFinderError): void
  releaseTask(task: RangeTaskImpl): void
}

interface ActiveSingle {
  readonly operation: 'generate' | 'searchStar'
  readonly input: SeedQueryInput
  readonly rule?: EngineRule
  readonly resolve: (value: never) => void
  readonly reject: (error: SeedFinderError) => void
  requestId: string
  timer: ReturnType<typeof setTimeout> | null
  sent: boolean
}

interface PendingSingle {
  readonly operation: 'generate' | 'searchStar'
  readonly input: SeedQueryInput
  readonly rule?: EngineRule
  readonly resolve: (value: never) => void
  readonly reject: (error: SeedFinderError) => void
}

function positiveTimeout(value: number | undefined, fallback: number): number {
  return typeof value === 'number' && Number.isFinite(value) && value > 0 ? Math.floor(value) : fallback
}

function resolveTimeouts(options: SeedEngineOptions = {}): ResolvedTimeouts {
  return {
    initTimeoutMs: positiveTimeout(options.initTimeoutMs, DEFAULT_TIMEOUTS.initTimeoutMs),
    queryTimeoutMs: positiveTimeout(options.queryTimeoutMs, DEFAULT_TIMEOUTS.queryTimeoutMs),
    batchTimeoutMs: positiveTimeout(options.batchTimeoutMs, DEFAULT_TIMEOUTS.batchTimeoutMs),
    endCleanupTimeoutMs: positiveTimeout(options.endCleanupTimeoutMs, DEFAULT_TIMEOUTS.endCleanupTimeoutMs),
  }
}

// =============== 区间搜索任务 ===============
// 说明：快照不可变，任何批次提交、暂停或终态都以整份新对象替换；确认范围由 nextSeed 表示。
class RangeTaskImpl implements RangeSearchTask {
  readonly id: number
  readonly range: SeedRange
  readonly params: SeedParams
  readonly rule: EngineRule
  readonly batchSize: number
  readonly done: Promise<SearchSnapshot>

  private readonly host: TaskHost
  private readonly rangeEndExclusive: number
  private readonly batchTimeoutMs: number
  private readonly endCleanupTimeoutMs: number
  private snap: SearchSnapshot
  private listeners = new Set<SearchListener>()
  private resolveDone!: (snapshot: SearchSnapshot) => void
  private batchTimer: ReturnType<typeof setTimeout> | null = null
  private endTimer: ReturnType<typeof setTimeout> | null = null
  private ready = false
  private started = false
  private pauseRequested = false
  private batchInFlight = false
  private awaitingNext = false
  private endSent = false
  private requestIdValue = ''
  private batchIdValue = 0
  private expectedBatchStart = 0
  private expectedBatchEnd = 0

  constructor(
    id: number,
    range: SeedRange,
    params: SeedParams,
    rule: EngineRule,
    batchSize: number,
    host: TaskHost,
    timeouts: ResolvedTimeouts,
  ) {
    this.id = id
    this.range = range
    this.params = params
    this.rule = rule
    this.batchSize = batchSize
    this.host = host
    this.rangeEndExclusive = range.end + 1
    this.batchTimeoutMs = timeouts.batchTimeoutMs
    this.endCleanupTimeoutMs = timeouts.endCleanupTimeoutMs
    this.done = new Promise<SearchSnapshot>((resolve) => {
      this.resolveDone = resolve
    })
    this.snap = Object.freeze({
      taskId: id,
      range,
      params,
      rule,
      batchSize,
      engineVersion: ENGINE_VERSION,
      ruleVersion: RULE_VERSION,
      status: 'running' as const,
      nextSeed: range.start,
      queried: 0,
      total: this.rangeEndExclusive - range.start,
      hitCount: 0,
      hits: Object.freeze([]) as readonly SearchHit[],
      truncated: false,
      startedAt: Date.now(),
    })
    this.done.catch(() => undefined)
  }

  get wireRequestId(): string {
    return this.requestIdValue
  }

  get wireBatchId(): number {
    return this.batchIdValue
  }

  isTerminal(): boolean {
    return this.isTerminalStatus(this.snap.status)
  }

  snapshot(): SearchSnapshot {
    return this.snap
  }

  subscribe(listener: SearchListener): () => void {
    this.listeners.add(listener)
    return () => {
      this.listeners.delete(listener)
    }
  }

  start(): void {
    void this.host.ensureReady().then(() => {
      if (this.isTerminal()) return
      this.ready = true
      if (this.pauseRequested) {
        this.updateStatus('paused')
        return
      }
      this.sendStartBatch()
    }).catch((error: unknown) => {
      if (this.isTerminal()) return
      this.host.faultTask(this, toSeedFinderError(error, 'LOAD_FAILED', 'task.ready'))
    })
  }

  pause(): void {
    if (this.isTerminal() || this.endSent) return
    if (this.pauseRequested && (this.snap.status === 'paused' || this.snap.status === 'pausing')) return
    this.pauseRequested = true
    if (this.batchInFlight) {
      this.updateStatus('pausing')
      return
    }
    if (!this.started || this.awaitingNext) {
      this.updateStatus('paused')
    }
  }

  resume(): void {
    if (this.isTerminal() || this.endSent) return
    if (!this.pauseRequested && this.snap.status === 'running') return
    if (this.snap.status === 'pausing' && this.batchInFlight) {
      this.pauseRequested = false
      this.updateStatus('running')
      return
    }
    this.pauseRequested = false
    if (this.batchInFlight) {
      this.updateStatus('running')
      return
    }
    if (this.awaitingNext) {
      this.awaitingNext = false
      this.updateStatus('running')
      this.sendNextBatch()
      return
    }
    if (!this.started) {
      this.updateStatus('running')
      if (this.ready) this.sendStartBatch()
      return
    }
    this.updateStatus('running')
  }

  cancel(): void {
    if (this.isTerminal()) return
    this.pauseRequested = false
    this.settle('cancelled')
    this.host.releaseTask(this)
  }

  dispose(): void {
    this.cancel()
    this.listeners.clear()
  }

  handleBatch(message: BatchMessage): void {
    if (this.isTerminal()) return
    if (message.taskId !== this.id) return
    if (!this.batchInFlight) {
      if (message.batchId <= this.batchIdValue) return
      this.host.faultTask(this, new SeedFinderError('INVALID_RESULT', undefined, {stage: 'task.batch.unexpected'}))
      return
    }
    if (message.requestId !== this.requestIdValue || message.batchId !== this.batchIdValue) {
      if (message.batchId < this.batchIdValue) return
      this.host.faultTask(this, new SeedFinderError('INVALID_RESULT', undefined, {stage: 'task.batch.correlation'}))
      return
    }
    if (message.range.start !== this.expectedBatchStart || message.range.start !== this.snap.nextSeed || message.range.endExclusive !== this.expectedBatchEnd) {
      this.host.faultTask(this, new SeedFinderError('INVALID_RESULT', undefined, {stage: 'task.batch.range'}))
      return
    }
    const starCount = this.params.starCount
    for (const hit of message.hits) {
      if (hit.seed < this.expectedBatchStart || hit.seed >= this.expectedBatchEnd) {
        this.host.faultTask(this, new SeedFinderError('INVALID_RESULT', undefined, {stage: 'task.batch.hitSeed'}))
        return
      }
      if (hit.indexes.length === 0 || hit.indexes.some((index) => !Number.isInteger(index) || index < 0 || index >= starCount)) {
        this.host.faultTask(this, new SeedFinderError('INVALID_RESULT', undefined, {stage: 'task.batch.hitIndex'}))
        return
      }
    }
    this.clearBatchTimer()
    this.batchInFlight = false

    const newNextSeed = message.range.endExclusive
    const room = Math.max(0, MAX_RETAINED_HITS - this.snap.hits.length)
    const accepted = message.hits.slice(0, room).map((hit) => Object.freeze({
      seed: hit.seed,
      indexes: Object.freeze([...hit.indexes]),
    }))
    const newHits = accepted.length > 0
      ? Object.freeze([...this.snap.hits, ...accepted])
      : this.snap.hits
    const hitCount = this.snap.hitCount + message.hits.length
    const truncated = this.snap.truncated || accepted.length < message.hits.length || hitCount > newHits.length
    const isFinal = newNextSeed >= this.rangeEndExclusive
    const status: SearchStatus = isFinal ? 'running' : (this.pauseRequested ? 'paused' : 'running')
    // Worker 回报后必然在等 next/end；即使订阅者在 emit 内请求暂停或恢复，也以该状态为准。
    this.awaitingNext = !isFinal
    this.snap = Object.freeze({
      ...this.snap,
      status,
      nextSeed: newNextSeed,
      queried: newNextSeed - this.range.start,
      hitCount,
      hits: newHits,
      truncated,
    })
    this.emit()

    if (this.isTerminal()) return
    if (isFinal) {
      if (this.endSent) return
      this.endSent = true
      this.requestIdValue = this.host.nextRequestId('end')
      this.armEndTimer()
      this.host.sendEndMessage(this)
      return
    }
    // emit 内可能有监听者调用 resume() 并已发送下一批；此时 awaitingNext 已被清空，不能再重复发送。
    if (!this.awaitingNext) return
    if (this.pauseRequested) {
      this.updateStatus('paused')
      return
    }
    this.awaitingNext = false
    this.sendNextBatch()
  }

  handleEnded(message: EndedMessage): void {
    if (this.isTerminal()) return
    if (message.taskId !== this.id) return
    if (!this.endSent || message.batchId !== this.batchIdValue || message.requestId !== this.requestIdValue) {
      if (message.batchId < this.batchIdValue) return
      this.host.faultTask(this, new SeedFinderError('INVALID_RESULT', undefined, {stage: 'task.ended.correlation'}))
      return
    }
    this.finishCompleted()
  }

  applyFailure(error: SeedFinderError): void {
    if (this.isTerminal()) return
    this.pauseRequested = false
    this.settle('failed', error.toInfo())
  }

  private sendStartBatch(): void {
    this.started = true
    this.batchIdValue = 1
    this.requestIdValue = this.host.nextRequestId('start')
    this.expectedBatchStart = this.snap.nextSeed
    this.expectedBatchEnd = Math.min(this.expectedBatchStart + this.batchSize, this.rangeEndExclusive)
    this.batchInFlight = true
    this.awaitingNext = false
    this.armBatchTimer()
    this.host.sendStartMessage(this)
  }

  private sendNextBatch(): void {
    const start = this.snap.nextSeed
    const endExclusive = Math.min(start + this.batchSize, this.rangeEndExclusive)
    this.batchIdValue += 1
    this.requestIdValue = this.host.nextRequestId('next')
    this.expectedBatchStart = start
    this.expectedBatchEnd = endExclusive
    this.batchInFlight = true
    this.awaitingNext = false
    this.armBatchTimer()
    this.host.sendNextMessage(this, {start, endExclusive})
  }

  private finishCompleted(): void {
    if (this.isTerminal()) return
    this.clearTimers()
    this.endSent = false
    this.settle('completed')
    this.host.releaseTask(this)
  }

  private updateStatus(status: SearchStatus): void {
    if (this.isTerminal() || this.snap.status === status) return
    this.snap = Object.freeze({...this.snap, status})
    this.emit()
  }

  private settle(status: 'completed' | 'cancelled' | 'failed', error?: SeedFinderErrorInfo): void {
    if (this.isTerminal()) return
    this.clearTimers()
    this.batchInFlight = false
    this.awaitingNext = false
    this.endSent = false
    const next = Object.freeze({
      ...this.snap,
      status,
      ...(error ? {error: Object.freeze({...error})} : {}),
      finishedAt: Date.now(),
    })
    this.snap = next
    this.emit()
    this.resolveDone(next)
  }

  private emit(): void {
    const snapshot = this.snap
    for (const listener of this.listeners) {
      try {
        listener(snapshot)
      } catch {
        // 单个订阅者异常不影响其他监听者或任务状态机。
      }
    }
  }

  private armBatchTimer(): void {
    this.clearBatchTimer()
    this.batchTimer = setTimeout(() => {
      this.batchTimer = null
      if (!this.batchInFlight || this.isTerminal()) return
      this.host.faultTask(this, new SeedFinderError('TIMEOUT', undefined, {stage: 'task.batchTimeout'}))
    }, this.batchTimeoutMs)
  }

  private clearBatchTimer(): void {
    if (this.batchTimer !== null) {
      clearTimeout(this.batchTimer)
      this.batchTimer = null
    }
  }

  private armEndTimer(): void {
    this.clearEndTimer()
    this.endTimer = setTimeout(() => {
      this.endTimer = null
      if (this.isTerminal() || !this.endSent) return
      // 全部批次已提交，清理握手超时只回收 Worker 并把已确认覆盖标为完成。
      this.finishCompleted()
    }, this.endCleanupTimeoutMs)
  }

  private clearEndTimer(): void {
    if (this.endTimer !== null) {
      clearTimeout(this.endTimer)
      this.endTimer = null
    }
  }

  private clearTimers(): void {
    this.clearBatchTimer()
    this.clearEndTimer()
  }

  private isTerminalStatus(status: SearchStatus): boolean {
    return status === 'completed' || status === 'cancelled' || status === 'failed'
  }
}

// =============== 引擎控制器 ===============
class SeedEngineController implements SeedEngine {
  private readonly timeouts: ResolvedTimeouts
  private worker: Worker | null = null
  private generation = 0
  private generationCounter = 0
  private requestCounter = 0
  private taskCounter = 0
  private disposed = false
  private readyInfo: EngineInfo | null = null
  private readyPromise: Promise<EngineInfo> | null = null
  private readyResolve: ((info: EngineInfo) => void) | null = null
  private readyReject: ((error: SeedFinderError) => void) | null = null
  private initRequestId: string | null = null
  private initTimer: ReturnType<typeof setTimeout> | null = null
  private singleActive: ActiveSingle | null = null
  private singlePending: PendingSingle | null = null
  private task: RangeTaskImpl | null = null

  private readonly taskHost: TaskHost = {
    nextRequestId: (prefix) => this.nextRequestId(prefix),
    ensureReady: () => this.ensureReady(),
    sendStartMessage: (task) => this.sendTaskStart(task),
    sendNextMessage: (task, range) => this.sendTaskNext(task, range),
    sendEndMessage: (task) => this.sendTaskEnd(task),
    faultTask: (task, error) => this.faultTask(task, error),
    releaseTask: (task) => this.releaseTask(task),
  }

  constructor(options: SeedEngineOptions = {}) {
    this.timeouts = resolveTimeouts(options)
  }

  ready(): Promise<EngineInfo> {
    return this.ensureReady()
  }

  generate(input: SeedQueryInput): Promise<GalaxyView> {
    let validated: SeedQueryInput
    try {
      validated = validateSeedQueryInput(input)
    } catch (error) {
      return Promise.reject(toSeedFinderError(error, 'INVALID_INPUT', 'engine.generate'))
    }
    return this.enqueueSingle<GalaxyView>('generate', validated)
  }

  searchStar(input: SeedQueryInput, rule: EngineRule): Promise<StarFilterResult> {
    let validatedInput: SeedQueryInput
    let validatedRule: EngineRule
    try {
      validatedInput = validateSeedQueryInput(input)
      validatedRule = validateEngineRule(rule)
    } catch (error) {
      return Promise.reject(toSeedFinderError(error, 'INVALID_INPUT', 'engine.searchStar'))
    }
    return this.enqueueSingle<StarFilterResult>('searchStar', validatedInput, validatedRule)
  }

  /** 用于界面或调用方在提交草稿前复用与包内一致的规则编译。 */
  static compileRule(draft: unknown): EngineRule {
    return compileRuleDraft(draft)
  }

  findRange(range: SeedRange, params: SeedParams, rule: EngineRule, options?: RangeSearchOptions): RangeSearchTask {
    if (this.disposed) {
      throw new SeedFinderError('SUPERSEDED', '计算引擎已释放', {stage: 'engine.disposed'})
    }
    const validatedRange = validateSeedRange(range)
    const validatedParams = validateSeedParams(params)
    const validatedRule = validateEngineRule(rule)
    const batchSize = options === undefined || options.batchSize === undefined
      ? DEFAULT_BATCH_SIZE
      : validateBatchSize(options.batchSize)
    if (this.task && !this.task.isTerminal()) {
      throw new SeedFinderError('LIMIT_EXCEEDED', '已有批量搜索正在进行，请先等待或取消', {stage: 'range.busy'})
    }
    if (this.singleActive || this.singlePending) {
      throw new SeedFinderError('LIMIT_EXCEEDED', '正在计算单种子结果，请稍候再开始搜索', {stage: 'range.singleBusy'})
    }
    const task = new RangeTaskImpl(
      ++this.taskCounter,
      validatedRange,
      validatedParams,
      validatedRule,
      batchSize,
      this.taskHost,
      this.timeouts,
    )
    this.task = task
    task.start()
    return task
  }

  dispose(): void {
    if (this.disposed) return
    this.disposed = true
    const error = new SeedFinderError('SUPERSEDED', '计算引擎已释放', {stage: 'engine.disposed'})
    const active = this.singleActive
    this.singleActive = null
    this.clearSingleTimer(active)
    const pending = this.singlePending
    this.singlePending = null
    if (active) active.reject(error)
    if (pending) pending.reject(error)
    const task = this.task
    this.task = null
    if (task && !task.isTerminal()) {
      task.applyFailure(error)
      task.dispose()
    }
    this.teardownWorker(error)
  }

  private nextRequestId(prefix: string): string {
    this.requestCounter += 1
    return `${prefix}-${this.generationCounter}-${this.requestCounter}`
  }

  private ensureReady(): Promise<EngineInfo> {
    if (this.disposed) {
      return Promise.reject(new SeedFinderError('SUPERSEDED', '计算引擎已释放', {stage: 'engine.disposed'}))
    }
    if (this.readyInfo) return Promise.resolve(this.readyInfo)
    if (this.readyPromise) return this.readyPromise
    if (this.worker) {
      return Promise.reject(new SeedFinderError('INVALID_RESULT', undefined, {stage: 'worker.state'}))
    }
    let worker: Worker
    try {
      worker = new Worker(new URL('./worldgen.worker.ts', import.meta.url), {
        type: 'module',
        name: 'seed-finder',
      })
    } catch {
      return Promise.reject(new SeedFinderError('LOAD_FAILED', undefined, {stage: 'worker.create'}))
    }
    this.generationCounter += 1
    this.generation = this.generationCounter
    this.worker = worker
    worker.onmessage = (event) => this.onWorkerMessage(worker, event)
    worker.onerror = () => this.onWorkerCrash(worker, 'worker.error')
    worker.onmessageerror = () => this.onWorkerCrash(worker, 'worker.messageerror')

    const requestId = this.nextRequestId('init')
    this.initRequestId = requestId
    let resolveReady!: (info: EngineInfo) => void
    let rejectReady!: (error: SeedFinderError) => void
    const promise = new Promise<EngineInfo>((resolve, reject) => {
      resolveReady = resolve
      rejectReady = reject
    })
    this.readyPromise = promise
    this.readyResolve = (info) => {
      this.readyPromise = null
      resolveReady(info)
    }
    this.readyReject = (error) => {
      this.readyPromise = null
      rejectReady(error)
    }
    promise.catch(() => undefined)
    this.initTimer = setTimeout(() => {
      if (this.worker === worker && !this.readyInfo) {
        this.failWorker(new SeedFinderError('TIMEOUT', undefined, {stage: 'init'}))
      }
    }, this.timeouts.initTimeoutMs)
    this.postToWorker({
      protocolVersion: PROTOCOL_VERSION,
      engineVersion: ENGINE_VERSION,
      generation: this.generation,
      requestId,
      kind: 'init',
    })
    return promise
  }

  private enqueueSingle<T>(operation: 'generate' | 'searchStar', input: SeedQueryInput, rule?: EngineRule): Promise<T> {
    if (this.disposed) {
      return Promise.reject(new SeedFinderError('SUPERSEDED', '计算引擎已释放', {stage: 'engine.disposed'}))
    }
    if (this.task && !this.task.isTerminal()) {
      return Promise.reject(new SeedFinderError('LIMIT_EXCEEDED', '批量搜索进行中，请先等待或取消后再查看其它种子', {stage: 'single.busy'}))
    }
    return new Promise<T>((resolve, reject) => {
      const entry: PendingSingle = {
        operation,
        input,
        ...(rule ? {rule} : {}),
        resolve: resolve as (value: never) => void,
        reject,
      }
      if (this.singleActive) {
        const previous = this.singlePending
        this.singlePending = entry
        previous?.reject(new SeedFinderError('SUPERSEDED', undefined, {stage: 'single.superseded'}))
        return
      }
      this.activateSingle(entry)
    })
  }

  private activateSingle(entry: PendingSingle): void {
    const active: ActiveSingle = {
      ...entry,
      requestId: this.nextRequestId(entry.operation),
      timer: null,
      sent: false,
    }
    this.singleActive = active
    void this.ensureReady().then(() => {
      if (this.disposed || this.singleActive !== active) return
      this.sendSingle(active)
    }).catch((error: unknown) => {
      if (this.singleActive !== active) return
      this.singleActive = null
      const normalized = toSeedFinderError(error, 'LOAD_FAILED', 'single.ready')
      const pending = this.singlePending
      this.singlePending = null
      active.reject(normalized)
      pending?.reject(normalized)
    })
  }

  private sendSingle(active: ActiveSingle): void {
    if (!this.worker) {
      this.failWorker(new SeedFinderError('ENGINE_FAILED', undefined, {stage: 'single.noWorker'}))
      return
    }
    active.sent = true
    active.timer = setTimeout(() => {
      if (this.singleActive === active) {
        this.failWorker(new SeedFinderError('TIMEOUT', undefined, {stage: 'single.timeout'}))
      }
    }, this.timeouts.queryTimeoutMs)
    if (active.operation === 'generate') {
      this.postToWorker({
        protocolVersion: PROTOCOL_VERSION,
        engineVersion: ENGINE_VERSION,
        generation: this.generation,
        requestId: active.requestId,
        kind: 'generate',
        input: active.input,
      })
    } else {
      this.postToWorker({
        protocolVersion: PROTOCOL_VERSION,
        engineVersion: ENGINE_VERSION,
        generation: this.generation,
        requestId: active.requestId,
        kind: 'searchStar',
        input: active.input,
        rule: active.rule as EngineRule,
      })
    }
  }

  private sendTaskStart(task: RangeTaskImpl): void {
    if (this.task !== task || !this.worker) {
      this.faultTask(task, new SeedFinderError('ENGINE_FAILED', undefined, {stage: 'task.start.noWorker'}))
      return
    }
    const message: StartMessage = {
      protocolVersion: PROTOCOL_VERSION,
      engineVersion: ENGINE_VERSION,
      generation: this.generation,
      requestId: task.wireRequestId,
      kind: 'start',
      taskId: task.id,
      range: {start: task.range.start, endExclusive: task.range.end + 1},
      params: task.params,
      rule: task.rule,
      batchSize: task.batchSize,
    }
    this.postToWorker(message)
  }

  private sendTaskNext(task: RangeTaskImpl, range: BatchRange): void {
    if (this.task !== task || !this.worker) {
      this.faultTask(task, new SeedFinderError('ENGINE_FAILED', undefined, {stage: 'task.next.noWorker'}))
      return
    }
    const message: NextMessage = {
      protocolVersion: PROTOCOL_VERSION,
      engineVersion: ENGINE_VERSION,
      generation: this.generation,
      requestId: task.wireRequestId,
      kind: 'next',
      taskId: task.id,
      batchId: task.wireBatchId,
      range,
    }
    this.postToWorker(message)
  }

  private sendTaskEnd(task: RangeTaskImpl): void {
    if (this.task !== task || !this.worker) {
      this.faultTask(task, new SeedFinderError('ENGINE_FAILED', undefined, {stage: 'task.end.noWorker'}))
      return
    }
    const message: EndMessage = {
      protocolVersion: PROTOCOL_VERSION,
      engineVersion: ENGINE_VERSION,
      generation: this.generation,
      requestId: task.wireRequestId,
      kind: 'end',
      taskId: task.id,
      batchId: task.wireBatchId,
    }
    this.postToWorker(message)
  }

  private postToWorker(message: MainMessage): boolean {
    const worker = this.worker
    if (!worker) {
      this.failWorker(new SeedFinderError('ENGINE_FAILED', undefined, {stage: 'worker.missing'}))
      return false
    }
    try {
      worker.postMessage(message)
      return true
    } catch {
      this.failWorker(new SeedFinderError('ENGINE_FAILED', undefined, {stage: 'worker.post'}))
      return false
    }
  }

  private clearSingleTimer(active: ActiveSingle | null): void {
    if (active?.timer) {
      clearTimeout(active.timer)
      active.timer = null
    }
  }

  private settleSingleSuccess(active: ActiveSingle, message: ResultMessage): void {
    if (this.singleActive !== active) return
    if (active.operation !== message.operation) {
      this.failWorker(new SeedFinderError('INVALID_RESULT', undefined, {stage: 'worker.resultOperation'}))
      return
    }
    this.clearSingleTimer(active)
    this.singleActive = null
    if (active.operation === 'generate') {
      ;(active.resolve as (value: GalaxyView) => void)(message.data as GalaxyView)
    } else {
      ;(active.resolve as (value: StarFilterResult) => void)(message.data as StarFilterResult)
    }
    const pending = this.singlePending
    this.singlePending = null
    if (pending && !this.disposed) this.activateSingle(pending)
  }

  private faultTask(task: RangeTaskImpl, error: SeedFinderError): void {
    if (this.task === task) this.task = null
    task.applyFailure(error)
    this.teardownWorker(error)
  }

  private releaseTask(task: RangeTaskImpl): void {
    if (this.task === task) this.task = null
    this.teardownWorker(new SeedFinderError('SUPERSEDED', undefined, {stage: 'worker.taskRelease'}))
  }

  private teardownWorker(reason: SeedFinderError): void {
    if (this.initTimer !== null) {
      clearTimeout(this.initTimer)
      this.initTimer = null
    }
    const worker = this.worker
    this.worker = null
    if (worker) {
      worker.onmessage = null
      worker.onerror = null
      worker.onmessageerror = null
      try {
        worker.terminate()
      } catch {
        // 重复终止或平台已回收时忽略。
      }
    }
    this.readyInfo = null
    this.readyPromise = null
    this.readyResolve = null
    this.initRequestId = null
    const reject = this.readyReject
    this.readyReject = null
    reject?.(reason)
  }

  private failWorker(error: SeedFinderError): void {
    const active = this.singleActive
    this.singleActive = null
    this.clearSingleTimer(active)
    const pending = this.singlePending
    this.singlePending = null
    const task = this.task
    this.task = null
    this.teardownWorker(error)
    if (active) active.reject(error)
    if (pending) pending.reject(error)
    if (task) task.applyFailure(error)
  }

  private onWorkerCrash(worker: Worker, stage: string): void {
    if (this.worker !== worker) return
    this.failWorker(new SeedFinderError(stage === 'worker.messageerror' ? 'INVALID_RESULT' : 'ENGINE_FAILED', undefined, {stage}))
  }

  private onWorkerMessage(worker: Worker, event: MessageEvent): void {
    if (this.worker !== worker) return
    let message: ReturnType<typeof parseWorkerMessage>
    try {
      message = parseWorkerMessage(event.data)
    } catch (error) {
      this.failWorker(toSeedFinderError(error, 'INVALID_RESULT', 'worker.message'))
      return
    }
    if (message.generation !== this.generation) return
    switch (message.kind) {
      case 'ready':
        this.handleReady(message)
        break
      case 'result':
        this.handleResult(message)
        break
      case 'batch':
        this.handleBatch(message)
        break
      case 'ended':
        this.handleEnded(message)
        break
      case 'error':
        this.handleErrorMessage(message)
        break
    }
  }

  private handleReady(message: ReadyMessage): void {
    if (!this.initRequestId || message.requestId !== this.initRequestId || this.readyInfo || !this.readyResolve) {
      this.failWorker(new SeedFinderError('INVALID_RESULT', undefined, {stage: 'worker.ready'}))
      return
    }
    if (this.initTimer !== null) {
      clearTimeout(this.initTimer)
      this.initTimer = null
    }
    const info: EngineInfo = {
      engineVersion: message.engineVersion,
      protocolVersion: message.protocolVersion,
      ruleVersion: message.ruleVersion,
    }
    this.readyInfo = info
    this.initRequestId = null
    const resolve = this.readyResolve
    this.readyResolve = null
    this.readyReject = null
    this.readyPromise = null
    resolve(info)
  }

  private handleResult(message: ResultMessage): void {
    const active = this.singleActive
    if (!active || !active.sent || active.requestId !== message.requestId) return
    this.settleSingleSuccess(active, message)
  }

  private handleBatch(message: BatchMessage): void {
    const task = this.task
    if (!task) return
    if (message.taskId !== task.id) return
    task.handleBatch(message)
  }

  private handleEnded(message: EndedMessage): void {
    const task = this.task
    if (!task) return
    if (message.taskId !== task.id) return
    task.handleEnded(message)
  }

  private handleErrorMessage(message: ErrorMessage): void {
    const error = errorFromInfo(message.error)
    if (this.initRequestId && message.requestId === this.initRequestId && !this.readyInfo) {
      this.failWorker(error)
      return
    }
    if (this.singleActive && message.requestId === this.singleActive.requestId) {
      this.failWorker(error)
      return
    }
    if (this.task && message.requestId === this.task.wireRequestId) {
      this.faultTask(this.task, error)
    }
  }
}

export function createSeedEngine(options: SeedEngineOptions = {}): SeedEngine {
  return new SeedEngineController(options)
}

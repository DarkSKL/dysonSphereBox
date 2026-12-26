// 文件职责：在专用模块 Worker 内初始化 WASM、处理主线程消息、执行单查与分批回调。
// 使用：由 scheduler.ts 通过模块 Worker 入口创建；页面与仓库不得直接访问本文件或 WASM 全局。
// 边界：不接收 Wails/数据库/文件能力；所有回包都先校验再发送，非法状态立即停止并回报错误。

import {
  callFindStars,
  ensureEngineLoaded,
  generateGalaxy,
  installFoundCallback,
  projectStarFilterResult,
  validateRawFoundResult,
} from './engine'
import {SeedFinderError, toSeedFinderError} from './errors'
import {
  parseMainMessage,
  type EndMessage,
  type GenerateMessage,
  type InitMessage,
  type MainMessage,
  type NextMessage,
  type SearchStarMessage,
  type StartMessage,
  type WorkerMessage,
} from './protocol'
import {validateEngineRule, validateSeedQueryInput} from './rules'
import type {EngineRule, SeedParams, SeedQueryInput, SearchHit} from './types'
import {ENGINE_VERSION, PROTOCOL_VERSION, RULE_VERSION} from './version'

interface WorkerScope {
  postMessage(message: unknown): void
  addEventListener(type: string, listener: (event: unknown) => void): void
}

const scope = globalThis as unknown as WorkerScope
const REQUEST_ID_PATTERN = /^[A-Za-z0-9:_-]{1,80}$/

// =============== Worker 状态 ===============
// 说明：主线程保证同一时刻只有一个单查或一个批量任务；这里维护对应的回调上下文与等待解析器。
let initialized = false
let loadPromise: Promise<void> | null = null
let pendingSingleSearch: {input: SeedQueryInput; rule: EngineRule; base: ReplyBase} | null = null

interface ReplyBase {
  readonly generation: number
  readonly requestId: string
}

interface RangeContext {
  readonly generation: number
  readonly taskId: number
  readonly fullRange: {readonly start: number; readonly endExclusive: number}
  readonly params: SeedParams
  readonly rule: EngineRule
  readonly batchSize: number
  requestId: string
  batchId: number
  batchStart: number
  batchEndExclusive: number
  expectSeed: number
  batchHits: SearchHit[]
  waiting: boolean
  resolver: ((nextSeed: number | null) => void) | null
  ended: boolean
}

let activeRange: RangeContext | null = null

function replyBase(base: ReplyBase): ReplyBase & {protocolVersion: number; engineVersion: string} {
  return {
    protocolVersion: PROTOCOL_VERSION,
    engineVersion: ENGINE_VERSION,
    generation: base.generation,
    requestId: base.requestId,
  }
}

function baseOfMessage(message: MainMessage): ReplyBase {
  return {generation: message.generation, requestId: message.requestId}
}

function post(message: WorkerMessage): void {
  try {
    scope.postMessage(message)
  } catch {
    // Worker 被主线程终止或结构化克隆失败时没有可用的回包通道，直接停止后续计算。
    abortActiveState()
  }
}

function postError(base: ReplyBase | null, error: unknown, stage = 'worker'): void {
  if (!base) return
  const normalized = toSeedFinderError(error, 'ENGINE_FAILED', stage)
  post({
    ...replyBase(base),
    kind: 'error',
    error: normalized.toInfo(),
  })
}

function safeFallbackBase(raw: unknown): ReplyBase | null {
  if (typeof raw !== 'object' || raw === null) return null
  const record = raw as Record<string, unknown>
  const generation = record.generation
  const requestId = record.requestId
  if (typeof generation !== 'number' || !Number.isInteger(generation) || generation < 1 || generation > Number.MAX_SAFE_INTEGER) return null
  if (typeof requestId !== 'string' || !REQUEST_ID_PATTERN.test(requestId)) return null
  return {generation, requestId}
}

function abortActiveState(): void {
  const range = activeRange
  activeRange = null
  if (range) {
    range.ended = true
    range.waiting = false
    const resolver = range.resolver
    range.resolver = null
    resolver?.(null)
  }
  pendingSingleSearch = null
}

// =============== 上游 found 回调 ===============
// 说明：上游会无条件对回调返回值调用 then，因此入口始终返回 Promise；
//       单查只取首个种子结果后返回 null；批量在批内返回下一个种子，批满后挂起等待 next/end。
async function handleFound(raw: unknown): Promise<number | null> {
  try {
    if (activeRange) return await handleRangeFound(raw)
    if (pendingSingleSearch) return handleSingleFound(raw)
    return null
  } catch (error) {
    const range = activeRange
    const single = pendingSingleSearch
    abortActiveState()
    const base = single?.base ?? (range ? {generation: range.generation, requestId: range.requestId} : null)
    postError(base, error, 'worker.found')
    return null
  }
}

function handleSingleFound(raw: unknown): null {
  const pending = pendingSingleSearch
  pendingSingleSearch = null
  if (!pending) return null
  try {
    const result = projectStarFilterResult(raw, pending.input, pending.rule)
    post({
      ...replyBase(pending.base),
      kind: 'result',
      operation: 'searchStar',
      data: result,
    })
  } catch (error) {
    postError(pending.base, error, 'worker.searchStar.result')
  }
  return null
}

async function handleRangeFound(raw: unknown): Promise<number | null> {
  const ctx = activeRange
  if (!ctx || ctx.ended) return null
  try {
    if (ctx.waiting) throw new SeedFinderError('INVALID_RESULT', undefined, {stage: 'worker.batch.unexpectedFound'})
    const found = validateRawFoundResult(raw, ctx.expectSeed, ctx.params.starCount)
    if (found.seed < ctx.batchStart || found.seed >= ctx.batchEndExclusive) {
      throw new SeedFinderError('INVALID_RESULT', undefined, {stage: 'worker.batch.foundRange'})
    }
    ctx.expectSeed += 1
    if (found.indexes.length > 0) ctx.batchHits.push({seed: found.seed, indexes: found.indexes})

    if (ctx.expectSeed >= ctx.batchEndExclusive) {
      ctx.waiting = true
      let resolveWait!: (next: number | null) => void
      const wait = new Promise<number | null>((resolve) => {
        resolveWait = resolve
      })
      ctx.resolver = resolveWait
      post({
        ...replyBase({generation: ctx.generation, requestId: ctx.requestId}),
        kind: 'batch',
        taskId: ctx.taskId,
        batchId: ctx.batchId,
        range: {start: ctx.batchStart, endExclusive: ctx.batchEndExclusive},
        hits: ctx.batchHits,
      })
      return await wait
    }
    return ctx.expectSeed
  } catch (error) {
    if (activeRange === ctx) activeRange = null
    ctx.ended = true
    postError({generation: ctx.generation, requestId: ctx.requestId}, error, 'worker.batch')
    return null
  }
}

// =============== 消息处理 ===============
async function handleInit(message: InitMessage): Promise<void> {
  if (!loadPromise) loadPromise = ensureEngineLoaded()
  await loadPromise
  initialized = true
  post({
    ...replyBase(baseOfMessage(message)),
    kind: 'ready',
    ruleVersion: RULE_VERSION,
  })
}

function handleGenerate(message: GenerateMessage): void {
  if (!initialized) throw new SeedFinderError('LOAD_FAILED', undefined, {stage: 'worker.notInitialized'})
  if (activeRange || pendingSingleSearch) throw new SeedFinderError('LIMIT_EXCEEDED', '计算引擎正忙，请等待当前任务结束', {stage: 'worker.busy'})
  const input = validateSeedQueryInput(message.input)
  const data = generateGalaxy(input)
  post({
    ...replyBase(baseOfMessage(message)),
    kind: 'result',
    operation: 'generate',
    data,
  })
}

function handleSearchStar(message: SearchStarMessage): void {
  if (!initialized) throw new SeedFinderError('LOAD_FAILED', undefined, {stage: 'worker.notInitialized'})
  if (activeRange || pendingSingleSearch) throw new SeedFinderError('LIMIT_EXCEEDED', '计算引擎正忙，请等待当前任务结束', {stage: 'worker.busy'})
  const input = validateSeedQueryInput(message.input)
  const rule = validateEngineRule(message.rule)
  const base = baseOfMessage(message)
  pendingSingleSearch = {input, rule, base}
  try {
    callFindStars(input, rule)
  } catch (error) {
    pendingSingleSearch = null
    throw error
  }
}

function handleStart(message: StartMessage): void {
  if (!initialized) throw new SeedFinderError('LOAD_FAILED', undefined, {stage: 'worker.notInitialized'})
  if (activeRange || pendingSingleSearch) throw new SeedFinderError('LIMIT_EXCEEDED', '计算引擎正忙，请等待当前任务结束', {stage: 'worker.busy'})
  const rangeStart = message.range.start
  const rangeEnd = message.range.endExclusive
  const batchEndExclusive = Math.min(rangeStart + message.batchSize, rangeEnd)
  const ctx: RangeContext = {
    generation: message.generation,
    taskId: message.taskId,
    fullRange: message.range,
    params: message.params,
    rule: validateEngineRule(message.rule),
    batchSize: message.batchSize,
    requestId: message.requestId,
    batchId: 1,
    batchStart: rangeStart,
    batchEndExclusive,
    expectSeed: rangeStart,
    batchHits: [],
    waiting: false,
    resolver: null,
    ended: false,
  }
  activeRange = ctx
  try {
    callFindStars({seed: rangeStart, ...message.params}, ctx.rule)
  } catch (error) {
    activeRange = null
    ctx.ended = true
    throw error
  }
}

function handleNext(message: NextMessage): void {
  const ctx = activeRange
  if (!ctx || ctx.ended) throw new SeedFinderError('INVALID_INPUT', '批量任务已结束', {stage: 'worker.next.noTask'})
  if (message.generation !== ctx.generation || message.taskId !== ctx.taskId) {
    throw new SeedFinderError('INVALID_INPUT', '批量任务标识不匹配', {stage: 'worker.next.identity'})
  }
  if (!ctx.waiting || !ctx.resolver) {
    throw new SeedFinderError('INVALID_INPUT', '当前批次尚未提交结束', {stage: 'worker.next.notWaiting'})
  }
  if (message.batchId !== ctx.batchId + 1) {
    throw new SeedFinderError('INVALID_INPUT', '批次序号不连续', {stage: 'worker.next.batchId'})
  }
  if (message.range.start !== ctx.batchEndExclusive) {
    throw new SeedFinderError('INVALID_INPUT', '下一批起始种子与游标不一致', {stage: 'worker.next.cursor'})
  }
  const expectedEnd = Math.min(message.range.start + ctx.batchSize, ctx.fullRange.endExclusive)
  if (message.range.endExclusive !== expectedEnd || message.range.endExclusive <= message.range.start) {
    throw new SeedFinderError('INVALID_INPUT', '下一批范围不合法', {stage: 'worker.next.range'})
  }
  const resolver = ctx.resolver
  ctx.resolver = null
  ctx.waiting = false
  ctx.requestId = message.requestId
  ctx.batchId = message.batchId
  ctx.batchStart = message.range.start
  ctx.batchEndExclusive = message.range.endExclusive
  ctx.expectSeed = message.range.start
  ctx.batchHits = []
  resolver(message.range.start)
}

function handleEnd(message: EndMessage): void {
  const ctx = activeRange
  if (!ctx || ctx.ended) throw new SeedFinderError('INVALID_INPUT', '批量任务已结束', {stage: 'worker.end.noTask'})
  if (message.generation !== ctx.generation || message.taskId !== ctx.taskId || message.batchId !== ctx.batchId) {
    throw new SeedFinderError('INVALID_INPUT', '结束握手标识不匹配', {stage: 'worker.end.identity'})
  }
  if (!ctx.waiting || !ctx.resolver) {
    throw new SeedFinderError('INVALID_INPUT', '当前批次尚未处于等待结束状态', {stage: 'worker.end.notWaiting'})
  }
  const resolver = ctx.resolver
  ctx.resolver = null
  ctx.waiting = false
  ctx.ended = true
  activeRange = null
  post({
    ...replyBase(baseOfMessage(message)),
    kind: 'ended',
    taskId: ctx.taskId,
    batchId: ctx.batchId,
  })
  resolver(null)
}

async function handleMessage(message: MainMessage): Promise<void> {
  switch (message.kind) {
    case 'init':
      await handleInit(message)
      break
    case 'generate':
      handleGenerate(message)
      break
    case 'searchStar':
      handleSearchStar(message)
      break
    case 'start':
      handleStart(message)
      break
    case 'next':
      handleNext(message)
      break
    case 'end':
      handleEnd(message)
      break
    default:
      throw new SeedFinderError('INVALID_INPUT', undefined, {stage: 'worker.message.kind'})
  }
}

// 安装回调必须早于初始化与首次 findStars 调用。
installFoundCallback(handleFound)

// =============== 消息与异步异常入口 ===============
scope.addEventListener('message', (event: unknown) => {
  const data = (event as {data?: unknown})?.data
  const fallbackBase = safeFallbackBase(data)
  void (async () => {
    try {
      const message = parseMainMessage(data)
      await handleMessage(message)
    } catch (error) {
      const normalized = toSeedFinderError(error, 'INVALID_INPUT', 'worker.message')
      const hasActive = Boolean(activeRange || pendingSingleSearch)
      const base = fallbackBase ?? (hasActive ? activeReplyBase() : null)
      abortActiveState()
      postError(base, normalized, normalized.stage || 'worker.message')
    }
  })()
})

function activeReplyBase(): ReplyBase | null {
  if (pendingSingleSearch) return pendingSingleSearch.base
  if (activeRange) return {generation: activeRange.generation, requestId: activeRange.requestId}
  return null
}

function reportAsyncFailure(stage: string): void {
  const base = activeReplyBase()
  if (!base) return
  const error = new SeedFinderError('ENGINE_FAILED', undefined, {stage})
  abortActiveState()
  postError(base, error, stage)
}

scope.addEventListener('error', (event: unknown) => {
  try {
    (event as {preventDefault?: () => void})?.preventDefault?.()
  } catch {
    // 忽略不可取消的错误事件
  }
  reportAsyncFailure('worker.error')
})

scope.addEventListener('unhandledrejection', (event: unknown) => {
  try {
    (event as {preventDefault?: () => void})?.preventDefault?.()
  } catch {
    // 忽略不可取消的拒绝事件
  }
  reportAsyncFailure('worker.unhandledRejection')
})

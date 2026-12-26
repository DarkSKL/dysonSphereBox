// 浏览器并发搜索：按连续完成的位置提交，限制乱序窗口，防止慢任务阻塞时积压全部结果。
import {validateSeedParams, validateSeedRange} from './rules'
import {compileSearch, scanBounds, validateSearchRule, type SearchPlan, type SearchRule} from './search-plan'
import type {SeedParams, SearchHit} from './types'

// 并发路数上限固定为 32，不随设备逻辑线程数收缩；实际使用数量由用户选择。
export const maxConcurrency = 32

interface PoolJob {
  rule: SearchRule
  params: SeedParams
  mode: 'star' | 'galaxy'
  start: number
  end: number
  seeds?: readonly number[]
}

function runPool(job: PoolJob, from: number, concurrency: number,
  commit: (next: number, hits: SearchHit[]) => void, fail: (error: Error) => void): () => void {
  const {rule, params, mode, start, end} = job
  if (!Number.isInteger(from) || from < start || from > end
    || !Number.isInteger(concurrency) || concurrency < 1 || concurrency > maxConcurrency) throw Error('进度或并发数无效')
  const workers: Worker[] = []
  const waiting: Worker[] = []
  const pending = new Map<number, SearchHit>()
  let next = from
  let cursor = from
  let stopped = false
  let lastProgress = Date.now()
  const watchdog = setInterval(() => {
    if (Date.now() - lastProgress > 30000) abort('搜索引擎响应超时，可从已保存进度续搜')
  }, 5000)
  function stop(): void {
    stopped = true
    clearInterval(watchdog)
    workers.forEach(worker => worker.terminate())
  }
  function abort(reason: string): void {
    if (stopped) return
    stop()
    fail(Error(reason))
  }
  function assign(worker: Worker, initial = false): void {
    const position = cursor++
    const seed = job.seeds?.[position] ?? position
    worker.onmessage = ({data}) => {
      if (stopped) return
      if (data.error || data.seed !== seed || !Array.isArray(data.indexes)) return abort(data.error || '种子回包异常')
      pending.set(position, data)
      const hits: SearchHit[] = []
      while (pending.has(next)) {
        const hit = pending.get(next)!
        pending.delete(next++)
        // 星系统计返回的 [0] 仅代表通过，不能作为出生恒星命中展示。
        if (hit.indexes.length) hits.push(mode === 'star' ? hit : {seed: hit.seed, indexes: []})
      }
      if (position < next) {
        lastProgress = Date.now()
        commit(next, hits)
      }
      if (stopped) return
      if (next > end) return stop()
      waiting.push(worker)
      while (waiting.length && cursor <= end && cursor - next < 256) assign(waiting.pop()!)
    }
    worker.postMessage(initial ? {rule, params, mode, seed} : seed)
  }
  try {
    while (workers.length < concurrency && cursor <= end) {
      const worker = new Worker(new URL('./search.worker.ts', import.meta.url), {type: 'module'})
      workers.push(worker)
      worker.onerror = e => abort(e.message || '搜索引擎加载失败')
      worker.onmessageerror = () => abort('无法解析搜索结果')
      assign(worker, true)
    }
  } catch (error) {
    stop()
    throw error
  }
  return stop
}

export function startPool(plan: SearchPlan, from: number, concurrency: number,
  commit: (next: number, hits: SearchHit[]) => void, fail: (error: Error) => void): () => void {
  validateSeedParams(plan.params)
  validateSeedRange({start: plan.start, end: plan.end})
  const rule = compileSearch(plan)
  return runPool({rule, params: plan.params, mode: plan.mode, ...scanBounds(plan), seeds: plan.seeds}, from, concurrency, commit, fail)
}

/** MCP 直接规则入口：复用与页面相同的 Worker 池、优先级裁剪与取消能力。 */
export function startRulePool(rule: SearchRule, params: SeedParams, mode: 'star' | 'galaxy',
  start: number, end: number, from: number, concurrency: number,
  commit: (next: number, hits: SearchHit[]) => void, fail: (error: Error) => void): () => void {
  validateSeedParams(params)
  validateSeedRange({start, end})
  const checked = validateSearchRule(rule)
  return runPool({rule: checked, params, mode, start, end}, from, concurrency, commit, fail)
}

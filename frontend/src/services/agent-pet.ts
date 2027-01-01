import {shallowRef} from 'vue'
import {
  agentBridgeAvailable, getAgentBlueprintTask, getAgentSeedTask,
  listAgentSessions, listAgentBlueprintTasks, listAgentSeedTasks,
  onAgentSessionDelta, onAgentSessionUpdated, onAgentTaskUpdated, onAgentSeedTaskUpdated,
} from './agent'
import type {AGENT_FEEDBACK_STATES} from '../pet/renderer/catalog'

// =============== 全局任务反馈 ===============
// 说明：同一会话可以派生多个后台任务。按来源和标识独立跟踪，最后一个任务结束后再显示结果。
type Feedback = typeof AGENT_FEEDBACK_STATES[number]
export const agentExpression = shallowRef<Feedback | null>(null)
const running = new Map<string, Feedback>()
let resultTimer: number | undefined
let outcome: Feedback | null = null

function update(key: string, state: Feedback | null): void {
  if (state === 'loading' || state === 'retry') {
    if (!running.size) outcome = null
    running.set(key, state)
  } else {
    running.delete(key)
    if (state && (!outcome || outcome === 'success' || state === 'failure' || state === 'offline')) outcome = state
  }
  window.clearTimeout(resultTimer)
  agentExpression.value = running.size ? ([...running.values()].includes('retry') ? 'retry' : 'loading') : outcome
  if (!running.size && outcome) {
    outcome = null
    resultTimer = window.setTimeout(() => { agentExpression.value = null }, 3000)
  }
}

// 只有明确的连接错误才显示断网，模型或工具报错保留失败语义。
function failure(reason: unknown): Feedback {
  return /网络不可用|断网|network is unreachable|no such host|network error|failed to fetch|connection refused|offline/i.test(String(reason)) ? 'offline' : 'failure'
}

/** 发送阶段可能在创建会话前失败，此时没有会话事件可供回读。 */
export function petSending(): void { update('send', 'loading') }
export function petSent(): void { if (running.has('send')) update('send', null) }
export function petSendFailed(reason: unknown): void { update('send', failure(reason)) }

// =============== 事件快照 ===============
// 说明：会话只看增量里的忙闲与终态。独立任务仍按标识合并回读，启动时不回放历史结果。
export function installAgentPet(): () => void {
  let disposed = false
  const cleanups: Array<() => void> = []
  const pending = new Map<string, () => Promise<Feedback | null>>()
  let restoring = true
  const seen = new Set<string>()
  let timer: number | undefined
  let reading = false

  function schedule(): void {
    if (disposed || reading || timer !== undefined || !pending.size) return
    timer = window.setTimeout(async () => {
      timer = undefined
      reading = true
      const batch = [...pending]
      pending.clear()
      await Promise.all(batch.map(async ([key, read]) => {
        try {
          const state = await read()
          if (!disposed && (state || running.has(key))) update(key, state)
        } catch {
          // 任务被清理或会话被删除时释放占位，不能让小球一直加载。
          if (!disposed && running.has(key)) update(key, 'warning')
        }
      }))
      reading = false
      schedule()
    }, 100)
  }

  function enqueue(key: string, read: () => Promise<Feedback | null>): void {
    if (restoring) seen.add(key)
    pending.set(key, read)
    schedule()
  }

  function taskState(task: {status: string; error?: string}): Feedback | null {
    switch (task.status) {
      case 'queued': case 'running': case 'saving': return 'loading'
      case 'failed': return failure(task.error)
      case 'canceled': return 'warning'
      case 'succeeded': return 'success'
      default: return null
    }
  }

  // 保留本轮终态类型，不保存消息正文或反复读取聊天历史。
  const outcomes = new Map<string, Feedback>()
  function session(id: string, status: string, busy: boolean): void {
    const key = 'session:' + id
    if (restoring) seen.add(key)
    if (busy) {
      const next = status === 'auto_resuming' ? 'retry' : 'loading'
      if (running.get(key) !== next) update(key, next)
      return
    }
    const result = outcomes.get(id)
    if (result || running.has(key)) update(key, result ?? (status === 'error' ? 'failure' : null))
    outcomes.delete(id)
  }

  function resumeTasks(kind: string, tasks: Array<{taskId: string; status: string}>): void {
    for (const task of tasks ?? []) {
      const key = kind + task.taskId
      if (!disposed && !seen.has(key) && taskState(task) === 'loading') update(key, 'loading')
    }
  }

  function connect(): void {
    if (disposed) return
    if (!agentBridgeAvailable()) {
      timer = window.setTimeout(() => { timer = undefined; connect() }, 1500)
      return
    }
    cleanups.push(
      onAgentSessionDelta(delta => {
        const last = delta.message
        if (last?.role === 'assistant' && last.kind === 'final') {
          const result = last.status === 'error' || last.isError ? failure(last.content)
            : last.status === 'canceled' ? 'warning' : 'success'
          outcomes.set(delta.sessionId, result)
        }
        if (!delta.messageId || last) session(delta.sessionId, delta.sessionStatus, delta.running)
      }),
      onAgentSessionUpdated(({sessionId, deleted}) => {
        if (!deleted) return
        outcomes.delete(sessionId)
        session(sessionId, 'idle', false)
      }),
      onAgentTaskUpdated(({taskId}) => {
        if (taskId) enqueue('blueprint:' + taskId, async () => taskState(await getAgentBlueprintTask(taskId)))
      }),
      onAgentSeedTaskUpdated(({taskId}) => {
        if (taskId) enqueue('seed:' + taskId, async () => taskState(await getAgentSeedTask(taskId)))
      }),
    )
    void Promise.allSettled([
      listAgentSessions().then(items => {
        for (const item of items ?? []) if (!disposed && item.running && !seen.has('session:' + item.id)) session(item.id, item.status, true)
      }),
      listAgentBlueprintTasks().then(items => resumeTasks('blueprint:', items)),
      listAgentSeedTasks().then(items => resumeTasks('seed:', items)),
    ]).finally(() => { restoring = false; seen.clear() })
  }
  connect()
  return () => {
    disposed = true
    cleanups.forEach(stop => stop())
    window.clearTimeout(timer)
    window.clearTimeout(resultTimer)
    running.clear()
    outcome = agentExpression.value = null
  }
}

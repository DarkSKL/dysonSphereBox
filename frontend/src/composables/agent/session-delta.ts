import type {AgentChatMessage, AgentSession, AgentSessionDelta, AgentSessionUpdatedPayload} from '../../services/agent'

// =============== 会话增量归并 ===============
// 说明：本地保留与 Go 相同的消息窗口，文本只追加后缀，终态按稳定 ID 替换预览。
// 边界：旧代次和重复帧直接忽略，返回 null 表示需要一次快照回补。
const historyLimit = 200

function acceptsSnapshot(local: AgentSession | null, incoming: AgentSession): boolean {
  return !local || local.id !== incoming.id || incoming.generation > local.generation
    || (incoming.generation === local.generation && incoming.revision >= local.revision)
}

export function mergeSessionDelta(local: AgentSession, delta: AgentSessionDelta): AgentSession | null {
  if (delta.sessionId !== local.id || delta.generation < local.generation) return local
  if (delta.generation !== local.generation) return null
  if (delta.revision <= local.revision) return local
  if (delta.fromRevision !== local.revision) return null
  let messages = local.messages
  if (delta.messageId) {
    const index = messages.findIndex(item => item.id === delta.messageId)
    let next: AgentChatMessage
    if (delta.message) {
      if (delta.message.id !== delta.messageId) return null
      next = delta.message
    } else {
      const previous = messages[index]
      if (!delta.role || (previous && previous.status !== 'running')) return null
      next = {
        ...previous, id: delta.messageId, role: delta.role, groupId: delta.groupId, kind: delta.kind, status: delta.status,
        createdAt: previous?.createdAt ?? delta.createdAt ?? delta.updatedAt,
        content: (previous?.content ?? '') + (delta.contentDelta ?? ''),
        reasoningContent: (previous?.reasoningContent ?? '') + (delta.reasoningDelta ?? ''),
      }
    }
    messages = messages.slice()
    if (index < 0) messages.push(next)
    else messages[index] = next
  }
  // 先替换预览或补齐终态，再按宿主实际删除的 ID 归并。宠物视图可能只持有其中一部分。
  if (delta.removedMessageIds !== undefined) {
    if (delta.removedMessageIds.length) {
      const removed = new Set(delta.removedMessageIds)
      messages = messages.filter(message => !removed.has(message.id))
    }
  } else if (delta.message && messages.length > historyLimit) {
    // 旧版只在离散消息和终态回退到按条数截取。流式预览可临时占用第 201 行。
    messages = messages.slice(-historyLimit)
  }
  return {
    ...local, messages, title: delta.title ?? local.title, revision: delta.revision,
    running: delta.running, status: delta.sessionStatus, updatedAt: delta.updatedAt,
  }
}

// =============== 单个前台会话的接收窗口 ===============
// 说明：同一窗口只允许一次快照在途。切换或销毁后，旧请求、旧帧和待执行的渲染回调全部失效。
interface FeedOptions {
  read: (id: string) => Promise<AgentSession>
  render: (session: AgentSession) => void
  failed: (reason: unknown) => void
  schedule: (callback: () => void) => number
  cancel: (handle: number) => void
}

export function createSessionFeed(options: FeedOptions) {
  let id = ''
  let epoch = 0
  let value: AgentSession | null = null
  let request: Promise<void> | undefined
  let frame: number | undefined
  let arrivals = 0
  let pending: AgentSessionDelta[] = []
  let expected: AgentSessionUpdatedPayload | undefined

  function stopFrame(): void {
    if (frame !== undefined) options.cancel(frame)
    frame = undefined
  }

  function reset(): void {
    stopFrame()
    epoch++
    id = ''
    value = null
    pending = []
    request = undefined
    expected = undefined
  }

  function flush(repair = true): void {
    stopFrame()
    let next = value
    let consumed = 0
    // 同一渲染帧内可能同时到达终态与先前的流式片段。
    pending.sort((a, b) => a.generation - b.generation || a.revision - b.revision)
    for (const delta of pending) {
      const merged = next && mergeSessionDelta(next, delta)
      if (!merged) break
      next = merged
      consumed++
    }
    pending.splice(0, consumed)
    if (next && next !== value) {
      value = next
      options.render(next)
    }
    if (expected && value && (expected.generation < value.generation
      || (expected.generation === value.generation && expected.revision <= value.revision))) expected = undefined
    if (repair && (pending.length || expected)) void refresh()
  }

  function refresh(): Promise<void> {
    if (!id) return Promise.resolve()
    if (request) return request
    const token = epoch
    const watermark = arrivals
    const target = id
    request = options.read(target).then(snapshot => {
      if (token !== epoch || snapshot.id !== target) return
      if (acceptsSnapshot(value, snapshot)) {
        value = snapshot
        options.render(snapshot)
      }
      // 快照请求在途时收到的新帧也必须合并，过期快照不能触发无限重读。
      flush(false)
      // 发起回补后若又丢了一段（例如首屏请求期间丢了终态），只对新的缺口安排一次复查。
      if (watermark !== arrivals && (pending.length || expected)) schedule()
    }).catch(reason => {
      if (token === epoch) options.failed(reason)
    }).finally(() => {
      if (token === epoch) request = undefined
    })
    return request
  }

  function select(sessionId: string, initial?: AgentSession): Promise<void> {
    if (sessionId !== id) reset()
    id = sessionId
    if (!initial) return refresh()
    if (initial.id === id && acceptsSnapshot(value, initial)) {
      value = initial
      options.render(initial)
      flush()
    }
    return Promise.resolve()
  }

  function schedule(): void {
    if (frame === undefined) frame = options.schedule(() => flush())
  }

  function push(delta: AgentSessionDelta): void {
    if (!id || delta.sessionId !== id) return
    // 隐藏窗口的动画帧可能暂停，限制积压并依靠版本断档恢复。
    if (pending.length >= 128) pending = []
    arrivals++
    pending.push(delta)
    if (delta.message || !delta.running) flush()
    else schedule()
  }

  function check(notice: AgentSessionUpdatedPayload): void {
    if (notice.sessionId !== id || notice.deleted) return
    arrivals++
    if (!expected || notice.generation > expected.generation
      || (notice.generation === expected.generation && notice.revision > expected.revision)) expected = notice
    schedule()
  }

  return {select, push, check, refresh, reset}
}

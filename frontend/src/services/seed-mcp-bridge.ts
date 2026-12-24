// 文件职责：安装应用级地图种子 MCP 桥接监听，接收 Go 异步任务请求并驱动独立临时 SeedEngine 执行，回传进度、结果与错误。
// 使用：main.ts 启动时调用 installSeedMcpBridge；边界：不依赖地图种子页面是否打开，不访问页面 repository/查询缓存。

import {SeedMcpCanceledError, executeSeedQueryTask, executeSeedSearchTask, type SeedQueryTaskPayload, type SeedSearchTaskPayload, type SeedTaskProgressPayload} from '../pages/services/dysonSphere/seed-mcp-tools'

const REQUEST_EVENT = 'seed:mcpRequest'
const CANCEL_EVENT = 'seed:mcpCancel'
const PROTOCOL_VERSION = 1
const PROGRESS_THROTTLE_MS = 1000

interface SeedBridgeWindow extends Window {
  runtime?: {
    EventsOn?: (eventName: string, callback: (...args: unknown[]) => void) => () => void
  }
  go?: {
    system?: {
      SeedService?: {
        ReportSeedBridgeProgress?: (requestId: string, progressJSON: string) => Promise<void> | void
        CompleteSeedBridgeRequest?: (requestId: string, resultJSON: string) => Promise<void> | void
        FailSeedBridgeRequest?: (requestId: string, message: string) => Promise<void> | void
      }
    }
  }
}

interface SeedBridgeRequest {
  protocolVersion?: unknown
  requestId?: unknown
  operation?: unknown
  payload?: unknown
}

interface SeedBridgeCancel {
  requestId?: unknown
}

interface ActiveSeedBridgeRequest {
  cancel: () => void
}

function bridgeWindow(): SeedBridgeWindow | null {
  if (typeof window === 'undefined') return null
  return window as SeedBridgeWindow
}

function seedService() {
  return bridgeWindow()?.go?.system?.SeedService
}

function parsePayload<T>(raw: unknown): T {
  if (typeof raw === 'string') return JSON.parse(raw) as T
  if (raw && typeof raw === 'object') return raw as T
  throw new Error('桥接事件载荷无效')
}

function readRequestId(raw: unknown): string {
  if (raw && typeof raw === 'object' && 'requestId' in raw) {
    const value = (raw as SeedBridgeCancel).requestId
    if (typeof value === 'string') return value.trim()
  }
  return ''
}

function errorMessage(error: unknown): string {
  if (error instanceof Error && error.message.trim()) return error.message.trim()
  if (typeof error === 'string' && error.trim()) return error.trim()
  return '种子计算失败'
}

/** 安装 Go↔前端种子桥接监听，返回释放函数；热更新或测试中可重复安全调用。 */
export function installSeedMcpBridge(): () => void {
  const win = bridgeWindow()
  if (!win || typeof win.runtime?.EventsOn !== 'function') return () => undefined
  const active = new Map<string, ActiveSeedBridgeRequest>()

  const reportProgress = (requestId: string, progress: SeedTaskProgressPayload): void => {
    const service = seedService()
    if (!service || typeof service.ReportSeedBridgeProgress !== 'function') return
    try {
      const result = service.ReportSeedBridgeProgress(requestId, JSON.stringify(progress))
      if (result && typeof (result as Promise<void>).catch === 'function') (result as Promise<void>).catch(() => undefined)
    } catch {
      // 进度回传失败不影响主任务完成。
    }
  }

  const completeRequest = (requestId: string, result: Record<string, unknown>): void => {
    const service = seedService()
    if (!service || typeof service.CompleteSeedBridgeRequest !== 'function') return
    try {
      const response = service.CompleteSeedBridgeRequest(requestId, JSON.stringify(result))
      if (response && typeof (response as Promise<void>).catch === 'function') (response as Promise<void>).catch(() => undefined)
    } catch {
      // 请求可能已因取消或超时失效。
    }
  }

  const failRequest = (requestId: string, message: string): void => {
    const service = seedService()
    if (!service || typeof service.FailSeedBridgeRequest !== 'function') return
    try {
      const response = service.FailSeedBridgeRequest(requestId, message)
      if (response && typeof (response as Promise<void>).catch === 'function') (response as Promise<void>).catch(() => undefined)
    } catch {
      // 请求可能已因取消或超时失效。
    }
  }

  const handleRequest = async (raw: unknown): Promise<void> => {
    const envelope = (raw && typeof raw === 'object' ? raw : {}) as SeedBridgeRequest
    const requestId = typeof envelope.requestId === 'string' ? envelope.requestId.trim() : ''
    if (!requestId) return
    if (envelope.protocolVersion !== PROTOCOL_VERSION) {
      failRequest(requestId, '种子计算桥接协议版本不匹配，请重新安装完整版本')
      return
    }
    const operation = typeof envelope.operation === 'string' ? envelope.operation : ''
    if (operation !== 'seedSearch' && operation !== 'seedQuery') {
      failRequest(requestId, '不支持的种子计算操作')
      return
    }
    let payload: SeedSearchTaskPayload | SeedQueryTaskPayload
    try {
      payload = parsePayload<SeedSearchTaskPayload | SeedQueryTaskPayload>(envelope.payload)
    } catch {
      failRequest(requestId, '种子计算请求载荷不是合法 JSON')
      return
    }
    if (active.has(requestId)) {
      failRequest(requestId, '相同请求号正在执行')
      return
    }
    let lastProgressAt = 0
    let canceled = false
    const entry: ActiveSeedBridgeRequest = {
      cancel: () => {
        canceled = true
        active.delete(requestId)
      },
    }
    active.set(requestId, entry)
    const callbacks = {
      onProgress: (progress: SeedTaskProgressPayload) => {
        const now = Date.now()
        if (now - lastProgressAt < PROGRESS_THROTTLE_MS) return
        lastProgressAt = now
        reportProgress(requestId, progress)
      },
      registerCancel: (cancel: () => void) => {
        const previous = entry.cancel
        entry.cancel = () => {
          if (canceled) return
          canceled = true
          active.delete(requestId)
          previous()
          try {
            cancel()
          } catch {
            // 取消过程中重复释放忽略。
          }
        }
      },
    }
    try {
      const result = operation === 'seedSearch'
        ? await executeSeedSearchTask(payload as SeedSearchTaskPayload, callbacks)
        : await executeSeedQueryTask(payload as SeedQueryTaskPayload, callbacks)
      if (canceled) return
      active.delete(requestId)
      completeRequest(requestId, result)
    } catch (error) {
      if (canceled || error instanceof SeedMcpCanceledError) return
      active.delete(requestId)
      failRequest(requestId, errorMessage(error))
    }
  }

  const handleCancel = (raw: unknown): void => {
    const requestId = readRequestId(raw)
    if (!requestId) return
    const entry = active.get(requestId)
    if (!entry) return
    active.delete(requestId)
    try {
      entry.cancel()
    } catch {
      // 取消失败时仍视为任务已结束。
    }
  }

  const disposeRequest = win.runtime.EventsOn(REQUEST_EVENT, (payload?: unknown) => {
    void handleRequest(payload)
  })
  const disposeCancel = win.runtime.EventsOn(CANCEL_EVENT, (payload?: unknown) => {
    handleCancel(payload)
  })

  return () => {
    try {
      disposeRequest()
    } catch {
      // 页面卸载时运行时可已不可用。
    }
    try {
      disposeCancel()
    } catch {
      // 忽略重复释放。
    }
    for (const entry of active.values()) {
      try {
        entry.cancel()
      } catch {
        // 忽略释放异常。
      }
    }
    active.clear()
  }
}

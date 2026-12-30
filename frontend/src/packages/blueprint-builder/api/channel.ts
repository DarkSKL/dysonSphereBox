import type {BuilderAPI, BuilderCommand, BuilderEvent} from './contract'

// =============== 嵌入通信 ===============
// 仅首个握手使用窗口消息。只接受父窗口和精确来源，其后所有参数、结果和订阅都走专属 MessagePort。
const protocol = 'dsbox.builder/1'
function permitted(origin: string) {
  if (!/^https?:\/\//.test(origin)) return false
  return origin === location.origin || origin === import.meta.env.VITE_BLUEPRINT_HOST_ORIGIN
}
function describe(error: unknown) {
  return {
    code: error instanceof Error && 'code' in error && typeof error.code === 'string' ? error.code : 'INVALID',
    message: error instanceof Error ? error.message : '蓝图操作失败',
  }
}
function bind(port: MessagePort, api: BuilderAPI) {
  let open = true
  const subscriptions = new Map<BuilderEvent, () => void>()
  function send(data: unknown) {
    if (open) port.postMessage(data)
  }
  function dispose() {
    if (!open) return
    send({type: 'closed'})
    open = false
    for (const off of subscriptions.values()) off()
    subscriptions.clear()
    port.close()
  }
  port.onmessageerror = dispose
  port.onmessage = async ({data}) => {
    if (!open || !data || typeof data !== 'object') return
    const {type, id} = data
    if (type === 'close') return dispose()
    if (type === 'on' || type === 'off') {
      const event = data.event as BuilderEvent
      if (!api.events.includes(event)) return
      if (type === 'on' && !subscriptions.has(event)) {
        subscriptions.set(
          event,
          api.on(event, (value) => send({type: 'event', event, value})),
        )
      } else if (type === 'off') {
        subscriptions.get(event)?.()
        subscriptions.delete(event)
      }
      return
    }
    if (type !== 'call' || !Number.isSafeInteger(id) || id < 1) return
    try {
      const value = await api.call(data.command as BuilderCommand, data.params, data.options)
      send({type: 'result', id, value})
    } catch (error) {
      send({type: 'result', id, error: describe(error)})
    }
  }
  send({type: 'accepted'})
  void api.ready.then(
    () => send({type: 'ready', version: api.version, commands: api.commands, events: api.events}),
    (error) => send({type: 'ready', error: describe(error)}),
  )
  return dispose
}
export function serveParent(api: BuilderAPI) {
  let disconnect: (() => void) | undefined
  function accept(e: MessageEvent) {
    if (e.source !== parent || !permitted(e.origin) || e.data?.protocol !== protocol || e.ports.length !== 1) return
    disconnect?.()
    disconnect = bind(e.ports[0], api)
  }
  window.addEventListener('message', accept)
  window.addEventListener('pagehide', () => disconnect?.())
}

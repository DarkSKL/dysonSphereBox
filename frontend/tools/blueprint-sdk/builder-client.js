// =============== 蓝图建造宿主客户端 v1 ===============
// 无依赖。父页只向 iframe.src 的精确来源发送握手，不向窗口广播命令、蓝图或实时读数。
const protocol = 'dsbox.builder/1'
const fault = (code, message) => Object.assign(new Error(message), {code})

export async function connectBuilder(frame, {timeout = 30000, callTimeout = 120000} = {}) {
  if (!frame?.contentWindow) throw fault('INVALID', '请先挂载编辑器 iframe')
  const url = new URL(frame.src, document.baseURI)
  if (!['http:', 'https:'].includes(url.protocol) || url.searchParams.get('embed') !== '1')
    throw fault('INVALID', '请用 HTTP 或 HTTPS 加载编辑器并指定 embed=1')
  if (![timeout, callTimeout].every((n) => Number.isFinite(n) && n > 0 && n <= 2147483647))
    throw fault('INVALID', '超时时间无效')
  const target = frame.contentWindow
  const pending = new Map()
  const listeners = new Map()
  let port,
    nextId = 0,
    timer,
    retry,
    connected = false,
    closed = false
  let accept, fail
  const handshake = new Promise((resolve, reject) => {
    accept = resolve
    fail = reject
  })
  function close(error = fault('CLOSED', '编辑器连接已断开')) {
    if (closed) return
    closed = true
    clearTimeout(timer)
    clearTimeout(retry)
    if (port) {
      port.postMessage({type: 'close'})
      port.close()
    }
    for (const req of pending.values()) {
      clearTimeout(req.timer)
      req.reject(error)
    }
    pending.clear()
    listeners.clear()
    fail(error)
  }
  function receive({data}) {
    if (closed || !data) return
    if (data.type === 'closed') return close()
    if (data.type === 'accepted') {
      clearTimeout(retry)
      return
    }
    if (data.type === 'ready') {
      if (data.error) return close(fault(data.error.code, data.error.message))
      if (data.version !== 1) return close(fault('INIT', '不兼容的编辑器版本'))
      connected = true
      clearTimeout(retry)
      clearTimeout(timer)
      return accept(data)
    }
    if (data.type === 'result') {
      const request = pending.get(data.id)
      if (!request) return
      pending.delete(data.id)
      clearTimeout(request.timer)
      if (data.error) request.reject(fault(data.error.code, data.error.message))
      else request.resolve(data.value)
    } else if (data.type === 'event') {
      const group = listeners.get(data.event)
      if (group)
        for (const listener of [...group]) {
          try {
            listener(structuredClone(data.value))
          } catch (error) {
            console.warn('蓝图事件处理失败', error)
          }
        }
    }
  }
  // 单文件启动需要在 Worker 中解包。支持先连接再加载完成，也支持已加载页面重新连接。
  function hello() {
    if (closed || connected) return
    if (target !== frame.contentWindow) return close()
    port?.close()
    const {port1, port2} = new MessageChannel()
    port = port1
    port.onmessage = receive
    port.onmessageerror = () => close(fault('INVALID', '无法读取编辑器响应'))
    target.postMessage({protocol}, url.origin, [port2])
    retry = setTimeout(hello, 250)
  }
  timer = setTimeout(() => close(fault('TIMEOUT', '编辑器未响应，请检查页面地址和允许的宿主来源')), timeout)
  hello()
  const {commands, events} = await handshake
  function on(event, fn) {
    if (closed) throw fault('CLOSED', '编辑器连接已断开')
    if (!events.includes(event) || typeof fn !== 'function') throw fault('UNKNOWN', '订阅事件或回调无效')
    const group = listeners.get(event) ?? new Set()
    if (!group.size) port.postMessage({type: 'on', event})
    group.add(fn)
    listeners.set(event, group)
    return () => {
      if (closed || !group.delete(fn)) return
      if (!group.size) {
        listeners.delete(event)
        port.postMessage({type: 'off', event})
      }
    }
  }
  function call(command, params, options) {
    return new Promise((resolve, reject) => {
      if (closed) return reject(fault('CLOSED', '编辑器连接已断开'))
      if (!commands.includes(command)) return reject(fault('UNKNOWN', '未知蓝图命令'))
      const id = ++nextId
      try {
        port.postMessage({type: 'call', id, command, params, options})
      } catch {
        return reject(fault('INVALID', '参数无法传输'))
      }
      const timer = setTimeout(() => {
        pending.delete(id)
        reject(fault('TIMEOUT', '命令响应超时，请核对工程状态后再操作'))
      }, callTimeout)
      pending.set(id, {resolve, reject, timer})
    })
  }
  return Object.freeze({
    version: 1,
    commands: Object.freeze(commands),
    events: Object.freeze(events),
    ready: Promise.resolve(),
    call,
    on,
    close: () => close(),
  })
}

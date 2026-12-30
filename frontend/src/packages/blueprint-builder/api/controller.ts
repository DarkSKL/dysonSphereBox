import {onBeforeUnmount, watch} from 'vue'
import type {Change} from '../types'
import {fields, integer} from '../input'
import {createHandlers} from './commands'
import {checkRevision, dimensions, failure, panel, project, syncInfo, toolInfo, type Workspace} from './context'
import type {
  BuilderAPI,
  BuilderArgs,
  BuilderCommand,
  BuilderCommands,
  BuilderEvent,
  BuilderEvents,
  CallOptions,
} from './contract'

// =============== 按实例隔离的宿主接口 ===============
const events: readonly BuilderEvent[] = Object.freeze([
  'change',
  'selection',
  'camera',
  'panel',
  'settings',
  'tool',
  'resize',
  'sync',
  'telemetry',
] as const)
const empty = new Set<BuilderCommand>([
  'editor.state',
  'project.export',
  'project.file',
  'project.save',
  'history.undo',
  'history.redo',
  'catalog.buildings',
  'catalog.items',
  'selection.get',
  'tool.get',
  'view.get',
  'view.capture',
  'stats.production',
  'settings.get',
  'sync.status',
  'sync.flush',
])
const byId = new Set<BuilderCommand>(['entity.get', 'entity.ports', 'station.get'])

export function useBuilderApi(state: Workspace): BuilderAPI {
  let disposed = false
  const handlers = createHandlers(state, () => !disposed)
  const commands = Object.freeze(Object.keys(handlers) as BuilderCommand[])
  const {ui, file, hud, readingChange} = state
  let resolveReady!: () => void, rejectReady!: (error: Error) => void
  const ready = new Promise<void>((resolve, reject) => {
    resolveReady = resolve
    rejectReady = reject
  })
  // 普通用户不一定消费 SDK。初始化错误仍由工作区自身展示。
  void ready.catch(() => undefined)
  watch(
    () => [ui.ready, ui.error],
    () => {
      if (ui.error) rejectReady(failure('INIT', ui.error))
      else if (ui.ready) resolveReady()
    },
    {immediate: true},
  )

  // 事件数据逐个复制。一个宿主回调的修改或异常不能影响其他订阅和编辑器本身。
  const listeners = new Map<BuilderEvent, Set<(value: never) => void>>()
  function on<K extends BuilderEvent>(event: K, listener: (data: BuilderEvents[K]) => void) {
    if (disposed) throw failure('DISPOSED', '建造工作区已关闭')
    if (!events.includes(event) || typeof listener !== 'function') throw failure('UNKNOWN', '订阅事件或回调无效')
    const group = listeners.get(event) ?? new Set<(value: never) => void>()
    listeners.set(event, group)
    group.add(listener)
    return () => {
      group.delete(listener)
    }
  }
  function emit<K extends BuilderEvent>(name: K, make: () => BuilderEvents[K]) {
    const group = listeners.get(name)
    if (disposed || !ui.ready || !group?.size) return
    const value = make()
    for (const listener of [...group]) {
      try {
        listener(structuredClone(value) as never)
      } catch (error) {
        console.warn('蓝图宿主订阅回调出错', error)
      }
    }
  }
  // 小事务只通知建筑编号和前后物品类型。大型粘贴、换图由宿主按分页重新查询。
  function affected(change?: Change) {
    if (!change || change.touched.size > 256 || change.before.length > 256 || change.after.length > 256) return null
    const ids = new Set(change.touched)
    const old = new Map<number, number>()
    for (const n of change.before) {
      old.set(n.id, n.item)
      ids.add(n.id)
    }
    for (const n of change.after) {
      ids.add(n.id)
      if (!old.has(n.id)) old.set(n.id, 0)
    }
    if (ids.size > 256) return null
    return [...ids].map((id) => {
      const to = state.work.value.nodes.get(id)?.item ?? 0
      return {id, from: old.get(id) ?? to, to}
    })
  }
  function changed(change?: Change) {
    emit('change', () => ({
      ...project(state),
      label: change?.label ?? '打开工程',
      undo: !!change?.undo,
      displayOnly: !!change?.displayOnly,
      affected: affected(change),
    }))
  }
  state.editEvents.add(changed)
  watch(
    () => hud.selected,
    () => emit('selection', () => [...hud.selected]),
  )
  watch(
    () => hud.camera,
    () => emit('camera', () => ({...hud.camera})),
  )
  watch(
    () => panel(state),
    (value) => emit('panel', () => value),
  )
  watch(
    () => dimensions(state),
    (value) => emit('resize', () => value),
  )
  watch(
    () => toolInfo(state),
    (value, previous) => {
      // 旋转镜头时会重算箭头角度，宿主只需要真正发生变化的端点、方向与过滤条件。
      if (!listeners.get('tool')?.size) return
      if (value.sorter && previous.sorter && JSON.stringify(value) === JSON.stringify(previous)) return
      emit('tool', () => value)
    },
  )
  watch(state.options, () => emit('settings', () => ({...state.options})))
  watch(
    () => syncInfo(state),
    (value) => emit('sync', () => value),
  )
  watch(
    readingChange,
    (change) => {
      if (change) emit('telemetry', () => change)
    },
    {flush: 'sync'},
  )
  onBeforeUnmount(() => {
    disposed = true
    state.editEvents.delete(changed)
    listeners.clear()
    rejectReady(failure('DISPOSED', '建造工作区已关闭'))
  })

  // 入队时取参数副本，真正执行前核对版本。一次失败不截断下一条命令。
  let tail = Promise.resolve()
  async function call<K extends BuilderCommand>(command: K, ...args: BuilderArgs<K>): Promise<BuilderCommands[K][1]> {
    if (typeof command !== 'string' || !Object.hasOwn(handlers, command)) throw failure('UNKNOWN', '未知蓝图命令')
    let params: unknown
    let options: CallOptions
    try {
      const [input = {}, checks = {}] = args
      params = structuredClone(input)
      options = structuredClone(checks)
      fields(options, 'ifRevision')
      if (options.ifRevision !== undefined) integer(options.ifRevision, 0, Number.MAX_SAFE_INTEGER)
      if (empty.has(command)) fields(params, '')
      else if (byId.has(command)) fields(params, 'id')
      else if (command === 'catalog.recipes') fields(params, 'item')
      else if (
        !params ||
        typeof params !== 'object' ||
        ![Object.prototype, null].includes(Object.getPrototypeOf(params))
      )
        throw Error('请传入参数对象')
    } catch (error) {
      throw failure('INVALID', error instanceof Error ? error.message : '参数无效')
    }
    const execute = async () => {
      await ready
      if (disposed) throw failure('DISPOSED', '建造工作区已关闭')
      if (!ui.active) throw failure('INACTIVE', '建造工作区未激活')
      if (file.busy.value || file.boxSaving.value || file.sync.phase.value === 'choosing')
        throw failure('BUSY', '正在读写工程')
      if (options.ifRevision !== undefined) checkRevision(state, options.ifRevision)
      const handler = handlers[command] as (value: unknown) => BuilderCommands[K][1] | Promise<BuilderCommands[K][1]>
      try {
        const result = await handler(params)
        if (disposed) throw failure('DISPOSED', '建造工作区已关闭')
        return structuredClone(result)
      } catch (error) {
        if (error instanceof Error && 'code' in error && typeof error.code === 'string') throw error
        throw failure('INVALID', error instanceof Error ? error.message : '无法执行蓝图命令')
      }
    }
    const result = tail.then(execute)
    tail = result.then(
      () => undefined,
      () => undefined,
    )
    return result
  }
  return Object.freeze({version: 1 as const, commands, events, ready, call, on})
}

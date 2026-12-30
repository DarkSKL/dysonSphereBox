import {isArm, isBelt} from '../catalog'
import {endpoint, exitPoint, sockets} from '../connections'
import {bool, fields, integer, numberIn, oneOf} from '../input'
import {defaultTool} from '../interaction'
import {join, placement, upgrade, type Proposal} from '../placement'
import {mod, point, snap} from '../planet'
import {guidedRoute, reverseArm, reverseLane} from '../routes'
import type {RoutePoint, Tool} from '../types'
import type {BuildResult, PortRef, RouteEnd} from './contract'
import {at, itemId, target, targets, toolInfo, type Handlers, type Workspace} from './context'

// =============== 放置与接驳 ===============
// 与鼠标预览使用同一份 Proposal。失败、只预览和无效请求都不能到达 commit。
function placeTool({
  item,
  yaw = 0,
  spacing = 0,
  variant = 0,
}: {
  item: number
  yaw?: number
  spacing?: number
  variant?: number
}) {
  itemId(item, true)
  const step = item === 2301 || item === 2316 ? 15 : 90
  return {
    item,
    yaw: mod(numberIn(yaw, -360, 360, step), 360),
    spacing: integer(spacing, 0, 15),
    variant: integer(variant, 0, item === 2020 ? 2 : 0),
  }
}
function routeTool({path = 0, tilt = 0, late = false}: {path?: number; tilt?: number; late?: boolean}) {
  return {path: integer(path, 0, 2), tilt: numberIn(tilt, -90, 90, 15), late: bool(late)}
}
export function buildHandlers(
  state: Workspace,
): Pick<
  Handlers,
  | 'entity.ports'
  | 'entity.place'
  | 'entity.upgrade'
  | 'entity.reverse'
  | 'entity.delete'
  | 'belt.build'
  | 'sorter.connect'
  | 'tool.set'
> {
  const {work, ui} = state
  function perform(p: Proposal, preview = false): BuildResult {
    bool(preview)
    const {put, remove} = p.delta
    const error = p.error || (!put.length && !remove.length ? '没有可应用的更改' : '')
    const committed = !error && !preview
    const ids = committed ? work.value.commit(p.delta) : []
    return {
      valid: !error,
      error,
      committed,
      revision: ui.revision,
      created: ids.filter((_, i) => put[i].id < 0),
      updated: put.filter((n) => n.id > 0).map((n) => n.id),
      removed: remove,
      preview: put.map((n) => ({x: n.x, y: n.y, h: n.h, item: n.item, yaw: n.yaw, invalid: p.invalid.has(n.id)})),
    }
  }
  function socket(ref: PortRef, port = false) {
    fields(ref, 'id slot')
    const node = target(state, ref.id)
    const pin = endpoint(node, integer(ref.slot, -1, 255), port)
    if (!pin || pin.slot !== ref.slot) throw Error(port ? '传送带端口不存在' : '分拣器槽位不存在')
    return {node, pin}
  }
  function route(end: RouteEnd): RoutePoint {
    fields(end, 'x y h slot id belt')
    if ('id' in end) {
      const {node, pin} = socket(end, true)
      return exitPoint(node, pin)
    }
    if ('belt' in end) {
      fields(end, 'belt')
      const n = target(state, end.belt)
      if (!isBelt(n)) throw Error('接驳目标必须是传送带')
      return {x: n.x, y: n.y, h: n.h, belt: n.id}
    }
    const p = snap(at(end))
    integer(p.h, 0, 40)
    return p
  }
  return {
    'entity.ports'({id}) {
      const n = target(state, id)
      return [false, true].flatMap((port) =>
        sockets(n, port).map((pin) => {
          const out = port ? exitPoint(n, pin) : undefined
          return {
            slot: pin.slot,
            x: pin.x,
            y: pin.y,
            h: pin.h,
            direction: pin.direction,
            kind: port ? ('belt' as const) : ('sorter' as const),
            occupied: work.value.occupied(n.id, pin.slot),
            exit: out && point(out.x, out.y, out.h),
          }
        }),
      )
    },
    'entity.place'(req) {
      fields(req, 'item at start attachTo yaw variant spacing free preview')
      const tool: Tool = {...defaultTool(), ...placeTool(req), mode: 'place'}
      if (tool.item >= 2001 && tool.item <= 2003) throw Error('请使用 belt.build 铺设传送带')
      if (tool.item >= 2011 && tool.item <= 2014) throw Error('请使用 sorter.connect 连接分拣器')
      const free = req.free === undefined ? false : bool(req.free)
      const align = free ? (v: ReturnType<typeof point>) => v : snap
      const base = req.attachTo === undefined ? undefined : target(state, req.attachTo)
      const start = req.start === undefined ? undefined : align(at(req.start))
      const p = align(at(req.at))
      if (p.h || start?.h) throw Error('地面建筑高度为 0，叠放请指定 attachTo')
      if (base && (start || free)) throw Error('叠放与自由放置、连建不能同时使用')
      const plan = placement(work.value, p, tool, base, start, free)
      if (base && !plan.error && !plan.delta.put[0]?.parent) throw Error('此建筑无法附着在指定底座上')
      return perform(plan, req.preview)
    },
    'entity.upgrade'(req) {
      fields(req, 'ids step preview')
      return perform(upgrade(work.value, targets(state, req.ids), oneOf(req.step, [-1, 1])), req.preview)
    },
    'entity.reverse'(req) {
      fields(req, 'id preview')
      const n = target(state, req.id)
      return perform(isArm(n) ? reverseArm(n) : reverseLane(work.value, n), req.preview)
    },
    'entity.delete'(req) {
      fields(req, 'ids preview')
      const delta = work.value.deletion(targets(state, req.ids).map((n) => n.id))
      return perform({delta, error: '', invalid: new Set()}, req.preview)
    },
    'belt.build'(req) {
      fields(req, 'item from to path late tilt preview')
      const tool: Tool = {...defaultTool(), mode: 'belt', ...routeTool(req), item: integer(req.item, 2001, 2003)}
      return perform(guidedRoute(work.value, route(req.from), route(req.to), tool), req.preview)
    },
    'sorter.connect'(req) {
      fields(req, 'item from to filter preview')
      const filter = req.filter === undefined || req.filter === 0 ? 0 : itemId(req.filter)
      return perform(
        join(work.value, integer(req.item, 2011, 2014), socket(req.from).pin, socket(req.to).pin, filter),
        req.preview,
      )
    },
    'tool.set'(req) {
      const e = state.edit.value!
      if (req.mode === 'build') {
        fields(req, 'mode item yaw variant spacing path tilt late level')
        const settings = {
          ...placeTool(req),
          ...routeTool(req),
          level: req.level === undefined ? 0 : integer(req.level, 0, 40),
        }
        if (
          (settings.level || settings.path || settings.tilt || settings.late) &&
          (settings.item < 2001 || settings.item > 2003)
        )
          throw Error('只有传送带可设置高度、路径和倾角')
        state.open('none')
        // 同类分拣器切换与底栏一致，保留已锁定的端点。显式选择 select 仍会清空。
        if (state.tool.mode !== 'arm' || settings.item < 2011 || settings.item > 2014) e.mode('select')
        e.part(settings.item)
        Object.assign(state.tool, settings)
      } else {
        fields(req, 'mode')
        const mode = oneOf(req.mode, ['select', 'box', 'upgrade', 'remove'])
        state.open('none')
        e.mode(mode)
      }
      e.preview()
      return toolInfo(state)
    },
  }
}

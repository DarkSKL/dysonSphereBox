import {isArm, isBelt, isStation, make, param, stationCount} from './catalog'
import {ramp, sameColumn, type BeltRamp} from './belt-ramp'
import {beltHull, Spatial} from './collision'
import {beltError, endpoint} from './connections'
import {stationParams} from './logistics'
import {bearing, cells, distance, gridKey, mod, normal, pitchX, pole, RAD, snap, surface, wrap} from './planet'
import {propose, type Proposal} from './placement'
import type {Workshop} from './store'
import type {Entity, RoutePoint, Site, Tool} from './types'

// =============== 连续带段寻路 ===============
// 沿经线行进时每一行独立吸附到原经度，避免越过回归线后累计偏移。纬向走最短弧，接缝只跨一格。
function profiledPath(a: Site, b: Site, mode: number, late: boolean): BeltRamp {
  const points: Site[] = [{x: a.x, y: a.y, h: a.h}]
  const dx = wrap(b.x - a.x),
    dy = Math.round(b.y - a.y)
  const push = (p: Site) => {
    const last = points[points.length - 1]
    if (Math.abs(last.y - p.y) > 1e-5 || Math.abs(wrap(last.x - p.x)) > 1e-5) points.push({x: p.x, y: p.y, h: a.h})
  }
  const horizontal = (end: number) => {
    const start = points[points.length - 1]
    if (pole(start.y)) return
    const step = pitchX(start.y)
    const n = Math.round(wrap(end - start.x) / step)
    for (let i = 1; i <= Math.abs(n); i++) push(snap({x: start.x + Math.sign(n) * step * i, y: start.y, h: a.h}))
  }
  const vertical = (longitude: number) => {
    for (let i = 1; i <= Math.abs(dy); i++) push(snap({x: longitude, y: a.y + i * Math.sign(dy), h: a.h}))
  }
  if (mode === 2 && a.y * b.y > 0 && Math.max(Math.abs(a.y), Math.abs(b.y)) > 200) {
    // 两端从不同经线靠近极点时，线性插值可能无端绕半个纬圈。沿短弧采样并去掉极点邻域里的过密点。
    const from = normal(a),
      to = normal(b)
    const arc = from.angleTo(to)
    const axis = from.clone().cross(to).normalize()
    const n = Math.max(1, Math.ceil(arc / RAD))
    for (let i = 1; i < n; i++) {
      const loc = surface(from.clone().applyAxisAngle(axis, (arc * i) / n), a.h)
      const aligned = snap(loc)
      const prev = points[points.length - 1]
      const next = distance(prev, aligned) > 1.95 ? loc : aligned
      if (distance(prev, next) > 0.65 && distance(next, {...b, h: a.h}) > 0.65) push(next)
    }
  } else if (mode === 2) {
    // 经度按当前行的密度分配，纬圈变窄处去重。点在极轴上时沿另一端所在经线离开。
    const start = pole(a.y) ? b.x : a.x
    const delta = pole(a.y) || pole(b.y) ? 0 : dx
    const maxDensity = Math.max(cells(a.y), cells(b.y), a.y * b.y <= 0 ? 1000 : 0)
    const n = Math.max(Math.abs(dy), Math.abs(Math.round((delta * maxDensity) / 1000)), 1)
    for (let i = 1; i <= n; i++) push(snap({x: start + (delta * i) / n, y: a.y + (dy * i) / n, h: a.h}))
  } else if (mode === 1 && !pole(a.y)) {
    vertical(a.x)
    horizontal(b.x)
  } else {
    if (!pole(b.y)) horizontal(b.x)
    vertical(pole(b.y) ? a.x : b.x)
  }
  if (points.length > 1 && distance(points[points.length - 1], {...b, h: a.h}) < 0.5)
    points[points.length - 1] = {x: b.x, y: b.y, h: a.h}
  else push(b)
  // 小数端口到最近网格可能不足一米。若跳过该点仍能满足接线距离，就把转接放在建筑外侧。
  if (points.length > 2 && distance(points[0], points[1]) < 1.02 && distance(points[0], points[2]) < 2.27)
    points.splice(1, 1)
  const last = points.length - 1
  if (last > 1 && distance(points[last], points[last - 1]) < 1.02 && distance(points[last], points[last - 2]) < 2.27)
    points.splice(last - 1, 1)
  return ramp(points, a.h, b.h, late, mode === 2)
}
export function pathBetween(a: Site, b: Site, mode: number, late: boolean): Site[] {
  return profiledPath(a, b, mode, late).path
}
export interface BeltProposal extends Proposal {
  path: Site[]
  slope: number
  blocked: Set<number>
  end: RoutePoint
  count: number
  mode: number
}
// 优先沿用端口已有筛选，未设置时预选首个货物。带口可以随时更改，不写入手工带标。
function portSettings(host: Entity, slot: number, output: boolean): Entity {
  const params = stationParams(host)
  const at = 192 + slot * 4,
    count = stationCount(host.item)
  let filter = output ? params[at + 1] || 0 : 0
  if (output && (!(filter > 0 && filter <= count) || !params[(filter - 1) * 6])) {
    filter = 0
    for (let i = 0; i < count; i++) {
      if (!params[6 * i]) continue
      filter = i + 1
      break
    }
  }
  return {...host, params: param({...host, params}, {[at]: output ? 1 : 2, [at + 1]: filter})}
}
/** 拖动时校验新的带节点以及连接长盒。两端可接已有对象，中间不允许穿过同层带段。 */
export function beltRoute(store: Workshop, start: RoutePoint, end: RoutePoint, tool: Tool): BeltProposal {
  const profile = profiledPath(start, end, tool.path, tool.late)
  const {path, slope} = profile
  const steps = path.length - 1
  const put = new Map<number, Entity>()
  let error = '',
    count = 0
  // 记录路径序号而不是对象编号。同一旧带可能在路径中出现两次，端点还可能指向建筑。
  const blocked = new Set<number>()
  const fail = (at: number, reason: string) => {
    if (!reason) return
    error ||= reason
    blocked.add(at)
  }
  if (profile.error) {
    const pos = profile.invalid ?? 0
    fail(pos, profile.error)
    if (pos === 0 || steps <= 1) blocked.add(0)
    for (let j = pos + 1; j <= steps; j++) blocked.add(j)
  }
  if (start.port && start.port === end.port) {
    fail(0, '起点与终点不能是同一建筑')
    blocked.add(steps)
  }
  if (start.port && store.occupied(start.port, start.slot!)) fail(0, '起点端口已占用')
  if (end.port && store.occupied(end.port, end.slot!)) fail(steps, '终点端口已占用')
  // 实录 188 秒。沿已有带尾原路折回，或向带头反接时立即掉头，优先指出弯曲问题。
  if (steps) {
    const first = store.at(path[0]),
      last = store.at(path[steps])
    if (first && store.at(path[1])?.output?.id === first.id) {
      fail(0, '弯曲过度')
      blocked.add(1)
    }
    if (last?.output && store.at(path[steps - 1])?.id === last.output.id) {
      fail(steps, '弯曲过度')
      blocked.add(steps - 1)
    }
  }
  const seen = new Set<string>()
  const nodes = path.map((p, i) => {
    const key = gridKey(p)
    if (seen.has(key)) fail(i, '路径在同一格折返')
    seen.add(key)
    const existing = store.at(p)
    if (existing) {
      if (i > 0 && i < steps) fail(i, '路径经过已有传送带')
      if (i === 0 && existing.output && steps > 0) fail(i, '起点已有输出，请选择带尾')
      if (
        i === 0 &&
        start.port != null &&
        (existing.input || store.neighbors(existing.id).some((n) => isBelt(n) && n.output?.id === existing.id))
      )
        fail(i, '此带段已有输入，请选择带头')
      if (i === steps && steps > 0 && existing.input) fail(i, '终点已有建筑输入')
      if (i === steps && end.port && existing.output) fail(i, '此带段已有输出')
      return {...existing}
    }
    const obj = make(tool.item, p, -i - 1)
    obj.tilt = tool.tilt
    count++
    return obj
  })
  const local = new Spatial()
  const first = nodes[0],
    last = nodes[steps]
  if (steps && last.output?.id === first.id) fail(steps, '端点方向冲突')
  if (steps && last.id > 0 && store.neighbors(last.id).filter((n) => isBelt(n) && n.output?.id === last.id).length >= 3)
    fail(steps, '终点输入已满')
  for (let i = 0; i < nodes.length; i++) {
    const node = nodes[i],
      next = nodes[i + 1]
    if (next) {
      fail(i, beltError(node, next))
      // 竖直段本身没有切平面朝向，沿用进带方向，避免在极点附近突然翻转带面。
      node.yaw = sameColumn(node, next) ? (nodes[i - 1]?.yaw ?? node.yaw) : bearing(node, next)
      const incoming =
        next.id > 0
          ? store.neighbors(next.id).filter((n) => isBelt(n) && n.output?.id === next.id && n.id !== node.id)
          : []
      const slots = new Set(incoming.map((n) => n.output?.slot))
      node.output = {id: next.id, slot: [1, 2, 3].find((i) => !slots.has(i)) ?? 1}
    } else if (i && node.id < 0) node.yaw = bearing(nodes[i - 1], node)
    if (i === 0 && start.port != null && start.slot != null) {
      node.input = {id: start.port, slot: start.slot}
      const host = store.nodes.get(start.port)
      if (host) fail(i, beltError(node, host, host))
      if (host && isStation(host)) put.set(host.id, portSettings(host, start.slot, true))
    }
    if (i === steps && end.port != null && end.slot != null) {
      node.output = {id: end.port, slot: end.slot}
      const host = store.nodes.get(end.port)
      if (host) fail(i, beltError(node, host, host))
      if (host && isStation(host)) put.set(host.id, portSettings(host, end.slot, false))
    }
    if (!blocked.has(i)) {
      const prev = i
        ? nodes[i - 1]
        : node.id > 0
          ? store.neighbors(node.id).find((o) => isBelt(o) && o.output?.id === node.id)
          : undefined
      const shape = beltHull(node, next, prev)
      const skip = new Set<number>()
      if (i > 0) skip.add(nodes[i - 1].id)
      if (steps - i <= 2 && end.port != null && store.nodes.get(end.port)?.item !== 2020) skip.add(end.port)
      if (i <= 2 && start.port != null && store.nodes.get(start.port)?.item !== 2020) skip.add(start.port)
      fail(i, store.spatial.conflict(node, shape, skip) || local.conflict(node, shape, skip))
      local.add(node, shape)
    }
    if (node.id < 0 || next || (i === 0 && start.port != null) || (i === steps && end.port != null))
      put.set(node.id, node)
  }
  return {
    ...propose('铺设 ' + count + ' 段传送带', [...put.values()], error),
    path,
    slope,
    blocked,
    end,
    count,
    mode: tool.path,
  }
}

/** 从已有入口向外拖动时，反向构造节点序列，原带流方向不变。汇流处和建筑出带不可继续向上游接。 */
export function upstream(w: Workshop, node: Entity): boolean {
  return (
    isBelt(node) &&
    !!node.output &&
    !node.input &&
    !w.neighbors(node.id).some((p) => isBelt(p) && p.output?.id === node.id)
  )
}
const reversePath = (mode: number) => (mode === 2 ? 2 : 1 - mode)

/** 端口接驳或极区可因格距跳变使首选折线不可用。优先保留用户路径，冲突时尝试另一方向及短弧。 */
export function guidedRoute(w: Workshop, a: RoutePoint, b: RoutePoint, t: Tool): BeltProposal {
  const head = a.belt && w.nodes.get(a.belt)
  if (head && upstream(w, head)) {
    const result = routeForward(w, b, a, {...t, path: reversePath(t.path), late: !t.late})
    return {...result, end: b, mode: reversePath(result.mode)}
  }
  return routeForward(w, a, b, t)
}
function routeForward(w: Workshop, a: RoutePoint, b: RoutePoint, t: Tool): BeltProposal {
  const chosen = beltRoute(w, a, b, t)
  if (!chosen.error || !(a.port || b.port || Math.max(Math.abs(a.y), Math.abs(b.y)) > 200)) return chosen
  for (const path of [2, 1, 0]) {
    if (path === t.path) continue
    const plan = beltRoute(w, a, b, {...t, path})
    if (!plan.error) return plan
  }
  return chosen
}

/** 货物偏移和夹爪位置跟随所接的建筑，分拣器本身始终用 1 号口取货、0 号口卸货。 */
export function reverseArm(node: Entity): Proposal {
  if (!node.input || !node.output) return propose('反转分拣器', [], '分拣器缺少端点')
  return propose('反转分拣器', [
    {
      ...node,
      input: {...node.output, own: 1},
      output: {...node.input, own: 0},
      yaw: mod(node.yaw + 180, 360),
    },
  ])
}

/** 整条无分支传送带可以跨等级反向。翻转端口时也更新物流站，保留原有的手动标记和接驳偏移。
 * 汇流会变成无法表达的分流，方向固定的设备和有优先级的分流口不能自动改向。 */
export function reverseLane(store: Workshop, seed: Entity): Proposal {
  if (!isBelt(seed)) return propose('反向', [], '请选择传送带')
  const lane = store.chain(seed, false)
  const index = new Set(lane.map((o) => o.id))
  const put: Entity[] = []
  const arms = new Map<number, Entity>(),
    hosts = new Map<number, Entity>()
  for (const o of lane) {
    const attached = store.neighbors(o.id)
    const incoming = attached.filter((p) => isBelt(p) && p.output?.id === o.id)
    if (incoming.length > 1 || (incoming.length && o.input) || attached.some((p) => isBelt(p) && !index.has(p.id)))
      return propose('反向', [], '汇流处不能改成多个输出，请先断开分支')
    const prev = incoming[0]
    const next = o.output && store.nodes.get(o.output.id)
    if (next && isBelt(next) && !index.has(next.id)) return propose('反向', [], '请先断开汇流分支')
    const input = next && !isBelt(next) ? o.output : undefined
    const output = prev ? {id: prev.id, slot: 1} : o.input
    for (const link of [o.input, input]) {
      if (!link) continue
      const host = hosts.get(link.id) ?? store.nodes.get(link.id)
      if (!host || !endpoint(host, link.slot, true)) return propose('反向', [], '端口不存在')
      if (isStation(host)) {
        hosts.set(host.id, portSettings(host, link.slot, link === input))
      } else if (host.item === 2020) {
        if (host.params[link.slot]) return propose('反向', [], '请先取消分流器此端口的优先级')
      } else if (host.item !== 2106) return propose('反向', [], '所接设备不支持自动反转端口')
    }
    const target = prev ?? (output && endpoint(store.nodes.get(output.id)!, output.slot, true))
    const origin = input && next ? endpoint(next, input.slot, true) : next
    const yaw =
      target && !sameColumn(o, target)
        ? bearing(o, target)
        : origin && !sameColumn(origin, o)
          ? bearing(origin, o)
          : mod(o.yaw + 180, 360)
    put.push({...o, input, output, yaw, tilt: -o.tilt})
    for (const device of attached) {
      // 监测器跟随皮带。喷涂机下层可双向通行，旋转机体会让偏心供剂口错开已经建好的上层带。
      if (device.parent === o.id && device.item === 2030) put.push({...device, yaw})
      if (!isArm(device)) continue
      // 传送方向倒置后相对带点的采样符号相反。端点的世界位置保持不变。两端都接本线时合成一条修改。
      for (const key of ['input', 'output'] as const) {
        const link = device[key]
        if (link?.id !== o.id || !link.offset) continue
        if (link.offset === -128) return propose('反向', [], '分拣器偏移超出反向可写范围')
        arms.set(device.id, {...(arms.get(device.id) ?? device), [key]: {...link, offset: -link.offset}})
      }
    }
  }
  return propose('反转传送带方向', put.concat([...arms.values()], [...hosts.values()]))
}

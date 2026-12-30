import {Vector3} from 'three'
import {geometry, isArm, isBelt, isStation} from './catalog'
import {armHull, beltHull, boxes, inChannel, type Body} from './collision'
import {
  angleDelta,
  bearing,
  clamp,
  DEG,
  distance,
  frame,
  inBasis,
  LAYER,
  mod,
  nativeWorld,
  normal,
  segmentsAcross32,
  snap,
  squared32,
  surface,
  transfer,
  world,
} from './planet'
import type {Workshop} from './store'
import type {Entity, Link, RoutePoint, Site, Slot} from './types'

// =============== 接驳和端口 ===============
// 分拣器只接 slotPoses，带端只接 portPoses。偏移按原型米数沿切平面投影，高纬度仍保留相同物理尺寸。
export function sockets(node: Entity, port = false): Slot[] {
  if (isArm(node)) return []
  if (isBelt(node))
    return port
      ? []
      : [{x: node.x, y: node.y, h: node.h, id: node.id, slot: -1, port: false, direction: node.yaw, owner: node}]
  const g = geometry(node)?.prefabGeometry
  if (!g) return []
  const f = frame(node, node.yaw),
    origin = world(node)
  return (port ? g.portPoses : g.slotPoses).map(({position: [x, y, z], rotation: [qx, qy, qz, qw]}, slot) => {
    const p = surface(origin.clone().add(inBasis(f, x, 0, z)), node.h + Math.round(y / LAYER))
    // 端口可能已经跨过极点。在端口处重新求局部方位角，不沿用建筑中心的北向。
    const forward = inBasis(f, 2 * (qx * qz + qw * qy), 2 * (qy * qz - qw * qx), 1 - 2 * (qx * qx + qy * qy))
    const basis = frame(p)
    const direction = mod(Math.atan2(forward.dot(basis.right), forward.dot(basis.north)) / DEG, 360)
    return {...p, id: node.id, slot, port, direction, owner: node}
  })
}

export function endpoint(node: Entity, slot: number, port = false): Slot | undefined {
  return sockets(node, port)[isBelt(node) ? 0 : slot]
}
// =============== 喷涂机供剂通道 ===============
// addonAreaPoses[0] 是下层货物带，[1] 是上层供剂带。它是贯穿机体的带点，不能伪造建筑接线。
// 与盒子 packedColliderNetwork.doseThrough 相同，只有带点距入口的平方小于 0.05 m² 才算对准。
export function sprayFeed(node: Entity, w?: Workshop) {
  if (node.item !== 2313) return
  const pose = geometry(node)?.prefabGeometry.addonAreaPoses?.[1]
  if (!pose) return
  const [x, y, z] = pose.position
  const center = world(node).add(inBasis(frame(node, node.yaw), x, y, z))
  const p = surface(center, node.h + Math.round(y / LAYER))
  const near = snap(p)
  const point = world(near).distanceToSquared(center) < 0.05 ? near : p
  const fits = (belt: Entity) => isBelt(belt) && world(belt).distanceToSquared(center) < 0.05 && inChannel(belt, node)
  let belt = w?.at(point)
  if (w && (!belt || !fits(belt))) {
    belt = undefined
    for (const entry of w.spatial.near(center, 0.23)) {
      if (fits(entry.node)) {
        belt = entry.node
        break
      }
    }
  }
  return {center, point, belt}
}

// 可见槽面与射线命中使用同一高度和尺寸，独立于连接计算所用的模型端点。
export const slotFace = {lift: 0.23, width: 0.89, portWidth: 0.94} as const
/** 双层分流器同轴口共用平面坐标，只有高度不同。 */
export function stackedPorts(a: Slot, b: Slot) {
  return a.port && b.port && a.id === b.id && a.h !== b.h && a.x === b.x && a.y === b.y
}
export const reachRadius = (pixel: number) => clamp(pixel * 6, 0.12, 0.23)
export function slotPad(s: Slot, lift = 0.08): Vector3 {
  const p = world(s, lift)
  if (s.slot < 0) return p
  return p.addScaledVector(frame(s, s.direction).north, s.port ? 1.2 : 0.91)
}
export function exitPoint(node: Entity, slot: Slot): RoutePoint {
  const f = frame(slot, slot.direction)
  const center = world(node),
    base = world(slot)
  const forward = f.north
  const max = node.item === 2307 ? 28 : 16
  const d = base.clone().sub(center)
  const forwardDist = d.dot(forward)
  const sideSq = d.lengthSq() - forwardDist ** 2
  const available = Math.sqrt(Math.max(0, max - sideSq)) - forwardDist - 0.025
  const shift = Math.min(available, isStation(node) ? 1.05 : node.item === 2020 || node.item === 2040 ? 2.24 : 1.26)
  const start = surface(base.clone().addScaledVector(forward, shift), slot.h)
  const near = snap(start)
  const delta = world(near).sub(base)
  // 转向或高纬的外侧口，最近整格有时超出 4 米。保留真实端点的小数偏移，外侧一格再回到纬带网格。
  const aligned =
    world(near).distanceToSquared(center) <= max && Math.abs(delta.dot(f.right)) < 0.45 && delta.dot(forward) > 0.15
  return {...(aligned ? near : start), port: node.id, slot: slot.slot}
}
export function findSocket(list: Slot[], cursor: Vector3, from?: Slot, previous?: Slot): Slot | undefined {
  let best: Slot | undefined
  let score = Infinity
  const a = from ? world(from) : null
  for (const pt of list) {
    const p = slotPad(pt)
    let merit = p.distanceTo(cursor)
    if (a && from?.id !== pt.id) {
      const v = a.clone().sub(world(pt))
      const depth = v.dot(frame(pt, pt.direction).north)
      if (depth < 0.15 && pt.slot >= 0) merit += 12
      merit += v.length() * 0.3
    }
    // 角落相邻两槽之间给当前槽保留区，避免指针小幅抖动反复跳动。
    if (previous?.id === pt.id && previous.slot === pt.slot) merit -= 0.18
    if (merit < score) {
      score = merit
      best = pt
    }
  }
  return best
}

/** surface_routes.go 核对的上限是距离平方。接油井、普通建筑和另一条带分别取不同阈值。 */
export function beltError(a: Site, b: Site, host?: Entity): string {
  const d2 = squared32(nativeWorld(a), nativeWorld(b))
  const max = !host || isBelt(host) ? 5.3 : host.item === 2307 ? 28 : 16
  if (d2 > Math.fround(max)) return max === 5.3 ? '传送带跨度过长，请改用另一条路径' : '传送带距离建筑端口过远'
  return d2 < 0.29 ** 2 ? '带段靠得过近' : ''
}

/** 跨度的端点按实际夹爪取值，选择纬带时按宿主中心计算。 */
export function span(a: Site, b: Site, reference?: Site): number {
  return reference ? segmentsAcross32(a, b, reference) : segmentsAcross32(a, b, a, b)
}
export function armSpan(a: Slot, b: Slot): number {
  if (a.slot < 0 && b.slot >= 0) return segmentsAcross32(a, b, b.owner ?? b)
  if (b.slot < 0 && a.slot >= 0) return segmentsAcross32(a, b, a.owner ?? a)
  return segmentsAcross32(a, b, a.owner ?? a, b.owner ?? b)
}
export function armLevel(a: Slot, b: Slot): number {
  const v = clamp(Math.fround(Math.fround(armSpan(a, b)) - (a.slot >= 0 && b.slot >= 0 ? Math.fround(0.3) : 0)), 1, 3)
  return v === 2.5 ? 2 : Math.round(v)
}
export function armError(from: Slot, to: Slot): string {
  if (from.id === to.id) return '请选择另一端'
  const machines = Number(from.slot >= 0) + Number(to.slot >= 0)
  const meters = distance(from, to),
    across = armSpan(from, to)
  if (meters > [5, 5.5, 7.5][machines] + 0.0001 || across > [3.2, 3.499, 3.799][machines] + 0.0001)
    return '分拣器跨度超过 3 格'
  if (
    meters < [0.4, 0.6, 0.9][machines] - 0.0001 ||
    Math.hypot(across, ((from.h - to.h) * LAYER) / 0.2) < [0.8, 0.88, 1.451][machines] - 0.0001
  )
    return '两端距离过近'
  if (from.slot >= 0 && Math.abs(angleDelta(from.direction, bearing(from, to))) > 24) return '取货槽偏斜超过 24°'
  if (to.slot >= 0 && Math.abs(angleDelta(to.direction, bearing(to, from))) > 24) return '卸货槽偏斜超过 24°'
  if (machines === 2 && frame(from, from.direction).north.dot(frame(to, to.direction).north) > -Math.cos(30 * DEG))
    return '两端设备槽位方向不符'
  if (Math.abs(from.h - to.h) > 0.75) return '请在同一高度接驳'
  return ''
}
export type Lookup = Pick<ReadonlyMap<number, Entity>, 'get'>
/** 节点负责拓扑和槽位方向，蓝图中的小数端点决定夹爪落在哪里。复制时随宿主的局部切平面旋转，不能单独吸附。 */
export function moveLink(link: Link, from: Entity, to: Entity, turn = to.yaw - from.yaw): Link {
  if (!link.pin) return {...link, id: to.id}
  const {x, y, h} = transfer(from, to, turn, false)({...link.pin, yaw: 0})
  return {...link, id: to.id, pin: {x, y, h}}
}
export function armSlot(slot: Slot, link: Link): Slot {
  const p = link.pin
  return p ? {...slot, x: p.x, y: p.y, h: p.h} : slot
}
// 取货/放货圆环标在带面上。显示和命中使用相同半径与离地高度。
export const beltRing = {radius: 0.38, lift: 0.16} as const
export function armEnds(node: Entity, lookup: Lookup): [Slot, Slot] | undefined {
  const resolve = (link?: Link) => {
    const host = link && lookup.get(link.id)
    const slot = host && link ? endpoint(host, link.slot) : undefined
    return slot && link ? armSlot(slot, link) : undefined
  }
  const a = resolve(node.input),
    b = resolve(node.output)
  return a && b ? [a, b] : undefined
}
export function armCenter(a: Site, b: Site): Site {
  return surface(world(a).lerp(world(b), 0.5), (a.h + b.h) * 0.5)
}
export function hull(node: Entity, lookup: ReadonlyMap<number, Entity>, feeders?: ReadonlySet<number>): Body[] {
  if (isArm(node)) {
    const ends = armEnds(node, lookup)
    // 畸形文件中跨半球的悬臂交给跨度检查报错，避免给无效长盒分配整颗星球的空间桶。
    if (ends && distance(...ends) < 8)
      return armHull(node, world(ends[0]), world(ends[1]), ends[0].slot < 0, ends[1].slot < 0)
  }
  if (isBelt(node)) {
    const other = node.output && lookup.get(node.output.id)
    let prev: Entity | undefined
    if (feeders)
      for (const id of feeders) {
        const n = lookup.get(id)
        if (n && isBelt(n) && n.output?.id === node.id) prev = n
      }
    return beltHull(node, other && isBelt(other) && distance(other, node) < 4.6 ? other : undefined, prev)
  }
  return boxes(node)
}
export function docked(a: Entity, b: Entity): boolean {
  return a.input?.id === b.id || a.output?.id === b.id || b.input?.id === a.id || b.output?.id === a.id
}
export const beltSurface = (p: Site): Vector3 => normal(p).multiplyScalar(world(p).length() + 0.16)

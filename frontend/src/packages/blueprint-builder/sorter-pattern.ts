import {isArm, isBelt, make} from './catalog'
import {sameColumn} from './belt-ramp'
import {trimSorter} from './sorter-anchor'
import {armCenter, armError, armLevel, armSlot, endpoint, moveLink, sockets} from './connections'
import {armHull, Spatial} from './collision'
import {bearing, distance, frame, snap, transfer, world} from './planet'
import type {Workshop} from './store'
import type {Entity, Site} from './types'

// =============== 机器带分拣器复制 ===============
// 复制时只记住“机器槽 → 对应带点”的局部关系。目标处没有相符的带时仅放建筑，绝不把悬空端指回原物体。
export interface ArmTemplate {
  arm: Entity
  belt: Entity
  flow?: number
  slot: number
  inbound: boolean
}
// 原生图纸允许带段外观朝向与货物流向不同。优先从实际连线取方向，
// 带尾在自己的切平面上反看前驱，避免跨越经度缝或极点时反转符号。
function direction(store: Workshop, belt: Entity): number | undefined {
  const after = belt.output && store.nodes.get(belt.output.id)
  const next = after && isBelt(after) ? after : undefined
  if (next && !sameColumn(belt, next)) return bearing(belt, next)
  const incoming = store.neighbors(belt.id).filter((n) => isBelt(n) && n.output?.id === belt.id)
  if (incoming.length === 1 && !sameColumn(belt, incoming[0])) return bearing(belt, incoming[0]) + 180
}
export function attachedSorters(store: Workshop, n: Entity): ArmTemplate[] {
  const result: ArmTemplate[] = []
  if (isBelt(n) || isArm(n)) return result
  for (const arm of store.neighbors(n.id)) {
    if (!isArm(arm) || !arm.input || !arm.output) continue
    const inbound = arm.output.id === n.id
    const host = inbound ? arm.output : arm.input
    const belt = store.nodes.get((inbound ? arm.input : arm.output).id)
    if (!belt || !isBelt(belt) || host.id !== n.id || host.slot < 0) continue
    result.push({arm, belt, flow: direction(store, belt), slot: host.slot, inbound})
  }
  return result
}

/** 近邻容差小于常规格子间距。极区优先用最近网格点，不能跨高度或吸附到旁边横穿的带。 */
function beltAt(store: Workshop, target: Site & {yaw: number}, directed: boolean): Entity | undefined {
  let best: Entity | undefined,
    score = 0.74
  const test = (n: Entity) => {
    if (!isBelt(n) || Math.abs(n.h - target.h) > 0.05) return
    const d = distance(n, target)
    if (d >= score) return
    const actual = direction(store, n)
    if (directed && actual != null && Math.abs(frame(target, target.yaw).north.dot(frame(n, actual).north)) < 0.75)
      return
    best = n
    score = d
  }
  const cell = store.at(snap(target))
  if (cell) test(cell)
  if (best && score < 0.15) return best
  for (const {node} of store.spatial.near(world(target), 0.8)) test(node)
  return best
}
export interface MatchedSorters {
  arms: Entity[]
  expected: number
}

/** 先在同一个临时索引里放全排机器，再检查每一把分拣器。不同机器争用的带点也按最终姿态验碰。 */
export function matchSorters(
  store: Workshop,
  source: Entity,
  machines: Entity[],
  pattern: ArmTemplate[],
): MatchedSorters {
  const local = new Spatial()
  const result: MatchedSorters = {arms: [], expected: 0}
  for (const n of machines) local.add(n)
  let id = -machines.length - 1
  for (const n of machines) {
    if (n.parent != null || n.item !== source.item) continue
    const shift = transfer(source, n, n.yaw - source.yaw, false)
    const pins = sockets(n)
    const occupied = new Set<number>()
    for (const step of pattern) {
      result.expected++
      const machine = pins[step.slot]
      if (!machine || occupied.has(step.slot)) continue
      const flow = step.flow ?? step.belt.yaw
      const target = shift({...step.belt, yaw: flow})
      const belt = beltAt(store, target, step.flow != null)
      if (!belt) continue
      const {input, output} = step.arm
      if (!input || !output) continue
      const socket = moveLink(step.inbound ? output : input, source, n)
      const lane = moveLink(step.inbound ? input : output, step.belt, belt, target.yaw - flow)
      if (
        lane.offset &&
        frame(target, target.yaw).north.dot(frame(belt, direction(store, belt) ?? belt.yaw).north) < 0
      ) {
        if (lane.offset === -128) continue
        lane.offset *= -1
      }
      const pin = armSlot(endpoint(belt, -1)!, lane)
      const port = armSlot(machine, socket)
      const [a, b] = step.inbound ? [pin, port] : [port, pin]
      if (armError(a, b)) continue
      const arm = make(step.arm.item, armCenter(a, b), id, bearing(a, b))
      arm.input = step.inbound ? lane : socket
      arm.output = step.inbound ? socket : lane
      arm.params = [armLevel(a, b), ...step.arm.params.slice(1)]
      arm.filter = step.arm.filter
      if (step.arm.plan) arm.plan = {...step.arm.plan}
      const boxes = armHull(arm, world(a), world(b), a.slot < 0, b.slot < 0)
      if (store.spatial.conflict(arm, boxes) || local.conflict(arm, boxes)) continue
      occupied.add(step.slot)
      id--
      local.add(arm, boxes)
      result.arms.push(trimSorter(store, arm))
    }
  }
  return result
}

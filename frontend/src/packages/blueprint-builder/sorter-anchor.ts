import {isBelt} from './catalog'
import {armError} from './connections'
import {clamp, DEG, frame, surface, world} from './planet'
import type {Workshop} from './store'
import type {Entity, Link, Slot} from './types'

// =============== 分拣器带面落点 ===============
// 带节点是拓扑引用，真正取放货的位置还要写入带段内的有符号偏移。仅用于新建操作，
// 读入及搬动已有分拣器时保留原生 pin 和 offset，不将旧蓝图重新吸附。
type Aim = Slot & {sample?: number}
const halfCount = (length: number): number => {
  const value = length / 0.06 - 0.3
  const low = Math.floor(value)
  return Math.min(170, value - low === 0.5 ? low + (low % 2) : Math.round(value))
}

function aim(store: Workshop, lane: Slot, port: Slot): Aim {
  const node = store.nodes.get(lane.id)
  if (!node || !isBelt(node) || node.input || Math.abs(port.h - node.h) > 0.75) return lane
  const incoming = store.neighbors(node.id).filter((n) => isBelt(n) && n.output?.id === node.id)
  const prev = incoming[0],
    next = node.output && store.nodes.get(node.output.id)
  // 不跨过汇流、设备端口、坡道或断开的带尾找点，也不能从平行的另一条带借锚点。
  if (
    incoming.length > 1 ||
    (!prev && !next) ||
    (prev && prev.h !== node.h) ||
    (next && (!isBelt(next) || next.h !== node.h))
  )
    return lane
  const origin = world(node)
  const up = origin.clone().normalize()
  const before = prev ? world(prev) : origin.clone().add(origin.clone().sub(world(next!)).projectOnPlane(up))
  const after = next ? world(next) : origin.clone().add(origin.clone().sub(before).projectOnPlane(up))
  const along = after.clone().sub(origin)
  const back = before.clone().sub(origin)
  if (along.lengthSq() < 0.29 ** 2 || back.lengthSq() < 0.29 ** 2) return lane
  const angle = along.angleTo(back) / DEG
  if (angle < 180 - 24) return lane
  const side = frame(port, port.direction).right
  const center = world(port)
  // helper/blueprint/density/cargo.go 的 measureCargoBase。两个半段独立取整。
  const weight = 0.55192 + (0.66667 - 0.55192) * clamp((angle - 90) / 90, 0, 1)
  const left = before.lerp(origin, 0.5),
    right = after.lerp(origin, 0.5)
  const d0 = side.dot(left) - side.dot(center),
    d1 = side.dot(right) - side.dot(center)
  if (d0 * d1 > 0 || Math.abs(d0 - d1) < 0.001) return lane
  const a = left.clone().lerp(origin, weight),
    b = right.clone().lerp(origin, weight)
  const curve = (t: number) => {
    const s = 1 - t
    return left
      .clone()
      .multiplyScalar(s * s * s)
      .addScaledVector(a, 3 * s * s * t)
      .addScaledVector(b, 3 * s * t * t)
      .addScaledVector(right, t * t * t)
  }
  const pivot = curve(0.5)
  const start = prev ? -halfCount(left.distanceTo(pivot)) : 0
  const end = next ? halfCount(right.distanceTo(pivot)) : 0
  let best = Math.abs(side.dot(origin) - side.dot(center))
  let chosen: Aim = lane
  for (let sample = Math.max(-128, start); sample <= Math.min(127, end); sample++) {
    if (!sample) continue
    const t = 0.5 + (0.5 * sample) / ((sample < 0 ? -start : end) + 0.5)
    const point = curve(t)
    const delta = Math.abs(side.dot(point) - side.dot(center))
    if (delta >= best) continue
    best = delta
    chosen = {...lane, ...surface(point, lane.h), sample}
  }
  return chosen
}

export function sorterSlots(store: Workshop, from: Slot, to: Slot): [Aim, Aim] {
  if (from.slot < 0 === to.slot < 0) return [from, to]
  const a = from.slot < 0 ? aim(store, from, to) : from
  const b = to.slot < 0 ? aim(store, to, from) : to
  // 夹爪偏移不能将本来能用的端点推到最小距离以内。
  return (a !== from || b !== to) && armError(a, b) ? [from, to] : [a, b]
}

export function sorterLink({id, slot, x, y, h, sample}: Aim): Link {
  return sample ? {id, slot, pin: {x, y, h}, offset: sample} : {id, slot}
}

/** 裁切带路时保留夹爪的几何位置。取货方向上的带段若已消失，货物采样回到本格枢轴。
 * 保留本次操作前就存在的原生记录，仅读取或完整复制时不重算游戏偏移。
 */
export function trimSorter(store: Workshop, arm: Entity, keeps?: (id: number) => boolean): Entity {
  let result = arm
  for (const key of ['input', 'output'] as const) {
    const link = arm[key]
    if (!link?.offset || link.slot !== -1) continue
    const node = store.nodes.get(link.id)
    if (!node || !isBelt(node)) continue
    if (link.offset > 0) {
      const id = node.output?.id
      if (id != null && (!keeps || keeps(id))) continue
      if (id == null && keeps) continue
    } else {
      const incoming = store.neighbors(node.id).filter((n) => isBelt(n) && n.output?.id === node.id)
      if ((keeps && !incoming.length) || incoming.some((n) => !keeps || keeps(n.id))) continue
    }
    result = {...result, [key]: {...link, offset: 0}}
  }
  return result
}

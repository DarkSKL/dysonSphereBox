import {Vector3} from 'three'
import {clamp, nativeWorld} from './planet'
import type {Entity} from './types'
import type {Body} from './collision'

// =============== 传送带动态净空 ===============
// 带与带按两条中心线最近距离检测。带与建筑使用节点球及前后真实邻点构成的缩短胶囊，二者同时碰到才拒绝。
export const beltRadius = 0.23
const laneLimit = 4 * beltRadius * beltRadius - 1e-6
const boxLimit = beltRadius * beltRadius - 1e-6
export interface BeltPath {
  a: Vector3
  b: Vector3
  next?: number
  previous?: number
  first: Vector3
  second: Vector3
}
const raised = (p: Vector3) => p.clone().setLength(p.length() + 0.2)
export function beltPath(node: Entity, next?: Entity, prev?: Entity): BeltPath {
  const center = nativeWorld(node),
    a = raised(center),
    end = next && nativeWorld(next)
  const b = end ? raised(end) : a
  if (!end || !prev) return {a, b, next: next?.id, previous: prev?.id, first: a, second: a}
  const radius = center.length()
  const radial = a.clone().sub(center)
  const left = center.clone().lerp(nativeWorld(prev), 0.65)
  const right = center.clone().lerp(end, 0.65)
  const first = left.clone().lerp(right, 0.45).setLength(radius).add(radial)
  const second = right.lerp(left, 0.45).setLength(radius).add(radial)
  return {a, b, next: next?.id, previous: prev?.id, first, second}
}
const u = new Vector3(),
  v = new Vector3(),
  w = new Vector3()
/** 两闭线段同向、反向、共端、零长度都可计算，不把不同层的投影交叉误认为碰撞。 */
export function separationSquared(a: Vector3, b: Vector3, c: Vector3, d: Vector3): number {
  u.subVectors(b, a)
  v.subVectors(d, c)
  w.subVectors(a, c)
  const aa = u.lengthSq(),
    bb = v.lengthSq(),
    ab = u.dot(v),
    aw = u.dot(w),
    bw = v.dot(w)
  let s = 0,
    t = 0
  if (aa < 1e-12) {
    if (bb < 1e-12) return w.lengthSq()
    t = clamp(bw / bb, 0, 1)
  } else if (bb < 1e-12) {
    s = clamp(-aw / aa, 0, 1)
  } else {
    const denom = aa * bb - ab * ab
    if (denom > 1e-12) s = clamp((ab * bw - aw * bb) / denom, 0, 1)
    t = (ab * s + bw) / bb
    if (t < 0) {
      t = 0
      s = clamp(-aw / aa, 0, 1)
    } else if (t > 1) {
      t = 1
      s = clamp((ab - aw) / aa, 0, 1)
    }
  }
  return w.addScaledVector(u, s).addScaledVector(v, -t).lengthSq()
}
export function crossing(a: BeltPath, b: BeltPath): boolean {
  if (a.next != null && a.next === b.next) return false
  // 只对相交或相邻的中心线解最近点，密集带阵不在同桶内逐段做除法。
  const r = 2 * beltRadius
  if (
    Math.min(a.a.x, a.b.x) > Math.max(b.a.x, b.b.x) + r ||
    Math.min(b.a.x, b.b.x) > Math.max(a.a.x, a.b.x) + r ||
    Math.min(a.a.y, a.b.y) > Math.max(b.a.y, b.b.y) + r ||
    Math.min(b.a.y, b.b.y) > Math.max(a.a.y, a.b.y) + r ||
    Math.min(a.a.z, a.b.z) > Math.max(b.a.z, b.b.z) + r ||
    Math.min(b.a.z, b.b.z) > Math.max(a.a.z, a.b.z) + r
  )
    return false
  return separationSquared(a.a, a.b, b.a, b.b) < laneLimit
}

/** 变换到建筑盒局部坐标后，点到盒的平方距离在每个夹取区间都是二次函数。只需查边界和区间内驻点。 */
export function segmentBoxDistance(a: Vector3, b: Vector3, box: Body): number {
  const offset = u.subVectors(a, box.center),
    dir = v.subVectors(b, a)
  const p = box.axes.map((axis) => axis.dot(offset))
  const q = box.axes.map((axis) => axis.dot(dir))
  const r = [box.size.x, box.size.y, box.size.z]
  const value = (t: number) => {
    let total = 0
    for (let i = 0; i < 3; i++) {
      const excess = Math.max(0, Math.abs(p[i] + q[i] * t) - r[i])
      total += excess * excess
    }
    return total
  }
  if (a === b) return value(0)
  const cuts = [0, 1]
  for (let i = 0; i < 3; i++)
    if (Math.abs(q[i]) > 1e-12) {
      for (const edge of [-r[i], r[i]]) {
        const t = (edge - p[i]) / q[i]
        if (t > 0 && t < 1) cuts.push(t)
      }
    }
  cuts.sort((x, y) => x - y)
  let minimum = Math.min(value(0), value(1))
  for (let k = 1; k < cuts.length; k++) {
    const lo = cuts[k - 1],
      hi = cuts[k]
    let scale = 0,
      constant = 0
    for (let i = 0; i < 3; i++) {
      const mid = p[i] + q[i] * (lo + hi) * 0.5
      if (Math.abs(mid) <= r[i]) continue
      scale += q[i] * q[i]
      constant += (p[i] - Math.sign(mid) * r[i]) * q[i]
    }
    if (scale > 1e-20) minimum = Math.min(minimum, value(clamp(-constant / scale, lo, hi)))
    else minimum = Math.min(minimum, value(lo))
  }
  return minimum
}
export function intrudes(path: BeltPath, box: Body): boolean {
  const a = path.a,
    c = box.center,
    r = box.radius
  if (
    Math.abs(a.x - c.x) > r.x + beltRadius ||
    Math.abs(a.y - c.y) > r.y + beltRadius ||
    Math.abs(a.z - c.z) > r.z + beltRadius
  )
    return false
  return (
    segmentBoxDistance(a, a, box) < boxLimit &&
    (a === path.first || segmentBoxDistance(path.first, path.second, box) < boxLimit)
  )
}

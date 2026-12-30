import {angleDelta, bearing, distance, normal, snap, surface, wrap} from './planet'
import type {Entity, Site} from './types'
import {isBelt} from './catalog'

// =============== 传送带升降段 ===============
// 172.99 秒的四格升一层有两个半层，174.04 秒的五格升两层逐层爬升。
// 176.42 秒的三格升两层在中间一格内插入半格带点。两端和拐角各留水平接头。
export interface BeltRamp {
  path: Site[]
  slope: number
  invalid?: number
  error?: string
}
const EPS = 1e-5
const atHeight = (p: Site, h: number): Site => ({x: p.x, y: p.y, h})
export const sameColumn = (a: Site, b: Site) =>
  Math.abs(a.y - b.y) < EPS && (Math.abs(a.y) > 250 - EPS || Math.abs(wrap(a.x - b.x)) < EPS)

/** 折线路径跨纬线时列数变化引起的横移属于网格本身。只有经纬向切换才视作拐角。 */
function corner(a: Site, b: Site, c: Site, diagonal: boolean): boolean {
  if (!diagonal) return Math.abs(a.y - b.y) < EPS !== Math.abs(b.y - c.y) < EPS
  return Math.abs(angleDelta(bearing(b, a) + 180, bearing(b, c))) > 25
}
/** 斜坡带点按弧线内插。跨接缝取短弧，在相同纬线上则保持纬度不变。 */
export function between(a: Site, b: Site, t: number, h: number): Site {
  if (t < EPS) return atHeight(a, h)
  if (t > 1 - EPS) return atHeight(b, h)
  if (Math.abs(a.y - b.y) < EPS) return {x: wrap(a.x + wrap(b.x - a.x) * t), y: a.y, h}
  if (Math.abs(wrap(a.x - b.x)) < EPS) return {x: a.x, y: a.y + (b.y - a.y) * t, h}
  return surface(normal(a).lerp(normal(b), t), h)
}

export function ramp(points: Site[], start: number, end: number, late: boolean, diagonal: boolean): BeltRamp {
  const dz = end - start
  if (Math.abs(dz) < EPS) return {path: points, slope: 0}
  const last = points.length - 1
  let low = 0,
    high = 0,
    from = 0
  for (let i = 1; i <= last; i++) {
    if (i < last && !corner(points[i - 1], points[i], points[i + 1], diagonal)) continue
    if (i - from >= 2) {
      low = from + 1
      high = i - 1
      if (!late) break
    }
    from = i
  }
  const levels = Math.abs(dz)
  if (!low) {
    // 两点竖直重合也要显示两个高度，但无法同时给出水平入口与出口。
    const path = last ? [...points.slice(0, -1), atHeight(points[last], end)] : [points[0], atHeight(points[0], end)]
    return {
      path,
      slope: Infinity,
      invalid: Math.min(last, 1),
      error: last > 1 ? '转弯不能升降' : '坡道过短，请增加水平距离',
    }
  }
  const available = high - low
  const slope = [0.5, 1, 2, 4].find((s) => available * s >= levels - EPS) ?? Infinity
  const span = Math.ceil(levels / slope - EPS)
  const first = late ? high - span : low
  const steps = Math.max(1, span, Math.ceil(levels - EPS))
  const path = points.slice(0, first + 1)
  for (let i = 1; i < steps; i++) {
    const t = i / steps
    const pos = first + t * span,
      k = Math.floor(pos)
    path.push(between(points[k], points[k + 1], pos - k, start + t * dz))
  }
  for (let i = first + span; i <= last; i++) path.push(atHeight(points[i], end))
  return {path, slope}
}

// =============== 陡坡的选区转移 ===============
// 升两层只走一格时，中间带球没有落在整数格。转移时先吸附两头，再用原始高度比恢复坡中位置。
// 只处理两头完整、连续升降且在同一段上的带点，不能拉直导入蓝图的弯道。
export function subCell(n: Entity): boolean {
  return isBelt(n) && !sameColumn(n, snap(n))
}
export function restoreRamp(a: Entity, before: ReadonlyMap<number, Entity>, after: ReadonlyMap<number, Entity>): void {
  if (!a.output || !isBelt(a)) return
  const first = before.get(a.output.id)
  if (!first || !isBelt(first) || Math.abs(first.h - a.h) < EPS || !subCell(first) || subCell(a)) return
  let b: Entity = first
  const direction = Math.sign(b.h - a.h)
  const inside: Entity[] = []
  while (subCell(b)) {
    inside.push(b)
    const next: Entity | undefined = b.output && before.get(b.output.id)
    if (!next || !isBelt(next) || (next.h - b.h) * direction < EPS) return
    b = next
  }
  const from = after.get(a.id),
    to = after.get(b.id)
  if (!from || !to) return
  for (const p of inside) {
    const t = (p.h - a.h) / (b.h - a.h)
    if (distance(p, between(a, b, t, p.h)) > 0.03) return
  }
  for (const p of inside) {
    const target = after.get(p.id)
    if (target) Object.assign(target, between(from, to, (p.h - a.h) / (b.h - a.h), target.h))
  }
}

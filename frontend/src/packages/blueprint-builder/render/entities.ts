import * as T from 'three'
import {geometry, isArm, isBelt, modelKey} from '../catalog'
import {boxes} from '../collision'
import {sameColumn} from '../belt-ramp'
import {needsFuel} from '../generation'
import {trips} from '../production'
import {prepareMechanism} from './mechanism'
import {Detail, Hint, Motion, Unpowered} from '../display'
import {armEnds, beltRing, endpoint, type Lookup} from '../connections'
import {CELL, clamp, DEG, frame, modelMatrix, normal, prefabMatrix, world} from '../planet'
import type {Entity, Site, Slot} from '../types'
import type {InstancePool} from './instances'
import {BeltCurve} from './belt-curve'
import {type HighlightTone, type Palette, stripes, outlineSteps, removalTint} from './palette'

// =============== 建筑和伸缩部件 ===============
// 模型本地比例是蓝图格，世界坐标是米。端口、传送带、分拣器和占位体都用同一套球面变换。
const v = (x = 0, y = 0, z = 0) => new T.Vector3(x, y, z)
export function bar(a: T.Vector3, b: T.Vector3, width: number, height: number, roll = 0, belt?: Entity): T.Matrix4 {
  const center = a.clone().lerp(b, 0.5)
  const dir = b.clone().sub(a)
  const length = dir.length()
  if (length < 1e-5) return new T.Matrix4().makeScale(0.001, 0.001, 0.001).setPosition(center)
  dir.normalize()
  const right = v().crossVectors(center, dir)
  if (right.lengthSq() < 1e-9) {
    if (belt) right.copy(frame(belt, belt.yaw).right).negate()
    else right.crossVectors(Math.abs(dir.x) < 0.8 ? v(1) : v(0, 1), dir)
  }
  right.normalize()
  if (roll) right.applyAxisAngle(dir, roll * DEG)
  return new T.Matrix4()
    .makeBasis(right, v().crossVectors(dir, right).normalize(), dir)
    .scale(v(width, height, length))
    .setPosition(center)
}
export const scaleAt = (p: Site, height: number, x: number, y: number, z: number, yaw = 0): T.Matrix4 =>
  modelMatrix(p, yaw, 1, height).scale(v(x, y, z))
export function heightOf(o: Entity, art?: Palette): number {
  if (isArm(o)) return 1.18
  const box = art?.library.peek(modelKey(o))?.geometry?.boundingBox
  if (box && box.max.y > 0) return box.max.y * CELL
  const shapes = geometry(o)?.buildColliders
  return shapes?.length ? Math.max(...shapes.map((b) => b.pos[1] + b.ext[1])) : 1
}
// 只对同一原型算一次平面投影。长臂采矿机的后侧远宽于出料口一侧。
const outlines = new Map<number, {x: number; y: number; z: number; width: number; depth: number; front: number}>()
export function footprint(o: Entity) {
  const cached = outlines.get(o.model)
  if (cached) return cached
  const extents = new T.Box3()
  for (const {pos, ext, q} of geometry(o)?.buildColliders ?? []) {
    const rotation = new T.Quaternion().fromArray(q)
    const origin = v().fromArray(pos)
    for (let i = 0; i < 8; i++)
      extents.expandByPoint(
        v(i & 1 ? ext[0] : -ext[0], i & 2 ? ext[1] : -ext[1], i & 4 ? ext[2] : -ext[2])
          .applyQuaternion(rotation)
          .add(origin),
      )
  }
  const center = extents.getCenter(v()),
    size = extents.getSize(v())
  const result = {
    x: center.x,
    y: center.y,
    z: center.z,
    width: Math.max(0.46, size.x),
    depth: Math.max(0.46, size.z),
    front: Math.max(0.35, extents.max.z),
  }
  outlines.set(o.model, result)
  return result
}
/** 实录 60.8 和 108.3 秒，配方与失电警报出现在同一位置。量子化工厂标在主机上方，避开偏心的反应罐。 */
export const signHeight = (n: Entity) => (n.item === 2317 ? 4.15 : Math.max(0.38, footprint(n).y))
/** 模型尚未到达或大批量选中时，按真实多段建造盒绘制，不能把偏心建筑第一段挪到原点。 */
function placeholders(pool: InstancePool, art: Palette, o: Entity, paint: T.Material, shadow: boolean, order: number) {
  for (const {center, axes, size} of boxes(o)) {
    const m = new T.Matrix4().makeBasis(axes[0], axes[1], axes[2].clone().negate()).setPosition(center)
    m.scale(
      size
        .clone()
        .multiplyScalar(2)
        .addScalar(order === 4 ? 0.04 : 0),
    )
    pool.put(o.id, art.cube, paint, m, shadow, order)
  }
}
/** 近景延迟模型按需载入，远景降低几何开销，二者都从同一原型读轮廓。 */
function building(pool: InstancePool, art: Palette, o: Entity, lod: number, flags: number, ghost?: number): void {
  const enhanced = !!(flags & Detail)
  const key = modelKey(o)
  const tower = o.item === 2202 && (!ghost || ghost === removalTint) ? art.towers.get(o.id) : undefined
  const entry = tower ?? (key ? art.library.get(key) : null)
  if (!entry?.geometry || !entry.parts.length) {
    const paint = ghost ? art.ghost(ghost) : art.metal(o.item >= 2201 && o.item < 2300 ? 0x78a7a3 : 0x366a86)
    placeholders(pool, art, o, paint, !ghost && enhanced, ghost ? 3 : 0)
    return
  }
  const m = prefabMatrix(o)
  if (lod === 2 && !ghost) {
    const paint = art.variants.sheet(entry, art.material(entry, flags))
    if (paint) {
      pool.put(o.id, 'sheet', paint, m)
      return
    }
  }
  const geo = lod && !ghost ? (art.variants.simplified(entry)?.geo ?? entry.geometry) : entry.geometry
  if (ghost) pool.put(o.id, art.preview(entry, geo), art.ghost(ghost, true), m, false, 3)
  else {
    pool.put(o.id, geo, art.material(entry, flags), m, enhanced)
    if (!lod && enhanced) art.variants.shade(entry)
  }
  if (o.item === 2202 && !ghost && !lod && enhanced && !(flags & Unpowered)) {
    pool.put(o.id, art.ball, art.corona(true), scaleAt(o, 3.03, 0.64, 1.39, 0.64))
  }
  if (o.item === 2210 && !ghost && lod < 2 && !(flags & Unpowered) && !needsFuel(o)) {
    pool.put(o.id, art.ball, art.star(!!(flags & Motion)), modelMatrix(o, 0, 1.94 * CELL, 4.32 * CELL))
    if (enhanced) pool.put(o.id, art.ball, art.corona(), modelMatrix(o, 0, 3.36 * CELL, 4.32 * CELL))
  }
}
// =============== 球面传送带 ===============
// 完成后的高架段只保留带面。每个真实端点只有一个圆头，弯道不再叠加水平圆盘。
const beltCenter = (n: Entity) => world(n, 0.13 + 0.31 * Math.abs(Math.sin(n.tilt * DEG)))
function conveyor(
  pool: InstancePool,
  art: Palette,
  n: Entity,
  lookup: Lookup,
  lod: number,
  flags: number,
  ghost?: number,
  links?: ReadonlySet<number>,
  tone?: HighlightTone | 'anchor',
): void {
  const flat = lod > 0 && !ghost
  const mate = n.output && lookup.get(n.output.id)
  const source = n.input && lookup.get(n.input.id)
  const outlet = mate && n.output && !isBelt(mate) ? endpoint(mate, n.output.slot, true) : undefined
  const inlet = source && n.input && !isBelt(source) ? endpoint(source, n.input.slot, true) : undefined
  const color = stripes[n.item - 2001]
  const signal = tone === 'remove' || tone === 'upgrade' || tone === 'downgrade'
  const paint = signal
    ? art.editBelt(n.item)
    : tone === 'anchor'
      ? art.ink(0x02dfff, 0.86)
      : tone
        ? art.highlight(tone)
        : ghost
          ? art.ghost(ghost)
          : lod === 2
            ? art.ink(color)
            : flat
              ? art.beltFace(n.item, flags)
              : art.belt(n.item, flags)
  const order = tone === 'anchor' ? 2 : tone ? 4 : ghost ? 3 : 0
  const width = tone ? 0.868 : 0.84,
    height = tone ? 0.209 : 0.19
  const cast = !order && !flat && !!(flags & Detail) && n.h > 0
  const p = beltCenter(n)
  let prev: Entity | undefined
  const extras: Entity[] = []
  if (links)
    for (const key of links) {
      const entry = lookup.get(key)
      if (!entry || !isBelt(entry) || entry.output?.id !== n.id) continue
      if (prev || inlet) extras.push(entry)
      else prev = entry
    }
  const before = inlet ? world(inlet, 0.13) : prev ? beltCenter(prev).lerp(p, 0.5) : undefined
  const after = outlet ? world(outlet, 0.13) : mate && isBelt(mate) ? beltCenter(mate).lerp(p, 0.5) : undefined
  const begin = prev ? (prev.tilt + n.tilt) * 0.5 : n.tilt
  const end = mate && isBelt(mate) ? (mate.tilt + n.tilt) * 0.5 : n.tilt
  const straight = (a: T.Vector3, b: T.Vector3, tilt: number) => {
    const m = bar(a, b, width, height, tilt, n)
    if (flat) m.scale(v(1, 1, 1.05))
    pool.put(n.id, flat ? art.plate : art.cube, paint, m, cast, order)
  }
  if (flat) {
    const top = tone ? 0.109 : 0.093
    p.setLength(p.length() + top)
    if (before) before.setLength(before.length() + top)
    if (after) after.setLength(after.length() + top)
  }
  // 只有垂直段需要显式的横向基。两侧坡肩使用同一带宽方向。
  const lateral = () => {
    const ref = prev && sameColumn(prev, n) ? prev : mate && sameColumn(n, mate) ? n : undefined
    return ref ? frame(ref, ref.yaw).right.negate() : undefined
  }
  const split = extras.length > 0
  // 单端带头有一段直边。延伸量受当地半格限制，同层相邻但未接通的带头之间保留缺口。
  const free = before ?? after
  if (free && !split && !(before && after) && Math.abs(free.lengthSq() - p.lengthSq()) < 6) {
    const direction = p.clone().sub(free)
    const extra = clamp(direction.length() - width / 2 - 0.042, 0, 0.21)
    if (extra) p.addScaledVector(direction.normalize(), extra)
  }
  if (before && after && !split) {
    const incoming = p.clone().sub(before).normalize(),
      outgoing = after.clone().sub(p).normalize()
    const dot = incoming.dot(outgoing)
    if (!flat && dot > -0.925 && (dot < 0.9997 || begin !== n.tilt || end !== n.tilt))
      pool.put(
        n.id,
        art.cube,
        paint,
        new BeltCurve(before, p, after, begin, n.tilt, end, width, height, lateral()),
        cast,
        order,
      )
    else if (dot < 0.92) {
      straight(before, p, begin)
      straight(p, after, end)
    } else straight(before, after, n.tilt)
  } else {
    const half = (a: T.Vector3, b: T.Vector3, t1: number, t2: number) => {
      if (!flat && t1 !== t2)
        pool.put(
          n.id,
          art.cube,
          paint,
          new BeltCurve(a, a.clone().lerp(b, 0.5), b, t1, (t1 + t2) * 0.5, t2, width, height, lateral()),
          cast,
          order,
        )
      else straight(a, b, t1)
    }
    if (before) half(before, p, begin, n.tilt)
    if (after) half(p, after, n.tilt, end)
    for (const item of extras) half(beltCenter(item).lerp(p, 0.5), p, (item.tilt + n.tilt) / 2, n.tilt)
    if (!before && !after && flat) {
      const axis = frame(n, n.yaw).north
      straight(p.clone().addScaledVector(axis, -0.35), p.clone().addScaledVector(axis, 0.35), n.tilt)
    }
  }
  if (flat || (before && after && !split)) return
  const direction = after ? after.clone().sub(p) : before ? p.clone().sub(before) : frame(n, n.yaw).north
  const forward = direction.normalize().multiplyScalar(width)
  const cap = bar(p, p.clone().add(forward), width, height - 0.008, n.tilt).setPosition(p)
  pool.put(n.id, art.cap, order ? paint : art.beltCap(n.item, !!(flags & Detail)), cap, cast, order)
}

// 高亮与建好的带段共用同一条曲线和圆头，点到起点时不会多一个方形底座。
export function drawBeltAnchor(
  pool: InstancePool,
  art: Palette,
  n: Entity,
  lookup: Lookup,
  links?: ReadonlySet<number>,
) {
  conveyor(pool, art, n, lookup, 0, 0, undefined, links, 'anchor')
}

/** 端点由球面槽位确定，第三基向量保存真实跨度，不再随格数整体拉长机身。 */
function drawSorterBody(
  pool: InstancePool,
  art: Palette,
  n: Entity,
  a: Slot,
  b: Slot,
  lod: number,
  flags: number,
  ghost?: number,
  tone?: HighlightTone,
): void {
  const entry = !lod ? art.library.get(modelKey(n)) : undefined
  if (entry?.geometry && entry.parts.length) {
    prepareMechanism(entry)
    const geo = ghost ? art.preview(entry, entry.geometry) : entry.geometry
    const m = bar(world(a, 0.035), world(b, 0.035), CELL, CELL)
    const ends = Number(a.slot < 0) + 2 * Number(b.slot < 0)
    const speed = trips(n)
    pool.put(n.id, geo, art.sorter(entry, flags, speed, ends, ghost, tone), m, false, tone ? 4 : ghost ? 3 : 0)
    if (tone === 'hover' && art.canOutline) {
      const ink = art.sorter(entry, flags, speed, ends, undefined, tone, true)
      for (let i = 0; i < outlineSteps; i++) pool.put(n.id, geo, ink, m, false, 5)
    }
    return
  }
  const paint = tone ? art.highlight(tone) : ghost ? art.ghost(ghost) : art.metal(0x547794)
  pool.put(n.id, art.cube, paint, bar(world(a, 0.82), world(b, 0.82), 0.16, 0.12), false, tone ? 4 : ghost ? 3 : 0)
}
function sorter(
  pool: InstancePool,
  art: Palette,
  n: Entity,
  lookup: Lookup,
  lod: number,
  flags: number,
  ghost?: number,
): void {
  const pins = armEnds(n, lookup)
  if (!pins) {
    building(pool, art, n, lod, flags, ghost)
    return
  }
  const [a, b] = pins
  drawSorterBody(pool, art, n, a, b, lod, flags, ghost)
  if (lod > 0 || ghost || !(flags & Hint)) return
  const p = world(a, 0.16),
    q = world(b, 0.16)
  const axis = q.clone().sub(p).normalize()
  const side = v().crossVectors(normal(n), axis).normalize()
  const up = v().crossVectors(axis, side)
  const color = 0x05dffd
  // 近景的落点与物流方向是建造标记。逐格画短箭头，不随分拣臂拉长，也不被伸缩模型或带面遮住。
  const marker = art.ink(color, 0.98, true)
  const arrow = art.ink(0x9fe4ff, 0.98, true)
  const span = Math.min(3, Math.max(1, Math.round(n.params[0] || 1)))
  const step = Math.min(0.255, p.distanceTo(q) / (span * 3))
  for (let i = 0; i < span; i++) {
    const mid = p
      .clone()
      .lerp(q, (i + 0.5) / span)
      .addScaledVector(up, 0.18)
    const tip = mid.clone().addScaledVector(axis, step * 0.6)
    const start = mid.addScaledVector(axis, -step * 0.6)
    for (const k of [-1, 1])
      pool.put(n.id, art.cube, arrow, bar(start.clone().addScaledVector(side, k * step), tip, 0.079, 0.044), false, 4)
  }
  for (const pin of pins) {
    if (pin.slot < 0 || (a.slot >= 0 && b.slot >= 0))
      pool.put(n.id, art.portRing, marker, modelMatrix(pin, 0, beltRing.radius, beltRing.lift), false, 4)
  }
}
export function drawEntity(
  pool: InstancePool,
  art: Palette,
  n: Entity,
  lookup: Lookup,
  lod: number,
  ghost?: number,
  links?: ReadonlySet<number>,
  flags = Hint,
): void {
  if (isBelt(n)) conveyor(pool, art, n, lookup, lod, flags, ghost, links)
  else if (isArm(n)) sorter(pool, art, n, lookup, lod, flags, ghost)
  else building(pool, art, n, lod, flags, ghost)
}

// =============== 选中与悬停建筑本体高亮 ===============
// 说明：沿用与正式模型一致的球面矩阵、LOD 几何、传送带轨迹和分拣臂连杆，在建筑本体上叠加戴森球风格高亮外壳。
// 边界：海量批量选中（dense）时建筑退回精确碰撞盒体块、传送带退回贴面带条，兼顾可读性与帧率。
function highlightBuilding(
  pool: InstancePool,
  art: Palette,
  o: Entity,
  lod: number,
  tone: HighlightTone,
  moving: boolean,
  dense: boolean,
): void {
  const key = modelKey(o)
  const entry = !dense && key ? ((o.item === 2202 ? art.towers.get(o.id) : undefined) ?? art.library.get(key)) : null
  if (!entry?.geometry || !entry.parts.length) {
    placeholders(pool, art, o, art.highlight(tone), false, 4)
    return
  }
  const geo = lod ? (art.variants.simplified(entry)?.geo ?? entry.geometry) : entry.geometry
  pool.put(
    o.id,
    geo,
    art.highlightParts(entry, tone, moving && lod < 2 && geo.hasAttribute('aMotion')),
    prefabMatrix(o),
    false,
    4,
  )
}

export function drawHighlight(
  pool: InstancePool,
  art: Palette,
  n: Entity,
  lookup: Lookup,
  lod: number,
  tone: HighlightTone,
  links?: ReadonlySet<number>,
  moving = false,
  dense = false,
): void {
  if (isBelt(n))
    conveyor(pool, art, n, lookup, dense ? 1 : lod, 0, undefined, links, tone === 'hover' ? 'anchor' : tone)
  else if (isArm(n)) {
    const pins = armEnds(n, lookup)
    if (pins) drawSorterBody(pool, art, n, pins[0], pins[1], dense ? 2 : lod, moving ? Motion : 0, undefined, tone)
    else highlightBuilding(pool, art, n, lod, tone, false, dense)
  } else highlightBuilding(pool, art, n, lod, tone, moving, dense)
}

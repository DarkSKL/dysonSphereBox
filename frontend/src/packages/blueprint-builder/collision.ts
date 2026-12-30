import {Frustum, Quaternion, Ray, Sphere, Vector3} from 'three'
import {DEG, frame, inBasis, nativeWorld, RADIUS, squared32, world} from './planet'
import {beltPath, beltRadius, crossing, intrudes, type BeltPath} from './clearance'
import {geometry, isArm, isBelt, isStation, label, modelIds} from './catalog'
import type {Entity} from './types'

// =============== 原生蓝图同批密铺 ===============
// 一个工程最多保留一套原生编号。粘贴副本分配新批次，避免把不同地区先后施工的带段当作同一次粘贴。
export const pasteGroup = (node: Entity) => node.pasteGroup ?? (node.original ? 0 : undefined)

// 对齐盒子 denseSpatialConflict 和 packingShapesConflict。带点保留 0.35 米净距，防止意外并线。
// 同批分拣器仍彼此检查拉伸盒，流速监测器等专用净空也保留。手工铺带和外部建筑始终按普通规则检查。
function packedPair(node: Entity, other: Entity): boolean {
  const group = pasteGroup(node)
  if (group == null || group !== pasteGroup(other)) return false
  if (node.model !== modelIds[node.item] || other.model !== modelIds[other.item]) return false
  if (isBelt(node) && isBelt(other)) return true
  if (isArm(node) === isArm(other)) return false
  const device = isArm(node) ? other : node
  return ![2030, 2020, 2313].includes(device.item)
}

// =============== 球面有向盒 ===============
// 与 placement.Box 及 surfaceColliderBox 同序旋转预制件局部轴。包围盒仅负责粗筛，窄相位使用两组三轴及九个叉积轴。
export interface Body {
  center: Vector3
  axes: [Vector3, Vector3, Vector3]
  size: Vector3
  radius: Vector3
  track?: BeltPath
}
const axes: Body['axes'] = [new Vector3(1, 0, 0), new Vector3(0, 1, 0), new Vector3(0, 0, 1)]
function body(center: Vector3, basis: Body['axes'], size: Vector3): Body {
  const r = new Vector3()
  for (let i = 0; i < 3; i++) {
    const v = basis[i],
      half = size.getComponent(i)
    r.x += Math.abs(v.x) * half
    r.y += Math.abs(v.y) * half
    r.z += Math.abs(v.z) * half
  }
  return {center, axes: basis, size, radius: r}
}

/** 伸缩件不套用收起时的模型盒。端点间建立随坡度与朝向变化的长盒，窄相位排除自身挂接对象。 */
export function spanBox(a: Vector3, b: Vector3, width: number, thickness: number): Body {
  const center = a.clone().lerp(b, 0.5)
  const z = b.clone().sub(a)
  const half = z.length() / 2
  if (half < 1e-6) return body(center, axes, new Vector3(width, thickness, width))
  z.normalize()
  const x = new Vector3().crossVectors(center, z)
  if (x.lengthSq() < 1e-10) x.crossVectors(Math.abs(z.x) < 0.8 ? axes[0] : axes[1], z)
  x.normalize()
  return body(center, [x, new Vector3().crossVectors(z, x).normalize(), z], new Vector3(width, thickness, half))
}
/** 伸出带段的长盒参与空间索引和射线拾取，实际净空由带面中心线及节点球复核。 */
export function beltHull(node: Entity, next?: Entity, prev?: Entity): Body[] {
  const path = beltPath(node, next, prev)
  const r = beltRadius
  const start = body(path.a, axes, new Vector3(r, r, r))
  start.track = path
  const result = [start]
  if (next) {
    const segment = spanBox(path.a, path.b, r, r)
    segment.radius.addScalar(r)
    result.push(segment)
  }
  return result
}

/** 按盒子分拣器预检的拉伸方式重建原型。接带的一端向外延伸，接机器的一端缩进，避免吃掉相邻槽。 */
export function armHull(node: Entity, a: Vector3, b: Vector3, beltStart: boolean, beltEnd: boolean): Body[] {
  const length = a.distanceTo(b)
  const base = spanBox(a, b, 0.26, 0.15)
  if (length < 1e-6) return [base]
  const shapes = geometry(node)?.buildColliders
  if (!shapes?.length) return [base]
  return shapes.map(({pos, ext, q}) => {
    const center = base.center
      .clone()
      .addScaledVector(base.axes[0], pos[0])
      .addScaledVector(base.axes[1], pos[1])
      .addScaledVector(base.axes[2], pos[2] + 0.35 * (Number(beltEnd) - Number(beltStart)))
    const half = Math.max(0.1, ext[2] + length * 0.5 - 0.5 + 0.35 * (Number(beltStart) + Number(beltEnd)))
    const rot = new Quaternion().fromArray(q)
    const axis = (v: Vector3) => {
      const local = v.clone().applyQuaternion(rot)
      return base.axes[0]
        .clone()
        .multiplyScalar(local.x)
        .addScaledVector(base.axes[1], local.y)
        .addScaledVector(base.axes[2], local.z)
    }
    return body(center, [axis(axes[0]), axis(axes[1]), axis(axes[2])], new Vector3(ext[0], ext[1], half))
  })
}

export function boxes(node: Entity): Body[] {
  if (isBelt(node)) return beltHull(node)
  const here = nativeWorld(node)
  const shape = geometry(node)
  if (!shape) return [body(here, axes, new Vector3(0.62, 0.62, 0.62))]
  const up = here.clone().normalize()
  // 极轴没有唯一的东方，退回工具选定的经线。其他地点按最终静态位置构建切平面。
  const right = Math.hypot(up.x, up.y) < 1e-4 ? frame(node).right : new Vector3(up.y, -up.x, 0).normalize()
  right.applyAxisAngle(up, -Math.fround(node.yaw) * DEG)
  const f = {up, right, north: new Vector3().crossVectors(up, right)}
  return shape.buildColliders.map(({pos, ext, q}) => {
    const quat = new Quaternion(Math.fround(q[0]), Math.fround(q[1]), Math.fround(q[2]), Math.fround(q[3]))
    const axis = (v: Vector3) => {
      const local = v.clone().applyQuaternion(quat)
      return inBasis(f, local.x, local.y, local.z)
    }
    return body(
      here.clone().add(inBasis(f, Math.fround(pos[0]), Math.fround(pos[1]), Math.fround(pos[2]))),
      [axis(axes[0]), axis(axes[1]), axis(axes[2])],
      new Vector3(Math.fround(ext[0]), Math.fround(ext[1]), Math.fround(ext[2])),
    )
  })
}
const delta = new Vector3(),
  cross = new Vector3()
export function overlaps(a: Body, b: Body): boolean {
  delta.subVectors(a.center, b.center)
  if (
    Math.abs(delta.x) > a.radius.x + b.radius.x ||
    Math.abs(delta.y) > a.radius.y + b.radius.y ||
    Math.abs(delta.z) > a.radius.z + b.radius.z
  )
    return false
  const apart = (axis: Vector3): boolean => {
    const x = Math.abs(axis.dot(a.axes[0])) * a.size.x + Math.abs(axis.dot(b.axes[0])) * b.size.x
    const y = Math.abs(axis.dot(a.axes[1])) * a.size.y + Math.abs(axis.dot(b.axes[1])) * b.size.y
    const z = Math.abs(axis.dot(a.axes[2])) * a.size.z + Math.abs(axis.dot(b.axes[2])) * b.size.z
    return Math.abs(delta.dot(axis)) >= x + y + z
  }
  for (let i = 0; i < 3; i++) if (apart(a.axes[i]) || apart(b.axes[i])) return false
  for (const u of a.axes)
    for (const v of b.axes) {
      cross.crossVectors(u, v)
      if (cross.lengthSq() >= 1e-20 && apart(cross)) return false
    }
  return true
}

/** 在局部轴上求射线交段。用作高塔、斜坡和小分拣器的拾取代理，避免逐三角形扫描 GLB。 */
export function rayDistance(ray: Ray, box: Body, padding = 0): number {
  let start = 0,
    end = Infinity
  delta.subVectors(box.center, ray.origin)
  for (let i = 0; i < 3; i++) {
    const axis = box.axes[i],
      d = delta.dot(axis),
      slope = ray.direction.dot(axis)
    const r = box.size.getComponent(i) + padding
    if (Math.abs(slope) < 1e-8) {
      if (Math.abs(d) > r) return Infinity
      continue
    }
    const a = (d - r) / slope,
      b = (d + r) / slope
    start = Math.max(start, Math.min(a, b))
    end = Math.min(end, Math.max(a, b))
    if (start > end) return Infinity
  }
  return start
}

// =============== 带上设备 ===============
// 流速监测器只允许宿主及其输入段接入。喷涂机有两条不同方向和高度的通道，
// 用原型给出的局部中心、方向和有效长度判断，其他带段仍执行正常的盒碰撞检查。
export function inChannel(belt: Entity, device: Entity): boolean {
  if (device.item === 2030)
    return device.parent === belt.id || (device.parent != null && belt.output?.id === device.parent)
  if (device.item !== 2313) return false
  const g = geometry(device)?.prefabGeometry
  if (!g?.addonAreaColPoses || !g.addonAreaSize || !g.addonAreaPoses) return false
  const basis = frame(device, device.yaw)
  const local = world(belt).sub(world(device))
  const point = new Vector3(local.dot(basis.right), local.dot(basis.up), local.dot(basis.north))
  const forward = frame(belt, belt.yaw).north
  for (const [i, joint] of g.addonAreaColPoses.entries()) {
    const direction = new Vector3(0, 0, 1).applyQuaternion(new Quaternion().fromArray(joint.rotation))
    const length = g.addonAreaSize[i][2] * 3
    const delta = point.clone().sub(new Vector3().fromArray(joint.position))
    delta.addScaledVector(direction, -Math.max(-length, Math.min(length, delta.dot(direction))))
    const middle = new Vector3().fromArray(g.addonAreaPoses[i].position)
    if (point.distanceToSquared(middle) >= 0.05 && delta.lengthSq() >= 0.09) continue
    const axis = inBasis(basis, direction.x, direction.y, direction.z)
    if (Math.abs(forward.dot(axis)) > 0.95 || !belt.output) return true
  }
  return false
}

// =============== 世界空间索引 ===============
// 三维分桶覆盖真实盒的全部外包范围。跨经度、不同纬圈和极点附近的相邻物体共享相同的三维邻域。
const powerNode = (item: number): boolean => item >= 2201 && item <= 2213
function powerLimit(a: number, b: number): number {
  if ((a === 2206 || a === 2207) && (b === 2206 || b === 2207)) return 0
  if (a === 2203 && b === 2203) return 10.5
  if (a === 2213 && b === 2213) return 12
  return 3.5
}
const edge = 6
const hash = (x: number, y: number, z: number): number => (x + 192) * 262144 + (y + 192) * 512 + z + 192
function visitKeys(c: Vector3, r: Vector3, visit: (key: number) => void): void {
  const maxX = Math.floor((c.x + r.x) / edge),
    maxY = Math.floor((c.y + r.y) / edge),
    maxZ = Math.floor((c.z + r.z) / edge)
  for (let x = Math.floor((c.x - r.x) / edge); x <= maxX; x++)
    for (let y = Math.floor((c.y - r.y) / edge); y <= maxY; y++)
      for (let z = Math.floor((c.z - r.z) / edge); z <= maxZ; z++) visit(hash(x, y, z))
}
export type VisualPick = (ray: Ray, limit: number, ignore?: number) => number | undefined
export interface Entry {
  node: Entity
  center: Vector3
  boxes: Body[]
  tile: number
  extent: number
}
interface Tile {
  sphere: Sphere
  members: Set<number>
}
const tileEdge = 22
export class Spatial {
  readonly entries = new Map<number, Entry>()
  private readonly bins = new Map<number, Set<number>>()
  private readonly tiles = new Map<number, Tile>()
  private readonly stations = new Set<number>()
  private readonly powers = new Set<number>()
  remove(id: number): void {
    const entry = this.entries.get(id)
    if (!entry) return
    for (const b of entry.boxes)
      visitKeys(b.center, b.radius, (key) => {
        const bucket = this.bins.get(key)
        bucket?.delete(id)
        if (!bucket?.size) this.bins.delete(key)
      })
    const tile = this.tiles.get(entry.tile)
    tile?.members.delete(id)
    if (!tile?.members.size) this.tiles.delete(entry.tile)
    this.stations.delete(id)
    this.powers.delete(id)
    this.entries.delete(id)
  }
  add(node: Entity, hull = boxes(node)): void {
    const id = node.id
    this.remove(id)
    const center = nativeWorld(node)
    const x = Math.floor(center.x / tileEdge),
      y = Math.floor(center.y / tileEdge),
      z = Math.floor(center.z / tileEdge)
    const key = hash(x, y, z)
    let tile = this.tiles.get(key)
    if (!tile) {
      const mid = new Vector3(x + 0.5, y + 0.5, z + 0.5).multiplyScalar(tileEdge)
      this.tiles.set(key, (tile = {sphere: new Sphere(mid, 0), members: new Set()}))
    }
    tile.members.add(id)
    let extent = 1
    for (const box of hull) extent = Math.max(extent, box.center.distanceTo(center) + box.size.length())
    tile.sphere.radius = Math.max(tile.sphere.radius, center.distanceTo(tile.sphere.center) + extent)
    this.entries.set(id, {node, center, boxes: hull, tile: key, extent})
    if (isStation(node)) this.stations.add(id)
    if (powerNode(node.item)) this.powers.add(id)
    for (const b of hull)
      visitKeys(b.center, b.radius, (key) => {
        let bucket = this.bins.get(key)
        if (!bucket) this.bins.set(key, (bucket = new Set()))
        bucket.add(id)
      })
  }
  /** 给顶冠、悬臂等超出施工盒的可见部分扩大视锥粗筛范围，保留原来的放置盒与空间分桶。 */
  expandView(id: number, extent: number): void {
    const entry = this.entries.get(id)
    if (!entry || extent <= entry.extent) return
    entry.extent = extent
    const tile = this.tiles.get(entry.tile)!
    tile.sphere.radius = Math.max(tile.sphere.radius, entry.center.distanceTo(tile.sphere.center) + extent)
  }
  /** 先以较大区块裁掉整个背面和屏外，再对少量相邻区做单体测试。 */
  visible(frustum: Frustum, eye: Vector3): Entry[] {
    const result: Entry[] = []
    const probe = new Sphere(),
      eyeLength = eye.length(),
      horizon = RADIUS * RADIUS
    for (const {sphere, members} of this.tiles.values()) {
      if (eye.dot(sphere.center) < horizon - eyeLength * (sphere.radius + 2) || !frustum.intersectsSphere(sphere))
        continue
      for (const id of members) {
        const entry = this.entries.get(id)!
        if (eye.dot(entry.center) < horizon - eyeLength * (entry.extent + 2)) continue
        probe.set(entry.center, entry.extent + 0.9)
        if (frustum.intersectsSphere(probe)) result.push(entry)
      }
    }
    return result
  }
  private collect(c: Vector3, r: Vector3, result: Set<number>): void {
    visitKeys(c, r, (key) => {
      const bucket = this.bins.get(key)
      if (bucket) for (const id of bucket) result.add(id)
    })
  }
  near(c: Vector3, meters: number): Entry[] {
    const ids = new Set<number>()
    if (meters > 55)
      return Array.from(this.entries.values()).filter((e) => e.center.distanceToSquared(c) <= (meters + 16) ** 2)
    this.collect(c, new Vector3(meters, meters, meters), ids)
    return Array.from(ids, (id) => this.entries.get(id)!)
  }
  /** 沿射线穿过近地带。只检索相交分桶，距离上限取白模星球最近交点，背面不得穿透选择。 */
  pick(
    ray: Ray,
    limit: number,
    padding: number,
    accept?: (n: Entity) => boolean,
    visual?: VisualPick,
  ): Entity | undefined {
    if (!this.entries.size || !Number.isFinite(limit)) return
    const ids = new Set<number>(),
      r = new Vector3(2.6, 2.6, 2.6),
      p = new Vector3()
    let best = limit + 0.2,
      node: Entity | undefined
    const start = Math.max(0, ray.origin.length() - 304)
    for (let t = start; t <= limit + 2; t += 4) this.collect(ray.at(t, p), r, ids)
    for (const id of ids) {
      const entry = this.entries.get(id)!
      if (accept && !accept(entry.node)) continue
      for (const b of entry.boxes) {
        const d = rayDistance(ray, b, isArm(entry.node) ? padding : isBelt(entry.node) ? 0.09 : 0)
        if (d < best) {
          best = d
          node = entry.node
        }
      }
    }
    const outside = visual?.(ray, best, node?.id)
    if (outside != null) {
      const candidate = this.entries.get(outside)?.node
      if (candidate && (!accept || accept(candidate))) return candidate
    }
    // 桥接长盒覆盖两个端点。光标在接缝处时，以可见带面的最近中心决定带头、带尾或分拣锚点。
    if (node && isBelt(node)) {
      let closest = ray.distanceSqToPoint(world(node, 0.18))
      const base = node
      for (const id of ids) {
        const other = this.entries.get(id)?.node
        if (!other || !isBelt(other) || (base.output?.id !== id && other.output?.id !== base.id)) continue
        const pos = world(other, 0.18)
        const distance = ray.distanceSqToPoint(pos)
        if (distance < closest && pos.distanceTo(ray.origin) < best + 2) {
          node = other
          closest = distance
        }
      }
    }
    return node
  }
  private shortConnection(node: Entity, device: Entity, path: BeltPath): boolean {
    for (const side of ['input', 'output'] as const) {
      let current: Entity | undefined = node
      let segment: BeltPath | undefined = path
      for (let i = 0; i < 3; i++) {
        // 游戏蓝图仅在上游带存储连接，向输入端查找时补上由输出关系推导的反向边。
        const ref: number | undefined = (side === 'input' ? segment?.previous : undefined) ?? current?.[side]?.id
        if (ref == null) break
        if (ref === device.id) return true
        const entry: Entry | undefined = this.entries.get(ref)
        current = entry?.node
        if (!isBelt(current)) break
        segment = entry?.boxes[0]?.track
      }
    }
    return false
  }
  /** 每个候选同时检查原型盒和额外约束。物流塔间距按球心世界坐标的弦长比较，不能用格数代替。 */
  conflict(node: Entity, hull = boxes(node), ignore?: ReadonlySet<number>, checkBatch = false): string {
    const p = nativeWorld(node)
    const ids = new Set<number>()
    for (const b of hull) this.collect(b.center, b.radius, ids)
    const tower = isStation(node)
    if (tower && this.stations.size) {
      const r = new Vector3(29, 29, 29)
      this.collect(p, r, ids)
    }
    const power = powerNode(node.item)
    if (power && this.powers.size) this.collect(p, new Vector3(12, 12, 12), ids)
    for (const id of ids) {
      if (id === node.id || ignore?.has(id)) continue
      const entry = this.entries.get(id)!
      const other = entry.node
      if (node.parent === id || other.parent === node.id) continue
      if (checkBatch && packedPair(node, other)) {
        if (isBelt(node) && isBelt(other) && p.distanceToSquared(entry.center) < 0.35 * 0.35)
          return '密铺带点间距不足 0.35 米'
        continue
      }
      if (
        (isBelt(node) || isBelt(other)) &&
        (node.input?.id === id || node.output?.id === id || other.input?.id === node.id || other.output?.id === node.id)
      )
        continue
      if (tower && isStation(other)) {
        const min = node.item === 2104 || other.item === 2104 ? 29 : 15
        if (squared32(p, entry.center) < min * min) return '物流塔间距不足 ' + min + ' 米'
      }
      if (power && this.powers.has(id)) {
        const min = powerLimit(node.item, other.item)
        if (squared32(p, entry.center) < min * min) return '电力设施间距不足 ' + min + ' 米'
      }
      if (isArm(node) && (node.input?.id === id || node.output?.id === id)) continue
      if (isArm(other) && (other.input?.id === node.id || other.output?.id === node.id)) continue
      const a = hull[0]?.track,
        b = entry.boxes[0]?.track
      if (a && b) {
        if (!crossing(a, b)) continue
      } else if ((a || b) && !isArm(node) && !isArm(other)) {
        const lane = a ? node : other,
          device = a ? other : node
        const line = a ?? b!
        const shapes = a ? entry.boxes : hull
        if (!shapes.some((box) => intrudes(line, box)) || inChannel(lane, device)) continue
        // 仅允许顺着同一方向的短接头进入本机。分流器依靠选定端口直接连接，不继承普通机器的多跳例外。
        if (device.item !== 2020 && this.shortConnection(lane, device, line)) continue
      } else if (!hull.some((left) => entry.boxes.some((right) => overlaps(left, right)))) continue
      return '与' + label(other) + '碰撞'
    }
    return ''
  }
}

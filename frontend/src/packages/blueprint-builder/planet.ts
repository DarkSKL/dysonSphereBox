import {Matrix4, Quaternion, Vector3} from 'three'
import type {Site} from './types'

// =============== 星球与纬带 ===============
// 单位是米。分段表、纬线边界取 helper/blueprint/build/geometry/grid.go 的 Vanilla200。
// 右手渲染坐标以 +Y 指向零经度的赤道，北极在 -Z。Go 世界坐标 (X,Y,Z) 在此对应 (X,-Z,-Y)。
export const RADIUS = 200.2
export const LAYER = 1.3333333
export const RAD = (2 * Math.PI) / 1000
export const CELL = RADIUS * RAD
export const DEG = Math.PI / 180
export const clamp = (n: number, a: number, b: number): number => Math.min(b, Math.max(a, n))
export const mod = (n: number, cycle: number): number => ((n % cycle) + cycle) % cycle
export const wrap = (x: number): number => (x >= -500 && x < 500 ? x : mod(x + 500, 1000) - 500)
export const angleDelta = (a: number, b: number): number => mod(b - a + 180, 360) - 180
const thresholds = [0, 7, 15, 19, 27, 39, 53, 72, 90, 113, 139, 176, 220]
const values = [1, 4, 8, 16, 20, 32, 40, 60, 80, 100, 120, 160, 200]
export const ringTable = Float32Array.from({length: 50}, (_, band) => {
  const n = Math.ceil(Math.abs(Math.cos(((band / 50) * Math.PI) / 2)) * 200)
  return values[thresholds.findIndex((max) => n <= max)] * 5
})

/** 每一整圈的细格数，正负半球共用同一带表。极点保留所在带的编码尺度，空间索引只保留一个落点。 */
export const cells = (y: number): number => ringTable[clamp(Math.floor((Math.round(Math.abs(y)) - 1) / 5), 0, 49)]
export const pitchX = (y: number): number => 1000 / cells(y)
export const rowMeters = (y: number): number => CELL * pitchX(y) * Math.cos(y * RAD)
export const pole = (y: number): boolean => Math.abs(y) >= 250 - 1e-7
export const point = (x = 0, y = 0, h = 0): Site => ({x, y, h})

/** 跨过极点的拖移继续走向对面经线，避免把极区所有点挤在最高一行。 */
export function fold(x: number, y: number, h = 0): Site {
  if (Math.abs(y) > 250) {
    const signed = wrap(y)
    y = signed
    if (Math.abs(signed) > 250) {
      y = Math.sign(signed) * 500 - signed
      x += 500
    }
  }
  return {x: wrap(x), y, h}
}
export function snap(p: Site): Site {
  const {x, y, h} = fold(p.x, Math.round(p.y), p.h)
  return {x: pole(y) ? 0 : wrap(Math.round(x / pitchX(y)) * pitchX(y)), y, h}
}
export function offset(p: Site, east: number, north: number, h = p.h): Site {
  return snap(fold(p.x + east * pitchX(p.y), p.y + north, h))
}
export function gridKey(p: Site): string {
  return [pole(p.y) ? 0 : Math.round(wrap(p.x) * 1e4), Math.round(p.y * 1e4), Math.round(p.h * 1e4)].join(':')
}
export function coords(p: Pick<Site, 'x' | 'y'>): string {
  const lat = Math.abs(p.y * 0.36).toFixed(2)
  const lon = Math.abs(wrap(p.x) * 0.36).toFixed(2)
  return lat + '° ' + (p.y < 0 ? 'S' : 'N') + '　' + lon + '° ' + (wrap(p.x) < 0 ? 'W' : 'E')
}

// =============== 局部姿态与端点 ===============
// 地面中心、模型、所有碰撞盒和相机使用同一径向。吸附后不把相隔一格的点误当作固定米数。
export function normal(p: Pick<Site, 'x' | 'y'>, out = new Vector3()): Vector3 {
  const c = Math.cos(p.y * RAD)
  return out.set(Math.sin(p.x * RAD) * c, Math.cos(p.x * RAD) * c, -Math.sin(p.y * RAD))
}
export function world(p: Site, lift = 0, out = new Vector3()): Vector3 {
  return normal(p, out).multiplyScalar(RADIUS + p.h * LAYER + lift)
}
// 游戏静态几何先把角度和半径舍入为 float32，再逐项相乘。渲染相机和重复转移仍用双精度避免累积抖动。
const single = Math.fround
export function nativeWorld(p: Site): Vector3 {
  return world32(p, true)
}
function world32(p: Site, joinPoles: boolean): Vector3 {
  const lon = single(p.x * RAD),
    lat = single(p.y * RAD)
  const radius = single(single(single(single(p.h) * single(LAYER)) + single(0.2)) + 200)
  const cos = joinPoles && pole(p.y) ? 0 : single(Math.cos(lat))
  return new Vector3(
    single(single(cos * single(Math.sin(lon))) * radius),
    single(single(cos * single(Math.cos(lon))) * radius),
    -single(single(Math.sin(lat)) * radius),
  )
}
export function squared32(a: Vector3, b: Vector3): number {
  const x = single(a.x - b.x),
    y = single(a.y - b.y),
    z = single(a.z - b.z)
  // 此处的 z 轴对应游戏的 y 轴，保持原运算顺序。
  return single(single(single(x * x) + single(z * z)) + single(y * y))
}
// =============== 分拣器原生跨度 ===============
// helper/blueprint/build/geometry/metrics32.go。半格变线附近，先按游戏 Vector3 顺序归一化再选纬带。
// 静态碰撞可把两极合为一个点。这里需要保留 SurfaceToWorld32 的经度分量计算 DeltaAngle。
const zero32 = new Vector3()
const pi32 = single(Math.PI)
function unit32(v: Vector3): Vector3 {
  const length = single(Math.sqrt(squared32(v, zero32)))
  if (length <= 1e-5) return v.set(0, 0, 0)
  return v.set(single(v.x / length), single(v.y / length), single(v.z / length))
}
const latitude32 = (v: Vector3) => single(Math.asin(clamp(-v.z, -1, 1)))
const longitude32 = (v: Vector3) => single(single(Math.atan2(v.x, v.y)) * single(57.29578))

/** 双机、双带以宿主中点为参考。带与机器互接时直接使用机器中心。 */
export function segmentsAcross32(a: Site, b: Site, reference: Site, other?: Site): number {
  const pa = world32(a, false)
  const pb = world32(b, false)
  const center = world32(reference, false)
  if (other) {
    center.lerp(world32(other, false), 0.5)
    center.set(single(center.x), single(center.y), single(center.z))
  }
  const lat = latitude32(unit32(center))
  const band = clamp(Math.floor(single(Math.abs(single(single(lat / (pi32 * 2)) * 200)) - single(0.1))), 0, 49)
  const horizontal = Math.max(single(0.0048), single((single(single(Math.cos(lat)) * pi32) * 2) / ringTable[band]))
  const vertical = single((pi32 * 2) / 1000)
  unit32(pa)
  unit32(pb)
  let angle = single(longitude32(pb) - longitude32(pa))
  angle = clamp(single(angle - Math.floor(single(angle / 360)) * 360), 0, 360)
  if (angle > 180) angle = single(angle - 360)
  const dx = Math.abs(single(angle * single(pi32 / 180)))
  const dy = Math.abs(single(latitude32(pa) - latitude32(pb)))
  const total = single(dx + dy)
  const step = total
    ? single(single(horizontal * single(dx / total)) + single(vertical * single(dy / total)))
    : vertical
  return single(single(Math.sqrt(squared32(pa, pb))) / step)
}

export function surface(v: Vector3, h = (v.length() - RADIUS) / LAYER): Site {
  return {x: wrap(Math.atan2(v.x, v.y) / RAD), y: Math.atan2(-v.z, Math.hypot(v.x, v.y)) / RAD, h}
}
export function frame(p: Site, yaw = 0): {right: Vector3; up: Vector3; north: Vector3} {
  const up = normal(p)
  const right = new Vector3(Math.cos(p.x * RAD), -Math.sin(p.x * RAD), 0)
  if (yaw) right.applyAxisAngle(up, -yaw * DEG)
  return {right, up, north: new Vector3().crossVectors(up, right)}
}
export type Basis = ReturnType<typeof frame>
export function inBasis(f: Basis, x: number, y: number, z: number): Vector3 {
  return f.right.clone().multiplyScalar(x).addScaledVector(f.up, y).addScaledVector(f.north, z)
}
export function bearing(a: Site, b: Site): number {
  const f = frame(a)
  const d = world(b).sub(world(a))
  return mod(Math.atan2(d.dot(f.right), d.dot(f.north)) / DEG, 360)
}
export const distance = (a: Site, b: Site): number => world(a).distanceTo(world(b))
export const angleBetween = (a: Site, b: Site): number => normal(a).angleTo(normal(b)) / DEG
export function modelMatrix(node: Site, yaw: number, scale = CELL, lift = 0): Matrix4 {
  const f = frame(node, yaw)
  return new Matrix4()
    .makeBasis(f.right, f.up, f.north.negate())
    .scale(new Vector3(scale, scale, scale))
    .setPosition(world(node, lift))
}

/** 盒子 GLB 用 +Z 朝前、−X 朝右。建造盒与端口用游戏的 +Z 朝前、+X 朝右。
 * 与 algorithm-viz/worldPose 的 π − yaw 一致。仅对网格模型补这半圈，不改原始蓝图方向。 */
export function prefabMatrix(node: Site & {yaw: number}): Matrix4 {
  const f = frame(node, node.yaw)
  return new Matrix4()
    .makeBasis(f.right.negate(), f.up, f.north)
    .scale(new Vector3(CELL, CELL, CELL))
    .setPosition(world(node))
}

/** 沿大圆转移选区。自由模式严格保持相对距离和姿态。吸附模式再逐点对齐目的纬圈，并重新校验。 */
export function transfer(
  a: Site,
  b: Site,
  turn: number,
  align = true,
): (p: Site & {yaw: number}) => Site & {yaw: number} {
  const rotation = (p: Site, yaw: number) => new Quaternion().setFromRotationMatrix(modelMatrix(p, yaw, 1))
  const q = rotation(b, turn).multiply(rotation(a, 0).invert())
  return (p) => {
    // Shift 放置的非网格机器在原地旋转时不移位。
    const atAnchor = p.x === a.x && p.y === a.y
    const next = atAnchor ? point(b.x, b.y, p.h + b.h - a.h) : surface(normal(p).applyQuaternion(q), p.h + b.h - a.h)
    const loc = atAnchor || !align ? next : snap(next)
    const dir = frame(p, p.yaw).north.applyQuaternion(q)
    const axes = frame(loc)
    // 保留采矿机等原有的 15° 方向。越过极点时单独换算当地正北的变化。
    const local = Math.atan2(dir.dot(axes.right), dir.dot(axes.north)) / DEG
    const yaw = mod(align ? p.yaw + Math.round(angleDelta(p.yaw, local) / 90) * 90 : local, 360)
    return {...loc, yaw}
  }
}

/** 从平均方向聚焦。均匀环绕整颗星球的集合没有唯一中心，此时复用第一个落点。 */
export function bounds(sites: readonly Site[]): {center: Site; radius: number} {
  if (!sites.length) return {center: point(), radius: 0}
  const c = new Vector3(),
    v = new Vector3()
  for (const p of sites) c.add(normal(p, v))
  const center = c.lengthSq() > 1e-10 ? surface(c, 0) : point(sites[0].x, sites[0].y)
  const origin = world(center)
  let max = 0
  for (const p of sites) max = Math.max(max, world(p, 0, v).distanceToSquared(origin))
  return {center, radius: Math.sqrt(max)}
}

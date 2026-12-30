import {Frustum, Matrix4, type Ray, Vector3} from 'three'
import {family, grade, isArm, isBelt, stackPitch} from './catalog'
import {sorterSlots} from './sorter-anchor'
import {
  armEnds,
  beltRing,
  sprayFeed,
  armError,
  exitPoint,
  findSocket,
  reachRadius,
  slotFace,
  slotPad,
  sockets,
  stackedPorts,
} from './connections'
import {CELL, RADIUS, distance, frame, normal, snap, world} from './planet'
import type {PlanetRig} from './camera'
import type {VisualPick} from './collision'
import type {Workshop} from './store'
import type {Entity, RoutePoint, Site, Slot, Tool} from './types'

export interface Cursor {
  x: number
  y: number
  shift: boolean
  ctrl: boolean
}
export interface Hit {
  ground?: Site
  point?: Site
  hover?: Entity
  slots: Slot[]
  socket?: Slot
  route?: RoutePoint
  supply?: Site
}
export interface Rect {
  x: number
  y: number
  w: number
  h: number
}
export const rectangle = (a: Cursor, b: Cursor): Rect => ({
  x: Math.min(a.x, b.x),
  y: Math.min(a.y, b.y),
  w: Math.abs(a.x - b.x),
  h: Math.abs(a.y - b.y),
})

// =============== 分拣槽直接命中 ===============
// 与白色槽面使用同一个切平面。精确点到相邻槽边缘时按实际槽号处理，避免被上一格的吸附或下层传送带抢走。
function directSocket(ray: Ray, slots: Slot[], limit: number, level: number): Slot | undefined {
  let result: Slot | undefined
  let closest = Infinity
  for (const s of slots) {
    const {up, right, north} = frame(s, s.direction)
    const along = up.dot(ray.direction)
    if (along > -1e-4) continue
    const pad = slotPad(s, slotFace.lift)
    const t = pad.sub(ray.origin).dot(up) / along
    if (t < 0 || t > limit) continue
    pad.addScaledVector(ray.direction, -t)
    const half = (s.port ? slotFace.portWidth : slotFace.width) / 2
    if (Math.max(Math.abs(pad.dot(right)), Math.abs(pad.dot(north))) > half) continue
    // 只命中一个面就直接选它。上下两口同时覆盖光标时 ↑/↓ 指定层，其余情况选离相机最近的面。
    if (result && stackedPorts(s, result)) {
      if (Math.abs(s.h - level) > Math.abs(result.h - level)) continue
    } else if (t >= closest) continue
    closest = t
    result = s
  }
  return result
}

// =============== 拾取优先级与吸附 ===============
// 先找射线穿过的实体，再在邻域里寻找屏幕接近的槽。架空带的鼠标平面抬到实际高度，按住 Ctrl 可以穿过现有设施取地。
export function pick(
  rig: PlanetRig,
  w: Workshop,
  tool: Tool,
  c: Cursor,
  from?: Slot,
  last?: Slot,
  visual?: VisualPick,
  reachable?: readonly Slot[],
): Hit {
  const ray = rig.ray(c.x, c.y)
  const ground = rig.ground(ray)
  const level = tool.mode === 'belt' ? tool.level : tool.mode === 'arm' && from ? from.h : 0
  // 架空传送带默认让上层指向鼠标。Ctrl 锁定地表投影，再把候选抬至原高度。
  const raw =
    level && c.ctrl && tool.mode === 'belt' ? ground && {...ground, h: level} : level ? rig.ground(ray, level) : ground
  const hit: Hit = {ground, slots: []}
  // 掠过轮廓的射线还能选到远侧露出的塔冠。只在未命中球面时延长，防止穿透地表。
  const limit = ground ? ray.origin.distanceTo(world(ground)) : ray.origin.length() + (rig.globe ? RADIUS : 10)
  const belt = tool.mode === 'belt',
    arm = tool.mode === 'arm'
  const pad = Math.min(0.32, Math.max(0.08, rig.pixel * 3))
  const editing = tool.mode === 'remove' || tool.mode === 'upgrade'
  const bypass = (c.ctrl && tool.mode !== 'select') || (c.shift && belt)
  const hover = bypass
    ? undefined
    : w.spatial.pick(
        ray,
        limit,
        pad,
        // 抬升后穿过下层带，避免在下方有带时突然被吸回地面。零层起笔仍能直接拾取架空带端。
        arm || belt
          ? (n) => !isArm(n) && (!belt || !level || !isBelt(n) || Math.abs(n.h - level) < 0.5)
          : editing
            ? (n) => tool.include[family(n)]
            : undefined,
        arm ||
          belt ||
          (rig.globe && tool.mode !== 'select') ||
          (tool.mode === 'place' && !stackPitch(tool.item) && tool.item !== 2107)
          ? undefined
          : visual,
      )
  hit.hover = hover
  // 84.1–84.52 秒。针脚的圆环内选传送带，离开带面后才选上方的分拣臂。
  // 与切平面相交，斜视时命中区跟着圆环压扁，避免吸走低角度下对夹爪的点击。
  if (hover && isArm(hover) && (!editing || tool.include.belt)) {
    for (const pin of armEnds(hover, w.nodes) ?? []) {
      if (pin.slot >= 0) continue
      const up = normal(pin),
        center = world(pin, beltRing.lift)
      const along = ray.direction.dot(up)
      if (along >= -1e-4) continue
      const t = (center.dot(up) - ray.origin.dot(up)) / along
      if (t < 0 || t > limit + 0.2 || ray.at(t, new Vector3()).distanceToSquared(center) > beltRing.radius ** 2)
        continue
      const node = w.nodes.get(pin.id)
      if (node && isBelt(node)) {
        hit.hover = node
        break
      }
    }
  }
  hit.point = raw ? (c.shift && ['place', 'move', 'paste'].includes(tool.mode) ? raw : snap(raw)) : undefined
  if (arm && from && raw) hit.point = raw
  if (!(arm || belt)) return hit
  if (raw) hit.route = snap(raw)
  if (bypass) return hit
  let visibleSockets: Slot[] | undefined
  if (!rig.globe) {
    // 可接驳圆点采用同一锚点命中。仅吸附窄小的标记本身，不改变周边带点和无效槽的命中。
    if (arm && reachable?.length) {
      const radius = reachRadius(rig.pixel)
      for (const pin of reachable) {
        const pos = slotPad(pin, slotFace.lift)
        if (ray.distanceToPoint(pos) > radius || !rig.screen(pos).visible) continue
        const node = w.nodes.get(pin.id)
        if (node) return {...hit, hover: node, slots: sockets(node), socket: pin}
      }
    }
    // 只检查当前可见的槽和射线命中的设备，不遍历工程。锁定后沿机身移动不能改选到另一槽。
    const owners = new Set([arm ? from?.id : undefined, last?.id, hover?.id])
    for (const id of owners) {
      const node = id == null ? undefined : w.nodes.get(id)
      if (!node || isBelt(node) || isArm(node)) continue
      let list = sockets(node, belt)
      if (node === hover) visibleSockets = list
      if (arm && node.id === from?.id && node.id !== hover?.id && node.id !== last?.id) {
        const facing = frame(from, from.direction).north
        list = list.filter((s) => frame(s, s.direction).north.dot(facing) > 0.97)
      }
      const direct = directSocket(ray, list, limit + 0.05, level)
      if (!direct) continue
      if (belt) {
        // 已接带头仍可继续向上游铺带。空闲口命中时按实际端口重算起坡的路由点。
        if (hover && isBelt(hover) && w.occupied(node.id, direct.slot)) continue
        hit.point = hit.route = exitPoint(node, direct)
      }
      return {...hit, hover: node, slots: list, socket: direct}
    }
    if (arm && from && hover?.id === from.id && from.slot >= 0)
      return {...hit, slots: visibleSockets ?? sockets(hover), socket: from}
  }
  if (hover && isBelt(hover)) {
    hit.route = {x: hover.x, y: hover.y, h: hover.h, belt: hover.id}
    hit.point = hit.route
    if (arm) {
      hit.slots = sockets(hover)
      hit.socket = hit.slots[0]
    }
    return hit
  }
  // 带面瞄准供剂入口时采用该层真实坐标，保留 Ctrl / Shift 的不吸附行为。
  if (belt && hover?.item === 2313) {
    const feed = sprayFeed(hover, w)
    if (feed && (!level || Math.abs(level - feed.point.h) < 0.5)) {
      hit.supply = feed.point
      if (ray.distanceToPoint(feed.center) < Math.min(0.81, 0.56 + rig.pixel * 3)) {
        const n = feed.belt
        if (n) hit.hover = n
        hit.route = n ? {x: n.x, y: n.y, h: n.h, belt: n.id} : feed.point
        hit.point = hit.route
        return hit
      }
    }
  }
  let nearby = hover
  let list = visibleSockets ?? (hover ? sockets(hover, belt) : [])
  let closest = Infinity,
    nearest: Slot | undefined
  const cursor = raw ? world(raw) : hover ? world(hover) : null
  if (!cursor) return hit
  // 白色槽位提示位于模型外侧，允许直接点亮，不要求指针先穿过主体碰撞盒。
  if (raw && !rig.globe) {
    for (const {node} of w.spatial.near(cursor, 5.5)) {
      if (isBelt(node) || isArm(node) || node.id === from?.id || distance(node, raw) > 8.5) continue
      if (hover && node.id !== hover.id) continue
      const pins = node.id === hover?.id ? list : sockets(node, belt)
      for (const pin of pins) {
        const dx = ray.distanceToPoint(slotPad(pin, slotFace.lift))
        const d = dx - (pin.id === last?.id && pin.slot === last.slot ? 0.16 : 0)
        if (d < closest && d < Math.min(0.78, 0.48 + rig.pixel * 3)) {
          closest = d
          nearby = node
          nearest = pin
          list = pins
        }
      }
    }
  }
  if (!nearby || !list.length) return hit
  const surfacePoint = rig.ground(ray, nearby.h)
  const target = surfacePoint ? world(surfacePoint) : ray.closestPointToPoint(world(nearby), new Vector3())
  hit.slots = list
  hit.hover = nearby
  // 第一次从地面直接移到模型外沿时还没有 hover。相同的槽面判据也要覆盖这一帧。
  const direct = !hover && nearest ? directSocket(ray, list, limit + 0.05, level) : undefined
  hit.socket = direct ?? nearest ?? findSocket(list, target, from, last)
  if (!direct && arm && from && from.id !== nearby.id && hit.socket && closest > 0.15) {
    // 点在大型模型或槽位缝隙中时优先找这个面上实际能接通的端口。精确指向无效端口仍能查看失败原因。
    const usable = (s: Slot) => !w.occupied(s.id, s.slot) && !armError(...sorterSlots(w, from, s))
    if (!usable(hit.socket)) hit.socket = findSocket(list.filter(usable), target, from, last) ?? hit.socket
  }
  if (belt && hit.socket) hit.point = hit.route = exitPoint(nearby, hit.socket)
  return hit
}

/** 局部正方形刷子随切平面铺开。使用相机视锥筛选框选，背面和屏幕外的同经纬区不会被误选。 */
export function targets(store: Workshop, tool: Tool, hit: Hit, shift: boolean): Entity[] {
  const {point, hover} = hit
  const scope = shift ? 'chain' : tool.scope
  let nodes: Entity[] = []
  if (scope === 'area' && point) {
    const f = frame(point)
    const half = (tool.size * CELL) / 2
    const base = world(point)
    nodes = store.spatial
      .near(base, Math.min(54, half * 1.6 + 12))
      .filter(({node}) => {
        const offset = world({...node, h: point.h}).sub(base)
        return (
          Math.abs(offset.dot(f.right)) < half && Math.abs(offset.dot(f.north)) < half && offset.length() < half * 1.6
        )
      })
      .map((e) => e.node)
  } else if (hover) nodes = scope === 'chain' ? store.chain(hover) : [hover]
  const filtered = nodes.filter((n) => tool.include[family(n)] && (tool.mode === 'remove' || grade(n.item, tool.grade)))
  if (tool.mode === 'remove') return [...store.dependents(filtered.map((n) => n.id))].map((id) => store.nodes.get(id)!)
  return filtered
}
export function boxSelection(store: Workshop, rig: PlanetRig, rect: Rect): Entity[] {
  const list: Entity[] = []
  const cam = rig.camera
  const frustum = new Frustum().setFromProjectionMatrix(
    new Matrix4().multiplyMatrices(cam.projectionMatrix, cam.matrixWorldInverse),
  )
  for (const {node, center} of store.spatial.visible(frustum, cam.position)) {
    const p = rig.screen(center)
    if (p.visible && p.x >= rect.x && p.y >= rect.y && p.x <= rect.x + rect.w && p.y <= rect.y + rect.h) list.push(node)
  }
  return list
}

import * as T from 'three'
import {isArm, isBelt, info, isPowerNode, modelKey} from '../catalog'
import {sockets} from '../connections'
import {CELL, clamp, frame, modelMatrix, RADIUS, world, prefabMatrix} from '../planet'
import {powerGrid} from '../power'
import {isGenerator} from '../generation'
import type {PlanetRig} from '../camera'
import type {Workshop} from '../store'
import type {BuildMode, Entity, RoutePoint, Site, Slot} from '../types'
import {Motion} from '../display'
import {bar, drawBeltAnchor, drawEntity, drawHighlight, footprint, heightOf, scaleAt, signHeight} from './entities'
import {drawContacts, pads} from './port-guides'
import {InstancePool} from './instances'
import {blue, green, type Badge, type Palette, red, removalTint, outlineSteps} from './palette'

// =============== 光标预览与场景标注 ===============
// 拆除、升级、批量选区与预览共用同一套 ID。图标始终朝向相机，实体碰撞和选中区域都保持球面朝向。
export interface Overlay {
  mode: BuildMode
  hover?: Entity
  selection: ReadonlySet<number>
  targets?: readonly Entity[]
  down?: boolean
  brush?: number
  point?: Site
  parts?: Entity[]
  pending?: boolean
  invalid?: Set<number>
  start?: RoutePoint
  inspected?: Entity
  portFocus?: number
  slots?: Slot[]
  socket?: Slot
  arm?: Slot
  reachable?: readonly Slot[]
  reversed?: boolean
  supply?: Site
  path?: Site[]
  blocked?: ReadonlySet<number>
  error?: string
}
export function badge(
  pool: InstancePool,
  art: Palette,
  rig: PlanetRig,
  n: Entity,
  kind: Badge,
  pixels = 30,
  pulse = false,
): boolean {
  const pos = world(n, signHeight(n))
  if (!rig.screen(pos).visible) return false
  const size = Math.min(3.1, Math.max(Math.min(0.42, 40 * rig.pixel), pixels * rig.pixel))
  const m = new T.Matrix4().compose(pos, rig.camera.quaternion, new T.Vector3(size, size, size))
  pool.put(n.id, art.badgePlane, art.badge(kind, pulse), m, false, 9)
  return pulse
}
// =============== 供电范围与预览 ===============
// 对照实录 75.3 秒、114 秒和 121.5 秒。拟建塔为紫色细边，已建塔为浅蓝色底，均在设备下面。
export function coverage(pool: InstancePool, art: Palette, n: Entity, preview = false): void {
  const r = info(n.item).radius
  if (!r) return
  const base = modelMatrix({...n, h: 0}, 0, 1, 0.062)
  pool.put(n.id, art.supplyZone(r), preview ? art.ink(0x9d8bfd, 0.27) : art.ink(0x77d7ff, 0.113), base, false, 1)
  if (preview) pool.put(n.id, art.supplyZone(r, true), art.ink(0xa595ff, 0.69), base, false, 2)
}
// 59.91、74.8、81.83、121.5 秒。用电环贴在设备接电点，发电端以镂空闪电标记，不遮住上方配方。
export function powerPoint(pool: InstancePool, art: Palette, n: Entity, live: boolean): void {
  if (isGenerator(n.item)) pool.put(n.id, art.plate, art.generator(live), modelMatrix(n, n.yaw, 1.16, 0.08), false, 4)
  else
    pool.put(
      n.id,
      art.portRing,
      art.ink(live ? 0x09dcfa : 0x929690, 0.98, true),
      modelMatrix(n, 0, 0.39, 0.08),
      false,
      4,
    )
}
function wire(pool: InstancePool, art: Palette, n: Entity, other: Entity, preview = false): void {
  const end = (o: Entity) =>
    world(
      o,
      isGenerator(o.item)
        ? 0.08
        : o.item === 2202
          ? o === n && preview
            ? 6.35
            : 4.68
          : Math.min(3.5, heightOf(o, art) * 0.8),
    )
  pool.put(n.id, art.cube, art.wire(preview), bar(end(n), end(other), 0.182, 0.095), false, 3)
}
export function powerOverlay(
  pool: InstancePool,
  art: Palette,
  store: Workshop,
  frustum: T.Frustum,
  eye: T.Vector3,
): void {
  const eyeLength = eye.length(),
    sphere = new T.Sphere()
  const visible = (center: T.Vector3, r: number) =>
    eye.dot(center) >= RADIUS * RADIUS - eyeLength * r && frustum.intersectsSphere(sphere.set(center, r))
  powerGrid(store).visibleConnections(visible, (n, links) => {
    coverage(pool, art, n)
    for (const other of links) wire(pool, art, n, other)
  })
}
function powerLinks(pool: InstancePool, art: Palette, n: Entity, store: Workshop): void {
  for (const other of powerGrid(store).connections(n)) wire(pool, art, n, other, true)
}
/** 拆除和升级使用建筑所在点的切平面。图标宽度按建造格计算，避免远景中一排固定像素的图标互相遮挡。 */
function editMark(
  pool: InstancePool,
  art: Palette,
  n: Entity,
  tone: 'remove' | 'upgrade' | 'downgrade',
  azimuth: number,
) {
  const remove = tone === 'remove'
  const paint = art.editMark(remove ? 0xff3657 : tone === 'upgrade' ? 0x06db7e : 0xffbd42)
  const h = isBelt(n) ? 0.46 : isArm(n) ? 0.74 : Math.max(0.25, footprint(n).y * 0.7)
  const scale = isBelt(n) ? 0.98 : 0.94
  const yaw = azimuth + (tone === 'downgrade' ? 180 : 0)
  if (remove) {
    for (const dir of [-45, 45])
      pool.put(n.id, art.cube, paint, scaleAt(n, h, 0.206 * scale, 0.134 * scale, scale, dir), false, 9)
  } else {
    const side = frame(n, yaw).right
    const pos = world(n, h)
    pool.put(n.id, art.cube, paint, scaleAt(n, h, 0.149 * scale, 0.14 * scale, 0.66 * scale, yaw), false, 9)
    pos.addScaledVector(frame(n, yaw).north, 0.18 * scale)
    for (const dir of [-1, 1]) {
      const m = scaleAt(n, h, 0.51 * scale, 0.145 * scale, 0.177 * scale, yaw + dir * 29)
      pool.put(n.id, art.cube, paint, m.setPosition(pos.clone().addScaledVector(side, dir * 0.186 * scale)), false, 9)
    }
  }
}

// 实录 16.80–16.86 秒。单体悬停和拆除使用与实体相同的姿态、机身网格和遮挡。
function outline(pool: InstancePool, art: Palette, n: Entity, tone: 'hover' | 'remove', moving: boolean) {
  if (!art.canOutline || isBelt(n) || isArm(n)) return
  const entry = (n.item === 2202 ? art.towers.get(n.id) : undefined) ?? art.library.peek(modelKey(n))
  if (!entry?.geometry || !entry.parts.length) return
  const paint = art.highlightParts(entry, tone, moving && entry.geometry.hasAttribute('aMotion'), true)
  const matrix = prefabMatrix(n)
  for (let i = 0; i < outlineSteps; i++) pool.put(n.id, entry.geometry, paint, matrix, false, 5)
}
export function drawOverlay(
  pool: InstancePool,
  art: Palette,
  rig: PlanetRig,
  store: Workshop,
  o: Overlay,
  visible?: ReadonlyMap<number, number>,
): void {
  pool.clear()
  if (o.mode === 'remove' || o.mode === 'upgrade') {
    const color = o.mode === 'remove' ? red : o.down ? 0xffb43a : green
    const tone = o.mode === 'remove' ? 'remove' : o.down ? 'downgrade' : 'upgrade'
    const denseTargets = (o.targets?.length ?? 0) > 350
    for (const n of o.targets ?? []) {
      if (!rig.screen(world(n, 0.8)).visible) continue
      const variant = visible?.get(n.id) ?? 0
      if (tone === 'remove' && !isBelt(n) && !denseTargets && (variant & 3) === 0) {
        // 展开过程中的塔不能缓存一次拆除预览，否则会留下合拢时的残影。
        if (n.item === 2202 && art.towers.animating) drawHighlight(pool, art, n, store.nodes, 0, tone)
        else drawEntity(pool, art, n, store.nodes, 0, removalTint, store.reverse.get(n.id), 0)
        if (o.targets?.length === 1) outline(pool, art, n, 'remove', false)
      } else
        drawHighlight(
          pool,
          art,
          n,
          store.nodes,
          variant & 3,
          tone,
          store.reverse.get(n.id),
          !!((variant >> 2) & Motion),
          denseTargets,
        )
      editMark(pool, art, n, tone, rig.current.azimuth)
    }
    if (o.point && o.brush) {
      const w = o.brush * CELL
      pool.put(0, art.plate, art.ink(color, 0.26, true), scaleAt(o.point, 0.25, w, 1, w), false, 3)
    }
  }
  // 选中与悬停均直接高亮建筑本体；海量批量选中时退化为建筑碰撞体块与带条，保持交互流畅。
  // 全球视角覆盖整份工程，不能沿用上次局部镜头的可见集和运动状态。
  const candidates = visible && o.selection.size > visible.size ? visible.keys() : o.selection
  const dense = o.selection.size > 350 && (!visible || visible.size > 350)
  for (const id of candidates) {
    const variant = visible ? visible.get(id) : 0
    if (!o.selection.has(id) || variant == null) continue
    const n = store.nodes.get(id)
    if (!n) continue
    drawHighlight(
      pool,
      art,
      n,
      store.nodes,
      variant & 3,
      'select',
      store.reverse.get(id),
      !!((variant >> 2) & Motion),
      dense,
    )
  }
  if (o.hover && !o.selection.has(o.hover.id) && ['select', 'box'].includes(o.mode)) {
    const variant = visible?.get(o.hover.id) ?? 0
    drawHighlight(
      pool,
      art,
      o.hover,
      store.nodes,
      variant & 3,
      'hover',
      store.reverse.get(o.hover.id),
      !!((variant >> 2) & Motion),
      false,
    )
    if (!(variant & 3)) outline(pool, art, o.hover, 'hover', !!((variant >> 2) & Motion))
  }
  if (o.parts?.length && o.mode !== 'belt') {
    const lod = o.parts.length > 240 ? 1 : 0
    const added = lod && o.mode !== 'place' ? undefined : new Map(o.parts.map((n) => [n.id, n]))
    const lookup = {get: (id: number) => added?.get(id) ?? store.nodes.get(id)}
    // 复制预览也要知道真实的上游半段。原场景的反向表不能用于新编号或已经旋转的选区。
    const incoming = new Map<number, Set<number>>()
    if (added)
      for (const n of o.parts)
        if (isBelt(n) && n.output && added.has(n.output.id)) {
          let ids = incoming.get(n.output.id)
          if (!ids) incoming.set(n.output.id, (ids = new Set()))
          ids.add(n.id)
        }
    for (const n of o.parts) {
      const bad = o.invalid?.has(n.id) || (o.error && !o.invalid?.size)
      if (lod && o.mode !== 'place') {
        if (!rig.screen(world(n, 0.4)).visible) continue
        const w = isBelt(n) ? 0.87 : isArm(n) ? 0.43 : 0
        const shape = w ? undefined : footprint(n)
        const m = scaleAt(n, 0.32, shape?.width ?? w, 1, shape?.depth ?? w, n.yaw)
        if (shape && (shape.x || shape.z)) {
          const f = frame(n, n.yaw)
          m.setPosition(world(n, 0.32).addScaledVector(f.right, shape.x).addScaledVector(f.north, shape.z))
        }
        pool.put(n.id, art.plate, art.ink(o.pending ? 0xffdb74 : bad ? red : blue, 0.69, true), m, false, 4)
        continue
      }
      drawEntity(pool, art, n, lookup, lod, bad ? red : blue, incoming.get(n.id))
      if (!isBelt(n) && !isArm(n) && o.parts.length <= 16) {
        pads(pool, art, sockets(n))
        pads(pool, art, sockets(n, true))
        if (info(n.item).radius) coverage(pool, art, n, true)
        if (isPowerNode(n.item) && !bad && o.mode === 'place') powerLinks(pool, art, n, store)
      }
    }
  }
  if (o.path?.length) {
    // 实录 176 秒的六角路径和逐层白色刻度只存在于光标预览。落地、退出建造和拍照均不保留。
    const normal = art.ink(0xffffff, 0.99, true),
      error = art.ink(0xf51443, 0.99, true)
    const edge = art.ink(0x371429, 0.42, true)
    const radius = clamp(rig.pixel * 4.7, 0.282, 0.32)
    if (o.start) pool.put(0, art.portRing, art.ink(0x0ed6ff, 0.95, true), modelMatrix(o.start, 0, 0.49, 0.16), false, 4)
    if (o.hover && isBelt(o.hover)) drawBeltAnchor(pool, art, o.hover, store.nodes, store.reverse.get(o.hover.id))
    for (const [i, p] of o.path.entries()) {
      const bad = o.blocked?.has(i) ?? !!o.error
      const ink = bad ? error : normal
      const here = world(p, 0.32)
      if (p.h > 0 && (o.path.length <= 64 || !i || i === o.path.length - 1)) {
        const guide = art.ink(bad ? 0xff3b53 : 0xffffff, 0.79, true)
        const floor = {...p, h: 0}
        pool.put(0, art.cube, guide, bar(world(floor, 0.09), here, 0.068, 0.06), false, 5)
        const step = p.h > 16 ? 5 : 1
        for (let h = 0; h < p.h - 0.02; h += step)
          pool.put(0, art.cube, guide, scaleAt({...p, h}, 0.12, 0.146, 0.138, 0.146), false, 5)
      }
      if (i) {
        const prev = world(o.path[i - 1], 0.32)
        const segment = o.blocked?.has(i - 1) ? error : ink
        pool.put(0, art.cube, edge, bar(prev, here, 0.138, 0.11), false, 5)
        pool.put(0, art.cube, segment, bar(prev, here, 0.103, 0.09), false, 6)
        // 箭头跟随真实物流方向，向上游续接时路径数组已经反向。
        if (prev.distanceToSquared(here) > 0.77 ** 2) {
          const dir = here.clone().sub(prev).normalize()
          const head = here.clone().addScaledVector(dir, -radius - 0.146)
          const arrow = bar(prev, here, 0.151, 0.075).setPosition(head)
          arrow.scale(new T.Vector3(1, 1, 0.17 / prev.distanceTo(here)))
          pool.put(0, art.pointer, segment, arrow, false, 7)
        }
      }
      pool.put(0, art.beltStep, edge, modelMatrix(p, 0, radius * 1.07, 0.23), false, 6)
      pool.put(0, art.beltStep, ink, modelMatrix(p, 0, radius, 0.32), false, 7)
      if (!i || i === o.path.length - 1) {
        pool.put(0, art.beltAnchor, edge, modelMatrix(p, 0, radius * 2.12, 0.23), false, 7)
        pool.put(0, art.beltAnchor, ink, modelMatrix(p, 0, radius * 2.02, 0.32), false, 8)
      }
    }
  } else if (o.start) pool.put(0, art.arc, art.ink(blue, 0.96, true), modelMatrix(o.start, 0, 0.6, 0.3), false, 6)
  if (o.supply) {
    pool.put(0, art.arc, art.ink(0x80f7ff, 0.95, true), modelMatrix(o.supply, 0, 0.39, 0.3), false, 6)
  }
  if (!rig.globe) drawContacts(pool, art, store, o, rig)
  if (o.mode === 'place' && o.parts?.length) {
    const n = o.parts[0]
    const pad = art.ink(0xffffff, 0.97, true)
    const radius = clamp(rig.pixel * 12, 0.37, 0.62)
    for (let i = 0; i < 4; i++) {
      const yaw = n.yaw + i * 90
      pool.put(0, art.reticle, pad, modelMatrix(n, yaw, radius, 0.3), false, 8)
      const edge = world(n, 0.3).addScaledVector(frame(n, yaw).north, radius * 1.43)
      pool.put(0, art.pointer, pad, scaleAt(n, 0, radius * 0.28, 1, radius * 0.36, yaw).setPosition(edge), false, 8)
    }
  }
  pool.flush()
}

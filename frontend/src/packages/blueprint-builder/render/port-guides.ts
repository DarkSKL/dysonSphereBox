import type {PlanetRig} from '../camera'
import {isArm} from '../catalog'
import {armEnds, armSlot, endpoint, reachRadius, slotFace, slotPad, sockets} from '../connections'
import {beltPorts} from '../logistics'
import {RADIUS, bearing, frame, modelMatrix} from '../planet'
import type {Workshop} from '../store'
import type {Slot} from '../types'
import {drawBeltAnchor, scaleAt} from './entities'
import type {InstancePool} from './instances'
import type {Overlay} from './overlay'
import type {Palette} from './palette'
import type {SocketTone} from './socket-marker'

// =============== 槽位与分拣方向 ===============
// 端口标注始终在模型上方。平移到另一半球时不再透过地面绘制锁定端或窗口标记。
const front = (rig: PlanetRig, s: Slot) => rig.camera.position.dot(slotPad(s, slotFace.lift)) > RADIUS * RADIUS

// A 代表第一次点击，B 代表第二次。R 只反转取放方向，不能交换已锁定的物理位置。
function marker(pool: InstancePool, art: Palette, s: Slot, tone: SocketTone, from: boolean, peer?: Slot) {
  const belt = s.slot < 0
  const dir = belt && peer ? bearing(s, peer) : s.direction
  const size = tone === 'busy' ? 0.86 : belt ? 0.89 : 0.995
  const m = scaleAt(s, 0, size, 1, size, dir + (from ? 0 : 180)).setPosition(slotPad(s, slotFace.lift))
  pool.put(
    s.id,
    art.plate,
    art.socket(tone, !belt ? 'plate' : peer ? 'joint' : 'ring'),
    m,
    false,
    tone === 'busy' ? 6 : 11,
  )
}

/** 建筑白块对应真实的 slotPoses。带点保留原本的高亮带段，中心标在夹爪的实际采样点。 */
function armPads(pool: InstancePool, art: Palette, store: Workshop, o: Overlay, rig: PlanetRig) {
  const a = o.arm,
    b = o.socket
  const pair = a && b && a.id !== b.id
  const ghost = pair && o.parts?.[0]
  const source = !o.reversed
  const start = a && ghost ? armSlot(a, source ? ghost.input! : ghost.output!) : a
  const end = b && ghost ? armSlot(b, source ? ghost.output! : ghost.input!) : b
  const row = (list: Slot[]) => {
    for (const s of list) {
      if (s.slot < 0 || (a && a.id === s.id && a.slot === s.slot) || (b && b.id === s.id && b.slot === s.slot)) continue
      if (store.occupied(s.id, s.slot)) marker(pool, art, s, 'busy', false)
      else
        pool.put(
          s.id,
          art.plate,
          art.ink(0xfefeff, a ? 0.49 : 0.77, true),
          scaleAt(s, 0, slotFace.width, 1, slotFace.width, s.direction).setPosition(slotPad(s, slotFace.lift)),
          false,
          5,
        )
    }
  }
  const highlight = (s: Slot, tone: SocketTone, take: boolean, peer?: Slot) => {
    if (s.slot < 0) {
      const node = store.nodes.get(s.id)
      if (node) drawBeltAnchor(pool, art, node, store.nodes, store.reverse.get(s.id))
    }
    marker(pool, art, s, tone, take, peer)
  }
  if (start && front(rig, start)) {
    // 124.18 秒。保留起点这一侧的槽面，跨极时使用三维方向判断同一排。
    const node = store.nodes.get(start.id)
    if (node && start.slot >= 0 && start.id !== b?.id) {
      const facing = frame(start, start.direction).north
      row(sockets(node).filter((s) => frame(s, s.direction).north.dot(facing) > 0.97))
    }
    highlight(start, store.occupied(start.id, start.slot) ? 'error' : 'first', source, pair ? end : undefined)
  }
  if (o.slots) row(o.slots)
  if (!end || (start && end.id === start.id && end.slot === start.slot)) return
  const blocked = !!o.error || store.occupied(end.id, end.slot)
  highlight(end, blocked ? 'error' : pair ? 'second' : 'aim', pair ? !source : source, pair ? start : undefined)
}

// =============== 端口与线路对照 ===============
// 传送带的 portPoses 和分拣器 slotPoses 相互独立。未建造时只展示白色槽面和青色带口。
export function pads(pool: InstancePool, art: Palette, list: Slot[]): void {
  for (const s of list) {
    const p = slotPad(s, slotFace.lift)
    pool.put(
      s.id,
      art.plate,
      art.ink(s.port ? 0x7aeaff : 0xfafeff, 0.8, true),
      scaleAt(s, 0, slotFace.portWidth, 1, slotFace.portWidth, s.direction).setPosition(p),
      false,
      2,
    )
    if (s.port) pool.put(s.id, art.arc, art.ink(0xffd25b, 0.92, true), modelMatrix(s, 0, 0.37).setPosition(p), false, 7)
  }
}

/** 带头向上游延伸时，最后点下的端口才是输出口。 */
function beltPads(pool: InstancePool, art: Palette, store: Workshop, o: Overlay, rig: PlanetRig) {
  const origin = o.start
  const host = origin?.port != null ? store.nodes.get(origin.port) : undefined
  const start = host && origin?.slot != null ? endpoint(host, origin.slot, true) : undefined
  if (start && front(rig, start))
    marker(pool, art, start, store.occupied(start.id, start.slot) ? 'error' : 'first', true)
  const target = o.socket
  for (const s of o.slots ?? []) {
    if (start && s.id === start.id && s.slot === start.slot) continue
    const busy = store.occupied(s.id, s.slot)
    if (s.slot === target?.slot && s.id === target.id) {
      marker(pool, art, s, o.error || busy ? 'error' : origin ? 'second' : 'aim', !origin || !!o.reversed)
    } else if (busy) marker(pool, art, s, 'busy', false)
    else {
      const p = slotPad(s, slotFace.lift)
      pool.put(
        s.id,
        art.plate,
        art.ink(0x7aeaff, 0.37, true),
        scaleAt(s, 0, slotFace.portWidth, 1, slotFace.portWidth, s.direction).setPosition(p),
        false,
        6,
      )
      pool.put(s.id, art.arc, art.ink(0xffd25b, 0.92, true), modelMatrix(s, 0, 0.37).setPosition(p), false, 7)
    }
  }
}

/** 面板中的实际取放口和对应带段。端口信息来自当前拓扑，因此反转、过滤和撤销后不依赖过期的 UI 快照。 */
export function drawContacts(pool: InstancePool, art: Palette, store: Workshop, o: Overlay, rig: PlanetRig) {
  if (o.mode === 'arm') {
    // 吸附到有效 B 点后收起其它落点，给方向和过滤提示留出画面。
    if (o.reachable && (!o.parts?.length || o.error)) {
      const radius = reachRadius(rig.pixel)
      for (const s of o.reachable) {
        const p = slotPad(s, slotFace.lift)
        if (!rig.screen(p).visible) continue
        pool.put(
          s.id,
          art.beltStep,
          art.ink(0x032840, 0.82, true),
          modelMatrix(s, 0, radius * 1.25).setPosition(p),
          false,
          7,
        )
        pool.put(s.id, art.portRing, art.ink(0x80ffda, 0.98, true), modelMatrix(s, 0, radius).setPosition(p), false, 8)
      }
    }
    return armPads(pool, art, store, o, rig)
  }
  if (o.mode === 'belt') return beltPads(pool, art, store, o, rig)
  if (o.mode !== 'select') return
  const obj = o.inspected
  if (!obj) return
  if (isArm(obj)) {
    const ends = armEnds(obj, store.nodes)
    if (!ends) return
    const [from, to] = ends
    if (front(rig, from)) marker(pool, art, from, 'first', true, to)
    if (front(rig, to)) marker(pool, art, to, 'second', false, from)
  } else if (o.portFocus != null) {
    const match = beltPorts(store, obj).find((p) => p.pin.slot === o.portFocus)
    if (!match || !front(rig, match.pin)) return
    const {belt, pin, dir} = match
    if (belt) drawBeltAnchor(pool, art, belt, store.nodes, store.reverse.get(belt.id))
    marker(pool, art, pin, dir === '空闲' ? 'vacant' : dir === '输入' ? 'first' : 'aim', dir === '输出')
  }
}

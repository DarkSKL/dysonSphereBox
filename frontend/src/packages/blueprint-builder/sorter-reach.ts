import {isArm, isBelt} from './catalog'
import {sockets} from './connections'
import {world} from './planet'
import {join} from './placement'
import type {Workshop} from './store'
import type {Slot} from './types'

// =============== 接驳落点 ===============
// 每个工作区只留当前 A 点的结果。方向、型号或空间索引有变化才重新试接，移动光标和转动相机不重复碰撞检测。
const recent = new WeakMap<Workshop, {key: string; pins: readonly Slot[]}>()

/** 只标实际可达的设备槽和带点。带到带的桥接由用户直接瞄准，避免把整片相邻带面标满。 */
export function sorterReach(w: Workshop, item: number, first: Slot, reverse: boolean): readonly Slot[] {
  const key = [w.geometryRevision, item, first.id, first.slot, Number(reverse)].join('/')
  const last = recent.get(w)
  if (last?.key === key) return last.pins
  const origin = world(first)
  const candidates: {pin: Slot; d: number}[] = []
  if (!w.occupied(first.id, first.slot)) {
    for (const {node} of w.spatial.near(origin, 8)) {
      if (node.id === first.id || isArm(node) || (first.slot < 0 && isBelt(node))) continue
      for (const pin of sockets(node)) {
        if (Math.abs(first.h - pin.h) > 0.75) continue
        const d = origin.distanceToSquared(world(pin))
        // 留出弯带上夹爪采样的半段余量，实际跨度、方向、碰撞和占用仍由同一套施工检查决定。
        if (d > 8 * 8 || w.occupied(pin.id, pin.slot)) continue
        candidates.push({pin, d})
      }
    }
  }
  const pins: Slot[] = []
  for (const {pin} of candidates.sort((a, b) => a.d - b.d)) {
    const check = reverse ? join(w, item, pin, first, 0) : join(w, item, first, pin, 0)
    if (!check.error) pins.push(pin)
    if (pins.length >= 12) break
  }
  recent.set(w, {key, pins})
  return pins
}

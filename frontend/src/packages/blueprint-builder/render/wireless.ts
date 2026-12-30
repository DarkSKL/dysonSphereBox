import {BufferAttribute, Quaternion, Vector3} from 'three'
import type {ModelEntry} from '../../algorithm-viz/src/render/models'
import type {Entity} from '../types'
import {CELL, DEG} from '../planet'
import {weldedParts} from './mechanism'

// =============== 无线输电塔 ===============
// 实录 116.82–117.48 秒。盒子只导出收拢姿态，六片翼板各自独立，内侧有原生发光纹理。
// 用翼柄末端求径向，翼板宽边所在平面为转轴高度，不依赖顶点序号。角度和时长按画面估算，不修改建造碰撞或蓝图。
export function towerBlades(entry: ModelEntry) {
  const geo = entry.geometry!
  const positions = geo.getAttribute('position')
  const blades = weldedParts(geo).filter(
    (b) => Math.abs(b.minY - 4.681) < 0.01 && Math.abs(b.maxY - 6.267) < 0.01 && b.rMax < 0.55,
  )
  if (blades.length !== 6) return
  const v = new Vector3(),
    q = new Quaternion()
  const joints = blades.map(({minY, vertices}) => {
    const pivot = new Vector3()
    let n = 0,
      radius = 0,
      hinge = 0
    for (const i of vertices) {
      v.fromBufferAttribute(positions, i)
      if (v.y * CELL - minY < 0.01) {
        pivot.add(v)
        n++
      }
      const d = v.x * v.x + v.z * v.z
      if (d > radius) {
        radius = d
        hinge = v.y
      }
    }
    pivot.multiplyScalar(1 / n).setY(hinge)
    return {pivot, axis: new Vector3(pivot.z, 0, -pivot.x).normalize(), vertices}
  })
  const normal = geo.getAttribute('normal')
  return (model: ModelEntry, t: number) => {
    const dst = model.geometry!
    const p = dst.getAttribute('position') as BufferAttribute,
      a = dst.getAttribute('normal') as BufferAttribute
    const angle = 65 * DEG * t * t * (3 - 2 * t)
    for (const {pivot, axis, vertices} of joints) {
      q.setFromAxisAngle(axis, angle)
      for (const i of vertices) {
        v.fromBufferAttribute(positions, i).sub(pivot).applyQuaternion(q).add(pivot)
        p.setXYZ(i, v.x, v.y, v.z)
        v.fromBufferAttribute(normal, i).applyQuaternion(q)
        a.setXYZ(i, v.x, v.y, v.z)
      }
    }
    p.needsUpdate = a.needsUpdate = true
  }
}

type Opening = {model: ModelEntry; start: number; ids: Set<number>}
// 工程打开、重新进入视野、关动画时直接显示稳态。同一帧通电的塔共用一份动态网格，
// 只更新六块翼板，实体、阴影、轮廓和点选共用它。结束后并回稳态批次，不维持动画循环。
export class WirelessTowers {
  private readonly models = new Map<number, ModelEntry>()
  private readonly placed = new WeakMap<Entity, number>()
  private readonly clips: Opening[] = []
  private open?: ModelEntry
  private move?: ReturnType<typeof towerBlades>
  private original?: ModelEntry

  get(id: number) {
    return this.models.get(id)
  }
  place(n: Entity) {
    this.placed.set(n, performance.now())
  }
  remove(id: number) {
    if (this.models.delete(id)) for (const c of this.clips) c.ids.delete(id)
  }
  private create(): ModelEntry {
    const copy = {...this.original!, geometry: this.original!.geometry!.clone()}
    this.move!(copy, 1)
    copy.geometry.computeBoundingBox()
    copy.geometry.computeBoundingSphere()
    return copy
  }
  /** 只有翼板已完全打开时才点亮线路。 */
  sync(n: Entity, entry: ModelEntry, powered: boolean, motion: boolean, time: number): boolean {
    const id = n.id
    if (!powered) {
      this.placed.delete(n)
      if (this.models.get(id) === entry) return false
      this.remove(id)
      this.models.set(id, entry)
      return false
    }
    if (!this.original) {
      this.original = entry
      this.move = towerBlades(entry)
      if (this.move) this.open = this.create()
    }
    if (!this.open) return true
    const previous = this.models.get(id)
    if (previous === this.open) return true
    if (motion) {
      if (previous && previous !== entry) return false
      if (previous === entry || time - (this.placed.get(n) ?? -Infinity) < 1200) {
        let clip = this.clips.find((c) => c.ids.size && c.start === time) ?? this.clips.find((c) => !c.ids.size)
        if (!clip && this.clips.length < 4) {
          clip = {model: this.create(), start: time, ids: new Set()}
          this.clips.push(clip)
        }
        if (clip) {
          if (!clip.ids.size) {
            clip.start = time
            this.move!(clip.model, 0)
          }
          clip.ids.add(id)
          this.models.set(id, clip.model)
          return false
        }
      }
    }
    this.remove(id)
    this.models.set(id, this.open)
    return true
  }
  get animating() {
    return this.clips.some((c) => c.ids.size > 0)
  }
  tick(time: number, redraw: Set<number>): void {
    for (const c of this.clips) {
      if (!c.ids.size) continue
      const t = (time - c.start) / 640
      if (t >= 1) {
        for (const id of c.ids) {
          this.models.set(id, this.open!)
          redraw.add(id)
        }
        c.ids.clear()
      } else {
        this.move!(c.model, Math.max(0, t))
      }
    }
  }
  reset() {
    this.models.clear()
    for (const c of this.clips) c.ids.clear()
  }
  dispose() {
    this.reset()
    for (const c of this.clips) c.model.geometry?.dispose()
    this.open?.geometry?.dispose()
  }
}

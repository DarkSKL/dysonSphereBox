import * as T from 'three'
import {isArm, isBelt, modelKey} from '../catalog'
import {armEnds, endpoint} from '../connections'
import {Detail, Unpowered} from '../display'
import {frame, world} from '../planet'
import type {Workshop} from '../store'
import type {Entity, Settings, Site} from '../types'
import {drawEntity} from './entities'
import {InstancePool} from './instances'
import {VisibleShells} from './silhouette'
import type {PowerWarnings} from './warnings'
import {type Palette, stripes} from './palette'

// =============== 全球视角下的建筑与线路 ===============
// 以工程为单位缓存静止实例。旋转星球时只更新相机和光照，背面由深度缓冲遮挡。
// 常规蓝图直接绘制盒子模型。超出面数预算的型号复用多视角深度图集，仍遵循原有坐标、比例与朝向。
export class Overview {
  readonly root = new T.Group()
  readonly shells = new VisibleShells()
  private readonly structures = new InstancePool()
  private readonly routes = new InstancePool()
  private readonly paths = new T.LineSegments(new T.BufferGeometry(), new T.LineBasicMaterial({vertexColors: true}))
  private readonly pending = new Map<string, Entity[]>()
  private revision = -1
  private geometryRevision = -1
  private source?: Workshop
  private detail = -1
  private quality?: Settings['quality']
  private budget = 0
  casts = false
  constructor() {
    this.paths.frustumCulled = false
    this.root.add(this.paths, this.routes.root, this.structures.root)
    this.root.visible = false
  }
  refreshPower(): void {
    // 异步供需汇总完成后只更新建筑；运输线路仍复用原有缓冲。
    this.revision = -1
  }
  show(store: Workshop, art: Palette, settings: Settings, power: PowerWarnings): void {
    const detail = settings.enhancements ? Detail : 0
    const changed = this.source !== store || this.geometryRevision !== store.geometryRevision
    if (changed || this.revision !== store.revision || this.quality !== settings.quality || detail !== this.detail) {
      this.source = store
      this.geometryRevision = store.geometryRevision
      this.revision = store.revision
      this.quality = settings.quality
      this.detail = detail
      this.pending.clear()
      this.structures.clear()
      this.shells.clear()
      this.casts = false
      const paths: Entity[] = []
      for (const n of store.nodes.values()) {
        if (isBelt(n) || isArm(n)) {
          if (changed) paths.push(n)
          continue
        }
        const key = modelKey(n)
        let group = this.pending.get(key)
        if (!group) this.pending.set(key, (group = []))
        group.push(n)
      }
      this.budget = this.quality === 'fast' ? 68000 : this.quality === 'high' ? 480000 : 220000
      if (changed) this.network(paths, store, art)
    }
    if (!this.pending.size) return
    // 只提交本次到达的型号。载入中不在星球上临时画碰撞盒。
    for (const [key, group] of this.pending) {
      const entry = key ? art.library.get(key) : undefined
      if (entry?.status === 'loading') continue
      const geo = entry?.geometry
      const faces = geo ? (geo.index?.count ?? geo.getAttribute('position').count) / 3 : 0
      // 按同型号整个批次扣除预算。小型工厂里的一座物流塔不应因附近太阳能板较多而过早降级。
      const cost = faces * group.length
      const lod = cost > this.budget ? 2 : 0
      if (!lod) this.budget -= cost
      for (const n of group) {
        if (entry && (!lod || group.length < 128)) this.shells.add(n, entry)
        let flags = detail & ~(n.plan?.hidden ?? 0)
        // 沿用施工镜头的电网状态。供需按帧结算，远处的静态图集不启动负荷查询。
        if (
          !lod &&
          (n.item === 2210
            ? power.inactiveStar(n, store)
            : flags & Detail &&
              (n.item === 2201 || n.item === 2202 ? !power.energized(n, store) : power.forNode(n, store) === 'power'))
        )
          flags |= Unpowered
        if (!lod && flags & Detail) this.casts = true
        drawEntity(this.structures, art, n, store.nodes, lod, undefined, undefined, flags)
      }
      this.pending.delete(key)
    }
    this.structures.flush()
  }
  /** 占屏不到一像素的密集运输网络只提交真实连接，保留端口、悬空高度和断口，避免每个带点重复绘制。 */
  private network(nodes: Entity[], store: Workshop, art: Palette): void {
    this.routes.clear()
    this.paths.visible = nodes.length > 4096
    if (!this.paths.visible) {
      for (const n of nodes) drawEntity(this.routes, art, n, store.nodes, 1, undefined, store.reverse.get(n.id), 0)
      this.routes.flush()
      return
    }
    let geo = this.paths.geometry
    const capacity = nodes.length * 4
    if ((geo.getAttribute('position')?.count ?? 0) < capacity) {
      geo.dispose()
      geo = this.paths.geometry = new T.BufferGeometry()
      geo.setAttribute(
        'position',
        new T.BufferAttribute(new Float32Array(capacity * 3), 3).setUsage(T.DynamicDrawUsage),
      )
      geo.setAttribute(
        'color',
        new T.BufferAttribute(new Uint8Array(capacity * 3), 3, true).setUsage(T.DynamicDrawUsage),
      )
    }
    const position = geo.getAttribute('position'),
      color = geo.getAttribute('color')
    const a = new T.Vector3(),
      b = new T.Vector3(),
      ink = new T.Color()
    let i = 0
    function stroke(start: Site, end: Site, lift: number) {
      world(start, lift, a)
      world(end, lift, b)
      segment()
    }
    function segment() {
      position.setXYZ(i, a.x, a.y, a.z)
      position.setXYZ(i + 1, b.x, b.y, b.z)
      color.setXYZ(i++, ink.r, ink.g, ink.b)
      color.setXYZ(i++, ink.r, ink.g, ink.b)
    }
    for (const n of nodes) {
      if (isArm(n)) {
        const pins = armEnds(n, store.nodes)
        if (pins) {
          ink.set(0x6594ac)
          stroke(pins[0], pins[1], 0.82)
          continue
        }
      }
      ink.set(stripes[n.item - 2001] ?? 0x6594ac)
      const prev = n.input && store.nodes.get(n.input.id)
      const next = n.output && store.nodes.get(n.output.id)
      const inlet = prev && n.input && !isBelt(prev) && endpoint(prev, n.input.slot, true)
      const outlet = next && n.output && (isBelt(next) ? next : endpoint(next, n.output.slot, true))
      if (inlet) stroke(inlet, n, 0.23)
      if (outlet) stroke(n, outlet, 0.23)
      else if (!inlet && !store.neighbors(n.id).some((p) => isBelt(p) && p.output?.id === n.id)) {
        // 独立带点也可能被分拣器引用，不能把所有反向引用都当成相邻上游带。
        const forward = frame(n, n.yaw).north
        world(n, 0.23, a)
        b.copy(a).addScaledVector(forward, 0.56)
        a.addScaledVector(forward, -0.56)
        segment()
      }
    }
    geo.setDrawRange(0, i)
    position.needsUpdate = color.needsUpdate = true
  }
  reset(): void {
    this.pending.clear()
    this.casts = false
    this.source = undefined
    this.shells.clear()
    this.root.visible = false
    this.structures.clear()
    this.routes.clear()
  }
  dispose(): void {
    this.pending.clear()
    this.shells.clear()
    this.root.removeFromParent()
    this.paths.geometry.dispose()
    this.paths.material.dispose()
    this.routes.dispose()
    this.structures.dispose()
  }
}

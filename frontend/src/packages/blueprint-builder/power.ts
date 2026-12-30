import type {Vector3} from 'three'
import {info, isBelt, isPowerNode} from './catalog'
import {world} from './planet'
import {idleGeneration} from './generation'
import {capacity, nominal} from './production'
import type {Workshop} from './store'
import type {Entity} from './types'

// =============== 全球电网规划 ===============
// 网络与耗电设备分开索引。电塔、风机、信号塔按连接长度接入相邻电力节点，发电设备本身不向普通建筑供电。
// 供电圈在世界坐标中分桶，跨日期变更线与极点不需要额外判断。耗电中心只检查所属桶内的候选塔。
interface Pole {
  node: Entity
  center: Vector3
  radius: number
  reach: number
  parent: Pole
}
export interface PowerIsland {
  id: number
  towers: number
  users: number
  sources: number
  draw: number
  supply: number
  idleSupply: number
  charge: number
  discharge: number
  stored: number
  sample: number
}
const cell = (n: number) => Math.floor(n / 16)
const hash = (a: number, b: number, c: number) => a + 128 * b + 16384 * c
function visit(p: Vector3, r: number, fn: (k: number) => void): void {
  const xEnd = cell(p.x + r),
    yEnd = cell(p.y + r),
    zEnd = cell(p.z + r)
  for (let x = cell(p.x - r); x <= xEnd; x++)
    for (let y = cell(p.y - r); y <= yEnd; y++) {
      for (let z = cell(p.z - r); z <= zEnd; z++) fn(hash(x, y, z))
    }
}
function push<T>(map: Map<number, T[]>, key: number, value: T): void {
  const bucket = map.get(key)
  if (bucket) bucket.push(value)
  else map.set(key, [value])
}
function root(p: Pole): Pole {
  while (p.parent !== p) {
    p.parent = p.parent.parent
    p = p.parent
  }
  return p
}
const island = (id: number): PowerIsland => ({
  id,
  towers: 0,
  users: 0,
  sources: 0,
  draw: 0,
  supply: 0,
  idleSupply: 0,
  charge: 0,
  discharge: 0,
  stored: 0,
  sample: id,
})

export class PowerNetwork {
  readonly links = new Map<number, Entity[]>()
  readonly revision: number
  private readonly influence = new Map<number, Pole[]>()
  private readonly index = new Map<number, Pole[]>()
  private maxReach = 0
  private readonly poles = new Map<number, Pole>()
  private readonly membership = new WeakMap<Entity, number>()
  private totals = new Map<number, PowerIsland>()
  private totalsRevision = -1
  constructor(private store: Workshop) {
    this.revision = store.powerRevision
    const index = this.index
    for (const node of store.powerNodes.values()) {
      const center = world(node)
      const {radius, reach} = info(node.item)
      this.maxReach = Math.max(this.maxReach, reach)
      const p = {node, center, radius, reach} as Pole
      p.parent = p
      push(index, hash(cell(center.x), cell(center.y), cell(center.z)), p)
      if (radius) visit(center, radius, (key) => push(this.influence, key, p))
      this.poles.set(node.id, p)
    }
    for (const p of this.poles.values()) {
      if (!p.reach) continue
      const edges: {other: Pole; length: number}[] = []
      visit(p.center, p.reach, (key) => {
        for (const other of index.get(key) ?? []) {
          if (other === p || p.reach < other.reach || (p.reach === other.reach && p.node.id < other.node.id)) continue
          const length = p.center.distanceToSquared(other.center)
          if (length <= p.reach * p.reach) edges.push({other, length})
        }
      })
      // 只保留连通所需边，避免大面积铺设后形成重叠的连线网。
      edges.sort((a, b) => a.length - b.length)
      for (const {other} of edges) {
        const a = root(p),
          b = root(other)
        if (a === b) continue
        const first = a.node.id < b.node.id ? a : b
        const last = first === a ? b : a
        last.parent = first
        push(this.links, p.node.id, other.node)
      }
    }
  }
  /** 覆盖区和电网边可能穿过画面，即使两端模型都在屏外。复用供电索引按 16 米区块粗筛。
   * 每条边都记在连接距离较长的一端。保留整段连线和出线高度。
   */
  visibleConnections(
    intersects: (center: Vector3, radius: number) => boolean,
    emit: (n: Entity, links: readonly Entity[]) => void,
  ): void {
    for (const bucket of this.index.values()) {
      if (!intersects(bucket[0].center, 16 * Math.sqrt(3) + this.maxReach + 5)) continue
      for (const p of bucket) {
        const links = this.links.get(p.node.id)
        if (!p.radius && !links?.length) continue
        if (intersects(p.center, Math.max(p.radius, links?.length ? p.reach : 0) + 5)) emit(p.node, links ?? [])
      }
    }
  }
  /** 预览电塔或发电机时，实际可达的每个独立电网只连最近的一点。可以看出在该位置能否桥接两个电网。 */
  connections(n: Entity): Entity[] {
    if (!isPowerNode(n.item) || !this.poles.size) return []
    const center = world(n)
    const reach = info(n.item).reach
    const nearest = new Map<number, {node: Entity; distance: number}>()
    visit(center, Math.max(reach, this.maxReach), (key) => {
      for (const other of this.index.get(key) ?? []) {
        if (n.id === other.node.id) continue
        const d = center.distanceToSquared(other.center)
        if (d > Math.max(reach, other.reach) ** 2 || d < 1e-6) continue
        const id = root(other).node.id
        if (d < (nearest.get(id)?.distance ?? Infinity)) nearest.set(id, {node: other.node, distance: d})
      }
    })
    return [...nearest.values()].map((v) => v.node)
  }
  /** 相交供电圈采用离耗电中心最近的塔。叠放设备依底座，抬高的独立设备保留实际高度。 */
  network(n: Entity): number {
    const direct = this.poles.get(n.id)
    if (direct) return root(direct).node.id
    const cached = this.membership.get(n)
    if (cached !== undefined) return cached
    const p = world(n.parent ? {...n, h: 0} : n)
    let best = Infinity,
      id = 0
    for (const t of this.influence.get(hash(cell(p.x), cell(p.y), cell(p.z))) ?? []) {
      const d = t.center.distanceToSquared(p)
      if (d <= t.radius * t.radius && d < best) {
        best = d
        id = root(t).node.id
      }
    }
    this.membership.set(n, id)
    return id
  }
  /** 0 号汇总未接入的耗电设备。仅调整建筑显示时保留供需缓存。 */
  get measured(): boolean {
    return this.store.loadRevision === this.totalsRevision
  }
  summary(): ReadonlyMap<number, PowerIsland> {
    if (this.store.loadRevision === this.totalsRevision) return this.totals
    const check = this.summarySteps()
    for (;;) {
      const next = check.next()
      if (next.done) return next.value
    }
  }
  /** 分帧检查先在私有表累计，结束后才更新缓存。中途切走或撤销不会暴露半张电网。 */
  *summarySteps(): Generator<number, ReadonlyMap<number, PowerIsland>> {
    const revision = this.store.loadRevision
    if (revision === this.totalsRevision) return this.totals
    const totals = new Map<number, PowerIsland>()
    let i = 0
    for (const n of this.store.nodes.values()) {
      if (++i % 256 === 0) yield i / this.store.nodes.size
      if (isBelt(n) || (!isPowerNode(n.item) && !nominal(n))) continue
      const id = this.network(n)
      let group = totals.get(id)
      if (!group) totals.set(id, (group = island(id)))
      const {draw, supply} = capacity(n)
      if (n.item === 2206 || n.item === 2207) {
        group.charge += draw
        group.discharge += supply
        if (n.item === 2207) group.stored += info(n.item).properties['蓄电量'] ?? 0
      }
      if (info(n.item).radius) group.towers++
      if (draw) {
        if (!group.users) group.sample = n.id
        group.users++
        group.draw += draw
      }
      if (supply) {
        group.supply += supply
        group.idleSupply += idleGeneration(n, supply)
        group.sources++
      }
    }
    if (this.store.loadRevision === revision) {
      this.totals = totals
      this.totalsRevision = revision
    }
    return totals
  }
  /** 只读取当前设备所属的电网。没有接入的设备之间不能传电。 */
  reading(n: Entity) {
    const id = this.network(n)
    const group = id ? this.summary().get(id) : undefined
    const supply = group?.supply ?? 0,
      draw = group?.draw ?? 0
    const actual = Math.min(draw, supply)
    const load = supply ? actual / supply : 1
    const coverage = supply ? (draw ? actual / draw : 1) : 0
    const performance = draw ? supply : (group?.idleSupply ?? 0)
    return {id, group, supply, draw, actual, load, coverage, performance}
  }
  status(n: Entity): string {
    const id = this.network(n)
    const group = this.summary().get(id)
    if (!id || !group) return '未接电网'
    if (!group.supply) return '本网无电源'
    if (group.draw > group.supply) return '本网缺电'
    return '电力充足'
  }
}
const networks = new WeakMap<Workshop, PowerNetwork>()
export function powerGrid(w: Workshop): PowerNetwork {
  let grid = networks.get(w)
  if (!grid || grid.revision !== w.powerRevision) networks.set(w, (grid = new PowerNetwork(w)))
  return grid
}
export function covered(n: Entity, w: Workshop): boolean {
  return !nominal(n) || !!powerGrid(w).network(n)
}

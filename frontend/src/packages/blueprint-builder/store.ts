import {isArm, isBelt, isLab, isPowerNode, stackPitch} from './catalog'
import {trimSorter} from './sorter-anchor'
import {releasePort} from './logistics'
import {Spatial} from './collision'
import {hull} from './connections'
import {gridKey} from './planet'
import type {BlueprintCover} from './api/contract'
import type {Change, Delta, Design, Entity, ImportOrigin, Link, Site} from './types'

// =============== 编辑记录关系 ===============
// 引用始终使用稳定 ID，删除和撤销不按数组位置重编号。地图、连接和场景只更新本次受影响的邻居。
export function related(o: Entity): number[] {
  const ids: number[] = []
  if (o.input) ids.push(o.input.id)
  if (o.output) ids.push(o.output.id)
  if (o.parent != null) ids.push(o.parent)
  return ids
}
export function remap(o: Entity, ids: ReadonlyMap<number, number>, keepExternal: boolean): Entity {
  const resolve = (id: number) => ids.get(id) ?? (keepExternal ? id : undefined)
  const link = (p?: Link) => {
    if (!p) return
    const id = resolve(p.id)
    return id == null ? undefined : {...p, id}
  }
  return {
    ...o,
    id: resolve(o.id)!,
    input: link(o.input),
    output: link(o.output),
    parent: o.parent == null ? undefined : resolve(o.parent),
  }
}
const sameLink = (a?: Link, b?: Link) =>
  a === b ||
  (a?.id === b?.id && a?.slot === b?.slot && a?.own === b?.own && a?.offset === b?.offset && a?.pin === b?.pin)
const samePose = (a: Entity, b: Entity) =>
  a.id === b.id &&
  a.item === b.item &&
  a.model === b.model &&
  a.x === b.x &&
  a.y === b.y &&
  a.h === b.h &&
  a.yaw === b.yaw &&
  a.tilt === b.tilt &&
  a.parent === b.parent &&
  a.pasteGroup === b.pasteGroup &&
  sameLink(a.input, b.input) &&
  sameLink(a.output, b.output)

interface Transaction {
  displayOnly?: boolean
  label: string
  before: Entity[]
  after: Entity[]
  oldCover?: BlueprintCover
  cover?: BlueprintCover
  oldTitle: string
  title: string
  oldDescription: string
  description: string
  from: number
  to: number
}
export class Workshop {
  readonly nodes = new Map<number, Entity>()
  readonly spatial = new Spatial()
  readonly reverse = new Map<number, Set<number>>()
  readonly belts = new Map<string, number>()
  readonly counts = new Map<number, number>()
  readonly powerNodes = new Map<number, Entity>()
  powerRevision = 0
  loadRevision = 0
  readonly origin?: ImportOrigin
  readonly createdAt?: number
  cover?: BlueprintCover
  name: string
  description: string
  revision = 0
  geometryRevision = 0
  saved = 0
  private last = 0
  private sequence = 1
  private pasteSequence = 1
  get nextPasteGroup(): number {
    return this.pasteSequence
  }
  private readonly history: Transaction[] = []
  private readonly future: Transaction[] = []
  private historyWeight = 0
  onChange?: (change: Change) => void

  constructor(plan: Design) {
    this.name = plan.name
    this.description = plan.description
    this.origin = plan.origin
    this.createdAt = plan.createdAt
    this.cover = plan.cover
    for (const o of plan.entities) {
      if (this.nodes.has(o.id) || o.id <= 0) throw Error('建筑编号重复或无效')
      this.sequence = Math.max(this.sequence, o.id + 1)
      this.add(o)
    }
    for (const o of this.nodes.values()) this.spatial.add(o, hull(o, this.nodes, this.reverse.get(o.id)))
  }
  get dirty(): boolean {
    return this.revision !== this.saved
  }
  get canUndo(): boolean {
    return !!this.history.length
  }
  get canRedo(): boolean {
    return !!this.future.length
  }
  design(): Design {
    return {
      name: this.name,
      description: this.description,
      ...(this.createdAt !== undefined && {createdAt: this.createdAt}),
      ...(this.cover && {cover: this.cover}),
      // 拆除、移动和撤销会改变 Map 的插入顺序。只在生成快照时按稳定编号排列，
      // 使整图及关联输入输出在撤销后恢复相同的原生编号，避免自动同步重排无关建筑。
      entities: Array.from(this.nodes.values()).sort((a, b) => a.id - b.id),
      origin: this.origin,
    }
  }
  private count(item: number, step: number): void {
    const n = (this.counts.get(item) || 0) + step
    if (n) this.counts.set(item, n)
    else this.counts.delete(item)
  }
  private add(node: Entity): void {
    this.nodes.set(node.id, node)
    if (node.pasteGroup != null) this.pasteSequence = Math.max(this.pasteSequence, node.pasteGroup + 1)
    this.count(node.item, 1)
    if (isPowerNode(node.item)) {
      this.powerNodes.set(node.id, node)
      this.powerRevision++
    }
    if (isBelt(node)) this.belts.set(gridKey(node), node.id)
    for (const ref of related(node)) {
      let links = this.reverse.get(ref)
      if (!links) this.reverse.set(ref, (links = new Set()))
      links.add(node.id)
    }
  }
  private drop(o: Entity): void {
    this.nodes.delete(o.id)
    this.count(o.item, -1)
    if (this.powerNodes.delete(o.id)) this.powerRevision++
    if (isBelt(o)) this.belts.delete(gridKey(o))
    this.spatial.remove(o.id)
    for (const ref of related(o)) {
      const list = this.reverse.get(ref)
      list?.delete(o.id)
      if (!list?.size) this.reverse.delete(ref)
    }
  }
  at(p: Site): Entity | undefined {
    const id = this.belts.get(gridKey(p))
    return id ? this.nodes.get(id) : undefined
  }
  neighbors(id: number): Entity[] {
    const result: Entity[] = []
    for (const key of this.reverse.get(id) ?? []) {
      const value = this.nodes.get(key)
      if (value) result.push(value)
    }
    return result
  }
  occupied(id: number, slot: number, except?: number): boolean {
    if (slot < 0) return false
    return this.neighbors(id).some(
      (o) =>
        o.id !== except &&
        ((o.input?.id === id && o.input.slot === slot) || (o.output?.id === id && o.output.slot === slot)),
    )
  }
  /** 聚焦整列时只走叠放关系，顶部配送器和托住小仓库的分流器一起取景。 */
  column(node: Entity): Entity[] {
    if (!stackPitch(node.item) && node.item !== 2107) return [node]
    const found = new Map([[node.id, node]])
    for (const n of found.values()) {
      const parent = n.parent != null ? this.nodes.get(n.parent) : undefined
      if (parent && stackPitch(parent.item)) found.set(parent.id, parent)
      for (const child of this.neighbors(n.id))
        if (child.parent === n.id && (stackPitch(child.item) || child.item === 2107)) found.set(child.id, child)
    }
    return [...found.values()]
  }
  /** 研究站共享生产模式和机型。只沿真实上下连接扩展，不能把邻近的另一列带入。 */
  labColumns(nodes: readonly Entity[]): Entity[] {
    if (!nodes.some(isLab)) return nodes.slice()
    const found = new Map(nodes.map((n) => [n.id, n]))
    for (const n of found.values()) {
      if (!isLab(n)) continue
      const parent = n.parent != null ? this.nodes.get(n.parent) : undefined
      if (parent && isLab(parent)) found.set(parent.id, parent)
      for (const child of this.neighbors(n.id)) if (child.parent === n.id && isLab(child)) found.set(child.id, child)
    }
    return Array.from(found.values())
  }
  /** 拆除、升级的连锁默认不跨级。产能和反向跟完整连续带，均不越过汇流点。 */
  chain(node: Entity, sameGrade = true): Entity[] {
    if (!isBelt(node)) return [node]
    const result = [node],
      seen = new Set([node.id])
    const upstream = (e: Entity) => this.neighbors(e.id).filter((n) => isBelt(n) && n.output?.id === e.id)
    for (const forward of [true, false]) {
      let current = node
      for (;;) {
        const inputs = forward ? [] : upstream(current)
        const next: Entity | undefined = forward
          ? this.nodes.get(current.output?.id ?? -1)
          : inputs.length === 1
            ? inputs[0]
            : undefined
        if (
          !next ||
          !isBelt(next) ||
          (sameGrade && next.item !== node.item) ||
          seen.has(next.id) ||
          (forward && upstream(next).length > 1)
        )
          break
        seen.add(next.id)
        result.push(next)
        current = next
      }
    }
    return result
  }
  /** 补全依赖的悬臂、叠放件及其上层。先算出完整影响集，红叉和最终提交共用该结果。 */
  dependents(initial: Iterable<number>): Set<number> {
    const ids = new Set(initial)
    for (const id of ids)
      for (const n of this.neighbors(id)) {
        if (isArm(n) || n.parent === id) ids.add(n.id)
      }
    return ids
  }
  deletion(initial: Iterable<number>): Delta {
    const ids = this.dependents(initial)
    const put = new Map<number, Entity>()
    const edges = new Set<number>()
    for (const id of ids) {
      const item = this.nodes.get(id)
      if (!item) continue
      for (const n of this.neighbors(id)) {
        if (ids.has(n.id)) continue
        if (isBelt(n)) edges.add(n.id)
        put.set(n.id, {
          ...(put.get(n.id) ?? n),
          input: n.input && !ids.has(n.input.id) ? n.input : undefined,
          output: n.output && !ids.has(n.output.id) ? n.output : undefined,
        })
      }
      if (!isBelt(item)) continue
      for (const link of [item.input, item.output]) {
        if (!link || ids.has(link.id)) continue
        const host = put.get(link.id) ?? this.nodes.get(link.id)
        if (host) {
          if (isBelt(host)) edges.add(host.id)
          const next = releasePort(host, link.slot, item.input === link)
          if (next !== host) put.set(host.id, next)
        }
      }
    }
    const keeps = (id: number) => !ids.has(id)
    for (const id of edges)
      for (const n of this.neighbors(id)) {
        if (!isArm(n) || ids.has(n.id) || put.has(n.id)) continue
        const trimmed = trimSorter(this, n, keeps)
        if (trimmed !== n) put.set(n.id, trimmed)
      }
    return {label: '拆除 ' + ids.size + ' 个对象', remove: [...ids], put: [...put.values()]}
  }

  // =============== 增量事务和历史 ===============
  // 一次拖动、一次连锁或一批设置对应一条事务。分配临时编号、检查双向引用后才更改现有文档。
  commit(d: Delta): number[] {
    if (
      !d.put.length &&
      !d.remove.length &&
      d.name === undefined &&
      d.description === undefined &&
      d.cover === undefined
    )
      return []
    const mapping = new Map<number, number>()
    let seq = this.sequence
    for (const o of d.put) {
      if (!Number.isSafeInteger(o.id) || o.id === 0) throw Error('无效的建筑编号')
      if (o.id < 0) mapping.set(o.id, seq++)
      else if (!this.nodes.has(o.id)) throw Error('原建筑已不存在，请重新选择')
    }
    if (seq > 2147483648) throw Error('建筑编号已用尽')
    const after = d.put.map((o) => (mapping.size ? remap(o, mapping, true) : o))
    const changed = new Set(after.map((o) => o.id))
    if (changed.size !== after.length) throw Error('同一批操作重复修改了建筑')
    const removed = new Set(d.remove)
    for (const id of removed) if (!this.nodes.has(id) || changed.has(id)) throw Error('拆除目标无效')
    const exists = (id: number) => changed.has(id) || (!removed.has(id) && this.nodes.has(id))
    for (const o of after)
      if (o.id <= 0 || related(o).some((ref) => ref === o.id || !exists(ref))) throw Error('存在未连接的引用')
    for (const id of removed)
      for (const n of this.reverse.get(id) ?? []) {
        if (!changed.has(n) && !removed.has(n)) throw Error('仍有建筑连接到拆除对象')
      }
    if (this.nodes.size + mapping.size - removed.size > 300000) throw Error('超出蓝图建筑数量上限')
    this.sequence = seq
    const touched = new Set([...removed, ...changed])
    const before: Entity[] = []
    for (const id of touched) {
      const old = this.nodes.get(id)
      if (old) before.push(old)
    }
    const t = {
      displayOnly: d.displayOnly,
      before,
      after,
      label: d.label,
      oldCover: this.cover,
      cover: d.cover === undefined ? this.cover : (d.cover ?? undefined),
      oldTitle: this.name,
      title: d.name ?? this.name,
      oldDescription: this.description,
      description: d.description ?? this.description,
      from: this.revision,
      to: ++this.last,
    }
    this.future.length = 0
    this.history.push(t)
    this.historyWeight += before.length + after.length
    while (this.history.length > 1 && (this.history.length > 160 || this.historyWeight > 150000)) {
      const old = this.history.shift()!
      this.historyWeight -= old.before.length + old.after.length
    }
    this.apply(t, true)
    return after.map((o) => o.id)
  }
  private apply(t: Transaction, forward: boolean): void {
    const before = forward ? t.before : t.after,
      after = forward ? t.after : t.before
    const touched = new Set<number>()
    const mark = (o: Entity) => {
      touched.add(o.id)
      for (const id of related(o)) touched.add(id)
      for (const n of this.reverse.get(o.id) ?? []) touched.add(n)
    }
    // 仅改配方和工况时不重建碰撞盒、反向链接、分桶和小地图；保留 Map 顺序，导入图仅修改设置也可原序回写。
    const settingsOnly = before.length === after.length && before.every((o, i) => samePose(o, after[i]))
    if (settingsOnly) {
      for (const [i, o] of after.entries()) {
        const old = before[i]
        this.nodes.set(o.id, o)
        this.spatial.entries.get(o.id)!.node = o
        if (this.powerNodes.has(o.id)) this.powerNodes.set(o.id, o)
        if (o.item === 2209 && old.params[0] !== o.params[0]) touched.add(o.id)
        if (o.item === 2210 && (old.plan?.fuel === 0) !== (o.plan?.fuel === 0)) touched.add(o.id)
      }
    } else {
      this.geometryRevision++
      before.forEach(mark)
      for (const o of before) this.drop(o)
      for (const o of after) this.add(o)
      after.forEach(mark)
      for (const id of touched) {
        const o = this.nodes.get(id)
        if (o) this.spatial.add(o, hull(o, this.nodes, this.reverse.get(o.id)))
      }
    }
    const displayOnly = settingsOnly && t.displayOnly
    if (!displayOnly) this.loadRevision++
    this.revision = forward ? t.to : t.from
    this.name = forward ? t.title : t.oldTitle
    this.description = forward ? t.description : t.oldDescription
    this.cover = forward ? t.cover : t.oldCover
    this.onChange?.({before, after, touched, displayOnly, label: t.label, undo: !forward})
  }
  undo(): string {
    const t = this.history.pop()
    if (!t) return ''
    this.historyWeight -= t.before.length + t.after.length
    this.future.push(t)
    this.apply(t, false)
    return t.label
  }
  redo(): string {
    const t = this.future.pop()
    if (!t) return ''
    this.historyWeight += t.before.length + t.after.length
    this.history.push(t)
    this.apply(t, true)
    return t.label
  }
}

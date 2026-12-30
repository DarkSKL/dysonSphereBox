import {beltRate, info, isArm, isBelt, isLab, isStation} from './catalog'
import {portItem, stationStack} from './logistics'
import {capacity, fmt, manufacturing, recipeOf, throughput, utilization} from './production'
import type {Workshop} from './store'
import type {Entity, Part, Delta} from './types'

// =============== 物料接驳校核 ===============
// 以分拣器与端点为有限通道，按实际过滤器和相邻配方限制可服务的物品。
// 同一个无过滤分拣器不能把全部运力同时给多种原料，同一带节上的分拣器也不能叠加出超过带速的总量。
interface LinkCapacity {
  mask: number
  rate: number
}
interface Group {
  limit: number
  routes: LinkCapacity[]
}
interface Bound {
  rate: number
  ratio: number
  reason: string
}
export interface PortCapacity {
  input: number
  output: number
  arms: number
  ratio: number
  reason: string
  count: number
  planned: number
}
interface Run {
  station?: number
  stack: number
  marker: number
  source: number
  speed: number
  uptake: boolean
  deposit: boolean
}
interface Index {
  revision: number
  runs: Map<number, Run>
  reports: Map<number, PortCapacity>
  waiting: Map<number, boolean>
}
const indices = new WeakMap<Workshop, Index>()
function indexOf(w: Workshop): Index {
  let entry = indices.get(w)
  if (!entry || entry.revision !== w.revision) {
    entry = {revision: w.revision, runs: new Map(), reports: new Map(), waiting: new Map()}
    indices.set(w, entry)
  }
  return entry
}
// =============== 建造画面的待料提示 ===============
// 83.6、90.5 秒，接到空带的分拣器并不使短横消失。只标注明确无来料入口的设备。
// 仅向上游试探短直链。遇到物品标记、投料、汇流、回路或长线就保留未知状态，不给规划产量扣量。
function emptyBelt(w: Workshop, start: Entity): boolean {
  let n = start
  for (let i = 0; i < 32; i++) {
    if (n.input || n.params[0]) return false
    let prev: Entity | undefined
    for (const id of w.reverse.get(n.id) ?? []) {
      const candidate = w.nodes.get(id)
      if (candidate?.output?.id !== n.id) continue
      if (prev || !isBelt(candidate)) return false
      prev = candidate
    }
    if (!prev) return true
    n = prev
  }
  return false
}
export function waitingForFeed(w: Workshop, n: Entity): boolean {
  if (n.input || !n.recipe || !manufacturing(n.item) || isLab(n) || !utilization(n)) return false
  const cache = indexOf(w).waiting
  const known = cache.get(n.id)
  if (known != null) return known
  let waiting = true
  for (const id of w.reverse.get(n.id) ?? []) {
    const arm = w.nodes.get(id)
    if (arm?.output?.id !== n.id) continue
    const source = isArm(arm) && arm.input ? w.nodes.get(arm.input.id) : undefined
    if (!source || !isBelt(source) || !emptyBelt(w, source)) {
      waiting = false
      break
    }
  }
  cache.set(n.id, waiting)
  return waiting
}
/** 跟踪无岔路的连续带，取各级最低带速和输出口实际筛选。手工带标记是注释，不强制过滤。 */
function lane(w: Workshop, start: Entity): Run {
  const cache = indexOf(w).runs
  const found = cache.get(start.id)
  if (found) return found
  const run: Run = {marker: start.id, source: 0, stack: 1, speed: Infinity, uptake: false, deposit: false}
  const line = w.chain(start, false)
  for (const n of line) {
    run.marker = Math.min(run.marker, n.id)
    if (n.input) {
      const item = portItem(n, w.nodes)
      if (item) {
        run.source = item
        const host = w.nodes.get(n.input.id)
        if (host && isStation(host)) {
          const port = 192 + 4 * n.input.slot
          const slot = host.params[port + 1] - 1
          if (host.params[port] === 1) {
            run.station = host.id
            run.stack = host.params[6 * slot + 3] > 0 ? stationStack(host) : 0
          }
        }
      }
    }
    for (const arm of w.neighbors(n.id))
      if (isArm(arm)) {
        if (arm.input?.id === n.id) run.uptake = true
        if (arm.output?.id === n.id) run.deposit = true
      }
    cache.set(n.id, run)
  }
  // 途中另有投料时不能把站口的专用货包容量套给混线。合流点已由 chain 隔离。
  if (run.deposit) {
    run.source = 0
    run.stack = 1
    run.station = undefined
  }
  for (const n of line) run.speed = Math.min(run.speed, beltRate(n.item) * 60 * layers(n, run))
  return run
}
function layers(n: Entity, run: Run): number {
  const value = n.plan?.stack ?? run.stack
  return run.station ? Math.min(value, run.stack) : value
}
/** 带段面板、整线预检与机器接驳共用同一条带路。速度单位是件/分钟。 */
export function beltBudget(w: Workshop, n: Entity) {
  if (!isBelt(n)) return
  const run = lane(w, n)
  const stack = layers(n, run)
  return {station: run.station, limit: run.stack, stack, rate: beltRate(n.item) * 60 * stack, speed: run.speed}
}
/** 显式设置应用到连通整线，允许跨级，遇汇流停止。恢复自动时仅移除规划层数。 */
export function setLineStack(w: Workshop, n: Entity, stack?: number): Delta {
  if (!isBelt(n) || (stack != null && (!Number.isInteger(stack) || stack < 1 || stack > 4)))
    throw Error('无效的传送带集装层数')
  const put = w
    .chain(n, false)
    .filter((s) => s.plan?.stack !== stack)
    .map((s) => ({...s, plan: {...s.plan, stack}}))
  return {label: stack ? '调整整线集装层数' : '恢复整线自动集装', put, remove: []}
}
function labStack(w: Workshop, o: Entity): Entity[] {
  if (!isLab(o)) return [o]
  const ids = new Set([o.id])
  const list = [o]
  for (const id of ids) {
    for (const n of w.neighbors(id))
      if (n.parent === id && isLab(n) && !ids.has(n.id)) {
        list.push(n)
        ids.add(n.id)
      }
  }
  return list
}
function groupOf(w: Workshop, n: Entity, items: Part[], incoming: boolean): Map<number, Group> {
  const groups = new Map<number, Group>()
  for (const arm of w.neighbors(n.id)) {
    if (!isArm(arm) || (incoming ? arm.output : arm.input)?.id !== n.id) continue
    const other = w.nodes.get((incoming ? arm.input : arm.output)?.id ?? 0)
    if (!other) continue
    const run = isBelt(other) ? lane(w, other) : undefined
    const recipe = manufacturing(other.item) ? recipeOf(other) : undefined
    const accepts = recipe ? (incoming ? recipe.outputs : recipe.inputs) : undefined
    let mask = 0
    for (let i = 0; i < items.length; i++) {
      const id = items[i].id
      if (arm.filter && arm.filter !== id) continue
      if (incoming && run?.source && run.source !== id) continue
      if (accepts && !accepts.some((p) => p.id === id)) continue
      mask |= 1 << i
    }
    if (!mask) continue
    const key = run?.marker ?? other.id
    let group = groups.get(key)
    if (!group) groups.set(key, (group = {limit: run?.speed ?? Infinity, routes: []}))
    group.routes.push({mask, rate: throughput(arm)})
  }
  return groups
}
function linked(groups: Map<number, Group>, mask: number): number {
  let sum = 0
  for (const group of groups.values()) {
    let flow = 0
    for (const arm of group.routes) if (arm.mask & mask) flow += arm.rate
    sum += Math.min(group.limit, flow)
  }
  return sum
}
/** 原版单侧配方只有少数几种物品，直接枚举物料子集求公共负荷上限。瓶颈可定位到具体缺口。 */
function bound(groups: Map<number, Group>, items: Part[], incoming: boolean): Bound {
  const full = (1 << items.length) - 1
  let ratio = 1,
    reason = ''
  for (let mask = 1; mask <= full; mask++) {
    let needed = 0
    for (let i = 0; i < items.length; i++) if (mask & (1 << i)) needed += items[i].n
    if (needed < 1e-6) continue
    const available = linked(groups, mask)
    if (available / needed < ratio - 1e-6) {
      ratio = available / needed
      const parts = items.filter((_, i) => mask & (1 << i))
      const names =
        parts.length > 2
          ? info(parts[0].id).name + '等 ' + parts.length + ' 种物品'
          : parts.map((p) => info(p.id).name).join('、')
      reason = names + (incoming ? '进料' : '出料') + '缺 ' + fmt(needed - available, 1) + '/min'
    }
  }
  return {rate: linked(groups, full), ratio, reason}
}
function merge(items: Part[]): Part[] {
  const sum = new Map<number, number>()
  for (const p of items) sum.set(p.id, (sum.get(p.id) ?? 0) + p.n)
  return [...sum].map(([id, n]) => ({id, n}))
}
export function ports(n: Entity, w: Workshop): PortCapacity {
  const cache = indexOf(w).reports
  const known = cache.get(n.id)
  if (known) return known
  if (isLab(n) && n.parent) {
    const parent = w.nodes.get(n.parent)
    if (parent && isLab(parent)) return ports(parent, w)
  }
  const stack = labStack(w, n)
  const stats = stack.map(capacity)
  const inputs = merge(stats.flatMap((s) => s.inputs))
  const outputs = merge(stats.flatMap((s) => s.outputs))
  const arms = w.neighbors(n.id).filter(isArm).length
  const a = bound(groupOf(w, n, inputs, true), inputs, true)
  const b = bound(groupOf(w, n, outputs, false), outputs, false)
  const value: PortCapacity = {
    input: a.rate,
    output: b.rate,
    arms,
    count: stack.length,
    ratio: Math.min(a.ratio, b.ratio),
    reason: !arms && (inputs.length || outputs.length) ? '没有连接分拣器' : a.ratio < b.ratio ? a.reason : b.reason,
    planned: outputs[0]?.n ?? 0,
  }
  for (const o of stack) cache.set(o.id, value)
  return value
}

export interface LaneLimit {
  id: number
  requested: number
  speed: number
  incoming: boolean
}
/** 只统计单向取货或单向放货的传送带，且该物品没有其他可选通道。混合取放和岔路不作超载结论。 */
export function sharedLanes(w: Workshop): LaneLimit[] {
  const check = laneSteps(w)
  for (;;) {
    const next = check.next()
    if (next.done) return next.value
  }
}
export function* laneSteps(w: Workshop): Generator<number, LaneLimit[]> {
  const rates = new Map<number, LaneLimit>()
  let i = 0
  for (const n of w.nodes.values()) {
    if (++i % 128 === 0) yield i / w.nodes.size
    if (n.parent || !manufacturing(n.item) || !w.reverse.has(n.id) || !recipeOf(n)) continue
    const stack = labStack(w, n).map(capacity)
    for (const incoming of [true, false]) {
      const items = merge(stack.flatMap((v) => (incoming ? v.inputs : v.outputs)))
      const groups = groupOf(w, n, items, incoming)
      items.forEach((item, i) => {
        const matches = [...groups].filter(([, group]) => group.routes.some((r) => r.mask & (1 << i)))
        if (matches.length !== 1) return
        const id = matches[0][0]
        const run = indexOf(w).runs.get(id)
        if (!run || (run.uptake && run.deposit)) return
        const row = rates.get(id) ?? {id, incoming, requested: 0, speed: run.speed}
        row.requested += item.n
        rates.set(id, row)
      })
    }
  }
  return [...rates.values()].filter((row) => row.requested > row.speed + 1e-6)
}

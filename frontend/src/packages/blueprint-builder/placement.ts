import {fuelType} from './generation'
import {beltPorts, releasePort, stationParams, storageSettings} from './logistics'
import {
  grade,
  isArm,
  isBelt,
  isLab,
  researching,
  isStation,
  isStore,
  label,
  heightLimit,
  stackLimit,
  make,
  modelIds,
  param,
  recipes,
  stackPitch,
} from './catalog'
import {armCenter, armEnds, armError, armLevel, beltError, hull, moveLink} from './connections'
import {restoreRamp, subCell} from './belt-ramp'
import {boxes, pasteGroup, Spatial} from './collision'
import {bearing, cells, distance, gridKey, offset, pitchX, pole, snap, transfer, wrap} from './planet'
import {manufacturing} from './production'
import {sorterLink, sorterSlots, trimSorter} from './sorter-anchor'
import {attachedSorters, matchSorters} from './sorter-pattern'
import {related, remap, Workshop} from './store'
import type {Delta, Entity, Link, Site, Slot, Tool} from './types'

// =============== 放置计划 ===============
// 所有放置操作先建立可检查的候选集合。确认时复用预览，不再根据变化后的相机进行第二次取点。
export interface Proposal {
  delta: Delta
  error: string
  invalid: Set<number>
  links?: {matched: number; expected: number}
}
export const propose = (label: string, put: Entity[], error = ''): Proposal => ({
  delta: {put, remove: [], label},
  error,
  invalid: new Set(error ? put.map((o) => o.id) : []),
})
export function template(item: number, p: Site, tool: Tool, id = -1): Entity {
  const node = make(item, p, id, tool.yaw, tool.variant)
  const s = tool.source
  if (!s || s.item !== item) {
    // 新建的燃料电站先显示待加料。没有库存信息的旧工程和游戏蓝图保留原额定规划。
    if (fuelType(item)) node.plan = {fuel: 0}
    return node
  }
  // 单体复建时不带原建筑的端口、旧带编号或分流器优先级。整组选区另由 copySelection 迁移。
  if (isStation(node) || item === 2030) {
    const applied = copySettings(s, node)
    if (applied) return {...applied, plan: s.plan && {...s.plan}}
  }
  if (item === 2020) return {...node, plan: s.plan && {...s.plan}}
  return {
    ...node,
    recipe: s.recipe,
    params: s.params.slice(),
    plan: s.plan && {...s.plan},
    filter: s.filter,
    content: s.content,
  }
}
function attachment(store: Workshop, node: Entity, host: Entity): string {
  if (node.item === 2107 && !isStore(host)) return '配送器需要放在储物仓上方'
  if ([2030, 2313].includes(node.item) && !isBelt(host)) return '请选择传送带'
  // 光标指到下层时沿承托关系找到本列顶层。遇到异类部件（如配送器）即停止。
  if (!isBelt(host)) {
    const seen = new Set<number>()
    while (!seen.has(host.id)) {
      seen.add(host.id)
      const child = store.neighbors(host.id).find((n) => n.parent === host.id)
      if (!child) break
      if (child.item !== node.item && !(node.item === 2107 && isStore(child))) return '上方已有建筑'
      host = child
    }
  }
  if (store.neighbors(host.id).some((o) => o.parent === host.id)) return '上方已有建筑'
  if (host.item === node.item && !stackPitch(node.item)) return '此建筑不支持叠放'
  node.parent = host.id
  node.x = host.x
  node.y = host.y
  node.h = host.h + (isBelt(host) ? 0 : stackPitch(host.item))
  node.yaw = host.yaw
  if (isLab(host)) {
    node.recipe = host.recipe
    node.params = host.params.slice()
    node.plan = host.plan && {...host.plan}
  }
  return verticalError(node, store.nodes) || (node.h > heightLimit(node) ? '已达可建高度上限' : '')
}

/** 高度和同类层数分别校验，分流器上的第一只小仓库仍按第一层计。 */
export function verticalError(node: Entity, nodes: ReadonlyMap<number, Entity>): string {
  // 宿主随选区移动后必须仍在同一个落点。喷涂机可以保留原朝向，反转下层带不应改变供剂口。
  if (node.item === 2030 || node.item === 2313) {
    const belt = node.parent == null ? undefined : nodes.get(node.parent)
    return belt && isBelt(belt) && gridKey(belt) === gridKey(node) ? '' : label(node) + '未对准承载传送带'
  }
  if (node.item === 2107) {
    const base = node.parent == null ? undefined : nodes.get(node.parent)
    if (!base || !isStore(base)) return '配送器需要放在储物仓上方'
    if (gridKey({...base, h: base.h + stackPitch(base.item)}) !== gridKey(node)) return '配送器未对准下层储物仓'
  }
  if (node.parent == null) return ''
  const limit = stackLimit(node)
  if (!limit) return ''
  let current = node,
    layers = 1
  while (current.parent != null) {
    const below = nodes.get(current.parent)
    if (!below) return '缺少下层承托建筑'
    if (
      isLab(current) &&
      (!isLab(below) ||
        below.item !== current.item ||
        below.params[0] !== current.params[0] ||
        (!researching(current) && below.recipe !== current.recipe))
    )
      return '同列研究站的机型、模式和配方必须一致'
    if (below.item !== current.item) break
    if (++layers > limit) return label(node) + '最多叠放 ' + limit + ' 层'
    current = below
  }
  return ''
}

/** 仅比较同类同姿态的临近原型，用本纬圈实际弦长计算最小安全中心距，不把现有工厂障碍计入间距参考。 */
export function eastSpacing(p: Site, tool: Tool): {steps: number; meters: number} | undefined {
  if (pole(p.y) || !tool.item || [2030, 2313, 2107].includes(tool.item)) return
  const a = template(tool.item, snap(p), tool, 1)
  const index = new Spatial()
  index.add(a)
  for (let i = 1; i <= Math.min(64, cells(a.y) / 2); i++) {
    const b = template(tool.item, offset(a, i, 0), tool)
    if (!index.conflict(b)) return {steps: i, meters: distance(a, b)}
  }
}

/** 批量放置按每个候选的真实盒递增尝试，不把赤道的固定间隔套用到高纬度。 */
export function placement(store: Workshop, p: Site, tool: Tool, hover?: Entity, start?: Site, free = false): Proposal {
  const result = placeBuildings(store, p, tool, hover, start, free)
  if (result.error || !tool.source || tool.include?.arm === false) return result
  const pattern = attachedSorters(store, tool.source)
  if (!pattern.length) return result
  const {arms, expected} = matchSorters(store, tool.source, result.delta.put, pattern)
  if (expected) result.links = {matched: arms.length, expected}
  if (arms.length) {
    result.delta.put.push(...arms)
    result.delta.label += '，连带 ' + arms.length + ' 个分拣器'
  }
  return result
}
function placeBuildings(store: Workshop, p: Site, tool: Tool, hover?: Entity, start?: Site, free = false): Proposal {
  const base = start ?? p
  const first = template(tool.item, base, tool)
  const special = first.item === 2107 || first.item === 2030 || first.item === 2313
  const stack =
    !start &&
    !free &&
    hover &&
    ((hover.item === first.item && stackPitch(first.item)) || (hover.item === 2020 && first.item === 2101))
  const single = propose('建造' + label(first), [first])
  if (special || stack) {
    if (!hover) return propose('选择底座', [first], first.item === 2107 ? '请选择储物仓' : '请选择传送带')
    single.error = attachment(store, first, hover)
    if (single.error) {
      single.invalid.add(first.id)
      return single
    }
  }
  if (!start || special || stack) {
    single.error = store.spatial.conflict(first)
    if (single.error) single.invalid.add(first.id)
    return single
  }
  const dx = Math.round(wrap(p.x - base.x) / pitchX(base.y)),
    dy = Math.round(p.y - base.y)
  const horizontal = Math.abs(dx) >= Math.abs(dy)
  const limit = Math.abs(horizontal ? dx : dy),
    sign = Math.sign(horizontal ? dx : dy)
  const row: Entity[] = []
  const local = new Spatial()
  let extra = 0
  for (let i = 0; i <= limit && row.length < 256; i++) {
    const target = offset(base, horizontal ? sign * i : 0, horizontal ? 0 : sign * i)
    const candidate = template(tool.item, target, tool, -1 - row.length)
    const body = boxes(candidate)
    if (local.conflict(candidate, body)) continue
    // +/- 调整最小安全间距外的附加格，任何宽度的建筑每按一次都会改变实际间隔。
    if (extra > 0) {
      extra--
      continue
    }
    row.push(candidate)
    local.add(candidate, body)
    extra = tool.spacing
  }
  const result = propose('连建 ' + row.length + ' 座' + label(first), row)
  for (const o of row) {
    const error = store.spatial.conflict(o)
    if (error) {
      result.invalid.add(o.id)
      result.error ||= error
    }
  }
  return result
}

export function join(store: Workshop, item: number, start: Slot, end: Slot, filter: number): Proposal {
  const [from, to] = sorterSlots(store, start, end)
  const node = make(item, armCenter(from, to), -1, bearing(from, to))
  node.input = sorterLink(from)
  node.output = sorterLink(to)
  node.filter = filter
  node.params = [armLevel(from, to)]
  let error = armError(from, to)
  if (!error && (store.occupied(from.id, from.slot) || store.occupied(to.id, to.slot))) error = '建筑槽位已占用'
  if (!error) error = store.spatial.conflict(node, hull(node, store.nodes))
  return propose('连接' + label(node), [node], error)
}

// =============== 选区、复制与批量设置 ===============
// 复制建立内部连接的闭包，去掉选区之外的反向引用。移动需要带上全部关联分拣器，不能遗留悬臂。
export function copySelection(store: Workshop, ids: Iterable<number>): Entity[] {
  // 从已选底座向上扩展。只选中间层时，不能让未复制的那一层继续支撑更高的建筑。
  // 同样只在两端都能复制时带上分拣器。遍历 Set 时新增的上层也会处理，与框选顺序无关。
  const order = new Set(ids)
  const included = new Set<number>()
  for (const id of order) {
    const n = store.nodes.get(id)
    if (n && n.parent == null && !isArm(n)) included.add(id)
  }
  for (const id of included)
    for (const obj of store.neighbors(id)) {
      if (isArm(obj)) {
        if (!obj.input || !obj.output || !included.has(obj.input.id) || !included.has(obj.output.id)) continue
      } else if (obj.parent !== id) continue
      included.add(obj.id)
      order.add(obj.id)
    }
  // 保留原始选区顺序，已有蓝图的编号不因分拣器或上层建筑先出现而改变。
  const nodes: Entity[] = []
  for (const id of order) if (included.has(id)) nodes.push(store.nodes.get(id)!)
  const mapping = new Map(nodes.map((o, i) => [o.id, -1 - i]))
  const keeps = (id: number) => mapping.has(id)
  return nodes.map((o) => {
    let source = isArm(o) ? trimSorter(store, o, keeps) : o
    if (isStation(o) || o.item === 2020) {
      for (const n of store.neighbors(o.id)) {
        if (!isBelt(n) || mapping.has(n.id)) continue
        if (n.input?.id === o.id) source = releasePort(source, n.input.slot, true)
        if (n.output?.id === o.id) source = releasePort(source, n.output.slot, false)
      }
    }
    return {...remap(source, mapping, false), original: undefined, pasteGroup: pasteGroup(source)}
  })
}

/** 原生密铺常把机器和带点放在整格之外。仍让锚点吸附，把整组视作刚体，避免逐点取整挤掉夹爪与带路。
 * 与原型工程的单独半格坡道分开。低于一厘米的经纬记录误差不改变吸附方式。 */
export function keepOffsets(nodes: Entity[]): boolean {
  return nodes.length > 1 && nodes.some((n) => pasteGroup(n) != null && !isArm(n) && distance(n, snap(n)) > 0.01)
}

export function transformed(
  store: Workshop,
  nodes: Entity[],
  anchor: Site,
  target: Site,
  turn: number,
  move: boolean,
  align = true,
): Proposal {
  const check = transformSteps(store, nodes, anchor, target, turn, move, align)
  for (;;) {
    const step = check.next()
    if (step.done) return step.value
  }
}

/** 原地旋转与整图转移复用同一校验过程。大选区分帧构建空间索引和验证，绝不把预览抽样当作最终落点。 */
export function* transformSteps(
  store: Workshop,
  nodes: Entity[],
  anchor: Site,
  target: Site,
  turn: number,
  move: boolean,
  align = true,
): Generator<number, Proposal> {
  align = align && !keepOffsets(nodes)
  const shift = transfer(anchor, target, turn, align)
  const batches = new Map<number, number>()
  const after: Entity[] = []
  const local = new Map<number, Entity>()
  const ignore = new Set<number>()
  const inputs = new Map<number, Set<number>>()
  const result = propose(move ? '移动选区' : '粘贴选区', after)
  const size = nodes.length
  const slopes = align && nodes.some(subCell)
  const sources = slopes || nodes.some((n) => n.input?.pin || n.output?.pin) ? new Map<number, Entity>() : undefined
  const shiftLink = (link?: Link) => {
    if (!link?.pin) return link
    const from = sources?.get(link.id)
    const to = local.get(link.id)
    return from && to ? moveLink(link, from, to) : link
  }
  // 先建立所有新位置和入带关系。端点、底座和连接对象的排列顺序不固定。
  for (let i = 0; i < size; i++) {
    if (i && i % 96 === 0) yield (0.18 * i) / size
    const n = nodes[i]
    const next = {...n, ...shift(n), original: undefined}
    const group = pasteGroup(n)
    if (group != null) {
      if (!batches.has(group)) batches.set(group, store.nextPasteGroup + batches.size)
      next.pasteGroup = batches.get(group)
    }
    after.push(next)
    local.set(n.id, next)
    sources?.set(n.id, n)
    if (move) ignore.add(n.id)
    if (isBelt(n) && n.output) {
      const id = n.output.id
      let refs = inputs.get(id)
      if (!refs) inputs.set(id, (refs = new Set()))
      refs.add(n.id)
    }
  }
  for (let i = 0; i < size; i++) {
    if (i % 96 === 0) yield 0.18 + (0.06 * i) / size
    const o = after[i]
    if (slopes && sources) restoreRamp(nodes[i], sources, local)
    if (move && [...related(o), ...store.neighbors(o.id).map((e) => e.id)].some((id) => !local.has(id))) {
      result.error = '请一并选中与外部连接的设备，或先拆除相关连接'
      result.invalid.add(o.id)
    }
  }
  const added = new Spatial()
  for (let i = 0; i < size; i++) {
    if (i % 96 === 0) yield 0.24 + (0.34 * i) / size
    const o = after[i]
    // 原生记录不保证承载带排在附加件前面。等所有半格坡道复位后再同步附加件。
    if (o.parent != null) {
      const host = local.get(o.parent)
      if (host) {
        o.x = host.x
        o.y = host.y
      }
    }
    if (isArm(o)) {
      o.input = shiftLink(o.input)
      o.output = shiftLink(o.output)
      const ends = armEnds(o, local)
      if (ends)
        Object.assign(o, armCenter(...ends), {yaw: bearing(...ends), params: [armLevel(...ends), ...o.params.slice(1)]})
    }
    added.add(o, hull(o, local, inputs.get(o.id)))
  }
  for (let i = 0; i < size; i++) {
    if (i % 96 === 0) yield 0.58 + (0.42 * i) / size
    const o = after[i]
    const body = added.entries.get(o.id)!.boxes
    const bypass = new Set(related(o))
    const from = armEndsIfNeeded(o, local)
    const next = o.output && local.get(o.output.id)
    const src = o.input && local.get(o.input.id)
    const route = isBelt(o) && ((next && beltError(o, next, next)) || (src && beltError(o, src, src)))
    const error =
      route ||
      // 分拣器的夹爪可略低于零层，施工层数由两端的实际建筑判断。
      verticalError(o, local) ||
      // 蓝图逆投影后的地面高度可能略小于零，上下界使用相同的舍入余量。
      (!isArm(o) && (o.h < -1e-4 || o.h > heightLimit(o) + 1e-4) ? '超出可建高度' : '') ||
      (from && armError(...from)) ||
      (isArm(o) && !from ? '分拣器缺少端点' : '') ||
      store.spatial.conflict(o, body, ignore) ||
      added.conflict(o, body, bypass, true)
    if (error) {
      result.error ||= error
      result.invalid.add(o.id)
    }
  }
  return result
}
const armEndsIfNeeded = (o: Entity, lookup: ReadonlyMap<number, Entity>) => (isArm(o) ? armEnds(o, lookup) : undefined)

/** 只复制兼容参数。物流塔保留目标的端口，机器保留原有姿态和连接。 */
export function copySettings(source: Entity, target: Entity, store?: Workshop): Entity | null {
  if (
    source.item !== target.item &&
    !(isArm(source) && isArm(target)) &&
    !(isBelt(source) && isBelt(target)) &&
    !(isLab(source) && isLab(target)) &&
    !(source.recipe && recipes.get(source.recipe)?.machines.includes(target.item))
  )
    return null
  const item = target.item
  let params = isStation(target) ? stationParams(target).slice() : target.params.slice()
  let filter = target.filter
  // 保留目标的原始前缀、扩展字、连接和图纸版本信息，仅在明确支持的下标上应用设置。
  const copy = (...keys: number[]) => {
    const changes: Record<number, number> = {}
    for (const i of keys) changes[i] = source.params[i] ?? 0
    params = param(target, changes)
  }
  if (isStation(target)) {
    // 同步面板中实际存在的设置，保留目标蓝图中未开放编辑的原生参数和扩展字段。
    const count = target.item === 2104 ? 5 : 4
    const from = stationParams(source)
    for (let i = 0; i < count; i++) for (let j = 0; j < 5; j++) params[i * 6 + j] = from[i * 6 + j] ?? 0
    for (const key of [320, 323, 328]) params[key] = from[key] ?? 0
    // 端口依附目标传送带，按物品而不是格子序号追踪。新配置不含原物品时清空，避免误送其他货物。
    for (let i = 192; i < 240; i += 4) {
      const old = params[i + 1]
      if (!old || old > 5) continue
      const item = target.params[(old - 1) * 6]
      params[i + 1] = 0
      for (let j = 0; item && j < (target.item === 2104 ? 5 : 4); j++) if (params[j * 6] === item) params[i + 1] = j + 1
    }
  } else if (isStore(target) || item === 3009) params = storageSettings(source, target)
  else if (isArm(target)) filter = source.filter
  else if (item === 2020) {
    // 优先输出和优先输入是不同的规则。不能将同一编号的输出规则贴到空口、输入口或不同变体。
    if (!store || source.model !== target.model) return null
    const from = beltPorts(store, source),
      to = beltPorts(store, target)
    for (const p of from) if (source.params[p.pin.slot] > 0 && (!p.belt || to[p.pin.slot]?.dir !== p.dir)) return null
    copy(0, 1, 2, 3)
    filter = from.some((p) => p.priority && p.dir === '输出') ? source.filter : 0
  } else if (item === 2107) {
    copy(0, 1, 2)
    filter = source.filter
  } else if (item === 2030) copy(2, 3, 4, 10, 14, 20)
  else if (item === 2316) copy(329)
  else if (isBelt(target) || item === 2106 || item === 2311 || isLab(target)) copy(0, 1)
  else if (manufacturing(item) || item === 2208 || item === 2209 || item === 2210) copy(0)
  const plan = source.plan && {...source.plan}
  if (plan) plan.hidden = target.plan?.hidden
  return {
    ...target,
    params,
    recipe: manufacturing(item) ? source.recipe : target.recipe,
    filter,
    plan: plan ?? (target.plan?.hidden ? {hidden: target.plan.hidden} : undefined),
    content: item === 2401 ? source.content : target.content,
  }
}

export function upgrade(store: Workshop, targets: Entity[], step: number): Proposal {
  const list: Entity[] = []
  const group = targets.some(isLab) ? store.labColumns(targets) : targets
  for (const node of group) {
    const item = grade(node.item, step)
    if (item) list.push({...node, item, model: modelIds[item]})
  }
  const result = propose((step > 0 ? '升级 ' : '降级 ') + list.length + ' 个对象', list)
  for (const n of list) {
    if (isBelt(n) || isArm(n)) continue
    const err = store.spatial.conflict(n, boxes(n), undefined, true)
    if (err) {
      result.invalid.add(n.id)
      result.error ||= err
    }
  }
  return result
}

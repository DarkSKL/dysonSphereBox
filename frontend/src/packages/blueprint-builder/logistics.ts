import {isBelt, isStation, isStore, param, stationCapacity, stationCount, stationDefaults} from './catalog'
import {sockets} from './connections'
import type {Workshop} from './store'
import type {Entity, StorageLogic} from './types'

export const logicNames = ['仓储', '供应', '需求'] as const
export const logicKeys: StorageLogic[] = ['none', 'supply', 'demand']
// =============== 物流站与端口 ===============
// 编辑器只解释建筑的槽位、供需、充能和集装字段。其他原生字保存在原始参数数组中。
// 短参数的旧记录在原有前缀后补进默认值。只有主动改动时才对该站写入完整参数。
export function stationParams(n: Entity): readonly number[] {
  if (n.params.length >= 329) return n.params
  const p = stationDefaults(n.item)
  n.params.forEach((v, i) => (p[i] = v))
  return p
}
// 与 helper/blueprint/build/stationfeed/port.go 保持一致，未指定科技按一层预算。
export function stationStack(n: Entity): number {
  const tech = n.plan?.pilerLevel ?? 1
  const setting = n.params[328] ?? 0
  return setting > 0 ? Math.min(tech, setting) : tech
}
export function station(n: Entity) {
  if (!isStation(n)) throw Error('未知物流站类型')
  const p = stationParams(n)
  const storage = Array.from({length: stationCount(n.item)}, (_, i) => {
    const k = i * 6
    if (!p[k]) return null
    return {itemId: p[k], local: logicKeys[p[k + 1]] ?? 'none', remote: logicKeys[p[k + 2]] ?? 'none', max: p[k + 3]}
  })
  return {storage, settings: {chargePower: p[320] * 60, includeOrbitCollector: p[323] > 0, pilerCount: p[328]}}
}

/** 编辑单槽只改动关联的物品、供需与端口过滤。游戏中同一塔不能重复选入同一物品。 */
export function setStorage(n: Entity, slot: number, item: number): Entity {
  const index = slot * 6
  if (!isStation(n) || !Number.isInteger(slot) || slot < 0 || slot >= stationCount(n.item))
    throw Error('无效的物流站物品槽')
  for (let i = 0; item && i < stationCount(n.item); i++)
    if (slot !== i && n.params[i * 6] === item) throw Error('物品已在其他槽位')
  const change: Record<number, number> = {
    [index]: item,
    [index + 1]: item ? 1 : 0,
    [index + 2]: item && n.item === 2104 ? 1 : 0,
    [index + 3]: item ? stationCapacity(n.item) + (n.plan?.storageBonus ?? 0) : 0,
    [index + 4]: 0,
  }
  for (let i = 193; i < 240; i += 4) if (n.params[i] === slot + 1) change[i] = 0
  return {...n, params: param({...n, params: stationParams(n)}, change)}
}
export function changePort(n: Entity, slot: number, filter: number): Entity {
  if (!isStation(n) || !Number.isInteger(slot) || slot < 0 || slot >= 12) throw Error('端口不存在')
  if (n.params[192 + slot * 4] === 2) throw Error('输入口不能设置输出过滤')
  if (
    !Number.isInteger(filter) ||
    filter < 0 ||
    filter > stationCount(n.item) ||
    (filter && !n.params[(filter - 1) * 6])
  )
    throw Error('请先设置该物品槽')
  return {...n, params: param({...n, params: stationParams(n)}, {[192 + slot * 4]: 1, [193 + slot * 4]: filter})}
}

/** 断开一条实际存在的连接。未选中相邻传送带的复制、拆除共用同一规则，保留其他槽和原生扩展字。 */
export function releasePort(host: Entity, slot: number, outbound: boolean): Entity {
  if (!Number.isInteger(slot) || slot < 0) return host
  if (host.item === 2020 && slot < 4 && host.params[slot])
    return {...host, params: param(host, {[slot]: 0}), filter: outbound ? 0 : host.filter}
  if (isStation(host) && slot < 12) {
    const at = 192 + 4 * slot
    const params = stationParams(host)
    if (params[at] !== 1 || params[at + 1]) return {...host, params: param({...host, params}, {[at]: 1, [at + 1]: 0})}
  }
  return host
}

/** 站口、分流器的出货品类按当前连接即时读取。手工带标记是独立的原生字段，不因改货物被覆盖。 */
export function portItem(n: Entity, nodes: ReadonlyMap<number, Entity>): number {
  if (!isBelt(n) || !n.input) return 0
  const host = nodes.get(n.input.id),
    slot = n.input.slot
  if (!host || slot < 0) return 0
  if (host.item === 2020) return host.params[slot] === 1 ? host.filter : 0
  if (!isStation(host) || slot >= 12) return 0
  const filter = host.params[193 + slot * 4]
  return filter > 0 && filter <= stationCount(host.item) ? host.params[(filter - 1) * 6] || 0 : 0
}

// =============== 储物仓格子 ===============
// 普通与筛选两种存储类型的战场基站设置偏移不同。变更类型时原样平移有效字段，防止筛选内容覆盖控制字。
export const baseOffset = (n: Entity) => (n.params[1] === 9 ? 70 : 10)
function storageLayout(n: Entity, filtered: boolean): number[] {
  const p = n.params.slice()
  const count = n.item === 2101 ? 30 : 60
  while (p.length < 110) p.push(0)
  if (filtered === (p[1] === 9)) return p
  if (n.item === 3009 && filtered) p.copyWithin(70, 10, 29)
  p.fill(0, 10, 10 + count)
  if (n.item === 3009 && !filtered) {
    p.copyWithin(10, 70, 89)
    p.fill(0, 70, 89)
  }
  p[1] = filtered ? 9 : 0
  return p
}
export function storageFilter(n: Entity, slot: number, itemId: number): readonly number[] {
  const count = n.item === 2101 ? 30 : 60
  const combat = n.item === 3009
  if (!(combat || isStore(n)) || !Number.isInteger(slot) || slot < 0 || slot >= count) throw Error('储物仓格子无效')
  if (!itemId && n.params[1] !== 9) return n.params
  const p = storageLayout(n, true)
  p[10 + slot] = itemId
  return !itemId && !p.slice(10, 10 + count).some(Boolean) ? storageLayout({...n, params: p}, false) : p
}
/** 切换筛选类型时先平移目标的基站字段，再复制格子和面板上实际开放的开关。 */
export function storageSettings(source: Entity, target: Entity): number[] {
  const count = target.item === 2101 ? 30 : 60
  const filtered = source.params[1] === 9
  const p = storageLayout(target, filtered)
  p[0] = source.params[0] ?? count
  if (filtered) for (let i = 0; i < count; i++) p[10 + i] = source.params[10 + i] ?? 0
  if (target.item === 3009) {
    const off = baseOffset(source)
    for (const i of [0, 1, 3, 4]) p[off + i] = source.params[off + i] ?? 0
  }
  return p
}

// =============== 建筑端口和分流优先级 ===============
// 相同建筑在分流器三种变体中有不同的高度、排列。编号只取真实端口，方向只取与其相连的传送带。
export function beltPorts(w: Workshop, host: Entity) {
  const belts = w.neighbors(host.id).filter(isBelt)
  return sockets(host, true).map((pin) => {
    const input = belts.find((n) => n.output?.id === host.id && n.output.slot === pin.slot)
    const output = belts.find((n) => n.input?.id === host.id && n.input.slot === pin.slot)
    const belt = input ?? output
    const dir: '输入' | '输出' | '空闲' = input ? '输入' : output ? '输出' : '空闲'
    return {pin, belt, dir, priority: host.item === 2020 && !!belt && host.params[pin.slot] > 0}
  })
}
export function setPriority(w: Workshop, node: Entity, slot: number, on: boolean): Entity {
  const ports = beltPorts(w, node)
  const target = ports[slot]
  if (node.item !== 2020 || !target?.belt) return node
  const params = param(node, {[slot]: on ? 1 : 0})
  if (on) for (const {pin, dir} of ports) if (pin.slot !== slot && dir === target.dir) params[pin.slot] = 0
  return {...node, params, filter: target.dir === '输出' && !on ? 0 : node.filter}
}

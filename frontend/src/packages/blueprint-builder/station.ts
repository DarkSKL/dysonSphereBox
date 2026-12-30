import {isStation, knownItem, param, stationCapacity, stationCount} from './catalog'
import {bool, fields, integer, list, numberIn, oneOf} from './input'
import {beltPorts, changePort, logicKeys, setStorage, station, stationParams, stationStack} from './logistics'
import type {Workshop} from './store'
import type {Entity} from './types'

import type {StationPatch, StationReading} from './api/contract'
export type {StationPatch, StationReading} from './api/contract'

// =============== 物流站配置 ===============
export function stationPorts(w: Workshop, n: Entity) {
  return beltPorts(w, n).map(({pin, belt, dir}) => ({
    slot: pin.slot,
    belt: belt?.id,
    dir,
    filter: n.params[193 + 4 * pin.slot] || 0,
  }))
}
export function stationLimit(n: Entity): number {
  return stationCapacity(n.item) + (n.plan?.storageBonus ?? 0)
}
export function chargeRange(n: Entity) {
  const unit = n.item === 2104 ? 3000000 : 600000
  return {min: 10 * unit, max: 100 * unit, step: unit}
}
export function stationDetails(w: Workshop, n: Entity) {
  const {storage, settings} = station(n)
  return {
    id: n.id,
    item: n.item,
    ...settings,
    pilerLevel: n.plan?.pilerLevel ?? 1,
    effectiveStack: stationStack(n),
    storageBonus: n.plan?.storageBonus ?? 0,
    capacity: stationLimit(n),
    storage: storage.map((s, i) => s && {...s, keep: !!n.params[i * 6 + 4]}),
    ports: stationPorts(w, n),
  }
}
function unique<T extends {slot: number}>(rows: T[], count: number, keys: string) {
  const used = new Set<number>()
  for (const row of list(rows, count)) {
    fields(row, keys)
    const key = integer(row.slot, 0, count - 1)
    if (used.has(key)) throw Error('重复的槽位编号')
    used.add(key)
  }
  return rows
}

// 先用副本验证整个请求，最后由工作区提交一次。调整仓容科技不会改写既有货物的原生上限。
export function patchStation(w: Workshop, original: Entity, patch: StationPatch): Entity {
  if (!isStation(original)) throw Error('请选择物流运输站')
  fields(patch, 'storage ports chargePower includeOrbitCollector pilerCount pilerLevel storageBonus')
  const star = original.item === 2104
  let n = original
  const plan = {...original.plan}
  if (patch.pilerLevel !== undefined) plan.pilerLevel = integer(patch.pilerLevel, 1, 4)
  if (patch.storageBonus !== undefined) plan.storageBonus = numberIn(patch.storageBonus, 0, 10000, 500)
  if (plan.pilerLevel !== original.plan?.pilerLevel || plan.storageBonus !== original.plan?.storageBonus)
    n = {...n, plan}
  const words: Record<number, number> = {}
  if (patch.chargePower !== undefined) {
    const {min, max, step} = chargeRange(n)
    words[320] = numberIn(patch.chargePower, min, max, step) / 60
  }
  if (patch.includeOrbitCollector !== undefined) {
    if (!star) throw Error('只有星际站支持轨道采集器')
    words[323] = bool(patch.includeOrbitCollector) ? 1 : -1
  }
  if (patch.pilerCount !== undefined) words[328] = integer(patch.pilerCount, 0, 4)

  if (patch.storage !== undefined) {
    const rows = unique(patch.storage, stationCount(n.item), 'slot itemId local remote max keep')
    // 批量交换时先清除旧物品。清空/替换货物后，原输出口过滤与单独操作一样复位。
    for (const {slot, itemId} of rows) {
      if (itemId === undefined || itemId === n.params[slot * 6]) continue
      if (itemId !== 0 && !knownItem(itemId)) throw Error('物品不存在')
      if (n.params[slot * 6]) n = setStorage(n, slot, 0)
    }
    for (const row of rows) {
      const {slot, itemId, max, local, remote, keep} = row
      const i = slot * 6
      if (itemId && itemId !== n.params[i]) n = setStorage(n, slot, itemId)
      if (!n.params[i] && [max, local, remote, keep].some((v) => v !== undefined)) throw Error('请先设置货物')
      if (max !== undefined) words[i + 3] = numberIn(max, 0, Math.max(stationLimit(n), n.params[i + 3] || 0), 100)
      if (local !== undefined) words[i + 1] = logicKeys.indexOf(oneOf(local, logicKeys))
      if (remote !== undefined) {
        if (!star) throw Error('只有星际站支持星际供需')
        words[i + 2] = logicKeys.indexOf(oneOf(remote, logicKeys))
      }
      if (keep !== undefined) words[i + 4] = bool(keep) ? 1 : 0
    }
  }
  if (Object.keys(words).some((k) => n.params[+k] !== words[+k]))
    n = {...n, params: param({...n, params: stationParams(n)}, words)}
  if (patch.ports !== undefined) {
    const ports = stationPorts(w, n)
    for (const {slot, filter} of unique(patch.ports, 12, 'slot filter')) {
      const port = ports.find((p) => p.slot === slot)
      if (port?.dir !== '输出') throw Error('请先连接输出传送带')
      if (filter !== port.filter) n = changePort(n, slot, filter)
    }
  }
  return n
}

// =============== 宿主实时读数 ===============
// 读数是当前货物的快照，独立于工程与蓝图。必须核对物品，防止拖动或撤销后把旧库存套给新物品。
export function stationReading(n: Entity, data: StationReading): StationReading {
  if (!isStation(n)) throw Error('请选择物流运输站')
  fields(data, 'energy capacity powered storage')
  if (data.powered !== undefined) bool(data.powered)
  if (data.capacity !== undefined) numberIn(data.capacity, 1, Number.MAX_SAFE_INTEGER)
  if (data.energy !== undefined) numberIn(data.energy, 0, data.capacity ?? Number.MAX_SAFE_INTEGER)
  if (data.storage !== undefined) {
    for (const row of unique(data.storage, stationCount(n.item), 'slot itemId current transit')) {
      if (!row.itemId || n.params[row.slot * 6] !== row.itemId) throw Error('货物已变化，请刷新物流站')
      if (row.current !== undefined) integer(row.current, 0, 2147483647)
      if (row.transit !== undefined) integer(row.transit, -2147483648, 2147483647)
    }
  }
  return data
}

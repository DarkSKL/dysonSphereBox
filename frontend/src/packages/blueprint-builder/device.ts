import type {DevicePatch, DeviceSettings} from './api/contract'
import {info, isArm, isBelt, isStore, knownItem, param} from './catalog'
import {bool, fields, integer, list, numberIn} from './input'
import {baseOffset, beltPorts, setPriority, storageFilter} from './logistics'
import {nominal} from './production'
import type {Workshop} from './store'
import type {Entity} from './types'

// =============== 设备设置与原生字段映射 ===============
// 读取不整理原图中未知的值，编辑只更新面板里选中的字段。仓储迁移后重新定位基站参数。
export function filterOf(n: Entity): number {
  return isBelt(n) ? n.params[0] || 0 : n.item === 2030 ? n.params[14] || 0 : n.filter
}
function material(id: number): number {
  if (integer(id, 0, 32767) && !knownItem(id)) throw Error('未知物品')
  return id
}
export function applyFilter(w: Workshop, n: Entity, value: number): Entity {
  const filter = material(value)
  if (isBelt(n)) return {...n, params: param(n, filter ? {0: filter} : {0: 0, 1: 0})}
  if (n.item === 2030) return {...n, params: param(n, {14: filter})}
  if (n.item === 2020 && filter && !beltPorts(w, n).some((p) => p.priority && p.dir === '输出'))
    throw Error('请先指定已接带的优先输出口')
  if (isArm(n) || n.item === 2020 || n.item === 2107) return {...n, filter}
  throw Error('此建筑不支持物品过滤')
}
export function deviceSettings(w: Workshop, n: Entity): DeviceSettings | undefined {
  const p = n.params
  if (isBelt(n)) return {kind: 'belt', markerCount: p[1] || 0, lineStack: n.plan?.stack ?? null}
  if (isStore(n) || n.item === 3009) {
    const count = n.item === 2101 ? 30 : 60
    const filters: {slot: number; itemId: number}[] = []
    if (p[1] === 9)
      for (let slot = 0; slot < count; slot++) if (p[10 + slot]) filters.push({slot, itemId: p[10 + slot]})
    const store = {automatedSlots: p[0] ?? count, filters}
    if (isStore(n)) return {kind: 'storage', ...store}
    const offset = baseOffset(n)
    return {
      kind: 'base',
      ...store,
      chargePower: nominal(n),
      collect: p[offset + 1] > 0,
      combat: p[offset + 3] > 0,
      rebuild: p[offset + 4] > 0,
    }
  }
  switch (n.item) {
    case 2020: {
      const ports = beltPorts(w, n)
      return {
        kind: 'splitter',
        priorityInput: ports.find((v) => v.dir === '输入' && v.priority)?.pin.slot ?? null,
        priorityOutput: ports.find((v) => v.dir === '输出' && v.priority)?.pin.slot ?? null,
      }
    }
    case 2030:
      return {
        kind: 'monitor',
        amount: (p[2] || 0) / 10,
        seconds: (p[3] || 3600) / 60,
        compare: p[4] || 0,
        alarm: p[10] || 0,
        sandbox: p[20] || 0,
      }
    case 2106:
      return {kind: 'tank', allowInput: p[1] > 0, allowOutput: p[0] > 0}
    case 2107:
      return {kind: 'distributor', chargePower: (p[2] || 0) * 60, warehouse: p[1] || 0, delivery: p[0] || 0}
    case 2311:
      return {kind: 'ejector', orbit: p[0] || 0, boost: p[1] > 0}
    case 2401:
      return {kind: 'beacon', text: n.content || ''}
  }
}

function priority(w: Workshop, n: Entity, dir: '输入' | '输出', value: number | null): Entity {
  const ports = beltPorts(w, n)
  if (value === null) {
    const current = ports.find((p) => p.dir === dir && p.priority)
    return current ? setPriority(w, n, current.pin.slot, false) : n
  }
  const slot = integer(value, 0, 3)
  if (!ports.some((p) => p.pin.slot === slot && p.dir === dir)) throw Error('指定端口没有接入' + dir + '传送带')
  return setPriority(w, n, slot, true)
}
// =============== 局部写入 ===============
// 整线集装需要更新相邻带段，调用方在提交时合并 setLineStack，避免拆成两次撤销。
export function patchDevice(w: Workshop, source: Entity, patch: DevicePatch): Entity {
  if (!patch || !patch.kind || deviceSettings(w, source)?.kind !== patch.kind) throw Error('建筑与设备设置不匹配')
  let n = source
  const changes: Record<number, number> = {}
  switch (patch.kind) {
    case 'belt':
      fields(patch, 'kind markerCount lineStack')
      if (patch.markerCount !== undefined) changes[1] = integer(patch.markerCount, 0, 2147483647)
      if (patch.lineStack != null) integer(patch.lineStack, 1, 4)
      break
    case 'splitter':
      fields(patch, 'kind priorityInput priorityOutput')
      if (patch.priorityInput !== undefined) n = priority(w, n, '输入', patch.priorityInput)
      if (patch.priorityOutput !== undefined) n = priority(w, n, '输出', patch.priorityOutput)
      return n
    case 'storage':
    case 'base': {
      fields(
        patch,
        patch.kind === 'base'
          ? 'kind automatedSlots filters chargePower collect combat rebuild'
          : 'kind automatedSlots filters',
      )
      const count = n.item === 2101 ? 30 : 60
      if (patch.automatedSlots !== undefined) changes[0] = integer(patch.automatedSlots, 0, count)
      const seen = new Set<number>()
      if (patch.filters !== undefined)
        for (const row of list(patch.filters, count)) {
          fields(row, 'slot itemId')
          const i = integer(row.slot, 0, count - 1)
          if (seen.has(i)) throw Error('储物仓格子重复')
          seen.add(i)
          n = {...n, params: storageFilter(n, i, material(row.itemId))}
        }
      if (patch.kind === 'base') {
        const off = baseOffset(n)
        if (patch.chargePower !== undefined)
          changes[off] = numberIn(patch.chargePower, 60000, info(n.item).properties['最大充能功率'], 60000) / 60
        if (patch.collect !== undefined) changes[off + 1] = Number(bool(patch.collect))
        if (patch.combat !== undefined) changes[off + 3] = Number(bool(patch.combat))
        if (patch.rebuild !== undefined) changes[off + 4] = Number(bool(patch.rebuild))
      }
      break
    }
    case 'tank':
      fields(patch, 'kind allowInput allowOutput')
      if (patch.allowOutput !== undefined) changes[0] = bool(patch.allowOutput) ? 1 : -1
      if (patch.allowInput !== undefined) changes[1] = bool(patch.allowInput) ? 1 : -1
      break
    case 'monitor':
      fields(patch, 'kind amount seconds compare alarm sandbox')
      if (patch.amount !== undefined) changes[2] = numberIn(patch.amount, 0, 1e6, 0.1) * 10
      if (patch.seconds !== undefined) changes[3] = integer(patch.seconds, 1, Math.floor(2147483647 / 60)) * 60
      if (patch.compare !== undefined) changes[4] = integer(patch.compare, 0, 5)
      if (patch.alarm !== undefined) changes[10] = integer(patch.alarm, 0, 2)
      if (patch.sandbox !== undefined) changes[20] = integer(patch.sandbox, 0, 2)
      break
    case 'distributor':
      fields(patch, 'kind warehouse delivery chargePower')
      if (patch.delivery !== undefined) changes[0] = integer(patch.delivery, 0, 3)
      if (patch.warehouse !== undefined) changes[1] = integer(patch.warehouse, 0, 2)
      if (patch.chargePower !== undefined) changes[2] = numberIn(patch.chargePower, 300000, 9000000, 300000) / 60
      break
    case 'ejector':
      fields(patch, 'kind orbit boost')
      if (patch.orbit !== undefined) changes[0] = integer(patch.orbit, 0, 20)
      if (patch.boost !== undefined) changes[1] = Number(bool(patch.boost))
      break
    case 'beacon':
      fields(patch, 'kind text')
      if (patch.text === undefined) return n
      if (typeof patch.text !== 'string' || patch.text.length > 128) throw Error('信标文字最多 128 字')
      return {...n, content: patch.text}
  }
  return Object.keys(changes).length ? {...n, params: param(n, changes)} : n
}

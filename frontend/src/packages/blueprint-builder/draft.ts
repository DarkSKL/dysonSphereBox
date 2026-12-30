import {geometry, isArm, isBelt, isStation, make, modelIds} from './catalog'
import {armCenter, armEnds, span} from './connections'
import {normalizeCover} from './cover'
import {restorePins} from './game'
import {acceptsFuel, fuelType} from './generation'
import {setStorage} from './logistics'
import {bearing, clamp, point} from './planet'
import {related} from './store'
import type {CameraState, Design, Draft, Entity, Link} from './types'

// =============== 本地工程格式 ===============
// 写盘总是使用独立版本号。打开前完整验证基础数据和引用，坏文件不能清空当前画布或修改撤销栈。
export function makeDraft(design: Design, camera?: CameraState): Draft {
  const updated = Date.now()
  return {
    ...design,
    format: 'dsbox-builder/2',
    camera,
    createdAt: design.createdAt ?? updated,
    updated,
  }
}
const valid = (n: unknown, lo: number, hi: number): n is number =>
  typeof n === 'number' && Number.isFinite(n) && lo <= n && n <= hi
const int = (n: unknown, lo: number, hi: number): n is number => valid(n, lo, hi) && Number.isInteger(n)
const object = (x: unknown): x is Record<string, unknown> => !!x && typeof x === 'object' && !Array.isArray(x)
const legalLink = (l: Link | undefined): boolean =>
  !l ||
  (int(l.id, 1, 2147483647) &&
    int(l.slot, -128, 127) &&
    int(l.own ?? 0, -128, 127) &&
    int(l.offset ?? 0, -128, 127) &&
    (l.pin === undefined ||
      (object(l.pin) && valid(l.pin.x, -500, 500) && valid(l.pin.y, -250, 250) && valid(l.pin.h, -4, 80))))
function check(n: Entity): void {
  if (
    !n ||
    !int(n.id, 1, 2147483647) ||
    !int(n.item, 1, 32767) ||
    !int(n.model, 0, 32767) ||
    !valid(n.x, -500, 500) ||
    !valid(n.y, -250, 250) ||
    !valid(n.h, -4, 80) ||
    !valid(n.yaw, -3600, 3600) ||
    !valid(n.tilt, -3600, 3600) ||
    !int(n.recipe, -32768, 32767) ||
    !int(n.filter, -32768, 32767) ||
    !legalLink(n.input) ||
    !legalLink(n.output) ||
    (n.pasteGroup != null && !int(n.pasteGroup, 0, 2147483647)) ||
    (n.parent != null && !int(n.parent, 1, 2147483647))
  )
    throw Error('工程中的建筑编号、位置或原型参数无效')
  if (
    !Array.isArray(n.params) ||
    n.params.length > 32767 ||
    !n.params.every((i) => int(i, -2147483648, 2147483647)) ||
    (n.content != null && (typeof n.content !== 'string' || n.content.length > 1048576))
  )
    throw Error('无效的建筑设置 #' + n.id)
  if (n.original) {
    const {index, localOffset: a, localOffset2: b} = n.original
    if (
      !object(n.original) ||
      !int(index, 0, 2147483647) ||
      [a, b].some((p) => !object(p) || ![p.x, p.y, p.z].every(Number.isFinite))
    )
      throw Error('无效的原始建筑')
  }
  if (!modelIds[n.item] && !n.original) throw Error('未支持的建筑 #' + n.item)
  if (n.plan) {
    if (
      typeof n.plan !== 'object' ||
      Array.isArray(n.plan) ||
      !valid(n.plan.utilization ?? 1, 0, 1) ||
      ![0, 1, 2, 4].includes(n.plan.spray ?? 0)
    )
      throw Error('错误的产能设置')
    // 旧工程保留的运输规划已经退出编辑器。只去掉附加规划，游戏参数及分拣器载量继续沿用。
    const plan = n.plan
    for (const key of ['drones', 'vessels', 'warpers', 'speed', 'distance', 'distribution', 'priority'])
      if (Object.hasOwn(plan, key)) Reflect.deleteProperty(plan, key)
    if (!isArm(n) && plan.cargo != null) delete plan.cargo
    if (
      !int(plan.hidden ?? 0, 0, 7) ||
      (plan.fuel != null && (!fuelType(n.item) || (plan.fuel !== 0 && !acceptsFuel(n.item, plan.fuel)))) ||
      (plan.boost != null && n.item !== 2210) ||
      !int(plan.cargo ?? 1, 1, 200) ||
      !int(plan.stack ?? 1, 1, 4) ||
      (plan.pilerLevel != null && (!isStation(n) || !int(plan.pilerLevel, 1, 4))) ||
      !int(plan.battery ?? 0, 0, 2) ||
      !int(plan.veins ?? 1, 1, 1000) ||
      !valid(plan.flow ?? 1, 0, 1000) ||
      !valid(plan.fieldRate ?? 1, 0, 1000) ||
      !int(plan.storageBonus ?? 0, 0, 1000000)
    )
      throw Error('建筑规划值超出范围 #' + n.id)
    for (const [key, v] of Object.entries(n.plan)) {
      if (v == null) continue
      if (key === 'note') {
        if (typeof v !== 'string' || v.length > 2048) throw Error('无效的文字设置')
      } else if (key === 'active' || key === 'acceleration' || key === 'boost' || key === 'alarm') {
        if (typeof v !== 'boolean') throw Error('无效的开关设置')
      } else if (!valid(v, 0, 1e13)) throw Error('无效的规划数值')
    }
  }
}
export function checked(design: Design): Design {
  if (design.createdAt !== undefined && !int(design.createdAt, 0, 253402300799999)) throw Error('工程创建时间无效')
  if (design.cover !== undefined) design.cover = normalizeCover(design.cover)
  if (
    typeof design.name !== 'string' ||
    typeof design.description !== 'string' ||
    design.name.length > 4096 ||
    design.description.length > 1048576
  )
    throw Error('工程标题或说明无效')
  if (!Array.isArray(design.entities) || design.entities.length > 300000) throw Error('无效的建筑数量')
  const ids = new Set<number>()
  const parents = new Map<number, number>()
  for (const n of design.entities) {
    check(n)
    if (ids.has(n.id)) throw Error('出现重复建筑编号 #' + n.id)
    ids.add(n.id)
    if (n.parent != null) parents.set(n.id, n.parent)
  }
  // 带流允许闭环，但底座链必须有根。迭代走链并记住已验证的节点，避免畸形文件导致递归溢出。
  const validParents = new Set<number>()
  for (const id of parents.keys()) {
    if (validParents.has(id)) continue
    const path = new Set<number>()
    let key: number | undefined = id
    while (key != null && parents.has(key) && !validParents.has(key)) {
      if (path.has(key) || path.size > 256) throw Error('底座层级存在循环或过深 #' + id)
      path.add(key)
      key = parents.get(key)
    }
    for (const item of path) validParents.add(item)
  }
  for (const n of design.entities)
    if (related(n).some((id) => !ids.has(id) || id === n.id)) throw Error('找不到连接目标 #' + n.id)
  if (design.origin) {
    const areas = design.origin.header?.areas
    if (
      !Array.isArray(areas) ||
      areas.length > 255 ||
      !areas.length ||
      areas.some((a) => !a || !int(a.index, 0, 254) || !int(a.areaSegments, 1, 32767))
    )
      throw Error('工程区域索引无效')
    const codes = new Set<number>()
    for (const {original} of design.entities)
      if (original) {
        if (codes.has(original.index)) throw Error('原始建筑编号重复')
        codes.add(original.index)
      }
  }
  return design
}
export function readDraft(data: unknown): Draft {
  if (!object(data)) throw Error('文件不是蓝图工程')
  if (data.format === 'dsbox-prototype/1' && Array.isArray(data.records))
    return makeDraft(checked(migrate(data.records, data.name)))
  if (data.format !== 'dsbox-builder/2' || !Array.isArray(data.entities)) throw Error('无法识别的蓝图工程版本')
  const value = data as unknown as Draft
  checked(value)
  if (!valid(value.updated, 0, 8640000000000000)) throw Error('工程保存时间无效')
  // 旧工程没有单独的创建时间，沿用它的保存时间，避免每次导出都产生不同的游戏码。
  value.createdAt ??= int(value.updated, 0, 253402300799999) ? value.updated : Date.now()
  const c = value.camera
  if (
    c &&
    !(
      valid(c.x, -500, 500) &&
      valid(c.y, -250, 250) &&
      valid(c.pitch, 0, 90) &&
      valid(c.azimuth, -3600, 3600) &&
      valid(c.distance, 1, 2000) &&
      valid(c.elevation, -4, 80)
    )
  )
    throw Error('视角数据无效')
  restorePins(value)
  return value
}

// =============== 第一个离线原型的工程迁移 ===============
// 原型 z 向南，原型槽序在新的北向基底下镜像。由原型几何反查对应槽，不以固定的编号交换规则假设所有模型都相同。
interface Legacy {
  id: number
  k: number
  x: number
  z: number
  h: number
  turn: number
  style: number
  recipe?: number
  filter?: number
  logistics?: number[]
  a?: number
  sa?: number
  b?: number
  sb?: number
  from?: number
  startSlot?: number
  to?: number
  endSlot?: number
  next?: number
}
function migrate(input: unknown[], name: unknown): Design {
  if (input.length > 300000) throw Error('原型工程过大')
  const records = input as Legacy[]
  const byId = new Map<number, Entity>()
  for (const rec of records) {
    if (!rec || !modelIds[rec.k] || ![rec.x, rec.z].every(Number.isFinite)) throw Error('原型记录无效')
    let n = make(rec.k, point(rec.x, -rec.z, rec.h ?? 0), rec.id, (rec.turn || 0) * 90, rec.style || 0)
    n.recipe = rec.recipe || 0
    n.filter = rec.filter || 0
    if (isStation(n) && Array.isArray(rec.logistics))
      rec.logistics.forEach((v, i) => {
        if (v) n = setStorage(n, i, v)
      })
    if (byId.has(n.id)) throw Error('原型工程中存在重复编号')
    byId.set(n.id, n)
  }
  function pin(id: number, slot = 0, port = false): Link {
    const host = byId.get(id)
    if (!host) throw Error('原型工程缺少端点')
    if (isBelt(host)) return {id, slot: -1}
    const g = geometry(host)?.prefabGeometry
    const list = port ? g?.portPoses : g?.slotPoses
    const p = list?.[slot]?.position
    if (!p || !list) throw Error('原型工程缺少建筑槽位')
    const dist = (i: number) =>
      Math.hypot(list[i].position[0] - p[0], list[i].position[1] - p[1], list[i].position[2] + p[2])
    return {id, slot: list.reduce((best, _, i) => (dist(i) < dist(best) ? i : best), 0)}
  }
  for (const rec of records) {
    const n = byId.get(rec.id)!
    if (isArm(n) && rec.a && rec.b) {
      n.input = pin(rec.a, rec.sa)
      n.output = pin(rec.b, rec.sb)
      const ends = armEnds(n, byId)
      if (!ends) throw Error('未能还原分拣器')
      Object.assign(n, armCenter(...ends), {yaw: bearing(...ends), params: [clamp(Math.round(span(...ends)), 1, 3)]})
    }
    if (rec.from) n.input = pin(rec.from, rec.startSlot, true)
    if (rec.to) n.output = pin(rec.to, rec.endSlot, true)
    if (rec.next && byId.has(rec.next)) {
      n.output = {id: rec.next, slot: 1}
      n.yaw = bearing(n, byId.get(rec.next)!)
    }
  }
  return {name: typeof name === 'string' ? name : '原型蓝图', description: '', entities: [...byId.values()]}
}

import {byMachine, groups, info, isArm, isLab, materials, modelIds, param, recipes} from '../catalog'
import {applyFilter, deviceSettings, filterOf, patchDevice} from '../device'
import {setLineStack} from '../throughput'
import type {Workshop} from '../store'
import {changeDisplay, Detail, displayOptions, Hint, Motion} from '../display'
import {acceptsFuel, baseGeneration, boosted, fuelType, isGenerator, toggleBoost} from '../generation'
import {bool, fields, integer, numberIn, oneOf} from '../input'
import {copySettings} from '../placement'
import {capacity, configured, productionTarget, recipeOf, speedMode} from '../production'
import {stationDetails} from '../station'
import type {Entity} from '../types'
import type {EntityInfo, EntityPatch, EntitySummary, StationInfo} from './contract'
import {itemId, project, target, targets, textField, type Handlers, type Workspace} from './context'

// =============== 设备快照与配置 ===============
// 工程快照和原始蓝图通过专门的导出接口传递。分页和变更通知不复制原生扩展字。
function summary(n: Entity): EntitySummary {
  const {id, item, model, x, y, h, yaw} = n
  return {id, item, model, name: info(item).name, x, y, h, yaw, recipe: recipeOf(n)?.id ?? 0}
}
function details(w: Workshop, n: Entity): EntityInfo {
  const {tilt, params, plan, input, output, parent} = n
  const hidden = plan?.hidden ?? 0
  return {
    ...summary(n),
    tilt,
    filter: filterOf(n),
    device: deviceSettings(w, n),
    params,
    plan,
    input,
    output,
    parent,
    display: {animations: !(hidden & Motion), enhancements: !(hidden & Detail), labels: !(hidden & Hint)},
    capacity: capacity(n),
  }
}
function configure(w: Workshop, source: Entity, patch: EntityPatch) {
  fields(
    patch,
    'recipe research acceleration spray utilization active target note fuel boost battery veins flow fieldRate cargo filter miningSpeed device power alarm matchTarget',
  )
  const supports = (valid: boolean) => {
    if (!valid) throw Error('此建筑不支持所选设置')
  }
  let n = source
  if (patch.recipe !== undefined || patch.spray !== undefined || patch.acceleration !== undefined) {
    supports(byMachine.has(n.item))
    const old = recipeOf(n)
    const recipe = patch.recipe === undefined ? (old?.id ?? 0) : integer(patch.recipe, 0, 32767)
    if (!recipe && (patch.acceleration !== undefined || patch.spray !== undefined)) throw Error('请先选择配方')
    const spray = patch.spray === undefined ? n.plan?.spray : oneOf(patch.spray, [0, 1, 2, 4])
    const speed = patch.acceleration === undefined ? !!old && speedMode(n) : bool(patch.acceleration)
    n = configured(n, recipe, spray, speed)
  }
  if (patch.research !== undefined) {
    supports(isLab(n))
    n = {...n, params: param(n, {0: bool(patch.research) ? 2 : 1})}
  }
  if (patch.boost !== undefined) {
    supports(n.item === 2210)
    if (bool(patch.boost) !== boosted(n)) n = toggleBoost(n)
  }
  if (patch.miningSpeed !== undefined) {
    supports(n.item === 2316)
    n = {...n, params: param(n, {329: numberIn(patch.miningSpeed, 100, 300, 10) * 100})}
  }
  if (patch.device !== undefined) n = patchDevice(w, n, patch.device)
  if (patch.filter !== undefined) n = applyFilter(w, n, patch.filter)
  const plan = {...n.plan}
  if (patch.fuel !== undefined) {
    supports(!!fuelType(n.item))
    if (patch.fuel !== 0 && !acceptsFuel(n.item, itemId(patch.fuel))) throw Error('燃料与发电设施不匹配')
    plan.fuel = patch.fuel
    delete plan.power
  }
  if (patch.alarm !== undefined) plan.alarm = bool(patch.alarm)
  if (patch.power !== undefined) {
    supports(isGenerator(n.item) || n.item === 2208)
    if (patch.power === null) delete plan.power
    else if (n.item === 2208) {
      if (recipeOf(n)) throw Error('请将射线接收站切换到发电模式')
      const limit = Math.max(info(n.item).properties['无透镜发电上限'] ?? 0, baseGeneration(n))
      plan.power = numberIn(patch.power, 0, limit, 100000)
    } else plan.power = numberIn(patch.power, 0, 1e12)
  }
  if (patch.cargo !== undefined) {
    supports(isArm(n))
    plan.cargo = integer(patch.cargo, 1, 12)
  }
  if (patch.battery !== undefined) {
    supports(n.item === 2206 || n.item === 2207)
    plan.battery = oneOf(patch.battery, [0, 1, 2])
  }
  if (patch.veins !== undefined) {
    supports(n.item === 2301 || n.item === 2316)
    plan.veins = integer(patch.veins, 1, 48)
  }
  if (patch.fieldRate !== undefined) {
    supports(n.item === 2105 || n.item === 2307)
    plan.fieldRate = numberIn(patch.fieldRate, 0.01, 20, 0.01)
  }
  if (patch.flow !== undefined) {
    supports(n.item === 2314)
    plan.flow = integer(patch.flow, 1, 120)
  }
  if (patch.active !== undefined) plan.active = bool(patch.active)
  if (patch.utilization !== undefined) plan.utilization = numberIn(patch.utilization, 0, 1)
  const match = patch.matchTarget === undefined ? false : bool(patch.matchTarget)
  if (match && (patch.target === undefined || patch.utilization !== undefined || patch.active === false))
    throw Error('匹配负荷需要目标产能，不能同时指定负荷或停机')
  if (patch.target !== undefined) {
    supports(byMachine.has(n.item))
    const full = match ? capacity({...n, plan}).full : 0
    if (match && !full) throw Error('请先选取可以生产的配方')
    Object.assign(plan, productionTarget(numberIn(patch.target, 0, 1e8), full, match))
  }
  if (patch.note !== undefined) plan.note = textField(patch.note, 2048)
  return Object.keys(plan).length ? {...n, plan} : n
}
export function entityHandlers(
  state: Workspace,
): Pick<
  Handlers,
  | 'catalog.items'
  | 'catalog.recipes'
  | 'catalog.buildings'
  | 'entity.list'
  | 'entity.get'
  | 'entity.configure'
  | 'entity.copySettings'
  | 'entity.display'
  | 'station.get'
  | 'station.update'
  | 'station.telemetry'
> {
  const {work, hud, readings} = state
  function stationInfo(id: number): StationInfo {
    return {...stationDetails(work.value, target(state, id)), reading: readings.get(id) ?? null}
  }
  return {
    'catalog.items': () => materials().map(({id, name}) => ({id, name})),
    'catalog.buildings': () =>
      groups.flatMap((group) =>
        group.items.map((id) => ({id, name: info(id).name, group: group.title, model: modelIds[id]})),
      ),
    'catalog.recipes': ({item}) =>
      item === undefined ? [...recipes.values()] : (byMachine.get(itemId(item, true)) ?? []),
    'entity.list'(req) {
      fields(req, 'item offset limit selection')
      const {item, offset = 0, limit = 100, selection = false} = req
      integer(offset, 0, 300000)
      integer(limit, 1, 500)
      bool(selection)
      if (item !== undefined) integer(item, 1, 32767)
      const rows: EntitySummary[] = []
      let total = 0
      for (const n of work.value.nodes.values()) {
        if ((item !== undefined && n.item !== item) || (selection && !hud.selected.has(n.id))) continue
        if (total >= offset && rows.length < limit) rows.push(summary(n))
        total++
      }
      return {total, rows}
    },
    'entity.get': ({id}) => details(work.value, target(state, id)),
    'entity.configure'(req) {
      fields(req, 'id patch')
      const n = target(state, req.id)
      const w = work.value
      const updated = configure(w, n, req.patch)
      const device = req.patch.device
      if (device?.kind === 'belt' && device.lineStack !== undefined) {
        // 标记、整线层数和规划必须在一次撤销中一起还原。
        const stack = device.lineStack ?? undefined
        const delta = setLineStack(w, n, stack)
        const put = delta.put.filter((v) => v.id !== n.id)
        put.push({...updated, plan: {...updated.plan, stack}})
        w.commit({...delta, put})
      } else if (Object.keys(req.patch).length) state.update(n, updated, '调整建筑设置')
      return details(w, target(state, n.id))
    },
    'entity.display'(req) {
      fields(req, 'ids patch')
      fields(req.patch, 'animations enhancements labels')
      const nodes = targets(state, req.ids)
      let next = nodes
      for (const {key, bit} of displayOptions) {
        const value = req.patch[key]
        if (value === undefined) continue
        const changed = new Map(changeDisplay(next, bit, bool(value)).map((n) => [n.id, n]))
        next = next.map((n) => changed.get(n.id) ?? n)
      }
      const put = next.filter((n, i) => nodes[i] !== n)
      if (put.length) work.value.commit({put, remove: [], label: '调整建筑显示', displayOnly: true})
      return project(state)
    },
    'entity.copySettings'(req) {
      fields(req, 'from ids')
      const n = target(state, req.from)
      const nodes = work.value.labColumns(targets(state, req.ids))
      const put = nodes
        .filter((t) => t.id !== n.id)
        .map((t) => {
          const updated = copySettings(n, t, work.value)
          if (!updated) throw Error('无法应用到建筑 #' + t.id)
          return updated
        })
      if (put.length) work.value.commit({put, remove: [], label: '复制建筑设置'})
      return project(state)
    },
    'station.get': ({id}) => stationInfo(id),
    'station.update'(req) {
      fields(req, 'id patch')
      const n = target(state, req.id)
      state.changeStation(n.id, req.patch)
      return stationInfo(n.id)
    },
    'station.telemetry'(req) {
      fields(req, 'id reading')
      const n = target(state, req.id)
      state.readStation(n.id, req.reading)
      return stationInfo(n.id)
    },
  }
}

import {geometry, isArm, isBelt, researching, isStation, label, modelIds, stationCount} from './catalog'
import {armEnds, armError, beltError, sprayFeed} from './connections'
import {verticalError} from './placement'
import {needsFuel} from './generation'
import {pole} from './planet'
import {covered, powerGrid} from './power'
import {capacity, fmt, manufacturing, recipeOf, watts} from './production'
import {laneSteps, ports} from './throughput'
import type {Workshop} from './store'
import type {Diagnostic} from './types'

// =============== 供电覆盖与施工检查 ===============
// 图纸内没有发电源的电网给出一次提示，负荷与实际能源保障分开检查。
export function audit(store: Workshop, limit = 500): Diagnostic[] {
  const check = inspectionSteps(store, limit)
  for (;;) {
    const step = check.next()
    if (step.done) return step.value
  }
}

/** 进度为 0 到 1。只截断列表长度，已有大量普通警告时仍要检查每个碰撞和断开的端口。 */
export function* inspectionSteps(store: Workshop, limit = 500): Generator<number, Diagnostic[]> {
  const errors: Diagnostic[] = [],
    warnings: Diagnostic[] = []
  if (limit <= 0) return []
  const power = powerGrid(store).summarySteps()
  let grid = power.next()
  while (!grid.done) {
    yield grid.value * 0.1
    grid = power.next()
  }
  for (const group of grid.value.values()) {
    if (group.id && group.draw > group.supply)
      warnings.push({
        id: group.sample,
        kind: 'warning',
        message:
          '电网 #' + group.id + (group.supply ? ' 缺电 ' + watts(group.draw - group.supply) : ' 尚未接入图内电源'),
      })
    if (warnings.length >= limit) break
  }
  const scan = laneSteps(store)
  let lines = scan.next()
  while (!lines.done) {
    yield 0.1 + lines.value * 0.15
    lines = scan.next()
  }
  for (const lane of lines.value) {
    if (warnings.length >= limit) break
    warnings.push({
      id: lane.id,
      kind: 'warning',
      message: '共用带速不足，需 ' + fmt(lane.requested, 1) + '/min，上限 ' + fmt(lane.speed, 1) + '/min',
    })
  }
  let checked = 0
  for (const {node: n, boxes} of store.spatial.entries.values()) {
    if (errors.length >= limit) break
    if (++checked % 96 === 0) yield 0.25 + (0.75 * checked) / store.nodes.size
    const flag = (message: string, kind: Diagnostic['kind'] = 'warning') => {
      const list = kind === 'error' ? errors : warnings
      if (list.length < limit) list.push({id: n.id, message, kind})
    }
    if (!modelIds[n.item] || !geometry(n)) flag('未知原型，使用占位体显示')
    if (pole(n.y)) flag('位于极点，朝向按所选经线显示，请在游戏中核实')
    // 普通提示已满时仍须核对承载带和底座，不能让末尾的断接被前面的缺电提示挤掉。
    const stack = verticalError(n, store.nodes)
    if (stack) flag(stack, 'error')
    const collision = store.spatial.conflict(n, boxes, undefined, true)
    if (collision) flag(collision, 'error')
    if (isArm(n)) {
      const ends = armEnds(n, store.nodes)
      const issue = ends ? armError(...ends) : '分拣器缺少端点'
      if (issue) flag(issue, 'error')
      if ([n.input, n.output].some((link) => link && store.occupied(link.id, link.slot, n.id)))
        flag('端点已被其他设备占用', 'error')
    }
    if (isBelt(n)) {
      const next = store.nodes.get(n.output?.id ?? -1)
      const source = store.nodes.get(n.input?.id ?? -1)
      const issue = (next && beltError(n, next, next)) || (source && beltError(n, source, source))
      if (issue) flag(issue, 'error')
      continue
    }
    const needsRecipe = manufacturing(n.item) && !researching(n)
    const workingRecipe = needsRecipe && recipeOf(n)
    if (needsRecipe && !workingRecipe) {
      if (n.recipe) flag('配方与机型不兼容', 'error')
      else flag('尚未设置生产配方')
    }
    if (warnings.length >= limit) continue
    if (!stack && n.item === 2313 && !sprayFeed(n, store)?.belt) flag('喷涂机上层供剂口未连接传送带')
    if (n.item === 2107 && !n.filter) flag('物流配送器尚未设置配送物品')
    if (needsFuel(n)) flag('需要燃料')
    if (isStation(n)) {
      let set = false
      for (let i = 0; i < stationCount(n.item); i++) set ||= n.params[i * 6] > 0
      if (!set) flag('物流站尚未配置货物')
      const missing = store
        .neighbors(n.id)
        .some((o) => isBelt(o) && o.input?.id === n.id && !n.params[193 + o.input.slot * 4])
      if (missing) flag('输出带缺少货物过滤')
      if (n.params[328] > (n.plan?.pilerLevel ?? 1)) flag('输出货物集装数量高于规划科技上限')
      if (
        store.neighbors(n.id).some((o) => {
          if (!isBelt(o) || o.input?.id !== n.id) return false
          const slot = n.params[193 + o.input.slot * 4] - 1
          return slot >= 0 && (!n.params[6 * slot] || !n.params[6 * slot + 3])
        })
      )
        flag('输出口指定的物品槽为空或上限为零')
    }
    if (workingRecipe && !n.parent) {
      const cap = capacity(n),
        io = ports(n, store)
      if (io.reason && io.ratio < 1) flag(io.reason)
      if (cap.target > cap.full) flag('单机达不到目标，至少需要 ' + cap.machines + ' 台' + label(n))
    }
    if (!covered(n, store)) flag('不在供电范围内')
    if ([2105, 2301, 2306, 2307, 2316, 2213].includes(n.item)) flag('当前视图不含存档资源与地形，需在游戏中核实位置')
  }
  return [...errors, ...warnings.slice(0, limit - errors.length)]
}

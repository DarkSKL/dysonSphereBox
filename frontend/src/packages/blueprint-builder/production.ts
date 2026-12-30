import {
  beltRate,
  byMachine,
  dischargeId,
  info,
  isArm,
  isBelt,
  isLab,
  isStation,
  param,
  recipes,
  researching,
} from './catalog'
import {baseOffset, stationParams} from './logistics'
import {generation as ratedGeneration} from './generation'
import {clamp} from './planet'
import type {Capacity} from './api/contract'
export type {Capacity} from './api/contract'
import type {Change, Entity, MaterialRate, Part, Recipe, Spray} from './types'

// =============== 配方、增产和额定流量 ===============
// 所有产物流量使用每分钟，功率使用瓦。利用率、采集条件和目标留在草稿。只有真实机器写入原生配方与增产模式。
export const manufacturing = (item: number): boolean =>
  [2302, 2303, 2304, 2305, 2308, 2309, 2310, 2317, 2318, 2319, 2315, 2901, 2902].includes(item)
// 资源和工作模式使用量化表中的计算项，面板只让用户设置设备实际需要的条件。
export function productionSetting(item: number): string {
  switch (item) {
    case 2301:
    case 2316:
      return '矿脉种类'
    case 2306:
      return '抽取液体'
    case 2307:
      return '开采资源'
    case 2105:
      return '采集物品'
    case 2208:
    case 2209:
      return '工作模式'
    case 2314:
      return '分馏产物'
    default:
      return '配方'
  }
}
export const recipeOf = (n: Entity): Recipe | undefined => {
  if (researching(n)) return
  if (n.item === 2209) return recipes.get(n.params[0] === 1 ? 12208 : n.params[0] === -1 ? dischargeId : 0)
  if (n.item === 2208 && n.params[0] !== 1208) return
  const recipe = recipes.get(
    manufacturing(n.item) ? n.recipe : (n.plan?.resource ?? (n.item === 2314 ? 115 : n.item === 2208 ? 11208 : 0)),
  )
  return recipe?.machines.includes(n.item) ? recipe : undefined
}
// 没有机甲消耗时无线塔只取待机功率。可在详细设置中按充电时间占比估算平均负荷。
export const utilization = (n: Entity): number =>
  n.plan?.active === false ? 0 : clamp(n.plan?.utilization ?? (n.item === 2202 ? 0 : 1), 0, 1)
// 两种研究站的基础研究速度来自图鉴，矩阵制造倍率只作用于制造模式。
export const researchRate = (n: Entity): number =>
  researching(n) ? (info(n.item).properties['基础研究速度'] ?? 0) * utilization(n) : 0
export const extraAllowed = (r?: Recipe): boolean => !!r && !!(r.spray & 2)
export const speedMode = (n: Entity, r = recipeOf(n)): boolean =>
  !extraAllowed(r) || (n.plan?.acceleration ?? n.params[isLab(n) ? 1 : 0] === 1)
export function configured(n: Entity, recipe: number, spray: Spray = 0, acceleration = false): Entity {
  const r = recipes.get(recipe)
  if (recipe && !r?.machines.includes(n.item)) throw Error('此设施无法使用选定配方')
  if (!r || !(r.spray & 3)) spray = 0
  const speed = !!r && (acceleration || !extraAllowed(r))
  const plan = {...n.plan, acceleration: speed, spray}
  if (n.item === 2208) return {...n, params: param(n, {0: recipe ? 1208 : 0}), plan: {...plan, resource: recipe}}
  if (n.item === 2209)
    return {
      ...n,
      params: param(n, {0: r?.outputs[0]?.id === 2207 ? 1 : recipe ? -1 : 0}),
      plan: {...plan, resource: recipe},
    }
  if (!manufacturing(n.item)) return {...n, plan: {...plan, resource: recipe}}
  // 模式与本地图纸是否供应增产剂相互独立。原生 0 为额外产出，1 为生产加速。
  const mode = speed ? 1 : 0
  return {...n, recipe, plan, params: param(n, isLab(n) ? {0: 1, 1: mode} : {0: mode})}
}

/** 与量化模块同表。输入的喷涂等级和原生增产模式是独立信息。 */
export function effects(p: Spray) {
  if (!p) return {extra: 1, rate: 1, power: 1}
  if (p === 1) return {extra: 1.125, rate: 1.25, power: 1.3}
  return {extra: 1.15 + 0.025 * p, rate: 1 + 0.25 * p, power: 0.9 + 0.4 * p}
}
/** 面板中的运动速度是每秒往返次数。夹爪科技与集装层数只影响件数。 */
export function trips(n: Entity): number {
  if (!isArm(n)) return 0
  const fields = info(n.item).properties
  const seconds = fields['单程耗时']
  const speed = fields['往返速度'] ?? (seconds ? 1 / (2 * seconds) : [1.5, 3, 6, 10][n.item - 2011])
  return speed / clamp(n.params[0] || 1, 1, 3)
}
export function throughput(n: Entity): number {
  if (isBelt(n)) return beltRate(n.item) * 60 * (n.plan?.stack ?? 1)
  if (!isArm(n)) return 0
  const payload = n.plan?.cargo ?? (n.item === 2014 ? 2 : 1)
  return trips(n) * 60 * payload
}
export function nominal(n: Entity): number {
  if (n.item === 2105) return 0
  if (n.item === 2209) return n.params[0] === 1 ? (info(n.item).properties['输入功率'] ?? 54000000) : 0
  if (n.item === 2206 || n.item === 2207)
    return n.plan?.battery === 1 ? (info(n.item).properties['输入功率'] ?? 1500000) : 0
  if (isStation(n)) return (n.params[320] ?? stationParams(n)[320]) * 60
  if (n.item === 2107) return (n.params[2] || 0) * 60
  if (n.item === 3009 && n.params[baseOffset(n)] > 0) return n.params[baseOffset(n)] * 60
  const profile = info(n.item)
  return profile.work || profile.idle
}
export function capacity(n: Entity): Capacity {
  const r = recipeOf(n),
    profile = info(n.item)
  const enabled = r && r.spray & 3 ? (n.plan?.spray ?? 0) : 0
  const effect = effects(enabled)
  const factor = utilization(n)
  const extra = speedMode(n, r) ? 1 : effect.extra
  let speed = profile.speed * (speedMode(n, r) ? effect.rate : 1)
  if (n.item === 2301 || n.item === 2316) speed *= n.plan?.veins ?? 1
  if (n.item === 2316) speed *= clamp((n.params[329] || 10000) / 10000, 1, 3)
  if (n.item === 2314) speed *= n.plan?.flow ?? 30
  if (n.item === 2307 || n.item === 2105) speed *= n.plan?.fieldRate ?? 1
  const seconds = r ? r.seconds / speed : 0
  const cycles = seconds ? 60 / seconds : 0
  const scale = (items: Part[], multiple: number) => items.map((p) => ({id: p.id, n: p.n * cycles * multiple * factor}))
  const inputs = scale(r?.inputs ?? [], 1),
    outputs = scale(r?.outputs ?? [], extra)
  const full = (r?.outputs[0].n || 0) * cycles * extra
  const target = r ? n.plan?.target || 0 : 0
  let generation = ratedGeneration(n)
  if (n.item === 2208 && r) generation = 0
  if (n.item === 2209) generation = n.params[0] === -1 ? (profile.properties['输出功率'] ?? 54000000) * speed : 0
  if (n.item === 2206 || n.item === 2207)
    generation = n.plan?.battery === 2 ? (profile.properties['输出功率'] ?? 2250000) : 0
  const supply = generation * factor
  const work = Math.max(nominal(n) * (n.item === 2209 ? speed : effect.power), profile.idle)
  const idle = profile.idle
  const draw = manufacturing(n.item) && !r && !researching(n) ? idle : idle + (work - idle) * factor
  const spray = enabled
    ? {
        id: enabled === 4 ? 1143 : enabled === 2 ? 1142 : 1141,
        n: inputs.reduce((sum, p) => sum + p.n, 0) / (enabled === 4 ? 60 : enabled === 2 ? 24 : 12),
      }
    : undefined
  return {
    recipe: r,
    cycles: cycles * factor,
    inputs,
    outputs,
    full,
    target,
    seconds,
    supply,
    draw,
    extra,
    speed,
    spray,
    machines: target && full ? Math.ceil(target / full - 1e-8) : 0,
  }
}

/** 目标可高于单机满载。保留总需求，当前设备负荷最多 100%。 */
export function productionTarget(target: number, full: number, match: boolean) {
  if (!match || !full) return {target}
  return {target, utilization: clamp(target / full, 0, 1), active: true}
}

// =============== 增量产能台账 ===============
// 更新设置或撤销时只对事务前后的设备做加减。指针移动和视口旋转不重新扫描工厂。
export class Production {
  readonly balance = new Map<number, MaterialRate>()
  readonly outputByRecipe = new Map<number, number>()
  draw = 0
  supply = 0
  idle = 0
  researchers = 0
  research = 0
  producers = 0
  unset = 0
  constructor(nodes: Iterable<Entity>) {
    for (const n of nodes) this.add(n, 1)
  }
  change(event: Change): void {
    for (const n of event.before) this.add(n, -1)
    for (const n of event.after) this.add(n, 1)
  }
  private record({id, n}: Part, dir: 'input' | 'output', sign: number): void {
    const row = this.balance.get(id) ?? {id, n: 0, input: 0, output: 0}
    row[dir] += sign * n
    row.n = row.output - row.input
    if (Math.abs(row.input) + Math.abs(row.output) < 1e-6) this.balance.delete(id)
    else this.balance.set(id, row)
  }
  private add(n: Entity, sign: number): void {
    if (isBelt(n)) return
    const value = capacity(n)
    this.draw += value.draw * sign
    this.supply += value.supply * sign
    this.idle += info(n.item).idle * sign
    if (value.recipe) {
      this.producers += sign
      const r = value.recipe.id
      const rate = (this.outputByRecipe.get(r) ?? 0) + sign * (value.outputs[0]?.n || 0)
      if (rate < 1e-6) this.outputByRecipe.delete(r)
      else this.outputByRecipe.set(r, rate)
    } else if (researching(n)) {
      this.researchers += sign
      this.research += sign * researchRate(n)
    } else if (byMachine.has(n.item) && n.item !== 2208 && n.item !== 2209) this.unset += sign
    for (const p of value.inputs) this.record(p, 'input', sign)
    for (const p of value.outputs) this.record(p, 'output', sign)
    if (value.spray) this.record(value.spray, 'input', sign)
  }
}

export const fmt = (n: number, d = 2): string =>
  Number(n.toFixed(d)).toLocaleString('zh-CN', {maximumFractionDigits: d})
// 实录设备表头保留三位有效数字；统计列表沿用下面的紧凑格式。
export function meterWatts(watts: number) {
  if (watts <= 0) return '0 W'
  const i = clamp(Math.floor(Math.log10(watts) / 3), 0, 3)
  const n = watts / 1000 ** i
  return n.toFixed(n >= 100 ? 0 : n >= 10 ? 1 : 2) + ' ' + ['W', 'kW', 'MW', 'GW'][i]
}
export const watts = (n: number): string =>
  Math.abs(n) >= 1e9
    ? fmt(n / 1e9) + ' GW'
    : Math.abs(n) >= 1e6
      ? fmt(n / 1e6) + ' MW'
      : Math.abs(n) >= 1e3
        ? fmt(n / 1e3) + ' kW'
        : fmt(n) + ' W'

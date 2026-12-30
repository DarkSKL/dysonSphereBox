import {info, itemDetails} from './catalog'
import type {Entity} from './types'

// =============== 发电设施与燃料 ===============
// 可燃物类别、转化率、额定功率与热值使用本地游戏图鉴。工程只记录选用的燃料，绝不向蓝图参数写入库存。
export const fuelType = (id: number) => (id === 2210 ? '质能' : id === 2211 ? '核能' : id === 2204 ? '化学' : '')
export const isGenerator = (id: number) => [2203, 2204, 2205, 2210, 2211, 2213].includes(id)
export const hasPowerPanel = (id: number) => isGenerator(id) || [2201, 2202, 2206, 2207, 2212, 3007].includes(id)

export function acceptsFuel(plant: number, item: number): boolean {
  const kind = fuelType(plant)
  return !!kind && itemDetails.get(item)?.properties.some((p) => p.label === '燃料类型' && p.value === kind) === true
}
export function fuels(id: number): number[] {
  return Array.from(itemDetails.keys()).filter((item) => acceptsFuel(id, item))
}
export const needsFuel = (node: Entity) => node.plan?.fuel === 0 && !!fuelType(node.item)
// 原生人造恒星的第 0 个参数是沙盒百倍发电。旧工程只记录在 plan，打开时不主动改动导入参数。
export const boosted = (node: Entity) => node.item === 2210 && (node.plan?.boost ?? node.params[0] > 0)
export function toggleBoost(node: Entity): Entity {
  if (node.item !== 2210) return node
  const params = node.params.slice()
  params[0] = boosted(node) ? 0 : 1
  return {...node, params, plan: node.plan && {...node.plan, boost: undefined}}
}
/** 设置框展示未套用百倍发电、启停或负荷的基准值。 */
export function baseGeneration(node: Entity): number {
  const p = info(node.item).properties
  const hot = node.item === 2210 && node.plan?.fuel === 1804 ? p['奇异湮灭燃料棒发电功率'] : undefined
  return node.plan?.power ?? hot ?? p['基础发电功率'] ?? p['发电功率'] ?? 0
}
export function generation(node: Entity): number {
  if (needsFuel(node)) return 0
  const base = baseGeneration(node)
  return boosted(node) ? base * 100 : base
}
/** 实录 72.1 秒装入奇异湮灭燃料棒且负荷为零时，面板仍显示基础性能。
 * 按基础与带载的比值缩放，保留百倍发电和利用率。手填功率优先。 */
export function idleGeneration(node: Entity, planned: number): number {
  if (node.item !== 2210 || node.plan?.fuel !== 1804 || node.plan.power != null) return planned
  const p = info(node.item).properties
  const base = p['基础发电功率'],
    hot = p['奇异湮灭燃料棒发电功率']
  return base && hot ? (planned * base) / hot : planned
}
/** 满负荷下每分钟消耗。网络实际发电量还要按该电网负载比例折算。 */
export function fuelRate(node: Entity, watts: number): number {
  const id = node.plan?.fuel
  if (!id || !watts) return 0
  const heat = info(id).properties['燃料热值']
  const efficiency = (info(node.item).properties['能量转化率'] ?? 100) / 100
  return heat && efficiency ? (60 * watts) / (heat * efficiency) : 0
}

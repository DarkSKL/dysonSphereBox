import type {BlueprintBuilding} from '../../dsp-blueprint-editor/dsp-blueprint-editor.esm'
import vanilla from './data/vanilla.json'
import type {AreaProductionData, FloorplanArea, ProductionBalance, ProductionFlowRow} from './types'

// =============== 蓝图理论产能分析 ===============
// 说明：沿用后端 helper/factory/inspect.go 的未喷涂基础满载口径，按配方计算单区毛输入/毛输出，
//       再在选定 Area 集合上求净流量（净输出 = 毛输出 - 毛输入），自动抵消内部中间品，
//       并结合物流运输站供需槽位把真正跨边界的原料/主产物优先置顶。
// 边界：不含增产剂倍率、实际带速瓶颈与供电不足；分馏塔等 ticks=0 的配方只计入 unratedMachines，不伪造零速率。

interface RecipeEntry {
  readonly factories: readonly number[]
  readonly inputs: Readonly<Record<number, number>>
  readonly outputs: Readonly<Record<number, number>>
  readonly ticks: number
}

const names: Readonly<Record<number, string>> = vanilla.items
const speeds: Readonly<Record<number, number>> = vanilla.speeds
const recipes: Readonly<Record<number, RecipeEntry>> = vanilla.recipes
const iconCoords: Readonly<Record<number, readonly number[]>> = vanilla.icons

const EPSILON = 1e-4

/** 返回物品在图鉴图标图集 icons.webp 中的 64×64 像素格左上角坐标；未收录返回 undefined。 */
export function itemIconCoord(itemId: number): readonly [number, number] | undefined {
  const coord = iconCoords[itemId]
  return coord && coord.length >= 2 ? [coord[0], coord[1]] : undefined
}

function activeRecipeOf(building: BlueprintBuilding): RecipeEntry | undefined {
  const recipe = recipes[building.recipeId]
  return recipe?.factories.includes(building.itemId) && building.parameters?.researchMode !== 2 ? recipe : undefined
}

/** 测量单个 Area 内所有已配置生产设施的理论毛输入/毛输出速率与物流站边界供需物品。 */
export function measureAreaProduction(records: readonly BlueprintBuilding[]): AreaProductionData {
  const grossInputs: Record<number, number> = {}
  const grossOutputs: Record<number, number> = {}
  const demands = new Set<number>()
  const supplies = new Set<number>()
  let configuredMachines = 0
  let unratedMachines = 0

  for (const b of records) {
    // 物流运输站（行星内 2103 / 星际 2104）供需配置：1=供应、2=需求
    if ((b.itemId === 2103 || b.itemId === 2104) && Array.isArray(b.parameters?.storage)) {
      for (const slot of b.parameters.storage) {
        if (!slot || !(slot.itemId > 0)) continue
        if (slot.localLogic === 1 || slot.remoteLogic === 1) supplies.add(slot.itemId)
        if (slot.localLogic === 2 || slot.remoteLogic === 2) demands.add(slot.itemId)
      }
    }

    const recipe = activeRecipeOf(b)
    if (!recipe) continue
    configuredMachines++
    const speed = speeds[b.itemId]
    if (!(recipe.ticks > 0) || !(speed > 0)) {
      unratedMachines++
      continue
    }
    const cyclesPerMin = 3600 * speed / recipe.ticks
    for (const [key, count] of Object.entries(recipe.inputs)) {
      const id = Number(key)
      grossInputs[id] = (grossInputs[id] ?? 0) + cyclesPerMin * count
    }
    for (const [key, count] of Object.entries(recipe.outputs)) {
      const id = Number(key)
      grossOutputs[id] = (grossOutputs[id] ?? 0) + cyclesPerMin * count
    }
  }

  return {
    grossInputs,
    grossOutputs,
    stationDemands: [...demands].sort((a, b) => a - b),
    stationSupplies: [...supplies].sort((a, b) => a - b),
    configuredMachines,
    unratedMachines,
  }
}

/** 汇总所选 Area 的净输入与净输出，主产物与纯边界物料置顶，整数机台差额自然归入次级层。 */
export function summarizeAreaProduction(areas: readonly FloorplanArea[], primaryProductId?: number | null): ProductionBalance {
  const grossIn = new Map<number, number>()
  const grossOut = new Map<number, number>()
  const demands = new Set<number>()
  const supplies = new Set<number>()
  let configuredMachines = 0
  let unratedMachines = 0

  for (const area of areas) {
    const prod = area.production
    if (!prod) continue
    configuredMachines += prod.configuredMachines
    unratedMachines += prod.unratedMachines
    for (const id of prod.stationDemands) demands.add(id)
    for (const id of prod.stationSupplies) supplies.add(id)
    for (const [key, val] of Object.entries(prod.grossInputs)) {
      const id = Number(key)
      grossIn.set(id, (grossIn.get(id) ?? 0) + val)
    }
    for (const [key, val] of Object.entries(prod.grossOutputs)) {
      const id = Number(key)
      grossOut.set(id, (grossOut.get(id) ?? 0) + val)
    }
  }

  const allIds = new Set<number>([...grossIn.keys(), ...grossOut.keys()])
  const inputs: ProductionFlowRow[] = []
  const outputs: ProductionFlowRow[] = []
  let totalInputRate = 0
  let totalOutputRate = 0

  for (const itemId of allIds) {
    const gi = grossIn.get(itemId) ?? 0
    const go = grossOut.get(itemId) ?? 0
    const net = go - gi
    if (Math.abs(net) <= EPSILON) continue

    if (net < 0) {
      const rate = -net
      totalInputRate += rate
      const stationLinked = demands.has(itemId)
      const pureExternal = go <= EPSILON
      inputs.push({
        itemId,
        name: names[itemId] ?? `物品 ${itemId}`,
        ratePerMinute: rate,
        grossInput: gi,
        grossOutput: go,
        tier: pureExternal || stationLinked ? 'boundary' : 'residual',
        stationLinked,
      })
    } else {
      const rate = net
      totalOutputRate += rate
      const stationLinked = supplies.has(itemId)
      const isPrimary = primaryProductId != null && itemId === primaryProductId
      const pureFinal = gi <= EPSILON
      outputs.push({
        itemId,
        name: names[itemId] ?? `物品 ${itemId}`,
        ratePerMinute: rate,
        grossInput: gi,
        grossOutput: go,
        tier: isPrimary ? 'primary' : (pureFinal || stationLinked ? 'boundary' : 'residual'),
        stationLinked,
      })
    }
  }

  const tierRank = (tier: ProductionFlowRow['tier']): number => (tier === 'primary' ? 0 : tier === 'boundary' ? 1 : 2)
  const sortFlow = (a: ProductionFlowRow, b: ProductionFlowRow) =>
    tierRank(a.tier) - tierRank(b.tier)
    || b.ratePerMinute - a.ratePerMinute
    || a.itemId - b.itemId

  inputs.sort(sortFlow)
  outputs.sort(sortFlow)

  return {inputs, outputs, totalInputRate, totalOutputRate, configuredMachines, unratedMachines}
}

const commaInt = new Intl.NumberFormat('zh-CN', {maximumFractionDigits: 0})
const commaOne = new Intl.NumberFormat('zh-CN', {maximumFractionDigits: 1})
const commaTwo = new Intl.NumberFormat('zh-CN', {maximumFractionDigits: 2})

/**
 * 格式化每分钟物料速率，针对大数值自动切换紧凑工程单位（k / M / G），避免窄格溢出。
 * compact=false：10 万以下保留精确千分位（如 17,520）；compact=true：1 万起自动紧凑为 17.5k。
 */
export function formatFlowRate(value: number, compact = false): string {
  if (!Number.isFinite(value) || value <= 0) return '0'
  if (value >= 1e9) return `${Number((value / 1e9).toFixed(2))}G`
  if (value >= 1e6) return `${Number((value / 1e6).toFixed(value >= 1e7 ? 1 : 2))}M`
  if (value >= (compact ? 1e4 : 1e5)) {
    const k = value / 1e3
    return `${Number(k.toFixed(k >= 100 ? 1 : 2))}k`
  }
  if (value >= 100) return commaInt.format(Math.round(value))
  if (value >= 10) return commaOne.format(Number(value.toFixed(1)))
  if (value >= 0.05) return commaTwo.format(Number(value.toFixed(2)))
  return '<0.1'
}

/** 混合对数比例（0–1）：当最大/最小速率相差数个数量级时，既突出头部项又保留中低流量项的可读性。 */
export function scaledBarRatio(rate: number, maxRate: number): number {
  if (!(rate > 0) || !(maxRate > 0)) return 0
  if (rate >= maxRate) return 1
  const linear = rate / maxRate
  const log = Math.log1p(rate) / Math.log1p(maxRate)
  return Math.min(1, Math.max(0.05, linear * 0.32 + log * 0.68))
}

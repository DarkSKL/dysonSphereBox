import type {quant} from '../../../../wailsjs/go/models'
import {
  addRat,
  compareRat,
  divRat,
  floorBigRat,
  formatExactPercentDisplay,
  formatRatDisplay,
  makeRat,
  mulRat,
  parseExactOrNumber,
  ratToExactNumberLike,
  ratToNumber,
  subRat,
  ZERO_RAT,
  type BigRat,
} from './factory-exact'

// =============== 产线传送带负载与最大承载台数核算 ===============
// 职责：基于后端精确满载能力与单机毛流，核算单条产线在 Mk.I / Mk.II / Mk.III（含 1~4 层堆叠）传送带上的建筑负载及单带最多支持设备台数。
// 使用：由右侧产线检查器调用；公式与 Go 侧 helper/blueprint/build/core/preparation.go 的 productionBeltRowLimit 严格保持同源。
// 边界：每种输入/输出/喷涂供剂物品独立占带，以单台满负荷峰值物料为瓶颈，不以期望流量低估满载带宽，不在缺失满载数据时伪造结果。

export type BeltStackLevel = 1 | 2 | 3 | 4

export interface BeltTierSpec {
  readonly level: 1 | 2 | 3
  readonly code: 'Mk.I' | 'Mk.II' | 'Mk.III'
  readonly label: string
  readonly icon: string
  readonly itemsPerSecond: number
  readonly basePerMinute: number
}

// 说明：基准运力与 Go helper/transport/capacity.go 严格一致（6/12/30 件每秒 => 360/720/1800 件每分钟）。
export const BELT_TIER_SPECS: readonly BeltTierSpec[] = [
  {level: 1, code: 'Mk.I', label: '传送带', icon: '传送带', itemsPerSecond: 6, basePerMinute: 360},
  {level: 2, code: 'Mk.II', label: '高速传送带', icon: '高速传送带', itemsPerSecond: 12, basePerMinute: 720},
  {level: 3, code: 'Mk.III', label: '极速传送带', icon: '急速传送带', itemsPerSecond: 30, basePerMinute: 1800},
]

export const BELT_STACK_LEVELS: readonly BeltStackLevel[] = [1, 2, 3, 4]

export type BeltChannelSide = 'in' | 'out' | 'spray'

export interface BeltChannelLoad {
  itemId: number
  name: string
  side: BeltChannelSide
  perMachine: BigRat
  perMachineText: string
}

export interface BeltTierLoadRow {
  spec: BeltTierSpec
  stackLevel: BeltStackLevel
  capacityPerMinute: number
  capacityRat: BigRat
  /** 单带最多支持的整数满载设备台数（0 表示单台即超出单带上限） */
  maxMachines: bigint
  maxMachinesText: string
  /** 理论连续台数上限（用于悬停提示解释非整除情况） */
  exactMaxMachinesText: string
  /** 单带满配（maxMachines 台）时的主产物总产出 /min */
  maxOutputText: string
  /** 当前产线台数在单带满载口径下的带负载比例（> 1 表示超出单带） */
  loadRatio: number
  loadPercentText: string
  /** 当前产线期望流量口径下的带负载比例（用于悬停补充对照） */
  expectedLoadPercentText: string
  /** 当前产线全部设备满载所需独立带数（单机超带时为 null） */
  beltsNeeded: bigint | null
  beltsNeededText: string
  /** 单带是否足以直通承载当前产线的全部满载设备 */
  fitsSingleBelt: boolean
  /** 是否连单台满载设备都无法承载 */
  singleMachineExceeds: boolean
  /** 视觉状态分级：normal | warn | overload */
  tone: 'normal' | 'warn' | 'overload'
  /** 是否为当前产线单带可承载的最低等级传送带 */
  isMinSufficient: boolean
  /** 是否为当前堆叠层数下单带支持设备台数最多的传送带等级 */
  isHighestCapacity: boolean
  /** 完整悬停工程说明 */
  tooltip: string
}

export interface ProductionBeltLoadSummary {
  machineCount: number
  stackLevel: BeltStackLevel
  /** 触发单带瓶颈的单机峰值通道（并列最大值全部保留） */
  bottlenecks: BeltChannelLoad[]
  bottleneckLabel: string
  bottleneckPeakText: string
  totalPeakFullText: string
  totalPeakExpectedText: string
  hasSpareUtilization: boolean
  tiers: BeltTierLoadRow[]
  minSufficientTier: BeltTierLoadRow | null
  highestCapacityTier: BeltTierLoadRow
  summaryText: string
}

const SIDE_LABEL: Record<BeltChannelSide, string> = {
  in: '入料',
  out: '出料',
  spray: '供剂',
}

function formatBigIntCount(value: bigint): string {
  const s = value.toString()
  if (s.length <= 4) return s
  return s.replace(/\B(?=(\d{3})+(?!\d))/g, ',')
}

// =============== 单机独立带通道拆解 ===============
// 逻辑流：1. 由 capacity.grossOutputs / machineCount 还原单机出料毛流 =>
//         2. 启用喷涂且具备配方原型时，以 cyclesPerMinute × recipe.itemCounts 分离纯原料带与独立供剂带 =>
//         3. 其余情况由 capacity.grossInputs / machineCount 还原单机入料毛流。
function collectSingleMachineChannels(
  production: quant.Production,
  capacity: quant.ProductionCapacity,
  recipe: quant.Recipe | null,
): BeltChannelLoad[] {
  const machineCount = Math.trunc(production.machineCount)
  if (machineCount <= 0) return []
  const countRat = makeRat(BigInt(machineCount), 1n)
  const channels: BeltChannelLoad[] = []

  const cyclesRat = parseExactOrNumber(capacity.cyclesPerMinuteExact, capacity.cyclesPerMinute)
  const hasSeparateSpray = production.increasePoints > 0 && Boolean(recipe) && Boolean(cyclesRat && cyclesRat.num > 0n)

  const recipeInputsPerMachine = new Map<number, BigRat>()
  if (hasSeparateSpray && recipe && cyclesRat) {
    for (let i = 0; i < (recipe.items?.length ?? 0); i++) {
      const itemId = recipe.items[i]
      const rawCount = parseExactOrNumber(undefined, recipe.itemCounts?.[i] ?? 0)
      if (!rawCount || rawCount.num <= 0n) continue
      const rate = mulRat(cyclesRat, rawCount)
      const prev = recipeInputsPerMachine.get(itemId)
      recipeInputsPerMachine.set(itemId, prev ? addRat(prev, rate) : rate)
    }
  }

  for (const item of capacity.grossInputs ?? []) {
    const totalRat = parseExactOrNumber(item.exact, item.ratePerMinute)
    if (!totalRat || totalRat.num <= 0n) continue
    const perMachine = divRat(totalRat, countRat)
    if (!perMachine || perMachine.num <= 0n) continue

    if (hasSeparateSpray) {
      const recipePart = recipeInputsPerMachine.get(item.itemId) ?? ZERO_RAT
      const sprayPart = subRat(perMachine, recipePart)
      if (recipePart.num > 0n) {
        channels.push({
          itemId: item.itemId,
          name: item.name,
          side: 'in',
          perMachine: recipePart,
          perMachineText: formatRatDisplay(recipePart, 2),
        })
      }
      if (sprayPart.num > 0n) {
        channels.push({
          itemId: item.itemId,
          name: item.name,
          side: 'spray',
          perMachine: sprayPart,
          perMachineText: formatRatDisplay(sprayPart, 2),
        })
      }
      continue
    }

    channels.push({
      itemId: item.itemId,
      name: item.name,
      side: 'in',
      perMachine,
      perMachineText: formatRatDisplay(perMachine, 2),
    })
  }

  for (const item of capacity.grossOutputs ?? []) {
    const totalRat = parseExactOrNumber(item.exact, item.ratePerMinute)
    if (!totalRat || totalRat.num <= 0n) continue
    const perMachine = divRat(totalRat, countRat)
    if (!perMachine || perMachine.num <= 0n) continue
    channels.push({
      itemId: item.itemId,
      name: item.name,
      side: 'out',
      perMachine,
      perMachineText: formatRatDisplay(perMachine, 2),
    })
  }

  return channels
}

/**
 * computeProductionBeltLoad 计算单条产线在三级传送带下的建筑负载与单带最大设备承载能力。
 * 边界：缺少完整配置满负荷能力、台数非正或无正毛流时返回 null，不以期望净流替代估算。
 */
export function computeProductionBeltLoad(
  production: quant.Production | undefined,
  capacity: quant.ProductionCapacity | undefined,
  recipe: quant.Recipe | null,
  stackLevel: BeltStackLevel = 1,
  decimals = 2,
): ProductionBeltLoadSummary | null {
  if (!production || !capacity) return null
  const machineCount = Math.trunc(production.machineCount)
  if (machineCount <= 0) return null

  const channels = collectSingleMachineChannels(production, capacity, recipe)
  if (!channels.length) return null

  let peakRat = channels[0].perMachine
  for (let i = 1; i < channels.length; i++) {
    if (compareRat(channels[i].perMachine, peakRat) > 0) peakRat = channels[i].perMachine
  }
  if (peakRat.num <= 0n) return null

  // 合并同物品名称的并列瓶颈，保持顺序稳定。
  const bottlenecks: BeltChannelLoad[] = []
  const seenKeys = new Set<string>()
  for (const channel of channels) {
    if (compareRat(channel.perMachine, peakRat) !== 0) continue
    const key = `${channel.side}:${channel.itemId}`
    if (seenKeys.has(key)) continue
    seenKeys.add(key)
    bottlenecks.push(channel)
  }

  const countRat = makeRat(BigInt(machineCount), 1n)
  const machineBig = BigInt(machineCount)
  const totalPeakFull = mulRat(peakRat, countRat)
  const utilRat = parseExactOrNumber(capacity.utilizationExact, capacity.utilization)
  const hasSpareUtilization = Boolean(utilRat && utilRat.num > 0n && compareRat(utilRat, makeRat(1n, 1n)) < 0)
  const totalPeakExpected = utilRat && utilRat.num > 0n ? mulRat(totalPeakFull, utilRat) : totalPeakFull
  const singleMainOut = parseExactOrNumber(capacity.outputPerMachinePerMinuteExact, capacity.outputPerMachinePerMinute)

  const uniqueNames = [...new Set(bottlenecks.map(entry => entry.name))]
  const bottleneckLabel = uniqueNames.length <= 2
    ? uniqueNames.join(' / ')
    : `${uniqueNames[0]} 等 ${uniqueNames.length} 项`
  const bottleneckDetail = bottlenecks.map(entry => `${SIDE_LABEL[entry.side]}·${entry.name}`).join('、')
  const bottleneckPeakText = formatRatDisplay(peakRat, decimals)
  const totalPeakFullText = formatRatDisplay(totalPeakFull, decimals)
  const totalPeakExpectedText = formatRatDisplay(totalPeakExpected, decimals)

  const tiers: BeltTierLoadRow[] = BELT_TIER_SPECS.map(spec => {
    const capacityPerMinute = spec.basePerMinute * stackLevel
    const capacityRat = makeRat(BigInt(capacityPerMinute), 1n)
    const exactMaxRat = divRat(capacityRat, peakRat) ?? ZERO_RAT
    const maxMachines = floorBigRat(exactMaxRat)
    const maxMachinesText = formatBigIntCount(maxMachines)
    const exactMaxMachinesText = formatRatDisplay(exactMaxRat, 2)

    const maxOutputRat = singleMainOut && maxMachines > 0n
      ? mulRat(singleMainOut, makeRat(maxMachines, 1n))
      : ZERO_RAT
    const maxOutputText = maxMachines > 0n && maxOutputRat.num > 0n ? formatRatDisplay(maxOutputRat, decimals) : '0'

    const loadRat = divRat(totalPeakFull, capacityRat) ?? ZERO_RAT
    const loadRatio = ratToNumber(loadRat)
    const loadPercentText = formatExactPercentDisplay(ratToExactNumberLike(loadRat), loadRatio, loadRatio >= 1 ? 1 : 2)

    const expLoadRat = divRat(totalPeakExpected, capacityRat) ?? ZERO_RAT
    const expectedLoadPercentText = formatExactPercentDisplay(ratToExactNumberLike(expLoadRat), ratToNumber(expLoadRat), 2)

    const singleMachineExceeds = maxMachines === 0n
    const fitsSingleBelt = !singleMachineExceeds && machineBig <= maxMachines
    const beltsNeeded = singleMachineExceeds ? null : (machineBig + maxMachines - 1n) / maxMachines
    const beltsNeededText = beltsNeeded !== null ? formatBigIntCount(beltsNeeded) : '—'

    let tone: BeltTierLoadRow['tone'] = 'normal'
    if (!fitsSingleBelt) tone = 'overload'
    else if (loadRatio >= 0.85) tone = 'warn'

    const stackHint = stackLevel > 1 ? `（${stackLevel} 层堆叠，单层 ${spec.basePerMinute}/min）` : '（单层）'
    const capacityHint = singleMachineExceeds
      ? `单带上限：0 台（单台满载峰值 ${bottleneckPeakText}/min 已超过单带 ${capacityPerMinute}/min，理论仅 ${exactMaxMachinesText} 台）`
      : `单带最多支持：${maxMachinesText} 台满载${exactMaxRat.den !== 1n ? `（理论 ${exactMaxMachinesText} 台）` : ''}${maxOutputRat.num > 0n ? `，满配主产出 ${maxOutputText}/min` : ''}`
    const currentHint = singleMachineExceeds
      ? `当前 ${machineCount} 台满载峰值 ${totalPeakFullText}/min（带负载 ${loadPercentText}），需升级传送带或提高堆叠层数`
      : `当前 ${machineCount} 台满载峰值 ${totalPeakFullText}/min（带负载 ${loadPercentText}，占单带台数 ${machineCount}/${maxMachinesText} 台，需 ${beltsNeededText} 条带）`
    const expectedHint = hasSpareUtilization
      ? `\n当前期望峰值：${totalPeakExpectedText}/min（期望带负载 ${expectedLoadPercentText}）`
      : ''

    return {
      spec,
      stackLevel,
      capacityPerMinute,
      capacityRat,
      maxMachines,
      maxMachinesText,
      exactMaxMachinesText,
      maxOutputText,
      loadRatio,
      loadPercentText,
      expectedLoadPercentText,
      beltsNeeded,
      beltsNeededText,
      fitsSingleBelt,
      singleMachineExceeds,
      tone,
      isMinSufficient: false,
      isHighestCapacity: false,
      tooltip: `${spec.label} ${spec.code} · 单带运力 ${capacityPerMinute}/min${stackHint}\n瓶颈物料：${bottleneckDetail}（${bottleneckPeakText}/min/台）\n${capacityHint}\n${currentHint}${expectedHint}`,
    }
  })

  const minSufficientTier = tiers.find(row => row.fitsSingleBelt) ?? null
  if (minSufficientTier) minSufficientTier.isMinSufficient = true

  // 极速传送带（Mk.III）运力恒最大，单带最多支持设备台数最高。
  const highestCapacityTier = tiers[tiers.length - 1]
  highestCapacityTier.isHighestCapacity = true

  let summaryText = ''
  if (highestCapacityTier.singleMachineExceeds) {
    summaryText = stackLevel < 4
      ? `${highestCapacityTier.spec.label} (${highestCapacityTier.spec.code}) 在 ${stackLevel} 层下单带仍不足以承载 1 台满载，可切换更高堆叠层数核验。`
      : `${highestCapacityTier.spec.label} (${highestCapacityTier.spec.code}) 4 层满堆叠下单台峰值仍超单带，需多口并行供出。`
  } else if (minSufficientTier) {
    summaryText = minSufficientTier.spec.level === highestCapacityTier.spec.level
      ? `${highestCapacityTier.spec.code} 承载最高（单带最多 ${highestCapacityTier.maxMachinesText} 台），当前 ${machineCount} 台恰需 ${minSufficientTier.spec.code} 单带直通。`
      : `${highestCapacityTier.spec.code} 支持最多设备（单带 ${highestCapacityTier.maxMachinesText} 台）；当前 ${machineCount} 台用 ${minSufficientTier.spec.code} 单带即可承载。`
  } else {
    summaryText = `${highestCapacityTier.spec.code} 支持最多设备（单带 ${highestCapacityTier.maxMachinesText} 台）；当前 ${machineCount} 台超单带上限，建议 ${highestCapacityTier.spec.code} 拆为 ${highestCapacityTier.beltsNeededText} 排${stackLevel < 4 ? '或启用堆叠' : ''}。`
  }

  return {
    machineCount,
    stackLevel,
    bottlenecks,
    bottleneckLabel,
    bottleneckPeakText,
    totalPeakFullText,
    totalPeakExpectedText,
    hasSpareUtilization,
    tiers,
    minSufficientTier,
    highestCapacityTier,
    summaryText,
  }
}

import {buildingKind, resolveModelKey, type BuildingKind} from '../../algorithm-viz/src/catalog'
import {formatFlowRate, itemIconCoord, scaledBarRatio, summarizeAreaProduction} from './production'
import {spriteFrame} from './sprites'
import {chamferedRectPath, drawCornerBrackets, drawIsoCube, type ChartFonts, type FloorplanPalette} from './theme'
import type {BuildingInventory, BuildingInventoryRow, FloorplanArea, FloorplanScene, GridRect, ProductionBalance, ProductionFlowRow} from './types'

// =============== 右侧蓝图工程分析面板 ===============
// 说明：采用「上区产能分析（净输入 / 净输出）+ 下区建筑清单（分组明细 + 合计）」的双段结构，
//       视觉延续「量化与蓝图」的切角外壳、括角刻线、Oxanium 表格数字与蓝/青/金/紫四口径语义色。
// 大数据策略：
//   1. 输入/输出自动区分为「核心边界项（主产物 / 纯原料 / 物流塔配置）」与「次级/余量项」；
//   2. 核心项采用双列精读格（附混合对数微条，跨越 4 个数量级仍可读），单条时自动铺满整行；
//   3. 条目过多时，次级项自动收敛为 4 列紧凑图标速率格，最多展示 2 行，超出部分合并为「+N 项 · 速率」聚合格；
//   4. 数值超大时自动切换 k / M / G 紧凑工程单位，彻底杜绝纵向爆炸与横向文字溢出。

const numbers = new Intl.NumberFormat('zh-CN', {maximumFractionDigits: 2})
const integers = new Intl.NumberFormat('zh-CN', {maximumFractionDigits: 0})
const ITEM_SPRITE_CELL = 64
const MAX_PRIMARY_INPUTS = 8
const MAX_PRIMARY_OUTPUTS = 4
const SECONDARY_COLS = 4
const MAX_SECONDARY_SLOTS = SECONDARY_COLS * 2

type GroupKey = 'production' | 'logistics' | 'power' | 'storage' | 'other'
interface InventoryGroup {
  readonly key: GroupKey
  readonly label: string
  readonly rows: readonly BuildingInventoryRow[]
  readonly count: number
  readonly demandWatts: number
  readonly generationWatts: number
}

interface PanelContext {
  readonly scene: FloorplanScene
  readonly areas: readonly FloorplanArea[]
  readonly scope: string
  readonly isFullScene: boolean
}

interface FlowBandPlan {
  readonly kind: 'input' | 'output'
  readonly label: string
  readonly totalCount: number
  readonly totalRate: number
  readonly primary: readonly ProductionFlowRow[]
  readonly secondaryVisible: readonly ProductionFlowRow[]
  readonly overflowCount: number
  readonly overflowRate: number
  readonly maxPrimaryRate: number
  readonly primaryCols: 1 | 2
  readonly primaryRowH: number
  readonly primaryRows: number
  readonly secondaryRows: number
  readonly height: number
}

interface PanelSummary {
  readonly hasGeneration: boolean
  readonly designWidth: number
  readonly production: ProductionBalance
  readonly inputBand: FlowBandPlan | null
  readonly outputBand: FlowBandPlan | null
  readonly groups: readonly InventoryGroup[]
  readonly showGroupHeaders: boolean
  readonly compactRows: boolean
  readonly totalCount: number
  readonly totalGeneration: number
  readonly totalDemand: number
  readonly missingPower: number
  readonly missingFootprints: number
  readonly envelopeGrid2: number
  readonly maxRowFootprint: number
  readonly maxRowDemand: number
  readonly maxRowGeneration: number
  readonly notes: readonly string[]
}

const GROUP_ORDER: readonly {key: GroupKey; label: string}[] = [
  {key: 'production', label: '生产制造'},
  {key: 'logistics', label: '物流输送'},
  {key: 'power', label: '供电储能'},
  {key: 'storage', label: '采集仓储'},
  {key: 'other', label: '防御其他'},
]

function groupOf(itemId: number): GroupKey {
  const kind: BuildingKind = buildingKind(itemId)
  if (kind === 'machine') return 'production'
  if (kind === 'station' || kind === 'belt' || kind === 'sorter' || kind === 'splitter') return 'logistics'
  if (kind === 'power') return 'power'
  if (kind === 'extractor' || kind === 'storage') return 'storage'
  return 'other'
}

function groupAccent(key: GroupKey, palette: FloorplanPalette): string {
  switch (key) {
    case 'production': return palette.accentProduction
    case 'logistics': return palette.accentBuilding
    case 'power': return palette.accentPower
    case 'storage': return palette.accentSpace
    default: return palette.textMuted
  }
}

function watts(value: number): string {
  for (const [unit, size] of [['GW', 1e9], ['MW', 1e6], ['kW', 1e3]] as const) {
    if (value >= size) return `${numbers.format(value / size)} ${unit}`
  }
  return `${numbers.format(value)} W`
}

function measured(value: number, missing: number, format: (n: number) => string): string {
  if (!missing) return format(value)
  return value > 0 ? `≥${format(value)}` : '未知'
}

function powerText(row: BuildingInventoryRow, generation: boolean): string {
  const transfer = generation ? row.dischargeWatts : row.chargeWatts
  if (transfer) return (generation ? '放 ' : '充 ') + watts(transfer)
  if (!generation && row.selfPoweredWatts) return `自供 ${watts(row.selfPoweredWatts)}`
  const value = generation ? row.generationWatts : row.demandWatts
  return measured(value, row.missingPower, n => n ? watts(n) : '—')
}

function compactCount(value: number): string {
  return value >= 1e6 ? formatFlowRate(value, true) : integers.format(value)
}

function percentText(part: number, total: number): string {
  if (!(total > 0) || !(part > 0)) return '0%'
  return `${Number(Math.min(100, (part / total) * 100).toFixed(1))}%`
}

/**
 * 为单侧物流流向（净输入 / 净输出）规划分层密度布局：
 * - 优先把主产物、纯外部原料、物流塔配置项放入双列精读区（上限 8/4 项）；
 * - 其余或超出项自动折叠为最多 2 行的 4 列紧凑图标速率矩阵，再超出时末格合并为「+N 项」。
 */
function planFlowBand(
  kind: 'input' | 'output',
  rows: readonly ProductionFlowRow[],
  totalRate: number,
): FlowBandPlan | null {
  if (!rows.length) return null
  const primaryCap = kind === 'input' ? MAX_PRIMARY_INPUTS : MAX_PRIMARY_OUTPUTS
  const boundaryRows = rows.filter(r => r.tier !== 'residual')
  // 若全部都是中间品差额（极少见），仍取前几项进入主区展示，避免主区为空。
  const primaryCount = boundaryRows.length > 0
    ? Math.min(boundaryRows.length, primaryCap)
    : Math.min(rows.length, kind === 'input' ? 6 : 2)
  const primary = rows.slice(0, primaryCount)
  const rest = rows.slice(primaryCount)

  let secondaryVisible: readonly ProductionFlowRow[] = []
  let overflowCount = 0
  let overflowRate = 0
  if (rest.length > 0) {
    if (rest.length <= MAX_SECONDARY_SLOTS) {
      secondaryVisible = rest
    } else {
      secondaryVisible = rest.slice(0, MAX_SECONDARY_SLOTS - 1)
      const hidden = rest.slice(MAX_SECONDARY_SLOTS - 1)
      overflowCount = hidden.length
      overflowRate = hidden.reduce((sum, r) => sum + r.ratePerMinute, 0)
    }
  }

  const primaryCols: 1 | 2 = primary.length === 1 ? 1 : 2
  const primaryRowH = primary.length <= 2 ? 32 : 28
  const primaryRows = Math.ceil(primary.length / primaryCols)
  const secondarySlotCount = secondaryVisible.length + (overflowCount > 0 ? 1 : 0)
  const secondaryRows = secondarySlotCount > 0 ? Math.ceil(secondarySlotCount / SECONDARY_COLS) : 0
  const maxPrimaryRate = primary.reduce((m, r) => Math.max(m, r.ratePerMinute), 0)

  const headerH = 20
  const primaryH = primaryRows * primaryRowH + Math.max(0, primaryRows - 1) * 4
  const secondaryH = secondaryRows > 0 ? 18 + secondaryRows * 23 + Math.max(0, secondaryRows - 1) * 4 : 0
  const height = headerH + 4 + primaryH + (secondaryH > 0 ? 6 + secondaryH : 0)

  return {
    kind,
    label: kind === 'input' ? '净输入' : '净输出',
    totalCount: rows.length,
    totalRate,
    primary,
    secondaryVisible,
    overflowCount,
    overflowRate,
    maxPrimaryRate,
    primaryCols,
    primaryRowH,
    primaryRows,
    secondaryRows,
    height,
  }
}

function notesFor(inventory: BuildingInventory, production: ProductionBalance): string[] {
  const notes = ['产能按配方未喷涂基础满载净平衡估算；占地按同类型投影计格，合计已去重。']
  if (production.unratedMachines > 0) {
    notes.push(`含 ${integers.format(production.unratedMachines)} 台分馏等来料依赖型设施，不计入固定速率。`)
  }
  if (inventory.rows.some(r => r.chargeWatts || r.dischargeWatts || r.selfPoweredWatts)) {
    notes.push('储能充放上限与轨道采集器自供功率单列，不计入电网发用电合计。')
  }
  if (inventory.rows.some(r => r.missingFootprints || r.missingPower)) {
    notes.push('「未知」表示缺少原型数据，「≥」表示已知部分下界。')
  }
  return notes
}

function summarizePanel(
  inventory: BuildingInventory,
  areas: readonly FloorplanArea[],
  primaryProductId?: number | null,
): PanelSummary {
  const hasGeneration = inventory.rows.some(r => r.generationWatts > 0 || r.dischargeWatts > 0)
  const designWidth = hasGeneration ? 508 : 472
  const production = summarizeAreaProduction(areas, primaryProductId)
  const inputBand = planFlowBand('input', production.inputs, production.totalInputRate)
  const outputBand = planFlowBand('output', production.outputs, production.totalOutputRate)

  const buckets = new Map<GroupKey, BuildingInventoryRow[]>()
  let totalCount = 0, totalGeneration = 0, totalDemand = 0, missingPower = 0, missingFootprints = 0
  let maxRowFootprint = 0, maxRowDemand = 0, maxRowGeneration = 0

  for (const row of inventory.rows) {
    const key = groupOf(row.itemId)
    const list = buckets.get(key)
    if (list) list.push(row)
    else buckets.set(key, [row])

    totalCount += row.count
    totalGeneration += row.generationWatts
    totalDemand += row.demandWatts
    missingPower += row.missingPower
    missingFootprints += row.missingFootprints

    if (row.footprintGrid2 > maxRowFootprint) maxRowFootprint = row.footprintGrid2
    const effDemand = row.demandWatts || row.chargeWatts || row.selfPoweredWatts
    if (effDemand > maxRowDemand) maxRowDemand = effDemand
    const effGen = row.generationWatts || row.dischargeWatts
    if (effGen > maxRowGeneration) maxRowGeneration = effGen
  }

  const groups: InventoryGroup[] = []
  for (const def of GROUP_ORDER) {
    const rows = buckets.get(def.key)
    if (!rows?.length) continue
    let count = 0, demandWatts = 0, generationWatts = 0
    for (const r of rows) {
      count += r.count
      demandWatts += r.demandWatts
      generationWatts += r.generationWatts
    }
    groups.push({key: def.key, label: def.label, rows, count, demandWatts, generationWatts})
  }

  let envelopeGrid2 = 0
  for (const area of areas) envelopeGrid2 += area.width * area.height

  const showGroupHeaders = groups.length >= 2 && inventory.rows.length >= 4
  const compactRows = inventory.rows.length > 22
  const notes = notesFor(inventory, production)

  return {
    hasGeneration, designWidth, production, inputBand, outputBand,
    groups, showGroupHeaders, compactRows,
    totalCount, totalGeneration, totalDemand, missingPower, missingFootprints, envelopeGrid2,
    maxRowFootprint, maxRowDemand, maxRowGeneration, notes,
  }
}

interface PanelMetrics {
  readonly headerH: number
  readonly capSectionH: number
  readonly bldSectionHeadH: number
  readonly tableHeadH: number
  readonly groupHeadH: number
  readonly baseRowH: number
  readonly totalH: number
  readonly notesH: number
  readonly naturalHeight: number
}

function measureLayout(summary: PanelSummary, rowCount: number): PanelMetrics {
  const headerH = 42
  const hasFlow = Boolean(summary.inputBand || summary.outputBand)
  let capSectionH: number
  if (!hasFlow) {
    capSectionH = 56
  } else {
    const bandGap = summary.inputBand && summary.outputBand ? 12 : 0
    capSectionH = 26 + 8 + (summary.inputBand?.height ?? 0) + bandGap + (summary.outputBand?.height ?? 0) + 12
  }
  const bldSectionHeadH = 32
  const tableHeadH = 26
  const groupHeadH = summary.showGroupHeaders ? 23 : 0
  const baseRowH = summary.compactRows ? 25 : 30
  const totalH = 35
  const notesH = 16 + summary.notes.length * 15 + 22
  const bodyRowsH = rowCount === 0
    ? 42
    : rowCount * baseRowH + (summary.showGroupHeaders ? summary.groups.length * groupHeadH : 0)
  const naturalHeight = headerH + capSectionH + bldSectionHeadH + tableHeadH + bodyRowsH + totalH + notesH
  return {headerH, capSectionH, bldSectionHeadH, tableHeadH, groupHeadH, baseRowH, totalH, notesH, naturalHeight}
}

/** 计算右侧分析面板在整幅画布中的建议宽高；自动高度容纳全部行，显式尺寸下等比缩放。 */
export function inventoryPanelSize(
  width: number,
  inventory: BuildingInventory,
  areas: readonly FloorplanArea[],
  primaryProductId?: number | null,
) {
  const summary = summarizePanel(inventory, areas, primaryProductId)
  const metrics = measureLayout(summary, inventory.rows.length)
  const minW = summary.hasGeneration ? 360 : 344
  const targetRatio = summary.hasGeneration ? 0.355 : 0.33
  const maxRatio = summary.hasGeneration ? 0.42 : 0.38
  const panelWidth = Math.min(width * maxRatio, Math.max(minW, width * targetRatio))
  return {width: panelWidth, height: metrics.naturalHeight * panelWidth / summary.designWidth}
}

// =============== 图标与单元格绘制辅助 ===============

/** 绘制物料图标（来自图鉴精灵图集 icons.webp）；图集未就绪或未收录时使用几何色标回退。 */
function drawItemIcon(
  ctx: CanvasRenderingContext2D,
  itemIcons: HTMLImageElement | undefined,
  itemId: number,
  x: number,
  y: number,
  size: number,
  fallbackColor: string,
) {
  const coord = itemIconCoord(itemId)
  if (itemIcons && coord) {
    ctx.drawImage(itemIcons, coord[0], coord[1], ITEM_SPRITE_CELL, ITEM_SPRITE_CELL, x, y, size, size)
    return
  }
  const cx = x + size / 2
  const cy = y + size / 2
  const r = size * 0.34
  ctx.save()
  ctx.fillStyle = fallbackColor
  ctx.globalAlpha = 0.22
  ctx.beginPath()
  ctx.moveTo(cx, cy - r); ctx.lineTo(cx + r, cy); ctx.lineTo(cx, cy + r); ctx.lineTo(cx - r, cy)
  ctx.closePath(); ctx.fill()
  ctx.globalAlpha = 0.9
  ctx.strokeStyle = fallbackColor
  ctx.lineWidth = 1.2
  ctx.stroke()
  ctx.restore()
}

/** 在凹槽中绘制建筑俯视图；传送带与分拣器按档位绘制几何简标。 */
function drawBuildingIconBay(
  ctx: CanvasRenderingContext2D,
  atlas: HTMLImageElement | undefined,
  itemId: number,
  x: number,
  midY: number,
  size: number,
  palette: FloorplanPalette,
) {
  const top = midY - size / 2
  ctx.fillStyle = palette.iconBayBg
  ctx.fillRect(x, top, size, size)
  ctx.strokeStyle = palette.iconBayBorder
  ctx.lineWidth = 1
  ctx.strokeRect(x + 0.5, top + 0.5, size - 1, size - 1)

  const cx = x + size / 2
  const frame = spriteFrame(resolveModelKey(itemId))
  if (atlas && frame) {
    const [sx, sy, sw, sh] = frame
    const pad = 2.5
    const s = (size - pad * 2) / Math.max(sw, sh)
    ctx.drawImage(atlas, sx, sy, sw, sh, cx - (sw * s) / 2, midY - (sh * s) / 2, sw * s, sh * s)
    return
  }

  if (itemId >= 2001 && itemId <= 2003) {
    const color = palette.beltLegendColors[itemId - 2001] ?? palette.accentBuilding
    ctx.save()
    ctx.strokeStyle = color
    ctx.lineWidth = 1.4
    ctx.lineCap = 'round'
    ctx.lineJoin = 'round'
    ctx.beginPath()
    ctx.moveTo(x + 4, midY - 4); ctx.lineTo(x + size - 4, midY - 4)
    ctx.moveTo(x + 4, midY + 4); ctx.lineTo(x + size - 4, midY + 4)
    ctx.moveTo(cx - 3.5, midY - 2.3); ctx.lineTo(cx - 1, midY); ctx.lineTo(cx - 3.5, midY + 2.3)
    ctx.moveTo(cx + 1, midY - 2.3); ctx.lineTo(cx + 3.5, midY); ctx.lineTo(cx + 1, midY + 2.3)
    ctx.stroke()
    ctx.restore()
    return
  }

  if (itemId >= 2011 && itemId <= 2014) {
    const color = palette.sorterColors[itemId - 2011] ?? palette.accentPower
    ctx.save()
    ctx.strokeStyle = color
    ctx.fillStyle = color
    ctx.lineWidth = 1.6
    ctx.lineCap = 'round'
    ctx.beginPath()
    ctx.moveTo(x + 5, midY + 3.5); ctx.lineTo(x + size - 5, midY - 3.5)
    ctx.moveTo(x + size - 8.5, midY - 3.5); ctx.lineTo(x + size - 5, midY - 3.5); ctx.lineTo(x + size - 5.5, midY)
    ctx.stroke()
    ctx.beginPath()
    ctx.arc(x + 5, midY + 3.5, 1.8, 0, Math.PI * 2)
    ctx.fill()
    ctx.restore()
    return
  }

  ctx.save()
  ctx.strokeStyle = palette.textMuted
  ctx.lineWidth = 1.2
  ctx.beginPath()
  ctx.moveTo(cx, midY - 5); ctx.lineTo(cx + 5, midY); ctx.lineTo(cx, midY + 5); ctx.lineTo(cx - 5, midY)
  ctx.closePath(); ctx.stroke()
  ctx.restore()
}

function drawInlineBar(
  ctx: CanvasRenderingContext2D,
  rightX: number,
  bottomY: number,
  trackWidth: number,
  ratio: number,
  color: string,
  trackColor: string,
) {
  if (!(ratio > 0)) return
  const clamped = Math.min(1, Math.max(0.03, ratio))
  const leftX = rightX - trackWidth
  ctx.fillStyle = trackColor
  ctx.fillRect(leftX, bottomY, trackWidth, 2)
  const fillW = Math.max(2, trackWidth * clamped)
  ctx.fillStyle = color
  ctx.fillRect(rightX - fillW, bottomY, fillW, 2)
}

function truncateText(ctx: CanvasRenderingContext2D, text: string, maxWidth: number): string {
  if (maxWidth <= 0) return ''
  if (ctx.measureText(text).width <= maxWidth) return text
  let end = text.length
  while (end > 1 && ctx.measureText(`${text.slice(0, end)}…`).width > maxWidth) end--
  return `${text.slice(0, end)}…`
}

/** 绘制单侧物流流向区（核心双列精读格 + 可选 4 列次级紧凑图标速率格 + 溢出聚合格）。 */
function drawFlowBand(
  ctx: CanvasRenderingContext2D,
  plan: FlowBandPlan,
  x: number,
  y: number,
  width: number,
  palette: FloorplanPalette,
  fonts: ChartFonts,
  itemIcons?: HTMLImageElement,
) {
  const isInput = plan.kind === 'input'
  const accent = isInput ? palette.accentBuilding : palette.accentProduction
  const accentText = isInput ? (palette.dark ? '#7cd4ff' : '#1f5086') : palette.accentProductionText
  const softFill = isInput
    ? (palette.dark ? 'rgba(76, 194, 255, 0.085)' : 'rgba(47, 98, 159, 0.06)')
    : (palette.dark ? 'rgba(62, 224, 176, 0.09)' : 'rgba(2, 114, 91, 0.065)')
  const highlightBorder = isInput
    ? (palette.dark ? 'rgba(76, 194, 255, 0.34)' : 'rgba(47, 98, 159, 0.28)')
    : (palette.dark ? 'rgba(62, 224, 176, 0.44)' : 'rgba(2, 114, 91, 0.36)')

  // 1. 流向子标题行（色标 + 名称 + 总种数与总速率）
  const headMid = y + 10
  ctx.fillStyle = accent
  ctx.fillRect(x, headMid - 3.5, 5, 7)

  ctx.textBaseline = 'middle'
  ctx.textAlign = 'left'
  ctx.fillStyle = palette.textPrimary
  ctx.font = `600 11.5px ${fonts.ui}`
  ctx.fillText(plan.label, x + 9, headMid + 0.5)

  ctx.fillStyle = palette.textMuted
  ctx.font = `400 10.5px ${fonts.ui}`
  const labelW = ctx.measureText(plan.label).width
  const primaryOnly = plan.secondaryVisible.length === 0 && plan.overflowCount === 0
  ctx.fillText(`·  ${plan.totalCount} 种${primaryOnly ? '' : `（核心 ${plan.primary.length}）`}`, x + 13 + labelW, headMid + 0.5)

  ctx.textAlign = 'right'
  ctx.fillStyle = accentText
  ctx.font = `600 11.5px ${fonts.display}`
  ctx.fillText(`总计 ${formatFlowRate(plan.totalRate, true)}`, x + width, headMid + 0.5)

  let cursorY = y + 24

  // 2. 核心边界项（1 列满宽或 2 列精读格，带游戏物品图标 + 名称 + Oxanium 速率 + 混合对数 2px 微条）
  const gap = 6
  const cellW = plan.primaryCols === 1 ? width : (width - gap) / 2
  const rowH = plan.primaryRowH
  const iconSize = rowH >= 32 ? 20 : 17

  for (const [index, row] of plan.primary.entries()) {
    const colIdx = index % plan.primaryCols
    const rowIdx = Math.floor(index / plan.primaryCols)
    const cx = x + colIdx * (cellW + gap)
    const cy = cursorY + rowIdx * (rowH + 4)
    const midY = cy + (rowH - 2) / 2
    const isPrimary = row.tier === 'primary'

    // 平整工程浅底槽（主产物加强边界线）
    ctx.fillStyle = isPrimary ? softFill : palette.panelRecessed
    ctx.fillRect(cx, cy, cellW, rowH)
    ctx.strokeStyle = isPrimary ? highlightBorder : palette.panelDividerSubtle
    ctx.lineWidth = 1
    ctx.strokeRect(cx + 0.5, cy + 0.5, cellW - 1, rowH - 1)

    // 真实游戏物品图标
    drawItemIcon(ctx, itemIcons, row.itemId, cx + 6, midY - iconSize / 2, iconSize, accent)

    // 右侧精确速率（大数值自动 k/M 紧凑）
    const rateStr = formatFlowRate(row.ratePerMinute, false)
    ctx.textBaseline = 'middle'
    ctx.textAlign = 'right'
    ctx.fillStyle = isPrimary ? accentText : palette.textPrimary
    ctx.font = `600 ${rowH >= 32 ? '13px' : '12px'} ${fonts.display}`
    const rateW = ctx.measureText(rateStr).width
    ctx.fillText(rateStr, cx + cellW - 7, midY + 0.5)

    // 物品名称与主产物小标（徽标紧随名称之后，保持右侧数值区独立对齐）
    const nameX = cx + 6 + iconSize + 6
    const tagText = '主产物'
    ctx.font = `600 9px ${fonts.ui}`
    const tagW = isPrimary ? ctx.measureText(tagText).width + 8 : 0
    const availNameW = cellW - (nameX - cx) - rateW - (isPrimary ? tagW + 14 : 12)
    ctx.textAlign = 'left'
    ctx.fillStyle = palette.textPrimary
    ctx.font = `${isPrimary ? 600 : 500} ${rowH >= 32 ? '12px' : '11.5px'} ${fonts.ui}`
    const drawnName = truncateText(ctx, row.name, availNameW)
    ctx.fillText(drawnName, nameX, midY + 0.5)

    if (isPrimary) {
      const drawnNameW = ctx.measureText(drawnName).width
      const bx = nameX + drawnNameW + 6
      if (bx + tagW <= cx + cellW - 7 - rateW - 6) {
        ctx.fillStyle = softFill
        ctx.fillRect(bx, midY - 7, tagW, 14)
        ctx.strokeStyle = highlightBorder
        ctx.lineWidth = 0.8
        ctx.strokeRect(bx + 0.5, midY - 6.5, tagW - 1, 13)
        ctx.textAlign = 'center'
        ctx.fillStyle = accentText
        ctx.font = `600 9px ${fonts.ui}`
        ctx.fillText(tagText, bx + tagW / 2, midY + 0.5)
      }
    }

    // 底部 2px 混合对数流量比例条（应对 17,520 vs 486 跨数量级落差）
    const ratio = scaledBarRatio(row.ratePerMinute, plan.maxPrimaryRate)
    ctx.fillStyle = palette.trackBg
    ctx.fillRect(cx + 1, cy + rowH - 2, cellW - 2, 2)
    ctx.fillStyle = accent
    ctx.globalAlpha = isPrimary ? 0.95 : 0.72
    ctx.fillRect(cx + 1, cy + rowH - 2, Math.max(3, (cellW - 2) * ratio), 2)
    ctx.globalAlpha = 1
  }

  cursorY += plan.primaryRows * rowH + Math.max(0, plan.primaryRows - 1) * 4

  // 3. 次级 / 溢出紧凑 4 列矩阵（最多 2 行，超出自动聚合到末格，避免数据过大撑爆高度）
  if (plan.secondaryRows > 0) {
    cursorY += 6
    const restCount = plan.secondaryVisible.length + plan.overflowCount
    const restRate = plan.secondaryVisible.reduce((s, r) => s + r.ratePerMinute, 0) + plan.overflowRate
    const isResidualOnly = plan.secondaryVisible.every(r => r.tier === 'residual')
    const subTitle = isResidualOnly
      ? (isInput ? `中间品差额 · ${restCount} 项` : `余量 / 副产物 · ${restCount} 项`)
      : `其余${plan.label} · ${restCount} 项`

    ctx.textBaseline = 'middle'
    ctx.textAlign = 'left'
    ctx.fillStyle = palette.textMuted
    ctx.font = `400 10px ${fonts.ui}`
    ctx.fillText(subTitle, x, cursorY + 7)
    ctx.textAlign = 'right'
    ctx.font = `500 10px ${fonts.display}`
    ctx.fillText(`小计 ${formatFlowRate(restRate, true)}`, x + width, cursorY + 7)

    cursorY += 18
    const chipGap = 4
    const chipW = (width - chipGap * (SECONDARY_COLS - 1)) / SECONDARY_COLS
    const chipH = 23
    const chipIcon = 14

    for (const [idx, row] of plan.secondaryVisible.entries()) {
      const colIdx = idx % SECONDARY_COLS
      const rowIdx = Math.floor(idx / SECONDARY_COLS)
      const cx = x + colIdx * (chipW + chipGap)
      const cy = cursorY + rowIdx * (chipH + chipGap)
      const midY = cy + chipH / 2

      ctx.fillStyle = palette.panelRecessed
      ctx.fillRect(cx, cy, chipW, chipH)
      ctx.strokeStyle = palette.panelDividerSubtle
      ctx.lineWidth = 0.8
      ctx.strokeRect(cx + 0.5, cy + 0.5, chipW - 1, chipH - 1)

      drawItemIcon(ctx, itemIcons, row.itemId, cx + 4, midY - chipIcon / 2, chipIcon, accent)

      const rateStr = formatFlowRate(row.ratePerMinute, true)
      ctx.textBaseline = 'middle'
      ctx.textAlign = 'right'
      ctx.fillStyle = palette.textPrimary
      ctx.font = `600 10px ${fonts.display}`
      const rw = ctx.measureText(rateStr).width
      ctx.fillText(rateStr, cx + chipW - 4.5, midY + 0.5)

      const nx = cx + 4 + chipIcon + 4
      const nw = chipW - (nx - cx) - rw - 10
      ctx.textAlign = 'left'
      ctx.fillStyle = palette.textSecondary
      ctx.font = `400 10px ${fonts.ui}`
      ctx.fillText(truncateText(ctx, row.name, nw), nx, midY + 0.5)
    }

    // 超出 8 项时的末格聚合块（明确给出被折叠种数与合计流量）
    if (plan.overflowCount > 0) {
      const idx = plan.secondaryVisible.length
      const colIdx = idx % SECONDARY_COLS
      const rowIdx = Math.floor(idx / SECONDARY_COLS)
      const cx = x + colIdx * (chipW + chipGap)
      const cy = cursorY + rowIdx * (chipH + chipGap)
      const midY = cy + chipH / 2

      ctx.fillStyle = softFill
      ctx.fillRect(cx, cy, chipW, chipH)
      ctx.strokeStyle = highlightBorder
      ctx.lineWidth = 0.8
      ctx.setLineDash([3, 2])
      ctx.strokeRect(cx + 0.5, cy + 0.5, chipW - 1, chipH - 1)
      ctx.setLineDash([])

      ctx.textBaseline = 'middle'
      ctx.textAlign = 'left'
      ctx.fillStyle = accentText
      ctx.font = `600 10px ${fonts.display}`
      ctx.fillText(`+${plan.overflowCount} 项`, cx + 6, midY + 0.5)

      ctx.textAlign = 'right'
      ctx.fillStyle = palette.textMuted
      ctx.font = `500 10px ${fonts.display}`
      ctx.fillText(formatFlowRate(plan.overflowRate, true), cx + chipW - 5, midY + 0.5)
    }
  }
}

// =============== 主绘制入口 ===============

export function drawInventoryPanel(
  ctx: CanvasRenderingContext2D,
  inventory: BuildingInventory,
  box: GridRect,
  context: PanelContext,
  palette: FloorplanPalette,
  fonts: ChartFonts,
  atlas?: HTMLImageElement,
  itemIcons?: HTMLImageElement,
) {
  const summary = summarizePanel(inventory, context.areas, context.scene.product?.id)
  const metrics = measureLayout(summary, inventory.rows.length)
  const {designWidth} = summary
  const scale = Math.min(box.width / designWidth, box.height / metrics.naturalHeight)
  const availableDesignH = box.height / scale

  // 若地图高度仅略高于清单自然高度，适度放大建筑行距并将注记贴底，与左侧地图底边自然齐平；
  // 极端细长图幅或空蓝图则保持自然高度，不拉出空洞。
  const spare = availableDesignH - metrics.naturalHeight
  const stretchToAlign = spare > 0 && spare <= 190
  const shellHeight = stretchToAlign ? availableDesignH : metrics.naturalHeight
  const extraPerRow = stretchToAlign && inventory.rows.length > 0
    ? Math.min(7, (spare * 0.65) / inventory.rows.length)
    : 0
  const rowH = metrics.baseRowH + extraPerRow

  const pad = 16
  const innerW = designWidth - pad * 2
  const rightEdge = designWidth - pad

  const iconSize = summary.compactRows ? 18 : 22
  const nameX = pad + iconSize + 8
  const col = summary.hasGeneration
    ? {nameW: 138, countX: 242, areaX: 312, areaBarW: 54, genX: 400, genBarW: 70, demandX: rightEdge, demandBarW: 72}
    : {nameW: 162, countX: 270, areaX: 354, areaBarW: 66, genX: 0, genBarW: 0, demandX: rightEdge, demandBarW: 84}

  ctx.save()
  try {
    ctx.translate(box.x + box.width - designWidth * scale, box.y)
    ctx.scale(scale, scale)

    // 1. 切角面板外壳（右上、左下 10px 斜切）
    chamferedRectPath(ctx, 0.5, 0.5, designWidth - 1, shellHeight - 1, 10)
    ctx.fillStyle = palette.panelBg
    ctx.fill()
    ctx.strokeStyle = palette.panelBorder
    ctx.lineWidth = 1
    ctx.stroke()

    ctx.save()
    chamferedRectPath(ctx, 1, 1, designWidth - 2, shellHeight - 2, 9.5)
    ctx.clip()

    // 2. 面板页眉
    let y = 0
    const cubeLight = palette.dark ? '#66cfff' : '#3a6ea8'
    const cubeLeft = palette.dark ? '#287cb0' : '#244e7d'
    const cubeRight = palette.dark ? '#174c73' : '#163557'
    drawIsoCube(ctx, pad + 6, 21, 6, cubeLight, cubeLeft, cubeRight)

    ctx.textBaseline = 'middle'
    ctx.textAlign = 'left'
    ctx.fillStyle = palette.textPrimary
    ctx.font = `700 15px ${fonts.ui}`
    ctx.fillText('蓝图工程分析', pad + 18, 21.5)

    ctx.textAlign = 'right'
    ctx.fillStyle = palette.textMuted
    ctx.font = `500 11px ${fonts.ui}`
    ctx.fillText(`${context.scope}  ·  ${inventory.rows.length} 类建筑`, rightEdge - 4, 21.5)

    y = metrics.headerH
    ctx.fillStyle = palette.panelDivider
    ctx.fillRect(0, y, designWidth, 1)

    // 3. 上区：产能分析（净输入与净输出）
    const capTop = y
    const hasFlow = Boolean(summary.inputBand || summary.outputBand)
    ctx.textBaseline = 'middle'
    ctx.textAlign = 'left'
    ctx.fillStyle = palette.textPrimary
    ctx.font = `700 12.5px ${fonts.ui}`
    ctx.fillText('产能分析', pad, capTop + 15)

    const capTitleW = ctx.measureText('产能分析').width
    ctx.fillStyle = palette.textMuted
    ctx.font = `400 10px ${fonts.ui}`
    ctx.fillText('理论净流量 · 基础满载', pad + capTitleW + 8, capTop + 15.5)

    ctx.textAlign = 'right'
    ctx.fillStyle = palette.textMuted
    ctx.font = `400 10px ${fonts.ui}`
    ctx.fillText('单位：件/分', rightEdge, capTop + 15.5)

    if (!hasFlow) {
      ctx.textAlign = 'left'
      ctx.fillStyle = palette.textMuted
      ctx.font = `400 11.5px ${fonts.ui}`
      const msg = summary.production.unratedMachines > 0
        ? `仅检测到 ${integers.format(summary.production.unratedMachines)} 台分馏等来料依赖设施，无固定配方速率`
        : '当前选区无已配置配方的生产设施'
      ctx.fillText(msg, pad, capTop + 39, innerW)
    } else {
      let fy = capTop + 32
      if (summary.inputBand) {
        drawFlowBand(ctx, summary.inputBand, pad, fy, innerW, palette, fonts, itemIcons)
        fy += summary.inputBand.height
      }
      if (summary.inputBand && summary.outputBand) {
        ctx.fillStyle = palette.panelDividerSubtle
        ctx.fillRect(pad, fy + 6, innerW, 1)
        fy += 12
      }
      if (summary.outputBand) {
        drawFlowBand(ctx, summary.outputBand, pad, fy, innerW, palette, fonts, itemIcons)
      }
    }

    y += metrics.capSectionH
    ctx.fillStyle = palette.panelDivider
    ctx.fillRect(0, y, designWidth, 1.5)

    // 4. 下区：建筑清单标题与核心资源摘要条
    const bldMid = y + metrics.bldSectionHeadH / 2 + 0.5
    ctx.textBaseline = 'middle'
    ctx.textAlign = 'left'
    ctx.fillStyle = palette.textPrimary
    ctx.font = `700 12.5px ${fonts.ui}`
    ctx.fillText('建筑清单', pad, bldMid)

    // 右侧按语义分色绘制单行资源摘要（占地中性色 / 发电青色 / 耗电琥珀色）
    const bldMetaParts: {text: string; color: string}[] = []
    if (summary.envelopeGrid2 > 0 && inventory.footprintGrid2 > 0) {
      bldMetaParts.push({text: `占地 ${percentText(inventory.footprintGrid2, summary.envelopeGrid2)}`, color: palette.textSecondary})
    }
    if (summary.totalGeneration > 0) bldMetaParts.push({text: `发电 ${watts(summary.totalGeneration)}`, color: palette.accentProductionText})
    if (summary.totalDemand > 0) bldMetaParts.push({text: `耗电 ${watts(summary.totalDemand)}`, color: palette.accentPowerText})
    if (!bldMetaParts.length && summary.totalCount > 0) {
      bldMetaParts.push({text: `${compactCount(summary.totalCount)} 实体`, color: palette.textSecondary})
    }
    ctx.textAlign = 'right'
    ctx.font = `600 11px ${fonts.display}`
    let metaCursor = rightEdge
    for (let i = bldMetaParts.length - 1; i >= 0; i--) {
      const part = bldMetaParts[i]
      ctx.fillStyle = part.color
      ctx.fillText(part.text, metaCursor, bldMid + 0.3)
      metaCursor -= ctx.measureText(part.text).width
      if (i > 0) {
        const sep = '  ·  '
        ctx.fillStyle = palette.textFaint
        ctx.fillText(sep, metaCursor, bldMid + 0.3)
        metaCursor -= ctx.measureText(sep).width
      }
    }

    y += metrics.bldSectionHeadH

    // 5. 明细表头
    ctx.fillStyle = palette.panelHeaderBg
    ctx.fillRect(1, y, designWidth - 2, metrics.tableHeadH)
    ctx.fillStyle = palette.panelDividerSubtle
    ctx.fillRect(1, y, designWidth - 2, 1)

    const thMid = y + metrics.tableHeadH / 2 + 0.5
    ctx.textBaseline = 'middle'
    ctx.fillStyle = palette.textMuted
    ctx.font = `600 10.5px ${fonts.ui}`
    ctx.textAlign = 'left'
    ctx.fillText('建筑类型', pad, thMid)
    ctx.textAlign = 'right'
    ctx.fillText('数量', col.countX, thMid)
    ctx.fillText(summary.hasGeneration ? '占地' : '占地 / 格²', col.areaX, thMid)
    if (summary.hasGeneration) ctx.fillText('额定发电', col.genX, thMid)
    ctx.fillText('额定耗电', col.demandX, thMid)

    y += metrics.tableHeadH
    ctx.fillStyle = palette.panelDivider
    ctx.fillRect(0, y, designWidth, 1)

    // 6. 分组与建筑行
    if (!inventory.rows.length) {
      ctx.textAlign = 'center'
      ctx.textBaseline = 'middle'
      ctx.fillStyle = palette.textMuted
      ctx.font = `400 12px ${fonts.ui}`
      ctx.fillText('当前选区没有可统计的建筑实体', designWidth / 2, y + 21)
      y += 42
    } else {
      for (const group of summary.groups) {
        if (summary.showGroupHeaders) {
          ctx.fillStyle = palette.panelRecessed
          ctx.fillRect(1, y, designWidth - 2, metrics.groupHeadH)
          const gMid = y + metrics.groupHeadH / 2 + 0.5
          ctx.fillStyle = groupAccent(group.key, palette)
          ctx.fillRect(pad, gMid - 2.5, 4, 4)

          ctx.textBaseline = 'middle'
          ctx.textAlign = 'left'
          ctx.fillStyle = palette.textSecondary
          ctx.font = `600 10.5px ${fonts.ui}`
          ctx.fillText(`${group.label} · ${group.rows.length} 类`, pad + 8, gMid)

          const gStats = [`${compactCount(group.count)} 个`]
          if (group.generationWatts > 0) gStats.push(`+${watts(group.generationWatts)}`)
          if (group.demandWatts > 0) gStats.push(watts(group.demandWatts))
          ctx.textAlign = 'right'
          ctx.fillStyle = palette.textMuted
          ctx.font = `500 10.5px ${fonts.display}`
          ctx.fillText(gStats.join(' · '), rightEdge, gMid)

          y += metrics.groupHeadH
          ctx.fillStyle = palette.panelDividerSubtle
          ctx.fillRect(1, y - 0.5, designWidth - 2, 1)
        }

        for (const [rowIdx, row] of group.rows.entries()) {
          const mid = y + rowH / 2
          const textY = summary.compactRows ? mid : mid - 1
          const barY = y + rowH - 4.5

          drawBuildingIconBay(ctx, atlas, row.itemId, pad, mid, iconSize, palette)
          ctx.textBaseline = 'middle'
          ctx.textAlign = 'left'
          ctx.fillStyle = palette.textPrimary
          ctx.font = `${summary.compactRows ? '400 11.5px' : '500 12.5px'} ${fonts.ui}`
          ctx.fillText(truncateText(ctx, row.name, col.nameW), nameX, textY)

          ctx.textAlign = 'right'
          ctx.fillStyle = palette.textPrimary
          ctx.font = `600 ${summary.compactRows ? '11.5px' : '12.5px'} ${fonts.display}`
          ctx.fillText(compactCount(row.count), col.countX, textY + 0.5)

          const areaStr = measured(row.footprintGrid2, row.missingFootprints, v => v >= 1e6 ? formatFlowRate(v, true) : numbers.format(v))
          ctx.fillStyle = areaStr === '未知' ? palette.textFaint : palette.textSecondary
          ctx.font = `500 ${summary.compactRows ? '11px' : '12px'} ${fonts.display}`
          ctx.fillText(areaStr, col.areaX, textY + 0.5)
          if (summary.maxRowFootprint > 0 && row.footprintGrid2 > 0) {
            drawInlineBar(ctx, col.areaX, barY, col.areaBarW, scaledBarRatio(row.footprintGrid2, summary.maxRowFootprint), palette.accentSpace, palette.trackBg)
          }

          if (summary.hasGeneration) {
            const genStr = powerText(row, true)
            const activeGen = row.generationWatts > 0 || row.dischargeWatts > 0
            ctx.fillStyle = activeGen ? palette.accentProductionText : palette.textFaint
            ctx.font = `${activeGen ? 600 : 400} ${summary.compactRows ? '11px' : '12px'} ${fonts.display}`
            ctx.fillText(genStr, col.genX, textY + 0.5, col.genBarW + 14)
            const effGen = row.generationWatts || row.dischargeWatts
            if (summary.maxRowGeneration > 0 && effGen > 0) {
              drawInlineBar(ctx, col.genX, barY, col.genBarW, scaledBarRatio(effGen, summary.maxRowGeneration), palette.accentProduction, palette.trackBg)
            }
          }

          const demandStr = powerText(row, false)
          const activeDemand = row.demandWatts > 0 || row.chargeWatts > 0 || row.selfPoweredWatts > 0
          ctx.fillStyle = activeDemand ? palette.accentPowerText : palette.textFaint
          ctx.font = `${activeDemand ? 600 : 400} ${summary.compactRows ? '11px' : '12px'} ${fonts.display}`
          ctx.fillText(demandStr, col.demandX, textY + 0.5, col.demandBarW + 14)
          const effDemand = row.demandWatts || row.chargeWatts || row.selfPoweredWatts
          if (summary.maxRowDemand > 0 && effDemand > 0) {
            drawInlineBar(ctx, col.demandX, barY, col.demandBarW, scaledBarRatio(effDemand, summary.maxRowDemand), palette.accentPower, palette.trackBg)
          }

          y += rowH
          if (rowIdx < group.rows.length - 1) {
            ctx.fillStyle = palette.panelDividerSubtle
            ctx.fillRect(pad, y - 0.5, innerW, 1)
          }
        }
      }
    }

    // 7. 合计行
    ctx.fillStyle = palette.panelDivider
    ctx.fillRect(0, y, designWidth, 1.5)
    ctx.fillStyle = palette.panelTotalBg
    ctx.fillRect(1, y + 1.5, designWidth - 2, metrics.totalH - 1.5)

    const totMid = y + metrics.totalH / 2 + 0.5
    ctx.textBaseline = 'middle'
    ctx.textAlign = 'left'
    ctx.fillStyle = palette.textPrimary
    ctx.font = `700 13px ${fonts.ui}`
    ctx.fillText('合计', pad, totMid)

    ctx.textAlign = 'right'
    ctx.font = `700 13px ${fonts.display}`
    ctx.fillStyle = palette.textPrimary
    ctx.fillText(compactCount(summary.totalCount), col.countX, totMid + 0.5)
    ctx.fillText(measured(inventory.footprintGrid2, summary.missingFootprints, v => v >= 1e6 ? formatFlowRate(v, true) : numbers.format(v)), col.areaX, totMid + 0.5)
    if (summary.hasGeneration) {
      ctx.fillStyle = summary.totalGeneration > 0 ? palette.accentProductionText : palette.textMuted
      ctx.fillText(measured(summary.totalGeneration, summary.missingPower, watts), col.genX, totMid + 0.5, col.genBarW + 14)
    }
    ctx.fillStyle = summary.totalDemand > 0 ? palette.accentPowerText : palette.textMuted
    ctx.fillText(measured(summary.totalDemand, summary.missingPower, watts), col.demandX, totMid + 0.5, col.demandBarW + 14)

    y += metrics.totalH
    ctx.fillStyle = palette.panelDivider
    ctx.fillRect(0, y, designWidth, 1)

    // 8. 工程注记与版本脚标
    const notesTop = Math.max(y + 10, shellHeight - metrics.notesH + 8)
    if (notesTop > y + 18) {
      ctx.fillStyle = palette.panelDividerSubtle
      ctx.fillRect(pad, notesTop - 6, innerW, 1)
    }
    ctx.textAlign = 'left'
    ctx.textBaseline = 'middle'
    ctx.fillStyle = palette.textMuted
    ctx.font = `400 10px ${fonts.ui}`
    let ny = notesTop + 4
    for (const note of summary.notes) {
      ctx.fillText(note, pad, ny, innerW)
      ny += 15
    }

    const scaleTag = context.areas.some(a => a.footprintScale === 'latitude') ? '纬度换算' : '标称格距'
    const specLeft = context.scene.gameVersion ? `DSP v${context.scene.gameVersion}` : 'DSP Blueprint'
    const specY = shellHeight - 13
    ctx.fillStyle = palette.textMuted
    ctx.font = `500 9.5px ${fonts.mono}`
    ctx.textAlign = 'left'
    ctx.fillText(specLeft, pad + 6, specY)
    ctx.textAlign = 'right'
    ctx.font = `400 9.5px ${fonts.ui}`
    ctx.fillText(`足迹口径：${scaleTag}`, rightEdge, specY)

    ctx.restore()

    // 9. 外层左上与右下括角刻线
    drawCornerBrackets(ctx, 0.75, 0.75, designWidth - 1.5, shellHeight - 1.5, 11, palette.panelBracket, 1.6)
  } finally {
    ctx.restore()
  }
}

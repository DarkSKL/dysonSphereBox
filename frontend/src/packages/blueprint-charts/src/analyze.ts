import type {BlueprintArea, BlueprintBuilding, BlueprintData} from '../../dsp-blueprint-editor/dsp-blueprint-editor.esm'
import {buildingKind, resolveModelKey} from '../../algorithm-viz/src/catalog'
import vanilla from './data/vanilla.json'
import {OccupancyGrid} from './occupancy'
import {eastGridScale, projectFootprint} from './footprints'
import {measureAreaInventory} from './inventory'
import {measureAreaProduction} from './production'
import {includeSpriteBounds} from './sprites'
import type {AnalysisOptions, ChartBuilding, ChartSegment, FloorplanArea, FloorplanScene} from './types'

const names: Readonly<Record<number, string>> = vanilla.items
const speeds: Readonly<Record<number, number>> = vanilla.speeds
const recipes: Readonly<Record<number, {factories: number[]; outputs: Record<number, number>; ticks: number}>> = vanilla.recipes
const isBelt = (id: number) => id >= 2001 && id <= 2003
const isSorter = (id: number) => id >= 2011 && id <= 2014
const isTower = (id: number) => id === 2103 || id === 2104

// 只从使用该配方的实际设备识别产物。研究态实验室可能保留上次选择的配方。
function activeRecipe(building: BlueprintBuilding) {
  const recipe = recipes[building.recipeId]
  return recipe?.factories.includes(building.itemId) && building.parameters?.researchMode !== 2 ? recipe : undefined
}

function selectProduct(doc: BlueprintData, requested: number | null | undefined): FloorplanScene['product'] {
  const rates = new Map<number, number | null>()
  for (const building of doc.buildings) {
    const recipe = activeRecipe(building)
    if (!recipe) continue
    for (const [key, count] of Object.entries(recipe.outputs)) {
      const id = Number(key), previous = rates.get(id)
      const rate = recipe.ticks > 0 && speeds[building.itemId] > 0
        ? 3600 * speeds[building.itemId] * count / recipe.ticks : null
      rates.set(id, previous === null || rate === null ? null : (previous ?? 0) + rate)
    }
  }
  const id = requested === undefined
    ? doc.header.icons.find(item => rates.has(item)) ?? (rates.size === 1 ? rates.keys().next().value : undefined)
    : requested
  if (id == null) return null
  if (!Number.isSafeInteger(id) || id < 1) throw new Error('物品编号必须是正整数')
  return {id, name: names[id] ?? `物品 ${id}`, baseProductionPerMinute: rates.get(id) ?? null}
}

// 沿目标物品的带标记和出料臂追踪有向带链。遇到明确的其他物料标记、非带设施或已访问的节点即停止。
function traceProduct(buildings: readonly BlueprintBuilding[], byId: Map<number, BlueprintBuilding>, item?: number) {
  const machines = new Set<number>(), belts = new Set<number>(), sorters = new Set<number>()
  if (item === undefined) return {machines, belts, sorters}
  const roots: number[] = []
  for (const b of buildings) {
    if (activeRecipe(b)?.outputs[item]) machines.add(b.index)
    if (isBelt(b.itemId) && b.parameters?.iconId === item) roots.push(b.index)
  }
  for (const b of buildings) {
    if (!isSorter(b.itemId) || !machines.has(b.inputObjIdx) || (b.filterId && b.filterId !== item)) continue
    const from = byId.get(b.inputObjIdx)!, to = byId.get(b.outputObjIdx)
    if (!to || !isBelt(to.itemId)) continue
    if (Object.keys(recipes[from.recipeId].outputs).length > 1 && b.filterId !== item && to.parameters?.iconId !== item) continue
    sorters.add(b.index)
    roots.push(to.index)
  }
  for (const root of roots) {
    let at = byId.get(root)
    while (at && isBelt(at.itemId) && !belts.has(at.index)) {
      if (at.parameters?.iconId && at.parameters.iconId !== item) break
      belts.add(at.index)
      at = byId.get(at.outputObjIdx)
    }
  }
  return {machines, belts, sorters}
}

function latitudeAtOrigin(doc: BlueprintData, area: BlueprintArea, options: AnalysisOptions): number | undefined {
  const provided = options.areaLatitudes?.[area.index]
  if (provided !== undefined) {
    if (!Number.isFinite(provided) || Math.abs(provided) > 90) throw new Error('Area 纬度须在 -90 到 90 度之间')
    return provided
  }
  if (doc.areas.length !== 1 || doc.cursorTargetArea !== area.index) return
  const hint = /蓝图光标建议位置：(赤道（0°）|([南北])纬(\d+(?:\.\d+)?)°)，请以默认方向整张粘贴/.exec(doc.header.desc)
  if (hint) {
    const degrees = hint[2] ? Number(hint[3]) * (hint[2] === '南' ? -1 : 1) : 0
    const origin = degrees - doc.cursorOffset.y * .36
    if (Math.abs(origin) <= 90) return origin
  }
}

/** 从已解码文档构造纯数据场景，供 Canvas、统计图或调用方自定义渲染器复用。 */
export function analyzeFloorplanDocument(doc: BlueprintData, options: AnalysisOptions = {}): FloorplanScene {
  options.signal?.throwIfAborted()
  const occupancy = options.occupancy ?? 'production'
  const product = selectProduct(doc, options.itemId)
  const byId = new Map<number, BlueprintBuilding>(), incoming = new Set<number>()
  const groups = new Map<number, BlueprintBuilding[]>()
  for (const area of doc.areas) {
    if (groups.has(area.index) || ![area.size.x, area.size.y].every(n => Number.isSafeInteger(n) && n >= 0)) {
      throw new Error('蓝图 Area 尺寸或编号无效')
    }
    groups.set(area.index, [])
  }
  const itemCounts: Record<number, number> = {}, recipeCounts: Record<number, number> = {}
  const stats = {entities: doc.buildings.length, machines: 0, stations: 0, belts: 0, sorters: 0, crossAreaBelts: 0, itemCounts, recipeCounts}
  for (const b of doc.buildings) {
    const group = groups.get(b.areaIndex)
    if (!group || byId.has(b.index) || !b.localOffset.every(p => [p.x, p.y, p.z].every(Number.isFinite)) || !Number.isFinite(b.yaw[0])) {
      throw new Error(`建筑 ${b.index} 的编号、坐标或 Area 无效`)
    }
    group.push(b); byId.set(b.index, b)
    if (isBelt(b.itemId) && b.outputObjIdx >= 0) incoming.add(b.outputObjIdx)
    itemCounts[b.itemId] = (itemCounts[b.itemId] ?? 0) + 1
    if (activeRecipe(b)) recipeCounts[b.recipeId] = (recipeCounts[b.recipeId] ?? 0) + 1
  }
  const selected = traceProduct(doc.buildings, byId, product?.id)
  const unknown = new Set<number>()
  type Transfer = FloorplanArea['transfers'][number]
  const transfers = new Map(doc.areas.map(a => [a.index, [] as Transfer[]]))
  const areas = doc.areas.map((area): FloorplanArea => {
    const {x: width, y: height} = area.size
    const grid = new OccupancyGrid(width, height), latitude = latitudeAtOrigin(doc, area, options)
    const buildings: ChartBuilding[] = [], belts: ChartSegment[] = [], sorters: ChartSegment[] = []
    const isolatedBelts: FloorplanArea['isolatedBelts'][number][] = []
    let left = 0, bottom = 0, right = width, top = height
    const include = (x: number, y: number) => {
      left = Math.min(left, x); bottom = Math.min(bottom, y); right = Math.max(right, x); top = Math.max(top, y)
    }
    const records = groups.get(area.index)!
    for (const b of records) {
      const [p, end] = b.localOffset
      include(p.x, p.y)
      if (isBelt(b.itemId)) {
        stats.belts++
        const next = byId.get(b.outputObjIdx), highlighted = selected.belts.has(b.index)
        if (next && isBelt(next.itemId)) {
          if (next.areaIndex === area.index) {
            belts.push({entityIndex: b.index, itemId: b.itemId, inputIndex: b.inputObjIdx, outputIndex: b.outputObjIdx,
              from: p, to: next.localOffset[0], yaw: b.yaw, highlighted})
          } else {
            stats.crossAreaBelts++
            transfers.get(area.index)!.push({position: p, otherArea: next.areaIndex, highlighted})
            transfers.get(next.areaIndex)!.push({position: next.localOffset[0], otherArea: area.index, highlighted})
          }
        } else if (!incoming.has(b.index)) isolatedBelts.push({entityIndex: b.index, position: p, itemId: b.itemId, yaw: b.yaw[0], highlighted})
      } else if (isSorter(b.itemId)) {
        stats.sorters++
        include(end.x, end.y)
        // v2 的附加位姿依次为 pitch、终点 XYZ、yaw2、tilt2、pitch2；旧解析器的 yaw[1] 在此布局取到了 pitch2。
        const endYaw = b.v2ExtraPose?.[4] ?? b.yaw[1]
        sorters.push({entityIndex: b.index, itemId: b.itemId, inputIndex: b.inputObjIdx, outputIndex: b.outputObjIdx,
          from: p, to: end, yaw: [b.yaw[0], endYaw], highlighted: selected.sorters.has(b.index)})
      } else {
        const manufacturing = !!speeds[b.itemId], tower = isTower(b.itemId)
        const eastScale = eastGridScale(p.y, area.areaSegments, latitude)
        const polygons = projectFootprint(b, eastScale)
        if (!polygons.length) unknown.add(b.modelIndex)
        for (const polygon of polygons) {
          for (let i = 0; i < polygon.length; i += 2) include(polygon[i], polygon[i + 1])
        }
        if (manufacturing) stats.machines++
        const modelKey = resolveModelKey(b.itemId, b.modelIndex)
        includeSpriteBounds(modelKey, p.x, p.y, b.yaw[0], eastScale, include)
        buildings.push({index: b.index, itemId: b.itemId, name: names[b.itemId] ?? `物品 ${b.itemId}`, modelIndex: b.modelIndex, recipeId: b.recipeId,
          position: p, yaw: b.yaw[0], eastScale, kind: buildingKind(b.itemId), manufacturing, polygons,
          modelKey, highlighted: selected.machines.has(b.index),
          stationNumber: tower ? ++stats.stations : undefined})
      }
    }
    buildings.sort((a, b) => a.position.z - b.position.z || a.index - b.index)
    const inventory = measureAreaInventory(area, records, buildings, byId, latitude, occupancy, grid)
    const production = measureAreaProduction(records)
    return {index: area.index, width, height, bounds: {x: left, y: bottom, width: right-left, height: top-bottom},
      buildings, belts, sorters, transfers: transfers.get(area.index)!, isolatedBelts, emptyRects: grid.emptyRects(),
      occupancyCellSize: grid.step, occupiedGridArea: grid.occupiedArea, footprintScale: latitude === undefined ? 'nominal' : 'latitude', inventory, production}
  })
  return {title: doc.header.shortDesc || '工厂蓝图', gameVersion: doc.header.gameVersion, checksum: '',
    primaryAreaIndex: doc.primaryAreaIdx, occupancy, stats, areas, product, unknownModels: [...unknown].sort((a,b) => a-b)}
}

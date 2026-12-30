import {info, itemDetails, itemOrder, materials, modelIds} from './catalog'

// =============== 建造物品清单 ===============
// 实录 00:58、01:48、02:15 的物品位置。每行 12 格，0 保留原空格及移除运输、作战编队后的空位。
// 重复的格子各为一组，数量来自图鉴。标记只用于备料试算，蓝图本身没有背包或存档库存。
const stockSlots = [
  [1501, 1803, 1803, 0, 1804, 1130, 1130, 1210, 0, 0, 0, 0],
  [0, 1503, 1131, 1131, 1603, 1603, 1606, 1606, 1608, 1608, 1611, 1611],
  [1613, 1613, 0, 0, 0, 0, 0, 2001, 2002, 2003, 2003, 2003],
  [2011, 2012, 2013, 2013, 2013, 2014, 2020, 2040, 2030, 2313, 2107, 2101],
  [2102, 2106, 2303, 2304, 2305, 2318, 2201, 2202, 2212, 2401, 2203, 2204],
  [2211, 2213, 2301, 2316, 2306, 2302, 2315, 2319, 2307, 2308, 2309, 2317],
  [2314, 2205, 2206, 2207, 2311, 2208, 2312, 2209, 2310, 2210, 2103, 2104],
  [2105, 2901, 2902, 3001, 3002, 3003, 3004, 3005, 3006, 3007, 3008, 3009],
  [3010],
].flat()
const groups = new Map<number, number>()
for (const id of stockSlots) if (id) groups.set(id, (groups.get(id) ?? 0) + 1)
export const inventoryOrder = [...groups.keys()]
export const stackCapacity = (id: number) => info(id).properties['堆叠上限'] || 0

/** 使用工程中已提交的建筑数量。预览、取消和反复打开窗口都不会扣减，撤销直接恢复。 */
export function stockLeft(id: number, used: number, index = 0) {
  return Math.max(0, ((groups.get(id) ?? 0) - index) * stackCapacity(id) - used)
}
export function stackCounts(ids: readonly number[], used: ReadonlyMap<number, number>) {
  const seen = new Map<number, number>()
  return ids.map((id) => {
    if (!id || !groups.has(id)) return undefined
    const index = seen.get(id) ?? 0
    seen.set(id, index + 1)
    return Math.min(stackCapacity(id), stockLeft(id, used.get(id) ?? 0, index))
  })
}
export const inventorySize = 12 * 12
export function inventoryCatalog() {
  const ids = materials()
    .map((i) => i.id)
    .sort((a, b) => (itemOrder.get(a) ?? 0) - (itemOrder.get(b) ?? 0))
  const order = new Map(ids.map((id, i) => [id, i]))
  const construction = [
    ...new Set<number>([
      ...inventoryOrder.filter((id) => order.has(id)),
      ...ids.filter((id) => modelIds[id] || itemDetails.get(id)?.group === '组件'),
    ]),
  ]
  return {ids, order, construction, slots: stockSlots.map((id) => (order.has(id) ? id : 0))}
}

/** 当前图纸的产物、原料和站内货物放到首页的空位，不挤走工具。仅看已用时仍沿用同一顺序。 */
export function inventoryPages(
  catalog: ReturnType<typeof inventoryCatalog>,
  used: ReadonlySet<number>,
  only: boolean,
  stock = false,
) {
  // 试算固定首页，图鉴中的其他材料留在后续页。「仅看已用」始终基于工程去重。
  if (stock && !only) {
    const result = [catalog.slots]
    const others = catalog.ids.filter((id) => !groups.has(id))
    for (let i = 0; i < others.length; i += inventorySize) result.push(others.slice(i, i + inventorySize))
    return result
  }
  const first = new Set(catalog.construction.filter((id) => !only || used.has(id)))
  const other: number[] = []
  for (const id of catalog.ids) {
    if (first.has(id)) continue
    if (used.has(id)) first.add(id)
    else if (!only) other.push(id)
  }
  const cells = Array.from(first)
  const result = [cells.slice(0, inventorySize)]
  const rest = cells.slice(inventorySize).concat(other)
  for (let i = 0; i < rest.length; i += inventorySize) result.push(rest.slice(i, i + inventorySize))
  return result
}

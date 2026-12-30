import {models, placement, vanilla} from './facts'
import type {EncyclopediaEntry} from '../../types/encyclopedia'
import {resolveModelKey} from '../algorithm-viz/src/catalog'
import type {AssetInfo, Entity, Family, Part, Recipe, Site} from './types'

// =============== 建造原型与快捷栏 ===============
// 物品、模型与放置盒直接取生成器事实。快捷栏按实录保留原数字位置，图鉴名称和图标由页面初始化时注入。
export const modelIds: Readonly<Record<number, number>> = models
export const collisionVersion = placement.source.gameVersion
export interface Collider {
  pos: number[]
  ext: number[]
  q: number[]
}
export interface Pose {
  position: number[]
  rotation: number[]
}
interface Shape {
  buildColliders: Collider[]
  prefabGeometry: {
    portPoses: Pose[]
    slotPoses: Pose[]
    addonAreaColPoses?: Pose[]
    addonAreaPoses?: {position: number[]}[]
    addonAreaSize?: number[][]
  }
}
const shapes: Readonly<Record<number, Shape>> = placement.models
export const geometry = (o: Entity): Shape | undefined => shapes[o.model]
export const modelKey = (o: Entity): string => {
  if (o.item === 2209)
    return o.params[0] === 1 ? 'energy-exchanger' : o.params[0] === -1 ? 'energy-exchanger-2' : 'energy-exchanger-1'
  return resolveModelKey(o.item, o.model) || ''
}
export const isPowerNode = (item: number): boolean => (item >= 2201 && item <= 2213) || item === 3007
export const isBelt = (o?: Entity): boolean => !!o && o.item >= 2001 && o.item <= 2003
export const isArm = (o?: Entity): boolean => !!o && o.item >= 2011 && o.item <= 2014
export const isStation = (o?: Entity): boolean => o?.item === 2103 || o?.item === 2104
export const isStore = (o?: Entity): boolean => o?.item === 2101 || o?.item === 2102
export const isLab = (o?: Entity): boolean => o?.item === 2901 || o?.item === 2902
// 科技模式下原生记录可保留上次生产的矩阵配方，回切后才重新计入产线。
export const researching = (o: Entity): boolean => isLab(o) && o.params[0] === 2
export const family = (o: Entity): Family => (isBelt(o) ? 'belt' : isArm(o) ? 'arm' : 'building')
export const groups = [
  {key: '1', title: '电力', items: [2201, 2202, 2212, 2203, 2204, 2205, 2206, 2211, 2213]},
  {key: '2', title: '采集', items: [2301, 2306, 2307, 2308, 2316]},
  {key: '3', title: '物流', items: [2001, 2002, 2003, 2011, 2012, 2013, 2014, 2020, 2030, 2313]},
  {key: '4', title: '仓储', items: [2101, 2102, 2106]},
  {key: '5', title: '生产', items: [2302, 2315, 2303, 2304, 2305, 2901, 2902, 2309, 2317, 2314]},
  {key: '6', title: '运输', items: [2107, 2040, 2103, 2104, 2105, 2209]},
  {key: '7', title: '防御', items: [3001, 3003, 3005, 3002, 3004, 3010, 3006, 3007, 3008, 3009]},
  {key: '8', title: '戴森球', items: [2310, 2311, 2208, 2312, 2210, 2902, 2319, 2318]},
  {key: '9', title: '地表与标记', items: [2401, 2207]},
]
const levels = [
  [2001, 2002, 2003],
  [2011, 2012, 2013, 2014],
  [2302, 2315, 2319],
  [2303, 2304, 2305, 2318],
  [2309, 2317],
  [2901, 2902],
]
export function grade(item: number, step: number): number | undefined {
  const group = levels.find((list) => list.includes(item))
  return group?.[group.indexOf(item) + step]
}
export const beltRate = (item: number): number => [6, 12, 30][item - 2001] || 0
export const stationCount = (item: number): number => (item === 2104 ? 5 : 4)
export const stationCapacity = (item: number): number => (item === 2104 ? 10000 : 5000)
export const stackPitch = (item: number): number =>
  (({2101: 1.875, 2102: 3, 2106: 3, 2901: 3, 2902: 3, 2020: 2}) as Record<number, number>)[item] || 0
// 蓝图工具按垂直建造 6 级校验。3701–3706 每级仓储 +1、研究站 +2。
// 层数含底座，不能把传送带的高程上限当成设备层数。https://wiki.biligame.com/dsp/垂直建造
export const stackLimit = (n: Entity): number => (isLab(n) ? 15 : isStore(n) || n.item === 2106 ? 8 : 0)
export const levelLimit = 40
export const heightLimit = (n: Entity): number => (isLab(n) ? (stackLimit(n) - 1) * stackPitch(n.item) : levelLimit)

// =============== 物品、配方和工作功率 ===============
// 量化数据给出每次制作的 tick 数。筛掉原矿等无对应建造原型的虚拟配方，不把秒数或连续采集当制作数量。
const profiles = new Map<number, AssetInfo>()
const emptyInfo = (id: number): AssetInfo => ({
  id,
  name: '物品 #' + id,
  speed: 1,
  work: 0,
  idle: 0,
  radius: 0,
  reach: 0,
  properties: {},
})
for (const item of vanilla.items) {
  profiles.set(item.ID, {
    ...emptyInfo(item.ID),
    name: item.Name,
    speed: item.Speed ?? 1,
    work: (item.WorkEnergyPerTick ?? 0) * 60,
  })
}
// 物品卡与搜索沿用图鉴，额外索引只持有只读分片的引用。
export const itemDetails = new Map<number, EncyclopediaEntry>()
export const recipeDetails = new Map<number, EncyclopediaEntry>()
export const itemOrder = new Map<number, number>()
export const recipeOrder = new Map<number, number>()
export function setCatalog(entries: readonly EncyclopediaEntry[], formulas: readonly EncyclopediaEntry[] = []): void {
  for (const r of formulas)
    if (r.gameId) {
      recipeOrder.set(r.gameId, r.order)
      recipeDetails.set(r.gameId, r)
    }
  for (const e of entries) {
    if (!e.gameId) continue
    itemOrder.set(e.gameId, e.order)
    itemDetails.set(e.gameId, e)
    const a = profiles.get(e.gameId) ?? emptyInfo(e.gameId)
    const p: Record<string, number> = {}
    for (const field of e.properties) if (typeof field.value === 'number') p[field.label] = field.value
    profiles.set(e.gameId, {
      ...a,
      name: e.name.zh,
      icon: e.icon,
      properties: p,
      speed: p['生产速度'] ?? a.speed,
      work: p['工作功率'] ?? p['基础工作功率'] ?? a.work,
      idle: p['待机功率'] ?? 0,
      radius: e.gameId === 2201 ? 10.5 : p['供电半径'] || 0,
      reach: e.gameId === 2201 ? 22.5 : p['连接长度'] || 0,
    })
  }
}
export const knownItem = (id: number): boolean => profiles.has(id) && id > 0
export const info = (id: number): AssetInfo => profiles.get(id) ?? emptyInfo(id)
export const label = (o: Entity): string => info(o.item).name
export const materials = (): AssetInfo[] => [...profiles.values()].filter((o) => o.id > 0 && o.icon)
const parts = (ids: number[], counts: number[]): Part[] => ids.map((id, i) => ({id, n: counts[i]}))
export const recipes = new Map<number, Recipe>()
/** 实录 01:47.3。高效工艺、精炼路线等使用独立配方图标和说明，产物格仍用物品本身。 */
export function distinctFormula(id: number) {
  const output = recipes.get(id)?.outputs[0]
  const formula = recipeDetails.get(id)
  if (!output || !formula?.icon) return
  const item = info(output.id).icon
  if (formula.icon.x !== item?.x || formula.icon.y !== item?.y) return formula
}
export const byMachine = new Map<number, Recipe[]>()
for (const r of vanilla.recipes) {
  const machines = r.Factories.filter((id) => modelIds[id] > 0)
  if (!machines.length || !r.Results.length || r.TimeSpend <= 0) continue
  const recipe: Recipe = {
    id: r.ID,
    // 量化表内的虚拟产线带有来源前缀。界面共用可读的物品或工作模式名，索引与计算沿用原 ID。
    name:
      r.ID === 21208
        ? '临界光子（带透镜）'
        : r.ID === 12208
          ? '能量枢纽充电'
          : r.Name.replace(/^\[(无中生有|充电)\]/, ''),
    seconds: r.TimeSpend / 60,
    machines,
    inputs: parts(r.Items, r.ItemCounts),
    outputs: parts(r.Results, r.ResultCounts),
    spray: r.Proliferator,
  }
  recipes.set(r.ID, recipe)
  for (const id of machines) {
    const list = byMachine.get(id) ?? []
    list.push(recipe)
    byMachine.set(id, list)
  }
}

/** 从备选制造配方里取图鉴有序的首项，忽略逆向回收和草稿专用的采集项。 */
export function productionRecipe(item: number): Recipe | undefined {
  let best: Recipe | undefined
  for (const r of recipes.values()) {
    if (r.outputs[0]?.id !== item || !recipeOrder.has(r.id) || !r.inputs.length) continue
    if (!best || recipeOrder.get(r.id)! < recipeOrder.get(best.id)!) best = r
  }
  return best
}
export function matchesItem(item: number, q: string, recipe?: number): boolean {
  const entry = itemDetails.get(item)
  const formula = recipe && recipeDetails.get(recipe)
  const words = [String(item), info(item).name, entry?.name.en, ...(entry?.aliases ?? [])]
  if (recipe) words.push(String(recipe), recipes.get(recipe)?.name, formula ? formula.name.en : '')
  return words.some((word) => word?.toLowerCase().includes(q))
}

// 能量枢纽仅将工作方向写入原生参数。放电为充电的逆过程，图纸产能台账使用独立计算项。
export const dischargeId = 32208
const charge = recipes.get(12208)!
const discharge: Recipe = {
  ...charge,
  id: dischargeId,
  name: '能量枢纽放电',
  outputs: charge.inputs,
  inputs: charge.outputs,
}
recipes.set(dischargeId, discharge)
byMachine.set(2209, [charge, discharge])
// 独立放置的蓄电器不消耗“空蓄电器”物料，不列作持续生产设备。
byMachine.delete(2207)

// =============== 新对象参数 ===============
// 物流运输站与生成器使用同一 2048 字布局。未显式编辑的导入参数不得因打开设置面板而被覆盖。
export function stationDefaults(item: number): number[] {
  const data = new Array<number>(2048).fill(0)
  for (let i = 0; i < 12; i++) data[192 + i * 4] = 1
  data[320] = item === 2104 ? 1000000 : 200000
  data[321] = -100000000
  data[322] = 240000000
  data[323] = 1
  data[324] = 480000
  data[325] = 1
  data[326] = 10
  data[327] = 100
  return data
}
export function make(item: number, p: Site, id = -1, yaw = 0, variant = 0): Entity {
  const o: Entity = {
    id,
    item,
    model: modelIds[item] + (item === 2020 ? variant : 0),
    x: p.x,
    y: p.y,
    h: p.h,
    yaw,
    tilt: 0,
    recipe: 0,
    filter: 0,
    params: [],
  }
  if (isStation(o)) o.params = stationDefaults(item)
  if (item === 2020) o.params = [0, 0, 0, 0, 0, 0]
  if (item === 2316) o.params = param({...o, params: new Array<number>(2048).fill(0)}, {329: 10000})
  if (isStore(o) || item === 3009)
    o.params = param({...o, params: new Array<number>(110).fill(0)}, {0: item === 2101 ? 30 : 60})
  if (item === 2106) o.params = [1, 1]
  if (item === 2311) o.params = [1, 0]
  if (item === 2209 || item === 2208 || item === 2210) o.params = [0]
  if (isLab(o)) o.params = [1, 0]
  if (item === 2107) o.params = param({...o, params: new Array<number>(128).fill(0)}, {0: 2, 1: 1, 2: 30000})
  if (item === 2030) o.params = param({...o, params: new Array<number>(128).fill(0)}, {3: 3600})
  if (isArm(o)) o.params = [1]
  return o
}
export function param(o: Entity, changes: Record<number, number>): number[] {
  const result = Array.from(o.params)
  for (const [key, value] of Object.entries(changes)) {
    while (result.length <= +key) result.push(0)
    result[+key] = Math.round(value)
  }
  return result
}

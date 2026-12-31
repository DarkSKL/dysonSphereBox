// 从项目原版数据提取绘图用的物品名、基础配方和水平建造盒轮廓。运行时只需产出的 JSON。
import {readFile, writeFile} from 'node:fs/promises'

const read = async path => JSON.parse((await readFile(new URL(path, import.meta.url), 'utf8')).replace(/^\uFEFF/, ''))
const vanilla = await read('../../../../../helper/quant/data/Vanilla.json')
const catalog = await read('../../../../../helper/blueprint/build/placement/game-colliders-25955035.json')
const facts = await read('../../../../../helper/factory/statistics/facts/game-25955035.json')
const encItems = await read('../../../data/encyclopedia/item.json')
const encBuildings = await read('../../../data/encyclopedia/building.json')
if (facts.source.gameVersion !== vanilla.gameVersion || catalog.source.gameVersion !== vanilla.gameVersion) {
  throw new Error('量化配方、建造盒和电力原型的游戏版本不一致')
}

function cross(a, b) {
  return [a[1]*b[2]-a[2]*b[1], a[2]*b[0]-a[0]*b[2], a[0]*b[1]-a[1]*b[0]]
}

function hull(points) {
  const side = (o, a, b) => (a[0]-o[0])*(b[1]-o[1]) - (a[1]-o[1])*(b[0]-o[0])
  function half(sorted) {
    const chain = []
    for (const p of sorted) {
      while (chain.length > 1 && side(chain.at(-2), chain.at(-1), p) <= 1e-8) chain.pop()
      chain.push(p)
    }
    return chain.slice(0, -1)
  }
  points.sort((a,b) => a[0]-b[0] || a[1]-b[1])
  return [...half(points), ...half(points.reverse())]
}

function outline({pos, ext, q}) {
  const vertices = []
  for (const x of [-ext[0], ext[0]]) for (const y of [-ext[1], ext[1]]) for (const z of [-ext[2], ext[2]]) {
    const first = cross(q, [x,y,z]), second = cross(q, first)
    vertices.push([pos[0]+x+2*(q[3]*first[0]+second[0]), pos[2]+z+2*(q[3]*first[2]+second[2])])
  }
  return hull(vertices).map(p => p.map(v => Number(v.toFixed(7)))).flat()
}

const factories = new Set(vanilla.recipes.flatMap(r => r.Factories))
const items = {}, speeds = {}, recipes = {}, models = {}, power = {}, icons = {}
// 物品和建筑使用同一张游戏原型表。按数字 ID 取坐标，不依赖译名或资源名称。
const iconByGameId = new Map()
for (const {gameId, icon} of [...encItems, ...encBuildings]) {
  if (!Number.isSafeInteger(gameId) || iconByGameId.has(gameId) || !icon) throw new Error(`图鉴物品编号或图标无效：${gameId}`)
  iconByGameId.set(gameId, [icon.x, icon.y])
}
for (const item of vanilla.items) {
  items[item.ID] = item.Name
  if (item.ID >= 2000 && factories.has(item.ID) && item.Speed > 0) speeds[item.ID] = item.Speed
  // 量化数据单独加入的伊卡洛斯和行星基地没有物品原型。
  if (item.ID === 0 || item.ID === 1) continue
  const coord = iconByGameId.get(item.ID)
  if (!coord) throw new Error(`图鉴缺少原版物品图标：${item.ID}`)
  icons[item.ID] = coord
}
for (const r of vanilla.recipes) {
  if (r.Type <= 0) continue
  recipes[r.ID] = {
    factories: r.Factories,
    inputs: Object.fromEntries(r.Items.map((id, i) => [id, r.ItemCounts[i]])),
    outputs: Object.fromEntries(r.Results.map((id, i) => [id, r.ResultCounts[i]])),
    ticks: r.Type === 8 ? 0 : r.TimeSpend,
  }
}
for (const [id, model] of Object.entries(catalog.models)) {
  if (model.mappingVerified && model.buildColliders.length) {
    models[id] = {items: model.items, polygons: model.buildColliders.map(outline)}
  }
}
// 原型能量的单位是焦耳/tick，游戏每秒 60 tick。无电力组件与缺少原型事实分别存零和缺项。
for (const item of facts.items) {
  if (!item.CanBuild || !item.powerKnown) continue
  const p = item.power
  const rating = {generation: (p?.genEnergyPerTick ?? 0) * 60,
    demand: p?.consumer || p?.charger ? p.workEnergyPerTick * 60 : 0}
  if (p?.accumulator || p?.exchanger) {
    rating.charge = (p.exchanger ? p.exchangeEnergyPerTick : p.inputEnergyPerTick) * 60
    rating.discharge = (p.exchanger ? p.exchangeEnergyPerTick : p.outputEnergyPerTick) * 60
  }
  if (item.ID === 2105 && p) rating.selfPowered = p.workEnergyPerTick * 60
  power[item.ID] = rating
}
// 每个物品、配方或模型占一行，原型更新时便于核对差异。
const tables = Object.entries({items, icons, speeds, recipes, models, power}).map(([name, table]) => {
  const rows = Object.entries(table).map(([id, value]) => '    '+JSON.stringify(id)+': '+JSON.stringify(value))
  return '  "'+name+'": {\n'+rows.join(',\n')+'\n  }'
})
await writeFile(new URL('../src/data/vanilla.json', import.meta.url),
  '{\n  "gameVersion": '+JSON.stringify(vanilla.gameVersion)+',\n'+tables.join(',\n')+'\n}\n')

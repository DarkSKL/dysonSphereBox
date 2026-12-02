import assert from 'node:assert/strict'
import {readFile} from 'node:fs/promises'
import {fileURLToPath} from 'node:url'
import {after, test} from 'node:test'
import {createServer} from 'vite'
import {parseBlueprint} from '../../dsp-blueprint-editor/dsp-blueprint-editor.esm.js'

// 使用 Go 编码器写出的原版全建筑蓝图，兼测游戏编码和前端解析器的双端格式。
const root = fileURLToPath(new URL('../', import.meta.url))
const server = await createServer({root, configFile: false, logLevel: 'silent', optimizeDeps: {disabled: true},
  server: {middlewareMode: true, hmr: false, watch: null}})
after(() => server.close())
const {analyzeFloorplanDocument: analyze} = await server.ssrLoadModule('/src/analyze.ts')
const {OccupancyGrid} = await server.ssrLoadModule('/src/occupancy.ts')
const {summarizeBuildingInventory: summarize} = await server.ssrLoadModule('/src/inventory.ts')
const read = file => readFile(new URL(file, import.meta.url), 'utf8')
const doc = parseBlueprint((await read('vanilla-buildings.txt')).trim())
const defaults = JSON.parse(await read('../../../../../helper/blueprint/build/core/models.json'))
const sprites = JSON.parse(await read('../src/assets/sprites.json'))

test('所有原版物品与分流器的三种模型均有绘制路径', () => {
  const scene = analyze(doc)
  const area = scene.areas[0]
  assert.deepEqual(Object.keys(scene.stats.itemCounts).sort(), Object.keys(defaults).sort())
  assert.deepEqual(scene.unknownModels, [])
  assert.equal(scene.stats.stations, 2)
  const inventory = summarize(scene.areas)
  assert.equal(inventory.rows.length,62)
  assert.equal(inventory.rows.reduce((total,row) => total+row.count, 0),doc.buildings.length)
  assert.ok(inventory.rows.every(row => row.missingPower === 0 && row.missingFootprints === 0 && row.footprintGrid2 > 0))
  assert.equal(area.sorters.length, 4)
  assert.equal(area.isolatedBelts.length, 3)
  assert.equal(area.buildings.length + area.sorters.length + area.isolatedBelts.length, doc.buildings.length)
  for (const b of area.buildings) {
    assert.ok(b.polygons.length, `缺少占地 ${b.itemId} / ${b.modelIndex}`)
    assert.ok(sprites[b.modelKey]?.length === 8, `缺少模型图 ${b.modelKey}`)
  }
  assert.deepEqual(area.buildings.filter(b => b.itemId === 2020).map(b => b.modelKey), ['splitter-a','splitter-b','splitter-c'])
  const arm = area.sorters.find(s => s.itemId === 2013)
  assert.deepEqual(arm.yaw, [270, 93])
  assert.deepEqual([arm.to.x-arm.from.x, arm.to.y-arm.from.y], [2,-1])
})

test('任意 yaw 绕建筑原点旋转建造盒，堆叠只占一次地', () => {
  const refinery = doc.buildings.find(b => b.itemId === 2308)
  const p = refinery.localOffset[0]
  const at = (deg, stack = false) => {
    const b = {...refinery, yaw: [deg,deg]}
    const upper = {...b, index: b.index+100, localOffset: b.localOffset.map(q => ({...q,z:3}))}
    return analyze({...doc,buildings:stack ? [b,upper] : [b]}).areas[0]
  }
  const shape = at(0).buildings[0].polygons[0]
  for (const deg of [37,90,180,270,-90]) {
    const area = at(deg), b = area.buildings[0], actual = b.polygons[0]
    assert.equal(b.yaw,deg)
    const angle = deg*Math.PI/180
    for (let i=0; i<shape.length; i+=2) {
      const x = shape[i]-p.x, y = shape[i+1]-p.y
      assert.ok(Math.abs(actual[i]-p.x - (x*Math.cos(angle)+y*Math.sin(angle))) < 1e-7)
      assert.ok(Math.abs(actual[i+1]-p.y - (y*Math.cos(angle)-x*Math.sin(angle))) < 1e-7)
    }
    assert.equal(at(deg,true).occupiedGridArea,area.occupiedGridArea)
  }
})

test('局部坐标重合的跨区带端分开登记，闭环按实体编号追踪', () => {
  const belt = doc.buildings.find(b => b.itemId === 2003)
  const a = {...belt,index:11,outputObjIdx:45,parameters:{iconId:6006}}
  const b = {...belt,index:45,areaIndex:1,outputObjIdx:11}
  const scene = analyze({...doc, buildings:[b,a], areas:[doc.areas[0], {...doc.areas[0],index:1,parentIndex:0}]}, {itemId:6006})
  assert.equal(scene.stats.crossAreaBelts,2)
  for (const area of scene.areas) {
    assert.equal(area.belts.length,0)
    assert.equal(area.transfers.length,2)
    assert.ok(area.transfers.every(t => t.highlighted && t.otherArea !== area.index))
  }
})

test('仓储建筑参与全设施空框，也保留生产设备口径', () => {
  const storage = doc.buildings.find(b => b.itemId === 2101)
  const input = {...doc, buildings:[storage]}
  assert.equal(analyze(input).areas[0].occupiedGridArea, 0)
  assert.ok(analyze(input,{occupancy:'facilities'}).areas[0].occupiedGridArea > 0)
})

test('空框按连续格面积选取，边界接触和重复叠放不会多记格数', () => {
  const grid = new OccupancyGrid(7,4)
  const box = [2,0,3,0,3,4,2,4]
  grid.mark(box); grid.mark(box)
  assert.equal(grid.occupiedArea,4)
  assert.deepEqual(grid.emptyRects(1), [{x:3,y:0,width:4,height:4}])
  const wide = new OccupancyGrid(2051,4)
  assert.equal(wide.step,3)
  assert.deepEqual(wide.emptyRects(), [{x:0,y:0,width:2051,height:4}])
})

test('逐类占地去重叠，发电和耗电按实体台数计算；整厂占地跨类型取并集', () => {
  const wind = doc.buildings.find(b => b.itemId === 2203)
  const upper = {...wind,index:100,localOffset:wind.localOffset.map(p => ({...p,z:3}))}
  const smelter = {...doc.buildings.find(b => b.itemId === 2302),localOffset:wind.localOffset}
  const report = bs => summarize(analyze({...doc,buildings:bs}).areas)
  const single = report([wind]), grouped = report([wind,upper,smelter])
  const row = grouped.rows.find(r => r.itemId === 2203)
  assert.equal(row.count,2)
  assert.equal(row.generationWatts,600_000)
  assert.equal(row.demandWatts,0)
  assert.equal(row.footprintGrid2,single.footprintGrid2)
  assert.equal(grouped.rows.find(r => r.itemId === 2302).demandWatts,360_000)
  assert.ok(grouped.footprintGrid2 < grouped.rows.reduce((n,r) => n+r.footprintGrid2,0))
})

test('分区筛选、储能充放、塔充能与缺失原型分别计量', () => {
  const station = {...doc.buildings.find(b => b.itemId === 2103),parameters:{workEnergyPerTick:250_000}}
  const battery = doc.buildings.find(b => b.itemId === 2206)
  const wind = {...doc.buildings.find(b => b.itemId === 2203),areaIndex:1}
  const unknown = {...wind,index:100,itemId:9800,modelIndex:9800}
  const areas = analyze({...doc,areas:[doc.areas[0],{...doc.areas[0],index:1,parentIndex:0}],buildings:[station,battery,wind,unknown]}).areas
  const local = summarize([areas[0]]), combined = summarize(areas)
  assert.equal(local.rows.find(r => r.itemId === 2103).demandWatts,15_000_000)
  const store = local.rows.find(r => r.itemId === 2206)
  assert.deepEqual([store.generationWatts,store.demandWatts,store.chargeWatts,store.dischargeWatts],[0,0,1_500_000,2_250_000])
  assert.equal(local.rows.length,2)
  assert.equal(combined.rows.length,4)
  assert.equal(combined.footprintGrid2,local.footprintGrid2 + areas[1].inventory.footprintGrid2)
  assert.equal(combined.rows.find(r => r.itemId === 9800).missingPower,1)
  assert.equal(combined.rows.find(r => r.itemId === 9800).missingFootprints,1)
})

test('分拣器及传送带计入两端间的连续投影', () => {
  const arm = doc.buildings.find(b => b.itemId === 2013)
  const [p] = arm.localOffset
  const extended = {...arm,localOffset:[p,{...p,x:p.x+6}]}
  const compact = {...arm,localOffset:[p,p]}
  const areaOf = bs => summarize(analyze({...doc,buildings:bs}).areas).footprintGrid2
  assert.ok(areaOf([extended]) > areaOf([compact]))
  const a = {...doc.buildings.find(b => b.itemId === 2001),index:115}, b = {...a,index:116,
    localOffset:a.localOffset.map(p => ({...p,x:p.x+8}))}
  assert.ok(areaOf([{...a,outputObjIdx:b.index},b]) > areaOf([a,b]))
})

test('右侧清单是绘制选项，关闭时兼容旧场景，开启时保留指定画布尺寸', async () => {
  const {renderFloorplan} = await server.ssrLoadModule('/src/render.ts')
  const scene = analyze({...doc,buildings:[doc.buildings.find(b => b.itemId === 2003)]})
  const original = globalThis.document
  globalThis.document = {createElement() {
    const text = []
    const context = new Proxy({fillText: value => text.push(value),measureText: () => ({width: 24})},
      {get: (target,key) => target[key] ?? (() => {})})
    return {text,getContext: () => context,setAttribute() {}}
  }}
  try {
    const size = {width:900,height:500}
    const legacy = {...scene,areas:scene.areas.map(a => ({...a,inventory:undefined}))}
    const plain = await renderFloorplan(legacy,size)
    assert.ok(!plain.text.includes('建筑清单'))
    const listed = await renderFloorplan(scene,{...size,buildingList:true})
    assert.ok(['建筑清单','极速传送带','额定发电','额定耗电','合计'].every(s => listed.text.includes(s)))
    assert.deepEqual([listed.width,listed.height],[900,500])
    assert.equal((await renderFloorplan(scene,{...size,buildingList:false})).text.includes('建筑清单'),false)
  } finally {
    if (original === undefined) delete globalThis.document
    else globalThis.document = original
  }
})

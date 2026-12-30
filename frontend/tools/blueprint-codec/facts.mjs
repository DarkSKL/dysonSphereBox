import {readFile} from 'node:fs/promises'
import {deflateRawSync} from 'node:zlib'
import {fileURLToPath} from 'node:url'

// =============== 编译期建造数据裁剪 ===============
// 两个版本来自同一份项目事实。端口、旋转、碰撞盒和附着范围保留浮点精度，不从简化后的预览网格逆推。
export const builderFacts = [
  '../../../helper/blueprint/build/core/models.json',
  '../../../helper/blueprint/build/placement/game-colliders-25955035.json',
  '../../../helper/quant/data/Vanilla.json',
].map((file) => fileURLToPath(new URL(file, import.meta.url)))

export async function factsSource() {
  const [models, placement, vanilla] = await Promise.all(
    builderFacts.map(async (file) => JSON.parse((await readFile(file, 'utf8')).trimStart())),
  )
  const poses = (values) => values?.map(({position, rotation}) => [position, rotation])
  const shapes = Object.entries(placement.models).map(([id, m]) => {
    const p = m.prefabGeometry
    return [
      Number(id),
      m.buildColliders.map(({pos, ext, q}) => [pos, ext, q]),
      poses(p.portPoses),
      poses(p.slotPoses),
      poses(p.addonAreaColPoses),
      p.addonAreaPoses?.map(({position}) => position),
      p.addonAreaSize,
    ]
  })
  const items = vanilla.items.map((x) => [x.ID, x.Name, x.Speed ?? 1, x.WorkEnergyPerTick ?? 0])
  const recipes = vanilla.recipes
    .filter((r) => r.Results.length && r.TimeSpend > 0 && r.Factories.some((id) => models[id]))
    .map((r) => [
      r.ID,
      r.Name,
      r.TimeSpend,
      r.Factories,
      r.Items,
      r.ItemCounts,
      r.Results,
      r.ResultCounts,
      r.Proliferator,
    ])
  // 生成器与桌面共用事实。将重复坐标、姿态和配方做无损压缩，路由第一次打开时一次展开。
  // 形状表只含数字和数组，单独保留四元数中的负零。名称、配方等任意文本不参与替换。
  const numeric = JSON.stringify(shapes, (_, n) => (Object.is(n, -0) ? '-0' : n)).replaceAll('"-0"', '-0')
  const data = [JSON.stringify(models), numeric, JSON.stringify(items), JSON.stringify(recipes)]
  const packed = deflateRawSync(Buffer.from('[' + data.join(',') + ']'), {level: 9})
  return `
  import {inflateSync} from 'three/examples/jsm/libs/fflate.module.js'
  const bytes=Uint8Array.from(atob('${packed.toString('base64')}'),ch=>ch.charCodeAt(0))
  const [models,shapes,items,recipes]=JSON.parse(new TextDecoder().decode(inflateSync(bytes)))
  export {models}
  const pose=([position,rotation])=>({position,rotation})
  export const placement={
    source:{gameVersion:${JSON.stringify(placement.source.gameVersion)}},
    models:Object.fromEntries(shapes.map(([id,boxes,ports,slots,cols,areas,addonAreaSize])=>[id,{
      buildColliders:boxes.map(([pos,ext,q])=>({pos,ext,q})),
      prefabGeometry:{portPoses:ports.map(pose),slotPoses:slots.map(pose),addonAreaColPoses:cols?.map(pose),addonAreaPoses:areas?.map(position=>({position})),addonAreaSize}
    }]))
  }
  export const vanilla={
    items:items.map(([ID,Name,Speed,WorkEnergyPerTick])=>({ID,Name,Speed,WorkEnergyPerTick})),
    recipes:recipes.map(([ID,Name,TimeSpend,Factories,Items,ItemCounts,Results,ResultCounts,Proliferator])=>
    ({ID,Name,TimeSpend,Factories,Items,ItemCounts,Results,ResultCounts,Proliferator}))
  }
  `
}
export function builderDataPlugin() {
  return {
    name: 'dsbox-builder-data',
    apply: 'build',
    enforce: 'pre',
    load(id) {
      if (!id.endsWith('/src/packages/blueprint-builder/facts.ts')) return
      for (const file of builderFacts) this.addWatchFile(file)
      return factsSource()
    },
  }
}

import {readFile} from 'node:fs/promises'
import {join} from 'node:path'
import {gzipSync} from 'node:zlib'
import sharp from 'sharp'
import {codecAssets} from './plugin.mjs'
import {compactModels} from './models.mjs'

// =============== 独立版装配 ===============
// 只在 build:builder 启用。模型、字典和本地图标由现有数据生成，桌面包不会带入第二份模型或 WebAssembly。
const json = async (file) => JSON.parse((await readFile(file, 'utf8')).trimStart())
async function encyclopedia(root) {
  const read = (kind) => json(join(root, 'src/data/encyclopedia', kind + '.json'))
  const entries = ({gameId, order, name, aliases, description, group, properties, icon}) => ({
    gameId,
    order,
    name,
    aliases,
    description,
    group,
    properties,
    icon,
  })
  const building = (await read('building')).map(entries)
  const item = (await read('item')).map(entries)
  const recipe = (await read('recipe')).map(({gameId, order, name, description, group, properties, icon}) => ({
    gameId,
    icon,
    order,
    name,
    description,
    group,
    properties: properties.filter((p) => p.label === '手动制作' && p.value === '可以'),
  }))
  return {building, item, recipe}
}
async function sprite(root, {building, item, recipe}) {
  const source = join(root, 'public/encyclopedia-icons/icons.webp')
  const {data, info} = await sharp(source).ensureAlpha().raw().toBuffer({resolveWithObject: true})
  const {width, height, channels} = info
  if (width !== 1472 || height !== 1472 || channels !== 4) throw Error('图鉴图集尺寸已变化，请核对图标坐标')
  // 保留物品、建筑和独立配方图标的原始分辨率和 UV，透明填充本页未使用的科技及成就图块，画布和 HUD 共享一张图集。
  const cells = Buffer.alloc(data.length)
  for (const {icon} of [...building, ...item, ...recipe]) {
    if (!icon) continue
    if (icon.x < 0 || icon.y < 0 || icon.x + 64 > width || icon.y + 64 > height) throw Error('图标坐标越界')
    for (let row = 0; row < 64; row++) {
      const start = ((icon.y + row) * width + icon.x) * 4
      data.copy(cells, start, start, start + 64 * 4)
    }
  }
  return (
    sharp(cells, {raw: {width, height, channels}})
      // 保留透明度及 4:4:4 色度分辨率。小图标高反差彩边比 4:2:0 更容易辨认。
      .avif({quality: 62, effort: 6, chromaSubsampling: '4:4:4'})
      .toBuffer()
  )
}
export function standalone(root) {
  let catalog, models, codec
  return {
    name: 'dsbox-builder-preview-assets',
    enforce: 'pre',
    async buildStart() {
      catalog = encyclopedia(root)
      models = compactModels(root)
      codec = codecAssets()
      await Promise.all([catalog, models, codec])
    },
    async load(id) {
      if (id.endsWith('/src/packages/blueprint-builder/encyclopedia.ts')) {
        const contents = JSON.stringify(await catalog)
        return `const catalog=${contents};export const loadCatalogShard=async key=>catalog[key]`
      }
      if (id.endsWith('/src/packages/algorithm-viz/src/render/model-decoder.ts')) {
        return `
          import {MeshoptDecoder} from 'three/examples/jsm/libs/meshopt_decoder.module.js'
          import {DefaultLoadingManager} from 'three'
          const files=window.__DSBOX_BUILDER__
          if(files) DefaultLoadingManager.setURLModifier(path=> files[path] ?? path)
          export function connectModelDecoder(loader){
            loader.setMeshoptDecoder(MeshoptDecoder)
            return ()=>{}
          }`
      }
      if (id.endsWith('/src/packages/blueprint-builder/render/builder-assets.ts')) {
        const bundle = await models
        const urls = (map) =>
          JSON.stringify(
            Object.fromEntries(
              Object.keys(map)
                .sort()
                .map((key) => [key, '/blueprint/models/' + map[key]]),
            ),
          )
        return `export const modelUrls=${urls(bundle.models)}, maskUrls=${urls(bundle.masks)},transcoder=undefined`
      }
    },
    async generateBundle() {
      const emit = (fileName, source) => this.emitFile({type: 'asset', fileName, source})
      const files = await codec
      for (const name of ['worker.js', 'wasm_exec.js']) emit('_builder_codec/' + name, files[name])
      emit('_builder_codec/codec.wasm.gz', gzipSync(files['codec.wasm'], {level: 9}))
      const bundle = await models
      for (const [name, bytes] of bundle.assets) emit('blueprint/models/' + name, bytes)
      emit('encyclopedia-icons/icons.avif', await sprite(root, await catalog))
      emit('encyclopedia-icons/NOTICE.txt', await readFile(join(root, 'public/encyclopedia-icons/NOTICE.txt')))
      emit('meshoptimizer-LICENSE.txt', await readFile(join(root, 'node_modules/meshoptimizer/LICENSE.md')))
      const sum = Array.from(bundle.assets.values()).reduce((a, b) => a + b.length, 0)
      this.info(`${Object.keys(bundle.models).length} 个建筑模型及贴图共 ${(sum / 1048576).toFixed(2)} MiB`)
    },
  }
}

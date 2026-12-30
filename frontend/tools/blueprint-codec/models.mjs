import {createHash} from 'node:crypto'
import {readFile, readdir} from 'node:fs/promises'
import {createRequire} from 'node:module'
import {dirname, join} from 'node:path'
import {compileFunction} from 'node:vm'
import {MeshoptEncoder, MeshoptDecoder} from 'meshoptimizer'
import sharp from 'sharp'
import {prepareModel} from '../model-compression/prepare.mjs'

// =============== 独立预览模型压缩 ===============
// 只处理打包缓存。桌面端继续引用盒子自身的资源，源 GLB、碰撞数据和原图全部保持原样。
// WebP 纹理以内容去重，省掉浏览器端的 Basis 模块。顶点次序保持原样，局部机构和带面朝向不受影响。
const require = createRequire(import.meta.url)
const digest = (data) => createHash('sha256').update(data).digest('hex').slice(0, 16)
const ext = 'EXT_meshopt_compression'
const webp = 'EXT_texture_webp'
const omit = /^(?:belt-\d+|.*-drone|logistic-vessel|rocket|space-capsule|stone-wall)\.glb$/
const hidden = (name) =>
  /lod[1-9]|-cl$|shadow/i.test(name) || (/collider/i.test(name) && !/^hadron-collider(?:-\d+)*$/i.test(name))

async function basisCodec() {
  // 仓库自带的 Three.js 转码器使用 UMD，作为本机构建依赖在 Node 加载。文件路径固定，不执行模型内容。
  const base = dirname(require.resolve('three/examples/jsm/libs/basis/basis_transcoder.js'))
  const filename = join(base, 'basis_transcoder.js')
  const code = await readFile(filename, 'utf8')
  const factory = compileFunction(code + '\nreturn BASIS', ['require', '__dirname', '__filename'], {filename})(
    require,
    base,
    filename,
  )
  const module = await factory({wasmBinary: await readFile(join(base, 'basis_transcoder.wasm'))})
  module.initializeBasis()
  return module
}
function unpack(basis, data) {
  const file = new basis.KTX2File(new Uint8Array(data))
  try {
    const width = file.getWidth(),
      height = file.getHeight()
    const rgba = 13
    if (!file.isValid() || !file.startTranscoding()) throw Error('无效的 KTX2 贴图')
    const pixels = Buffer.alloc(file.getImageTranscodedSizeInBytes(0, 0, 0, rgba))
    if (!file.transcodeImage(pixels, 0, 0, 0, rgba, 0, -1, -1) || pixels.length !== width * height * 4)
      throw Error('解码模型贴图失败')
    return sharp(pixels, {raw: {width, height, channels: 4}})
  } finally {
    file.close()
    file.delete()
  }
}
function textureStore(basis, emit) {
  const cache = new Map()
  return function texture(data, mime, role) {
    const key = role + digest(data)
    let task = cache.get(key)
    if (!task) {
      const image = mime === 'image/ktx2' ? unpack(basis, data) : sharp(data)
      const edge = role === 'base' ? 256 : role === 'normal' ? 192 : role === 'surface' ? 96 : 160
      // 底色保留边缘和机身字样，法线使用更高色彩精度；独立涂装与自发光只需要亮度细节。
      const quality = role === 'normal' ? 88 : role === 'base' ? 83 : 76
      task = image
        .resize(edge, edge, {fit: 'inside', withoutEnlargement: true})
        .removeAlpha()
        .webp({quality, effort: 6, smartSubsample: true})
        .toBuffer()
        .then((bytes) => emit(bytes, 'webp'))
      cache.set(key, task)
    }
    return task
  }
}

// =============== 三角网与 UV ===============
// 仅读取共享模型库最终用到的坐标、纹理坐标与索引。逐个解码校验，限制量化误差，保留原模型的全部可见三角形。
// 细轴、孔沿或几乎共线的顶点在独立取整后可能翻面。保留这些三角形的原始顶点，
// 然后复查共享顶点的邻面。其余顶点继续按选取的精度编码。法线在预览运行时重建。
function protectThinFaces(source, packed, lists) {
  const a = new Float32Array(source.buffer, source.byteOffset, source.byteLength / 4)
  const b = new Float32Array(packed.buffer, packed.byteOffset, packed.byteLength / 4)
  function face(v, i, j, k) {
    const x = v[j] - v[i],
      y = v[j + 1] - v[i + 1],
      z = v[j + 2] - v[i + 2]
    const dx = v[k] - v[i],
      dy = v[k + 1] - v[i + 1],
      dz = v[k + 2] - v[i + 2]
    return [y * dz - z * dy, z * dx - x * dz, x * dy - y * dx]
  }
  let changed = false
  for (let pass = 0; pass < 6; pass++) {
    let dirty = false
    for (const index of lists) {
      for (let p = 0; p < index.length; p += 3) {
        const i = index[p] * 3,
          j = index[p + 1] * 3,
          k = index[p + 2] * 3
        const [x, y, z] = face(a, i, j, k),
          [u, v, w] = face(b, i, j, k)
        const dot = x * u + y * v + z * w,
          area = x * x + y * y + z * z
        if (area > 1e-18 && dot > 0 && dot * dot > 0.97 * area * (u * u + v * v + w * w)) continue
        for (const start of [i, j, k]) {
          for (let q = start; q < start + 3; q++)
            if (b[q] !== a[q]) {
              b[q] = a[q]
              dirty = changed = true
            }
        }
      }
    }
    if (!dirty) return changed
  }
  packed.set(source)
  return true
}

function packGeometry(g, bin) {
  const chunks = [],
    accessors = [],
    views = [],
    lookup = new Map()
  let length = 0,
    rawLength = 0
  const faces = new Map()
  const sources = new Map()
  function read(id) {
    if (sources.has(id)) return sources.get(id)
    const a = g.accessors[id]
    const v = g.bufferViews[a.bufferView]
    const size = {VEC3: 12, VEC2: 8, SCALAR: 2}[a.type]
    const triangles = a.type === 'SCALAR'
    if (!size || a.componentType !== (triangles ? 5123 : 5126) || a.sparse || a.normalized)
      throw Error('遇到未支持的 GLB 顶点格式')
    const bytes = Buffer.alloc(size * a.count)
    const offset = (v.byteOffset || 0) + (a.byteOffset || 0)
    const stride = v.byteStride || size
    if (stride === size) bin.copy(bytes, 0, offset, offset + bytes.length)
    else for (let i = 0; i < a.count; i++) bin.copy(bytes, i * size, offset + i * stride, offset + i * stride + size)
    const data = {a, size, triangles, bytes}
    sources.set(id, data)
    return data
  }
  for (const mesh of g.meshes) {
    for (const p of mesh.primitives) {
      const id = p.attributes.POSITION
      const {bytes} = read(p.indices)
      if (!faces.has(id)) faces.set(id, [])
      faces.get(id).push(new Uint16Array(bytes.buffer, bytes.byteOffset, bytes.length / 2))
    }
  }
  function attribute(id) {
    if (lookup.has(id)) return lookup.get(id)
    const {a, size, triangles, bytes} = read(id)
    const mode = triangles ? 'TRIANGLES' : 'ATTRIBUTES'
    let filter = triangles ? 'NONE' : 'EXPONENTIAL'
    const decoded = Buffer.alloc(bytes.length)
    // 按每个属性的实际尺度选择精度。每次解码检查相对源顶点的最大偏差，保持全部实际三角面。
    const tolerance = size === 12 ? 0.0008 : 0.0002
    let encoded
    for (let bits = triangles ? 17 : 11; bits <= 20; bits++) {
      const raw = triangles
        ? bytes
        : MeshoptEncoder.encodeFilterExp(
            new Float32Array(bytes.buffer, bytes.byteOffset, bytes.length / 4),
            a.count,
            size,
            bits,
            'SharedComponent',
          )
      encoded = MeshoptEncoder.encodeGltfBuffer(raw, a.count, size, mode, 0)
      MeshoptDecoder.decodeGltfBuffer(decoded, a.count, size, encoded, mode, filter)
      if (triangles) break
      let ok = true
      for (let i = 0; i < bytes.length; i += 4) {
        const err = Math.abs(bytes.readFloatLE(i) - decoded.readFloatLE(i))
        if (!(err <= tolerance)) {
          ok = false
          break
        }
      }
      if (ok) break
      if (bits === 20) throw Error('模型顶点量化误差超过范围')
    }
    if (size === 12 && protectThinFaces(bytes, decoded, faces.get(id))) {
      filter = 'NONE'
      encoded = MeshoptEncoder.encodeGltfBuffer(decoded, a.count, size, mode, 0)
      const check = Buffer.alloc(decoded.length)
      MeshoptDecoder.decodeGltfBuffer(check, a.count, size, encoded, mode, filter)
      if (!check.equals(decoded)) throw Error('细小网格复核失败')
    }
    if (triangles) {
      // 允许无损旋转一个三角形中的顶点顺序，不允许反转绕序或改变顶点。
      for (let i = 0; i < bytes.length; i += 6) {
        const first = decoded.readUInt16LE(i)
        const ok = [0, 2, 4].some(
          (j) =>
            bytes.readUInt16LE(i + j) === first &&
            bytes.readUInt16LE(i + ((j + 2) % 6)) === decoded.readUInt16LE(i + 2) &&
            bytes.readUInt16LE(i + ((j + 4) % 6)) === decoded.readUInt16LE(i + 4),
        )
        if (!ok) throw Error('模型索引校验失败')
      }
    }
    const spec = {
      buffer: 0,
      byteOffset: length,
      byteLength: encoded.length,
      byteStride: size,
      count: a.count,
      mode,
      filter,
    }
    const view = views.push({buffer: 1, byteOffset: rawLength, byteLength: bytes.length, extensions: {[ext]: spec}}) - 1
    const index =
      accessors.push({
        bufferView: view,
        type: a.type,
        componentType: a.componentType,
        count: a.count,
        min: a.min,
        max: a.max,
      }) - 1
    lookup.set(id, index)
    const pad = -encoded.length & 3
    chunks.push(Buffer.from(encoded), Buffer.alloc(pad))
    length += encoded.length + pad
    rawLength += (bytes.length + 3) & ~3
    return index
  }
  for (const mesh of g.meshes)
    for (const p of mesh.primitives) {
      if (p.mode != null && p.mode !== 4) throw Error('预览需要三角形网格')
      p.indices = attribute(p.indices)
      const {POSITION, TEXCOORD_0} = p.attributes
      p.attributes = {POSITION: attribute(POSITION)}
      if (TEXCOORD_0 != null) p.attributes.TEXCOORD_0 = attribute(TEXCOORD_0)
    }
  g.buffers = [{byteLength: length}, {byteLength: rawLength, extensions: {[ext]: {fallback: true}}}]
  g.bufferViews = views
  g.accessors = accessors
  return Buffer.concat(chunks)
}
function glb(json, bin) {
  const data = Buffer.from(JSON.stringify(json))
  const aligned = (data.length + 3) & ~3
  const result = Buffer.alloc(28 + aligned + bin.length, 32)
  result.write('glTF')
  result.writeUInt32LE(2, 4)
  result.writeUInt32LE(result.length, 8)
  result.writeUInt32LE(aligned, 12)
  result.write('JSON', 16)
  data.copy(result, 20)
  result.writeUInt32LE(bin.length, 20 + aligned)
  result.write('BIN\x00', 24 + aligned)
  bin.copy(result, 28 + aligned)
  return result
}

async function compactModel(bytes, texture) {
  const length = bytes.readUInt32LE(12)
  const g = JSON.parse(bytes.toString('utf8', 20, 20 + length))
  const bin = bytes.subarray(28 + length)
  const meshes = [],
    meshMap = new Map()
  for (const node of g.nodes) {
    if (node.mesh == null) continue
    if (hidden(node.name || '')) {
      delete node.mesh
      continue
    }
    if (!meshMap.has(node.mesh)) meshMap.set(node.mesh, meshes.push(g.meshes[node.mesh]) - 1)
    node.mesh = meshMap.get(node.mesh)
  }
  if (!meshes.length) throw Error('没有可见网格')
  g.meshes = meshes
  const images = [],
    textures = [],
    materials = [],
    map = new Map()
  async function image(slot, role) {
    if (slot == null) return
    const t = g.textures[slot.index]
    const source = g.images[t.source ?? t.extensions?.KHR_texture_basisu?.source]
    const v = g.bufferViews[source.bufferView],
      start = v.byteOffset || 0
    const uri = await texture(bin.subarray(start, start + v.byteLength), source.mimeType, role)
    const id = images.push({mimeType: 'image/webp', uri}) - 1
    slot.index = textures.push({sampler: t.sampler, extensions: {[webp]: {source: id}}}) - 1
  }
  for (const mesh of meshes)
    for (const p of mesh.primitives) {
      if (p.material == null) continue
      // GLTFLoader 按法线、切线和顶点色的有无区分材质实例。去掉未使用的属性后仍需保留原分组和顶点顺序。
      const variant = [p.material, ...['NORMAL', 'TANGENT', 'COLOR_0'].map((k) => p.attributes[k] != null)].join('/')
      if (!map.has(variant)) {
        const m = structuredClone(g.materials[p.material])
        map.set(variant, materials.push(m) - 1)
        const surface = m.pbrMetallicRoughness
        // 复用同一张线性贴图的 G、B 通道。反光变化比涂装缓和，用小图保留面板和管线的材质分区。
        await image(surface?.metallicRoughnessTexture, 'surface')
        delete m.occlusionTexture
        await image(surface?.baseColorTexture, 'base')
        await image(m.normalTexture, 'normal')
        await image(m.emissiveTexture, 'emission')
      }
      p.material = map.get(variant)
    }
  const data = packGeometry(g, bin)
  g.materials = materials
  g.images = images.length ? images : undefined
  g.textures = textures.length ? textures : undefined
  g.extensionsRequired = images.length ? [ext, webp] : [ext]
  g.extensionsUsed = [
    ...g.extensionsRequired,
    ...(g.extensionsUsed ?? []).filter((key) => key !== 'KHR_texture_basisu'),
  ]
  return glb(g, data)
}

export async function compactModels(root) {
  await Promise.all([MeshoptEncoder.ready, MeshoptDecoder.ready])
  const assets = new Map(),
    models = {},
    masks = {}
  function emit(bytes, extension) {
    const name = digest(bytes) + '.' + extension
    assets.set(name, bytes)
    return name
  }
  const texture = textureStore(await basisCodec(), emit)
  const source = join(root, 'src/data/models')
  const files = (await readdir(source)).filter((name) => name.endsWith('.glb') && !omit.test(name)).sort()
  const maskFiles = (await readdir(join(source, 'masks'))).filter((name) => /^mask-\d+\.png$/.test(name)).sort()
  let cursor = 0
  await Promise.all(
    Array.from({length: 4}, async () => {
      while (cursor < files.length + maskFiles.length) {
        const index = cursor++
        if (index >= files.length) {
          const name = maskFiles[index - files.length]
          masks[name.slice(5, -4)] = await texture(await readFile(join(source, 'masks', name)), 'image/png', 'mask')
        } else {
          const name = files[index]
          const key = name === 'energy-exchanger-0.glb' ? 'energy-exchanger' : name.slice(0, -4)
          const prepared = await prepareModel(join(source, name), 256, root)
          try {
            models[key] = emit(await compactModel(await readFile(prepared.output), texture), 'glb')
          } catch (error) {
            throw Error(name + ' 压缩异常', {cause: error})
          }
        }
      }
    }),
  )
  return {assets, models, masks}
}

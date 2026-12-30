import {
  BufferAttribute,
  BufferGeometry,
  DynamicDrawUsage,
  Group,
  InstancedMesh,
  InterleavedBuffer,
  InterleavedBufferAttribute,
  Material,
  Matrix4,
  MeshDepthMaterial,
  Mesh,
  PlaneGeometry,
} from 'three'
import {BeltCurve} from './belt-curve'

// =============== 分批实例与稀疏更新 ===============
// 一个对象可以对应多段传送带、伸缩杆和模型。索引指向稳定的槽引用，删除时用末尾实例填洞并修正引用。
// 相机内已有实例不会每帧重新生成。只传输本次涉及的缓冲区范围，透明预览和远景带面也重复使用。
export type Paint = Material | Material[]
interface Handle {
  batch: Batch
  index: number
}
abstract class Batch {
  protected abstract mesh: Mesh
  protected abstract data: BufferAttribute | InterleavedBuffer
  protected abstract stride: number
  private readonly slots: Handle[] = []
  private low = Infinity
  private high = -1
  protected abstract resize(count: number): void
  protected abstract write(i: number, m: Matrix4 | BeltCurve): void
  protected abstract count(n: number): void
  abstract dispose(): void
  put(matrix: Matrix4 | BeltCurve): Handle {
    const index = this.slots.length
    if (index * this.stride >= this.data.array.length) {
      this.resize(index * 2)
      this.low = 0
    }
    const slot = {batch: this, index}
    this.slots.push(slot)
    this.write(index, matrix)
    this.count(index + 1)
    this.mesh.visible = true
    this.low = Math.min(this.low, index)
    this.high = Math.max(this.high, index)
    return slot
  }
  drop(i: number): void {
    const last = this.slots.pop()!
    if (last.index !== i) {
      const k = this.stride
      this.data.array.copyWithin(i * k, last.index * k, last.index * k + k)
      this.slots[i] = last
      last.index = i
      this.low = Math.min(this.low, i)
      this.high = Math.max(this.high, i)
    }
    this.count(this.slots.length)
    this.mesh.visible = this.slots.length > 0
  }
  flush(): void {
    const end = Math.min(this.high + 1, this.slots.length)
    if (end > this.low) {
      this.data.clearUpdateRanges()
      this.data.addUpdateRange(this.stride * this.low, this.stride * (end - this.low))
      this.data.needsUpdate = true
    }
    this.low = Infinity
    this.high = -1
  }
  clear(): void {
    this.slots.length = 0
    this.count(0)
    this.mesh.visible = false
    this.low = Infinity
    this.high = -1
  }
}

class Models extends Batch {
  protected mesh: InstancedMesh
  protected data: BufferAttribute
  protected stride = 16
  constructor(
    private parent: Group,
    private geo: BufferGeometry,
    private material: Paint,
    private cast: boolean,
    private order: number,
  ) {
    super()
    this.mesh = this.allocate(8)
    this.data = this.mesh.instanceMatrix
  }
  private allocate(count: number): InstancedMesh {
    const mesh = new InstancedMesh(this.geo, this.material, count)
    mesh.count = 0
    mesh.instanceMatrix.setUsage(DynamicDrawUsage)
    mesh.castShadow = this.cast
    if (this.cast && Array.isArray(this.material)) {
      const depth: unknown = this.material[0].userData.rotorDepth
      if (depth instanceof MeshDepthMaterial) mesh.customDepthMaterial = depth
    }
    mesh.receiveShadow = this.order === 0
    mesh.frustumCulled = false
    mesh.renderOrder = this.order
    this.parent.add(mesh)
    return mesh
  }
  protected resize(count: number): void {
    const old = this.mesh
    this.mesh = this.allocate(count)
    this.data = this.mesh.instanceMatrix
    this.data.array.set(old.instanceMatrix.array)
    this.parent.remove(old)
    old.dispose()
  }
  protected count(n: number): void {
    this.mesh.count = n
  }
  protected write(i: number, m: Matrix4): void {
    this.mesh.setMatrixAt(i, m)
  }
  dispose(): void {
    this.parent.remove(this.mesh)
    this.mesh.dispose()
  }
}

// =============== 远景带面和建筑深度图集 ===============
// 每个对象只占四个顶点，合并绘制能避免软件渲染器逐个准备小实例。带面直接存角点，
// 图集存球面基座与局部 X 轴。Y 轴沿球面法向，着色器能重建 prefabMatrix 的其余两轴。
class Quads extends Batch {
  protected mesh: Mesh
  protected data!: InterleavedBuffer
  protected stride: number
  constructor(
    parent: Group,
    material: Paint,
    private readonly sheet: boolean,
  ) {
    super()
    this.stride = sheet ? 24 : 12
    this.mesh = new Mesh(this.allocate(64), material)
    this.mesh.frustumCulled = false
    parent.add(this.mesh)
  }
  private allocate(count: number): BufferGeometry {
    const geo = new BufferGeometry()
    const uv = new Uint8Array(count * 8)
    const index = count * 4 > 65535 ? new Uint32Array(count * 6) : new Uint16Array(count * 6)
    const corners = this.sheet ? [0, 0, 1, 0, 1, 1, 0, 1] : [0, 1, 1, 1, 0, 0, 1, 0]
    const order = this.sheet ? [0, 1, 2, 2, 3, 0] : [0, 2, 1, 1, 2, 3]
    for (let i = 0; i < count; i++) {
      uv.set(corners, 8 * i)
      for (let j = 0; j < 6; j++) index[6 * i + j] = 4 * i + order[j]
    }
    geo.setIndex(new BufferAttribute(index, 1))
    geo.setAttribute('uv', new BufferAttribute(uv, 2))
    this.data = new InterleavedBuffer(new Float32Array(count * this.stride), this.stride / 4).setUsage(DynamicDrawUsage)
    geo.setAttribute('position', new InterleavedBufferAttribute(this.data, 3, 0))
    if (this.sheet) geo.setAttribute('basisX', new InterleavedBufferAttribute(this.data, 3, 3))
    return geo
  }
  protected resize(count: number): void {
    const old = this.mesh.geometry
    const previous = this.data.array
    this.mesh.geometry = this.allocate(count)
    this.data.array.set(previous)
    old.dispose()
  }
  protected count(n: number): void {
    this.mesh.geometry.setDrawRange(0, n * 6)
  }
  protected write(i: number, m: Matrix4): void {
    const e = m.elements,
      a = this.data.array
    let k = i * this.stride
    for (let j = 0; j < 4; j++) {
      if (this.sheet) {
        a[k++] = e[12]
        a[k++] = e[13]
        a[k++] = e[14]
        a[k++] = e[0]
        a[k++] = e[1]
        a[k++] = e[2]
      } else {
        const x = (j % 2) - 0.5,
          z = (j >> 1) - 0.5
        a[k++] = e[12] + x * e[0] + z * e[8]
        a[k++] = e[13] + x * e[1] + z * e[9]
        a[k++] = e[14] + x * e[2] + z * e[10]
      }
    }
  }
  dispose(): void {
    this.mesh.removeFromParent()
    this.mesh.geometry.dispose()
  }
}

// =============== 近景曲带批次 ===============
class Curves extends Batch {
  protected mesh: Mesh
  protected data: InterleavedBuffer
  protected stride = BeltCurve.stride
  constructor(parent: Group, material: Paint, cast: boolean, order: number) {
    super()
    const {geometry, data} = BeltCurve.allocate(16)
    this.data = data
    this.mesh = new Mesh(geometry, material)
    this.mesh.frustumCulled = false
    this.mesh.castShadow = cast
    this.mesh.receiveShadow = order === 0
    this.mesh.renderOrder = order
    parent.add(this.mesh)
  }
  protected resize(count: number): void {
    const {geometry, data} = BeltCurve.allocate(count)
    data.array.set(this.data.array)
    this.data = data
    this.mesh.geometry.dispose()
    this.mesh.geometry = geometry
  }
  protected count(n: number): void {
    this.mesh.geometry.setDrawRange(0, n * BeltCurve.indices)
  }
  protected write(i: number, shape: BeltCurve): void {
    shape.write(this.data.array as Float32Array, i)
  }
  dispose(): void {
    this.mesh.removeFromParent()
    this.mesh.geometry.dispose()
  }
}

export class InstancePool {
  readonly root = new Group()
  private batches = new Map<string, Batch>()
  private references = new Map<number, Handle[]>()
  get size(): number {
    return this.references.size
  }
  has(id: number): boolean {
    return this.references.has(id)
  }
  ids(): Iterable<number> {
    return this.references.keys()
  }
  put(
    id: number,
    geometry: BufferGeometry | 'sheet',
    material: Paint,
    matrix: Matrix4 | BeltCurve,
    cast = false,
    order = 0,
  ): void {
    const name =
      (matrix instanceof BeltCurve ? 'bend' : geometry === 'sheet' ? 'sheet' : geometry.id) +
      '/' +
      (Array.isArray(material) ? material[0].uuid : material.uuid) +
      '/' +
      Number(cast) +
      '/' +
      order
    let batch = this.batches.get(name)
    if (!batch) {
      batch =
        matrix instanceof BeltCurve
          ? new Curves(this.root, material, cast, order)
          : geometry === 'sheet' || (geometry instanceof PlaneGeometry && order === 0 && !cast)
            ? new Quads(this.root, material, geometry === 'sheet')
            : new Models(this.root, geometry, material, cast, order)
      this.batches.set(name, batch)
    }
    let records = this.references.get(id)
    if (!records) this.references.set(id, (records = []))
    records.push(batch.put(matrix))
  }
  remove(id: number): void {
    const refs = this.references.get(id)
    if (!refs) return
    for (const item of refs) item.batch.drop(item.index)
    this.references.delete(id)
  }
  flush(): void {
    for (const b of this.batches.values()) b.flush()
  }
  clear(): void {
    for (const b of this.batches.values()) b.clear()
    this.references.clear()
  }
  dispose(): void {
    for (const b of this.batches.values()) b.dispose()
    this.references.clear()
    this.batches.clear()
    this.root.removeFromParent()
  }
}

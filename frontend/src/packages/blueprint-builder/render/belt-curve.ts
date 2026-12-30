import {
  BufferAttribute,
  BufferGeometry,
  DynamicDrawUsage,
  InterleavedBuffer,
  InterleavedBufferAttribute,
  Vector3,
} from 'three'
import {DEG} from '../planet'

// =============== 传送带转角、坡道与翻转 ===============
// 每个节点负责前后两个中点之间的曲面。中点共用切线和侧倾角，因此即使相邻两格的坡度不同也能接缝。
// 只在节点移动或方向变化时更新顶点。直带使用实例化长方体，远景仍为每段两片三角形。
const steps = 6
const ring = 8
const vertices = (steps + 1) * ring
const stride = 6
const edges = [-1, 1, 1, 1, 1, -1, -1, -1]
const heights = [1, 1, 1, -1, -1, -1, -1, 1]
const origin = new Vector3(),
  along = new Vector3(),
  right = new Vector3(),
  up = new Vector3()
const a = new Vector3(),
  b = new Vector3(),
  point = new Vector3(),
  normal = new Vector3()

export class BeltCurve {
  static readonly stride = vertices * stride
  static readonly indices = steps * 24
  constructor(
    readonly start: Vector3,
    readonly center: Vector3,
    readonly end: Vector3,
    readonly rollIn: number,
    readonly roll: number,
    readonly rollOut: number,
    readonly width: number,
    readonly thickness: number,
    readonly lateral?: Vector3,
  ) {}
  /** 局部二次曲线。坡顶和转角使用同一组截面，端点由真实相邻的球面格点给出。 */
  write(buffer: Float32Array, slot: number): void {
    let offset = slot * BeltCurve.stride
    for (let i = 0; i <= steps; i++) {
      const t = i / steps
      a.lerpVectors(this.start, this.center, t)
      b.lerpVectors(this.center, this.end, t)
      origin.lerpVectors(a, b, t)
      along.subVectors(b, a)
      if (along.lengthSq() < 1e-12) along.subVectors(this.center, this.start)
      along.normalize()
      right.crossVectors(origin, along)
      // 竖直相切时径向与切线平行。按前后两点确定水平方向，保留坡肩带宽。
      if (right.lengthSq() < 1e-10) {
        if (this.lateral) right.copy(this.lateral)
        else right.crossVectors(origin, point.subVectors(this.end, this.start))
        if (right.lengthSq() < 1e-10)
          right.crossVectors(Math.abs(along.z) < 0.8 ? point.set(0, 0, 1) : point.set(0, 1, 0), along)
      }
      right.normalize()
      const tilt = this.rollIn * (1 - t) * (1 - t) + this.roll * 2 * t * (1 - t) + this.rollOut * t * t
      if (tilt) right.applyAxisAngle(along, tilt * DEG)
      up.crossVectors(along, right).normalize()
      for (let j = 0; j < ring; j++) {
        point
          .copy(origin)
          .addScaledVector(right, edges[j] * this.width * 0.5)
          .addScaledVector(up, heights[j] * this.thickness * 0.5)
        normal.copy(j & 2 ? right : up)
        if (j >= 4) normal.negate()
        point.toArray(buffer, offset)
        normal.toArray(buffer, offset + 3)
        offset += stride
      }
    }
  }
  static allocate(count: number) {
    const geometry = new BufferGeometry()
    const data = new InterleavedBuffer(new Float32Array(count * BeltCurve.stride), stride).setUsage(DynamicDrawUsage)
    const uv = new Float32Array(count * vertices * 2)
    const indices =
      count * vertices > 65535 ? new Uint32Array(count * BeltCurve.indices) : new Uint16Array(count * BeltCurve.indices)
    let k = 0
    for (let n = 0; n < count; n++) {
      for (let i = 0; i <= steps; i++) {
        const row = n * vertices + i * ring
        for (let j = 0; j < ring; j++) {
          // 非顶面用负 U 标出，避免把箭头和灯点重复贴在侧壁。
          uv[(row + j) * 2] = j < 2 ? j : heights[j] * 0.5 - 1.5
          uv[(row + j) * 2 + 1] = 1 - i / steps
          if (i === steps || j % 2) continue
          const l = row + j,
            r = l + ring
          indices[k++] = l
          indices[k++] = r
          indices[k++] = l + 1
          indices[k++] = l + 1
          indices[k++] = r
          indices[k++] = r + 1
        }
      }
    }
    geometry.setAttribute('position', new InterleavedBufferAttribute(data, 3, 0))
    geometry.setAttribute('normal', new InterleavedBufferAttribute(data, 3, 3))
    geometry.setAttribute('uv', new BufferAttribute(uv, 2))
    geometry.setIndex(new BufferAttribute(indices, 1))
    return {geometry, data}
  }
}

import * as T from 'three'
import {refinePlantGlass, domeFinish, plantPaint, plantSpecular} from './plant'
import {workLight} from './work-light'
import {GRID_METERS} from '../../algorithm-viz/src/defaults'
import type {ModelEntry, ModelPart} from '../../algorithm-viz/src/render/models'
import {Detail, Motion, Unpowered} from '../display'

// =============== 戴森球建筑机械动画与工作辉光 ===============
// 说明：对齐《戴森球计划》原版建筑运转表现。多节点 GLB 直接按导出节点范围与轴心绑定运动，
//       单网格合并 GLB 按焊接连通体精确定位内部冲压头、机械臂、夹爪或转子，外框与顶盖保持静止。
// 边界：所有运动都在顶点着色器通过 aMotion / aPivot 驱动，与阴影深度材质和 3D 选中高亮外壳共用同一变换。

interface NodeRange {
  readonly name: string
  readonly pivot: [number, number, number]
  readonly start: number
  readonly count: number
}

interface WeldedPart {
  readonly vertices: number[]
  minX: number
  maxX: number
  minY: number
  maxY: number
  minZ: number
  maxZ: number
  rMin: number
  rMax: number
}

interface GlowSpec {
  readonly color: readonly [number, number, number]
  readonly yMin: number
  readonly yMax: number
  readonly rMax: number
  readonly freq: number
  readonly power: number
}

const INV_GRID = 1 / GRID_METERS

/** 返回模型是否包含可动机械部件，供主体材质、阴影材质与 3D 选中高亮共用。 */
export function hasMechanism(entry: ModelEntry): boolean {
  return Boolean(entry.geometry?.hasAttribute('aMotion'))
}

// =============== 共享 GPU 运动学着色器片段 ===============
// aMotion = (mode, ampOrRpm, freq, phase)
// mode 1: 垂直往复（aPivot.x=伸缩权重，aPivot.y>0.5 为冲压停顿波形，否则为平滑正弦）
// mode 2: 内部机械臂绕底座铰链 aPivot 朝向建筑中心俯仰摆动
// mode 3: 沿 aPivot 方向线性平移夹爪
// mode 4/5/6: 绕局部 Y / X / Z 轴以 aPivot 为圆心刚体旋转
// mode 7: 人造恒星三层约束环绕中心陀螺进动 + 自转
export const MECHANISM_VERT_DECL = `
uniform float uCycle;
attribute vec4 aMotion;
attribute vec3 aPivot;
vec3 dsRotAxis(vec3 v, vec3 axis, float a) {
  float c = cos(a);
  float s = sin(a);
  return v * c + cross(axis, v) * s + axis * dot(axis, v) * (1.0 - c);
}
void dsApplyMechanism(inout vec3 p, inout vec3 n, float cycle, float instPhase) {
  float mode = aMotion.x;
  if (mode < 0.5) return;
  float amp = aMotion.y;
  float freq = aMotion.z;
  float phase = aMotion.w + instPhase;
  if (mode < 1.5) {
    float t = cycle * freq + phase;
    float wave = aPivot.y > 0.5 ? pow(0.5 - 0.5 * cos(t), 1.65) : sin(t);
    p.y += amp * aPivot.x * wave;
  } else if (mode < 2.5) {
    vec2 rad = -aPivot.xz;
    vec2 inward = rad / max(length(rad), 1e-4);
    vec3 rel = p - aPivot;
    float theta = amp * (0.5 - 0.5 * cos(cycle * freq + phase));
    float c = cos(theta);
    float s = sin(theta);
    float u = dot(rel.xz, inward);
    vec2 lat = rel.xz - inward * u;
    float u2 = u * c + rel.y * s;
    float y2 = -u * s + rel.y * c;
    p.xz = aPivot.xz + lat + inward * u2;
    p.y = aPivot.y + y2;
    float nu = dot(n.xz, inward);
    vec2 nLat = n.xz - inward * nu;
    n.xz = nLat + inward * (nu * c + n.y * s);
    n.y = -nu * s + n.y * c;
  } else if (mode < 3.5) {
    float slide = 0.5 - 0.5 * cos(cycle * freq + phase);
    p += aPivot * (amp * slide);
  } else if (mode < 4.5) {
    float a = cycle * amp + phase;
    float c = cos(a);
    float s = sin(a);
    mat2 rot = mat2(c, s, -s, c);
    p.xz = aPivot.xz + rot * (p.xz - aPivot.xz);
    n.xz = rot * n.xz;
  } else if (mode < 5.5) {
    float a = cycle * amp + phase;
    float c = cos(a);
    float s = sin(a);
    mat2 rot = mat2(c, s, -s, c);
    p.yz = aPivot.yz + rot * (p.yz - aPivot.yz);
    n.yz = rot * n.yz;
  } else if (mode < 6.5) {
    float a = cycle * amp + phase;
    float c = cos(a);
    float s = sin(a);
    mat2 rot = mat2(c, s, -s, c);
    p.xy = aPivot.xy + rot * (p.xy - aPivot.xy);
    n.xy = rot * n.xy;
  } else {
    vec3 rel = p - aPivot;
    vec3 ringAxis = vec3(0.0, 0.680, 0.733);
    float spinA = cycle * freq + phase;
    rel = dsRotAxis(rel, ringAxis, spinA);
    n = dsRotAxis(n, ringAxis, spinA);
    float precA = cycle * amp + phase * 0.7;
    float c = cos(precA);
    float s = sin(precA);
    mat2 rot = mat2(c, s, -s, c);
    rel.xz = rot * rel.xz;
    n.xz = rot * n.xz;
    p = aPivot + rel;
  }
}
`

export const MECHANISM_PHASE_EXPR = `
#ifdef USE_INSTANCING
  float dsInstPhase = dot(instanceMatrix[3].xz, vec2(1.73, 1.19));
#else
  float dsInstPhase = 0.0;
#endif
`

// =============== 焊接连通体提取（单网格建筑） ===============
// 说明：部分导出模型把所有子零件合并为单个网格，按位置焊接后求连通分量即可完整选中内部零件而不撕裂相邻面片。
export function weldedParts(geo: T.BufferGeometry): WeldedPart[] {
  const pos = geo.getAttribute('position')
  const index = geo.getIndex()
  if (!pos || !index) return []
  const count = pos.count
  const parent = new Int32Array(count)
  for (let i = 0; i < count; i++) parent[i] = i
  const find = (a: number): number => {
    while (parent[a] !== a) {
      parent[a] = parent[parent[a]]
      a = parent[a]
    }
    return a
  }
  const unite = (a: number, b: number): void => {
    a = find(a)
    b = find(b)
    if (a !== b) parent[b] = a
  }
  const byPos = new Map<string, number>()
  for (let i = 0; i < count; i++) {
    const x = pos.getX(i) * GRID_METERS
    const y = pos.getY(i) * GRID_METERS
    const z = pos.getZ(i) * GRID_METERS
    const key = `${Math.round(x * 500)},${Math.round(y * 500)},${Math.round(z * 500)}`
    const prev = byPos.get(key)
    if (prev !== undefined) unite(prev, i)
    else byPos.set(key, i)
  }
  const arr = index.array
  for (let i = 0; i < arr.length; i += 3) {
    unite(arr[i], arr[i + 1])
    unite(arr[i + 1], arr[i + 2])
  }
  const groups = new Map<number, WeldedPart>()
  for (let i = 0; i < count; i++) {
    const r = find(i)
    let part = groups.get(r)
    if (!part) {
      part = {
        vertices: [],
        minX: Infinity,
        maxX: -Infinity,
        minY: Infinity,
        maxY: -Infinity,
        minZ: Infinity,
        maxZ: -Infinity,
        rMin: Infinity,
        rMax: 0,
      }
      groups.set(r, part)
    }
    const x = pos.getX(i) * GRID_METERS
    const y = pos.getY(i) * GRID_METERS
    const z = pos.getZ(i) * GRID_METERS
    const rad = Math.hypot(x, z)
    part.vertices.push(i)
    if (x < part.minX) part.minX = x
    if (x > part.maxX) part.maxX = x
    if (y < part.minY) part.minY = y
    if (y > part.maxY) part.maxY = y
    if (z < part.minZ) part.minZ = z
    if (z > part.maxZ) part.maxZ = z
    if (rad < part.rMin) part.rMin = rad
    if (rad > part.rMax) part.rMax = rad
  }
  return [...groups.values()]
}

// =============== 建筑运动写入工具 ===============
class MotionWriter {
  readonly motion: Float32Array
  readonly pivot: Float32Array
  used = false
  constructor(private readonly pos: T.BufferAttribute | T.InterleavedBufferAttribute) {
    this.motion = new Float32Array(pos.count * 4)
    this.pivot = new Float32Array(pos.count * 3)
  }
  setVertex(
    i: number,
    mode: number,
    amp: number,
    freq: number,
    phase: number,
    px: number,
    py: number,
    pz: number,
  ): void {
    this.used = true
    const m = i * 4
    this.motion[m] = mode
    this.motion[m + 1] = amp
    this.motion[m + 2] = freq
    this.motion[m + 3] = phase
    const p = i * 3
    this.pivot[p] = px
    this.pivot[p + 1] = py
    this.pivot[p + 2] = pz
  }
  setRange(
    start: number,
    count: number,
    mode: number,
    amp: number,
    freq: number,
    phase: number,
    px: number,
    py: number,
    pz: number,
  ): void {
    const end = Math.min(this.pos.count, start + count)
    for (let i = start; i < end; i++) this.setVertex(i, mode, amp, freq, phase, px, py, pz)
  }
  setVertices(
    vertices: readonly number[],
    mode: number,
    amp: number,
    freq: number,
    phase: number,
    px: number,
    py: number,
    pz: number,
  ): void {
    for (const i of vertices) this.setVertex(i, mode, amp, freq, phase, px, py, pz)
  }
  setTelescoping(
    vertices: readonly number[],
    ampMeters: number,
    freq: number,
    phase: number,
    anchorMeters: number,
    spanMeters: number,
    pressCurve: boolean,
  ): void {
    const amp = ampMeters * INV_GRID
    const subtype = pressCurve ? 1 : 0
    const denom = Math.abs(spanMeters) < 0.05 ? (spanMeters < 0 ? -0.05 : 0.05) : spanMeters
    for (const i of vertices) {
      const ym = this.pos.getY(i) * GRID_METERS
      const w = Math.max(0, Math.min(1, (anchorMeters - ym) / denom))
      if (w > 0.001) this.setVertex(i, 1, amp, freq, phase, w, subtype, 0)
    }
  }
  commit(geo: T.BufferGeometry): void {
    if (!this.used) return
    geo.setAttribute('aMotion', new T.BufferAttribute(this.motion, 4))
    geo.setAttribute('aPivot', new T.BufferAttribute(this.pivot, 3))
  }
}

function getNodes(geo: T.BufferGeometry): readonly NodeRange[] {
  const raw: unknown = geo.userData.nodes
  return Array.isArray(raw) ? (raw as NodeRange[]) : []
}

// =============== 各建筑原版运动规则绑定 ===============

// 实录 83.94、85.18、86.45 秒横撑接近水平。只旋转顶部弧板及横撑，中心天线和塔身不动。
function bindTeslaCoil(geo: T.BufferGeometry, writer: MotionWriter): void {
  for (const part of weldedParts(geo)) {
    if (part.minY > 4.17 && part.maxY < 4.66 && part.rMax > 0.74 && part.rMax < 0.84)
      writer.setVertices(part.vertices, 4, -2.5, 0, 0, 0, 0, 0)
  }
}
function bindWindTurbine(geo: T.BufferGeometry, writer: MotionWriter): void {
  const pos = geo.getAttribute('position')
  const nodes = getNodes(geo)
  const blades = nodes.find((n) => n.name === 'wind-tuibine-a')
  const start = blades ? blades.start : 0
  const count = blades ? blades.count : pos.count === 1850 ? 814 : 0
  if (!count) return
  if (geo.boundingBox && geo.boundingBox.min.y < -7 * INV_GRID) {
    for (let i = start, end = start + count; i < end; i++) {
      pos.setY(i, pos.getY(i) + 10.15 * INV_GRID)
    }
    pos.needsUpdate = true
    geo.computeBoundingBox()
    geo.computeBoundingSphere()
  }
  writer.setRange(start, count, 4, 1.05, 0, 0, 0, 0, 0)
}

function bindFusionReactor(geo: T.BufferGeometry, writer: MotionWriter): void {
  const py = 5.5 * INV_GRID
  for (const node of getNodes(geo)) {
    if (node.name === 'fusion-reactor-2' || node.name === 'fusion-reactor-2-1') {
      writer.setRange(node.start, node.count, 7, 1.35, 1.85, 0, 0, py, 0)
    } else if (node.name === 'fusion-reactor-3' || node.name === 'fusion-reactor-3-1') {
      writer.setRange(node.start, node.count, 7, -0.92, -1.3, 1.2, 0, py, 0)
    } else if (node.name === 'fusion-reactor-4' || node.name === 'fusion-reactor-4-1') {
      writer.setRange(node.start, node.count, 7, 0.56, 0.82, 2.4, 0, py, 0)
    }
  }
}

function bindOilRefinery(geo: T.BufferGeometry, writer: MotionWriter): void {
  // 精炼塔前柱 10 层蒸馏环（oil-refinery-b .. k）沿塔身自下而上做波浪往复。
  for (const node of getNodes(geo)) {
    const match = /^oil-refinery-([b-k])$/.exec(node.name)
    if (!match) continue
    const idx = match[1].charCodeAt(0) - 'b'.charCodeAt(0)
    writer.setRange(node.start, node.count, 1, 0.13 * INV_GRID, 3.0, -idx * 0.55, 1, 0, 0)
  }
}

function bindHadronCollider(geo: T.BufferGeometry, writer: MotionWriter): void {
  const speeds: Record<string, number> = {
    'hadron-collider-2-1': 3.2,
    'hadron-collider-2-2': -4.0,
    'hadron-collider-2-3': 4.8,
  }
  for (const node of getNodes(geo)) {
    const rpm = speeds[node.name]
    if (!rpm) continue
    writer.setRange(node.start, node.count, 4, rpm, 0, 0, node.pivot[0], node.pivot[1], node.pivot[2])
  }
}

function bindMiningDrill(geo: T.BufferGeometry, writer: MotionWriter): void {
  const speeds: Record<string, number> = {
    'mining-drill-a': 2.4,
    'mining-drill-b': -3.4,
    'mining-drill-c': 1.5,
  }
  for (const node of getNodes(geo)) {
    const rpm = speeds[node.name]
    if (!rpm) continue
    writer.setRange(node.start, node.count, 4, rpm, 0, 0, node.pivot[0], node.pivot[1], node.pivot[2])
  }
}

function bindMiningDrillMk2(geo: T.BufferGeometry, writer: MotionWriter): void {
  for (const node of getNodes(geo)) {
    if (node.name !== 'mining-drill-mk2-a' && node.name !== 'mining-drill-mk2-b') continue
    writer.setRange(node.start, node.count, 5, 1.9, 0, 0, node.pivot[0], node.pivot[1], node.pivot[2])
  }
}

function bindOilExtractor(geo: T.BufferGeometry, writer: MotionWriter): void {
  const moving = new Set([
    'oil-extractor-a',
    'oil-extractor-b',
    'oil-extractor-d',
    'oil-extractor-e',
    'oil-extractor-f',
  ])
  for (const node of getNodes(geo)) {
    if (!moving.has(node.name)) continue
    writer.setRange(node.start, node.count, 1, 0.4 * INV_GRID, 2.6, 0, 1, 0, 0)
  }
}

function bindWaterPump(geo: T.BufferGeometry, writer: MotionWriter): void {
  for (const node of getNodes(geo)) {
    if (node.name === 'water-pump-h' || node.name === 'water-pump-j') {
      writer.setRange(node.start, node.count, 1, 0.24 * INV_GRID, 2.8, 0, 1, 0, 0)
    } else if (/^water-pump-[b-g]$/.test(node.name)) {
      writer.setRange(node.start, node.count, 1, 0.18 * INV_GRID, 2.8, 0.35, 1, 0, 0)
    }
  }
}

function bindPiler(geo: T.BufferGeometry, writer: MotionWriter): void {
  for (const node of getNodes(geo)) {
    if (node.name === 'piler-1') writer.setRange(node.start, node.count, 1, 0.24 * INV_GRID, 4.2, 0, 1, 1, 0)
  }
}

function bindGeothermal(geo: T.BufferGeometry, writer: MotionWriter): void {
  for (const node of getNodes(geo)) {
    if (node.name === 'geothermal-power-station-board-1') {
      writer.setRange(node.start, node.count, 1, 0.11 * INV_GRID, 1.8, 0, 1, 0, 0)
    } else if (node.name === 'geothermal-power-station-board-2') {
      writer.setRange(node.start, node.count, 1, 0.11 * INV_GRID, 1.8, Math.PI, 1, 0, 0)
    }
  }
}

// 制造台 Mk.I / Mk.II：中央冲压头垂直往复 + 顶柱伸缩 + 2 组（Mk.I）或 3 组（Mk.II）内部机械臂交替向内加工，顶盖和外框完全静止。
function bindAssembler12(geo: T.BufferGeometry, writer: MotionWriter, mk2: boolean): void {
  const freq = mk2 ? 3.4 : 2.6
  const stroke = mk2 ? -0.86 : -0.82
  const parts = weldedParts(geo)
  const armPivots: readonly [number, number, number][] = mk2
    ? [
        [0.85, 1.05, -0.71],
        [-0.85, 1.05, -0.71],
        [0, 1.05, 1.11],
      ]
    : [
        [0.7, 1.05, 0.84],
        [-0.46, 1.05, -0.99],
      ]
  for (const part of parts) {
    const midX = (part.minX + part.maxX) * 0.5
    const midZ = (part.minZ + part.maxZ) * 0.5
    // 1. 悬挂中央冲压头与四向夹头（y 3.20..3.68, r <= 0.72）
    if (part.minY >= 3.2 && part.maxY <= 3.68 && part.rMax <= 0.72) {
      writer.setVertices(part.vertices, 1, stroke * INV_GRID, freq, 0, 1, 1, 0)
      continue
    }
    // 2. 冲压头上方伸缩液压柱与 4 根立杆（顶部锚在顶梁 y=4.16，底端随冲压头伸长）
    if (part.minY >= 3.45 && part.maxY <= 4.2 && part.rMax <= 0.55) {
      writer.setTelescoping(part.vertices, stroke, freq, 0, 4.16, 0.68, true)
      continue
    }
    // 3. 内部机械臂（排除左右两侧竖梁内侧导轨 |midX| > 1.12 && |midZ| < 0.55）
    if (
      part.minY >= 1.04 &&
      part.maxY <= 2.25 &&
      part.rMin >= 0.65 &&
      part.rMax <= 1.54 &&
      !(Math.abs(midX) > 1.12 && Math.abs(midZ) < 0.55)
    ) {
      let bestIdx = 0
      let bestDist = Infinity
      for (let k = 0; k < armPivots.length; k++) {
        const [ax, , az] = armPivots[k]
        const d = Math.hypot(midX - ax, midZ - az)
        if (d < bestDist) {
          bestDist = d
          bestIdx = k
        }
      }
      if (bestDist < 0.7) {
        const [ax, ay, az] = armPivots[bestIdx]
        const phase = Math.PI + (bestIdx * Math.PI * 2) / armPivots.length
        writer.setVertices(part.vertices, 2, 0.28, freq, phase, ax * INV_GRID, ay * INV_GRID, az * INV_GRID)
      }
    }
  }
}

// 制造台 Mk.III：中央高速加工头垂向冲压 + 伸缩主轴 + 左右内部夹爪横向开合 + 中央工作台微升，顶盖完全静止。
function bindAssembler3(geo: T.BufferGeometry, writer: MotionWriter): void {
  const freq = 4.6
  const stroke = -0.95
  for (const part of weldedParts(geo)) {
    const midX = (part.minX + part.maxX) * 0.5
    const midZ = (part.minZ + part.maxZ) * 0.5
    // 1. 中央悬垂高速加工头（y 3.10..3.68, rMax ≈ 0.75）
    if (part.minY >= 3.1 && part.maxY <= 3.68 && part.rMax <= 0.85) {
      writer.setVertices(part.vertices, 1, stroke * INV_GRID, freq, 0, 1, 1, 0)
      continue
    }
    // 2. 顶部连接轴（锚定顶梁 y=4.27，随加工头伸长）
    if (part.minY >= 3.3 && part.maxY <= 4.3 && part.rMax <= 0.55) {
      writer.setTelescoping(part.vertices, stroke, freq, 0, 4.27, 0.93, true)
      continue
    }
    // 3. 左右内部滑动夹爪（midX ≈ ±0.85, y 1.05..1.22）
    if (
      part.minY >= 1.05 &&
      part.maxY <= 1.22 &&
      Math.abs(midX) >= 0.55 &&
      Math.abs(midX) <= 1.15 &&
      Math.abs(midZ) < 0.35
    ) {
      const dir = midX > 0 ? -1 : 1
      writer.setVertices(part.vertices, 3, 0.26 * INV_GRID, freq, Math.PI, dir, 0, 0)
      continue
    }
    // 4. 中央下部工作台芯柱（微幅向上迎合加工头，rMax ≈ 0.71）
    if (part.minY >= 0.08 && part.maxY <= 1.38 && part.rMax <= 0.8 && part.maxY - part.minY > 0.5) {
      writer.setTelescoping(part.vertices, 0.22, freq, 0, 0.11, -1.1, true)
    }
  }
}

// 重组式制造台（黑雾）：上下量子重组发射极相对垂向浮动，外框静止。
function bindAssembler4(geo: T.BufferGeometry, writer: MotionWriter): void {
  const freq = 5.0
  for (const part of weldedParts(geo)) {
    const sy = part.maxY - part.minY
    if (sy < 0.01) continue
    // 上方悬空发射板（y 3.85..4.02, r <= 0.85）
    if (part.minY >= 3.85 && part.maxY <= 4.02 && part.rMax <= 0.85) {
      writer.setVertices(part.vertices, 1, -0.45 * INV_GRID, freq, 0, 1, 1, 0)
      continue
    }
    // 内部六边形重组核心与 6 枚发射瓣（y 0.50..1.50, r <= 1.20）
    if (part.minY >= 0.5 && part.maxY <= 1.5 && part.rMax <= 1.2 && part.minY !== part.maxY) {
      writer.setVertices(part.vertices, 1, 0.24 * INV_GRID, freq, Math.PI, 1, 0, 0)
    }
  }
}

// 熔炉系列：不旋转顶盖。电弧/位面熔炉顶部排气环微幅热呼吸，负熵熔炉内部核心垂向悬浮振荡。
function bindSmelter(geo: T.BufferGeometry, writer: MotionWriter, key: string): void {
  const parts = weldedParts(geo)
  if (key === 'smelter') {
    for (const part of parts) {
      if (part.minY >= 3.26 && part.maxY <= 3.55 && part.rMax <= 0.72) {
        writer.setVertices(part.vertices, 1, 0.06 * INV_GRID, 2.4, 0, 1, 0, 0)
      }
    }
    return
  }
  if (key === 'smelter-2') {
    for (const part of parts) {
      if (part.minY >= 3.38 && part.maxY <= 3.75 && part.rMax <= 0.85) {
        writer.setVertices(part.vertices, 1, 0.07 * INV_GRID, 3.2, 0, 1, 0, 0)
      }
    }
    return
  }
  // smelter-3（负熵熔炉）：内部悬浮核心与核心上盖在六柱框架内平稳上下悬浮。
  for (const part of parts) {
    if (part.minY >= 1.24 && part.maxY <= 3.22 && part.rMax <= 0.7 && part.maxY - part.minY > 0.03) {
      writer.setVertices(part.vertices, 1, 0.16 * INV_GRID, 3.6, 0, 1, 0, 0)
    }
  }
}

// 火力发电厂 / 微型聚变发电站：机舱内部水平涡轮转子鼓绕 Z 轴转动。
function bindTurbineGenerator(geo: T.BufferGeometry, writer: MotionWriter, rpm: number): void {
  const px = -0.05 * INV_GRID
  const py = 1.88 * INV_GRID
  for (const part of weldedParts(geo)) {
    const sx = part.maxX - part.minX
    const sy = part.maxY - part.minY
    const sz = part.maxZ - part.minZ
    const midX = (part.minX + part.maxX) * 0.5
    const midY = (part.minY + part.maxY) * 0.5
    const midZ = (part.minZ + part.maxZ) * 0.5
    if (
      Math.abs(midX + 0.05) < 0.25 &&
      Math.abs(midY - 1.88) < 0.25 &&
      midZ < -0.5 &&
      midZ > -1.25 &&
      sx > 0.9 &&
      sx < 2.05 &&
      sy > 0.9 &&
      sy < 2.05 &&
      sz < 0.55
    ) {
      writer.setVertices(part.vertices, 6, rpm, 0, 0, px, py, 0)
    }
  }
}

// =============== 分拣器两端、导轨和滑块 ===============
// 盒子四个型号共用折叠网格。按连通体分离两端，导轨贯穿两端，滑块沿导轨往复。
// 位置、纹理、遮罩和索引仍用原网格。分类一次后每帧只改时钟，不逐个更新分拣器实例。
function bindSorter(geometry: T.BufferGeometry) {
  const mount = new Int8Array(geometry.getAttribute('position').count)
  for (const p of weldedParts(geometry)) {
    const center = (p.minZ + p.maxZ) / 2
    // 同一份模型包含两个方向的建筑盒、两副窄带夹与独立的端盖。
    // ±1 为建筑盒和盖，±4 为开口带夹，0 为导轨，2 为滑块，3 为地下的货物代理。
    const span = p.maxZ - p.minZ
    const type =
      p.maxY < 0.04
        ? 3
        : span > 1.8
          ? 0
          : Math.abs(center) < 0.1
            ? 2
            : Math.sign(center) * (span < 0.25 && Math.abs(center) < 0.6 ? 4 : 1)
    for (const i of p.vertices) mount[i] = type
  }
  geometry.setAttribute('mount', new T.BufferAttribute(mount, 1))
}

export const sorterShader = `
  attribute float mount;
  uniform float armClock;
  uniform float armRate;
  uniform vec2 armBelt;
  vec3 sorterPos(vec3 p){
    float span=max(.12,length(instanceMatrix[2].xyz));
    float scale=length(instanceMatrix[0].xyz);
    float s=p.z*scale;
    if(mount==3.)return vec3(0.);
    if(mount==2.){
      float travel=max(0.,.5*span-.34);
      p.z=(s*.64-travel*cos(armClock*armRate))/span;
    }else if(abs(mount)>.5){
      float dir=sign(mount);
      bool belt=(dir>0.?armBelt.y:armBelt.x)>.5;
      if(belt!=(abs(mount)>3.5))return vec3(0.);
      float seat=belt?1.:min(1.,span*.70);
      p.z=dir*.5+(s-(belt?0.:.48)*dir)*seat/span;
    }else{
      float t=s/2.06+.5;
      p.z=t-.5+mix(-.395*armBelt.x,.395*armBelt.y,t)/span;
      p.x*=.29;
    }
    return p;
  }`

// =============== 量子化工厂外壳分色 ===============
// 盒子 chemical-plant-2 的底图保留了蓝色涂装，其他区域接近黑色。按 100.2 秒画面和
// 原网格连通部件分开浅色外壳、反应罐、导轨、管道与阀门。数值为模型本地米，不依赖顶点编号。
function plantFinish(geo: T.BufferGeometry) {
  const pos = geo.getAttribute('position')
  const finish = new Uint8Array(pos.count)
  const normal = geo.getAttribute('normal')
  const dome = new T.Vector3(),
    axis = new T.Vector3()
  for (const b of weldedParts(geo)) {
    const {minX: x, maxX: X, minY: y, maxY: Y, minZ: z, maxZ: Z} = b
    // 顶部半球的内外表面使用两套顶点。保留原来的面朝向，仅跨 UV 拼缝平滑高光。
    if (y > 4.68 && Y > 6.18 && x > 1.5 && X < 4.3 && normal) {
      for (const i of b.vertices) {
        dome
          .fromBufferAttribute(pos, i)
          .multiplyScalar(GRID_METERS)
          .sub(axis.set(2.9, 4.7, -0.1))
          .normalize()
        if (axis.fromBufferAttribute(normal, i).dot(dome) < 0) dome.negate()
        normal.setXYZ(i, dome.x, dome.y, dome.z)
      }
      normal.needsUpdate = true
    }
    const tank = y > 3.09 && Y > 5 && x > 1.38
    const mask = y > 4.52 && y < 4.55 && Y - y < 0.01 && X - x > 2.6
    const valve = y > 3 && Y < 3.23 && x > 0.76 && X < 1.55
    const pipes = X < 0.62 && x < -2 && z < -0.92 && Z < -0.4 && y > 1.46 && Y < 2.21
    const guide = x < -3.3 && Math.abs(Y - 3.036) < 0.01
    const carriage = x < -2 && X < -0.58 && Y > 3.32 && y < 0.8
    const bracket = X < 0.15 && x > -0.66 && y > 0.62 && Y < 2.5 && z > -0.08 && Z < 0.88
    const vent = x > 1.84 && z < -1.26 && Y > 2 && X < 2.6
    const plate = x < -3.56 && X > 2.9 && Z < 1.11 && y < 0
    const inset = x < -4.75 && Y < 0.65
    const metal = tank || valve || guide || carriage || bracket || vent
    for (const i of b.vertices) {
      const h = pos.getY(i) * GRID_METERS
      const screen = plate && Math.abs(pos.getZ(i) * GRID_METERS + 1.4) < 0.01
      finish[i] = mask ? 0 : pipes ? 120 : metal ? 26 : screen ? 19 : inset && h < 0.16 ? 76 : 210
    }
  }
  geo.setAttribute('casing', new T.BufferAttribute(finish, 1, true))
}
export function prepareMechanism(entry: ModelEntry): void {
  const geo = entry.geometry
  if (!geo || geo.userData.builderReady) return
  geo.userData.builderReady = true
  if (entry.key === 'chemical-plant-2') refinePlantGlass(entry, geo)
  const pos = geo.getAttribute('position')
  if (pos) {
    // 化工厂的玻璃罩要在分色时跨 UV 接缝调整法线，必须先生成基础法线。
    if (!geo.hasAttribute('normal')) geo.computeVertexNormals()
    geo.setAttribute('cavity', new T.BufferAttribute(new Uint8Array(pos.count), 1, true))
    const writer = new MotionWriter(pos)
    switch (entry.key) {
      case 'chemical-plant-2':
        plantFinish(geo)
        break
      case 'inserter-1':
      case 'inserter-2':
      case 'inserter-3':
      case 'inserter-4':
        bindSorter(geo)
        break
      case 'tesla-coil':
        bindTeslaCoil(geo, writer)
        break
      case 'wind-turbine':
        bindWindTurbine(geo, writer)
        break
      case 'fusion-reactor':
        bindFusionReactor(geo, writer)
        break
      case 'oil-refinery':
        bindOilRefinery(geo, writer)
        break
      case 'hadron-collider':
        bindHadronCollider(geo, writer)
        break
      case 'mining-drill':
        bindMiningDrill(geo, writer)
        break
      case 'mining-drill-mk2':
        bindMiningDrillMk2(geo, writer)
        break
      case 'oil-extractor':
        bindOilExtractor(geo, writer)
        break
      case 'water-pump':
        bindWaterPump(geo, writer)
        break
      case 'piler':
        bindPiler(geo, writer)
        break
      case 'geothermal-power-station':
        bindGeothermal(geo, writer)
        break
      case 'assembler-1':
        bindAssembler12(geo, writer, false)
        break
      case 'assembler-2':
        bindAssembler12(geo, writer, true)
        break
      case 'assembler-3':
        bindAssembler3(geo, writer)
        break
      case 'assembler-4':
        bindAssembler4(geo, writer)
        break
      case 'smelter':
      case 'smelter-2':
      case 'smelter-3':
        bindSmelter(geo, writer, entry.key)
        break
      case 'fuel-plant':
        bindTurbineGenerator(geo, writer, 2.8)
        break
      case 'fusion-power-station':
        bindTurbineGenerator(geo, writer, 4.2)
        break
    }
    writer.commit(geo)
  }
}

// =============== 建筑内部加工辉光配置 ===============
// 说明：只在建筑内部工作腔高度与半径范围内触发微弱工艺闪光/炉芯脉动，不再对建筑外壳扫暗条纹。
function chamberGlow(key: string): GlowSpec | undefined {
  switch (key) {
    case 'assembler-1':
      return {color: [0.18, 0.24, 0.3], yMin: 1.0, yMax: 3.35, rMax: 1.0, freq: 2.6, power: 4.0}
    case 'assembler-2':
      return {color: [0.08, 0.3, 0.26], yMin: 1.0, yMax: 3.35, rMax: 1.0, freq: 3.4, power: 4.0}
    case 'assembler-3':
      return {color: [0.06, 0.24, 0.42], yMin: 1.0, yMax: 3.4, rMax: 1.0, freq: 4.6, power: 4.0}
    case 'assembler-4':
      return {color: [0.1, 0.34, 0.36], yMin: 0.9, yMax: 3.9, rMax: 1.1, freq: 5.0, power: 2.5}
    case 'smelter':
      return {color: [0.44, 0.16, 0.03], yMin: 1.1, yMax: 2.8, rMax: 1.0, freq: 2.4, power: 1.6}
    case 'smelter-2':
      return {color: [0.06, 0.34, 0.48], yMin: 1.15, yMax: 3.25, rMax: 0.9, freq: 3.2, power: 1.8}
    case 'smelter-3':
      return {color: [0.08, 0.38, 0.34], yMin: 1.2, yMax: 3.15, rMax: 0.85, freq: 3.6, power: 1.8}
    case 'chemical-plant-2':
      return {color: [0.03, 0.09, 0.32], yMin: 1.4, yMax: 5.2, rMax: 0, freq: 2.4, power: 1.6}
    case 'chemical-plant':
      return {color: [0.05, 0.24, 0.22], yMin: 1.4, yMax: 5.2, rMax: 4.2, freq: 2.4, power: 1.6}
    case 'lab':
    case 'lab-2':
      return {color: [0.06, 0.24, 0.42], yMin: 1.4, yMax: 4.2, rMax: 1.6, freq: 2.2, power: 1.6}
    case 'fractionator':
      return {color: [0.05, 0.28, 0.36], yMin: 1.8, yMax: 7.4, rMax: 1.8, freq: 3.8, power: 1.6}
    case 'hadron-collider':
      return {color: [0.12, 0.24, 0.46], yMin: 4.0, yMax: 12.0, rMax: 5.5, freq: 4.4, power: 1.8}
    case 'fuel-plant':
    case 'geothermal-power-station':
      return {color: [0.38, 0.14, 0.03], yMin: 0.7, yMax: 3.2, rMax: 1.9, freq: 2.6, power: 1.6}
    case 'fusion-power-station':
      return {color: [0.06, 0.28, 0.44], yMin: 0.8, yMax: 3.2, rMax: 1.9, freq: 3.4, power: 1.6}
    default:
      return undefined
  }
}

/** 大尺寸可动部件（如风轮）投影深度材质，与主体材质共用同一 GPU 运动学方程。 */
export function rotorDepth(clock: T.IUniform<number>): T.MeshDepthMaterial {
  const depth = new T.MeshDepthMaterial({depthPacking: T.RGBADepthPacking, side: T.DoubleSide})
  depth.onBeforeCompile = (shader) => {
    shader.uniforms.uCycle = clock
    shader.vertexShader =
      MECHANISM_VERT_DECL +
      shader.vertexShader.replace(
        '#include <begin_vertex>',
        `
      #include <begin_vertex>
      ${MECHANISM_PHASE_EXPR}
      vec3 dsDummyNormal = vec3(0.0, 1.0, 0.0);
      dsApplyMechanism(transformed, dsDummyNormal, uCycle, dsInstPhase);`,
      )
  }
  return depth
}

export function partMaterial(
  entry: ModelEntry,
  part: ModelPart,
  flags: number,
  clock: T.IUniform<number>,
  night?: T.IUniform<number>,
  lamp?: T.IUniform<T.Vector3>,
): T.Material {
  if (part.kind === 'effect') return new T.MeshBasicMaterial({visible: false})
  const enhanced = !!(flags & Detail)
  const moving = !!(flags & Motion)
  const glowSpec = moving && enhanced ? chamberGlow(entry.key) : undefined
  const quantum = entry.key === 'chemical-plant-2'
  if (part.kind === 'glass') {
    const glass = new T.MeshStandardMaterial({
      color: quantum ? 0x263769 : 0x428bb7,
      roughness: quantum ? 0.33 : 0.19,
      transparent: true,
      opacity: quantum ? 0.35 : 0.65,
      depthWrite: !quantum,
      metalness: 0.25,
      emissive: quantum ? 0x20346a : glowSpec ? new T.Color(...glowSpec.color) : 0,
      emissiveIntensity: quantum ? (glowSpec ? 0.35 : 0.22) : glowSpec ? 0.45 : 0,
    })
    if (quantum) domeFinish(glass)
    return glass
  }
  const hasMech = moving && hasMechanism(entry)
  const masked = !!(part.mask && part.map)
  const surface = enhanced && lamp && night && part.orm ? part.orm : null
  const glow = enhanced && (quantum || !(flags & Unpowered)) && !!part.emissiveMap
  const mat = new T.MeshStandardMaterial({
    color: part.mask ? 0xffffff : part.color,
    map: part.map,
    metalness: 0.17,
    roughness: 0.62,
    roughnessMap: surface,
    normalMap: enhanced ? part.normalMap : null,
    emissive: glow ? part.emissive : 0,
    emissiveMap: glow ? part.emissiveMap : null,
    // 无线塔的原生发光贴图同时包含六翼线路与中柱。合拢时使用失电材质，展开后只提亮贴图覆盖的部分。
    emissiveIntensity:
      entry.key === 'charging-pole'
        ? 20
        : entry.key === 'tesla-coil'
          ? 5
          : entry.key === 'fusion-reactor'
            ? 5
            : quantum
              ? 16
              : part.unlit
                ? 0.24
                : 0.62,
    side: T.DoubleSide,
  })
  // 00:59.91 的机身涂装明显偏青。盒子 Mk.III 的涂装已经烘在底图中，只校正夜间蓝色油漆，不染白色端盖与金属件。
  const assemblyPaint = entry.key === 'assembler-3' && !!part.map && !!night
  const wireless = entry.key === 'charging-pole'
  if (!lamp && !assemblyPaint && !quantum && !wireless && !masked && !hasMech && !glowSpec && !(moving && glow))
    return mat
  mat.onBeforeCompile = (shader) => {
    if (quantum && part.map) {
      shader.vertexShader =
        'attribute float casing;varying float finish;varying vec3 localPoint;\n' +
        shader.vertexShader.replace(
          '#include <begin_vertex>',
          `#include <begin_vertex>
          finish=casing; localPoint=position*${GRID_METERS};`,
        )
      shader.fragmentShader =
        'varying float finish;varying vec3 localPoint;\n' +
        shader.fragmentShader.replace('#include <map_fragment>', plantPaint)
      if (glow) {
        // 罐内花纹来自原有贴图，断电时做暗色内衬。只有供电时机身导轨和阀门才发光。
        shader.uniforms.bpPower = {value: flags & Unpowered ? 0 : 1}
        shader.fragmentShader =
          'uniform float bpPower;\n' +
          shader.fragmentShader.replace(
            '#include <emissivemap_fragment>',
            `
          #include <emissivemap_fragment>
          if(localPoint.y>3.21&&localPoint.y<4.87&&length(localPoint.xz-vec2(2.9,-.1))<1.51){
            totalEmissiveRadiance*=.019+.024*bpPower;
          }else totalEmissiveRadiance*=bpPower;`,
          )
      }
    }
    if (wireless && part.map) {
      shader.fragmentShader = shader.fragmentShader.replace(
        '#include <map_fragment>',
        `
        #include <map_fragment>
        if(vMapUv.x<.45&&vMapUv.y>=.16&&vMapUv.y<.329) diffuseColor.rgb*=.09;
      `,
      )
    }
    if (lamp && night) {
      workLight(shader, lamp, night, assemblyPaint, enhanced, !!surface)
      if (quantum && part.map && enhanced)
        shader.fragmentShader = shader.fragmentShader.replace(
          '#include <opaque_fragment>',
          plantSpecular + '\n#include <opaque_fragment>',
        )
    }
    if (masked && !quantum) {
      shader.uniforms.paint = {value: part.color}
      shader.uniforms.stencilMap = {value: part.mask}
      shader.fragmentShader =
        'uniform sampler2D stencilMap;uniform vec3 paint;\n' +
        shader.fragmentShader.replace(
          '#include <map_fragment>',
          `
        #include <map_fragment>
        diffuseColor.rgb *= mix(vec3(1.0),paint,clamp((texture2D(stencilMap,vMapUv).r-0.1)*1.25,0.,1.));
      `,
        )
    }
    if (!moving) return
    shader.uniforms.uCycle = clock
    if (hasMech) {
      shader.vertexShader =
        MECHANISM_VERT_DECL +
        shader.vertexShader
          .replace(
            '#include <beginnormal_vertex>',
            `
          #include <beginnormal_vertex>
          ${MECHANISM_PHASE_EXPR}
          vec3 dsMechPos = position;
          dsApplyMechanism(dsMechPos, objectNormal, uCycle, dsInstPhase);`,
          )
          .replace('#include <begin_vertex>', '#include <begin_vertex>\ntransformed = dsMechPos;')
    }
    if (glowSpec || glow) {
      const spec = glowSpec ?? {color: [0, 0, 0], yMin: 0, yMax: 0, rMax: 0, freq: 2.2, power: 1.5}
      shader.uniforms.uGlowColor = {value: new T.Color(...spec.color)}
      shader.uniforms.uGlowBounds = {
        value: new T.Vector3(spec.yMin * INV_GRID, spec.yMax * INV_GRID, spec.rMax * INV_GRID),
      }
      shader.uniforms.uGlowAnim = {value: new T.Vector2(spec.freq, spec.power)}
      shader.vertexShader =
        'varying vec3 vMechLocal;varying float vMechPhase;\n' +
        shader.vertexShader.replace(
          '#include <project_vertex>',
          `
          vMechLocal = transformed;
          #ifdef USE_INSTANCING
            vMechPhase = dot(instanceMatrix[3].xz, vec2(1.73, 1.19));
          #else
            vMechPhase = 0.0;
          #endif
          #include <project_vertex>`,
        )
      shader.fragmentShader =
        'varying vec3 vMechLocal;varying float vMechPhase;uniform float uCycle;uniform vec3 uGlowColor;uniform vec3 uGlowBounds;uniform vec2 uGlowAnim;\n' +
        shader.fragmentShader.replace(
          '#include <emissivemap_fragment>',
          `
          #include <emissivemap_fragment>
          float dsPulse = pow(0.5 - 0.5 * cos(uCycle * uGlowAnim.x + vMechPhase), uGlowAnim.y);
          totalEmissiveRadiance *= 0.86 + 0.24 * dsPulse;
          if (uGlowBounds.z > 0.0) {
            float inY = smoothstep(uGlowBounds.x - 0.15, uGlowBounds.x + 0.15, vMechLocal.y)
              * (1.0 - smoothstep(uGlowBounds.y - 0.15, uGlowBounds.y + 0.15, vMechLocal.y));
            float inR = 1.0 - smoothstep(uGlowBounds.z * 0.72, uGlowBounds.z, length(vMechLocal.xz));
            totalEmissiveRadiance += uGlowColor * (inY * inR * dsPulse);
          }`,
        )
    }
  }
  mat.customProgramCacheKey = () =>
    'builder-v3/' +
    [enhanced, !!surface, masked, moving, hasMech, !!glowSpec, glow, assemblyPaint, wireless, quantum, !!lamp].join('/')
  return mat
}

import {Matrix4, Ray, Sphere, Vector3} from 'three'
import type {ModelEntry} from '../../algorithm-viz/src/render/models'
import {CELL, DEG, LAYER, clamp, prefabMatrix, frame, world} from '../planet'
import {isArm, isBelt, modelKey} from '../catalog'
import type {CameraState, Entity} from '../types'

// =============== 高大建筑的点选与取景 ===============
// 运输站塔冠和矿机外臂突出建造盒。鼠标可以选中外伸结构，但不将可视外壳加入施工碰撞。
// 沿用渲染模型的顶点与索引，只有射线穿过粗筛球和本地盒后才检查可见三角面。
interface Shell {
  inverse: Matrix4
  sphere: Sphere
  entry: ModelEntry
}
export class VisibleShells {
  private readonly shapes = new Map<number, Shell>()
  private readonly local = new Ray()
  private readonly a = new Vector3()
  private readonly b = new Vector3()
  private readonly c = new Vector3()
  private readonly hit = new Vector3()
  add(n: Entity, entry: ModelEntry): void {
    const bounds = entry.geometry?.boundingSphere
    if (!bounds || (bounds.radius < 4 && n.item !== 2202) || n.item === 2203) return
    // 风力发电机叶片在显卡端运动，禁止使用静止时的叶片做拾取判定。
    const mat = prefabMatrix(n)
    this.shapes.set(n.id, {sphere: bounds.clone().applyMatrix4(mat), inverse: mat.invert(), entry})
  }
  remove(id: number): void {
    this.shapes.delete(id)
  }
  clear(): void {
    this.shapes.clear()
  }
  pick(ray: Ray, limit: number, ignore?: number): number | undefined {
    let best = limit / CELL
    let result: number | undefined
    const {local, a, b, c, hit} = this
    for (const [id, {inverse, sphere, entry}] of this.shapes) {
      if (id === ignore || !ray.intersectsSphere(sphere)) continue
      const geo = entry.geometry
      if (!geo?.index || !geo.boundingBox) continue
      local.copy(ray).applyMatrix4(inverse)
      if (
        !local.intersectBox(geo.boundingBox, hit) ||
        (!geo.boundingBox.containsPoint(local.origin) && local.origin.distanceToSquared(hit) >= best * best)
      )
        continue
      const index = geo.index.array
      const vertices = geo.getAttribute('position')
      for (const {start, count, materialIndex} of geo.groups) {
        if (entry.parts[materialIndex ?? 0]?.kind === 'effect') continue
        for (let i = start, end = start + count; i < end; i += 3) {
          a.fromBufferAttribute(vertices, index[i])
          b.fromBufferAttribute(vertices, index[i + 1])
          c.fromBufferAttribute(vertices, index[i + 2])
          if (local.intersectTriangle(a, b, c, false, hit)) {
            const d = local.origin.distanceToSquared(hit)
            if (d < best * best) {
              best = Math.sqrt(d)
              result = id
            }
          }
        }
      }
    }
    return result
  }
}

/** 只在手动聚焦时求解。沿相机所在经线投影已加载网格，给上方操作区和底部建造栏留白。
 * 镜头对准选中层的经纬度，垂直方向容纳整列。各层使用各自的朝向、模型和离地高度。
 */
export function frameBuilding(
  n: Entity,
  entry: ModelEntry,
  aspect: number,
  fov: number,
  layers: readonly {node: Entity; entry: ModelEntry}[] = [{node: n, entry}],
): Partial<CameraState> | undefined {
  if (!layers.length) return
  let base = Infinity,
    top = -Infinity
  for (const {node, entry} of layers) {
    const box = entry.geometry?.boundingBox
    if (!box) return
    base = Math.min(base, node.h)
    top = Math.max(top, node.h * LAYER + box.max.y * CELL)
  }
  const height = top - base * LAYER
  if (layers.length === 1 && height < 5.6 && (entry.geometry?.boundingSphere?.radius ?? 0) < 4) return
  const pitch = height > 16 ? 35 : 48
  const tangent = Math.tan((fov * DEG) / 2)
  const rise = Math.sin(pitch * DEG),
    run = Math.cos(pitch * DEG)
  const elevation = base + Math.max(0, height * 0.45) / LAYER
  const axes = frame(n)
  const focus = new Matrix4()
    .makeBasis(axes.right, axes.up, axes.north.negate())
    .setPosition(world({...n, h: elevation}))
    .invert()
  let distance = 19
  const v = new Vector3()
  for (const {node, entry} of layers) {
    const matrix = focus.clone().multiply(prefabMatrix(node))
    const p = entry.geometry!.getAttribute('position')
    for (let i = 0; i < p.count; i++) {
      const {x, y, z} = v.fromBufferAttribute(p, i).applyMatrix4(matrix)
      const delta = y * rise + z * run,
        vertical = y * run - z * rise
      const margin = Math.max(Math.abs(x) / (0.84 * aspect), Math.abs(vertical) / (vertical > 0 ? 0.79 : 0.64))
      distance = Math.max(distance, delta + margin / tangent)
    }
  }
  return {pitch, elevation, distance}
}

/** 导入整图、聚焦选区和定点放置时的取景。以当前镜头为基准投影各层模型的局部包围盒。
 * 上下边界对目标高度都是一次函数。求二者的交点后一次调整高度与距离，保留方位和俯仰。
 * 导轨等伸缩件以带点和夹爪位置为准，避免把收拢模型当成一段很长的传送带。 */
export function frameSelection(
  nodes: readonly Entity[],
  models: (key: string) => ModelEntry | undefined,
  goal: CameraState,
  aspect: number,
  fov: number,
): Partial<CameraState> | undefined {
  if (!nodes.length || goal.distance >= 300) return
  const origin = {x: goal.x, y: goal.y, h: 0}
  const axes = frame(origin, goal.azimuth)
  const focus = new Matrix4().makeBasis(axes.right, axes.up, axes.north.negate()).setPosition(world(origin)).invert()
  const rise = Math.sin(goal.pitch * DEG),
    run = Math.cos(goal.pitch * DEG)
  const tangent = Math.tan((fov * DEG) / 2)
  const side = 1 / (0.84 * aspect * tangent),
    above = 1 / (0.79 * tangent),
    below = 1 / (0.54 * tangent)
  let leftRight = -Infinity,
    upper = -Infinity,
    lower = -Infinity,
    top = 0
  const v = new Vector3()
  const include = (p: Vector3, pad = 0) => {
    const depth = p.y * rise + p.z * run + pad
    const vertical = p.y * run - p.z * rise
    leftRight = Math.max(leftRight, depth + (Math.abs(p.x) + pad) * side)
    upper = Math.max(upper, depth + (vertical + pad) * above)
    lower = Math.max(lower, depth + (-vertical + pad) * below)
    top = Math.max(top, p.y + pad)
  }
  for (const n of nodes) {
    const belt = isBelt(n),
      arm = isArm(n)
    const box = belt || arm ? undefined : models(modelKey(n))?.geometry?.boundingBox
    if (!box) {
      include(world(n, arm ? 0.83 : 0.2, v).applyMatrix4(focus), belt ? 0.45 : 1)
      continue
    }
    const matrix = prefabMatrix(n).premultiply(focus)
    const {min, max} = box
    for (let i = 0; i < 8; i++)
      include(v.set(i & 1 ? max.x : min.x, i & 2 ? max.y : min.y, i & 4 ? max.z : min.z).applyMatrix4(matrix))
  }
  const required = (h: number) =>
    Math.max(leftRight - h * rise, upper - h * (rise + run * above), lower + h * (run * below - rise))
  const current = goal.elevation * LAYER
  if (required(current) <= goal.distance) return
  const h = run < 0.01 ? current : clamp((upper - lower) / (run * (above + below)), 0, Math.min(top, 60 * LAYER))
  return {elevation: h / LAYER, distance: Math.max(goal.distance, required(h))}
}

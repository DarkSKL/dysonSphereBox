// 文件职责：管理透视相机的星团取景、抽屉安全区、焦点与屏幕投影。
// 使用：场景逐帧推进阻尼，并将同一相机交给 GPU、标签和降级画布。
// 边界：相机以光年为单位，外部边距与指针坐标均为容器内 CSS 像素，禁止混入设备像素比。

import {MathUtils, PerspectiveCamera, Vector3} from 'three'
import type {ChartStar} from './catalog'
import {SYSTEM_RADIUS, type ChartBody, type ChartPlanet, type PlanetarySystem} from './planetary-system'
import type {StarmapInsets} from './types'

const FOV = 38
const MIN_DISTANCE = 4
const MAX_PITCH = 1.49
const HALF_FOV_TAN = Math.tan(MathUtils.degToRad(FOV / 2))

interface Pose {
  yaw: number
  pitch: number
  roll: number
  distance: number
  center: Vector3
}

function pose(): Pose {
  return {yaw: .48, pitch: .68, roll: 0, distance: 72, center: new Vector3()}
}

function eye(yaw: number, pitch: number): Vector3 {
  return new Vector3(Math.sin(yaw) * Math.cos(pitch), Math.sin(pitch), Math.cos(yaw) * Math.cos(pitch))
}

// =============== 总览构图 ===============
// 逻辑流：在相机基底中投影星群，再把每个点按深度向两边展开。视锥两侧恰好包住最外点时得到最小观测距离。
// 边界：允许星团偏离出生星，适应偏心分布的种子。预留的空白供目标标记与光晕使用。
function fit(stars: readonly ChartStar[], yaw: number, pitch: number, tx: number, ty: number): Pose {
  if (!stars.length) return pose()
  const forward = eye(yaw, pitch)
  const right = new Vector3(Math.cos(yaw), 0, -Math.sin(yaw))
  const up = new Vector3().crossVectors(forward, right)
  let left = Infinity, bottom = Infinity, top = -Infinity, rightmost = -Infinity, centerZ = 0
  for (const {world} of stars) {
    const x = world.dot(right), y = world.dot(up), z = world.dot(forward)
    centerZ += z / stars.length
    left = Math.min(left, x - z * tx)
    rightmost = Math.max(rightmost, x + z * tx)
    bottom = Math.min(bottom, y - z * ty)
    top = Math.max(top, y + z * ty)
  }
  const distance = Math.max(18, Math.max((rightmost - left) / (2 * tx), (top - bottom) / (2 * ty)) - centerZ)
  const center = right.multiplyScalar((left + rightmost) / 2)
    .addScaledVector(up, (top + bottom) / 2).addScaledVector(forward, centerZ)
  return {yaw, pitch, roll: 0, distance, center}
}

/** 仅在更换种子时择取初始方位。特别惩罚黑洞、中子星或母星被邻星遮住的视角。 */
function overview(stars: readonly ChartStar[], tx: number, ty: number, focal: number): Pose {
  if (stars.length < 2) return fit(stars, .48, .68, tx, ty)
  let best = pose(), bestScore = Infinity
  const positions = stars.map(() => new Vector3())
  for (const pitch of [.42, .54, .69]) {
    for (let j = 0; j < 16; j++) {
      const yaw = (j + .5) * Math.PI / 8
      const frame = fit(stars, yaw, pitch, tx, ty)
      const axis = eye(yaw, pitch)
      const right = new Vector3(Math.cos(yaw), 0, -Math.sin(yaw))
      const up = new Vector3().crossVectors(axis, right)
      let score = 0
      let spread = 0
      for (let i = 0; i < stars.length; i++) {
        const offset = positions[i].subVectors(stars[i].world, frame.center)
        const scale = focal / (frame.distance - offset.dot(axis))
        offset.set(offset.dot(right) * scale, offset.dot(up) * scale, 0)
        spread += offset.lengthSq()
        for (let k = 0; k < i; k++) {
          const d2 = offset.distanceToSquared(positions[k])
          if (d2 >= 25 * 25) continue
          const priority = stars[i].special || stars[k].special || stars[k].star.index === 0
          score += ((1 - Math.sqrt(d2) / 25) ** 2 + (d2 < 49 ? 3 : 0)) * (priority ? 4 : 1)
        }
      }
      score -= Math.sqrt(spread / stars.length) * .05
      if (score < bestScore) {
        bestScore = score
        best = frame
      }
    }
  }
  return best
}

export class Orbit {
  readonly camera = new PerspectiveCamera(FOV, 1, .1, 4000)
  width = 1
  height = 1
  readonly safe = {left: 0, top: 0, right: 0, bottom: 0}
  private current = pose()
  private target = pose()
  private initial = pose()
  private catalog?: readonly ChartStar[]
  private autoFit = true
  private system: PlanetarySystem | null = null
  private systemDistance = 14
  systemMix = 0
  private readonly projected = new Vector3()

  get distance(): number { return this.current.distance }
  get focal(): number { return this.height / (2 * HALF_FOV_TAN) }
  get scale(): number { return this.current.distance / this.initial.distance }

  // =============== 安全区与镜头运动 ===============
  // 说明：抽屉变化只调整投影中心和总览距离，手动聚焦或平移后保留用户的观察目标。
  frame(stars: readonly ChartStar[], width: number, height: number, insets: StarmapInsets, blend: number,
    system: PlanetarySystem | null = null): void {
    const changed = stars !== this.catalog
    const switched = this.system !== system
    this.system = system
    const safe = this.safe
    let resize = width !== this.width || height !== this.height
    for (const key of ['left', 'right', 'top', 'bottom'] as const) {
      const next = Math.max(0, insets[key])
      if (safe[key] === next) continue
      safe[key] = !this.catalog || Math.abs(next - safe[key]) < .1 ? next : MathUtils.lerp(safe[key], next, blend)
      resize = true
    }
    if (changed || resize || switched) {
      this.width = width
      this.height = height
      const w = Math.max(80, width - safe.left - safe.right)
      const h = Math.max(80, height - safe.top - safe.bottom)
      const tx = (w - Math.min(88, w * .24)) / (2 * this.focal)
      const ty = (h - Math.min(92, h * .24)) / (2 * this.focal)
      this.initial = changed ? overview(stars, tx, ty, this.focal)
        : fit(stars, this.initial.yaw, this.initial.pitch, tx, ty)
      this.camera.setViewOffset(width, height, (safe.right - safe.left) / 2, (safe.bottom - safe.top) / 2, width, height)
      this.systemDistance = SYSTEM_RADIUS * Math.sqrt(1 + 1 / Math.min(tx, ty) ** 2)
      if (changed || switched || this.autoFit) {
        if (system) this.frameSystem(system)
        else this.reset()
      }
      this.catalog = stars
    }
    const state = this.current, target = this.target
    const t = changed ? 1 : blend
    const mode = system ? 1 : 0
    this.systemMix = Math.abs(this.systemMix - mode) < .001 ? mode : MathUtils.lerp(this.systemMix, mode, t)
    state.center.lerp(target.center, t)
    state.distance = MathUtils.lerp(state.distance, target.distance, t)
    state.yaw = MathUtils.lerp(state.yaw, target.yaw, t)
    state.pitch = MathUtils.lerp(state.pitch, target.pitch, t)
    state.roll = MathUtils.lerp(state.roll, target.roll, t)
    this.camera.position.copy(eye(state.yaw, state.pitch)).multiplyScalar(state.distance).add(state.center)
    this.camera.lookAt(state.center)
    this.camera.rotateZ(state.roll)
    this.camera.updateMatrixWorld()
  }

  /** 镜头取整个主轨道包络，保留方位角，加少量滚转表现倾斜立体盘面。 */
  frameSystem(system: PlanetarySystem): void {
    this.autoFit = true
    this.target.center.copy(system.primary.world)
    this.target.distance = this.systemDistance
    this.target.pitch = .98
    this.target.roll = -.37
  }

  focusPlanet(planet: ChartPlanet): void {
    this.autoFit = false
    this.target.center.copy(planet.world)
    this.target.distance = MathUtils.clamp(this.systemDistance * .21, 1.6, 4.2)
  }

  /** 走最短圆弧回到总览，避免多圈拖拽后倒转。 */
  reset(): void {
    this.autoFit = true
    const delta = this.initial.yaw - this.current.yaw
    this.target = {...this.initial, center: this.initial.center.clone(),
      yaw: this.current.yaw + Math.atan2(Math.sin(delta), Math.cos(delta))}
  }

  focus(star: ChartStar): void {
    this.autoFit = false
    this.target.center.copy(star.world)
    this.target.distance = MathUtils.clamp(this.initial.distance * .18, 9, 15)
  }

  rotate(dx: number, dy: number): void {
    this.autoFit = false
    this.target.yaw -= dx * .006
    this.target.pitch = MathUtils.clamp(this.target.pitch + dy * .006, -MAX_PITCH, MAX_PITCH)
  }

  pan(dx: number, dy: number): void {
    this.autoFit = false
    const shift = new Vector3(-dx, dy, 0).applyQuaternion(this.camera.quaternion)
    this.target.center.addScaledVector(shift, this.target.distance / this.focal)
  }

  /** 点击靠近抽屉边缘的天体时，只平移轮盘露出所需的距离，避免图标与浮签落在面板后。 */
  reveal(body: ChartBody): void {
    const {safe, width, height} = this
    const w = width - safe.left - safe.right, h = height - safe.top - safe.bottom
    const left = safe.left + Math.min(126, w * .4), right = width - safe.right - Math.min(221, w * .58)
    const top = safe.top + Math.min(62, h * .36), bottom = height - safe.bottom - Math.min(110, h * .52)
    const dx = MathUtils.clamp(body.screen.x, left, right) - body.screen.x
    const dy = MathUtils.clamp(body.screen.y, top, bottom) - body.screen.y
    if (dx || dy) this.pan(dx * body.depth / this.target.distance, dy * body.depth / this.target.distance)
  }

  /** 以指针所在视线为缩放轴，命中时使用该星的实际纵深，避免近景星体漂出光标。 */
  zoom(delta: number, x: number, y: number, star: ChartBody | null): boolean {
    this.autoFit = false
    const next = MathUtils.clamp(this.target.distance * Math.exp(delta * .00125),
      this.system ? .7 : MIN_DISTANCE, Math.max(150, this.initial.distance * 2.25))
    if (this.system && delta > 0 && next > this.systemDistance * 1.52) return true
    const cx = (this.width + this.safe.left - this.safe.right) / 2
    const cy = (this.height + this.safe.top - this.safe.bottom) / 2
    const ray = new Vector3((x - cx) / this.focal, (cy - y) / this.focal, 0).applyQuaternion(this.camera.quaternion)
    if (star) {
      // 镜头与观察中心绕同一空间点等比伸缩，近景恒星的屏幕投影保持不变。
      this.target.center.lerp(star.world, 1 - next / this.target.distance)
    } else {
      this.target.center.addScaledVector(ray, this.target.distance - next)
    }
    this.target.distance = next
    return false
  }

  // =============== 共享屏幕投影 ===============
  // 说明：只在相机前方计算投影。负纵深的点交给 GPU 近裁面剔除，不能参与标注和命中。
  project(world: Vector3, out: Vector3): number {
    out.copy(world).applyMatrix4(this.camera.matrixWorldInverse)
    const depth = -out.z
    if (depth <= this.camera.near) return depth
    out.applyMatrix4(this.camera.projectionMatrix)
    out.set((out.x + 1) * this.width / 2, (1 - out.y) * this.height / 2, out.z)
    return depth
  }

  projectStars(stars: ChartStar[]): void {
    const size = MathUtils.clamp(Math.min(this.width, this.height) / 720, .86, 1.16)
    for (const node of stars) {
      node.depth = this.project(node.world, node.screen)
      const {x, y} = node.screen
      node.visible = node.depth > this.camera.near && x >= 0 && y >= 0 && x <= this.width && y <= this.height
      const perspective = MathUtils.clamp((68 / Math.max(node.depth, 1)) ** .54, .65, 4.2)
      const core = node.baseRadius * size * perspective * (.49 + node.weight * .51)
      if (node === this.system?.primary) {
        const close = MathUtils.clamp((6.2 + node.baseRadius * 1.65) * Math.sqrt(13 / Math.max(1, node.depth)), 5, 28)
        node.radius = MathUtils.lerp(core, close, this.systemMix)
      } else node.radius = core
    }
    stars.sort((a, b) => b.depth - a.depth)
  }

  /** 垂线落点与星体共用透视矩阵。返回的临时向量只供当前绘制步骤读取。 */
  foot(star: ChartStar): Vector3 | null {
    this.projected.copy(star.world).setY(0)
    return this.project(this.projected, this.projected) > this.camera.near ? this.projected : null
  }
}

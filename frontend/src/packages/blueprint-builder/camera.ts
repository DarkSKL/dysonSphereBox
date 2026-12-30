import {Matrix4, PerspectiveCamera, Quaternion, Ray, Sphere, Vector3} from 'three'
import {bounds, clamp, DEG, frame, LAYER, mod, normal, point, RADIUS, surface, world, wrap} from './planet'
import type {CameraState, Site} from './types'

// =============== 自由球面相机 ===============
// 镜头目标用切平面旋转表示。过极点时经度自然折到对面，镜头朝向平行移动，不突然绕屏幕翻转。
const origin = new Vector3()
const ground = new Sphere(origin, RADIUS)
const north = new Vector3(0, 0, -1)
const up = new Vector3(0, 1, 0)
function orientation(state: CameraState): Quaternion {
  const f = frame(point(state.x, state.y), state.azimuth)
  return new Quaternion().setFromRotationMatrix(new Matrix4().makeBasis(f.right, f.up, f.north.negate()))
}
function location(q: Quaternion): Pick<CameraState, 'x' | 'y' | 'azimuth'> {
  const site = surface(up.clone().applyQuaternion(q), 0)
  const heading = north.clone().applyQuaternion(q)
  const f = frame(site)
  return {
    x: wrap(site.x),
    y: clamp(site.y, -250, 250),
    azimuth: mod(Math.atan2(heading.dot(f.right), heading.dot(f.north)) / DEG, 360),
  }
}
function pose(cam: PerspectiveCamera, state: CameraState): void {
  const current = point(state.x, state.y, state.elevation)
  const f = frame(current, state.azimuth)
  const center = world(current)
  const tilt = state.pitch * DEG
  cam.position
    .copy(center)
    .addScaledVector(f.up, Math.sin(tilt) * state.distance)
    .addScaledVector(f.north, -Math.cos(tilt) * state.distance)
  // 从轨道看地面时，固定的 8.5 厘米近平面会把带面与地表量化到同一深度。
  // 保留地面以上 120 米的整个建造空间，再移远近平面，近景与低空仍可贴近建筑。
  const near = clamp((cam.position.length() - RADIUS - 120) * 0.15, 0.085, 18)
  if (cam.near !== near) {
    cam.near = near
    cam.updateProjectionMatrix()
  }
  cam.up.copy(f.north)
  cam.lookAt(center)
  cam.updateMatrixWorld()
}
export class PlanetRig {
  readonly camera = new PerspectiveCamera(40, 1, 0.085, 1800)
  private helper = this.camera.clone()
  private width = 1
  private height = 1
  current: CameraState = {x: 0, y: 0, azimuth: 0, pitch: 48, distance: 30, elevation: 0}
  goal = {...this.current}
  private rotation = orientation(this.current)
  private target = this.rotation.clone()
  get globe(): boolean {
    return this.current.distance > 300
  }
  get center(): Site {
    return point(this.current.x, this.current.y, this.current.elevation)
  }
  get pixel(): number {
    return (this.current.distance * 2 * Math.tan(20 * DEG)) / this.height
  }
  resize(width: number, height: number): void {
    this.width = width
    this.height = height
    this.camera.aspect = this.helper.aspect = width / height
    this.camera.updateProjectionMatrix()
    this.helper.updateProjectionMatrix()
  }
  /** 从缓动中的目标接管，手动拖动第一帧不追赶之前的定位。 */
  hold(): void {
    this.goal = {...this.current}
    this.target.copy(this.rotation)
  }
  set(next: Partial<CameraState>, instant = false): void {
    Object.assign(this.goal, next)
    const g = this.goal
    g.x = wrap(g.x)
    g.y = clamp(g.y, -250, 250)
    g.pitch = clamp(g.pitch, 9, 90)
    g.distance = clamp(g.distance, 4.2, 1050)
    g.azimuth = mod(g.azimuth, 360)
    g.elevation = clamp(g.elevation, 0, 60)
    this.target.copy(orientation(g))
    if (instant) {
      this.current = {...g}
      this.rotation.copy(this.target)
      pose(this.camera, this.current)
    }
  }
  focus(sites: readonly Site[], instant = false): void {
    const {center, radius} = bounds(sites)
    const factor = Math.min(this.camera.aspect, 1.7)
    const distance =
      radius > 150 ? Math.max(675, 690 / factor) : clamp(((radius + 1) * 3.2) / Math.min(factor, 1.36), 19, 600)
    this.set(
      {
        x: center.x,
        y: center.y,
        azimuth: 0,
        pitch: radius > 80 ? 90 : 48,
        distance,
        elevation: sites.length === 1 ? sites[0].h : 0.4,
      },
      instant,
    )
  }
  goto(p: Pick<Site, 'x' | 'y'>, distance = 25, pitch = 56, elevation = 0): void {
    this.set({x: p.x, y: p.y, distance, pitch, elevation})
  }
  overview(): void {
    this.set({pitch: 90, elevation: 0, distance: Math.max(685, 685 / this.camera.aspect), azimuth: 0})
  }
  resetNorth(): void {
    this.set({azimuth: 0, pitch: 90})
  }
  pan(dx: number, dy: number): void {
    const g = this.goal
    const f = frame(point(g.x, g.y), g.azimuth)
    const amount = (g.distance * 2 * Math.tan(20 * DEG)) / this.height
    const vx = -dx * amount,
      vy = (dy * amount) / Math.max(0.25, Math.sin(g.pitch * DEG))
    const direction = f.right.multiplyScalar(vx).addScaledVector(f.north, vy)
    const arc = direction.length() / RADIUS
    if (!arc) return
    const axis = f.up.cross(direction).normalize()
    this.target.premultiply(new Quaternion().setFromAxisAngle(axis, arc)).normalize()
    Object.assign(g, location(this.target))
  }
  orbit(dx: number, dy: number): void {
    this.set({azimuth: this.goal.azimuth + dx * 0.28, pitch: this.goal.pitch + dy * 0.26})
  }
  ray(x: number, y: number, cam = this.camera): Ray {
    const v = new Vector3((2 * x) / this.width - 1, 1 - (2 * y) / this.height, 0.5)
    return new Ray(cam.position.clone(), v.unproject(cam).sub(cam.position).normalize())
  }
  ground(ray: Ray, level = 0): Site | undefined {
    ground.radius = RADIUS + level * LAYER
    const hit = ray.intersectSphere(ground, new Vector3())
    return hit ? surface(hit, level) : undefined
  }
  /** 光标锚定缩放。每次滚轮从目标视角解算前后射线，触控板连续输入会叠加，越过地平线则只改距离。 */
  zoom(delta: number, x: number, y: number): void {
    const g = this.goal
    pose(this.helper, g)
    const old = this.ground(this.ray(x, y, this.helper), g.elevation)
    const distance = clamp(g.distance * Math.exp(clamp(delta * 0.00185, -0.45, 0.45)), 4.2, 1050)
    const pitch = distance > 100 ? Math.max(g.pitch, clamp((distance - 80) * 0.33, 0, 90)) : g.pitch
    this.set({distance, pitch})
    if (!old) return
    pose(this.helper, g)
    const after = this.ground(this.ray(x, y, this.helper), g.elevation)
    if (after) {
      this.target.premultiply(new Quaternion().setFromUnitVectors(normal(after), normal(old))).normalize()
      Object.assign(g, location(this.target))
    }
  }
  screen(worldPoint: Vector3): {x: number; y: number; visible: boolean} {
    const p = worldPoint.clone().project(this.camera)
    return {
      x: ((p.x + 1) * this.width) / 2,
      y: ((1 - p.y) * this.height) / 2,
      visible:
        p.z < 1 &&
        p.z > -1 &&
        Math.abs(p.x) < 1 &&
        Math.abs(p.y) < 1 &&
        this.camera.position.dot(worldPoint) > RADIUS * RADIUS,
    }
  }
  step(dt: number, dragging = false): boolean {
    const a = this.current,
      b = this.goal
    const diff =
      Math.abs(a.distance - b.distance) +
      Math.abs(a.elevation - b.elevation) +
      Math.abs(a.pitch - b.pitch) +
      this.rotation.angleTo(this.target) * RADIUS
    if (diff < 0.00001) return false
    const t = diff < 0.004 ? 1 : 1 - Math.exp(-dt * (dragging ? 54 : 16))
    this.rotation.slerp(this.target, t)
    a.distance += (b.distance - a.distance) * t
    a.pitch += (b.pitch - a.pitch) * t
    a.elevation += (b.elevation - a.elevation) * t
    Object.assign(a, t === 1 ? b : location(this.rotation))
    pose(this.camera, a)
    return true
  }
}

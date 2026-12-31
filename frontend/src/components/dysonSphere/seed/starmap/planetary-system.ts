// 文件职责：把单恒星系的轨道根数转换成三维行星位置、卫星参考系和戴森球包络。
// 使用：进入轨道视图时创建；着色器、投影拾取和二维降级使用同一份空间数据。
// 边界：所有轨道共用唯一的 AU 缩放比例，不改变相对半径；相位取种子快照，不虚构游戏时间。

import {Color, MathUtils, Quaternion, Vector3} from 'three'
import type {PlanetView} from '../../../../types/seed'
import {dysonRadiusAU, planetThemeColor} from '../../../../services/dysonSphere/seed-presentation'
import type {ChartStar} from './catalog'
import type {Orbit} from './orbit'

const UP = new Vector3(0, 1, 0)
const NODE = new Vector3(0, 0, 1)
export const SYSTEM_RADIUS = 3.2

export class ChartPlanet {
  readonly world = new Vector3()
  readonly screen = new Vector3()
  readonly rotation = new Quaternion()
  readonly color: Color
  readonly center: Vector3
  readonly orbitRadius: number
  depth = 0
  radius = 0
  visible = false

  constructor(readonly primary: ChartStar, readonly planet: PlanetView, host: ChartPlanet | undefined, scale: number) {
    this.color = new Color(planetThemeColor(planet.theme.id))
    this.center = host?.world ?? primary.world
    this.orbitRadius = Math.max(0, planet.orbitRadius) * scale
    const longitude = MathUtils.degToRad(planet.orbitLongitude)
    const inclination = MathUtils.degToRad(planet.orbitInclination)
    const phase = MathUtils.degToRad(planet.orbitPhase)
    // 先绕升交线倾斜轨道，再旋转升交点经度。卫星轨道以宿主公转平面为基准。
    this.rotation.setFromAxisAngle(UP, longitude).multiply(new Quaternion().setFromAxisAngle(NODE, inclination))
    if (host) this.rotation.premultiply(host.rotation)
    this.world.set(Math.cos(phase), 0, -Math.sin(phase)).applyQuaternion(this.rotation)
      .multiplyScalar(this.orbitRadius).add(this.center)
  }
}

export type ChartBody = ChartStar | ChartPlanet

/** 提供轮盘所用的恒星和行星快照，避免把 GPU 对象或可变投影传入 Vue。 */
export interface BodyInfo {
  readonly star: ChartStar['star']
  readonly planet: PlanetView | null
}

// =============== 局部星系尺度 ===============
// 说明：行星与卫星分两遍构建，行星数组顺序不是卫星索引。最外半径只用于主轨道取景，避免大包络挤小整片星系。
export class PlanetarySystem {
  readonly planets: ChartPlanet[] = []
  readonly dysonRadius: number

  constructor(readonly primary: ChartStar) {
    const {star} = primary
    const main = star.planets.filter(planet => planet.orbitAround === null)
    const outer = Math.max(.01, ...main.map(planet => planet.orbitRadius))
    const scale = SYSTEM_RADIUS / outer
    this.dysonRadius = dysonRadiusAU(star) * scale
    for (const planet of main) this.planets.push(new ChartPlanet(primary, planet, undefined, scale))
    for (const moon of star.planets) {
      if (moon.orbitAround === null) continue
      const host = this.planets.find(body => body.planet.index === moon.orbitAround)
      if (host) this.planets.push(new ChartPlanet(primary, moon, host, scale))
    }
  }

  project(orbit: Orbit): void {
    for (const planet of this.planets) {
      planet.depth = orbit.project(planet.world, planet.screen)
      const {x, y} = planet.screen
      planet.visible = planet.depth > orbit.camera.near && x >= 0 && y >= 0 && x <= orbit.width && y <= orbit.height
      const size = planet.planet.type === 'Gas' ? 6.6 : planet.planet.orbitAround === null ? 4.1 : 2.8
      planet.radius = size * MathUtils.clamp((13 / Math.max(.1, planet.depth)) ** .56, .64, 4.2)
    }
    this.planets.sort((a, b) => b.depth - a.depth)
  }

  pick(x: number, y: number): ChartBody | null {
    let best: ChartBody | null = null
    let distance = Infinity
    for (const node of [this.primary, ...this.planets]) {
      if (!node.visible) continue
      const d = Math.hypot(node.screen.x - x, node.screen.y - y)
      if (d < distance && d <= Math.max(16, node.radius + 3)) {
        best = node
        distance = d
      }
    }
    return best
  }
}

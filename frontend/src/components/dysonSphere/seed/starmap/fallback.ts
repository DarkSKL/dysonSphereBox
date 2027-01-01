// 文件职责：在 WebGL 不可用或上下文恢复期间，以二维画布保留星团定位与主要光谱差异。
// 使用：绘制与三维层相同的深度排序和投影，复用 SVG 标注、相机控制和拾取。
// 边界：不重建另一套物理模型，不将文字绘制到位图。降级星尘保持静止。

import {Vector3} from 'three'
import {mulberry32} from '../../../../packages/dyson-sphere/src/internal/utils'
import type {StarCatalog} from './catalog'
import type {Orbit} from './orbit'
import type {PlanetarySystem} from './planetary-system'
import type {StarmapProps} from './types'

export function drawFallback(canvas: HTMLCanvasElement, catalog: StarCatalog, orbit: Orbit,
  props: StarmapProps, ratio: number, system: PlanetarySystem | null): void {
  const ctx = canvas.getContext('2d')
  if (!ctx) return
  const {width, height} = orbit
  const dark = props.theme === 'dark'
  const w = Math.floor(width * ratio), h = Math.floor(height * ratio)
  if (canvas.width !== w || canvas.height !== h) {
    canvas.width = w
    canvas.height = h
  }
  ctx.setTransform(ratio, 0, 0, ratio, 0, 0)
  const mist = ctx.createRadialGradient(width * .5, height * .46, 0, width * .5, height * .46, width * .56)
  mist.addColorStop(0, dark ? '#04080e' : '#f5f3ee')
  mist.addColorStop(1, dark ? '#020408' : '#ebebeb')
  ctx.fillStyle = mist
  ctx.fillRect(0, 0, width, height)
  const random = mulberry32(427)
  ctx.fillStyle = dark ? '#b6d7ff' : '#324358'
  for (let i = 0; i < 1200; i++) {
    ctx.globalAlpha = random() * (dark ? .46 : .2)
    ctx.fillRect(random() * width, random() * height, 1, 1)
  }
  if (system) {
    // 二维降级仍采样完整的倾斜轨道，卫星和行星共用三维拾取坐标。
    const point = new Vector3()
    ctx.globalAlpha = .65
    ctx.strokeStyle = dark ? '#32808f' : '#458187'
    for (const body of system.planets) {
      ctx.beginPath()
      let connected = false
      for (let i = 0; i <= 160; i++) {
        const phase = i * Math.PI / 80
        point.set(Math.cos(phase), 0, Math.sin(phase)).applyQuaternion(body.rotation)
          .multiplyScalar(body.orbitRadius).add(body.center)
        if (orbit.project(point, point) <= orbit.camera.near) {
          connected = false
          continue
        }
        if (connected) ctx.lineTo(point.x, point.y)
        else ctx.moveTo(point.x, point.y)
        connected = true
      }
      ctx.stroke()
    }
    ctx.globalAlpha = 1
    for (const body of system.planets) {
      if (!body.visible) continue
      ctx.fillStyle = '#' + body.color.getHexString()
      ctx.beginPath()
      ctx.arc(body.screen.x, body.screen.y, body.radius, 0, Math.PI * 2)
      ctx.fill()
    }
  }
  for (const node of system ? [system.primary] : catalog.stars) {
    if (!node.visible) continue
    const {x, y} = node.screen, r = node.radius
    const hole = node.star.type === 'BlackHole'
    const tint = '#' + (dark ? node.dark : node.light).getHexString()
    ctx.save()
    ctx.translate(x, y)
    ctx.globalAlpha = system ? 1 : node.weight
    ctx.fillStyle = hole ? '#000' : dark ? '#fff' : tint
    ctx.strokeStyle = hole ? (dark ? '#ffb66d' : '#ad6026') : tint
    ctx.shadowBlur = r * ratio * 2.5
    ctx.shadowColor = tint
    ctx.beginPath()
    ctx.arc(0, 0, r, 0, Math.PI * 2)
    ctx.fill()
    ctx.stroke()
    if (hole) {
      ctx.beginPath()
      ctx.ellipse(0, 0, r * 2.8, r * .62, -.38, 0, Math.PI * 2)
      ctx.stroke()
    } else if (node.star.type === 'NeutronStar') {
      ctx.beginPath()
      ctx.moveTo(-r * 3, r * 9)
      ctx.lineTo(r * 3, -r * 9)
      ctx.stroke()
    }
    ctx.restore()
  }
  ctx.globalAlpha = 1
}

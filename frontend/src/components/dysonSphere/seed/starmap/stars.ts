// 文件职责：用同一批实例提交恒星光球、致密天体与其发光层。
// 使用：投影后按从远到近的顺序打包，每颗星独立提供光谱、视半径与高亮权重。
// 边界：实例上限取自实际星表，只有容量变化才分配新缓冲区，换种子时不重复编译着色器。

import {InstancedBufferAttribute, InstancedBufferGeometry, Mesh, PlaneGeometry, ShaderMaterial, Vector2} from 'three'
import type {StarType} from '../../../../types/seed'
import {applyPremultBlending} from '../../../../packages/dyson-sphere/src/internal/utils'
import type {ChartStar} from './catalog'
import type {PlanetarySystem} from './planetary-system'
import {stellarFragment, stellarVertex} from './stellar-shaders'

const typeIndex: Record<StarType, number> = {
  MainSeqStar: 0, GiantStar: 1, WhiteDwarf: 2, NeutronStar: 3, BlackHole: 4,
}

export class StarLayer {
  private readonly uniforms = {
    uViewport: {value: new Vector2(1, 1)},
    uDay: {value: 0},
    uTime: {value: 0},
  }
  private readonly material = applyPremultBlending(new ShaderMaterial({
    uniforms: this.uniforms,
    vertexShader: stellarVertex,
    fragmentShader: stellarFragment,
    depthTest: false,
  }))
  readonly mesh = new Mesh(new InstancedBufferGeometry(), this.material)
  private capacity = 0

  constructor() {
    this.mesh.frustumCulled = false
    this.mesh.renderOrder = 5
    this.mesh.geometry.instanceCount = 0
  }

  private reserve(count: number): void {
    this.capacity = count
    this.mesh.geometry.dispose()
    const geo = new InstancedBufferGeometry()
    const quad = new PlaneGeometry(2, 2)
    geo.setIndex(quad.index)
    geo.setAttribute('position', quad.attributes.position)
    for (const name of ['aWorld', 'aDisc', 'aDark', 'aLight']) {
      const size = name === 'aWorld' ? 3 : 4
      geo.setAttribute(name, new InstancedBufferAttribute(new Float32Array(count * size), size))
    }
    this.mesh.geometry = geo
  }

  update(stars: readonly ChartStar[], width: number, height: number, time: number, day: number, loading: boolean,
    system: PlanetarySystem | null, mix: number): void {
    if (stars.length > this.capacity) this.reserve(stars.length)
    this.mesh.visible = stars.length > 0
    if (!stars.length) return
    const geo = this.mesh.geometry
    // 推镜结束后其余天体完全淡出，只提交中心恒星，避免近裁面附近的大面积透明片元。
    const single = system && mix >= .72
    geo.instanceCount = single ? 1 : stars.length
    this.uniforms.uViewport.value.set(width, height)
    this.uniforms.uTime.value = time
    this.uniforms.uDay.value = day
    const {aWorld, aDisc, aDark, aLight} = geo.attributes
    for (let i = 0; i < geo.instanceCount; i++) {
      const item = single ? system.primary : stars[i]
      const {world, radius, weight, star, dark, light, spike} = item
      aWorld.setXYZ(i, world.x, world.y, world.z)
      const visibility = item === system?.primary ? 1 : weight * Math.max(0, 1 - mix * 1.4)
      aDisc.setXYZW(i, radius, visibility * (loading ? .78 : 1), typeIndex[star.type], star.luminosity)
      aDark.setXYZW(i, dark.r, dark.g, dark.b, spike)
      aLight.setXYZW(i, light.r, light.g, light.b, star.index * 2.4)
    }
    for (const attr of [aWorld, aDisc, aDark, aLight]) attr.needsUpdate = true
  }

  dispose(): void {
    this.mesh.geometry.dispose()
    this.material.dispose()
  }
}

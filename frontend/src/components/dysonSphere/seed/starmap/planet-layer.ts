// 文件职责：在恒星局部坐标中绘制倾斜轨道带、受光行星、气态巨星环和戴森球上限。
// 使用：进入恒星系后按行星快照建立网格，旋转和聚焦沿用星团相机；换系时销毁旧材质。
// 边界：轨道与包络线严格使用同一 AU 比例。球体用视半径保证可见性，不表达行星的实际体积。

import {DoubleSide, Group, Mesh, PlaneGeometry, ShaderMaterial, SphereGeometry, Vector3} from 'three'
import {NOISE} from '../../../../packages/dyson-sphere/src/internal/shaders'
import type {Orbit} from './orbit'
import type {ChartPlanet, PlanetarySystem} from './planetary-system'

// =============== 轨道带 ===============
// 说明：在每个轨道自己的平面内解析计算半径。外缘为像素级亮线，向内按二次曲线衰减；卫星带仍绕宿主倾斜。
const bandVertex = /* glsl */ `
varying vec2 vPlane;
void main() {
  vPlane = position.xy;
  gl_Position = projectionMatrix * modelViewMatrix * vec4(position.x, 0., position.y, 1.);
}
`

const bandFragment = /* glsl */ `
uniform float uDay;
uniform float uOpacity;
uniform float uRatio;
uniform float uKind;
varying vec2 vPlane;
void main() {
  float radius = length(vPlane);
  float dr = max(.0001, fwidth(radius) * uRatio);
  float rim = 1. - smoothstep(0., dr * 1.46, abs(radius - 1.));
  float falloff = smoothstep(.82, 1., radius) * (1. - smoothstep(1. - dr, 1. + dr, radius));
  float visibility = 1. - smoothstep(.08, .52, dr);
  vec3 ink = mix(vec3(.012,.28,.39), vec3(.016,.22,.23), uDay);
  vec3 edge = mix(vec3(.18,.57,.63), vec3(.014,.25,.26), uDay);
  float alpha = (.062 + .11 * uDay) * falloff + (.225 + .3 * uDay) * rim;
  vec3 color = mix(ink, edge, rim);
  if (uKind == 1.) {
    float angle = atan(vPlane.y, vPlane.x + .00001);
    float dash = smoothstep(-.14, .14, sin(104. * angle));
    alpha = (1. - smoothstep(0., dr * .76, abs(radius - 1.))) * dash * mix(.145,.38,uDay);
    color = mix(vec3(.79,.49,.12), vec3(.38,.19,.035), uDay);
  } else if (uKind == 2.) {
    alpha = .56 * falloff + .32 * rim;
    color = mix(vec3(.61,.69,.76), vec3(.08,.14,.17), uDay);
  }
  gl_FragColor = vec4(color, alpha * visibility * uOpacity);
}
`

// =============== 微型行星 ===============
// 说明：光照方向来自中心恒星。岩质表面用三维噪声表现海陆，气态巨星按纬度改变条带密度，背光侧保留微弱轮廓。
const planetVertex = /* glsl */ `
varying vec3 vNormal;
varying vec3 vLocal;
void main() {
  vNormal = normalMatrix * normal;
  vLocal = position;
  gl_Position = projectionMatrix * modelViewMatrix * vec4(position, 1.);
}
`
const planetFragment = /* glsl */ `
uniform vec3 uSurface;
uniform vec3 uSun;
uniform float uGas;
uniform float uDay;
uniform float uOpacity;
varying vec3 vNormal;
varying vec3 vLocal;
${NOISE}
void main() {
  vec3 n = normalize(vNormal);
  vec3 sun = mat3(viewMatrix) * uSun;
  float diffuse = smoothstep(-.24, .93, dot(n, sun));
  float detail = snoise(vLocal * 4.7);
  float bands = sin(31. * vLocal.y + detail * 1.6);
  float clouds = smoothstep(.02, .62, detail + .37 * snoise(vLocal * 10.));
  vec3 rock = mix(uSurface * .72, uSurface * 1.25 + vec3(.22,.25,.27), clouds);
  vec3 gas = mix(uSurface * .58, uSurface + vec3(.32,.24,.13), .52 + bands * .45);
  vec3 body = mix(rock, gas, uGas) * (.14 + .85 * diffuse);
  float limb = pow(1. - clamp(n.z, 0., 1.), 2.);
  body += mix(vec3(.15,.38,.54), vec3(.012,.09,.1), uDay) * limb;
  body *= 1. - .26 * uDay;
  gl_FragColor = vec4(body, uOpacity);
}
`

interface PlanetMesh {
  node: ChartPlanet
  sphere: Mesh<SphereGeometry, ShaderMaterial>
  ring?: Mesh<PlaneGeometry, ShaderMaterial>
}

export class PlanetLayer {
  readonly group = new Group()
  private readonly disc = new PlaneGeometry(2.42, 2.42)
  private readonly globe = new SphereGeometry(1, 32, 20)
  private readonly shared = {uOpacity: {value: 0}, uDay: {value: 0}, uRatio: {value: 1}}
  private readonly bodies: PlanetMesh[] = []
  private readonly materials: ShaderMaterial[] = []
  private dyson?: Mesh<PlaneGeometry, ShaderMaterial>
  private system: PlanetarySystem | null = null

  private band(center: Vector3, radius: number, kind: 0 | 1 | 2): Mesh<PlaneGeometry, ShaderMaterial> {
    const material = new ShaderMaterial({
      uniforms: {...this.shared, uKind: {value: kind}},
      vertexShader: bandVertex, fragmentShader: bandFragment,
      transparent: true, side: DoubleSide, forceSinglePass: true, depthWrite: false,
    })
    this.materials.push(material)
    const mesh = new Mesh(this.disc, material)
    mesh.position.copy(center)
    mesh.scale.setScalar(radius)
    mesh.renderOrder = kind === 2 ? 8 : -2
    this.group.add(mesh)
    return mesh
  }

  private build(system: PlanetarySystem): void {
    for (const node of system.planets) {
      this.band(node.center, node.orbitRadius, 0).quaternion.copy(node.rotation)
      const gas = node.planet.type === 'Gas'
      const material = new ShaderMaterial({
        uniforms: {
          ...this.shared, uSurface: {value: node.color}, uGas: {value: Number(gas)},
          uSun: {value: new Vector3().subVectors(system.primary.world, node.world).normalize()},
        },
        vertexShader: planetVertex, fragmentShader: planetFragment, transparent: true,
      })
      this.materials.push(material)
      const sphere = new Mesh(this.globe, material)
      sphere.position.copy(node.world)
      sphere.quaternion.copy(node.rotation)
      sphere.rotateZ(node.planet.obliquity * Math.PI / 180)
      this.group.add(sphere)
      const ring = gas ? this.band(node.world, 1, 2) : undefined
      if (ring) {
        ring.quaternion.copy(sphere.quaternion)
        ring.rotateX(.47)
      }
      this.bodies.push({node, sphere, ring})
    }
    if (system.dysonRadius > 0 && system.planets.length) this.dyson = this.band(system.primary.world, system.dysonRadius, 1)
  }

  update(system: PlanetarySystem | null, orbit: Orbit, day: number, ratio: number, showLinks: boolean): void {
    if (system !== this.system) {
      this.clear()
      this.system = system
      if (system) this.build(system)
    }
    if (!system) return
    if (this.dyson) this.dyson.visible = showLinks
    this.shared.uDay.value = day
    this.shared.uRatio.value = ratio
    this.shared.uOpacity.value = Math.min(1, Math.max(0, (orbit.systemMix - .48) * 1.93))
    for (const {sphere, node, ring} of this.bodies) {
      const scale = Math.max(.0001, node.depth) * node.radius / orbit.focal
      sphere.scale.setScalar(scale)
      sphere.renderOrder = node.depth < system.primary.depth ? 7 : 3
      ring?.scale.setScalar(scale * 1.83)
    }
  }

  private clear(): void {
    this.group.clear()
    this.dyson = undefined
    for (const material of this.materials) material.dispose()
    this.materials.length = this.bodies.length = 0
  }

  dispose(): void {
    this.clear()
    this.globe.dispose()
    this.disc.dispose()
  }
}

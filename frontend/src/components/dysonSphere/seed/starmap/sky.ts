// 文件职责：生成与主题同步的星云雾带、分层远景星尘以及银道面测绘刻度。
// 使用：场景初始化时创建一次，通过相机姿态和时钟更新视差、扫描波与日夜浓度。
// 边界：全部图案由确定性噪声或解析几何生成，无外部纹理。无星系时隐藏测绘平面，保留星空。

import {
  BufferAttribute, BufferGeometry, Color, DoubleSide, Group, Mesh, PlaneGeometry,
  Points, ShaderMaterial, Vector2,
} from 'three'
import {HASH} from '../../../../packages/dyson-sphere/src/internal/shaders'
import {mulberry32} from '../../../../packages/dyson-sphere/src/internal/utils'
import type {Orbit} from './orbit'
import type {StarmapProps} from './types'

// =============== 深空雾带 ===============
// 说明：全景只保留接近黑色的冷色环境光和细尘。浅色中心略偏暖，边缘回到外壳灰色。
const cloudVertex = /* glsl */ `
uniform vec3 uNight;
uniform vec3 uPaper;
uniform float uDay;
uniform float uAspect;
uniform vec2 uDrift;
varying vec3 vColor;
void main() {
  vec2 p = (uv - .5) * vec2(uAspect, 1.) + uDrift;
  float central = 1. - smoothstep(.03, .56, length(p));
  vec3 night = uNight + vec3(.0002, .00043, .00081) * central;
  vec3 paper = uPaper + vec3(.066, .057, .038) * central;
  vColor = mix(night, paper, uDay);
  gl_Position = vec4(position.xy, .999, 1.);
}
`

const cloudFragment = /* glsl */ `
uniform float uDay;
varying vec3 vColor;
${HASH}
void main() {
  float dither = (hash12(gl_FragCoord.xy) - .5) * mix(.00029, .006, uDay);
  gl_FragColor = vec4(vColor + dither, 1.);
}
`

// =============== 远景微尘 ===============
// 说明：恒定种子布置三层稀疏星壳，镜头平移时按壳层距离产生极轻视差，避免与可点选恒星混淆。
const dustVertex = /* glsl */ `
attribute vec2 aDust;
uniform float uRatio;
uniform float uTime;
varying float vIntensity;
varying float vTint;
void main() {
  vec3 p = position - cameraPosition * .13;
  gl_Position = projectionMatrix * vec4(mat3(viewMatrix) * p, 1.);
  gl_PointSize = max(1., uRatio * aDust.x);
  vIntensity = (.33 + .67 * aDust.x * .29) * (1. + .11 * sin(aDust.y * 145. + uTime * .68));
  vTint = aDust.y;
}
`
const dustFragment = /* glsl */ `
uniform float uDay;
varying float vIntensity;
varying float vTint;
void main() {
  vec2 q = gl_PointCoord * 2. - 1.;
  float alpha = exp(-3.4 * dot(q,q)) * vIntensity * vIntensity;
  vec3 night = mix(vec3(.28,.43,.72), vec3(.69,.72,.85), smoothstep(.64, 1., vTint));
  gl_FragColor = vec4(mix(night, vec3(.12,.13,.14), uDay), alpha * mix(.42,.34,uDay));
}
`

function dustField(): BufferGeometry {
  const count = 30600, random = mulberry32(4179)
  const positions = new Float32Array(count * 3)
  const dust = new Float32Array(count * 2)
  for (let i = 0; i < count; i++) {
    const y = 2 * random() - 1, angle = Math.PI * 2 * random()
    const r = [380, 620, 970][i % 3], xz = Math.sqrt(1 - y * y) * r
    positions.set([Math.cos(angle) * xz, y * r, Math.sin(angle) * xz], i * 3)
    dust.set([.72 + 2.36 * random() ** 5, random()], i * 2)
  }
  const geo = new BufferGeometry()
  geo.setAttribute('position', new BufferAttribute(positions, 3))
  geo.setAttribute('aDust', new BufferAttribute(dust, 2))
  return geo
}

// =============== 银道面测距 ===============
// 说明：在世界坐标 y=0 上投射一光年方格，按世界半径渐隐。每条轴线独立抗锯齿，侧视时淡出投影过密的格线。
const gridVertex = /* glsl */ `
varying vec2 vPlane;
void main() {
  vPlane = position.xy;
  gl_Position = projectionMatrix * modelViewMatrix * vec4(position.x, 0., position.y, 1.);
}
`
const gridFragment = /* glsl */ `
uniform float uDay;
uniform float uRatio;
uniform vec2 uScan;
uniform float uGrid;
varying vec2 vPlane;
void main() {
  vec2 pixels = max(fwidth(vPlane), vec2(.0001));
  vec2 cell = abs(fract(vPlane + .5) - .5);
  vec2 line = 1. - smoothstep(vec2(0.), pixels * .97 * uRatio, cell);
  line *= 1. - smoothstep(vec2(.082), vec2(.24), pixels);
  float r = length(vPlane);
  float falloff = 1. - smoothstep(12., 51., r);
  float grid = max(line.x, line.y) * falloff;
  float waveDist = abs(r - uScan.x);
  float wave = 1. - smoothstep(0., max(.0001,fwidth(r)) * 1.3 * uRatio, waveDist);
  wave = (wave + .08 * exp(-waveDist * 2.5)) * uScan.y;
  vec3 ink = mix(vec3(.105,.178,.29), vec3(.11,.14,.17), uDay);
  vec3 pulse = mix(vec3(.06,.54,.79), vec3(.024,.24,.31), uDay);
  float alpha = grid * mix(.078,.185,uDay) + wave * mix(.15,.38,uDay);
  gl_FragColor = vec4(mix(ink, pulse, min(1.,wave)), alpha * uGrid);
}
`

export class SkyLayer {
  readonly group = new Group()
  private readonly uniforms = {
    uNight: {value: new Color('#020408')}, uPaper: {value: new Color('#ebebeb')},
    uDay: {value: 0}, uGrid: {value: 1}, uTime: {value: 0}, uRatio: {value: 1}, uAspect: {value: 1},
    uScan: {value: new Vector2()}, uDrift: {value: new Vector2()},
  }
  private readonly clouds = new Mesh(new PlaneGeometry(2, 2, 42, 28), new ShaderMaterial({
    uniforms: this.uniforms, vertexShader: cloudVertex, fragmentShader: cloudFragment,
    depthTest: false, depthWrite: false,
  }))
  private readonly dust = new Points(dustField(), new ShaderMaterial({
    uniforms: this.uniforms, vertexShader: dustVertex, fragmentShader: dustFragment,
    transparent: true, depthTest: false, depthWrite: false,
  }))
  private readonly grid = new Mesh(new PlaneGeometry(110, 110), new ShaderMaterial({
    uniforms: this.uniforms, vertexShader: gridVertex, fragmentShader: gridFragment,
    transparent: true, depthTest: false, depthWrite: false, side: DoubleSide, forceSinglePass: true,
  }))

  constructor() {
    this.clouds.frustumCulled = this.dust.frustumCulled = this.grid.frustumCulled = false
    this.clouds.renderOrder = -30
    this.dust.renderOrder = -20
    this.grid.renderOrder = -10
    this.group.add(this.clouds, this.dust, this.grid)
  }

  update(orbit: Orbit, props: StarmapProps, ratio: number, time: number, day: number, wheelMix: number): void {
    const u = this.uniforms, view = orbit.camera.matrixWorld.elements
    u.uDay.value = day
    u.uTime.value = time
    u.uAspect.value = orbit.width / orbit.height
    u.uRatio.value = ratio
    u.uDrift.value.set(view[8] * .09 + Math.sin(time * .011) * .026, view[9] * .074)
    u.uGrid.value = (1 - .91 * wheelMix) * (1 - orbit.systemMix) * Math.min(1, Math.max(0, (orbit.distance - 13) / 17))
    this.grid.visible = !!props.galaxy && u.uGrid.value > 0
    const phase = props.reducedMotion ? .55 : (time * .19) % 1
    u.uScan.value.set(phase * 34, props.scanning ? (props.reducedMotion ? .24 : Math.sin(phase * Math.PI)) : 0)
  }

  dispose(): void {
    for (const mesh of [this.clouds, this.dust, this.grid]) {
      mesh.geometry.dispose()
      mesh.material.dispose()
    }
  }
}

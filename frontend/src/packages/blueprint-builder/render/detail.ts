import * as T from 'three'
import {embeddedAssets} from '../resource'
import type {DetailRequest, DetailResult} from '../../algorithm-viz/src/render/model-detail'
import type {OcclusionRequest} from '../../algorithm-viz/src/render/model-occlusion'
import type {ModelEntry} from '../../algorithm-viz/src/render/models'

// =============== 中景网格与远景多角度图集 ===============
// 中景复用盒子的减面线程，不修改原模型和拾取体。密集工厂的远景在本机把同一模型从多个角度绘制到纹理。
// 图集带正交深度，绘制时写回当前透视相机深度，保留传送带、建筑与球面的相互遮挡。
interface Variant {
  geo: T.BufferGeometry
  triangles: number
}
interface Sheet {
  buffer: T.WebGLRenderTarget
  paint: T.ShaderMaterial
}
const columns = 12,
  rows = 5
const circle = Math.PI * 2
function bake(renderer: T.WebGLRenderer, geometry: T.BufferGeometry, paint: T.Material[], pixels: number): Sheet {
  const {center, radius} = geometry.boundingSphere!
  const r = radius * 1.045
  const width = columns * pixels,
    height = rows * pixels
  const buffer = new T.WebGLRenderTarget(width, height, {depthTexture: new T.DepthTexture(width, height)})
  const camera = new T.OrthographicCamera(-r * columns, r * columns, r * rows, -r * rows, r, 3 * r)
  camera.position.z = 2 * r
  const grid = new T.Scene()
  const sun = new T.DirectionalLight(0xffecd8, 1.86)
  sun.position.set(-3, 7, 4)
  grid.add(sun, new T.AmbientLight(0xe7f2ff, 1.29))
  const copies = new T.InstancedMesh(geometry, paint, columns * rows)
  copies.frustumCulled = false
  for (let y = 0; y < rows; y++) {
    const pitch = ((Math.PI / 2) * y) / (rows - 1)
    for (let x = 0; x < columns; x++) {
      const a = (circle * x) / columns
      const back = new T.Vector3(Math.sin(a) * Math.cos(pitch), Math.sin(pitch), Math.cos(a) * Math.cos(pitch))
      const right = new T.Vector3(Math.cos(a), 0, -Math.sin(a))
      const up = new T.Vector3().crossVectors(back, right)
      const m = new T.Matrix4().makeBasis(right, up, back).transpose()
      const t = center.clone().applyMatrix4(m).negate()
      t.x += (2 * x + 1 - columns) * r
      t.y += (2 * y + 1 - rows) * r
      copies.setMatrixAt(y * columns + x, m.setPosition(t))
    }
  }
  grid.add(copies)
  const target = renderer.getRenderTarget()
  const color = renderer.getClearColor(new T.Color())
  const alpha = renderer.getClearAlpha()
  const shadow = renderer.shadowMap.enabled
  try {
    renderer.shadowMap.enabled = false
    renderer.setRenderTarget(buffer)
    renderer.setClearColor(0, 0)
    renderer.render(grid, camera)
  } finally {
    renderer.setClearColor(color, alpha)
    renderer.setRenderTarget(target)
    renderer.shadowMap.enabled = shadow
    copies.dispose()
  }
  const shader = new T.ShaderMaterial({
    uniforms: {
      surfaceMap: {value: buffer.texture},
      depthMap: {value: buffer.depthTexture},
      origin: {value: center},
      radius: {value: r},
      layoutSize: {value: new T.Vector2(columns, rows)},
    },
    vertexShader: `
      attribute vec3 basisX;
      uniform vec3 origin;
      uniform vec2 layoutSize;
      uniform float radius;
      varying vec2 atlas;
      varying vec2 clipBase;
      varying vec2 clipSlope;
      void main(){
        float s=length(basisX);
        vec3 axisY=normalize(position);
        mat3 axes=mat3(basisX/s,axisY,cross(basisX,axisY)/s);
        vec3 c=position+axes*(origin*s);
        vec3 eye=normalize(cameraPosition-c);
        vec3 v=eye*axes;
        float theta=atan(v.x,v.z+.000001);
        float x=floor(theta*layoutSize.x/6.2831853+.5);
        float y=floor(asin(clamp(v.y,0.,1.))*(layoutSize.y-1.)/1.57079633+.5);
        atlas=(vec2(mod(x,layoutSize.x),y)+uv)/layoutSize;
        float yaw=x*6.2831853/layoutSize.x;
        vec3 up=normalize(cross(eye,axes*vec3(cos(yaw),0.,-sin(yaw))));
        vec3 right=cross(up,eye);
        vec2 corner=2.*uv-1.;
        vec3 point=c+radius*s*(corner.x*right+corner.y*up);
        gl_Position=projectionMatrix*viewMatrix*vec4(point,1.);
        clipBase=gl_Position.zw;
        clipSlope=(projectionMatrix*viewMatrix*vec4(eye*s*radius,0.)).zw;
      }`,
    fragmentShader: `
      uniform sampler2D surfaceMap;
      uniform sampler2D depthMap;
      varying vec2 atlas;
      varying vec2 clipBase;
      varying vec2 clipSlope;
      void main(){
        vec4 pixel=texture2D(surfaceMap,atlas);
        float d=texture2D(depthMap,atlas).r;
        if (pixel.a<.36 || d>=.99999) discard;
        vec2 clip=clipBase+(1.-2.*d)*clipSlope;
        gl_FragDepth=.5+.5*clip.x/clip.y;
        gl_FragColor=vec4(pixel.rgb/max(pixel.a,.62),1.);
        #include <colorspace_fragment>
      }`,
  })
  return {buffer, paint: shader}
}

export class ModelVariants {
  private readonly pending = new Map<number, ModelEntry>()
  private readonly requested = new Set<string>()
  private readonly shaded = new WeakSet<T.BufferGeometry>()
  private readonly reduced = new Map<string, Variant>()
  private readonly sheets = new Map<string, Sheet>()
  private worker?: Worker
  private last = 0
  private timer = 0
  private failed = false
  onSettled?: () => void
  constructor(private renderer: T.WebGLRenderer) {}
  /** 按包围球分配每个方向的分辨率。物流塔在远处仍有较大的投影，不能同小型设备共用像素密度。
   * 每个型号只生成一次，避免混合工厂超出固定的图集数量后整批退回原始网格。 */
  sheet(entry: ModelEntry, paint: T.Material[]): T.ShaderMaterial | undefined {
    const key = entry.key + '/' + paint[0].uuid
    let sheet = this.sheets.get(key)
    if (!sheet && entry.geometry?.boundingSphere) {
      const geometry = entry.geometry
      const radius = entry.geometry.boundingSphere.radius
      const pixels = radius > 10 ? 112 : radius > 6 ? 64 : radius > 3 ? 40 : 32
      this.sheets.set(key, (sheet = bake(this.renderer, geometry, paint, pixels)))
    }
    return sheet?.paint
  }
  simplified(entry: ModelEntry): Variant | undefined {
    const {key, geometry} = entry
    const result = this.reduced.get(key)
    if (result || this.failed || this.requested.has(key) || !geometry?.index || geometry.index.count < 1200)
      return result
    this.requested.add(key)
    this.request(entry, false)
    return
  }
  /** 仅在打开增强、近处可见时请求。跳过网格持续变形的无线塔，避免展开时重复烘焙。 */
  shade(entry: ModelEntry): void {
    const geo = entry.geometry
    if (!geo?.index || this.failed || this.shaded.has(geo) || entry.key === 'charging-pole') return
    this.shaded.add(geo)
    this.request(entry, true)
  }
  private request(entry: ModelEntry, shading: boolean): void {
    const geometry = entry.geometry
    if (!geometry?.index) return
    try {
      window.clearTimeout(this.timer)
      if (!this.worker) {
        const thread = embeddedAssets
          ? new Worker(embeddedAssets.detail, {type: 'module'})
          : new Worker(new URL('../../algorithm-viz/src/render/model-detail.worker.ts', import.meta.url), {
              type: 'module',
            })
        this.worker = thread
        thread.onerror = thread.onmessageerror = () => {
          this.failed = true
          this.stop()
        }
        thread.onmessage = ({data}: MessageEvent<DetailResult & {cavity?: Uint8Array}>) => {
          const model = this.pending.get(data.id)
          this.pending.delete(data.id)
          if (!this.pending.size) this.timer = window.setTimeout(() => this.stop(), 2000)
          if (!model?.geometry) return
          if (data.cavity) {
            const attr = model.geometry.getAttribute('cavity')
            if (attr && attr.count === data.cavity.length) {
              attr.array.set(data.cavity)
              attr.needsUpdate = true
              this.onSettled?.()
            }
            return
          }
          if (!data.indices || !data.groups) return
          const base = model.geometry,
            geo = new T.BufferGeometry()
          if (!base.hasAttribute('normal')) base.computeVertexNormals()
          for (const key of ['position', 'normal', 'uv', 'casing', 'cavity'])
            if (base.hasAttribute(key)) geo.setAttribute(key, base.getAttribute(key))
          geo.setIndex(new T.BufferAttribute(data.indices, 1))
          geo.groups = data.groups
          geo.boundingSphere = base.boundingSphere
          geo.boundingBox = base.boundingBox
          const triangles = geo.groups.reduce((n, g) => n + g.count, 0) / 3
          this.reduced.set(model.key, {geo, triangles})
          this.onSettled?.()
        }
      }
      const id = ++this.last
      this.pending.set(id, entry)
      const mesh = {
        id,
        indices: geometry.index.array as Uint16Array | Uint32Array,
        positions: geometry.getAttribute('position').array as Float32Array,
      }
      if (shading) {
        this.worker.postMessage({
          ...mesh,
          groups: geometry.groups.filter((g) => entry.parts[g.materialIndex ?? 0]?.kind === 'solid'),
          normals: geometry.getAttribute('normal').array as Float32Array,
        } satisfies OcclusionRequest)
      } else {
        this.worker.postMessage({
          ...mesh,
          groups: geometry.groups,
          uv: geometry.getAttribute('uv').array as Float32Array,
        } satisfies DetailRequest)
      }
    } catch {
      this.failed = true
      this.stop()
    }
    return
  }
  private stop(): void {
    window.clearTimeout(this.timer)
    this.worker?.terminate()
    this.worker = undefined
    this.pending.clear()
  }
  clearSheets(): void {
    for (const {buffer, paint} of this.sheets.values()) {
      buffer.dispose()
      paint.dispose()
    }
    this.sheets.clear()
  }
  dispose(): void {
    this.stop()
    this.clearSheets()
    for (const v of this.reduced.values()) v.geo.dispose()
    this.reduced.clear()
  }
}

import * as T from 'three'
import {itemAtlas} from '../resource'
import {portItem} from '../logistics'
import {distinctFormula, info, isArm, isBelt} from '../catalog'
import {recipeOf} from '../production'
import {clamp, world} from '../planet'
import type {Entity} from '../types'
import type {PlanetRig} from '../camera'
import {heightOf, signHeight} from './entities'
import type {Palette} from './palette'

// =============== 配方、带标与过滤物品 ===============
// 实录 60.8、82.45 和 108.3 秒，建筑上方是完整配方图标，缺电时交替显示警报。
// 传送带与分拣器仍用小型圆标。每个标记只写一个顶点，全部标记一次提交。
const position = new T.Vector3()
const atlasSize = 1472
export class MaterialMarkers {
  private readonly material = new T.ShaderMaterial({
    transparent: true,
    depthTest: false,
    depthWrite: false,
    uniforms: {atlas: {value: null}, pixelRatio: {value: 1}},
    vertexShader: `
      attribute vec4 cell;
      varying float recipe;
      uniform float pixelRatio;
      varying vec2 tile;
      void main(){
        gl_Position=projectionMatrix*modelViewMatrix*vec4(position,1.);
        recipe=cell.w;
        gl_PointSize=cell.z*pixelRatio;
        tile=cell.xy;
      }`,
    fragmentShader: `
      uniform sampler2D atlas;
      varying float recipe;
      varying vec2 tile;
      void main(){
        vec2 uv=gl_PointCoord;
        if(recipe>0.){
          vec2 at=tile+clamp(uv,.008,.992)*(64./1472.);
          vec4 icon=texture2D(atlas,vec2(at.x,1.-at.y));
          if(recipe>1.){
            vec2 xy=uv-vec2(.84,.16);
            float d=length(xy),aa=max(.005,fwidth(d)*.58);
            float line=1.-smoothstep(.012,.012+aa,max(abs(xy.x)-.06,abs(xy.y)));
            vec3 ink=mix(vec3(1.,.69,.015),vec3(1.),line);
            icon=mix(icon,vec4(ink,1.),1.-smoothstep(.097-aa,.097+aa,d));
          }
          gl_FragColor=icon;
        }else{
          float r=length(uv-.5);
          if (r>.5) discard;
          vec2 at=tile+clamp((uv-.5)*1.13+.5,.01,.99)*(64./1472.);
          vec4 icon=texture2D(atlas,vec2(at.x,1.-at.y));
          vec3 tint=mix(vec3(.002,.018,.036),vec3(.17,.77,.92),smoothstep(.419,.455,r));
          vec3 col=mix(tint,icon.rgb,icon.a);
          gl_FragColor=vec4(col,(1.-smoothstep(.452,.50,r))*(.84+.16*icon.a));
        }
        #include <colorspace_fragment>
      }`,
  })
  readonly points = new T.Points(new T.BufferGeometry(), this.material)
  private map?: T.Texture
  private loaded = false
  private count = 0
  private limit = 0
  private centers = new T.BufferAttribute(new Float32Array(), 3)
  private tiles = new T.BufferAttribute(new Float32Array(), 4)
  constructor(private invalidate: () => void) {
    this.points.frustumCulled = false
    this.points.visible = false
    this.points.renderOrder = 8
  }
  begin(): void {
    this.points.visible = false
    this.count = 0
  }
  private reserve(): void {
    const limit = Math.max(128, this.limit * 2)
    const a = new T.BufferAttribute(new Float32Array(limit * 3), 3).setUsage(T.DynamicDrawUsage)
    const b = new T.BufferAttribute(new Float32Array(limit * 4), 4).setUsage(T.DynamicDrawUsage)
    a.copyArray(this.centers.array)
    b.copyArray(this.tiles.array)
    this.points.geometry.dispose()
    this.points.geometry = new T.BufferGeometry().setAttribute('position', a).setAttribute('cell', b)
    this.limit = limit
    this.centers = a
    this.tiles = b
  }
  add(
    n: Entity,
    rig: PlanetRig,
    products: boolean,
    art: Palette,
    nodes: ReadonlyMap<number, Entity>,
    waiting = false,
  ): void {
    const lane = isBelt(n),
      sorter = isArm(n)
    const formula = products && !lane && !sorter && n.item !== 2030 && !n.filter ? recipeOf(n) : undefined
    const id = lane
      ? n.params[0] || portItem(n, nodes)
      : sorter
        ? n.filter
        : n.item === 2030
          ? n.params[14]
          : n.filter || formula?.outputs[0]?.id
    if (!id || this.count >= 1024) return
    const icon = (formula && distinctFormula(formula.id)?.icon) ?? info(id).icon
    if (!icon) return
    world(
      n,
      formula ? signHeight(n) : lane ? 0.58 : sorter ? 1.46 : heightOf(n, art) + Math.max(0.37, 16 * rig.pixel),
      position,
    )
    if (!rig.screen(position).visible) return
    if (this.count === this.limit) this.reserve()
    const i = this.count++
    this.centers.setXYZ(i, position.x, position.y, position.z)
    const size = formula ? clamp(1.75 / rig.pixel, 17, 128) : lane ? 18 : sorter ? 20 : 29
    this.tiles.setXYZW(
      i,
      icon.x / atlasSize,
      icon.y / atlasSize,
      size,
      formula ? (waiting && formula.inputs.length ? 2 : 1) : 0,
    )
  }
  flush(ratio: number): void {
    this.points.visible = this.count > 0 && this.loaded
    if (!this.count) return
    if (!this.map) {
      this.map = new T.TextureLoader().load(itemAtlas, (texture) => {
        if (texture !== this.map) return
        texture.colorSpace = T.SRGBColorSpace
        this.material.uniforms.atlas.value = texture
        this.loaded = true
        this.points.visible = this.count > 0
        this.invalidate()
      })
    }
    this.material.uniforms.pixelRatio.value = ratio
    for (const data of [this.centers, this.tiles]) {
      data.clearUpdateRanges()
      data.addUpdateRange(0, this.count * data.itemSize)
      data.needsUpdate = true
    }
    this.points.geometry.setDrawRange(0, this.count)
  }
  dispose(): void {
    this.points.geometry.dispose()
    this.material.dispose()
    this.map?.dispose()
    this.map = undefined
  }
}

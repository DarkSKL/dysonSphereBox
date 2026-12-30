import * as T from 'three'
import {frame, RADIUS, ringTable, world} from '../planet'
import type {Settings, Site} from '../types'
import {atmosphere, bakeLandscape, landscapeShader, starField} from './landscape'
import {foundationMap, foundationShader} from './foundation'

// =============== 施工球面、全球经纬网和定向光 ===============
// 同一张分段表传给片元着色器与坐标吸附。网格按屏幕导数抗锯齿，视距拉远时逐级隐藏细线，避免球面重叠图元。
// 地表和贴地带面共享投影，跨过纬线收束区时，两处网格使用相同的经线密度。
export const gridShader = `        uniform vec3 gridInk;
        uniform float longitudeCells[50];
        float rule(float v,float fw,float s){
          float d=abs(fract(v+.5)-.5)/max(.000005,fw);
          return (1.-smoothstep(s-.43,s+.46,d))*(1.-smoothstep(.19,.6,fw));
        }
`
export const gridPosition = `        vec2 p=vec2(atan(n.x,n.y),atan(-n.z,length(n.xy))) * 159.1549431;
        float band=clamp(floor((abs(p.y)-.5)/5.),0.,49.);
        float density=longitudeCells[int(band)]*.001;
        // 直接对经度求导会在 ±180° 跳变，使用单位法线在经线切向上的变化率。
        vec2 east=vec2(n.y,-n.x);
        vec2 dx=vec2(dot(dFdx(n.xy),east),dot(dFdy(n.xy),east));
        vec2 fw=vec2(159.1549431*density*length(dx)/max(.000001,dot(n.xy,n.xy)),length(vec2(dFdx(p.y),dFdy(p.y))));
        fw=max(fw,vec2(.000005));
        p.x*=density;
        float minor=max(rule(p.x,fw.x,.59),rule(p.y,fw.y,.59));
`
export class PlanetSurface {
  readonly grid = {value: 1}
  private readonly overview = {value: 0}
  private readonly clouds = {value: 1}
  private readonly landscape = {value: 0}
  private readonly sunward = {value: new T.Vector3()}
  private readonly relief = {value: null as T.Texture | null}
  readonly night = {value: 0}
  readonly eyeDistance = {value: 0}
  private readonly details = {value: 1}
  private readonly panels = {value: foundationMap()}
  private readonly sky = atmosphere({
    sunward: this.sunward,
    landscape: this.landscape,
    relief: this.relief,
    nightMode: this.night,
    overview: this.overview,
  })
  private atlas?: T.WebGLRenderTarget
  readonly lamp = {value: new T.Vector3()}
  readonly tint = {value: new T.Color(0x58b67d)}
  private readonly color = new T.MeshLambertMaterial({color: 0xcbd1d9})
  private readonly sphere = new T.Mesh(new T.SphereGeometry(RADIUS, 192, 112), this.color)
  private readonly stars = starField(this.landscape)
  private readonly key = new T.DirectionalLight(0xffedcf, 2.02)
  private readonly rim = new T.DirectionalLight(0xa5d6ff, 0.8)
  private readonly ambient = new T.AmbientLight(0xe5efff, 1.05)
  private last = new T.Vector3(10000, 0, 0)
  private readonly sunTint = new T.Color(0xfff5e4)
  private readonly spaceTint = new T.Color(0xb1d7ff)
  private readonly direction = new T.Vector3()
  constructor(
    private readonly scene: T.Scene,
    private readonly renderer: T.WebGLRenderer,
  ) {
    scene.background = new T.Color(0x020719)
    this.color.onBeforeCompile = (shader) => {
      Object.assign(shader.uniforms, {
        clouds: this.clouds,
        panels: this.panels,
        details: this.details,
        eyeDistance: this.eyeDistance,
        sunward: this.sunward,
        relief: this.relief,
        landscape: this.landscape,
        lampFocus: this.lamp,
        nightMode: this.night,
        overview: this.overview,
        gridActive: this.grid,
        gridInk: this.tint,
        longitudeCells: {value: ringTable},
      })
      shader.vertexShader =
        'varying vec3 vSurface;\n' +
        shader.vertexShader.replace('#include <begin_vertex>', '#include <begin_vertex>\n vSurface=position;')
      shader.fragmentShader =
        `
        varying vec3 vSurface;
        uniform float gridActive;
        uniform float overview;
        uniform float nightMode;
        uniform vec3 lampFocus;
        ${gridShader}
        ${foundationShader}
        ${landscapeShader}
      ` +
        shader.fragmentShader.replace(
          '#include <color_fragment>',
          `
        #include <color_fragment>
        // 白模三角面位于理想球面内。沿光线补上弦高，网格交点才与 PlanetRig.ground 的射线落点一致。
        // 从面片出发只解很小的正根，避免近景和低视角下相减丢失精度。
        vec3 sight=normalize(cameraPosition-vSurface);
        float sag=max(0.,${RADIUS * RADIUS}-dot(vSurface,vSurface));
        float along=max(dot(vSurface,sight),0.);
        float correction=sag/max(.001,sqrt(along*along+sag)+along);
        vec3 hitSurface=vSurface+sight*correction;
        vec3 n=normalize(hitSurface);
        if(landscape>=1.){
          gl_FragColor=vec4(globe(n,sight,getShadowMask())+atlasGrid(n,dot(n,sight)),1.);
          #include <colorspace_fragment>
          return;
        }
        ${gridPosition}
        float edge=1.-max(0.,dot(n,sight));
        vec3 delta=hitSurface-lampFocus;
        float radius2=dot(delta,delta);
        float panel=plate(p,fw,dx,159.1549431*density/max(.000001,dot(n.xy,n.xy)));
        float lineAlpha=gridActive*(1.-smoothstep(.72,.975,edge))*(1.-overview);
        float seam=rule((abs(p.y)-.5)/5.,fw.y*.2,.76)*step(1.,band)*(1.-step(2.5,mod(abs(p.y)-.5,5.)));
        float transition=step(.01,abs(longitudeCells[int(band)]-longitudeCells[max(0,int(band)-1)]));
        float shade=getShadowMask();
        vec3 night=vec3(0.);
        if(nightMode>0. && overview<1.){
          vec3 floorLight=groundLight(radius2,edge)*panel*shade;
          float alpha=gridActive*(1.-smoothstep(.76,.97,edge));
          night=constructionGrid(floorLight,p,fw,minor,exp(-radius2*.0168),alpha);
          // 纯夜间施工视图不使用白天的漫反射和两层日间网格。缩放过渡保留原混合顺序。
          if(overview<=0.){
            gl_FragColor=vec4(mix(night,vec3(1.,.58,.22),seam*transition*lineAlpha*.55),1.);
            #include <colorspace_fragment>
            return;
          }
        }
        float major=max(rule(p.x*.2,fw.x*.2,.91),rule(p.y*.2,fw.y*.2,.91));
        float thick=max(rule(p.x*.04,fw.x*.04,1.10),rule(p.y*.04,fw.y*.04,1.10));
        vec3 plateColor=mix(vec3(.35,.453,.58),vec3(.529,.614,.71),1.-edge);
        diffuseColor.rgb*=mix(plateColor*panel,vec3(1.),overview);
      `,
        )
      shader.fragmentShader = shader.fragmentShader
        .replace(
          '#include <shadowmap_pars_fragment>',
          '#include <shadowmap_pars_fragment>\n#include <shadowmask_pars_fragment>',
        )
        .replace(
          '#include <opaque_fragment>',
          `
        vec3 day=mix(outgoingLight,gridInk*.45,lineAlpha*minor*.49);
        day=mix(day,gridInk*.95,lineAlpha*major*.72);
        day=mix(day,gridInk,lineAlpha*thick*.84);
        outgoingLight=mix(day,night,nightMode*(1.-overview));
        outgoingLight=mix(outgoingLight,vec3(1.,.58,.22),seam*transition*lineAlpha*.55);
        if(landscape>0.) outgoingLight=mix(outgoingLight,globe(n,sight,shade),landscape);
        if(overview>0.) outgoingLight=max(vec3(0.),outgoingLight+atlasGrid(n,dot(n,sight))*overview);
        #include <opaque_fragment>`,
        )
    }
    this.sphere.receiveShadow = true
    this.key.shadow.intensity = 0.53
    this.key.shadow.mapSize.set(1536, 1536)
    this.key.shadow.normalBias = 0.025
    this.key.shadow.bias = -0.00015
    this.key.shadow.radius = 1.5
    Object.assign(this.key.shadow.camera, {left: -33, right: 33, top: 33, bottom: -33, near: 1, far: 180})
    this.key.shadow.camera.updateProjectionMatrix()
    scene.add(this.sphere, this.stars, this.sky, this.ambient, this.key, this.key.target, this.rim, this.rim.target)
  }
  setShadows(enabled: boolean, dirty: boolean): void {
    // 只关 shadowMap 会停止更新深度图，却不会让已经编译的地面和建筑材质停止采样。
    // 同步投影光源数量，让渲染器切换对应着色器。恢复时先重绘当前场景的投影。
    const map = this.renderer.shadowMap
    map.needsUpdate = enabled && (dirty || !map.enabled || !this.key.castShadow)
    this.key.castShadow = map.enabled = enabled
  }
  releaseGpu(): void {
    this.reset()
    // 施工板是注入 Lambert 着色器的共享纹理，不在可遍历的材质属性中。
    this.panels.value.dispose()
  }
  private reset(): void {
    this.atlas?.dispose()
    this.atlas = undefined
    this.relief.value = null
  }
  // 视锥四角和球心的最近夹角。俯视场景跳过天空，低机位也不提前生成全球纹理。
  private horizonVisible(camera: T.Camera): boolean {
    const projection = camera.projectionMatrix.elements
    const x = 1 / projection[0],
      y = 1 / projection[5]
    const axis = (i: number) => this.direction.setFromMatrixColumn(camera.matrixWorld, i).dot(camera.position)
    const dot = axis(2) - Math.abs(axis(0)) * x - Math.abs(axis(1)) * y
    const horizon = Math.max(0, camera.position.lengthSq() - RADIUS * RADIUS)
    return dot <= 0 || dot * dot < horizon * (1 + x * x + y * y) + 0.02
  }
  update(p: Site, camera: T.Camera, settings: Settings, mode: string): boolean {
    const {grid, night, landscape, clouds} = settings
    this.grid.value = grid ? 1 : 0
    this.details.value = settings.enhancements ? 1 : 0
    this.clouds.value = clouds ? 1 : 0
    this.tint.value.set(mode === 'remove' ? 0xe96269 : mode === 'upgrade' ? 0x41b3c9 : 0x4aba70)
    this.stars.position.copy(camera.position)
    this.stars.material.uniforms.ratio.value = this.renderer.getPixelRatio()
    this.sky.position.copy(camera.position)
    world({...p, h: 0}, 0, this.lamp.value)
    const focus = world(p)
    const distance = focus.distanceTo(camera.position)
    const zoom = T.MathUtils.smoothstep(distance, 100, 283)
    const mix = landscape ? zoom : 0
    const change = !!this.night.value !== night || mix !== this.landscape.value
    this.overview.value = zoom
    this.landscape.value = mix
    this.eyeDistance.value = distance
    this.sky.visible = mix > 0 || (landscape && zoom < 1 && this.horizonVisible(camera))
    // 只保留一张球面纹理。画质档位切换与手动关闭时释放旧图，界面缩放和收放镜头不重复烘焙。
    const width = Math.min(
      this.renderer.capabilities.maxTextureSize,
      settings.quality === 'fast' ? 1280 : settings.quality === 'high' ? 3072 : 2048,
    )
    if (this.atlas && (!landscape || this.atlas.width !== width)) this.reset()
    if (mix > 0 && !this.atlas) {
      this.atlas = bakeLandscape(this.renderer, width)
      this.relief.value = this.atlas.texture
    }
    // 以屏幕左上方为轨道太阳方向，任何经度都能看到朝阳和背光面。天光、物体投影和海上反光共用同一光向。
    let turned = false
    if (mix > 0) {
      this.direction.set(-0.77, 0.51, night ? 0.46 : 0.78).transformDirection(camera.matrixWorld)
      turned = this.direction.distanceToSquared(this.sunward.value) > 1e-9
      if (turned) this.sunward.value.copy(this.direction)
    }
    if (change) {
      this.key.color.setHex(night ? 0xffdc9c : 0xffedcf).lerp(this.sunTint, mix)
      this.key.intensity = T.MathUtils.lerp(night ? 2.52 : 2.02, 3, mix)
      this.rim.intensity = T.MathUtils.lerp(night ? 0.5 : 0.8, 0.52, mix)
      this.ambient.color.setHex(night ? 0xc8deff : 0xe5efff).lerp(this.spaceTint, mix)
      this.ambient.intensity = T.MathUtils.lerp(night ? 0.38 : 1.05, 0.82, mix)
      this.night.value = night ? 1 : 0
    }
    const far = landscape && distance >= 100
    const size = far ? 224 : 33
    const shadow = this.key.shadow
    const resized = shadow.camera.right !== size
    if (resized) {
      Object.assign(shadow.camera, {left: -size, right: size, top: size, bottom: -size, far: far ? 800 : 180})
      shadow.camera.updateProjectionMatrix()
    }
    shadow.radius = far ? 1 : night ? 3.8 : 1.5
    shadow.intensity = far ? 0.66 : night ? 0.23 : 0.53
    // 过极点时，经线与局部东西方向会同时反转。极区把同一个世界轴投到切平面上，
    // 让主光和轮廓光连续过渡。只在极区缩短光源跟随的步长，避免沿小纬圈移动时投影跳动。
    const polar = T.MathUtils.smoothstep(Math.abs(p.y), 212, 248)
    if (!turned && !change && !resized && focus.distanceToSquared(this.last) < (polar ? 0.01 : 20)) return false
    this.last.copy(focus)
    const f = frame(p)
    if (polar) {
      const axis = this.direction.set(-1, 0, 0).addScaledVector(f.up, f.up.x).normalize()
      f.right.lerp(axis, polar)
      f.north.crossVectors(f.up, f.right)
    }
    const lean = night ? T.MathUtils.lerp(0.114, 1, mix) : 1
    const key = this.direction
      .copy(f.up)
      .multiplyScalar(74)
      .addScaledVector(f.right, -45 * lean)
      .addScaledVector(f.north, -28 * lean)
    const localRange = key.length()
    key.normalize().lerp(this.sunward.value, mix).normalize()
    this.key.target.position.copy(focus).multiplyScalar(far ? 0 : 1)
    this.key.position.copy(this.key.target.position).addScaledVector(key, far ? 418 : localRange)
    this.rim.target.position.copy(focus)
    this.rim.position.copy(focus).addScaledVector(f.up, 17).addScaledVector(f.right, 22).addScaledVector(f.north, 52)
    return true
  }
  dispose(): void {
    this.releaseGpu()
    this.sky.geometry.dispose()
    this.sky.material.dispose()
    this.sphere.geometry.dispose()
    this.color.dispose()
    this.stars.geometry.dispose()
    this.stars.material.dispose()
    this.key.shadow.dispose()
    this.scene.remove(
      this.sphere,
      this.stars,
      this.sky,
      this.ambient,
      this.key,
      this.key.target,
      this.rim,
      this.rim.target,
    )
  }
}

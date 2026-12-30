import * as T from 'three'
import {socketMaterial, type SocketShape, type SocketTone} from './socket-marker'
import {WirelessTowers} from './wireless'
import {ModelVariants} from './detail'
import {ModelLibrary, type ModelEntry} from '../../algorithm-viz/src/render/models'
import {modelUrls, maskUrls, transcoder} from './builder-assets'
import {beltRate} from '../catalog'
import {RADIUS, ringTable} from '../planet'
import {gridPosition, gridShader, type PlanetSurface} from './surface'
import {advanceTread, Detail, Hint, Motion, Unpowered} from '../display'
import {
  hasMechanism,
  MECHANISM_PHASE_EXPR,
  MECHANISM_VERT_DECL,
  partMaterial,
  prepareMechanism,
  rotorDepth,
  sorterShader,
} from './mechanism'

// =============== 盒子模型与绘制资源 ===============
// 模型库管理 GLB 贴图、压缩网格和涂装遮罩生命周期。建造页只持有材质、程序化带面和标记几何。
export const blue = 0x178dff,
  red = 0xff403c,
  green = 0x22edac
export const removalTint = 0xff6636
export const outlineSteps = 6
export const stripes = [0xdcb575, 0x72c69e, 0x80badc]
export type Badge = 'warning' | 'power' | 'overload'
export type HighlightTone = 'select' | 'hover' | 'remove' | 'upgrade' | 'downgrade'

interface HighlightSpec {
  readonly color: number
  readonly core: number
  readonly fill: number
  readonly rim: number
  readonly scan: number
}

// 对齐戴森球计划的建筑高亮视觉：以本体半透发光与边缘轮廓光包裹建筑，替代地面圆圈指示。
const highlightSpecs: Readonly<Record<HighlightTone, HighlightSpec>> = {
  select: {color: 0x00d5e0, core: 0xc5ffff, fill: 0.08, rim: 0.54, scan: 0.1},
  hover: {color: 0x39df41, core: 0x72ff5d, fill: 0.04, rim: 0.24, scan: 0},
  remove: {color: 0xff403c, core: 0xffdad6, fill: 0.32, rim: 0.62, scan: 0.14},
  upgrade: {color: 0x22edac, core: 0xdcfff3, fill: 0.28, rim: 0.6, scan: 0.12},
  downgrade: {color: 0xffb43a, core: 0xfff2cc, fill: 0.28, rim: 0.6, scan: 0.12},
}
function drawTexture(w: number, h: number, draw: (c: CanvasRenderingContext2D) => void): T.CanvasTexture {
  const el = document.createElement('canvas')
  el.width = w
  el.height = h
  const c = el.getContext('2d')!
  draw(c)
  const texture = new T.CanvasTexture(el)
  texture.colorSpace = T.SRGBColorSpace
  texture.anisotropy = 4
  return texture
}
function beltTexture(id: number, hints: boolean, enhanced: boolean): T.CanvasTexture {
  return drawTexture(128, 160, (c) => {
    const stripe = '#' + stripes[id - 2001].toString(16)
    c.fillStyle = '#132238'
    c.fillRect(0, 0, 128, 160)
    c.fillStyle = stripe
    c.fillRect(4, 0, 12, 160)
    c.fillRect(112, 0, 12, 160)
    c.fillStyle = '#2b2923'
    c.fillRect(18, 0, 92, 160)
    // 纹路仅在每格交接处略微加深。重复的高对比接缝会在高速运行时闪烁和倒转。
    c.fillStyle = '#272620'
    c.fillRect(18, 0, 92, 2)
    c.fillStyle = '#2f2e29'
    c.fillRect(18, 2, 92, 2)
    if (!hints) {
      const sheen = c.createLinearGradient(0, 0, 0, 160)
      sheen.addColorStop(0, '#ffffff00')
      sheen.addColorStop(0.38, '#ffffff0b')
      sheen.addColorStop(0.72, '#ffffff00')
      c.fillStyle = sheen
      c.fillRect(18, 0, 92, 160)
    }
    if (hints) {
      c.beginPath()
      c.moveTo(22, 61)
      c.lineTo(64, 109)
      c.lineTo(106, 61)
      c.strokeStyle = enhanced ? '#454440' : '#3d3d38'
      c.lineWidth = 13
      c.stroke()
    }
    if (!enhanced) return
    const y = 80
    for (const x of [10, 118]) {
      const light = c.createRadialGradient(x, y, 0, x, y, 12)
      light.addColorStop(0, '#ffffff')
      light.addColorStop(0.25, '#bbedff')
      light.addColorStop(0.65, '#3d9dffa8')
      light.addColorStop(1, '#4184ff00')
      c.fillStyle = light
      c.fillRect(x - 12, y - 12, 24, 24)
    }
  })
}
// 带面滚动时两侧的灯点固定在本格中心。近景标准材质和中景轻量材质共用这套 UV 规则。
function rails<TMaterial extends T.MeshStandardMaterial | T.MeshBasicMaterial>(
  mat: TMaterial,
  flags: number,
  surface?: PlanetSurface,
  signal = false,
  id = 2003,
  cap = false,
): TMaterial {
  const fixed = flags & Motion && flags & Detail && mat.map
  if (!fixed && !surface) return mat
  const offset = mat.map?.offset
  mat.onBeforeCompile = (shader) => {
    if (surface) {
      shader.uniforms.strap = {value: new T.Color(stripes[id - 2001])}
      shader.uniforms.lampFocus = surface.lamp
      shader.uniforms.nightMode = surface.night
      shader.uniforms.gridActive = surface.grid
      shader.uniforms.gridInk = surface.tint
      shader.uniforms.longitudeCells = {value: ringTable}
      shader.vertexShader =
        'varying vec4 beltPos;varying vec2 beltUv;\n' +
        shader.vertexShader.replace(
          '#include <begin_vertex>',
          `#include <begin_vertex>
        #ifdef USE_INSTANCING
          beltPos=vec4((instanceMatrix*vec4(position,1.)).xyz,normal.y);
          beltUv=${cap ? 'position.xz' : 'vec2(normal.y>.5?uv.x-.5:position.y,position.z)'};
        #else
          beltUv=vec2(uv.x>=0.?uv.x-.5:uv.x+1.5,uv.y-.5);
          beltPos=vec4(position,step(0.,uv.x));
        #endif`,
        )
      shader.fragmentShader =
        `varying vec4 beltPos;varying vec2 beltUv; uniform vec3 strap;
        uniform float gridActive;uniform float nightMode;uniform vec3 lampFocus;
        ${gridShader}
        ` +
        shader.fragmentShader.replace(
          '#include <opaque_fragment>',
          `
        vec3 up=normalize(beltPos.xyz);
        vec3 view=normalize(cameraPosition-beltPos.xyz);
        float elevation=max(.0,dot(up,view));
        float rail=${cap ? 'length(beltUv)' : 'abs(beltUv.x)'};
        vec3 d=beltPos.xyz-lampFocus;
        float light=mix(1.,exp(-dot(d,d)*.016),nightMode);
        ${
          signal
            ? 'if(rail>.39)outgoingLight=mix(outgoingLight,vec3(1.),.21);'
            : `
        // 贴地和高架带共用固定侧灯。近景反光随施工灯、观察角度变化，圆头延续直带的截面。
        float aa=clamp(.6*fwidth(rail),.001,.055);
        float rim=smoothstep(.396-aa,.396+aa,rail);
        float facing=smoothstep(.34,.99,elevation);
        float polish=pow(light,1.86)*facing;
        vec3 steel=strap*(.049+.206*light+.70*polish)+vec3(.43,.44,.33)*polish*polish;
        vec3 rubber=${cap ? 'vec3(.024,.022,.017)' : 'diffuseColor.rgb'};
        rubber*=mix(vec3(.46,.54,.66),vec3(1.48,1.39,1.19),light);
        vec3 target=mix(rubber,steel,rim);
        float edge=1.-smoothstep(.0,.015+aa,abs(rail-.405));
        target+=vec3(.023,.04,.058)*edge*light;
        float side=${cap ? '0.' : 'beltUv.x'};
        if(beltPos.w<.5) target=mix(vec3(.003,.007,.025),strap*vec3(.041,.082,.129)*(1.14-.76*polish),.76+side*.41);
        ${
          flags & Detail && !cap
            ? `
        vec2 uv=vec2(beltPos.w<.5?side*.188:rail-.452,beltUv.y);
        float radius=dot(uv,uv);
        float glow=exp(-radius*177.);
        float chip=exp(-radius*1810.);
        target+=vec3(.016,.151,.33)*glow+vec3(.21,.54,.69)*chip;`
            : ''
        }
        ${cap ? 'outgoingLight=mix(rubber,outgoingLight,rim);' : ''}
        outgoingLight=mix(outgoingLight,target,nightMode);`
        }
        // 沿视线回投到施工面。圆头和带面共用地面网格，低角度时定位线也能接上；架空段不透出网格。
        if(beltPos.w>.5 && gridActive>.5 && length(beltPos.xyz)<200.58 && elevation>.105){
          float proj=dot(beltPos.xyz,view);
          float gap=dot(beltPos.xyz,beltPos.xyz)-${RADIUS * RADIUS};
          vec3 n=normalize(beltPos.xyz-view*(gap/(proj+sqrt(max(0.,proj*proj-gap)))));
          ${gridPosition}
          float major=max(rule(p.x*.2,fw.x*.2,.91),rule(p.y*.2,fw.y*.2,.91));
          ${signal ? 'outgoingLight+=vec3(.61,.74,.48)*(.82*minor+.12*major);' : 'outgoingLight+=gridInk*vec3(1.42,1.0,.94)*(.20*minor+.27*major)*mix(.18,1.,light);'}
        }
        #include <opaque_fragment>`,
        )
    }
    if (!fixed) return
    shader.uniforms.travel = {value: offset}
    // 固定轨灯与滚动带面同在一张图上。在分界处沿用原始 UV 的梯度，避免错选低分辨率 mip 层留下虚线。
    shader.fragmentShader =
      'uniform vec2 travel;\n' +
      shader.fragmentShader
        .replace(
          '#include <map_fragment>',
          `vec2 treadUv=vMapUv-travel*step(.333,abs(vMapUv.x-.5));
          vec4 treadSample=textureGrad(map,treadUv,dFdx(vMapUv),dFdy(vMapUv));
          diffuseColor*=treadSample;`,
        )
        .replace(
          '#include <emissivemap_fragment>',
          `#ifdef USE_EMISSIVEMAP
          totalEmissiveRadiance*=treadSample.rgb;
          #endif`,
        )
  }
  mat.customProgramCacheKey = () =>
    'builder-rails/' +
    Number(!!fixed) +
    '/' +
    Number(!!surface) +
    '/' +
    Number(signal) +
    '/' +
    Number(cap) +
    '/' +
    (flags & Detail)
  return mat
}
function badgeTexture(mode: Badge): T.CanvasTexture {
  const density = mode === 'power' ? 2 : 1
  return drawTexture(96 * density, 96 * density, (c) => {
    c.scale(density, density)
    c.translate(48, 48)
    c.lineJoin = c.lineCap = 'round'

    c.beginPath()
    c.moveTo(-37, -44)
    for (const [x, y] of [
      [37, -44],
      [44, -37],
      [44, 37],
      [37, 44],
      [-37, 44],
      [-44, 37],
      [-44, -37],
    ])
      c.lineTo(x, y)
    c.closePath()
    c.fillStyle = mode === 'overload' ? '#ff9132' : mode === 'power' ? '#ffdc00' : '#ffde3c'
    c.fill()
    c.strokeStyle = '#11120e'
    c.fillStyle = '#11120e'
    c.lineWidth = 5
    if (mode === 'power') {
      c.beginPath()
      c.arc(0, 0, 30, 0, Math.PI * 2)
      c.stroke()
      c.rotate(Math.PI / 4)
      c.lineWidth = 4
      c.beginPath()
      c.moveTo(-30, 0)
      c.lineTo(30, 0)
      c.stroke()
      c.fillRect(-8, -16, 4.5, 11)
      c.fillRect(3.5, -16, 4.5, 11)
      c.fillRect(-12, -7, 24, 4.6)
      c.beginPath()
      c.moveTo(-11, 3)
      c.lineTo(11, 3)
      c.quadraticCurveTo(9, 11, 2.2, 12)
      c.lineTo(2.2, 16)
      c.lineTo(-2.2, 16)
      c.lineTo(-2.2, 12)
      c.quadraticCurveTo(-9, 11, -11, 3)
      c.fill()
      c.beginPath()
      c.moveTo(0, 21)
      c.lineTo(0, 25)
      c.stroke()
    } else {
      c.font = 'bold 68px Arial'
      c.textAlign = 'center'
      c.fillText(mode === 'warning' ? '!' : 'ϟ', 0, 25)
    }
  })
}
// =============== 放置预览 ===============
// 只在首次拿起原型时计算折边。一个三角形的三个顶点各保存一组重心坐标，隐藏共面三角形的共边。
// 复用单次实例绘制，线宽在屏幕空间计算，避免为每个预览对象追加一次描边或整屏后处理。
function previewShape(entry: ModelEntry, geometry: T.BufferGeometry): T.BufferGeometry {
  const p = geometry.getAttribute('position'),
    index = geometry.getIndex()
  const vertex = (i: number) => (index ? index.getX(i) : i)
  const count = index?.count ?? p.count
  const coords = new Float32Array(count * 3),
    bary = new Uint8Array(count * 3)
  const anchor = geometry.getAttribute('mount')
  const mount = anchor ? new Int8Array(count) : undefined
  const normals = new Float32Array(count)
  const prev = new Map<number, number>()
  const a = new T.Vector3(),
    b = new T.Vector3(),
    c = new T.Vector3(),
    normal = new T.Vector3()
  const groups = geometry.groups.length ? geometry.groups : [{start: 0, count, materialIndex: 0}]
  let size = 0
  const hide = (k: number) => {
    const j = k % 3,
      base = (k - j) * 3 + j
    bary[base] = bary[base + 3] = bary[base + 6] = 1
  }
  for (const group of groups) {
    if (entry.parts[group.materialIndex ?? 0]?.kind === 'effect') continue
    const end = Math.min(count, group.start + group.count)
    for (let i = group.start; i + 2 < end; i += 3) {
      a.fromBufferAttribute(p, vertex(i))
      b.fromBufferAttribute(p, vertex(i + 1))
      c.fromBufferAttribute(p, vertex(i + 2))
      a.toArray(coords, 3 * size)
      b.toArray(coords, 3 * size + 3)
      c.toArray(coords, 3 * size + 6)
      T.Triangle.getNormal(a, b, c, normal).toArray(normals, size)
      for (let j = 0; j < 3; j++) {
        const v = size + j,
          u = vertex(i + ((j + 1) % 3)),
          w = vertex(i + ((j + 2) % 3))
        if (mount) mount[v] = anchor.getX(vertex(i + j))
        bary[v * 3 + j] = 1
        if ((j === 0 ? b.distanceToSquared(c) : j === 1 ? c.distanceToSquared(a) : a.distanceToSquared(b)) < 0.011) {
          hide(v)
          continue
        }
        const key = Math.min(u, w) * p.count + Math.max(u, w),
          other = prev.get(key)
        if (other === undefined) prev.set(key, v)
        else {
          const t = other - (other % 3)
          if (normal.x * normals[t] + normal.y * normals[t + 1] + normal.z * normals[t + 2] > 0.88) {
            hide(v)
            hide(other)
          }
          prev.delete(key)
        }
      }
      size += 3
    }
  }
  const result = new T.BufferGeometry()
  result.setAttribute('position', new T.BufferAttribute(coords.subarray(0, size * 3), 3))
  if (mount) result.setAttribute('mount', new T.BufferAttribute(mount.subarray(0, size), 1))
  result.setAttribute('fold', new T.BufferAttribute(bary.subarray(0, size * 3), 3))
  return result
}
function hologram(color: number, traced: boolean, arm = false): T.ShaderMaterial {
  const removal = color === removalTint
  const edge = color === blue ? 0x7ef8ff : removal ? 0xffb17c : 0xff9c91
  return new T.ShaderMaterial({
    uniforms: {ink: {value: new T.Color(color)}, edgeTint: {value: new T.Color(edge)}, erase: {value: Number(removal)}},
    defines: arm ? {TRACED: 1, ARM: 1} : traced ? {TRACED: 1} : {},
    transparent: true,
    depthTest: !arm,
    depthWrite: !arm && !removal,
    stencilWrite: removal,
    stencilRef: 1,
    stencilZPass: T.ReplaceStencilOp,
    // 拆除时实体和预览共用顶点，给发光层轻微的深度偏移，以免与原表面交错。
    polygonOffset: removal,
    polygonOffsetFactor: -2,
    polygonOffsetUnits: -4,
    vertexShader: `varying vec3 eye;varying float h;
      #ifdef TRACED
      attribute vec3 fold;varying vec3 line;
      #endif
      void main(){
        mat4 mv=modelViewMatrix;
        #ifdef USE_INSTANCING
        mv*=instanceMatrix;
        #endif
        vec4 p=mv*vec4(position,1.);
        gl_Position=projectionMatrix*p;
        eye=-p.xyz;h=position.y;
        #ifdef TRACED
        line=fold;
        #endif
      }`,
    fragmentShader: `varying vec3 eye;varying float h;uniform vec3 ink;uniform vec3 edgeTint;uniform float erase;
      #ifdef TRACED
      varying vec3 line;
      #endif
      void main(){
        vec3 N=normalize(cross(dFdx(eye),dFdy(eye)));
        float rim=pow(1.-abs(dot(N,normalize(eye))),1.85);
        float edge=0.;
        #ifdef TRACED
        vec3 dw=max(fwidth(line),vec3(.00001));
        vec3 dist=line/dw;
        float width=min(dist.x,min(dist.y,dist.z));
        edge=(1.-smoothstep(.06,.86,width))*(1.-smoothstep(.19,.85,max(dw.x,max(dw.y,dw.z))));
        #endif
        float scan=smoothstep(.54,.89,sin(h*91.))*(1.-smoothstep(.08,.26,fwidth(h)));
        float light=.52+.42*max(0.,dot(N,normalize(vec3(-1.,1.,.65))));
        vec3 paint;
        #ifdef ARM
          paint=mix(ink*vec3(.62,1.02,1.04)*(.89+.48*light),edgeTint,.26*rim+.12*scan+.54*edge);
          gl_FragColor=vec4(paint,min(.97,.58+.29*rim+.08*scan+.40*edge));
        #else
          float detail=max(edge,rim*.76);
          paint=mix(ink*(.59+.83*light),edgeTint,clamp(detail*.80+scan*.03,0.,1.));
          gl_FragColor=vec4(paint,min(.98,.21+.135*erase+.71*rim+.078*scan+.83*edge));
        #endif
        #include <colorspace_fragment>
      }`,
  })
}
// =============== 建筑本体高亮外壳 ===============
// 说明：叠加在已绘制建筑模型之上，通过多边形深度偏移避免共面闪烁，并以逆缩放法线保证传送带与分拣器等非均匀缩放部件的轮廓光准确。
function highlightCoat(
  spec: HighlightSpec,
  clock: T.IUniform<number>,
  animated = false,
  outline?: T.Vector2,
): T.ShaderMaterial {
  const mechDecl = animated ? MECHANISM_VERT_DECL : ''
  const mechCode = animated
    ? `${MECHANISM_PHASE_EXPR}
        dsApplyMechanism(pos, norm, uCycle, dsInstPhase);`
    : ''
  // 近处单体才描边。沿屏幕六个方向平移同一实例，模板测试排除建筑内部和重复着色。
  // 不渲染全屏副本，深度测试挡住被遮蔽的边缘。运动部件跟随本体相位。
  if (outline)
    return new T.ShaderMaterial({
      uniforms: {
        pixel: {value: outline},
        uCycle: clock,
        ink: {value: new T.Color(spec === highlightSpecs.hover ? 0x53ec45 : 0xffed64)},
      },
      transparent: true,
      depthWrite: false,
      depthTest: true,
      stencilWrite: true,
      stencilRef: 1,
      stencilFunc: T.NotEqualStencilFunc,
      stencilZPass: T.ReplaceStencilOp,
      vertexShader: `${mechDecl} uniform vec2 pixel;
      void main(){
        vec3 pos=position;
        vec3 norm=normal;
        ${mechCode}
        gl_Position=projectionMatrix*modelViewMatrix*(instanceMatrix*vec4(pos,1.));
        float a=float(gl_InstanceID%${outlineSteps})*${(2 * Math.PI) / outlineSteps};
        gl_Position.xy+=pixel*gl_Position.w*vec2(cos(a),sin(a));
      }`,
      fragmentShader: `uniform vec3 ink;
      void main(){
        gl_FragColor=vec4(ink,.87);
        #include <colorspace_fragment>
      }`,
    })
  return new T.ShaderMaterial({
    stencilWrite: spec === highlightSpecs.hover,
    stencilRef: 1,
    stencilZPass: T.ReplaceStencilOp,
    uniforms: {
      uColor: {value: new T.Color(spec.color)},
      uCore: {value: new T.Color(spec.core)},
      uFill: {value: spec.fill},
      uRimPower: {value: spec === highlightSpecs.hover ? 3.1 : 1.6},
      uRim: {value: spec.rim},
      uScan: {value: spec.scan},
      uCycle: clock,
    },
    transparent: true,
    depthTest: true,
    depthWrite: false,
    polygonOffset: true,
    polygonOffsetFactor: -2,
    polygonOffsetUnits: -4,
    side: T.DoubleSide,
    vertexShader: `${mechDecl}varying vec3 vNormalView;varying vec3 vViewPos;varying float vLocalY;
      void main(){
        vec3 pos=position;
        vec3 norm=normal;
        ${mechCode}
        mat4 mv=modelViewMatrix;
        #ifdef USE_INSTANCING
        mv*=instanceMatrix;
        #endif
        vec4 p=mv*vec4(pos,1.);
        vec3 sx=mv[0].xyz;
        vec3 sy=mv[1].xyz;
        vec3 sz=mv[2].xyz;
        vec3 nView=sx*(norm.x/max(dot(sx,sx),1e-6))+sy*(norm.y/max(dot(sy,sy),1e-6))+sz*(norm.z/max(dot(sz,sz),1e-6));
        vNormalView=normalize(nView);
        vViewPos=-p.xyz;
        vLocalY=pos.y;
        gl_Position=projectionMatrix*p;
      }`,
    fragmentShader: `uniform vec3 uColor;uniform vec3 uCore;uniform float uFill;uniform float uRimPower;uniform float uRim;uniform float uScan;uniform float uCycle;
      varying vec3 vNormalView;varying vec3 vViewPos;varying float vLocalY;
      void main(){
        vec3 N=normalize(vNormalView);
        vec3 V=normalize(vViewPos);
        float ndotv=clamp(abs(dot(N,V)),0.,1.);
        float rim=pow(1.-ndotv,uRimPower);
        float edge=rim*rim;
        float sweep=uScan*(.5+.5*sin(vLocalY*14.-uCycle*2.4))*(1.-smoothstep(.12,.36,fwidth(vLocalY)));
        vec3 col=mix(uColor,uCore,clamp(.14+rim*.52+edge*.55+sweep*.25,0.,1.));
        float alpha=clamp(uFill+rim*uRim+edge*.24+sweep*.09,0.,0.92);
        gl_FragColor=vec4(col,alpha);
        #include <colorspace_fragment>
      }`,
  })
}
// =============== 球面上的供电区域 ===============
// 供电判定用两点间弦长，边界也按弦长展开。半径每 6 米细分，避免圆盘中心浮起或没入球面。
export function supplySurface(radius: number, border = false): T.BufferGeometry {
  const inside = border ? Math.max(0, radius - 0.075) : 0
  const shape = new T.RingGeometry(
    inside,
    radius,
    Math.max(48, Math.ceil(radius * 4)),
    Math.ceil((radius - inside) / 6),
  ).rotateX(-Math.PI / 2)
  const p = shape.getAttribute('position')
  for (let i = 0; i < p.count; i++) {
    const x = p.getX(i),
      z = p.getZ(i)
    const drop = (x * x + z * z) / (2 * RADIUS)
    const f = Math.sqrt(1 - drop / (2 * RADIUS))
    p.setXYZ(i, x * f, -drop, z * f)
  }
  return shape
}

export class Palette {
  readonly towers = new WirelessTowers()
  private readonly zones = new Map<number, T.BufferGeometry>()
  supplyZone(r: number, border = false): T.BufferGeometry {
    const key = border ? -r : r
    let shape = this.zones.get(key)
    if (!shape) this.zones.set(key, (shape = supplySurface(r, border)))
    return shape
  }
  generator(live: boolean): T.Material {
    return this.get('generator/' + Number(live), () => {
      const map = drawTexture(128, 128, (c) => {
        c.fillStyle = live ? '#09dcfa' : '#929690'
        c.beginPath()
        c.arc(64, 64, 62, 0, Math.PI * 2)
        c.fill()
        c.globalCompositeOperation = 'destination-out'
        c.beginPath()
        c.moveTo(9, 49)
        c.lineTo(51, 62)
        c.lineTo(56, 30)
        c.lineTo(119, 83)
        c.lineTo(76, 67)
        c.lineTo(71, 99)
        c.closePath()
        c.fill()
      })
      this.textures.add(map)
      return new T.MeshBasicMaterial({map, transparent: true, opacity: 0.98, depthTest: false, depthWrite: false})
    })
  }
  /** 实录 114–123 秒的塔间虚线。整条连接共用一个实例，间距基于距离，不在每次转动时分配几十个小段。 */
  wire(preview = false): T.Material {
    return this.get(
      'supply-link/' + Number(preview),
      () =>
        new T.ShaderMaterial({
          transparent: true,
          depthTest: false,
          depthWrite: false,
          uniforms: {ink: {value: new T.Color(preview ? 0xc6adff : 0x65d6ff)}},
          vertexShader: `varying vec2 stroke;
        void main(){
          vec4 p=instanceMatrix * vec4(position,1.);
          stroke=vec2((position.z+.5)*length(instanceMatrix[2].xyz),dot(cameraPosition,p.xyz)-${RADIUS * RADIUS});
          gl_Position=projectionMatrix * viewMatrix * p;
        }`,
          fragmentShader: `varying vec2 stroke;uniform vec3 ink;
        void main(){
          float t=stroke.x/1.25;
          float smoothWidth=min(.22,max(.001,fwidth(t)));
          if(stroke.y<0.)discard;
          float alpha=1.-smoothstep(.294-smoothWidth,.294+smoothWidth,abs(fract(t)-.5));
          gl_FragColor=vec4(ink,alpha*.95);
          #include <colorspace_fragment>
        }`,
        }),
    )
  }
  readonly library: ModelLibrary
  readonly variants: ModelVariants
  readonly cube = new T.BoxGeometry()
  readonly plate = new T.PlaneGeometry(1, 1).rotateX(-Math.PI / 2)
  readonly badgePlane = new T.PlaneGeometry()
  readonly arc = new T.RingGeometry(0.95, 1, 64).rotateX(-Math.PI / 2)
  readonly reticle = new T.RingGeometry(0.68, 1, 14, 1, 0.11, Math.PI / 2 - 0.22).rotateX(-Math.PI / 2)
  readonly pointer = new T.CircleGeometry(1, 3, -Math.PI / 2).rotateX(-Math.PI / 2)
  readonly beltStep = new T.CircleGeometry(1, 6).rotateX(-Math.PI / 2)
  readonly beltAnchor = new T.RingGeometry(0.77, 1, 6).rotateX(-Math.PI / 2)
  readonly portRing = new T.RingGeometry(0.6, 1, 28).rotateX(-Math.PI / 2)
  readonly dot = new T.CircleGeometry(1, 36).rotateX(-Math.PI / 2)
  readonly cap = new T.CylinderGeometry(0.5, 0.5, 1, 24)
  readonly ball = new T.SphereGeometry(1, 28, 18)
  private readonly clock = {value: 0}
  private tread = 0
  private readonly belts: {map: T.Texture; ratio: number}[] = []
  private cache = new Map<string, T.Material>()
  private textures = new Set<T.Texture>()
  private painted = new Map<string, T.Material[]>()
  private highlighted = new Map<string, T.Material[]>()
  private previews = new Map<T.BufferGeometry, T.BufferGeometry>()
  readonly outlineSize = new T.Vector2()
  readonly canOutline: boolean
  constructor(
    renderer: T.WebGLRenderer,
    private surface?: PlanetSurface,
  ) {
    this.canOutline = !!renderer.getContextAttributes()?.stencil
    this.variants = new ModelVariants(renderer)
    this.library = new ModelLibrary(modelUrls, renderer, transcoder, maskUrls)
  }
  private get(key: string, build: () => T.Material): T.Material {
    let result = this.cache.get(key)
    if (!result) this.cache.set(key, (result = build()))
    return result
  }
  /** 动画只更新一只共享时钟和三种带速的纹理偏移，耗时与视野内的实例数量无关。 */
  tick(dt: number): void {
    this.clock.value += dt
    this.tread = advanceTread(this.tread, dt)
    for (const {map, ratio} of this.belts) map.offset.y = (this.tread * ratio) % 1
  }
  material(entry: ModelEntry, flags: number): T.Material[] {
    prepareMechanism(entry)
    const key = entry.key + '/' + (flags & (Detail | Motion | Unpowered))
    let data = this.painted.get(key)
    if (!data) {
      data = entry.parts.map((part) =>
        partMaterial(entry, part, flags, this.clock, this.surface?.night, this.surface?.lamp),
      )
      if (
        (entry.key === 'wind-turbine' || entry.key === 'fusion-reactor' || entry.key === 'tesla-coil') &&
        hasMechanism(entry) &&
        flags & Motion &&
        flags & Detail
      )
        data[0].userData.rotorDepth = this.get('mech-depth', () => rotorDepth(this.clock))
      this.painted.set(key, data)
    }
    return data
  }
  /** 人造恒星只更新局部空间的等离子纹理，暂停后无需单独维护时间线。 */
  star(moving: boolean): T.Material {
    return this.get(
      'plasma/' + moving,
      () =>
        new T.ShaderMaterial({
          uniforms: {cycle: moving ? this.clock : {value: 0}},
          vertexShader: `
        varying vec3 coord;
        varying vec3 eye;
        varying vec3 axis;
        void main(){
          mat4 mv=modelViewMatrix;
        #ifdef USE_INSTANCING
        mv*=instanceMatrix;
        #endif
          vec4 p=mv*vec4(position,1.);
          axis=mat3(mv)*normal;
          coord=position;
          eye=-p.xyz;
          gl_Position=projectionMatrix*p;
        }`,
          fragmentShader: `
        varying vec3 coord;
        varying vec3 eye;
        varying vec3 axis;
        uniform float cycle;
        float flame(vec3 p) {
          return .5+.5*sin(p.x+sin(p.y*1.7)+cos(p.z*.84))*cos(p.y+cos(p.x+p.z)*1.8);
        }
        void main(){
          vec3 c=coord;
          float phi=.28*cycle+.05*sin(c.y*3.+cycle);
          c.xz=mat2(cos(phi),sin(phi),-sin(phi),cos(phi))*c.xz;
          c.y+=.032*sin(2.*cycle+c.x*4.);
          float v=.55*flame(16.*c)+.28*flame(36.*c.yzx)+.17*flame(104.*c.zxy);
          float k=max(0.,dot(normalize(axis),normalize(eye)));
          float rim=1.-smoothstep(.02,.42,k);
          float magnetic=.5+.5*sin((v-.5)*16.+c.y*12.);
          float plasma=v*.71+k*.25+.053*magnetic;
          vec3 core=mix(vec3(1.,.31,.003),vec3(1.,.884,.082),smoothstep(.05,.83,plasma));
          gl_FragColor=vec4(mix(core,vec3(1.,.938,.404),rim),1.);
          #include <colorspace_fragment>
        }`,
        }),
    )
  }
  /** 117.48 秒的蓝色发光集中于塔身中央。沿用恒星的局部辉光材质，不为整个画面增加后处理。 */
  corona(tower = false): T.Material {
    return this.get(
      tower ? 'charging-light' : 'corona',
      () =>
        new T.ShaderMaterial({
          side: T.FrontSide,
          transparent: true,
          depthWrite: false,
          blending: T.AdditiveBlending,
          vertexShader: `varying float edge;
        void main(){
          mat4 mv=modelViewMatrix;
        #ifdef USE_INSTANCING
        mv*=instanceMatrix;
        #endif
          vec4 p=mv*vec4(position,1.);
          edge=abs(dot(normalize(mat3(mv)*normal),normalize(p.xyz)));
          gl_Position=projectionMatrix*p;
        }`,
          fragmentShader: tower
            ? `varying float edge;
        void main(){gl_FragColor=vec4(.012,.53,1.,.9*pow(edge,3.4));}`
            : `varying float edge;
        void main(){gl_FragColor=vec4(1.,.55,.05,.72*pow(edge,3.7));}`,
        }),
    )
  }
  metal(color: number, glow = 0): T.Material {
    return this.get(
      'metal/' + color + '/' + glow,
      () =>
        new T.MeshStandardMaterial({color, roughness: 0.71, metalness: 0.2, emissive: color, emissiveIntensity: glow}),
    )
  }
  socket(tone: SocketTone, shape: SocketShape): T.Material {
    return this.get('socket/' + tone + '/' + shape, () => socketMaterial(tone, shape))
  }
  ink(color: number, opacity = 1, top = false): T.Material {
    return this.get(
      'ink/' + color + '/' + opacity + '/' + Number(top),
      () =>
        new T.MeshBasicMaterial({
          color,
          transparent: opacity < 1 || top,
          opacity,
          depthWrite: !top && opacity === 1,
          depthTest: !top,
          side: T.DoubleSide,
        }),
    )
  }
  preview(entry: ModelEntry, geometry: T.BufferGeometry): T.BufferGeometry {
    let shape = this.previews.get(geometry)
    if (!shape) {
      shape = previewShape(entry, geometry)
      this.previews.set(geometry, shape)
    }
    return shape
  }
  ghost(color: number, traced = false): T.Material {
    return this.get('ghost/' + color + '/' + Number(traced), () => hologram(color, traced))
  }
  /** 返回建筑、传送带与分拣器共用的本体高亮覆盖材质。 */
  highlight(tone: HighlightTone, animated = false): T.Material {
    return this.get('highlight/' + tone + '/' + Number(animated), () =>
      highlightCoat(highlightSpecs[tone], this.clock, animated),
    )
  }
  /** 按模型分组生成高亮材质表，隐藏 effect 代理面片，避免光效锥体被误染成实心高亮块。 */
  highlightParts(entry: ModelEntry, tone: HighlightTone, moving: boolean, outline = false): T.Material | T.Material[] {
    prepareMechanism(entry)
    const animated = moving && hasMechanism(entry)
    const coat = outline
      ? this.get('outline/' + tone + '/' + Number(animated), () =>
          highlightCoat(highlightSpecs[tone], this.clock, animated, this.outlineSize),
        )
      : this.highlight(tone, animated)
    if (!entry.parts.some((part) => part.kind === 'effect')) return coat
    const key = entry.key + '/' + tone + '/' + Number(animated) + '/' + Number(outline)
    let data = this.highlighted.get(key)
    if (!data) {
      const hidden = this.get('highlight/invisible', () => new T.MeshBasicMaterial({visible: false}))
      data = entry.parts.map((part) => (part.kind === 'effect' ? hidden : coat))
      this.highlighted.set(key, data)
    }
    return data
  }
  /** 红叉和绿色箭头按球面切线摆放。顶面恒亮，侧面压暗，不随白昼和电网负荷闪动。 */
  editBelt(tier: number): T.Material {
    return this.get('editBelt/' + tier, () => {
      const mat = new T.MeshBasicMaterial({
        color: [0xffc400, 0x09e683, 0x00c9ff][tier - 2001],
        transparent: true,
        depthWrite: false,
        polygonOffset: true,
        polygonOffsetFactor: -1,
        polygonOffsetUnits: -3,
        opacity: 0.96,
      })
      return rails(mat, 0, this.surface, true)
    })
  }
  editMark(color: number): T.Material {
    return this.get(
      'edit/' + color,
      () =>
        new T.ShaderMaterial({
          uniforms: {ink: {value: new T.Color(color)}},
          transparent: true,
          depthWrite: false,
          depthTest: false,
          vertexShader: `varying float light;
        void main(){
          light=normal.y>.5 ? 1. : .14+.08*normal.x;
          gl_Position=projectionMatrix*modelViewMatrix*instanceMatrix*vec4(position,1.);
        }`,
          fragmentShader: `uniform vec3 ink;varying float light;
        void main(){
          gl_FragColor=vec4(ink*light,1.);
          #include <colorspace_fragment>
        }`,
        }),
    )
  }
  readonly powerScale = {value: 1}
  badge(kind: Badge, pulse = false): T.Material {
    if (pulse)
      return this.get('badge/pulse', () => {
        const m = (this.badge('power') as T.MeshBasicMaterial).clone()
        m.onBeforeCompile = (shader) => {
          shader.uniforms.powerScale = this.powerScale
          shader.vertexShader =
            'uniform float powerScale;\n' +
            shader.vertexShader.replace('#include <begin_vertex>', '#include <begin_vertex>\n transformed*=powerScale;')
        }
        m.customProgramCacheKey = () => 'builder-power-pulse'
        return m
      })
    return this.get('badge/' + kind, () => {
      const map = badgeTexture(kind)
      this.textures.add(map)
      return new T.MeshBasicMaterial({map, depthTest: false, depthWrite: false, transparent: true})
    })
  }
  beltCap(id: number, enhanced: boolean): T.Material {
    return this.get('beltCap/' + id + '/' + Number(enhanced), () => {
      const mat = new T.MeshStandardMaterial({
        color: stripes[id - 2001],
        roughness: 0.7,
        metalness: 0.12,
        emissive: enhanced ? stripes[id - 2001] : 0,
        emissiveIntensity: 0.13,
      })
      return rails(mat, enhanced ? Detail : 0, this.surface, false, id, true)
    })
  }
  beltFace(id: number, flags: number): T.Material {
    return this.get('beltTop/' + id + '/' + flags, () =>
      rails(new T.MeshBasicMaterial({map: this.belt(id, flags).map}), flags),
    )
  }
  belt(id: number, flags: number): T.MeshStandardMaterial {
    return this.get('belt/' + id + '/' + flags, () => {
      const enhanced = !!(flags & Detail)
      const map = beltTexture(id, !!(flags & Hint), enhanced)
      this.textures.add(map)
      if (flags & Motion) {
        map.wrapT = T.RepeatWrapping
        // 局部 +Z 指向输出端，带面两端的 V 从 1 降到 0。按等级控制可读的演示速度。
        this.belts.push({map, ratio: beltRate(id) / beltRate(2003)})
      }
      return rails(
        new T.MeshStandardMaterial({
          map,
          roughness: 0.73,
          metalness: 0.13,
          emissive: enhanced ? 0xffefd6 : 0,
          emissiveMap: enhanced ? map : null,
          emissiveIntensity: 0.26,
        }),
        flags,
        this.surface,
        false,
        id,
      )
    }) as T.MeshStandardMaterial
  }
  /** 预览、选中和实体共用锚点变换。静止时滑块收在取货端，不生成替代模型。 */
  sorter(
    entry: ModelEntry,
    flags: number,
    rate: number,
    belts: number,
    ghost?: number,
    tone?: HighlightTone,
    outline = false,
  ): T.Material {
    const speed = flags & Motion ? rate * 2 * Math.PI : 0
    return this.get(
      ['arm', entry.key, flags & (Detail | Unpowered), speed, belts, ghost, tone, outline].join('/'),
      () => {
        const material = ghost
          ? hologram(ghost, true, true)
          : tone
            ? highlightCoat(highlightSpecs[tone], this.clock, false, outline ? this.outlineSize : undefined)
            : partMaterial(entry, entry.parts[0], flags & (Detail | Unpowered), this.clock)
        // 分拣器取货端可能伸到机身下面。悬停时整段外沿可见，避免只亮起带口。
        if (tone === 'hover') material.depthTest = false
        const compile = material.onBeforeCompile
        const shaderKey =
          'arm/' + (ghost ? 'ghost' : outline ? 'outline' : tone ? 'highlight' : material.customProgramCacheKey())
        material.onBeforeCompile = (shader, renderer) => {
          compile.call(material, shader, renderer)
          shader.uniforms.armRate = {value: speed}
          shader.uniforms.armBelt = {value: new T.Vector2(belts & 1, (belts >> 1) & 1)}
          shader.uniforms.armClock = this.clock
          const input = shader.vertexShader
          shader.vertexShader =
            sorterShader +
            '\n' +
            (ghost
              ? input.replace('vec4(position,1.)', 'vec4(sorterPos(position),1.)')
              : tone
                ? input.replace('vec3 pos=position;', 'vec3 pos=sorterPos(position);')
                : input.replace('#include <begin_vertex>', 'vec3 transformed=sorterPos(position);'))
        }
        material.customProgramCacheKey = () => shaderKey
        return material
      },
    )
  }
  dispose(): void {
    for (const geo of [
      this.cube,
      this.plate,
      this.badgePlane,
      this.arc,
      this.pointer,
      this.reticle,
      this.beltStep,
      this.beltAnchor,
      this.portRing,
      this.dot,
      this.cap,
      this.ball,
    ])
      geo.dispose()
    for (const zone of this.zones.values()) zone.dispose()
    this.zones.clear()
    for (const mat of this.cache.values()) mat.dispose()
    for (const parts of this.painted.values()) for (const mat of parts) mat.dispose()
    this.highlighted.clear()
    for (const geometry of this.previews.values()) geometry.dispose()
    this.previews.clear()
    for (const bitmap of this.textures) bitmap.dispose()
    this.variants.dispose()
    this.towers.dispose()
    this.library.dispose()
  }
}

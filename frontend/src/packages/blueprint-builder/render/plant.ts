import * as T from 'three'
import {GRID_METERS} from '../../algorithm-viz/src/defaults'
import type {ModelEntry} from '../../algorithm-viz/src/render/models'

// =============== 量子化工厂玻璃与管线 ===============
// 放大到实录 100.20 秒的距离时，原本十余条边的罐顶轮廓会呈折线。只细分原玻璃组，
// 共享边只插值一次，按原罐体横径和顶高回投。其余模型、实体编号、碰撞和接驳点均不变。
export function refinePlantGlass(entry: ModelEntry, geo: T.BufferGeometry): void {
  const index = geo.index
  if (!index || !geo.groups.some((g) => entry.parts[g.materialIndex ?? 0]?.kind === 'glass')) return
  const p = Array.from(geo.getAttribute('position').array)
  const uv = Array.from(geo.getAttribute('uv').array)
  const out: number[] = []
  for (const group of geo.groups) {
    const start = group.start,
      end = start + group.count
    group.start = out.length
    if (entry.parts[group.materialIndex ?? 0]?.kind !== 'glass') {
      for (let i = start; i < end; i++) out.push(index.getX(i))
      continue
    }
    const edges = new Map<number, number>()
    function split(a: number, b: number) {
      const key = Math.min(a, b) * 65536 + Math.max(a, b)
      const id = edges.get(key)
      if (id !== undefined) return id
      const x = (p[3 * a] + p[3 * b]) * 0.5 * GRID_METERS - 2.9
      const y = (p[3 * a + 1] + p[3 * b + 1]) * 0.5 * GRID_METERS - 4.7
      const z = (p[3 * a + 2] + p[3 * b + 2]) * 0.5 * GRID_METERS + 0.1
      const scale = 1 / Math.max(0.5, Math.hypot(x / 1.37, y / 1.495, z / 1.37))
      const added = p.length / 3
      p.push((2.9 + x * scale) / GRID_METERS, (4.7 + y * scale) / GRID_METERS, (z * scale - 0.1) / GRID_METERS)
      uv.push((uv[2 * a] + uv[2 * b]) * 0.5, (uv[2 * a + 1] + uv[2 * b + 1]) * 0.5)
      edges.set(key, added)
      return added
    }
    for (let j = start; j < end; j += 3) {
      const a = index.getX(j),
        b = index.getX(j + 1),
        c = index.getX(j + 2)
      // 同一材质还被导轨下方的圆筒共用，只处理罐顶原三角形。
      if (Math.min(p[3 * a + 1], p[3 * b + 1], p[3 * c + 1]) * GRID_METERS < 4.68) {
        out.push(a, b, c)
        continue
      }
      const u = split(a, b),
        v = split(b, c),
        w = split(c, a)
      out.push(a, u, w, u, b, v, w, v, c, u, v, w)
    }
    group.count = out.length - group.start
  }
  geo.setAttribute('position', new T.Float32BufferAttribute(p, 3))
  geo.setAttribute('uv', new T.Float32BufferAttribute(uv, 2))
  geo.setIndex(out)
  geo.computeBoundingSphere()
}

export function domeFinish(glass: T.MeshStandardMaterial): void {
  glass.onBeforeCompile = (shader) => {
    shader.vertexShader =
      'varying vec3 dome;\n' +
      shader.vertexShader.replace(
        '#include <begin_vertex>',
        `#include <begin_vertex>
      dome=(position*${GRID_METERS}-vec3(2.9,4.7,-.1))/vec3(1.37,1.495,1.37);`,
      )
    shader.fragmentShader =
      'varying vec3 dome;\n' +
      shader.fragmentShader.replace(
        '#include <opaque_fragment>',
        `
      vec3 radial=dome/max(length(dome),.0001);
      float spanPixel=length(fwidth(radial));
      if(dome.y>-.01){
      float facing=abs(dot(normal,normalize(vViewPosition)));
      float rim=1.-smoothstep(.06,.63,facing);
      // 内衬六角纹以罐顶局部方向定位，不随相机漂移。
      vec2 d=vec2(atan(radial.z,radial.x)*3.819719,radial.y*4.6);
      vec2 span=vec2(1.,1.732051);
      vec2 a=mod(d,span)-.5*span;
      vec2 b=mod(d-.5*span,span)-.5*span;
      vec2 cell=abs(dot(a,a)<dot(b,b)?a:b);
      float h=max(dot(cell,vec2(.5,.8660254)),cell.x);
      float edge=smoothstep(.414,.497,h);
      float pattern=(1.-smoothstep(.20,.66,radial.y))*(1.-smoothstep(.025,.11,spanPixel));
      float arc=pow(max(0.,1.-abs(radial.y-.89)*21.),2.);
      vec3 tint=vec3(.011,.018,.063)+vec3(.014,.016,.035)*(pattern*edge+arc*.32);
      float curvature=pow(max(0.,1.-abs(facing-.64)*7.),2.);
      outgoingLight=mix(tint+.16*min(outgoingLight,vec3(.16))+vec3(.006,.009,.019)*curvature,vec3(.002,.005,.017),rim);
      diffuseColor.a=mix(.71,.98,rim);
      }else{outgoingLight*=.14;diffuseColor.a=.89;}
      #include <opaque_fragment>`,
      )
  }
  glass.customProgramCacheKey = () => 'builder-quantum-glass'
}

// 原模型的蓝色遮罩保留涂装，未涂装区按原始钢管、阀门、轨道和面板的局部轮廓分色。
export const plantPaint = `
  #include <map_fragment>
  if(finish<.001)discard;
  float trim=smoothstep(.036,.25,diffuseColor.b-diffuseColor.r);
  vec3 casing=finish*vec3(1.,1.,1.04);
  float x=localPoint.x, y=localPoint.y, z=localPoint.z;
  vec3 delta=max(vec3(.005),fwidth(localPoint)*.66);
  float line=max(delta.x,delta.y);
  float coverage=1.-smoothstep(.04,.165,line);
  float r=length(localPoint.xz-vec2(2.9,-.1));
  float steel=0.;
  if(y>3.10&&r<1.67){
    // 反应罐外圈、开口的亮边和深蓝内胆。
    if(r<1.22 && y>3.3 && y<4.72)casing*=vec3(.3,.47,.87);
    else if(y>3.37 && y<5.07){
      casing*=1.62+.59*smoothstep(3.81,4.83,y);
      casing+=coverage*vec3(.16)*(1.-smoothstep(.009,.014+delta.y,abs(y-4.70)));
      steel=.66;
    }
  }
  if(abs(z+1.4)<.008 && y<.95){
    float rib=abs(fract((x+2.44)/.985)-.5);
    casing*=1.+2.*smoothstep(.431-delta.x,.475+delta.x,rib);
    float frame=max(rib,.52*abs(y-.45)*2.);
    casing*=1.-.52*coverage*(1.-smoothstep(.009,.014+line,abs(frame-.367)));
  }
  if(z< -1.18&&y<1.17){
    if(y>1.036&&x>-2.44&&x<1.5)casing+=.72;
    else if(x< -2.48||x>1.65){
      vec2 panel=vec2(x<0.?x+2.96:x-2.25,y-.45);
      float relief=max(max(abs(panel.x)*.78,abs(panel.y)),panel.x*.61+panel.y*.82-.068);
      casing*=1.-.31*coverage*(1.-smoothstep(.008,.013+line,abs(relief-.32)));
    }
  }
  if(z< -1.25 && y>1.24&&y<1.94 && x>1.88&&x<2.60){
    float rib=abs(fract((x-2.241)*6.)-.5);
    casing+=.17;
    casing*=.42+.58*smoothstep(.04,.38,rib);
    steel=.7;
  }
  if(x>.60&&x<1.52&&z< -1.13&&y>1.25&&y<2.34){
    float seam=max(max(abs(x-1.035)*1.16,abs(y-1.82)),abs(x-.79*y+.4)-.009);
    casing*=1.-.33*coverage*(1.-smoothstep(.007,.015+line,abs(seam-.334)));
  }
  if(finish>.445 && finish<.50)steel=1.;
  if(y>3.01&&y<3.05&&x< -2.1){
    float rail=abs(z-.4);
    casing+=vec3(.70)*smoothstep(.219,.276,rail);
    steel=.95;
  }
  if(y>3.02&&y<3.235&&length(localPoint.xz-vec2(1.164,-.10))<.39){
    float rValve=length(localPoint.xz-vec2(1.164,-.10));
    casing*=1.42+1.2*smoothstep(.28,.32,rValve);
    casing+=.54*(1.-smoothstep(.08,.119,rValve));
    steel=.88;
  }
  if(y>3.05&&x<-.62&&x>-2.18&&abs(z-.4)<.66){
    casing+=.22*coverage*(1.-smoothstep(.008,.019+delta.z,abs(abs(z-.4)-.56)));
    steel=.69;
  }
  vec3 paint=vec3(.097,.515,.817)*(1.-.18*smoothstep(.155,.23,diffuseColor.b));
  diffuseColor.rgb=mix(casing,paint,trim);
  steel*=1.-trim;
  // 实录 01:40.20，阀座压边、回转轨和滑座分别落在不同高度。只在各自朝上的面绘制。
  float footprint=max(delta.x,delta.z);
  float fine=1.-smoothstep(.026,.072,footprint);
  if(fine>0.){
    vec2 pad=vec2(x,z-.4);
    float margin=1.;
    float strip=1.;
    if(abs(y-2.829)<.004&&x< -1.04){
      float loop=length(vec2(min(x+2.72,0.),pad.y));
      margin=abs(loop-.69);
      strip=abs(loop-1.101);
      if(loop>.801)diffuseColor.rgb=mix(diffuseColor.rgb,vec3(.06,.43,.72),smoothstep(.785,.81+footprint,loop));
    }else if(x> .24&&x<1.85&&y>2.93&&y<3.16){
      float panel=max(.504-x,abs(z+.1)-.634);
      margin=abs(panel);
      strip=abs(panel-.026);
      if(x<.39)diffuseColor.rgb*=vec3(.14,.18,.52);
    }else if(x< -2.065&&abs(y-3.036)<.004){
      float radius=length(vec2(min(x+3.18,0.),pad.y));
      margin=abs(radius-.20);
      strip=abs(radius-.263);
      diffuseColor.rgb*=vec3(.48,.54,.9);
    }else if(abs(y-3.33)<.004&&abs(x+1.54)<.5&&abs(pad.y)<.59){
      float joint=max(abs(x+1.54)-.16,abs(pad.y)-.131);
      diffuseColor.rgb=vec3(.103,.129,.239)+vec3(.06)*float(joint<0.);
      margin=min(abs(joint),abs(abs(pad.y)-.389));
      strip=abs(abs(pad.y)-.523);
    }else if(x> .76&&x<1.55&&y>3.06&&y<3.224){
      float rim=length(localPoint.xz-vec2(1.164,-.10));
      margin=min(abs(rim-.263),abs(rim-.125));
      strip=abs(rim-.309);
    }
    float seam=fine*(1.-smoothstep(.006,.011+footprint,margin));
    float bevel=fine*(1.-smoothstep(.004,.014+footprint,strip));
    diffuseColor.rgb*=1.-.65*seam;
    float wear=(abs(y-2.829)<.004||x>.24) ? .13 : .87;
    diffuseColor.rgb+=vec3(.9,.92,1.)*(bevel*wear);
  }
`

// 低多边形钢管的三条平行高光由管轴和视线决定，沿管壁连续移动。
export const plantSpecular = `
  if(steel>0.){
    float up=abs(dot(normal,bpUp.xyz));
    float sheen=pow(max(0.,1.-abs(up-.64)*2.5),3.);
    float edge=1.-min(1.,abs(dot(normal,normalize(vViewPosition))));
    float reflection=.41+.39*up+.34*edge+.92*sheen;
    if(finish>.445&&finish<.50){
      float u=(localPoint.y-1.589)/.254;
      reflection=.31+.34*up+3.95*(1.-smoothstep(.008,.038+delta.y,abs(fract(u+.307)-.5)*.254));
    }
    outgoingLight*=mix(1.,reflection,steel);
  }
`

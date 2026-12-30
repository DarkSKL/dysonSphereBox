import * as T from 'three'
import {RADIUS} from '../planet'

// =============== 轨道视角地貌 ===============
// 地貌只用于观察方位。按球面单位向量取样，赤道接缝两侧、南北极各自连续。
// 着色器仅在首次拉远时将海拔、山脊、干湿度和云量烘进四个通道。旋转和缩放时复用同一张图。
const atlasFragment = `
precision highp sampler3D;
uniform sampler3D seeds;
varying vec2 pos;
vec4 noiseAt(vec3 p){
  vec3 w=fract(p);
  return texture(seeds,(floor(p)+w*w*(3.-2.*w)+.5)/64.)*2.-1.;
}
const mat3 turn=mat3(.00,.80,.60, -.80,.36,-.48, -.60,-.48,.64);
vec3 spiral(vec3 p,vec3 axis,float scale,float spin){
  vec3 v=p-axis;
  float angle=spin*exp(-dot(v,v)*scale);
  return axis*dot(axis,p)*(1.-cos(angle))+p*cos(angle)+cross(axis,p)*sin(angle);
}
void main(){
  float lng=(pos.x-.5)*6.2831853, lat=(pos.y-.5)*3.14159265;
  vec3 n=vec3(sin(lng)*cos(lat),cos(lng)*cos(lat),sin(lat));
  // 大陆隆起与海边的细小分岔使用不同方向的噪声，山脊随板块弯折。
  vec3 p=n*1.84+vec3(4.7,15.2,11.1);
  vec4 current=noiseAt(p*1.4);
  p+=.32*current.xyz+.12*noiseAt(p*3.9).xyz;
  vec4 fb=noiseAt(p);
  float weight=.60, ridge=0., crest=1., crag=0.;
  for(int i=0;i<8;i++){
    p=turn*p*2.046+vec3(.32,2.9,1.76);
    vec4 q=noiseAt(p);
    fb+=weight*q;
    float band=1.-abs(q.g);
    if(i>0){
      ridge+=weight*band*band*crest;
      crest=clamp(2.12*band*band,0.,1.);
      crag=crag*.69+(q.a*.34+band-.65);
    }
    weight*=.61;
  }
  float belt=smoothstep(-.63,.55,fb.b);
  float hills=clamp((ridge-.15)*1.30+.24*crag,0.,1.)*(.23+.77*belt);
  float height=fb.r+.16*(hills-.25)-.067;
  float climate=fb.a+.34*current.w+.21*crag;
  // 云带沿纬向拉长，旋涡有独立的中心，避免云层跟着海岸线走。
  vec3 shear=noiseAt(n*11.).rgb+.51*noiseAt(n*29.).gbr;
  vec3 a=spiral(normalize(n+.023*shear),normalize(vec3(.66,-.92,-.33)),9.6,2.31);
  a=spiral(a,normalize(vec3(-.33,.83,.53)),9.,-2.18);
  float angle=a.z*.55+.09*sin(12.*a.z);
  a.xy=mat2(cos(angle),sin(angle),-sin(angle),cos(angle))*a.xy;
  vec3 wind=a*4.6+vec3(11.8,6.6,7.3);
  vec3 warp=noiseAt(wind*.86).xyz;
  wind+=.44*warp+.18*noiseAt(2.2*wind).xyz;
  wind.z*=1.84;
  float cloud=.285*warp.g+.21*shear.b;
  float gain=1.;
  for(int i=0;i<7;i++){
    vec4 curls=noiseAt(wind);
    cloud+=gain*curls.b;
    wind=turn*(wind+.126*curls.agr)*2.03;
    gain*=.68;
  }
  gl_FragColor=vec4(.5+.374*height,hills,.52+.49*climate,smoothstep(.137,1.22,cloud));
}`

export function bakeLandscape(renderer: T.WebGLRenderer, size: number): T.WebGLRenderTarget {
  const data = new Uint8Array(64 ** 3 * 4)
  let seed = 1723
  for (let i = 0; i < data.length; i++) {
    seed = (Math.imul(seed, 1664525) + 1013904223) >>> 0
    data[i] = seed >>> 24
  }
  const noise = new T.Data3DTexture(data, 64, 64, 64)
  noise.wrapR = noise.wrapS = noise.wrapT = T.RepeatWrapping
  noise.minFilter = noise.magFilter = T.LinearFilter
  noise.needsUpdate = true
  const target = new T.WebGLRenderTarget(size, size / 2, {
    wrapS: T.RepeatWrapping,
    minFilter: T.LinearMipmapLinearFilter,
    generateMipmaps: true,
    depthBuffer: false,
  })
  const paint = new T.ShaderMaterial({
    uniforms: {seeds: {value: noise}},
    vertexShader: `varying vec2 pos;void main(){pos=uv;gl_Position=vec4(position.xy,0.,1.);}`,
    fragmentShader: atlasFragment,
    depthTest: false,
    depthWrite: false,
  })
  const quad = new T.Mesh(new T.PlaneGeometry(2, 2), paint)
  quad.frustumCulled = false
  const scene = new T.Scene()
  scene.add(quad)
  const original = renderer.getRenderTarget()
  const shadow = renderer.shadowMap.enabled
  try {
    renderer.shadowMap.enabled = false
    renderer.setRenderTarget(target)
    renderer.render(scene, new T.Camera())
    return target
  } catch (error) {
    target.dispose()
    throw error
  } finally {
    renderer.setRenderTarget(original)
    renderer.shadowMap.enabled = shadow
    noise.dispose()
    paint.dispose()
    quad.geometry.dispose()
  }
}

// =============== 日照、地形法线和大气散射 ===============
const solarShader = `
uniform vec3 sunward;
uniform float landscape;
vec3 skyLight(float mu,float day){
  float light=smoothstep(-.32,.62,day);
  vec3 blue=mix(vec3(.005,.026,.11),vec3(.021,.32,.97),light);
  vec3 ice=vec3(.61,.93,1.)*smoothstep(-.17,.73,day);
  return blue*exp(-mu*6.4)+ice*exp(-mu*16.);
}`
export const landscapeShader = `
${solarShader}
uniform sampler2D relief;
uniform float clouds;
vec2 globeUv(vec3 n){
  float lng=dot(n.xy,n.xy)<1.e-12?0.:atan(n.x,n.y);
  return vec2(.5+lng*.159154943,.5+atan(n.z,length(n.xy))*.318309886);
}
vec3 globe(vec3 n,vec3 eye,float shadow){
  float mu=clamp(dot(n,eye),0.,1.);
  float light=dot(n,sunward);
  float daylight=smoothstep(-.12,.22,light);
  float noon=max(0.,light);
  float edge=1.-mu;
  vec2 st=globeUv(n);
  // 经度跨零、极区收束时按单位球的像素跨度选级，避免纹理接缝或放大极点。
  float stepSize=max(length(dFdx(n)),length(dFdy(n)));
  float cell=6.2831853/float(textureSize(relief,0).x);
  float mip=clamp(log2(max(.0001,stepSize/cell))-.28,0.,10.);
  vec4 field=textureLod(relief,st,mip);
  float level=field.r-.5, hills=field.g, rain=field.b;
  float latitude=abs(n.z);
  float land=smoothstep(-.003,.004,level);
  float polar=latitude+.023*(rain-.5)+.037*hills+.105*level;
  float cap=smoothstep(.954,.994,polar);
  float snow=max(cap,land*smoothstep(.75,.98,hills+.84*level+.29*latitude));
  float shore=smoothstep(-.120,.002,level);
  vec3 sea=mix(vec3(.004,.033,.118),vec3(.007,.145,.321),smoothstep(-.32,.012,level));
  sea=mix(sea,vec3(.038,.56,.52),shore*shore);
  float beach=1.-smoothstep(.002,.016,level);
  float desert=smoothstep(.36,.87,rain+.18*level-.3*latitude);
  vec3 forest=mix(vec3(.023,.106,.048),vec3(.212,.35,.088),smoothstep(.013,.68,rain));
  vec3 soil=mix(forest,vec3(.65,.364,.134),desert);
  soil=mix(soil,vec3(.27,.205,.142),smoothstep(.26,.78,hills));
  soil=mix(soil,vec3(.80,.658,.34),beach*.77);
  vec3 ground=mix(sea,soil,land);
  ground=mix(ground,vec3(.36,.59,.76)+vec3(.32,.26,.18)*smoothstep(.13,.95,cap+hills),snow);
  // 高程差沿球面东、北方向测量。用随视距变化的球面步长，消除屏幕导数造成的 2×2 色块。
  float arc=cell*exp2(mip)*.83;
  float parallel=max(.00001,length(n.xy));
  vec3 east=vec3(n.y,-n.x,0.)/parallel;
  vec3 polarAxis=cross(east,n);
  vec2 du=vec2(.159154943*arc/max(.03,parallel),0.);
  vec2 dv=vec2(0.,.318309886*arc);
  vec3 dx=textureLod(relief,st+du,mip).rgb-textureLod(relief,st-du,mip).rgb;
  vec3 dy=textureLod(relief,st+dv,mip).rgb-textureLod(relief,st-dv,mip).rgb;
  vec3 scale=vec3(.023,.015,-.002)/(2.*arc);
  vec3 grad=east*dot(dx,scale)+polarAxis*dot(dy,scale);
  float detail=mix(.57,1.,smoothstep(.05,.64,hills))*smoothstep(.005,.053,parallel);
  vec3 slope=normalize(n-grad*detail*mix(1.,.37,cap));
  float sun=clamp(dot(slope,sunward),0.,1.);
  float rock=max(land,cap);
  vec3 ambient=vec3(.006,.018,.049)+daylight*vec3(.15,.205,.275);
  vec3 lit=vec3(1.18,1.045,.89)*mix(noon,sun,rock*.88);
  vec3 color=ground*(ambient+lit*daylight);
  float reflection=clamp(dot(normalize(sunward+eye),n),0.,1.);
  float gleam=.15*pow(reflection,31.)+.75*pow(reflection,245.);
  color+=vec3(1.,.93,.74)*gleam*daylight*(1.-rock);
  // 薄云在海面和大陆上投影，面向地平线时可见云层与地面的视差。
  color*=mix(1.,shadow,daylight);
  if(clouds>.5){
    vec3 cloudN=normalize(n+eye*(.012/(mu+.16)));
    float cloud=textureLod(relief,globeUv(cloudN),mip).a;
    float swirl=textureLod(relief,globeUv(cloudN),mip+1.95).a;
    vec3 shadeN=normalize(n+sunward*(.012/(noon+.15)));
    float shade=textureLod(relief,globeUv(shadeN),mip+.85).a;
    color*=1.-.64*shade*daylight;
    vec3 cloudLight=vec3(.007,.019,.045)+vec3(.75,.88,1.)*smoothstep(-.106,.2,light)*.24+
      vec3(.9,.85,.79)*pow(max(0.,light+.03),.63);
    cloudLight+=vec3(.38,.13,.015)*exp(-abs(light-.07)*14.);
    color=mix(color,cloudLight*(1.+.32*(cloud-swirl)),cloud*(.61+.28*cloud));
  }
  vec3 haze=vec3(.059,.24,.72)*(.061+.55*edge*edge)*(.066+.934*daylight);
  color=color*(1.-edge*edge*.41)+haze+skyLight(mu,light);
  return color;
}
// 全球定位网使用连续的 15 度经纬线，经纬分开计算像素宽度，避免地平线附近横线变粗。
vec3 atlasGrid(vec3 n,float mu){
  vec2 clock=(globeUv(n)-.5)*vec2(24.,12.);
  float across=length(n.xy);
  vec2 east=vec2(n.y,-n.x);
  vec2 dx=vec2(dot(dFdx(n.xy),east),dot(dFdy(n.xy),east));
  float meridian=3.81972*length(dx)/max(.00001,dot(east,east));
  float parallel=length(vec2(dFdx(clock.y),dFdy(clock.y)));
  float line=max(rule(clock.x,meridian,.47)*smoothstep(.04,.19,across),rule(clock.y,parallel,.47));
  float equator=1.-smoothstep(.31,1.01,abs(clock.y)/max(parallel,.00001));
  float grid=gridActive*smoothstep(.12,.57,mu);
  vec3 guide=grid*(line*.026+equator*.058)*vec3(.35,.82,.91);
  vec3 draft=-grid*(line*.142+equator*.092)*vec3(1.,.54,.63);
  return mix(draft,guide,landscape);
}`

// =============== 大气外缘与深空 ===============
// 环境球跟随相机平移。按视线到星心的距离计算光晕，深度测试自然排除地表、塔冠和前景。
// 用海拔图的不同尺度构造淡薄的星尘带，星空不需要额外贴图或动画时钟。
export function atmosphere(uniforms: {
  sunward: T.IUniform<T.Vector3>
  landscape: T.IUniform<number>
  relief: T.IUniform<T.Texture | null>
  overview: T.IUniform<number>
  nightMode: T.IUniform<number>
}) {
  const paint = new T.ShaderMaterial({
    uniforms,
    side: T.BackSide,
    depthWrite: false,
    vertexShader: `varying vec3 shell;void main(){shell=position;gl_Position=projectionMatrix*modelViewMatrix*vec4(position,1.);}`,
    fragmentShader: `
    ${solarShader}
    uniform sampler2D relief;
    uniform float overview;
    uniform float nightMode;
    varying vec3 shell;
    // 72 秒侧视时的天际线。视线与几何地平线之间的夹角决定天空颜色，不依赖屏幕高度。
    vec3 lowSky(vec3 ray){
      float r=length(cameraPosition);
      vec3 vertical=cameraPosition/r;
      float altitude=max(0.,dot(vertical,ray)+sqrt(max(0.,1.-${RADIUS * RADIUS}/(r*r))));
      float haze=exp(-altitude*6.8);
      vec3 night=vec3(.0074,.012,.061)+haze*vec3(.018,.067,.165);
      vec3 day=vec3(.054,.196,.479)+haze*vec3(.43,.501,.384);
      float glow=dot(ray,vec3(-.45,.71,.54))+.12*sin(dot(ray,vec3(8.,3.,-7.)));
      float band=exp(-11.*abs(glow));
      return mix(day,night,nightMode)+band*vec3(.015,.004,.029);
    }
    void main(){
      vec3 ray=normalize(shell);
      if(landscape<=0.){
        gl_FragColor=vec4(lowSky(ray),1.);
        #include <colorspace_fragment>
        return;
      }
      vec3 edge=cameraPosition-ray*dot(cameraPosition,ray);
      float h=max(0.,length(edge)/${RADIUS}-1.);
      float day=dot(normalize(edge),sunward);
      vec3 halo=skyLight(0.,day)*(.66*exp(-h*125.)+.108*exp(-h*31.));
      float belt=dot(ray,normalize(vec3(.55,.22,-.8)));
      vec2 p=vec2(.5+atan(ray.x,ray.y)*.159155,.5+atan(ray.z,length(ray.xy))*.31831);
      // 在另一组球面坐标取第二层星尘。两层都沿纹理 U 方向周期环绕。
      vec2 q=vec2(.5+atan(ray.y,ray.z)*.159155,.5+atan(ray.x,length(ray.yz))*.31831);
      float broad=textureLod(relief,q,3.).r;
      float fine=textureLod(relief,vec2(p.x*6.,p.y),1.).r;
      float nebula=exp(-abs(belt+.034*(broad-.5))*11.);
      float dust=nebula*(.06+.67*abs(fine-.48)+.55*broad);
      vec3 tint=mix(vec3(.0014,.008,.030),vec3(.024,.012,.036),smoothstep(.28,.7,broad));
      vec3 sky=vec3(.00061,.002125,.00972);
      vec3 mist=tint*(dust+.047*broad)+vec3(.0001,.00042,.0016);
      if(overview<1.)sky=mix(lowSky(ray),sky,overview);
      gl_FragColor=vec4(sky+landscape*(mist+halo*(1.-smoothstep(.08,.18,h))),1.);
      #include <colorspace_fragment>
    }`,
  })
  const shell = new T.Mesh(new T.SphereGeometry(1540, 32, 20), paint)
  shell.visible = false
  shell.renderOrder = 1
  return shell
}

/** 按亮度分布生成固定星空，亮星保留柔光。相机旋转时星点始终指向原来方向。 */
export function starField(landscape: T.IUniform<number>) {
  const count = 16384
  const xyz = new Float32Array(count * 3)
  const properties = new Float32Array(count * 2)
  const galactic = new T.Vector3(0.55, 0.22, -0.8).normalize()
  const star = new T.Vector3()
  let seed = 53
  const random = () => (seed = (Math.imul(seed, 1664525) + 1013904223) >>> 0) / 4294967296
  for (let i = 0; i < count; i++) {
    const a = 2 * Math.PI * random(),
      z = random() * 2 - 1,
      r = Math.sqrt(1 - z * z)
    star.set(r * Math.cos(a), r * Math.sin(a), z)
    if (i >= 11000) star.addScaledVector(galactic, -star.dot(galactic) * (0.78 + 0.22 * random())).normalize()
    star.multiplyScalar(1460).toArray(xyz, 3 * i)
    properties[2 * i] = Math.pow(random(), 4) * (i < 11000 ? 1 : 0.34)
    properties[2 * i + 1] = random()
  }
  const geometry = new T.BufferGeometry()
  geometry.setAttribute('position', new T.BufferAttribute(xyz, 3))
  geometry.setAttribute('magnitude', new T.BufferAttribute(properties, 2))
  const material = new T.ShaderMaterial({
    uniforms: {landscape, ratio: {value: 1}},
    transparent: true,
    depthWrite: false,
    blending: T.AdditiveBlending,
    vertexShader: `
      uniform float ratio;
      attribute vec2 magnitude;
      varying vec2 star;
      void main(){
        gl_Position=projectionMatrix*modelViewMatrix*vec4(position,1.);
        star=magnitude;
        gl_PointSize=(1.65+1.6*star.x+6.*pow(star.x,14.))*ratio;
      }`,
    fragmentShader: `
      uniform float landscape;
      varying vec2 star;
      void main(){
        vec2 p=gl_PointCoord-.5;
        float flare=pow(star.x,14.);
        float d=dot(p,p);
        float core=exp(-d*(17.+120.*flare));
        float halo=exp(-d*16.)*flare*.28;
        vec3 tint=mix(vec3(.45,.69,1.),vec3(.94,.96,1.),star.y);
        if(star.y>.88)tint=vec3(1.,.82,.6);
        gl_FragColor=vec4(tint,(core+halo)*(.14+star.x)*mix(.61,1.,landscape));
        #include <colorspace_fragment>
      }`,
  })
  const stars = new T.Points(geometry, material)
  stars.frustumCulled = false
  return stars
}

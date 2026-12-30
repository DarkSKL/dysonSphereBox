import {CanvasTexture, RepeatWrapping} from 'three'

// =============== 铺装板与施工网格 ===============
// 实录 59.91、100.20、186 秒可见成对的三列孔、搭接缝和中央卡扣。只绘制一次无色凹凸遮罩。
// 红通道保留板缝，绿通道额外带孔，缩远时由 mip 逐级滤去亚像素细节。
export function foundationMap(): CanvasTexture {
  const canvas = document.createElement('canvas')
  canvas.width = canvas.height = 256
  const c = canvas.getContext('2d')!
  const strip = (x: number, y: number, w: number, h: number, value: number) => {
    c.fillStyle = 'rgb(' + value + ',' + value + ',128)'
    c.fillRect(x, y, w, h)
  }
  strip(0, 0, 256, 256, 128)
  for (const y of [0, 128, 256]) {
    strip(0, y - 2, 256, 2, 108)
    strip(0, y, 256, 2, 139)
    for (let j = 0; j < 6; j++) strip(75 + j * 3, y + j, 106 - j * 6, 1, 153 - j * 2)
    strip(118, y, 20, 3, 88)
    for (const x of [6, 250]) {
      strip(x - 3, y - 9, 6, 18, 141)
      strip(x - 1, y - 5, 2, 10, 94)
    }
  }
  strip(0, 0, 1, 256, 100)
  strip(1, 0, 2, 256, 141)
  strip(254, 0, 2, 256, 116)
  for (const group of [111, 145])
    for (let row = -4; row <= 4; row++)
      for (let col = -1; col <= 1; col++) {
        const x = group + col * 9
        const y = 64 + row * 8
        c.fillStyle = '#809280'
        c.fillRect(x - 2, y, 5, 4)
        c.beginPath()
        c.arc(x, y, 2.52, 0, Math.PI * 2)
        c.fillStyle = '#801980'
        c.fill()
      }
  const map = new CanvasTexture(canvas)
  map.wrapS = map.wrapT = RepeatWrapping
  map.flipY = false
  map.anisotropy = 4
  return map
}

// 施工面随星球固定，方位和米制光斑与镜头转动无关。接缝处显式给出连续的梯度，
// 跨越 ±180° 或地表纬带切换时无需让显卡从出现跳变的经度推算采样级别。
export const foundationShader = `
uniform sampler2D panels;
uniform float details;
uniform float eyeDistance;
float plate(vec2 p,vec2 fw,vec2 dx,float latitudeScale){
  vec2 st=vec2(p.y,p.x*.8+.25);
  vec2 slope=dx*latitudeScale;
  vec2 du=vec2(dFdx(p.y),slope.x*.8);
  vec2 dv=vec2(dFdy(p.y),slope.y*.8);
  // 在求完导数后退出，避免在斜视或缩远时读取对最终画面已没有贡献的贴图。
  float fade=(1.-smoothstep(.04,.155,max(fw.x,fw.y)))*details;
  if(fade<=0.)return 1.;
  vec2 visible=textureGrad(panels,st,du,dv).rg;
  vec2 cell=floor(st);
  float grain=fract(cell.x*.41421356+cell.y*.618034);
  float slot=step(.20,grain);
  float mark=mix(visible.x,visible.y,slot);
  return 1.+fade*((mark-.502)*1.44+(grain-.5)*.032);
}
vec3 groundLight(float radius2,float edge){
  float mid=smoothstep(18.,39.,eyeDistance);
  float power=exp(-radius2*mix(.0194,.0167,mid));
  vec3 cool=mix(vec3(.0095,.0132,.063),vec3(.021,.029,.101),mid);
  vec3 warm=mix(vec3(.364,.295,.13),vec3(.427,.341,.155),mid);
  return (cool+warm*power)*(1.-.24*smoothstep(.58,.98,edge));
}
vec3 constructionGrid(vec3 floorColor,vec2 p,vec2 fw,float minor,float pool,float alpha){
  vec2 q=p*.2;
  vec2 d=abs(fract(q+.5)-.5)/max(fw*.2,vec2(.000005));
  float dist=min(d.x,d.y);
  float line=max(rule(q.x,fw.x*.2,.91),rule(q.y,fw.y*.2,.91));
  float glow=max(0.,1.-dist*.25);
  line+=.143*glow*glow*(1.-smoothstep(.045,.28,max(fw.x,fw.y)));
  float cell=abs(p.y)/fw.y;
  float band=1.-smoothstep(.097-.5*fw.y,.097+.5*fw.y,abs(p.y));
  float center=1.-smoothstep(.05,.81,cell);
  // 实录近处大格线在施工灯外迅速变细，坡道中景仍可辨认每一格。以米制距离控制墨色，
  // 线宽仍按屏幕导数求取，避免穿过纬带或缩放时跳变。
  float broad=smoothstep(24.,36.,eyeDistance);
  float slope=pow(pool,mix(1.27,.84,broad));
  vec3 ambient=mix(vec3(.058,.099,.064),vec3(.031,.047,.034),broad);
  vec3 ink=ambient+slope*vec3(.17,.54,.171)+vec3(.014,.04,.019)*smoothstep(.47,.8,pool);
  vec3 highlight=mix(vec3(.125,.431,.132),vec3(.29,.931,.27),slope);
  if(gridInk.r>gridInk.g){
    ink=vec3(.43,.043,.048)+slope*vec3(.41,.074,.02);
    highlight=vec3(1.,.079,.092);
  }else if(gridInk.b>gridInk.g){
    ink=vec3(.014,.115,.34)+slope*vec3(.025,.218,.49);
    highlight=vec3(.028,.55,1.);
  }
  float accent=max(0.,1.-(cell-.097/fw.y)*.5);
  float sub=.141+.156*pool+broad*(.036+.218*smoothstep(.10,.38,pool));
  vec3 added=ink*max(line,minor*sub);
  vec3 regular=floorColor+added+.081*highlight*min(accent,1.);
  vec3 equator=(highlight+.15*floorColor)*(1.-.27*center);
  return mix(floorColor,mix(regular,equator,band),alpha);
}
`

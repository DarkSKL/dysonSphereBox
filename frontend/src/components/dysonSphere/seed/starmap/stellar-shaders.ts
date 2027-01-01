// 文件职责：解析绘制光球、色球层、衍射星芒、脉冲星喷流和吸积盘。
// 使用：恒星层以实例属性提供光年坐标、像素半径、光谱与亮度，在线性 HDR 空间预乘混合。
// 边界：远景天体采用随视角变化的解析投影，透镜弧是视觉近似，不参与星系物理计算。

import {HASH} from '../../../../packages/dyson-sphere/src/internal/shaders'

// =============== 天体局部坐标 ===============
// 说明：中心走真实透视，四角在裁剪空间展开，避免远景白矮星缩成亚像素。磁轴随相机和进动改变朝向。
export const stellarVertex = /* glsl */ `
attribute vec3 aWorld;
attribute vec4 aDisc;
attribute vec4 aDark;
attribute vec4 aLight;
uniform vec2 uViewport;
uniform float uTime;
varying vec2 vPoint;
varying vec4 vDisc;
varying vec4 vDark;
varying vec3 vLight;
varying vec3 vAxis;

void main() {
  vDisc = aDisc;
  vDark = aDark;
  vLight = aLight.rgb;
  float phase = aLight.a + uTime * .31;
  vec3 spin = normalize(vec3(.43, 1., -.19));
  vec3 tilt = normalize(cross(spin, vec3(0., 0., 1.)));
  if (aDisc.z > 3.5) {
    spin = normalize(vec3(-.38, .98, .35));
  } else {
    spin = normalize(spin + .16 * (tilt * cos(phase) + cross(spin, tilt) * sin(phase)));
  }
  vec4 center = modelViewMatrix * vec4(aWorld, 1.);
  vec3 axis = mat3(viewMatrix) * spin;
  vec3 sight = normalize(-center.xyz);
  vec2 projected = axis.xy - sight.xy * axis.z / max(sight.z, .001);
  vAxis = vec3(normalize(projected + vec2(.0001)), dot(axis, sight));
  float extent = aDisc.z > 3.5 ? 8. : aDisc.z > 2.5 ? 14. : 18.;
  vPoint = position.xy * extent;
  vec4 clip = projectionMatrix * center;
  clip.xy += vPoint * aDisc.x * 2. / uViewport * clip.w;
  gl_Position = clip;
}
`

// =============== 黑体光球与衍射 ===============
// 说明：光度驱动光球峰值，物理半径影响盘面尺寸。夜间只让高能内核越过泛光阈值，白天改用矿物色墨芯。
export const stellarFragment = /* glsl */ `
uniform float uTime;
uniform float uDay;
varying vec2 vPoint;
varying vec4 vDisc;
varying vec4 vDark;
varying vec3 vLight;
varying vec3 vAxis;
${HASH}

float bell(float d, float w) {
  float v = d / w;
  return exp(-v * v);
}

float flow(vec2 p) {
  vec2 i = floor(p), f = fract(p);
  f *= f * (3. - 2. * f);
  return mix(mix(hash12(i), hash12(i + vec2(1.,0.)), f.x),
             mix(hash12(i + vec2(0.,1.)), hash12(i + vec2(1.)), f.x), f.y);
}

vec4 photosphere(vec2 p, float r, float aa) {
  bool giant = abs(vDisc.z - 1.) < .5;
  bool dwarf = abs(vDisc.z - 2.) < .5;
  float energy = clamp(vDisc.w, .2, 2.65);
  float d = max(0., r - .92);
  float disc = 1. - smoothstep(1. - aa, 1. + aa, r);
  float heat = 1. - smoothstep(.11, .89, r);
  vec3 spectrum = pow(max(vDark.rgb, vec3(0.)), vec3(1.38));
  float textureLight = 1.;
  if (r < 1.5 && vDisc.x > 5.) {
    float z = sqrt(max(0., 1. - r * r));
    vec2 surface = p * (1.4 - .5 * z) + vec2(uTime * .045, 0.);
    float granules = flow(surface * 14.) * .45 + flow(surface * 4.) * .55;
    textureLight += (granules - .5) * smoothstep(5., 18., vDisc.x) * .46;
  }
  float power = dwarf ? 1.74 : 1.07 + energy * .22;
  float warm = smoothstep(.48, .9, spectrum.r - spectrum.b) * smoothstep(3., 8., vDisc.x);
  vec3 body = mix(spectrum * .92, vec3(power) * mix(vec3(1.), vec3(1.1,.78,.35), warm), heat) * textureLight;
  float corona = .28 * exp(-d * 2.42) + .066 * exp(-d * .74)
    + (giant ? .022 : .016) * exp(-d * .27);
  corona *= (.34 + .29 * energy) * (dwarf ? .43 : 1.);
  float spikes = 0.;
  if (vDark.a > 0.) {
    vec2 offset = abs(p) / max(.055, aa * .95);
    float x = exp(-offset.y * 1.18) * exp(-abs(p.x) * .48);
    float y = exp(-offset.x * 1.23) * exp(-abs(p.y) * .61);
    spikes = (x + y) * vDark.a * mix(.16, .34, smoothstep(3., 10., vDisc.x));
  }
  float fade = 1. - smoothstep(10., 17.9, r);
  vec3 light = mix(spectrum * corona, body, disc)
    + mix(spectrum, vec3(1.), .22) * spikes;
  light += spectrum * exp(-.18 * d) * .022 * smoothstep(4., 9., vDisc.x);
  float ink = min(1., disc + .47 * exp(-d * 2.4) + .06 * exp(-d * .53) + spikes * .74);
  vec3 pigment = mix(vLight * 1.2, vLight * .46, heat);
  return mix(vec4(light, disc), vec4(pigment * ink, ink), uDay) * fade;
}

// 说明：沿观察射线穿过三维磁轴双锥的部分积分。以离磁轴最近点为采样中心，避免细喷流在远景欠采样。
// 边界：速度只用于相对亮度和流光，观察者朝向的一极更亮，视线接近磁轴时两极会自然缩短。
vec3 jetVolume(vec2 p, float aa) {
  float cosine = vAxis.z;
  float sine = max(.06, sqrt(max(0., 1. - cosine * cosine)));
  float height = p.y / sine;
  if (abs(p.x) > 2.4 || abs(p.y) > 13.4 * sine + 1.3) return vec3(0.);
  float dz = min(5., (.13 + min(13., abs(height)) * .064) / sine);
  vec3 beam = vec3(0.);
  for (int i = -2; i <= 2; ++i) {
    float z = clamp(height * cosine, -13., 13.) + float(i) * dz * .76;
    float axial = p.y * sine + z * cosine;
    float h = abs(axial) / 13.4;
    float rho = length(vec2(p.x, p.y * cosine - z * sine));
    float w = .13 + h * .91;
    float noise = flow(vec2(rho * 5., abs(axial) * 1.74 - uTime * 3.9));
    float sheath = bell(rho - w * .61, w * .64) * (.14 + .51 * noise);
    float spine = bell(rho, max(.087, aa) + h * .13);
    float boost = 1. / (1. - sign(axial) * cosine * .36);
    float fade = (1. - smoothstep(.08, 1., h)) * exp(-h * 1.62);
    vec3 color = mix(vec3(.065,.65,1.32), vec3(.32,.12,.94), smoothstep(.04,.84,h));
    beam += color * (sheath * .48 + spine) * fade * boost * boost;
  }
  return beam;
}

vec4 pulsar(vec2 p, float r, float aa) {
  vec3 jet = jetVolume(p, aa);
  float phase = fract(uTime * .42);
  float radial = length(vec2(p.x, p.y / (.34 + abs(vAxis.z) * .34)));
  float ring = bell(radial - 1.6 - 2.35 * phase, max(.07, aa * 1.65)) * (1. - phase) * .34;
  float pulse = .92 + .08 * sin(uTime * 4.8);
  float core = 1. - smoothstep(.5, 1. + aa, r);
  float haze = .5 * exp(-r * 1.28) + .029 * exp(-r * .37);
  vec3 light = vec3(.18,.39,1.) * haze + (jet + vec3(.28,.55,1.) * ring) * pulse;
  light += vec3(1.7,2.2,2.8) * core;
  float ink = min(1., core + jet.b * .79 + haze + ring * 1.74);
  vec3 pigment = mix(vec3(.085,.053,.21), vLight * .46, core);
  return mix(vec4(light, core), vec4(pigment * ink, ink), uDay);
}

// 说明：压扁盘面并将远侧光路弯成视界上方的次像，内缘按半径升温，叠加多普勒明暗与差速旋转的细流。
// 边界：黑色视界以不透明遮挡写入，背景星和后方光盘都不能穿透核心。
vec4 singularity(vec2 p, float r, float aa) {
  float tilt = .16 + .26 * abs(vAxis.z);
  float rr = length(vec2(p.x, p.y / tilt));
  float angle = atan(p.y, tilt * p.x + .0001);
  float inner = smoothstep(1.08, 1.46, rr);
  float outer = 1. - smoothstep(1.55, 4.45, rr);
  float spiral = angle - uTime * 1.4 / max(1., rr) + rr * 4.;
  float filament = flow(vec2(sin(spiral) * 4. + rr * 9., cos(spiral) * 4. + rr * 12.));
  float bands = .5 + filament * .8 + .14 * sin(31. * rr + 2. * sin(spiral));
  float shift = 1. - .42 * p.x / max(.01, rr);
  float disc = inner * outer * bands * shift;
  float bent = length(vec2(p.x, (p.y - .15) * 1.22));
  float arc = bell(bent - 1.34, .16 + aa) * smoothstep(-.05, .55, p.y) * .74;
  arc += bell(r - 1.18, .075 + aa) * .24;
  float rim = bell(r - 1.04, max(.056, aa)) * 1.62;
  float shadow = 1. - smoothstep(.87 - aa, .965 + aa, r);
  float heat = 1. - smoothstep(1.32, 3.6, rr);
  vec3 fire = mix(vec3(.25,.023,.071), vec3(1.,.27,.049), heat);
  fire = mix(fire, vec3(1.56,.95,.41), heat * heat);
  vec3 glow = fire * disc + vec3(1.,.46,.13) * arc * shift + vec3(1.48,1.,.58) * rim;
  glow += vec3(.066,.013,.24) * exp(-max(0., r - 1.) * .67) * .55;
  // 内缘沿盘面单独扩散，限制盘面亮度，防止全屏泛光穿过视界。
  glow += vec3(.38,.105,.036) * bell(r - 1.12, .33);
  glow *= .94 / max(.94, dot(glow, vec3(.2126,.7152,.0722)));
  float ink = clamp(disc + arc + rim * .72 + .12 * exp(-r), 0., 1.);
  vec3 mineral = mix(vec3(.13,.027,.067), vec3(.64,.22,.037), heat);
  vec4 result = mix(vec4(glow, clamp(disc, 0., 1.)), vec4(mineral * ink, ink), uDay);
  return mix(result, vec4(0., 0., 0., 1.), shadow) * (1. - smoothstep(5.6, 7.9, r));
}

void main() {
  if (vDisc.y <= .001) discard;
  float r = length(vPoint);
  float aa = .57 / vDisc.x;
  vec2 p = vec2(dot(vPoint, vec2(vAxis.y, -vAxis.x)), dot(vPoint, vAxis.xy));
  vec4 star;
  if (vDisc.z > 3.5) star = singularity(p, r, aa);
  else if (vDisc.z > 2.5) star = pulsar(p, r, aa);
  else star = photosphere(vPoint, r, aa);
  float exposure = mix(vDisc.y * vDisc.y, vDisc.y, uDay);
  gl_FragColor = vec4(star.rgb * exposure, star.a * vDisc.y);
}
`

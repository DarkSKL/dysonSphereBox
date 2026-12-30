import {Color, DoubleSide, ShaderMaterial} from 'three'

// =============== 接驳点材质 ===============
// 同一张切平面上画边框和方向。槽面沿建筑端口朝向，带面沿实际物流方向；全部材质由 Palette 复用和释放。
const tones = {
  aim: 0xffbb41,
  vacant: 0xffdb85,
  first: 0x00d6ff,
  second: 0x45f3a9,
  busy: 0x8195a7,
  error: 0xff4054,
} as const
export type SocketTone = keyof typeof tones
export type SocketShape = 'plate' | 'ring' | 'joint'

/** 预览层独享，锁定端用四角框，传送带用圆环。占用与冲突分别用斜杠和叉号，避免仅靠颜色辨认。 */
export function socketMaterial(tone: SocketTone, shape: SocketShape): ShaderMaterial {
  return new ShaderMaterial({
    name: 'socket-' + tone + '-' + shape,
    transparent: true,
    depthTest: false,
    depthWrite: false,
    side: DoubleSide,
    forceSinglePass: true,
    uniforms: {
      tint: {value: new Color(tones[tone])},
      rounded: {value: shape !== 'plate'},
      dotOnly: {value: shape === 'ring'},
      blocked: {value: tone === 'busy'},
      invalid: {value: tone === 'error'},
      vacant: {value: tone === 'vacant'},
      hold: {value: tone === 'first'},
    },
    vertexShader: `
      varying vec2 p;
      void main() {
        p = uv * 2.0 - 1.0;
        gl_Position = projectionMatrix * modelViewMatrix * instanceMatrix * vec4(position, 1.);
      }`,
    fragmentShader: `
      varying vec2 p;
      uniform vec3 tint;
      uniform bool rounded, dotOnly, blocked, invalid, hold, vacant;
      void main() {
        vec2 a = abs(p);
        float r = rounded ? length(p) : max(max(a.x, a.y), (a.x + a.y + .16) * .5);
        float w = clamp(fwidth(r) * .58, .009, .095);
        float edge = 1. - smoothstep(1. - 2. * w, 1., r);
        float line = smoothstep(.79 - w, .79 + w, r) * (1. - smoothstep(.92 - w, .92 + w, r));
        float corners = smoothstep(.39 - w, .39 + w, min(a.x, a.y));
        vec3 base = mix(vec3(.003, .019, .046), tint, (blocked ? .12 : .24) + r * r * .25);
        vec3 c = mix(base, vec3(.003, .012, .028), smoothstep(.63, .74, r));
        c = mix(c, mix(tint, vec3(1.), corners * (hold ? .94 : .58)), line);
        float alpha = max(blocked ? .43 : .78, line);
        float symbol = max(abs(p.y - .23 + a.x * .9) - .12, a.x - .41);
        if (invalid) symbol = max(abs(a.x - a.y) - .139, max(a.x, a.y) - .36);
        else if (blocked) symbol = max(abs(p.y - p.x) - .10, max(a.x, a.y) - .38);
        else if (vacant) symbol = abs(length(p) - .26) - .06;
        else if (dotOnly) symbol = length(p) - .205;
        float ink = 1. - smoothstep(-w, w, symbol);
        c = mix(c, blocked ? tint : vec3(1.), ink);
        gl_FragColor = vec4(c, edge * max(alpha, ink));
        #include <colorspace_fragment>
      }`,
  })
}

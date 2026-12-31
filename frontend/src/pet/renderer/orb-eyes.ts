import { clamp, ease, mix, type Surface } from './orb-surface'
import type { Tone } from './palette'
import { eyeSignal, isSignalState } from './orb-signals'
import type { Eye, Pose } from './orb-motion'

// =============== 眼睑与弧线 ===============
// 说明：同一条连续轮廓从长椭圆收成弯弧，眼睑独立切入，闭合时保留圆润的收笔。
function contour(e: Eye, x: number, y: number) {
  const w = Math.max(.001, e.w * .5), h = Math.max(.001, e.h * .5)
  const u = x / w, u2 = u * u
  y -= e.tilt * x + e.bow * (u2 - .38)
  // 两肩略饱满，短轴压缩时补偿弧线两侧的投影厚度。
  const scale = 1 + Math.min(1, u2) * (.19 + .48 * Math.min(1, Math.abs(e.bow) / w))
  const v = y / (h * scale)
  const r2 = u2 + v * v, radius = Math.sqrt(r2)
  // 屏幕中心取短轴距离，向边缘连续过渡到法向距离，空心眼收合时不会分裂出实心块。
  const minor = Math.min(w, h)
  const gradient = Math.sqrt((u / w) ** 2 + (v / (h * scale)) ** 2 + Math.max(0, 1 - r2) / (minor * minor))
  let d = (radius - 1) * Math.max(1, radius) / gradient
  if (e.lid || e.lower || e.slope || e.curve) {
    const top = (e.lid - 1) * h + e.slope * x + e.curve * (u2 - 1)
    const bottom = h * (1 - e.lower) - .032 * h * u2
    d = Math.max(d, (top - y) / Math.sqrt(1 + e.slope ** 2), y - bottom)
  }
  if (e.star) {
    const ray = Math.sqrt(Math.abs(u)) + Math.sqrt(Math.abs(y / h))
    d = mix(d, (ray - 1.12) * Math.min(w, h), e.star)
  }
  return d
}

export function clearOfEyes(p: Pose, x: number, y: number) {
  const side = x < p.x ? -1 : 1
  const e = side < 0 ? p.left : p.right
  const dx = x - p.x - p.gap * side - e.x, dy = y - p.y - e.y
  return ease(.032, .117, contour(e, dx, dy))
}

// =============== 屏幕发光 ===============
// 说明：色值只在每只眼开始绘制时解析。图案和亮芯共用眼睑遮罩，暗部不描边。
export type EyeTransition = { state: string, age: number, tone: Tone }

function eyeLights(s: Surface, p: Pose, e: Eye, side: number, state: string, age: number,
                   previous: EyeTransition | undefined, k: number, excitation: number) {
  const from = previous?.tone ?? p.tone
  const signal = isSignalState(state)
  const prior = previous && isSignalState(previous.state) ? previous : undefined
  const cx = p.x + p.gap * side + e.x, cy = p.y + e.y
  const small = 1 - ease(20, 52, s.cssRadius)
  const power = clamp(p.power * e.brightness)
  if (power <= 0) return
  const closed = 1 - ease(.115, .235, e.h)
  const open = ease(.115, .275, e.h * (1 - .5 * (e.lid + e.lower)))
  const patterned = mix(prior ? 1 : 0, signal ? 1 : 0, k) * open
  // 低功率下只托住闭眼的亮芯，关机仍随电量归零。
  const gain = mix(power, Math.sqrt(power), closed)
  const w = e.w * .5, h = e.h * .5
  const mid = (e.lid - e.lower) * h * .5
  const half = Math.max(.01, h * (1 - .5 * (e.lid + e.lower)))
  const halo = power * (1 - .72 * patterned) * (1 - .64 * e.hollow) * (.87 + .18 * excitation)
  const aura = (tone: Tone, weight: number) =>
    s.glow(cx, cy + mid, w * 1.63 + .15, half * 1.28 + .17 + Math.abs(e.bow) * .55, tone, halo * weight)
  if (k < 1 && from !== p.tone) aura(from, 1 - k)
  aura(p.tone, from === p.tone ? 1 : k)

  const ink = (index: 0 | 1 | 2) => {
    const a = parseInt(s.ink(from)[index].slice(1), 16)
    const b = parseInt(s.ink(p.tone)[index].slice(1), 16)
    return [16, 8, 0].map(shift => mix((a >> shift) & 255, (b >> shift) & 255, k))
  }
  const edge = ink(0), core = ink(1), glow = ink(2)
  const rim = mix(Math.min(w, h) + .016, .04 + .037 * small, e.hollow)
  const pad = .073
  const reach = h + Math.abs(e.tilt) * w + Math.abs(e.bow)
  const texture = .045 * ease(52, 86, s.cssRadius)
  s.screen(cx, cy, w + pad, reach + pad, (x, y, px, data, i) => {
    let d = contour(e, x, y)
    if (e.hollow > 0) d = Math.max(d, -d - rim)
    if (d >= pad) return
    let alpha = ease(.63 * px, -.63 * px, d)
    let hot = ease(.002, -.031 + .014 * closed, d) * (.87 + .09 * excitation)
    if (patterned > .001 && alpha > 0) {
      const u = x / Math.max(.001, w)
      const v = (y - e.tilt * x - e.bow * (u * u - .38) - mid) / half
      const old = prior ? eyeSignal(prior.state, prior.age, side, u, v) : 1
      const next = signal ? eyeSignal(state, age, side, u, v) : 1
      const level = clamp(mix(1, mix(old, next, k), open))
      const intensity = Math.pow(level, .78 - .25 * small)
      alpha *= .018 + .982 * intensity
      hot = mix(hot, .92 * ease(.003, -.018, d), patterned)
    }
    const fringe = .31 * (1 - patterned) * ease(pad, 0, d) ** 2 * (1 - alpha)
    if (alpha + fringe < .002) return
    const grain = texture ? 1 - texture * (.5 + .5 * Math.cos(176 * y)) : 1
    for (let channel = 0; channel < 3; channel++) {
      const light = mix(edge[channel], core[channel], hot) * grain
      data[i + channel] = mix(light, glow[channel], fringe / (alpha + fringe))
    }
    data[i + 3] = 255 * (alpha * gain + fringe * power)
  })
}

export function eyes(s: Surface, p: Pose, state: string, age: number,
                     previous: EyeTransition | undefined, k: number, excitation: number) {
  if (p.power <= 0) return
  eyeLights(s, p, p.left, -1, state, age, previous, k, excitation)
  eyeLights(s, p, p.right, 1, state, age, previous, k, excitation)
}

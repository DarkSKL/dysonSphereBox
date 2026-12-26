import { clamp, ease, mix, type Surface } from './orb-surface'
import type { Tone } from './palette'
import { insideHeart, eyeSignal, isSignalState } from './orb-signals'
import type { Eye, Pose } from './orb-motion'

// 用有符号距离描述眼睛轮廓，上下眼睑各自裁剪，独立于眼球倾角。
function contour(e: Eye, x: number, y: number) {
  const w = e.w / 2, h = e.h / 2
  const r = Math.min(w, h)
  const span = Math.max(.04, w - r * .75)
  const u = Math.min(1, Math.abs(x) / span)
  y -= e.tilt * x + e.bow * (u * u - .4)
  const dx = Math.abs(x) - w + r
  const dy = Math.abs(y) - h + r
  let d = Math.hypot(Math.max(0, dx), Math.max(0, dy)) + Math.min(0, Math.max(dx, dy)) - r
  if (e.lid || e.lower || e.slope || e.curve) {
    const top = (e.lid - 1) * h + e.slope * x + e.curve * ((x / w) ** 2 - 1)
    d = Math.max(d, (top - y) / Math.hypot(1, e.slope), y - h * (1 - e.lower))
  }
  if (e.star) {
    const sparkle = (Math.sqrt(Math.abs(x)) + Math.sqrt(Math.abs(y))) ** 2 * .57 - w * .73
    d = mix(d, sparkle, e.star)
  }
  return d
}

function browY(e: Eye, x: number) {
  const u = x / (.45 * e.w)
  return (e.lid - 1) * e.h / 2 - Math.max(0, e.curve) - e.raise
    + e.rake * x + e.arch * (u * u - .46)
}

// 图形避开眼睛和眉毛，空心眼睛内部保持暗色。
export function clearOfEyes(p: Pose, x: number, y: number) {
  const side = x < p.x ? -1 : 1
  const e = side < 0 ? p.left : p.right
  const dx = x - p.x - p.gap * side - e.x
  const dy = y - p.y - e.y
  let d = contour(e, dx, dy)
  if (e.brow > .01 && Math.abs(dx) < .57 * e.w)
    d = Math.min(d, Math.abs(dy - browY(e, dx)) - .021)
  return ease(.032, .117, d)
}

function eyebrow(s: Surface, e: Eye, cx: number, cy: number, base: string, power: number, pitch: number) {
  if (e.brow < .008) return
  // 眉毛沿同一球面采样，两端逐渐收窄。
  const half = .45 * e.w * (.79 + .21 * e.brow)
  const n = s.instrument ? Math.max(1, Math.round(2 * half / pitch)) : Math.ceil(e.w / .011)
  const size = s.instrument ? pitch * .34 : s.small ? .029 : .024
  s.ctx.beginPath()
  for (let i = 0; i <= n; i++) {
    const u = i * 2 / n - 1
    const x = half * u
    const radius = size * (1 - .37 * u * u)
    s.led(cx + x, cy + browY(e, x), radius)
  }
  s.fill(base, power * e.brow)
}

function color(s: Surface, from: Tone, to: Tone, k: number, band: 0 | 1 | 2) {
  const b = s.ink(to)[band]
  if (from === to || k === 1) return b
  const a = s.ink(from)[band]
  const channel = (i: number) =>
    Math.round(mix(parseInt(a.slice(i, i + 2), 16), parseInt(b.slice(i, i + 2), 16), k))
  return `rgb(${channel(1)},${channel(3)},${channel(5)})`
}

export type EyeTransition = { state: string, age: number, tone: Tone }

function eyeLights(s: Surface, p: Pose, e: Eye, side: number, state: string, age: number,
                   previous: EyeTransition | undefined, k: number, excitation: number) {
  const from = previous?.tone ?? p.tone
  const signal = isSignalState(state) || state === 'lovestruck'
  const priorSignal = previous && isSignalState(previous.state) ? previous : undefined
  const cx = p.x + p.gap * side + e.x, cy = p.y + e.y
  // 仪表灯珠在高 DPI 仍保持相同的视觉间距，眼内图案使用稍密的采样。
  const d = s.instrument
    ? mix(.070, .054, ease(42, 71, s.cssRadius)) * (signal ? .78 : 1)
    : signal ? (s.small ? .021 : .014) : s.small ? .032 : .023
  const width = e.w / 2 + .055
  const height = e.h / 2 + Math.abs(e.tilt) * width + Math.abs(e.bow) + .06
  // 按亮度分批绘制点阵，眨眼时采样网格固定，避免边缘闪烁。
  const levels = signal ? 8 : 0
  const batches = Array.from({ length: levels + 1 }, (): number[] => [])
  const halfWidth = Math.max(.0001, e.w * .5)
  const halfHeight = Math.max(.0001, e.h * .5 * (1 - (e.lid + e.lower) * .5))
  const mid = (e.lid - e.lower) * e.h * .25
  const open = ease(.033, .114, halfHeight)
  const cols = Math.ceil(width / d), rows = Math.ceil(height / d)
  const edge = mix(Math.min(e.w, e.h) * .5, s.small ? .047 : .034, e.hollow)
  for (let j = -rows; j <= rows; j++) {
    const y = j * d
    // 下眼睑稍厚，在半垂眼睛上保留一条反光。
    const rim = edge + .076 * clamp(y / e.h * 2) * e.hollow * (1 - e.hollow)
    for (let i = -cols; i <= cols; i++) {
      const x = i * d
      let distance = contour(e, x, y)
      if (e.hollow > 0) distance = Math.max(distance, -distance - rim)
      const coverage = ease(.61 * d, -.53 * d, distance)
      if (coverage < .006) continue
      let band = 0
      if (signal) {
        const u = Math.max(-1, Math.min(1, x / halfWidth))
        const v = Math.max(-1, Math.min(1, (y - e.tilt * x - mid) / halfHeight))
        let sampled = clamp(eyeSignal(state, age, side, u, v))
        if (state === 'lovestruck') {
          const size = .56 + .09 * Math.cos((age - .21) * 7.48)
          sampled = insideHeart(u / size, (v - .07) / size) ? 1 : 0
        }
        // 边框独立于图案发光，眼睛闭合时只显示一条亮线。
        const rimLight = .71 * ease(-d * (s.small ? 2.4 : 1.85), -d * .44, distance)
        const old = priorSignal ? eyeSignal(priorSignal.state, priorSignal.age, side, u, v) : 1
        const intensity = Math.max(rimLight, mix(old, sampled, k))
        band = Math.round(levels * mix(1, clamp(intensity), open))
      }
      batches[band].push(cx + x, cy + y, Math.sqrt(coverage))
    }
  }
  const power = p.power * e.brightness * (priorSignal && !signal ? mix(.61, 1, k) : 1)
  const dim = mix(priorSignal ? .21 : 1, signal ? .21 : 1, k)
  const lit = (.56 + .44 * ease(.06, .35, e.h)) * (1 - .9 * e.hollow) * dim
  const aura = (tone: Tone, strength: number) => {
    const y = cy + (e.lid - e.lower) * e.h * .245
    if (s.instrument) {
      s.glow(cx, y, width * 1.92, height * 1.51, tone, (.18 + .066 * excitation) * strength)
    } else {
      s.glow(cx, y, .455, e.h * .59 + .245, tone, .34 * strength)
      s.glow(cx, y, width * 1.54, height * 1.33, tone, .42 * strength)
    }
  }
  if (k < 1) aura(from, lit * power * (1 - k))
  aura(p.tone, lit * power * k)
  const base = color(s, from, p.tone, k, 0)
  const hot = color(s, from, p.tone, k, 1)
  const glow = color(s, from, p.tone, k, 2)
  const layer = (cells: number[], radius: number, ink: string, alpha: number) => {
    if (alpha < .004) return
    s.ctx.beginPath()
    for (let i = 0; i < cells.length; i += 3)
      s.led(cells[i], cells[i + 1], cells[i + 2] * radius * d)
    s.fill(ink, alpha * power)
  }
  for (let i = 0; i <= levels; i++) {
    const cells = batches[i]
    if (!cells.length) continue
    const level = levels ? i / levels : 1
    if (s.instrument) {
      // 将亮芯和光晕限制在单颗灯珠内，增亮时保留点与点之间的暗隙。
      layer(cells, .473, glow, (.21 + .064 * excitation) * level ** 2)
      layer(cells, .411, base, .08 + (.87 + .042 * excitation) * level)
      layer(cells, .29, hot, (.78 + .166 * excitation) * level ** 3)
    } else {
      // 贴近一像素的波形和箭头提升中间亮度，保留图案与眼底的明暗差。
      const intensity = s.small ? level ** .72 : level
      layer(cells, .816, glow, .31 * intensity ** 2)
      layer(cells, s.small ? .59 : .465, base, .107 + .893 * intensity)
      layer(cells, .293, hot, .48 * intensity ** 3)
    }
  }
  if (!signal) eyebrow(s, e, cx, cy, base, power, d)
}

export function eyes(s: Surface, p: Pose, state: string, age: number,
                     previous: EyeTransition | undefined, k: number, excitation: number) {
  if (p.power < .002) return
  eyeLights(s, p, p.left, -1, state, age, previous, k, excitation)
  eyeLights(s, p, p.right, 1, state, age, previous, k, excitation)
}

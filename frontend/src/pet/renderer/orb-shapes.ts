import { clearOfEyes } from './orb-eyes'
import { pulse, type Pose } from './orb-motion'
import { clamp, ease, TAU, type Surface } from './orb-surface'
import type { Tone } from './palette'

// 图形轮廓定义在边长为二的正方形中，第二条路径可选，用于玻璃内部切面。
type Glyph = [tone: Tone, halfWidth: number, halfHeight: number, path: string, cuts?: string]
const glyphs = {
  blob: ['gold', .91, .91, 'M0 -1A1 1 0 1 1 0 1A1 1 0 1 1 0 -1Z'],
  pebble: ['honey', .34, .173, 'M-.96 .15C-1.1 -.65 -.24 -1.25 .39 -.85C1.2 -.32 1.2 .75 .56 .89C-.22 1.04 -.81 .95 -.96 .15Z'],
  bean: ['mint', .251, .173, 'M-.92 -.55C-.63 -1.37 -.06 -.01 .41 -.65C.93 -1.36 1.29 .05 .6 .73C-.16 1.42 -1.22 .54 -.92 -.55Z'],
  egg: ['gold', .203, .295, 'M0 -1C.51 -1 1 -.11 .96 .31C.9 1.2 -.91 1.2 -.96 .31C-1 -.11 -.51 -1 0 -1Z'],
  squircle: ['gold', .943, .638, 'M-1 0C-1 -.89 -.88 -1 0 -1C.89 -1 1 -.89 1 0S.89 1 0 1S-1 .89 -1 0Z'],
  square: ['mint', .268, .268, 'M-.75 -1H.75Q1 -1 1 -.75V.75Q1 1 .75 1H-.75Q-1 1 -1 .75V-.75Q-1 -1 -.75 -1Z'],
  tablet: ['gold', .49, .133, 'M-.73 -1H.73A.27 1 0 0 1 .73 1H-.73A.27 1 0 0 1 -.73 -1Z'],
  capsule: ['cyan', .138, .325, 'M-1 -.58A1 .42 0 0 1 1 -.58V.58A1 .42 0 0 1 -1 .58Z'],
  cylinder: ['blue', .257, .274, 'M-1 -.66A1 .34 0 0 1 1 -.66V.66A1 .34 0 0 1 -1 .66Z', 'M-1 -.66A1 .34 0 0 0 1 -.66'],
  hex: ['mauve', .32, .274, 'M-1 0L-.5 -1H.5L1 0 .5 1H-.5Z'],
  gem: ['lemon', .369, .26, 'M-1 -.34L-.56 -.95H.56L1 -.34 0 1Z', 'M-1 -.34H1M-.56 -.95L-.42 -.34 0 1 .42 -.34 .56 -.95M-.42 -.34L0 -.95 .42 -.34'],
  crystal: ['cyan', .208, .347, 'M0 -1L.95 -.37 .72 .54 0 1 -.72 .54 -.95 -.37Z', 'M0 -1L-.34 -.19 0 1 .34 -.19ZM-.95 -.37L-.34 -.19H.34L.95 -.37'],
  wedge: ['orange', .278, .255, 'M-.87 -1L1 0 -.87 1Z'],
  shield: ['blue', .27, .3, 'M0 -1Q.45 -.7 .98 -.69Q1 .56 0 1Q-1 .56 -.98 -.69Q-.45 -.7 0 -1Z'],
  dome: ['lemon', .361, .19, 'M-1 .9A1 1.9 0 0 1 1 .9Z'],
  arch: ['gold', .804, .758, 'M-1 .8V-.04A1 .98 0 0 1 1 -.04V.8H.79V-.04A.79 .76 0 0 0 -.79 -.04V.8Z'],
  horseshoe: ['cyan', .905, .905, 'M-.7 .714A1 1 0 1 1 .7 .714L.54 .55A.77 .77 0 1 0 -.54 .55Z'],
  cloud: ['ice', .39, .212, 'M-.69 .83C-1.14 .78 -1.12 -.42 -.57 -.43C-.39 -1.22 .32 -1.2 .45 -.52C1.1 -.69 1.18 .83 .66 .83Z'],
  teardrop: ['blue', .146, .22, 'M0 -1C.1 -.76 .98 -.21 .98 .33C.98 1.2 -.98 1.2 -.98 .33C-.98 -.21 -.1 -.76 0 -1Z'],
  leaf: ['mint', .334, .211, 'M-1 .93C-.85 -.69 -.64 -1 .99 -.98C.85 .41 .69 1 -1 .93Z', 'M-1 .93Q-.55 .11 .57 -.58'],
  clover: ['mint', .28, .28, 'M0 -.51C.19 -1.38 1.39 -.19 .51 0C1.39 .19 .19 1.38 0 .51C-.19 1.38 -1.39 .19 -.51 0C-1.39 -.19 -.19 -1.38 0 -.51Z'],
  house: ['honey', .311, .292, 'M-1 -.14L0 -1 1 -.14H.78V.95H-.78V-.14Z', 'M-.26 .9V.16H.26V.9'],
  heart: ['pink', .302, .268, 'M0 -.56C-.52 -1.54 -1.67 -.35 -.48 .53L0 1 .48 .53C1.67 -.35 .52 -1.54 0 -.56Z'],
  sparkle: ['lemon', .23, .254, 'M0 -1Q.11 -.1 1 0Q.11 .1 0 1Q-.11 .1 -1 0Q-.11 -.1 0 -1Z'],
  star6: ['lemon', .32, .33, 'M0 -1L.29 -.51 .89 -.5 .597 0 .89 .5 .29 .51 0 1 -.29 .51 -.89 .5 -.597 0 -.89 -.5 -.29 -.51Z'],
} satisfies Record<string, Glyph>

// 图案类型直接取自可绘制的路径，保留自动、关闭和手动指定图案的能力。
type GlyphId = keyof typeof glyphs
export type PetShape = GlyphId | 'auto' | 'none'

/** 校验宿主指定的图案，避免维护第二张图案选择表。 */
export function isPetShape(value: unknown): value is PetShape {
  return value === 'auto' || value === 'none' || (typeof value === 'string' && Object.hasOwn(glyphs, value))
}

// =============== 手选球缘图案 ===============
// 说明：沿用每种图形的遮罩、扫光、轨迹和描边。大面积底纹等比收至球冠。
const background = new Set(['arch', 'horseshoe', 'blob', 'squircle'])
const masks = new Map<string, Uint8ClampedArray>()

// 首次使用时缓存遮罩，透明度记录外形，绿色通道记录边缘与切面。
function mask(id: string, shape: Glyph) {
  const known = masks.get(id)
  if (known) return known
  const canvas = document.createElement('canvas')
  canvas.width = canvas.height = 160
  const ctx = canvas.getContext('2d')!
  ctx.translate(80, 80)
  ctx.scale(70, 70)
  const path = new Path2D(shape[3])
  ctx.fillStyle = '#f00'
  ctx.fill(path)
  ctx.strokeStyle = '#ff0'
  ctx.lineJoin = 'round'
  ctx.lineWidth = background.has(id) ? .073 : .173
  ctx.stroke(path)
  if (shape[4]) {
    ctx.lineWidth = .131
    ctx.stroke(new Path2D(shape[4]))
  }
  const data = ctx.getImageData(0, 0, 160, 160).data
  masks.set(id, data)
  return data
}

function accent(id: string, x: number, y: number, t: number) {
  const along = (Math.atan2(y, x) / TAU + 1.25) % 1
  const trace = (segments: number) => {
    const n = Math.floor(along * segments)
    return n === Math.floor(t * 3.6 % segments) ? 1 : .22
  }
  switch (id) {
    case 'square': case 'clover': return trace(4)
    case 'hex': case 'star6': return trace(6)
    case 'gem': return pulse((t + 2.5 - .38 * x - .09 * y) % 2.5, .34, .52)
    case 'cylinder': return pulse((t + 2 - .31 * x) % 1.4, 0, .58)
    case 'capsule': case 'dome': case 'crystal': return pulse((t + .48 * y + 2) % 1.73, 0, .61)
    case 'wedge': return pulse((t + 1 - x * .36) % 1.27, 0, .49)
    case 'tablet': return ease(0, .42, (t % 1.09) - .5 * Math.abs(x))
    case 'arch': return ease(.32, 1.04, t + y * .5)
    case 'horseshoe': return .52 + .48 * Math.sin(along * TAU + t * 2)
    case 'heart': return pulse(t % 2.15, .31, .43)
    case 'sparkle': return pulse(t % 2.15, .08, .63)
    default: return .45 + .33 * Math.sin(3 * t - x + y)
  }
}

export function drawShape(s: Surface, p: Pose, id: GlyphId, age: number,
                          outline: boolean, reduced: boolean) {
  const glyph = glyphs[id]
  const [tone, w, h] = glyph
  const backdrop = background.has(id)
  const data = mask(id, glyph)
  const t = reduced ? .83 : age
  const cycle = t % 2.54
  let x = 0, y = -.91, angle = 0
  let scale = 1
  let opacity = (backdrop ? .79 : 1) * p.power
  let stretch = 1
  switch (id) {
    case 'blob':
      scale = .43 + .78 * ease(0, 1.85, cycle)
      opacity *= .82 + .18 * Math.cos(TAU * cycle / 2.54)
      break
    case 'pebble': x = .28 * Math.cos(2.2 * t); angle = -.19 * Math.sin(2.2 * t); break
    case 'bean': x = .415 * Math.sin(3.52 * t); angle = .28 * Math.cos(3.52 * t); break
    case 'tablet': stretch = .44 + .56 * ease(0, .6, t); break
    case 'wedge':
      angle = p.x < -.05 ? Math.PI : 0
      angle += Math.atan(p.y * 1.6)
      break
    case 'shield': stretch = 1 + .295 * (1 - ease(0, .59, t)); break
    case 'horseshoe': angle = t * .77; break
    case 'cloud': x = .218 * Math.sin(1.12 * t); y = -.81; break
    case 'teardrop':
      x = p.x + p.gap + .116
      y = -.99 + .26 * ease(.04, 1.77, cycle)
      opacity *= .9
      break
    case 'leaf': stretch = .25 + .75 * Math.abs(Math.cos(3 * Math.log(1 + t))); break
    case 'clover': angle = .08 * Math.cos(t * 3); break
    case 'heart': scale *= .925 + .158 * pulse(t % 2.15, .31, .43); break
    case 'sparkle': x = .635; y = -.762; scale *= .79 + .33 * pulse(t % 2.15, 0, .53); break
    case 'star6': angle = .188 * Math.sin(2.31 * t); break
  }
  if (opacity < .005) return
  if (backdrop) scale *= .31

  const cos = Math.cos(angle), sin = Math.sin(angle)
  const dx = w * scale * stretch, dy = h * scale
  // 图形缩放和旋转共用一套采样网格，压缩时连续收窄，避免整列点阵跳变。
  const step = (outline ? .018 : .025) * (backdrop ? 3 : 1)
  const nx = Math.max(6, Math.ceil(w / step)), ny = Math.max(6, Math.ceil(h / step))
  const dot = Math.sqrt(dx * dy / (nx * ny)) * (outline || s.small ? .586 : .468)
  const [base, hot] = s.palette.inks[tone]
  const layers: number[][] = [[], [], []]
  for (let j = -ny; j <= ny; j++) {
    const v = j / ny
    for (let i = -nx; i <= nx; i++) {
      const u = i / nx
      const k = (Math.round(80 + v * 70) * 160 + Math.round(80 + u * 70)) * 4
      const edge = data[k + 1] / 255
      const coverage = data[k + 3] / 255 * (outline ? edge : 1)
      if (coverage < .02) continue
      const px = x + u * dx * cos - v * dy * sin
      const py = y + u * dx * sin + v * dy * cos
      const intensity = coverage * clearOfEyes(p, px, py)
      if (intensity < .01) continue
      const energy = accent(id, u, v, t)
      const band = edge > .46 ? 1 : 0
      layers[band].push(px, py, dot * Math.sqrt(intensity) * (.91 + energy * .16))
      if (energy > .36) layers[2].push(px, py, dot * Math.sqrt((energy - .36) * intensity))
    }
  }
  if (!outline && !backdrop) s.glow(x, y, dx * 1.65, dy * 1.65, tone, opacity * .26)
  for (let i = 0; i < layers.length; i++) {
    const cells = layers[i]
    if (!cells.length) continue
    s.ctx.beginPath()
    for (let j = 0; j < cells.length; j += 3) s.led(cells[j], cells[j + 1], cells[j + 2])
    const alpha = i === 0 ? (backdrop ? .19 : .52) : i === 1 ? 1 : backdrop ? .25 : .67
    s.fill(i === 2 ? hot : base, clamp(opacity * alpha))
  }
  if (id === 'house' && !outline)
    s.dot(x, y + dy * .44, .033, hot, opacity * ease(.38, .83, t))
}

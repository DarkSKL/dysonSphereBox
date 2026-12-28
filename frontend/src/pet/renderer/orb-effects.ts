import { clamp, type Surface } from './orb-surface'

// =============== 球缘流星 ===============
// 说明：问候、爆发和庆祝复用短轨迹，光点沿上半球的边缘滑过，拖尾先于亮芯淡出。
export function particles(s: Surface, phase: number, power = 1) {
  if (phase < 0 || phase > .79 || power <= 0) return
  const c = s.ctx
  const [edge, core] = s.ink('bright')
  c.save()
  s.unroll()
  c.lineCap = 'round'
  for (let i = 0; i < 4; i++) {
    const u = clamp((phase - .065 * i) / .59)
    if (u <= 0 || u >= 1) continue
    const side = i % 2 ? 1 : -1
    const angle = .21 + .35 * Math.floor(i / 2) + .61 * u
    const r = .86 + .082 * u
    const size = (s.small ? .037 : .019) * (1 - .46 * u)
    const alpha = power * Math.sin(Math.PI * u)
    c.beginPath()
    c.arc(0, 0, r, side > 0 ? -angle : angle - Math.PI,
      side > 0 ? -angle + .15 * alpha : angle - Math.PI - .15 * alpha, side < 0)
    c.lineWidth = size
    c.strokeStyle = edge
    c.globalAlpha = alpha * .6
    c.stroke()
    c.beginPath()
    c.arc(side * r * Math.cos(angle), -r * Math.sin(angle), size, 0, Math.PI * 2)
    s.fill(core, alpha)
  }
  c.restore()
}

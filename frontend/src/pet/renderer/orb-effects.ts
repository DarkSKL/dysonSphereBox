import { insideHeart } from './orb-signals'
import type { Pose } from './orb-motion'
import { clamp, ease, type Surface } from './orb-surface'

// 打招呼和爆发动作只在当前片段内绘制粒子，切换状态立即结束。
export function particles(s: Surface, phase: number) {
  if (phase < 0 || phase >= .7) return
  const { inks } = s.palette
  for (let i = 0; i < 8; i++) {
    const u = clamp((phase - .032 * (i % 3)) / .59)
    const side = i % 2 ? 1 : -1
    const y = (Math.floor(i / 2) - 1.65) * .214
    const x = side * (.51 + (.19 + .076 * (i % 3)) * (1 - (1 - u) ** 2))
    const color = i % 3 === 0 ? inks.bright : i % 3 === 1 ? inks.gold : inks.ice
    s.dot(x, y * (1 + u) - .086 * u, .021 * (1 - .53 * u), color[1], Math.sin(Math.PI * u))
  }
}

function loveHearts(s: Surface, p: Pose, t: number) {
  const { inks } = s.palette
  for (const side of [-1, 1]) {
    const cx = p.x + side * p.gap
    // 两侧爱心错峰上浮，沿各自路径逐渐淡出。
    for (let i = 0; i < 9; i++) {
      const elapsed = t - .16 - .13 * i - .065 * side
      if (elapsed < 0) continue
      const u = (elapsed / 1.17) % 1
      const lane = [0, .44, -.28, .22, -.13, .58, -.21, .32, .08][i]
      const x = cx + side * (lane * u + .085 * Math.sin(7 * u + i) * u)
      const y = p.y + .11 - (.88 + .12 * (i % 3)) * u
      const alpha = ease(.04, .24, u) * (1 - ease(.69, 1, u))
      const size = (.041 + .019 * (i % 3)) * (1 + .51 * u)
      const n = s.small ? 3 : 6
      s.ctx.beginPath()
      for (let j = -n; j <= n; j++) {
        for (let k = -n; k <= n; k++) {
          if (insideHeart(k / n, j / n))
            s.led(x + size * k / n, y + size * j / n, .85 * size / n)
        }
      }
      s.fill(i % 3 === 1 ? inks.pink[0] : inks.pink[2], alpha)
    }
    s.glow(cx + side * .09, p.y + .322, .23, .097, 'pink', .52)
  }
  // 略微上扬一侧嘴角。
  s.ctx.beginPath()
  for (let i = -16; i <= 16; i++) {
    const u = i / 16
    s.led(p.x + .158 * u, p.y + .414 - .065 * u * u - .029 * u, .018)
  }
  s.fill(inks.pink[0])
}

export function effects(s: Surface, p: Pose, state: string, t: number) {
  const { inks } = s.palette
  if (state === 'lovestruck') return loveHearts(s, p, t)
  if (state === 'shy') {
    const alpha = ease(.18, .52, t) - ease(1.35, 2.14, t)
    if (alpha <= 0) return
    s.ctx.beginPath()
    for (const side of [-1, 1]) {
      for (let i = -1; i <= 1; i++) {
        const x = p.x + side * (p.gap + .116) + .06 * i
        const y = p.y + .244 + .016 * Math.abs(i)
        for (let k = 0; k <= 6; k++)
          s.led(x - .006 * k, y + .011 * k, s.small ? .015 : .011)
      }
    }
    s.fill(inks.pink[0], .85 * alpha)
  } else if (state === 'scared') {
    const alpha = ease(.33, .52, t) - ease(.92, 1.31, t)
    if (alpha <= 0) return
    const x = p.x + p.gap + .282
    const y = p.y - .243 + .307 * ease(.38, 1.3, t)
    s.ctx.beginPath()
    for (let i = 0; i <= 9; i++) s.led(x + .0016 * i, y + .011 * i, .006 + .0035 * i)
    s.fill(inks.ice[0], alpha * .83)
  } else if (state === 'celebrate') {
    const u = ease(.23, .83, t)
    if (u <= 0 || u >= 1) return
    for (const side of [-1, 1]) {
      for (let j = -1; j <= 1; j++) {
        const x = p.x + side * (p.gap + .275 + (.29 - .082 * j * j) * u)
        s.dot(x, p.y + j * (.133 + .219 * u), .023 - .012 * u, inks.lemon[1], Math.sin(Math.PI * u))
      }
    }
  }
}

import type { PetState } from './catalog'
import type { Pose } from './orb-motion'
import { TAU, type Surface } from './orb-surface'

// =============== 表情点阵 ===============
// 说明：这些标记是表情的一部分，静态预览也按当前姿态绘制。坐标以双眼中心为原点。
export function drawExpressionMarks(s: Surface, p: Pose, state: PetState, t: number) {
  const { inks } = s.palette
  const color = inks[p.tone][0]
  const sides = [-1, 1]
  function dot(x: number, y: number, size = .03, ink = color, alpha = 1) {
    s.dot(p.x + x, p.y + y, size, ink, alpha)
  }
  function line(x: number, y: number, endX: number, endY: number, ink = color) {
    const count = Math.max(1, Math.ceil(Math.hypot(endX - x, endY - y) / .036))
    s.ctx.beginPath()
    for (let i = 0; i <= count; i++) {
      s.led(p.x + x + (endX - x) * i / count, p.y + y + (endY - y) * i / count, .026)
    }
    s.fill(ink)
  }
  function oval(x: number, y: number, w: number, h: number, ink = color) {
    s.ctx.beginPath()
    for (let i = 0; i < 36; i++) {
      const a = TAU * i / 36
      s.led(p.x + x + w * Math.cos(a), p.y + y + h * Math.sin(a), .024)
    }
    s.fill(ink)
  }

  switch (state) {
    case 'wronged':
      for (const side of sides) {
        const u = (t * .8 + side * .19 + 1) % 1
        dot(side * .41, .23 + u * .32, .058, inks.ice[0], 1 - u ** 3)
      }
      break
    case 'speechless':
    case 'loading':
      for (let i = -1; i <= 1; i++) {
        const wave = state === 'loading' ? Math.sin(t * 6 - i * 1.6) : 0
        dot(i * .16, .34 - .05 * wave, .042 + .017 * wave)
      }
      break
    case 'tongue':
      line(-.15, .26, .15, .26)
      for (let i = -2; i <= 2; i++) line(i * .04, .3, i * .04, .49 - .014 * i * i + .03 * Math.sin(t * 6), inks.pink[0])
      break
    case 'grimace':
      for (let i = -2; i < 2; i++) line(i * .11, .36 + .047 * (-1) ** i, (i + 1) * .11, .36 - .047 * (-1) ** i)
      break
    case 'playingDead':
      for (const side of sides) {
        const x = side * p.gap
        line(x - .14, -.14, x + .14, .14)
        line(x + .14, -.14, x - .14, .14)
      }
      break
    case 'dizzy':
      for (const side of sides) {
        s.ctx.beginPath()
        for (let i = 0; i <= 72; i++) {
          const a = i * .175 + t * 4
          const r = .0033 * i
          s.led(p.x + side * (p.gap + r * Math.cos(a)), p.y + r * Math.sin(a), .025)
        }
        s.fill(color)
      }
      break
    case 'tsundere':
    case 'cuddle':
    case 'blush':
    case 'coax':
    case 'nuzzle':
      for (const side of sides) {
        const x = side * (p.gap + .08)
        s.glow(p.x + x, p.y + .29, .21, .12, 'pink', state === 'blush' ? .95 : .48)
        for (let i = -1; i <= 1; i++) line(x + i * .072, .34, x + i * .072 + .042, .25, inks.pink[0])
      }
      break
    case 'heartHands': {
      const k = .014 + .0014 * Math.sin(7 * t)
      s.ctx.beginPath()
      for (let i = 0; i < 72; i++) {
        const a = TAU * i / 72
        const y = 13 * Math.cos(a) - 5 * Math.cos(2 * a) - 2 * Math.cos(3 * a) - Math.cos(4 * a)
        s.led(p.x + 16 * k * Math.sin(a) ** 3, p.y + .44 - k * y, .031)
      }
      s.fill(color)
      for (const side of sides) line(.4 * side, .44, .24 * side, .55)
      break
    }
    case 'yawn':
      oval(0, .41, .11, .055 + .12 * Math.sin(t * 1.15) ** 2)
      break
    case 'snore':
      oval(.09, .24, .065 + .04 * Math.sin(t * 2.7), .065)
      line(.18, -.46, .37, -.46)
      line(.37, -.46, .18, -.26)
      line(.18, -.26, .37, -.26)
      break
    case 'dreaming':
      for (let i = 0; i < 3; i++) oval(.12 + .14 * i, -.23 - .13 * i + .03 * Math.sin(t * 3 + i), .04 + .028 * i, .04 + .028 * i)
      break
    case 'success':
      line(-.2, .32, -.05, .46)
      line(-.05, .46, .22, .19)
      break
    case 'failure':
      line(-.12, .24, .12, .48)
      line(-.12, .48, .12, .24)
      break
    case 'warning':
    case 'startled':
      line(0, -.35, 0, -.02)
      dot(0, .12, .049)
      break
    case 'offline':
      line(-.23, .33, -.06, .33)
      line(.06, .33, .23, .33)
      line(-.1, .48, .1, .18, inks.red[0])
      break
    case 'retry':
      for (let i = 0; i < 24; i++) {
        const a = t * 4 + .21 * i
        dot(.15 * Math.cos(a), .39 + .15 * Math.sin(a), .029, color, .2 + i / 30)
      }
      break
    case 'charging':
    case 'lowPower':
      for (let i = 0; i < 5; i++) {
        const lit = state === 'charging' ? i <= t % 2.4 / 2.4 * 5 : i === 0
        dot((i - 2) * .11, .41, .043, color, lit ? 1 : .18)
      }
      break
    case 'warp':
      for (const side of sides) {
        const x = -.68 + .21 * Math.sin(t * 10)
        line(x, .22 * side, x + .39, .22 * side)
        line(-.36, .37 * side, .17, .37 * side)
      }
      break
    case 'jump':
      oval(0, 0, .48 + .18 * Math.abs(Math.sin(t * 2)), .44)
      break
    case 'research':
      line(-.2, .15, -.04, .31)
      for (let i = 0; i < 3; i++) dot(.36 + .16 * Math.cos(t * 3 + i * 2.1), .38 + .08 * Math.sin(t * 3 + i * 2.1))
      break
    case 'overload':
      line(.09, -.27, -.08, .02, inks.gold[0])
      line(-.08, .02, .09, .02, inks.gold[0])
      line(.09, .02, -.09, .31, inks.gold[0])
      break
  }
}

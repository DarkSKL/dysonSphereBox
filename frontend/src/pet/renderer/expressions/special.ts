import type { PetState } from '../catalog'
import { ease, TAU } from '../orb-surface'
import { blink, hop, pulse, type Expression } from './context'

// =============== 特殊效果与仪表 ===============
// 说明：仅更新本帧姿态，动作调度和画布绘制由外层处理。
export const special = {
  celebrate({ p, l, r, t, both, go, hold, linger }) {
    const star = hold(.089, .314, .894, 1.241)
    const settle = go(1.129, 1.54)
    both(.415, .417 - .319 * settle, .144 * settle)
    l.star = r.star = star
    p.lift += .098 * hop(t, .134, .839)
    p.tone = 'bright'
    p.roll += .039 * linger
  },

  orbit({ p, t, both, breathe }) {
    p.x = .113 * Math.cos(t * TAU / 2.25 - .22)
    p.y += .071 * Math.sin(t * TAU / 2.25 - .22)
    p.follow = .196
    both(.391, .561 + .018 * breathe)
  },

  radar({ p, t, both, lids }) {
    p.tone = 'mint'
    p.gap = .302
    p.follow = .085
    p.x = .097 * Math.sin(t * TAU / 2.65 - .106)
    both(.421, .576)
    lids(.122 + .131 * Math.sin(t * TAU / 2.65) ** 6)
  },

  progress({ p, t, both }) {
    const a = t % 3.05
    both(.388, .586)
    p.y = .014 - .095 * (ease(.17, 2.22, a) - ease(2.716, 3.05, a))
    p.gap = .325
    p.tone = 'cyan'
    p.follow = .172
  },

  spawning({ p, t, both, go, hold }) {
    const open = go(.082, .746)
    p.gap = .284 + .063 * open
    p.power = go(.062, .384)
    p.x = .177 * hold(.943, 1.183, 1.63, 2.051)
    both(.306 - .051 * open, .046 + .509 * open + .058 * pulse(t, .534, .477))
    p.nod = -.045 * pulse(t, .57, .666)
  },

  'powering-down'({ p, l, r, go }) {
    const off = go(.78, 1.601)
    blink(p, go(.033, .917))
    p.gap = .347 * (1 - off) + .018 * off
    l.w = r.w = .246 * (1 - off) + .027
    p.power = 1 - go(1.391, 1.871)
    p.light = 1 - .62 * off
    p.follow = 0
    p.roll = p.lift = 0
  },
} satisfies Partial<Record<PetState, Expression>>

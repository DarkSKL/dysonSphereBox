import type { PetState } from '../catalog'
import { ease, TAU } from '../orb-surface'
import { hop, pulse, type Expression } from './context'

// =============== 特殊动作与仪表 ===============
// 庆祝跳两次，轨道由视线绕行表现，雷达和进度只在眼内发光。
export const special = {
  celebrate({ p, t, both, go }) {
    const land = pulse(t, .363, .133)
    both(.452, .116 - .022 * land, .168 - .046 * land)
    p.gap = .376
    p.y = -.129
    p.lift += .191 * hop(t, .047, .37) + .126 * hop(t, .434, .394)
    p.roll = -.216 * go(.09, .225) + .416 * go(.36, .616) - .16 * go(.856, 1.109)
    p.follow = 0
  },

  orbit({ p, l, r, t, both }) {
    const a = TAU * t / 2.57
    both(.317, .582)
    l.h += .085 * Math.cos(a)
    r.h -= .085 * Math.cos(a)
    p.gap = .37
    p.x = .218 * Math.cos(a)
    p.y = -.061 + .16 * Math.sin(a)
    p.roll = .126 * Math.sin(a - .45)
    p.follow = 0
  },

  radar({ p, l, r, t, go }) {
    const sweep = TAU * t / 2.35
    l.w = .363
    l.h = .464
    l.lid = .626 + .228 * pulse(t % 2.35, .956, .323)
    l.slope = .344
    l.y = -.064
    r.w = .641
    r.h = .605
    p.gap = .355
    p.x = -.089 * Math.cos(sweep)
    p.yaw = -.051 * Math.cos(sweep - .407) * go(.09, .242)
    p.follow = 0
  },

  progress({ p, t, both }) {
    const a = t % 2.8
    both(.397, .491)
    p.gap = .341
    p.x = -.082 + .164 * (ease(0, 2.08, a) - ease(2.45, 2.8, a))
    p.follow = 0
  },

  spawning({ p, l, r, t, both, go, hold }) {
    const open = go(.048, .184)
    const pop = pulse(t, .107, .239)
    both(.404 - .074 * open, .093 + .556 * open + .093 * pop)
    r.h -= .251 * pulse(t, .081, .149)
    l.y = -.041 * hold(.483, .587, .889, 1.18)
    p.power = go(0, .113)
    p.gap = .281 + .089 * open
    p.x = -.162 * hold(.429, .539, .843, .994)
    p.lift += .127 * hop(t, .084, .392)
    p.roll = .116 * hold(.539, .721, .987, 1.279)
  },

  'powering-down'({ p, both, go }) {
    const shut = go(.029, .261)
    const off = go(.924, 1.37)
    both(.33 + .079 * shut, .645 - .551 * shut, -.038 * shut)
    p.gap = .369
    p.power = 1 - .24 * shut - .76 * off
    p.light = 1 - .56 * off
    p.nod = .146 * go(.114, .469)
    p.lift = -.089 * go(.178, .615)
    p.follow = 0
    p.roll = 0
  },
} satisfies Partial<Record<PetState, Expression>>

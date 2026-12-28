import type { PetState } from '../catalog'
import { hop, pulse, type Expression } from './context'

// =============== 亲密互动 ===============
// 贴贴靠住不动，蹭蹭有两次往返。比心由右眼发光面跳动，左眼始终保留笑弧。
export const affection = {
  cuddle({ p, r, t, both, go }) {
    const lean = go(.077, .306)
    const press = pulse(t, .22, .33)
    both(.427, .117 - .019 * press, .107 + .026 * press)
    r.bow += .034
    p.gap = .313
    p.x = .189 + .076 * press
    p.roll = .243 * lean
    p.yaw = .068 * lean
    p.lift = -.043 * lean
    p.follow = 0
  },

  coax({ p, l, r, t, both, lids, go, hold }) {
    const plead = hold(.023, .14, .4, .59) + .72 * pulse(t, .627, .379)
    both(.36, .644 + .077 * plead)
    lids(.223, -.48, .033, .081)
    l.y = -.023 * plead
    r.lid += .108
    p.gap = .327
    p.y = -.178
    p.x = -.087 + .175 * go(.45, .57)
    p.roll = -.189 * go(.095, .265) + .371 * go(.535, .744)
    p.lift += .058 * plead
    p.follow = .135
  },

  blush({ p, l, r, both, lids, go, hold }) {
    const glance = hold(.643, .744, .928, 1.103)
    both(.299, .458)
    lids(.649 - .17 * glance, -.34, -.027, .078)
    l.lid += .118
    r.y = .027
    p.gap = .333
    p.x = -.207 + .214 * glance
    p.y = .055 - .099 * glance
    p.roll = -.137 * go(.098, .323)
    p.lift = -.051 * go(.125, .34)
    p.tone = 'pink'
    p.follow = 0
  },

  heartHands({ p, l, r, t, go }) {
    const beat = pulse(t, .056, .216) + .61 * pulse(t, .343, .177) + .8 * pulse(t, .697, .265)
    l.w = .428
    l.h = .113
    l.bow = .141
    l.y = .031
    r.w = .554 + .084 * beat
    r.h = .535 + .079 * beat
    r.y = -.021 * beat
    p.gap = .363
    p.y = -.087
    p.roll = -.121 * go(.095, .27)
    p.lift += .083 * hop(t, .113, .35) + .028 * beat
    p.tone = 'pink'
    p.follow = .071
  },

  nuzzle({ p, l, r, t, both, go, hold }) {
    const rub = hold(.014, .145, .25, .471) - hold(.25, .471, .584, .795)
      + .67 * hold(.584, .795, .882, 1.19)
    const turn = hold(.105, .268, .359, .587) - hold(.359, .587, .669, .907)
    both(.413, .107, .082)
    l.bow += .043 * rub
    r.bow -= .043 * rub
    p.gap = .333
    p.x = .22 * rub
    p.y = .046 * go(.068, .219)
    p.roll = -.225 * turn - .086 * go(.856, 1.15)
    p.lift += .062 * hop(t, .11, .36) + .049 * hop(t, .552, .367)
    p.follow = 0
  },
} satisfies Partial<Record<PetState, Expression>>

import type { PetState } from '../catalog'
import { ease } from '../orb-surface'
import { hop, pulse, type Expression } from './context'

// =============== 任务反馈 ===============
// 锁定可能很快结束，首拍就给出结果。只有未完成的任务持续传递亮度。
export const feedback = {
  success({ p, t, both, hold }) {
    const nod = hold(.145, .27, .34, .56) - .29 * pulse(t, .52, .24)
    both(.445, .114, .142 + .023 * nod)
    p.gap = .366
    p.y = -.084
    p.nod = .172 * nod
    p.lift += .104 * hop(t, .045, .32) - .043 * nod
    p.tone = 'mint'
    p.follow = .1
  },

  failure({ p, l, r, t, go }) {
    const sink = go(.09, .31) + .18 * pulse(t, .29, .24)
    l.w = .539
    l.h = .51
    r.w = .421
    r.h = .114
    r.bow = -.088
    r.y = .057
    r.brightness = .81
    p.gap = .369
    p.x = -.096 * pulse(t, .025, .176) + .061 * pulse(t, .205, .159)
    p.roll = .129 * sink
    p.nod = .094 * sink
    p.lift = -.081 * sink
    p.tone = 'red'
    p.follow = 0
  },

  warning({ p, l, r, t, go }) {
    const recoil = pulse(t, .055, .265)
    l.w = .36
    l.h = .66
    l.lid = .41 - .21 * recoil
    l.slope = .49
    l.y = -.042
    r.w = .418
    r.h = .716
    p.gap = .375
    p.y = -.093
    p.nod = -.096 * recoil
    p.roll = -.056 * go(.11, .28)
    p.lift += .067 * recoil
    p.tone = 'orange'
    p.follow = 0
  },

  loading({ p, l, r, t, both }) {
    // 中间交接时两眼同亮，端点各自稍停。
    const a = t % 1.24
    const pass = ease(.35, .61, a) - ease(.97, 1.24, a)
    const lead = 1 - 2 * pass
    both(.329, .489)
    l.h += .143 * (1 - pass)
    r.h += .143 * pass
    l.y = -.087 * lead
    r.y = .087 * lead
    l.brightness = 1 - .61 * pass
    r.brightness = .39 + .61 * pass
    p.gap = .369
    p.follow = .06
  },

  offline({ p, l, r, both, go, t }) {
    const drop = go(.088, .35)
    both(.346, .512)
    l.brightness = .83 - .41 * pulse(t, .065, .138)
    r.brightness = .66 - .33 * pulse(t, .19, .136)
    r.y = .063
    p.gap = .357
    p.roll = .127 * drop
    p.nod = .078 * drop
    p.lift = -.074 * drop
    p.follow = 0
  },

  retry({ p, l, r, both, hold }) {
    // 球体轻退一次后停稳，留给两条旋转弧线清楚的参照。
    both(.562, .532)
    l.hollow = r.hollow = .46
    p.gap = .373
    p.nod = -.076 * hold(.086, .206, .251, .43)
    p.roll = 0
    p.follow = 0
  },
} satisfies Partial<Record<PetState, Expression>>

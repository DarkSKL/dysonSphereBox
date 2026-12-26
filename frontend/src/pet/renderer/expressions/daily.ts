import type { PetState } from '../catalog'
import { clamp, ease } from '../orb-surface'
import { pulse, wink, type Expression } from './context'

// =============== 日常陪伴 ===============
// 说明：仅更新本帧姿态，动作调度和画布绘制由外层处理。
export const daily = {
  idle({ p, l, r, time, gaze }) {
    const rest = 1 - ease(0, .18, Math.abs(gaze))
    p.yaw = rest * .028 * Math.sin(time * .88)
    l.h = r.h = .555 + .009 * Math.sin(time * 2.43)
  },

  curious({ p, l, r, gaze, both, brow, go, hold, breathe, linger }) {
    // 指针横越中线时平滑改变朝向，先睁大双眼再歪头。
    const side = 2 * ease(-.58, .14, gaze) - 1
    const open = go(.066, .326)
    const tilt = go(.274, .733) - .32 * go(1.76, 2.64)
    const peek = hold(.045, .213, 1.78, 2.44)
    both(.293 + .036 * open, .533 + .082 * open + .015 * breathe)
    r.h += .038 * side
    l.h -= .038 * side
    l.y = .027 * side
    r.y = -.027 * side
    p.x = (.063 + .132 * peek) * side
    p.y = -.087 - .042 * peek
    p.follow = .76
    p.roll = -(.211 * tilt + .054 * linger) * side
    p.lift += .041 * tilt
    const lift = hold(.388, .63, 1.4, 1.99)
    brow(r, lift * clamp(side), .097, .04)
    brow(l, lift * clamp(-side), .097, .04)
  },

  bored({ p, both, lids, go, hold, breathe, linger }) {
    const roll = hold(.28, .64, .967, 1.46)
    const over = hold(.62, 1.15, 1.61, 2.22)
    both(.336, .451)
    lids(.941 - .472 * roll + .052 * breathe, 0, -.014, .118)
    p.x = .155 + .16 * go(1.14, 1.49) - .39 * over - .123 * linger
    p.y = -.058 - .28 * roll + .061 * go(1.42, 2.04)
    p.nod = .053 - .082 * over
    p.roll = .067 * go(.98, 1.54)
    p.power = .815
    p.follow = .19
  },

  playful({ p, l, r, t, both, beat, hold, breathe, linger }) {
    const chase = hold(.036, .321, .724, 1.181) - .83 * hold(.788, 1.22, 1.636, 2.043)
    p.x = .316 * chase + .112 * linger
    p.y += .124 * pulse(t, .266, .742) - .073 * pulse(t, 1.078, .784)
    p.roll = .224 * chase + .067 * beat(.453)
    both(.283, .544 + .014 * breathe)
    wink(l, t, .296, .441, .108)
    r.y -= .058 * pulse(t, .351, .637)
  },

  humming({ p, both, beat }) {
    both(.32, .072, -.076 - .024 * beat(1.22))
    p.roll = .118 * beat(.61)
    p.nod = .079 * beat(1.22)
  },
} satisfies Partial<Record<PetState, Expression>>

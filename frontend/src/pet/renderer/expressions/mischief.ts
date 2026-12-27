import type { PetState } from '../catalog'
import type { Expression } from './context'

// =============== 搞怪互动 ===============
// 说明：只计算眼型和球体运动，附加点阵由表情装饰层绘制。
export const mischief = {
  tongue({ p, l, both, beat }) {
    both(.3, .36)
    l.h = .065
    l.bow = .09
    p.roll = -.13 + .04 * beat(1)
  },

  grimace({ p, l, r, beat }) {
    l.h = .22
    r.h = .62
    l.tilt = .52
    r.tilt = -.42
    p.gap = .29
    p.roll = .16 * beat(2)
    p.tone = 'lemon'
  },

  playingDead({ p, both, go }) {
    both(.06, .06)
    p.roll = .48 * go(0, .43)
    p.lift = -.1
    p.follow = 0
    p.light = .72
  },

  sneaking({ p, r, both, beat, t }) {
    both(.29, .064, -.04)
    r.h += .26 + .16 * beat(.42)
    p.x = .16 * beat(.32)
    p.y = .09
    p.roll = -.15
    p.follow = 0
  },

  eyeRoll({ p, l, r, both, beat, t }) {
    both(.32, .34)
    l.hollow = r.hollow = .72
    p.x = .19 * beat(.44)
    p.y = -.22 - .08 * Math.cos(2.76 * t)
    p.follow = 0
  },

  dizzy({ p, both, beat }) {
    both(.04, .04)
    p.roll = .23 * beat(.68)
    p.lift += .07 * beat(1.36)
    p.follow = 0
    p.tone = 'mauve'
  },
} satisfies Partial<Record<PetState, Expression>>

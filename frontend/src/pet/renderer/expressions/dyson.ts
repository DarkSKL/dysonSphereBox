import type { PetState } from '../catalog'
import type { Expression } from './context'

// =============== 戴森球特色 ===============
// 说明：只计算眼型和球体运动，附加点阵由表情装饰层绘制。
export const dyson = {
  charging({ p, both, t }) {
    const fill = t % 2.4 / 2.4
    both(.28, .24 + .32 * fill)
    p.power = .45 + .55 * fill
    p.tone = 'mint'
  },

  lowPower({ p, lids, beat }) {
    lids(.72, -.06)
    p.power = .48 + .19 * beat(.65)
    p.tone = 'orange'
    p.lift = -.08
  },

  warp({ p, both, beat }) {
    both(.43, .13)
    p.x = .13
    p.roll = -.14
    p.lift = .019 * beat(8)
    p.tone = 'cyan'
  },

  jump({ p, both, t }) {
    const flash = Math.abs(Math.sin(t * 2))
    both(.09 + .25 * flash, .56 * flash + .04)
    p.gap = .09 + .25 * flash
    p.lift = .13 * Math.cos(t * 2)
    p.tone = 'mauve'
  },

  research({ p, l, r, beat }) {
    l.hollow = .8
    l.w = l.h = .43
    r.lid = .33
    p.x = .09 * beat(.53)
    p.tone = 'ice'
  },

  overload({ p, lids, beat }) {
    lids(.26, .21)
    p.x = .043 * beat(9)
    p.roll = .055 * beat(7)
    p.light = .82 + .18 * beat(3)
    p.tone = 'red'
  },
} satisfies Partial<Record<PetState, Expression>>

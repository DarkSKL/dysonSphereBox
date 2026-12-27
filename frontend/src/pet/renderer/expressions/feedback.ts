import type { PetState } from '../catalog'
import type { Expression } from './context'

// =============== 任务反馈 ===============
// 说明：只计算眼型和球体运动，附加点阵由表情装饰层绘制。
export const feedback = {
  success({ p, smile, go }) {
    smile(.98)
    p.tone = 'mint'
    p.lift += .12 * (go(.05, .25) - go(.25, .65))
    p.nod = .11 * (go(.42, .6) - go(.6, .92))
  },

  failure({ p, both, beat, go }) {
    both(.28, .19, -.09)
    p.tone = 'red'
    p.x = .12 * beat(4) * (1 - go(.35, .9))
    p.nod = .14
  },

  warning({ p, lids, beat }) {
    lids(.22, .15)
    p.tone = 'orange'
    p.power = .78 + .22 * beat(1.6)
    p.gap = .39
  },

  loading({ p, both, beat }) {
    both(.18, .27)
    p.x = .09 * beat(.74)
    p.tone = 'cyan'
  },

  offline({ p, both, beat }) {
    both(.24, .1)
    p.tone = 'ice'
    p.power = .43 + .14 * beat(3)
    p.roll = -.12
  },

  retry({ p, l, beat }) {
    l.lid = .4
    p.roll = .13 * beat(.8)
    p.tone = 'blue'
  },
} satisfies Partial<Record<PetState, Expression>>

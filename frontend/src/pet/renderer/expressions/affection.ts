import type { PetState } from '../catalog'
import type { Expression } from './context'

// =============== 亲密互动 ===============
// 说明：只计算眼型和球体运动，附加点阵由表情装饰层绘制。
export const affection = {
  cuddle({ p, smile, go }) {
    smile(.95)
    p.x = .18 * go(.08, .53)
    p.roll = .2
    p.gap = .28
    p.tone = 'pink'
  },

  coax({ p, both, lids, beat }) {
    both(.33, .58)
    lids(.08, -.12)
    p.roll = .18 * beat(.84)
    p.lift += .05 * Math.abs(beat(.84))
    p.tone = 'mauve'
  },

  blush({ p, both, beat }) {
    both(.22, .35)
    p.y = .045
    p.x = .08 * beat(.42)
    p.gap = .29
    p.tone = 'pink'
  },

  heartHands({ p, smile, beat }) {
    smile(1)
    p.y = -.2
    p.tone = 'pink'
    p.lift += .036 * beat(1.2)
  },

  nuzzle({ p, smile, beat }) {
    smile(.94)
    p.x = .18 * beat(.86)
    p.roll = -.21 * beat(.86)
    p.lift += .045 * beat(1.72)
    p.tone = 'honey'
  },
} satisfies Partial<Record<PetState, Expression>>

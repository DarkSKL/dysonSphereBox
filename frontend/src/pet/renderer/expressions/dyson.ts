import type { PetState } from '../catalog'
import { hop, pulse, type Expression } from './context'

// =============== 能量与空间动作 ===============
// 充能亮面只在眼内变化。曲速与跃迁的轮廓为眼内短线和扩散环留出空间。
export const dyson = {
  charging({ p, both }) {
    both(.344, .691)
    p.gap = .371
    p.follow = .08
    p.tone = 'mint'
  },

  lowPower({ p, l, r, t, both, lids, go }) {
    const effort = pulse(t % 3.35, 1.56, .47)
    both(.346, .482)
    lids(1.17 - .4 * effort, -.15, -.022, .12)
    r.lid += .18
    l.brightness = .68 + .28 * effort
    r.brightness = .46 + .23 * effort
    p.gap = .35
    p.roll = .16 * go(.1, .45)
    p.lift = -.094 * go(.06, .38) + .024 * effort
    p.follow = 0
  },

  warp({ p, both, t, go, hold }) {
    const rush = hold(.035, .135, .32, .6)
    both(.611 + .039 * rush, .425)
    p.gap = .364
    p.x = .119 + .127 * rush
    p.y = -.087
    p.roll = -.157 * go(.08, .24)
    p.yaw = -.109 * pulse(t, .06, .27)
    p.lift += .055 * rush
    p.follow = 0
  },

  jump({ p, t, both, go, hold }) {
    const open = go(.213, .438)
    const land = hold(.458, .561, .599, .786)
    const settle = go(.898, 1.268)
    both(.137 + .496 * open - .057 * settle, .128 + .466 * open - .055 * settle)
    p.gap = .261 + .116 * open
    p.y = -.097 + .056 * land
    p.lift = .186 * hop(t, .163, .342) - .069 * land + .039 * pulse(t, .673, .252)
    p.nod = .103 * land
    p.follow = 0
  },

  research({ p, l, r, t, go }) {
    const focus = pulse(t % 2.73, .49, .44)
    l.w = .541 + .032 * focus
    l.h = .516 + .032 * focus
    r.w = .326
    r.h = .577
    r.lid = .63 + .19 * focus
    r.slope = -.32
    r.y = -.073
    p.gap = .359
    p.x = -.112 + .053 * focus
    p.roll = -.148 * go(.071, .232)
    p.follow = .12
  },

  overload({ p, t, both, lids, go }) {
    // 热冲击短促衰减，保持期间只让眼睑偶尔再绷紧一次。
    const shock = Math.sin(47 * t) * (1 - go(.128, .405))
    const strain = pulse(t % 2.14, 1.39, .39)
    both(.404, .633)
    lids(.61 + .26 * strain, .81, -.016, .124)
    p.x = .071 * shock
    p.roll = -.066 * shock
    p.y = -.112
    p.power = 1 - .26 * strain
    p.follow = 0
    p.tone = 'red'
  },
} satisfies Partial<Record<PetState, Expression>>

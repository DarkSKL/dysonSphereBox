import type { PetState } from '../catalog'
import { mix } from '../orb-surface'
import { blink, hop, pulse, wink, type Expression } from './context'

// =============== 情绪反应 ===============
// 说明：仅更新本帧姿态，动作调度和画布绘制由外层处理。
export const emotion = {
  excited({ p, l, t, both, lids, hold, breathe, linger }) {
    const jump = hop(t, .135, .495) + .76 * hop(t, .71, .48)
    const prep = pulse(t, 0, .24)
    p.lift += .111 * jump - .032 * prep
    p.y -= .062 + jump * .052
    p.tone = 'bright'
    both(.311 + .012 * jump, .62 + .078 * jump + .016 * breathe)
    lids(.46 * prep, 0, 0, .22 * prep)
    p.gap = .36
    p.roll += .06 * pulse(t, .53, .83) - .04 * linger
    const grin = hold(1.35, 1.71, 2.33, 2.77)
    both(mix(l.w, .394, grin), mix(l.h, .102, grin), .141 * grin)
  },

  surprised({ p, t, both, go, hold, breathe, linger }) {
    const recoil = pulse(t, .036, .29)
    const release = go(.97, 1.37)
    p.tone = 'bright'
    p.follow = .06 + .26 * release
    p.lift = .05 + recoil * .041 + release * .015 * breathe
    p.roll = 0
    p.gap = .357
    p.y = -.082 + .052 * release
    const size = .45 + .056 * recoil - .041 * release
    both(size, size + .02 + .009 * release * breathe)
    blink(p, pulse(t, 1.08, .189))
    p.x = .083 * hold(1.37, 1.51, 2.1, 2.43) - .046 * linger
  },

  suspicious({ p, l, r, both, lids, brow, hold, breathe, linger }) {
    const look = hold(.083, .25, 1.97, 2.57)
    const check = hold(.63, .85, 1.28, 1.59)
    p.x = -.137 - .239 * look + .093 * linger
    p.y = -.115
    p.follow = .21
    p.roll = -.012 * look
    p.yaw = .082 * hold(.26, .62, 1.96, 2.69)
    both(.382, .463)
    lids(1.09 + .084 * check + .035 * breathe, 0, 0, .182)
    l.lid -= .085
    r.lid += .102
    l.x = -.023 * hold(.022, .138, .25, .42)
    brow(r, .82 * hold(.34, .5, 1.68, 2.21), .082, .002)
  },

  angry({ p, l, r, both, lids, brow, hold, breathe, linger }) {
    const press = hold(.084, .34, .79, 1.62) + .29 * linger
    p.tone = 'red'
    p.gap = .325 - .034 * press
    p.y = -.062 + .053 * press
    p.nod = .058 * press
    p.follow = .38
    p.lift -= .037 * press
    both(.425, .452 - .029 * press)
    lids(.722 + .208 * press + .038 * breathe, .666 + .081 * press, -.014, .085)
    for (const side of [-1, 1])
      brow(side < 0 ? l : r, .93, .08 + .026 * (1 - press), .009, -side * .717)
  },

  happy({ p, r, t, go, breathe, linger, smile }) {
    const grin = go(.039, .318)
    smile(.88 + grin * .099 + .017 * breathe)
    p.nod = .093 * pulse(t, .172, .54)
    p.lift += .044 * hop(t, .1, .66)
    p.gap += .018 * grin
    p.roll += .042 * linger
    r.bow += .015 * pulse(t, .31, .85)
  },

  confused({ p, l, r, both, brow, go, hold, breathe, linger }) {
    const left = hold(.115, .289, .544, .798)
    const right = hold(.575, .854, 1.201, 1.513)
    const doubt = go(1.05, 1.436) - .27 * go(2.31, 2.84)
    p.x = -.231 * left + .236 * right - .074 * linger
    p.y = -.063
    p.roll = -.099 * hold(.278, .53, .74, 1.064) + .144 * go(.914, 1.506)
    p.follow = .294
    both(.318, .504)
    l.lid = .24 * left + .052 * doubt
    r.lid = .32 * right + .734 * doubt + .036 * breathe
    l.y = -.046 * doubt
    r.y = .026 * doubt
    brow(l, go(.861, 1.21), .096 + .102 * doubt + .037 * linger, .086, -.172)
  },

  proud({ p, l, r, t, both, lids, brow, go, hold, breathe, linger }) {
    // 用外侧眉毛的不对称表现得意，眼睑保持平缓。
    const chin = go(.092, .556) - .42 * go(1.87, 2.53)
    const glance = hold(.511, .735, 1.566, 2.194)
    const lift = go(.344, .682) - .56 * go(1.701, 2.393)
    both(.384, .477)
    lids(.907 + .035 * breathe, 0, .012, .058)
    l.lid += .148
    l.curve = .038
    r.lid -= .084 * lift
    r.y = -.048 * lift
    r.tilt = -.089
    brow(r, .61 + .39 * lift, .1 + .064 * lift + .031 * linger, .067, -.131)
    p.x = .056 + .23 * glance + .082 * linger
    r.x = .026 * hold(.481, .584, .7, .842)
    p.y = -.116 - .051 * chin
    p.nod = -.062 * chin
    p.lift += .059 * chin
    p.roll = -.066 * chin
    p.follow = .29
    wink(l, t, 1.037, .363, .091)
  },

  lovestruck({ p, r, t, both, lids }) {
    const beat = pulse(t % .84, .21, .19) + .55 * pulse(t % .84, .44, .15)
    p.tone = 'pink'
    p.follow = .16
    p.roll = .09 * Math.sin(3.74 * t) - .045
    p.y = -.084 - .03 * beat
    p.lift += .042 * beat
    p.gap = .323
    both(.412 + .031 * beat, .54)
    lids(1.02 + .09 * Math.sin(3.74 * t) - .17 * beat, -.22, -.034, .086)
    r.lid += .064
  },

  shy({ p, l, r, t, both, lids, go, hold, linger }) {
    const hide = go(.022, .28) - .58 * go(1.154, 1.51)
    const peek = hold(1.077, 1.31, 1.81, 2.277)
    p.x = -.304 * hide + .27 * peek + .121 * linger
    p.y = -.024 + .158 * hide - .11 * peek
    p.yaw = -.071 * hold(.231, .66, 1.58, 2.37)
    p.roll = .123 * hide
    p.gap = .304
    p.follow = .181
    both(.219, .408)
    lids(.47 * hide, -.099, .012)
    l.lid += .22 * peek
    r.y -= .038 * peek
    wink(l, t, .284, .379, -.037)
    wink(r, t, .327, .345, -.037)
  },

  sad({ p, l, r, t, both, lids, brow, go, linger }) {
    const drop = go(.129, .694) - .42 * go(2.24, 2.879)
    const catchBreath = pulse(t, 1.22, .653) + .47 * linger
    both(.351, .478)
    lids(.484 + .219 * drop, -.528, -.048, .075 + .16 * catchBreath)
    l.tilt = -.079
    r.tilt = .079
    l.hollow = r.hollow = .49 + .2 * drop + .087 * catchBreath
    brow(l, .86, .118, .052, -.467)
    brow(r, .86, .118, .052, .467)
    p.y = -.047 + .139 * drop - .044 * catchBreath
    p.gap = .311
    p.lift -= .071 * drop
    p.nod = .052 * drop
    p.follow = .26
  },

  laughing({ p, t, both, beat, breathe }) {
    const jump = hop(t, .124, .414) + .786 * hop(t, .584, .372) + .56 * hop(t, .993, .335)
    p.lift += jump * .108
    p.roll += .079 * beat(2.14) * Math.exp(-t * 1.23)
    p.gap = .376
    p.nod = -.067 * jump + .03 * pulse(t, 1.317, .422)
    both(.461, .118 - .05 * jump + .009 * breathe, .177 + .057 * jump)
    p.tone = 'bright'
  },

  scared({ p, l, r, t, both, beat, go, hold, breathe, linger }) {
    const flinch = go(.032, .14) - .48 * go(1.119, 1.73)
    const tremor = Math.exp(-1.973 * t) + .179 * pulse(t, 1.29, .531)
    both(.267 - .042 * flinch, .431 + .012 * breathe)
    l.hollow = r.hollow = .98
    p.gap = .312 - .057 * flinch
    p.y = -.09 + .016 * tremor * beat(6.7)
    p.x = .029 * tremor * beat(8.3) - .181 * hold(1.201, 1.396, 1.954, 2.37) + .067 * linger
    p.lift -= .074 * flinch
    p.follow = .123
    p.tone = 'bright'
  },

  wronged({ p, both, lids, beat }) {
    both(.29, .47 + .018 * beat(4))
    lids(.16, -.17)
    p.y = .04
    p.roll = -.08
    p.tone = 'ice'
  },

  tsundere({ p, l, brow, go }) {
    const turn = go(.18, .4)
    p.x = .19 * turn
    p.y = -.15
    p.roll = .17 * turn
    p.follow = .1
    brow(l, 1, .12, .08, .16)
    l.lid = .34
  },

  disgusted({ p, r, lids, beat }) {
    lids(.46, .18, -.025)
    r.lower = .24
    p.x = -.15
    p.roll = -.14 + .035 * beat(1.4)
    p.gap = .39
  },

  speechless({ p, both, go }) {
    both(.32, .095)
    p.lift = 0
    p.follow = .05
    p.y = -.05 + .09 * go(.36, .87)
  },

  eager({ p, l, r, both, beat }) {
    both(.35, .62)
    l.star = r.star = .8
    p.lift += .064 * Math.abs(beat(.92))
    p.tone = 'gold'
  },

  contented({ p, smile, breathe }) {
    smile(.96)
    p.gap = .31
    p.nod = .072 + .036 * breathe
    p.roll = .034 * breathe
    p.tone = 'honey'
  },
} satisfies Partial<Record<PetState, Expression>>

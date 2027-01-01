import type { PetState } from '../catalog'
import { ease } from '../orb-surface'
import { pulse, wink, type Expression } from './context'

// =============== 日常陪伴 ===============
// 说明：短促移眼后留出读表情的停顿；指针接管时，待机的小幅自主扫视让位给跟随。
export const daily = {
  idle({ p, l, r, time, gaze, linger }) {
    const rest = 1 - ease(0, .23, Math.abs(gaze))
    const a = time % 9.4
    const glance = ease(2.7, 2.81, a) - ease(3.55, 3.74, a)
    const settle = ease(2.91, 3.24, a) - ease(3.78, 4.19, a)
    p.x = .116 * glance * rest
    p.yaw = .033 * settle * rest
    p.y -= .024 * glance * rest
    l.h = r.h = .65 + .008 * Math.sin(time * 1.65)
    l.lid = .064 * linger * rest
  },

  curious({ p, l, r, gaze, both, go, hold, linger }) {
    // 近侧眼先探出去，远侧稍眯，头歪过去后再凑近确认。
    const side = 2 * ease(-.56, .08, gaze) - 1
    const spot = hold(.03, .16, 1.79, 2.04)
    const tilt = go(.25, .65) - .55 * go(1.94, 2.54)
    const near = hold(.58, .76, 1.37, 1.71)
    both(.34 + .025 * near, .64 + .04 * spot)
    l.h -= .09 * side * tilt
    r.h += .09 * side * tilt
    l.lid = .23 * (1 + side) * tilt
    r.lid = .23 * (1 - side) * tilt
    p.x = side * (.18 * spot + .067 * near + .05 * linger)
    p.y -= .105 * spot
    p.follow = .62
    p.roll -= side * (.225 * tilt + .04 * linger)
    p.lift += .048 * tilt + .029 * near
  },

  bored({ p, l, both, lids, go, hold, linger }) {
    const up = hold(.24, .43, 1.03, 1.48)
    const across = go(.53, .75) - .55 * go(1.56, 1.91)
    const slump = go(1.19, 1.82)
    both(.368, .53)
    lids(.92 - .31 * up + .19 * slump, 0, -.014, .08)
    l.lid += .17 * across
    p.x = -.19 + .43 * across - .072 * linger
    p.y = -.12 - .209 * up + .093 * slump
    p.nod = -.071 * hold(.42, .73, 1.13, 1.73) + .054 * slump
    p.roll += .106 * go(.76, 1.48)
    p.lift -= .051 * slump
    p.power = .85
    p.follow = .14
  },

  playful({ p, l, r, t, both, hold, linger }) {
    const dart = hold(.03, .19, .93, 1.13) - .88 * hold(1.02, 1.19, 1.7, 1.96)
    const turn = hold(.21, .53, 1.02, 1.39) - .77 * hold(1.31, 1.59, 1.84, 2.26)
    both(.332, .637)
    wink(l, t, .46, .69, .136)
    r.lower = .28 * hold(.48, .67, .92, 1.2)
    p.x = .263 * dart + .084 * linger
    p.roll += .191 * turn
    p.lift += .074 * pulse(t, .32, .81) + .042 * pulse(t, 1.22, .74)
    p.follow = .37
  },

  humming({ p, l, r, t, both, go }) {
    // 两个短音接一记拖长音，留下轻轻摇头的尾韵。
    const note = pulse(t, .05, .43) + .83 * pulse(t, .52, .46) + .68 * pulse(t, 1.06, .95)
    const sway = go(.13, .53) - 2 * go(.63, 1.16) + go(1.31, 2.23)
    both(.41, .101, .066 + .039 * note)
    l.tilt = r.tilt = -.092 * sway
    p.roll += .152 * sway + .027 * Math.sin(t * 2.6)
    p.nod = -.066 * note
    p.lift += .046 * note
    p.follow = .16
  },
} satisfies Partial<Record<PetState, Expression>>

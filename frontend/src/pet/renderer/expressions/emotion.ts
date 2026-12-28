import type { PetState } from '../catalog'
import { mix } from '../orb-surface'
import { blink, close, hop, pulse, wink, type Expression } from './context'

// =============== 情绪反应 ===============
// 说明：先用眼形和视线交代反应，再让球体跟上。主动作只演一次，长按只留呼吸和小幅回看。
export const emotion = {
  excited({ p, l, r, t, both, go, hold, linger }) {
    const gather = pulse(t, 0, .32)
    const leap = hop(t, .21, .49) + .68 * hop(t, .78, .42)
    const delight = hold(1.26, 1.49, 1.86, 2.12)
    both(.354 + .027 * leap, .684 + .083 * go(.14, .28) - .082 * go(1.18, 1.54))
    l.lower = r.lower = .53 * gather
    close(l, delight, .163)
    close(r, delight, .143)
    p.y -= .089 * go(.12, .23) - .055 * go(1.31, 1.53)
    p.lift += .144 * leap - .047 * gather + .024 * linger
    p.roll += .091 * pulse(t, .29, .52) - .074 * pulse(t, .79, .48)
    p.follow = .43
  },

  surprised({ p, t, both, go, hold, linger }) {
    // 睁圆后整机定住，等消化了才眨一下眼、重新对焦。
    const snap = go(.018, .115)
    const recoil = pulse(t, .109, .3)
    const release = go(1.06, 1.42)
    const size = .53 + .042 * recoil - .062 * release
    both(mix(.33, size, snap), mix(.65, size, snap) + .073 * release)
    p.gap = .378
    p.y -= .065 * snap
    p.lift = .081 * go(.11, .26) + .044 * recoil + release * (p.lift - .062)
    p.nod = -.075 * recoil
    p.roll *= release
    p.follow = .19 * release
    blink(p, pulse(t, 1.055, .21))
    p.x = .134 * hold(1.29, 1.42, 1.81, 2.13) - .047 * linger
  },

  suspicious({ p, l, r, both, go, hold, linger }) {
    const glance = go(.04, .17) - .43 * go(1.86, 2.21)
    const narrow = go(.23, .51)
    const check = hold(.94, 1.09, 1.38, 1.58)
    both(.385, .54)
    l.lid = .36 + .25 * narrow + .42 * check
    l.slope = -.36 * narrow
    l.y = -.064 * narrow
    r.lid = .29 + .96 * narrow - .16 * check
    r.slope = -.16 * narrow
    r.lower = .08
    r.y = -.042
    p.x = -.315 * glance + .163 * check + .063 * linger
    p.y = -.119
    p.yaw = .092 * hold(.24, .53, 1.47, 1.83)
    p.roll += .069 * narrow
    p.follow = .12
  },

  angry({ p, both, lids, go, hold, linger }) {
    const cut = go(.055, .24)
    const press = hold(.31, .51, 1.04, 1.61) + .19 * linger
    both(.43, .508)
    lids(.81 * cut + .19 * press, .91 * cut, -.018 * cut, .08 * cut)
    p.tone = 'red'
    p.gap -= .043 * cut + .033 * press
    p.y = -.13 + .046 * press
    p.nod = .079 * press
    p.lift -= .055 * press
    p.follow = .34
  },

  happy({ p, l, r, t, go, linger }) {
    // 两边笑意错开，右眼笑得更高。
    close(l, go(.115, .39), .127)
    close(r, go(.044, .28), .162)
    r.y -= .055 * go(.16, .36)
    p.roll -= .063 * go(.24, .59) + .032 * linger
    p.lift += .081 * hop(t, .23, .69)
    p.nod = .071 * pulse(t, .66, .53)
    p.follow = .46
  },

  confused({ p, l, r, go, hold, linger }) {
    const left = hold(.06, .21, .45, .59)
    const right = hold(.5, .65, 1.19, 1.41)
    const puzzle = go(.45, .71) - .36 * go(1.84, 2.32)
    p.x = -.213 * left + .207 * right - .064 * linger
    p.roll += -.106 * hold(.22, .42, .62, .88) + .186 * go(.71, 1.06)
    p.follow = .23
    l.w += .046 * puzzle
    l.h += .058 * puzzle
    l.y -= .079 * puzzle
    r.w -= .048 * puzzle
    r.h -= .206 * puzzle
    r.lid = .57 * puzzle
    r.slope = .33 * puzzle
    r.y += .026 * puzzle
  },

  proud({ p, l, r, t, both, lids, go, hold, linger }) {
    const chin = go(.24, .66) - .34 * go(1.83, 2.36)
    const glance = hold(.08, .24, 1.55, 1.88)
    both(.393, .522)
    lids(.86, 0, .021, .19)
    r.lid -= .32 * glance
    r.slope = -.41 * glance
    r.y -= .042 * glance
    p.x = .21 * glance + .048 * linger
    p.y -= .147 * chin
    p.nod = -.097 * chin
    p.lift += .067 * chin
    p.roll -= .079 * chin
    p.follow = .2
    wink(l, t, .96, .43, .105)
  },

  lovestruck({ p, t, both, go, linger }) {
    // 心形由眼内遮罩绘制。初见时放大两次，保持时只做轻微起伏。
    const beat = pulse(t, .09, .29) + .6 * pulse(t, .421, .24) + .15 * linger
    both(.48 + .045 * beat, .51 + .045 * beat)
    p.tone = 'pink'
    p.follow = .16
    p.roll -= .093 * go(.33, .72)
    p.y -= .055 + .041 * beat
    p.lift += .064 * (pulse(t, .17, .31) + .55 * pulse(t, .5, .27))
  },

  shy({ p, l, r, both, go, hold, linger }) {
    const hide = go(.03, .24) - .57 * go(1.27, 1.68)
    const peek = hold(.59, .756, 1.15, 1.34) + .61 * hold(1.71, 1.9, 2.35, 2.66)
    const duck = go(.22, .54) - .55 * go(1.41, 1.93)
    both(.292, .5)
    l.lid = .58 * hide + .38 * peek
    r.lid = .58 * hide - .41 * peek
    l.slope = -.25 * hide
    r.slope = .17 * hide
    r.y = -.043 * peek
    close(l, hold(.18, .341, .56, .81), -.046)
    close(r, hold(.21, .39, .49, .67), -.046)
    p.x = -.262 * hide + .387 * peek + .084 * linger
    p.y += .196 * hide - .207 * peek
    p.yaw = -.111 * duck
    p.nod = .108 * duck
    p.roll += .16 * duck
    p.gap = .318
    p.follow = .08
  },

  sad({ p, l, r, t, both, lids, go, linger }) {
    const sink = go(.24, .82)
    const sigh = pulse(t, 1.14, .79) + .27 * linger
    both(.359, .533)
    lids(.58 + .28 * sink, -.61, -.022, .19 * sigh)
    l.tilt = -.12
    r.tilt = .12
    p.y += .13 * sink - .04 * sigh
    p.gap = .335
    p.lift -= .084 * sink + .019 * sigh
    p.nod = .084 * sink
    p.power = 1 - .28 * sink
    p.follow = .15
  },

  laughing({ p, t, both, go, linger }) {
    // 先挤眼再弹起，三拍依次缩短、减弱，最后只保留笑弧。
    const laugh = (delay: number) => pulse(t, .045 + delay, .4)
      + .76 * pulse(t, .493 + delay, .35) + .49 * pulse(t, .906 + delay, .32)
    const squeeze = laugh(0)
    const jump = laugh(.103)
    both(.451 - .031 * squeeze, .12 - .028 * squeeze, .174 + .064 * squeeze + .013 * linger)
    p.lift += .138 * jump
    p.nod = -.095 * jump + .062 * pulse(t, 1.26, .37)
    p.roll += .112 * jump * (1 - 2 * go(.48, .62) + 2 * go(.91, 1.05))
    p.gap = .393
    p.follow = .27
  },

  scared({ p, l, r, both, go, hold, linger }) {
    const shrink = go(.042, .161)
    const retreat = go(.19, .46) - .33 * go(1.69, 2.24)
    const scan = hold(.23, .353, 1.02, 1.17) - .62 * hold(1.1, 1.25, 1.68, 1.92)
    both(.37 - .112 * shrink, .56 - .23 * shrink)
    l.hollow = r.hollow = shrink
    p.gap -= .083 * shrink
    p.x = -.272 * scan + .059 * linger
    p.y -= .112 * shrink
    p.yaw = .117 * retreat
    p.roll += .103 * retreat
    p.lift = -.106 * retreat + .012 * linger
    p.follow = .09
  },

  wronged({ p, l, r, both, lids, go, hold, linger }) {
    // 眼角耷拉，忍住后向上求证，亮度从下垂的眼缘逐渐蓄起。
    const plead = go(.39, .72) - .41 * go(1.69, 2.07)
    const well = go(.23, 1.02)
    both(.391, .638)
    lids(.57 - .18 * plead, -.52, -.041, .123 * hold(1.07, 1.28, 1.43, 1.73))
    l.hollow = r.hollow = .59 * well
    l.y = .034
    p.power = .63 + .37 * well
    p.y = .081 - .221 * plead - .039 * linger
    p.gap = .317
    p.nod = .079 * go(.14, .45)
    p.roll -= .081 * plead
    p.lift -= .048 * go(.16, .55)
    p.follow = .17
  },

  tsundere({ p, l, r, go, hold, linger }) {
    const away = go(.051, .195) - .24 * go(1.84, 2.19)
    const turn = go(.23, .5)
    const peek = hold(1.09, 1.231, 1.58, 1.73) + .24 * linger
    l.lid = .82 * away - .51 * peek
    l.slope = .53 * away
    close(r, go(.17, .35), -.071)
    p.x = .266 * away - .347 * peek
    p.y -= .146 * away
    p.roll += .182 * turn
    p.yaw = .068 * turn
    p.follow = .08
  },

  disgusted({ p, l, r, both, go, hold, linger }) {
    const wince = hold(.036, .186, .261, .48)
    const turn = go(.265, .633) - .26 * go(1.66, 2.11)
    both(.363 - .094 * wince, .494 - .249 * wince)
    l.lid = .4 + .59 * turn
    l.slope = .35 * turn
    l.lower = .31 * turn
    r.lid = .38 - .17 * turn
    r.slope = -.42 * turn
    r.y = -.091 * turn
    p.x = -.229 * go(.119, .292) + .047 * linger
    p.yaw = .188 * turn
    p.roll -= .193 * turn
    p.lift -= .066 * wince
    p.follow = .1
  },

  speechless({ p, both, go }) {
    const flat = go(.133, .793)
    both(.329 + .096 * flat, .616 - .507 * flat)
    p.y += .083 * go(.42, .81)
    p.lift *= 1 - flat
    p.roll *= 1 - flat
    p.follow = 0
  },

  eager({ p, l, r, t, both, go, hold, linger }) {
    // 星芒先后点亮，留少许椭圆厚度托住小尺寸的四个尖角。光退后睁大眼凑近等答复。
    const shine = hold(.292, .467, 1.164, 1.419)
    const flash = pulse(t, .387, .286) + .88 * pulse(t, .667, .306)
    const near = go(1.137, 1.614)
    both(.33 + .171 * shine + .039 * flash + .076 * near, .65 + .036 * shine + .059 * flash + .101 * near)
    l.star = .87 * shine
    r.star = .87 * hold(.352, .516, 1.193, 1.452)
    p.power = 1 - .19 * shine + .19 * flash
    p.gap -= .061 * near
    p.y -= .113 * go(.126, .283) + .035 * linger
    p.lift += .051 * go(.42, .901) - .033 * near
    p.nod = -.055 * go(.291, .567) + .103 * near
    p.follow = .37
  },

  contented({ p, l, r, go, breathe }) {
    const stretch = go(.29, 1.42)
    close(l, go(.058, .64), .077)
    close(r, go(.15, .736), .077)
    l.w = r.w = .367 + .088 * stretch
    p.gap = .332 + .065 * stretch
    p.nod = -.058 * stretch + .021 * breathe
    p.lift += .053 * stretch - .082 * go(1.27, 2.37)
    p.follow = .12
  },
} satisfies Partial<Record<PetState, Expression>>

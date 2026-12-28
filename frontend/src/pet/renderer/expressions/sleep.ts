import type { PetState } from '../catalog'
import { ease, mix } from '../orb-surface'
import { pulse, wink, type Expression, type ExpressionContext, type Eye } from './context'

// =============== 睡眠基准与眼睑 ===============
// 说明：呼吸用连续时钟，切换睡姿不重启；睁眼、点头用片段时钟，可单独回放。
function rest({ p, time, both }: ExpressionContext) {
  const breath = Math.cos(time * 1.36)
  both(.418, .108, -.069)
  p.y = .073
  p.follow = 0
  p.roll = -.038 + .013 * breath
  p.lift = -.054 + .017 * breath
  p.power = .536 + .065 * breath
  p.light = .64 + .058 * breath
}

// 半睁时主要抬上眼睑，底边尽量不动；两端分别对齐熟睡和待机。
function openEye(e: Eye, amount: number) {
  const heavy = 4 * amount * (1 - amount)
  e.w = mix(e.w, .33, amount)
  e.h = mix(e.h, .65, amount)
  e.bow *= (1 - amount) ** 3
  e.lid = .78 * heavy
  e.curve = -.021 * heavy
  e.y = -.071 * heavy
}

// 犯困和主动入睡共用两次点头。主动入睡完全合眼，单独展示犯困时仍留一线亮光。
export function doze(c: ExpressionContext, progress: number, asleep: boolean) {
  const { p, l, r, linger } = c
  const { lift, roll } = p
  rest(c)
  const weight = (delay: number) => {
    const sink = ease(.012 + delay, .339 + delay, progress)
    const fight = ease(.388 + delay, .491 + delay, progress)
    const shut = ease(.553 + delay, .872 + delay, progress)
    return .79 * sink - .55 * fight + (asleep ? .76 : .56 - .1 * linger) * shut
  }
  openEye(l, 1 - weight(0))
  openEye(r, 1 - weight(.041))
  const dip = pulse(progress, .156, .407)
  const effort = pulse(progress, .442, .201)
  const second = pulse(progress, .59, .41)
  const settle = ease(.52, 1, progress)
  const dim = .34 * dip + (asleep ? 1 : .69) * settle
  p.y = mix(-.045, p.y, settle) + .068 * dip - .024 * effort
  p.nod = .102 * dip - .043 * effort + .072 * second
  p.roll = mix(roll, p.roll, settle) + .063 * dip - .044 * second
  p.lift = mix(lift, p.lift, settle) - .051 * dip + .022 * effort - .027 * second
  p.power = mix(1, p.power, dim)
  p.light = mix(1, p.light, dim)
}

// =============== 半醒与唤醒 ===============
// 说明：首次触碰只试开左眼。继续唤醒可从 0.76 秒接入，右眼随后跟上。
function stir(c: ExpressionContext, wake: boolean) {
  const { p, l, r, t, go, hold, linger } = c
  const { lift, roll } = p
  rest(c)
  // 38px 小球第一次只睁到约四像素，停住后合回，第二次才撑得更高。
  const first = hold(.015, .195, .276, .424)
  const peer = go(.419, .751)
  const droop = wake ? 0 : .27 * hold(1.09, 1.37, 1.49, 1.84) + .085 * linger
  const rise = wake ? go(.507, .777) : 0
  const clear = wake ? go(.805, 1.281) : 0
  openEye(l, .47 * first + .657 * peer - droop + .343 * rise)
  l.slope = -.19 * peer * (1 - rise)
  l.y -= .066 * peer * (1 - rise)
  p.x = -.109 * peer * (1 - rise)
  r.brightness = 1 - .31 * peer
  if (wake) {
    // 右眼开到七成时上睑仍遮住一部分，实际约半眼高，停一拍才完全睁开。
    const right = .7 * go(.591, .787) + .3 * go(.913, 1.079)
    openEye(r, right)
    r.brightness += .31 * right
    // 先往左找，扫向右边停住，眨眼回正后才跟随指针。
    p.x += -.259 * hold(.631, .791, 1.091, 1.237) + .272 * hold(1.101, 1.243, 1.564, 1.807)
    wink(l, t, 1.539, .245, -.039)
    wink(r, t, 1.572, .248, -.039)
    p.follow = go(1.686, 2.052)
  }
  const effort = (.31 * first + go(.483, .927) - droop) * (1 - clear)
  p.y = mix(p.y, -.045, clear) - .05 * effort
  p.roll = mix(p.roll, roll, clear) + .157 * effort
  p.nod = .047 * pulse(t, .26, .28) + .092 * droop - .059 * rise * (1 - clear)
  p.lift = mix(p.lift, lift, clear) + .052 * effort + .082 * rise * (1 - clear)
  const light = .26 * first + .62 * peer - .28 * droop + .38 * rise
  p.power = mix(p.power, 1, light)
  p.light = mix(p.light, 1, light)
}

export const sleep = {
  drowsy: c => doze(c, c.t / 2.5, false),
  sleeping: rest,
  peeking: c => stir(c, false),
  waking: c => stir(c, true),

  yawn(c) {
    const { p, l, r, go, hold } = c
    rest(c)
    const stretch = hold(.285, .801, 1.16, 1.917)
    openEye(l, .74 - .58 * go(.128, .681) + .34 * go(1.42, 2.133))
    openEye(r, .77 - .47 * go(.22, .757) + .22 * go(1.58, 2.267))
    p.y -= .18 * stretch
    p.nod = -.163 * stretch + .071 * hold(1.622, 1.965, 2.11, 2.63)
    p.lift += .097 * stretch
    p.power += .19
  },

  snore(c) {
    const { p, l, r, t } = c
    rest(c)
    // 七秒内两轮短吸、补吸、长呼。换气处回到同一呼吸基准。
    const cycle = t % 3.5
    const breath = (a: number) => .62 * ease(0, .519, a) + .38 * ease(.674, 1.035, a)
      - ease(1.193, 3.193, a)
    const air = breath(cycle)
    const lift = breath(cycle - .133)
    l.bow = r.bow = -.061 - .047 * air
    l.h = r.h = .103 + .019 * air
    p.lift += .081 * lift
    p.nod = -.053 * lift
    p.roll -= .079 * lift
    p.power += .111 * air
  },

  dreaming(c) {
    const { p, l, r, hold, linger } = c
    rest(c)
    const dream = hold(.123, .647, 2.32, 3.39) + .31 * linger
    l.bow += .197 * dream
    r.bow += .161 * dream
    p.x = .133 * hold(.256, .397, .871, 1.04) - .106 * hold(.94, 1.132, 1.65, 1.89)
    p.roll += .163 * hold(.43, 1.07, 2.18, 3.51)
    p.lift += .076 * dream
    p.power += .216 * dream
  },

  startled(c) {
    const { p, l, r, t, both, go, hold } = c
    rest(c)
    const snap = go(.173, .266)
    const alert = hold(.173, .266, .968, 1.474)
    both(.418 - .088 * snap + .114 * alert, .108 + .542 * snap + .064 * alert, -.069 * (1 - snap))
    p.gap += .044 * alert
    p.y -= .118 * snap + .071 * alert
    p.lift += .054 * snap + .164 * pulse(t, .263, .51) - .036 * pulse(t, .749, .28)
    p.roll += .144 * pulse(t, .311, .62) + .038 * snap
    p.power = mix(p.power, 1, snap)
    p.light = mix(p.light, 1, go(.212, .439))
    p.follow = go(1.31, 1.86)
    wink(l, t, .973, .216)
    wink(r, t, 1.004, .216)
  },

  snooze(c) {
    const { p, r, hold, go } = c
    rest(c)
    const resist = hold(.097, .514, .842, 1.179)
    const tuck = go(.39, 1.39)
    // 在小球上也能看出试睁的一眼，随即重新窝回去。
    openEye(r, .56 * resist)
    p.x = -.118 * tuck
    p.roll += .281 * tuck
    p.nod = .062 * tuck
    p.lift += .029 * resist - .045 * tuck
    p.power += .11 * resist
  },
} satisfies Partial<Record<PetState, Expression>>

import type { PetState } from '../catalog'
import { ease, mix } from '../orb-surface'
import { close, pulse, wink, type Expression, type ExpressionContext } from './context'

// =============== 睡眠与唤醒 ===============
// 说明：仅更新本帧姿态，动作调度和画布绘制由外层处理。
// 半醒和熟睡共用呼吸节奏，仅切换睁眼细节。
function rest({ p, l, r, t, time, both, go }: ExpressionContext, peeking: boolean) {
  const breath = Math.cos(time * 1.36)
  // 窄侧栏的球径约 38px，弧线保留约 1.5px 的厚度，呼吸变暗时也能看清闭眼。
  both(.322, .082, -.058)
  p.y = .071
  p.follow = 0
  p.lift = -.044 + breath * .017
  p.power = .396 + .092 * breath
  p.light = .605 + .063 * breath
  // 半醒时左眼先眯开一条缝，再垂下、费力抬起。右眼始终保持睡眠的弧度。
  if (peeking) {
    const stir = pulse(t, 0, .22)
    const first = go(.02, .26) - .78 * go(.27, .50)
    const raise = go(.45, 1.01)
    const droop = pulse(t, 1.08, .73)
    const open = mix(.33 * first, 1, raise) - .35 * droop - .09 * go(1.64, 2)
    // 上眼睑压住瞳面，下沿只移动少许，保留睡眼惺忪的半睁轮廓。
    l.w = mix(l.w, .277, open)
    l.h = mix(l.h, .498 + .012 * breath, open) - .016 * stir
    l.bow *= (1 - open) ** 2
    l.lid = .62 * open + .21 * droop
    l.slope = -.22 * open
    l.curve = -.026 * open
    l.y = -.154 * open
    // 头稍晚于眼睛抬起，困意回落时跟着轻轻点头，亮度从当前呼吸相位渐变。
    const effort = go(.18, 1.14)
    const light = .52 * go(0, .29) + .48 * raise
    p.roll += .106 * effort - .026 * droop
    p.nod = .04 * pulse(t, .25, .38) - .018 * effort + .051 * droop
    p.lift += .055 * effort - .023 * stir - .019 * droop
    p.power = mix(p.power, .84 + .024 * breath, light) - .055 * droop
    r.brightness = mix(1, .61, light)
    p.light = mix(p.light, .812 + .024 * breath, light)
  }
}

export const sleep = {
  drowsy({ p, l, r, t, both, lids }) {
    const a = t % 5.91
    const sink = ease(.03, 1.39, a) - ease(5.16, 5.91, a)
    const effort = ease(1.39, 1.63, a) - ease(1.83, 3.16, a)
    const weight = .17 + .83 * sink - .859 * effort
    both(.305, .445)
    lids(.334 + .827 * weight, 0, -.017, .062)
    close(l, .916 * weight ** 2, -.032)
    close(r, .838 * weight ** 2, -.029)
    p.y = -.061 + .129 * weight
    p.nod = .114 * weight - .066 * pulse(a, 1.47, .566)
    p.follow = .19
    p.power = .96 - .427 * weight
    p.lift -= .074 * weight
    p.light = 1 - .29 * weight
  },

  sleeping: context => rest(context, false),

  peeking: context => rest(context, true),

  waking({ p, l, r, t, go, hold }) {
    const open = go(.102, 1.11)
    close(l, 1 - go(.174, .798), -.033)
    close(r, 1 - go(.579, 1.343), -.033)
    wink(l, t, 1.379, .221, 0)
    wink(r, t, 1.412, .233, 0)
    p.gap = .28 + .067 * open
    p.power = .467 + .533 * open
    p.nod = .107 * (1 - open)
    p.roll += .098 * hold(.392, .873, 1.389, 1.94)
    p.x = .116 * hold(1.547, 1.747, 1.993, 2.428)
  },

  yawn({ p, both, t }) {
    const open = Math.sin(t * 1.15) ** 2
    both(.27, .28 - .22 * open, -.068 * open)
    p.nod = -.16 * open
    p.y = -.15
  },

  snore({ p, both, beat }) {
    both(.32, .07, -.065)
    p.lift = .054 * beat(.43)
    p.roll = -.12
    p.power = .6
    p.follow = 0
  },

  dreaming({ p, smile, beat }) {
    smile(1)
    p.roll = .09 * beat(.3)
    p.lift = .06 * beat(.48)
    p.follow = 0
    p.tone = 'mauve'
  },

  startled({ p, both, go, beat }) {
    const awake = go(.23, .34)
    both(.33, .06 + .57 * awake)
    p.lift += .14 * (awake - go(.4, .84))
    p.roll = .045 * beat(6) * awake
    p.gap = .39
  },

  snooze({ p, l, both, beat }) {
    both(.29, .064, -.047)
    l.h += .13 * Math.max(0, beat(.36))
    p.roll = .28
    p.lift = -.08
    p.power = .58
    p.follow = 0
  },
} satisfies Partial<Record<PetState, Expression>>

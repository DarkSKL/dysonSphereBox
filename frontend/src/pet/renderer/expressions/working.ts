import type { PetState } from '../catalog'
import { ease } from '../orb-surface'
import { hop, pulse, type Expression } from './context'

// =============== 倾听与思考 ===============
// 先用视线确定方向，球体稍后跟上。任务持续时，短暂移开视线再重新聚焦。
export const working = {
  listening({ p, l, r, t, both, go }) {
    const nod = pulse(t % 3.14, 1.138, .385)
    both(.337, .666)
    l.h -= .088
    l.y = .052
    r.y = -.049
    r.h += .062
    p.gap = .362
    p.x = .092
    p.y = -.11
    p.roll = -.197 * go(.075, .26) + .044 * nod
    p.nod = .086 * nod
    p.follow = .32
  },

  thinking({ p, r, t, both, lids, go }) {
    const reconsider = pulse(t % 3.78, 2.125, .512)
    both(.329, .571)
    lids(.195, -.122, .015, .071)
    r.lid += .573 - .23 * reconsider
    r.slope = -.235
    p.gap = .354
    p.x = .205 - .205 * reconsider
    p.y = -.253 + .047 * reconsider
    p.roll = -.124 * go(.107, .317)
    p.follow = 0
  },

  searching({ p, t, both, lids }) {
    // 左、中、右三个落点。中间只停一拍，快速扫过后在两端收紧上睑。
    const a = t % 3.04
    const scan = (delay: number) => ease(.433 + delay, .565 + delay, a)
      + ease(.701 + delay, .846 + delay, a) - 2 * ease(1.65 + delay, 1.891 + delay, a)
    const lock = pulse(a, .847, .43) + pulse(a, 1.905, .45)
    both(.353, .527)
    lids(.358 + .297 * lock, .233, 0, .098)
    p.gap = .353
    p.x = .257 * (scan(0) - 1)
    p.y = -.132 + .109 * (ease(1.65, 1.89, a) - ease(2.58, 2.79, a))
    p.roll = .087 * (scan(.114) - 1)
    p.follow = 0
  },

  working({ p, t, both, lids, go }) {
    const check = pulse(t % 2.31, .698, .328)
    both(.363, .581)
    lids(.476 + .178 * check, .54, -.012, .071)
    p.gap = .349
    p.y = -.061 + .043 * check
    p.nod = .077 * go(.088, .229) + .054 * pulse(t % 2.31, .787, .307)
    p.follow = .068
  },

  dictating({ p, l, r, both, t, go }) {
    const a = t % 2.15
    const phrase = pulse(a, .015, .282) + .72 * pulse(a, .34, .236) + pulse(a, .677, .31)
    both(.326, .549)
    l.h += .144 * phrase
    r.h -= .129 * phrase
    r.lid = .213
    p.gap = .37
    p.y = -.122
    p.roll = .109 * go(.083, .221)
    p.nod = .087 * pulse(a, 1.09, .349)
    p.follow = .107
  },

  writing({ p, t, both, lids }) {
    const a = t % 2.52
    const stroke = a % .84
    const line = ease(.707, .837, a) + ease(1.547, 1.677, a) - 2 * ease(2.387, 2.52, a)
    both(.328, .54)
    lids(.499 + .303 * pulse(stroke, .68, .16), .142, -.015)
    p.gap = .361
    p.x = -.169 + .338 * (ease(.021, .64, stroke) - ease(.697, .84, stroke))
    p.y = .007 + .059 * line
    p.roll = .092
    p.follow = 0
  },

  // =============== 通信与提醒 ===============
  // 发送向外追随，接收向内收拢，上传向上挑起。提醒只看向消息来源。
  sending({ p, l, r, t, both, go }) {
    const push = pulse(t % 1.92, .025, .33)
    both(.352, .496)
    l.lid = .464 + .307 * push
    l.slope = .37
    r.lid = .177
    p.gap = .39 + .034 * push
    p.x = .196 + .078 * push
    p.y = -.127
    p.roll = -.137 * go(.085, .258)
    p.yaw = -.082 * pulse(t, .109, .279)
    p.follow = 0
  },

  receiving({ p, t, both, lids, go }) {
    const catchUp = pulse(t % 1.92, .091, .299)
    both(.354 + .042 * catchUp, .618 - .171 * catchUp)
    lids(.082, -.196, .021, .163)
    p.gap = .316 - .04 * catchUp
    p.y = .049 + .071 * catchUp
    p.nod = .093 * pulse(t, .159, .296)
    p.roll = .079 * go(.151, .331)
    p.follow = 0
  },

  uploading({ p, t, both, lids, go }) {
    const send = pulse(t % 1.79, .015, .384)
    both(.309, .623 + .078 * send)
    lids(0, 0, 0, .224)
    p.gap = .364
    p.y = -.203 - .101 * send
    p.lift += .094 * hop(t, .098, .419)
    p.nod = -.04 * go(.128, .312)
    p.follow = 0
  },

  alerting({ p, l, r, t, both, go }) {
    const snap = pulse(t, .049, .229) + .68 * pulse(t, .428, .247)
    both(.348 + .04 * snap, .675 + .062 * snap)
    l.y = -.046
    r.h -= .128
    p.gap = .388
    p.x = -.178
    p.y = -.152
    p.roll = .139 * go(.093, .246)
    p.lift += .091 * hop(t, .093, .289) + .048 * hop(t, .465, .231)
    p.follow = .121
  },
} satisfies Partial<Record<PetState, Expression>>

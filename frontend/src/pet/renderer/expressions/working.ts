import type { PetState } from '../catalog'
import { clamp, ease, TAU } from '../orb-surface'
import { blink, hop, pulse, type Expression } from './context'

// =============== 任务与通信 ===============
// 说明：仅更新本帧姿态，动作调度和画布绘制由外层处理。
export const working = {
  listening({ p, r, t, both, go, hold, breathe, linger }) {
    both(.367, .564 + .01 * breathe)
    p.gap = .322
    p.nod = .073 * go(.226, .603) + .062 * pulse(t % 3.88, 1.318, .49)
    p.y = -.112
    p.roll = -.119 * go(.132, .471) + .042 * linger
    r.y = -.037 * hold(.345, .638, 1.621, 2.067)
  },

  thinking({ p, r, t, both, lids, go, breathe, linger }) {
    both(.377, .577)
    lids(.124, 0, 0, .031)
    r.lid += .238 + .077 * linger
    p.x = .193 * go(.08, .32) - .157 * pulse(t % 4.76, 2.071, .811)
    p.y = -.271 + .037 * breathe
    p.roll = -.097 * go(.22, .62)
    p.follow = .124
  },

  searching({ p, t, both, lids }) {
    const a = t % 3.4
    const step = (a % 1.7) / 1.7
    p.x = (a < 1.7 ? -1 : 1) * .203 * Math.cos(Math.PI * clamp(step / .66))
    p.y = -.073 + .083 * pulse(a, 1.73, 1.166)
    p.tone = 'cyan'
    p.follow = .09
    both(.381, .557)
    lids(.107 + .223 * pulse(step, .647, .337))
  },

  working({ p, t, both, lids }) {
    const a = t % 2
    both(.397, .578)
    lids(.318 + .071 * pulse(a, .75, .546), .129, 0, .049)
    p.y = -.067 + .071 * (ease(.12, 1.69, a) - ease(1.71, 2, a))
    p.nod = .067 * pulse(a, .671, .572)
    p.follow = .181
    p.tone = 'mint'
  },

  dictating({ p, t, both, beat }) {
    both(.381, .561 + .015 * beat(.856))
    p.y = -.117
    p.follow = .165
    p.tone = 'mauve'
    p.nod = .049 * pulse(t % 2.74, 1.79, .532)
  },

  writing({ p, t, both, lids }) {
    const a = (t % 3.2) < 2.49 ? t % 3.2 % .83 : 0
    p.x = -.106 + .212 * (clamp(a / .678) - ease(.68, .83, a))
    p.y = -.051 + .038 * Math.sin(t * TAU / 3.2)
    p.follow = .085
    both(.386, .579)
    lids(.16 + .145 * pulse(a, .679, .151))
  },

  sending({ p, t, both, lids }) {
    const a = t % 1.4
    p.gap += .041 * (ease(.067, .558, a) - ease(.939, 1.347, a))
    p.roll += .059 * pulse(a, .196, .784)
    p.follow = .157
    both(.391, .556)
    lids(.297 * pulse(a, .121, .573))
    p.tone = 'honey'
  },

  receiving({ p, t, both }) {
    const a = t % 1.42
    p.gap -= .046 * (ease(.11, .99, a) - ease(1.12, 1.42, a))
    p.follow = .16
    both(.391, .558)
    blink(p, pulse(a, 1.129, .194))
    p.tone = 'blue'
  },

  uploading({ p, t, both }) {
    p.y = -.127 - .085 * pulse(t % 1.404, .176, .985)
    p.tone = 'cyan'
    p.follow = .134
    both(.373, .598)
  },

  alerting({ p, t, both, hold, linger }) {
    const snap = pulse(t, .014, .386) + .56 * pulse(t, .538, .453)
    both(.362 + .047 * snap, .57 + .07 * snap)
    p.y = -.134 - .054 * snap
    p.lift += .042 * hop(t, 0, .49)
    p.tone = 'honey'
    p.x = -.106 * hold(.453, .69, 1.462, 1.817) + .082 * linger
  },
} satisfies Partial<Record<PetState, Expression>>

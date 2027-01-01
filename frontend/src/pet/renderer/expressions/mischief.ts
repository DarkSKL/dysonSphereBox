import type { PetState } from '../catalog'
import { hop, pulse, type Expression } from './context'

// =============== 搞怪互动 ===============
// 保留原指令名，俏皮动作由单眼挤笑完成。夸张动作只演一轮，随后停在关键姿态。
export const mischief = {
  tongue({ p, l, r, t, go }) {
    const squeeze = pulse(t, .061, .249)
    l.w = .439
    l.h = .111
    l.bow = .119 + .045 * squeeze
    l.tilt = .232
    r.w = .33
    r.h = .639 + .066 * squeeze
    p.gap = .359
    p.x = .136
    p.roll = -.209 * go(.089, .277)
    p.lift += .082 * hop(t, .063, .331)
    p.follow = .123
  },

  grimace({ p, l, r, t, go }) {
    const twist = go(.072, .201) + .31 * pulse(t, .231, .24)
    l.w = .413
    l.h = .131
    l.tilt = .572
    l.bow = -.072
    l.y = .075
    r.w = .289
    r.h = .693
    r.tilt = -.33
    r.y = -.063
    p.gap = .322
    p.roll = .194 * twist
    p.yaw = -.104 * twist
    p.follow = 0
  },

  playingDead({ p, t, both, go }) {
    const fall = go(.083, .369)
    const bump = hop(t, .372, .211)
    // 下坠后基本放平，让两笔始终沿对角线交叉。
    both(.565, .53)
    p.gap = .372
    p.roll = .048 * fall - .076 * bump
    p.lift = -.119 * fall + .057 * bump
    p.nod = .085 * fall
    p.follow = 0
    p.light = 1 - .27 * fall
  },

  sneaking({ p, l, r, go, hold }) {
    const peek = hold(.049, .154, .324, .478) + .88 * hold(.663, .753, 1.043, 1.344)
    l.w = .397
    l.h = .091
    l.bow = -.029
    l.y = .084
    r.w = .32
    r.h = .409 + .144 * peek
    r.lid = .99 - .674 * peek
    r.slope = -.235
    p.gap = .34
    p.x = .184 + .091 * peek
    p.y = .063
    p.roll = -.157 * go(.115, .332)
    p.follow = 0
  },

  eyeRoll({ p, r, both, lids, go, hold }) {
    const sweep = go(.116, .492)
    const up = hold(.015, .165, 1.056, 1.425)
    both(.342, .475)
    lids(.093, 0, 0, .39 * up)
    r.lower += .101
    p.gap = .369
    p.x = (-.219 + .418 * sweep) * up
    p.y = -.03 - .235 * up - .086 * hold(.168, .297, .33, .509)
    p.roll = -.152 * hold(.224, .553, 1.149, 1.54)
    p.follow = 0
  },

  dizzy({ p, l, r, t, both, go }) {
    const sway = 1 - go(.164, 1.519)
    const phase = 9.46 * t
    both(.52, .493)
    l.x = .049 * Math.cos(phase) * sway
    r.x = -l.x
    l.y = .069 * Math.sin(phase) * sway
    r.y = -l.y
    p.gap = .374
    p.roll = .317 * Math.sin(phase - .8) * sway * go(.059, .166) + .094 * go(.73, 1.39)
    p.lift = .073 * Math.cos(phase - .82) * sway
    p.follow = 0
  },
} satisfies Partial<Record<PetState, Expression>>

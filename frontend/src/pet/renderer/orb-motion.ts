import { clamp, ease, mix, TAU } from './orb-surface'
import type { Tone } from './palette'

// 眼睑收合量以半个眼高为单位，眼睑和眉毛的倾角相互独立。
export type Eye = {
  w: number
  h: number
  brightness: number
  x: number
  y: number
  tilt: number
  bow: number
  star: number
  lid: number
  slope: number
  curve: number
  lower: number
  hollow: number
  brow: number
  raise: number
  arch: number
  rake: number
}

function eye(): Eye {
  return {
    w: .255, h: .555, brightness: 1, x: 0, y: 0, tilt: 0, bow: 0, star: 0,
    lid: 0, slope: 0, curve: 0, lower: 0, hollow: 0,
    brow: 0, raise: .104, arch: .038, rake: 0,
  }
}

export type Pose = {
  left: Eye
  right: Eye
  tone: Tone
  x: number
  y: number
  gap: number
  roll: number
  lift: number
  yaw: number
  nod: number
  follow: number
  light: number
  power: number
}

export const pulse = (t: number, start: number, length: number) =>
  Math.sin(Math.PI * clamp((t - start) / length)) ** 2

function hop(t: number, start: number, length: number) {
  const u = clamp((t - start) / length)
  return 4 * u * (1 - u)
}

// 眨眼沿当前眼形闭合后缓慢睁开，可与单眼眨动叠加。
function close(e: Eye, amount: number, curl = 0) {
  if (amount <= 0) return
  const open = 1 - amount
  const before = (e.lid - 1) * e.h / 2 - Math.max(0, e.curve)
  e.y += amount * (e.lid - e.lower) * e.h * .21
  e.h = mix(e.h, .047, amount)
  e.w = mix(e.w, Math.max(.273, e.w * .88), amount)
  e.tilt *= 1 - .83 * amount
  e.bow = mix(e.bow, curl, amount)
  e.star *= open
  e.slope *= open
  e.curve *= open
  e.lid *= open
  e.lower *= open
  e.hollow *= open
  const after = (e.lid - 1) * e.h / 2 - Math.max(0, e.curve)
  e.raise += after - before - amount * .013
  e.brow *= 1 - .52 * amount
}

function wink(e: Eye, t: number, start: number, duration: number, curl = .074) {
  const u = (t - start) / duration
  close(e, ease(0, .31, u) - ease(.49, 1, u), curl)
}

export function blink(p: Pose, amount: number) {
  close(p.left, amount)
  close(p.right, amount)
}

export function pose(state: string, t: number, time: number, gaze: number): Pose {
  const l = eye(), r = eye()
  const p: Pose = {
    left: l, right: r, tone: 'primary', gap: .347, x: 0, y: -.045,
    lift: .023 * Math.sin(time * 1.92) + .007 * Math.sin(time * 2.83),
    roll: .012 * Math.sin(.93 * time), yaw: 0, nod: 0, follow: 1, light: 1, power: 1,
  }
  const both = (w: number, h: number, bow = 0) => {
    l.w = r.w = w
    l.h = r.h = h
    l.bow = r.bow = bow
  }
  const lids = (depth: number, slope = 0, curve = 0, lower = 0) => {
    l.lid = r.lid = depth
    l.slope = slope
    r.slope = -slope
    l.curve = r.curve = curve
    l.lower = r.lower = lower
  }
  const brow = (e: Eye, amount: number, raise: number, arch: number, rake = 0) => {
    e.brow = amount
    e.raise = raise
    e.arch = arch
    e.rake = rake
  }
  const beat = (rate: number) => Math.sin(t * TAU * rate)
  const go = (start: number, end: number) => ease(start, end, t)
  const hold = (a: number, b: number, c: number, d: number) => go(a, b) - go(c, d)
  const breathe = Math.sin(2.24 * time + .36) + .41 * Math.sin(3.46 * time)
  // 手动保持同一表情时只插入微动作，所有周期共用虚拟时钟。
  const linger = pulse(t % 5.73, 3.46, 1.27)
  const smile = (k: number) => {
    both(mix(.26, .414, k), mix(.515, .106, k), .135 * k)
  }
  switch (state) {
    case 'idle': {
      const rest = 1 - ease(0, .18, Math.abs(gaze))
      p.yaw = rest * .028 * Math.sin(time * .88)
      l.h = r.h = .555 + .009 * Math.sin(time * 2.43)
      break
    }
    case 'excited': {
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
      break
    }
    case 'surprised': {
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
      break
    }
    case 'suspicious': {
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
      break
    }
    case 'angry': {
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
      break
    }
    case 'drowsy': {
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
      break
    }
    case 'happy': {
      const grin = go(.039, .318)
      smile(.88 + grin * .099 + .017 * breathe)
      p.nod = .093 * pulse(t, .172, .54)
      p.lift += .044 * hop(t, .1, .66)
      p.gap += .018 * grin
      p.roll += .042 * linger
      r.bow += .015 * pulse(t, .31, .85)
      break
    }
    case 'curious': {
      // 指针横越中线时平滑改变朝向，先睁大双眼再歪头。
      const side = 2 * ease(-.58, .14, gaze) - 1
      const open = go(.066, .326)
      const tilt = go(.274, .733) - .32 * go(1.76, 2.64)
      const peek = hold(.045, .213, 1.78, 2.44)
      both(.293 + .036 * open, .533 + .082 * open + .015 * breathe)
      r.h += .038 * side
      l.h -= .038 * side
      l.y = .027 * side
      r.y = -.027 * side
      p.x = (.063 + .132 * peek) * side
      p.y = -.087 - .042 * peek
      p.follow = .76
      p.roll = -(.211 * tilt + .054 * linger) * side
      p.lift += .041 * tilt
      const lift = hold(.388, .63, 1.4, 1.99)
      brow(r, lift * clamp(side), .097, .04)
      brow(l, lift * clamp(-side), .097, .04)
      break
    }
    case 'confused': {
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
      break
    }
    case 'bored': {
      const roll = hold(.28, .64, .967, 1.46)
      const over = hold(.62, 1.15, 1.61, 2.22)
      both(.336, .451)
      lids(.941 - .472 * roll + .052 * breathe, 0, -.014, .118)
      p.x = .155 + .16 * go(1.14, 1.49) - .39 * over - .123 * linger
      p.y = -.058 - .28 * roll + .061 * go(1.42, 2.04)
      p.nod = .053 - .082 * over
      p.roll = .067 * go(.98, 1.54)
      p.power = .815
      p.follow = .19
      break
    }
    case 'proud': {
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
      break
    }
    case 'lovestruck': {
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
      break
    }
    case 'shy': {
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
      break
    }
    case 'sad': {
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
      break
    }
    case 'laughing': {
      const jump = hop(t, .124, .414) + .786 * hop(t, .584, .372) + .56 * hop(t, .993, .335)
      p.lift += jump * .108
      p.roll += .079 * beat(2.14) * Math.exp(-t * 1.23)
      p.gap = .376
      p.nod = -.067 * jump + .03 * pulse(t, 1.317, .422)
      both(.461, .118 - .05 * jump + .009 * breathe, .177 + .057 * jump)
      p.tone = 'bright'
      break
    }
    case 'scared': {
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
      break
    }
    case 'playful': {
      const chase = hold(.036, .321, .724, 1.181) - .83 * hold(.788, 1.22, 1.636, 2.043)
      p.x = .316 * chase + .112 * linger
      p.y += .124 * pulse(t, .266, .742) - .073 * pulse(t, 1.078, .784)
      p.roll = .224 * chase + .067 * beat(.453)
      both(.283, .544 + .014 * breathe)
      wink(l, t, .296, .441, .108)
      r.y -= .058 * pulse(t, .351, .637)
      break
    }
    case 'celebrate': {
      const star = hold(.089, .314, .894, 1.241)
      const settle = go(1.129, 1.54)
      both(.415, .417 - .319 * settle, .144 * settle)
      l.star = r.star = star
      p.lift += .098 * hop(t, .134, .839)
      p.tone = 'bright'
      p.roll += .039 * linger
      break
    }
    case 'sleeping':
    case 'peeking': {
      const breath = Math.cos(time * 1.36)
      // 窄侧栏的球径约 38px，弧线保留约 1.5px 的厚度，呼吸变暗时也能看清闭眼。
      both(.322, .082, -.058)
      p.y = .071
      p.follow = 0
      p.lift = -.044 + breath * .017
      p.power = .396 + .092 * breath
      p.light = .605 + .063 * breath
      // 半醒时左眼先眯开一条缝，再垂下、费力抬起。右眼始终保持睡眠的弧度。
      if (state === 'peeking') {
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
      break
    }
    case 'waking': {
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
      break
    }
    case 'listening':
      both(.367, .564 + .01 * breathe)
      p.gap = .322
      p.nod = .073 * go(.226, .603) + .062 * pulse(t % 3.88, 1.318, .49)
      p.y = -.112
      p.roll = -.119 * go(.132, .471) + .042 * linger
      r.y = -.037 * hold(.345, .638, 1.621, 2.067)
      break
    case 'thinking':
      both(.377, .577)
      lids(.124, 0, 0, .031)
      r.lid += .238 + .077 * linger
      p.x = .193 * go(.08, .32) - .157 * pulse(t % 4.76, 2.071, .811)
      p.y = -.271 + .037 * breathe
      p.roll = -.097 * go(.22, .62)
      p.follow = .124
      break
    case 'searching': {
      const a = t % 3.4
      const step = (a % 1.7) / 1.7
      p.x = (a < 1.7 ? -1 : 1) * .203 * Math.cos(Math.PI * clamp(step / .66))
      p.y = -.073 + .083 * pulse(a, 1.73, 1.166)
      p.tone = 'cyan'
      p.follow = .09
      both(.381, .557)
      lids(.107 + .223 * pulse(step, .647, .337))
      break
    }
    case 'working': {
      const a = t % 2
      both(.397, .578)
      lids(.318 + .071 * pulse(a, .75, .546), .129, 0, .049)
      p.y = -.067 + .071 * (ease(.12, 1.69, a) - ease(1.71, 2, a))
      p.nod = .067 * pulse(a, .671, .572)
      p.follow = .181
      p.tone = 'mint'
      break
    }
    case 'orbit':
      p.x = .113 * Math.cos(t * TAU / 2.25 - .22)
      p.y += .071 * Math.sin(t * TAU / 2.25 - .22)
      p.follow = .196
      both(.391, .561 + .018 * breathe)
      break
    case 'radar':
      p.tone = 'mint'
      p.gap = .302
      p.follow = .085
      p.x = .097 * Math.sin(t * TAU / 2.65 - .106)
      both(.421, .576)
      lids(.122 + .131 * Math.sin(t * TAU / 2.65) ** 6)
      break
    case 'progress': {
      const a = t % 3.05
      both(.388, .586)
      p.y = .014 - .095 * (ease(.17, 2.22, a) - ease(2.716, 3.05, a))
      p.gap = .325
      p.tone = 'cyan'
      p.follow = .172
      break
    }
    case 'spawning': {
      const open = go(.082, .746)
      p.gap = .284 + .063 * open
      p.power = go(.062, .384)
      p.x = .177 * hold(.943, 1.183, 1.63, 2.051)
      both(.306 - .051 * open, .046 + .509 * open + .058 * pulse(t, .534, .477))
      p.nod = -.045 * pulse(t, .57, .666)
      break
    }
    case 'humming':
      both(.32, .072, -.076 - .024 * beat(1.22))
      p.roll = .118 * beat(.61)
      p.nod = .079 * beat(1.22)
      break
    case 'dictating':
      both(.381, .561 + .015 * beat(.856))
      p.y = -.117
      p.follow = .165
      p.tone = 'mauve'
      p.nod = .049 * pulse(t % 2.74, 1.79, .532)
      break
    case 'writing': {
      const a = (t % 3.2) < 2.49 ? t % 3.2 % .83 : 0
      p.x = -.106 + .212 * (clamp(a / .678) - ease(.68, .83, a))
      p.y = -.051 + .038 * Math.sin(t * TAU / 3.2)
      p.follow = .085
      both(.386, .579)
      lids(.16 + .145 * pulse(a, .679, .151))
      break
    }
    case 'sending': {
      const a = t % 1.4
      p.gap += .041 * (ease(.067, .558, a) - ease(.939, 1.347, a))
      p.roll += .059 * pulse(a, .196, .784)
      p.follow = .157
      both(.391, .556)
      lids(.297 * pulse(a, .121, .573))
      p.tone = 'honey'
      break
    }
    case 'receiving': {
      const a = t % 1.42
      p.gap -= .046 * (ease(.11, .99, a) - ease(1.12, 1.42, a))
      p.follow = .16
      both(.391, .558)
      blink(p, pulse(a, 1.129, .194))
      p.tone = 'blue'
      break
    }
    case 'uploading':
      p.y = -.127 - .085 * pulse(t % 1.404, .176, .985)
      p.tone = 'cyan'
      p.follow = .134
      both(.373, .598)
      break
    case 'alerting': {
      const snap = pulse(t, .014, .386) + .56 * pulse(t, .538, .453)
      both(.362 + .047 * snap, .57 + .07 * snap)
      p.y = -.134 - .054 * snap
      p.lift += .042 * hop(t, 0, .49)
      p.tone = 'honey'
      p.x = -.106 * hold(.453, .69, 1.462, 1.817) + .082 * linger
      break
    }
    case 'powering-down': {
      const off = go(.78, 1.601)
      blink(p, go(.033, .917))
      p.gap = .347 * (1 - off) + .018 * off
      l.w = r.w = .246 * (1 - off) + .027
      p.power = 1 - go(1.391, 1.871)
      p.light = 1 - .62 * off
      p.follow = 0
      p.roll = p.lift = 0
      break
    }
  }
  return p
}

// =============== 主动入睡 ===============
// 说明：眼皮逐渐下垂，短暂撑开后才完全合拢。以同一时刻的熟睡姿态为终点，接上原有呼吸。
export function fallingAsleep(progress: number, time: number): Pose {
  const p = pose('sleeping', 0, time, 0)
  const first = ease(.01, .37, progress)
  const effort = ease(.37, .51, progress) - ease(.55, .87, progress)
  const settle = ease(.56, .91, progress)
  const closeEye = (e: Eye, delay: number) => {
    const amount = .7 * ease(.01 + delay, .37 + delay, progress)
      - .43 * effort + .3 * ease(.56 + delay, .87 + delay, progress)
    // 半闭时让上眼睑压住瞳面，合眼后只留下柔和的弧线。
    const lid = 4 * amount * (1 - amount)
    e.w = mix(.255, e.w, amount)
    e.h = mix(.555, e.h, amount)
    e.lid = .72 * lid
    e.curve = -.024 * lid
    e.y = -.06 * lid
    e.bow *= ease(.48, 1, amount)
  }
  closeEye(p.left, 0)
  closeEye(p.right, .028)

  // 头部比眼睑稍晚下沉，最后一次点头后逐步收掉眼光和球壳亮度。
  const dip = pulse(progress, .16, .38)
  const nod = pulse(progress, .58, .42)
  const dim = .26 * first - .08 * effort + .74 * ease(.54, 1, progress)
  p.y = mix(-.045, p.y, .45 * first + .55 * settle)
  p.nod = .084 * dip - .026 * effort + .069 * nod
  p.roll += .052 * dip - .067 * nod
  p.lift = mix(.018 * Math.sin(time * 1.92), p.lift, settle) - .035 * dip + .018 * effort - .025 * nod
  p.power = mix(1, p.power, dim)
  p.light = mix(1, p.light, dim)
  return p
}

const eyeFields = Object.keys(eye()) as (keyof Eye)[]

// 仅插值一组轮廓，避免表情过渡中短暂出现两张脸。
export function blend(from: Pose, to: Pose, k: number) {
  for (const key of ['x','y','gap','roll','lift','yaw','nod','follow','power','light'] as const)
    to[key] = mix(from[key], to[key], k)
  for (const side of ['left','right'] as const) {
    for (const key of eyeFields)
      to[side][key] = mix(from[side][key], to[side][key], k)
  }
}

// 眼内图案使用归一化坐标，纵轴正方向向下。
export function insideHeart(x: number, y: number) {
  const d = x * x + y * y - 1
  return d ** 3 + x * x * y ** 3 <= 0
}

type Signal = (age: number, side: number, u: number, v: number) => number

const turn = Math.PI * 2

// 保留约一个发光点宽的过渡，避免细线落在采样点之间时消失。
function band(distance: number, core: number, edge: number): number {
  return Math.min(1, Math.max(0, (edge - Math.abs(distance)) / (edge - core)))
}

function repeat(distance: number, spacing: number): number {
  return distance - spacing * Math.round(distance / spacing)
}

function dot(x: number, y: number, radius: number): number {
  // 纵向像素更多，按高宽比修正圆点。
  return band(Math.sqrt(x * x + 2.56 * y * y), radius - .08, radius + .08)
}

// 每种任务信号只注册一次，按点阵坐标计算发光强度。
const signals = new Map<string, Signal>([
  ['uploading', (age, _side, u, v) => {
    const y = repeat(v + age * .94 - .58 * Math.abs(u) + .29, .66)
    return band(y, .067, .17) * band(u, .62, .84) * band(v, .68, .98)
  }],

  ['sending', (age, side, u, v) => {
    // 左右眼的横向正方向都从鼻梁指向外侧。
    const x = side * u
    const arrow = repeat(x + 1.13 * Math.abs(v) - age * 1.32 + .16, .96)
    return band(arrow, .105, .26) * band(v, .46, .65) * band(x, .73, 1.05)
  }],

  ['receiving', (age, side, u, v) => {
    const x = -side * u
    const t = (age / 1.42) % 1
    const tip = -.42 + 1.07 * Math.min(1, t / .68)
    const chevron = x + 1.16 * Math.abs(v)
    const arrow = band(chevron - tip, .12, .29)
    const arrival = band(t - .7, .035, .23)
    const cup = band(x - .69 + .88 * v * v, .08, .21) * band(v, .45, .63)
    const next = band(chevron + .42, .12, .29)
    const blend = band(1 - t, 0, .22)
    const incoming = Math.max(arrow * (1 - blend), next * blend) * band(v, .42, .61)
    return Math.max(incoming, cup * (.38 + .62 * arrival), dot(x - .53, v, .36) * arrival)
  }],

  ['progress', (age, _side, u, v) => {
    const t = age % 3.05
    const row = Math.round((.75 - v) / .3)
    if (row < 0 || row > 5) return 0
    const bar = band(v - (.75 - row * .3), .068, .125) * band(u, .64, .82)
    const fill = Math.min(1, Math.max(0, (t - row * .4) / .16))
    const level = row === 0 ? 1 : fill * band(t, 2.72, 3.05)
    return bar * (.14 + .86 * level)
  }],

  ['orbit', (age, side, u, v) => {
    const a = turn * (age / 2.25 + .08 * side)
    const x = (u - .24 * v) / .64
    const y = v / .73
    const ring = band(Math.sqrt(x * x + y * y) - 1, .045, .22)
    const lag = (a - Math.atan2(y, x) + turn) / turn
    const tail = Math.max(0, 1 - (lag - Math.floor(lag)) / .48)
    const cy = .73 * Math.sin(a)
    const head = dot(u - .64 * Math.cos(a) - .24 * cy, v - cy, .245)
    return Math.max(head, ring * (.15 + .77 * tail * tail))
  }],

  ['radar', (age, _side, u, v) => {
    const a = turn * (age / 2.65 - .25)
    const x = u / .82, y = v / .78
    const r = Math.sqrt(x * x + y * y)
    const cos = Math.cos(a), sin = Math.sin(a)
    const along = x * cos + y * sin
    const across = y * cos - x * sin
    const beam = along > 0 ? band(across, .053, .215) : 0
    const fan = across < 0 && along > 0 ? .65 * along / r : 0
    const rim = .28 * band(r - 1, .025, .145)
    return Math.max(dot(u, v, .18), rim, Math.max(beam, fan) * band(r, .9, 1.1))
  }],

  ['dictating', (age, side, u, v) => {
    const column = Math.floor((u + 1) * 2)
    const x = column * .5 - .75
    const phase = age * 5.4 - column * 1.56 - side * .35
    const height = .39 + .2 * Math.sin(phase) + .09 * Math.sin(phase * 1.63)
    return band(u - x, .12, .215) * band(v, height - .047, height + .064)
  }],

  ['working', (age, _side, u, v) => {
    const row = Math.round(v / .25) + 3
    if (row < 0 || row > 6) return 0
    const scan = (age * 3.5) % 7
    const lag = (scan - row + 7) % 7
    const head = band(repeat(scan - row, 7), .25, 1.2)
    const trail = .62 * band(lag, 0, 3.8)
    return band(v + .75 - row * .25, .05, .093) * band(u, .72, .93)
      * Math.max(.12, head, trail)
  }],

  ['writing', (age, _side, u, v) => {
    const row = Math.round((v + .45) / .45)
    if (row < 0 || row > 2) return 0
    const t = age % 3.2
    const step = Math.min(1, Math.max(0, (t - row * .91) / .68))
    const end = row === 2 ? .2 : .64
    const start = row === 0 ? -.31 : -.65
    const tip = start + (end - start) * step
    const y = v + .45 - row * .45
    const ink = band(Math.max(0, -.65 - u, u - tip), .03, .16) * band(y, .052, .118)
    const visible = row === 0 ? 1 : Math.min(1, step * 8)
    const reset = band(t, 2.78, 3.2)
    // 笔尖回到下一行起点时隐藏回程轨迹。
    const line = Math.min(2, Math.floor(t / .91))
    const local = t - line * .91
    const back = line === 2 ? 0 : Math.max(0, (local - .68) / .23)
    const penX = back > 0 ? .64 - 1.29 * back : tip
    const pen = line === row || back > 0 ? dot(u - penX, v + .45 - (line + back) * .45, .21) : 0
    const first = row === 0 ? Math.max(dot(u + .31, y, .21), .82 * band(u + .48, .2, .33) * band(y, .052, .118)) : 0
    return Math.max(ink * .82 * visible, pen) * reset + first * (1 - reset)
  }],

  ['listening', (age, side, u, v) => {
    // 波前向外侧弯曲，在靠近耳朵时收窄。
    const x = side * u
    const wave = repeat(x + .93 * v * v + age * .89 - .35, .84)
    const arc = band(wave, .066, .196) * band(v, .32 + .2 * x, .61 + .2 * x)
    const focus = dot(x + .64, v, .195 + .045 * Math.sin(turn * age * .89 / .84))
    return Math.max(focus, arc * band(x - .18, .58, .88))
  }],

  ['thinking', (age, side, u, v) => {
    const i = Math.round(u / .59)
    if (Math.abs(i) > 1) return 0
    const beat = band(repeat(age - .33 * (i + 1) - .07 * side, 1.66), .04, .36)
    return dot(u - i * .59, v + .21 * beat, .202 + .05 * beat) * (.43 + .57 * beat)
  }],

  ['searching', (age, _side, u, v) => {
    const t = (age % 3.4) / 1.7
    const phase = t % 1
    const x = (t < 1 ? -1 : 1) * .53 * Math.cos(Math.PI * Math.min(1, phase / .66))
    const lock = band(phase - .81, .07, .19)
    const beam = band(u - x, .085, .24) * band(v, .47, .72)
    const target = dot(u - x, v, .25 + .14 * lock)
    return Math.max(target, beam * (.8 - .43 * lock))
  }],

  ['alerting', (age, _side, u, v) => {
    const beat = band(repeat(age - .32, 1.86), .14, .51)
    const stem = band(u, .152 - .07 * v, .303 - .07 * v) * band(v + .266, .374, .51)
    return Math.max(stem, dot(u, v - .576, .271)) * (.4 + .6 * beat)
  }],
])

export function isSignalState(state: string): boolean {
  return signals.has(state)
}

/** 只返回眼内单个点的亮度，轮廓和颜色由渲染器处理。 */
export function eyeSignal(state: string, age: number, side: number, u: number, v: number): number {
  const signal = signals.get(state)
  return signal ? signal(age, side, u, v) : 0
}

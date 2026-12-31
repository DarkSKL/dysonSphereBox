import { ease, TAU } from './orb-surface'

// =============== 眼内图案 ===============
// 坐标沿眼睛半轴归一化，向下为正。图案直接替代发光面，另一只普通眼返回满亮度。
type Signal = (age: number, side: number, u: number, v: number) => number

// 粗笔画保留一圈软边，缩到悬浮球大小仍能分开相邻笔画。
function band(distance: number, core: number, edge: number): number {
  return Math.min(1, Math.max(0, (edge - Math.abs(distance)) / (edge - core)))
}

// 两个圆瓣接到同一个尖底。加深中心凹口，避免低分辨率下连成圆斑。
function heart(u: number, v: number): number {
  const x = Math.abs(u)
  if (v < -.27) return band(Math.hypot(x - .435, v + .27), .405, .485)
  if (v < .03) return band(Math.hypot(Math.max(0, x - .435), v + .27), .405, .485)
  return band(x + .9 * (v - .03), .71, .81)
}

function cross(u: number, v: number): number {
  const x = Math.abs(u), y = Math.abs(v)
  return band(Math.hypot(x - y, Math.max(0, x + y - 1.075)), .174, .333)
}

function ring(u: number, v: number): number {
  return band(Math.hypot(u, v) - .675, .164, .272)
}

// =============== 表情与任务信号 ===============
// 只登记需要逐点控制的眼睛。加载、提醒和通信直接使用眼形、错拍和整眼亮度。
const signals = new Map<string, Signal>([
  ['lovestruck', (_age, _side, u, v) => heart(u, v)],
  ['heartHands', (_age, side, u, v) => side < 0 ? 1 : heart(u, v)],
  ['playingDead', (_age, _side, u, v) => cross(u, v)],
  ['failure', (_age, side, u, v) => side < 0 ? cross(u, v) : 1],
  ['dizzy', (_age, _side, u, v) => ring(u, v)],
  ['research', (_age, side, u, v) => side < 0 ? ring(u, v) : 1],

  ['warning', (_age, side, u, v) => {
    if (side < 0) return 1
    const stem = band(u, .35 - .1 * v, .51 - .1 * v) * band(v + .36, .43, .54)
    const dot = band(Math.hypot(u, (v - .62) * 1.66), .318, .445)
    return Math.max(stem, dot)
  }],

  // 一道贯穿眼面的暗缝，避免多道细条在小尺寸下混成灰色。
  ['offline', (_age, side, _u, v) => 1 - band(v - .12 * side, .161, .252)],
  // 顺时针转动的开口弧。端点取最近的圆帽，中心和缺口完全熄灭。
  ['retry', (age, side, u, v) => {
    const phase = TAU * (age / 1.32 + .38 + .112 * side)
    const cos = Math.cos(phase), sin = Math.sin(phase)
    const x = u * cos + v * sin, y = v * cos - u * sin
    const radius = Math.hypot(x, y)
    const d = x > .36 * radius ? Math.hypot(x - .248, Math.abs(y) - .644) : radius - .69
    const lead = ease(.65, -.65, y)
    return band(d, .106 + .074 * lead, .201 + .074 * lead) * (.36 + .64 * lead)
  }],

  // 曲速每眼两笔，前后错开飞掠。两笔之间留出足够的暗隙。
  ['warp', (age, side, u, v) => {
    const t = age - .046 * side
    const fly = ease(.055, .195, t) - ease(.26, .478, t)
    const trail = ease(.193, .334, t) - ease(.43, .653, t)
    const x = v < 0 ? u - .19 * fly : u + .23 - .39 * trail
    const end = v < 0 ? .65 : .376
    const front = ease(-end, end, x)
    const d = Math.hypot(Math.max(0, Math.abs(x) - end) * 1.44, Math.abs(v) - .424)
    return band(d, .111 + .08 * front, .213 + .08 * front) * (.51 + .49 * front)
  }],

  // 跃迁的亮芯先缩成一点，外环向外扩开后保留暗隙，区别于晕圈的双空心眼。
  ['jump', (age, _side, u, v) => {
    const radius = Math.hypot(u, v)
    const core = band(radius, .164, .261)
    const wave = band(radius - .382 - .412 * ease(.193, .716, age), .109, .192)
    return Math.max(core, wave * (1 - .38 * ease(.896, 1.268, age)))
  }],

  // 单眼扫过一块扇面，前沿最亮，扫过的区域逐渐变暗。
  ['radar', (age, side, u, v) => {
    if (side < 0) return 1
    const angle = TAU * (age / 2.35 - .326)
    const lag = (angle - Math.atan2(v, u) + TAU * 2) % TAU
    const radius = Math.hypot(u, v)
    const fan = (1 - .76 * ease(.26, 1.86, lag)) * band(lag, 1.79, 1.98)
    return Math.max(band(radius, .145, .247), fan * band(radius, .871, .976))
  }],

  // 进度从左至右贯穿双眼，充能从眼底同步上升。满亮后停留，再柔和复位。
  ['progress', (age, side, u) => {
    const t = age % 2.8
    const fill = Math.min(1, t / 2.08)
    const x = (u + side + 2) * .25
    return .23 + .77 * Math.min(1, Math.max(0, (fill - x + .08) * 9)) * band(t, 2.45, 2.8)
  }],
  ['charging', (age, _side, _u, v) => {
    const t = age % 2.4
    const level = .55 - 1.67 * Math.min(1, t / 1.82)
    const fill = Math.min(1, Math.max(0, (v - level + .14) / .25))
    const base = Math.min(1, Math.max(0, (v - .55 + .14) / .25))
    return .16 + .84 * (base + (fill - base) * band(t, 2.07, 2.4))
  }],
])

export function isSignalState(state: string): boolean {
  return signals.has(state)
}

/** 仅返回眼内采样点的亮度，轮廓和颜色由绘制层处理。 */
export function eyeSignal(state: string, age: number, side: number, u: number, v: number): number {
  return signals.get(state)?.(age, side, u, v) ?? 0
}

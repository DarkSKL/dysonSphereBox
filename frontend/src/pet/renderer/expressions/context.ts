import { clamp, ease, mix } from '../orb-surface'
import type { Tone } from '../palette'

// =============== 屏幕眼形 ===============
// 说明：上下眼睑各以半个眼高为单位裁切。眼内图案随眼形一起收合。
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
}

export function eye(): Eye {
  return {
    w: .33, h: .65, brightness: 1, x: 0, y: 0, tilt: 0, bow: 0, star: 0,
    lid: 0, slope: 0, curve: 0, lower: 0, hollow: 0,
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

export function hop(t: number, start: number, length: number) {
  const u = clamp((t - start) / length)
  return 4 * u * (1 - u)
}

// 眨眼沿当前眼形闭合后缓慢睁开，可与单眼眨动叠加。
export function close(e: Eye, amount: number, curl = 0) {
  if (amount <= 0) return
  amount = clamp(amount)
  const open = 1 - amount
  e.y += amount * (e.lid - e.lower) * e.h * .21
  e.h = mix(e.h, .104, amount)
  e.w = mix(e.w, clamp(e.w) * .08 + .385, amount)
  e.tilt *= 1 - .83 * amount
  e.bow = mix(e.bow, curl, amount)
  e.star *= open
  e.slope *= open
  e.curve *= open
  e.lid *= open
  e.lower *= open
  e.hollow *= open
}

export function wink(e: Eye, t: number, start: number, duration: number, curl = .074) {
  const u = (t - start) / duration
  close(e, ease(0, .31, u) - ease(.49, 1, u), curl)
}

export function blink(p: Pose, amount: number) {
  close(p.left, amount)
  close(p.right, amount)
}

// =============== 单帧姿态上下文 ===============
// 说明：t 是进入当前表情后的秒数，time 是连续时钟，gaze 是水平视线。每帧重建双眼，避免表情间残留。
export function createContext(t: number, time: number, gaze: number) {
  const l = eye(), r = eye()
  const p: Pose = {
    left: l, right: r, tone: 'gold', gap: .37, x: 0, y: -.045,
    lift: .016 * Math.sin(time * 1.65) + .005 * Math.sin(time * 2.37),
    roll: .008 * Math.sin(.93 * time), yaw: 0, nod: 0, follow: 1, light: 1, power: 1,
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
  const go = (start: number, end: number) => ease(start, end, t)
  const hold = (a: number, b: number, c: number, d: number) => go(a, b) - go(c, d)
  const breathe = Math.sin(2.24 * time + .36) + .41 * Math.sin(3.46 * time)
  // 手动保持同一表情时只插入微动作，所有周期共用虚拟时钟。
  const linger = pulse(t % 5.73, 3.46, 1.27)
  return { p, l, r, t, time, gaze, both, lids, go, hold, breathe, linger }
}

export type ExpressionContext = ReturnType<typeof createContext>
export type Expression = (context: ExpressionContext) => void

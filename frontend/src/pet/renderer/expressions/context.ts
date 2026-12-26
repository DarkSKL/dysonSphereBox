import { clamp, ease, mix, TAU } from '../orb-surface'
import type { Tone } from '../palette'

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

export function eye(): Eye {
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

export function hop(t: number, start: number, length: number) {
  const u = clamp((t - start) / length)
  return 4 * u * (1 - u)
}

// 眨眼沿当前眼形闭合后缓慢睁开，可与单眼眨动叠加。
export function close(e: Eye, amount: number, curl = 0) {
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
  return { p, l, r, t, time, gaze, both, lids, brow, beat, go, hold, breathe, linger, smile }
}

export type ExpressionContext = ReturnType<typeof createContext>
export type Expression = (context: ExpressionContext) => void

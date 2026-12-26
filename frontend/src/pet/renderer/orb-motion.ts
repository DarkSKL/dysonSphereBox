import type { PetState } from './catalog'
import { expressions } from './expressions'
import { createContext, eye, pulse, type Eye, type Pose } from './expressions/context'
import { ease, mix } from './orb-surface'

export { blink, pulse, type Eye, type Pose } from './expressions/context'

// =============== 表情采样 ===============
// 说明：按注册标识计算当前姿态，保留绘制层原有的眨眼、过渡与主动入睡入口。
export function pose(state: PetState, t: number, time: number, gaze: number): Pose {
  const context = createContext(t, time, gaze)
  expressions[state](context)
  return context.p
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

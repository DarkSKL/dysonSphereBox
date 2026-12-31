import type { PetState } from './catalog'
import { expressions } from './expressions'
import { createContext, eye, type Eye, type Pose } from './expressions/context'
import { doze } from './expressions/sleep'
import { mix } from './orb-surface'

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
  const context = createContext(progress * 2.5, time, 0)
  doze(context, progress, true)
  return context.p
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

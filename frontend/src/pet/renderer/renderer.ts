import { drawExpressionMarks } from './orb-marks'
import { effects, particles } from './orb-effects'
import { eyes, type EyeTransition } from './orb-eyes'
import { isSignalState } from './orb-signals'
import { blend, blink, fallingAsleep, pose, type Pose } from './orb-motion'
import { drawShape, type PetShape } from './orb-shapes'
import { ease, mix, Surface, TAU } from './orb-surface'
import type { PetTheme } from './palette'
import type { Frame } from './timeline'

// =============== 画布外观 ===============
// 说明：材质、图案和采样倍率只用于绘制，切换外观不会重置时间线。
export interface Appearance {
  theme: PetTheme
  shape: PetShape
  outline: boolean
  excitation: number
  backingScale: number
}

/** 宿主管理画布尺寸和时间，主题只影响材质，切换时沿用当前姿态。 */
export function createRenderer(
  canvas: HTMLCanvasElement, instrument: boolean, onFrame?: (power: number, lift: number) => void,
): (frame: Frame, appearance: Appearance) => void {
  const surface = new Surface(canvas, instrument)
  let previous: Pose | undefined
  let transition: Pose | undefined
  let oldEyes: EyeTransition | undefined
  let lastState = ''
  let lastTime = -1
  let lastAge = 0
  let lastReduced = false
  let started = 0
  let yaw = 0, pitch = 0

  return (frame, appearance) => {
    if (!canvas.width || !canvas.height) return
    const { theme, shape, outline, excitation, backingScale } = appearance
    const { reduced, time, age, state, gazeX: x, gazeY: y } = frame
    const dt = time - lastTime
    const reset = reduced || lastReduced || !previous || dt < 0
    const face = frame.sleepProgress === undefined
      ? pose(state, age, time, x)
      : fallingAsleep(frame.sleepProgress, time)

    // 球体略晚于眼睛转向，切换主题或分辨率时以相同时间重绘，避免姿态跳变。
    const turn = reset ? 1 : 1 - Math.exp(-dt * 5.6)
    yaw = mix(yaw, .45 * face.x + x * face.follow * .332, turn)
    pitch = mix(pitch, .38 * face.y + y * face.follow * .237, turn)
    face.x = face.x * .55 + x * face.follow * .239
    face.y = face.y * .62 + y * face.follow * .173
    if (!reduced && state !== 'sleeping' && state !== 'powering-down') blink(face, frame.blink)

    // 动作重播只重置片段时间，切换时从当前姿态衔接，保留未完成的眨眼。
    if (reset || state !== lastState || age < lastAge) {
      transition = reset ? undefined : previous
      oldEyes = transition ? { state: lastState, age: lastAge, tone: transition.tone } : undefined
      started = time
    }
    // 从笑眼或任务图案开始犯困时，直接过渡到下垂的眼睑，避免先突然睁圆双眼。
    let duration = .182
    if (frame.sleepProgress !== undefined) duration = .48
    else if (state === 'sleeping') duration = .34
    else if (state === 'surprised') duration = .095
    const k = transition ? ease(0, duration, time - started) : 1
    if (transition && k < 1) blend(transition, face, k)
    else {
      transition = undefined
      oldEyes = undefined
    }
    previous = face
    lastState = state
    lastTime = time
    lastAge = age
    lastReduced = reduced
    const spin = reduced ? 0 : frame.spin * TAU
    const lift = Math.min(.222, face.lift + (reduced ? 0 : .176 * frame.bounce))

    surface.begin(theme, lift, yaw + face.yaw + spin, pitch + face.nod,
      face.roll + .059 * yaw, face.light, backingScale)
    try {
      // 任务信号只绘制在眼睛里，避免装饰图形分散注意力。
      if (!isSignalState(state)) {
        if (shape !== 'auto' && shape !== 'none') drawShape(surface, face, shape, age, outline, reduced)
        drawExpressionMarks(surface, face, state, age)
        if (!reduced) {
          effects(surface, face, state, age)
          if (frame.burst >= 0) particles(surface, frame.burst)
        }
      }
      // 仪表灯珠按面层覆盖绘制，镜片反光始终叠在点阵前面。
      if (instrument) surface.ctx.globalCompositeOperation = 'source-over'
      eyes(surface, face, state, age, oldEyes, k, excitation)
      surface.reflect(face.light)
    } finally {
      surface.end()
    }
    onFrame?.(face.power, lift)
  }
}

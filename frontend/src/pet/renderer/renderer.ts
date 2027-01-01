import { particles } from './orb-effects'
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
  dragX?: number
  dragY?: number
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
  let dragX = 0, dragY = 0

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

    // 只旋转球面坐标，外轮廓与光源保持稳定。速度归零时平滑回正。
    const response = reset ? 1 : 1 - Math.exp(-dt * 19)
    dragX = mix(dragX, reduced ? 0 : appearance.dragX ?? 0, response)
    dragY = mix(dragY, reduced ? 0 : appearance.dragY ?? 0, response)
    const roll = face.roll + .059 * yaw + dragX * .26
    surface.begin(theme, lift, yaw + face.yaw + spin + dragX * .11, pitch + face.nod + dragY * .12, roll, face.light, backingScale)
    try {
      // 睡眠仅保留呼吸与闭眼。问候和爆发沿用时间线传入的粒子相位。
      const asleep = frame.sleepProgress !== undefined || state === 'sleeping' || state === 'snore'
        || state === 'dreaming' || state === 'snooze' || state === 'powering-down'
      if (!asleep && !isSignalState(state)) {
        if (shape !== 'auto' && shape !== 'none') {
          // 按屏幕上半球裁切，低头、侧倾时图形也停留在眼睛上方。
          const c = surface.ctx
          c.save()
          surface.unroll()
          c.beginPath()
          c.rect(-1, -1, 2, .69)
          c.clip()
          c.rotate(roll)
          drawShape(surface, face, shape, age, outline, reduced)
          c.restore()
        }
        if (!reduced) particles(surface, state === 'celebrate' ? age - .17 : frame.burst, face.power)
      }
      surface.ctx.globalCompositeOperation = 'source-over'
      eyes(surface, face, state, age, oldEyes, k, excitation)
      surface.reflect(face.light)
    } finally {
      surface.end()
    }
    onFrame?.(face.power, lift)
  }
}

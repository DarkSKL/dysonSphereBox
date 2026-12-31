import type {PetAction, PetState} from '../renderer/catalog'
import {Timeline, type Frame} from '../renderer/timeline'
import {actionInfo, expressions, type Clip, type Story} from './program'

export type Selection =
  | {kind: 'story'; story: Story}
  | {kind: 'single'; state: PetState}
  | {kind: 'playlist'; states: readonly [PetState, ...PetState[]]}
  | {kind: 'action'; action: PetAction}
  | {kind: 'companion'}

// =============== 定点采样 ===============
// 说明：图鉴使用预先挑选的姿态。单播和连播共用相同的眼睑节拍，往返拖动不会随机眨眼。
export function sampleFrame(state: PetState, age = expressions[state].sample): Frame {
  let blink = 0
  if (state === 'idle' || state === 'listening') {
    const time = age - (state === 'idle' ? 1.61 : 2.09)
    const k = time < .064 ? time / .064 : 1 - (time - .064) / .13
    if (k > 0) blink = k * k * (3 - 2 * k)
  }
  return {state, age, time: age, gazeX: 0, gazeY: 0, blink, spin: 0, bounce: 0, burst: -1, reduced: false}
}

function clipsFor(selection: Selection): readonly Clip[] {
  switch (selection.kind) {
    case 'story': return selection.story.clips
    case 'single': return [[selection.state, expressions[selection.state].duration]]
    case 'playlist': return selection.states.map(id => [id, expressions[id].duration])
    case 'action': return [['idle', actionInfo[selection.action].duration]]
    case 'companion': return []
  }
}

// =============== 预览时钟 ===============
// 说明：只有宿主调用 advance 才推进时间。自动陪伴用真实时间线，其他模式可从任意时间重建。
export class PreviewPlayer {
  readonly duration: number
  private readonly clips: {state: PetState; start: number; end: number}[]
  private timeline?: Timeline
  private elapsed = 0
  private x = 0
  private y = 0
  private targetX = 0
  private targetY = 0
  cursor = 0
  index = 0

  constructor(readonly selection: Selection, staticPreview: boolean) {
    let end = 0
    this.clips = clipsFor(selection).map(([state, duration]) => {
      const start = end
      end = Math.round((start + duration) * 100) / 100
      return {state, start, end}
    })
    this.duration = end
    this.seek(staticPreview ? this.sample : 0)
  }

  get sample(): number {
    if (this.selection.kind === 'action') return actionInfo[this.selection.action].sample
    if (this.selection.kind === 'companion') return 0
    const clip = this.clips[this.index]
    return Math.min(clip.end - .01, clip.start + expressions[clip.state].sample)
  }

  // 倒放定位与重播先清除视线和旧动作，末端停在最后一帧，直到显式继续播放。
  seek(seconds: number): void {
    this.cursor = this.elapsed = Math.max(0, Math.min(this.duration, seconds))
    this.index = 0
    this.x = this.y = this.targetX = this.targetY = 0
    if (this.selection.kind === 'companion') this.timeline = new Timeline(false)
    if (this.selection.kind === 'action') this.startAction(this.selection.action)
    this.locate()
  }

  // 只在片段入场时补采前后两帧。两帧共用切换时刻，渲染器用目标帧的时间差还原过渡。
  entryFrames(): [Frame, Frame] | undefined {
    if (this.index === 0) return
    const clip = this.clips[this.index]
    if (this.cursor >= clip.start + .48) return
    const previous = this.clips[this.index - 1]
    const tail = sampleFrame(previous.state, previous.end - previous.start)
    const head = sampleFrame(clip.state, 0)
    tail.time = head.time = clip.start
    return [tail, head]
  }

  private startAction(action: PetAction): void {
    this.timeline = new Timeline(false)
    this.timeline.select('idle')
    this.timeline.trigger(action)
    this.timeline.tick(this.cursor)
  }

  private locate(): void {
    while (this.index + 1 < this.clips.length && this.cursor >= this.clips[this.index].end) this.index++
  }

  advance(delta: number, speed: number): void {
    const step = delta * speed
    this.elapsed += step
    this.cursor += step
    if (this.duration && this.cursor >= this.duration) {
      this.cursor %= this.duration
      this.index = 0
      if (this.selection.kind === 'action') this.startAction(this.selection.action)
    } else {
      this.timeline?.tick(step)
    }
    this.locate()
    const blend = 1 - Math.exp(-14 * delta)
    this.x += (this.targetX - this.x) * blend
    this.y += (this.targetY - this.y) * blend
  }

  setGaze(x: number, y: number): void {
    this.targetX = x
    this.targetY = y
    if (this.selection.kind === 'companion') this.timeline?.setGaze(x, y)
  }

  clearGaze(): void {
    this.targetX = this.targetY = 0
    this.timeline?.clearGaze()
  }

  frame(): Frame {
    const clip = this.clips[this.index]
    const frame = this.timeline?.frame(false) ?? sampleFrame(clip.state, this.cursor - clip.start)
    if (this.selection.kind === 'companion') return frame
    if (this.selection.kind === 'action' && this.selection.action !== 'blink') frame.blink = 0
    frame.time = this.elapsed
    frame.gazeX = this.x
    frame.gazeY = this.y
    return frame
  }
}

import { mountToolContent } from '../tools/content'
import { tools, type ToolId } from '../catalog'
import { createGrips, presets, type SizePreference, type SizePreset } from './tool-resize'
import type { Point } from './host'
import type { ShellSpace } from './work-areas'
import { corners, hitOutline } from './tool-outline'
import { clipCard } from './regions'
import './tool-shell.css'

// =============== 卡片外壳 ===============
// 用完整的圆角矩形承托小球，顶边只让出半圆球窝。其余三个方向只镜像外壳。
function contour(w: number, h: number, inset: number, r: number) {
  const { corner, near } = corners(w, h, inset, r)
  const arc = `A${r} ${r} 0 0 0 ${inset + r} 0`
  return {
    path: `M0 ${near} Q0 0 ${near} 0 H${inset - r} ${arc}
      H${w - corner} Q${w} 0 ${w} ${corner}
      V${h - corner} Q${w} ${h} ${w - corner} ${h}
      H${corner} Q0 ${h} 0 ${h - corner}Z`,
    collar: `M${inset - r} 0 ${arc}`,
  }
}

interface ShellActions {
  close(): void
  start(): boolean
  resize(center?: Partial<Point>): void
  finish(cancelled: boolean): void
  recall(id: ToolId): SizePreference
  remember(id: ToolId, size: SizePreference): void
}

export function createToolShell(root: HTMLElement, actions: ShellActions) {
  const layer = root.querySelector<SVGGElement>('.shell-plate')!
  const face = root.querySelector<SVGPathElement>('.shell-face')!
  const rim = root.querySelector<SVGPathElement>('.shell-collar')!
  const title = root.querySelector<HTMLElement>('.shell-title')!
  const content = mountToolContent(root.querySelector<HTMLElement>('.shell-content')!)
  const icon = root.querySelector<SVGSVGElement>('.shell-icon')!
  const dismiss = root.querySelector<HTMLButtonElement>('.shell-close')!
  let current: number | null | undefined
  let last = ''
  let size: SizePreference = {}
  let original: SizePreference = {}
  let locked: { right: boolean; down: boolean } | undefined
  let direction = { right: true, down: true }
  let changed = false
  let outline: Point[] = []
  let scale = 1
  let previousLock: typeof locked
  dismiss.addEventListener('click', actions.close)

  const grips = createGrips(layer,
    () => {
      if (current == null || !actions.start()) return false
      original = size
      previousLock = locked
      changed = false
      locked = direction
      root.dataset.resizing = ''
      return true
    },
    result => {
      size = { ...original, ...result.size }
      changed = result.size.width !== undefined || result.size.height !== undefined
      actions.resize(result.center)
    },
    cancelled => {
      if (cancelled || !changed) {
        size = original
        locked = previousLock
      } else if (current != null) actions.remember(tools[current][2], size)
      actions.finish(cancelled)
      delete root.dataset.resizing
    },
    () => applyPreset('standard'),
  )

  // 双击边线与菜单共用复位逻辑，只修改当前工具，不记忆临时受限的屏幕尺寸。
  function applyPreset(preset: SizePreset): void {
    if (current == null || grips.active) return
    size = presets[preset]
    locked = undefined
    actions.remember(tools[current][2], size)
    actions.resize()
  }

  // =============== 正文生命周期 ===============
  // 一次挂载复用同一张卡片。首次恢复、切换和收起才通知正文，普通宿主回读不中断拖动。
  function show(index: number | null): void {
    if (current === index) return
    grips.cancel()
    content.show(index)
    if (index !== null) {
      const [label, drawing, id] = tools[index]
      size = actions.recall(id)
      root.dataset.toolId = id
      icon.innerHTML = drawing
      title.textContent = label
    }
    current = index
    root.inert = index === null
    if (index === null) {
      locked = undefined
      delete root.dataset.toolId
      root.classList.remove('is-visible')
      last = ''
    }
  }

  // =============== 卡片布局 ===============
  // 拖球时根据指针临时换向。取消拖动后沿用缩放前锁定的方向。
  function place(center: Point, preferred: Point, space: ShellSpace, moving: boolean): void {
    if (current == null) return
    // 球心、屏幕边界和命中消息使用视口坐标；卡片内部布局和保存的宽高始终采用大档坐标。
    const { left, top, width, height, edge } = space
    scale = space.scale
    const orbit = space.orbit / scale
    const ball = space.ball / scale
    const pinned = moving ? undefined : locked
    const right = pinned?.right ?? preferred.x - left <= width / 2
    const down = pinned?.down ?? preferred.y - top <= height / 2
    direction = { right, down }
    const availableX = ((right ? left + width - center.x : center.x - left) - edge) / scale
    const availableY = ((down ? top + height - center.y : center.y - top) - edge) / scale
    const inset = orbit / 2
    const socket = ball / 2 + Math.min(5, (inset - ball / 2) * .6)
    // 首次放置和拖动边线共用最小尺寸，避免拖动开始时卡片跳变。
    const minWidth = Math.max(212, inset + socket + 96)
    const minHeight = Math.max(216, orbit + 70)
    const h = Math.max(1, Math.min(Math.max(size.height ?? 560, minHeight), availableY))
    // 以球窝为缩放原点，完整圆角和 120° 分割线保持相对位置。
    const desired = Math.max(size.width ?? 365, minWidth)
    const w = Math.max(1, Math.min(availableX + inset, desired))
    const x = right ? inset : w - inset
    const y = down ? 0 : h
    grips.place({
      w, h, minWidth, minHeight, right, down, orbit, socket, inset, scale,
      x: center.x / scale, y: center.y / scale, left: left / scale, top: top / scale,
      width: width / scale, height: height / scale, edge: edge / scale,
    })
    const key = [w, h, x, y, socket, orbit, right, down, scale].join(',')
    if (last === key) return
    last = key

    const { path, collar } = contour(w, h, inset, socket)
    outline = hitOutline(w, h, inset, socket).map(point => ({
      x: (right ? point.x : w - point.x) * scale,
      y: (down ? point.y : h - point.y) * scale,
    }))
    face.setAttribute('d', path)
    rim.setAttribute('d', collar)
    layer.setAttribute('transform', `translate(${right ? 0 : w} ${down ? 0 : h}) scale(${right ? 1 : -1} ${down ? 1 : -1})`)
    root.dataset.direction = (down ? 'down' : 'up') + (right ? '-right' : '-left')

    // 卡片较窄时，标题可以靠近小球；轮盘重新打开时让出这一块区域。
    const rail = orbit + 10
    const fullHeader = !down && h >= rail + 52
    const atSide = !fullHeader && w - inset - rail >= 142
    const compact = !fullHeader && !atSide
    const beside = inset + socket + 6
    // 极矮的工作区容不下球旁的整行标题，改用远离球窝的一行，放不下完整首句时只保留标题。
    const stacked = compact && w - beside < 133
    const short = stacked && h < socket + 128
    const barTop = stacked && down ? socket + (short ? 2 : 10) : 0
    let offset = 0
    if (atSide) offset = inset + rail
    else if (compact && down && !barTop) offset = beside
    const style = root.style
    style.left = -x + 'px'
    style.top = -y + 'px'
    style.width = w + 'px'
    style.height = h + 'px'
    style.setProperty('--pivot', x + 'px ' + y + 'px')
    style.setProperty('--reach', Math.ceil(Math.hypot(w, h)) + 'px')
    style.setProperty('--bar-left', (right ? offset : 0) + 'px')
    style.setProperty('--bar-right', (right ? 0 : offset) + 'px')
    style.setProperty('--bar-top', barTop + 'px')
    root.toggleAttribute('data-narrow', w - offset < 159)
    root.toggleAttribute('data-tight', w - offset < 133)
    root.toggleAttribute('data-short', short)
    root.toggleAttribute('data-title-only', short && h < socket + 88)
    root.toggleAttribute('data-covered', compact)
    // 低矮卡片只展示完整的首句；轮盘远离提示时无需一并隐去。
    root.toggleAttribute('data-brief', short || h - barTop < (w < 280 ? 237 : 184))
    root.toggleAttribute('data-tip-covered', down || h - orbit < 226)
    style.setProperty('--text-clearance', socket + 12 + 'px')
    style.setProperty('--text-side', right ? 'left' : 'right')

    // 只在打开和收起时过渡半径。切卡、预设和换向必须同步切换裁切圆心与命中轮廓。
    if (!moving && !grips.active) {
      root.dataset.preparing = ''
      root.getBoundingClientRect()
      delete root.dataset.preparing
    }
    root.classList.add('is-visible')
  }

  return {
    show, place, applyPreset,
    get preset(): SizePreset | undefined {
      return (Object.keys(presets) as SizePreset[]).find(key =>
        presets[key].width === size.width && presets[key].height === size.height)
    },
    destroy() {
      grips.cancel()
      content.destroy()
    },
    get resizing() { return grips.active },
    cancelResize: grips.cancel,
    unlock() { locked = undefined },
    resizeByKey(dx: number, dy: number) {
      if (current == null || grips.active) return
      locked = direction
      size = { ...size, ...grips.resizeByKey(dx, dy) }
      actions.remember(tools[current][2], size)
      actions.resize()
    },
    hitPolygon(): Point[] {
      const style = getComputedStyle(root)
      if (style.visibility === 'hidden' || style.opacity === '0' || !outline.length) return []
      const rect = root.getBoundingClientRect()
      return clipCard(outline.map(({ x, y }) => ({ x: x + rect.left, y: y + rect.top })), rect, style.clipPath, scale)
    },
  }
}

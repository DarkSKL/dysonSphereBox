import { corners } from './tool-outline'
import type { Point } from './host'
import type { ShellSpace } from './work-areas'

// =============== 工具尺寸与边界 ===============
// 宽高、边界和预设统一采用大档坐标。标准档清除手动值，恢复卡片自然尺寸。
export type SizePreset = 'compact' | 'standard' | 'expanded'
export const presets: Record<SizePreset, SizePreference> = {
  compact: { width: 296, height: 248 },
  standard: {},
  expanded: { width: 640, height: 720 },
}

// 卡片以小球为定位点。拖动近边时同时移动球心，拖动远边时保持球心不动。
interface ShellBounds extends Point, Omit<ShellSpace, 'ball'> {
  w: number
  h: number
  minWidth: number
  minHeight: number
  right: boolean
  down: boolean
  socket: number
  inset: number
}

export type SizePreference = { width?: number; height?: number }
type Axis = 'x' | 'y'
type Corner = 'near' | 'far' | null
type Grip = { x: Corner; y: Corner }
type SizeResult = { size: SizePreference; center?: Partial<Point> }

function boundsForAxis(box: ShellBounds, axis: Axis) {
  const horizontal = axis === 'x'
  const extent = horizontal ? box.width : box.height
  const forward = horizontal ? box.right : box.down
  // 把镜像方向转换为同一坐标系，减少四个角分别计算边界造成的偏差。
  const local = box[axis] - (horizontal ? box.left : box.top)
  const origin = forward ? local : extent - local
  const available = extent - origin - box.edge + (horizontal ? box.inset : 0)
  const min = horizontal ? box.minWidth : box.minHeight
  return {
    origin, extent, forward, min: Math.min(min, available),
    max: available, length: horizontal ? box.w : box.h,
  }
}

function resize(box: ShellBounds, grip: Grip, dx: number, dy: number): SizeResult {
  const size: SizePreference = {}
  const center: SizeResult['center'] = {}
  for (const axis of ['x', 'y'] as const) {
    const side = grip[axis]
    if (!side) continue
    const {origin, extent, forward, min, max, length} = boundsForAxis(box, axis)
    const delta = (forward ? 1 : -1) * (axis === 'x' ? dx : dy)
    let value: number
    if (side === 'far') {
      value = Math.max(min, Math.min(max, length + delta))
    } else {
      // 对边不动，球心在屏幕内保留重开完整轮盘的余量。
      const pad = box.orbit + box.edge
      const shift = Math.max(pad - origin, Math.min(extent - pad - origin, length - min, delta))
      if (Math.abs(shift) > .001) center[axis] = (box[axis] + (forward ? shift : -shift)) * box.scale
      value = length - shift
    }
    if (Math.abs(value - length) > .001) size[axis === 'x' ? 'width' : 'height'] = Number(value.toFixed(4))
  }
  return { size, center: center.x === undefined && center.y === undefined ? undefined : center }
}

// =============== 边线与圆角拖动 ===============
// 四个圆角均可双轴缩放，球窝本身留给宠物与轮盘。
const grips: Grip[] = [
  {x: 'near', y: null}, {x: 'far', y: null}, {x: null, y: 'near'}, {x: null, y: 'far'},
  {x: 'near', y: 'far'}, {x: 'far', y: 'near'}, {x: 'far', y: 'far'}, {x: 'near', y: 'near'},
]

export function createGrips(
  plate: SVGGElement,
  start: () => boolean,
  update: (result: SizeResult) => void,
  finish: (cancelled: boolean) => void,
  reset: () => void,
) {
  let box: ShellBounds
  let outlineKey = ''
  let drag: { node: SVGPathElement; id: number; clientX: number; clientY: number; box: ShellBounds; moved: boolean } | undefined
  let suppressReset = false
  const guide = document.createElementNS(plate.namespaceURI!, 'path')
  guide.setAttribute('class','shell-size-mark')
  plate.append(guide)

  function end(cancelled: boolean) {
    if (!drag) return
    const { node, id, moved } = drag
    suppressReset = cancelled || moved
    drag = undefined
    if (node.hasPointerCapture(id)) node.releasePointerCapture(id)
    node.classList.remove('is-grabbed')
    window.removeEventListener('blur', cancel)
    finish(cancelled)
  }

  function cancel() { end(true) }

  const handles = grips.map(grip => {
    const node = document.createElementNS('http://www.w3.org/2000/svg', 'path')
    node.setAttribute('class', 'shell-grip')
    plate.append(node)
    node.addEventListener('pointerdown', event => {
      if (drag || !event.isPrimary || event.button !== 0 || !start()) return
      event.preventDefault()
      const {clientX, clientY, pointerId: id} = event
      drag = { node, id, clientX, clientY, box, moved: false }
      node.setPointerCapture(id)
      node.classList.add('is-grabbed')
      window.addEventListener('blur', cancel)
    })
    node.addEventListener('pointermove', event => {
      if (!drag || drag.id !== event.pointerId || node !== drag.node) return
      const dx = grip.x ? event.clientX - drag.clientX : 0
      const dy = grip.y ? event.clientY - drag.clientY : 0
      // 轻点和沿边移动不能把临时夹取的尺寸写回偏好。
      if (!drag.moved && Math.hypot(dx, dy) < (event.pointerType === 'touch' ? 7 : 3)) return
      drag.moved = true
      // 指针阈值保持屏幕像素；整次拖动用按下时的比例换算，避免逐帧累计误差。
      update(resize(drag.box, grip, dx / drag.box.scale, dy / drag.box.scale))
    })
    node.addEventListener('pointerup', event => {
      if (drag?.id === event.pointerId) end(false)
    })
    node.addEventListener('pointercancel', event => {
      if (drag?.id === event.pointerId) cancel()
    })
    node.addEventListener('lostpointercapture', event => {
      if (drag?.id === event.pointerId) cancel()
    })
    node.addEventListener('dblclick', event => {
      if (!suppressReset && event.button === 0) reset()
    })
    return node
  })

  function place(next: ShellBounds) {
    box = next
    const { w, h, inset, socket, right, down } = box
    const key = [w, h, inset, socket, right, down].join(',')
    if (key === outlineKey) return
    outlineKey = key
    const { corner: d, near } = corners(w, h, inset, socket)
    const start = inset - socket > near ? `M${near} 0 H${inset - socket}` : ''
    const segments = [
      `M0 ${near}V${h-d}`, `M${w} ${d}V${h-d}`,
      `${start} M${inset+socket+4} 0H${w-d}`, `M${d} ${h}H${w-d}`,
      `M0 ${h-d}Q0 ${h} ${d} ${h}`,
      `M${w-d} 0Q${w} 0 ${w} ${d}`,
      `M${w-d} ${h}Q${w} ${h} ${w} ${h-d}`,
      `M0 ${near}Q0 0 ${near} 0`,
    ]
    guide.setAttribute('d', `M${w-17} ${h-7}l10 -10 M${w-12} ${h-7}l5 -5`)
    handles.forEach((node, i) => {
      const { x, y } = grips[i]
      const key = (y ? (y === 'near') === down ? 'n' : 's' : '') +
        (x ? (x === 'near') === right ? 'w' : 'e' : '')
      node.setAttribute('d', segments[i])
      node.dataset.edge = key
      node.style.cursor = key + '-resize'
    })
  }

  return {
    place, cancel,
    get active() { return !!drag },
    // 键盘沿卡片远边调整，复用触摸与鼠标的尺寸边界。
    resizeByKey(dx: number, dy: number): SizePreference {
      return resize(box, { x: dx ? 'far' : null, y: dy ? 'far' : null }, dx, dy).size
    },
  }
}

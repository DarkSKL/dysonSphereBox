import { watch } from 'vue'
import { memo, receiveSurface } from './surface'
import { AGENT_FEEDBACK_STATES, isPetState, type PetState } from '../renderer/catalog'
import { createPet } from '../renderer'
import { petSizes } from '../size'
import { captureOrb } from './capture'
import { connect, send, sendAction, type HostState, type Point, type WorkArea } from './host'
import { createManagement } from './management'
import { bindOrbPointer } from './orb-pointer'
import { circleFor, createRegionReporter, menuOutline } from './regions'
import { createRing } from './ring'
import { defaultPosition, readSnapshot, writeSnapshot, type Snapshot } from './snapshot'
import { createToolShell } from './tool-shell'
import { clamp, connectedArea, nearestArea, normalizedAreas, placePet } from './work-areas'
import './overlay.css'

// =============== 悬浮视图状态 ===============
// Go 控制显隐、大小和穿透；页面管理临时菜单及工具卡片，无需访问本地存储。
const field = document.querySelector<HTMLElement>('#playfield')!
const anchor = document.querySelector<HTMLElement>('#pet-anchor')!
const ringHost = document.querySelector<HTMLElement>('#pet-ring')!
const petButton = document.querySelector<HTMLButtonElement>('#pet-button')!
const canvas = document.querySelector<HTMLCanvasElement>('#pet-canvas')!
const shellRoot = document.querySelector<HTMLElement>('#tool-shell')!
const management = document.querySelector<HTMLElement>('#pet-management')!

const sphereCanvasRatio = .8
const defaultSize = petSizes[1]
let dimensions: typeof petSizes[number] = defaultSize
let state: { visible: boolean; interactive: boolean; animated: boolean } | undefined
let layout: Snapshot = { position: defaultPosition, tool: null, sizes: {} }
let workAreas = normalizedAreas()
let laidOutScreen = ''
let open = false
let expression: PetState | null = null
let taskLocked = false
const taskFeedback = new Set<PetState>(AGENT_FEEDBACK_STATES)
let resizingCenter: Partial<Point> | undefined
let lastSnapshot = ''
let snapshotTimer: number | undefined

anchor.hidden = true
const pet = createPet(canvas, {
  instrument: true, theme: 'dark', motionEnabled: false, initialState: null,
  // 渲染器按球半径做上下悬停。抵消画布内的位移，避免圆形窗口裁到球面或球窝偏心。
  onFrame(_power, lift) {
    canvas.style.translate = '0 ' + (lift * sphereCanvasRatio * 50) + '%'
  },
})
pet.setPaused(true)
// 环盘与球心共用同一帧的缓动进度，避免贴边时 CSS 位移提前结束。
let ringPath: { from: Point; to: Point } | undefined
function moveAlongRing(progress: number): void {
  if (!ringPath) return
  const { from, to } = ringPath
  anchor.style.setProperty('--pet-x', (from.x + (to.x - from.x) * progress) + 'px')
  anchor.style.setProperty('--pet-y', (from.y + (to.y - from.y) * progress) + 'px')
}

const ring = createRing(ringHost, trackSector, chooseSector, progress => {
  moveAlongRing(progress)
  regions.sample()
  if (!progress && !open) {
    ringPath = undefined
    delete anchor.dataset.ringMotion
  }
})
const shell = createToolShell(shellRoot, {
  close: closeTool,
  start() {
    if (!state?.interactive || pointer.active) return false
    menu.close()
    anchor.dataset.dragging = ''
    showRing(false)
    return true
  },
  resize(center) {
    resizingCenter = center
    renderLayout()
  },
  finish(cancelled) {
    if (!cancelled && resizingCenter) setPreferred(resizingCenter)
    resizingCenter = undefined
    if (!cancelled) saveSnapshot()
    renderLayout()
    delete anchor.dataset.dragging
  },
  recall(id) {
    return layout.sizes[id] ?? {}
  },
  remember(id, size) {
    // 外壳已在拖动入口换回大档坐标，不在档位切换或临时限幅时重算、取整。
    layout.sizes[id] = size
    scheduleSnapshot()
  },
})

const regions = createRegionReporter(field, [anchor, shellRoot], () => {
  const circles = [circleFor(petButton)]
  if (ring.radiusRatio) {
    const disc = circleFor(ringHost)
    circles.push({ ...disc, r: disc.r * ring.radiusRatio + .5 })
  }
  const polygons: Point[][] = []
  const card = shell.hitPolygon()
  if (card.length >= 3) polygons.push(card)
  if (!management.hidden) {
    polygons.push(menuOutline(management.getBoundingClientRect(), dimensions.scale))
  }
  return { circles, polygons }
})

function focusPet(): void {
  if (state?.interactive) petButton.focus({ preventScroll: true })
}

// =============== 尺寸与记忆 ===============
// 球心按视口百分比投影；环盘展开时临时向屏内收，收拢后回到玩家的位置。
function areaAt(point: Point): WorkArea {
  return nearestArea(point, workAreas, field.clientWidth, field.clientHeight)
}

// 调整近边只移动受影响的轴，另一轴仍记住展开前的贴边位置。
function setPreferred(point: Partial<Point>): void {
  if (!field.clientWidth || !field.clientHeight) return
  layout.position = {
    x: point.x === undefined ? layout.position.x : clamp(point.x / field.clientWidth, 0, 1),
    y: point.y === undefined ? layout.position.y : clamp(point.y / field.clientHeight, 0, 1),
  }
}

function renderLayout(preview: Point | undefined = pointer.preview): Point | undefined {
  if (!state?.visible) return
  const width = field.clientWidth
  const height = field.clientHeight
  // 拖动预览和已确认位置分开，延迟保存、Esc 与焦点丢失都不写入半途位置。
  const target = preview ?? { x: layout.position.x * width, y: layout.position.y * height }
  const hasTool = state.interactive && layout.tool !== null
  // 拖动接管球心后，即使轮盘仍在收起，也不能重新套用贴边位移。
  const movingRing = !hasTool && !preview && (open || (!!ringPath && ring.progress > 0))
  const expanded = movingRing || hasTool
  const freeArea = connectedArea(target, workAreas, width, height, dimensions.ball / 2 + 14)
  const area = expanded ? areaAt(target) : freeArea
  const placement = placePet(target, area, dimensions, expanded, resizingCenter)
  if (!placement) return
  const { center, floating, space } = placement

  const screenKey = [area.left, area.top, area.right, area.bottom].join(',')
  const crossing = laidOutScreen !== screenKey && !('layout' in field.dataset)
  if (crossing) field.dataset.layout = ''
  laidOutScreen = screenKey
  if (movingRing) {
    const from = placePet(target, freeArea, dimensions, false)?.floating ?? floating
    ringPath = { from, to: center }
    anchor.dataset.ringMotion = ''
    moveAlongRing(ring.progress)
  } else {
    ringPath = undefined
    delete anchor.dataset.ringMotion
    anchor.style.setProperty('--pet-x', center.x + 'px')
    anchor.style.setProperty('--pet-y', center.y + 'px')
  }
  anchor.style.setProperty('--ring-size', space.orbit * 2 + 'px')
  anchor.style.setProperty('--ball-size', space.ball + 'px')
  anchor.style.setProperty('--canvas-size', space.ball / sphereCanvasRatio + 'px')
  ring.setSize(space.orbit * 2, space.ball, space.scale)
  shell.place(center, floating, space, !!preview)
  if (crossing) {
    anchor.getBoundingClientRect()
    delete field.dataset.layout
  }
  if (preview) regions.sample()
  else regions.queue()
  return floating
}

/** 连续调整卡片或用方向键移动时合并保存，明确提交和关闭窗口时立即写回。 */
function scheduleSnapshot(): void {
  window.clearTimeout(snapshotTimer)
  snapshotTimer = window.setTimeout(saveSnapshot, 180)
}

function saveSnapshot(): void {
  window.clearTimeout(snapshotTimer)
  snapshotTimer = undefined
  const value = writeSnapshot(layout.position, layout.tool, layout.sizes, memo.value)
  if (lastSnapshot === value) return
  lastSnapshot = value
  sendAction('snapshot', value)
}

// =============== 环盘与卡片 ===============
function showRing(next: boolean, keyboard = false): void {
  if (open === next || (next && (!state?.interactive || taskLocked))) return
  const returnFocus = !next && ringHost.contains(document.activeElement)
  open = next
  anchor.dataset.state = open ? 'open' : 'floating'
  pet.clearGaze()
  if (open) {
    pet.setState('idle')
  } else {
    pet.setExcitation(false)
    pet.setState(expression)
  }
  if (returnFocus) focusPet()
  petButton.setAttribute('aria-expanded', String(open))
  petButton.setAttribute('aria-label', open ? '收起环形菜单' : '展开环形菜单')
  renderLayout()
  ring.setOpen(open, layout.tool)
  syncMenuFocus()
  if (open && keyboard) ring.focus()
}

function trackSector(index: number | null): void {
  if (!open || !state?.interactive) return
  pet.setExcitation(index !== null)
  const angle = (index ?? 0) * Math.PI / 3
  if (index === null) pet.setGaze(0, 0)
  else pet.setGaze(.64 * Math.sin(angle), -.66 * Math.cos(angle))
}

function chooseSector(index: number): void {
  if (!open || !state?.interactive || pointer.active || shell.resizing) return
  const keyboard = ringHost.contains(document.activeElement)
  layout.tool = index
  shell.show(index)
  showRing(false)
  pet.trigger('blink')
  saveSnapshot()
  if (keyboard) shellRoot.focus({ preventScroll: true })
}

function closeTool(): void {
  if (layout.tool === null || !state?.interactive || pointer.active || shell.resizing) return
  layout.tool = null
  focusPet()
  shell.show(null)
  showRing(false)
  pet.setState(expression)
  renderLayout()
  saveSnapshot()
}

// =============== 宠物管理菜单 ===============
// 球和已打开的卡片共用菜单，切换预设时立即保存该工具的宽高。
const menu = createManagement(management, {
  focusPet,
  onLayout() { regions.queue(); syncMenuFocus() },
  applyPreset(preset) {
    shell.applyPreset(preset)
    saveSnapshot()
  },
})

function showManagement(point?: Point): void {
  if (taskLocked || !state?.interactive || shell.resizing || pointer.blocksMenu) return
  showRing(false)
  const orb = circleFor(petButton)
  menu.show(point ?? { x: orb.x + orb.r, y: orb.y }, areaAt(orb), layout.tool !== null, shell.preset)
}

// =============== 菜单外部焦点 ===============
// 原生窗口不主动激活，桌面点击由宿主通知；工具卡片保持独立。
function syncMenuFocus(): void {
  send({ type: 'menu-focus', value: String(open || !management.hidden) })
}

function dismissMenus(): void {
  menu.close()
  showRing(false)
  pet.clearGaze()
}

window.addEventListener('dsbox-pet-outside', dismissMenus)

// =============== 球体手势与菜单 ===============
// 说明：只有松手确认后才持久化位置；拖动预览、焦点丢失和触摸长按由手势模块区分。
// 拖动临时接管表情，同一档位只播放一次。松手滑行结束后恢复最新宿主状态。
let dragFace: PetState | undefined
let faceUntil = 0
let restingFaceTimer: number | undefined
const reducedDrag = matchMedia('(prefers-reduced-motion: reduce)')

function showDragFace(face: PetState, duration: number): void {
  if (dragFace !== face) pet.setState(face)
  dragFace = face
  faceUntil = performance.now() + duration
}

function updateDragFace(speed: number, impact: boolean): void {
  if (!dragFace) return
  window.clearTimeout(restingFaceTimer)
  if (impact) {
    showDragFace('surprised', 260)
    return
  }
  // 快甩通常在一百多毫秒内结束，允许从玩耍立即升级为兴奋。
  const remaining = faceUntil - performance.now()
  if (remaining > 0 && !(dragFace === 'playful' && speed > 1.55)) {
    // 按住不动时物理帧会停止，短表情结束后仍需恢复好奇。
    if (!speed) restingFaceTimer = window.setTimeout(() => showDragFace('curious', 0), remaining)
    return
  }
  const fast = speed > (dragFace === 'excited' ? 1.05 : 1.55)
  const moving = speed > (dragFace === 'playful' ? .32 : .58)
  const next = fast ? 'excited' : moving ? 'playful' : 'curious'
  if (next !== dragFace) showDragFace(next, 160)
}

const pointer = bindOrbPointer(petButton, anchor, {
  enabled: () => !taskLocked && !!state?.interactive && !shell.resizing,
  toggle(keyboard) {
    menu.close()
    showRing(!open, keyboard)
  },
  hold: showManagement,
  beginDrag() {
    menu.close()
    showRing(false)
    pet.clearGaze()
    if (state?.animated && !reducedDrag.matches) showDragFace('curious', 0)
  },
  endDrag() {
    if (!dragFace) return
    window.clearTimeout(restingFaceTimer)
    dragFace = undefined
    pet.setState(expression)
  },
  animated: () => !!state?.animated,
  shake() {
    showDragFace('dizzy', 850)
    pet.trigger('spin')
  },
  pose(velocity, pressure, impact) {
    const motion = state?.animated && !reducedDrag.matches
    if (motion) updateDragFace(Math.hypot(velocity.x, velocity.y), impact)
    const x = motion ? clamp(velocity.x, -1, 1) : 0
    const y = motion ? clamp(velocity.y, -1, 1) : 0
    const squashX = motion ? clamp(Math.abs(pressure.x) / 180, 0, .05) : 0
    const squashY = motion ? clamp(Math.abs(pressure.y) / 180, 0, .05) : 0
    pet.setDragDirection(x, y)
    canvas.style.setProperty('--drag-scale-x', String(1 - squashX + squashY * .45))
    canvas.style.setProperty('--drag-scale-y', String(1 - squashY + squashX * .45))
    if (x || y) pet.setGaze(x, y)
    else pet.clearGaze()
    if (motion && impact) {
      pet.trigger('blink')
      canvas.animate([
        { filter: 'brightness(1.32) drop-shadow(0 0 6px #8aeaff)' },
        { filter: 'brightness(1) drop-shadow(0 3px 5px #02070ba8)' },
      ], { duration: 260, easing: 'ease-out' })
    }
  },
  place: renderLayout,
  commit(point) {
    shell.unlock()
    setPreferred(point)
    saveSnapshot()
  },
})

document.addEventListener('contextmenu', event => {
  event.preventDefault()
  if (event.target instanceof Node && (petButton.contains(event.target) || shellRoot.contains(event.target))) {
    showManagement({ x: event.clientX, y: event.clientY })
  }
})

anchor.addEventListener('keydown', event => {
  if (event.key !== 'ContextMenu' && !(event.shiftKey && event.key === 'F10')) return
  event.preventDefault()
  showManagement()
})

field.addEventListener('pointermove', event => {
  if (taskLocked || !state?.animated || !event.isPrimary || event.pointerType === 'touch' || pointer.active || shell.resizing || open) return
  const { left, top, width, height } = canvas.getBoundingClientRect()
  if (!width || !height) return
  const x = (event.clientX - left - width / 2) / width
  const y = (event.clientY - top - height / 2) / height
  if (Math.hypot(x, y) > 1.25) pet.clearGaze()
  else pet.setGaze(clamp(x * 1.8, -1, 1), clamp(y * 1.8, -1, 1))
})
field.addEventListener('pointerleave', () => { if (!open) pet.clearGaze() })

const keySteps: Record<string, Point> = {
  ArrowLeft: { x: -12, y: 0 }, ArrowRight: { x: 12, y: 0 },
  ArrowUp: { x: 0, y: -12 }, ArrowDown: { x: 0, y: 12 },
}

document.addEventListener('keydown', event => {
  if (!state?.interactive) return
  if (event.key === 'Escape' && !event.repeat) {
    if (!management.hidden) menu.close(true)
    else if (shell.resizing) shell.cancelResize()
    else if (pointer.active) pointer.cancel()
    else if (open) showRing(false)
    else if (layout.tool !== null) closeTool()
    else return
    event.preventDefault()
    return
  }
  if (event.target instanceof HTMLTextAreaElement || event.target instanceof HTMLInputElement) return
  const step = keySteps[event.key]
  if (!step || pointer.active || shell.resizing || open || !management.hidden || event.altKey || event.ctrlKey || event.metaKey) return
  if (event.shiftKey && shellRoot.contains(document.activeElement)) {
    event.preventDefault()
    shell.resizeByKey(step.x, step.y)
  } else if (!taskLocked && document.activeElement === petButton) {
    event.preventDefault()
    shell.unlock()
    const center = circleFor(petButton)
    setPreferred({ x: step.x ? center.x + step.x : undefined, y: step.y ? center.y + step.y : undefined })
    renderLayout()
    scheduleSnapshot()
  }
})

document.addEventListener('click', event => {
  // 球的点击由自身判定是否为长按或拖动，捕获阶段不能提前收掉刚打开的菜单。
  if (!(event.target instanceof Node) || petButton.contains(event.target)) return
  if (!management.contains(event.target)) menu.close()
  if (!anchor.contains(event.target) || shellRoot.contains(event.target)) showRing(false)
}, { capture: true })
document.addEventListener('focusin', event => {
  if (!(event.target instanceof Node)) return
  if (!management.contains(event.target)) menu.close()
  if (!anchor.contains(event.target)) showRing(false)
})

window.addEventListener('blur', () => {
  pointer.cancel()
  dismissMenus()
})

// =============== 接收宿主状态 ===============
// 首次消息只还原快照。随后应用宿主设定并停止不可交互节点的动画与命中采样。
// 实时表情通过专用批次到达，不能被随后到达的布局、显隐或大小选项覆盖。
function applyExpression(value: string): void {
  const incoming = isPetState(value) ? value : null
  if (incoming === expression) return
  expression = incoming
  taskLocked = expression !== null && taskFeedback.has(expression)
  if (taskLocked) { pointer.cancel(); menu.close(); showRing(false); pet.clearGaze() }
  petButton.inert = !state?.interactive || taskLocked
  if (!dragFace && !open) pet.setState(expression)
}

function receive(next: HostState): void {
  const previous = state
  // 未知或缺失的档位回到中档，菜单勾选和显示尺寸必须一致。
  const size = petSizes.find(item => item.value === next.size) ?? defaultSize
  const sizeChanged = size !== dimensions
  dimensions = size
  const areas = normalizedAreas(next.workAreas)
  const topologyChanged = JSON.stringify(areas) !== JSON.stringify(workAreas)
  workAreas = areas
  if (!previous) {
    const first = workAreas[0]
    layout = readSnapshot(next.snapshot, {
      x: first.left + (first.right - first.left) * defaultPosition.x,
      y: first.top + (first.bottom - first.top) * defaultPosition.y,
    })
    memo.value = layout.memo ?? ''
    if (layout.tool !== null) pet.setState('idle')
  }
  const canInteract = next.visible && !next.passthrough
  const animated = canInteract && next.motion
  state = { visible: next.visible, interactive: canInteract, animated }
  document.documentElement.style.setProperty('--pet-scale', String(size.scale))
  document.documentElement.toggleAttribute('data-still', !animated)
  ring.setMotionEnabled(animated)
  pet.setMotionEnabled(animated)
  pet.setPaused(!canInteract)
  menu.sync({ ...next, size: size.value }, size.scale)
  if (!animated && previous?.animated) pointer.cancel()
  if (!canInteract || sizeChanged || topologyChanged) {
    pointer.cancel()
    shell.cancelResize()
    menu.close()
    showRing(false)
  }
  if (!canInteract) {
    if (snapshotTimer !== undefined) saveSnapshot()
    if (document.activeElement instanceof HTMLElement || document.activeElement instanceof SVGElement) {
      if (anchor.contains(document.activeElement) || management.contains(document.activeElement)) document.activeElement.blur()
    }
    pet.clearGaze()
  }
  petButton.inert = !canInteract || taskLocked
  if (sizeChanged || topologyChanged) shell.unlock()

  // 显隐切换直接定位，避免暂停期间恢复上一次的展开或拖拽过渡。
  if (previous?.visible !== state.visible || previous?.interactive !== canInteract || sizeChanged || topologyChanged) field.dataset.layout = ''
  anchor.hidden = !state.visible
  // 只缩放画布，保持外窗命中区域和拖动坐标稳定。
  if (animated && !previous?.visible && !matchMedia('(prefers-reduced-motion: reduce)').matches) {
    canvas.animate([{opacity: 0, scale: '.35'}, {opacity: 1, scale: '1'}], {
      duration: 320, easing: 'cubic-bezier(.2,.8,.3,1.2)',
    }).addEventListener('finish', ring.prepaint, { once: true })
  }
  shell.show(canInteract ? layout.tool : null)
  renderLayout()
  regions.setEnabled(state.visible)
  // 工作区整体移动时归一化坐标可能不变，宿主清空轮廓后仍需要这一帧。
  if (previous?.visible && state.visible) regions.refresh()
  if ('layout' in field.dataset) {
    anchor.getBoundingClientRect()
    delete field.dataset.layout
  }
}

const viewport = new ResizeObserver(() => {
  if (!state?.visible) return
  field.dataset.layout = ''
  pointer.cancel()
  shell.cancelResize()
  shell.unlock()
  menu.close()
  renderLayout()
  anchor.getBoundingClientRect()
  delete field.dataset.layout
})
viewport.observe(field)

// 宿主只能在穿透状态取一帧球面，不暴露画布、卡片内容或整页截图。
const disconnect = connect(receive, (width, height) =>
  state?.visible && !state.interactive ? captureOrb(canvas, petButton, width, height) : null,
  batch => { if (state?.interactive) receiveSurface(batch, applyExpression) })

// 便签属于本地布局偏好。问答、遥测和黑板绝不进入布局快照。
const unwatchMemo = watch(memo, scheduleSnapshot)

window.addEventListener('pagehide', event => {
  if (event.persisted) return
  pointer.cancel()
  shell.cancelResize()
  if (snapshotTimer !== undefined) saveSnapshot()
  disconnect()
  unwatchMemo()
  viewport.disconnect()
  window.clearTimeout(snapshotTimer)
  regions.destroy()
  shell.destroy()
  ring.destroy()
  pet.destroy()
})

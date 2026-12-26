import { isPetSize, petSizes } from '../size'
import { sendAction, type HostState, type Point, type WorkArea } from './host'
import { clamp } from './work-areas'
import type { SizePreset } from './tool-resize'

// =============== 管理菜单与快捷键 ===============
// 宿主确认快捷键和开关的真实状态。卡片预设由外壳处理，不向宿主扩展动作类型。
interface MenuActions {
  focusPet(): void
  applyPreset(preset: SizePreset): void
  onLayout(): void
}

export function createManagement(root: HTMLElement, actions: MenuActions) {
  // 球径档位直接使用设置页的共享表，卡片宽高和宠物大小互不覆盖。
  const petGroup = root.querySelector<HTMLElement>('.pet-sizes')!
  for (const { value, label } of petSizes) {
    const button = document.createElement('button')
    button.type = 'button'
    button.setAttribute('role', 'menuitemradio')
    button.dataset.action = 'size'
    button.dataset.size = value
    button.textContent = label
    petGroup.append(button)
  }
  const items = Array.from(root.querySelectorAll<HTMLButtonElement>('button'))
  const group = root.querySelector<HTMLElement>('.card-sizes')!
  const passthrough = root.querySelector<HTMLButtonElement>('[data-action="passthrough"]')!
  const hide = root.querySelector<HTMLButtonElement>('[data-action="hide"]')!
  const hint = root.querySelector<HTMLElement>('#shortcut-hint')!
  let scale = 1
  let location: { origin: Point; area: WorkArea } | undefined

  // 发生冲突时保留临时隐藏入口和恢复路径，键盘导航也要跳过禁用项。
  function sync(state: HostState, nextScale: number): void {
    scale = nextScale
    const unavailable = !!state.shortcutError
    const prefix = state.shortcutShift ? 'Ctrl+Alt+Shift+' : 'Ctrl+Alt+'
    const moveFocus = unavailable && document.activeElement === passthrough
    for (const item of items) {
      const action = item.dataset.action
      if (action === 'size') {
        item.setAttribute('aria-checked', String(item.dataset.size === state.size))
      } else if (action === 'independent' || action === 'passthrough') {
        item.setAttribute('aria-checked', String(state[action]))
      }
    }
    for (const button of [passthrough, hide]) {
      const label = button.querySelector('kbd')!
      label.hidden = unavailable
      label.textContent = unavailable ? '' : prefix + (button === hide ? 'P' : 'O')
      if (unavailable) button.setAttribute('aria-describedby', hint.id)
      else button.removeAttribute('aria-describedby')
    }
    passthrough.disabled = unavailable
    hint.hidden = !unavailable
    hint.title = state.shortcutError ?? ''
    if (location) place()
    if (moveFocus) hide.focus()
  }

  // 先测量自动换行后的高度，再把菜单夹在当前屏内。快捷键状态变化也需要重算轮廓。
  function place(): void {
    if (!location) return
    const { origin, area } = location
    const edge = 6
    root.style.maxWidth = Math.max(1, (area.right - area.left - edge * 2) / scale) + 'px'
    root.style.maxHeight = Math.max(1, (area.bottom - area.top - edge * 2) / scale) + 'px'
    const { width, height } = root.getBoundingClientRect()
    const left = origin.x + width + 8 <= area.right - edge ? origin.x + 8 : origin.x - width - 8
    root.style.left = clamp(left, area.left + edge, area.right - width - edge) + 'px'
    root.style.top = clamp(origin.y, area.top + edge, area.bottom - height - edge) + 'px'
    actions.onLayout()
  }

  function show(origin: Point, area: WorkArea, hasTool: boolean, preset?: SizePreset): void {
    location = { origin, area }
    group.hidden = !hasTool
    for (const item of items) {
      if (item.dataset.preset) item.setAttribute('aria-checked', String(item.dataset.preset === preset))
    }
    root.hidden = false
    place()
    root.scrollTop = 0
    items[0].focus({ preventScroll: true })
  }

  function close(returnFocus = false): void {
    if (root.hidden) return
    root.hidden = true
    location = undefined
    if (returnFocus) actions.focusPet()
    actions.onLayout()
  }

  // =============== 动作与键盘导航 ===============
  // 勾选状态等待宿主回执再更新；服务未确认时不提前切换穿透和尺寸。
  root.addEventListener('click', event => {
    const button = (event.target as Element).closest<HTMLButtonElement>('button')
    if (!button || button.disabled || button.closest('[hidden]')) return
    const action = button.dataset.action
    close(action !== 'restore' && action !== 'hide')
    if (button.dataset.preset) {
      actions.applyPreset(button.dataset.preset as SizePreset)
    } else if (action === 'size' && isPetSize(button.dataset.size)) {
      sendAction('size', button.dataset.size)
    } else if (action === 'independent' || action === 'passthrough') {
      sendAction(action, String(button.getAttribute('aria-checked') !== 'true'))
    } else if (action === 'restore' || action === 'hide') {
      sendAction(action)
    }
  })

  root.addEventListener('keydown', event => {
    const visible = items.filter(item => !item.disabled && !item.closest('[hidden]'))
    const index = visible.indexOf(document.activeElement as HTMLButtonElement)
    const forward = (index + 1) % visible.length
    const backward = (index - 1 + visible.length) % visible.length
    const next = {
      ArrowDown: forward, ArrowUp: backward,
      ArrowRight: forward, ArrowLeft: backward,
      Home: 0, End: visible.length - 1,
    }[event.key]
    if (next === undefined) return
    event.preventDefault()
    visible[next].focus()
  })

  return { show, close, sync }
}

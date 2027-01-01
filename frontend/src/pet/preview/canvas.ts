import type {PetTheme} from '../renderer/palette'
import {createRenderer, type Appearance} from '../renderer/renderer'
import type {Frame} from '../renderer/timeline'

// =============== 预览画布 ===============
// 说明：主球、侧栏实尺和缩略图共用尺寸监听。静止时只在尺寸或主题变化后重画缓存帧。
export function createPreviewCanvases(getTheme: () => PetTheme) {
  const refreshers = new Map<HTMLCanvasElement, () => void>()
  const observer = new ResizeObserver(entries => {
    for (const entry of entries) refreshers.get(entry.target as HTMLCanvasElement)?.()
  })

  function attach(element: HTMLCanvasElement, initial: Frame) {
    let frame = initial
    let draw = createRenderer(element, false)
    const appearance: Appearance = {
      theme: getTheme(), shape: 'auto', outline: false, excitation: 0, backingScale: 1,
    }

    // 手动切换与拖动必须舍弃上一次的眼型缓存，自然播放才由渲染器衔接前后两帧。
    function paint(next: Frame, reset = false): void {
      frame = next
      if (reset) draw = createRenderer(element, false)
      draw(frame, appearance)
    }

    function refresh(): void {
      const width = element.clientWidth
      if (!width) return
      appearance.theme = getTheme()
      appearance.backingScale = Math.max(1.5, Math.min(window.devicePixelRatio || 1, 2))
      const side = Math.round(width * appearance.backingScale)
      if (element.width !== side || element.height !== side) element.width = element.height = side
      draw(frame, appearance)
    }

    refreshers.set(element, refresh)
    observer.observe(element)
    refresh()
    return {element, paint}
  }

  function detach(element: HTMLCanvasElement): void {
    observer.unobserve(element)
    refreshers.delete(element)
  }

  function refresh(): void {
    refreshers.forEach(redraw => redraw())
  }

  function destroy(): void {
    observer.disconnect()
    refreshers.clear()
  }

  return {attach, detach, refresh, destroy}
}

import {onBeforeUnmount, shallowRef} from 'vue'
import {titleLabels, titleZoneLabels} from '../services/theme/title-bar'
import type {TitleBarKind, TitleBarZone} from '../services/theme/types'
import type {StudioDocument} from './document'

// =============== 画布顶部拖动 ===============
// 在实际缩放后的按钮上计算落点。手势中只显示提示，松手后一次性写入，取消不会产生撤销项和草稿。
interface DropPoint {
  zone: TitleBarZone
  before?: TitleBarKind
  text: string
  left: number
  split: number
}
export function useTitleDrag(model:StudioDocument, enabled:()=>boolean) {
  const hint = shallowRef<DropPoint>()
  let dispose: (() => void) | undefined
  let dragged = false
  function click(event: MouseEvent) {
    if (!dragged || !event.detail) return
    event.stopPropagation()
    event.preventDefault()
    dragged = false
  }
  function start(event: PointerEvent) {
    dispose?.()
    dragged = false
    if (!enabled() || event.button !== 0 || !event.isPrimary || !(event.target instanceof Element)) return
    const bar = event.target.closest<HTMLElement>('.theme-titlebar')
    const part = event.target.closest<HTMLElement>('[data-top-item],.window-control-group')
    if (!bar || !part) return
    const kind = (part.dataset.topItem || 'window') as TitleBarKind | 'window'
    const doc = model.doc
    const controller = new AbortController()
    const opts = {capture:true,signal:controller.signal}
    function clear() {
      controller.abort()
      if (bar?.hasPointerCapture(event.pointerId)) bar.releasePointerCapture(event.pointerId)
      dispose = undefined
      hint.value = undefined
    }
    function move(e:PointerEvent) {
      if (!bar || e.pointerId !== event.pointerId) return
      if (!bar.isConnected || !enabled() || doc !== model.doc) { clear(); return }
      if (!dragged) {
        if (Math.hypot(e.clientX-event.clientX,e.clientY-event.clientY) < 5) return
        dragged = true
        bar.setPointerCapture(event.pointerId)
      }
      const r = bar.getBoundingClientRect()
      const x = (e.clientX-r.left)/r.width
      if (x<0 || x>1 || e.clientY<r.top-6 || e.clientY>r.bottom+r.height) { hint.value = undefined; return }
      // 可以直接松在下方的分区标签上。只有指针在顶部栏内才按相邻控件精确排序。
      const onBar = e.clientY <= r.bottom
      const peers = Array.from(bar.querySelectorAll<HTMLElement>('[data-top-item]'))
        .filter(i => i !== part && i.offsetWidth > 0)
        .map(el => ({el,rect:el.getBoundingClientRect()}))
      const over = onBar ? peers.find(i => e.clientX>=i.rect.left && e.clientX<=i.rect.right) : undefined
      const zone: TitleBarZone = kind === 'window' ? (x < .5 ? 'left' : 'right')
        : (over?.el.dataset.zone as TitleBarZone | undefined) ?? (x < 1/3 ? 'left' : x < 2/3 ? 'center' : 'right')
      const group = peers.filter(i => i.el.dataset.zone === zone)
      const next = onBar && kind !== 'window' ? group.find(i=>e.clientX < i.rect.left+i.rect.width/2) : undefined
      const before = next?.el.dataset.topItem as TitleBarKind | undefined
      const mark = (next?.rect.left ?? group.at(-1)?.rect.right ?? e.clientX) - r.left
      const label = kind === 'window' ? '窗口按钮' : titleLabels[kind]
      const text = label + ' → ' + titleZoneLabels[zone] + (before ? ' · ' + titleLabels[before] + '之前' : '')
      const left = kind === 'window' ? (zone === 'left' ? 1 : 99) : 100*mark/r.width
      hint.value = {zone,before,text,left,split:kind === 'window' ? 2 : 3}
    }
    dispose = clear
    window.addEventListener('pointermove',move,opts)
    window.addEventListener('pointerup',e=>{
      if (e.pointerId !== event.pointerId) return
      const point = hint.value
      clear()
      if (point && enabled() && doc === model.doc) model.moveTitle(kind,point.zone,point.before)
    },opts)
    window.addEventListener('pointercancel',clear,opts)
    // 只在设计器窗口失焦时取消。捕获阶段还会收到上一枚工具按钮的失焦，导致第一次拖动中断。
    window.addEventListener('blur',clear,{signal:controller.signal})
    window.addEventListener('keydown',e=>{
      if (e.key === 'Escape') { e.stopPropagation(); e.preventDefault(); clear() }
    },opts)
  }
  onBeforeUnmount(() => dispose?.())
  return {hint,start,click}
}

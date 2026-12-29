import {onBeforeUnmount, onMounted, ref, watch} from 'vue'
import {WindowIsMinimised} from '../../../wailsjs/runtime/runtime'

// =============== 当前窗口的动态素材 ===============
// 说明：所有动图与视频共享一份可见性判断。WebView 可见性不随宿主最小化更新时，再向宿主确认。
// 边界：窗口失焦不等于最小化。没有动态素材或退出预览后释放监听和定时器。
const shown = ref(true)
let listeners = 0
let timer = 0
let version = 0
let leaving = false

function schedule(delay: number) {
  window.clearTimeout(timer)
  timer = window.setTimeout(sync, delay)
}
async function sync() {
  window.clearTimeout(timer)
  const revision = ++version
  if (leaving || document.hidden) { shown.value = false; return }
  const bridge = (window as Window & {runtime?: {WindowIsMinimised?: unknown}}).runtime
  if (typeof bridge?.WindowIsMinimised !== 'function') { shown.value = true; return }
  try {
    const minimized = await WindowIsMinimised()
    if (revision === version) shown.value = !minimized
  } catch {
    if (revision === version) shown.value = !document.hidden
  }
  if (revision === version && listeners && (!document.hasFocus() || !shown.value)) schedule(1600)
}
function blur() { schedule(160) }
function hide() { leaving = true; void sync() }
function show() { leaving = false; void sync() }

function subscribe() {
  if (++listeners === 1) {
    document.addEventListener('visibilitychange', sync)
    window.addEventListener('blur', blur)
    window.addEventListener('focus', show)
    window.addEventListener('pagehide', hide)
    window.addEventListener('pageshow', show)
    show()
  }
  return () => {
    if (--listeners) return
    version++
    window.clearTimeout(timer)
    document.removeEventListener('visibilitychange', sync)
    window.removeEventListener('blur', blur)
    window.removeEventListener('focus', show)
    window.removeEventListener('pagehide', hide)
    window.removeEventListener('pageshow', show)
  }
}

export function useMediaVisibility(dynamic: () => boolean) {
  let stop: (() => void) | undefined
  onMounted(() => {
    stop = watch(dynamic, (enabled, _, cleanup) => {
      if (enabled) cleanup(subscribe())
    }, {immediate: true})
  })
  onBeforeUnmount(() => stop?.())
  return shown
}

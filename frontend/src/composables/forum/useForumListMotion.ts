import {nextTick, readonly, ref} from 'vue'
import {usePageAnimations} from '../usePageAnimations'

/** 只在一次静默投影提交的渲染周期中启用列表过渡。 */
export function useForumListMotion() {
  const {pageAnimationsEnabled} = usePageAnimations()
  const animate = ref(false)
  let revision = 0

  function stop(): void {
    revision++
    animate.value = false
  }

  function start(): void {
    if (!pageAnimationsEnabled.value || window.matchMedia('(prefers-reduced-motion: reduce)').matches) return
    const current = ++revision
    animate.value = true
    void nextTick(() => {
      if (current === revision) stop()
    })
  }

  return {animate: readonly(animate), start, stop}
}

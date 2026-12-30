import {computed, onBeforeUnmount, ref, watch} from 'vue'
import {useBuilder} from './useBlueprintBuilder'

// =============== 端口窗口与场景联动 ===============
// 鼠标移入、Tab 聚焦和展开下拉框共用同一处高亮。退出端口页或关闭窗口时还原，不修改蓝图或选择集。
export function useBlueprintPort(id: number, enabled: () => boolean = () => true, pinned?: () => number | undefined) {
  const {edit} = useBuilder()
  const pointer = ref<number>()
  const focus = ref<number>()
  // 键盘聚焦优先于停留在旧行上的鼠标，下一次移动鼠标再交回指针。
  const usingKeys = ref(false)
  const active = computed(() => {
    if (!enabled()) return
    if (usingKeys.value && focus.value !== undefined) return focus.value
    return pointer.value ?? focus.value ?? pinned?.()
  })
  watch(enabled, (on) => {
    if (!on) pointer.value = focus.value = undefined
  })
  watch(active, (slot) => edit.value?.highlightPort(id, slot), {immediate: true})
  onBeforeUnmount(() => edit.value?.highlightPort(id))

  /** 父行监听鼠标和焦点。子控件间移动时不重置高亮，空闲口也能定位。 */
  function portProps(slot: number) {
    return {
      'data-port': slot + 1,
      'data-highlighted': active.value === slot || undefined,
      onPointerenter: () => {
        pointer.value = slot
        usingKeys.value = false
      },
      onPointermove: () => {
        usingKeys.value = false
      },
      onPointerleave: () => {
        if (pointer.value === slot) pointer.value = undefined
      },
      onFocusin: () => {
        focus.value = slot
        usingKeys.value = true
      },
      onFocusout: () => {
        if (focus.value === slot) focus.value = undefined
      },
    }
  }
  return portProps
}

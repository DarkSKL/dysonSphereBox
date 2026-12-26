import {
  computed, inject, onActivated, onBeforeUnmount, onDeactivated, onMounted,
  provide, shallowRef, watch, type CSSProperties, type InjectionKey, type Ref, type ShallowRef,
} from 'vue'
import {useRoute} from 'vue-router'
import {petOverlayVisible} from '../../services/pet-overlay'

// =============== 宠物停靠位置 ===============
// 说明：位置只在当前外壳内共享。路由开始换页时先测量旧位置，避免缓存页移出文档后丢失坐标。
interface PetDock {
  dock: ShallowRef<HTMLElement | null>
  transitioning: ShallowRef<boolean>
  // 逐帧采样保持为普通对象，避免每次呼吸都触发 Vue 页面更新。
  appearance: {power: number; lift: number}
}
const dockKey: InjectionKey<PetDock> = Symbol('petDock')

export function providePetDock(): void {
  const dock = shallowRef<HTMLElement | null>(null)
  provide(dockKey, {dock, transitioning: shallowRef(false), appearance: {power: .4, lift: 0}})
  const route = useRoute()
  watch(() => route.path, () => { dock.value = null }, {flush: 'sync'})
}

/** 页面只提供落点，画布、交互和动作时钟始终由快捷栏宿主管理。 */
export function usePagePetDock() {
  const {dock, transitioning, appearance} = inject(dockKey)!
  const target = shallowRef<HTMLElement | null>(null)
  const attach = () => { dock.value = target.value }
  const detach = () => {
    if (dock.value === target.value) dock.value = null
  }
  onMounted(attach)
  onActivated(attach)
  onDeactivated(detach)
  onBeforeUnmount(detach)
  // 外窗占用宠物时，主控页暂停依赖中心球的光效和提示。
  const settled = computed(() => !!target.value && dock.value === target.value
    && !transitioning.value && !petOverlayVisible.value)
  return {petDock: target, settled, appearance}
}

// =============== 原地收放 ===============
// 说明：先在原位放大、收起，完全不可见后才切换停靠点。进场只做缩放，不插值两端坐标。
export function usePetTransition(button: Ref<HTMLElement | undefined>, motion: Ref<boolean>) {
  const {dock, transitioning, appearance} = inject(dockKey)!
  const outgoing = shallowRef<CSSProperties>()
  // 快捷栏常驻，可以在原节点收起。主控退场时页面可能已隐藏，暂时在 body 原位完成收起。
  const destination = computed(() => outgoing.value ? (dock.value ? null : document.body) : dock.value)
  let animation: Animation | undefined

  function finish(): void {
    if (animation) {
      animation.onfinish = null
      animation.cancel()
      animation = undefined
    }
    outgoing.value = undefined
    transitioning.value = false
  }

  watch(dock, target => {
    // 快速折返时直接落在最新位置，避免旧动画回调再次搬动画布。
    const interrupted = !!animation
    finish()
    const element = button.value
    if (interrupted || !element || !motion.value || document.hidden) return
    const {x, y, width, height} = element.getBoundingClientRect()
    if (!width || !height) return
    transitioning.value = true
    outgoing.value = target ? {} : {
      position: 'fixed', zIndex: 31, left: `${x}px`, top: `${y}px`, width: `${width}px`, height: `${height}px`,
    }
    animation = element.animate([
      {transform: 'scale(1)', opacity: 1, easing: 'ease-out'},
      {transform: `scale(${target ? 1.22 : 1.08})`, opacity: 1, offset: .4, easing: 'ease-in'},
      {transform: 'scale(0)', opacity: 0},
    ], {duration: 240, fill: 'both'})
    animation.onfinish = () => {
      outgoing.value = undefined
      animation?.cancel()
      animation = element.animate([
        {transform: 'scale(0)', opacity: 0, easing: 'cubic-bezier(.28,.18,.24,1)'},
        {transform: 'scale(1.1)', opacity: 1, offset: .55, easing: 'ease-in-out'},
        {transform: 'scale(.97)', opacity: 1, offset: .8, easing: 'ease-out'},
        {transform: 'scale(1)', opacity: 1},
      ], {duration: 380, fill: 'both'})
      animation.onfinish = finish
    }
  }, {flush: 'sync'})

  // 外窗接管或关闭动画时同步结束位移，避免延迟的动画回调把按钮搬回旧页面。
  watch(motion, enabled => { if (!enabled) finish() }, {flush: 'sync'})
  onMounted(() => window.addEventListener('resize', finish))
  onBeforeUnmount(() => {
    window.removeEventListener('resize', finish)
    finish()
  })
  function syncAppearance(power: number, lift: number): void {
    appearance.power = power
    appearance.lift = lift
  }
  return {destination, outgoing, syncAppearance}
}

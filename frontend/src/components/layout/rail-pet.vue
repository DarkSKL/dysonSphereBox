<script setup lang="ts">
import {computed, onBeforeUnmount, onMounted, ref, watch} from 'vue'
import {usePetTransition} from '../../composables/layout/usePetDock'
import {useAppEvent} from '../../composables/useAppEvent'
import {usePageAnimations} from '../../composables/usePageAnimations'
import {useThemeMode} from '../../composables/useThemeMode'
import {createPet, states, type Pet, type PetState} from '../../packages/orb-pet'
import {dispatchPetCommand, petState} from '../../services/box-pet'

// =============== 快捷栏宠物宿主 ===============
// 说明：每次挂载只创建一个实例，切换主题和动画偏好时沿用原来的动作进度。
const {themeMode} = useThemeMode()
const {pageAnimationsEnabled} = usePageAnimations()
const button = ref<HTMLButtonElement>()
const canvas = ref<HTMLCanvasElement>()
const motionEnabled = ref(false)
const {destination, outgoing, syncAppearance} = usePetTransition(button, motionEnabled)
const sleeping = computed(() => petState.value === 'sleeping')
const expression = ref<PetState>('sleeping')
const fallingAsleep = computed(() => sleeping.value && expression.value === 'drowsy')
const petTitle = computed(() => {
  if (sleeping.value) {
    if (fallingAsleep.value) return '盒子宠物 · 正在入睡，双击唤醒'
    if (expression.value === 'peeking') return '盒子宠物 · 半醒，双击唤醒'
    return '盒子宠物 · 睡眠中，单击睁一只眼，双击唤醒'
  }
  const state = states.find(option => option.id === petState.value)
  const greet = motionEnabled.value ? '单击打招呼，' : ''
  return `盒子宠物 · ${state?.label ?? '陪伴中'}，${greet}双击睡眠`
})
let pet: Pet | undefined
let clickTimer: number | undefined

function applyState(state: PetState | null): void {
  clearClickTimer()
  if (state === 'sleeping') pet?.sleep()
  else if (state) pet?.setState(state)
  else pet?.setMode('footer')
}

onMounted(() => {
  if (!canvas.value) return
  pet = createPet(canvas.value, {
    theme: themeMode.value,
    motionEnabled: pageAnimationsEnabled.value,
    initialState: petState.value ?? undefined,
    autoSleep: false,
    onFrame: syncAppearance,
  })
  pet.subscribe(status => {
    motionEnabled.value = !status.reduced
    expression.value = status.state
  })
  window.addEventListener('pointermove', followPointer, {capture: true, passive: true})
  document.documentElement.addEventListener('pointerleave', clearGaze)
  window.addEventListener('blur', cancelInteraction)
})
onBeforeUnmount(() => {
  window.removeEventListener('pointermove', followPointer, true)
  document.documentElement.removeEventListener('pointerleave', clearGaze)
  window.removeEventListener('blur', cancelInteraction)
  cancelInteraction()
  pet?.destroy()
})
watch(themeMode, theme => pet?.setTheme(theme))
watch(pageAnimationsEnabled, enabled => pet?.setMotionEnabled(enabled))
// 同步处理状态，确保紧随其后的短动作作用在新表情上。
watch(petState, applyState, {flush: 'sync'})
useAppEvent('pet:action:before', action => pet?.trigger(action))

// =============== 唤醒、睡眠与问候 ===============
// 说明：原生双击先产生两次单击。睡眠时首击立即睁一只眼，清醒时暂缓问候。
// 双击或业务切换表情时同步撤销计时，避免已经唤醒后又被旧计时器送回睡眠。
const peekDurationMs = 2000
const greetingDelayMs = 500

function clearClickTimer(): void {
  window.clearTimeout(clickTimer)
  clickTimer = undefined
}

function toggleSleep(): void {
  dispatchPetCommand({type: sleeping.value ? 'wake' : 'sleep'})
}

function handleClick(event: MouseEvent): void {
  // 原生按钮用回车、空格或辅助技术激活时不产生鼠标双击。
  if (event.detail === 0) {
    toggleSleep()
    return
  }
  if (event.detail !== 1) return
  clearClickTimer()
  if (sleeping.value) {
    // 正在入睡时忽略双击中的第一击，避免唤醒前闪过单眼表情。
    if (fallingAsleep.value) return
    // 半醒只是临时表情，保留业务层的睡眠状态。关闭动画时也能显示并按时收起。
    if (expression.value !== 'peeking') pet?.setState('peeking')
    clickTimer = window.setTimeout(() => applyState(petState.value), peekDurationMs)
  } else if (motionEnabled.value) {
    clickTimer = window.setTimeout(() => {
      clickTimer = undefined
      dispatchPetCommand({type: 'action', action: 'greet'})
    }, greetingDelayMs)
  }
}

function cancelInteraction(): void {
  clearClickTimer()
  if (sleeping.value && expression.value === 'peeking') pet?.setState('sleeping')
  clearGaze()
}

// =============== 视线跟随 ===============
// 说明：仅跟随盒子窗口内的指针，每帧合并多次移动。用停靠位置计算朝向，原地弹跳不影响视线。
let pointerFrame = 0
let pointerX = 0
let pointerY = 0

function followPointer(event: PointerEvent): void {
  if (sleeping.value || !motionEnabled.value || !event.isPrimary || event.pointerType === 'touch') return
  pointerX = event.clientX
  pointerY = event.clientY
  if (!pointerFrame) pointerFrame = requestAnimationFrame(lookAtPointer)
}

function lookAtPointer(): void {
  pointerFrame = 0
  const host = button.value?.parentElement
  if (!host || outgoing.value || sleeping.value || !motionEnabled.value) return
  const {left, top, width, height} = host.getBoundingClientRect()
  if (!width || !height) return
  const x = pointerX - left - width / 2
  const y = pointerY - top - height / 2
  // 对两个轴一起归一化，远处仍能分辨左上、左下等夹角，经过球心时平滑转向。
  const distance = Math.hypot(x, y, width * .58)
  pet?.setGaze(x / distance, y / distance)
}

function clearGaze(): void {
  cancelAnimationFrame(pointerFrame)
  pointerFrame = 0
  pet?.clearGaze()
}

watch(destination, clearGaze)
</script>

<template>
  <!-- ~ 盒子宠物 -->
  <!-- * 说明：在快捷栏和主控页之间移动同一个按钮，保留表情、睡眠和动作进度 -->
  <!-- * 交互：睡眠时单击短暂睁一只眼，清醒时单击打招呼。双击或使用回车、空格切换唤醒和睡眠 -->
  <!-- * 依赖：petState 提供当前显示状态，主题和动效随全局偏好更新 -->
  <!-- * 边界：睡眠不响应悬停和问候，减少动态效果时仍能切换静态表情 -->
  <div class="rail-pet-slot">
    <Teleport :to="destination ?? 'body'" :disabled="!destination">
      <button
        ref="button"
        type="button"
        class="rail-pet"
        :class="{'is-shrinking': outgoing, 'is-docked': destination}"
        :style="outgoing"
        aria-label="盒子宠物"
        :aria-pressed="!sleeping"
        :aria-description="sleeping ? '按回车或空格唤醒' : '按回车或空格进入睡眠'"
        :title="petTitle"
        @pointercancel="cancelInteraction"
        @click.stop="handleClick"
        @dblclick.stop.prevent="toggleSleep"
      >
        <canvas ref="canvas" aria-hidden="true" />
      </button>
    </Teleport>
  </div>
</template>

<style scoped lang="scss">
.rail-pet-slot {
  width: min(56px, calc(var(--app-rail-width) - 4px));
  aspect-ratio: 1;
}

.rail-pet {
  --wails-draggable: no-drag;
  display: grid;
  place-items: center;
  width: 100%;
  height: 100%;
  padding: 0;
  border: 0;
  border-radius: 50%;
  background: transparent;
  cursor: pointer;
  touch-action: manipulation;
  user-select: none;
}

.rail-pet.is-shrinking {
  pointer-events: none;
}

.rail-pet.is-docked canvas {
  filter: drop-shadow(0 8px 12px var(--ds-brand-glow));
}

:root[data-theme='dark'] .rail-pet.is-docked canvas {
  filter: drop-shadow(0 0 16px color-mix(in srgb, var(--ds-brand) 14%, transparent));
}

.rail-pet:focus-visible {
  outline: 2px solid var(--ds-brand);
  outline-offset: -2px;
}

.rail-pet:active {
  background: var(--ds-active-bg);
}

.rail-pet canvas {
  display: block;
  pointer-events: none;
  width: 100%;
  height: 100%;
  filter: drop-shadow(0 2px 2px color-mix(in srgb, var(--ds-brand-glow) 70%, transparent));
}

:root[data-theme='dark'] .rail-pet canvas {
  filter: drop-shadow(0 0 3px color-mix(in srgb, var(--ds-brand) 9%, transparent));
}
</style>

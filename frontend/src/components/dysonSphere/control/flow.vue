<script setup lang="ts">
import {onActivated, onBeforeUnmount, onDeactivated, ref, watch} from 'vue'
import {usePageAnimations} from '../../../composables/usePageAnimations'
import {useThemeMode} from '../../../composables/useThemeMode'
import {petState} from '../../../services/box-pet'
import {digitAtlas, paintRain, type RainScene} from './rain'

// =============== 主控背景 ===============
// 说明：与球壳共用日夜调色板、眼睛亮度和悬浮高度，普通对象承载动画参数，不触发页面逐帧刷新。
const props = defineProps<{signal: number; anchor: HTMLElement | null; appearance: {power: number; lift: number}}>()
const {pageAnimationsEnabled} = usePageAnimations()
const {themeMode} = useThemeMode()
const canvas = ref<HTMLCanvasElement>()
const motion = window.matchMedia('(prefers-reduced-motion: reduce)')
const scene: RainScene = {
  width: 0, height: 0, x: 0, y: 0, radius: 0, theme: themeMode.value,
  time: 0, pulse: -1, energy: 0, lift: 0,
}
let context: CanvasRenderingContext2D | null = null
let atlas: HTMLCanvasElement | undefined
let active = false
let frame = 0
let last = 0
let sent = -Infinity

function paint(delta: number, now: number) {
  if (!context || !atlas) return
  scene.energy = Math.min(1, Math.max(0, (props.appearance.power - .27) / .73))
  scene.lift = props.appearance.lift
  scene.time += delta * (.21 + scene.energy * .79)
  scene.pulse = (now - sent) / 1100 - .14
  paintRain(context, atlas, scene)
}

// 清醒时至多 30 帧，睡眠时减速并降低刷新频率。失活及后台停绘，关闭动画只显示静帧。
function tick(now: number): void {
  frame = requestAnimationFrame(tick)
  if (last && now - last < (scene.energy < .32 && now - sent > 1500 ? 62 : 32)) return
  const delta = last ? Math.min(.08, (now - last) / 1000) : 0
  last = now
  paint(delta, now)
}

function syncPlayback(): void {
  cancelAnimationFrame(frame)
  frame = last = 0
  if (!active || document.hidden || !props.anchor || !canvas.value) return
  const element = canvas.value
  const bounds = element.getBoundingClientRect()
  const dock = props.anchor.getBoundingClientRect()
  if (!bounds.width || !bounds.height || !dock.width) return
  context ??= element.getContext('2d')
  if (!context) return
  if (!atlas || themeMode.value !== scene.theme) {
    scene.theme = themeMode.value
    atlas = digitAtlas(scene.theme)
  }
  scene.width = bounds.width
  scene.height = bounds.height
  scene.x = dock.left + dock.width / 2 - bounds.left
  scene.y = dock.top + dock.height / 2 - bounds.top
  scene.radius = dock.width * .4
  const ratio = Math.min(2, window.devicePixelRatio || 1)
  const width = Math.round(bounds.width * ratio)
  const height = Math.round(bounds.height * ratio)
  if (element.width !== width || element.height !== height) {
    element.width = width
    element.height = height
  }
  context.setTransform(ratio, 0, 0, ratio, 0, 0)
  context.imageSmoothingQuality = 'medium'
  if (motion.matches || !pageAnimationsEnabled.value) {
    sent = -Infinity
    paint(0, performance.now())
  } else {
    frame = requestAnimationFrame(tick)
  }
}

const observer = new ResizeObserver(syncPlayback)
watch(() => props.signal, () => { if (frame) sent = performance.now() })
watch([pageAnimationsEnabled, themeMode, () => props.anchor], syncPlayback, {flush: 'post'})
watch(petState, () => { if (!frame) syncPlayback() }, {flush: 'post'})

onActivated(() => {
  active = true
  observer.observe(canvas.value!)
  document.addEventListener('visibilitychange', syncPlayback)
  window.addEventListener('resize', syncPlayback)
  motion.addEventListener('change', syncPlayback)
  syncPlayback()
})

function stop(): void {
  active = false
  observer.disconnect()
  document.removeEventListener('visibilitychange', syncPlayback)
  window.removeEventListener('resize', syncPlayback)
  motion.removeEventListener('change', syncPlayback)
  syncPlayback()
}
onDeactivated(stop)
onBeforeUnmount(stop)
</script>

<template>
  <!-- ~ 点阵数字雨 -->
  <!-- * 说明：数字从上方分层下落，在文字和球体附近衰减 -->
  <!-- * 交互：接收演示信号时局部提亮，睡眠、半醒和清醒共用宠物的呼吸节奏 -->
  <!-- * 依赖：真实停靠点、宠物材质、盒子主题与动效开关 -->
  <!-- * 边界：纯装饰层，无法绘制时仍有外壳星空，背景不拦截输入 -->
  <canvas ref="canvas" class="control-flow" :class="{'is-visible': anchor}" aria-hidden="true" />
</template>

<style scoped lang="scss">
.control-flow {
  position: absolute;
  inset: 0;
  width: 100%;
  height: 100%;
  pointer-events: none;
  mask-image: radial-gradient(ellipse 43% 44% at 27% 50%, transparent 16%, rgb(0 0 0 / .08) 52%, black 100%);
  opacity: 0;
}
.control-flow.is-visible { opacity: 1; transition: opacity .5s ease; }
:global(.ds-page-animations-off .control-flow.is-visible) { transition: none; }
@media (prefers-reduced-motion: reduce) {
  .control-flow.is-visible { transition: none; }
}
</style>

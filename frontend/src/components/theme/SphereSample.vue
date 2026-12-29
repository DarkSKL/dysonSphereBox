<script setup lang="ts">
import {computed, onBeforeUnmount, onMounted, ref, watch} from 'vue'
import {useWallpaperTone} from '../../services/theme/wallpaper-color'
import {createDysonSphere, type DysonSphereController} from '../../packages/dyson-sphere/src'
import {resolveHomeSphereParams, type HomeSphereConfig} from '../../composables/dysonSphere/useHomeSphereConfig'

// =============== 首页的只读场景 ===============
// 设计器由已核验的只读快照提供显示参数；盒内导入预览复用现有配置。滚轮和鼠标留给设计画布。
// 不初始化蓝图编辑器，也不读取或持久化用户的球壳文件。
const props = defineProps<{progress: number; config: HomeSphereConfig; overWallpaper: boolean; centered: boolean; skyOpacity?: number}>()
const params = computed(() => resolveHomeSphereParams(props.config, props.progress))
const el = ref<HTMLElement>()
const wallpaperTone = useWallpaperTone()
const theme = () => (props.overWallpaper && wallpaperTone()) || (document.documentElement.dataset.theme === 'dark' ? 'dark' : 'light')
let scene: DysonSphereController | undefined
let observer: MutationObserver | undefined
onMounted(() => {
  if (!el.value) return
  scene = createDysonSphere(el.value, {
    transparent: true, centered: props.centered, theme: theme(), params: params.value, interaction: {wheelZoom: false, orbitDrag: false, pointerAttract: false},
  })
  scene.setBackgroundVisible(!props.overWallpaper, props.skyOpacity)
  observer = new MutationObserver(() => scene?.setTheme(theme(), true))
  observer.observe(document.documentElement, {attributes: true, attributeFilter: ['data-theme']})
})
watch([() => props.overWallpaper, () => props.skyOpacity], ([wallpaper, opacity]) => {
  scene?.setBackgroundVisible(!wallpaper, opacity)
})
watch(theme, mode => scene?.setTheme(mode, true))
watch(params, value => scene?.setParams(value))
onBeforeUnmount(() => {
  observer?.disconnect()
  scene?.dispose()
})
</script>
<template>
  <!-- ~ 仅在戴森球可见时装载本地渲染器 -->
  <div ref="el" class="sphere-sample" aria-hidden="true" />
</template>
<style scoped>
.sphere-sample { width: 100%; height: 100%; pointer-events: none; }
</style>

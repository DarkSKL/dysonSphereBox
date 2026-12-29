<script setup lang="ts">
import {computed, onBeforeUnmount, onMounted, ref, watch} from 'vue'
import {paint} from '../../services/theme/layout'
import {hasPaint} from '../../services/theme/background'
import {wallpaperColor} from '../../services/theme/wallpaper-color'
import type {MediaScope, Surface, Theme, ThemePage} from '../../services/theme/types'
import ThemeBackdrop from './ThemeBackdrop.vue'

// =============== 整窗壁纸 ===============
// 主窗和预览都在窗口坐标系只排一次素材，顶部栏和导航从同一帧透出。模块、导航自有素材仍局限于其本身。
// 页面有独立背景时压在全局壁纸上方。只有确需透出全局背景时，才同时装载两个不同的图层。
const props = defineProps<{theme: Theme; page?: ThemePage; media: MediaScope}>()
const emit = defineEmits<{error: [message: string]; ink: [color?: string]}>()
const host = ref<HTMLElement>()
let frame = 0
function sample() {
  if (frame) return
  frame = requestAnimationFrame(() => {
    frame = 0
    if (host.value) emit('ink',wallpaperColor(host.value,props.theme,props.page))
  })
}
watch(() => [props.theme.style,props.theme.background,props.page?.style,props.page?.background],sample,{deep:true,flush:'post'})
onMounted(sample)
onBeforeUnmount(() => cancelAnimationFrame(frame))
function fill(surface: Surface) {
  const style = surface.style
  return {...paint({backgroundColor:style?.backgroundColor, gradientTo:style?.gradientTo, angle:style?.angle}),
    opacity:style?.backgroundOpacity ?? 1}
}
const coversWindow = computed(() => {
  const p = props.page
  if (!p || (p.style?.backgroundOpacity ?? 1) < 1) return false
  const solid = (color?: string) => color && (color.length === 4 || color.length === 7 || color.slice(-2).toLowerCase() === 'ff')
  if (solid(p.style?.backgroundColor) && (!p.style?.gradientTo || solid(p.style.gradientTo))) return true
  const media = p.background
  return !!media && /\.(jpe?g|mp4)$/i.test(media.source) && (media.opacity ?? 1) === 1 && !media.blur &&
    (media.zoom ?? 100) >= 100 && (!media.fit || media.fit === 'cover' || media.fit === 'stretch')
})
const showPage = computed(() => hasPaint(props.page) && props.page?.style?.backgroundOpacity !== 0)
const showRoot = computed(() => hasPaint(props.theme) && props.theme.style?.backgroundOpacity !== 0 && !coversWindow.value)
</script>
<template>
  <!-- ~ 纯装饰层不接收鼠标，也不改变窗口拖动区域 -->
  <div ref="host" class="theme-wallpaper" aria-hidden="true" @loadeddata.capture="sample" @load.capture="sample">
    <div v-if="showRoot" class="wallpaper-fill" :style="fill(theme)" data-wallpaper="global">
      <ThemeBackdrop v-if="theme.background" :media="media" :spec="theme.background" @error="emit('error',$event)" />
    </div>
    <div v-if="showPage && page" class="wallpaper-fill" :style="fill(page)" data-wallpaper="page">
      <ThemeBackdrop v-if="page.background" :media="media" :spec="page.background" @error="emit('error',$event)" />
    </div>
  </div>
</template>
<style scoped>
.theme-wallpaper, .wallpaper-fill { position: absolute; inset: 0; isolation: isolate; overflow: hidden; pointer-events: none; }
.theme-wallpaper { z-index: -1; }
</style>

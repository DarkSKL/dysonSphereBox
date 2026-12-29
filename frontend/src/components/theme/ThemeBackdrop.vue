<script setup lang="ts">
import {computed, onActivated, onBeforeUnmount, onDeactivated, onMounted, ref, watch} from 'vue'
import {mediaUrl} from '../../services/theme/surface'
import {useMediaVisibility} from '../../composables/theme/useMediaVisibility'
import type {Backdrop, MediaScope} from '../../services/theme/types'

// =============== 本机背景 ===============
// 说明：视频静音循环。隐藏、离屏、最小化时停播，换号或更换作品时释放解码资源。
const props = defineProps<{spec: Backdrop; media: MediaScope}>()
const emit = defineEmits<{error: [message: string]}>()
const host = ref<HTMLElement>()
const player = ref<HTMLVideoElement>()
const visible = ref(true)
const active = ref(true)
const animated = computed(() => /\.(gif|webp|mp4)$/i.test(props.spec.source))
const shown = useMediaVisibility(() => animated.value)
const broken = ref(false)
const posterBroken = ref(false)
const source = computed(() => mediaUrl(props.media, props.spec.source))
const video = computed(() => /\.mp4$/i.test(props.spec.source))
const poster = computed(() => mediaUrl(props.media, props.spec.poster))
const playing = computed(() => shown.value && visible.value && active.value)
const position = computed(() => `${props.spec.x ?? 50}% ${props.spec.y ?? 50}%`)
const fit = computed(() => props.spec.fit ?? 'cover')
const treatment = computed(() => ({
  opacity: props.spec.opacity ?? 1,
  transformOrigin: position.value, transform: `scale(${(props.spec.zoom ?? 100) / 100})`,
  filter: `brightness(${props.spec.brightness ?? 1}) blur(${props.spec.blur ?? 0}px)`,
}))
let observer: IntersectionObserver | undefined
function release(el?: HTMLVideoElement) {
  if (!el) return
  el.pause()
  el.removeAttribute('src')
  el.load()
}
function playback() {
  const el = player.value
  if (!el || broken.value) return
  if (!playing.value) el.pause()
  else {
    el.muted = true
    void el.play().catch(error => {
      if (error?.name !== 'AbortError' && playing.value && el === player.value) fail()
    })
  }
}
function fail() {
  if (broken.value) return
  broken.value = true
  emit('error', '背景素材无法显示，请检查文件或使用当前设备支持的编码')
}
watch(source, () => { broken.value = false })
watch(poster, () => { posterBroken.value = false })
watch(player, (_el, previous) => release(previous), {flush: 'post'})
watch([player, playing, source], playback, {flush: 'post'})
onMounted(() => {
  observer = new IntersectionObserver(entries => { visible.value = Boolean(entries[0]?.isIntersecting) })
  if (host.value) observer.observe(host.value)
})
onActivated(() => { active.value = true })
onDeactivated(() => { active.value = false })
onBeforeUnmount(() => {
  observer?.disconnect()
  release(player.value)
})
</script>

<template>
  <!-- ~ 独立的背景、滤镜和遮罩，鼠标始终可以穿透 -->
  <div ref="host" class="theme-backdrop" aria-hidden="true">
    <div v-if="source && !broken" class="theme-media" :style="treatment">
      <video v-if="video" ref="player" :key="source" :src="source" :poster="poster || undefined"
        :style="{objectPosition: position, objectFit: fit === 'stretch' ? 'fill' : fit === 'contain' ? 'contain' : fit === 'free' ? 'none' : 'cover'}"
        muted loop playsinline disablepictureinpicture @error="fail" />
      <template v-else-if="playing || !animated">
        <img v-if="fit !== 'tile'" :src="source" alt="" draggable="false" @error="fail"
          :style="{objectPosition: position, objectFit: fit === 'stretch' ? 'fill' : fit === 'free' ? 'none' : fit}" />
        <div v-else class="theme-tile" :style="{backgroundImage: 'url(' + source + ')', backgroundPosition: position}" />
      </template>
    </div>
    <img v-else-if="poster && !posterBroken" :src="poster" alt="" :style="treatment" @error="posterBroken = true" />
    <div v-if="spec.overlay" class="theme-veil" :style="{backgroundColor: spec.overlay}" />
  </div>
</template>

<style scoped>
.theme-backdrop, .theme-media, .theme-veil, .theme-tile, img, video {
  position: absolute; inset: 0; width: 100%; height: 100%; overflow: hidden; pointer-events: none;
}
.theme-backdrop { z-index: -1; border-radius: inherit; }
img, video { display: block; object-fit: cover; }
</style>

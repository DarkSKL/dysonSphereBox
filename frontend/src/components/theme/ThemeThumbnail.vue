<script setup lang="ts">
import {onBeforeUnmount, onMounted, ref, shallowRef, watch} from 'vue'
import {ImageOff, Palette, Play} from '@lucide/vue'
import {miniature, type Thumbnail, type createThumbnailLoader} from '../../services/theme/thumbnail'
import type {Summary} from '../../services/theme/theme-repository'

// =============== 列表中的静态缩略图 ===============
// 无工作编号时预览官方默认。组件只绘制色块和静帧，资源不可用不影响原作品的预览或切换。
const props = defineProps<{session: string; item?: Summary; load: ReturnType<typeof createThumbnailLoader>}>()
const host = ref<HTMLElement>()
const shown = ref(false)
const image = shallowRef<Thumbnail>()
const failed = ref(false)
let observer: IntersectionObserver | undefined
onMounted(() => {
  if (!host.value) return
  observer = new IntersectionObserver(entries => { shown.value = entries[0].isIntersecting }, {rootMargin:'90px 0px'})
  observer.observe(host.value)
})
onBeforeUnmount(() => observer?.disconnect())
watch([shown, () => props.session, () => props.item?.id, () => props.item?.revision], ([visible,session], _, cleanup) => {
  const item = props.item
  failed.value = false
  image.value = undefined
  if (!visible) return
  if (!item) { image.value = miniature({version:1}).thumb; return }
  const job = new AbortController()
  cleanup(() => job.abort())
  props.load(session,item,job.signal).then(value => {
    if (!job.signal.aborted) image.value = value
  }).catch(() => { if (!job.signal.aborted) failed.value = true })
}, {immediate:true})
</script>

<template>
  <!-- ~ 封面、首页结构和导航方向，所有操作交给外层按钮 -->
  <span ref="host" class="theme-thumb" aria-hidden="true">
    <template v-if="image">
      <span class="mini" :style="image.base" :class="{'has-cover':image.cover}">
        <img v-if="image.cover" :src="image.cover" :style="image.treatment" alt="" draggable="false" />
        <span v-if="image.overlay" class="veil" :style="{backgroundColor:image.overlay}" />
        <span class="mini-title" :style="{backgroundColor:image.bar}" />
        <span v-if="image.dock !== 'hidden'" class="mini-nav" :class="image.dock" />
        <span class="mini-page" :style="image.page">
          <template v-if="image.original && !image.cover"><span class="mini-welcome" /><span class="sphere official" /></template>
          <span v-for="(node,i) in image.blocks" :key="i" :class="node.kind" :style="node.style">
            <template v-if="node.kind === 'text' || node.kind === 'button'">{{ node.text }}</template>
          </span>
        </span>
      </span>
      <span v-if="image.video" class="motion"><Play :size="9" fill="currentColor" /></span>
    </template>
    <ImageOff v-else-if="failed" :size="16" />
    <Palette v-else :size="16" />
  </span>
</template>

<style scoped lang="scss">
.theme-thumb {
  display: grid; place-items: center; position: relative; flex: none; width: 84px; height: 50px; overflow: hidden;
  border-radius: 4px; background: var(--ds-bg-app); color: var(--ds-text-muted); pointer-events: none;
  &::after { content: ''; position: absolute; inset: 0; border: 1px solid var(--ds-border-default); border-radius: inherit; }
}
.mini {
  display: block; position: absolute; top: 0; left: 0; width: 1280px; height: 760px; transform: scale(.065625); transform-origin: top left;
  overflow: hidden; background: var(--ds-bg-shell); isolation: isolate; color: var(--ds-text-primary);
  > img, .veil { width: 100%; height: 100%; position: absolute; inset: 0; }
}
.mini-title, .mini-nav { position: absolute; background: var(--ds-bg-panel-elevated); }
.has-cover { .mini-title, .mini-nav { opacity: .38; } }
.mini-title { inset: 0 0 auto; height: 58px; border-bottom: 5px solid var(--ds-border-default); }
.mini-nav {
  top: 58px; bottom: 0; left: 0; width: 13%; border-inline: 4px solid var(--ds-border-default);
  &.right { left: auto; right: 0; }
  &.top, &.bottom, &.free { width: 100%; height: 64px; }
  &.bottom { top: auto; }
  &.free { width: 60%; left: 20%; top: auto; bottom: 6%; }
}
.mini-page { position: absolute; inset: 58px 0 0; font: 600 44px var(--ds-font-ui); }
.mini-nav.left ~ .mini-page { left: 13%; }
.mini-nav.right ~ .mini-page { right: 13%; }
.mini-nav.top ~ .mini-page { top: 122px; }
.mini-nav.bottom ~ .mini-page { bottom: 64px; }
.mini-page > span { min-width: 0; min-height: 0; overflow: hidden; }
.sphere { display: grid; place-items: center; container-type: size; }
.sphere.official { position: absolute; inset: 0 0 0 28%; }
.sphere::before {
  content: ''; width: 55cqmin; aspect-ratio: 1; border-radius: 50%; border: 10px solid currentColor;
  background: radial-gradient(circle at 37% 35%, var(--ds-bg-panel), var(--ds-brand-hover)); opacity: .76;
}
.chat::before, .mini-welcome { display: block; position: absolute; top: 39%; left: 7%; width: 34%; height: 46px;
  background: currentColor; box-shadow: 0 80px currentColor; content: ''; opacity: .56; }
.box, .button { border: 5px solid var(--ds-border-default); background: var(--ds-hover-bg); }
.text, .button { white-space: nowrap; }
.motion { display: grid; place-items: center; position: absolute; bottom: 3px; right: 3px; width: 15px; height: 15px;
  border-radius: 50%; color: var(--ds-text-primary); background: var(--ds-bg-panel-elevated); }
</style>

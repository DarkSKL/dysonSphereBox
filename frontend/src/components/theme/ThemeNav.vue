<script setup lang="ts">
import {computed, nextTick, ref, watch} from 'vue'
import {ChevronDown} from '@lucide/vue'
import {effectiveLayout, layoutStyles, navStyle, navTrack} from '../../services/theme/layout'
import {glyph} from '../../services/theme/icons'
import {backdropStyle, hasPaint, innerLevel} from '../../services/theme/background'
import {useSurface} from '../../services/theme/surface'
import type {NavItem, Navigation} from '../../services/theme/types'
import ThemeLayer from './ThemeLayer.vue'
import ThemeBackdrop from './ThemeBackdrop.vue'
import NavBranch from './NavBranch.vue'

// =============== 导航栏 ===============
// 垂直和水平排列可与停靠方向分开设置。浮动导航仍受内容视口裁切。
const props = defineProps<{nav: Navigation; current?: string; wallpaper?: boolean}>()
const emit = defineEmits<{pointerdown: [event: PointerEvent]}>()
const surface = useSurface()
const active = ref<NavItem>()
const overlay = ref<HTMLDivElement>()
const panel = ref<HTMLDivElement>()
const bar = ref<HTMLElement>()
const bounds = ref({width: 0, height: 0})
let anchor: HTMLButtonElement | undefined
const layout = computed(() => effectiveLayout(props.nav))
const vertical = computed(() => props.nav.direction ? props.nav.direction === 'vertical' :
  ['left', 'right'].includes(props.nav.dock ?? 'left'))
const track = computed(() => navTrack(props.nav, vertical.value, bounds.value.width, bounds.value.height))
watch(() => props.nav.children?.length && props.nav.items?.length ? bar.value : undefined, (value, _, cleanup) => {
  if (!value) return
  const measure = () => { bounds.value = {width: value.clientWidth, height: value.clientHeight} }
  const observer = new ResizeObserver(measure)
  cleanup(() => observer.disconnect())
  measure()
  observer.observe(value)
}, {flush: 'post'})
// 横向空间不足时普通鼠标滚轮也能访问最后一个菜单，触控板原生横向滚动优先。
function scrollLinks(event: WheelEvent) {
  const row = event.currentTarget as HTMLElement
  if (vertical.value || event.ctrlKey || event.shiftKey || event.deltaX || row.scrollWidth <= row.clientWidth) return
  if (event.deltaY < 0 ? row.scrollLeft <= 0 : row.scrollLeft + row.clientWidth >= row.scrollWidth - 1) return
  event.preventDefault()
  row.scrollLeft += event.deltaY * (event.deltaMode === 1 ? 18 : event.deltaMode === 2 ? row.clientWidth : 1)
}
function choose(item: NavItem, event: MouseEvent) {
  if (item.children?.length) {
    anchor = event.currentTarget as HTMLButtonElement
    active.value = item
  }
  else surface.target(item)
}
// 弹层相对触发按钮定位。用实际视口与逻辑尺寸的比值换算，兼容编辑预览、盒内缩放和浮动导航。
function place() {
  if (!anchor || !overlay.value || !panel.value) return
  const rect = overlay.value.getBoundingClientRect()
  if (!rect.width || !rect.height) return
  const {clientWidth: width, clientHeight: height} = overlay.value
  const {offsetWidth: w, offsetHeight: h} = panel.value
  const button = anchor.getBoundingClientRect()
  const x = (button.left - rect.left) * width / rect.width
  const y = (button.top - rect.top) * height / rect.height
  const right = (button.right - rect.left) * width / rect.width
  const bottom = (button.bottom - rect.top) * height / rect.height
  const left = !vertical.value ? x : x > width - right ? x - w - 8 : right + 8
  const top = vertical.value ? y : y > height - bottom ? y - h - 8 : bottom + 8
  panel.value.style.left = Math.max(8, Math.min(left, width - w - 8)) + 'px'
  panel.value.style.top = Math.max(8, Math.min(top, height - h - 8)) + 'px'
}
function dismiss(restore = false) {
  active.value = undefined
  if (restore) anchor?.focus({preventScroll: true})
  anchor = undefined
}
watch(active, async (item, _, cleanup) => {
  if (!item) return
  const observer = new ResizeObserver(place)
  cleanup(() => observer.disconnect())
  await nextTick()
  if (!panel.value || !overlay.value || active.value !== item) return
  place()
  observer.observe(overlay.value)
  observer.observe(panel.value)
  const first = panel.value.querySelector('button') ?? panel.value
  first.focus({preventScroll: true})
})
</script>
<template>
  <!-- ~ 导航与导航内的自由图层 -->
  <nav ref="bar" class="theme-nav" :class="{'is-vertical': vertical,'over-wallpaper':wallpaper && !hasPaint(nav) && (nav.style?.backgroundOpacity ?? 0) < .5}"
    :style="navStyle(nav)" aria-label="个人导航" data-theme-nav
    @pointerdown="emit('pointerdown', $event)">
    <ThemeBackdrop v-if="nav.background" :media="surface.media" :spec="nav.background" :style="backdropStyle(nav.style)" @error="surface.notice" />
    <div v-if="nav.items?.length" class="nav-links" :style="track" @wheel="scrollLinks">
      <template v-for="item in nav.items" :key="item.id">
        <button v-if="!item.hidden" type="button" :class="{active: current && current === item.page}"
          :aria-label="item.title" :title="item.title" :aria-current="current && current === item.page ? 'page' : undefined"
          :aria-expanded="item.children?.length ? active?.id === item.id : undefined" @pointerdown.stop @click="choose(item, $event)">
          <component v-if="item.icon" :is="glyph(item.icon)" :size="17" :stroke-width="1.7" />
          <span>{{ item.title }}</span><ChevronDown v-if="item.children?.length" :size="14" />
        </button>
      </template>
    </div>
    <div v-if="nav.children?.length" class="nav-custom" :style="layoutStyles(layout)">
      <ThemeLayer v-for="node in nav.children" :key="node.id" :node="node" :parent="layout" :base="innerLevel(nav)" />
    </div>
  </nav>
  <div v-if="active?.children" ref="overlay" class="submenu" @click.self="dismiss(true)">
    <div ref="panel" class="submenu-panel" tabindex="-1" role="group" :aria-label="active.title"
      @keydown.esc.stop.prevent="dismiss(true)">
      <strong>{{ active.title }}</strong><NavBranch :items="active.children" :current="current" @done="dismiss()" />
    </div>
  </div>
</template>

<style scoped lang="scss">
.theme-nav {
  position: relative; z-index: 4; isolation: isolate; box-sizing: border-box; flex: none; max-width: 100%; max-height: 100%;
  background: var(--ds-bg-sidebar); backdrop-filter: var(--ds-acrylic-rail-filter); overflow: hidden;
}
.theme-nav.over-wallpaper { background-color:transparent; backdrop-filter:none; }
.over-wallpaper .nav-links {
  color:var(--theme-chosen-color,var(--wallpaper-ink,inherit));
  text-shadow:0 1px 3px color-mix(in srgb,var(--wallpaper-edge) 75%, transparent);
  button.active, button:hover { color:inherit; background:color-mix(in srgb,currentColor 17%,transparent); }
}
.nav-links {
  display: flex; align-items: center; box-sizing: border-box; gap: 4px; padding: 5px 9px; height: 100%; width: 100%;
  overflow: auto; scrollbar-width: thin;
  button { display: flex; align-items: center; justify-content: center; gap: 8px; padding: 8px 14px; color: inherit;
    font: inherit; white-space: nowrap; border-radius: 4px; flex: none; cursor: pointer; }
  button:hover { background: var(--ds-hover-bg); }
  button.active { background: color-mix(in srgb, var(--ds-brand) 13%, transparent); color: var(--ds-brand); }
}
.is-vertical .nav-links { flex-direction: column; align-items: stretch; button { justify-content: flex-start; } }
.nav-custom { position: absolute; inset: 0; pointer-events: none; > :deep(.theme-layer) { pointer-events: auto; } }
.submenu {
  position: absolute; inset: 0; z-index: 12000; background: #05061426;
}
.submenu-panel {
  position: absolute; box-sizing: border-box; padding: 8px; width: min(280px, calc(100% - 16px)); max-height: calc(100% - 16px);
  background: var(--ds-bg-panel-elevated);
  color: var(--ds-text-primary); border: 1px solid var(--ds-border-default); border-radius: 5px; overflow: auto;
  box-shadow: 0 12px 40px #0003;
  strong { display: block; padding: 8px 10px; font-size: 12px; color: var(--ds-text-muted); }
}
</style>

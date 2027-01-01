<script setup lang="ts">
import {computed, defineAsyncComponent, inject, onBeforeUnmount, onMounted, provide, reactive, ref, shallowReactive, watch} from 'vue'
import {businessKey, byType} from '../../services/theme/catalog'
import {visibleParts} from '../../services/theme/starter'
import {homeScene, innerLevel, readingSurface, windowPainted, type BackgroundLevel, type HomeScene} from '../../services/theme/background'
import {contentPaint, effectiveLayout, layoutStyles} from '../../services/theme/layout'
import {wallpaperText, wallpaperTone, wallpaperToneKey} from '../../services/theme/wallpaper-color'
import {sphereSnapshotKey, surfaceKey, type SurfaceContext} from '../../services/theme/surface'
import type {Layer, MediaScope, Navigation, SurfaceMode, Target, Theme, TitleSelection} from '../../services/theme/types'
import ThemeLayer from './ThemeLayer.vue'
import ThemeNav from './ThemeNav.vue'
import ThemeWallpaper from './ThemeWallpaper.vue'
import ThemeTitleBar from './ThemeTitleBar.vue'
import HomeSample from './HomeSample.vue'

// =============== 共享视口 ===============
// 说明：预览与设计只装载配置和素材。正式使用时，一个实例只挂载一份真实页面，再将控件投放到对应位置。
// 边界：业务页面的代码仅在 live 分支懒加载。导航和画布不得伸入窗口标题栏。
const OfficialHost = defineAsyncComponent(() => import('./OfficialHost.vue'))
const props = defineProps<{
  theme: Theme; mode: SurfaceMode; media: MediaScope; pageId?: string; selected?: string[]
  version?: string; titleSelection?: TitleSelection
}>()
const emit = defineEmits<{
  title: [part: TitleSelection]; target: [to: Target]; pointer: [node: Layer, event: PointerEvent, handle?: string]
  notice: [message: string]; failed: [message: string]; empty: [event: PointerEvent, area: 'page' | 'navigation']
}>()
const viewport = ref<HTMLElement>()
const size = reactive({width: 0, height: 0})
const popup = ref('')
const activeInstance = ref('')
const page = computed(() => props.theme.pages?.find(p => p.id === props.pageId))
const wallpaper = computed(() => windowPainted(props.theme,page.value))
const autoInk = ref<string>()
if (props.mode !== 'live') provide(wallpaperToneKey, () => wallpaper.value ? wallpaperTone(autoInk.value) : undefined)
// 只设了壁纸的主题保留盒子原生页面。预览复用真实首页视觉，不创建页面、不写入实例。
const originalHome: Layer = {id: 'original-home', type: 'game.home.results'}
const themeBase = computed(() => innerLevel(props.theme))
const pageBase = computed(() => innerLevel(page.value, themeBase.value))
const sampleParts = computed(() => visibleParts(props.theme, page.value))
const nav = computed<Navigation | undefined>(() => {
  if (props.theme.navigation) return props.theme.navigation
  if (!props.theme.pages?.length || (props.theme.pages.length === 1 && page.value)) return
  return {
    dock: 'left', width: 164,
    items: props.theme.pages.map(p => ({id: p.id, title: p.title, icon: p.icon, page: p.id})),
  }
})
const layout = computed(() => effectiveLayout(page.value ?? {}))
const scaled = computed(() => page.value?.adapt === 'scale')
const dimensions = computed(() => {
  if (!scaled.value) return {width: '100%', height: '100%'}
  const width = page.value?.width ?? 1280
  const height = page.value?.height ?? 760
  const factor = size.width && size.height ? Math.min(size.width / width, size.height / height) : 1
  return {
    width: width + 'px', height: height + 'px', transform: `scale(${factor})`, transformOrigin: 'center',
    position: 'absolute' as const, top: `calc(50% - ${height / 2}px)`, left: `calc(50% - ${width / 2}px)`,
  }
})
const slots = shallowReactive(new Map<string, HTMLElement>())
const editors = new Map<string, () => void>()
interface Host {
  module: string
  slots: Map<string, HTMLElement>
  parts: Map<string, Layer>
  slug?: string
  first?: HTMLElement
  scene?: HomeScene
}
const hosts = computed(() => {
  const registry = new Map<string, Host>()
  if (props.mode !== 'live') return registry
  // 整组隐藏时不启动查询或建立订阅。只隐藏一部分时，仍为其保留槽位，避免控件回到原页面。
  function collect(nodes?: Layer[], base?: BackgroundLevel, parentHidden = false) {
    for (const node of nodes ?? []) {
      const hidden = parentHidden || !!node.hidden
      if (node.children) collect(node.children, innerLevel(node, base), hidden)
      const mod = byType.get(node.type)?.module
      if (!mod) continue
      const el = slots.get(node.id)
      if (!el) continue
      const key = businessKey(node)
      const instance: Host = registry.get(key) ?? {module: mod.id, slots: new Map(), parts: new Map()}
      if (!hidden) instance.first ??= el
      instance.slug ||= node.props?.slug
      // 拆出的球体以自己的图层为准，不受同实例首页面板的背景设置影响。
      if (node.type === 'game.home.scene' || (node.type === 'game.home.results' && !instance.parts.has('game.home.scene'))) {
        instance.scene = homeScene(node, base)
      }
      instance.parts.set(node.type, node)
      instance.slots.set(node.type, el)
      registry.set(key, instance)
    }
  }
  collect(page.value?.children, pageBase.value)
  if (nav.value?.dock !== 'hidden') collect(nav.value?.children, innerLevel(nav.value))
  for (const [key, item] of registry) if (!item.first) registry.delete(key)
  return registry
})
// 模块自身也可能提供单独的列表控件。已在当前布局中展示时，不再用原内容区挡住检索结果。
const searchResults: Record<string, string[]> = {
  'game.headless.search': ['logs'],
  'community.profile.search': ['guestFeed'],
  'community.profile.postSearch': ['myFeed', 'myPosts'],
  'community.profile.favoritesSearch': ['myFeed', 'myFavorites'],
  'community.profile.resourceSearch': ['myFeed', 'myResources', 'resourceEntries'],
}
function mount(node: Layer, el: HTMLElement | null) {
  editors.get(node.id)?.()
  editors.delete(node.id)
  if (!el) { slots.delete(node.id); return }
  slots.set(node.id, el)
  const part = byType.get(node.type)
  const show = () => {
    const key = businessKey(node)
    activeInstance.value = key
    const host = hosts.value.get(key)
    if (part?.part.kind === 'search' && host && !['results', ...(searchResults[node.type] ?? [])]
      .some(id => host.slots.has(part.module.id + '.' + id))) popup.value = key
  }
  el.addEventListener('focusin', show)
  el.addEventListener('input', show)
  el.addEventListener('pointerdown', show, true)
  editors.set(node.id, () => {
    el.removeEventListener('focusin', show)
    el.removeEventListener('input', show)
    el.removeEventListener('pointerdown', show, true)
  })
}

const sphere = inject(sphereSnapshotKey, undefined)
const surface: SurfaceContext = {
  get media() { return props.media },
  get mode() { return props.mode },
  get selected() { return props.selected ?? [] },
  get parts() { return sampleParts.value },
  get sphere() { return sphere?.() },
  samples: reactive(new Map()), mount,
  target: target => emit('target', target),
  pointer: (node, e, handle) => emit('pointer', node, e, handle),
  notice: message => emit('notice', message),
}
provide(surfaceKey, surface)
let observer: ResizeObserver | undefined
watch(() => props.pageId, () => { popup.value = ''; activeInstance.value = '' })
onMounted(() => {
  observer = new ResizeObserver(([entry]) => {
    size.width = entry.contentRect.width
    size.height = entry.contentRect.height
  })
  if (viewport.value) observer.observe(viewport.value)
})
onBeforeUnmount(() => {
  observer?.disconnect()
  for (const unbind of editors.values()) unbind()
})
</script>

<template>
  <!-- ~ 画布按剩余内容区重排或缩放，所有用户图层被限制在这个层叠上下文中 -->
  <div class="theme-stage" :class="'mode-' + mode" :style="mode !== 'live' && wallpaper ? wallpaperText(autoInk) : undefined" @keydown.esc="popup = ''">
    <!-- ~ 主窗把顶栏和壁纸挂在窗口根部。画布与预览在这里还原同样的窗口结构。 -->
    <template v-if="mode !== 'live'">
      <ThemeWallpaper :theme="theme" :page="page" :media="media" @ink="autoInk = $event" @error="surface.notice" />
      <ThemeTitleBar :mode="mode" :bar="theme.titleBar" :title="page?.title || '首页'" :version="version"
        :wallpaper="wallpaper" :ink="wallpaper ? autoInk : undefined" :selected="titleSelection" @select="emit('title',$event)" @notice="surface.notice" />
    </template>
    <div class="theme-content" :class="{'is-column': nav?.dock === 'top' || nav?.dock === 'bottom'}" :style="contentPaint(theme.style)">
      <ThemeNav v-if="nav && nav.dock !== 'hidden'" :nav="nav" :wallpaper="wallpaper" :current="pageId" @pointerdown="emit('empty', $event, 'navigation')" />
      <div ref="viewport" class="theme-viewport" :class="{'is-scaled': scaled}" @pointerdown="emit('empty', $event, 'page')">
        <div v-if="page" :key="page.id" class="theme-page" :data-theme-page="page.id"
          :style="{...dimensions, ...layoutStyles(layout), ...readingSurface(page,themeBase), ...contentPaint(page.style)}">
          <ThemeLayer v-for="node in page.children" :key="node.id" :parent="layout" :node="node" :base="pageBase" />
        </div>
        <HomeSample v-else-if="mode !== 'live'" :node="originalHome" :base="pageBase" />
        <slot v-if="mode === 'design' && page && !page.children?.length" name="empty" />
        <div v-show="!page" class="official-slot"><slot /></div>
      </div>
      <!-- ~ 业务源码与设计画布分离，切换作品或账号时销毁所有旧实例 -->
      <template v-if="mode === 'live'">
        <OfficialHost v-for="[id, host] in hosts" :key="host.module + '/' + id" :module="host.module" :slug="host.slug"
          :parts="host.parts" :port="type => host.slots.get(type)" :first="host.first" :scene="host.scene"
          :popup="popup === id" :owns-keys="activeInstance === id" @close="popup = ''" @failed="emit('failed', $event)" />
      </template>
    </div>
  </div>
</template>

<style scoped lang="scss">
.theme-stage {
  @each $tone in app, shell, rail, sidebar, header, panel, panel-elevated {
    --theme-base-#{$tone}: var(--ds-bg-#{$tone});
  }
  position: relative; isolation: isolate; display: flex; box-sizing: border-box; width: 100%; height: 100%;
  min-width: 0; min-height: 0; overflow: clip; color: var(--ds-text-primary); font-size: 14px; flex-direction: column;
  &:not(.mode-live) { background: var(--ds-bg-app); --wallpaper-ink:initial; --wallpaper-edge:initial; }
}
.theme-content {
  position: relative; isolation: isolate; display: flex; box-sizing: border-box; min-width: 0; min-height: 0;
  flex: 1 1 0%; overflow: clip;
  &.is-column { flex-direction: column; }
}
.theme-viewport {
  flex: 1 1 0%; position: relative; isolation: isolate; min-width: 0; min-height: 0; overflow: auto;
  &.is-scaled { overflow: hidden; }
}
.theme-page {
  position: relative; isolation: isolate; box-sizing: border-box; min-width: 0; min-height: 0; overflow: auto;
}
.mode-design .theme-page { user-select: none; }
.official-slot { width: 100%; height: 100%; }
</style>

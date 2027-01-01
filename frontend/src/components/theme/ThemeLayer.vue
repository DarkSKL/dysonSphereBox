<script setup lang="ts">
import {computed, onBeforeUnmount, onMounted, ref} from 'vue'
import {RotateCw} from '@lucide/vue'
import {byType, containers, isTarget} from '../../services/theme/catalog'
import {effectiveLayout, frameStyle, layoutStyles, paint} from '../../services/theme/layout'
import {backdropStyle, innerLevel, panelPaint, readingSurface, tint, type BackgroundLevel} from '../../services/theme/background'
import {mediaUrl, useSurface} from '../../services/theme/surface'
import {useControlStyle} from '../../services/theme/items'
import {glyph} from '../../services/theme/icons'
import type {Layer, Layout} from '../../services/theme/types'
import ControlSample from './ControlSample.vue'
import ThemeBackdrop from './ThemeBackdrop.vue'

// =============== 可递归搭建的单个图层 ===============
// 说明：位置、外观、内容和编辑把手各司其职，父级变换整体作用于子层。
// 边界：捕获画布指针时不调用业务。正式运行时只有基础层能绑定已有动作。
const props = defineProps<{node: Layer; parent: Layout; locked?: boolean; concealed?: boolean; base?: BackgroundLevel}>()
const surface = useSurface()
const mount = ref<HTMLElement>()
const layout = computed(() => effectiveLayout(props.node))
const container = computed(() => containers.has(props.node.type))
const official = computed(() => byType.get(props.node.type))
const design = computed(() => surface.mode === 'design')
const skin = useControlStyle(() => props.node, design.value)
const selected = computed(() => design.value && surface.selected.includes(props.node.id))
const editingItems = computed(() => selected.value && skin.editor?.id === props.node.id)
const frozen = computed(() => props.locked || props.node.locked)
const hidden = computed(() => props.concealed || props.node.hidden)
const interactive = computed(() => !design.value && !official.value && isTarget(props.node))
const picture = computed(() => mediaUrl(surface.media, props.node.props?.source))
const level = computed(() => innerLevel(props.node, props.base))
const basePaint = computed(() => {
  if (official.value) return {...panelPaint(level.value.panel),
    ...(official.value.part.kind === 'results' ? readingSurface(props.node, props.base) : {})}
  const opacity = props.node.style?.backgroundOpacity
  if (opacity == null) return {}
  if (props.node.type === 'button') return {backgroundColor: tint('var(--ds-brand)', opacity)}
  if (['line','divider'].includes(props.node.type)) return {backgroundColor: tint('var(--ds-border-strong)', opacity)}
  return {}
})
const nodeStyle = computed(() => ({
  ...frameStyle(props.node, props.parent), zIndex: props.node.z ?? 0,
  rotate: (props.node.rotation ?? 0) + 'deg',
}))
const bodyStyle = computed(() => ({
  ...basePaint.value, ...paint(props.node.style), ...(container.value ? layoutStyles(layout.value) : {}),
  opacity: props.node.opacity, ...(props.node.type === 'circle' ? {borderRadius: '50%'} : {}),
}))
let pressed: {x: number; y: number} | undefined
function pointer(event: PointerEvent, handle?: string) {
  pressed = undefined
  if (!design.value || frozen.value || event.button !== 0) return
  if (!handle && !event.shiftKey && !event.ctrlKey && !event.metaKey && isTarget(props.node)) {
    pressed = {x: event.clientX, y: event.clientY}
  }
  event.preventDefault()
  event.stopPropagation()
  if (!handle && editingItems.value && skin.editor) {
    const key = (event.target as HTMLElement)?.closest<HTMLElement>('[data-sample-part]')?.dataset.samplePart
    if (key) {
      skin.editor.part = key
      handle = 'part/' + key
    }
  }
  surface.pointer(props.node, event, handle)
}
// 页内自制的跳转和导航菜单都可以直接切页。移动、拉伸、多选不会触发跳转。
function designLink(event: MouseEvent) {
  const start = pressed
  pressed = undefined
  if (!start || !design.value) return
  if (!props.node.page && !(event.currentTarget as HTMLElement).closest('[data-theme-nav]')) return
  if (Math.hypot(event.clientX - start.x, event.clientY - start.y) < 4) surface.target(props.node)
}
function trigger(event: Event) {
  if (!interactive.value) return
  event.stopPropagation()
  surface.target(props.node)
}
onMounted(() => {
  if (surface.mode === 'live' && mount.value) surface.mount(props.node, mount.value)
})
onBeforeUnmount(() => {
  if (mount.value && surface.mode === 'live') surface.mount(props.node, null)
})
</script>

<template>
  <!-- ~ 业务槽位和基础组件共用同一坐标系，不让素材或图层覆盖外部窗口控件 -->
  <div v-show="!node.hidden" class="theme-layer" :data-layer="node.id" :data-control="node.type"
    :class="{'is-pass': design ? frozen : node.passThrough, 'is-pickable': design && !frozen, 'is-selected': selected}"
    :style="nodeStyle" :title="design ? undefined : node.props?.tooltip" @pointerdown="pointer($event)" @click="designLink">
    <div class="layer-body" :data-control-scope="official ? skin.id : undefined"
      :class="[{'is-interactive': interactive, 'is-container': container, 'editing-items': editingItems}, official ? 'is-official' : 'is-' + node.type]"
      :style="bodyStyle" :tabindex="interactive ? 0 : undefined" :role="interactive ? 'button' : undefined"
      :aria-label="interactive ? (node.props?.text || node.title) : undefined"
      @click="trigger" @keydown.enter.self="trigger" @keydown.space.self="interactive && ($event.preventDefault(), trigger($event))">
      <ThemeBackdrop v-if="node.background && !hidden" :spec="node.background" :media="surface.media"
        :style="backdropStyle(node.style)" @error="surface.notice" />
      <template v-if="container">
        <ThemeLayer v-for="child in node.children" :key="child.id" :parent="layout" :node="child" :locked="frozen" :concealed="hidden" :base="level" />
      </template>
      <template v-else-if="official">
        <div v-if="surface.mode === 'live'" ref="mount" class="theme-port" :data-port="official.part.kind"
          :class="{'activity-view': official.module.id === 'community.activity' && official.part.kind !== 'results'}" />
        <ControlSample v-else-if="!hidden" :node="node" :base="base" />
      </template>
      <img v-else-if="node.type === 'image' && picture && !hidden" :src="picture" :alt="node.props?.text || ''" draggable="false"
        :style="{objectFit: node.props?.fit === 'stretch' ? 'fill' : node.props?.fit ?? 'cover'}"
        @error="surface.notice('图片无法显示，请检查当前主题素材')" />
      <template v-else-if="node.type === 'button' || node.type === 'text' || node.type === 'icon'">
        <component v-if="node.props?.icon || node.type === 'icon'" :is="glyph(node.props?.icon)"
          :size="node.type === 'icon' ? '100%' : '1.1em'" :stroke-width="1.7" aria-hidden="true" />
        <span v-if="node.type !== 'icon'">{{ node.props?.text ?? node.title }}</span>
      </template>
    </div>
    <!-- ~ 独立设计器专属选区与缩放手柄 -->
    <div v-if="selected" class="selection-frame" aria-hidden="true">
      <template v-if="!frozen && surface.selected.length === 1">
        <i v-for="direction in ['nw','n','ne','e','se','s','sw','w']" :key="direction"
          :class="'grip ' + direction" :data-handle="direction" @pointerdown="pointer($event, direction)" />
        <i class="grip rotate" data-handle="rotate" title="旋转" @pointerdown="pointer($event, 'rotate')"><RotateCw :size="12" /></i>
      </template>
    </div>
  </div>
</template>

<style scoped lang="scss">
.theme-layer {
  min-width: 0; min-height: 0; box-sizing: border-box; isolation: isolate; flex-shrink: 0;
  // 结果未解锁、列表分区未选中、未进入详情时，没有实际内容的投放点不占行，也不挡住下层。
  &:has(> .layer-body > .theme-port:empty) { display: none; }
  &.is-pass { pointer-events: none !important; }
  &.is-pass :deep(*) { pointer-events: none !important; }
  &.is-pickable { cursor: grab; touch-action: none; user-select: none; }
  &.is-pickable:hover:not(:has(.is-pickable:hover)) { outline: 1px dashed var(--studio-guide, #398aff); }
  &.is-pickable > .layer-body:not(.is-container, .editing-items) { pointer-events: none; }
  &.is-pickable > .editing-items :deep([data-sample-part]) { cursor: move; }
  &.is-pickable > .editing-items :deep([data-sample-part]:hover:not(:has([data-sample-part]:hover))) {
    outline: 1px solid var(--studio-guide, #398aff);
  }
  &.is-pickable > .layer-body.is-container:empty { outline: 1px dashed var(--ds-border-default); background: #5186e308; }
}
.layer-body {
  position: relative; width: 100%; height: 100%; box-sizing: border-box; isolation: isolate; border-radius: inherit;
  overflow: hidden; display: flex; align-items: center; gap: 8px;
  &.is-container { display: block; overflow: visible; }
  &.is-interactive { cursor: pointer; &:hover { filter: brightness(1.12); } }
  &.is-button { justify-content: center; background: var(--ds-brand); color: var(--ds-brand-contrast-text); border-radius: 4px; }
  &.is-text, &.is-button { white-space: pre-wrap; word-break: break-word; }
  &.is-text > span { flex: 1; }
  &.is-line, &.is-divider { background: var(--ds-border-strong); }
  &.is-icon { justify-content: center; }
  &.is-official { border-radius: 4px; }
  &.is-image img { width: 100%; height: 100%; }
  &.is-icon svg { height: 100%; }
}
.theme-port {
  position: relative; height: 100%; width: 100%; min-width: 0; overflow: auto;
  &[data-port="search"], &[data-port="button"], &[data-port="text"], &[data-port="tabs"] {
    display: flex; align-items: center; overflow: hidden;
    > :deep(:is(.n-input,.n-button,.n-select,button,input,.mod-search,.encyclopedia-search,.search-pill,.forum-search-pill,.palette-search)) {
      width: 100%; max-width: 100%; margin: 0; flex: auto;
    }
    > :deep(button) { height: 100%; }
  }
  > :deep(.forum-compose-fab), > :deep(.home-editor-corner), > :deep(.home-title), > :deep(.home-eyebrow) {
    position: relative; inset: auto; transform: none; margin: 0;
  }
  > :deep(.home-editor-corner) { padding: 0; }
  > :deep(.home-editor-corner .home-editor-button) { opacity: 1; }
  > :deep(.map-status), > :deep(.visible-stars) {
    position: relative; inset: auto !important; transform: none !important; max-height: 100%;
  }
  > :deep(.catalog-footer), > :deep(.category-grid) { margin: 0; width: 100%; padding-block: 0; }
  > :deep(.category-grid) { min-width: 0; }
  > :deep(.runtime-meta), > :deep(.home-progress), > :deep(.suggestions) { margin-top: 0; }
  > :deep(.n-input), > :deep(.title-lockup), > :deep(.av-tools) { width: 100%; min-width: 0; }
  > :deep(.mod-language-toggle) { min-width: 0; }
}
// 独立球体在深色壁纸上会有泛光，向选框边缘淡出，避免出现一块矩形亮斑。交互标记不受遮罩影响。
.theme-layer[data-control="game.home.scene"] :deep(.dyson-transparent canvas) {
  mask-image: radial-gradient(ellipse closest-side, black 67%, transparent 100%);
}
.theme-layer[data-control="system.about.authors"] {
  > .layer-body, .theme-port { overflow: visible; }
  .theme-port { justify-content: flex-end; }
}
// 产业线表单拆出后仍按图层实际大小滚动。工具条允许在窄槽位换行。
.theme-layer[data-control^="game.industry."] .theme-port {
  > :deep(.controls) { height: 100%; max-height: none; border: 0; }
  > :deep(.save-toolbar), > :deep(.run-bar) { min-height: 100%; flex-wrap: wrap; }
  > :deep(.save-toolbar .save-select) { flex: 1 1 148px; min-width: 0; }
}
.theme-layer[data-control^="game.seed."] .theme-port { container-type: inline-size; }
.theme-layer[data-control="game.mods.source"] .theme-port > :deep(button) { min-width: 0; }
.theme-layer[data-control="encyclopedia.categories"] .theme-port {
  container: encyclopedia / inline-size; overflow: auto;
  > :deep(.category-grid) { align-self: flex-start; }
}
.theme-layer[data-control="community.activity.tools"] .theme-port {
  display: block;
}
.selection-frame {
  position: absolute; z-index: 1; inset: 0; outline: calc(1.5px * var(--studio-inverse, 1)) solid var(--studio-guide, #398aff);
  pointer-events: none; --handle: calc(8px * var(--studio-inverse, 1));
  container: selection / size; font-size: var(--handle);
}
.grip {
  position: absolute; box-sizing: border-box; background: #fff; width: var(--handle); height: var(--handle);
  border: calc(1px * var(--studio-inverse, 1)) solid var(--studio-guide, #398aff); pointer-events: auto;
  // 缩放点落在选框内部，贴边选中时不能撑出滚动条，改变画布的可用尺寸。
  border-radius: 1px; --midpoint: calc(50% - var(--handle) / 2);
  &.nw { left: 0; top: 0; cursor: nw-resize; } &.ne { right: 0; top: 0; cursor: ne-resize; }
  &.sw { left: 0; bottom: 0; cursor: sw-resize; } &.se { right: 0; bottom: 0; cursor: se-resize; }
  &.w { left: 0; top: var(--midpoint); cursor: w-resize; } &.e { right: 0; top: var(--midpoint); cursor: e-resize; }
  &.n { left: var(--midpoint); top: 0; cursor: n-resize; } &.s { left: var(--midpoint); bottom: 0; cursor: s-resize; }
  &.rotate {
    transform: translate(-50%,-50%);
    top: calc(var(--handle) * -3); left: 50%; width: calc(var(--handle) * 2.5); height: calc(var(--handle) * 2.5);
    // 大图层的旋转把手放在框内，贴近页顶时仍能操作。尺寸随画布缩放，细线等小图层保留框外位置。
    @container selection (min-width: 6em) and (min-height: 9em) { top: calc(var(--handle) * 2.75); }
    border-radius: 50%; cursor: crosshair; display: grid; place-items: center; color: var(--studio-guide, #398aff);
  }
}
</style>

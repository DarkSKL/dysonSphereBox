<script setup lang="ts">
import {computed, onBeforeUnmount, onMounted, ref, watch} from 'vue'
import {Bell, Heart, Minus, Moon, Palette, Settings, Square, Sun, UserRound, X} from '@lucide/vue'
import {defaultTitleBar, isTitleAction, titleHeight, titleLabels, titleOpacity, titleSize, titleZone, titleZones} from '../../services/theme/title-bar'
import {contrastingColor} from '../../services/theme/wallpaper-color'
import type {SurfaceMode, TitleBar, TitleBarItem, TitleBarKind, TitleCommand, TitleSelection} from '../../services/theme/types'

// =============== 共用顶部栏 ===============
// 只有主窗能执行窗口和账号操作。画布点击选中对应设置，独立预览不调用宿主服务。
const props = defineProps<{
  mode: SurfaceMode; bar?: TitleBar; title: string; version?: string; wallpaper?: boolean; ink?: string
  selected?: TitleSelection; dark?: boolean; update?: boolean; busy?: boolean; expanded?: boolean; task?: string
}>()
const emit = defineEmits<{
  select: [part: TitleSelection]; run: [type: TitleCommand, event: MouseEvent]; notice: [message: string]
}>()
const config = computed(() => props.bar ?? defaultTitleBar())
const live = computed(() => props.mode === 'live')
const design = computed(() => props.mode === 'design')
const dark = ref(document.documentElement.dataset.theme === 'dark')
const isDark = computed(() => live.value ? !!props.dark : dark.value)
const foreground = computed(() => {
  if (config.value.color) return config.value.color
  if (titleOpacity(config.value,props.wallpaper) < .5) return props.ink
  if (config.value.backgroundColor) return contrastingColor(config.value.backgroundColor)
  return undefined
})
const visible = computed(() => config.value.items.filter(i => !i.hidden))
const groups = computed(() => titleZones.map(zone => ({zone, items:visible.value.filter(i => titleZone(i) === zone)})))
const hasBell = computed(() => visible.value.some(i => i.type === 'notifications'))
const system = [
  {type:'minimize', label:'最小化', icon:Minus}, {type:'maximize', label:'最大化', icon:Square}, {type:'close', label:'关闭', icon:X},
] as const
const icons = computed<Partial<Record<TitleBarKind,typeof Bell>>>(() => ({
  themes:Palette, notifications:Bell, toggleMode:isDark.value ? Sun : Moon, sponsor:Heart, account:UserRound, settings:Settings,
}))
const labels = computed(() => ({...titleLabels, notifications:'消息', toggleMode:isDark.value ? '日间模式' : '夜间模式', settings:'设置'}))
const topStyle = computed(() => ({
  '--top-height':titleHeight(config.value)+'px', '--top-gap':(config.value.gap ?? 7)+'px',
  '--top-radius':(config.value.radius ?? 4)+'px', '--top-text':foreground.value || 'var(--ds-text-primary)',
  '--top-fill':config.value.backgroundColor || 'var(--ds-bg-app)', '--top-alpha':titleOpacity(config.value,props.wallpaper),
  '--window-edge':contrast(foreground.value),
}))

// 同色或复杂壁纸上也要能找到恢复入口。根据前景明度为按钮选取对比底，不改变入口的点击范围。
function contrast(ink?: string) {
  return ink ? contrastingColor(ink) : isDark.value ? '#000' : '#fff'
}
function itemStyle(item:TitleBarItem) {
  const ink = item.color || foreground.value
  const tone = contrast(ink)
  return {
    '--part-size':(item.size ?? titleSize(item.type))+'px', '--part-ink':ink || 'var(--top-text)',
    '--part-edge':tone, '--part-pad':item.type === 'themes' && (ink || props.wallpaper || config.value.backgroundColor)
      ? `color-mix(in srgb, ${tone} ${ink ? 90 : 68}%, transparent)` : 'transparent',
  }
}
function titleOf(item:TitleBarItem) {
  if (item.type === 'brand') return item.text?.trim() || 'DSBOX'
  if (item.type === 'pageTitle') return item.text?.trim() || props.title
  if (item.type === 'version') return props.version || '版本'
  if (item.type === 'toggleMode') return '切换到' + labels.value.toggleMode
  return titleLabels[item.type]
}
function select(type: TitleSelection) {
  if (design.value) emit('select',type)
}
function trigger(type: TitleCommand, e: MouseEvent) {
  const control = system.find(i => i.type === type)
  if (design.value) return select(control || type === 'task' ? 'window' : type as TitleBarKind)
  if (live.value) { emit('run',type,e); return }
  const name = control?.label || (type === 'task' ? '安装任务' : titleLabels[type as TitleBarKind])
  emit('notice', '预览中不会执行「' + name + '」')
}

// 水平留白按两侧实际宽度补齐，让中间组尽量落在窗口中心。空间不足时先让出留白，再压缩普通文字。
const line = ref<HTMLElement>()
const offset = ref(0)
let observer: ResizeObserver | undefined
let modeObserver: MutationObserver | undefined
function measure() {
  const row = line.value
  if (!row || !groups.value[1].items.length) { offset.value = 0; return }
  const style = getComputedStyle(row), gap = parseFloat(style.columnGap)
  const parts = Array.from(row.querySelectorAll<HTMLElement>('[data-zone]'))
  let space = row.clientWidth - parseFloat(style.paddingInlineStart) - parseFloat(style.paddingInlineEnd) - gap - 32
  // 只改顶部栏或背景时，左侧原生快捷栏仍占据一段宽度。按窗口中心补偿这段留白。
  const rect = row.getBoundingClientRect()
  let diff = live.value ? document.documentElement.clientWidth - rect.left - rect.right : 0
  for (const el of parts) {
    if (!el.offsetHeight) continue
    // 标签可以截断，功能按钮、系统按钮和拖动留白始终优先。使用文字自然宽度避免测量时反复伸缩。
    const text = el.querySelector<HTMLElement>('.top-label')
    const natural = text ? text.scrollWidth : el.offsetWidth
    space -= gap + (text ? Math.min(68,natural) : natural)
    if (el.dataset.zone === 'left') diff -= natural + gap
    if (el.dataset.zone === 'right') diff += natural + gap
  }
  offset.value = Math.sign(diff) * Math.max(0,Math.min(Math.abs(diff),space))
}
function observeParts() {
  if (!observer || !line.value) return
  observer.disconnect()
  observer.observe(line.value)
  line.value.querySelectorAll('[data-zone]').forEach(el => observer!.observe(el))
  measure()
}
watch([groups,() => props.task,() => config.value.windowSide,() => config.value.gap],observeParts,{flush:'post'})
onMounted(() => {
  observer = new ResizeObserver(measure)
  observeParts()
  if (!live.value) {
    modeObserver = new MutationObserver(() => { dark.value = document.documentElement.dataset.theme === 'dark' })
    modeObserver.observe(document.documentElement,{attributes:true,attributeFilter:['data-theme']})
  }
})
onBeforeUnmount(() => { observer?.disconnect(); modeObserver?.disconnect() })
</script>

<template>
  <!-- ~ 标题栏始终独立于可滚动的页面与导航图层 -->
  <header class="theme-titlebar" :class="{'is-live':live, 'is-design':design, 'is-selected':selected === 'bar',
    'has-divider':config.divider ?? !wallpaper, 'over-media':wallpaper || config.backgroundColor,
    'is-native':!wallpaper && !config.backgroundColor && config.backgroundOpacity == null}"
    :style="topStyle" @click.stop="select('bar')" @pointerdown.stop>
    <div ref="line" class="top-line" :class="{'many-items':visible.filter(i => isTitleAction(i.type)).length > 4}">
      <template v-for="group in groups" :key="group.zone">
        <span v-if="group.zone !== 'left'" class="top-space"
          :style="{flexBasis:(16+Math.max(0,group.zone === 'center' ? offset : -offset))+'px'}" />
        <template v-for="(item,index) in group.items" :key="item.type">
          <span v-if="item.type === 'pageTitle' && group.items[index-1]?.type === 'brand'" class="brand-slash"
            :data-zone="group.zone" aria-hidden="true">/</span>
          <div class="top-part" :data-zone="group.zone" :data-top-item="item.type" :data-display="item.display ?? 'icon'"
            :class="{'is-selected':selected === item.type, 'is-action':isTitleAction(item.type)}" :style="itemStyle(item)"
            @click.stop="select(item.type)">
            <slot v-if="live && item.type === 'notifications'" name="notifications" :label="!!item.display && item.display !== 'icon'" />
            <button v-else-if="isTitleAction(item.type)" type="button" class="top-button"
              :class="{'personal-theme-button':item.type === 'themes', 'theme-toggle-button':item.type === 'toggleMode'}"
              :title="titleOf(item)" :aria-label="titleOf(item)" :aria-haspopup="item.type === 'themes' ? 'dialog' : undefined"
              :aria-expanded="item.type === 'themes' ? !!expanded : undefined"
              :data-tour="live && item.type === 'toggleMode' ? 'main-theme-toggle' : undefined"
              :disabled="item.type === 'toggleMode' && busy" @click.stop="trigger(item.type,$event)">
              <component :is="icons[item.type]" :stroke-width="1.9" aria-hidden="true" />
              <span v-if="item.display && item.display !== 'icon'" class="button-text">{{ labels[item.type] }}</span>
            </button>
            <button v-else-if="item.type === 'version' && update" type="button" class="app-version-pill is-update-available"
              title="发现新版本，点击查看更新内容" @click.stop="trigger('version',$event)">
              <span>{{ titleOf(item) }}</span> 更新
            </button>
            <span v-else class="top-label" :class="{'app-version-pill':item.type === 'version'}"
              :title="titleOf(item)" :data-tour="live && item.type === 'pageTitle' ? 'main-header-title' : undefined">{{ titleOf(item) }}</span>
          </div>
        </template>
      </template>
      <button v-if="task" type="button" data-zone="right" class="top-task" title="前往模组页查看任务和待处理冲突"
        @click.stop="trigger('task',$event)">{{ task }}</button>
      <div class="window-control-group" :class="{'on-left':config.windowSide === 'left','is-selected':selected === 'window'}"
        :data-zone="config.windowSide ?? 'right'" :data-tour="live ? 'main-window-controls' : undefined">
        <button v-for="c in system" :key="c.type" class="window-control-button" :class="{'is-close':c.type === 'close'}"
          type="button" :aria-label="c.label" :title="c.label" @click.stop="trigger(c.type,$event)">
          <component :is="c.icon" :size="14" aria-hidden="true" />
        </button>
      </div>
    </div>
    <!-- ~ 其他导航仍可唤起消息抽屉。隐藏的是顶部触发按钮，抽屉传送到主窗的独立容器。 -->
    <div v-if="live && !hasBell" hidden><slot name="notifications" :label="false" /></div>
  </header>
</template>

<style scoped lang="scss">
.theme-titlebar {
  --wails-draggable: no-drag;
  position: relative; isolation: isolate; z-index: 10; flex: none; width: 100%; height: var(--top-height);
  color: var(--top-text); font: 14px/1.25 var(--ds-font-ui); container: title-bar / inline-size; user-select: none;
  &::before { content:''; position:absolute; inset:0; pointer-events:none; z-index:-1; background:var(--top-fill); opacity:var(--top-alpha); }
  &.is-native::before { background:var(--ds-acrylic-header-sheen),var(--ds-acrylic-header-bg); backdrop-filter:var(--ds-acrylic-header-filter); }
  &.is-live { --wails-draggable: drag; }
  &.is-design { cursor:pointer; }
  &.has-divider { box-shadow:inset 0 -1px 0 color-mix(in srgb,currentColor 14%,transparent); }
  &.is-selected { outline:2px solid #3785ed; outline-offset:-2px; }
}
.top-line { display:flex; align-items:center; width:100%; height:100%; padding:0 16px; gap:var(--top-gap); box-sizing:border-box; overflow:hidden; }
.top-space { flex:1 0 auto; }
.top-part { display:flex; align-items:center; color:var(--part-ink); font-size:var(--part-size); border-radius:var(--top-radius); min-width:0; }
.top-part:not(.is-action) { overflow:hidden; }
.top-label, .top-task, .app-version-pill span { white-space:nowrap; text-overflow:ellipsis; overflow:hidden; }
.top-label { padding:5px 3px; }
.brand-slash { opacity:0.54; }
[data-top-item='brand'] { font-family:var(--ds-font-display); letter-spacing:0.09em; font-weight:800; }
[data-top-item='pageTitle'] { font-weight:700; }
.app-version-pill, .top-task { padding:5px 7px; font-family:var(--ds-font-mono); border:1px solid color-mix(in srgb,currentColor 20%,transparent); border-radius:var(--top-radius); }
.is-update-available, .top-task { display:flex; align-items:center; min-width:0; gap:5px; white-space:nowrap; background:var(--ds-bg-panel); color:var(--ds-brand); }
.top-task { font:12px/1.4 var(--ds-font-ui); }
button, .is-action { --wails-draggable:no-drag; cursor:pointer; }
.is-action { flex:none; }
.top-button, .window-control-button, .top-part :deep(.notification-trigger) {
  display:inline-flex; align-items:center; justify-content:center; gap:5px; color:inherit; font:inherit; background:var(--part-pad,transparent);
  border:0; border-radius:var(--top-radius); width:auto; height:min(calc(var(--top-height) - 4px),max(32px,calc(var(--part-size,14px) + 10px)));
  min-width:max(32px,calc(var(--part-size,14px) + 10px)); padding:0 6px;
  &:disabled { opacity:.6; cursor:default; }
  &:not(:disabled):hover, &[aria-expanded='true'] { box-shadow:inset 0 0 0 40px color-mix(in srgb,currentColor 13%,transparent); }
}
.top-part :deep(svg) { width:var(--part-size); height:var(--part-size); flex:none; }
.top-part[data-display='text'] :deep(svg) { display:none; }
.top-part :deep(.notification-trigger-label), .button-text { white-space:nowrap; }
.window-control-group { flex:none; display:flex; align-items:center; gap:2px; border-radius:var(--top-radius); }
.window-control-group.on-left { order:-1; }
.window-control-button.is-close:hover { background:#c83535; color:white; }
.is-design .top-part:hover, .is-design .window-control-group:hover { outline:1px dashed #3785ed; }
.is-design .is-selected { outline:2px solid #3785ed; outline-offset:1px; box-shadow:0 0 0 1px #fff; }
.over-media .top-label, .over-media .button-text, .over-media :deep(.notification-trigger-label) { text-shadow:0 1px 3px var(--part-edge); }
.over-media .top-part :deep(svg) { filter:drop-shadow(0 0 1px var(--part-edge)); }
.over-media .window-control-group { background:color-mix(in srgb,var(--window-edge) 48%,transparent); }
@container title-bar (width < 1200px) {
  .top-line { gap:min(9px,var(--top-gap)); padding:0 10px; }
  .top-part .top-button, .top-part :deep(.notification-trigger) { padding:0 4px; }
}
@container title-bar (width < 1020px) {
  .many-items .top-part:not([data-top-item='themes']) .button-text, .many-items .top-part :deep(.notification-trigger-label) { display:none; }
  .many-items .top-part:not([data-top-item='themes'])[data-display='text'] :deep(svg) { display:block; }
}
@container title-bar (width < 850px) {
  .top-line { gap:min(6px,var(--top-gap)); }
  .top-part:not([data-top-item='themes']) .button-text, .top-part :deep(.notification-trigger-label) { display:none; }
  .top-part:not([data-top-item='themes'])[data-display='text'] :deep(svg) { display:block; }
}
@container title-bar (width < 620px) {
  .top-line { gap:min(3px,var(--top-gap)); padding:0 4px; }
  .top-part .button-text, .top-part[data-top-item='version'], .brand-slash { display:none; }
  .top-part[data-display='text'] :deep(svg) { display:block; }
  .top-space { flex-shrink:1; min-width:2px; }
  .top-part :deep(svg) { max-width:19px; max-height:19px; }
  .window-control-button, .top-part .top-button, .top-part :deep(.notification-trigger) { min-width:27px; }
}
@container title-bar (width < 355px) {
  .top-part:not([data-top-item='themes']), .top-task { display:none; }
}
</style>

<script setup lang="ts">
import {computed, onBeforeUnmount, onMounted, reactive, ref, watch} from 'vue'
import {BookOpen, ChevronDown, Grid3X3, Hand, House, Magnet, Maximize, Minus, MousePointer2, Plus, Redo2, Undo2} from '@lucide/vue'
import {clamp} from './geometry'
import {useMessage} from 'naive-ui'
import {useStudio} from './store'
import {actionLabels, catalog} from '../services/theme/catalog'
import {hasPaint} from '../services/theme/background'
import {titleHeight, titleZoneLabels} from '../services/theme/title-bar'
import {useTitleDrag} from './title-drag'
import {previewModule} from '../services/theme/starter'
import type {Target} from '../services/theme/types'
import ThemeStage from '../components/theme/ThemeStage.vue'

// =============== 画板视图 ===============
// 设计分辨率与工作区缩放互不影响。拖动画板只改变本窗口的观察位置，不写回主题。
const {model, commands, gestures, controls, session, insert, quick} = useStudio()
const message = useMessage()
const {hint:titleDrop, start:beginTitle, click:afterTitle} = useTitleDrag(model, () => controls.canEdit && !controls.pan && !gestures.active)
function navigate(to: Target) {
  if (controls.pan || gestures.active) return
  if (to.page && model.doc.pages?.some(page => page.id === to.page)) {
    if (quick.simple) quick.showPage(to.page)
    else model.switchPage(to.page)
    return
  }
  if (previewModule(to)) { session.showPreview(to); return }
  if (to.action) message.info('「' + actionLabels[to.action] + '」会在盒子里打开。设计器不会执行这个操作。')
}
const host = ref<HTMLElement>()
const plane = commands.canvas
const offset = reactive({x: 0, y: 0})
const scene = reactive({width: 0, height: 0})
const magnification = ref(0)
const panning = ref(false)
const nav = computed(() => model.doc.navigation)
// 自动重排页面优先在盒子常用的内容区尺寸上编辑，避免小窗口把菜单缩成无法点选的小字。
// 绝对定位和指定稿宽的作品始终保留作者坐标，观察尺寸不回写文件。
const standard = computed(() => quick.simple && model.page?.adapt !== 'scale' && model.page?.layout?.type !== 'free'
  && !model.page?.children?.some(n => n.frame?.position === 'absolute' && !n.frame.unit && !n.frame.anchorX)
  && (!model.page?.width || model.page.width === 1280) && (!model.page?.height || model.page.height === 760))
const width = computed(() => standard.value ? 1024 : (model.page?.width ?? 1280) + (nav.value
  ? ['left','right'].includes(nav.value.dock ?? 'left') ? nav.value.width ?? 180 : 0
  : (model.doc.pages?.length ?? 0) > 1 ? 164 : 0))
const height = computed(() => standard.value ? 768 : titleHeight(model.doc.titleBar) + (model.page?.height ?? 760) + (nav.value && ['top','bottom'].includes(nav.value.dock ?? 'left') ? nav.value.height ?? 58 : 0))
const fit = computed(() => clamp(Math.min((scene.width - (quick.simple ? 42 : 82)) / width.value, (scene.height - 86) / height.value), .04, 1.25))
const zoom = computed(() => magnification.value || fit.value)
const box = computed(() => ({
  width: width.value + 'px', height: height.value + 'px',
  left: (scene.width - width.value * zoom.value) / 2 + offset.x + 'px',
  top: (scene.height - height.value * zoom.value) / 2 + offset.y + 'px',
  transform: `scale(${zoom.value})`, '--studio-inverse': 1 / zoom.value,
}))
const tick = computed(() => Math.max(6, Math.round(24 * zoom.value)))
let observer: ResizeObserver | undefined
let stopPan: (() => void) | undefined
function fitView() {
  magnification.value = 0
  offset.x = offset.y = 0
}
function scale(step: number) {
  magnification.value = clamp(Math.round(zoom.value * step * 100) / 100, .04, 4)
}
function wheel(e: WheelEvent) {
  if (e.ctrlKey || e.metaKey || e.altKey) {
    e.preventDefault()
    scale(e.deltaY > 0 ? 1 / 1.12 : 1.12)
  }
}
function beginPan(e: PointerEvent) {
  if (!controls.pan && e.button !== 1) return
  e.stopPropagation()
  e.preventDefault()
  stopPan?.()
  panning.value = true
  const x = e.clientX - offset.x, y = e.clientY - offset.y
  function move(event: PointerEvent) { offset.x = event.clientX - x; offset.y = event.clientY - y }
  stopPan = () => {
    panning.value = false
    window.removeEventListener('pointermove', move)
    window.removeEventListener('pointerup', stopPan!)
    window.removeEventListener('blur', stopPan!)
    stopPan = undefined
  }
  window.addEventListener('pointermove', move)
  window.addEventListener('pointerup', stopPan)
  window.addEventListener('blur', stopPan)
}
function drop(e: DragEvent) {
  if (!controls.source) return
  e.preventDefault()
  const key = controls.source
  controls.source = ''
  if (e.target instanceof Element && e.target.closest('.theme-titlebar')) {
    model.openTitle()
    message.info('可在右侧添加顶部按钮。页面模块请拖到顶部栏下方。')
    return
  }
  if (key.startsWith('template:')) {
    const module = catalog.find(module => module.id === key.slice(9))
    if (module) model.insertTemplate(module)
  } else void insert(key,e)
}
onMounted(() => {
  observer = new ResizeObserver(([entry]) => {
    scene.width = entry.contentRect.width
    scene.height = entry.contentRect.height
  })
  if (host.value) observer.observe(host.value)
})
watch([() => model.current,() => quick.simple],fitView)
onBeforeUnmount(() => { observer?.disconnect(); stopPan?.() })
</script>

<template>
  <!-- ~ 撤销、手势工具、辅助线与画布缩放 -->
  <main class="canvas">
    <div class="studio-row canvas-tools">
      <button class="studio-ico" aria-label="撤销" title="撤销 (Ctrl + Z)" :disabled="!model.canUndo" @click="model.undo"><Undo2 :size="16" /></button>
      <button class="studio-ico" aria-label="重做" title="重做 (Ctrl + Y)" :disabled="!model.canRedo" @click="model.redo"><Redo2 :size="16" /></button>
      <template v-if="!quick.simple">
      <span class="studio-sep" />
      <button class="studio-ico" :class="{active: !controls.pan}" title="选择和移动 (V)" aria-label="选择" @click="controls.pan = false"><MousePointer2 :size="16" /></button>
      <button class="studio-ico" :class="{active: controls.pan}" title="平移画板 (H)" aria-label="平移画板" @click="controls.pan = true"><Hand :size="16" /></button>
      <span class="studio-sep" />
      <button class="studio-ico" :class="{active: gestures.snap}" title="吸附参考线（按住 Alt 暂停）" aria-label="吸附参考线" @click="gestures.snap = !gestures.snap"><Magnet :size="16" /></button>
      <button class="studio-ico" :class="{active: controls.guides}" aria-label="网格" title="画板网格" @click="controls.guides = !controls.guides"><Grid3X3 :size="16" /></button>
      </template>
      <template v-else>
        <span class="studio-sep" />
        <button class="studio-btn" :class="{active: controls.pan}" title="放大后可以拖动画布" @click="controls.pan = !controls.pan">
          <Hand :size="15" />{{ controls.pan ? '结束平移' : '平移' }}
        </button>
      </template>
      <span class="studio-grow" />
      <button class="studio-ico" aria-label="缩小" title="缩小" @click="scale(.8)"><Minus :size="15" /></button>
      <n-dropdown trigger="click" :options="[{label:'适应窗口',key:0}, ...[.25,.5,.75,1,1.5,2].map(k=>({label:Math.round(k*100) + '%',key:k}))]"
        @select="value => { fitView(); magnification = Number(value) }">
        <button class="studio-btn zoom studio-num" title="缩放比例">{{ Math.round(zoom * 100) }}% <ChevronDown :size="12" /></button>
      </n-dropdown>
      <button class="studio-ico" aria-label="放大" title="放大" @click="scale(1.25)"><Plus :size="15" /></button>
      <button class="studio-ico" aria-label="适应窗口" title="适应窗口" @click="fitView"><Maximize :size="15" /></button>
    </div>
    <div ref="host" class="workspace" :class="{'is-grid': !quick.simple && controls.guides, 'quick-view':quick.simple, pan: controls.pan, panning}"
      :style="{'--studio-dot': tick + 'px', backgroundPosition: offset.x+'px '+offset.y+'px'}"
      @wheel="wheel" @pointerdown.capture="beginPan" @pointerdown.self="model.select()">
      <div v-if="scene.width" class="caption studio-row" :style="{left:box.left, top:box.top, width: width*zoom + 'px'}">
        <span class="studio-truncate">{{ model.page?.title || '沿用官方页面' }}</span><span class="studio-grow" />
        <span v-if="!quick.simple" class="studio-num">{{ width }} × {{ height }}</span>
        <button v-else class="studio-btn canvas-edit" @click="quick.showPage()">页面设置</button>
      </div>
      <div ref="plane" data-design-plane class="artboard" :data-moving-to="gestures.over" :style="box" @dragover.prevent @drop="drop"
        @pointerdown.capture="beginTitle" @click.capture="afterTitle">
        <ThemeStage :key="session.fileId" :theme="model.doc" :media="{session: session.session}"
          :page-id="model.current" mode="design" :selected="model.selection"
          :version="session.library?.appVersion" :title-selection="model.inspector === 'titleBar' ? model.titleSelection : undefined"
          @title="model.openTitle"
          @target="navigate" @notice="message.warning($event)" @pointer="gestures.pointer" @empty="gestures.empty">
          <template #empty>
            <!-- ~ 空白页的编辑入口不进入预览，放入内容或选好背景后立即退场 -->
            <div v-if="quick.simple && !controls.pan && !hasPaint(model.page) && !hasPaint(model.doc) && zoom >= .25"
              class="blank-start" @pointerdown.stop>
              <strong>先放一个模块</strong>
              <div class="studio-row">
                <button class="studio-btn line" @click="quick.addModule('game.home')"><House :size="15" />游戏首页</button>
                <button class="studio-btn line" @click="quick.addModule('encyclopedia')"><BookOpen :size="15" />图鉴</button>
                <button class="studio-btn line" @click="quick.tab='modules'"><Plus :size="15" />更多模块</button>
              </div>
            </div>
          </template>
        </ThemeStage>
        <!-- ~ 只在拖动时标出摆放区和插入顺序，松手后恢复实际画面 -->
        <div v-if="titleDrop" class="title-drop" :style="{height:titleHeight(model.doc.titleBar)+'px'}">
          <template v-for="(label,zone) in titleZoneLabels" :key="zone">
            <span v-if="zone !== 'center' || titleDrop.split === 3" :class="{active:titleDrop.zone===zone}">{{ label }}</span>
          </template>
          <i :style="{left:titleDrop.left+'%'}" />
        </div>
      </div>
      <Teleport v-if="gestures.host" :to="gestures.host">
        <div v-if="gestures.guides.x != null" class="guide-line vertical" :style="{'--guide-at': gestures.guides.x + 'px'}" />
        <div v-if="gestures.guides.y != null" class="guide-line horizontal" :style="{'--guide-at': gestures.guides.y + 'px'}" />
        <div v-if="gestures.marquee" class="rubberband" :style="{left:gestures.marquee.x + 'px',top:gestures.marquee.y + 'px',
          width: gestures.marquee.width + 'px',height: gestures.marquee.height + 'px'}" />
      </Teleport>
    </div>
    <footer class="studio-row studio-muted">
      <span v-if="titleDrop" class="studio-truncate">{{ titleDrop.text }}　松开放置，按 Esc 取消</span>
      <span v-else-if="model.inspector === 'titleBar' && !controls.pan" class="studio-truncate">拖动标题或按钮换位置，点击修改样式</span>
      <span v-else-if="quick.simple" class="studio-truncate">{{ controls.pan ? '拖动画布查看细节，点「结束平移」继续编辑' : model.primary ? '在右侧修改，点页面设置返回' : '点击导航切换页面，点内容进行调整' }}</span>
      <span v-else-if="gestures.over" class="studio-truncate">松开移至{{ gestures.over === 'navigation' ? '导航栏' : '当前页面' }}，按住 Alt 保持原层级</span>
      <span v-else class="studio-truncate">{{ model.selection.length ? '已选 ' + model.selection.length + ' 个图层' :
        '点选或拖入控件，按住 Shift 多选' }}</span>
      <span class="studio-grow" /><span v-if="!quick.simple">{{ model.page?.adapt === 'scale' ? '等比缩放' : '自动重排' }}</span>
      <span v-else-if="quick.modules.some(n => !n.type.startsWith('game.home.'))">示例数据</span>
    </footer>
  </main>
</template>
<style scoped lang="scss">
.canvas { position: relative; min-width: 0; min-height: 0; display: flex; flex-direction: column; }
.canvas-tools { height: 45px; gap: 3px; padding: 0 10px; flex: none; border-bottom: 1px solid var(--studio-rule); }
.zoom { padding-inline: 5px !important; min-width: 62px; }
.workspace {
  flex: 1; position: relative; min-height: 0; overflow: hidden; background-color: color-mix(in srgb,var(--ds-bg-app) 95%,var(--ds-text-primary));
  &.is-grid { background-image: radial-gradient(var(--ds-border-default) .8px,transparent 1px); background-size: var(--studio-dot) var(--studio-dot); }
  &.pan, &.pan :deep(*) { cursor: grab !important; }
  &.panning, &.panning :deep(*) { cursor: grabbing !important; }
}
.artboard {
  position: absolute; transform-origin: left top; box-shadow: 0 8px 34px #0002,0 1px 6px #0001;
  outline: 1px solid var(--ds-border-default);
}
.title-drop {
  position:absolute; inset:0 0 auto; z-index:11; display:flex; pointer-events:none;
  span { flex:1; text-align:center; font-size:14px; color:var(--ds-text-secondary); transform:translateY(100%);
    height:100%; background:var(--studio-side); display:grid; place-items:center; border-top:1px solid var(--studio-rule); }
  span.active { color:var(--ds-brand-contrast-text); background:var(--ds-brand); }
  i { position:absolute; top:0; bottom:0; width:3px; background:#3785ed; box-shadow:0 0 0 1px #fff; }
}
.artboard :deep(.theme-titlebar :is(.top-part, .window-control-group, button)) { cursor:grab; touch-action:none; }
.caption { position: absolute; transform: translateY(-100%); padding-bottom: 8px; font-size: 12px; color: var(--ds-text-secondary); }
.caption .canvas-edit { font-size: 12px; padding: 2px 4px; min-height: 24px; }
.blank-start {
  position: absolute; left: 50%; top: 50%; transform: translate(-50%, -50%) scale(var(--studio-inverse));
  display: grid; justify-items: center; gap: 12px; font-size: 14px; white-space: nowrap;
  .studio-btn { background-color: var(--studio-side); }
}
.quick-view :deep(.grip.rotate) { display: none; }
.quick-view :deep(.is-pickable[style*="position: relative"]) { cursor: pointer; }
footer { min-height: 34px; padding: 0 14px; border-top: 1px solid var(--studio-faint); }
.guide-line, .rubberband { position: absolute; z-index: 100000; pointer-events: none; }
.guide-line {
  background: var(--studio-guide); --line-size: calc(var(--studio-inverse, 1) * 1px);
  --line-at: clamp(0px, var(--guide-at), 100% - var(--line-size));
  &.vertical { top: 0; bottom: 0; left: var(--line-at); width: var(--line-size); }
  &.horizontal { left: 0; right: 0; top: var(--line-at); height: var(--line-size); }
}
.rubberband { border: calc(var(--studio-inverse, 1) * 1px) solid var(--studio-guide); background: var(--studio-active); }
@media (max-width: 1120px) {
  .canvas-tools { gap: 1px; padding-inline: 5px; }
}
.artboard[data-moving-to='navigation'] :deep(.theme-nav),
.artboard[data-moving-to='page'] :deep(.theme-page) {
  outline: 3px solid var(--studio-guide); outline-offset: -3px;
  box-shadow: inset 0 0 0 10000px color-mix(in srgb,var(--studio-guide) 9%,transparent);
}
</style>

<script setup lang="ts">
import {computed, ref, watch} from 'vue'
import {X} from '@lucide/vue'
import {clamp} from '../../../packages/blueprint-builder/planet'
import {useBuilder} from '../../../composables/dysonSphere/useBlueprintBuilder'

// =============== 可拖动的游戏窗口 ===============
// 位置保存在当前窗口实例。按 HUD 比例把指针距离换算成逻辑像素，窗口超出画布时仅内容区滚动。
const {ui, cancel} = useBuilder()
const props = withDefaults(
  defineProps<{
    title: string
    width: number
    x?: number
    y?: number
    height?: number
    center?: boolean
    readable?: boolean
    avoidTarget?: boolean
    locked?: boolean
    dragBody?: boolean
    independent?: boolean
    flat?: boolean
    fit?: boolean
  }>(),
  {x: 114, y: 154, height: 0},
)
const emit = defineEmits<{dismiss: []; position: [point: {x: number; y: number}]}>()
const dx = ref(0),
  dy = ref(0)
// 无实录定高的设备按当前内容取高。测量内部自然流，外层只在可用高度不足时滚动。
const flow = ref<HTMLElement>()
const natural = ref(0)
watch(flow, (element, _, cleanup) => {
  if (!element) return
  const sync = () => {
    natural.value = Math.ceil(element.offsetHeight) + 53
  }
  const observer = new ResizeObserver(sync)
  observer.observe(element)
  sync()
  cleanup(() => observer.disconnect())
})
const frameSize = computed(() => {
  const w = Math.min(ui.width - 28, props.width)
  const maxH = ui.height - 34
  const h = props.fit
    ? Math.min(maxH, natural.value || props.height || 250)
    : props.height
      ? Math.min(maxH, props.height)
      : 0
  return {w, h, maxH}
})
// 宿主嵌入的竖长窗口不必把独立浮窗压缩到双窗的比例。使用同一 HUD 坐标系，仅放大可完整容纳的浮窗。
const factor = computed(() => {
  if (!props.center && !props.readable) return 1
  const {w, h} = frameSize.value
  if (w <= 0 || !h) return 1
  return Math.max(1, Math.min(0.9 / ui.scale, (ui.width - 28) / w, (ui.height - 34) / h))
})
// 端口窗口先让开被点击的建筑。窄分栏优先使用上、下留白，手动拖动后不随标签切换跳动。
const manual = ref<{x: number; y: number}>()
const home = computed(() => {
  if (manual.value) return manual.value
  const {w, h} = frameSize.value
  if (props.avoidTarget) {
    const width = w * factor.value,
      height = h * factor.value
    const freeX = Math.max(ui.anchorX, ui.width - ui.anchorX) - width
    const freeY = Math.max(ui.anchorY, ui.height - ui.anchorY) - height
    if (freeX < 185 && freeY > freeX + 40) {
      return {x: (ui.width - width) / 2, y: ui.anchorY >= ui.height / 2 ? 22 : ui.height - height - 22}
    }
    return {x: ui.anchorX > ui.width / 2 ? 26 : ui.width - width - 26, y: props.y}
  }
  return props.center
    ? {x: (ui.width - w * factor.value) / 2, y: (ui.height - (h || 520) * factor.value) / 2}
    : {x: props.x, y: props.y}
})
const position = computed(() => {
  const {w, h, maxH} = frameSize.value
  const {x, y} = home.value
  return {
    transformOrigin: '0 0',
    transform: factor.value === 1 ? undefined : 'scale(' + factor.value + ')',
    width: w + 'px',
    height: h ? h + 'px' : 'auto',
    maxHeight: maxH + 'px',
    left: clamp(x + dx.value, 10, ui.width - w * factor.value - 10) + 'px',
    top: clamp(y + dy.value, 12, Math.max(12, ui.height - (h || 130) * factor.value - 12)) + 'px',
  }
})
// 父窗口移动、受视口限制或改变高度时，使用画布内的实际位置定位物品和配方弹窗。
watch(
  position,
  ({left, top}) => {
    emit('position', {x: parseFloat(left), y: parseFloat(top)})
  },
  {immediate: true},
)
// =============== 窗口轮廓 ===============
// 标题肩线和四角按逻辑像素绘制。保留中间透光区域，窄窗收短肩线，为关闭按钮留出空间。
const tabRight = computed(() => Math.min(118, Math.max(80, frameSize.value.w - 126)))
const frameSvg = computed(() => {
  const {w, h} = frameSize.value
  if (!h) return null
  const t = tabRight.value,
    cut = props.flat ? 8 : 19
  const head = props.flat ? 'L ' + (w - 6) + ' 0.6' : `L ${t} 0.6 L ${t + 30} 13 L ${w - 5} 13`
  const shoulder = props.flat ? 0 : 13
  const outline = `M ${cut} 0.6 ${head} L ${w - 0.6} ${shoulder + 5} V ${h - 10} L ${w - 10} ${h - 0.6} H 4 L 0.6 ${h - 4} V ${cut} Z`
  const corners = `M .9 ${cut + 12} V ${cut} L ${cut} .9 H ${cut + 14} M .9 ${h - 14} V ${h - 4} L4 ${h - 0.9} H15 M ${w - 28} ${h - 0.9} H ${w - 13} L ${w - 10} ${h - 4} H ${w - 5} L ${w - 0.9} ${h - 9} V ${h - 19}`
  const edge = props.flat ? `M ${w - 15} .9 H ${w - 0.9} V 21` : `M ${w - 17} 13 H ${w - 5} L ${w - 0.9} 18 V 27`
  return {w, h, outline, corners, edge}
})
const skinStyle = computed(() => ({
  clipPath: props.flat
    ? 'polygon(0 8px, 8px 0, 100% 0, 100% 100%,0 100%)'
    : `polygon(0 19px, 19px 0, ${tabRight.value}px 0, ${tabRight.value + 30}px 13px, calc(100% - 5px) 13px, 100% 18px, 100% calc(100% - 10px), calc(100% - 10px) 100%, 4px 100%, 0 calc(100% - 4px))`,
}))
let drag: {x: number; y: number; id: number; left: number; top: number} | undefined
function start(e: PointerEvent) {
  const target = e.target as Element
  if (
    e.button ||
    drag ||
    !e.isPrimary ||
    props.locked ||
    target.closest('button,input,select,textarea,a,label,[role="button"],[draggable="true"]')
  )
    return
  if (!target.closest('.bp-header') && (!props.dragBody || e.pointerType === 'touch')) return
  // 滚动条和内容控件保留各自的原生交互。拖到边界后再抓取，从裁剪后的实际坐标开始。
  if (target instanceof HTMLElement && target.scrollHeight > target.clientHeight && e.offsetX >= target.clientWidth)
    return
  const frame = e.currentTarget as HTMLElement
  frame.setPointerCapture(e.pointerId)
  drag = {
    x: e.clientX,
    y: e.clientY,
    id: e.pointerId,
    left: parseFloat(position.value.left) - home.value.x,
    top: parseFloat(position.value.top) - home.value.y,
  }
}
function move(e: PointerEvent) {
  if (!drag || drag.id !== e.pointerId) return
  if (!manual.value && !props.center) manual.value = home.value
  dx.value = drag.left + (e.clientX - drag.x) / ui.scale
  dy.value = drag.top + (e.clientY - drag.y) / ui.scale
}
function stop(e: PointerEvent) {
  if (drag?.id === e.pointerId) drag = undefined
}
function close() {
  emit('dismiss')
  if (!props.independent) cancel()
}
watch(
  () => props.title,
  () => {
    manual.value = undefined
    dx.value = 0
    dy.value = 0
  },
)
</script>

<template>
  <!-- ~ 戴森球风格透明斜角窗口 -->
  <!-- * 说明：共用标题与角标，配方小窗使用平顶轮廓 -->
  <!-- * 依赖：视口逻辑尺寸与当前窗口大小 -->
  <!-- * 边界：拖动限定在当前画布内，独立窗口只关闭自身 -->
  <!-- * 交互：拖动标题栏或生产面板空白处，点右上角关闭。控件与滚动条单独处理输入 -->
  <section
    class="bp-window"
    :class="{'flat-window': flat, 'compact-window': ui.width * ui.scale < 840 || ui.height * ui.scale < 620}"
    :style="position"
    role="dialog"
    :aria-label="title"
    @contextmenu.prevent.stop="close"
    @pointerdown="start"
    @pointermove="move"
    @pointerup="stop"
    @pointercancel="stop"
    @lostpointercapture="stop"
  >
    <div class="bp-skin" :style="skinStyle"></div>
    <svg
      v-if="frameSvg"
      class="bp-frame-svg"
      :viewBox="`0 0 ${frameSvg.w} ${frameSvg.h}`"
      preserveAspectRatio="none"
      aria-hidden="true"
    >
      <path :d="frameSvg.outline" fill="none" stroke="rgba(174,216,224,.14)" stroke-width=".85" />
      <path :d="frameSvg.corners" fill="none" stroke="#cbf8ff" stroke-width="1.55" />
      <path v-if="frameSvg.edge" :d="frameSvg.edge" fill="none" stroke="#cbf8ff" stroke-width="1.5" />
    </svg>
    <div v-else class="bp-corners"></div>
    <div class="bp-header">
      <h2>{{ title }}</h2>
      <div class="window-tools">
        <slot name="tools" />
        <button class="bp-close-btn" title="关闭　Esc" aria-label="关闭" @click="close">
          <X :size="14" :stroke-width="2.6" />
        </button>
      </div>
    </div>
    <div class="bp-window-body">
      <div v-if="fit" ref="flow" style="display: flow-root"><slot /></div>
      <slot v-else />
    </div>
  </section>
</template>

<style lang="scss">
.builder-viewport {
  .bp-window {
    pointer-events: auto;
    position: absolute;
    z-index: 22;
    isolation: isolate;
    color: var(--bp-ink);
    font-size: 13px;
    font-weight: 500;
    display: flex;
    flex-direction: column;
    padding: 0 18px 15px;
    text-shadow: 0 1px 3px rgb(0 0 0 / 0.78);
    font-variant-numeric: tabular-nums;
    --line: rgb(198 226 240 / 0.17);
    &:focus-within {
      z-index: 23;
    }
  }
  .bp-skin {
    position: absolute;
    inset: 0;
    z-index: -1;
    pointer-events: none;
    background: linear-gradient(153deg, rgb(2 6 13 / 0.87), rgb(14 22 40 / 0.81) 60%, rgb(20 30 50 / 0.86));
    // 由构建工具补兼容前缀。末尾再写一条前缀样式会使压缩器丢掉标准属性。
    backdrop-filter: blur(10px) saturate(0.92);
  }
  // 窄窗口下设备面板与工具栏可能重叠。在未绘制背景模糊的 WebView 中也维持读数对比度。
  .compact-window .bp-skin {
    background: linear-gradient(151deg, rgb(2 7 15 / 0.88), rgb(16 26 43 / 0.92) 70%, rgb(17 29 48 / 0.96));
  }
  @media (prefers-reduced-transparency: reduce) {
    .bp-window .bp-skin {
      background: linear-gradient(150deg, #08121f, #132238);
      backdrop-filter: none;
    }
  }
  .bp-frame-svg,
  .bp-corners {
    position: absolute;
    inset: 0;
    height: 100%;
    width: 100%;
    pointer-events: none;
    z-index: 3;
  }
  .bp-corners {
    border: 1px solid var(--line);
  }
  .bp-header {
    height: 36px;
    flex: none;
    display: flex;
    align-items: center;
    justify-content: space-between;
    cursor: move;
    touch-action: none;
    position: relative;
    z-index: 5;
    h2 {
      margin: 0;
      padding: 3px 0 0 2px;
      font: 700 14px/22px var(--ds-font-ui);
      letter-spacing: 0;
      color: #fff;
      text-shadow:
        0 1px 3px #060b11,
        0 0 5px rgb(213 234 246 / 0.23);
    }
  }
  .window-tools {
    position: absolute;
    right: -4px;
    top: 3px;
    display: flex;
    align-items: center;
    gap: 0;
    height: 22px;
    padding-inline: 6px;
    --handle: polygon(9px 0, calc(100% - 8px) 0, 100% 50%, calc(100% - 8px) 100%, 9px 100%, 0 50%);
    &::before,
    &::after {
      content: '';
      position: absolute;
      pointer-events: none;
      clip-path: var(--handle);
    }
    &::before {
      inset: 0;
      z-index: -2;
      background: linear-gradient(180deg, #d1feff 8%, #8fbecb 42%, rgb(114 185 204 / 0.41));
    }
    &::after {
      inset: 1.3px;
      z-index: -1;
      background: #1b3945;
      clip-path: polygon(8px 0, calc(100% - 7px) 0, 100% 50%, calc(100% - 7px) 100%, 8px 100%, 0 50%);
    }
    > button {
      height: 20px;
      width: 20px;
      display: grid;
      place-items: center;
      color: #ecfdff;
      &:hover,
      &[aria-expanded='true'],
      &[aria-pressed='true'] {
        color: white;
        background: rgb(106 218 240 / 0.28);
      }
    }
    > button.bp-close-btn:hover {
      background: rgb(255 90 60 / 0.54);
    }
  }
  // 建造器扩展操作在靠近标题栏或使用键盘时出现，关闭按钮和游戏面板保持原位。
  .entity-frame,
  .connection-frame {
    .bp-tool-trigger,
    .bp-reopen,
    &.connection-frame .bp-view-trigger {
      position: absolute;
      top: 1px;
      left: -19px;
      color: #e2faff;
      background: rgb(12 36 46 / 0.68);
      border: 1px solid #bbf4ff91;
      clip-path: polygon(0 5px, 5px 0, 100% 0, 100% calc(100% - 5px), calc(100% - 5px) 100%, 0 100%);
    }
    .bp-reopen,
    &.connection-frame .bp-view-trigger {
      left: -40px;
    }
    .bp-header:not(:hover):not(:focus-within) {
      .bp-tool-trigger:not([aria-expanded='true']) {
        opacity: 0;
      }
    }
    .window-tools {
      top: 2px;
    }
  }
  .connection-frame .bp-header:not(:hover):not(:focus-within) .bp-view-trigger:not([aria-expanded='true']) {
    opacity: 0;
  }
  @media (hover: none) {
    .bp-header .window-tools > button {
      opacity: 1 !important;
    }
  }
  .pack-window {
    &.cover-pack {
      z-index: 24;
    }
    .bp-header {
      height: 34px;
    }
    .window-tools {
      right: -6px;
      button {
        width: 21px;
      }
    }
  }
  .power-frame .bp-header {
    height: 29px;
    h2 {
      padding-top: 7px;
    }
  }
  .connection-frame .bp-header h2 {
    font-size: 12px;
    margin-left: -4px;
  }
  .flat-window {
    padding-inline: 14px;
    .bp-skin {
      background: linear-gradient(158deg, rgb(18 20 31 / 0.52), rgb(40 39 47 / 0.43) 52%, rgb(31 34 41 / 0.56));
    }
    .bp-header {
      height: 31px;
      h2 {
        font-size: 12.5px;
        padding-left: 0;
      }
    }
    .window-tools {
      top: 6px;
      right: -2px;
      padding: 0;
    }
    .window-tools::before,
    .window-tools::after {
      display: none;
    }
  }
  .bp-window-body {
    position: relative;
    flex: 1;
    min-height: 0;
    overflow: auto;
    overscroll-behavior: contain;
    scrollbar-width: thin;
    scrollbar-color: #4987ab rgb(8 18 32 / 0.45);
    padding: 0;
  }
  .bp-window-body::-webkit-scrollbar {
    width: 6px;
    height: 6px;
  }
  .bp-window-body::-webkit-scrollbar-track {
    background: rgb(6 14 26 / 0.45);
  }
  .bp-window-body::-webkit-scrollbar-thumb {
    background: linear-gradient(180deg, #59aad1, #38779c);
    border-radius: 1px;
  }
  .bp-title {
    font-size: 13px;
    font-weight: 650;
    color: #e9f9ff;
    display: flex;
    align-items: center;
    gap: 7px;
    margin: 11px 0 7px;
    padding-left: 8px;
    border-left: 2px solid var(--bp-cyan);
    letter-spacing: 0.02em;
  }
  .bp-caption {
    font-size: 11px;
    color: #a8c4d9;
    line-height: 1.55;
    margin: 5px 0;
  }
  .bp-line {
    display: flex;
    align-items: center;
    gap: 7px;
    flex-wrap: wrap;
    margin: 6px 0;
  }
  .bp-tabs {
    display: flex;
    gap: 3px;
    align-items: center;
    border-bottom: 1px solid var(--line);
    margin: 5px 0 10px;
    flex-wrap: wrap;
    button {
      position: relative;
      padding: 5px 11px;
      border-bottom: 2px solid transparent;
      color: #9ab7cc;
      font-size: 12.5px;
      font-weight: 550;
      white-space: nowrap;
      transition:
        color 0.12s,
        background 0.12s,
        border-color 0.12s;
    }
    button:hover {
      color: #e4f9ff;
      background: linear-gradient(180deg, transparent, rgb(70 184 232 / 0.14));
    }
    button.on {
      border-bottom-color: #e6f8ff;
      color: #ffffff;
      font-weight: 650;
      background: linear-gradient(180deg, transparent, rgb(175 221 235 / 0.12));
    }
  }
  .bp-button {
    display: inline-flex;
    justify-content: center;
    align-items: center;
    gap: 5px;
    min-height: 25px;
    padding: 3px 11px;
    background: linear-gradient(180deg, rgb(44 79 104 / 0.78), rgb(27 52 74 / 0.84));
    color: #e8f8ff;
    font-weight: 550;
    font-size: 12px;
    border: 1px solid rgb(173 225 240 / 0.15);
    border-radius: 2px;
    white-space: nowrap;
    transition:
      background 0.12s,
      border-color 0.12s,
      box-shadow 0.12s;
    &.primary,
    &.on {
      background: linear-gradient(180deg, rgb(42 146 186 / 0.92), rgb(25 104 142 / 0.95));
      border-color: rgb(134 236 255 / 0.68);
      color: #ffffff;
      box-shadow:
        inset 0 1px 0 rgb(206 250 255 / 0.3),
        0 0 8px rgb(54 196 244 / 0.24);
    }
    &.warm {
      background: linear-gradient(180deg, rgb(186 112 44 / 0.9), rgb(138 74 26 / 0.94));
      border-color: rgb(255 204 128 / 0.64);
      color: #fff3da;
    }
    &.danger {
      background: linear-gradient(180deg, rgb(164 60 66 / 0.88), rgb(118 38 44 / 0.92));
      border-color: rgb(255 138 128 / 0.62);
      color: #ffe8e6;
    }
    &:hover:not(:disabled) {
      background: linear-gradient(180deg, rgb(52 158 198 / 0.92), rgb(30 112 150 / 0.95));
      border-color: #9af4ff;
      box-shadow:
        inset 0 0 10px rgb(120 240 255 / 0.34),
        0 0 8px rgb(68 214 255 / 0.28);
      color: #ffffff;
    }
    &:active:not(:disabled) {
      translate: 0 1px;
    }
  }
  .bp-field,
  .bp-window input:not([type='range'], [type='checkbox']),
  .bp-window select,
  .bp-window textarea {
    background: rgb(4 12 24 / 0.84);
    color: #e4f8ff;
    border: 1px solid rgb(104 166 204 / 0.44);
    outline: none;
    font: inherit;
    font-size: 12px;
    padding: 5px 8px;
    user-select: text;
    min-width: 0;
    border-radius: 1px;
    box-shadow: inset 0 1px 4px rgb(0 4 12 / 0.55);
    &:focus {
      border-color: #7eeeff;
      box-shadow:
        inset 0 1px 4px rgb(0 4 12 / 0.55),
        0 0 8px rgb(92 224 255 / 0.32);
    }
    &::placeholder {
      color: #7390a8;
    }
  }
  .bp-window input[type='number'] {
    width: 85px;
    font-family: var(--ds-font-display);
  }
  .bp-window option {
    background: #0a182b;
    color: #eaf7ff;
  }
  .bp-window input[type='checkbox'] {
    appearance: none;
    width: 12px;
    height: 12px;
    flex: none;
    margin: 0;
    position: relative;
    cursor: pointer;
    background: rgb(5 14 27 / 0.88);
    border: 1px solid rgb(118 192 228 / 0.56);
    box-shadow: inset 0 1px 3px rgb(0 5 14 / 0.65);
    transition:
      border-color 0.12s,
      background 0.12s,
      box-shadow 0.12s;
    &:hover {
      border-color: #8ef2ff;
    }
    &:checked {
      border-color: #e1e9ee;
      background: rgb(238 245 246 / 0.85);
    }
    &:checked::after {
      content: '';
      position: absolute;
      left: 3px;
      top: -1px;
      width: 5px;
      height: 9px;
      border: solid #18303b;
      border-width: 0 1.8px 1.8px 0;
      transform: rotate(42deg);
    }
    &:disabled {
      opacity: 0.45;
      cursor: default;
    }
  }
  .bp-window input[type='range'] {
    accent-color: #82f0ff;
    height: 11px;
    min-width: 20px;
    cursor: pointer;
    width: 100%;
    margin: 0;
  }
  .bp-window label {
    display: inline-flex;
    gap: 6px;
    align-items: center;
  }
  .bp-cyan {
    color: var(--bp-cyan);
  }
  .bp-warm {
    color: var(--bp-gold);
  }
  .bp-dim {
    color: var(--bp-dim);
  }
  .bp-right {
    margin-left: auto;
  }
  .bp-warn {
    color: var(--bp-warn);
    text-shadow: 0 0 8px rgb(255 88 58 / 0.42);
  }
  .bp-well {
    background: linear-gradient(180deg, rgb(4 12 24 / 0.78), rgb(6 16 30 / 0.72));
    box-shadow: inset 0 1px 6px rgb(0 4 12 / 0.55);
    border: 1px solid rgb(116 202 238 / 0.22);
    border-left: 2px solid rgb(104 218 250 / 0.45);
    padding: 8px 10px;
  }
}
</style>

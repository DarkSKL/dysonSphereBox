<script setup lang="ts">
import {computed, onBeforeUnmount, onDeactivated, ref, watch} from 'vue'
import FilesWindow from './files-window.vue'
import StatsWindow from './stats-window.vue'
import NavigatorWindow from './navigator-window.vue'
import OptionsWindow from './options-window.vue'
import EntityWindow from './entity-window.vue'
import ItemCard from './item-card.vue'
import ItemPicker from './item-picker.vue'
import BuilderHud from './builder-hud.vue'
import {itemAtlas} from '../../../packages/blueprint-builder/resource'
import {useBuilderApi} from '../../../packages/blueprint-builder/api/controller'
import {useBlueprintBuilder} from '../../../composables/dysonSphere/useBlueprintBuilder'
import type {BuilderHostHooks} from '../../../composables/dysonSphere/useBuilderLibrary'

// =============== 独立球面编辑视图 ===============
// 说明：工作区内保留盒子导航和页面缓存，沉浸显示复用同一画布，不重复创建 GPU 上下文。
// 边界：桌面宿主能力通过可选 host 钩子注入，独立预览构建零额外耦合。
const props = defineProps<{immersive?: boolean; standalone?: boolean; isolated?: boolean; host?: BuilderHostHooks}>()
const atlasStyle = {'--bp-item-atlas': 'url("' + itemAtlas + '")'}
const canvas = ref<HTMLCanvasElement>()
const viewport = ref<HTMLElement>()
const dragActive = ref(false)
let cancelDropClaim: (() => void) | null = null
const state = useBlueprintBuilder(
  {canvas, viewport},
  !!props.immersive,
  !!props.standalone,
  props.host,
  !!props.isolated,
)
const {ui, hud, tool, file, picker, message, options} = state
const api = useBuilderApi(state)
const scale = computed(() => ({width: ui.width + 'px', height: ui.height + 'px', transform: 'scale(' + ui.scale + ')'}))

watch(
  () => props.immersive,
  (next) => {
    if (next) ui.immersive = true
  },
)

function hasExternalFiles(e: DragEvent): boolean {
  return Array.from(e.dataTransfer?.types ?? []).includes('Files')
}
function dragOver(e: DragEvent) {
  if (!hasExternalFiles(e)) return
  e.preventDefault()
  if (ui.ready) dragActive.value = true
}
function dragLeave(e: DragEvent) {
  const current = e.currentTarget as HTMLElement | null
  const related = e.relatedTarget as Node | null
  if (!related || (current && !current.contains(related))) dragActive.value = false
}
// 说明：故意不调用 stopPropagation，便于 Wails 窗口级 drop 监听协同解析系统拖入，同时优先读取 File 内容。
function drop(e: DragEvent) {
  dragActive.value = false
  if (!hasExternalFiles(e)) return
  e.preventDefault()
  if (!ui.ready) return
  if (props.host?.claimFileDrop) {
    cancelDropClaim?.()
    cancelDropClaim = props.host.claimFileDrop(e, (fileData, paths) => {
      cancelDropClaim = null
      if (fileData) {
        void file.importFile(fileData)
        return
      }
      if (paths?.length) {
        message('桌面拖入未附带文件内容，请通过「蓝图管理 → 导入蓝图」选择文件', true)
      }
    })
    return
  }
  const fileData = e.dataTransfer?.files[0]
  if (fileData) void file.importFile(fileData)
}

function clearDropState() {
  dragActive.value = false
  cancelDropClaim?.()
  cancelDropClaim = null
}
onDeactivated(clearDropState)
onBeforeUnmount(clearDropState)

defineExpose({
  api,
  ready: computed(() => ui.ready),
  active: computed(() => ui.active),
  openExternalCode: file.openExternalCode,
  openBoxBlueprint: file.openBoxBlueprint,
  exitImmersive: () => {
    ui.immersive = false
  },
  notify: message,
})
</script>

<template>
  <!-- ~ 蓝图建造工作区 -->
  <!-- * 说明：中央星球和工具栏共用缩放基准，视口调整不会改变鼠标球面射线 -->
  <!-- * 交互：按住右键平移，中键旋转，短按右键按层取消，拖入工程或蓝图文本文件可直接打开 -->
  <!-- * 边界：KeepAlive 不活跃时隐藏独占窗口，渲染循环和快捷键同步暂停 -->
  <div class="builder-host">
    <Teleport to="body" :disabled="!ui.immersive">
      <main
        v-show="ui.active"
        ref="viewport"
        class="builder-viewport"
        :style="atlasStyle"
        :class="{immersive: ui.immersive, 'is-drag-over': dragActive, 'no-ui-motion': !options.uiAnimations}"
        @dragover="dragOver"
        @dragleave="dragLeave"
        @drop="drop"
        @contextmenu.prevent
      >
        <canvas
          ref="canvas"
          class="builder-world"
          tabindex="0"
          aria-label="球面蓝图建造画布"
          :class="{aiming: hud.pointer && tool.item && hud.hint, handle: tool.mode === 'box'}"
        ></canvas>
        <div class="vignette"></div>
        <div v-if="ui.ready" class="builder-ui" :style="scale">
          <BuilderHud />
          <!-- ~ 窗口层 -->
          <!-- * 依赖：所有面板通过同一份工程和事务操作设备 -->
          <EntityWindow v-if="ui.panel === 'entity' || ui.panel === 'inventory'" />
          <div
            v-else-if="ui.panel !== 'none'"
            class="bp-modal-layer"
            @pointerdown.self="ui.panel = 'none'"
            @contextmenu.prevent.self="ui.panel = 'none'"
          >
            <FilesWindow v-if="ui.panel === 'file'" />
            <StatsWindow v-else-if="ui.panel === 'stats'" />
            <NavigatorWindow v-else-if="ui.panel === 'planet' || ui.panel === 'find'" />
            <OptionsWindow v-else-if="ui.panel === 'help' || ui.panel === 'options'" />
          </div>
          <ItemPicker v-if="picker" />
          <ItemCard />
          <div
            v-if="ui.message"
            class="bp-notice"
            :class="{bad: ui.bad, raised: ui.panel !== 'none' || !!picker}"
            role="status"
          >
            {{ ui.message }}
          </div>
          <div v-if="dragActive" class="bp-drop-banner" aria-live="polite">
            释放文件以导入蓝图 .txt 或工程文件（.dsbox.json / .gz）
          </div>
          <div v-if="file.busy.value" class="bp-loading">正在处理蓝图…</div>
        </div>
        <div v-else class="bp-loading">
          <strong>{{ ui.error ? '星球初始化失败' : '正在载入蓝图星球' }}</strong>
          <span>{{ ui.error || '准备建筑原型与球面网格…' }}</span>
          <button v-if="ui.error" @click="ui.immersive = false">返回盒子</button>
        </div>
      </main>
    </Teleport>
  </div>
</template>

<style lang="scss">
.builder-host {
  position: absolute;
  inset: 0;
  isolation: isolate;
  width: 100%;
  height: 100%;
  min-height: 0;
  overflow: hidden;
  overflow: clip;
}
.builder-viewport {
  // =============== 戴森球计划 HUD 色彩令牌 ===============
  // 说明：统一工作区与所有浮窗的深空冷钢玻璃、电弧青与能量琥珀色阶。
  --bp-ink: #eaf6ff;
  --bp-cyan: #6be8ff;
  --bp-cyan-strong: #9ef5ff;
  --bp-dim: #97b2c8;
  --bp-gold: #ffbe63;
  --bp-warn: #ff7362;
  --bp-ok: #5af0b4;
  --bp-glass: rgb(11 21 35 / 0.89);
  --bp-glass-deep: rgb(6 13 24 / 0.94);
  --bp-well: rgb(4 11 22 / 0.72);
  --bp-border: rgb(112 198 236 / 0.3);
  --bp-border-hi: rgb(150 236 255 / 0.74);
  position: absolute;
  inset: 0;
  overflow: hidden;
  overflow: clip;
  background: #030a1a;
  color: var(--bp-ink);
  user-select: none;
  isolation: isolate;
  font-family: var(--ds-font-ui, 'Source Han Sans SC', sans-serif);
  font-size: 14px;
  font-weight: 500;
  line-height: 1.42;
  &.immersive {
    position: fixed;
    inset: 0;
    z-index: 1800;
    width: 100vw;
    height: 100vh;
  }
  &.is-drag-over::after {
    content: '';
    position: absolute;
    inset: 10px;
    border: 1.5px dashed rgb(118 232 255 / 0.82);
    background: rgb(10 46 72 / 0.22);
    box-shadow: inset 0 0 36px rgb(74 214 255 / 0.2);
    pointer-events: none;
    z-index: 112;
  }
  .builder-world {
    display: block;
    width: 100%;
    height: 100%;
    outline: none;
    touch-action: none;
    cursor: default;
  }
  .builder-world.aiming {
    cursor: none;
  }
  .builder-world.handle {
    cursor: crosshair;
  }
  .vignette {
    pointer-events: none;
    position: absolute;
    inset: 0;
    background: radial-gradient(
      ellipse 80% 86% at 50% 49%,
      transparent 34%,
      rgb(6 28 58 / 0.08) 58%,
      rgb(2 8 28 / 0.5) 99%
    );
  }
  .builder-ui {
    position: absolute;
    overflow: hidden;
    overflow: clip;
    inset: 0;
    transform-origin: 0 0;
    pointer-events: none;
  }
  .bp-modal-layer {
    position: absolute;
    inset: 0;
    z-index: 48;
    pointer-events: auto;
    background: rgb(2 9 22 / 0.34);
  }
  .bp-drop-banner {
    position: absolute;
    z-index: 114;
    left: 50%;
    bottom: 14%;
    transform: translateX(-50%);
    padding: 10px 28px;
    border: 1px solid rgb(124 232 255 / 0.72);
    background: linear-gradient(180deg, rgb(10 34 54 / 0.94), rgb(6 22 38 / 0.94));
    clip-path: polygon(10px 0, 100% 0, 100% calc(100% - 10px), calc(100% - 10px) 100%, 0 100%, 0 10px);
    color: #defcff;
    text-shadow: 0 0 10px rgb(76 232 255 / 0.55);
    box-shadow: 0 8px 28px rgb(0 8 20 / 0.65);
    pointer-events: none;
    white-space: nowrap;
  }
  .bp-notice {
    position: absolute;
    z-index: 115;
    top: 19%;
    left: 50%;
    transform: translateX(-50%);
    width: max-content;
    max-width: 65%;
    background: linear-gradient(90deg, transparent, rgb(9 31 48 / 0.9) 12%, rgb(9 31 48 / 0.9) 88%, transparent);
    padding: 9px 54px;
    text-align: center;
    color: #cffaff;
    font-weight: 600;
    letter-spacing: 0.02em;
    text-shadow: 0 0 12px rgb(92 242 255 / 0.65);
    pointer-events: none;
    &::before,
    &::after {
      content: '';
      position: absolute;
      left: 8%;
      right: 8%;
      height: 1px;
      background: linear-gradient(
        90deg,
        transparent,
        rgb(110 232 255 / 0.75) 22%,
        rgb(110 232 255 / 0.75) 78%,
        transparent
      );
    }
    &::before {
      top: 0;
    }
    &::after {
      bottom: 0;
    }
    &.raised {
      top: 4%;
      max-width: 58%;
    }
    &.bad {
      background: linear-gradient(90deg, transparent, rgb(48 16 20 / 0.92) 12%, rgb(48 16 20 / 0.92) 88%, transparent);
      color: #ffcab5;
      text-shadow: 0 0 10px rgb(255 82 54 / 0.65);
      &::before,
      &::after {
        background: linear-gradient(
          90deg,
          transparent,
          rgb(255 112 88 / 0.8) 22%,
          rgb(255 112 88 / 0.8) 78%,
          transparent
        );
      }
    }
  }
  .bp-loading {
    position: absolute;
    inset: 0;
    display: flex;
    flex-direction: column;
    justify-content: center;
    align-items: center;
    gap: 14px;
    z-index: 120;
    background: radial-gradient(circle at 50% 45%, rgb(15 44 68 / 0.76), rgb(2 10 26 / 0.88));
    backdrop-filter: blur(8px);
    color: #c5f3ff;
    pointer-events: auto;
    strong {
      font-size: 20px;
      letter-spacing: 0.06em;
      text-shadow: 0 0 14px rgb(96 226 255 / 0.55);
    }
    span {
      max-width: 630px;
      white-space: normal;
      color: var(--bp-dim);
      font-size: 13px;
    }
    button {
      padding: 6px 18px;
      background: linear-gradient(180deg, rgb(34 114 148 / 0.9), rgb(20 76 106 / 0.92));
      border: 1px solid rgb(124 226 255 / 0.55);
      clip-path: polygon(6px 0, 100% 0, 100% calc(100% - 6px), calc(100% - 6px) 100%, 0 100%, 0 6px);
      color: #f4fdff;
    }
  }
}
// 开窗只做短淡入。避免改变实际位置，保证拖拽、拾取和窄屏缩放期间的命中区域一致。
@keyframes bp-show-window {
  from {
    opacity: 0.68;
  }
  to {
    opacity: 1;
  }
}
.builder-viewport {
  .bp-window {
    animation: bp-show-window 120ms ease-out;
  }
  &.no-ui-motion {
    *,
    *::before,
    *::after {
      animation: none !important;
      transition: none !important;
    }
  }
}
:where(.builder-viewport) {
  *,
  *::after,
  *::before {
    box-sizing: border-box;
  }
  button {
    appearance: none;
    color: inherit;
    background: none;
    border: 0;
    padding: 0;
    font: inherit;
    line-height: inherit;
    cursor: pointer;
  }
  button:disabled {
    cursor: default;
    opacity: 0.45;
  }
  button:focus-visible {
    outline: 1px solid #7ee9ff;
    outline-offset: 2px;
  }
  svg {
    display: block;
    flex: none;
  }
}
</style>

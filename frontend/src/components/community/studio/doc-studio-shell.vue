<script setup lang="ts">
import {
  AlertCircle,
  ChevronsLeft,
  ChevronsRight,
  Columns2,
  ImagePlus,
  ListTree,
  Maximize2,
  PanelRight,
  X,
} from '@lucide/vue'
import {computed, onBeforeUnmount, onMounted, ref} from 'vue'
import type {DocWidthMode} from '../../forum/forum-editor-types'

// =============== 社区创作工作台共用三栏文档编辑壳 ===============
// 说明：统一承接论坛帖子（文档）与 5 类社区资源的宽屏三栏创作布局（顶栏控制 + 居中工具条 + 左可折叠大纲/插图栏
//       + 居中无框纸面画布 + 右可折叠发布设置检查器 + 底部静默状态条），保证跨类型创作体验与昼夜质感完全一致。
// 交互：窄容器下右侧检查器自动切换为抽屉浮层并带遮罩；左侧大纲展开时自动平滑推开居中画布不遮挡正文；
//       内置图片拖入视觉提示层，并通过 defineExpose 向业务适配层暴露画布与滚动容器引用以挂载划词/表格悬浮条。
// 边界：不持有任何具体业务表单、TipTap 实例或网络请求；所有业务工具与检查器均通过具名插槽注入。

const props = withDefaults(defineProps<{
  readonly widthMode: DocWidthMode
  readonly leftOpen: boolean
  readonly rightOpen: boolean
  readonly inspectorTitle?: string
  readonly renderInspectorFrame?: boolean
  readonly hasLeftAlert?: boolean
  readonly hasRightAlert?: boolean
  readonly isDragOver?: boolean
  readonly isDragLimit?: boolean
  readonly dragTitle?: string
  readonly dragSubtitle?: string
  readonly overlayBreakpoint?: number
  readonly hideTopbar?: boolean
  readonly teleportActive?: boolean
  readonly actionsTeleportTarget?: string | HTMLElement | null
}>(), {
  inspectorTitle: '发布设置',
  renderInspectorFrame: true,
  hasLeftAlert: false,
  hasRightAlert: false,
  isDragOver: false,
  isDragLimit: false,
  dragTitle: '松开将图片插入正文',
  dragSubtitle: '',
  overlayBreakpoint: 1120,
  hideTopbar: false,
  teleportActive: false,
  actionsTeleportTarget: null,
})

const emit = defineEmits<{
  (event: 'update:widthMode', mode: DocWidthMode): void
  (event: 'update:leftOpen', open: boolean): void
  (event: 'update:rightOpen', open: boolean): void
  (event: 'studio-width-change', width: number): void
  (event: 'canvas-scroll', payload: Event): void
  (event: 'canvas-dragenter', payload: DragEvent): void
  (event: 'canvas-dragover', payload: DragEvent): void
  (event: 'canvas-dragleave', payload: DragEvent): void
  (event: 'canvas-drop', payload: DragEvent): void
}>()

const rootRef = ref<HTMLElement | null>(null)
const canvasHostRef = ref<HTMLElement | null>(null)
const canvasScrollRef = ref<HTMLElement | null>(null)
const studioWidth = ref(1360)
const isMounted = ref(false)

const rightIsOverlay = computed(() => studioWidth.value < props.overlayBreakpoint)

// 说明：支持直接接收宿主 HTMLElement ref，或在组件挂载后再解析选择器，避免首屏挂载顺序导致 Teleport 找不到目标节点。
const resolvedTeleportTarget = computed<HTMLElement | null>(() => {
  const raw = props.actionsTeleportTarget
  if (!raw) return null
  if (typeof raw !== 'string') return raw
  if (!isMounted.value || typeof document === 'undefined') return null
  return document.querySelector<HTMLElement>(raw)
})

let resizeObserver: ResizeObserver | null = null

onMounted(() => {
  isMounted.value = true
  const root = rootRef.value
  if (root && typeof ResizeObserver !== 'undefined') {
    studioWidth.value = root.clientWidth || 1360
    emit('studio-width-change', studioWidth.value)
    resizeObserver = new ResizeObserver((entries) => {
      if (root.closest('[inert]')) return
      const width = entries[0]?.contentRect.width
      if (!width) return
      studioWidth.value = width
      emit('studio-width-change', width)
    })
    resizeObserver.observe(root)
  }
})

onBeforeUnmount(() => {
  isMounted.value = false
  resizeObserver?.disconnect()
  resizeObserver = null
})

defineExpose({
  rootRef,
  canvasHostRef,
  canvasScrollRef,
  studioWidth,
  rightIsOverlay,
})
</script>

<template>
  <!-- ~ 共用三栏文档编辑工作台壳层 -->
  <!-- * 说明：顶栏 + 可选通知栏 + 居中格式工具条 + 三栏主舞台（大纲/画布/检查器）+ 底部静默状态条 -->
  <!-- * 交互：左侧大纲展开推开居中画布；右侧检查器在窄窗口下转为浮层抽屉；支持画布外部图片拖入覆盖提示 -->
  <!-- * 边界：全部业务内容由具名插槽注入，壳层仅负责响应式布局与视觉框架 -->
  <div ref="rootRef" class="doc-studio-shell">
    <!-- 顶层一：独立运行时展示完整顶栏；嵌入创作台单行顶栏时隐藏并通过 Teleport 注入右侧控件 -->
    <header v-if="!hideTopbar" class="shell-topbar">
      <div class="shell-topbar__left">
        <slot name="topbar-left" />
      </div>

      <div class="shell-topbar__right">
        <n-tooltip placement="bottom">
          <template #trigger>
            <button
              type="button"
              class="shell-icon-btn"
              :class="{'is-active': leftOpen}"
              :aria-label="leftOpen ? '收起目录与插图栏' : '展开目录与插图栏'"
              @click="emit('update:leftOpen', !leftOpen)"
            >
              <ListTree :size="15" :stroke-width="1.85" />
              <i v-if="hasLeftAlert && !leftOpen" class="shell-alert-dot is-warn" aria-hidden="true" />
            </button>
          </template>
          {{ leftOpen ? '收起目录与附件' : '目录与附件' }}
        </n-tooltip>

        <n-tooltip placement="bottom">
          <template #trigger>
            <button
              type="button"
              class="shell-icon-btn"
              :class="{'is-active': widthMode === 'wide'}"
              :aria-label="widthMode === 'wide' ? '切换为标准页宽' : '切换为宽幅模式'"
              @click="emit('update:widthMode', widthMode === 'wide' ? 'standard' : 'wide')"
            >
              <Maximize2 v-if="widthMode === 'standard'" :size="15" :stroke-width="1.85" />
              <Columns2 v-else :size="15" :stroke-width="1.85" />
            </button>
          </template>
          {{ widthMode === 'wide' ? '当前宽幅模式，点击切回标准页宽' : '当前标准页宽，点击切换宽幅模式' }}
        </n-tooltip>

        <slot name="topbar-extra" />

        <n-tooltip placement="bottom">
          <template #trigger>
            <button
              type="button"
              class="shell-icon-btn"
              :class="{'is-active': rightOpen}"
              :aria-label="rightOpen ? `收起${inspectorTitle}` : `展开${inspectorTitle}`"
              @click="emit('update:rightOpen', !rightOpen)"
            >
              <PanelRight :size="15" :stroke-width="1.85" />
              <i v-if="hasRightAlert && !rightOpen" class="shell-alert-dot" aria-hidden="true" />
            </button>
          </template>
          {{ rightOpen ? `收起${inspectorTitle}` : inspectorTitle }}
        </n-tooltip>

        <span class="shell-topbar-sep" aria-hidden="true" />

        <slot name="topbar-actions" />
      </div>
    </header>

    <Teleport
      v-if="hideTopbar && teleportActive && resolvedTeleportTarget"
      :to="resolvedTeleportTarget"
    >
      <div class="shell-teleported-actions">
        <n-tooltip placement="bottom">
          <template #trigger>
            <button
              type="button"
              class="shell-icon-btn"
              :class="{'is-active': leftOpen}"
              :aria-label="leftOpen ? '收起目录与插图栏' : '展开目录与插图栏'"
              @click="emit('update:leftOpen', !leftOpen)"
            >
              <ListTree :size="14.5" :stroke-width="1.85" />
              <i v-if="hasLeftAlert && !leftOpen" class="shell-alert-dot is-warn" aria-hidden="true" />
            </button>
          </template>
          {{ leftOpen ? '收起目录与附件' : '目录与附件' }}
        </n-tooltip>

        <n-tooltip placement="bottom">
          <template #trigger>
            <button
              type="button"
              class="shell-icon-btn"
              :class="{'is-active': widthMode === 'wide'}"
              :aria-label="widthMode === 'wide' ? '切换为标准页宽' : '切换为宽幅模式'"
              @click="emit('update:widthMode', widthMode === 'wide' ? 'standard' : 'wide')"
            >
              <Maximize2 v-if="widthMode === 'standard'" :size="14.5" :stroke-width="1.85" />
              <Columns2 v-else :size="14.5" :stroke-width="1.85" />
            </button>
          </template>
          {{ widthMode === 'wide' ? '当前宽幅模式，点击切回标准页宽' : '当前标准页宽，点击切换宽幅模式' }}
        </n-tooltip>

        <slot name="topbar-extra" />

        <n-tooltip placement="bottom">
          <template #trigger>
            <button
              type="button"
              class="shell-icon-btn"
              :class="{'is-active': rightOpen}"
              :aria-label="rightOpen ? `收起${inspectorTitle}` : `展开${inspectorTitle}`"
              @click="emit('update:rightOpen', !rightOpen)"
            >
              <PanelRight :size="14.5" :stroke-width="1.85" />
              <i v-if="hasRightAlert && !rightOpen" class="shell-alert-dot" aria-hidden="true" />
            </button>
          </template>
          {{ rightOpen ? `收起${inspectorTitle}` : inspectorTitle }}
        </n-tooltip>

        <span class="shell-topbar-sep" aria-hidden="true" />

        <slot name="topbar-actions" />
      </div>
    </Teleport>

    <!-- 可选通知条（如禁言提醒） -->
    <div v-if="$slots.notice" class="shell-notice-wrap">
      <slot name="notice" />
    </div>

    <!-- 顶层二：居中单行格式工具条（或实时预览提示轨） -->
    <slot name="toolbar" />

    <!-- 三栏创作主舞台 -->
    <div class="shell-workspace">
      <Transition name="inspector-backdrop">
        <div
          v-if="rightOpen && rightIsOverlay"
          class="shell-drawer-backdrop"
          @click="emit('update:rightOpen', false)"
        />
      </Transition>

      <main
        ref="canvasHostRef"
        class="shell-canvas-host"
        @dragenter="emit('canvas-dragenter', $event)"
        @dragover="emit('canvas-dragover', $event)"
        @dragleave="emit('canvas-dragleave', $event)"
        @drop="emit('canvas-drop', $event)"
      >
        <Transition name="shell-outline-pop">
          <div v-if="leftOpen" class="shell-outline-container">
            <slot name="outline" />
          </div>
        </Transition>

        <n-tooltip placement="right">
          <template #trigger>
            <button
              type="button"
              class="shell-outline-fab"
              :class="{'is-open': leftOpen}"
              :aria-expanded="leftOpen"
              :aria-label="leftOpen ? '收起目录与附件' : '展开目录与附件'"
              @click="emit('update:leftOpen', !leftOpen)"
            >
              <ListTree :size="16" :stroke-width="1.85" />
              <i v-if="hasLeftAlert && !leftOpen" class="shell-alert-dot is-warn" aria-hidden="true" />
            </button>
          </template>
          {{ leftOpen ? '收起目录与附件' : '目录与附件' }}
        </n-tooltip>

        <!-- 右侧检查器收起时在右上角保留快捷拉出按钮，保证任意状态下可随时还原 -->
        <Transition name="shell-inspector-fab">
          <n-tooltip v-if="!rightOpen" placement="left">
            <template #trigger>
              <button
                type="button"
                class="shell-inspector-fab"
                :aria-expanded="rightOpen"
                :aria-label="`展开${inspectorTitle}`"
                @click="emit('update:rightOpen', true)"
              >
                <ChevronsLeft :size="15" :stroke-width="1.9" />
                <i v-if="hasRightAlert" class="shell-alert-dot" aria-hidden="true" />
              </button>
            </template>
            展开{{ inspectorTitle }}
          </n-tooltip>
        </Transition>

        <Transition name="shell-drop-fade">
          <div
            v-if="isDragOver"
            class="shell-drop-overlay"
            :class="{'is-limit': isDragLimit}"
            aria-hidden="true"
          >
            <div class="shell-drop-card">
              <div class="shell-drop-icon">
                <AlertCircle v-if="isDragLimit" :size="20" :stroke-width="1.75" />
                <ImagePlus v-else :size="20" :stroke-width="1.75" />
              </div>
              <div class="shell-drop-copy">
                <strong>{{ dragTitle }}</strong>
                <span v-if="dragSubtitle">{{ dragSubtitle }}</span>
              </div>
            </div>
          </div>
        </Transition>

        <!-- 画布浮层（划词格式条 / 表格控制条） -->
        <slot name="canvas-overlays" />

        <div
          ref="canvasScrollRef"
          class="shell-canvas-scroll"
          :class="{'is-outline-pushed': leftOpen}"
          @scroll.passive="emit('canvas-scroll', $event)"
        >
          <div class="doc-paper shell-paper" :class="{'is-wide': widthMode === 'wide'}">
            <slot name="canvas" />
          </div>
        </div>
      </main>

      <!-- 右侧可折叠设置检查器（停靠态平滑收放，窄屏覆盖抽屉态侧滑） -->
      <Transition name="inspector-slide">
        <aside
          v-if="rightOpen && renderInspectorFrame"
          key="shell-inspector-frame"
          class="shell-inspector"
          :class="{'is-overlay': rightIsOverlay}"
          :aria-label="inspectorTitle"
        >
          <header class="shell-inspector__head">
            <span class="shell-inspector__title">{{ inspectorTitle }}</span>
            <n-tooltip placement="left">
              <template #trigger>
                <button
                  type="button"
                  class="shell-inspector__close"
                  :aria-label="rightIsOverlay ? `关闭${inspectorTitle}` : `收起${inspectorTitle}`"
                  @click="emit('update:rightOpen', false)"
                >
                  <X v-if="rightIsOverlay" :size="15" :stroke-width="1.9" />
                  <ChevronsRight v-else :size="15" :stroke-width="1.9" />
                </button>
              </template>
              {{ rightIsOverlay ? '关闭面板' : `收起${inspectorTitle}` }}
            </n-tooltip>
          </header>
          <div class="shell-inspector__scroll">
            <slot name="inspector" :is-overlay="rightIsOverlay" />
          </div>
        </aside>
        <div
          v-else-if="rightOpen"
          key="shell-inspector-custom"
          class="shell-inspector-slot-host"
          :class="{'is-overlay': rightIsOverlay}"
        >
          <slot name="inspector" :is-overlay="rightIsOverlay" />
        </div>
      </Transition>
    </div>

    <!-- 底部静默文档状态条 -->
    <footer class="shell-statusbar">
      <div class="shell-statusbar__left">
        <slot name="status-left" />
      </div>
      <div class="shell-statusbar__right">
        <slot name="status-right" />
      </div>
    </footer>

    <!-- 附属业务弹窗槽 -->
    <slot name="modals" />
  </div>
</template>

<style scoped lang="scss">
@use "../../../styles/studio-inspector" as inspector;

@include inspector.studio-inspector-shell-transitions;

.doc-studio-shell {
  display: flex;
  flex-direction: column;
  width: 100%;
  height: 100%;
  min-height: 0;
  min-width: 0;
  background: var(--ds-bg-panel-elevated);
  color: var(--ds-text-primary);
}

.shell-topbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  height: 44px;
  padding: 0 14px;
  border-bottom: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-panel);
  flex-shrink: 0;
}

.shell-topbar__left,
.shell-topbar__right {
  display: flex;
  align-items: center;
  gap: 7px;
  min-width: 0;
}

.shell-topbar__left {
  flex: 1 1 auto;
}

.shell-topbar__right,
.shell-teleported-actions {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  flex: 0 0 auto;
  min-width: 0;
}

.shell-topbar-sep {
  width: 1px;
  height: 15px;
  margin: 0 2px;
  background: var(--ds-border-default);
  flex-shrink: 0;
}

.shell-icon-btn {
  position: relative;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 28px;
  height: 28px;
  padding: 0;
  border: 1px solid transparent;
  border-radius: 6px;
  background: transparent;
  color: var(--ds-text-secondary);
  cursor: pointer;
  flex-shrink: 0;
  transition: background-color 140ms ease, color 140ms ease, border-color 140ms ease;

  &:hover:not(:disabled) {
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }

  &.is-active {
    border-color: var(--ds-border-subtle);
    background: var(--ds-active-bg);
    color: var(--ds-brand);
  }
}

.shell-alert-dot {
  position: absolute;
  top: 4px;
  right: 4px;
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: var(--ds-error);

  &.is-warn {
    background: var(--ds-warning);
  }
}

.shell-notice-wrap {
  padding: 8px 16px;
  border-bottom: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-panel);
  flex-shrink: 0;
}

.shell-workspace {
  position: relative;
  display: flex;
  flex: 1;
  min-height: 0;
  min-width: 0;
  overflow: hidden;
}

.shell-drawer-backdrop {
  position: absolute;
  inset: 0;
  z-index: 20;
  background: rgb(0 0 0 / 0.24);
}

.shell-canvas-host {
  position: relative;
  flex: 1;
  min-width: 0;
  min-height: 0;
  display: flex;
  flex-direction: column;
  background: var(--ds-bg-panel-elevated);
}

.shell-outline-container {
  position: absolute;
  top: 0;
  left: 0;
  bottom: 0;
  z-index: 22;
  display: flex;
  flex-direction: column;
}

.shell-outline-fab {
  position: absolute;
  left: 14px;
  bottom: 14px;
  z-index: 24;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 34px;
  height: 34px;
  padding: 0;
  border: 1px solid var(--ds-border-default);
  border-radius: 4px;
  background: var(--ds-bg-panel);
  color: var(--ds-text-secondary);
  box-shadow: 0 1px 4px rgb(0 0 0 / 0.06);
  cursor: pointer;
  transition: border-color 140ms ease, background-color 140ms ease, color 140ms ease;

  &:hover {
    border-color: var(--ds-border-strong);
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }

  &.is-open {
    border-color: transparent;
    background: transparent;
    color: var(--ds-text-primary);
    box-shadow: none;

    &:hover {
      border-color: var(--ds-border-subtle);
      background: var(--ds-hover-bg);
    }
  }
}

.shell-inspector-fab {
  position: absolute;
  top: 10px;
  right: 12px;
  z-index: 24;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 32px;
  height: 32px;
  padding: 0;
  border: 1px solid var(--ds-border-default);
  border-radius: 4px;
  background: var(--ds-bg-panel);
  color: var(--ds-text-secondary);
  box-shadow: 0 1px 4px rgb(0 0 0 / 0.06);
  cursor: pointer;
  transition: border-color 140ms ease, background-color 140ms ease, color 140ms ease;

  &:hover {
    border-color: var(--ds-border-strong);
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }
}

.shell-inspector-fab-enter-active {
  transition: opacity 180ms cubic-bezier(0.23, 1, 0.32, 1), transform 180ms cubic-bezier(0.23, 1, 0.32, 1);
}

.shell-inspector-fab-leave-active {
  transition: opacity 130ms cubic-bezier(0.23, 1, 0.32, 1), transform 130ms cubic-bezier(0.23, 1, 0.32, 1);
}

.shell-inspector-fab-enter-from,
.shell-inspector-fab-leave-to {
  opacity: 0;
  transform: translateX(10px);
}

.shell-outline-pop-enter-active {
  transition: opacity 200ms cubic-bezier(0.23, 1, 0.32, 1), transform 220ms cubic-bezier(0.23, 1, 0.32, 1);
}

.shell-outline-pop-leave-active {
  transition: opacity 150ms cubic-bezier(0.23, 1, 0.32, 1), transform 180ms cubic-bezier(0.23, 1, 0.32, 1);
}

.shell-outline-pop-enter-from,
.shell-outline-pop-leave-to {
  opacity: 0;
  transform: translateX(-24px);
}

.shell-drop-overlay {
  position: absolute;
  inset: 12px;
  z-index: 18;
  display: flex;
  align-items: center;
  justify-content: center;
  border-radius: 6px;
  border: 1.5px dashed var(--ds-brand);
  background: color-mix(in srgb, var(--ds-bg-panel-elevated) 84%, transparent);
  backdrop-filter: blur(3px);
  pointer-events: none;

  &.is-limit {
    border-color: var(--ds-warning-border);
  }
}

.shell-drop-card {
  display: flex;
  align-items: center;
  gap: 12px;
  max-width: min(460px, calc(100% - 32px));
  padding: 14px 18px;
  border-radius: 6px;
  border: 1px solid var(--ds-border-default);
  background: var(--ds-bg-panel);
  color: var(--ds-text-primary);
  box-shadow: 0 8px 24px rgb(0 0 0 / 0.08);
}

.shell-drop-icon {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 36px;
  height: 36px;
  border-radius: 4px;
  background: var(--ds-active-bg);
  color: var(--ds-brand);
  flex-shrink: 0;
}

.shell-drop-overlay.is-limit .shell-drop-icon {
  background: var(--ds-warning-bg);
  color: var(--ds-warning);
}

.shell-drop-copy {
  display: flex;
  flex-direction: column;
  gap: 3px;
  min-width: 0;

  strong {
    font-size: 13.5px;
    font-weight: 600;
    color: var(--ds-text-primary);
  }

  span {
    font-size: 12px;
    color: var(--ds-text-muted);
  }
}

.shell-drop-fade-enter-active,
.shell-drop-fade-leave-active {
  transition: opacity 150ms cubic-bezier(0.23, 1, 0.32, 1), transform 150ms cubic-bezier(0.23, 1, 0.32, 1);
}

.shell-drop-fade-enter-from,
.shell-drop-fade-leave-to {
  opacity: 0;
  transform: scale(0.985);
}

.shell-canvas-scroll {
  flex: 1;
  min-width: 0;
  min-height: 0;
  overflow-y: auto;
  scroll-behavior: smooth;
  padding: 24px clamp(22px, 3.8vw, 56px) 0;
  margin-left: 0;
  transition: margin-left 220ms cubic-bezier(0.23, 1, 0.32, 1);

  &.is-outline-pushed {
    margin-left: 236px;
  }
}

.shell-paper {
  width: 100%;
  max-width: 800px;
  margin: 0 auto;
  display: flex;
  flex-direction: column;
  gap: 14px;
  transition: max-width 220ms cubic-bezier(0.23, 1, 0.32, 1);

  &.is-wide {
    max-width: 1080px;
  }
}

.shell-inspector-slot-host {
  --ds-inspector-width: 300px;
  display: flex;
  flex-shrink: 0;
  height: 100%;
  min-height: 0;

  &.is-overlay {
    position: absolute;
    top: 0;
    right: 0;
    bottom: 0;
    z-index: 25;
    width: min(312px, 86vw);
  }
}

.shell-inspector {
  --ds-inspector-width: 320px;
  display: flex;
  flex-direction: column;
  width: 320px;
  flex-shrink: 0;
  height: 100%;
  min-height: 0;
  border-left: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-panel);

  &.is-overlay {
    position: absolute;
    top: 0;
    right: 0;
    bottom: 0;
    z-index: 25;
    box-shadow: -8px 0 28px rgb(0 0 0 / 0.16);
  }
}

.shell-inspector__head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  height: 40px;
  padding: 0 12px 0 16px;
  border-bottom: 1px solid var(--ds-border-subtle);
  flex-shrink: 0;
}

.shell-inspector__title {
  font-size: 13px;
  font-weight: 600;
  color: var(--ds-text-primary);
}

.shell-inspector__close {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 26px;
  height: 26px;
  border: none;
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-muted);
  cursor: pointer;

  &:hover {
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }
}

.shell-inspector__scroll {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  padding: 0 16px 24px;
}

.shell-statusbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  height: 28px;
  padding: 0 14px;
  border-top: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-panel);
  font-size: 11.5px;
  color: var(--ds-text-muted);
  flex-shrink: 0;
}

.shell-statusbar__left,
.shell-statusbar__right {
  display: flex;
  align-items: center;
  gap: 7px;
  white-space: nowrap;
}

@media (prefers-reduced-motion: reduce) {
  .shell-canvas-scroll,
  .shell-paper {
    transition: none;
  }

  .shell-inspector-fab-enter-active,
  .shell-inspector-fab-leave-active,
  .shell-outline-pop-enter-active,
  .shell-outline-pop-leave-active,
  .shell-drop-fade-enter-active,
  .shell-drop-fade-leave-active {
    transition: opacity 110ms ease;
  }

  .shell-inspector-fab-enter-from,
  .shell-inspector-fab-leave-to,
  .shell-outline-pop-enter-from,
  .shell-outline-pop-leave-to,
  .shell-drop-fade-enter-from,
  .shell-drop-fade-leave-to {
    transform: none;
  }
}

:global(.ds-page-animations-off) .shell-canvas-scroll,
:global(.ds-page-animations-off) .shell-paper,
:global(.ds-page-animations-off) .shell-inspector-fab-enter-active,
:global(.ds-page-animations-off) .shell-inspector-fab-leave-active,
:global(.ds-page-animations-off) .shell-outline-pop-enter-active,
:global(.ds-page-animations-off) .shell-outline-pop-leave-active,
:global(.ds-page-animations-off) .shell-drop-fade-enter-active,
:global(.ds-page-animations-off) .shell-drop-fade-leave-active {
  transition: none;
}
</style>

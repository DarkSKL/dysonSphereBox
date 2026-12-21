<script setup lang="ts">
import {AlertCircle, ChevronLeft, ChevronRight, RotateCcw, X, ZoomIn, ZoomOut} from '@lucide/vue'
import {computed, nextTick, onBeforeUnmount, reactive, ref, watch, type CSSProperties} from 'vue'

import {formatFileSize} from '../../utils/format'
import ForumMediaImage from '../forum/forum-media-image.vue'

// =============== 社区多图缩略图网格与大图灯箱 ===============
// 说明：复用于反馈正文、追评、官方回应与玩家留言的多图展示；直接复用 ForumMediaImage 的戴森环扫光加载占位与缓存防闪烁。
// 交互：按张数自适应网格（1 张限高圆角图、2 张等宽双列、3 张三列、4 张 2×2 网格）；点击任意图打开可切换与缩放的大图灯箱。
// 边界：灯箱在 window 捕获阶段拦截 ArrowLeft / ArrowRight / Escape，确保 Esc 只关闭灯箱而不穿透关闭底层反馈卡片。

export interface CommunityGalleryImage {
  readonly id?: string
  readonly src: string
  readonly alt?: string
  readonly width?: number
  readonly height?: number
  readonly size?: number
  readonly contentType?: string
}

const MIN_ZOOM = 1
const MAX_ZOOM = 3
const ZOOM_STEP = 0.25

const props = withDefaults(defineProps<{
  /** 待展示的图片列表 */
  readonly images: readonly CommunityGalleryImage[]
  /** 紧凑尺寸（用于留言、追评等次级信息区） */
  readonly compact?: boolean
}>(), {
  compact: false,
})

const visibleImages = computed(() => props.images.filter((item) => Boolean(item.src?.trim())))
const gridClass = computed(() => {
  const count = visibleImages.value.length
  if (count === 1) return 'is-single'
  if (count === 2) return 'is-two'
  if (count === 3) return 'is-three'
  return 'is-four'
})

// =============== 缩略图加载态与单图比例计算 ===============
const failedMap = reactive<Record<string, boolean>>({})

function tileKey(item: CommunityGalleryImage, index: number): string {
  return `${item.id ?? index}:${item.src}`
}

function singleTileStyle(item: CommunityGalleryImage): CSSProperties | undefined {
  if (!item.width || !item.height || item.width <= 0 || item.height <= 0) return undefined
  const ratio = Math.min(2.1, Math.max(0.68, item.width / item.height))
  const maxW = props.compact ? 224 : 360
  const maxH = props.compact ? 128 : 214
  const widthPx = ratio >= maxW / maxH ? maxW : Math.round(maxH * ratio)
  return {
    width: `min(${widthPx}px, 100%)`,
    aspectRatio: `${ratio}`,
  }
}

function hasKnownDimensions(item: CommunityGalleryImage): boolean {
  return Boolean(item.width && item.height && item.width > 0 && item.height > 0)
}

// =============== 大图灯箱状态与键盘控制 ===============
const lightboxOpen = ref(false)
const activeIndex = ref(0)
const zoomScale = ref(1)
const panOffset = ref({x: 0, y: 0})
const draggingPan = ref(false)
const lightboxRef = ref<HTMLElement | null>(null)
const lightboxImageLoading = ref(false)

let previousFocus: HTMLElement | null = null
let backdropPointerStarted = false
let keydownBound = false
let panDrag: {pointerId: number; startX: number; startY: number; originX: number; originY: number} | null = null

const currentImage = computed<CommunityGalleryImage | null>(() => visibleImages.value[activeIndex.value] ?? null)
const canPrev = computed(() => activeIndex.value > 0)
const canNext = computed(() => activeIndex.value < visibleImages.value.length - 1)
const zoomPercent = computed(() => `${Math.round(zoomScale.value * 100)}%`)

const currentMetaText = computed(() => {
  const img = currentImage.value
  if (!img) return ''
  const parts: string[] = []
  if (img.width && img.height && img.width > 0 && img.height > 0) {
    parts.push(`${img.width} × ${img.height}`)
  }
  if (img.size && img.size > 0) {
    parts.push(formatFileSize(img.size))
  }
  return parts.join(' · ')
})

const stageTransformStyle = computed<CSSProperties>(() => ({
  transform: `translate3d(${panOffset.value.x}px, ${panOffset.value.y}px, 0) scale(${zoomScale.value})`,
}))

function resetZoom(): void {
  zoomScale.value = 1
  panOffset.value = {x: 0, y: 0}
  panDrag = null
  draggingPan.value = false
}

function setZoom(next: number): void {
  const clamped = Math.min(MAX_ZOOM, Math.max(MIN_ZOOM, Math.round(next * 100) / 100))
  zoomScale.value = clamped
  if (clamped <= 1) {
    panOffset.value = {x: 0, y: 0}
  }
}

function stepZoom(delta: number): void {
  setZoom(zoomScale.value + delta)
}

function toggleDoubleClickZoom(): void {
  if (zoomScale.value > 1.05) resetZoom()
  else setZoom(1.75)
}

function openLightbox(index: number): void {
  if (!visibleImages.value.length) return
  previousFocus = document.activeElement instanceof HTMLElement ? document.activeElement : null
  activeIndex.value = Math.min(Math.max(0, index), visibleImages.value.length - 1)
  resetZoom()
  lightboxOpen.value = true
  void nextTick(() => {
    lightboxRef.value?.focus({preventScroll: true})
  })
}

function closeLightbox(): void {
  if (!lightboxOpen.value) return
  lightboxOpen.value = false
  resetZoom()
  const target = previousFocus
  previousFocus = null
  void nextTick(() => {
    if (target?.isConnected) target.focus({preventScroll: true})
  })
}

function selectIndex(index: number): void {
  if (index < 0 || index >= visibleImages.value.length || index === activeIndex.value) return
  activeIndex.value = index
  resetZoom()
}

function stepImage(delta: -1 | 1): void {
  selectIndex(activeIndex.value + delta)
}

function handleLightboxKeydown(event: KeyboardEvent): void {
  if (!lightboxOpen.value) return
  if (event.key === 'Escape') {
    event.preventDefault()
    event.stopImmediatePropagation()
    closeLightbox()
    return
  }
  if (event.key === 'ArrowLeft') {
    event.preventDefault()
    event.stopImmediatePropagation()
    stepImage(-1)
    return
  }
  if (event.key === 'ArrowRight') {
    event.preventDefault()
    event.stopImmediatePropagation()
    stepImage(1)
    return
  }
  if (event.key === '+' || event.key === '=') {
    event.preventDefault()
    event.stopImmediatePropagation()
    stepZoom(ZOOM_STEP)
    return
  }
  if (event.key === '-') {
    event.preventDefault()
    event.stopImmediatePropagation()
    stepZoom(-ZOOM_STEP)
    return
  }
  if (event.key === '0') {
    event.preventDefault()
    event.stopImmediatePropagation()
    resetZoom()
  }
}

function syncKeydown(enabled: boolean): void {
  if (enabled && !keydownBound) {
    window.addEventListener('keydown', handleLightboxKeydown, true)
    keydownBound = true
  } else if (!enabled && keydownBound) {
    window.removeEventListener('keydown', handleLightboxKeydown, true)
    keydownBound = false
  }
}

function onStageWheel(event: WheelEvent): void {
  if (!lightboxOpen.value) return
  event.preventDefault()
  stepZoom(event.deltaY < 0 ? ZOOM_STEP : -ZOOM_STEP)
}

function onImagePointerDown(event: PointerEvent): void {
  if (zoomScale.value <= 1 || event.button !== 0) return
  event.preventDefault()
  const el = event.currentTarget as HTMLElement | null
  el?.setPointerCapture(event.pointerId)
  panDrag = {
    pointerId: event.pointerId,
    startX: event.clientX,
    startY: event.clientY,
    originX: panOffset.value.x,
    originY: panOffset.value.y,
  }
  draggingPan.value = true
}

function onImagePointerMove(event: PointerEvent): void {
  if (!panDrag || panDrag.pointerId !== event.pointerId) return
  panOffset.value = {
    x: panDrag.originX + (event.clientX - panDrag.startX),
    y: panDrag.originY + (event.clientY - panDrag.startY),
  }
}

function onImagePointerUp(event: PointerEvent): void {
  if (!panDrag || panDrag.pointerId !== event.pointerId) return
  panDrag = null
  draggingPan.value = false
}

function onBackdropPointerDown(): void {
  backdropPointerStarted = true
}

function onBackdropClick(): void {
  const shouldClose = backdropPointerStarted
  backdropPointerStarted = false
  if (shouldClose) closeLightbox()
}

watch(lightboxOpen, (open) => {
  syncKeydown(open)
  if (!open) backdropPointerStarted = false
}, {immediate: true})

watch(visibleImages, (list) => {
  if (!list.length) {
    closeLightbox()
    return
  }
  if (activeIndex.value >= list.length) {
    activeIndex.value = list.length - 1
  }
})

onBeforeUnmount(() => {
  syncKeydown(false)
})
</script>

<template>
  <!-- ~ 社区多图缩略图网格 -->
  <!-- * 说明：按图片数量自适应单图/双列/三列/2×2 网格，复用 ForumMediaImage 的昼夜戴森环加载占位。 -->
  <!-- * 交互：点击任意缩略图打开全屏灯箱，支持左右切图、滚轮/按钮缩放与拖拽平移。 -->
  <!-- * 边界：图片列表为空时不占位；单图失败仅标记当前格，不阻断同组其余图片预览。 -->
  <div
    v-if="visibleImages.length"
    class="community-image-gallery"
    :class="[gridClass, {'is-compact': compact}]"
    role="group"
    :aria-label="`附图（共 ${visibleImages.length} 张）`"
  >
    <button
      v-for="(item, index) in visibleImages"
      :key="tileKey(item, index)"
      type="button"
      class="gallery-tile"
      :class="{
        'is-single-intrinsic': visibleImages.length === 1 && !hasKnownDimensions(item),
        'is-error': failedMap[tileKey(item, index)],
      }"
      :style="visibleImages.length === 1 ? singleTileStyle(item) : undefined"
      :aria-label="`查看大图（第 ${index + 1} / ${visibleImages.length} 张）`"
      @click="openLightbox(index)"
    >
      <div v-if="failedMap[tileKey(item, index)]" class="gallery-tile-fallback">
        <AlertCircle :size="15" aria-hidden="true" />
        <span>图片加载失败</span>
      </div>
      <template v-else>
        <ForumMediaImage
          class="gallery-tile-media"
          :src="item.src"
          :alt="item.alt || `反馈附图 ${index + 1}`"
          :mode="visibleImages.length === 1 && !hasKnownDimensions(item) ? 'intrinsic' : 'cover'"
          :fit="visibleImages.length === 1 && !hasKnownDimensions(item) ? 'contain' : 'cover'"
          :draggable="false"
          @error="failedMap[tileKey(item, index)] = true"
        />
        <span class="gallery-tile-zoom" aria-hidden="true">
          <ZoomIn :size="12" :stroke-width="2" />
        </span>
      </template>
    </button>
  </div>

  <!-- ~ 社区通用可切换大图灯箱 -->
  <!-- * 说明：通过 Teleport 挂载至 body 顶层，展示高清原图、当前序号、分辨率/体积信息、缩放控件与多图胶片缩略条。 -->
  <!-- * 交互：支持 ArrowLeft/ArrowRight 切图、+/- 缩放、0 重置、Esc 仅关闭灯箱不关闭底层反馈卡片。 -->
  <!-- * 边界：仅在按下与抬起均落在背景遮罩时关闭，防止缩放拖拽误触关闭。 -->
  <Teleport to="body">
    <Transition name="community-lightbox-fade">
      <div
        v-if="lightboxOpen && currentImage"
        ref="lightboxRef"
        class="community-lightbox-overlay"
        role="dialog"
        aria-modal="true"
        :aria-label="`图片预览 ${activeIndex + 1} / ${visibleImages.length}`"
        tabindex="-1"
        @pointerdown.self="onBackdropPointerDown"
        @click.self="onBackdropClick"
        @wheel.stop
      >
        <header class="lightbox-topbar" @pointerdown.stop>
          <div class="lightbox-meta-group">
            <span class="lightbox-counter type-display">{{ activeIndex + 1 }} / {{ visibleImages.length }}</span>
            <span v-if="currentMetaText" class="lightbox-meta-spec type-mono">{{ currentMetaText }}</span>
          </div>

          <div class="lightbox-controls" role="toolbar" aria-label="灯箱视图控制">
            <button
              type="button"
              class="lightbox-ctrl-btn"
              aria-label="缩小"
              title="缩小 (-)"
              :disabled="zoomScale <= MIN_ZOOM"
              @click="stepZoom(-ZOOM_STEP)"
            >
              <ZoomOut :size="15" :stroke-width="1.9" aria-hidden="true" />
            </button>
            <button
              type="button"
              class="lightbox-zoom-label type-display"
              aria-label="重置缩放比例"
              title="重置缩放 (0)"
              @click="resetZoom"
            >
              {{ zoomPercent }}
            </button>
            <button
              type="button"
              class="lightbox-ctrl-btn"
              aria-label="放大"
              title="放大 (+)"
              :disabled="zoomScale >= MAX_ZOOM"
              @click="stepZoom(ZOOM_STEP)"
            >
              <ZoomIn :size="15" :stroke-width="1.9" aria-hidden="true" />
            </button>
            <button
              v-if="zoomScale > 1.01"
              type="button"
              class="lightbox-ctrl-btn"
              aria-label="还原 100%"
              title="还原 100% (0)"
              @click="resetZoom"
            >
              <RotateCcw :size="14" :stroke-width="1.9" aria-hidden="true" />
            </button>
            <span class="lightbox-ctrl-sep" aria-hidden="true" />
            <button
              type="button"
              class="lightbox-ctrl-btn is-close"
              aria-label="关闭大图预览"
              title="关闭 (Esc)"
              @click="closeLightbox"
            >
              <X :size="17" :stroke-width="2" aria-hidden="true" />
            </button>
          </div>
        </header>

        <div
          class="lightbox-stage"
          @pointerdown.self="onBackdropPointerDown"
          @click.self="onBackdropClick"
          @wheel.prevent="onStageWheel"
        >
          <button
            v-if="visibleImages.length > 1"
            type="button"
            class="lightbox-nav-btn is-prev"
            aria-label="上一张"
            title="上一张 (←)"
            :disabled="!canPrev"
            @pointerdown.stop
            @click.stop="stepImage(-1)"
          >
            <ChevronLeft :size="22" :stroke-width="1.9" aria-hidden="true" />
          </button>

          <div
            class="lightbox-frame"
            :class="{
              'is-loading': lightboxImageLoading,
              'is-zoomed': zoomScale > 1,
              'is-dragging': draggingPan,
            }"
            :style="stageTransformStyle"
            @pointerdown.stop="onImagePointerDown"
            @pointermove="onImagePointerMove"
            @pointerup="onImagePointerUp"
            @pointercancel="onImagePointerUp"
            @dblclick.stop="toggleDoubleClickZoom"
          >
            <ForumMediaImage
              :key="currentImage.src"
              :src="currentImage.src"
              :alt="currentImage.alt || `反馈附图 ${activeIndex + 1}`"
              mode="intrinsic"
              loading="eager"
              :draggable="false"
              @state-change="lightboxImageLoading = $event === 'loading'"
            />
          </div>

          <button
            v-if="visibleImages.length > 1"
            type="button"
            class="lightbox-nav-btn is-next"
            aria-label="下一张"
            title="下一张 (→)"
            :disabled="!canNext"
            @pointerdown.stop
            @click.stop="stepImage(1)"
          >
            <ChevronRight :size="22" :stroke-width="1.9" aria-hidden="true" />
          </button>
        </div>

        <footer v-if="visibleImages.length > 1" class="lightbox-filmstrip" @pointerdown.stop>
          <button
            v-for="(item, index) in visibleImages"
            :key="`thumb-${tileKey(item, index)}`"
            type="button"
            class="filmstrip-item"
            :class="{'is-active': index === activeIndex}"
            :aria-label="`切换到第 ${index + 1} 张`"
            :aria-current="index === activeIndex ? 'true' : undefined"
            @click="selectIndex(index)"
          >
            <ForumMediaImage
              :src="item.src"
              :alt="item.alt || `缩略图 ${index + 1}`"
              mode="cover"
              fit="cover"
              loading="eager"
              :draggable="false"
            />
          </button>
        </footer>
      </div>
    </Transition>
  </Teleport>
</template>

<style scoped lang="scss">
// =============== 多图缩略图网格 ===============
.community-image-gallery {
  display: grid;
  gap: 6px;
  margin-top: 8px;

  &.is-single {
    display: flex;
    align-items: flex-start;
  }

  &.is-two {
    grid-template-columns: repeat(2, minmax(0, 1fr));
    max-width: 440px;
  }

  &.is-three {
    grid-template-columns: repeat(3, minmax(0, 1fr));
    max-width: 480px;
  }

  &.is-four {
    grid-template-columns: repeat(2, minmax(0, 1fr));
    max-width: 440px;
  }

  &.is-compact {
    margin-top: 6px;
    gap: 5px;

    &.is-two,
    &.is-four {
      max-width: 316px;
    }

    &.is-three {
      max-width: 384px;
    }
  }
}

.gallery-tile {
  position: relative;
  display: block;
  padding: 0;
  border: 0;
  border-radius: 4px;
  overflow: hidden;
  background: var(--ds-bg-panel-elevated);
  cursor: zoom-in;
  line-height: 0;
  text-align: left;
  transition: transform 160ms cubic-bezier(0.22, 1, 0.36, 1), box-shadow 160ms ease;

  .is-two &,
  .is-three &,
  .is-four & {
    aspect-ratio: 16 / 10;
  }

  &.is-single-intrinsic {
    --forum-image-max-height: 214px;
    max-width: min(360px, 100%);
  }

  .is-compact &.is-single-intrinsic {
    --forum-image-max-height: 128px;
    max-width: min(224px, 100%);
  }

  // 1px 内发丝边框贴合图片边缘，昼夜主题下均能与面板清晰分隔。
  &::after {
    content: '';
    position: absolute;
    inset: 0;
    z-index: 2;
    border-radius: inherit;
    box-shadow: inset 0 0 0 1px rgb(0 0 0 / 0.11);
    pointer-events: none;
    transition: box-shadow 160ms ease;
  }

  &:hover {
    box-shadow: 0 4px 14px rgb(0 0 0 / 0.12);

    &::after {
      box-shadow: inset 0 0 0 1px rgb(0 0 0 / 0.24);
    }

    .gallery-tile-media :deep(.media-img) {
      transform: scale(1.025);
    }

    .gallery-tile-zoom {
      opacity: 1;
      transform: translateY(0);
    }
  }

  &:focus-visible {
    outline: 2px solid var(--ds-brand);
    outline-offset: 2px;
  }

  &.is-error {
    cursor: default;
    min-height: 76px;
    min-width: 120px;
  }
}

:root[data-theme='dark'] .gallery-tile {
  &::after {
    box-shadow: inset 0 0 0 1px rgb(164 196 248 / 0.16);
  }

  &:hover {
    box-shadow: 0 6px 18px rgb(0 0 0 / 0.42);

    &::after {
      box-shadow: inset 0 0 0 1px rgb(76 194 255 / 0.4);
    }
  }
}

.gallery-tile-media {
  width: 100%;
  height: 100%;

  :deep(.media-img) {
    transition: opacity 220ms ease-out, transform 220ms cubic-bezier(0.22, 1, 0.36, 1);
  }
}

.gallery-tile-zoom {
  position: absolute;
  right: 6px;
  bottom: 6px;
  z-index: 3;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 22px;
  height: 22px;
  border-radius: 4px;
  border: 1px solid rgb(255 255 255 / 0.18);
  background: rgb(8 12 22 / 0.68);
  color: #f4f7fc;
  backdrop-filter: blur(6px);
  opacity: 0;
  transform: translateY(2px);
  pointer-events: none;
  transition: opacity 140ms ease, transform 160ms ease;
}

.gallery-tile-fallback {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 5px;
  width: 100%;
  height: 100%;
  padding: 12px;
  color: var(--ds-text-muted);
  font-size: 11.5px;
  line-height: 1.4;
}

// =============== 全屏大图灯箱 ===============
.community-lightbox-overlay {
  position: fixed;
  inset: 0;
  z-index: 2400;
  display: flex;
  flex-direction: column;
  background: rgb(4 8 18 / 0.86);
  backdrop-filter: blur(10px);
  color: #f0f4fc;
  user-select: none;

  &:focus {
    outline: none;
  }
}

.lightbox-topbar {
  flex: 0 0 auto;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 12px 18px;
  border-bottom: 1px solid rgb(255 255 255 / 0.09);
  background: rgb(6 10 20 / 0.64);
}

.lightbox-meta-group {
  display: inline-flex;
  align-items: center;
  gap: 10px;
  min-width: 0;
}

.lightbox-counter {
  display: inline-flex;
  align-items: center;
  padding: 2px 9px;
  border: 1px solid rgb(255 255 255 / 0.16);
  border-radius: 4px;
  background: rgb(255 255 255 / 0.08);
  color: #f6f9ff;
  font-size: 12.5px;
  font-weight: 600;
  line-height: 1.4;
}

.lightbox-meta-spec {
  color: rgb(220 228 245 / 0.72);
  font-size: 11.5px;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.lightbox-controls {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  flex: none;
}

.lightbox-ctrl-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 30px;
  height: 30px;
  padding: 0;
  border: 1px solid transparent;
  border-radius: 4px;
  background: transparent;
  color: rgb(232 238 250 / 0.86);
  cursor: pointer;
  transition: background-color 140ms ease, color 140ms ease, border-color 140ms ease;

  &:hover:not(:disabled) {
    border-color: rgb(255 255 255 / 0.14);
    background: rgb(255 255 255 / 0.1);
    color: #fff;
  }

  &:disabled {
    opacity: 0.34;
    cursor: not-allowed;
  }

  &.is-close:hover:not(:disabled) {
    border-color: rgb(255 107 127 / 0.45);
    background: rgb(255 107 127 / 0.2);
    color: #ffd5dc;
  }
}

.lightbox-zoom-label {
  min-width: 48px;
  height: 28px;
  padding: 0 6px;
  border: 1px solid transparent;
  border-radius: 4px;
  background: transparent;
  color: rgb(232 238 250 / 0.86);
  font-size: 12px;
  font-weight: 600;
  cursor: pointer;
  transition: background-color 140ms ease, color 140ms ease;

  &:hover {
    background: rgb(255 255 255 / 0.1);
    color: #fff;
  }
}

.lightbox-ctrl-sep {
  width: 1px;
  height: 16px;
  margin: 0 4px;
  background: rgb(255 255 255 / 0.16);
}

.lightbox-stage {
  position: relative;
  flex: 1 1 auto;
  min-height: 0;
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 20px 68px;
  overflow: hidden;
}

.lightbox-frame {
  --forum-image-max-height: min(74vh, 760px);
  max-width: min(86vw, 1180px);
  border-radius: 6px;
  overflow: hidden;
  box-shadow: 0 24px 68px rgb(0 0 0 / 0.55), 0 0 0 1px rgb(255 255 255 / 0.12);
  transition: transform 150ms cubic-bezier(0.22, 1, 0.36, 1);
  cursor: zoom-in;

  &.is-loading {
    width: min(560px, 78vw);
  }

  &.is-zoomed {
    cursor: grab;
  }

  &.is-dragging {
    cursor: grabbing;
    transition: none;
  }
}

.lightbox-nav-btn {
  position: absolute;
  top: 50%;
  z-index: 2;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 40px;
  height: 40px;
  transform: translateY(-50%);
  border: 1px solid rgb(255 255 255 / 0.16);
  border-radius: 50%;
  background: rgb(10 15 26 / 0.72);
  color: #f4f7fc;
  backdrop-filter: blur(8px);
  cursor: pointer;
  transition: background-color 140ms ease, border-color 140ms ease, transform 140ms ease;

  &.is-prev {
    left: 16px;
  }

  &.is-next {
    right: 16px;
  }

  &:hover:not(:disabled) {
    border-color: rgb(76 194 255 / 0.62);
    background: rgb(20 30 50 / 0.88);
    color: #fff;
  }

  &:active:not(:disabled) {
    transform: translateY(-50%) scale(0.94);
  }

  &:disabled {
    opacity: 0.28;
    cursor: not-allowed;
  }
}

.lightbox-filmstrip {
  flex: 0 0 auto;
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  padding: 10px 18px 14px;
  border-top: 1px solid rgb(255 255 255 / 0.08);
  background: rgb(6 10 20 / 0.64);
  overflow-x: auto;
}

.filmstrip-item {
  position: relative;
  flex: none;
  width: 54px;
  height: 38px;
  padding: 0;
  border: 1.5px solid rgb(255 255 255 / 0.18);
  border-radius: 4px;
  overflow: hidden;
  background: rgb(16 22 36 / 0.8);
  opacity: 0.62;
  cursor: pointer;
  transition: opacity 140ms ease, border-color 140ms ease, transform 140ms ease;

  &:hover {
    opacity: 0.92;
  }

  &.is-active {
    opacity: 1;
    border-color: #4cc2ff;
    transform: translateY(-1px);
    box-shadow: 0 0 0 1px rgb(76 194 255 / 0.35);
  }
}

.community-lightbox-fade-enter-active,
.community-lightbox-fade-leave-active {
  transition: opacity 160ms ease;
}

.community-lightbox-fade-enter-from,
.community-lightbox-fade-leave-to {
  opacity: 0;
}

@media (prefers-reduced-motion: reduce) {
  .gallery-tile,
  .gallery-tile-media :deep(.media-img),
  .gallery-tile-zoom,
  .lightbox-frame,
  .community-lightbox-fade-enter-active,
  .community-lightbox-fade-leave-active {
    transition: none;
  }
}
</style>

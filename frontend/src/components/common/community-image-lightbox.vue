<script setup lang="ts">
import {AlertCircle, ChevronLeft, ChevronRight, Flag, RotateCcw, X, ZoomIn, ZoomOut} from '@lucide/vue'
import {computed, nextTick, onBeforeUnmount, onDeactivated, reactive, ref, watch, type CSSProperties} from 'vue'

import {usePageAnimations} from '../../composables/usePageAnimations'
import {formatFileSize} from '../../utils/format'
import ForumMediaImage, {type ForumMediaImageSize} from '../forum/media/forum-media-image.vue'

// =============== 社区通用全屏可缩放图片灯箱 ===============
// 说明：统一承接论坛帖子正文图片、评论图片、帖子封面、编辑器内嵌图与反馈/评价多图的放大预览；
//       通过 Teleport 挂载至 body 顶层，提供 100%~400% 光标锚定滚轮缩放、双击缩放、边界受控拖拽平移、
//       键盘快捷键（Esc / 左右切图 / + / - / 0）、自动探测原始分辨率、多图胶片切换与可选举报入口。
// 边界：根节点保留 .community-lightbox-overlay 类名以兼容外部弹层冲突检测（如表情编辑器）；
//       window 捕获阶段拦截快捷键，确保 Esc 仅关闭灯箱而不穿透关闭底层卡片或弹窗；
//       KeepAlive 页面失活或组件卸载时自动清理全局键盘监听与计时器。

export interface CommunityLightboxImage {
  readonly id?: string | number
  readonly src: string
  readonly alt?: string
  readonly title?: string
  readonly width?: number
  readonly height?: number
  readonly size?: number
  readonly contentType?: string
  readonly reportable?: boolean
}

const MIN_ZOOM = 1
const MAX_ZOOM = 4
const ZOOM_STEP = 0.25
const DOUBLE_CLICK_ZOOM = 2

const props = withDefaults(defineProps<{
  /** 是否打开全屏大图灯箱 */
  readonly show: boolean
  /** 参与预览与轮播的图片列表 */
  readonly images: readonly CommunityLightboxImage[]
  /** 当前展示的图片索引（可选双向绑定） */
  readonly index?: number
}>(), {
  index: 0,
})

const emit = defineEmits<{
  (event: 'update:show', value: boolean): void
  (event: 'update:index', value: number): void
  (event: 'report', payload: {image: CommunityLightboxImage; index: number}): void
}>()

// =============== 有效图片列表与当前索引同步 ===============
const {pageAnimationsEnabled} = usePageAnimations()
const visibleImages = computed(() => props.images.filter((item) => Boolean(item.src?.trim())))
const hasMultiple = computed(() => visibleImages.value.length > 1)
const activeIndex = ref(0)

function clampIndex(raw: number, length: number): number {
  if (length <= 0) return 0
  return Math.min(Math.max(0, Math.trunc(raw)), length - 1)
}

function itemKey(item: CommunityLightboxImage, idx: number): string {
  return `${item.id ?? idx}:${item.src}`
}

const currentImage = computed<CommunityLightboxImage | null>(() => visibleImages.value[activeIndex.value] ?? null)
const canPrev = computed(() => activeIndex.value > 0)
const canNext = computed(() => activeIndex.value < visibleImages.value.length - 1)

// =============== 原始尺寸探测与元信息展示 ===============
const naturalSizeMap = reactive<Record<string, ForumMediaImageSize>>({})
const lightboxImageLoading = ref(false)
const lightboxImageFailed = ref(false)

function recordNaturalSize(src: string, size: ForumMediaImageSize): void {
  if (!src || size.width <= 0 || size.height <= 0) return
  naturalSizeMap[src] = size
}

const currentTitle = computed(() => currentImage.value?.title?.trim() || '')

const currentMetaText = computed(() => {
  const img = currentImage.value
  if (!img) return ''
  const parts: string[] = []
  const detected = naturalSizeMap[img.src]
  const width = img.width && img.width > 0 ? img.width : (detected?.width ?? 0)
  const height = img.height && img.height > 0 ? img.height : (detected?.height ?? 0)
  if (width > 0 && height > 0) {
    parts.push(`${width} × ${height}`)
  }
  if (img.size && img.size > 0) {
    parts.push(formatFileSize(img.size))
  }
  return parts.join(' · ')
})

// =============== 缩放、光标锚定与边界受控平移 ===============
const zoomScale = ref(1)
const panOffset = ref({x: 0, y: 0})
const draggingPan = ref(false)
const wheelZooming = ref(false)
const lightboxRef = ref<HTMLElement | null>(null)
const stageRef = ref<HTMLElement | null>(null)
const frameRef = ref<HTMLElement | null>(null)

let previousFocus: HTMLElement | null = null
let backdropPointerStarted = false
let keydownBound = false
let wheelTimer: number | null = null
let panDrag: {pointerId: number; startX: number; startY: number; originX: number; originY: number} | null = null

const zoomPercent = computed(() => `${Math.round(zoomScale.value * 100)}%`)

const stageTransformStyle = computed<CSSProperties>(() => ({
  transform: `translate3d(${panOffset.value.x}px, ${panOffset.value.y}px, 0) scale(${zoomScale.value})`,
}))

function clearWheelTimer(): void {
  if (wheelTimer !== null) {
    window.clearTimeout(wheelTimer)
    wheelTimer = null
  }
  wheelZooming.value = false
}

function clampPan(nextX: number, nextY: number, scale: number): {x: number; y: number} {
  if (scale <= 1) return {x: 0, y: 0}
  const stage = stageRef.value
  const frame = frameRef.value
  if (!stage || !frame) return {x: nextX, y: nextY}
  const scaledW = frame.offsetWidth * scale
  const scaledH = frame.offsetHeight * scale
  const maxX = Math.max(0, (scaledW - stage.clientWidth) / 2 + 48)
  const maxY = Math.max(0, (scaledH - stage.clientHeight) / 2 + 48)
  return {
    x: Math.min(maxX, Math.max(-maxX, nextX)),
    y: Math.min(maxY, Math.max(-maxY, nextY)),
  }
}

function resetZoom(): void {
  clearWheelTimer()
  zoomScale.value = 1
  panOffset.value = {x: 0, y: 0}
  panDrag = null
  draggingPan.value = false
}

function applyZoom(nextScaleRaw: number, anchor?: {clientX: number; clientY: number}): void {
  const oldScale = zoomScale.value
  const newScale = Math.min(MAX_ZOOM, Math.max(MIN_ZOOM, Math.round(nextScaleRaw * 100) / 100))
  if (newScale === oldScale) return

  if (newScale <= 1) {
    zoomScale.value = 1
    panOffset.value = {x: 0, y: 0}
    return
  }

  let nextX = panOffset.value.x
  let nextY = panOffset.value.y
  const stage = stageRef.value
  if (anchor && stage) {
    const rect = stage.getBoundingClientRect()
    const dx = anchor.clientX - (rect.left + rect.width / 2)
    const dy = anchor.clientY - (rect.top + rect.height / 2)
    const ratio = newScale / oldScale
    nextX = dx - (dx - panOffset.value.x) * ratio
    nextY = dy - (dy - panOffset.value.y) * ratio
  } else {
    const ratio = newScale / oldScale
    nextX = panOffset.value.x * ratio
    nextY = panOffset.value.y * ratio
  }

  zoomScale.value = newScale
  panOffset.value = clampPan(nextX, nextY, newScale)
}

function stepZoom(delta: number): void {
  clearWheelTimer()
  applyZoom(zoomScale.value + delta)
}

function toggleDoubleClickZoom(event: MouseEvent): void {
  if (lightboxImageFailed.value || lightboxImageLoading.value) return
  clearWheelTimer()
  if (zoomScale.value > 1.05) {
    resetZoom()
  } else {
    applyZoom(DOUBLE_CLICK_ZOOM, {clientX: event.clientX, clientY: event.clientY})
  }
}

function onStageWheel(event: WheelEvent): void {
  if (!props.show || lightboxImageFailed.value) return
  event.preventDefault()
  wheelZooming.value = true
  if (wheelTimer !== null) window.clearTimeout(wheelTimer)
  wheelTimer = window.setTimeout(() => {
    wheelTimer = null
    wheelZooming.value = false
  }, 110)
  const delta = event.deltaY < 0 ? ZOOM_STEP : -ZOOM_STEP
  applyZoom(zoomScale.value + delta, {clientX: event.clientX, clientY: event.clientY})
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
  panOffset.value = clampPan(
    panDrag.originX + (event.clientX - panDrag.startX),
    panDrag.originY + (event.clientY - panDrag.startY),
    zoomScale.value,
  )
}

function onImagePointerUp(event: PointerEvent): void {
  if (!panDrag || panDrag.pointerId !== event.pointerId) return
  panDrag = null
  draggingPan.value = false
}

// =============== 开关、切图、举报与键盘控制 ===============
function closeLightbox(): void {
  if (!props.show) return
  emit('update:show', false)
}

function selectIndex(nextIdx: number): void {
  if (nextIdx < 0 || nextIdx >= visibleImages.value.length || nextIdx === activeIndex.value) return
  activeIndex.value = nextIdx
  emit('update:index', nextIdx)
  resetZoom()
}

function stepImage(delta: -1 | 1): void {
  selectIndex(activeIndex.value + delta)
}

function handleReportCurrent(): void {
  const img = currentImage.value
  if (!img || !img.reportable) return
  const idx = activeIndex.value
  closeLightbox()
  emit('report', {image: img, index: idx})
}

function onBackdropPointerDown(): void {
  backdropPointerStarted = true
}

function onBackdropClick(): void {
  const shouldClose = backdropPointerStarted
  backdropPointerStarted = false
  if (shouldClose) closeLightbox()
}

function handleLightboxKeydown(event: KeyboardEvent): void {
  if (!props.show) return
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

watch(() => props.index, (nextIdx) => {
  const clamped = clampIndex(nextIdx, visibleImages.value.length)
  if (clamped !== activeIndex.value) {
    activeIndex.value = clamped
    resetZoom()
  }
}, {immediate: true})

watch(currentImage, (next) => {
  lightboxImageFailed.value = false
  lightboxImageLoading.value = Boolean(next?.src)
})

watch(() => props.show, (open) => {
  syncKeydown(open)
  if (open) {
    if (!visibleImages.value.length) {
      emit('update:show', false)
      return
    }
    previousFocus = document.activeElement instanceof HTMLElement ? document.activeElement : null
    activeIndex.value = clampIndex(props.index, visibleImages.value.length)
    resetZoom()
    void nextTick(() => {
      lightboxRef.value?.focus({preventScroll: true})
    })
  } else {
    backdropPointerStarted = false
    resetZoom()
    const target = previousFocus
    previousFocus = null
    void nextTick(() => {
      if (target?.isConnected) target.focus({preventScroll: true})
    })
  }
}, {immediate: true})

watch(visibleImages, (list) => {
  if (!list.length) {
    if (props.show) emit('update:show', false)
    return
  }
  if (activeIndex.value >= list.length) {
    activeIndex.value = list.length - 1
    emit('update:index', activeIndex.value)
  }
})

onDeactivated(() => {
  syncKeydown(false)
  clearWheelTimer()
  if (props.show) emit('update:show', false)
})

onBeforeUnmount(() => {
  syncKeydown(false)
  clearWheelTimer()
})
</script>

<template>
  <!-- ~ 社区通用全屏可缩放图片灯箱 -->
  <!-- * 说明：通过 Teleport 挂载至 body 顶层，展示高清原图、标题、自动探测分辨率/体积、缩放平移控制、可选举报与多图胶片条。 -->
  <!-- * 交互：滚轮围绕光标位置缩放（100%~400%），双击在 100%/200% 间切换，放大后可拖拽平移；支持 Esc / ← / → / + / - / 0 快捷键。 -->
  <!-- * 边界：仅在按下与抬起均落在背景遮罩时关闭，防止拖拽平移松手误触关闭；保留 .community-lightbox-overlay 类名供外部弹层避让。 -->
  <Teleport to="body">
    <Transition name="community-lightbox-fade" :css="pageAnimationsEnabled">
      <div
        v-if="show && currentImage"
        ref="lightboxRef"
        class="community-lightbox-overlay"
        :class="{'is-motion-off': !pageAnimationsEnabled}"
        role="dialog"
        aria-modal="true"
        :aria-label="hasMultiple ? `图片预览 ${activeIndex + 1} / ${visibleImages.length}` : (currentTitle || '图片预览')"
        tabindex="-1"
        @pointerdown.self="onBackdropPointerDown"
        @click.self="onBackdropClick"
        @wheel.stop
      >
        <header class="lightbox-topbar" @pointerdown.stop @wheel.stop.prevent>
          <div class="lightbox-meta-group">
            <span v-if="hasMultiple" class="lightbox-counter type-display">{{ activeIndex + 1 }} / {{ visibleImages.length }}</span>
            <span v-if="currentTitle" class="lightbox-title" :title="currentTitle">{{ currentTitle }}</span>
            <span v-if="currentMetaText" class="lightbox-meta-spec type-mono">{{ currentMetaText }}</span>
          </div>

          <div class="lightbox-controls" role="toolbar" aria-label="灯箱视图控制">
            <template v-if="currentImage.reportable">
              <button
                type="button"
                class="lightbox-action-btn is-report"
                aria-label="举报此图片"
                title="举报此图片"
                @click="handleReportCurrent"
              >
                <Flag :size="13.5" :stroke-width="1.9" aria-hidden="true" />
                <span>举报</span>
              </button>
              <span class="lightbox-ctrl-sep" aria-hidden="true" />
            </template>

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
              title="还原 100% (0)"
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
          ref="stageRef"
          class="lightbox-stage"
          :class="{'is-single': !hasMultiple}"
          @pointerdown.self="onBackdropPointerDown"
          @click.self="onBackdropClick"
          @wheel.prevent="onStageWheel"
        >
          <button
            v-if="hasMultiple"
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
            ref="frameRef"
            class="lightbox-frame"
            :class="{
              'is-single': !hasMultiple,
              'is-loading': lightboxImageLoading && !lightboxImageFailed,
              'is-error': lightboxImageFailed,
              'is-zoomed': zoomScale > 1,
              'is-dragging': draggingPan,
              'is-instant-transform': draggingPan || wheelZooming,
            }"
            :style="stageTransformStyle"
            :title="zoomScale > 1 ? '拖拽移动，双击还原' : '滚轮缩放，双击放大'"
            @pointerdown.stop="onImagePointerDown"
            @pointermove="onImagePointerMove"
            @pointerup="onImagePointerUp"
            @pointercancel="onImagePointerUp"
            @dblclick.stop="toggleDoubleClickZoom"
          >
            <div v-if="lightboxImageFailed" class="lightbox-error-state" role="status">
              <AlertCircle :size="18" aria-hidden="true" />
              <span>图片加载失败或已下架</span>
            </div>
            <ForumMediaImage
              v-else
              :key="currentImage.src"
              :src="currentImage.src"
              :alt="currentImage.alt || currentTitle || `预览图片 ${activeIndex + 1}`"
              mode="intrinsic"
              loading="eager"
              :draggable="false"
              @state-change="lightboxImageLoading = $event === 'loading'"
              @load="recordNaturalSize(currentImage.src, $event)"
              @error="lightboxImageFailed = true; lightboxImageLoading = false"
            />
          </div>

          <button
            v-if="hasMultiple"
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

        <footer v-if="hasMultiple" class="lightbox-filmstrip" @pointerdown.stop>
          <button
            v-for="(item, idx) in visibleImages"
            :key="`thumb-${itemKey(item, idx)}`"
            type="button"
            class="filmstrip-item"
            :class="{'is-active': idx === activeIndex}"
            :aria-label="`切换到第 ${idx + 1} 张`"
            :aria-current="idx === activeIndex ? 'true' : undefined"
            @click="selectIndex(idx)"
          >
            <ForumMediaImage
              :src="item.src"
              :alt="item.alt || item.title || `缩略图 ${idx + 1}`"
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
// =============== 全屏大图灯箱 ===============
.community-lightbox-overlay {
  position: fixed;
  inset: 0;
  z-index: 2400;
  display: flex;
  flex-direction: column;
  background: rgb(4 8 18 / 0.88);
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
  padding: 11px 18px;
  border-bottom: 1px solid rgb(255 255 255 / 0.09);
  background: rgb(6 10 20 / 0.68);
}

.lightbox-meta-group {
  display: flex;
  align-items: center;
  gap: 10px;
  min-width: 0;
  flex: 1 1 auto;
}

.lightbox-counter {
  flex: none;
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

.lightbox-title {
  min-width: 0;
  color: #f4f7fc;
  font-size: 13px;
  font-weight: 500;
  line-height: 1.4;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.lightbox-meta-spec {
  flex: none;
  color: rgb(220 228 245 / 0.72);
  font-size: 11.5px;
  white-space: nowrap;
}

.lightbox-controls {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  flex: none;
}

.lightbox-action-btn {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 28px;
  padding: 0 9px;
  border: 1px solid transparent;
  border-radius: 4px;
  background: transparent;
  color: rgb(232 238 250 / 0.8);
  font: inherit;
  font-size: 12px;
  font-weight: 500;
  cursor: pointer;
  transition: background-color 140ms ease, color 140ms ease, border-color 140ms ease;

  &.is-report:hover {
    border-color: rgb(255 107 127 / 0.4);
    background: rgb(255 107 127 / 0.18);
    color: #ffd5dc;
  }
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
  min-width: 50px;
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

  &.is-single {
    padding: 20px 28px;
  }
}

.lightbox-frame {
  --forum-image-max-height: min(74vh, 780px);
  max-width: min(86vw, 1280px);
  border-radius: 6px;
  overflow: hidden;
  box-shadow: 0 24px 68px rgb(0 0 0 / 0.55), 0 0 0 1px rgb(255 255 255 / 0.12);
  transition: transform 150ms cubic-bezier(0.22, 1, 0.36, 1);
  will-change: transform;
  cursor: zoom-in;

  &.is-single {
    --forum-image-max-height: min(82vh, 880px);
    max-width: min(92vw, 1440px);
  }

  &.is-loading {
    width: min(560px, 78vw);
  }

  &.is-error {
    cursor: default;
    background: rgb(14 20 34 / 0.92);
  }

  &.is-zoomed {
    cursor: grab;
  }

  &.is-dragging {
    cursor: grabbing;
  }

  &.is-instant-transform {
    transition: none;
  }
}

.lightbox-error-state {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  min-width: 240px;
  padding: 28px 32px;
  color: rgb(226 232 245 / 0.78);
  font-size: 13px;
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
  background: rgb(6 10 20 / 0.68);
  overflow-x: auto;
  scrollbar-color: rgb(255 255 255 / 0.24) transparent;

  &::-webkit-scrollbar-thumb {
    background: rgb(255 255 255 / 0.24);
  }
}

.lightbox-action-btn:focus-visible,
.lightbox-ctrl-btn:focus-visible,
.lightbox-zoom-label:focus-visible,
.lightbox-nav-btn:focus-visible,
.filmstrip-item:focus-visible {
  outline: 2px solid #4cc2ff;
  outline-offset: 2px;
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

.community-lightbox-overlay.is-motion-off {
  .lightbox-frame,
  .lightbox-action-btn,
  .lightbox-ctrl-btn,
  .lightbox-zoom-label,
  .lightbox-nav-btn,
  .filmstrip-item {
    transition: none;
  }
}

@media (prefers-reduced-motion: reduce) {
  .lightbox-frame,
  .community-lightbox-fade-enter-active,
  .community-lightbox-fade-leave-active {
    transition: none;
  }
}
</style>

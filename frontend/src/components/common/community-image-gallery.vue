<script setup lang="ts">
import {AlertCircle, ZoomIn} from '@lucide/vue'
import {computed, reactive, ref, type CSSProperties} from 'vue'

import ForumMediaImage from '../forum/media/forum-media-image.vue'
import CommunityImageLightbox from './community-image-lightbox.vue'

// =============== 社区多图缩略图网格与大图灯箱 ===============
// 说明：复用于反馈正文、追评、官方回应与玩家留言的多图展示；直接复用 ForumMediaImage 的戴森环扫光加载占位与缓存防闪烁。
// 交互：按张数自适应网格（1 张限高圆角图、2 张等宽双列、3 张三列、4 张 2×2 网格）；点击任意图打开可切换与缩放的大图灯箱。
// 边界：灯箱能力统一委托给 CommunityImageLightbox，确保 Esc 只关闭灯箱而不穿透关闭底层反馈卡片。

export interface CommunityGalleryImage {
  readonly id?: string
  readonly src: string
  readonly alt?: string
  readonly width?: number
  readonly height?: number
  readonly size?: number
  readonly contentType?: string
}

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

// =============== 大图灯箱联动 ===============
const lightboxOpen = ref(false)
const activeIndex = ref(0)

function openLightbox(index: number): void {
  if (!visibleImages.value.length) return
  activeIndex.value = Math.min(Math.max(0, index), visibleImages.value.length - 1)
  lightboxOpen.value = true
}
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
  <!-- * 依赖：复用 CommunityImageLightbox 统一承担全屏放大、拖拽平移、滚轮缩放与多图胶片切换。 -->
  <CommunityImageLightbox
    v-model:show="lightboxOpen"
    v-model:index="activeIndex"
    :images="visibleImages"
  />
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

@media (prefers-reduced-motion: reduce) {
  .gallery-tile,
  .gallery-tile-media :deep(.media-img),
  .gallery-tile-zoom {
    transition: none;
  }
}
</style>

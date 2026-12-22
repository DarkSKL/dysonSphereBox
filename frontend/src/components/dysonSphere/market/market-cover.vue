<script setup lang="ts">
import {computed, onScopeDispose, ref, watch} from 'vue'
import type {ResourceSummary, ResourceType} from '../../../types/market'
import {coverCacheKey, loadCachedCoverUrl, peekCachedCoverUrl, resourceTypeMeta} from './market-helpers'

// =============== 资源市场 16:9 封面组件（严格 5 类） ===============
// 说明：复用社区画廊昼夜哑光戴森环压印底图（card-loading-*.webp），有实景封面时按 coverVersion 缓存加载淡入，
//       无封面或加载失败时直接沿用该昼夜底图，不再叠加几何线稿。
// 边界：不直接调用 Wails 绑定；通过默认插槽透传 hasVisibleCover 供外部角标自适应对比度。

const props = withDefaults(defineProps<{
  readonly resource?: ResourceSummary
  readonly resourceType?: ResourceType
  readonly getCoverUrl?: (item: ResourceSummary) => Promise<string>
  readonly compact?: boolean
  /** 为 true 时撑满父容器高度（供详情页沉浸舞台使用），关闭时保持 16:9 比例 */
  readonly fill?: boolean
}>(), {
  compact: false,
  fill: false,
})

const emit = defineEmits<{
  (event: 'cover-change', payload: {src: string; visible: boolean}): void
}>()

const effectiveType = computed<ResourceType>(() => props.resource?.resourceType ?? props.resourceType ?? 'blueprint')
const typeMeta = computed(() => resourceTypeMeta(effectiveType.value))

const src = ref('')
const loaded = ref(false)
const failed = ref(false)
const coverElement = ref<HTMLElement>()
const inViewport = ref(false)
let loadSeq = 0

watch(coverElement, (element, _, cleanup) => {
  if (!element) return
  if (typeof IntersectionObserver === 'undefined') {
    inViewport.value = true
    return
  }
  const observer = new IntersectionObserver(([entry]) => {
    if (entry.isIntersecting) {
      inViewport.value = true
      observer.disconnect()
    }
  }, {rootMargin: '120px'})
  observer.observe(element)
  cleanup(() => observer.disconnect())
})
onScopeDispose(() => { loadSeq++ })

async function syncCover(): Promise<void> {
  const item = props.resource
  const seq = ++loadSeq
  failed.value = false

  if (!inViewport.value || !item || !item.hasCover || !props.getCoverUrl) {
    src.value = ''
    loaded.value = false
    return
  }

  const cached = peekCachedCoverUrl(item)
  if (cached) {
    src.value = cached
    loaded.value = true
    return
  }

  src.value = ''
  loaded.value = false
  const url = await loadCachedCoverUrl(item, props.getCoverUrl)
  if (seq !== loadSeq) return
  if (url) {
    src.value = url
  } else {
    failed.value = true
  }
}

watch(
  () => [inViewport.value, props.resource?.hasCover, props.resource && coverCacheKey(props.resource)] as const,
  () => { void syncCover() },
  {immediate: true},
)

const isLoading = computed(() => Boolean(inViewport.value && props.resource?.hasCover && !failed.value && !loaded.value))
const hasVisibleCover = computed(() => Boolean(src.value && !failed.value && loaded.value))
const visibleCoverSrc = computed(() => (hasVisibleCover.value ? src.value : ''))

watch(
  [visibleCoverSrc, hasVisibleCover],
  ([nextSrc, visible]) => {
    emit('cover-change', {src: nextSrc, visible})
  },
  {immediate: true},
)

defineExpose({
  coverSrc: visibleCoverSrc,
  hasVisibleCover,
})
</script>

<template>
  <!-- ~ 资源市场 16:9 独立封面画幅 -->
  <!-- * 说明：底层常驻昼夜戴森环压印底图；无封面时直接展示原生昼夜底图；加载中仅启用轻扫光 -->
  <!-- * 交互：纯视觉层；悬停缩放由父级画廊卡控制，并通过插槽与事件暴露已加载封面地址供沉浸舞台氛围晕染与灯箱复用 -->
  <!-- * 依赖：依赖 resource.hasCover、coverVersion 与 getCoverUrl -->
  <!-- * 边界：加载失败静默停留在同一底图，不产生闪烁 -->
  <div
    ref="coverElement"
    class="market-cover"
    :class="[`is-${effectiveType}`, {'is-compact': compact, 'is-fill': fill, 'is-soft-surface': !hasVisibleCover}]"
  >
    <div class="market-cover__base" :class="{'is-loading': isLoading}" aria-hidden="true" />

    <img
      v-if="src && !failed"
      :src="src"
      :alt="resource?.title || typeMeta.label"
      class="market-cover__img"
      :class="{'is-loaded': loaded}"
      loading="lazy"
      decoding="async"
      @load="loaded = true"
      @error="failed = true"
    />

    <slot :has-visible-cover="hasVisibleCover" :cover-src="visibleCoverSrc" />
  </div>
</template>

<style scoped lang="scss">
.market-cover {
  position: relative;
  width: 100%;
  aspect-ratio: 16 / 9;
  overflow: hidden;
  background: var(--ds-bg-panel);

  &.is-fill {
    height: 100%;
    aspect-ratio: auto;
  }
}

.market-cover__base {
  position: absolute;
  inset: 0;
  z-index: 0;
  overflow: hidden;
  background-color: var(--ds-bg-panel);
  background-image: url('../../../assets/images/community/card-loading-light.webp');
  background-size: cover;
  background-position: center;
  background-repeat: no-repeat;
  transition: transform 320ms cubic-bezier(0.22, 1, 0.36, 1);

  &::after {
    content: '';
    position: absolute;
    inset: 0 -40%;
    opacity: 0;
    transform: translateX(-100%);
    background: linear-gradient(105deg, transparent 28%, rgb(255 255 255 / 0.34) 50%, transparent 72%);
    pointer-events: none;
    transition: opacity 180ms ease;
  }

  &.is-loading::after {
    opacity: 1;
    animation: market-cover-sheen 2.1s cubic-bezier(0.4, 0, 0.2, 1) infinite;
  }
}

:root[data-theme='dark'] .market-cover__base {
  background-color: #080e1a;
  background-image: url('../../../assets/images/community/card-loading-dark.webp');

  &::after {
    background: linear-gradient(105deg, transparent 28%, rgb(168 214 255 / 0.085) 50%, transparent 72%);
  }
}

@keyframes market-cover-sheen {
  100% {
    transform: translateX(100%);
  }
}

.market-cover__img {
  position: relative;
  z-index: 1;
  display: block;
  width: 100%;
  height: 100%;
  object-fit: cover;
  opacity: 0;
  transition:
    opacity 220ms ease-out,
    transform 320ms cubic-bezier(0.22, 1, 0.36, 1);

  &.is-loaded {
    opacity: 1;
  }
}

.ds-page-animations-off .market-cover__img,
.ds-page-animations-off .market-cover__base {
  transition: none;
  transform: none;
}

.ds-page-animations-off .market-cover__base::after {
  display: none;
  animation: none;
}

@media (prefers-reduced-motion: reduce) {
  .market-cover__img,
  .market-cover__base {
    transition: none;
    transform: none;
  }

  .market-cover__base::after {
    display: none;
    animation: none;
  }
}
</style>

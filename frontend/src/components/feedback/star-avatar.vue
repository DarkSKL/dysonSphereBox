<script setup lang="ts">
import {computed, onMounted, ref, type ComponentPublicInstance} from 'vue'

import {defaultAvatarUrl, resolveAvatarUrl} from '../../services/system/account'
import {loadServerAddress, serverAddressReady, serverEffectiveAddress} from '../../services/system/server'

const props = withDefaults(defineProps<{
  /** 原始头像地址（可为服务端相对路径或 HTTP(S) 地址）；留空或匿名时展示默认头像。 */
  source?: string
  /** 是否匿名发言：匿名时强制展示默认头像，绝不展示用户头像。 */
  anonymous?: boolean
  /** 隔离图片加载失败态的稳定身份标识。 */
  identity: string | number
}>(), {
  source: '',
  anonymous: false,
})

// =============== 反馈星系用户头像与加载/失败隔离 ===============
// 说明：复用账号服务的安全头像解析器与统一默认头像（avatar_dsq.png）；
//       远端头像未解码完成前展示轻量圆形轨道 loading 环，匿名、缺省或加载失败时展示默认头像。
// 边界：仅展示安全 HTTP(S) 图片，不附凭证，加载态与失败态按 (identity, anonymous, source, server) 局部隔离。
const resolvedSource = computed(() => (
  props.anonymous
    ? ''
    : resolveAvatarUrl(props.source, serverEffectiveAddress.value, serverAddressReady.value)
))
const imageKey = computed(() => JSON.stringify([
  props.identity,
  props.anonymous,
  props.source,
  serverEffectiveAddress.value,
  resolvedSource.value,
]))
const loadedKey = ref('')
const failedKey = ref('')
const isRemote = computed(() => Boolean(resolvedSource.value))
const isFailed = computed(() => failedKey.value === imageKey.value)
const isLoaded = computed(() => loadedKey.value === imageKey.value)
const isLoading = computed(() => isRemote.value && !isLoaded.value && !isFailed.value)
const displaySource = computed(() => (
  isRemote.value && !isFailed.value ? resolvedSource.value : defaultAvatarUrl
))

// 命中浏览器内存缓存时立即标记已加载，确保零闪烁直出。
function syncCachedImage(el: Element | ComponentPublicInstance | null): void {
  if (!isRemote.value || isLoaded.value || isFailed.value) return
  if (el instanceof HTMLImageElement && el.complete && el.naturalWidth > 0) {
    const key = el.dataset.avatarKey
    if (key === imageKey.value) loadedKey.value = key
  }
}

function onImageLoad(event: Event): void {
  const key = (event.target as HTMLImageElement).dataset.avatarKey
  if (key && key === imageKey.value && isRemote.value) {
    loadedKey.value = key
  }
}

function onImageError(event: Event): void {
  const key = (event.target as HTMLImageElement).dataset.avatarKey
  if (key && displaySource.value !== defaultAvatarUrl) failedKey.value = key
}

onMounted(() => { void loadServerAddress() })
</script>

<template>
  <!-- ~ 反馈星系用户头像 -->
  <!-- * 说明：展示玩家头像或统一默认头像，远端图片加载期间展示居中小型轨道 loading 环 -->
  <!-- * 交互：单图加载与失败仅影响当前实例；依赖：安全头像解析器与服务器基址；边界：继承外层尺寸与圆角 -->
  <span class="star-avatar-frame" :class="{'is-loading': isLoading}">
    <img
      :ref="syncCachedImage"
      :key="imageKey"
      :src="displaySource"
      :data-avatar-key="imageKey"
      class="star-avatar-img"
      :class="{'is-pending': isLoading}"
      alt=""
      referrerpolicy="no-referrer"
      @load="onImageLoad"
      @error="onImageError"
    />
    <span v-if="isLoading" class="star-avatar-loader" aria-hidden="true">
      <svg class="star-avatar-spinner" viewBox="0 0 24 24" fill="none">
        <circle class="star-avatar-spinner-track" cx="12" cy="12" r="9.5" />
        <path class="star-avatar-spinner-arc" d="M 12 2.5 A 9.5 9.5 0 0 1 21.5 12" />
      </svg>
    </span>
  </span>
</template>

<style scoped lang="scss">
.star-avatar-frame {
  position: relative;
  display: block;
  width: 100%;
  height: 100%;
  overflow: hidden;
  border-radius: inherit;
  // 真透明底官方默认头像日间哑光圆盘衬底
  background: radial-gradient(circle at 50% 36%, #f6f7f9 0%, #e5e7ec 100%);
}

:root[data-theme='dark'] .star-avatar-frame {
  // 真透明底官方默认头像夜间哑光圆盘衬底
  background: radial-gradient(circle at 50% 34%, #223250 0%, #131d31 100%);
}

.star-avatar-img {
  display: block;
  width: 100%;
  height: 100%;
  object-fit: cover;
  border-radius: inherit;
  opacity: 1;
  transition: opacity 160ms ease-out;
}

.star-avatar-img.is-pending {
  opacity: 0;
}

.star-avatar-loader {
  position: absolute;
  inset: 0;
  z-index: 1;
  display: grid;
  place-items: center;
  color: rgb(28 28 30 / 0.52);
  pointer-events: none;
}

:root[data-theme='dark'] .star-avatar-loader {
  color: var(--ds-brand);
}

.star-avatar-spinner {
  display: block;
  width: clamp(10px, 48%, 16px);
  height: clamp(10px, 48%, 16px);
  transform-origin: center;
  animation: star-avatar-spin 880ms linear infinite;
}

:root[data-theme='dark'] .star-avatar-spinner {
  filter: drop-shadow(0 0 2px rgb(76 194 255 / 0.34));
}

.star-avatar-spinner-track {
  stroke: currentColor;
  stroke-width: 1.75;
  stroke-opacity: 0.2;
}

.star-avatar-spinner-arc {
  stroke: currentColor;
  stroke-width: 2;
  stroke-linecap: round;
}

@keyframes star-avatar-spin {
  to {
    transform: rotate(360deg);
  }
}

:global(.ds-page-animations-off) .star-avatar-spinner {
  animation: none;
}

@media (prefers-reduced-motion: reduce) {
  .star-avatar-img {
    transition: none;
  }

  .star-avatar-spinner {
    animation: none;
  }
}
</style>

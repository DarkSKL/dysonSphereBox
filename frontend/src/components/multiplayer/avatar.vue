<script setup lang="ts">
import {computed, onMounted, ref, type ComponentPublicInstance} from 'vue'
import {defaultAvatarUrl, resolveAvatarUrl} from '../../services/system/account'
import {loadServerAddress, serverAddressReady, serverEffectiveAddress} from '../../services/system/server'

// =============== 会话头像与加载/失败隔离 ===============
// 说明：各实例按身份、原始地址和服务器隔离加载态与失败态；调用方传入握手快照，不读取当前账户头像。
// 边界：仅展示安全 HTTP(S) 图片，远端图片未完成解码前展示小型轨道 loading 环，缺省或真实失败才回退本地默认图。
const props = defineProps<{source?: string; identity: string | number}>()
const source = computed(() => resolveAvatarUrl(props.source, serverEffectiveAddress.value, serverAddressReady.value))
const imageKey = computed(() => JSON.stringify([props.identity, props.source, serverEffectiveAddress.value, source.value]))
const loadedKey = ref('')
const failedKey = ref('')
const isRemote = computed(() => Boolean(source.value))
const isFailed = computed(() => failedKey.value === imageKey.value)
const isLoaded = computed(() => loadedKey.value === imageKey.value)
const isLoading = computed(() => isRemote.value && !isLoaded.value && !isFailed.value)
const displaySource = computed(() => (isRemote.value && !isFailed.value ? source.value : defaultAvatarUrl))

// 命中浏览器内存缓存时立即标记已加载，避免零延迟切图出现 loading 闪烁。
function syncCachedImage(el: Element | ComponentPublicInstance | null): void {
  if (!isRemote.value || isLoaded.value || isFailed.value) return
  if (el instanceof HTMLImageElement && el.complete && el.naturalWidth > 0) {
    const key = el.dataset.avatarKey
    if (key === imageKey.value) loadedKey.value = key
  }
}

// 说明：旧图片的迟到加载或错误只标记其原始 key，不能污染切换后的头像态。
function imageLoad(event: Event): void {
  const key = (event.target as HTMLImageElement).dataset.avatarKey
  if (key && key === imageKey.value && isRemote.value) {
    loadedKey.value = key
  }
}

function imageError(event: Event): void {
  const key = (event.target as HTMLImageElement).dataset.avatarKey
  if (key && displaySource.value !== defaultAvatarUrl) failedKey.value = key
}

onMounted(() => { void loadServerAddress() })
</script>

<template>
  <!-- ~ 联机会话头像 -->
  <!-- * 说明：展示握手头像或本地默认图，远端头像未加载完成时展示居中小型轨道 loading 环 -->
  <!-- * 交互：图片加载与失败仅影响本实例；依赖：安全解析器与服务器基址；边界：不请求账户资料，继承外层尺寸与圆角 -->
  <span class="multiplayer-avatar-frame" :class="{'is-loading': isLoading}">
    <img
      loading="lazy"
      :ref="syncCachedImage"
      :key="imageKey"
      :src="displaySource"
      :data-avatar-key="imageKey"
      class="multiplayer-avatar"
      :class="{'is-pending': isLoading}"
      alt=""
      referrerpolicy="no-referrer"
      @load="imageLoad"
      @error="imageError"
    />
    <span v-if="isLoading" class="multiplayer-avatar-loader" aria-hidden="true">
      <svg class="multiplayer-avatar-spinner" viewBox="0 0 24 24" fill="none">
        <circle class="multiplayer-avatar-spinner-track" cx="12" cy="12" r="9.5" />
        <path class="multiplayer-avatar-spinner-arc" d="M 12 2.5 A 9.5 9.5 0 0 1 21.5 12" />
      </svg>
    </span>
  </span>
</template>

<style scoped lang="scss">
.multiplayer-avatar-frame {
  position: relative;
  display: block;
  width: 100%;
  height: 100%;
  overflow: hidden;
  border-radius: inherit;
  // 真透明底官方默认头像日间哑光圆盘衬底
  background: radial-gradient(circle at 50% 36%, #f6f7f9 0%, #e5e7ec 100%);
}

:root[data-theme='dark'] .multiplayer-avatar-frame {
  // 真透明底官方默认头像夜间哑光圆盘衬底
  background: radial-gradient(circle at 50% 34%, #223250 0%, #131d31 100%);
}

.multiplayer-avatar {
  display: block;
  width: 100%;
  height: 100%;
  object-fit: cover;
  border-radius: inherit;
  opacity: 1;
  transition: opacity 160ms ease-out;
}

.multiplayer-avatar.is-pending {
  opacity: 0;
}

.multiplayer-avatar-loader {
  position: absolute;
  inset: 0;
  z-index: 1;
  display: grid;
  place-items: center;
  color: rgb(28 28 30 / 0.52);
  pointer-events: none;
}

:root[data-theme='dark'] .multiplayer-avatar-loader {
  color: var(--ds-brand);
}

.multiplayer-avatar-spinner {
  display: block;
  width: clamp(10px, 48%, 16px);
  height: clamp(10px, 48%, 16px);
  transform-origin: center;
  animation: multiplayer-avatar-spin 880ms linear infinite;
}

:root[data-theme='dark'] .multiplayer-avatar-spinner {
  filter: drop-shadow(0 0 2px rgb(76 194 255 / 0.34));
}

.multiplayer-avatar-spinner-track {
  stroke: currentColor;
  stroke-width: 1.75;
  stroke-opacity: 0.2;
}

.multiplayer-avatar-spinner-arc {
  stroke: currentColor;
  stroke-width: 2;
  stroke-linecap: round;
}

@keyframes multiplayer-avatar-spin {
  to {
    transform: rotate(360deg);
  }
}

:global(.ds-page-animations-off) .multiplayer-avatar-spinner {
  animation: none;
}

@media (prefers-reduced-motion: reduce) {
  .multiplayer-avatar {
    transition: none;
  }

  .multiplayer-avatar-spinner {
    animation: none;
  }
}
</style>

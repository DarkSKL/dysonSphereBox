<script setup lang="ts">
import {Bot} from '@lucide/vue'
import {computed, ref, watch} from 'vue'
import type {environment} from '../../../../wailsjs/go/models'
import {formatFileSize} from '../../../utils/format'
import OrbitalLoader from '../../common/orbital-loader.vue'

// =============== 机甲缩略图卡片 ===============
// 说明：在「戴森球 → 资源 → 机甲」网格中展示 .mecha 文件内嵌的 216×280 官方渲染缩略图与基础文件信息；
//       无缩略图或图片解码失败时回退至克制的 Bot 图标占位，保持网格行高统一与昼夜双主题清晰对比。
// 边界：只做展示与点击/右键事件透传，不直接发起后端读取或删除请求。

const props = withDefaults(defineProps<{
  readonly mecha: environment.ManagedAsset
  readonly dateText?: string
  readonly operating?: boolean
}>(), {
  dateText: '',
  operating: false,
})

const imgFailed = ref(false)

watch(() => props.mecha.thumbnailDataUrl, () => {
  imgFailed.value = false
})

const hasThumbnail = computed(() => Boolean(props.mecha.thumbnailDataUrl && !imgFailed.value))

const secondaryDisplayName = computed(() => {
  const internal = (props.mecha.displayName || '').trim()
  if (!internal || internal === props.mecha.name.trim()) return ''
  return internal
})
</script>

<template>
  <!-- ~ 机甲卡片 -->
  <!-- * 说明：上方 148px 固定高度构图窗口展示官方渲染缩略图（无图回退 Bot 图标），下方 68px 固定高度平铺名称、内部名与大小/日期，确保整网卡片等高齐平 -->
  <!-- * 交互：左键点击打开机甲高清预览器，右键弹出机甲菜单；操作期间展示星环加载态 -->
  <!-- * 依赖：environment.ManagedAsset（含可选 displayName 与 thumbnailDataUrl） -->
  <!-- * 边界：仅展示与事件透传，图片采用顶部优先 cover 裁切不拉伸变形 -->
  <button
    type="button"
    class="mecha-card"
    :class="{'has-thumb': hasThumbnail}"
    :aria-busy="operating"
  >
    <span class="mecha-card-visual">
      <img
        v-if="hasThumbnail"
        :src="mecha.thumbnailDataUrl"
        :alt="mecha.name"
        class="mecha-card-thumb"
        draggable="false"
        loading="lazy"
        @error="imgFailed = true"
      />
      <span v-else class="mecha-card-fallback" aria-hidden="true">
        <Bot :size="28" :stroke-width="1.6" />
        <span class="mecha-card-fallback-tag type-mono">MECHA</span>
      </span>

      <span v-if="operating" class="mecha-card-busy" aria-hidden="true">
        <OrbitalLoader size="sm" tone="inherit" />
      </span>
    </span>

    <span class="mecha-card-info">
      <span class="mecha-card-head">
        <span class="mecha-card-name" :title="mecha.name">{{ mecha.name }}</span>
        <span
          v-if="secondaryDisplayName"
          class="mecha-card-sub"
          :title="`机甲内部名：${secondaryDisplayName}`"
        >
          {{ secondaryDisplayName }}
        </span>
      </span>
      <span class="mecha-card-meta">
        <span class="type-display">{{ formatFileSize(mecha.sizeBytes) }}</span>
        <span v-if="dateText" class="mecha-card-date type-display">{{ dateText }}</span>
      </span>
    </span>
  </button>
</template>

<style scoped lang="scss">
.mecha-card {
  position: relative;
  display: flex;
  min-width: 0;
  flex-direction: column;
  overflow: hidden;
  padding: 0;
  border: 1px solid var(--ds-border-default);
  border-radius: 4px;
  background: var(--ds-bg-panel);
  color: var(--ds-text-primary);
  text-align: left;
  cursor: pointer;
  transition:
    border-color 160ms ease,
    background-color 160ms ease;

  &:hover {
    border-color: var(--ds-border-strong);

    .mecha-card-thumb {
      transform: scale(1.02);
    }
  }

  &:focus-visible {
    outline: 2px solid var(--ds-focus-ring);
    outline-offset: 1px;
  }

  &:disabled,
  &[aria-disabled='true'] {
    cursor: not-allowed;
    opacity: 0.65;
  }
}

.mecha-card-visual {
  position: relative;
  display: block;
  width: 100%;
  height: 148px;
  flex-shrink: 0;
  overflow: hidden;
  background: var(--ds-bg-shell);
}

.mecha-card-thumb {
  display: block;
  width: 100%;
  height: 100%;
  object-fit: cover;
  object-position: 50% 16%;
  transition: transform 200ms ease;
}

.mecha-card-fallback {
  display: flex;
  width: 100%;
  height: 100%;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 6px;
  color: var(--ds-text-muted);
}

.mecha-card-fallback-tag {
  font-size: 10px;
  letter-spacing: 0.08em;
  opacity: 0.72;
}

.mecha-card-busy {
  position: absolute;
  inset: 0;
  display: grid;
  place-items: center;
  background: var(--ds-overlay-bg);
  color: var(--ds-brand);
}

.mecha-card-info {
  box-sizing: border-box;
  display: flex;
  width: 100%;
  height: 68px;
  flex-shrink: 0;
  min-width: 0;
  flex-direction: column;
  justify-content: space-between;
  padding: 8px 10px;
  border-top: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-panel);
}

.mecha-card-head {
  display: flex;
  min-width: 0;
  flex-direction: column;
  gap: 2px;
}

.mecha-card-name {
  overflow: hidden;
  color: var(--ds-text-primary);
  font-size: 12.5px;
  font-weight: 600;
  line-height: 1.3;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.mecha-card-sub {
  overflow: hidden;
  color: var(--ds-text-secondary);
  font-size: 11px;
  line-height: 1.25;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.mecha-card-meta {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 6px;
  color: var(--ds-text-muted);
  font-size: 11px;
  line-height: 1.25;
  font-variant-numeric: tabular-nums;
}

.mecha-card-date {
  flex-shrink: 0;
}
</style>

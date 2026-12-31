<script setup lang="ts">
import {AlertCircle, ExternalLink, Globe, Maximize2, Minimize2, ShieldCheck, ShieldOff} from '@lucide/vue'
import {computed, ref, watch, type CSSProperties} from 'vue'
import {BrowserOpenURL} from '../../../../wailsjs/runtime/runtime'
import type {ForumBlockState, ForumEmbedDraft, ForumPostEmbed} from '../../../types/forum'
import {extractEmbedHostname, formatEmbedWidthModeLabel} from './forum-block-meta'

// =============== 帖子正文内联页面安全卡片 ===============
// 说明：默认以收起态安全预览条呈现公网 HTTPS 网页，避免未经读者点击静默发起外链请求；
//       展开后严格按 widthMode 与 height 渲染强沙箱 iframe，并提供系统浏览器打开兜底。
// 边界：已下架或不可用状态绝不泄露原始 URL 或标题，仅展示克制虚线占位提示。

const props = withDefaults(defineProps<{
  readonly state?: ForumBlockState
  readonly embed?: ForumPostEmbed | ForumEmbedDraft
  readonly previewOnly?: boolean
}>(), {
  state: 'visible',
  embed: undefined,
  previewOnly: false,
})

const expanded = ref(false)

watch(() => props.embed?.url, () => {
  expanded.value = false
})

const isUnavailable = computed(() => props.state !== 'visible' || !props.embed)
const unavailableText = computed(() => (
  props.state === 'takenDown' ? '该内联页面已被版务下架' : '内联页面暂不可用'
))

const hostname = computed(() => (props.embed ? extractEmbedHostname(props.embed.url) : ''))
const displayTitle = computed(() => props.embed?.title?.trim() || hostname.value || '外部网页')
const clampedHeight = computed(() => {
  const raw = Number(props.embed?.height ?? 480)
  if (!Number.isFinite(raw)) return 480
  return Math.max(240, Math.min(1200, Math.round(raw)))
})

const sizeMetaText = computed(() => {
  if (!props.embed) return ''
  const modeLabel = formatEmbedWidthModeLabel(props.embed.widthMode)
  return props.embed.widthMode === 'ratio16x9'
    ? `${modeLabel}`
    : `${modeLabel} · ${clampedHeight.value}px`
})

const frameStyle = computed<CSSProperties>(() => {
  if (!props.embed) return {}
  if (props.embed.widthMode === 'ratio16x9') {
    return {
      width: '100%',
      aspectRatio: '16 / 9',
    }
  }
  return {
    width: props.embed.widthMode === 'compact' ? '75%' : '100%',
    height: `${clampedHeight.value}px`,
  }
})

function openInSystemBrowser(): void {
  const url = props.embed?.url?.trim()
  if (url && /^https:\/\//i.test(url)) {
    BrowserOpenURL(url)
  }
}

function handleExpand(): void {
  if (props.previewOnly || isUnavailable.value) return
  expanded.value = true
}
</script>

<template>
  <!-- ~ 内联页面安全阅读卡片 -->
  <!-- * 说明：默认收起展示来源域名、标题、尺寸与操作按钮；点击后展开强沙箱 iframe -->
  <!-- * 交互：支持一键展开/收起及调用系统浏览器打开外部网页 -->
  <!-- * 依赖：BrowserOpenURL 与服务端下发或预览态传入的 ForumPostEmbed -->
  <!-- * 边界：下架/不可用态不渲染任何 URL 信息；previewOnly 模式禁止展开外链 -->
  <section class="forum-embed-card" :class="{'is-expanded': expanded, 'is-unavailable': isUnavailable}">
    <!-- 下架或不可用占位 -->
    <div v-if="isUnavailable" class="embed-placeholder" role="status">
      <ShieldOff :size="15" aria-hidden="true" />
      <span>{{ unavailableText }}</span>
    </div>

    <!-- 默认收起态安全预览条 -->
    <div v-else-if="!expanded" class="embed-collapsed">
      <span class="embed-glyph" aria-hidden="true">
        <Globe :size="18" :stroke-width="1.75" />
      </span>

      <div class="embed-info">
        <div class="embed-title-row">
          <strong class="embed-title" :title="displayTitle">{{ displayTitle }}</strong>
          <span v-if="hostname" class="embed-domain-chip type-mono">{{ hostname }}</span>
          <span class="embed-safe-pill">
            <ShieldCheck :size="11.5" aria-hidden="true" />
            <span>沙箱隔离</span>
          </span>
        </div>
        <div class="embed-meta-row">
          <span class="embed-url type-mono" :title="embed!.url">{{ embed!.url }}</span>
          <span class="meta-dot" aria-hidden="true">·</span>
          <span class="embed-size type-mono">{{ sizeMetaText }}</span>
        </div>
      </div>

      <div class="embed-actions">
        <button
          v-if="!previewOnly"
          type="button"
          class="embed-btn is-primary"
          @click="handleExpand"
        >
          <Maximize2 :size="13" aria-hidden="true" />
          <span>展开加载网页</span>
        </button>
        <button
          type="button"
          class="embed-btn"
          title="在系统浏览器中打开"
          @click="openInSystemBrowser"
        >
          <ExternalLink :size="13" aria-hidden="true" />
          <span>在浏览器打开</span>
        </button>
      </div>
    </div>

    <!-- 展开态强沙箱容器 -->
    <div v-else class="embed-expanded">
      <header class="embed-bar">
        <div class="embed-bar-left">
          <Globe :size="15" class="bar-icon" aria-hidden="true" />
          <strong class="bar-title" :title="displayTitle">{{ displayTitle }}</strong>
          <span v-if="hostname" class="embed-domain-chip type-mono">{{ hostname }}</span>
        </div>
        <div class="embed-bar-actions">
          <button type="button" class="embed-btn is-ghost" @click="openInSystemBrowser">
            <ExternalLink :size="12.5" aria-hidden="true" />
            <span>浏览器打开</span>
          </button>
          <button type="button" class="embed-btn is-ghost" @click="expanded = false">
            <Minimize2 :size="12.5" aria-hidden="true" />
            <span>收起</span>
          </button>
        </div>
      </header>

      <div class="embed-fallback-notice">
        <AlertCircle :size="12.5" aria-hidden="true" />
        <span>若目标站禁止嵌入显示空白，</span>
        <button type="button" class="fallback-link" @click="openInSystemBrowser">
          点此用系统浏览器打开
        </button>
      </div>

      <div class="embed-stage" :class="{'is-compact': embed!.widthMode === 'compact'}">
        <div class="embed-frame-shell" :style="frameStyle">
          <iframe
            class="embed-iframe"
            :src="embed!.url"
            :title="displayTitle"
            sandbox="allow-scripts allow-same-origin allow-forms allow-popups allow-presentation"
            referrerpolicy="no-referrer"
            loading="lazy"
          />
        </div>
      </div>
    </div>
  </section>
</template>

<style scoped lang="scss">
.forum-embed-card {
  margin: 14px 0;
  border: 1px solid var(--ds-border-default);
  border-radius: 4px;
  background: var(--ds-bg-panel);
  overflow: hidden;

  &.is-unavailable {
    border-style: dashed;
    background: transparent;
  }
}

.embed-placeholder {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 12px 14px;
  font-size: 12.5px;
  color: var(--ds-text-muted);
}

.embed-collapsed {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 12px 14px;
  flex-wrap: wrap;
}

.embed-glyph {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 36px;
  height: 36px;
  border-radius: 4px;
  border: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-panel-elevated);
  color: var(--ds-brand);
  flex-shrink: 0;
}

.embed-info {
  flex: 1;
  min-width: 220px;
}

.embed-title-row {
  display: flex;
  align-items: center;
  gap: 7px;
  flex-wrap: wrap;
}

.embed-title {
  font-size: 14px;
  font-weight: 600;
  color: var(--ds-text-primary);
  line-height: 1.4;
}

.embed-domain-chip {
  padding: 0 6px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 3px;
  background: var(--ds-bg-panel-elevated);
  color: var(--ds-text-secondary);
  font-size: 11px;
  line-height: 18px;
}

.embed-safe-pill {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  font-size: 11px;
  color: var(--ds-success);
}

.embed-meta-row {
  display: flex;
  align-items: center;
  gap: 6px;
  margin-top: 4px;
  font-size: 11.5px;
  color: var(--ds-text-muted);
  min-width: 0;
}

.embed-url {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  max-width: 400px;
}

.meta-dot {
  opacity: 0.45;
  flex-shrink: 0;
}

.embed-size {
  flex-shrink: 0;
}

.embed-actions {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  flex-shrink: 0;
  margin-left: auto;
}

.embed-btn {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 30px;
  padding: 0 11px;
  border: 1px solid var(--ds-border-default);
  border-radius: 4px;
  background: var(--ds-bg-panel-elevated);
  color: var(--ds-text-primary);
  font: inherit;
  font-size: 12.5px;
  font-weight: 500;
  cursor: pointer;
  white-space: nowrap;
  transition: border-color 140ms ease, background-color 140ms ease, color 140ms ease;

  &:hover {
    border-color: var(--ds-border-strong);
    background: var(--ds-hover-bg);
  }

  &.is-primary {
    border-color: var(--ds-brand);
    background: var(--ds-brand);
    color: var(--ds-brand-contrast-text);

    &:hover {
      background: var(--ds-brand-hover);
      border-color: var(--ds-brand-hover);
    }
  }

  &.is-ghost {
    height: 26px;
    padding: 0 8px;
    font-size: 12px;
    border-color: transparent;
    background: transparent;
    color: var(--ds-text-secondary);

    &:hover {
      background: var(--ds-hover-bg);
      color: var(--ds-text-primary);
    }
  }
}

.embed-expanded {
  display: flex;
  flex-direction: column;
}

.embed-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 8px 12px;
  border-bottom: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-panel-elevated);
}

.embed-bar-left {
  display: flex;
  align-items: center;
  gap: 7px;
  min-width: 0;
  flex: 1;
}

.bar-icon {
  color: var(--ds-brand);
  flex-shrink: 0;
}

.bar-title {
  font-size: 13px;
  font-weight: 600;
  color: var(--ds-text-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.embed-bar-actions {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  flex-shrink: 0;
}

.embed-fallback-notice {
  display: flex;
  align-items: center;
  gap: 5px;
  padding: 6px 12px;
  border-bottom: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-panel);
  color: var(--ds-text-muted);
  font-size: 11.5px;

  > svg {
    flex-shrink: 0;
  }
}

.fallback-link {
  border: none;
  padding: 0;
  background: transparent;
  color: var(--ds-brand);
  font: inherit;
  font-size: inherit;
  font-weight: 500;
  text-decoration: underline;
  text-underline-offset: 2px;
  cursor: pointer;

  &:hover {
    opacity: 0.85;
  }
}

.embed-stage {
  padding: 0;
  background: var(--ds-bg-app);

  &.is-compact {
    padding: 12px;
    display: flex;
    justify-content: center;
  }
}

.embed-frame-shell {
  min-width: min(100%, 360px);
  max-width: 100%;
  background: #ffffff;
  overflow: hidden;

  .embed-stage.is-compact & {
    border: 1px solid var(--ds-border-default);
    border-radius: 4px;
  }
}

.embed-iframe {
  display: block;
  width: 100%;
  height: 100%;
  border: 0;
}
</style>

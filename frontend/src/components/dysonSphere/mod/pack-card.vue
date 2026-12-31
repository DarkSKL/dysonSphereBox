<script setup lang="ts">
import {AlertCircle, CheckCircle2, Download, Heart, PackageOpen, Trash2, Wrench, X} from '@lucide/vue'
import {computed, onActivated, onBeforeUnmount, onDeactivated, onMounted, ref} from 'vue'
import type {MarketCategory} from '../../../types/market'
import {backupHint} from '../../../services/dysonSphere/mod/installed-mod-repository'
import OrbitalLoader from '../../common/orbital-loader.vue'

// =============== 模组市场高密度方卡 ===============
// 说明：忠实延续原版 4~7 列高密度方卡视觉；作者行右侧以无框纯文字克制呈现中文分类，封面底栏保持原版深色半透明统计质感并融入点赞交互。
// 边界：卡片内部点赞、取消、修复与卸载按钮均阻断冒泡，不触发详情弹窗；极窄宽度自动收起“组件”文字防止挤压。

const props = withDefaults(defineProps<{
  packageKey: string
  title: string
  description: string
  imageUrl: string
  fileCount: number
  downloadCount: number
  author: string
  installed: boolean
  backedUp?: boolean
  installing: boolean
  cancellable: boolean
  failed: boolean
  conflicted: boolean
  progress: number
  progressStatus: string
  downloadSpeed: string
  failureMessage: string
  translationStatus?: string
  categories?: readonly MarketCategory[]
  likeCount?: number
  liked?: boolean
  likeBusy?: boolean
  showCommunityMeta?: boolean
}>(), {
  categories: () => [],
  likeCount: 0,
  liked: false,
  likeBusy: false,
  showCommunityMeta: true,
})

const emit = defineEmits<{
  (event: 'open', key: string): void
  (event: 'uninstall', key: string): void
  (event: 'repair', key: string): void
  (event: 'cancel', key: string): void
  (event: 'description-visible', key: string, visible: boolean): void
  (event: 'retry-translation'): void
  (event: 'toggle-like', key: string): void
}>()

// =============== 数值与分类文案 ===============
function formatCompact(value: number): string {
  const num = Number.isFinite(value) && value > 0 ? Math.floor(value) : 0
  if (num >= 10000) return `${(num / 10000).toFixed(num >= 100000 ? 0 : 1)}w`
  if (num >= 1000) return `${(num / 1000).toFixed(num >= 10000 ? 0 : 1)}k`
  return String(num)
}

const primaryCategoryName = computed(() => props.categories?.[0]?.name || '')
const secondaryCategoryName = computed(() => props.categories?.[1]?.name || '')
const allCategoryNames = computed(() => (props.categories ?? []).map((cat) => cat.name).join(' / '))
const compactDownloads = computed(() => formatCompact(props.downloadCount))
// 说明：市场返回当前包版本的下载数，悬停与读屏共用同一口径。
const versionDownloadLabel = computed(() => `当前版本下载 ${props.downloadCount.toLocaleString('zh-CN')} 次`)
const compactLikes = computed(() => formatCompact(props.likeCount))

function handleLikeClick(): void {
  if (props.likeBusy || !props.showCommunityMeta) return
  emit('toggle-like', props.packageKey)
}

// 说明：只观察描述所在元素，不预取视口之外的卡片；缓存页停用和卸载时清理观察器。
const descriptionElement = ref<HTMLElement | null>(null)
let descriptionObserver: IntersectionObserver | undefined
function observeDescription(): void {
  descriptionObserver?.disconnect()
  if (!descriptionElement.value) return
  descriptionObserver = new IntersectionObserver((entries) => {
    emit('description-visible', props.packageKey, entries.some((entry) => entry.isIntersecting))
  })
  descriptionObserver.observe(descriptionElement.value)
}
function stopObservingDescription(): void {
  descriptionObserver?.disconnect()
  emit('description-visible', props.packageKey, false)
}
onMounted(observeDescription)
onActivated(observeDescription)
onDeactivated(stopObservingDescription)
onBeforeUnmount(stopObservingDescription)
</script>

<template>
  <!-- ~ 模组方卡 -->
  <!-- * 说明：保留原版头部三行文字排版，作者行右置纯文字中文分类；封面底栏统一采用原版深色半透明统计条样式展示点赞、组件数与下载数 -->
  <!-- * 交互：点击卡片打开详情；点赞与安装操作均独立触发并阻止冒泡 -->
  <!-- * 依赖：依赖父级传入的 RemoteModPackageDTO 字段、中文分类解析结果与跨版本点赞态 -->
  <!-- * 边界：旧版服务器降级时隐藏点赞与分类；安装冲突或失败时由底部提示条替代底栏统计 -->
  <div
    class="mod-pack-card group ds-bracket-hover"
    :class="{ 'is-installed': installed, 'is-installing': installing, 'is-failed': failed, 'is-conflicted': conflicted }"
    role="button"
    tabindex="0"
    @click="!installing && $emit('open', packageKey)"
    @keydown.enter.self.prevent="!installing && $emit('open', packageKey)"
    @keydown.space.self.prevent="!installing && $emit('open', packageKey)"
  >
    <div class="mod-pack-card__header flex shrink-0 flex-col p-2.5">
      <div class="flex min-w-0 items-start justify-between gap-2">
        <div class="min-w-0 flex-1">
          <h3 class="mod-pack-card__title truncate text-sm font-semibold" :title="title">{{ title }}</h3>
          <p ref="descriptionElement" class="mod-pack-card__description mt-1 line-clamp-1 text-xs leading-5" :title="description">{{ description }}</p>
          <n-button
            v-if="translationStatus === 'error'"
            text
            size="tiny"
            title="翻译暂不可用，已显示原文。请检查登录状态后重试。"
            @click.stop="$emit('retry-translation')"
            @keydown.enter.stop
            @keydown.space.stop
          >重试翻译</n-button>
        </div>
        <!-- * 说明：右上角依次为翻译加载圈与安装相关操作；加载圈仅表示状态，不可点击 -->
        <div
          v-if="translationStatus === 'loading' || cancellable || (!installing && (conflicted || installed))"
          class="flex shrink-0 items-center gap-1"
        >
          <span
            v-if="translationStatus === 'loading'"
            class="mod-pack-card__translating grid h-7 w-5 place-items-center"
            role="status"
            aria-label="正在翻译"
            title="正在翻译"
          >
            <OrbitalLoader size="xs" tone="inherit" />
          </span>
          <button
            v-if="cancellable"
            class="mod-pack-card__icon-action grid h-7 w-7 shrink-0 place-items-center rounded opacity-100 transition"
            type="button"
            title="取消安装"
            @click.stop="$emit('cancel', packageKey)"
          >
            <X :size="14" :stroke-width="1.8" />
          </button>
          <button
            v-else-if="conflicted && !installing"
            class="mod-pack-card__icon-action is-warning grid h-7 w-7 shrink-0 place-items-center rounded opacity-100 transition"
            type="button"
            title="修复安装冲突"
            @click.stop="$emit('repair', packageKey)"
          >
            <Wrench :size="14" :stroke-width="1.8" />
          </button>
          <button
            v-else-if="installed && !installing"
            class="mod-pack-card__icon-action is-danger grid h-7 w-7 shrink-0 place-items-center rounded opacity-0 transition group-hover:opacity-100"
            type="button"
            title="卸载"
            @click.stop="$emit('uninstall', packageKey)"
          >
            <Trash2 :size="14" :stroke-width="1.8" />
          </button>
        </div>
      </div>

      <!-- * 说明：作者行右侧无框纯文字展示中文分类，保持原版头部呼吸感 -->
      <div class="mod-pack-card__meta-row mt-1">
        <p class="mod-pack-card__author truncate text-[11px]" :title="author || '未知作者'">{{ author || '未知作者' }}</p>
        <span
          v-if="showCommunityMeta && primaryCategoryName"
          class="mod-pack-card__cat-text"
          :title="`分类：${allCategoryNames}`"
        >
          <span>{{ primaryCategoryName }}</span>
          <span v-if="secondaryCategoryName" class="mod-pack-card__cat-secondary">· {{ secondaryCategoryName }}</span>
        </span>
      </div>
    </div>

    <div v-if="installing" class="mod-pack-card__progress-track h-1">
      <div class="mod-pack-card__progress h-full transition-all duration-300" :style="{width: `${progress}%`}"></div>
    </div>
    <div v-else-if="failed || conflicted" class="mod-pack-card__progress-track is-danger h-1">
      <div class="mod-pack-card__progress is-danger h-full w-full"></div>
    </div>

    <div class="mod-pack-card__media relative grid flex-1 place-items-center border-t">
      <img
        v-if="imageUrl"
        class="absolute inset-0 h-full w-full object-cover"
        :src="imageUrl"
        :alt="title"
        loading="lazy"
      />
      <div v-else class="mod-pack-emblem" :class="{'is-backed-up': backedUp}">
        <Wrench :size="30" :stroke-width="1.7" />
      </div>

      <!-- * 说明：显示点赞和统计；安装中移除底栏，给窄卡片的取消操作留出点击区域。 -->
      <div v-if="!installing && !failed && !conflicted" class="mod-pack-card__bottom-bar">
        <button
          v-if="showCommunityMeta"
          type="button"
          class="mod-pack-card__stat mod-pack-card__like-btn"
          :class="{'is-liked': liked, 'is-busy': likeBusy}"
          :disabled="likeBusy"
          :aria-pressed="liked"
          :aria-label="liked ? `取消点赞（当前 ${likeCount}）` : `点赞（当前 ${likeCount}）`"
          :title="liked ? `已赞 · ${likeCount.toLocaleString('zh-CN')} 次点赞（点击取消）` : `点赞 · ${likeCount.toLocaleString('zh-CN')} 次点赞`"
          @click.stop="handleLikeClick"
          @keydown.enter.stop
          @keydown.space.stop
        >
          <Heart
            :size="11"
            :stroke-width="2"
            class="mod-pack-card__like-icon"
            :fill="liked ? 'currentColor' : 'none'"
            aria-hidden="true"
          />
          <span class="type-display">{{ compactLikes }}</span>
        </button>

        <div class="mod-pack-card__stats">
          <div class="mod-pack-card__stat" :title="`包含 ${fileCount} 个组件`">
            <PackageOpen :size="11" :stroke-width="1.8" aria-hidden="true" />
            <span class="type-display">{{ fileCount }}</span>
            <span class="mod-pack-card__stat-unit">个组件</span>
          </div>
          <div class="mod-pack-card__stat" role="img" :aria-label="versionDownloadLabel" :title="versionDownloadLabel">
            <Download :size="11" :stroke-width="1.8" aria-hidden="true" />
            <span class="type-display">{{ compactDownloads }}</span>
          </div>
        </div>
      </div>

      <span
        v-if="backedUp && !installing && !conflicted"
        class="mod-pack-card__status-badge absolute right-2 top-2 flex h-7 items-center rounded bg-[var(--ds-bg-panel)] px-1 text-[11px] text-[var(--ds-text-primary)]"
        :title="backupHint"
      >已备份</span>
      <div
        v-else-if="installed && !conflicted && !failed && !installing"
        class="mod-pack-card__status-badge is-success absolute right-2 top-2 flex h-7 w-7 items-center justify-center rounded"
        title="已安装"
      >
        <CheckCircle2 :size="12" :stroke-width="1.9" />
      </div>
      <button
        v-if="conflicted && !installing"
        class="mod-pack-card__status-badge is-warning absolute right-2 top-2 flex h-7 w-7 items-center justify-center rounded transition"
        type="button"
        title="修复安装冲突"
        @click.stop="$emit('repair', packageKey)"
      >
        <Wrench :size="12" :stroke-width="1.9" />
      </button>
      <div
        v-else-if="failed && !installing"
        class="mod-pack-card__status-badge is-warning absolute right-2 top-2 flex h-7 w-7 items-center justify-center rounded"
        :title="conflicted ? '待处理冲突' : '安装失败'"
      >
        <AlertCircle :size="12" :stroke-width="1.9" />
      </div>
      <div v-if="installing" class="mod-pack-card__installing absolute inset-0 grid place-items-center backdrop-blur-sm">
        <div class="mod-pack-card__install-content text-center">
          <p class="mod-pack-card__title max-w-[9rem] truncate text-sm font-semibold" :title="progressStatus">
            {{ progressStatus || '安装中' }}
          </p>
          <div class="mod-pack-card__install-controls">
            <p class="mod-pack-card__description mod-pack-card__install-metrics mt-1 text-xs" :title="downloadSpeed">
              <span>{{ Math.floor(progress) }}%</span><template v-if="downloadSpeed">
                <span class="mod-pack-card__install-separator" aria-hidden="true"> · </span><span>{{ downloadSpeed }}</span>
              </template>
            </p>
            <button class="mod-pack-card__cancel mt-2 px-2 py-1 text-xs" type="button" @click.stop="$emit('cancel', packageKey)">
              取消
            </button>
          </div>
        </div>
      </div>
      <div v-else-if="failed || conflicted" class="mod-pack-card__failure absolute inset-x-2 bottom-2 px-2 py-1">
        <p class="truncate text-xs font-semibold">{{ progressStatus || (conflicted ? '待处理冲突' : '安装失败') }}</p>
        <p class="mt-0.5 line-clamp-2 text-[11px] leading-4">{{ failureMessage || progressStatus || '请稍后重试。' }}</p>
      </div>
    </div>
  </div>
</template>

<style scoped lang="scss">
.mod-pack-card {
  @apply flex aspect-square w-full flex-col overflow-hidden rounded text-left transition;
  container-type: inline-size;
  --card-border-color: var(--ds-border-subtle);
  background: var(--ds-bg-panel);
  box-shadow: inset 0 1px 0 rgb(255 255 255 / 0.02);

  // 说明：卡片需 overflow: hidden 裁剪预览图，改用 ::before 内描边使 ::after 括角流光与外圆角重合且位于封面之上。
  &::before {
    content: '';
    position: absolute;
    inset: 0;
    z-index: 2;
    border-radius: inherit;
    box-shadow: inset 0 0 0 1px var(--card-border-color);
    pointer-events: none;
    transition: box-shadow 160ms ease;
  }

  &::after {
    z-index: 3;
  }

  &:hover {
    --bracket-color: var(--ds-border-strong);
  }

  &.is-failed {
    --bracket-color: var(--ds-error);
    --card-border-color: var(--ds-error-border);
  }

  &.is-conflicted {
    --bracket-color: var(--ds-warning);
  }

  &.is-failed::after,
  &.is-conflicted::after {
    --bracket-len: var(--bracket-size);
  }
}

.mod-pack-card__header {
  background: linear-gradient(180deg, var(--ds-bg-panel-elevated), var(--ds-bg-panel));
}

.mod-pack-card__title {
  color: var(--ds-text-primary);
}

.mod-pack-card__description {
  color: var(--ds-text-secondary);
}

.mod-pack-card__meta-row {
  display: flex;
  min-width: 0;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.mod-pack-card__author {
  min-width: 0;
  flex: 1 1 auto;
  color: var(--ds-text-muted);
}

.mod-pack-card__cat-text {
  display: inline-flex;
  max-width: 55%;
  flex-shrink: 0;
  align-items: center;
  gap: 3px;
  overflow: hidden;
  color: var(--ds-text-muted);
  font-size: 11px;
  line-height: 1.2;
  white-space: nowrap;

  > span {
    overflow: hidden;
    text-overflow: ellipsis;
  }
}

.mod-pack-card__cat-secondary {
  flex-shrink: 1;
}

.mod-pack-card__translating {
  color: var(--ds-text-muted);
}

.mod-pack-card__icon-action,
.mod-pack-card__cancel {
  border: 1px solid var(--ds-border-default);
  background: var(--ds-bg-panel);
  color: var(--ds-text-secondary);

  &:hover {
    border-color: var(--ds-border-strong);
    background: var(--ds-hover-bg);
    color: var(--ds-brand);
  }
}

.mod-pack-card__icon-action.is-warning {
  color: var(--ds-warning);
}

.mod-pack-card__icon-action.is-danger {
  color: var(--ds-error);
}

.mod-pack-card__progress-track {
  background: var(--ds-pressed-bg);
}

.mod-pack-card__progress {
  background: var(--ds-brand);
}

.mod-pack-card__progress-track.is-danger {
  background: var(--ds-error-bg);
}

.mod-pack-card__progress.is-danger {
  background: var(--ds-error);
}

.mod-pack-card__media {
  border-color: var(--ds-border-subtle);
  background: var(--ds-bg-shell);
}

// 封面底栏：统一沿用原版深色半透明统计条样式，保持高密度网格下的视觉克制
.mod-pack-card__bottom-bar {
  position: absolute;
  inset-inline: 8px;
  bottom: 8px;
  z-index: 1;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 4px;
  min-width: 0;
}

.mod-pack-card__stats {
  display: inline-flex;
  min-width: 0;
  margin-left: auto;
  align-items: center;
  gap: 4px;
}

.mod-pack-card__stat {
  display: inline-flex;
  height: 22px;
  flex-shrink: 0;
  align-items: center;
  gap: 4px;
  padding: 0 7px;
  border: 1px solid rgb(255 255 255 / 0.32);
  border-radius: 3px;
  background: rgb(6 6 12 / 0.72);
  color: #eef1ff;
  font-size: 11px;
  line-height: 1;
  white-space: nowrap;
  box-shadow: 0 6px 16px rgb(0 0 0 / 0.18);
  text-shadow: 0 1px 2px rgb(0 0 0 / 0.38);
}

.mod-pack-card__like-btn {
  cursor: pointer;
  transition:
    border-color 140ms ease,
    background-color 140ms ease,
    color 140ms ease,
    transform 100ms ease;

  &:hover:not(:disabled) {
    border-color: rgb(255 255 255 / 0.56);
    background: rgb(12 14 24 / 0.86);
  }

  &:active:not(:disabled) {
    transform: scale(0.96);
  }

  &.is-liked {
    border-color: rgb(255 196 100 / 0.52);
    color: #ffe3a6;

    .mod-pack-card__like-icon {
      color: #ffc15a;
    }
  }

  &.is-busy,
  &:disabled {
    cursor: wait;
    opacity: 0.65;
  }
}

.mod-pack-card__stat-unit {
  font-size: 10.5px;
  opacity: 0.88;
}

// 紧凑宽度下自动隐藏“个组件”与次分类，确保 7 列高密度网格单行不折行
@container (max-width: 238px) {
  .mod-pack-card__stat-unit {
    display: none;
  }
}

@container (max-width: 224px) {
  .mod-pack-card__cat-secondary {
    display: none;
  }
}

.mod-pack-card__status-badge {
  border: 1px solid var(--ds-border-default);
  box-shadow: 0 6px 16px rgb(0 0 0 / 0.18);
}

.mod-pack-card__status-badge.is-success {
  border-color: var(--ds-success-border);
  background: var(--ds-success-bg);
  color: var(--ds-success);
}

.mod-pack-card__status-badge.is-warning {
  border-color: var(--ds-warning-border);
  background: var(--ds-warning-bg);
  color: var(--ds-warning);

  &:hover {
    background: var(--ds-pressed-bg);
  }
}

.mod-pack-card__installing {
  background: var(--ds-overlay-bg);
}

.mod-pack-card__failure {
  border: 1px solid var(--ds-error-border);
  background: var(--ds-overlay-bg);
  backdrop-filter: blur(6px);
  color: var(--ds-text-primary);
  box-shadow: 0 8px 20px rgb(0 0 0 / 0.2);
}

// 窄卡的备份角标沿用安装角标的位置，只缩小占位图，给右上角和底部操作留出空间。
@container (max-width: 185px) {
  // 安装时为两行进度和完整的取消按钮留出高度，卡片外框仍为正方形。
  .is-installing {
    .mod-pack-card__header {
      padding-block: 6px;

      .mod-pack-card__description {
        display: none;
      }
    }

    .mod-pack-card__progress-track {
      flex-shrink: 0;
    }

    .mod-pack-card__media {
      min-height: 0;
    }
  }

  .mod-pack-card__installing {
    padding: 4px 6px;
  }

  .mod-pack-card__install-content {
    min-width: 0;
    width: 100%;

    .mod-pack-card__title {
      margin-inline: auto;
    }
  }

  .mod-pack-card__install-controls {
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto;
    align-items: center;
    gap: 4px;
    margin-top: 3px;
  }

  .mod-pack-card__install-metrics {
    margin: 0;
    line-height: 14px;

    > span {
      display: block;
    }

    > .mod-pack-card__install-separator {
      display: none;
    }
  }

  .mod-pack-card__cancel {
    flex-shrink: 0;
    min-height: 26px;
    margin: 0;
    white-space: nowrap;
  }

  .mod-pack-emblem.is-backed-up {
    align-self: start;
    width: 36px;
    height: 36px;
    margin-top: 8px;

    svg {
      width: 20px;
      height: 20px;
    }
  }
}

.mod-pack-emblem {
  @apply grid h-16 w-16 place-items-center rounded text-3xl font-semibold;
  border: 1px solid var(--ds-border-default);
  background: var(--ds-bg-panel-elevated);
  color: var(--ds-text-primary);
  box-shadow: inset 0 0 0 6px var(--ds-hover-bg);
}
</style>

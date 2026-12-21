<script setup lang="ts">
import {Download, Heart, Star} from '@lucide/vue'
import {computed} from 'vue'
import {isBlueprintPack} from '../../../services/market'
import type {ResourceSummary} from '../../../types/market'
import CommunityEmojiText from '../../common/community-emoji-text.vue'
import MarketCover from './market-cover.vue'
import {
  authorDisplayName,
  formatCompactCount,
  formatRating,
  resourceTypeMeta,
} from './market-helpers'

// =============== 资源市场无外框画廊卡片 ===============
// 说明：沿用论坛广场 ForumPostCard 的「上 16:9 独立封面画幅 + 下方画布直排排版」无外框画廊结构，
//       彻底去除外层套框与贴纸胶囊；简介收拢至封面悬停幕布，常态保持清爽画面与紧凑高度。
// 边界：点击点赞按钮阻止事件冒泡；无封面时自动切换柔和底面文字对比度；无简介时悬停不弹出空遮罩。

const props = withDefaults(defineProps<{
  readonly item: ResourceSummary
  readonly getCoverUrl?: (item: ResourceSummary) => Promise<string>
  readonly likeBusy?: boolean
  readonly showTypeBadge?: boolean
  /** 本机导入同步态（可选，缺省为未导入） */
  readonly importStatus?: 'none' | 'imported' | 'updatable'
}>(), {
  likeBusy: false,
  showTypeBadge: true,
  importStatus: 'none',
})

const emit = defineEmits<{
  (event: 'open', item: ResourceSummary): void
  (event: 'toggle-like', item: ResourceSummary): void
}>()

const typeMeta = computed(() => resourceTypeMeta(props.item.resourceType))
const isPack = computed(() => isBlueprintPack(props.item))
const categoryLabel = computed(() => {
  if (props.item.resourceType === 'mod' && props.item.modCategoryNames?.length) {
    return props.item.modCategoryNames[0]
  }
  return props.item.categoryName || ''
})
const captionHint = computed(() => {
  const parts: string[] = []
  const cat = categoryLabel.value.trim()
  if (cat) parts.push(cat)
  if (isPack.value && !cat.includes('整合包')) parts.push('整合包')
  return parts.join(' · ')
})
const ratingText = computed(() => formatRating(props.item.ratingAvg, props.item.ratingCount))
const authorName = computed(() => authorDisplayName(props.item.author))
const summaryText = computed(() => (props.item.summary || '').trim())
const hasSummary = computed(() => summaryText.value.length > 0)
const summaryKicker = computed(() => (
  [props.showTypeBadge ? typeMeta.value.shortLabel : '', captionHint.value].filter(Boolean).join(' · ')
))

const barToneClass = computed(() => {
  switch (props.item.resourceType) {
    case 'blueprint':
      return 'tone-brand'
    case 'save':
      return 'tone-save'
    case 'mecha':
      return 'tone-gold'
    case 'shell':
      return 'tone-info'
    case 'mod':
      return 'tone-emerald'
  }
})
</script>

<template>
  <!-- ~ 资源市场无外框画廊卡片 -->
  <!-- * 说明：16:9 封面独立成帧，常态底部柔光渐隐放纯文字类型/分类/版本号，悬停时浮现简介幕布；下方直排标题与作者/评分/下载/点赞 -->
  <!-- * 交互：整卡点击或键盘回车/空格打开详情；悬停或聚焦封面查看简介；右下点赞按钮阻断冒泡切换点赞态 -->
  <!-- * 依赖：依赖 ResourceSummary、isBlueprintPack、CommunityEmojiText 与 MarketCover -->
  <!-- * 边界：无外层边框与贴纸胶囊；无简介时不展示空遮罩；封面无图时自动使用柔面配色保证昼夜对比度 -->
  <article
    class="market-gallery-card"
    :class="{'has-summary': hasSummary}"
    role="button"
    tabindex="0"
    :aria-label="`${item.title}，${typeMeta.label}`"
    @click="emit('open', item)"
    @keydown.enter.prevent="emit('open', item)"
    @keydown.space.prevent="emit('open', item)"
  >
    <div class="market-gallery-card__frame">
      <MarketCover v-slot="{hasVisibleCover}" :resource="item" :get-cover-url="getCoverUrl">
        <span
          v-if="importStatus !== 'none'"
          class="cover-sync-badge"
          :class="[`is-${importStatus}`, {'is-soft-surface': !hasVisibleCover}]"
          :title="importStatus === 'updatable' ? '本机已导入旧版本，有新版本可更新' : '已导入至本机'"
        >
          <i class="cover-sync-badge__dot" aria-hidden="true" />
          <span>{{ importStatus === 'updatable' ? '可更新' : '已导入' }}</span>
        </span>
        <div class="cover-veil" :class="{'is-soft-surface': !hasVisibleCover}" aria-hidden="true" />
        <div class="cover-caption" :class="{'is-soft-surface': !hasVisibleCover}">
          <span
            class="cover-meta-left"
            :title="[typeMeta.label, captionHint].filter(Boolean).join(' · ')"
          >
            <i class="cat-bar-mark" :class="barToneClass" aria-hidden="true" />
            <span v-if="showTypeBadge" class="cover-type-name">{{ typeMeta.shortLabel }}</span>
            <span v-if="captionHint" class="cover-cat-hint">
              {{ showTypeBadge ? `· ${captionHint}` : captionHint }}
            </span>
          </span>

          <span v-if="item.versionLabel" class="cover-version type-mono" :title="`版本 ${item.versionLabel}`">
            {{ item.versionLabel }}
          </span>
        </div>

        <!-- 封面悬停简介幕布（仅在填写了简介时渲染，常态隐匿不遮挡封面画面） -->
        <div
          v-if="hasSummary"
          class="cover-summary-sheet"
          :class="{'is-soft-surface': !hasVisibleCover}"
        >
          <div v-if="summaryKicker || item.versionLabel" class="cover-summary-kicker">
            <span class="cover-summary-kicker-left">
              <i class="cat-bar-mark" :class="barToneClass" aria-hidden="true" />
              <span>{{ summaryKicker || typeMeta.shortLabel }}</span>
            </span>
            <span v-if="item.versionLabel" class="cover-summary-version type-mono">
              {{ item.versionLabel }}
            </span>
          </div>
          <div class="cover-summary-text">
            <CommunityEmojiText :text="summaryText" :allow-large="false" />
          </div>
        </div>
      </MarketCover>
    </div>

    <div class="market-gallery-card__body">
      <h3 class="market-gallery-card__title" :title="item.title">{{ item.title }}</h3>

      <div class="market-gallery-card__foot">
        <span class="market-gallery-card__author" :title="authorName">{{ authorName }}</span>

        <div class="market-gallery-card__metrics">
          <span
            class="market-gallery-card__metric"
            :class="{'is-rated': item.ratingCount > 0}"
            :title="item.ratingCount > 0 ? `综合评分 ${ratingText}（${item.ratingCount} 条评价）` : '暂无评分'"
          >
            <Star
              :size="11.5"
              :stroke-width="1.9"
              class="market-gallery-card__star"
              :fill="item.ratingCount > 0 ? 'currentColor' : 'none'"
              aria-hidden="true"
            />
            <span class="type-display">{{ ratingText }}</span>
          </span>

          <span class="market-gallery-card__metric" :title="`累计下载 ${item.downloadCount.toLocaleString('zh-CN')} 次`">
            <Download :size="11.5" :stroke-width="1.85" aria-hidden="true" />
            <span class="type-display">{{ formatCompactCount(item.downloadCount) }}</span>
          </span>

          <button
            type="button"
            class="market-gallery-card__like"
            :class="{'is-liked': item.likedByMe}"
            :disabled="likeBusy"
            :aria-pressed="item.likedByMe"
            :aria-label="item.likedByMe ? `取消点赞（${item.likeCount}）` : `点赞（${item.likeCount}）`"
            :title="item.likedByMe ? `已赞 · ${item.likeCount} 次` : `点赞 · ${item.likeCount} 次`"
            @click.stop="emit('toggle-like', item)"
            @keydown.enter.stop
            @keydown.space.stop
          >
            <Heart
              :size="11.5"
              :stroke-width="2"
              class="market-gallery-card__heart"
              :fill="item.likedByMe ? 'currentColor' : 'none'"
              aria-hidden="true"
            />
            <span class="type-display">{{ formatCompactCount(item.likeCount) }}</span>
          </button>
        </div>
      </div>
    </div>
  </article>
</template>

<style scoped lang="scss">
.market-gallery-card {
  display: flex;
  flex-direction: column;
  gap: 9px;
  width: 100%;
  min-width: 0;
  text-align: left;
  cursor: pointer;
  outline: none;
  transition: transform 180ms cubic-bezier(0.22, 1, 0.36, 1);

  &:active {
    transform: scale(0.985);
    transition: transform 100ms ease-out;
  }

  &:hover .market-gallery-card__frame,
  &:focus-visible .market-gallery-card__frame {
    --cover-border-color: rgb(15 23 42 / 0.14);
  }

  &:hover :deep(.market-cover__img),
  &:hover :deep(.market-cover__base),
  &:hover :deep(.market-cover__emblem) {
    transform: scale(1.025);
    transition-duration: 420ms;
    transition-timing-function: cubic-bezier(0.22, 1, 0.36, 1);
  }

  &.has-summary:hover .cover-summary-sheet,
  &.has-summary:focus-visible .cover-summary-sheet {
    opacity: 1;
    transform: translateY(0);
  }

  &.has-summary:hover .cover-caption,
  &.has-summary:focus-visible .cover-caption {
    opacity: 0;
    transform: translateY(4px);
  }

  &.has-summary:hover .cover-veil,
  &.has-summary:focus-visible .cover-veil {
    opacity: 0;
  }

  &:hover .market-gallery-card__title,
  &:focus-visible .market-gallery-card__title {
    color: var(--ds-brand);
  }
}

.market-gallery-card__frame {
  --cover-border-color: rgb(15 23 42 / 0.08);
  position: relative;
  width: 100%;
  overflow: hidden;
  border-radius: 6px;
  background: var(--ds-bg-panel);

  :deep(.market-cover__img),
  :deep(.market-cover__base),
  :deep(.market-cover__emblem) {
    transition:
      opacity 220ms ease-out,
      transform 420ms cubic-bezier(0.22, 1, 0.36, 1);
  }

  &::before {
    content: '';
    position: absolute;
    inset: 0;
    z-index: 3;
    border-radius: inherit;
    box-shadow: inset 0 0 0 1px var(--cover-border-color);
    pointer-events: none;
    transition: box-shadow 180ms ease;
  }

  &::after {
    z-index: 4;
  }
}

:root[data-theme='dark'] .market-gallery-card {
  &:hover .market-gallery-card__frame,
  &:focus-visible .market-gallery-card__frame {
    --cover-border-color: rgb(255 255 255 / 0.14);
  }
}

:root[data-theme='dark'] .market-gallery-card__frame {
  --cover-border-color: rgb(255 255 255 / 0.07);
}

.cover-sync-badge {
  position: absolute;
  top: 8px;
  right: 8px;
  z-index: 3;
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 20px;
  padding: 0 7px;
  border-radius: 4px;
  background: rgb(8 12 22 / 0.66);
  border: 1px solid rgb(255 255 255 / 0.14);
  color: rgb(245 247 255 / 0.94);
  font-size: 10.5px;
  font-weight: 600;
  line-height: 1;
  pointer-events: none;

  &.is-soft-surface {
    background: color-mix(in srgb, var(--ds-bg-panel-elevated) 92%, transparent);
    border-color: var(--ds-border-default);
    color: var(--ds-text-primary);
  }
}

.cover-sync-badge__dot {
  width: 5px;
  height: 5px;
  border-radius: 50%;
  flex-shrink: 0;
  background: var(--ds-res-on);

  .cover-sync-badge.is-updatable & {
    background: var(--ds-warning);
  }
}

.cover-veil {
  position: absolute;
  inset: auto 0 0 0;
  z-index: 2;
  height: 40px;
  background: linear-gradient(
    to top,
    rgb(4 8 18 / 0.54) 0%,
    rgb(4 8 18 / 0.18) 56%,
    transparent 100%
  );
  pointer-events: none;
  transition: opacity 200ms ease;

  &.is-soft-surface {
    height: 34px;
    background: linear-gradient(
      to top,
      color-mix(in srgb, var(--ds-bg-panel) 78%, transparent) 0%,
      transparent 100%
    );
  }
}

.cover-caption {
  position: absolute;
  inset: auto 10px 8px 10px;
  z-index: 2;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  pointer-events: none;
  color: rgb(245 247 255 / 0.94);
  text-shadow: 0 1px 2px rgb(0 0 0 / 0.5);
  transition:
    color 180ms ease,
    opacity 180ms ease,
    transform 220ms cubic-bezier(0.22, 1, 0.36, 1);

  &.is-soft-surface {
    color: var(--ds-text-secondary);
    text-shadow: none;
  }
}

.cover-meta-left {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  min-width: 0;
  font-size: 11px;
  font-weight: 500;
  line-height: 1.2;
}

.cover-type-name {
  flex-shrink: 0;
  font-weight: 600;
}

.cover-cat-hint {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 10.5px;
  opacity: 0.84;
}

.cat-bar-mark {
  display: inline-block;
  width: 2px;
  height: 10px;
  border-radius: 1px;
  flex-shrink: 0;

  &.tone-brand { background: var(--ds-brand); }
  &.tone-emerald { background: var(--ds-res-on); }
  &.tone-gold { background: var(--ds-folder-accent); }
  &.tone-save { background: var(--ds-save-accent); }
  &.tone-info { background: var(--ds-info); }
}

.cover-caption:not(.is-soft-surface) .cat-bar-mark.tone-brand {
  background: rgb(245 247 255 / 0.84);
}

:root[data-theme='dark'] .cover-caption:not(.is-soft-surface) .cat-bar-mark.tone-brand {
  background: var(--ds-brand);
}

.cover-version {
  flex-shrink: 0;
  max-width: 72px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 10.5px;
  line-height: 1;
  opacity: 0.86;
}

// =============== 封面悬停简介幕布 ===============
.cover-summary-sheet {
  position: absolute;
  inset: 0;
  z-index: 2;
  display: flex;
  flex-direction: column;
  justify-content: flex-end;
  gap: 5px;
  padding: 30px 11px 9px;
  background: linear-gradient(
    to top,
    rgb(5 9 18 / 0.9) 0%,
    rgb(5 9 18 / 0.72) 56%,
    rgb(5 9 18 / 0.16) 100%
  );
  backdrop-filter: blur(4px);
  -webkit-backdrop-filter: blur(4px);
  color: rgb(242 246 255 / 0.95);
  opacity: 0;
  transform: translateY(6px);
  pointer-events: none;
  transition:
    opacity 200ms cubic-bezier(0.22, 1, 0.36, 1),
    transform 240ms cubic-bezier(0.22, 1, 0.36, 1);

  &.is-soft-surface {
    background: linear-gradient(
      to top,
      color-mix(in srgb, var(--ds-bg-panel-elevated) 95%, transparent) 0%,
      color-mix(in srgb, var(--ds-bg-panel-elevated) 84%, transparent) 62%,
      color-mix(in srgb, var(--ds-bg-panel-elevated) 24%, transparent) 100%
    );
    color: var(--ds-text-primary);
  }
}

:root[data-theme='dark'] .cover-summary-sheet.is-soft-surface {
  background: linear-gradient(
    to top,
    rgb(6 11 22 / 0.92) 0%,
    rgb(6 11 22 / 0.76) 58%,
    rgb(6 11 22 / 0.2) 100%
  );
  color: rgb(240 245 255 / 0.94);
}

.cover-summary-kicker {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  min-width: 0;
  font-size: 10.5px;
  line-height: 1.2;
  color: rgb(212 224 246 / 0.76);

  .cover-summary-sheet.is-soft-surface & {
    color: var(--ds-text-muted);
  }
}

.cover-summary-kicker-left {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  min-width: 0;

  span {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
}

.cover-summary-version {
  flex-shrink: 0;
  max-width: 72px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 10px;
  opacity: 0.85;
}

.cover-summary-text {
  margin: 0;
  font-size: 12px;
  line-height: 1.48;
  display: -webkit-box;
  -webkit-line-clamp: 3;
  -webkit-box-orient: vertical;
  overflow: hidden;
  word-break: break-word;

  :deep(.community-emoji-text) {
    display: inline;
    white-space: normal;
  }

  :deep(.community-emoji) {
    width: 15px;
    height: 15px;
    margin: 0 1px;
    vertical-align: -2.5px;
  }
}

.cover-summary-sheet:not(.is-soft-surface) .cat-bar-mark.tone-brand {
  background: rgb(245 247 255 / 0.84);
}

:root[data-theme='dark'] .cover-summary-sheet:not(.is-soft-surface) .cat-bar-mark.tone-brand {
  background: var(--ds-brand);
}

.market-gallery-card__body {
  display: flex;
  flex: 1;
  flex-direction: column;
  gap: 4px;
  min-width: 0;
  padding: 0 2px;
}

.market-gallery-card__title {
  margin: 0;
  color: var(--ds-text-primary);
  font-size: 13.5px;
  font-weight: 600;
  line-height: 1.42;
  letter-spacing: -0.015em;
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow: hidden;
  transition: color 140ms ease;
}

.market-gallery-card__foot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  min-width: 0;
  margin-top: auto;
  padding-top: 2px;
}

.market-gallery-card__author {
  min-width: 0;
  flex: 1 1 auto;
  color: var(--ds-text-muted);
  font-size: 11.5px;
  line-height: 1.2;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.market-gallery-card__metrics {
  display: inline-flex;
  flex-shrink: 0;
  align-items: center;
  gap: 9px;
}

.market-gallery-card__metric {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  color: var(--ds-text-muted);
  font-size: 11.5px;
  line-height: 1;

  &.is-rated .market-gallery-card__star {
    color: var(--ds-warning);
  }
}

.market-gallery-card__like {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  padding: 2px 5px;
  margin: -2px -5px -2px 0;
  border: none;
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-muted);
  font: inherit;
  font-size: 11.5px;
  line-height: 1;
  cursor: pointer;
  transition:
    color 140ms ease,
    background-color 140ms ease;

  &:hover:not(:disabled) {
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }

  &.is-liked {
    color: var(--ds-text-primary);

    .market-gallery-card__heart {
      color: var(--ds-warning);
    }
  }

  &:disabled {
    cursor: wait;
    opacity: 0.6;
  }
}

@media (prefers-reduced-motion: reduce) {
  .market-gallery-card {
    transition: none;

    &:active {
      transform: none;
    }
  }

  .cover-veil,
  .cover-caption,
  .cover-summary-sheet {
    transition: none;
    transform: none !important;
  }
}

:global(.ds-page-animations-off) {
  .market-gallery-card,
  .cover-veil,
  .cover-caption,
  .cover-summary-sheet {
    transition: none;
  }

  .market-gallery-card:active,
  .cover-caption,
  .cover-summary-sheet {
    transform: none !important;
  }
}
</style>

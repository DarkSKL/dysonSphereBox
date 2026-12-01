<script setup lang="ts">
import {computed, ref, watch} from 'vue'
import {serverAddressReady, serverEffectiveAddress} from '../../pages/services/server'
import type {
  ForumTitleBadge,
  ForumTitleIcon,
  ForumTitleOrnamentPosition,
  ForumTitleStyle,
} from '../../types/forum'
import {resolveBannerImageUrl} from '../../utils/community'

// =============== 社区头衔统一展示胶囊（含挂件贴纸与悬停藏品卡） ===============
// 说明：全站唯一头衔外显组件，按服务端下发的 style、可选内置 icon、附加挂件图（ornamentImage）与 data-title-code 受控 CSS 渲染。
// 交互：clickable 为 true 时可点击触发外部动作；开启 richTooltip 且头衔带有描述/获取时间/封面背景时，悬停呈现精致头衔信息浮卡。
// 边界：头衔为空时不渲染；挂件或封面图片加载失败静默回退不破图；xs 高密度列表自动收敛挂件尺寸避免遮挡上下行。

export type ForumTitleBadgeSize = 'xs' | 'sm' | 'md'

const props = withDefaults(defineProps<{
  readonly title?: ForumTitleBadge | null
  readonly size?: ForumTitleBadgeSize
  readonly clickable?: boolean
  readonly tooltip?: string
  readonly richTooltip?: boolean
}>(), {
  title: null,
  size: 'sm',
  clickable: false,
  tooltip: '',
  richTooltip: true,
})

const emit = defineEmits<{
  (event: 'click', e: MouseEvent): void
}>()

const allowedStyles = new Set<ForumTitleStyle>(['basic', 'advanced', 'rare', 'sponsor', 'official'])
const allowedIcons = new Set<ForumTitleIcon>(['none', 'star', 'shield', 'crown', 'spark', 'orbit'])
const allowedPositions = new Set<Exclude<ForumTitleOrnamentPosition, ''>>(['top-left', 'top-right', 'left', 'right'])

const ornamentFailed = ref(false)
const coverFailed = ref(false)

watch(() => props.title?.ornamentImage, () => {
  ornamentFailed.value = false
})

watch(() => props.title?.coverImage, () => {
  coverFailed.value = false
})

const resolvedName = computed(() => props.title?.name?.trim() ?? '')
const resolvedCode = computed(() => props.title?.code?.trim() ?? '')
const resolvedCategory = computed(() => props.title?.category?.trim() ?? '')
const resolvedDescription = computed(() => props.title?.description?.trim() ?? '')

const resolvedStyle = computed<ForumTitleStyle>(() => {
  const raw = props.title?.style
  if (raw && allowedStyles.has(raw as ForumTitleStyle)) {
    return raw as ForumTitleStyle
  }
  return 'basic'
})

const resolvedOrnamentUrl = computed(() => {
  if (ornamentFailed.value) return ''
  return resolveBannerImageUrl(props.title?.ornamentImage, serverEffectiveAddress.value, serverAddressReady.value)
})

const resolvedCoverUrl = computed(() => {
  if (coverFailed.value) return ''
  return resolveBannerImageUrl(props.title?.coverImage, serverEffectiveAddress.value, serverAddressReady.value)
})

const resolvedOrnamentPosition = computed<Exclude<ForumTitleOrnamentPosition, ''>>(() => {
  const raw = props.title?.ornamentPosition?.trim() as Exclude<ForumTitleOrnamentPosition, ''> | undefined
  if (raw && allowedPositions.has(raw)) {
    return raw
  }
  return 'top-right'
})

// 左侧或紧凑列表态存在真实挂件图片时优先展示挂件，避免与左侧矢量图标拥挤；右侧挂件保留左侧图标以维持视觉平衡。
const hasOrnament = computed(() => Boolean(resolvedOrnamentUrl.value))

const resolvedIcon = computed<Exclude<ForumTitleIcon, ''>>(() => {
  if (
    hasOrnament.value
    && (props.size === 'xs' || resolvedOrnamentPosition.value === 'left' || resolvedOrnamentPosition.value === 'top-left')
  ) {
    return 'none'
  }
  const raw = props.title?.icon?.trim() as ForumTitleIcon | undefined
  if (raw && allowedIcons.has(raw)) {
    return raw
  }
  if (resolvedStyle.value === 'sponsor') return 'star'
  if (resolvedStyle.value === 'official') return 'shield'
  return 'none'
})

const formattedGrantDate = computed(() => {
  const raw = props.title?.grantedAt?.trim()
  if (!raw) return ''
  const date = new Date(raw)
  if (Number.isNaN(date.getTime())) return ''
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${date.getFullYear()}.${pad(date.getMonth() + 1)}.${pad(date.getDate())}`
})

const categoryLabel = computed(() => {
  switch (resolvedCategory.value) {
    case 'level':
      return '等级头衔'
    case 'achievement':
      return '成就头衔'
    case 'sponsor':
      return '永久赞助'
    case 'official':
      return '官方身份'
    case 'custom':
      return '限定头衔'
    default:
      return '社区头衔'
  }
})

const showRichPopover = computed(() => (
  props.richTooltip
  && props.size !== 'xs'
  && Boolean(resolvedDescription.value || formattedGrantDate.value || resolvedCoverUrl.value)
))

const resolvedTooltip = computed(() => {
  if (showRichPopover.value) return undefined
  return props.tooltip.trim() || resolvedDescription.value || resolvedName.value
})

const iconSize = computed(() => (props.size === 'xs' ? 9.5 : props.size === 'sm' ? 10.5 : 11.5))

function handleClick(event: MouseEvent): void {
  if (!props.clickable) return
  emit('click', event)
}
</script>

<template>
  <!-- ~ 头衔展示胶囊与可选悬停浮卡 -->
  <!-- * 说明：渲染头衔本体、可选挂件贴纸及受控自定义 CSS 钩子；非列表紧凑态下悬停可检视头衔描述、获取时间与专属封面 -->
  <!-- * 交互：clickable 为 true 时呈现按钮语义；悬停延迟 220ms 展示藏品浮卡，避免扫过误触 -->
  <!-- * 依赖：ForumTitleBadge、resolveBannerImageUrl 与全局 --ds-title-* Token -->
  <!-- * 边界：图片失效自动隐藏对应图层，保证胶囊本身在任何环境下可读 -->
  <n-popover
    v-if="resolvedName && showRichPopover"
    trigger="hover"
    placement="top"
    :delay="220"
    :duration="120"
    :show-arrow="false"
    raw
  >
    <template #trigger>
      <component
        :is="clickable ? 'button' : 'span'"
        :type="clickable ? 'button' : undefined"
        class="ds-title-badge"
        :class="[
          `is-${size}`,
          `style-${resolvedStyle}`,
          {'is-clickable': clickable, 'has-ornament': hasOrnament},
          hasOrnament ? `ornament-${resolvedOrnamentPosition}` : '',
        ]"
        :data-title-code="resolvedCode || undefined"
        :data-title-style="resolvedStyle"
        :data-title-category="resolvedCategory || undefined"
        :aria-label="clickable ? `${resolvedName}，点击管理头衔` : `头衔：${resolvedName}`"
        @click="handleClick"
      >
        <img
          v-if="hasOrnament"
          class="title-ornament"
          :class="`pos-${resolvedOrnamentPosition}`"
          :src="resolvedOrnamentUrl"
          alt=""
          loading="lazy"
          @error="ornamentFailed = true"
        />

        <svg v-if="resolvedIcon === 'star'" class="title-emblem" :width="iconSize" :height="iconSize" viewBox="0 0 12 12" fill="none" aria-hidden="true">
          <path d="M6 0.8L7.35 4.65L11.2 6L7.35 7.35L6 11.2L4.65 7.35L0.8 6L4.65 4.65L6 0.8Z" fill="currentColor" />
        </svg>
        <svg v-else-if="resolvedIcon === 'shield'" class="title-emblem" :width="iconSize" :height="iconSize" viewBox="0 0 12 12" fill="none" aria-hidden="true">
          <path d="M6 1L10.2 2.6V5.8C10.2 8.35 8.45 10.25 6 11C3.55 10.25 1.8 8.35 1.8 5.8V2.6L6 1Z" stroke="currentColor" stroke-width="1.25" stroke-linejoin="round" />
          <path d="M4.2 6.05L5.45 7.25L7.95 4.75" stroke="currentColor" stroke-width="1.25" stroke-linecap="round" stroke-linejoin="round" />
        </svg>
        <svg v-else-if="resolvedIcon === 'crown'" class="title-emblem" :width="iconSize" :height="iconSize" viewBox="0 0 12 12" fill="none" aria-hidden="true">
          <path d="M1.4 9.2L2.2 3.8L4.7 6L6 2.6L7.3 6L9.8 3.8L10.6 9.2H1.4Z" stroke="currentColor" stroke-width="1.15" stroke-linejoin="round" />
        </svg>
        <svg v-else-if="resolvedIcon === 'spark'" class="title-emblem" :width="iconSize" :height="iconSize" viewBox="0 0 12 12" fill="none" aria-hidden="true">
          <path d="M6.8 1L2.2 6.7H5.7L5.2 11L9.8 5.3H6.3L6.8 1Z" fill="currentColor" />
        </svg>
        <svg v-else-if="resolvedIcon === 'orbit'" class="title-emblem" :width="iconSize" :height="iconSize" viewBox="0 0 12 12" fill="none" aria-hidden="true">
          <circle cx="6" cy="6" r="1.9" fill="currentColor" />
          <ellipse cx="6" cy="6" rx="5" ry="2.2" transform="rotate(-24 6 6)" stroke="currentColor" stroke-width="1.15" />
        </svg>

        <span class="title-label">{{ resolvedName }}</span>
      </component>
    </template>

    <div class="title-hover-card">
      <div v-if="resolvedCoverUrl" class="hover-cover-wrap">
        <img
          class="hover-cover-img"
          :src="resolvedCoverUrl"
          alt=""
          loading="lazy"
          @error="coverFailed = true"
        />
        <div class="hover-cover-scrim" aria-hidden="true" />
      </div>
      <div class="hover-card-body">
        <div class="hover-card-head">
          <span class="hover-card-name">{{ resolvedName }}</span>
          <span class="hover-card-cat">{{ categoryLabel }}</span>
        </div>
        <p v-if="resolvedDescription" class="hover-card-desc">{{ resolvedDescription }}</p>
        <div v-if="formattedGrantDate" class="hover-card-date type-mono">铭刻于 {{ formattedGrantDate }}</div>
      </div>
    </div>
  </n-popover>

  <!-- 紧凑无浮卡直出模式（xs 列表或抽屉内已有完整详情卡时使用） -->
  <component
    :is="clickable ? 'button' : 'span'"
    v-else-if="resolvedName"
    :type="clickable ? 'button' : undefined"
    class="ds-title-badge"
    :class="[
      `is-${size}`,
      `style-${resolvedStyle}`,
      {'is-clickable': clickable, 'has-ornament': hasOrnament},
      hasOrnament ? `ornament-${resolvedOrnamentPosition}` : '',
    ]"
    :data-title-code="resolvedCode || undefined"
    :data-title-style="resolvedStyle"
    :data-title-category="resolvedCategory || undefined"
    :title="resolvedTooltip"
    :aria-label="clickable ? `${resolvedName}，点击管理头衔` : `头衔：${resolvedName}`"
    @click="handleClick"
  >
    <img
      v-if="hasOrnament"
      class="title-ornament"
      :class="`pos-${resolvedOrnamentPosition}`"
      :src="resolvedOrnamentUrl"
      alt=""
      loading="lazy"
      @error="ornamentFailed = true"
    />

    <svg v-if="resolvedIcon === 'star'" class="title-emblem" :width="iconSize" :height="iconSize" viewBox="0 0 12 12" fill="none" aria-hidden="true">
      <path d="M6 0.8L7.35 4.65L11.2 6L7.35 7.35L6 11.2L4.65 7.35L0.8 6L4.65 4.65L6 0.8Z" fill="currentColor" />
    </svg>
    <svg v-else-if="resolvedIcon === 'shield'" class="title-emblem" :width="iconSize" :height="iconSize" viewBox="0 0 12 12" fill="none" aria-hidden="true">
      <path d="M6 1L10.2 2.6V5.8C10.2 8.35 8.45 10.25 6 11C3.55 10.25 1.8 8.35 1.8 5.8V2.6L6 1Z" stroke="currentColor" stroke-width="1.25" stroke-linejoin="round" />
      <path d="M4.2 6.05L5.45 7.25L7.95 4.75" stroke="currentColor" stroke-width="1.25" stroke-linecap="round" stroke-linejoin="round" />
    </svg>
    <svg v-else-if="resolvedIcon === 'crown'" class="title-emblem" :width="iconSize" :height="iconSize" viewBox="0 0 12 12" fill="none" aria-hidden="true">
      <path d="M1.4 9.2L2.2 3.8L4.7 6L6 2.6L7.3 6L9.8 3.8L10.6 9.2H1.4Z" stroke="currentColor" stroke-width="1.15" stroke-linejoin="round" />
    </svg>
    <svg v-else-if="resolvedIcon === 'spark'" class="title-emblem" :width="iconSize" :height="iconSize" viewBox="0 0 12 12" fill="none" aria-hidden="true">
      <path d="M6.8 1L2.2 6.7H5.7L5.2 11L9.8 5.3H6.3L6.8 1Z" fill="currentColor" />
    </svg>
    <svg v-else-if="resolvedIcon === 'orbit'" class="title-emblem" :width="iconSize" :height="iconSize" viewBox="0 0 12 12" fill="none" aria-hidden="true">
      <circle cx="6" cy="6" r="1.9" fill="currentColor" />
      <ellipse cx="6" cy="6" rx="5" ry="2.2" transform="rotate(-24 6 6)" stroke="currentColor" stroke-width="1.15" />
    </svg>

    <span class="title-label">{{ resolvedName }}</span>
  </component>
</template>

<style lang="scss">
// =============== 头衔默认皮肤（零权重基线） ===============
// 说明：使用 :where() 保持 (0,0,0) 特异性，确保服务端受控编译的
// .ds-title-badge[data-title-code="..."]（0,2,0）及夜间规则在日夜双主题下均无条件覆盖默认档位外观。
:where(.ds-title-badge) {
  border-radius: 4px;
  border: 1px solid var(--ds-title-basic-border);
  background: var(--ds-title-basic-bg);
  color: var(--ds-title-basic-text);
  font-weight: 500;
  letter-spacing: 0;
}

:where(.ds-title-badge.is-xs) {
  border-radius: 3px;
}

:where(.ds-title-badge.style-basic) {
  background: var(--ds-title-basic-bg);
  border-color: var(--ds-title-basic-border);
  color: var(--ds-title-basic-text);
}

:where(.ds-title-badge.style-advanced) {
  background: var(--ds-title-advanced-bg);
  border-color: var(--ds-title-advanced-border);
  color: var(--ds-title-advanced-text);
}

:where(.ds-title-badge.style-rare) {
  background: var(--ds-title-rare-bg);
  border-color: var(--ds-title-rare-border);
  color: var(--ds-title-rare-text);
}

:where(.ds-title-badge.style-sponsor) {
  background: var(--ds-title-sponsor-bg);
  border-color: var(--ds-title-sponsor-border);
  color: var(--ds-title-sponsor-text);
  box-shadow: var(--ds-title-sponsor-glow);
  font-weight: 600;
}

:where(.ds-title-badge.style-official) {
  background: var(--ds-title-official-bg);
  border-color: var(--ds-title-official-border);
  color: var(--ds-title-official-text);
  font-weight: 600;
}
</style>

<style scoped lang="scss">
.ds-title-badge {
  position: relative;
  display: inline-flex;
  align-items: center;
  gap: 3px;
  max-width: 100%;
  font-family: var(--ds-font-ui);
  line-height: 1;
  white-space: nowrap;
  vertical-align: middle;
  flex-shrink: 0;
  user-select: none;
  isolation: isolate;
  transition: border-color 140ms ease, filter 140ms ease, transform 140ms ease;

  &.is-xs {
    height: 18px;
    padding: 0 5px;
    font-size: 10.5px;
    gap: 2.5px;

    &.has-ornament {
      padding-left: 4px;
      padding-right: 5px;
      gap: 3px;
    }
  }

  &.is-sm {
    height: 21px;
    padding: 0 7px;
    font-size: 11px;
    gap: 3px;

    &.has-ornament.ornament-left,
    &.has-ornament.ornament-top-left {
      padding-left: 20px;
    }

    &.has-ornament.ornament-right,
    &.has-ornament.ornament-top-right {
      padding-right: 20px;
    }
  }

  &.is-md {
    height: 25px;
    padding: 0 9px;
    font-size: 11.5px;
    gap: 4px;

    &.has-ornament.ornament-left,
    &.has-ornament.ornament-top-left {
      padding-left: 25px;
    }

    &.has-ornament.ornament-right,
    &.has-ornament.ornament-top-right {
      padding-right: 25px;
    }
  }

  &.is-clickable {
    cursor: pointer;

    &:hover {
      filter: brightness(1.06);
    }

    &:active {
      transform: translateY(0.5px);
    }

    &:focus-visible {
      outline: 2px solid var(--ds-focus-ring);
      outline-offset: 1px;
    }
  }
}

.title-emblem {
  position: relative;
  z-index: 1;
  flex-shrink: 0;
  display: block;
}

.title-label {
  position: relative;
  z-index: 1;
  overflow: hidden;
  text-overflow: ellipsis;
}

// =============== 附加挂件贴纸（宠物 / 机甲 / 星体） ===============
.title-ornament {
  pointer-events: none;
  object-fit: contain;
  display: block;
  flex-shrink: 0;
  z-index: 3;
  filter: drop-shadow(0 2px 4px rgb(0 0 0 / 0.28));
}

// xs 紧凑列表行内嵌迷你挂件，不撑破行高
.ds-title-badge.is-xs .title-ornament {
  position: relative;
  width: 14px;
  height: 14px;
}

.ds-title-badge.is-sm .title-ornament {
  position: absolute;
  width: 22px;
  height: 22px;
  animation: ds-ornament-bob 3.2s ease-in-out infinite;

  &.pos-top-left {
    left: -5px;
    top: -8px;
  }

  &.pos-top-right {
    right: -6px;
    top: -8px;
  }

  &.pos-left {
    left: -5px;
    top: 50%;
    transform: translateY(-50%);
    animation: ds-ornament-center-bob 3.2s ease-in-out infinite;
  }

  &.pos-right {
    right: -6px;
    top: 50%;
    transform: translateY(-50%);
    animation: ds-ornament-center-bob 3.2s ease-in-out infinite;
  }
}

.ds-title-badge.is-md .title-ornament {
  position: absolute;
  width: 28px;
  height: 28px;
  animation: ds-ornament-bob 3.2s ease-in-out infinite;

  &.pos-top-left {
    left: -6px;
    top: -11px;
  }

  &.pos-top-right {
    right: -8px;
    top: -11px;
  }

  &.pos-left {
    left: -6px;
    top: 50%;
    transform: translateY(-50%);
    animation: ds-ornament-center-bob 3.2s ease-in-out infinite;
  }

  &.pos-right {
    right: -8px;
    top: 50%;
    transform: translateY(-50%);
    animation: ds-ornament-center-bob 3.2s ease-in-out infinite;
  }
}

@keyframes ds-ornament-bob {
  0%,
  100% {
    transform: translateY(0);
  }

  50% {
    transform: translateY(-2.5px);
  }
}

@keyframes ds-ornament-center-bob {
  0%,
  100% {
    transform: translateY(-50%);
  }

  50% {
    transform: translateY(calc(-50% - 2px));
  }
}

// =============== 悬停头衔藏品浮卡 ===============
.title-hover-card {
  width: 248px;
  border-radius: 5px;
  overflow: hidden;
  border: 1px solid var(--ds-border-default);
  background: var(--ds-bg-panel-elevated);
  color: var(--ds-text-primary);
  box-shadow: 0 10px 28px rgb(0 0 0 / 0.28);
}

.hover-cover-wrap {
  position: relative;
  height: 74px;
  overflow: hidden;
  background: var(--ds-bg-panel);
}

.hover-cover-img {
  width: 100%;
  height: 100%;
  object-fit: cover;
  display: block;
}

.hover-cover-scrim {
  position: absolute;
  inset: 0;
  background: linear-gradient(180deg, transparent 25%, var(--ds-bg-panel-elevated) 100%);
}

.hover-card-body {
  padding: 10px 12px 11px;
  display: flex;
  flex-direction: column;
  gap: 5px;
}

.hover-card-head {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 8px;
}

.hover-card-name {
  font-size: 13px;
  font-weight: 700;
  color: var(--ds-text-primary);
}

.hover-card-cat {
  font-size: 10.5px;
  color: var(--ds-text-muted);
  white-space: nowrap;
}

.hover-card-desc {
  margin: 0;
  font-size: 11.5px;
  line-height: 1.5;
  color: var(--ds-text-secondary);
}

.hover-card-date {
  font-size: 10.5px;
  color: var(--ds-text-muted);
  padding-top: 2px;
}

@media (prefers-reduced-motion: reduce) {
  .title-ornament {
    animation: none !important;
  }
}
</style>

<script setup lang="ts">
import type {InspectorAnchorItem} from '../../../composables/community/useInspectorSectionNav'

// =============== 检查器左侧竖向分段锚点轨 ===============
// 说明：贴靠在「发布资源」与「发布帖子」右侧设置检查器左边缘的 36px 竖向分段器，
//       以竖排两字标签呈现合并后的各设置分区，支持点击平滑定位、当前视口高亮跟随、发布检查未通过提醒与附件计数提示。
// 交互：点击任一分段立即滚动右侧内容至对应位置；支持方向键上下、Home/End 键盘切换；悬停未通过项展示具体缺失/报错原因。
// 边界：纯展示与意图上抛组件，不直接操作滚动容器；遵循 --ds-* 昼/夜语义色与减弱动态偏好。

const props = withDefaults(defineProps<{
  readonly items: readonly InspectorAnchorItem[]
  readonly activeKey: string
  readonly ariaLabel?: string
}>(), {
  ariaLabel: '设置分区导航',
})

const emit = defineEmits<{
  (event: 'select', key: string): void
}>()

function buildAriaLabel(item: InspectorAnchorItem): string {
  if (!item.status) return item.tooltip
  const prefix = item.status === 'error' ? '校验未通过' : '待完善'
  return item.statusDetail ? `${item.tooltip}（${prefix}：${item.statusDetail}）` : `${item.tooltip}（${prefix}）`
}

function handleKeydown(event: KeyboardEvent, index: number): void {
  const total = props.items.length
  if (total <= 1) return
  let nextIndex = -1
  if (event.key === 'ArrowDown') nextIndex = (index + 1) % total
  else if (event.key === 'ArrowUp') nextIndex = (index - 1 + total) % total
  else if (event.key === 'Home') nextIndex = 0
  else if (event.key === 'End') nextIndex = total - 1
  if (nextIndex < 0) return

  event.preventDefault()
  const nextItem = props.items[nextIndex]
  if (!nextItem) return
  emit('select', nextItem.key)

  const currentTarget = event.currentTarget as HTMLElement | null
  const rail = currentTarget?.closest('[role="tablist"]')
  const buttons = rail?.querySelectorAll<HTMLButtonElement>('[role="tab"]')
  buttons?.[nextIndex]?.focus()
}
</script>

<template>
  <!-- ~ 右侧检查器竖向分段锚点导航栏 -->
  <!-- * 说明：固定贴靠检查器左缘，竖向平铺各分区入口并同步高亮当前视口所在分区；发布检查未通过时对应标签展示琥珀/告警角点与色阶提醒 -->
  <!-- * 交互：点击或键盘上下键快速定位右侧单列检查器的目标分区；悬停展示完整分区名称及未通过原因 -->
  <!-- * 依赖：InspectorAnchorItem 与 Naive UI n-tooltip -->
  <!-- * 边界：分区数量为空时不渲染；超矮窗口下允许内部静默纵向滚动而不裁切右侧激活竖条 -->
  <nav
    v-if="items.length > 0"
    class="inspector-anchor-rail"
    role="tablist"
    aria-orientation="vertical"
    :aria-label="ariaLabel"
  >
    <n-tooltip
      v-for="(item, index) in items"
      :key="item.key"
      placement="left"
      :delay="260"
    >
      <template #trigger>
        <button
          type="button"
          role="tab"
          class="anchor-segment"
          :class="{
            'is-active': activeKey === item.key,
            'is-pending': item.status === 'pending',
            'is-error': item.status === 'error',
          }"
          :aria-selected="activeKey === item.key"
          :aria-label="buildAriaLabel(item)"
          @click="emit('select', item.key)"
          @keydown="handleKeydown($event, index)"
        >
          <span class="anchor-segment__label">{{ item.label }}</span>
          <span
            v-if="item.badge !== undefined && item.badge !== '' && item.badge !== 0"
            class="anchor-segment__badge type-mono"
          >
            {{ item.badge }}
          </span>
          <i
            v-if="item.status"
            class="anchor-segment__status-dot"
            :class="`is-${item.status}`"
            aria-hidden="true"
          />
        </button>
      </template>
      <div class="anchor-tooltip">
        <span class="anchor-tooltip__title">{{ item.tooltip }}</span>
        <span v-if="item.status && item.statusDetail" class="anchor-tooltip__detail">
          {{ item.status === 'error' ? '未通过' : '待完善' }} · {{ item.statusDetail }}
        </span>
      </div>
    </n-tooltip>
  </nav>
</template>

<style scoped lang="scss">
$ds-ease-out: cubic-bezier(0.23, 1, 0.32, 1);

.inspector-anchor-rail {
  display: flex;
  flex-direction: column;
  align-items: stretch;
  gap: 0;
  width: 36px;
  flex: 0 0 36px;
  height: 100%;
  min-height: 0;
  padding: 0;
  border-right: 1px solid var(--ds-border-subtle);
  background: color-mix(in srgb, var(--ds-bg-panel) 94%, var(--ds-bg-app));
  overflow-y: auto;
  scrollbar-width: none;
  -ms-overflow-style: none;
  user-select: none;

  &::-webkit-scrollbar {
    display: none;
    width: 0;
    height: 0;
  }
}

.anchor-segment {
  position: relative;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 3px;
  flex: 0 0 auto;
  min-height: 54px;
  width: 100%;
  padding: 12px 0;
  border: none;
  border-bottom: 1px solid var(--ds-border-subtle);
  border-radius: 0;
  background: transparent;
  color: var(--ds-text-muted);
  font: inherit;
  cursor: pointer;
  outline: none;
  transition: background-color 140ms ease, color 140ms ease;

  &::after {
    content: '';
    position: absolute;
    top: 0;
    right: 0;
    bottom: 0;
    width: 2px;
    background: var(--ds-brand);
    opacity: 0;
    transform: scaleY(0.35);
    transition: opacity 160ms $ds-ease-out, transform 180ms $ds-ease-out, background-color 140ms ease;
  }

  &:hover {
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }

  &:focus-visible {
    outline: 1.5px solid var(--ds-brand);
    outline-offset: -1.5px;
  }

  &.is-pending {
    background: color-mix(in srgb, var(--ds-warning) 7%, transparent);
    color: var(--ds-warning);

    &:hover {
      background: color-mix(in srgb, var(--ds-warning) 13%, transparent);
      color: var(--ds-warning);
    }

    .anchor-segment__badge {
      color: var(--ds-warning);
    }
  }

  &.is-error {
    background: color-mix(in srgb, var(--ds-error) 8%, transparent);
    color: var(--ds-error);

    &:hover {
      background: color-mix(in srgb, var(--ds-error) 14%, transparent);
      color: var(--ds-error);
    }

    .anchor-segment__badge {
      color: var(--ds-error);
    }
  }

  &.is-active {
    background: var(--ds-active-bg);
    color: var(--ds-brand);

    &:hover {
      background: var(--ds-active-bg);
      color: var(--ds-brand);
    }

    &::after {
      opacity: 1;
      transform: scaleY(1);
    }

    .anchor-segment__label {
      font-weight: 600;
    }

    .anchor-segment__badge {
      color: var(--ds-brand);
    }

    &.is-error {
      background: color-mix(in srgb, var(--ds-error) 12%, transparent);
      color: var(--ds-error);

      &:hover {
        background: color-mix(in srgb, var(--ds-error) 15%, transparent);
        color: var(--ds-error);
      }

      &::after {
        background: var(--ds-error);
      }

      .anchor-segment__badge {
        color: var(--ds-error);
      }
    }
  }
}

.anchor-segment__label {
  writing-mode: vertical-rl;
  text-orientation: upright;
  font-size: 11.5px;
  font-weight: 500;
  line-height: 1.15;
  letter-spacing: 0;
}

.anchor-segment__badge {
  font-size: 9.5px;
  line-height: 1;
  color: var(--ds-text-muted);
  font-variant-numeric: tabular-nums;
}

.anchor-segment__status-dot {
  position: absolute;
  top: 6px;
  right: 6px;
  width: 6px;
  height: 6px;
  border-radius: 50%;
  pointer-events: none;

  &.is-pending {
    background: var(--ds-warning);
    box-shadow: 0 0 0 2px color-mix(in srgb, var(--ds-warning) 20%, transparent);
  }

  &.is-error {
    background: var(--ds-error);
    box-shadow: 0 0 0 2px color-mix(in srgb, var(--ds-error) 22%, transparent);
  }
}

.anchor-tooltip {
  display: flex;
  flex-direction: column;
  gap: 2px;
  max-width: 220px;
}

.anchor-tooltip__title {
  font-size: 12px;
  font-weight: 600;
  line-height: 1.35;
}

.anchor-tooltip__detail {
  font-size: 11px;
  line-height: 1.4;
  opacity: 0.86;
  word-break: break-word;
}

@media (prefers-reduced-motion: reduce) {
  .anchor-segment,
  .anchor-segment::after {
    transition: none;
  }
}

:global(.ds-page-animations-off) .anchor-segment,
:global(.ds-page-animations-off) .anchor-segment::after {
  transition: none;
}
</style>

<script setup lang="ts">
import {AlertCircle, AlertTriangle, ChevronDown, Info, PencilLine, X} from '@lucide/vue'
import {computed, ref, watch} from 'vue'
import {moderationIssueTagLabel} from '../../utils/moderation-feedback'

// =============== 审核与自检引导通用卡片 ===============
// 说明：统一承载审核退回完善（暖琥珀）、安全违规/关键词拦截（警示红）、发布前自检与轻量提示，
//       供创作台编辑器检查器、反馈编辑器、账号资料弹窗、联机创建房间弹窗与共创定制页复用。
// 交互：支持可选折叠（编辑对照场景）与可选关闭；自动将 issueTags 映射为友好中文标签，suggestions 编号最多 3 条。
// 边界：遵循日夜主题语义 Token、4px 小圆角、细边框与 prefers-reduced-motion；空建议时不渲染清单区。

export type ModerationGuidanceTone = 'revision' | 'violation' | 'precheck' | 'info'

const props = withDefaults(defineProps<{
  readonly tone?: ModerationGuidanceTone
  readonly title: string
  readonly reason?: string
  readonly suggestions?: readonly string[]
  readonly issueTags?: readonly string[]
  readonly collapsible?: boolean
  readonly defaultCollapsed?: boolean
  readonly dismissible?: boolean
  readonly compact?: boolean
  readonly role?: 'alert' | 'status'
}>(), {
  tone: 'revision',
  reason: '',
  suggestions: () => [],
  issueTags: () => [],
  collapsible: false,
  defaultCollapsed: false,
  dismissible: false,
  compact: false,
  role: 'status',
})

const emit = defineEmits<{
  (event: 'dismiss'): void
}>()

const collapsed = ref(props.defaultCollapsed)

watch(() => props.defaultCollapsed, (next) => {
  collapsed.value = next
})

const visibleSuggestions = computed(() => (
  props.suggestions
    .map((item) => item.trim())
    .filter(Boolean)
    .slice(0, 3)
))

const visibleTags = computed(() => (
  props.issueTags
    .map((tag) => tag.trim())
    .filter(Boolean)
    .slice(0, 8)
    .map((tag) => ({raw: tag, label: moderationIssueTagLabel(tag)}))
))

const hasBody = computed(() => Boolean(props.reason.trim() || visibleSuggestions.value.length > 0 || visibleTags.value.length > 0))

const leadingIcon = computed(() => {
  if (props.tone === 'violation') return AlertCircle
  if (props.tone === 'revision') return PencilLine
  if (props.tone === 'precheck') return AlertTriangle
  return Info
})

function toggleCollapse(): void {
  if (!props.collapsible) return
  collapsed.value = !collapsed.value
}
</script>

<template>
  <!-- ~ 审核与自检结构化引导条 -->
  <!-- * 说明：平面细边框 + 左侧 2px 语义指示线，紧凑呈现原因说明、问题标签胶囊与编号修正建议 -->
  <!-- * 交互：开启 collapsible 时点击顶栏可平滑折叠/展开对照清单；开启 dismissible 时支持手动关闭 -->
  <!-- * 依赖：moderationIssueTagLabel 与全局日夜主题 Token（--ds-*） -->
  <!-- * 边界：建议最多展示 3 条；无正文内容时仅展示精简标题行 -->
  <section
    class="mg-card"
    :class="[
      `is-tone-${tone}`,
      {
        'is-compact': compact,
        'is-collapsible': collapsible,
        'is-collapsed': collapsible && collapsed,
      },
    ]"
    :role="role"
    :aria-label="title"
  >
    <div
      class="mg-head"
      :role="collapsible ? 'button' : undefined"
      :tabindex="collapsible ? 0 : undefined"
      :aria-expanded="collapsible ? !collapsed : undefined"
      @click="collapsible && toggleCollapse()"
      @keydown.enter.prevent="collapsible && toggleCollapse()"
      @keydown.space.prevent="collapsible && toggleCollapse()"
    >
      <span class="mg-head-left">
        <component :is="leadingIcon" :size="compact ? 13 : 14" :stroke-width="2" class="mg-icon" aria-hidden="true" />
        <strong class="mg-title">{{ title }}</strong>
        <span v-if="collapsible && collapsed && visibleSuggestions.length > 0" class="mg-collapsed-count type-display">
          {{ visibleSuggestions.length }} 条建议
        </span>
      </span>

      <span class="mg-head-right">
        <ChevronDown
          v-if="collapsible"
          :size="13.5"
          :stroke-width="2"
          class="mg-chevron"
          :class="{'is-open': !collapsed}"
          aria-hidden="true"
        />
        <button
          v-if="dismissible"
          type="button"
          class="mg-dismiss-btn"
          aria-label="收起提示"
          @click.stop="emit('dismiss')"
        >
          <X :size="12.5" :stroke-width="2" aria-hidden="true" />
        </button>
      </span>
    </div>

    <div v-if="hasBody && (!collapsible || !collapsed)" class="mg-body">
      <div v-if="visibleTags.length > 0" class="mg-tags" aria-label="问题标签">
        <span v-for="tag in visibleTags" :key="tag.raw" class="mg-tag">{{ tag.label }}</span>
      </div>

      <p v-if="reason.trim()" class="mg-reason">{{ reason.trim() }}</p>

      <div v-if="visibleSuggestions.length > 0" class="mg-suggestions-block">
        <span class="mg-suggestions-caption">{{ tone === 'precheck' ? '发布前建议补充' : '修正建议' }}</span>
        <ol class="mg-suggestions">
          <li v-for="(item, idx) in visibleSuggestions" :key="`${idx}-${item}`" class="mg-suggestion-item">
            <span class="mg-suggestion-index type-display" aria-hidden="true">{{ idx + 1 }}</span>
            <span class="mg-suggestion-text">{{ item }}</span>
          </li>
        </ol>
      </div>

      <div v-if="$slots.actions" class="mg-actions">
        <slot name="actions" />
      </div>
    </div>
  </section>
</template>

<style scoped lang="scss">
.mg-card {
  --mg-accent: #b26b14;
  --mg-bg: rgb(186 116 20 / 0.085);
  --mg-border: rgb(176 104 14 / 0.34);
  --mg-tag-bg: rgb(186 116 20 / 0.13);
  --mg-tag-border: rgb(176 104 14 / 0.32);

  display: flex;
  flex-direction: column;
  gap: 6px;
  padding: 9px 11px;
  border: 1px solid var(--mg-border);
  border-left: 2.5px solid var(--mg-accent);
  border-radius: 4px;
  background: color-mix(in srgb, var(--mg-bg) 88%, var(--ds-bg-panel));
  color: var(--ds-text-primary);
  text-align: left;

  &.is-compact {
    gap: 5px;
    padding: 8px 10px;
  }

  &.is-tone-violation {
    --mg-accent: var(--ds-error);
    --mg-bg: var(--ds-error-bg);
    --mg-border: var(--ds-error-border);
    --mg-tag-bg: color-mix(in srgb, var(--ds-error) 12%, transparent);
    --mg-tag-border: var(--ds-error-border);
  }

  &.is-tone-precheck {
    --mg-accent: var(--ds-warning);
    --mg-bg: var(--ds-warning-bg);
    --mg-border: var(--ds-warning-border);
    --mg-tag-bg: color-mix(in srgb, var(--ds-warning) 12%, transparent);
    --mg-tag-border: var(--ds-warning-border);
  }

  &.is-tone-info {
    --mg-accent: var(--ds-brand);
    --mg-bg: var(--ds-active-bg);
    --mg-border: var(--ds-border-default);
    --mg-tag-bg: var(--ds-hover-bg);
    --mg-tag-border: var(--ds-border-default);
  }
}

:root[data-theme='dark'] .mg-card.is-tone-revision {
  --mg-accent: #ffb84d;
  --mg-bg: rgb(255 184 77 / 0.12);
  --mg-border: rgb(255 184 77 / 0.38);
  --mg-tag-bg: rgb(255 184 77 / 0.16);
  --mg-tag-border: rgb(255 184 77 / 0.36);
}

.mg-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  min-width: 0;

  .is-collapsible & {
    cursor: pointer;
    user-select: none;

    &:focus-visible {
      outline: 2px solid var(--mg-accent);
      outline-offset: 2px;
      border-radius: 3px;
    }
  }
}

.mg-head-left {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
  flex: 1 1 auto;
}

.mg-icon {
  flex: none;
  color: var(--mg-accent);
}

.mg-title {
  color: var(--mg-accent);
  font-size: 12.5px;
  font-weight: 700;
  line-height: 1.35;

  .is-compact & {
    font-size: 12px;
  }
}

.mg-collapsed-count {
  padding: 0 5px;
  border: 1px solid var(--mg-tag-border);
  border-radius: 3px;
  background: var(--mg-tag-bg);
  color: var(--mg-accent);
  font-size: 10.5px;
  font-weight: 600;
  line-height: 1.55;
  white-space: nowrap;
}

.mg-head-right {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  flex: none;
}

.mg-chevron {
  color: var(--ds-text-muted);
  transition: transform 160ms ease, color 140ms ease;

  &.is-open {
    transform: rotate(180deg);
    color: var(--mg-accent);
  }
}

.mg-dismiss-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 20px;
  height: 20px;
  padding: 0;
  border: none;
  border-radius: 3px;
  background: transparent;
  color: var(--ds-text-muted);
  cursor: pointer;
  transition: background-color 140ms ease, color 140ms ease;

  &:hover {
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }
}

.mg-body {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.mg-tags {
  display: flex;
  flex-wrap: wrap;
  gap: 4px;
}

.mg-tag {
  display: inline-flex;
  align-items: center;
  padding: 1px 6px;
  border: 1px solid var(--mg-tag-border);
  border-radius: 3px;
  background: var(--mg-tag-bg);
  color: var(--mg-accent);
  font-size: 11px;
  font-weight: 600;
  line-height: 1.45;
  white-space: nowrap;
}

.mg-reason {
  margin: 0;
  color: var(--ds-text-primary);
  font-size: 12px;
  line-height: 1.58;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}

.mg-suggestions-block {
  display: flex;
  flex-direction: column;
  gap: 4px;
  padding-top: 4px;
  border-top: 1px solid color-mix(in srgb, var(--mg-border) 55%, transparent);
}

.mg-suggestions-caption {
  color: var(--ds-text-muted);
  font-size: 11px;
  font-weight: 600;
  line-height: 1.35;
}

.mg-suggestions {
  display: flex;
  flex-direction: column;
  gap: 4px;
  margin: 0;
  padding: 0;
  list-style: none;
}

.mg-suggestion-item {
  display: flex;
  align-items: flex-start;
  gap: 6px;
  font-size: 12px;
  line-height: 1.52;
  color: var(--ds-text-secondary);
}

.mg-suggestion-index {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 16px;
  height: 16px;
  margin-top: 1px;
  flex: none;
  border: 1px solid var(--mg-tag-border);
  border-radius: 3px;
  background: var(--mg-tag-bg);
  color: var(--mg-accent);
  font-size: 10.5px;
  font-weight: 700;
  line-height: 1;
}

.mg-suggestion-text {
  min-width: 0;
  flex: 1 1 auto;
  overflow-wrap: anywhere;
}

.mg-actions {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px;
  padding-top: 2px;
}

@media (prefers-reduced-motion: reduce) {
  .mg-chevron,
  .mg-dismiss-btn {
    transition: none;
  }
}
</style>

<script setup lang="ts">
import {ArrowUpRight, PencilLine, RefreshCw} from '@lucide/vue'
import {useMessage} from 'naive-ui'
import {computed, toRef} from 'vue'
import type {CreatorStudioReceipt} from '../../../composables/community/useCreatorStudio'
import {useStudioReviewPolling} from '../../../composables/community/useStudioReviewPolling'
import ModerationGuidanceCard from '../../common/moderation-guidance-card.vue'

// =============== 创作台投稿审核极简星轨视图 ===============
// 说明：以戴森球双倾角星轨几何徽记作为视觉焦点，在帖子或资源提交后极简呈现审核进度与最终结果；
//       审核期间后台静默轮询服务端真实状态，通过后直接解锁跳转入口，驳回时只呈现必要的审核说明与修改入口。
// 边界：不堆叠外框、步骤条或冗余遥测胶囊；严格遵循日夜主题 Token（日间石墨单色、夜间深空炫蓝）及减弱动态偏好。

const props = defineProps<{
  readonly receipt: CreatorStudioReceipt
}>()

const emit = defineEmits<{
  (event: 'open-target'): void
  (event: 'create-another'): void
  (event: 'revise-rejected'): void
  (event: 'close-tab'): void
  (event: 'receipt-updated', next: CreatorStudioReceipt): void
}>()

const message = useMessage()

const {
  isChecking,
  timedOut,
  elapsedSeconds,
  checkNow,
} = useStudioReviewPolling(toRef(props, 'receipt'), (next) => {
  emit('receipt-updated', next)
  const subject = next.kind === 'post' ? '帖子' : '资源'
  if (next.state === 'published' || next.state === 'visible') {
    message.success(`${subject}审核已通过`)
  } else if (next.state === 'rejected') {
    message.warning(next.rejectKind === 'quality' ? `${subject}需要补充完善` : `${subject}审核未通过`)
  } else if (next.state === 'manual') {
    message.info(`${subject}已转入人工复核`)
  }
})

const isPositive = computed(() => props.receipt.state === 'published' || props.receipt.state === 'visible')
const isRejected = computed(() => props.receipt.state === 'rejected')
const isQualityRevision = computed(() => isRejected.value && props.receipt.rejectKind === 'quality')
const isViolationRejected = computed(() => isRejected.value && !isQualityRevision.value)
const isManual = computed(() => props.receipt.state === 'manual')
const isPending = computed(() => props.receipt.state === 'pending')

const rejectedSuggestions = computed(() => (
  isRejected.value
    ? (props.receipt.suggestions ?? []).map((item) => item.trim()).filter(Boolean).slice(0, 3)
    : []
))

const rejectedIssueTags = computed(() => (
  isRejected.value
    ? (props.receipt.issueTags ?? []).map((item) => item.trim()).filter(Boolean).slice(0, 8)
    : []
))

const rejectedReasonText = computed(() => (
  isRejected.value ? (props.receipt.reviewReason?.trim() || '') : ''
))

const hasRejectedGuidance = computed(() => (
  isRejected.value && Boolean(rejectedReasonText.value || rejectedSuggestions.value.length > 0 || rejectedIssueTags.value.length > 0)
))

const headline = computed(() => {
  if (isPositive.value) {
    return props.receipt.isEdit ? '修订已通过' : '审核已通过'
  }
  if (isQualityRevision.value) return '需要补充完善'
  if (isRejected.value) return '审核未通过'
  if (isManual.value) return '已转入人工复核'
  return props.receipt.isEdit ? '正在审核修订' : '正在审核'
})

const reviseCtaLabel = computed(() => (isQualityRevision.value ? '按建议修改' : '修改重提'))

const primaryActionLabel = computed(() => {
  if (isPositive.value) {
    return props.receipt.kind === 'post' ? '前往论坛查看' : '前往市场查看'
  }
  return props.receipt.kind === 'post' ? '我的帖子' : '我的资源'
})

const createAnotherLabel = computed(() => (props.receipt.kind === 'post' ? '写新帖子' : '发布新资源'))

const formattedElapsed = computed(() => {
  const total = elapsedSeconds.value
  const mm = String(Math.floor(total / 60)).padStart(2, '0')
  const ss = String(total % 60).padStart(2, '0')
  return `${mm}:${ss}`
})
</script>

<template>
  <!-- ~ 创作台审核极简星轨舞台 -->
  <!-- * 说明：三层精简结构（戴森星轨几何徽记 / 标题与作品单行信息 / 极轻操作条），完全融入透明宇宙画布 -->
  <!-- * 交互：pending 态自动静默轮询，点击耗时读数或超时刷新按钮可主动探测；通过/驳回时平滑切换核心动作 -->
  <!-- * 依赖：useStudioReviewPolling、CreatorStudioReceipt -->
  <!-- * 边界：通过 CSS Token 自动适配日间石墨图纸感与夜间深空霓光感，支持 prefers-reduced-motion -->
  <section
    class="review-stage"
    :class="{
      'is-pending': isPending,
      'is-timed-out': isPending && timedOut,
      'is-ok': isPositive,
      'is-manual': isManual,
      'is-revision': isQualityRevision,
      'is-rejected': isViolationRejected,
    }"
    aria-label="投稿审核状态"
  >
    <div class="review-core">
      <!-- 一、状态徽记（审核中为双轨星环动效，定态仅保留纯粹状态印记，无装饰底纹） -->
      <div class="orbital-emblem" aria-hidden="true">
        <svg class="orbital-svg" viewBox="0 0 96 96" fill="none">
          <!-- 审核中：双倾角戴森星轨与中心星核 -->
          <template v-if="isPending">
            <g class="dyson-tracks">
              <ellipse
                class="orbit-track"
                cx="48"
                cy="48"
                rx="40"
                ry="13.5"
                transform="rotate(-28 48 48)"
              />
              <ellipse
                class="orbit-track"
                cx="48"
                cy="48"
                rx="40"
                ry="13.5"
                transform="rotate(28 48 48)"
              />
            </g>

            <g v-if="!timedOut" class="dyson-pulses">
              <ellipse
                class="orbit-pulse is-a"
                cx="48"
                cy="48"
                rx="40"
                ry="13.5"
                pathLength="100"
                transform="rotate(-28 48 48)"
              />
              <ellipse
                class="orbit-pulse is-b"
                cx="48"
                cy="48"
                rx="40"
                ry="13.5"
                pathLength="100"
                transform="rotate(28 48 48)"
              />
            </g>

            <circle class="core-ring-track" cx="48" cy="48" r="24" />
            <circle class="core-ring" cx="48" cy="48" r="24" pathLength="100" />

            <g class="center-pending">
              <polygon class="star-shell" points="48,37 56,48 48,59 40,48" />
              <polygon class="star-kernel" points="48,42.5 52,48 48,53.5 44,48" />
            </g>
          </template>

          <!-- 完成 / 人工 / 待完善 / 驳回：仅保留纯粹单环与中心几何印记 -->
          <template v-else>
            <circle
              class="settled-ring"
              :class="{'is-revision-ring': isQualityRevision}"
              cx="48"
              cy="48"
              r="30"
              pathLength="100"
            />

            <g v-if="isPositive" class="center-ok">
              <path class="ok-mark" d="M36 49 L44.5 57.5 L61 39.5" pathLength="100" />
            </g>

            <g v-else-if="isManual" class="center-manual">
              <polygon class="manual-frame" points="48,35 59,41.5 59,54.5 48,61 37,54.5 37,41.5" />
              <circle class="manual-core" cx="48" cy="48" r="2.6" />
            </g>

            <!-- 待完善（质量退回）：暖琥珀校准星轨与菱形修补指针，清晰区分于警示红叉 -->
            <g v-else-if="isQualityRevision" class="center-revision">
              <ellipse
                class="revision-orbit"
                cx="48"
                cy="48"
                rx="38"
                ry="13"
                transform="rotate(-24 48 48)"
              />
              <path class="revision-mark" d="M40.5 55.5 L42.5 48.2 L52.8 37.9 L57.6 42.7 L47.3 53 Z" pathLength="100" />
              <path class="revision-tip" d="M50.2 40.5 L55 45.3" pathLength="100" />
            </g>

            <g v-else class="center-reject">
              <path class="reject-mark" d="M39.5 39.5 L56.5 56.5 M56.5 39.5 L39.5 56.5" pathLength="100" />
            </g>
          </template>
        </svg>
      </div>

      <!-- 二、极简文字核心 -->
      <div class="review-copy">
        <h2 class="review-headline">{{ headline }}</h2>

        <div class="review-meta">
          <span class="work-title" :title="receipt.title">{{ receipt.title }}</span>

          <template v-if="isPending">
            <span class="meta-dot" aria-hidden="true" />
            <button
              type="button"
              class="meta-probe"
              :disabled="isChecking"
              :title="timedOut ? '点击重新查询审核状态' : '实时同步中，点击立即刷新'"
              @click="checkNow"
            >
              <RefreshCw
                v-if="timedOut || isChecking"
                :size="11.5"
                class="probe-icon"
                :class="{'is-spin': isChecking}"
              />
              <span v-else class="probe-live-dot" aria-hidden="true" />
              <span v-if="timedOut">{{ isChecking ? '查询中' : '后台审核中 · 刷新' }}</span>
              <span v-else class="type-mono">{{ formattedElapsed }}</span>
            </button>
          </template>
        </div>

        <p v-if="isManual" class="review-subnote">
          结果将自动同步至消息中心
        </p>

        <p v-else-if="isQualityRevision && !hasRejectedGuidance" class="review-subnote">
          补充说明或完善细节后即可重新提交审核
        </p>

        <ModerationGuidanceCard
          v-if="hasRejectedGuidance"
          class="receipt-guidance"
          :tone="isQualityRevision ? 'revision' : 'violation'"
          :title="isQualityRevision ? '待完善说明与修正建议' : '审核说明与合规建议'"
          :reason="rejectedReasonText"
          :suggestions="rejectedSuggestions"
          :issue-tags="rejectedIssueTags"
          role="alert"
        />
      </div>

      <!-- 三、微弱中轴线与克制操作区 -->
      <span class="axis-rule" aria-hidden="true" />

      <div class="review-actions">
        <!-- 通过态：主入口直达目标 -->
        <template v-if="isPositive">
          <n-button
            v-if="receipt.targetId > 0"
            type="primary"
            size="small"
            class="primary-cta"
            @click="emit('open-target')"
          >
            {{ primaryActionLabel }}
            <template #icon><ArrowUpRight :size="14" /></template>
          </n-button>
          <div class="ghost-links">
            <button type="button" class="ghost-link" @click="emit('create-another')">{{ createAnotherLabel }}</button>
            <span class="link-sep" aria-hidden="true" />
            <button type="button" class="ghost-link" @click="emit('close-tab')">关闭标签</button>
          </div>
        </template>

        <!-- 待完善 / 驳回态：主入口回到编辑器并携带本次审核建议 -->
        <template v-else-if="isRejected">
          <n-button
            v-if="receipt.targetId > 0"
            type="primary"
            size="small"
            class="primary-cta"
            :class="{'is-revision-cta': isQualityRevision}"
            @click="emit('revise-rejected')"
          >
            <template #icon><PencilLine :size="13.5" /></template>
            {{ reviseCtaLabel }}
          </n-button>
          <div class="ghost-links">
            <button type="button" class="ghost-link" @click="emit('create-another')">{{ createAnotherLabel }}</button>
            <span class="link-sep" aria-hidden="true" />
            <button type="button" class="ghost-link" @click="emit('close-tab')">关闭标签</button>
          </div>
        </template>

        <!-- 审核中 / 人工复核：无厚重按钮，仅保留轻量文本动作 -->
        <template v-else>
          <div class="ghost-links">
            <button
              v-if="receipt.targetId > 0"
              type="button"
              class="ghost-link"
              @click="emit('open-target')"
            >
              {{ primaryActionLabel }}
            </button>
            <span v-if="receipt.targetId > 0" class="link-sep" aria-hidden="true" />
            <button type="button" class="ghost-link" @click="emit('create-another')">{{ createAnotherLabel }}</button>
            <span class="link-sep" aria-hidden="true" />
            <button type="button" class="ghost-link" @click="emit('close-tab')">关闭标签</button>
          </div>
        </template>
      </div>
    </div>
  </section>
</template>

<style scoped lang="scss">
.review-stage {
  --rv-accent: var(--ds-brand);
  display: flex;
  flex: 1 1 auto;
  min-height: 0;
  height: 100%;
  align-items: center;
  justify-content: center;
  padding: 24px 24px 56px;
  background: transparent;
  animation: rv-enter 220ms cubic-bezier(0.22, 1, 0.36, 1) both;

  &.is-ok {
    --rv-accent: var(--ds-success);
  }

  &.is-manual {
    --rv-accent: var(--ds-warning);
  }

  &.is-revision {
    --rv-accent: #b26b14;
  }

  &.is-rejected {
    --rv-accent: var(--ds-error);
  }
}

:root[data-theme='dark'] .review-stage.is-revision {
  --rv-accent: #ffb84d;
}

.review-core {
  width: 100%;
  max-width: 468px;
  display: flex;
  flex-direction: column;
  align-items: center;
  text-align: center;
}

/* =============== 一、状态几何徽记 =============== */
.orbital-emblem {
  width: 84px;
  height: 84px;
  display: flex;
  align-items: center;
  justify-content: center;
  color: var(--rv-accent);
  transition: color 240ms ease;
}

.orbital-svg {
  width: 84px;
  height: 84px;
  overflow: visible;
}

.orbit-track {
  stroke: color-mix(in srgb, currentColor 22%, transparent);
  stroke-width: 0.9;
}

.orbit-pulse {
  stroke: currentColor;
  stroke-width: 1.5;
  stroke-linecap: round;
  stroke-dasharray: 16 84;

  &.is-a {
    animation: rv-orbit-flow 3.2s linear infinite;
  }

  &.is-b {
    stroke-opacity: 0.78;
    animation: rv-orbit-flow-rev 4.4s linear infinite;
  }
}

.core-ring-track {
  stroke: color-mix(in srgb, currentColor 16%, transparent);
  stroke-width: 1;
}

.core-ring {
  stroke: currentColor;
  stroke-width: 1.5;
  stroke-linecap: round;
  transform-origin: 48px 48px;
}

.review-stage.is-pending:not(.is-timed-out) .core-ring {
  stroke-dasharray: 24 76;
  animation: rv-ring-sweep 2.8s cubic-bezier(0.42, 0.08, 0.58, 0.92) infinite;
}

.review-stage.is-timed-out .core-ring {
  stroke-dasharray: 18 82;
  opacity: 0.55;
}

.settled-ring {
  stroke: currentColor;
  stroke-width: 1.75;
  fill: none;

  &.is-revision-ring {
    stroke-dasharray: 84 16;
    stroke-dashoffset: 8;
    stroke-linecap: round;
  }
}

.star-shell {
  stroke: color-mix(in srgb, currentColor 65%, transparent);
  stroke-width: 1.2;
  fill: color-mix(in srgb, currentColor 7%, transparent);
  transform-origin: 48px 48px;
  animation: rv-core-breathe 2.6s ease-in-out infinite;
}

.star-kernel {
  fill: currentColor;
  transform-origin: 48px 48px;
  animation: rv-core-breathe 2.6s ease-in-out infinite reverse;
}

.review-stage.is-timed-out .star-shell,
.review-stage.is-timed-out .star-kernel {
  animation: none;
  opacity: 0.7;
}

.ok-mark {
  stroke: currentColor;
  stroke-width: 2.3;
  stroke-linecap: round;
  stroke-linejoin: round;
  stroke-dasharray: 100;
  animation: rv-draw 340ms cubic-bezier(0.22, 1, 0.36, 1) both;
}

.manual-frame {
  stroke: currentColor;
  stroke-width: 1.4;
  fill: color-mix(in srgb, currentColor 8%, transparent);
}

.manual-core {
  fill: currentColor;
}

.revision-orbit {
  stroke: color-mix(in srgb, currentColor 34%, transparent);
  stroke-width: 1.1;
  fill: none;
}

.revision-mark {
  stroke: currentColor;
  stroke-width: 1.8;
  stroke-linecap: round;
  stroke-linejoin: round;
  fill: color-mix(in srgb, currentColor 10%, transparent);
  stroke-dasharray: 100;
  animation: rv-draw 300ms cubic-bezier(0.22, 1, 0.36, 1) both;
}

.revision-tip {
  stroke: currentColor;
  stroke-width: 1.5;
  stroke-linecap: round;
}

.reject-mark {
  stroke: currentColor;
  stroke-width: 2;
  stroke-linecap: round;
  stroke-dasharray: 100;
  animation: rv-draw 260ms cubic-bezier(0.22, 1, 0.36, 1) both;
}

/* =============== 二、极简文字核心 =============== */
.review-copy {
  margin-top: 14px;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 8px;
  max-width: 100%;
}

.review-headline {
  margin: 0;
  font-size: 20px;
  font-weight: 600;
  letter-spacing: 0.04em;
  line-height: 1.3;
  color: var(--ds-text-primary);
}

.review-meta {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  flex-wrap: wrap;
  gap: 8px;
  max-width: 100%;
  font-size: 13px;
  color: var(--ds-text-secondary);
}

.work-title {
  max-width: 280px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.meta-dot {
  width: 3px;
  height: 3px;
  border-radius: 50%;
  background: var(--ds-border-strong);
  opacity: 0.45;
  flex-shrink: 0;
}

.meta-probe {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 2px 5px;
  border: none;
  border-radius: 3px;
  background: transparent;
  color: var(--ds-text-muted);
  font-size: 12px;
  font-variant-numeric: tabular-nums;
  cursor: pointer;
  transition: color 140ms ease, background-color 140ms ease;

  &:hover:not(:disabled) {
    color: var(--rv-accent);
    background: var(--ds-hover-bg);
  }

  &:disabled {
    cursor: default;
  }
}

.probe-live-dot {
  width: 5px;
  height: 5px;
  border-radius: 50%;
  background: var(--rv-accent);
  animation: rv-dot-pulse 1.8s ease-in-out infinite;
}

.probe-icon {
  flex-shrink: 0;
}

.is-spin {
  animation: rv-spin 0.8s linear infinite;
}

.review-subnote {
  margin: 2px 0 0;
  font-size: 12px;
  color: var(--ds-text-muted);
}

.receipt-guidance {
  margin-top: 8px;
  width: 100%;
  max-width: 432px;
}

/* =============== 三、中轴微线与克制操作区 =============== */
.axis-rule {
  display: block;
  width: 28px;
  height: 1px;
  margin: 22px 0 18px;
  background: color-mix(in srgb, var(--rv-accent) 42%, var(--ds-border-default));
  transition: background-color 280ms ease;
}

.review-actions {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 12px;
}

.primary-cta {
  padding-inline: 16px;

  &.is-revision-cta {
    --n-color: #b26b14;
    --n-color-hover: #c57819;
    --n-color-pressed: #96570c;
    --n-color-focus: #c57819;
    --n-border: 1px solid #b26b14;
    --n-border-hover: 1px solid #c57819;
    --n-border-pressed: 1px solid #96570c;
    --n-border-focus: 1px solid #c57819;
    --n-text-color: #fffdf8;
    --n-text-color-hover: #fffdf8;
    --n-text-color-pressed: #fffdf8;
    --n-text-color-focus: #fffdf8;
  }
}

:root[data-theme='dark'] .primary-cta.is-revision-cta {
  --n-color: #f5b041;
  --n-color-hover: #ffc464;
  --n-color-pressed: #dc972b;
  --n-color-focus: #ffc464;
  --n-border: 1px solid #f5b041;
  --n-border-hover: 1px solid #ffc464;
  --n-border-pressed: 1px solid #dc972b;
  --n-border-focus: 1px solid #ffc464;
  --n-text-color: #181004;
  --n-text-color-hover: #181004;
  --n-text-color-pressed: #181004;
  --n-text-color-focus: #181004;
}

.ghost-links {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 10px;
}

.ghost-link {
  padding: 3px 6px;
  border: none;
  border-radius: 3px;
  background: transparent;
  color: var(--ds-text-muted);
  font-size: 12.5px;
  cursor: pointer;
  transition: color 140ms ease, background-color 140ms ease;

  &:hover {
    color: var(--ds-text-primary);
    background: var(--ds-hover-bg);
  }
}

.link-sep {
  width: 1px;
  height: 10px;
  background: var(--ds-border-default);
}

/* =============== 关键帧动画 =============== */
@keyframes rv-enter {
  from {
    opacity: 0;
    transform: translateY(6px);
  }

  to {
    opacity: 1;
    transform: translateY(0);
  }
}

@keyframes rv-orbit-flow {
  from {
    stroke-dashoffset: 0;
  }

  to {
    stroke-dashoffset: -100;
  }
}

@keyframes rv-orbit-flow-rev {
  from {
    stroke-dashoffset: 0;
  }

  to {
    stroke-dashoffset: 100;
  }
}

@keyframes rv-ring-sweep {
  0% {
    transform: rotate(0deg);
    stroke-dasharray: 16 84;
  }

  50% {
    transform: rotate(200deg);
    stroke-dasharray: 42 58;
  }

  100% {
    transform: rotate(360deg);
    stroke-dasharray: 16 84;
  }
}

@keyframes rv-core-breathe {
  0%,
  100% {
    transform: scale(0.92);
    opacity: 0.72;
  }

  50% {
    transform: scale(1.06);
    opacity: 1;
  }
}

@keyframes rv-draw {
  from {
    stroke-dashoffset: 100;
  }

  to {
    stroke-dashoffset: 0;
  }
}

@keyframes rv-dot-pulse {
  0%,
  100% {
    opacity: 0.35;
  }

  50% {
    opacity: 1;
  }
}

@keyframes rv-spin {
  to {
    transform: rotate(360deg);
  }
}

@media (prefers-reduced-motion: reduce) {
  .review-stage,
  .orbit-pulse,
  .core-ring,
  .star-shell,
  .star-kernel,
  .ok-mark,
  .revision-mark,
  .reject-mark,
  .probe-live-dot,
  .is-spin {
    animation: none !important;
  }
}
</style>

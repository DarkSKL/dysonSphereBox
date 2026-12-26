<script setup lang="ts">
import {AlertCircle, AlertTriangle, X} from '@lucide/vue'
import {computed} from 'vue'
import type {StudioRevisionFeedback} from '../../../composables/community/useCreatorStudio'
import type {MuteStatus} from '../../../types/cocreator'
import type {MarketAttachmentHints} from '../../../types/market'
import {formatMuteDeadline} from '../../../utils/forum/forum-moderation'
import {moderationIssueTagLabel, type ModerationFeedback} from '../../../utils/moderation-feedback'

// =============== 发布检查抽屉内的平铺提醒行 ===============
// 说明：与发布检查清单共用同一套平铺行样式（左 13.5px 语义图标 + 右 12px 标题 / 11px 说明行），
//       不套外框卡片、不加粗色竖条、不放编号小方块，统一承接禁言提醒、审核回复、提交拦截、发布前自检与附件重选提示。
// 交互：审核回复行保留轻量关闭按钮；待重选附件行提供轻量文字操作入口，不打断原有修复链路。
// 边界：纯展示与意图上抛组件；建议项若已完整包含在原因文案中则自动去重，避免重复刷屏。

const props = withDefaults(defineProps<{
  readonly muteStatus?: MuteStatus | null
  readonly showRevisionNotice?: boolean
  readonly revisionFeedback?: StudioRevisionFeedback | null
  readonly fallbackRevisionReason?: string
  readonly moderationFeedback?: ModerationFeedback | null
  readonly showLivePrecheck?: boolean
  readonly livePrecheck?: ModerationFeedback | null
  readonly needsReattach?: boolean
  readonly restoreHint?: string
  readonly missingAttachments?: MarketAttachmentHints | null
}>(), {
  muteStatus: null,
  showRevisionNotice: false,
  revisionFeedback: null,
  fallbackRevisionReason: '',
  moderationFeedback: null,
  showLivePrecheck: false,
  livePrecheck: null,
  needsReattach: false,
  restoreHint: '',
  missingAttachments: null,
})

const emit = defineEmits<{
  (event: 'dismiss-revision'): void
  (event: 'select-file'): void
  (event: 'pick-cover'): void
  (event: 'open-image-modal'): void
}>()

function filterDistinctSuggestions(reason: string, suggestions?: readonly string[]): string[] {
  const normalizedReason = reason.trim()
  const seen = new Set<string>()
  const result: string[] = []
  for (const raw of suggestions ?? []) {
    const tip = raw.trim()
    if (!tip || seen.has(tip)) continue
    if (normalizedReason && normalizedReason.includes(tip)) continue
    seen.add(tip)
    result.push(tip)
    if (result.length >= 3) break
  }
  return result
}

const muteDetailLines = computed<string[]>(() => {
  const mute = props.muteStatus
  if (!mute?.muted) return []
  const metaParts: string[] = []
  const deadline = formatMuteDeadline(mute.permanent, mute.expiresAt)
  if (deadline) metaParts.push(deadline)
  if (mute.actorName?.trim()) metaParts.push(`操作人：${mute.actorName.trim()}`)
  const lines: string[] = []
  if (metaParts.length > 0) lines.push(metaParts.join(' · '))
  if (mute.reason?.trim()) lines.push(`原因：${mute.reason.trim()}`)
  return lines.length > 0 ? lines : ['暂不可发帖、回复或提交反馈']
})

const revisionIsViolation = computed(() => props.revisionFeedback?.rejectKind !== 'quality')
const revisionTitle = computed(() => (
  revisionIsViolation.value ? '上次审核未通过' : '上次审核修改建议'
))
const revisionReason = computed(() => (
  props.revisionFeedback?.reviewReason?.trim()
  || props.fallbackRevisionReason.trim()
  || '请根据审核提示修改后重新提交。'
))
const revisionSuggestions = computed(() => (
  filterDistinctSuggestions(revisionReason.value, props.revisionFeedback?.suggestions)
))
const revisionIssueText = computed(() => {
  const labels = (props.revisionFeedback?.issueTags ?? [])
    .map((tag) => tag.trim())
    .filter(Boolean)
    .slice(0, 6)
    .map((tag) => moderationIssueTagLabel(tag))
  return labels.length > 0 ? `涉及：${labels.join(' · ')}` : ''
})

const moderationTitle = computed(() => (
  props.moderationFeedback?.errorCode === 'MODERATION_KEYWORD_BLOCKED'
    ? '内容未通过词库校验'
    : '发布前自检未通过'
))
const moderationReason = computed(() => props.moderationFeedback?.reason?.trim() ?? '')
const moderationSuggestions = computed(() => (
  filterDistinctSuggestions(moderationReason.value, props.moderationFeedback?.suggestions)
))

const livePrecheckSuggestions = computed(() => (
  filterDistinctSuggestions('', props.livePrecheck?.suggestions)
))

const hasAnyRow = computed(() => Boolean(
  props.muteStatus?.muted
  || (props.showRevisionNotice && props.revisionFeedback)
  || props.moderationFeedback
  || (props.showLivePrecheck && livePrecheckSuggestions.value.length > 0)
  || props.needsReattach,
))
</script>

<template>
  <!-- ~ 发布检查抽屉顶部平铺提醒列表（与下方逐项检查行保持同一扁平视觉语法） -->
  <!-- * 说明：依次呈现禁言状态、审核驳回回复、提交拦截提示、发布前实时自检与本机附件重选入口 -->
  <!-- * 边界：无任何提醒项时不渲染容器与分割线；仅使用 --ds-* 语义色，不嵌套带边框卡片 -->
  <ul v-if="hasAnyRow" class="check-alert-list" aria-label="发布提醒">
    <li v-if="muteStatus?.muted" class="check-alert-row is-warn" role="status">
      <AlertTriangle :size="13.5" class="check-alert-icon" aria-hidden="true" />
      <div class="check-alert-copy">
        <span class="check-alert-label">当前账号处于禁言状态</span>
        <span v-for="(line, idx) in muteDetailLines" :key="`mute-${idx}`" class="check-alert-detail">
          {{ line }}
        </span>
      </div>
    </li>

    <li
      v-if="showRevisionNotice && revisionFeedback"
      class="check-alert-row"
      :class="revisionIsViolation ? 'is-error' : 'is-warn'"
      role="status"
    >
      <AlertCircle v-if="revisionIsViolation" :size="13.5" class="check-alert-icon" aria-hidden="true" />
      <AlertTriangle v-else :size="13.5" class="check-alert-icon" aria-hidden="true" />
      <div class="check-alert-copy">
        <div class="check-alert-head">
          <span class="check-alert-label">{{ revisionTitle }}</span>
          <button
            type="button"
            class="check-alert-dismiss"
            aria-label="收起该提醒"
            @click="emit('dismiss-revision')"
          >
            <X :size="12" :stroke-width="2" aria-hidden="true" />
          </button>
        </div>
        <span class="check-alert-detail">{{ revisionReason }}</span>
        <span v-for="(tip, idx) in revisionSuggestions" :key="`rev-${idx}`" class="check-alert-detail">
          · {{ tip }}
        </span>
        <span v-if="revisionIssueText" class="check-alert-meta">{{ revisionIssueText }}</span>
      </div>
    </li>

    <li
      v-if="moderationFeedback"
      class="check-alert-row is-error"
      role="alert"
    >
      <AlertCircle :size="13.5" class="check-alert-icon" aria-hidden="true" />
      <div class="check-alert-copy">
        <span class="check-alert-label">{{ moderationTitle }}</span>
        <span v-if="moderationReason" class="check-alert-detail">{{ moderationReason }}</span>
        <span v-for="(tip, idx) in moderationSuggestions" :key="`mod-${idx}`" class="check-alert-detail">
          {{ moderationReason ? `· ${tip}` : tip }}
        </span>
      </div>
    </li>

    <li
      v-else-if="showLivePrecheck && livePrecheckSuggestions.length > 0"
      class="check-alert-row is-warn"
      role="status"
    >
      <AlertTriangle :size="13.5" class="check-alert-icon" aria-hidden="true" />
      <div class="check-alert-copy">
        <span class="check-alert-label">发布前自检</span>
        <span v-for="(tip, idx) in livePrecheckSuggestions" :key="`pre-${idx}`" class="check-alert-detail">
          {{ livePrecheckSuggestions.length > 1 ? `· ${tip}` : tip }}
        </span>
      </div>
    </li>

    <li v-if="needsReattach" class="check-alert-row is-warn" role="status">
      <AlertTriangle :size="13.5" class="check-alert-icon" aria-hidden="true" />
      <div class="check-alert-copy">
        <span class="check-alert-label">请重新附加本机文件</span>
        <span class="check-alert-detail">{{ restoreHint || '草稿正文已恢复，需重新选择本地文件与图片。' }}</span>
        <div
          v-if="missingAttachments?.fileName || missingAttachments?.coverName || missingAttachments?.images?.length"
          class="check-alert-actions"
        >
          <button
            v-if="missingAttachments?.fileName"
            type="button"
            class="check-alert-link"
            @click="emit('select-file')"
          >
            重选文件
          </button>
          <button
            v-if="missingAttachments?.coverName"
            type="button"
            class="check-alert-link"
            @click="emit('pick-cover')"
          >
            重选封面
          </button>
          <button
            v-if="missingAttachments?.images?.length"
            type="button"
            class="check-alert-link"
            @click="emit('open-image-modal')"
          >
            重新插图
          </button>
        </div>
      </div>
    </li>
  </ul>
</template>

<style scoped lang="scss">
.check-alert-list {
  list-style: none;
  margin: 0 0 6px;
  padding: 0 0 6px;
  border-bottom: 1px solid var(--ds-border-subtle);
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.check-alert-row {
  display: flex;
  align-items: flex-start;
  gap: 8px;
  width: 100%;
  padding: 4px 5px;
  font-size: 12px;
  line-height: 1.45;
  text-align: left;

  &.is-warn .check-alert-icon {
    color: var(--ds-warning);
  }

  &.is-error .check-alert-icon,
  &.is-error .check-alert-label,
  &.is-error .check-alert-detail {
    color: var(--ds-error);
  }
}

.check-alert-icon {
  margin-top: 2px;
  flex-shrink: 0;
}

.check-alert-copy {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.check-alert-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 6px;
}

.check-alert-label {
  font-weight: 500;
  color: var(--ds-text-primary);
}

.check-alert-detail {
  font-size: 11px;
  line-height: 1.5;
  color: var(--ds-text-muted);
  word-break: break-word;
}

.check-alert-meta {
  font-size: 10.5px;
  line-height: 1.45;
  color: var(--ds-text-muted);
  opacity: 0.85;
}

.check-alert-dismiss {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 18px;
  height: 18px;
  padding: 0;
  border: none;
  border-radius: 3px;
  background: transparent;
  color: var(--ds-text-muted);
  cursor: pointer;
  flex-shrink: 0;
  transition: background-color 120ms ease, color 120ms ease;

  &:hover {
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }
}

.check-alert-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 10px;
  padding-top: 2px;
}

.check-alert-link {
  padding: 0;
  border: none;
  background: transparent;
  color: var(--ds-brand);
  font: inherit;
  font-size: 11px;
  font-weight: 500;
  cursor: pointer;

  &:hover {
    text-decoration: underline;
  }
}
</style>

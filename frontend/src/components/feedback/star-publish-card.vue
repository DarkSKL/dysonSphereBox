<script setup lang="ts">
import {AlertCircle, X} from '@lucide/vue'
import {computed, nextTick, onActivated, onBeforeUnmount, onDeactivated, ref, watch} from 'vue'

import {useGalaxyTheme} from '../../composables/feedback/useGalaxyTheme'
import {accountUser} from '../../services/system/account'
import type {DraftFeedbackImage} from '../../types/feedback'
import {
  checkFeedbackStarPrecheck,
  type DEFAULT_FEEDBACK_PRECHECK,
  type ModerationFeedback,
} from '../../utils/moderation-feedback'
import CommunityEmojiEditor from '../common/community-emoji-editor.vue'
import ModerationGuidanceCard from '../common/moderation-guidance-card.vue'
import StarAvatar from './star-avatar.vue'
import StarDraftImages from './star-draft-images.vue'

const props = withDefaults(defineProps<{
  open: boolean
  body: string
  showName: boolean
  length: number
  limit: number
  valid: boolean
  saving: boolean
  error: string
  moderationFeedback?: ModerationFeedback | null
  precheckLimits?: Partial<typeof DEFAULT_FEEDBACK_PRECHECK> | null
  disabled: boolean
  images?: readonly DraftFeedbackImage[]
  imageBusy?: boolean
  imageLimit?: number
  emojiCount?: number
  emojiLimit?: number
}>(), {
  moderationFeedback: null,
  precheckLimits: null,
  images: () => [],
  imageBusy: false,
  imageLimit: 4,
  emojiCount: 0,
  emojiLimit: 16,
})

const emit = defineEmits<{
  text: [value: string]
  name: [value: boolean]
  submit: []
  close: []
  chooseImages: []
  addImagePaths: [paths: string[]]
  addImageFiles: [files: File[]]
  removeImage: [index: number]
}>()

// =============== 发布一颗星弹窗卡片 ===============
// 说明：与星点详情弹窗（star-detail-card）共享 8px 外框、括角装饰与双主题遮罩体系；
//       正文输入统一复用 CommunityEmojiEditor，输入表情即刻渲染 24×24px 本地 WebP 图片，
//       并将表情选择器、插图按钮、署名切换、字数统计与提交按钮整齐收拢于论坛风格一体式底栏。
// 交互：打开自动聚焦编辑器，Ctrl/Cmd + Enter 快捷提交；按「灯箱 → 表情浮层 → 发布卡」分层响应 Esc。
// 边界：提交审核期间禁止关闭，遮罩点击要求按下与抬起均落在遮罩自身，避免划选文字拖出误关。
const theme = useGalaxyTheme()
const cardRef = ref<HTMLElement>()
const editorRef = ref<InstanceType<typeof CommunityEmojiEditor>>()
const active = ref(true)
let pointerStartedOnBackdrop = false
let keydownBound = false

const FOCUSABLE_SELECTOR = [
  'a[href]',
  'button:not([disabled])',
  'input:not([disabled]):not([type="hidden"])',
  'select:not([disabled])',
  'textarea:not([disabled])',
  '[tabindex]:not([tabindex="-1"])',
  '[contenteditable="true"]',
].join(',')

const currentNickName = computed(() => accountUser.value?.nickName || accountUser.value?.userName || '我的昵称')
const publishIdentityLabel = computed(() => (props.showName ? `以 ${currentNickName.value} 署名发布` : '匿名发布'))
const canSubmit = computed(() => props.valid && !props.disabled && !props.saving)
const livePrecheck = computed(() => (
  props.body.trim().length > 0
    ? checkFeedbackStarPrecheck(props.body, props.images.length > 0, props.precheckLimits)
    : null
))

function handleSubmit(): void {
  if (canSubmit.value) emit('submit')
}

// =============== 焦点循环陷阱与全局快捷键 ===============
// 说明：在弹窗打开且页面处于激活态期间注册 window 级 keydown 监听，统一承接分层 Escape 与 Tab 焦点循环。
// 边界：页面被 KeepAlive 缓存或弹窗关闭时立即注销；外层全局抽屉/弹窗/表情浮层聚焦时不劫持其按键。
function getFocusableElements(container: HTMLElement): HTMLElement[] {
  return Array.from(container.querySelectorAll<HTMLElement>(FOCUSABLE_SELECTOR)).filter((el) => {
    if (el.tabIndex < 0 || el.hasAttribute('disabled') || el.getAttribute('aria-disabled') === 'true' || el.getAttribute('aria-hidden') === 'true') {
      return false
    }
    if (el.closest('[inert], [hidden]')) return false
    return el.offsetParent !== null || el.getClientRects().length > 0
  })
}

function dismissOpenEmojiPopover(): boolean {
  const popover = document.querySelector('.forum-emoji-popover')
  if (!popover) return false
  const activeTrigger = cardRef.value?.querySelector<HTMLButtonElement>('.emoji-trigger-btn.is-active')
    ?? document.querySelector<HTMLButtonElement>('.emoji-trigger-btn.is-active')
  if (activeTrigger) {
    activeTrigger.click()
    return true
  }
  return false
}

function handleModalKeydown(event: KeyboardEvent): void {
  const container = cardRef.value
  if (!props.open || !active.value || !container?.isConnected) return
  if (document.querySelector('.community-lightbox-overlay')) return
  const activeEl = document.activeElement instanceof HTMLElement ? document.activeElement : null
  if (activeEl?.closest('.n-modal-container, .n-drawer-container')) return

  if (event.key === 'Escape') {
    if (event.defaultPrevented || event.isComposing) return
    if (dismissOpenEmojiPopover()) {
      event.preventDefault()
      event.stopPropagation()
      return
    }
    event.preventDefault()
    event.stopPropagation()
    requestClose()
    return
  }

  if (event.key === 'Tab') {
    if (activeEl?.closest('.forum-emoji-popover')) return
    const focusables = getFocusableElements(container)
    if (!focusables.length) {
      event.preventDefault()
      container.focus({preventScroll: true})
      return
    }
    const first = focusables[0]
    const last = focusables[focusables.length - 1]
    const inside = activeEl ? container.contains(activeEl) : false

    if (!inside) {
      event.preventDefault()
      ;(event.shiftKey ? last : first).focus({preventScroll: true})
    } else if (event.shiftKey) {
      if (activeEl === first || activeEl === container) {
        event.preventDefault()
        last.focus({preventScroll: true})
      }
    } else if (activeEl === last) {
      event.preventDefault()
      first.focus({preventScroll: true})
    }
  }
}

function syncKeydownListener(enabled: boolean): void {
  if (enabled && !keydownBound) {
    window.addEventListener('keydown', handleModalKeydown)
    keydownBound = true
  } else if (!enabled && keydownBound) {
    window.removeEventListener('keydown', handleModalKeydown)
    keydownBound = false
  }
}

watch(
  [() => props.open, active],
  ([opened, isActive]) => {
    syncKeydownListener(opened && isActive)
  },
  {immediate: true},
)

watch(
  () => props.open,
  (opened) => {
    pointerStartedOnBackdrop = false
    if (!opened) return
    void nextTick(() => {
      editorRef.value?.focus('end')
    })
  },
  {immediate: true},
)

onActivated(() => {
  active.value = true
})
onDeactivated(() => {
  active.value = false
})
onBeforeUnmount(() => {
  syncKeydownListener(false)
})

function onBackdropPointerDown(): void {
  pointerStartedOnBackdrop = true
}

function onCardPointerDown(): void {
  pointerStartedOnBackdrop = false
}

function onBackdropClick(): void {
  const shouldClose = pointerStartedOnBackdrop
  pointerStartedOnBackdrop = false
  if (shouldClose) requestClose()
}

function requestClose(): void {
  if (props.saving) return
  emit('close')
}

function focusEditor(): void {
  editorRef.value?.focus('end')
}

defineExpose({
  focusEditor,
})
</script>

<template>
  <!-- ~ 发布反馈弹窗卡片 -->
  <!-- * 说明：在星图中央弹出卡片式发布框，复用 CommunityEmojiEditor 所见即所得渲染表情图与多图附件，底栏对齐论坛紧凑风格。 -->
  <!-- * 交互：切换「显示我的昵称」即时联动顶栏头像与署名预览；支持点击选图、拖入、Ctrl+V 粘图与 Ctrl/Cmd+Enter 快捷提交。 -->
  <!-- * 依赖：useFeedbackEditor 草稿与附件状态、accountUser 账号资料、CommunityEmojiEditor 与 StarDraftImages。 -->
  <!-- * 边界：提交中禁止关闭；草稿在取消关闭后自动保留。 -->
  <Transition name="star-card-modal">
    <div
      v-if="open"
      class="star-card-backdrop"
      :class="'is-' + theme.mode"
      @pointerdown.self="onBackdropPointerDown"
      @click.self="onBackdropClick"
      @wheel.stop
    >
      <section
        ref="cardRef"
        class="star-publish-card ds-bracket"
        role="dialog"
        aria-modal="true"
        aria-labelledby="feedback-publish-card-title"
        tabindex="-1"
        @pointerdown="onCardPointerDown"
      >
        <header class="publish-header">
          <div class="publish-heading">
            <span class="publish-avatar" aria-hidden="true">
              <StarAvatar
                identity="publish-preview"
                :anonymous="!showName"
                :source="showName ? (accountUser?.headerImg ?? '') : ''"
              />
            </span>
            <div class="publish-titles">
              <h2 id="feedback-publish-card-title" class="publish-title">发布一颗星</h2>
              <p class="publish-sub">{{ publishIdentityLabel }}</p>
            </div>
          </div>

          <n-tooltip :delay="240" placement="bottom-end">
            <template #trigger>
              <button
                type="button"
                class="publish-close"
                aria-label="关闭发布窗口"
                :disabled="saving"
                @click="requestClose"
              >
                <X :size="16" :stroke-width="1.9" aria-hidden="true" />
              </button>
            </template>
            关闭 (Esc)
          </n-tooltip>
        </header>

        <div class="publish-body">
          <CommunityEmojiEditor
            ref="editorRef"
            :compact="false"
            :model-value="body"
            placeholder="想让开发组和其他玩家知道什么？（支持插入表情、拖入或粘贴截图，Ctrl+Enter 提交）"
            :disabled="saving"
            :min-height="136"
            :max-height="270"
            :max-length="limit"
            :max-emojis="emojiLimit"
            allow-images
            :image-count="images.length"
            :max-images="imageLimit"
            :image-busy="imageBusy"
            :invalid="length > limit"
            aria-label="反馈内容"
            emoji-placement="top-start"
            @update:model-value="emit('text', $event)"
            @submit="handleSubmit"
            @escape="requestClose"
            @choose-images="emit('chooseImages')"
            @drop-image-paths="emit('addImagePaths', $event)"
            @drop-image-files="emit('addImageFiles', $event)"
            @paste-images="emit('addImageFiles', $event)"
          >
            <template v-if="images.length > 0" #attachments>
              <StarDraftImages
                :images="images"
                :limit="imageLimit"
                :busy="imageBusy"
                :disabled="saving"
                @remove="emit('removeImage', $event)"
                @add="emit('chooseImages')"
              />
            </template>

            <template #tools-extra>
              <span class="publish-tool-sep" aria-hidden="true" />
              <n-checkbox
                size="small"
                :checked="showName"
                :disabled="saving"
                @update:checked="emit('name', $event)"
              >
                显示我的昵称
              </n-checkbox>
            </template>

            <template #actions>
              <n-button quaternary size="small" :disabled="saving" @click="requestClose">
                取消
              </n-button>
              <n-button
                type="primary"
                size="small"
                :loading="saving"
                :disabled="!canSubmit"
                @click="handleSubmit"
              >
                提交审核
              </n-button>
            </template>
          </CommunityEmojiEditor>

          <p v-if="images.length === 0" class="publish-media-hint">
            可附加最多 {{ imageLimit }} 张 JPG / PNG / WebP 截图（单张 ≤ 5 MiB），支持点击图片按钮、拖入或 Ctrl+V 粘贴；审核通过后对外展示。
          </p>

          <ModerationGuidanceCard
            v-if="moderationFeedback"
            :tone="moderationFeedback.errorCode === 'MODERATION_KEYWORD_BLOCKED' ? 'violation' : 'precheck'"
            :title="moderationFeedback.errorCode === 'MODERATION_KEYWORD_BLOCKED' ? '内容未通过词库校验' : '发布前自检未通过'"
            :reason="moderationFeedback.reason"
            :suggestions="moderationFeedback.suggestions"
            compact
            role="alert"
          />

          <ModerationGuidanceCard
            v-else-if="livePrecheck"
            tone="precheck"
            title="发布前自检"
            :suggestions="livePrecheck.suggestions"
            compact
          />

          <div v-if="error && !moderationFeedback" class="publish-error" role="alert">
            <AlertCircle :size="14" class="error-icon" aria-hidden="true" />
            <span>{{ error }}</span>
          </div>
        </div>
      </section>
    </div>
  </Transition>
</template>

<style scoped lang="scss">
// =============== 遮罩与弹窗卡片外壳 ===============
// 说明：与 star-detail-card 保持同一套遮罩、圆角、细边框与括角视觉规范。
.star-card-backdrop {
  position: absolute;
  z-index: 4;
  inset: 0;
  display: grid;
  place-items: center;
  padding: 20px;
  background: rgb(1 4 12 / 0.58);
  backdrop-filter: blur(8px);

  &.is-light {
    background: rgb(232 232 234 / 0.62);
    backdrop-filter: blur(6px);
  }
}

.star-publish-card {
  --bracket-size: 16px;
  --bracket-color: color-mix(in srgb, var(--ds-brand) 52%, transparent);
  position: relative;
  display: flex;
  flex-direction: column;
  width: min(600px, calc(100% - 20px));
  max-height: min(680px, calc(100% - 20px));
  overflow: hidden;
  border-radius: 8px;
  background: var(--ds-bg-panel);
  color: var(--ds-text-primary);
  box-shadow: 0 26px 76px rgb(0 0 0 / 0.46);
  isolation: isolate;

  // 说明：发布卡片含 8px 圆角与 overflow: hidden，使用 ::before 内描边使 ::after 流光与大圆角外缘精确重合。
  &::before {
    content: '';
    position: absolute;
    inset: 0;
    z-index: 3;
    border-radius: inherit;
    box-shadow: inset 0 0 0 1px var(--ds-border-default);
    pointer-events: none;
  }

  &.ds-bracket::after {
    z-index: 4;
  }

  &:focus {
    outline: none;
  }
}

.is-light .star-publish-card {
  --bracket-color: var(--ds-border-strong);
  box-shadow: 0 22px 58px rgb(0 0 0 / 0.14);
}

// =============== 单排顶栏 ===============
.publish-header {
  flex: 0 0 auto;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 13px 14px 13px 20px;
  border-bottom: 1px solid var(--ds-border-subtle);
}

.publish-heading {
  display: flex;
  align-items: center;
  gap: 10px;
  min-width: 0;
}

.publish-avatar {
  flex: none;
  width: 34px;
  height: 34px;
  overflow: hidden;
  border: 1px solid var(--ds-border-default);
  border-radius: 50%;
  background: var(--ds-bg-panel-elevated);
}

.publish-titles {
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 1px;
}

.publish-title {
  margin: 0;
  color: var(--ds-text-primary);
  font-size: 14.5px;
  font-weight: 600;
  line-height: 1.35;
}

.publish-sub {
  margin: 0;
  color: var(--ds-text-muted);
  font-size: 11.5px;
  line-height: 1.3;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.publish-close {
  flex: none;
  display: grid;
  place-items: center;
  width: 28px;
  height: 28px;
  padding: 0;
  border: 0;
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-secondary);
  cursor: pointer;
  transition: background-color 140ms ease, color 140ms ease;

  &:hover:not(:disabled) {
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }

  &:focus-visible {
    outline: 2px solid var(--ds-brand);
    outline-offset: 1px;
  }

  &:disabled {
    opacity: 0.4;
    cursor: not-allowed;
  }
}

// =============== 正文编辑器承载区 ===============
.publish-body {
  display: flex;
  flex-direction: column;
  gap: 10px;
  padding: 16px 20px 18px;
  overflow: auto;
}

.publish-tool-sep {
  width: 1px;
  height: 14px;
  margin: 0 4px;
  background: var(--ds-border-subtle);
}

.publish-media-hint {
  margin: 0;
  color: var(--ds-text-muted);
  font-size: 11.5px;
  line-height: 1.45;
}

.publish-error {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 8px 10px;
  border: 1px solid var(--ds-error-border);
  border-radius: 4px;
  background: var(--ds-error-bg);
  color: var(--ds-error);
  font-size: 12.5px;
  line-height: 1.45;
  overflow-wrap: anywhere;
}

.error-icon {
  flex: none;
}

// =============== 弹窗动效 ===============
.star-card-modal-enter-active {
  transition: opacity 200ms cubic-bezier(0.22, 1, 0.36, 1);

  .star-publish-card {
    transition: transform 240ms cubic-bezier(0.22, 1, 0.36, 1), opacity 200ms ease-out;
  }
}

.star-card-modal-leave-active {
  pointer-events: none;
  transition: opacity 150ms cubic-bezier(0.4, 0, 1, 1);

  .star-publish-card {
    transition: transform 150ms cubic-bezier(0.4, 0, 1, 1), opacity 135ms ease-in;
  }
}

.star-card-modal-enter-from,
.star-card-modal-leave-to {
  opacity: 0;

  .star-publish-card {
    opacity: 0;
    transform: translateY(10px) scale(0.975);
  }
}

@media (prefers-reduced-motion: reduce) {
  .star-card-modal-enter-active,
  .star-card-modal-leave-active,
  .star-card-modal-enter-active .star-publish-card,
  .star-card-modal-leave-active .star-publish-card {
    transition: opacity 120ms ease;
    transform: none;
  }
}
</style>

<script setup lang="ts">
import {
  AlertCircle,
  CornerDownRight,
  FilePlus2,
  Heart,
  Image as ImageIcon,
  ImagePlus,
  Loader2,
  MessageCircle,
  PencilLine,
  X,
} from '@lucide/vue'
import {computed, nextTick, onActivated, onBeforeUnmount, onDeactivated, ref, watch} from 'vue'

import {claimDomFileDrop, hasDraggedFiles, retainWailsFileDrop} from '../../services/wails-file-drop'
import {feedbackPreview, type DraftFeedbackImage, type ReplyTarget} from '../../types/feedback'
import type {ForumEmojiItem} from '../../utils/forum/forum-emojis'
import {
  checkFeedbackStarPrecheck,
  type DEFAULT_FEEDBACK_PRECHECK,
  type ModerationFeedback,
} from '../../utils/moderation-feedback'
import CommunityEmojiEditor from '../common/community-emoji-editor.vue'
import ModerationGuidanceCard from '../common/moderation-guidance-card.vue'
import ForumEmojiPicker from '../forum/editor/forum-emoji-picker.vue'
import StarDraftImages from './star-draft-images.vue'

export type CardComposerMode = 'comment' | 'edit' | 'supplement'

const props = withDefaults(defineProps<{
  published: boolean
  liked: boolean
  likeCount: number
  discussionCount: number
  busy: boolean
  writing: boolean
  mode: CardComposerMode | null
  body: string
  length: number
  limit: number
  valid: boolean
  saving: boolean
  error: string
  moderationFeedback?: ModerationFeedback | null
  precheckLimits?: Partial<typeof DEFAULT_FEEDBACK_PRECHECK> | null
  disabled: boolean
  canTransfer: boolean
  replyTo?: ReplyTarget | null
  images?: readonly DraftFeedbackImage[]
  imageBusy?: boolean
  imageLimit?: number
  emojiCount?: number
  emojiLimit?: number
}>(), {
  moderationFeedback: null,
  precheckLimits: null,
  replyTo: null,
  images: () => [],
  imageBusy: false,
  imageLimit: 2,
  emojiCount: 0,
  emojiLimit: 8,
})

const emit = defineEmits<{
  like: []
  openComment: []
  text: [value: string]
  submit: []
  close: []
  transfer: []
  clearReplyTo: []
  /** 仅在 edit 态由底栏表情选择器派发，交由父级转调 star-detail 原位编辑器插入真实表情节点 */
  insertEmoji: [emoji: ForumEmojiItem]
  chooseImages: []
  addImagePaths: [paths: string[]]
  addImageFiles: [files: File[]]
  removeImage: [index: number]
}>()

// =============== 融合互动与论坛风格紧凑评论底栏 ===============
// 说明：常态单行展示快捷留言触发条、点赞与讨论总数；展开态全面对齐论坛 forum-editor.vue 紧凑评论框：
//       comment/supplement 态由 CommunityEmojiEditor 一体化承载所见即所得表情输入、拖图粘图与底栏操作；
//       edit 态承接底栏紧凑工具条（表情选择器联动正文原位编辑器、附图管理与提交审核）。
// 交互：Ctrl/Cmd + Enter 快捷提交；Esc 按「灯箱 → 表情浮层 → 展开输入区」分层收起。
// 边界：未过审私有星隐藏常态互动栏，仅在作者进入编辑态时展开底部控制条。
const editorRef = ref<InstanceType<typeof CommunityEmojiEditor>>()
const active = ref(true)
const isEditBarDragOver = ref(false)
let editBarDragDepth = 0
let disposeEditBarDrop: (() => void) | null = null
let cancelEditBarDropClaim: (() => void) | null = null

const currentMeta = computed(() => {
  if (!props.mode) return null
  if (props.mode === 'edit') {
    return {label: '编辑正文', placeholder: '修改反馈正文…', submitLabel: '提交审核'}
  }
  if (props.mode === 'supplement') {
    return {label: '追加追评', placeholder: '补充后续进展、复现步骤或截图…（Ctrl+Enter 提交）', submitLabel: '提交审核'}
  }
  if (props.replyTo && !props.replyTo.unavailable) {
    return {
      label: '回复讨论',
      placeholder: `回复 @${props.replyTo.displayName || '玩家'}…（Ctrl+Enter 发送）`,
      submitLabel: '发送',
    }
  }
  return {
    label: '写留言',
    placeholder: '写下你的看法或建议…（支持表情、拖入或粘贴图片，Ctrl+Enter 发送）',
    submitLabel: '发送',
  }
})

const showIdleBar = computed(() => !props.mode && props.published)
const visible = computed(() => Boolean(props.mode) || showIdleBar.value)
const canSubmit = computed(() => props.valid && !props.disabled && !props.saving)
const liveEditPrecheck = computed(() => (
  props.mode === 'edit' && props.body.trim().length > 0
    ? checkFeedbackStarPrecheck(props.body, props.images.length > 0, props.precheckLimits)
    : null
))
const remainingImages = computed(() => Math.max(0, props.imageLimit - props.images.length))
const isImageLimitReached = computed(() => remainingImages.value <= 0)
const canChooseImages = computed(() => !props.saving && !props.imageBusy && !isImageLimitReached.value)
const showEditorHeader = computed(() => (
  (props.mode === 'comment' && Boolean(props.replyTo)) || props.mode === 'supplement'
))
const replyBannerPreview = computed(() => feedbackPreview(props.replyTo?.preview || '', 120) || '[图片]')

function handleSubmit(): void {
  if (canSubmit.value) emit('submit')
}

function handleEscape(): void {
  if (props.saving) return
  emit('close')
}

// =============== 编辑模式底栏拖图与粘贴兼容 ===============
function extractImageFiles(event: ClipboardEvent): File[] {
  const data = event.clipboardData
  if (!data) return []
  const files: File[] = []
  for (const item of Array.from(data.items ?? [])) {
    if (item.kind !== 'file' || !item.type.startsWith('image/')) continue
    const file = item.getAsFile()
    if (file) files.push(file)
  }
  if (!files.length) {
    for (const file of Array.from(data.files ?? [])) {
      if (file.type.startsWith('image/')) files.push(file)
    }
  }
  return files
}

function onEditBarPaste(event: ClipboardEvent): void {
  if (props.saving || props.imageBusy) return
  const files = extractImageFiles(event)
  if (!files.length) return
  event.preventDefault()
  emit('addImageFiles', files)
}

function onEditBarDragEnter(event: DragEvent): void {
  if (props.saving || !hasDraggedFiles(event)) return
  event.preventDefault()
  editBarDragDepth += 1
  isEditBarDragOver.value = true
}

function onEditBarDragOver(event: DragEvent): void {
  if (props.saving || !hasDraggedFiles(event)) return
  event.preventDefault()
  if (event.dataTransfer) event.dataTransfer.dropEffect = isImageLimitReached.value ? 'none' : 'copy'
  isEditBarDragOver.value = true
}

function onEditBarDragLeave(event: DragEvent): void {
  if (!hasDraggedFiles(event)) return
  const current = event.currentTarget as HTMLElement | null
  const related = event.relatedTarget as Node | null
  if (!related || (current && !current.contains(related))) {
    editBarDragDepth = 0
    isEditBarDragOver.value = false
    return
  }
  editBarDragDepth = Math.max(0, editBarDragDepth - 1)
  if (editBarDragDepth === 0) isEditBarDragOver.value = false
}

function onEditBarDrop(event: DragEvent): void {
  editBarDragDepth = 0
  isEditBarDragOver.value = false
  if (props.saving || !hasDraggedFiles(event)) return
  event.preventDefault()
  if (isImageLimitReached.value) return
  cancelEditBarDropClaim?.()
  cancelEditBarDropClaim = claimDomFileDrop(event, (payload) => {
    cancelEditBarDropClaim = null
    if (payload.paths.length > 0) {
      emit('addImagePaths', payload.paths)
      return
    }
    const imageFiles = payload.files.filter((file) => file.type.startsWith('image/') || /\.(?:jpe?g|png|webp)$/i.test(file.name))
    if (imageFiles.length > 0) emit('addImageFiles', imageFiles)
  })
}

function syncEditBarDrop(enabled: boolean): void {
  if (enabled && !disposeEditBarDrop) {
    disposeEditBarDrop = retainWailsFileDrop()
  } else if (!enabled && disposeEditBarDrop) {
    cancelEditBarDropClaim?.()
    cancelEditBarDropClaim = null
    disposeEditBarDrop()
    disposeEditBarDrop = null
    editBarDragDepth = 0
    isEditBarDragOver.value = false
  }
}

watch(
  [() => props.mode === 'edit', active],
  ([isEdit, isActive]) => {
    syncEditBarDrop(isEdit && isActive)
  },
  {immediate: true},
)

watch(
  [() => props.mode, () => props.replyTo?.id],
  ([next]) => {
    if (!next || next === 'edit') return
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
  syncEditBarDrop(false)
})

function onEditBarKeydown(event: KeyboardEvent): void {
  if ((event.ctrlKey || event.metaKey) && event.key === 'Enter') {
    event.preventDefault()
    handleSubmit()
  }
}

function onEditBarEscape(): void {
  if (document.querySelector('.community-lightbox-overlay')) return
  const openEmoji = document.querySelector('.forum-emoji-popover')
  if (openEmoji) {
    const trigger = document.querySelector<HTMLButtonElement>('.emoji-trigger-btn.is-active')
    if (trigger) {
      trigger.click()
      return
    }
  }
  handleEscape()
}

function focusEditor(): void {
  editorRef.value?.focus('end')
}

defineExpose({
  focusEditor,
})
</script>

<template>
  <!-- ~ 卡片底部融合互动与论坛风格紧凑评论底栏 -->
  <!-- * 说明：常态单行呈现快捷留言入口、点赞与讨论数；展开态与论坛评论框像素级一致，所见即所得渲染表情图与多图预览。 -->
  <!-- * 交互：点击输入条展开留言；左下角集中放置表情选择器与插图按钮，右下角呈现字数/取消/发送；Ctrl+Enter 发送，Esc 分层收起。 -->
  <!-- * 依赖：CommunityEmojiEditor、ForumEmojiPicker、StarDraftImages 与 useFeedbackEditor 状态。 -->
  <!-- * 边界：写入期间禁用重复提交与收起；edit 态正文由 star-detail 就地编辑，此处仅保留联动工具栏与提交区。 -->
  <div v-if="visible" class="star-composer" :class="{'is-expanded': Boolean(mode)}">
    <div v-if="showIdleBar" class="dock-idle">
      <button
        type="button"
        class="composer-trigger"
        :disabled="saving || busy"
        aria-label="写条简洁留言"
        @click="emit('openComment')"
      >
        <span class="trigger-placeholder">写条留言…</span>
      </button>

      <div class="dock-metrics" role="toolbar" aria-label="互动操作">
        <n-tooltip :delay="220" placement="top">
          <template #trigger>
            <button
              type="button"
              class="dock-icon-btn"
              :class="{'is-liked': liked}"
              :aria-label="liked ? '取消点赞，当前 ' + likeCount + ' 赞' : '点赞支持，当前 ' + likeCount + ' 赞'"
              :aria-pressed="liked"
              :disabled="writing || busy"
              @click="emit('like')"
            >
              <Heart
                :size="15"
                :stroke-width="1.9"
                :fill="liked ? 'currentColor' : 'none'"
                class="heart-icon"
                aria-hidden="true"
              />
              <span class="dock-num type-display">{{ likeCount }}</span>
            </button>
          </template>
          {{ liked ? '取消点赞' : '点赞支持' }}
        </n-tooltip>

        <n-tooltip :delay="220" placement="top">
          <template #trigger>
            <button
              type="button"
              class="dock-icon-btn"
              :aria-label="'共 ' + discussionCount + ' 条留言，点击写留言'"
              :disabled="writing || busy"
              @click="emit('openComment')"
            >
              <MessageCircle :size="15" :stroke-width="1.9" aria-hidden="true" />
              <span class="dock-num type-display">{{ discussionCount }}</span>
            </button>
          </template>
          写留言（共 {{ discussionCount }} 条）
        </n-tooltip>
      </div>
    </div>

    <!-- 写留言 / 回复 / 追评：复用统一论坛紧凑所见即所得表情编辑器 -->
    <div v-else-if="mode && mode !== 'edit' && currentMeta" class="composer-editor-stack">
      <CommunityEmojiEditor
        ref="editorRef"
        compact
        :model-value="body"
        :placeholder="currentMeta.placeholder"
        :disabled="saving"
        :min-height="mode === 'comment' ? 56 : 74"
        :max-height="188"
        :max-length="limit"
        :max-emojis="emojiLimit"
        allow-images
        :image-count="images.length"
        :max-images="imageLimit"
        :image-busy="imageBusy"
        :invalid="length > limit"
        :aria-label="currentMeta.label"
        emoji-placement="top-start"
        @update:model-value="emit('text', $event)"
        @submit="handleSubmit"
        @escape="handleEscape"
        @choose-images="emit('chooseImages')"
        @drop-image-paths="emit('addImagePaths', $event)"
        @drop-image-files="emit('addImageFiles', $event)"
        @paste-images="emit('addImageFiles', $event)"
      >
        <!-- 顶缘上下文条：仅在回复某人或追加追评时按需出现，常规写留言不额外占位 -->
        <template v-if="showEditorHeader" #header>
          <div
            v-if="mode === 'comment' && replyTo"
            class="composer-reply-banner"
            :class="{'is-unavailable': replyTo.unavailable}"
          >
            <AlertCircle v-if="replyTo.unavailable" :size="13" class="reply-banner-icon" aria-hidden="true" />
            <CornerDownRight v-else :size="13" class="reply-banner-icon" aria-hidden="true" />
            <span class="reply-banner-text">
              <template v-if="replyTo.unavailable">回复目标已不可见，请取消引用后继续留言</template>
              <template v-else>
                正在回复 <strong>@{{ replyTo.displayName || '玩家' }}</strong>：{{ replyBannerPreview }}
              </template>
            </span>
            <button
              type="button"
              class="reply-banner-clear"
              aria-label="取消回复引用"
              title="取消回复"
              :disabled="saving"
              @click="emit('clearReplyTo')"
            >
              <X :size="12" :stroke-width="2.1" aria-hidden="true" />
            </button>
          </div>

          <div v-else-if="mode === 'supplement'" class="composer-context-pill">
            <FilePlus2 :size="12.5" :stroke-width="1.9" aria-hidden="true" />
            <span>追加作者追评</span>
            <span class="context-pill-note">将展示在主帖下方</span>
          </div>
        </template>

        <!-- 待发多图缩略图条内嵌于编辑框下方 -->
        <template v-if="images.length > 0" #attachments>
          <StarDraftImages
            :images="images"
            :limit="imageLimit"
            :busy="imageBusy"
            :disabled="saving"
            compact
            @remove="emit('removeImage', $event)"
            @add="emit('chooseImages')"
          />
        </template>

        <template #tools-extra>
          <span class="composer-review-note">送审通过后可见</span>
        </template>

        <template #actions>
          <n-button quaternary size="small" :disabled="saving" @click="emit('close')">
            取消
          </n-button>
          <n-button
            type="primary"
            size="small"
            :loading="saving"
            :disabled="!canSubmit"
            @click="handleSubmit"
          >
            {{ currentMeta.submitLabel }}
          </n-button>
        </template>
      </CommunityEmojiEditor>

      <ModerationGuidanceCard
        v-if="moderationFeedback"
        :tone="moderationFeedback.errorCode === 'MODERATION_KEYWORD_BLOCKED' ? 'violation' : 'precheck'"
        :title="moderationFeedback.errorCode === 'MODERATION_KEYWORD_BLOCKED' ? '内容未通过词库校验' : '发布前自检未通过'"
        :reason="moderationFeedback.reason"
        :suggestions="moderationFeedback.suggestions"
        compact
        role="alert"
      />
      <p v-else-if="error" class="composer-error" role="alert">{{ error }}</p>
    </div>

    <!-- 编辑正文态底栏：与 star-detail 正文原位编辑器联动插入真实表情、管理图片并提交 -->
    <form
      v-else-if="mode === 'edit' && currentMeta"
      class="composer-edit-shell"
      :class="{
        'is-drop-active': isEditBarDragOver && !isImageLimitReached,
        'is-drop-limit': isEditBarDragOver && isImageLimitReached,
      }"
      aria-label="编辑正文操作栏"
      @submit.prevent="handleSubmit"
      @keydown.esc.stop.prevent="onEditBarEscape"
      @keydown="onEditBarKeydown"
      @dragenter="onEditBarDragEnter"
      @dragover="onEditBarDragOver"
      @dragleave="onEditBarDragLeave"
      @drop="onEditBarDrop"
      @paste="onEditBarPaste"
    >
      <div v-if="images.length > 0" class="edit-attachments-slot">
        <StarDraftImages
          :images="images"
          :limit="imageLimit"
          :busy="imageBusy"
          :disabled="saving"
          compact
          @remove="emit('removeImage', $event)"
          @add="emit('chooseImages')"
        />
      </div>

      <div class="edit-footer-row">
        <div class="compact-tools">
          <ForumEmojiPicker
            compact
            placement="top-start"
            :disabled="saving"
            :emoji-count="emojiCount"
            :max-emojis="emojiLimit"
            @select="emit('insertEmoji', $event)"
          />

          <button
            type="button"
            class="compact-tool-btn"
            :class="{'is-active': images.length > 0}"
            :disabled="!canChooseImages"
            :title="isImageLimitReached ? `已达图片上限 (${images.length}/${imageLimit})` : `插入、拖入或粘贴图片 (${images.length}/${imageLimit})`"
            :aria-label="`插入图片，当前 ${images.length} / ${imageLimit}`"
            @click="emit('chooseImages')"
          >
            <Loader2 v-if="imageBusy" :size="14" class="compact-tool-spin" aria-hidden="true" />
            <ImageIcon v-else :size="14" aria-hidden="true" />
            <span v-if="images.length > 0" class="compact-tool-count type-mono">{{ images.length }}/{{ imageLimit }}</span>
          </button>

          <span class="edit-mode-badge">
            <PencilLine :size="12" aria-hidden="true" />
            <span>正在编辑正文</span>
          </span>
        </div>

        <div class="footer-meta">
          <span
            v-if="emojiCount > 0"
            class="footer-emoji-count"
            :class="{'is-over': emojiCount > emojiLimit}"
          >
            表情 {{ emojiCount }}/{{ emojiLimit }}
          </span>
          <span
            id="star-composer-count"
            class="footer-char-count"
            :class="{'is-over': length > limit}"
          >
            {{ length }} / {{ limit }}
          </span>
        </div>

        <div class="footer-actions">
          <n-button
            v-if="canTransfer"
            size="small"
            secondary
            :disabled="saving"
            @click="emit('transfer')"
          >
            改作追评
          </n-button>
          <n-button quaternary size="small" :disabled="saving" @click="emit('close')">
            取消
          </n-button>
          <n-button
            type="primary"
            size="small"
            attr-type="submit"
            :loading="saving"
            :disabled="!canSubmit"
          >
            {{ currentMeta.submitLabel }}
          </n-button>
        </div>
      </div>

      <div v-if="moderationFeedback || liveEditPrecheck" class="edit-moderation-slot">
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
          v-else-if="liveEditPrecheck"
          tone="precheck"
          title="发布前自检"
          :suggestions="liveEditPrecheck.suggestions"
          compact
        />
      </div>
      <p v-else-if="error" class="composer-error is-inline" role="alert">{{ error }}</p>

      <div v-if="isEditBarDragOver" class="edit-drop-overlay" :class="{'is-limit': isImageLimitReached}" aria-hidden="true">
        <div class="edit-drop-pill">
          <AlertCircle v-if="isImageLimitReached" :size="14" :stroke-width="1.85" />
          <ImagePlus v-else :size="14" :stroke-width="1.85" />
          <span>{{ isImageLimitReached ? `图片已达上限（${images.length}/${imageLimit}）` : `松开插入图片 · 还可添加 ${remainingImages} 张` }}</span>
        </div>
      </div>
    </form>
  </div>
</template>

<style scoped lang="scss">
.star-composer {
  padding: 10px 16px 10px 20px;
  border-top: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-panel-elevated);

  &.is-expanded {
    padding: 10px 16px 12px;
    border-top-color: var(--ds-border-default);
    background: var(--ds-bg-panel);
  }
}

.dock-idle {
  display: flex;
  align-items: center;
  gap: 8px;
}

.composer-trigger {
  display: flex;
  align-items: center;
  flex: 1;
  min-width: 0;
  height: 32px;
  padding: 0 11px;
  border: 1px solid var(--ds-border-default);
  border-radius: 4px;
  background: var(--ds-bg-panel);
  color: var(--ds-text-muted);
  font: inherit;
  font-size: 12.5px;
  text-align: left;
  cursor: text;
  transition: border-color 150ms ease, color 150ms ease;

  &:hover:not(:disabled) {
    border-color: var(--ds-border-strong);
    color: var(--ds-text-secondary);
  }

  &:focus-visible {
    outline: 2px solid var(--ds-brand);
    outline-offset: 1px;
  }

  &:disabled {
    opacity: 0.5;
    cursor: not-allowed;
  }
}

.trigger-placeholder {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.dock-metrics {
  flex: none;
  display: inline-flex;
  align-items: center;
  gap: 2px;
}

@keyframes heart-pop {
  0% { transform: scale(1); }
  45% { transform: scale(1.24); }
  100% { transform: scale(1); }
}

.dock-icon-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 5px;
  height: 32px;
  padding: 0 9px;
  border: 1px solid transparent;
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-secondary);
  font: inherit;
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
    opacity: 0.42;
    cursor: not-allowed;
  }

  &.is-liked {
    background: var(--ds-error-bg);
    color: var(--ds-error);

    .heart-icon {
      animation: heart-pop 260ms cubic-bezier(0.22, 1, 0.36, 1);
    }

    &:hover:not(:disabled) {
      background: color-mix(in srgb, var(--ds-error) 18%, transparent);
      color: var(--ds-error);
    }
  }
}

.dock-num {
  font-size: 12px;
  font-weight: 600;
  line-height: 1;
}

// =============== 展开态评论编辑器容器与顶缘上下文条 ===============
.composer-editor-stack {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.composer-reply-banner {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 5px 8px;
  border: 1px solid color-mix(in srgb, var(--ds-brand) 26%, var(--ds-border-subtle));
  border-left: 2.5px solid var(--ds-brand);
  border-radius: 4px;
  background: color-mix(in srgb, var(--ds-brand) 7%, var(--ds-bg-panel));
  color: var(--ds-text-secondary);
  font-size: 11.5px;
  line-height: 1.4;

  &.is-unavailable {
    border-color: var(--ds-error-border);
    border-left-color: var(--ds-error);
    background: var(--ds-error-bg);
    color: var(--ds-error);
  }
}

:root:not([data-theme='dark']) .composer-reply-banner:not(.is-unavailable) {
  border-color: var(--ds-border-default);
  border-left-color: var(--ds-brand);
  background: var(--ds-bg-panel);
}

.reply-banner-icon {
  flex: none;
  color: var(--ds-brand);

  .is-unavailable & {
    color: var(--ds-error);
  }
}

.reply-banner-text {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;

  strong {
    color: var(--ds-text-primary);
    font-weight: 600;
  }
}

.reply-banner-clear {
  flex: none;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 20px;
  height: 20px;
  padding: 0;
  border: 0;
  border-radius: 3px;
  background: transparent;
  color: var(--ds-text-muted);
  cursor: pointer;
  transition: background-color 120ms ease, color 120ms ease;

  &:hover:not(:disabled) {
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }

  &:disabled {
    opacity: 0.4;
    cursor: not-allowed;
  }
}

.composer-context-pill {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 2px 7px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 4px;
  background: var(--ds-bg-panel);
  color: var(--ds-text-secondary);
  font-size: 11.5px;
  font-weight: 600;
  line-height: 1.4;
}

.context-pill-note {
  color: var(--ds-text-muted);
  font-weight: 400;
}

.composer-review-note {
  margin-left: 4px;
  color: var(--ds-text-muted);
  font-size: 11px;
  white-space: nowrap;
}

// =============== 编辑模式紧凑联动底栏（对齐论坛 .editor-footer.is-compact） ===============
.composer-edit-shell {
  position: relative;
  display: flex;
  flex-direction: column;
  border: 1px solid var(--ds-border-default);
  border-radius: 6px;
  background: var(--ds-bg-panel-elevated);
  overflow: hidden;
  transition: border-color 140ms ease, box-shadow 140ms ease;

  &.is-drop-active {
    border-color: var(--ds-brand);
    box-shadow: 0 0 0 2px color-mix(in srgb, var(--ds-brand) 16%, transparent);
  }

  &.is-drop-limit {
    border-color: var(--ds-warning-border);
    box-shadow: 0 0 0 2px color-mix(in srgb, var(--ds-warning) 14%, transparent);
  }
}

.edit-attachments-slot {
  padding: 8px 10px 4px;
  border-bottom: 1px solid var(--ds-border-subtle);
}

.edit-moderation-slot {
  padding: 0 10px 8px;
}

.edit-footer-row {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 6px 8px;
  font-size: 11.5px;
  color: var(--ds-text-muted);
}

.compact-tools {
  display: inline-flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 3px;
}

.compact-tool-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 3px;
  min-width: 26px;
  height: 26px;
  padding: 0 6px;
  border: none;
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-muted);
  font: inherit;
  font-size: 11px;
  cursor: pointer;
  transition: background-color 120ms ease, color 120ms ease, transform 140ms ease-out;

  &:hover:not(:disabled) {
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }

  &:active:not(:disabled) {
    transform: scale(0.96);
  }

  &.is-active {
    background: var(--ds-active-bg);
    color: var(--ds-brand);
    font-weight: 600;
  }

  &:disabled {
    opacity: 0.35;
    cursor: not-allowed;
  }
}

.compact-tool-count {
  font-size: 10.5px;
  font-variant-numeric: tabular-nums;
}

.compact-tool-spin {
  animation: composer-spin 800ms linear infinite;
}

@keyframes composer-spin {
  to {
    transform: rotate(360deg);
  }
}

.edit-mode-badge {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  margin-left: 4px;
  color: var(--ds-text-secondary);
  font-size: 11.5px;
  font-weight: 500;
}

.footer-meta {
  display: inline-flex;
  align-items: center;
  gap: 10px;
  margin-left: auto;
  font-variant-numeric: tabular-nums;
}

.footer-emoji-count,
.footer-char-count {
  white-space: nowrap;
  font-family: var(--ds-font-mono);

  &.is-over {
    color: var(--ds-error);
    font-weight: 600;
  }
}

.footer-emoji-count {
  color: var(--ds-text-secondary);
}

.footer-char-count {
  color: var(--ds-text-muted);
}

.footer-actions {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  flex-wrap: wrap;
  gap: 6px;
}

.composer-error {
  margin: 0;
  color: var(--ds-error);
  font-size: 12px;
  line-height: 1.45;
  overflow-wrap: anywhere;

  &.is-inline {
    padding: 0 10px 8px;
  }
}

.edit-drop-overlay {
  position: absolute;
  inset: 3px;
  z-index: 6;
  display: flex;
  align-items: center;
  justify-content: center;
  border-radius: 4px;
  border: 1.5px dashed var(--ds-brand);
  background: color-mix(in srgb, var(--ds-bg-panel-elevated) 92%, transparent);
  backdrop-filter: blur(2px);
  pointer-events: none;

  &.is-limit {
    border-color: var(--ds-warning-border);
  }
}

.edit-drop-pill {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 5px 10px;
  border-radius: 4px;
  border: 1px solid var(--ds-border-default);
  background: var(--ds-bg-panel);
  color: var(--ds-text-primary);
  font-size: 12px;
  font-weight: 600;

  .is-limit & {
    border-color: var(--ds-warning-border);
    color: var(--ds-warning);
  }
}

@media (prefers-reduced-motion: reduce) {
  .dock-icon-btn.is-liked .heart-icon,
  .compact-tool-spin {
    animation: none;
  }
}
</style>

<script setup lang="ts">
import {AlertCircle, CornerDownRight, MessageSquare, Reply} from '@lucide/vue'
import {computed, nextTick, ref, watch} from 'vue'

import appIconUrl from '../../assets/images/appicon.png'
import {verifiedAccountSession} from '../../services/system/account'
import {
  feedbackImageUrl,
  feedbackPreview,
  formatFeedbackTime,
  reviewLabels,
  type Entry,
  type EntryKind,
  type ImageAttachment,
  type StarDetail,
} from '../../types/feedback'
import type {ForumEmojiItem} from '../../utils/forum/forum-emojis'
import CommunityEmojiEditor from '../common/community-emoji-editor.vue'
import CommunityEmojiText from '../common/community-emoji-text.vue'
import CommunityImageGallery, {type CommunityGalleryImage} from '../common/community-image-gallery.vue'
import ModerationGuidanceCard from '../common/moderation-guidance-card.vue'
import StarAvatar from './star-avatar.vue'

const props = withDefaults(defineProps<{
  detail: StarDetail
  busy: boolean
  highlighted: string
  /** 作者可编辑正文：开启后双击正文进入就地编辑。 */
  editable?: boolean
  editing?: boolean
  editBody?: string
  editInvalid?: boolean
  editDisabled?: boolean
  editLimit?: number
  editEmojiLimit?: number
  editImageCount?: number
  editImageLimit?: number
  /** 允许在预览/测试环境中覆盖远端附件图片地址映射 */
  imageUrlResolver?: (image: ImageAttachment) => string
}>(), {
  editable: false,
  editing: false,
  editBody: '',
  editInvalid: false,
  editDisabled: false,
  editLimit: 1000,
  editEmojiLimit: 16,
  editImageCount: 0,
  editImageLimit: 4,
  imageUrlResolver: undefined,
})

const emit = defineEmits<{
  page: [value: number]
  edit: []
  text: [value: string]
  submit: []
  cancelEdit: []
  reply: [entry: Entry]
  locateEntry: [entryId: string]
  addImagePaths: [paths: string[]]
  addImageFiles: [files: File[]]
}>()

// =============== 正文所见即所得就地编辑 ===============
// 说明：作者双击正文或点击顶栏「编辑」按钮即在原位切换为 CommunityEmojiEditor（bare 态），
//       直接呈现真实表情图，并与卡片底栏表情选择器、插图管理及提交条实时联动。
// 交互：Ctrl/Cmd + Enter 提交，Escape 优先收起表情浮层再收起编辑（不关闭整张卡片）。
// 边界：只在 editable/editing 时响应；双击时阻止浏览器选中单词，避免进入编辑前闪一下选区。
const editEditorRef = ref<InstanceType<typeof CommunityEmojiEditor>>()

function onBodyMouseDown(event: MouseEvent): void {
  if (props.editable && event.detail > 1) event.preventDefault()
}

function focusEdit(position: 'start' | 'end' | boolean = 'end'): void {
  editEditorRef.value?.focus(position)
}

function insertEditEmoji(emoji: ForumEmojiItem | string): boolean {
  return editEditorRef.value?.insertEmoji(emoji) ?? false
}

watch(() => props.editing, async (on) => {
  if (!on) return
  await nextTick()
  editEditorRef.value?.focus('end')
})

// =============== 讨论分组、附件解析与审核说明守卫 ===============
// 说明：官方回应顶部高亮、追评紧跟主帖、玩家留言严格按服务端正序渲染；审核原因仅在 rejected 时展示，官方回应永不展示。
const allReplies = computed(() => props.detail.replies.list ?? [])
function groupedReplies(kind: EntryKind, pinned: Entry[] | null | undefined): Entry[] {
  const group = new Map((pinned ?? []).map((entry) => [entry.id, entry]))
  for (const entry of allReplies.value) if (entry.kind === kind) group.set(entry.id, entry)
  return [...group.values()]
}

const official = computed(() => groupedReplies('official', props.detail.officialReplies))
const supplements = computed(() => groupedReplies('supplement', props.detail.supplements))
const comments = computed(() => groupedReplies('comment', []))
const lastPage = computed(() => Math.max(1, Math.ceil((props.detail.replies.total || 0) / Math.max(1, props.detail.replies.pageSize || 1))))
const starPublic = computed(() => !props.detail.withdrawn && props.detail.original.reviewState === 'approved')

function canReplyTo(entry: Entry): boolean {
  return starPublic.value && entry.kind !== 'star' && entry.reviewState === 'approved'
}

// 严格隔离审核退回原因：仅非官方条目且 reviewState === 'rejected' 且原因非空时展示。
function rejectedReason(entry: Entry, fallbackReason?: string): string {
  if (entry.kind === 'official' || entry.reviewState !== 'rejected') return ''
  return (entry.reviewReason || fallbackReason || '').trim()
}

const mainRejectedReason = computed(() => rejectedReason(props.detail.original, props.detail.reviewReason))
const mainRejectedFeedback = computed(() => {
  if (props.detail.original.reviewState !== 'rejected') return null
  const reason = mainRejectedReason.value
  const suggestions = props.detail.original.suggestions ?? []
  const issueTags = props.detail.original.issueTags ?? []
  const rejectKind = props.detail.original.rejectKind
  if (!reason && !suggestions.length && !issueTags.length) return null
  return {reason, suggestions, issueTags, isQuality: rejectKind === 'quality'}
})

function isAnonymousEntry(entry: Entry): boolean {
  if (entry.avatar?.trim() || entry.headerImg?.trim()) return false
  const trimmed = entry.displayName?.trim() ?? ''
  return !trimmed || trimmed === '匿名' || trimmed === '匿名玩家' || trimmed === '楼主'
}

function toGalleryImages(list?: ImageAttachment[] | null): CommunityGalleryImage[] {
  if (!list?.length) return []
  const generation = verifiedAccountSession.value?.generation ?? ''
  const result: CommunityGalleryImage[] = []
  for (const img of list) {
    const src = props.imageUrlResolver
      ? props.imageUrlResolver(img)
      : feedbackImageUrl(img.id, generation)
    if (!src) continue
    result.push({
      id: img.id,
      src,
      width: img.width,
      height: img.height,
      size: img.size,
      contentType: img.contentType,
    })
  }
  return result
}

const mainImages = computed(() => toGalleryImages(props.detail.original.images))

function stateChipClass(state: Entry['reviewState']): string {
  if (state === 'rejected') return 'is-rejected'
  if (state === 'pending' || state === 'manual') return 'is-pending'
  return ''
}

function replyQuotePreview(preview?: string): string {
  return feedbackPreview(preview || '', 120) || '[图片]'
}

function onLocateReplyTarget(targetId: string): void {
  if (!targetId) return
  emit('locateEntry', targetId)
}

defineExpose({
  focusEdit,
  insertEditEmoji,
})
</script>

<template>
  <!-- ~ 反馈正文与作者追评 -->
  <!-- * 说明：展示主帖安全表情文本与多图网格，支持双击或顶栏按钮进入所见即所得就地编辑；追评紧随主帖呈现并支持附图与回复。 -->
  <!-- * 交互：点击图片打开通用多图灯箱；引用条点击交由父级触发 highlight 平滑定位，不在此重复滚动。 -->
  <!-- * 依赖：StarDetail 正文、追评、官方回应、正序分页留言与 CommunityEmojiEditor / CommunityEmojiText / CommunityImageGallery。 -->
  <!-- * 边界：仅 reviewState === 'rejected' 且 reviewReason 非空时展示红色审核退回原因；官方回应永不展示审核说明。 -->
  <article
    class="feedback-post"
    :id="'feedback-entry-' + detail.original.id"
    :class="{'entry-highlight': highlighted === detail.original.id}"
  >
    <CommunityEmojiEditor
      v-if="editing"
      ref="editEditorRef"
      bare
      :compact="false"
      :model-value="editBody"
      :disabled="editDisabled"
      :min-height="96"
      :max-height="260"
      :max-length="editLimit"
      :max-emojis="editEmojiLimit"
      allow-images
      :image-count="editImageCount"
      :max-images="editImageLimit"
      :invalid="editInvalid"
      aria-label="编辑反馈正文"
      placeholder="修改反馈正文…（支持表情、拖入或粘贴图片，Ctrl+Enter 提交，Esc 收起）"
      @update:model-value="emit('text', $event)"
      @submit="emit('submit')"
      @escape="emit('cancelEdit')"
      @drop-image-paths="emit('addImagePaths', $event)"
      @drop-image-files="emit('addImageFiles', $event)"
      @paste-images="emit('addImageFiles', $event)"
    />

    <template v-else>
      <div
        class="post-body"
        :class="{'is-editable': editable}"
        :tabindex="editable ? 0 : undefined"
        :title="editable ? '双击编辑正文' : undefined"
        :aria-keyshortcuts="editable ? 'Enter' : undefined"
        @mousedown="onBodyMouseDown"
        @dblclick="editable && emit('edit')"
        @keydown.enter.self.prevent="editable && emit('edit')"
      >
        <CommunityEmojiText :text="detail.original.body" />
      </div>
      <CommunityImageGallery v-if="mainImages.length" :images="mainImages" />
    </template>

    <ModerationGuidanceCard
      v-if="mainRejectedFeedback"
      class="entry-guidance"
      :tone="mainRejectedFeedback.isQuality ? 'revision' : 'violation'"
      :title="mainRejectedFeedback.isQuality ? '需要补充完善' : '审核未通过'"
      :reason="mainRejectedFeedback.reason"
      :suggestions="mainRejectedFeedback.suggestions"
      :issue-tags="mainRejectedFeedback.issueTags"
      compact
      role="status"
    />

    <!-- ~ 楼主追评流 -->
    <div v-if="supplements.length" class="supplement-list" aria-label="作者追评">
      <article
        v-for="entry of supplements"
        :key="entry.id"
        :id="'feedback-entry-' + entry.id"
        class="supplement-item"
        :class="{'entry-highlight': highlighted === entry.id}"
      >
        <div class="supplement-meta">
          <div class="supplement-who">
            <span class="entry-mini-avatar" aria-hidden="true">
              <StarAvatar
                :identity="entry.id"
                :anonymous="isAnonymousEntry(entry)"
                :source="entry.avatar || entry.headerImg || ''"
              />
            </span>
            <strong class="supplement-author">{{ entry.displayName || '楼主' }}</strong>
            <span v-if="entry.isAuthor !== false" class="author-badge">楼主</span>
            <span class="supplement-tag">追评</span>
            <span v-if="entry.reviewState !== 'approved'" class="state-chip" :class="stateChipClass(entry.reviewState)">
              {{ reviewLabels[entry.reviewState] }}
            </span>
          </div>
          <span class="meta-time">{{ formatFeedbackTime(entry.createdAt) }}</span>
        </div>

        <div v-if="entry.body.trim()" class="supplement-body">
          <CommunityEmojiText :text="entry.body" />
        </div>
        <CommunityImageGallery v-if="entry.images?.length" :images="toGalleryImages(entry.images)" compact />

        <div v-if="rejectedReason(entry)" class="entry-reason" role="status">
          <AlertCircle :size="13" class="entry-reason-icon" aria-hidden="true" />
          <span><strong>审核未通过 · </strong>{{ rejectedReason(entry) }}</span>
        </div>

        <div v-if="canReplyTo(entry)" class="entry-foot">
          <button type="button" class="entry-reply-btn" @click="emit('reply', entry)">
            <Reply :size="12" :stroke-width="2" aria-hidden="true" />
            <span>回复</span>
          </button>
        </div>
      </article>
    </div>
  </article>

  <!-- ~ 开发组官方回应（内嵌单层中性卡片，品牌图标 + 墨黑/深空官方铭牌，永不展示审核说明） -->
  <section v-if="official.length" class="official-section" aria-label="开发组回应">
    <article
      v-for="entry of official"
      :key="entry.id"
      :id="'feedback-entry-' + entry.id"
      class="official-item"
      :class="{'entry-highlight': highlighted === entry.id}"
    >
      <span class="official-avatar" aria-hidden="true">
        <StarAvatar
          v-if="entry.avatar?.trim() || entry.headerImg?.trim()"
          :identity="entry.id"
          :anonymous="false"
          :source="entry.avatar || entry.headerImg || ''"
        />
        <img
          v-else
          :src="appIconUrl"
          alt=""
          class="official-brand-mark"
          draggable="false"
        />
      </span>

      <div class="official-content">
        <div class="official-meta">
          <span class="official-who">
            <strong class="official-author">{{ entry.displayName || '开发组' }}</strong>
            <span class="official-badge">官方</span>
          </span>

          <div class="official-meta-right">
            <span class="meta-time">{{ formatFeedbackTime(entry.createdAt) }}</span>
            <button
              v-if="canReplyTo(entry)"
              type="button"
              class="official-reply-btn"
              @click="emit('reply', entry)"
            >
              <Reply :size="11.5" :stroke-width="2" aria-hidden="true" />
              <span>回复</span>
            </button>
          </div>
        </div>

        <!-- 官方回应轻引用条：指向被回复的追评或玩家留言，点击可滚动高亮当前页对应原条 -->
        <div v-if="entry.replyTo?.unavailable" class="reply-quote is-unavailable">
          <CornerDownRight :size="11.5" class="reply-quote-icon" aria-hidden="true" />
          <span>该内容已不可见</span>
        </div>
        <button
          v-else-if="entry.replyTo"
          type="button"
          class="reply-quote is-clickable"
          :title="`定位查看 @${entry.replyTo.displayName || '玩家'} 的原条`"
          @click="onLocateReplyTarget(entry.replyTo.id)"
        >
          <CornerDownRight :size="11.5" class="reply-quote-icon" aria-hidden="true" />
          <span class="reply-quote-author">回复 @{{ entry.replyTo.displayName || '玩家' }}：</span>
          <span class="reply-quote-preview">{{ replyQuotePreview(entry.replyTo.preview) }}</span>
        </button>

        <div v-if="entry.body.trim()" class="official-body">
          <CommunityEmojiText :text="entry.body" />
        </div>
        <CommunityImageGallery v-if="entry.images?.length" :images="toGalleryImages(entry.images)" compact />
      </div>
    </article>
  </section>

  <!-- ~ 正序玩家留言讨论区 -->
  <!-- * 说明：严格按服务端 c.id ASC 正序展示；每条支持轻引用条、表情文本、多图网格与快捷回复按钮。 -->
  <section v-if="comments.length" class="comment-section" aria-label="玩家留言">
    <div class="comment-section-head">
      <span class="comment-section-title">
        <MessageSquare :size="12.5" :stroke-width="1.9" aria-hidden="true" />
        <span>玩家留言</span>
      </span>
      <span class="comment-section-count type-display">{{ detail.replies.total }}</span>
    </div>

    <ul class="comment-list">
      <li
        v-for="entry of comments"
        :key="entry.id"
        :id="'feedback-entry-' + entry.id"
        class="comment-item"
        :class="{'entry-highlight': highlighted === entry.id}"
      >
        <span class="comment-avatar" aria-hidden="true">
          <StarAvatar
            :identity="entry.id"
            :anonymous="isAnonymousEntry(entry)"
            :source="entry.avatar || entry.headerImg || ''"
          />
        </span>

        <div class="comment-content">
          <div class="comment-meta">
            <span class="comment-author-wrap">
              <strong class="comment-author">{{ entry.displayName || '匿名玩家' }}</strong>
              <span v-if="entry.isAuthor && entry.kind !== 'official'" class="author-badge">楼主</span>
              <span v-if="entry.reviewState !== 'approved'" class="state-chip" :class="stateChipClass(entry.reviewState)">
                {{ reviewLabels[entry.reviewState] }}
              </span>
            </span>
            <span class="meta-time">{{ formatFeedbackTime(entry.createdAt) }}</span>
          </div>

          <!-- 轻引用条：不可见时柔和提示，可用时点击高亮并平滑滚动到当前页原条 -->
          <div v-if="entry.replyTo?.unavailable" class="reply-quote is-unavailable">
            <CornerDownRight :size="11.5" class="reply-quote-icon" aria-hidden="true" />
            <span>该内容已不可见</span>
          </div>
          <button
            v-else-if="entry.replyTo"
            type="button"
            class="reply-quote is-clickable"
            :title="`定位查看 @${entry.replyTo.displayName || '玩家'} 的原条`"
            @click="onLocateReplyTarget(entry.replyTo.id)"
          >
            <CornerDownRight :size="11.5" class="reply-quote-icon" aria-hidden="true" />
            <span class="reply-quote-author">回复 @{{ entry.replyTo.displayName || '玩家' }}：</span>
            <span class="reply-quote-preview">{{ replyQuotePreview(entry.replyTo.preview) }}</span>
          </button>

          <div v-if="entry.body.trim()" class="comment-body">
            <CommunityEmojiText :text="entry.body" />
          </div>
          <CommunityImageGallery v-if="entry.images?.length" :images="toGalleryImages(entry.images)" compact />

          <div v-if="rejectedReason(entry)" class="entry-reason" role="status">
            <AlertCircle :size="13" class="entry-reason-icon" aria-hidden="true" />
            <span><strong>审核未通过 · </strong>{{ rejectedReason(entry) }}</span>
          </div>

          <div v-if="canReplyTo(entry)" class="entry-foot">
            <button type="button" class="entry-reply-btn" @click="emit('reply', entry)">
              <Reply :size="12" :stroke-width="2" aria-hidden="true" />
              <span>回复</span>
            </button>
          </div>
        </div>
      </li>
    </ul>

    <n-pagination
      v-if="lastPage > 1"
      size="small"
      class="comment-pages"
      :page="detail.replies.page"
      :page-count="lastPage"
      :page-slot="5"
      :disabled="busy"
      @update:page="emit('page', $event)"
    />
  </section>
</template>

<style scoped lang="scss">
// =============== 正文呈现 ===============
.feedback-post {
  padding: 0;
}

.post-body {
  margin: 0;
  color: var(--ds-text-primary);
  font-size: 14.5px;
  line-height: 1.76;
  overflow-wrap: anywhere;

  // 可编辑：悬停给一层极浅底色提示「这里能双击」，同时保留顶栏显式编辑按钮。
  &.is-editable {
    margin: -5px -8px;
    padding: 5px 8px;
    border-radius: 4px;
    cursor: text;
    transition: background-color 140ms ease;

    &:hover {
      background: var(--ds-hover-bg);
    }

    &:focus-visible {
      outline: 2px solid var(--ds-brand);
      outline-offset: 1px;
    }
  }
}

@media (prefers-reduced-motion: reduce) {
  .post-body.is-editable {
    transition: none;
  }
}

// =============== 审核未通过退回原因（仅 rejected 态展示） ===============
.entry-reason {
  display: flex;
  align-items: flex-start;
  gap: 6px;
  margin-top: 8px;
  padding: 6px 10px;
  border: 1px solid var(--ds-error-border);
  border-left: 2.5px solid var(--ds-error);
  border-radius: 4px;
  background: var(--ds-error-bg);
  color: var(--ds-error);
  font-size: 12px;
  line-height: 1.55;
  white-space: pre-wrap;
  overflow-wrap: anywhere;

  strong {
    font-weight: 600;
  }
}

.entry-reason-icon {
  flex: none;
  margin-top: 2px;
}

// =============== 楼主轻徽章与追评流 ===============
.author-badge {
  display: inline-flex;
  align-items: center;
  padding: 0 5px;
  border: 1px solid color-mix(in srgb, var(--ds-brand) 32%, transparent);
  border-radius: 3px;
  background: color-mix(in srgb, var(--ds-brand) 10%, transparent);
  color: var(--ds-brand);
  font-size: 10px;
  font-weight: 600;
  line-height: 1.5;
  white-space: nowrap;
}

:root:not([data-theme='dark']) .author-badge {
  border-color: var(--ds-border-default);
  background: var(--ds-active-bg);
  color: var(--ds-text-primary);
}

.supplement-list {
  display: flex;
  flex-direction: column;
  gap: 10px;
  margin-top: 14px;
}

.supplement-item {
  padding: 8px 10px 8px 12px;
  border-left: 2px solid var(--ds-border-strong);
  border-radius: 0 4px 4px 0;
  background: color-mix(in srgb, var(--ds-bg-panel-elevated) 62%, transparent);
  transition: background-color 220ms ease, border-color 220ms ease;
}

.supplement-meta {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 6px;
  margin-bottom: 5px;
  font-size: 11.5px;
}

.supplement-who {
  display: inline-flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
  min-width: 0;
}

.entry-mini-avatar {
  flex: none;
  width: 20px;
  height: 20px;
  overflow: hidden;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 50%;
  background: var(--ds-bg-panel-elevated);
}

.supplement-author {
  color: var(--ds-text-primary);
  font-size: 12px;
  font-weight: 600;
}

.supplement-tag {
  padding: 0 5px;
  border-radius: 3px;
  background: var(--ds-hover-bg);
  color: var(--ds-text-secondary);
  font-size: 10px;
  font-weight: 600;
  line-height: 1.5;
}

.supplement-body {
  margin: 0;
  color: var(--ds-text-primary);
  font-size: 13.5px;
  line-height: 1.66;
}

// =============== 开发组官方回应 ===============
// 说明：承接戴森球盒子「白昼石墨墨黑 / 深空炫蓝」设计语言，摒弃彩色警告框与左侧粗竖条，
//       以统一单层中性抬升容器 + 真实官方图标 + 全局官方头衔铭牌与留言流同轴对齐。
.official-section {
  margin-top: 16px;
  border: 1px solid var(--ds-border-default);
  border-radius: 6px;
  background: var(--ds-bg-panel-elevated);
  overflow: hidden;
}

:root[data-theme='dark'] .official-section {
  border-color: color-mix(in srgb, var(--ds-brand) 22%, var(--ds-border-default));
  background: color-mix(in srgb, var(--ds-brand) 4%, var(--ds-bg-panel-elevated));
}

.official-item {
  display: flex;
  align-items: flex-start;
  gap: 10px;
  padding: 12px 14px;
  transition: background-color 220ms ease, box-shadow 220ms ease;

  & + .official-item {
    border-top: 1px solid var(--ds-border-subtle);
  }
}

.official-avatar {
  flex: none;
  width: 26px;
  height: 26px;
  margin-top: 1px;
  overflow: hidden;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 6px;
  background: var(--ds-bg-panel);
}

.official-brand-mark {
  display: block;
  width: 100%;
  height: 100%;
  object-fit: cover;
}

.official-content {
  flex: 1;
  min-width: 0;
}

.official-meta {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 6px 10px;
  margin-bottom: 4px;
}

.official-who {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
}

.official-author {
  color: var(--ds-text-primary);
  font-size: 13px;
  font-weight: 600;
  line-height: 1.35;
}

.official-badge {
  display: inline-flex;
  align-items: center;
  padding: 0 5px;
  border: 1px solid var(--ds-title-official-border);
  border-radius: 3px;
  background: var(--ds-title-official-bg);
  color: var(--ds-title-official-text);
  font-size: 10px;
  font-weight: 600;
  line-height: 1.55;
  white-space: nowrap;
}

.official-meta-right {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  flex: none;
}

.official-reply-btn {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  height: 22px;
  padding: 0 6px;
  border: 1px solid transparent;
  border-radius: 3px;
  background: transparent;
  color: var(--ds-text-muted);
  font: inherit;
  font-size: 11px;
  font-weight: 500;
  line-height: 1;
  cursor: pointer;
  transition: background-color 130ms ease, color 130ms ease, border-color 130ms ease;

  &:hover {
    border-color: var(--ds-border-subtle);
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }

  &:focus-visible {
    outline: 1.5px solid var(--ds-brand);
    outline-offset: 1px;
  }
}

.official-body {
  margin: 0;
  color: var(--ds-text-primary);
  font-size: 13.5px;
  line-height: 1.68;
  overflow-wrap: anywhere;
}

// =============== 正序玩家留言讨论区 ===============
.comment-section {
  margin-top: 18px;
  padding-top: 12px;
  border-top: 1px solid var(--ds-border-subtle);
}

.comment-section-head {
  display: flex;
  align-items: center;
  gap: 6px;
  margin-bottom: 6px;
  color: var(--ds-text-muted);
  font-size: 11.5px;
  font-weight: 600;
}

.comment-section-title {
  display: inline-flex;
  align-items: center;
  gap: 5px;
}

.comment-section-count {
  padding: 0 5px;
  border-radius: 3px;
  background: var(--ds-hover-bg);
  color: var(--ds-text-secondary);
  font-size: 11px;
  font-weight: 600;
  line-height: 1.5;
}

.comment-list {
  list-style: none;
  margin: 0;
  padding: 0;
}

.comment-item {
  display: flex;
  align-items: flex-start;
  gap: 10px;
  padding: 10px 6px;
  border-radius: 4px;
  transition: background-color 220ms ease, border-color 220ms ease;

  & + .comment-item {
    border-top: 1px solid var(--ds-border-subtle);
    border-top-left-radius: 0;
    border-top-right-radius: 0;
  }
}

.comment-avatar {
  flex: none;
  width: 26px;
  height: 26px;
  margin-top: 1px;
  overflow: hidden;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 50%;
  background: var(--ds-bg-panel-elevated);
}

.comment-content {
  flex: 1;
  min-width: 0;
}

.comment-meta {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 8px;
  margin-bottom: 3px;
}

.comment-author-wrap {
  display: inline-flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
  min-width: 0;
}

.comment-author {
  color: var(--ds-text-primary);
  font-size: 12.5px;
  font-weight: 600;
}

.meta-time {
  flex: none;
  color: var(--ds-text-muted);
  font-size: 11px;
  font-variant-numeric: tabular-nums;
}

.state-chip {
  padding: 0 5px;
  border-radius: 3px;
  background: var(--ds-hover-bg);
  color: var(--ds-text-muted);
  font-size: 10px;
  font-weight: 600;
  line-height: 1.55;

  &.is-pending {
    background: var(--ds-warning-bg);
    color: var(--ds-warning);
  }

  &.is-rejected {
    background: var(--ds-error-bg);
    color: var(--ds-error);
  }
}

// =============== 回复轻引用条 ===============
.reply-quote {
  display: flex;
  align-items: center;
  gap: 4px;
  max-width: 100%;
  margin: 2px 0 5px;
  padding: 3px 8px;
  border: 0;
  border-left: 2px solid var(--ds-border-default);
  border-radius: 0 4px 4px 0;
  background: var(--ds-hover-bg);
  color: var(--ds-text-secondary);
  font: inherit;
  font-size: 11.5px;
  line-height: 1.45;
  text-align: left;

  &.is-clickable {
    cursor: pointer;
    transition: background-color 140ms ease, border-color 140ms ease, color 140ms ease;

    &:hover {
      border-left-color: var(--ds-brand);
      background: var(--ds-active-bg);
      color: var(--ds-text-primary);
    }

    &:focus-visible {
      outline: 1.5px solid var(--ds-brand);
      outline-offset: 1px;
    }
  }

  &.is-unavailable {
    color: var(--ds-text-muted);
    font-style: italic;
    opacity: 0.82;
  }
}

.reply-quote-icon {
  flex: none;
  color: var(--ds-text-muted);
}

.reply-quote-author {
  flex: none;
  color: var(--ds-text-primary);
  font-weight: 600;
}

.reply-quote-preview {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.comment-body {
  margin: 0;
  color: color-mix(in srgb, var(--ds-text-primary) 90%, transparent);
  font-size: 13px;
  line-height: 1.62;
}

// =============== 条目底部轻量回复按钮 ===============
.entry-foot {
  display: flex;
  justify-content: flex-end;
  margin-top: 5px;
}

.entry-reply-btn {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 22px;
  padding: 0 7px;
  border: 1px solid transparent;
  border-radius: 3px;
  background: transparent;
  color: var(--ds-text-muted);
  font: inherit;
  font-size: 11px;
  font-weight: 500;
  line-height: 1;
  cursor: pointer;
  transition: background-color 130ms ease, color 130ms ease, border-color 130ms ease;

  &:hover {
    border-color: var(--ds-border-subtle);
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }

  &:focus-visible {
    outline: 1.5px solid var(--ds-brand);
    outline-offset: 1px;
  }
}

// =============== 深链 / 引用定位高亮态 ===============
@keyframes entry-locate-pulse {
  0% {
    background: color-mix(in srgb, var(--ds-brand) 22%, transparent);
  }
  100% {
    background: color-mix(in srgb, var(--ds-brand) 8%, transparent);
  }
}

.entry-highlight {
  padding-left: 10px;
  border-left: 2.5px solid var(--ds-brand);
  border-radius: 0 4px 4px 0;
  background: color-mix(in srgb, var(--ds-brand) 8%, transparent);
  animation: entry-locate-pulse 1.2s ease-out;
}

:root:not([data-theme='dark']) .entry-highlight {
  border-left-color: var(--ds-warning);
  background: var(--ds-warning-bg);
  animation: none;
}

.official-item.entry-highlight {
  padding-left: 14px;
  border-left: 0;
  border-radius: 0;
  background: color-mix(in srgb, var(--ds-brand) 8%, transparent);
  box-shadow: inset 0 0 0 1px color-mix(in srgb, var(--ds-brand) 36%, transparent);
}

:root:not([data-theme='dark']) .official-item.entry-highlight {
  background: var(--ds-active-bg);
  box-shadow: inset 0 0 0 1px var(--ds-border-strong);
}

@media (prefers-reduced-motion: reduce) {
  .entry-highlight,
  .official-reply-btn {
    animation: none;
    transition: none;
  }
}

.comment-pages {
  justify-content: center;
  margin-top: 10px;
}
</style>

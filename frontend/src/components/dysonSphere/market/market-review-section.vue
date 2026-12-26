<script setup lang="ts">
import {AlertCircle, CornerDownRight, Edit3, EyeOff, Flag, Star, Trash2, X} from '@lucide/vue'
import {useMessage} from 'naive-ui'
import {computed, nextTick, ref, watch} from 'vue'
import {buildMarketMediaUrl, marketContentLimit, measureMarketText} from '../../../services/community/market'
import type {
  MarketLimits,
  MarketMediaDTO,
  MarketModerationReviewTarget,
  MarketReviewImageDraft,
  ResourceDetail,
  ResourceReviewDTO,
  ReviewSort,
} from '../../../types/market'
import CommunityEmojiEditor from '../../common/community-emoji-editor.vue'
import CommunityEmojiText from '../../common/community-emoji-text.vue'
import CommunityImageGallery, {type CommunityGalleryImage} from '../../common/community-image-gallery.vue'
import OrbitalLoader from '../../common/orbital-loader.vue'
import {
  authorDisplayName,
  formatMarketDate,
  handleMarketAvatarError,
  readImageFilesAsBase64,
  resolveMarketAvatar,
  REVIEW_SORT_OPTIONS,
  reviewStateInfo,
} from './market-helpers'

// =============== 极简评分摘要与高呼吸感评价流 ===============
// 说明：去除冗余的 5 档星级柱状分布图；顶部仅保留单行温润评分摘要（★ 4.6 · 15 条评价）与排序下拉，
//       下方顺承精炼的「我的评价」撰写/预览区，以及 22px 呼吸间距的纯净玩家评价流与作者官方回复。
// 交互：支持星级点选、社区表情、按市场限额配图与大图灯箱；回复与举报默认低干扰隐藏并在悬停显露；对外暴露 focusComposer 供吸底栏评论按钮直达。
// 边界：资源作者隐藏自评表单并提示可在下方回复；所有头像均接入 handleMarketAvatarError 兜底回退默认头像。

const props = withDefaults(defineProps<{
  readonly detail: ResourceDetail
  readonly reviews: readonly ResourceReviewDTO[]
  readonly reviewTotal: number
  readonly reviewPage: number
  readonly reviewPageSize: number
  readonly reviewSort: ReviewSort
  readonly reviewsLoading: boolean
  readonly myReview: ResourceReviewDTO | null
  readonly reviewImages?: readonly MarketReviewImageDraft[]
  readonly limits?: MarketLimits
  readonly loggedIn: boolean
  readonly canHideReview?: boolean
  readonly busyKeys?: ReadonlySet<string>
  readonly buildMediaUrl?: (mediaId: number) => string
}>(), {
  reviewsLoading: false,
  reviewImages: () => [],
  loggedIn: false,
  canHideReview: false,
})

const emit = defineEmits<{
  (event: 'update:reviewPage', page: number): void
  (event: 'update:reviewSort', sort: ReviewSort): void
  (event: 'select-review-images', source?: string[] | Array<{name: string; contentBase64: string}>): void
  (event: 'remove-review-image', index: number): void
  (event: 'reset-review-images'): void
  (event: 'submit-review', payload: {rating: number; body: string}): void
  (event: 'delete-review'): void
  (event: 'reply-review', payload: {reviewId: number; reply: string}): void
  (event: 'delete-reply', reviewId: number): void
  (event: 'report-review', review: ResourceReviewDTO): void
  (event: 'moderate-hide-review', payload: {review: ResourceReviewDTO; target: MarketModerationReviewTarget}): void
  (event: 'open-author', payload: {authorId: number; isSelf?: boolean}): void
}>()

const message = useMessage()
const composerHostRef = ref<HTMLElement | null>(null)

const STAR_LABELS = ['', '较差，存在明显问题', '偏弱，有待完善', '尚可，基本可用', '推荐，体验不错', '极佳，强烈推荐']
const MAX_REVIEW_LOGICAL = 1000
const MAX_REVIEW_RAW = 1500
const MAX_REPLY_LOGICAL = 500
const MAX_REPLY_RAW = 800

const maxReviewImages = computed(() => marketContentLimit(props.limits, 'maxReviewImages'))
const maxReviewEmojis = computed(() => marketContentLimit(props.limits, 'maxReviewEmojis'))
const maxReplyEmojis = computed(() => marketContentLimit(props.limits, 'maxReplyEmojis'))

const resolveMediaUrl = (mediaId: number): string => (
  props.buildMediaUrl ? props.buildMediaUrl(mediaId) : buildMarketMediaUrl(mediaId)
)

function mapGalleryImages(images?: readonly MarketMediaDTO[]): CommunityGalleryImage[] {
  if (!images?.length) return []
  return images.map((img) => ({
    id: String(img.id),
    src: resolveMediaUrl(img.id),
    alt: img.name || `评价图片 #${img.id}`,
    size: img.byteSize,
    contentType: img.contentType,
  }))
}

function draftImageSrc(img: MarketReviewImageDraft): string {
  return img.kind === 'local' ? img.previewUrl : resolveMediaUrl(img.mediaId)
}

const avgDisplay = computed(() =>
  props.detail.ratingCount > 0 ? props.detail.ratingAvg.toFixed(1) : '',
)

const totalDisplayCount = computed(() => Math.max(props.detail.ratingCount || 0, props.reviewTotal || 0))

const editingMyReview = ref(false)
const draftRating = ref(5)
const hoverRating = ref(0)
const draftBody = ref('')

const reviewSubmitting = computed(() => props.busyKeys?.has('review') ?? false)
const reviewImageBusy = computed(() => props.busyKeys?.has('reviewImages') ?? false)
const myReviewState = computed(() => reviewStateInfo(props.myReview?.state))

const reviewMetrics = computed(() => measureMarketText(draftBody.value))
const isReviewInvalid = computed(() => (
  reviewMetrics.value.logicalLength > MAX_REVIEW_LOGICAL
  || reviewMetrics.value.rawLength > MAX_REVIEW_RAW
  || reviewMetrics.value.emojiCount > maxReviewEmojis.value
))

watch(
  () => [props.detail.id, props.myReview?.id, props.myReview?.rating, props.myReview?.body] as const,
  ([, id, rating, body]) => {
    if (id && props.myReview) {
      draftRating.value = rating || 5
      draftBody.value = body || ''
      editingMyReview.value = false
    } else {
      draftRating.value = 5
      draftBody.value = ''
      editingMyReview.value = true
    }
  },
  {immediate: true},
)

const activeStarValue = computed(() => hoverRating.value || draftRating.value)
const activeStarLabel = computed(() => STAR_LABELS[activeStarValue.value] || '')

function beginEditMyReview(): void {
  if (!props.myReview) return
  draftRating.value = props.myReview.rating || 5
  draftBody.value = props.myReview.body || ''
  emit('reset-review-images')
  editingMyReview.value = true
}

function cancelEditMyReview(): void {
  if (props.myReview) {
    draftRating.value = props.myReview.rating || 5
    draftBody.value = props.myReview.body || ''
    emit('reset-review-images')
    editingMyReview.value = false
  }
}

async function handleReviewImageFiles(files: File[]): Promise<void> {
  if (!files.length) return
  const encoded = await readImageFilesAsBase64(files)
  if (encoded.length) {
    emit('select-review-images', encoded)
  }
}

function submitMyReview(): void {
  if (reviewSubmitting.value) return
  const text = draftBody.value.trim()
  if (!text) return
  if (reviewMetrics.value.logicalLength > MAX_REVIEW_LOGICAL || reviewMetrics.value.rawLength > MAX_REVIEW_RAW) {
    message.warning(`评价正文不能超过 ${MAX_REVIEW_LOGICAL} 字`)
    return
  }
  if (reviewMetrics.value.emojiCount > maxReviewEmojis.value) {
    message.warning(`评价最多使用 ${maxReviewEmojis.value} 个表情`)
    return
  }
  emit('submit-review', {rating: draftRating.value, body: text})
}

const replyingReviewId = ref(0)
const replyDraft = ref('')
const replyMetrics = computed(() => measureMarketText(replyDraft.value))
const isReplyInvalid = computed(() => (
  replyMetrics.value.logicalLength > MAX_REPLY_LOGICAL
  || replyMetrics.value.rawLength > MAX_REPLY_RAW
  || replyMetrics.value.emojiCount > maxReplyEmojis.value
))

function openReplyEditor(review: ResourceReviewDTO): void {
  replyingReviewId.value = review.id
  replyDraft.value = review.authorReply || ''
}

function closeReplyEditor(): void {
  replyingReviewId.value = 0
  replyDraft.value = ''
}

function submitAuthorReply(reviewId: number): void {
  const text = replyDraft.value.trim()
  if (!text || props.busyKeys?.has(`reply:${reviewId}`)) return
  if (replyMetrics.value.logicalLength > MAX_REPLY_LOGICAL || replyMetrics.value.rawLength > MAX_REPLY_RAW) {
    message.warning(`作者回复不能超过 ${MAX_REPLY_LOGICAL} 字`)
    return
  }
  if (replyMetrics.value.emojiCount > maxReplyEmojis.value) {
    message.warning(`作者回复最多使用 ${maxReplyEmojis.value} 个表情`)
    return
  }
  emit('reply-review', {reviewId, reply: text})
  replyingReviewId.value = 0
}

function focusComposer(): void {
  if (!props.detail.isOwner && props.myReview && !editingMyReview.value) {
    beginEditMyReview()
  }
  void nextTick(() => {
    const host = composerHostRef.value
    if (!host) return
    host.scrollIntoView({behavior: 'smooth', block: 'nearest'})
    const input = host.querySelector<HTMLElement>('[contenteditable="true"], textarea')
    input?.focus({preventScroll: true})
  })
}

const sortOptions = REVIEW_SORT_OPTIONS.map((item) => ({label: item.label, value: item.value}))

defineExpose({
  focusComposer,
})
</script>

<template>
  <!-- ~ 极简评分摘要与高呼吸感评价流 -->
  <!-- * 说明：去除 5 档星级柱状分布图；顶部为单行评分摘要 + 排序下拉，顺承我的评价与 22px 呼吸间距评价流 -->
  <!-- * 交互：支持星级点选、表情、按市场限额配图与灯箱；回复与举报默认低干扰隐藏并在悬停显现 -->
  <!-- * 依赖：复用 CommunityEmojiEditor、CommunityEmojiText 与 CommunityImageGallery -->
  <!-- * 边界：全部头像统一使用 resolveMarketAvatar 与 handleMarketAvatarError 防止裂图 -->
  <section class="review-section" aria-label="玩家评价">
    <!-- 单行头部：温润单行评分摘要 + 排序下拉 -->
    <div class="review-header-bar">
      <div class="review-summary-inline">
        <template v-if="avgDisplay">
          <Star :size="14" :stroke-width="1.9" fill="currentColor" class="review-summary-star" aria-hidden="true" />
          <strong class="review-summary-score type-display">{{ avgDisplay }}</strong>
          <span class="review-summary-sep" aria-hidden="true">·</span>
          <span class="review-summary-count">{{ totalDisplayCount }} 条评价</span>
        </template>
        <span v-else class="review-summary-count">暂无评分</span>
      </div>

      <n-select
        size="tiny"
        class="review-sort-select"
        :value="reviewSort"
        :options="sortOptions"
        :consistent-menu-width="false"
        aria-label="评价排序"
        @update:value="emit('update:reviewSort', $event as ReviewSort)"
      />
    </div>

    <!-- 我的评价 / 撰写区 -->
    <div ref="composerHostRef" class="review-composer-host">
      <div v-if="detail.isOwner" class="owner-calm-note" role="status">
        <AlertCircle :size="13.5" :stroke-width="1.85" aria-hidden="true" />
        <span>你是该资源的作者，无法自评；可在下方评价流中直接回复玩家反馈。</span>
      </div>

      <div v-else class="my-review-area">
        <div class="my-review-area__head">
          <span class="my-review-area__label">{{ myReview ? '我的评价' : '发表评价' }}</span>
          <span
            v-if="myReview && myReviewState"
            class="review-state-tag"
            :class="`is-${myReviewState.tone}`"
            :title="myReviewState.hint"
          >
            {{ myReviewState.label }}
          </span>
          <span v-else-if="!loggedIn" class="my-review-area__guest">提交时将自动引导登录</span>

          <div v-if="myReview && !editingMyReview" class="my-review-area__tools">
            <button type="button" class="quiet-action-btn" :disabled="reviewSubmitting" @click="beginEditMyReview">
              <Edit3 :size="12" />
              <span>修改</span>
            </button>
            <n-popconfirm
              positive-text="确认撤回"
              negative-text="取消"
              @positive-click="emit('delete-review')"
            >
              <template #trigger>
                <button type="button" class="quiet-action-btn is-danger" :disabled="reviewSubmitting">
                  <Trash2 :size="12" />
                  <span>撤回</span>
                </button>
              </template>
              确认撤回你对该资源的评分与评价？
            </n-popconfirm>
          </div>
        </div>

        <div
          v-if="myReview && myReview.state && myReview.state !== 'visible'"
          class="review-mod-notice"
          :class="`is-${myReviewState?.tone || 'info'}`"
          role="status"
        >
          <span>{{ myReviewState?.hint }}</span>
          <p v-if="myReview.reviewReason" class="review-mod-notice__reason">
            审核说明：{{ myReview.reviewReason }}
          </p>
        </div>

        <!-- 我的评价展示态 -->
        <div v-if="myReview && !editingMyReview" class="my-review-preview">
          <div class="my-review-preview__meta">
            <div class="rating-stars-static">
              <Star
                v-for="idx in 5"
                :key="idx"
                :size="12.5"
                :stroke-width="1.8"
                class="rating-star-icon"
                :class="{'is-filled': idx <= myReview.rating}"
                :fill="idx <= myReview.rating ? 'currentColor' : 'none'"
              />
            </div>
            <time class="review-date type-mono">{{ formatMarketDate(myReview.updatedAt || myReview.createdAt) }}</time>
          </div>
          <div class="my-review-preview__body">
            <CommunityEmojiText :text="myReview.body" />
          </div>
          <CommunityImageGallery
            v-if="myReview.images?.length"
            :images="mapGalleryImages(myReview.images)"
            compact
          />
        </div>

        <!-- 我的评价编辑态 -->
        <div v-else class="my-review-form">
          <div class="star-picker-row">
            <div class="star-picker" role="radiogroup" aria-label="选择星级评分" @mouseleave="hoverRating = 0">
              <button
                v-for="star in 5"
                :key="star"
                type="button"
                role="radio"
                class="star-picker__btn"
                :class="{'is-active': star <= activeStarValue}"
                :aria-checked="draftRating === star"
                :aria-label="`${star} 星`"
                @mouseenter="hoverRating = star"
                @click="draftRating = star"
              >
                <Star
                  :size="16"
                  :stroke-width="1.85"
                  :fill="star <= activeStarValue ? 'currentColor' : 'none'"
                />
              </button>
            </div>
            <span class="star-picker__label">{{ activeStarLabel }}</span>
          </div>

          <CommunityEmojiEditor
            v-model="draftBody"
            :compact="true"
            :allow-images="true"
            :image-count="reviewImages.length"
            :max-images="maxReviewImages"
            :image-busy="reviewImageBusy"
            :disabled="reviewSubmitting"
            :min-height="64"
            :max-height="172"
            :max-length="MAX_REVIEW_RAW"
            :max-emojis="maxReviewEmojis"
            :invalid="isReviewInvalid"
            placeholder="分享实机体验、适用版本或附带截图，支持表情、拖入或粘贴图片…"
            aria-label="撰写资源评价"
            emoji-placement="top-start"
            @choose-images="emit('select-review-images')"
            @drop-image-paths="emit('select-review-images', $event)"
            @drop-image-files="handleReviewImageFiles"
            @paste-images="handleReviewImageFiles"
            @submit="submitMyReview"
          >
            <template v-if="reviewImages.length > 0" #attachments>
              <div class="review-draft-thumbs" role="list" aria-label="已附评价配图">
                <div
                  v-for="(img, idx) in reviewImages"
                  :key="img.kind === 'existing' ? `e-${img.mediaId}` : `l-${img.filePath}-${idx}`"
                  class="review-draft-thumb"
                  role="listitem"
                >
                  <img :src="draftImageSrc(img)" :alt="img.name || '评价配图'" draggable="false" />
                  <button
                    type="button"
                    class="review-draft-thumb__remove"
                    :disabled="reviewSubmitting"
                    :aria-label="`移除配图 ${img.name || idx + 1}`"
                    @click="emit('remove-review-image', idx)"
                  >
                    <X :size="11" :stroke-width="2.4" />
                  </button>
                </div>
              </div>
            </template>

            <template #tools-extra>
              <span
                class="review-logical-count type-mono"
                :class="{'is-over': reviewMetrics.logicalLength > MAX_REVIEW_LOGICAL}"
              >
                {{ reviewMetrics.logicalLength }}/{{ MAX_REVIEW_LOGICAL }}
              </span>
            </template>

            <template #actions>
              <button
                v-if="myReview"
                type="button"
                class="quiet-action-btn"
                :disabled="reviewSubmitting"
                @click="cancelEditMyReview"
              >
                取消
              </button>
              <button
                type="button"
                class="review-submit-btn"
                :disabled="!draftBody.trim() || reviewSubmitting || isReviewInvalid"
                @click="submitMyReview"
              >
                {{ reviewSubmitting ? '提交中…' : myReview ? '保存修改' : '发布评价' }}
              </button>
            </template>
          </CommunityEmojiEditor>
        </div>
      </div>
    </div>

    <!-- 评价流 -->
    <div v-if="reviewsLoading && reviews.length === 0" class="review-state-box">
      <OrbitalLoader size="sm" label="正在加载玩家评价…" />
    </div>

    <div v-else-if="reviews.length === 0" class="review-state-box">
      还没有玩家评价，欢迎使用后留下第一条评分与反馈。
    </div>

    <div v-else class="review-stream">
      <article v-for="item in reviews" :key="item.id" class="review-item">
        <div class="review-item__head">
          <button
            v-if="item.author?.id"
            type="button"
            class="review-item__avatar-btn"
            :title="item.isMine ? '前往我的社区主页' : `查看 ${authorDisplayName(item.author)} 的社区主页`"
            @click="emit('open-author', {authorId: item.author.id, isSelf: item.isMine})"
          >
            <img
              class="review-item__avatar"
              :src="resolveMarketAvatar(item.author?.avatar)"
              :alt="authorDisplayName(item.author)"
              loading="lazy"
              @error="handleMarketAvatarError"
            />
          </button>
          <img
            v-else
            class="review-item__avatar"
            :src="resolveMarketAvatar(item.author?.avatar)"
            :alt="authorDisplayName(item.author)"
            loading="lazy"
            @error="handleMarketAvatarError"
          />

          <div class="review-item__meta">
            <div class="review-item__author-row">
              <button
                v-if="item.author?.id"
                type="button"
                class="review-item__author-btn"
                :title="item.isMine ? '前往我的社区主页' : `查看 ${authorDisplayName(item.author)} 的社区主页`"
                @click="emit('open-author', {authorId: item.author.id, isSelf: item.isMine})"
              >
                <strong class="review-item__author">{{ authorDisplayName(item.author) }}</strong>
              </button>
              <strong v-else class="review-item__author">{{ authorDisplayName(item.author) }}</strong>
              <span v-if="item.isMine" class="review-mine-text">本人</span>
              <div class="rating-stars-static">
                <Star
                  v-for="idx in 5"
                  :key="idx"
                  :size="11.5"
                  :stroke-width="1.9"
                  class="rating-star-icon"
                  :class="{'is-filled': idx <= item.rating}"
                  :fill="idx <= item.rating ? 'currentColor' : 'none'"
                />
              </div>
              <time class="review-date type-mono">{{ formatMarketDate(item.updatedAt || item.createdAt) }}</time>
            </div>
          </div>

          <div
            class="review-item__actions"
            :class="{'has-governance': loggedIn && canHideReview && !item.isMine && item.state === 'visible'}"
          >
            <button
              v-if="detail.isOwner && !item.authorReply && !item.authorReplyState && replyingReviewId !== item.id"
              type="button"
              class="quiet-action-btn"
              @click="openReplyEditor(item)"
            >
              <CornerDownRight :size="12" />
              <span>回复</span>
            </button>
            <button
              v-if="!item.isMine"
              type="button"
              class="quiet-action-btn"
              title="举报该评价"
              @click="emit('report-review', item)"
            >
              <Flag :size="11.5" />
              <span>举报</span>
            </button>
            <button
              v-if="loggedIn && canHideReview && !item.isMine && item.state === 'visible'"
              type="button"
              class="quiet-action-btn is-governance"
              :disabled="busyKeys?.has(`moderateHideReview:review:${item.id}`)"
              title="治理隐藏该评价"
              @click="emit('moderate-hide-review', {review: item, target: 'review'})"
            >
              <EyeOff :size="11.5" />
              <span>隐藏评价</span>
            </button>
          </div>
        </div>

        <div class="review-item__body">
          <CommunityEmojiText :text="item.body" />
        </div>

        <div v-if="item.images?.length" class="review-item__gallery">
          <CommunityImageGallery :images="mapGalleryImages(item.images)" compact />
        </div>

        <!-- 作者官方回复（柔和细竖线缩进） -->
        <div v-if="(item.authorReply || item.authorReplyState) && replyingReviewId !== item.id" class="author-reply">
          <div class="author-reply__head">
            <span class="author-reply__label">作者回复</span>
            <span
              v-if="item.authorReplyState && item.authorReplyState !== 'visible'"
              class="review-state-tag"
              :class="`is-${reviewStateInfo(item.authorReplyState)?.tone || 'info'}`"
            >
              {{ reviewStateInfo(item.authorReplyState)?.label }}
            </span>
            <time v-if="item.authorReplyAt" class="review-date type-mono">
              {{ formatMarketDate(item.authorReplyAt) }}
            </time>
            <div v-if="detail.isOwner" class="author-reply__tools">
              <button type="button" class="quiet-action-btn" @click="openReplyEditor(item)">编辑</button>
              <n-popconfirm
                positive-text="删除"
                negative-text="取消"
                @positive-click="emit('delete-reply', item.id)"
              >
                <template #trigger>
                  <button
                    type="button"
                    class="quiet-action-btn is-danger"
                    :disabled="busyKeys?.has(`reply:${item.id}`)"
                  >
                    删除
                  </button>
                </template>
                确认删除这条作者回复？
              </n-popconfirm>
            </div>
            <div
              v-else-if="loggedIn && canHideReview && item.authorReply && item.authorReplyState === 'visible'"
              class="author-reply__tools is-governance-tools"
            >
              <button
                type="button"
                class="quiet-action-btn is-governance"
                :disabled="busyKeys?.has(`moderateHideReview:reply:${item.id}`)"
                title="治理隐藏该作者回复"
                @click="emit('moderate-hide-review', {review: item, target: 'reply'})"
              >
                <EyeOff :size="11.5" />
                <span>隐藏回复</span>
              </button>
            </div>
          </div>
          <div v-if="item.authorReply" class="author-reply__body">
            <CommunityEmojiText :text="item.authorReply" />
          </div>
          <p v-if="item.authorReplyReviewReason" class="author-reply__reason">
            回复审核说明：{{ item.authorReplyReviewReason }}
          </p>
        </div>

        <!-- 作者行内表情回复编辑器 -->
        <div v-if="detail.isOwner && replyingReviewId === item.id" class="author-reply-editor">
          <CommunityEmojiEditor
            v-model="replyDraft"
            :compact="true"
            :allow-images="false"
            :disabled="busyKeys?.has(`reply:${item.id}`) ?? false"
            :min-height="54"
            :max-height="140"
            :max-length="MAX_REPLY_RAW"
            :max-emojis="maxReplyEmojis"
            :invalid="isReplyInvalid"
            placeholder="以资源作者身份回复该评价（支持表情，1~500 字）…"
            aria-label="作者回复评价"
            emoji-placement="top-start"
            @submit="submitAuthorReply(item.id)"
            @escape="closeReplyEditor"
          >
            <template #tools-extra>
              <span
                class="review-logical-count type-mono"
                :class="{'is-over': replyMetrics.logicalLength > MAX_REPLY_LOGICAL}"
              >
                {{ replyMetrics.logicalLength }}/{{ MAX_REPLY_LOGICAL }}
              </span>
            </template>

            <template #actions>
              <button type="button" class="quiet-action-btn" @click="closeReplyEditor">取消</button>
              <button
                type="button"
                class="review-submit-btn"
                :disabled="!replyDraft.trim() || busyKeys?.has(`reply:${item.id}`) || isReplyInvalid"
                @click="submitAuthorReply(item.id)"
              >
                发送回复
              </button>
            </template>
          </CommunityEmojiEditor>
        </div>
      </article>
    </div>

    <div v-if="reviewTotal > reviewPageSize" class="review-pagination">
      <n-pagination
        :page="reviewPage"
        :page-size="reviewPageSize"
        :item-count="reviewTotal"
        size="small"
        @update:page="emit('update:reviewPage', $event)"
      />
    </div>
  </section>
</template>

<style scoped lang="scss">
.review-section {
  --review-amber: #c68314;

  display: flex;
  flex-direction: column;
  gap: 18px;
}

:root[data-theme='dark'] .review-section {
  --review-amber: #eab349;
}

/* =============== 单行评分摘要与排序 =============== */
.review-header-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}

.review-summary-inline {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-size: 13px;
}

.review-summary-star {
  color: var(--review-amber);
}

.review-summary-score {
  color: var(--ds-text-primary);
  font-size: 16px;
  font-weight: 700;
  line-height: 1;
}

.review-summary-sep {
  color: var(--ds-text-muted);
  opacity: 0.55;
}

.review-summary-count {
  color: var(--ds-text-muted);
  font-size: 12.5px;
}

.review-sort-select {
  width: 102px;
}

/* =============== 我的评价撰写 / 展示区 =============== */
.review-composer-host {
  padding-bottom: 18px;
  border-bottom: 1px solid var(--ds-border-subtle);
}

.owner-calm-note {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 9px 12px;
  border-radius: 6px;
  border: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-panel);
  color: var(--ds-text-muted);
  font-size: 12.5px;
  line-height: 1.5;
}

.my-review-area {
  display: flex;
  flex-direction: column;
  gap: 9px;
}

.my-review-area__head {
  display: flex;
  align-items: center;
  gap: 8px;
  min-height: 22px;
}

.my-review-area__label {
  color: var(--ds-text-primary);
  font-size: 12.5px;
  font-weight: 600;
}

.my-review-area__guest {
  color: var(--ds-text-muted);
  font-size: 12px;
}

.my-review-area__tools {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  margin-left: auto;
}

.review-state-tag {
  font-size: 11px;
  font-weight: 600;

  &.is-info { color: var(--ds-brand); }
  &.is-warning { color: var(--ds-warning); }
  &.is-success { color: var(--ds-success); }
  &.is-error { color: var(--ds-error); }
  &.is-muted { color: var(--ds-text-muted); }
}

.review-mod-notice {
  padding: 8px 12px;
  border-radius: 4px;
  border-left: 2px solid var(--ds-border-strong);
  background: var(--ds-bg-panel);
  color: var(--ds-text-secondary);
  font-size: 12px;
  line-height: 1.5;

  &.is-warning {
    border-left-color: var(--ds-warning);
    background: var(--ds-warning-bg);
    color: var(--ds-warning);
  }

  &.is-error {
    border-left-color: var(--ds-error);
    background: var(--ds-error-bg);
    color: var(--ds-error);
  }
}

.review-mod-notice__reason {
  margin: 3px 0 0;
  font-weight: 600;
}

.my-review-preview {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 11px 13px;
  border-radius: 6px;
  border: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-panel);
}

.my-review-preview__meta {
  display: flex;
  align-items: center;
  gap: 8px;
}

.my-review-preview__body {
  color: var(--ds-text-secondary);
  font-size: 13.5px;
  line-height: 1.68;
  word-break: break-word;
}

.my-review-form {
  display: flex;
  flex-direction: column;
  gap: 9px;
}

.star-picker-row {
  display: flex;
  align-items: center;
  gap: 10px;
}

.star-picker {
  display: inline-flex;
  align-items: center;
  gap: 2px;
}

.star-picker__btn {
  display: inline-flex;
  padding: 2px;
  border: none;
  background: transparent;
  color: var(--ds-border-default);
  cursor: pointer;
  transition: transform 100ms ease-out, color 120ms ease;

  &:hover {
    transform: scale(1.1);
  }

  &:active {
    transform: scale(0.95);
  }

  &.is-active {
    color: var(--review-amber);
  }
}

.star-picker__label {
  color: var(--ds-text-muted);
  font-size: 12px;
}

.rating-stars-static {
  display: inline-flex;
  align-items: center;
  gap: 2px;
}

.rating-star-icon {
  color: var(--ds-border-default);

  &.is-filled {
    color: var(--review-amber);
  }
}

.review-draft-thumbs {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  padding: 6px 10px 8px;
}

.review-draft-thumb {
  position: relative;
  width: 60px;
  height: 60px;
  border-radius: 6px;
  overflow: hidden;
  border: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-panel);

  img {
    width: 100%;
    height: 100%;
    object-fit: cover;
    display: block;
  }
}

.review-draft-thumb__remove {
  position: absolute;
  top: 3px;
  right: 3px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 18px;
  height: 18px;
  padding: 0;
  border: none;
  border-radius: 4px;
  background: rgb(10 14 24 / 0.74);
  color: #fff;
  cursor: pointer;

  &:hover:not(:disabled) {
    background: var(--ds-error);
  }
}

.review-logical-count {
  font-size: 11px;
  color: var(--ds-text-muted);

  &.is-over {
    color: var(--ds-error);
    font-weight: 600;
  }
}

.review-submit-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  height: 26px;
  padding: 0 12px;
  border: none;
  border-radius: 6px;
  background: var(--ds-brand);
  color: var(--ds-brand-contrast-text);
  font: inherit;
  font-size: 12px;
  font-weight: 600;
  cursor: pointer;
  transition: background-color 140ms ease, transform 100ms ease-out, opacity 140ms ease;

  &:hover:not(:disabled) {
    background: var(--ds-brand-hover);
  }

  &:active:not(:disabled) {
    transform: scale(0.97);
  }

  &:disabled {
    opacity: 0.42;
    cursor: not-allowed;
  }
}

.quiet-action-btn {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 3px 7px;
  border: none;
  border-radius: 6px;
  background: transparent;
  color: var(--ds-text-muted);
  font: inherit;
  font-size: 11.5px;
  cursor: pointer;
  transition: background-color 140ms ease, color 140ms ease;

  &:hover:not(:disabled) {
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }

  &.is-danger:hover:not(:disabled),
  &.is-governance:hover:not(:disabled) {
    background: var(--ds-error-bg);
    color: var(--ds-error);
  }

  &:disabled {
    opacity: 0.45;
    cursor: not-allowed;
  }
}

/* =============== 高呼吸感评价流 =============== */
.review-state-box {
  display: flex;
  min-height: 88px;
  align-items: center;
  justify-content: center;
  color: var(--ds-text-muted);
  font-size: 13px;
}

.review-stream {
  display: flex;
  flex-direction: column;
}

.review-item {
  display: flex;
  flex-direction: column;
  gap: 9px;
  padding: 22px 0;
  border-top: 1px solid var(--ds-border-subtle);

  &:first-child {
    border-top: none;
    padding-top: 2px;
  }

  &:hover .review-item__actions,
  &:focus-within .review-item__actions {
    opacity: 1;
  }
}

.review-item__head {
  display: flex;
  align-items: center;
  gap: 10px;
}

.review-item__avatar-btn {
  display: inline-flex;
  padding: 0;
  border: none;
  background: transparent;
  cursor: pointer;
  flex-shrink: 0;
  border-radius: 5px;
  transition: opacity 140ms ease;

  &:hover {
    opacity: 0.86;
  }

  &:focus-visible {
    outline: 1.5px solid var(--ds-focus-ring);
    outline-offset: 1px;
  }
}

.review-item__avatar {
  width: 26px;
  height: 26px;
  border-radius: 5px;
  object-fit: cover;
  flex-shrink: 0;
  background: var(--ds-bg-panel);
  border: 1px solid var(--ds-border-subtle);
}

.review-item__meta {
  min-width: 0;
  flex: 1 1 auto;
}

.review-item__author-row {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
}

.review-item__author-btn {
  display: inline-flex;
  align-items: center;
  padding: 0;
  border: none;
  background: transparent;
  font: inherit;
  cursor: pointer;

  &:hover .review-item__author {
    color: var(--ds-brand);
  }

  &:focus-visible {
    outline: 1.5px solid var(--ds-focus-ring);
    outline-offset: 2px;
    border-radius: 3px;
  }
}

.review-item__author {
  color: var(--ds-text-primary);
  font-size: 13px;
  font-weight: 600;
  transition: color 140ms ease;
}

.review-mine-text {
  color: var(--ds-brand);
  font-size: 11px;
  font-weight: 600;
}

.review-date {
  color: var(--ds-text-muted);
  font-size: 11.5px;
}

.review-item__actions {
  display: inline-flex;
  flex-shrink: 0;
  align-items: center;
  gap: 4px;
  opacity: 0;
  transition: opacity 150ms ease;

  &.has-governance {
    opacity: 0.72;
  }
}

.review-item__body {
  padding-left: 36px;
  color: var(--ds-text-secondary);
  font-size: 13.5px;
  line-height: 1.7;
  word-break: break-word;
}

.review-item__gallery {
  padding-left: 36px;

  :deep(.gallery-tile) {
    border-radius: 6px;
    transition: transform 200ms cubic-bezier(0.22, 1, 0.36, 1);

    &:hover {
      transform: translateY(-2px);
    }
  }
}

.author-reply {
  margin-left: 36px;
  padding: 4px 0 4px 12px;
  border-left: 2px solid color-mix(in srgb, var(--ds-brand) 48%, var(--ds-border-default));
  display: flex;
  flex-direction: column;
  gap: 5px;

  &:hover .author-reply__tools.is-governance-tools,
  &:focus-within .author-reply__tools.is-governance-tools {
    opacity: 1;
  }
}

.author-reply__head {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
  font-size: 12px;
}

.author-reply__label {
  color: var(--ds-brand);
  font-weight: 600;
}

.author-reply__tools {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  margin-left: auto;

  &.is-governance-tools {
    opacity: 0.72;
    transition: opacity 150ms ease;
  }
}

.author-reply__body {
  color: var(--ds-text-secondary);
  font-size: 13px;
  line-height: 1.65;
  word-break: break-word;
}

.author-reply__reason {
  margin: 0;
  color: var(--ds-error);
  font-size: 11.5px;
}

.author-reply-editor {
  margin-left: 36px;
}

.review-pagination {
  display: flex;
  justify-content: center;
  padding-top: 6px;
}

@media (max-width: 600px) {
  .review-item__actions {
    opacity: 1;
  }

  .review-item__body,
  .review-item__gallery,
  .author-reply,
  .author-reply-editor {
    padding-left: 0;
    margin-left: 0;
  }
}
</style>

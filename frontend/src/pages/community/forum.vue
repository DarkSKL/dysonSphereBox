<script setup lang="ts">
import {
  AlertCircle,
  ArrowLeft,
  ArrowUp,
  Flag,
  Image as ImageIcon,
  MessageSquare,
  Pencil,
  PenSquare,
  RefreshCw,
  RotateCcw,
  Send,
  Trash2,
} from '@lucide/vue'
import {computed, onDeactivated, ref, watch, watchPostEffect} from 'vue'
import OrbitalLoader from '../../components/common/orbital-loader.vue'
import ForumAuthorView from '../../components/forum/forum-author-view.vue'
import ForumBodyRenderer from '../../components/forum/forum-body-renderer.vue'
import ForumEditor from '../../components/forum/forum-editor.vue'
import ForumMyPostsView from '../../components/forum/forum-my-posts-view.vue'
import ForumPostEditorView from '../../components/forum/forum-post-editor-view.vue'
import ForumReportModal from '../../components/forum/forum-report-modal.vue'
import PageTransition from '../../components/layout/page-transition.vue'
import {useForumState} from '../../composables/forum/useForumState'
import {defaultAvatarUrl, resolveAvatarUrl} from '../services/account'
import {serverAddressReady, serverEffectiveAddress} from '../services/server'
import {buildForumMediaUrl} from '../../services/forum'
import type {ForumCategory, ForumMyPostSummary} from '../../types/forum'
import {formatFileSize} from '../../utils/format'

definePage({meta: {layout: 'main', title: '论坛', keepAlive: true}})

const forum = useForumState()
const {
  viewMode,
  backButtonLabel,
  isAuthenticated,
  isOwnPostDetail,
  isOwnAuthorProfile,
  hasRejectedPosts,
  categories,
  enabledCategories,
  selectedCategoryId,
  posts,
  postsTotal,
  postsPage,
  postsPageSize,
  postsLoading,
  postsError,
  currentPostId,
  postDetail,
  detailPrivateMeta,
  detailLoading,
  detailError,
  replies,
  repliesTotal,
  repliesPage,
  repliesPageSize,
  repliesLoading,
  repliesError,
  focusedReplyId,
  authorProfile,
  authorProfileLoading,
  authorProfileError,
  authorPosts,
  authorPostsTotal,
  authorPostsPage,
  authorPostsPageSize,
  authorPostsLoading,
  authorPostsError,
  authorSearch,
  authorSort,
  authorBannerMutating,
  mySection,
  myStatus,
  mySearch,
  myPosts,
  myPostsTotal,
  myPostsPage,
  myPostsPageSize,
  myPostsLoading,
  myPostsError,
  myOverview,
  deletingPostId,
  localDrafts,
  localDraftsLoading,
  postDraft,
  replyDraft,
  busyResourceAction,
  reportModalOpen,
  reportTarget,
  reportSubmitting,
} = forum

// =============== 顶层视图导航与头像解析 ===============
const showSubNav = computed(() => viewMode.value === 'list' || viewMode.value === 'author' || viewMode.value === 'mine')
const detailDeleteConfirmOpen = ref(false)

function resolveUserAvatar(raw?: string): string {
  if (!raw) return defaultAvatarUrl
  return resolveAvatarUrl(raw, serverEffectiveAddress.value, serverAddressReady.value) || defaultAvatarUrl
}

function handleAvatarError(event: Event): void {
  const img = event.currentTarget as HTMLImageElement | null
  if (img && img.src !== defaultAvatarUrl) {
    img.src = defaultAvatarUrl
  }
}

function openAuthor(authorId?: number): void {
  if (!authorId || authorId <= 0) return
  void forum.openAuthorProfile(authorId)
}

function openMyPostItem(item: ForumMyPostSummary): void {
  if (item.status === 'published') {
    void forum.openPostDetail(item.id)
  } else {
    void forum.openPrivatePostDetail(item.id)
  }
}

async function confirmDeleteCurrentDetail(): Promise<void> {
  const targetId = postDetail.value?.id
  detailDeleteConfirmOpen.value = false
  if (targetId) {
    await forum.deleteMyPost(targetId)
  }
}

async function handleUploadAuthorBanner(payload: {fileName: string; contentBase64: string; done: (ok: boolean) => void}): Promise<void> {
  const ok = await forum.uploadMyProfileBanner(payload.fileName, payload.contentBase64)
  payload.done(ok)
}

const privateStatusCopy = computed(() => {
  const meta = detailPrivateMeta.value
  if (!meta) return null
  if (meta.status === 'pending') {
    return {
      tone: 'is-pending',
      title: '该帖子正在审核中',
      desc: '审核通过前仅你本人可见，可继续修改内容或等待审核完成。',
    }
  }
  if (meta.status === 'rejected') {
    return {
      tone: 'is-rejected',
      title: '审核未通过',
      desc: meta.reviewReason || '请根据审核建议修改帖子内容后重新提交。',
    }
  }
  return {
    tone: 'is-hidden',
    title: '该帖子已被版务隐藏',
    desc: meta.moderationReason || '目前仅你本人可查看原内容，暂不可编辑，如有需要可自行删除。',
  }
})

// =============== 分类色彩标识映射 ===============
const categoryTonePalette = ['tone-brand', 'tone-emerald', 'tone-gold', 'tone-muted'] as const

function categoryToneClass(category?: ForumCategory | null): string {
  if (!category) return 'tone-muted'
  const code = (category.code || '').toLowerCase()
  const name = category.name || ''
  if (code.includes('guide') || name.includes('攻略') || name.includes('教程')) return 'tone-brand'
  if (code.includes('work') || code.includes('show') || name.includes('作品') || name.includes('蓝图')) return 'tone-emerald'
  if (code.includes('chat') || code.includes('talk') || name.includes('闲聊') || name.includes('交流')) return 'tone-muted'
  const index = Math.abs((category.id || 0) + (category.sort || 0)) % categoryTonePalette.length
  return categoryTonePalette[index]
}

// =============== 时间与计数格式化 ===============
function formatDateTime(raw: string): string {
  if (!raw) return '—'
  const date = new Date(raw)
  if (Number.isNaN(date.getTime())) return raw
  return date.toLocaleString('zh-CN', {
    hour12: false,
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
  })
}

function formatChronicleTime(raw: string): string {
  if (!raw) return '—'
  const date = new Date(raw)
  if (Number.isNaN(date.getTime())) return raw
  const now = new Date()
  const pad = (n: number): string => String(n).padStart(2, '0')
  const hm = `${pad(date.getHours())}:${pad(date.getMinutes())}`
  if (date.toDateString() === now.toDateString()) {
    return `今天 ${hm}`
  }
  const md = `${pad(date.getMonth() + 1)}/${pad(date.getDate())}`
  if (date.getFullYear() === now.getFullYear()) {
    return `${md} ${hm}`
  }
  return `${date.getFullYear()}/${md}`
}

function formatReplyCount(count: number): string {
  return String(Math.max(0, count || 0)).padStart(2, '0')
}

// =============== 详情页滚动与右下角悬浮控制 ===============
const detailScrollRef = ref<HTMLElement | null>(null)
const showBackToTop = ref(false)
const articleHeader = ref<HTMLElement | null>(null)
const repliesHeading = ref<HTMLHeadingElement | null>(null)
const titlePinned = ref(false)

// 整个篇首移出阅读区后才出现紧凑栏；封面、长标题和窗口缩放都会改变这个边界。
watch([detailScrollRef, articleHeader], ([root, header], _, onCleanup) => {
  titlePinned.value = false
  if (!root || !header) return
  const observer = new IntersectionObserver(([entry]) => {
    titlePinned.value = !entry.isIntersecting && entry.rootBounds !== null
      && entry.boundingClientRect.bottom <= entry.rootBounds.top
  }, {root})
  observer.observe(header)
  onCleanup(() => observer.disconnect())
}, {flush: 'post'})

function handleDetailScroll(): void {
  showBackToTop.value = (detailScrollRef.value?.scrollTop ?? 0) > 120
}

function scrollDetailToTop(): void {
  detailScrollRef.value?.scrollTo({top: 0, behavior: 'smooth'})
}

function jumpToReplies(): void {
  repliesHeading.value?.scrollIntoView({block: 'start'})
  repliesHeading.value?.focus({preventScroll: true})
}

watch([viewMode, currentPostId], () => {
  showBackToTop.value = false
  detailDeleteConfirmOpen.value = false
  if (detailScrollRef.value) {
    detailScrollRef.value.scrollTop = 0
  }
})

// 回复分页与帖子正文独立返回，等两者完成渲染后再滚动并聚焦通知对应的回复。
watchPostEffect(() => {
  if (!focusedReplyId.value || !postDetail.value) return
  const target = detailScrollRef.value?.querySelector<HTMLElement>(`[data-reply-id="${focusedReplyId.value}"]`)
  if (!target) return
  target.scrollIntoView({block: 'center'})
  target.focus({preventScroll: true})
})

onDeactivated(() => {
  reportModalOpen.value = false
  detailDeleteConfirmOpen.value = false
})
</script>

<template>
  <!-- ~ 社区论坛主容器 -->
  <!-- * 说明：承接广场列表、帖子阅读/私读、作者主页、我的帖子与草稿箱管理、发帖与编辑重提五大视图 -->
  <!-- * 交互：顶栏提供「论坛 / 我的帖子 / 我的主页」直达切换；列表与详情所有作者署名均可点击进入作者主页 -->
  <!-- * 边界：未验证账号会话时仅显示登录提示态；退出登录自动销毁受限视图并清空本地草稿内存引用 -->
  <section class="forum-view-host" aria-label="社区论坛">
    <div v-if="!isAuthenticated" class="forum-page">
      <div class="forum-empty-gate">
        <h2>登录后进入社区论坛</h2>
        <p>点击左侧栏头像登录戴森球盒子账号，即可浏览讨论、分享蓝图与模组，或管理你的创作内容。</p>
      </div>
    </div>

    <div v-else class="forum-page">
      <!-- ~ 论坛顶部轻导航栏 -->
      <!-- * 说明：在列表、作者主页与我的帖子之间提供轻量切换，有审核未通过帖子时在「我的帖子」展示红点提醒 -->
      <nav v-if="showSubNav" class="forum-subnav" aria-label="社区板块导航">
        <div class="subnav-tabs">
          <button
            type="button"
            class="subnav-tab"
            :class="{'is-active': viewMode === 'list'}"
            @click="forum.openList(false)"
          >
            论坛广场
          </button>
          <button
            type="button"
            class="subnav-tab"
            :class="{'is-active': viewMode === 'mine'}"
            @click="forum.openMyPosts()"
          >
            <span>我的帖子</span>
            <i v-if="hasRejectedPosts" class="subnav-dot" aria-label="有审核未通过的帖子" />
          </button>
          <button
            type="button"
            class="subnav-tab"
            :class="{'is-active': viewMode === 'author' && isOwnAuthorProfile}"
            @click="forum.openSelfProfile()"
          >
            我的主页
          </button>
        </div>
      </nav>

      <PageTransition>
        <!-- ~ 视图一：论坛广场列表 -->
        <div v-if="viewMode === 'list'" key="list" class="forum-stage-view">
          <header class="forum-command-rail">
            <nav class="category-tabs" role="tablist" aria-label="论坛分类">
              <button
                type="button"
                role="tab"
                class="category-tab"
                :class="{'is-active': selectedCategoryId === 0}"
                :aria-selected="selectedCategoryId === 0"
                @click="forum.selectCategory(0)"
              >
                <span>全部</span>
              </button>
              <button
                v-for="cat in categories"
                :key="cat.id"
                type="button"
                role="tab"
                class="category-tab"
                :class="{'is-active': selectedCategoryId === cat.id}"
                :aria-selected="selectedCategoryId === cat.id"
                @click="forum.selectCategory(cat.id)"
              >
                <span>{{ cat.name }}</span>
              </button>
            </nav>

            <div class="rail-actions">
              <n-tooltip>
                <template #trigger>
                  <n-button class="rail-icon-btn" :loading="postsLoading" aria-label="刷新帖子列表" @click="forum.refreshList()">
                    <template #icon><RefreshCw :size="15" /></template>
                  </n-button>
                </template>
                刷新列表
              </n-tooltip>
              <n-button type="primary" @click="forum.openCompose()">
                <template #icon><PenSquare :size="15" /></template>
                发布帖子
              </n-button>
            </div>
          </header>

          <div class="chronicle-stage">
            <div v-if="postsError" class="forum-state-box is-error">
              <p>{{ postsError }}</p>
              <n-button size="small" secondary @click="forum.refreshList()">重新加载</n-button>
            </div>

            <div v-else-if="postsLoading && posts.length === 0" class="chronicle-loading" role="status" aria-label="正在读取帖子列表">
              <div v-for="index in 5" :key="index" class="chronicle-row is-skeleton">
                <div class="row-cover"><n-skeleton width="100%" height="100%" /></div>
                <div class="row-left">
                  <n-skeleton width="56px" height="14px" />
                  <n-skeleton width="76px" height="11px" />
                </div>
                <div class="row-center">
                  <n-skeleton width="62%" height="18px" />
                  <n-skeleton width="22%" height="12px" />
                </div>
                <div class="row-right">
                  <n-skeleton width="32px" height="20px" />
                </div>
              </div>
            </div>

            <div v-else-if="posts.length === 0" class="forum-state-box is-empty">
              <h3>当前分类下还没有讨论</h3>
              <p>发布第一篇帖子，支持在正文中插入截图、视频、蓝图、模组与主存档。</p>
              <n-button type="primary" secondary @click="forum.openCompose()">
                <template #icon><PenSquare :size="15" /></template>
                发布第一篇帖子
              </n-button>
            </div>

            <ul v-else class="chronicle-list">
              <li
                v-for="item in posts"
                :key="item.id"
                class="chronicle-row ds-bracket-hover"
                tabindex="0"
                @click="forum.openPostDetail(item.id)"
                @keydown.enter.prevent="forum.openPostDetail(item.id)"
              >
                <div class="row-cover" aria-hidden="true">
                  <ImageIcon :size="20" :stroke-width="1.5" />
                  <img
                    v-if="item.coverResourceId"
                    :key="buildForumMediaUrl(item.coverResourceId)"
                    :src="buildForumMediaUrl(item.coverResourceId)"
                    alt=""
                    loading="lazy"
                    @error="($event.currentTarget as HTMLImageElement).hidden = true"
                  />
                </div>
                <div class="row-left">
                  <span class="cat-tag">
                    <i class="cat-bar-mark" :class="categoryToneClass(item.category)" aria-hidden="true" />
                    <span class="cat-name">{{ item.category?.name || '未分类' }}</span>
                  </span>
                  <time class="row-time type-mono" :title="formatDateTime(item.createdAt)">
                    {{ formatChronicleTime(item.createdAt) }}
                  </time>
                </div>

                <div class="row-center">
                  <h2 class="row-title" :title="item.title">{{ item.title }}</h2>
                  <p v-if="item.excerpt" class="row-excerpt">{{ item.excerpt }}</p>
                  <div class="row-sub">
                    <span class="row-inline-cat">
                      <i class="cat-bar-mark" :class="categoryToneClass(item.category)" aria-hidden="true" />
                      {{ item.category?.name || '未分类' }}
                    </span>
                    <button
                      type="button"
                      class="author-link-inline"
                      @click.stop="openAuthor(item.authorId)"
                    >
                      <img
                        class="mini-avatar"
                        :src="resolveUserAvatar(item.authorAvatar)"
                        alt=""
                        loading="lazy"
                        @error="handleAvatarError"
                      />
                      <span>{{ item.authorName }}</span>
                    </button>
                    <span class="row-inline-time type-mono">{{ formatChronicleTime(item.createdAt) }}</span>
                  </div>
                </div>
                <div class="row-right" :aria-label="`${item.replyCount} 条回复`">
                  <span class="reply-num type-display" :class="{'is-zero': !item.replyCount}">
                    {{ formatReplyCount(item.replyCount) }}
                  </span>
                  <span class="reply-unit">回复</span>
                </div>
              </li>
            </ul>

            <footer v-if="postsTotal > postsPageSize" class="chronicle-pager">
              <n-pagination
                :page="postsPage"
                :page-size="postsPageSize"
                :item-count="postsTotal"
                @update:page="forum.changePostsPage"
              />
            </footer>
          </div>
        </div>

        <!-- ~ 视图二：无框居中长文阅读与作者私读 -->
        <div v-else-if="viewMode === 'detail'" key="detail" class="forum-stage-view">
          <div ref="detailScrollRef" class="editorial-scroll" @scroll.passive="handleDetailScroll">
            <div class="editorial-container">
              <div v-if="detailError && !postDetail" class="forum-state-box is-error">
                <p>{{ detailError }}</p>
                <n-button size="small" secondary @click="forum.goBack(true)">{{ backButtonLabel }}</n-button>
              </div>

              <div v-else-if="detailLoading && !postDetail" class="editorial-loading">
                <n-skeleton width="24%" height="14px" />
                <n-skeleton width="78%" height="28px" />
                <n-skeleton text :repeat="5" />
              </div>

              <template v-else-if="postDetail">
                <!-- 非公开状态私读横幅（审核中 / 未通过 / 已下架） -->
                <div v-if="privateStatusCopy && detailPrivateMeta" class="private-status-banner" :class="privateStatusCopy.tone">
                  <AlertCircle :size="16" class="private-status-icon" aria-hidden="true" />
                  <div class="private-status-text">
                    <strong>{{ privateStatusCopy.title }}</strong>
                    <p>{{ privateStatusCopy.desc }}</p>
                  </div>
                  <div class="private-status-actions">
                    <n-button
                      v-if="detailPrivateMeta.canEdit"
                      size="small"
                      type="primary"
                      @click="forum.openEditPost(postDetail.id)"
                    >
                      {{ detailPrivateMeta.status === 'rejected' ? '修改并重提' : '修改内容' }}
                    </n-button>
                    <n-button
                      v-if="detailPrivateMeta.canDelete"
                      size="small"
                      secondary
                      type="error"
                      :loading="deletingPostId === postDetail.id"
                      @click="detailDeleteConfirmOpen = true"
                    >
                      删除
                    </n-button>
                  </div>
                </div>

                <header ref="articleHeader" class="article-header">
                  <img v-if="postDetail.coverResourceId" class="article-cover" :src="buildForumMediaUrl(postDetail.coverResourceId)" alt="文章封面" />
                  <div class="article-category">
                    <i class="cat-bar-mark" :class="categoryToneClass(postDetail.category)" aria-hidden="true" />
                    {{ postDetail.category?.name || '未分类' }}
                    <n-tag v-if="postDetail.category && !postDetail.category.enabled" size="small" type="warning">原分类已停用</n-tag>
                  </div>
                  <h1 class="article-title">{{ postDetail.title }}</h1>

                  <div class="article-meta">
                    <button type="button" class="author-link-inline is-article" @click="openAuthor(postDetail.authorId)">
                      <img
                        class="mini-avatar is-md"
                        :src="resolveUserAvatar(postDetail.authorAvatar)"
                        alt=""
                        @error="handleAvatarError"
                      />
                      <span class="meta-author">{{ postDetail.authorName }}</span>
                    </button>
                    <span class="meta-sep" aria-hidden="true">·</span>
                    <time class="type-mono">{{ formatDateTime(postDetail.createdAt) }}</time>

                    <div class="article-meta-right">
                      <template v-if="isOwnPostDetail && !detailPrivateMeta">
                        <button type="button" class="meta-action-btn" @click="forum.openEditPost(postDetail.id)">
                          <Pencil :size="13" aria-hidden="true" />
                          <span>编辑</span>
                        </button>
                        <button type="button" class="meta-action-btn is-danger" @click="detailDeleteConfirmOpen = true">
                          <Trash2 :size="13" aria-hidden="true" />
                          <span>删除</span>
                        </button>
                      </template>
                      <button v-if="!detailPrivateMeta" type="button" class="reading-replies" @click="jumpToReplies">
                        <MessageSquare :size="15" aria-hidden="true" />
                        <span>{{ postDetail.replyCount }} 条回复</span>
                      </button>
                    </div>
                  </div>
                </header>

                <!-- 吸顶层保持零占位，让切换和回滚不会改变正文位置。 -->
                <div class="reading-bar-slot">
                  <Transition name="reading-bar">
                    <div v-if="titlePinned" class="reading-bar">
                      <i class="cat-bar-mark" :class="categoryToneClass(postDetail.category)" aria-hidden="true" />
                      <span class="reading-title" :title="postDetail.title">{{ postDetail.title }}</span>
                      <button type="button" class="reading-author-btn" @click="openAuthor(postDetail.authorId)">
                        {{ postDetail.authorName }}
                      </button>
                      <button v-if="!detailPrivateMeta" type="button" class="reading-replies" aria-label="跳至全部回复" @click="jumpToReplies">
                        <MessageSquare :size="15" aria-hidden="true" />
                        <span>{{ postDetail.replyCount }} 条回复</span>
                      </button>
                    </div>
                  </Transition>
                </div>

                <article class="editorial-article" :aria-label="postDetail.title">
                  <div class="article-body">
                    <ForumBodyRenderer
                      :body="postDetail.body"
                      :body-format="postDetail.bodyFormat"
                      :body-blocks="postDetail.bodyBlocks"
                      :resources="postDetail.resources"
                      :busy-action="busyResourceAction"
                      @copy-blueprint="forum.handleCopyBlueprint"
                      @import-blueprint="forum.handleImportBlueprint"
                      @import-save="forum.handleImportSave"
                      @import-mod="forum.handleImportMod"
                      @open-thunderstore="forum.handleOpenThunderstore"
                      @report-resource="(res) => forum.openReport({targetType: 'resource', targetId: res.id, title: res.name || `资源 #${res.id}`})"
                    />
                  </div>
                </article>

                <!-- 非公开帖暂不展示回复区 -->
                <div v-if="detailPrivateMeta" class="private-replies-note">
                  帖子公开后将正常开放社区回复。
                </div>

                <template v-else>
                  <section class="editorial-replies" aria-label="回复列表">
                    <div class="section-rule-head">
                      <h2 ref="repliesHeading" tabindex="-1">全部回复</h2>
                      <span class="section-count type-display">{{ formatReplyCount(repliesTotal) }}</span>
                    </div>

                    <div v-if="repliesError" class="forum-state-box is-error">
                      <p>{{ repliesError }}</p>
                      <n-button size="small" secondary @click="forum.loadReplies()">重试</n-button>
                    </div>

                    <div v-else-if="repliesLoading && replies.length === 0" class="replies-hint">
                      <OrbitalLoader size="sm" inline label="正在加载回复…" />
                    </div>

                    <div v-else-if="replies.length === 0" class="replies-hint">
                      暂无回复，在下方写下第一条讨论。
                    </div>

                    <ul v-else class="reply-stream">
                      <li
                        v-for="reply in replies"
                        :key="reply.id"
                        class="reply-entry"
                        :data-reply-id="reply.id"
                        :class="{'is-review-target': focusedReplyId === reply.id}"
                        tabindex="-1"
                      >
                        <div class="reply-head">
                          <div class="reply-author">
                            <button type="button" class="author-link-inline" @click="openAuthor(reply.authorId)">
                              <img
                                class="mini-avatar"
                                :src="resolveUserAvatar(reply.authorAvatar)"
                                alt=""
                                loading="lazy"
                                @error="handleAvatarError"
                              />
                              <strong>{{ reply.authorName }}</strong>
                            </button>
                            <time class="reply-time type-mono">{{ formatDateTime(reply.createdAt) }}</time>
                          </div>
                          <button
                            type="button"
                            class="reply-report-btn"
                            @click="forum.openReport({targetType: 'reply', targetId: reply.id, title: `${reply.authorName} 的回复`})"
                          >
                            <Flag :size="12" />举报
                          </button>
                        </div>
                        <div class="reply-body">
                          <ForumBodyRenderer
                            :body="reply.body"
                            :body-format="reply.bodyFormat"
                            :body-blocks="reply.bodyBlocks"
                            :resources="reply.resources"
                            :busy-action="busyResourceAction"
                            @report-resource="(res) => forum.openReport({targetType: 'resource', targetId: res.id, title: res.name || `资源 #${res.id}`})"
                          />
                        </div>
                      </li>
                    </ul>

                    <footer v-if="repliesTotal > repliesPageSize" class="chronicle-pager">
                      <n-pagination
                        :page="repliesPage"
                        :page-size="repliesPageSize"
                        :item-count="repliesTotal"
                        @update:page="forum.changeRepliesPage"
                      />
                    </footer>
                  </section>

                  <section class="editorial-composer" aria-label="发表回复">
                    <div class="section-rule-head">
                      <h2>发表回复</h2>
                      <span v-if="replyDraft.lastError" class="composer-error">{{ replyDraft.lastError }}</span>
                    </div>

                    <ForumEditor
                      v-model="replyDraft.body"
                      :bindings="replyDraft.bindings"
                      mode="reply"
                      :min-height="140"
                      :disabled="replyDraft.submitting"
                      placeholder="输入回复内容（支持 Markdown 与最多 4 张图片）…"
                    >
                      <template #actions>
                        <n-button secondary size="small" :disabled="replyDraft.submitting" @click="forum.resetReplyDraft()">
                          <template #icon><RotateCcw :size="14" /></template>
                          清空草稿
                        </n-button>
                        <n-button type="primary" size="small" :loading="replyDraft.submitting" @click="forum.submitReply()">
                          <template #icon><Send :size="14" /></template>
                          {{ replyDraft.lastError ? '重试发送' : '发送回复' }}
                        </n-button>
                      </template>
                    </ForumEditor>
                  </section>
                </template>
              </template>
            </div>
          </div>

          <!-- ~ 详情页右下角悬浮操作坞 -->
          <aside class="detail-floating-dock" aria-label="帖子操作">
            <Transition name="float-btn">
              <n-tooltip v-if="showBackToTop" placement="left">
                <template #trigger>
                  <button
                    type="button"
                    class="floating-icon-btn ds-bracket-hover"
                    aria-label="回到顶部"
                    @click="scrollDetailToTop"
                  >
                    <ArrowUp :size="16" />
                  </button>
                </template>
                回到顶部
              </n-tooltip>
            </Transition>

            <n-tooltip placement="left">
              <template #trigger>
                <button
                  type="button"
                  class="floating-icon-btn ds-bracket-hover"
                  :class="{'is-spinning': detailLoading || repliesLoading}"
                  :disabled="detailLoading || repliesLoading"
                  aria-label="刷新帖子"
                  @click="forum.refreshCurrentDetail()"
                >
                  <RefreshCw :size="15" />
                </button>
              </template>
              刷新帖子
            </n-tooltip>

            <n-tooltip v-if="postDetail && isOwnPostDetail && (!detailPrivateMeta || detailPrivateMeta.canEdit)" placement="left">
              <template #trigger>
                <button
                  type="button"
                  class="floating-icon-btn ds-bracket-hover"
                  aria-label="编辑帖子"
                  @click="forum.openEditPost(postDetail.id)"
                >
                  <Pencil :size="15" />
                </button>
              </template>
              编辑帖子
            </n-tooltip>

            <n-tooltip v-if="postDetail && isOwnPostDetail" placement="left">
              <template #trigger>
                <button
                  type="button"
                  class="floating-icon-btn is-danger ds-bracket-hover"
                  aria-label="删除帖子"
                  @click="detailDeleteConfirmOpen = true"
                >
                  <Trash2 :size="15" />
                </button>
              </template>
              删除帖子
            </n-tooltip>

            <n-tooltip v-else-if="postDetail && !detailPrivateMeta" placement="left">
              <template #trigger>
                <button
                  type="button"
                  class="floating-icon-btn is-danger ds-bracket-hover"
                  aria-label="举报帖子"
                  @click="forum.openReport({targetType: 'post', targetId: postDetail.id, title: postDetail.title})"
                >
                  <Flag :size="15" />
                </button>
              </template>
              举报帖子
            </n-tooltip>

            <n-tooltip placement="left">
              <template #trigger>
                <button
                  type="button"
                  class="floating-icon-btn ds-bracket-hover"
                  :aria-label="backButtonLabel"
                  @click="forum.goBack(false)"
                >
                  <ArrowLeft :size="16" />
                </button>
              </template>
              {{ backButtonLabel }}
            </n-tooltip>
          </aside>
        </div>

        <!-- ~ 视图三：作者主页（知乎风格双栏，无分类标签，支持搜索与排序） -->
        <div v-else-if="viewMode === 'author'" key="author" class="forum-stage-view">
          <ForumAuthorView
            :profile="authorProfile"
            :profile-loading="authorProfileLoading"
            :profile-error="authorProfileError"
            :posts="authorPosts"
            :posts-total="authorPostsTotal"
            :posts-page="authorPostsPage"
            :posts-page-size="authorPostsPageSize"
            :posts-loading="authorPostsLoading"
            :posts-error="authorPostsError"
            :search="authorSearch"
            :sort="authorSort"
            :is-self="isOwnAuthorProfile"
            :overview="myOverview"
            :local-drafts-count="localDrafts.length"
            :back-label="backButtonLabel"
            :banner-uploading="authorBannerMutating"
            @back="forum.goBack(false)"
            @retry-profile="forum.loadAuthorProfile(undefined, true)"
            @retry-posts="forum.loadAuthorPosts(authorPostsPage, true)"
            @update:search="forum.setAuthorSearch"
            @update:sort="forum.setAuthorSort"
            @change-page="forum.changeAuthorPostsPage"
            @open-post="forum.openPostDetail($event)"
            @open-manage="(status, section) => forum.openMyPosts(status, section)"
            @open-compose="forum.openCompose()"
            @upload-banner="handleUploadAuthorBanner"
            @delete-banner="forum.deleteMyProfileBanner()"
          />
        </div>

        <!-- ~ 视图四：我的帖子与本地草稿箱 -->
        <div v-else-if="viewMode === 'mine'" key="mine" class="forum-stage-view">
          <ForumMyPostsView
            :section="mySection"
            :status="myStatus"
            :search="mySearch"
            :posts="myPosts"
            :posts-total="myPostsTotal"
            :posts-page="myPostsPage"
            :posts-page-size="myPostsPageSize"
            :posts-loading="myPostsLoading"
            :posts-error="myPostsError"
            :overview="myOverview"
            :deleting-post-id="deletingPostId"
            :local-drafts="localDrafts"
            :local-drafts-loading="localDraftsLoading"
            @update:section="forum.setMySection"
            @update:status="forum.setMyStatus"
            @update:search="forum.setMySearch"
            @change-page="forum.changeMyPostsPage"
            @refresh="forum.openMyPosts(myStatus, mySection)"
            @open-compose="forum.openCompose()"
            @open-post="openMyPostItem"
            @edit-post="forum.openEditPost($event)"
            @delete-post="forum.deleteMyPost($event)"
            @open-draft="forum.openLocalDraft($event)"
            @delete-draft="forum.deleteDraft($event)"
          />
        </div>

        <!-- ~ 视图五：知乎专栏风发帖与编辑画布 -->
        <div v-else key="compose" class="forum-stage-view">
          <ForumPostEditorView
            :draft="postDraft"
            :enabled-categories="enabledCategories"
            :back-label="backButtonLabel"
            @back="forum.goBack(false)"
            @reset="forum.resetPostDraft()"
            @save-draft="forum.saveCurrentDraft()"
            @submit="forum.submitPost()"
            @retry-load="forum.openEditPost(postDraft.editingPostId)"
            @remove-plain-resource="forum.removePlainKeepResource($event)"
          />
        </div>
      </PageTransition>
    </div>

    <ForumReportModal
      v-model:show="reportModalOpen"
      :target="reportTarget"
      :submitting="reportSubmitting"
      @submit="forum.submitReport"
    />

    <!-- 详情页删帖确认弹窗 -->
    <n-modal
      v-model:show="detailDeleteConfirmOpen"
      preset="card"
      title="确认删除帖子"
      style="width: min(92vw, 430px);"
    >
      <div v-if="postDetail" class="detail-delete-body">
        <p>确定要永久删除帖子<strong>「{{ postDetail.title }}」</strong>吗？</p>
        <p class="detail-delete-note">
          删除后内容无法恢复
          <template v-if="postDetail.replyCount > 0">，该帖下的 {{ postDetail.replyCount }} 条回复也会一并移除</template>
          <template v-if="detailPrivateMeta && detailPrivateMeta.storageBytes > 0">，并立即释放 {{ formatFileSize(detailPrivateMeta.storageBytes) }} 托管空间</template>
          。
        </p>
      </div>
      <template #footer>
        <div class="detail-delete-footer">
          <n-button secondary @click="detailDeleteConfirmOpen = false">取消</n-button>
          <n-button type="error" :loading="Boolean(deletingPostId)" @click="confirmDeleteCurrentDetail">确认删除</n-button>
        </div>
      </template>
    </n-modal>
  </section>
</template>

<style scoped lang="scss">
.forum-view-host {
  height: 100%;
}

.forum-page {
  position: relative;
  display: flex;
  flex-direction: column;
  width: 100%;
  height: 100%;
  min-height: 0;
  overflow: hidden;
  padding: clamp(12px, 1.8vw, 22px) var(--ds-page-padding-x) 0;
  color: var(--ds-text-primary);
}

.forum-stage-view {
  position: relative;
  display: flex;
  flex-direction: column;
  flex: 1;
  min-height: 0;
  overflow: hidden;
}

.forum-empty-gate {
  margin: auto;
  text-align: center;
  max-width: 420px;

  h2 {
    margin: 0 0 10px;
    font-size: 19px;
    font-weight: 700;
  }

  p {
    margin: 0;
    font-size: 13px;
    color: var(--ds-text-muted);
    line-height: 1.8;
  }
}

// =============== 顶部轻导航条（论坛广场 / 我的帖子 / 我的主页） ===============
.forum-subnav {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 10px;
  flex-shrink: 0;
}

.subnav-tabs {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 3px;
  border-radius: 5px;
  background: var(--ds-hover-bg);
}

.subnav-tab {
  position: relative;
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 30px;
  padding: 0 14px;
  border: none;
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-secondary);
  font: inherit;
  font-size: 13px;
  font-weight: 500;
  cursor: pointer;
  transition: background-color 140ms ease, color 140ms ease;

  &:hover {
    color: var(--ds-text-primary);
  }

  &.is-active {
    background: var(--ds-bg-panel-elevated);
    color: var(--ds-text-primary);
    font-weight: 700;
    box-shadow: 0 1px 2px rgba(0, 0, 0, 0.06);
  }
}

.subnav-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: var(--ds-error);
}

// =============== 单行分类命令轨 ===============
.forum-command-rail {
  display: flex;
  align-items: flex-end;
  justify-content: space-between;
  gap: 16px;
  border-bottom: 1px solid var(--ds-border-default);
  flex-shrink: 0;
}

.category-tabs {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 24px;
  min-width: 0;
}

.category-tab {
  position: relative;
  display: inline-flex;
  align-items: center;
  padding: 6px 2px 13px;
  border: none;
  background: transparent;
  color: var(--ds-text-muted);
  font: inherit;
  font-size: 14px;
  font-weight: 500;
  cursor: pointer;
  transition: color 150ms ease;

  &:hover {
    color: var(--ds-text-primary);
  }

  &.is-active {
    color: var(--ds-text-primary);
    font-weight: 700;

    &::after {
      content: '';
      position: absolute;
      left: 0;
      right: 0;
      bottom: -1px;
      height: 2px;
      background: var(--ds-brand);
    }
  }
}

.rail-actions {
  display: flex;
  align-items: center;
  gap: 8px;
  padding-bottom: 9px;
  flex-shrink: 0;
}

.rail-icon-btn {
  width: 34px;
  height: 34px;
  padding: 0;
  flex-shrink: 0;
}

// =============== 广场帖子流 ===============
.chronicle-stage {
  display: flex;
  flex-direction: column;
  flex: 1;
  min-height: 0;
}

.chronicle-list,
.chronicle-loading {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  list-style: none;
  margin: 0;
  padding: 0 0 24px;
}

.chronicle-row {
  display: grid;
  grid-template-columns: 112px 148px minmax(0, 1fr) 76px;
  align-items: center;
  gap: 22px;
  padding: 18px 16px;
  border-bottom: 1px solid var(--ds-border-subtle);
  cursor: pointer;
  transition: background-color 150ms ease;

  &:hover {
    background: var(--ds-hover-bg);
  }

  &.is-skeleton {
    cursor: default;

    &:hover {
      background: transparent;
    }
  }
}

.row-cover {
  position: relative;
  display: grid;
  place-items: center;
  aspect-ratio: 16 / 9;
  overflow: hidden;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 4px;
  background: var(--ds-hover-bg);
  color: var(--ds-text-muted);

  img {
    position: absolute;
    inset: 0;
    width: 100%;
    height: 100%;
    object-fit: cover;
  }
}

.row-left {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding-right: 18px;
  border-right: 1px solid var(--ds-border-subtle);
  min-width: 0;
}

.cat-tag {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  font-size: 12.5px;
  font-weight: 600;
  color: var(--ds-text-primary);
  min-width: 0;
}

.cat-name {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.cat-bar-mark {
  display: inline-block;
  width: 2px;
  height: 12px;
  border-radius: 1px;
  flex-shrink: 0;

  &.tone-brand { background: var(--ds-brand); }
  &.tone-emerald { background: var(--ds-res-on); }
  &.tone-gold { background: var(--ds-folder-accent); }
  &.tone-muted { background: var(--ds-text-muted); }
}

.row-time {
  font-size: 11.5px;
  color: var(--ds-text-muted);
  white-space: nowrap;
}

.article-cover {
  display: block;
  width: min(100%, 960px);
  aspect-ratio: 16 / 9;
  object-fit: cover;
  border-radius: 4px;
}

.row-center {
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.row-title {
  margin: 0;
  font-size: 16px;
  font-weight: 600;
  line-height: 1.42;
  color: var(--ds-text-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.row-excerpt {
  margin: 0;
  font-size: 13px;
  line-height: 1.5;
  color: var(--ds-text-secondary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.row-sub {
  display: flex;
  align-items: center;
  gap: 10px;
  font-size: 12.5px;
  color: var(--ds-text-muted);
}

.author-link-inline {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 1px 4px 1px 0;
  border: none;
  border-radius: 4px;
  background: transparent;
  color: inherit;
  font: inherit;
  cursor: pointer;
  transition: color 140ms ease;

  &:hover {
    color: var(--ds-brand);

    .meta-author,
    strong {
      color: var(--ds-brand);
    }
  }
}

.mini-avatar {
  width: 18px;
  height: 18px;
  border-radius: 4px;
  object-fit: cover;
  flex-shrink: 0;
  background: var(--ds-bg-panel);

  &.is-md {
    width: 22px;
    height: 22px;
  }
}

.row-inline-cat,
.row-inline-time {
  display: none;
}

.row-right {
  display: flex;
  flex-direction: column;
  align-items: flex-end;
  gap: 2px;
}

.reply-num {
  font-size: 20px;
  font-weight: 600;
  line-height: 1.1;
  color: var(--ds-text-primary);

  &.is-zero {
    color: var(--ds-text-muted);
    font-weight: 500;
  }
}

.reply-unit {
  font-size: 10.5px;
  color: var(--ds-text-muted);
}

.chronicle-pager {
  display: flex;
  justify-content: flex-end;
  padding: 14px 4px 20px;
  border-top: 1px solid var(--ds-border-subtle);
  flex-shrink: 0;
}

.forum-state-box {
  flex: 1;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 10px;
  padding: 64px 20px;
  text-align: center;
  color: var(--ds-text-muted);
  font-size: 13px;

  h3 {
    margin: 0;
    font-size: 17px;
    font-weight: 700;
    color: var(--ds-text-primary);
  }

  p {
    margin: 0;
    max-width: 420px;
    line-height: 1.75;
  }

  &.is-error {
    color: var(--ds-error);
  }
}

// =============== 详情阅读画布与私读横幅 ===============
.editorial-scroll {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  padding-inline: 8px;
  scrollbar-width: none;
  -ms-overflow-style: none;

  &::-webkit-scrollbar {
    display: none;
  }
}

.editorial-container {
  width: clamp(min(100%, 600px), 84%, 1240px);
  margin: 0 auto;
  padding: 4px 0 88px;
}

.private-status-banner {
  display: flex;
  align-items: flex-start;
  gap: 12px;
  margin-bottom: 18px;
  padding: 12px 16px;
  border-radius: 4px;
  border-left: 3px solid var(--ds-border-default);
  background: var(--ds-bg-panel-elevated);

  &.is-pending {
    border-left-color: var(--ds-warning);
    background: var(--ds-warning-bg);
    color: var(--ds-warning);
  }

  &.is-rejected {
    border-left-color: var(--ds-error);
    background: var(--ds-error-bg);
    color: var(--ds-error);
  }

  &.is-hidden {
    border-left-color: var(--ds-text-muted);
    color: var(--ds-text-secondary);
  }
}

.private-status-icon {
  margin-top: 2px;
  flex-shrink: 0;
}

.private-status-text {
  flex: 1;
  min-width: 0;

  strong {
    display: block;
    font-size: 13.5px;
    font-weight: 600;
  }

  p {
    margin: 3px 0 0;
    font-size: 12.5px;
    line-height: 1.6;
  }
}

.private-status-actions {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  flex-shrink: 0;
}

.private-replies-note {
  padding: 18px 0;
  border-top: 1px solid var(--ds-border-subtle);
  font-size: 13px;
  color: var(--ds-text-muted);
}

// =============== 详情页右下角悬浮操作坞 ===============
.detail-floating-dock {
  position: absolute;
  right: max(18px, calc(var(--ds-page-padding-x) * 0.65));
  bottom: 24px;
  z-index: 20;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 8px;
}

.floating-icon-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 38px;
  height: 38px;
  padding: 0;
  border-radius: 4px;
  border: 1px solid var(--ds-border-default);
  background: var(--ds-bg-panel-elevated);
  color: var(--ds-text-secondary);
  cursor: pointer;
  transition: background-color 150ms ease, border-color 150ms ease, color 150ms ease, transform 150ms ease;

  &:hover:not(:disabled) {
    border-color: transparent;
    background: var(--ds-bg-panel);
    color: var(--ds-text-primary);
    transform: translateY(-1px);
  }

  &.is-danger:hover:not(:disabled) {
    color: var(--ds-error);
    background: var(--ds-error-bg);
  }

  &:disabled {
    opacity: 0.55;
    cursor: not-allowed;
  }

  &.is-spinning svg {
    animation: forum-spin 0.9s linear infinite;
  }
}

@keyframes forum-spin {
  to {
    transform: rotate(360deg);
  }
}

.float-btn-enter-active,
.float-btn-leave-active {
  transition: opacity 180ms ease, transform 180ms cubic-bezier(0.22, 1, 0.36, 1);
}

.float-btn-enter-from,
.float-btn-leave-to {
  opacity: 0;
  transform: translateY(6px);
}

.editorial-loading {
  display: flex;
  flex-direction: column;
  gap: 14px;
  padding: 12px 0;
}

.editorial-article {
  padding-bottom: 28px;
}

.article-category {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-bottom: 10px;
  font-size: 12px;
  font-weight: 600;
  color: var(--ds-text-secondary);
}

.article-header {
  padding-bottom: 10px;
  border-bottom: 1px solid var(--ds-border-subtle);

  .article-cover {
    margin-bottom: 18px;
  }
}

// 阅读栏与回复区共享滚动容器，淡入时正文不重排。
.reading-bar-slot {
  position: sticky;
  top: 0;
  z-index: 5;
  height: 0;
  margin-bottom: 20px;
}

.reading-bar {
  display: flex;
  align-items: center;
  gap: 14px;
  height: 46px;
  padding-inline: 16px 8px;
  border: 1px solid var(--ds-border-default);
  border-radius: 6px;
  background: var(--ds-bg-panel-elevated);
  box-shadow: inset 0 1px rgb(255 255 255 / 8%), 0 4px 12px rgb(0 0 0 / 10%);

  .cat-bar-mark {
    width: 14px;
    height: 14px;
    border-radius: 0;
    mask-image: repeating-linear-gradient(to right, black 0 2px, transparent 2px 6px);
    transform: skewX(-30deg);
  }

  @supports (backdrop-filter: blur(1px)) {
    background: color-mix(in srgb, var(--ds-bg-panel-elevated) 78%, transparent);
    backdrop-filter: blur(18px) saturate(125%);
  }
}

.reading-title,
.reading-author-btn {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.reading-title {
  min-width: 0;
  font-weight: 600;
  font-size: 16px;
  color: var(--ds-text-primary);
}

.reading-author-btn {
  flex: none;
  max-width: 22%;
  border: none;
  background: transparent;
  padding: 2px 4px;
  font: inherit;
  font-size: 12px;
  color: var(--ds-text-secondary);
  cursor: pointer;

  &:hover {
    color: var(--ds-brand);
  }
}

.reading-replies {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  flex: none;
  min-height: 30px;
  padding-inline: 8px;
  border: none;
  border-radius: 4px;
  background: transparent;
  font: inherit;
  font-size: 13px;
  color: var(--ds-text-secondary);
  cursor: pointer;

  &:hover {
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }

  &:focus-visible {
    outline: 2px solid var(--ds-brand);
  }
}

.reading-bar-enter-active,
.reading-bar-leave-active {
  transition: opacity 160ms ease-out, transform 160ms ease-out;
}

.reading-bar-enter-from,
.reading-bar-leave-to {
  opacity: 0;
  transform: translateY(-4px);
}

@media (prefers-reduced-motion: reduce) {
  .reading-bar-enter-active,
  .reading-bar-leave-active {
    transition: none;
  }
}

.article-title {
  margin: 0 0 8px;
  font-size: clamp(24px, 2vw, 32px);
  font-weight: 700;
  line-height: 1.35;
  text-wrap: balance;
  color: var(--ds-text-primary);
  word-break: break-word;
}

.article-meta {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 10px;
  font-size: 12.5px;
  color: var(--ds-text-muted);
}

.article-meta-right {
  margin-left: auto;
  display: inline-flex;
  align-items: center;
  gap: 4px;
}

.meta-action-btn {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 28px;
  padding: 0 8px;
  border: none;
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-secondary);
  font: inherit;
  font-size: 12.5px;
  cursor: pointer;
  transition: background-color 140ms ease, color 140ms ease;

  &:hover {
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }

  &.is-danger:hover {
    background: var(--ds-error-bg);
    color: var(--ds-error);
  }
}

.meta-author {
  color: var(--ds-text-secondary);
  font-weight: 500;
}

.meta-sep {
  opacity: 0.4;
}

.article-body {
  min-width: 0;
}

// =============== 回复流与回复写作区 ===============
.editorial-replies,
.editorial-composer {
  padding-top: 22px;
  border-top: 1px solid var(--ds-border-default);
}

.editorial-replies h2 {
  scroll-margin-top: 58px;

  &:focus-visible {
    outline: 1px solid var(--ds-brand);
    outline-offset: 4px;
  }
}

.editorial-composer {
  margin-top: 22px;
}

.section-rule-head {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 12px;
  margin-bottom: 14px;

  h2 {
    margin: 0;
    font-size: 14.5px;
    font-weight: 700;
    color: var(--ds-text-primary);
  }
}

.section-count {
  font-size: 14px;
  font-weight: 600;
  color: var(--ds-text-muted);
}

.replies-hint {
  padding: 24px 0;
  font-size: 13px;
  color: var(--ds-text-muted);
}

.reply-stream {
  list-style: none;
  margin: 0;
  padding: 0;
}

.reply-entry {
  padding: 16px 0;
  border-bottom: 1px solid var(--ds-border-subtle);

  &.is-review-target {
    outline: 1px solid var(--ds-brand);
    outline-offset: 4px;
  }

  &:last-child {
    border-bottom: none;
  }
}

.reply-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  margin-bottom: 8px;
}

.reply-author {
  display: flex;
  align-items: center;
  gap: 10px;
  font-size: 13px;

  strong {
    color: var(--ds-text-primary);
    font-weight: 600;
  }
}

.reply-time {
  font-size: 11.5px;
  color: var(--ds-text-muted);
}

.reply-report-btn {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  border: none;
  background: transparent;
  color: var(--ds-text-muted);
  font-size: 12px;
  cursor: pointer;
  padding: 2px 6px;
  border-radius: 3px;
  opacity: 0.72;
  transition: opacity 140ms ease, color 140ms ease, background-color 140ms ease;

  &:hover {
    opacity: 1;
    color: var(--ds-error);
    background: var(--ds-error-bg);
  }
}

.composer-error {
  font-size: 12px;
  color: var(--ds-error);
}

.detail-delete-body {
  font-size: 13.5px;
  line-height: 1.65;

  p {
    margin: 0;
  }
}

.detail-delete-note {
  margin-top: 8px !important;
  font-size: 12.5px;
  color: var(--ds-text-muted);
}

.detail-delete-footer {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
}

// =============== 窄窗自适应 ===============
@media (max-width: 1080px) {
  .editorial-scroll {
    padding-right: 54px;
  }
}

@media (max-width: 760px) {
  .reading-author-btn {
    display: none;
  }

  .reading-bar {
    gap: 8px;
    padding-inline-start: 12px;
  }

  .editorial-scroll {
    padding-inline: 0;
    padding-right: 48px;
  }

  .detail-floating-dock {
    right: 12px;
    bottom: 16px;
  }

  .floating-icon-btn {
    width: 34px;
    height: 34px;
  }

  .forum-command-rail {
    flex-wrap: wrap;
    align-items: center;
  }

  .category-tabs {
    gap: 16px;
  }

  .chronicle-row {
    grid-template-columns: 80px minmax(0, 1fr) 56px;
    gap: 14px;
    padding: 15px 10px;
  }

  .row-left {
    display: none;
  }

  .row-inline-cat {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    color: var(--ds-text-secondary);
    font-weight: 500;
  }

  .row-inline-time {
    display: inline;
  }

  .article-title {
    font-size: 20px;
  }
}
</style>

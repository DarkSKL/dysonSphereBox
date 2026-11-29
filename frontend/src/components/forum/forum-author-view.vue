<script setup lang="ts">
import {
  ArrowLeft,
  Calendar,
  Camera,
  FileText,
  MessageSquare,
  Package,
  PenSquare,
  RotateCcw,
  Search,
  X,
} from '@lucide/vue'
import {useMessage} from 'naive-ui'
import {computed, onDeactivated, ref, watch} from 'vue'
import ForumBannerCropperModal from './forum-banner-cropper-modal.vue'
import ForumSelfStudioFeed from './forum-self-studio-feed.vue'
import ForumStudioChart from './forum-studio-chart.vue'
import {defaultAvatarUrl, resolveAvatarUrl} from '../../pages/services/account'
import {serverAddressReady, serverEffectiveAddress} from '../../pages/services/server'
import {buildForumAuthorBannerUrl, buildForumMediaUrl} from '../../services/forum'
import type {
  ForumAuthorProfile,
  ForumLocalDraftSummary,
  ForumMyOverview,
  ForumMyPostFilterStatus,
  ForumMyPostSummary,
  ForumPostResourceKind,
  ForumPostSummary,
} from '../../types/forum'
import type {ForumAuthorSort, ForumMySection} from '../../composables/forum/useForumState'

// =============== 社区论坛作者主页（知乎风格双栏） ===============
// 说明：顶部展示作者名片横幅与方形圆角头像，下方 7:3 布局呈现帖子流与右侧创作成就/本人创作管理仪表卡。
// 交互：访问他人主页展示公开帖子流（搜索与排序）；访问本人主页左栏直接承接全状态帖子管理与本地草稿箱，右侧图表点击即联动作筛选。
// 边界：头像加载失败自动回退盒子默认头像；封面缺失或加载失败时不占位，保持纯文本行清爽对齐。

const props = defineProps<{
  readonly profile: ForumAuthorProfile | null
  readonly profileLoading: boolean
  readonly profileError: string
  readonly posts: ForumPostSummary[]
  readonly postsTotal: number
  readonly postsPage: number
  readonly postsPageSize: number
  readonly postsLoading: boolean
  readonly postsError: string
  readonly search: string
  readonly sort: ForumAuthorSort
  readonly isSelf: boolean
  readonly overview: ForumMyOverview | null
  readonly mySection: ForumMySection
  readonly myStatus: ForumMyPostFilterStatus
  readonly mySearch: string
  readonly myPosts: ForumMyPostSummary[]
  readonly myPostsTotal: number
  readonly myPostsPage: number
  readonly myPostsPageSize: number
  readonly myPostsLoading: boolean
  readonly myPostsError: string
  readonly deletingPostId: number
  readonly localDrafts: ForumLocalDraftSummary[]
  readonly localDraftsLoading: boolean
  readonly backLabel: string
  readonly bannerUploading?: boolean
}>()

const emit = defineEmits<{
  (event: 'back'): void
  (event: 'retry-profile'): void
  (event: 'retry-posts'): void
  (event: 'update:search', value: string): void
  (event: 'update:sort', value: ForumAuthorSort): void
  (event: 'change-page', page: number): void
  (event: 'open-post', postId: number): void
  (event: 'update:my-section', section: ForumMySection): void
  (event: 'update:my-status', status: ForumMyPostFilterStatus): void
  (event: 'update:my-search', keyword: string): void
  (event: 'change-my-page', page: number): void
  (event: 'refresh-self'): void
  (event: 'open-my-post', item: ForumMyPostSummary): void
  (event: 'edit-post', postId: number): void
  (event: 'delete-post', postId: number): void
  (event: 'open-draft', draftId: number): void
  (event: 'delete-draft', draftId: number): void
  (event: 'select-studio-filter', status: ForumMyPostFilterStatus, section: ForumMySection): void
  (event: 'open-compose'): void
  (event: 'upload-banner', payload: {fileName: string; contentBase64: string; done: (ok: boolean) => void}): void
  (event: 'delete-banner'): void
}>()

const message = useMessage()
const avatarFailed = ref(false)
const bannerFailed = ref(false)
const bannerDragOver = ref(false)
const bannerPickerRef = ref<HTMLInputElement>()
const bannerCropperOpen = ref(false)
const pendingBannerFile = ref<File | null>(null)
const failedCovers = ref<Record<number, boolean>>({})
const acceptedBannerTypes = ['image/jpeg', 'image/png', 'image/webp', 'image/gif', 'image/bmp']

watch(() => props.profile?.avatar, () => {
  avatarFailed.value = false
})

watch(() => props.profile?.banner, () => {
  bannerFailed.value = false
})

watch(() => [props.profile?.authorId, props.isSelf] as const, () => {
  bannerCropperOpen.value = false
  pendingBannerFile.value = null
  bannerDragOver.value = false
})

watch(() => props.posts, () => {
  failedCovers.value = {}
})

const resolvedAvatar = computed(() => {
  if (avatarFailed.value || !props.profile?.avatar) return defaultAvatarUrl
  return resolveAvatarUrl(props.profile.avatar, serverEffectiveAddress.value, serverAddressReady.value) || defaultAvatarUrl
})

const hasCustomBanner = computed(() => Boolean(props.profile?.banner?.trim()))

const resolvedBannerUrl = computed(() => {
  if (bannerFailed.value || !props.profile?.authorId || !props.profile?.banner?.trim()) return ''
  return buildForumAuthorBannerUrl(props.profile.authorId, props.profile.banner)
})

// =============== 个人主页封面选择与拖放裁剪 ===============
// 说明：本人主页支持点击按钮选图或直接拖拽图片到横幅区，进入 5:1 裁剪弹窗确认后上传。
function openBannerPicker(): void {
  if (!props.isSelf || props.bannerUploading) return
  bannerPickerRef.value?.click()
}

function openBannerCropper(file: File): void {
  if (!props.isSelf || props.bannerUploading) return
  if (!acceptedBannerTypes.includes(file.type)) {
    message.warning('请选择 JPEG、PNG、WebP、GIF 或 BMP 格式的封面图片')
    return
  }
  pendingBannerFile.value = file
  bannerCropperOpen.value = true
}

function handleBannerFileSelect(event: Event): void {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (file) openBannerCropper(file)
}

function handleBannerDragOver(event: DragEvent): void {
  if (!props.isSelf || props.bannerUploading) return
  const transfer = event.dataTransfer
  if (!transfer?.types.includes('Files')) return
  bannerDragOver.value = true
  transfer.dropEffect = 'copy'
}

function handleBannerDragLeave(event: DragEvent): void {
  if (
    event.currentTarget instanceof Element
    && event.relatedTarget instanceof Node
    && event.currentTarget.contains(event.relatedTarget)
  ) {
    return
  }
  bannerDragOver.value = false
}

onDeactivated(() => {
  bannerDragOver.value = false
  if (!props.bannerUploading) {
    bannerCropperOpen.value = false
    pendingBannerFile.value = null
  }
})

function handleBannerDrop(event: DragEvent): void {
  bannerDragOver.value = false
  if (!props.isSelf || props.bannerUploading) return
  const files = event.dataTransfer?.files
  if (!files?.length) return
  if (files.length !== 1) {
    message.warning('请一次拖入一张封面图片')
    return
  }
  openBannerCropper(files[0])
}

function handleBannerCropConfirm(payload: {fileName: string; contentBase64: string}): void {
  emit('upload-banner', {
    ...payload,
    done: (ok) => {
      if (ok) {
        bannerCropperOpen.value = false
        pendingBannerFile.value = null
      }
    },
  })
}

function formatJoinDate(raw?: string): string {
  if (!raw) return ''
  const date = new Date(raw)
  if (Number.isNaN(date.getTime())) return ''
  return `${date.getFullYear()} 年 ${date.getMonth() + 1} 月加入`
}

function formatPostDate(raw?: string): string {
  if (!raw) return '—'
  const date = new Date(raw)
  if (Number.isNaN(date.getTime())) return raw
  const now = new Date()
  const pad = (n: number) => String(n).padStart(2, '0')
  if (date.toDateString() === now.toDateString()) {
    return `今天 ${pad(date.getHours())}:${pad(date.getMinutes())}`
  }
  if (date.getFullYear() === now.getFullYear()) {
    return `${pad(date.getMonth() + 1)}-${pad(date.getDate())}`
  }
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}`
}

const resourceKindText: Record<ForumPostResourceKind, string> = {
  blueprint: '蓝图',
  save: '存档',
  mod: '模组',
  video: '视频',
}

function formatResourceSummary(types?: ForumPostResourceKind[]): string {
  if (!types?.length) return ''
  const labels = types.map((item) => resourceKindText[item]).filter(Boolean)
  return labels.length ? `附带${labels.join('、')}` : ''
}

function handleCoverError(postId: number): void {
  failedCovers.value = {...failedCovers.value, [postId]: true}
}

function onSearchInput(event: Event): void {
  const target = event.target as HTMLInputElement
  emit('update:search', target.value)
}
</script>

<template>
  <!-- ~ 作者主页滚动舞台 -->
  <!-- * 说明：顶部整宽作者资料卡 + 下方 7:3 非对称主列表与侧边栏，无帖子分类切换 -->
  <!-- * 交互：行内搜索防抖筛选标题与正文，排序按钮切换「最新」与「最多回复」，点击帖子进入阅读详情 -->
  <!-- * 边界：作者不存在时呈现柔和错误态与返回入口；本人主页额外呈现创作管理快捷卡 -->
  <div class="author-scroll">
    <div class="author-shell">
      <div class="author-crumb">
        <button type="button" class="crumb-back" @click="emit('back')">
          <ArrowLeft :size="15" />
          <span>{{ backLabel }}</span>
        </button>
      </div>

      <!-- 资料加载失败 -->
      <div v-if="profileError && !profile" class="author-card author-state-card">
        <p class="state-title">无法访问该作者主页</p>
        <p class="state-desc">{{ profileError }}</p>
        <div class="state-actions">
          <n-button size="small" secondary @click="emit('retry-profile')">重试</n-button>
          <n-button size="small" @click="emit('back')">{{ backLabel }}</n-button>
        </div>
      </div>

      <!-- 资料骨架屏 -->
      <div v-else-if="profileLoading && !profile" class="author-card profile-card">
        <div class="profile-banner" />
        <div class="profile-body">
          <div class="profile-avatar-box">
            <n-skeleton width="100%" height="100%" />
          </div>
          <div class="profile-main">
            <n-skeleton width="180px" height="26px" />
            <n-skeleton width="120px" height="14px" style="margin-top: 10px;" />
          </div>
        </div>
      </div>

      <!-- 主内容 -->
      <template v-else-if="profile">
        <!-- ~ 顶部整宽作者名片卡 -->
        <header class="author-card profile-card">
          <div
            class="profile-banner"
            :class="{
              'has-image': Boolean(resolvedBannerUrl),
              'is-editable': isSelf,
              'is-drag-over': bannerDragOver,
            }"
            @dragover.prevent.stop="handleBannerDragOver"
            @dragleave="handleBannerDragLeave"
            @drop.prevent.stop="handleBannerDrop"
          >
            <img
              v-if="resolvedBannerUrl"
              :key="resolvedBannerUrl"
              class="profile-banner-img"
              :src="resolvedBannerUrl"
              :alt="`${profile.nickName || '戴森球玩家'}的主页封面`"
              draggable="false"
              @error="bannerFailed = true"
            />
            <div v-if="resolvedBannerUrl" class="profile-banner-scrim" aria-hidden="true" />

            <input
              v-if="isSelf"
              ref="bannerPickerRef"
              type="file"
              :accept="acceptedBannerTypes.join(',')"
              hidden
              @change="handleBannerFileSelect"
            />

            <div v-if="isSelf && bannerDragOver" class="profile-banner-drop-hint" aria-hidden="true">
              <span>松开以裁剪个人主页封面</span>
            </div>

            <div v-if="isSelf" class="profile-banner-tools">
              <button
                type="button"
                class="banner-tool-btn"
                :class="{'over-image': Boolean(resolvedBannerUrl)}"
                :disabled="bannerUploading"
                @click="openBannerPicker"
              >
                <Camera :size="14" aria-hidden="true" />
                <span>{{ bannerUploading ? '保存中…' : hasCustomBanner ? '更换封面' : '上传封面' }}</span>
              </button>

              <n-popconfirm
                v-if="hasCustomBanner"
                positive-text="恢复默认"
                negative-text="取消"
                @positive-click="emit('delete-banner')"
              >
                <template #trigger>
                  <button
                    type="button"
                    class="banner-tool-btn"
                    :class="{'over-image': Boolean(resolvedBannerUrl)}"
                    :disabled="bannerUploading"
                  >
                    <RotateCcw :size="13" aria-hidden="true" />
                    <span>恢复默认</span>
                  </button>
                </template>
                确定移除当前自定义封面并恢复默认背景吗？
              </n-popconfirm>
            </div>
          </div>
          <div class="profile-body">
            <div class="profile-avatar-box">
              <img
                :src="resolvedAvatar"
                :alt="profile.nickName"
                @error="avatarFailed = true"
              />
            </div>

            <div class="profile-main">
              <div class="profile-name-row">
                <h1 class="profile-name">{{ profile.nickName || '戴森球玩家' }}</h1>
                <span v-if="isSelf" class="self-badge">我的主页</span>
              </div>
              <div class="profile-meta">
                <span v-if="formatJoinDate(profile.joinedAt)" class="meta-item">
                  <Calendar :size="13" aria-hidden="true" />
                  <span>{{ formatJoinDate(profile.joinedAt) }}</span>
                </span>
                <span class="meta-item">
                  <span>共发布 {{ profile.stats.postCount }} 篇帖子</span>
                </span>
              </div>
            </div>

            <div v-if="isSelf" class="profile-actions">
              <n-button type="primary" @click="emit('open-compose')">
                <template #icon><PenSquare :size="15" /></template>
                发布帖子
              </n-button>
            </div>
          </div>
        </header>

        <!-- ~ 下方 7:3 双栏内容区 -->
        <div class="author-columns">
          <!-- 左栏：本人主页承接全状态帖子管理与草稿箱；访客视角展示该作者公开帖子流 -->
          <ForumSelfStudioFeed
            v-if="isSelf"
            class="author-card feed-card"
            :section="mySection"
            :status="myStatus"
            :search="mySearch"
            :posts="myPosts"
            :posts-total="myPostsTotal"
            :posts-page="myPostsPage"
            :posts-page-size="myPostsPageSize"
            :posts-loading="myPostsLoading"
            :posts-error="myPostsError"
            :overview="overview"
            :deleting-post-id="deletingPostId"
            :local-drafts="localDrafts"
            :local-drafts-loading="localDraftsLoading"
            @update:section="emit('update:my-section', $event)"
            @update:status="emit('update:my-status', $event)"
            @update:search="emit('update:my-search', $event)"
            @change-page="emit('change-my-page', $event)"
            @refresh="emit('refresh-self')"
            @open-compose="emit('open-compose')"
            @open-post="emit('open-my-post', $event)"
            @edit-post="emit('edit-post', $event)"
            @delete-post="emit('delete-post', $event)"
            @open-draft="emit('open-draft', $event)"
            @delete-draft="emit('delete-draft', $event)"
          />

          <section v-else class="author-card feed-card" aria-label="作者帖子列表">
            <div class="feed-header">
              <div class="feed-title-group">
                <h2>发布的帖子</h2>
                <span class="feed-count">{{ postsTotal }}</span>
              </div>

              <div class="feed-controls">
                <div class="search-pill">
                  <Search :size="14" class="search-icon" aria-hidden="true" />
                  <input
                    :value="search"
                    type="text"
                    maxlength="120"
                    placeholder="搜索帖子标题或正文…"
                    aria-label="搜索作者帖子"
                    @input="onSearchInput"
                  />
                  <button
                    v-if="search"
                    type="button"
                    class="search-clear"
                    aria-label="清空搜索"
                    @click="emit('update:search', '')"
                  >
                    <X :size="13" />
                  </button>
                </div>

                <div class="sort-switch" role="group" aria-label="排序方式">
                  <button
                    type="button"
                    class="sort-btn"
                    :class="{'is-active': sort === 'latest'}"
                    @click="emit('update:sort', 'latest')"
                  >
                    最新
                  </button>
                  <button
                    type="button"
                    class="sort-btn"
                    :class="{'is-active': sort === 'replies'}"
                    @click="emit('update:sort', 'replies')"
                  >
                    最多回复
                  </button>
                </div>
              </div>
            </div>

            <!-- 列表状态 -->
            <div v-if="postsError" class="feed-state">
              <p class="state-desc">{{ postsError }}</p>
              <n-button size="small" secondary @click="emit('retry-posts')">重新加载</n-button>
            </div>

            <div v-else-if="postsLoading && posts.length === 0" class="feed-skeletons">
              <div v-for="i in 4" :key="i" class="feed-skeleton-row">
                <n-skeleton width="62%" height="20px" />
                <n-skeleton text :repeat="2" style="margin-top: 10px;" />
                <n-skeleton width="32%" height="13px" style="margin-top: 10px;" />
              </div>
            </div>

            <div v-else-if="posts.length === 0" class="feed-state">
              <template v-if="search.trim()">
                <p class="state-title">没有找到与「{{ search.trim() }}」相关的帖子</p>
                <p class="state-desc">换个关键词试试，或查看该作者的全部公开内容。</p>
                <n-button size="small" secondary @click="emit('update:search', '')">清空搜索</n-button>
              </template>
              <template v-else>
                <p class="state-title">该作者还没有发布公开帖子</p>
              </template>
            </div>

            <ul v-else class="feed-list">
              <li
                v-for="item in posts"
                :key="item.id"
                class="feed-item"
                tabindex="0"
                @click="emit('open-post', item.id)"
                @keydown.enter.prevent="emit('open-post', item.id)"
              >
                <h3 class="item-title">{{ item.title }}</h3>

                <div class="item-content" :class="{'has-cover': Boolean(item.coverResourceId && !failedCovers[item.id])}">
                  <div v-if="item.coverResourceId && !failedCovers[item.id]" class="item-cover">
                    <img
                      :src="buildForumMediaUrl(item.coverResourceId)"
                      alt=""
                      loading="lazy"
                      @error="handleCoverError(item.id)"
                    />
                  </div>
                  <p v-if="item.excerpt" class="item-excerpt">{{ item.excerpt }}</p>
                </div>

                <div class="item-meta">
                  <span>{{ item.category?.name || '未分类' }}</span>
                  <span class="meta-dot" aria-hidden="true">·</span>
                  <time>{{ formatPostDate(item.createdAt) }}</time>
                  <span class="meta-dot" aria-hidden="true">·</span>
                  <span class="meta-replies">
                    <MessageSquare :size="13" aria-hidden="true" />
                    <span>{{ item.replyCount }} 条回复</span>
                  </span>
                  <template v-if="formatResourceSummary(item.resourceTypes)">
                    <span class="meta-dot" aria-hidden="true">·</span>
                    <span class="meta-resources">{{ formatResourceSummary(item.resourceTypes) }}</span>
                  </template>
                </div>
              </li>
            </ul>

            <footer v-if="postsTotal > postsPageSize" class="feed-pager">
              <n-pagination
                :page="postsPage"
                :page-size="postsPageSize"
                :item-count="postsTotal"
                @update:page="emit('change-page', $event)"
              />
            </footer>
          </section>

          <!-- 右栏：创作成就 + 本人创作管理卡 -->
          <aside class="author-aside">
            <section class="author-card side-card" aria-label="创作成就">
              <h3 class="side-heading">创作成就</h3>
              <ul class="achievement-list">
                <li>
                  <FileText :size="15" class="ach-icon" aria-hidden="true" />
                  <span class="ach-label">公开发布</span>
                  <strong class="ach-val type-display">{{ profile.stats.postCount }} 篇</strong>
                </li>
                <li>
                  <MessageSquare :size="15" class="ach-icon" aria-hidden="true" />
                  <span class="ach-label">参与讨论</span>
                  <strong class="ach-val type-display">{{ profile.stats.replyCount }} 条</strong>
                </li>
                <li>
                  <Package :size="15" class="ach-icon" aria-hidden="true" />
                  <span class="ach-label">分享资源</span>
                  <strong class="ach-val type-display">{{ profile.stats.resourceCount }} 份</strong>
                </li>
              </ul>
            </section>

            <section v-if="isSelf" class="author-card side-card" aria-label="创作管理">
              <ForumStudioChart
                :overview="overview"
                :local-drafts-count="localDrafts.length"
                :active-section="mySection"
                :active-status="myStatus"
                @select-filter="(status, section) => emit('select-studio-filter', status, section)"
              />
            </section>
          </aside>
        </div>
      </template>
    </div>

    <ForumBannerCropperModal
      v-if="isSelf"
      v-model:show="bannerCropperOpen"
      :file="pendingBannerFile"
      :uploading="Boolean(bannerUploading)"
      @reselect="pendingBannerFile = $event"
      @confirm="handleBannerCropConfirm"
    />
  </div>
</template>

<style scoped lang="scss">
.author-scroll {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  padding: 6px 0 36px;
}

.author-shell {
  width: 100%;
  max-width: 1020px;
  margin: 0 auto;
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.author-crumb {
  display: flex;
  align-items: center;
}

.crumb-back {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 4px 8px 4px 4px;
  border: none;
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-secondary);
  font: inherit;
  font-size: 13px;
  cursor: pointer;
  transition: background-color 140ms ease, color 140ms ease;

  &:hover {
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }
}

.author-card {
  border-radius: 4px;
  border: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-panel-elevated);
  box-shadow: 0 1px 3px rgba(0, 0, 0, 0.04);
}

.author-state-card {
  padding: 42px 24px;
  text-align: center;
}

// =============== 顶部知乎风格个人资料卡 ===============
.profile-card {
  overflow: hidden;
}

.profile-banner {
  position: relative;
  height: 184px;
  overflow: hidden;
  background:
    radial-gradient(ellipse 75% 110% at 82% 20%, var(--ds-active-bg), transparent 72%),
    linear-gradient(125deg, var(--ds-bg-panel) 0%, var(--ds-hover-bg) 52%, var(--ds-active-bg) 100%);
  border-bottom: 1px solid var(--ds-border-subtle);

  &.is-drag-over::after {
    content: '';
    position: absolute;
    inset: 6px;
    z-index: 3;
    border: 1.5px dashed var(--ds-brand);
    border-radius: 4px;
    pointer-events: none;
  }
}

.profile-banner-img {
  position: absolute;
  inset: 0;
  width: 100%;
  height: 100%;
  object-fit: cover;
  object-position: center;
  display: block;
}

.profile-banner-scrim {
  position: absolute;
  inset: 0;
  z-index: 1;
  background:
    linear-gradient(to bottom, rgba(8, 12, 20, 0.24) 0%, transparent 38%),
    linear-gradient(to top, rgba(8, 12, 20, 0.3) 0%, transparent 46%);
  pointer-events: none;
}

.profile-banner-drop-hint {
  position: absolute;
  inset: 0;
  z-index: 3;
  display: flex;
  align-items: center;
  justify-content: center;
  background: var(--ds-overlay-bg);
  pointer-events: none;

  span {
    padding: 6px 14px;
    border-radius: 4px;
    border: 1px solid var(--ds-brand);
    background: var(--ds-bg-panel-elevated);
    color: var(--ds-text-primary);
    font-size: 13px;
    font-weight: 600;
  }
}

.profile-banner-tools {
  position: absolute;
  top: 12px;
  right: 14px;
  z-index: 2;
  display: inline-flex;
  align-items: center;
  gap: 8px;
}

.banner-tool-btn {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 30px;
  padding: 0 11px;
  border: 1px solid var(--ds-border-default);
  border-radius: 4px;
  background: var(--ds-bg-panel-elevated);
  color: var(--ds-text-secondary);
  font: inherit;
  font-size: 12px;
  font-weight: 500;
  cursor: pointer;
  transition: background-color 140ms ease, border-color 140ms ease, color 140ms ease;

  &:hover:enabled {
    border-color: var(--ds-border-strong);
    background: var(--ds-bg-panel);
    color: var(--ds-text-primary);
  }

  &.over-image {
    border-color: rgba(255, 255, 255, 0.24);
    background: rgba(12, 16, 24, 0.62);
    color: #f8fafc;
    backdrop-filter: blur(8px);

    &:hover:enabled {
      border-color: rgba(255, 255, 255, 0.42);
      background: rgba(12, 16, 24, 0.82);
      color: #ffffff;
    }
  }

  &:disabled {
    opacity: 0.6;
    cursor: default;
  }
}

.profile-body {
  display: flex;
  align-items: flex-end;
  gap: 20px;
  padding: 0 24px 20px;
}

.profile-avatar-box {
  position: relative;
  z-index: 2;
  width: 118px;
  height: 118px;
  margin-top: -50px;
  border-radius: 8px;
  border: 4px solid var(--ds-bg-panel-elevated);
  background: var(--ds-bg-panel);
  overflow: hidden;
  flex-shrink: 0;
  box-shadow: 0 2px 8px rgba(0, 0, 0, 0.08);

  img {
    width: 100%;
    height: 100%;
    object-fit: cover;
    display: block;
  }
}

.profile-main {
  flex: 1;
  min-width: 0;
  padding-top: 12px;
}

.profile-name-row {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 10px;
}

.profile-name {
  margin: 0;
  font-size: 24px;
  font-weight: 700;
  line-height: 1.25;
  color: var(--ds-text-primary);
}

.self-badge {
  display: inline-flex;
  align-items: center;
  height: 22px;
  padding: 0 8px;
  border-radius: 3px;
  background: var(--ds-active-bg);
  color: var(--ds-text-secondary);
  font-size: 12px;
}

.profile-meta {
  margin-top: 8px;
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 16px;
  font-size: 13px;
  color: var(--ds-text-muted);
}

.meta-item {
  display: inline-flex;
  align-items: center;
  gap: 5px;
}

.profile-actions {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-shrink: 0;
  padding-top: 12px;
}

// =============== 7:3 双栏结构 ===============
.author-columns {
  display: grid;
  grid-template-columns: minmax(0, 1fr) 288px;
  align-items: start;
  gap: 12px;
}

.feed-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 12px;
  padding: 14px 22px;
  border-bottom: 1px solid var(--ds-border-subtle);
}

.feed-title-group {
  display: inline-flex;
  align-items: baseline;
  gap: 8px;

  h2 {
    margin: 0;
    font-size: 15.5px;
    font-weight: 700;
    color: var(--ds-text-primary);
  }
}

.feed-count {
  font-size: 13px;
  color: var(--ds-text-muted);
}

.feed-controls {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 10px;
}

.search-pill {
  position: relative;
  display: inline-flex;
  align-items: center;
  width: 220px;
  height: 32px;
  padding: 0 10px;
  border-radius: 999px;
  border: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-panel);
  transition: border-color 140ms ease, background-color 140ms ease;

  &:focus-within {
    border-color: var(--ds-brand);
    background: var(--ds-bg-panel-elevated);
  }

  input {
    flex: 1;
    min-width: 0;
    border: none;
    outline: none;
    background: transparent;
    color: var(--ds-text-primary);
    font: inherit;
    font-size: 13px;
    padding: 0 6px;

    &::placeholder {
      color: var(--ds-text-muted);
    }
  }
}

.search-icon {
  color: var(--ds-text-muted);
  flex-shrink: 0;
}

.search-clear {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 18px;
  height: 18px;
  border: none;
  border-radius: 50%;
  background: transparent;
  color: var(--ds-text-muted);
  cursor: pointer;

  &:hover {
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }
}

.sort-switch {
  display: inline-flex;
  align-items: center;
  gap: 2px;
  padding: 2px;
  border-radius: 4px;
  background: var(--ds-bg-panel);
}

.sort-btn {
  height: 26px;
  padding: 0 10px;
  border: none;
  border-radius: 3px;
  background: transparent;
  color: var(--ds-text-muted);
  font: inherit;
  font-size: 12.5px;
  cursor: pointer;
  transition: background-color 140ms ease, color 140ms ease;

  &:hover {
    color: var(--ds-text-primary);
  }

  &.is-active {
    background: var(--ds-bg-panel-elevated);
    color: var(--ds-text-primary);
    font-weight: 600;
    box-shadow: 0 1px 2px rgba(0, 0, 0, 0.05);
  }
}

// =============== 知乎式帖子列表行 ===============
.feed-list {
  list-style: none;
  margin: 0;
  padding: 0;
}

.feed-item {
  padding: 18px 22px;
  border-bottom: 1px solid var(--ds-border-subtle);
  cursor: pointer;
  transition: background-color 140ms ease;

  &:last-child {
    border-bottom: none;
  }

  &:hover {
    background: var(--ds-hover-bg);

    .item-title {
      color: var(--ds-brand);
    }
  }
}

.item-title {
  margin: 0;
  font-size: 17px;
  font-weight: 700;
  line-height: 1.45;
  color: var(--ds-text-primary);
  transition: color 140ms ease;
}

.item-content {
  margin-top: 10px;

  &.has-cover {
    display: flex;
    align-items: flex-start;
    gap: 16px;
  }
}

.item-cover {
  width: 172px;
  aspect-ratio: 16 / 9;
  border-radius: 4px;
  overflow: hidden;
  background: var(--ds-bg-panel);
  flex-shrink: 0;

  img {
    width: 100%;
    height: 100%;
    object-fit: cover;
    display: block;
  }
}

.item-excerpt {
  margin: 0;
  flex: 1;
  min-width: 0;
  font-size: 14.5px;
  line-height: 1.7;
  color: var(--ds-text-secondary);
  display: -webkit-box;
  -webkit-line-clamp: 3;
  -webkit-box-orient: vertical;
  overflow: hidden;
}

.item-meta {
  margin-top: 12px;
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
  font-size: 13px;
  color: var(--ds-text-muted);
}

.meta-dot {
  opacity: 0.6;
}

.meta-replies {
  display: inline-flex;
  align-items: center;
  gap: 4px;
}

.meta-resources {
  color: var(--ds-text-secondary);
}

.feed-state {
  padding: 46px 24px;
  text-align: center;
}

.state-title {
  margin: 0 0 6px;
  font-size: 15px;
  font-weight: 600;
  color: var(--ds-text-primary);
}

.state-desc {
  margin: 0 0 14px;
  font-size: 13px;
  color: var(--ds-text-muted);
}

.state-actions {
  display: inline-flex;
  gap: 8px;
}

.feed-skeletons {
  padding: 4px 22px 12px;
}

.feed-skeleton-row {
  padding: 18px 0;
  border-bottom: 1px solid var(--ds-border-subtle);

  &:last-child {
    border-bottom: none;
  }
}

.feed-pager {
  display: flex;
  justify-content: center;
  padding: 16px 22px;
  border-top: 1px solid var(--ds-border-subtle);
}

// =============== 右侧栏：创作成就 & 创作管理 ===============
.author-aside {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.side-card {
  padding: 16px 18px;
}

.side-heading {
  margin: 0 0 14px;
  font-size: 14.5px;
  font-weight: 700;
  color: var(--ds-text-primary);
}

.achievement-list {
  list-style: none;
  margin: 0;
  padding: 0;
  display: flex;
  flex-direction: column;
  gap: 12px;

  li {
    display: flex;
    align-items: center;
    gap: 10px;
    font-size: 13.5px;
    color: var(--ds-text-secondary);
  }
}

.ach-icon {
  color: var(--ds-text-muted);
  flex-shrink: 0;
}

.ach-label {
  flex: 1;
}

.ach-val {
  font-size: 14px;
  font-weight: 700;
  color: var(--ds-text-primary);
}

@media (max-width: 860px) {
  .profile-banner {
    height: 148px;
  }

  .author-columns {
    grid-template-columns: 1fr;
  }

  .profile-body {
    flex-wrap: wrap;
    align-items: flex-start;
  }

  .profile-actions {
    width: 100%;
    padding-top: 4px;
  }
}
</style>

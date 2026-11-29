<script setup lang="ts">
import {
  FileEdit,
  FileText,
  HardDrive,
  MoreHorizontal,
  PenSquare,
  RefreshCw,
  Search,
  Trash2,
  X,
} from '@lucide/vue'
import type {DropdownOption} from 'naive-ui'
import {computed, ref, watch} from 'vue'
import type {ForumMySection} from '../../composables/forum/useForumState'
import {buildForumMediaUrl} from '../../services/forum'
import type {
  ForumLocalDraftSummary,
  ForumMyOverview,
  ForumMyPostFilterStatus,
  ForumMyPostSummary,
  ForumPostStatus,
} from '../../types/forum'
import {formatFileSize} from '../../utils/format'

// =============== 我的帖子与本地草稿箱管理页（知乎创作者中心风格） ===============
// 说明：左栏提供「我的帖子 / 草稿箱」切换与 2 GiB 托管空间配额卡，右栏提供状态筛选、关键词搜索与克制的行内操作。
// 交互：每行仅保留 1 个主操作与「···」更多菜单；删帖和删草稿均经明确二次确认弹窗。
// 边界：已下架（hidden）帖子仅支持私读与删除，不提供编辑入口；封面加载失败自动隐藏缩略图。

const props = defineProps<{
  readonly section: ForumMySection
  readonly status: ForumMyPostFilterStatus
  readonly search: string
  readonly posts: ForumMyPostSummary[]
  readonly postsTotal: number
  readonly postsPage: number
  readonly postsPageSize: number
  readonly postsLoading: boolean
  readonly postsError: string
  readonly overview: ForumMyOverview | null
  readonly deletingPostId: number
  readonly localDrafts: ForumLocalDraftSummary[]
  readonly localDraftsLoading: boolean
}>()

const emit = defineEmits<{
  (event: 'update:section', section: ForumMySection): void
  (event: 'update:status', status: ForumMyPostFilterStatus): void
  (event: 'update:search', keyword: string): void
  (event: 'change-page', page: number): void
  (event: 'refresh'): void
  (event: 'open-compose'): void
  (event: 'open-post', item: ForumMyPostSummary): void
  (event: 'edit-post', postId: number): void
  (event: 'delete-post', postId: number): void
  (event: 'open-draft', draftId: number): void
  (event: 'delete-draft', draftId: number): void
}>()

const failedCovers = ref<Record<number, boolean>>({})
const deleteTarget = ref<ForumMyPostSummary | null>(null)
const deleteDraftTarget = ref<ForumLocalDraftSummary | null>(null)

watch(() => props.posts, () => {
  failedCovers.value = {}
})

const quotaUsed = computed(() => Math.max(0, props.overview?.quota.usedBytes ?? 0))
const quotaLimit = computed(() => Math.max(1, props.overview?.quota.limitBytes ?? 2147483648))
const quotaPercent = computed(() => Math.min(100, Math.round((quotaUsed.value / quotaLimit.value) * 1000) / 10))
const quotaToneClass = computed(() => {
  if (quotaPercent.value >= 95) return 'is-danger'
  if (quotaPercent.value >= 80) return 'is-warning'
  return ''
})

const statusTabs = computed<Array<{key: ForumMyPostFilterStatus; label: string; count: number; alert?: boolean}>>(() => {
  const counts = props.overview?.postCounts
  return [
    {key: 'all', label: '全部', count: counts?.all ?? 0},
    {key: 'published', label: '已发布', count: counts?.published ?? 0},
    {key: 'pending', label: '审核中', count: counts?.pending ?? 0},
    {key: 'rejected', label: '未通过', count: counts?.rejected ?? 0, alert: (counts?.rejected ?? 0) > 0},
    {key: 'hidden', label: '已下架', count: counts?.hidden ?? 0},
  ]
})

function statusBadgeMeta(status: ForumPostStatus | string): {label: string; toneClass: string} | null {
  switch (status) {
    case 'pending':
      return {label: '审核中', toneClass: 'is-pending'}
    case 'rejected':
      return {label: '未通过', toneClass: 'is-rejected'}
    case 'hidden':
      return {label: '已下架', toneClass: 'is-hidden'}
    default:
      return null
  }
}

function primaryActionLabel(item: ForumMyPostSummary): string {
  if (item.status === 'rejected') return '修改并重提'
  if (item.status === 'pending') return '修改重提'
  if (item.status === 'hidden' || !item.canEdit) return '查看'
  return '编辑'
}

function handlePrimaryAction(item: ForumMyPostSummary): void {
  if (item.status === 'hidden' || !item.canEdit) {
    emit('open-post', item)
    return
  }
  emit('edit-post', item.id)
}

function buildRowMenuOptions(item: ForumMyPostSummary): DropdownOption[] {
  const options: DropdownOption[] = []
  if (item.status !== 'hidden') {
    options.push({
      label: item.status === 'published' ? '查看帖子' : '预览内容',
      key: 'view',
    })
  }
  if (item.canDelete) {
    options.push({
      label: '删除帖子',
      key: 'delete',
      props: {style: 'color: var(--ds-error);'},
    })
  }
  return options
}

function handleRowMenuSelect(key: string | number, item: ForumMyPostSummary): void {
  if (key === 'view') {
    emit('open-post', item)
  } else if (key === 'delete') {
    deleteTarget.value = item
  }
}

function handleDeleteModalShow(visible: boolean): void {
  if (!visible) deleteTarget.value = null
}

function handleDeleteDraftModalShow(visible: boolean): void {
  if (!visible) deleteDraftTarget.value = null
}

function confirmDeletePost(): void {
  const target = deleteTarget.value
  if (!target) return
  emit('delete-post', target.id)
  deleteTarget.value = null
}

function confirmDeleteDraft(): void {
  const target = deleteDraftTarget.value
  if (!target) return
  emit('delete-draft', target.id)
  deleteDraftTarget.value = null
}

function formatDateTime(raw?: string): string {
  if (!raw) return '—'
  const date = new Date(raw)
  if (Number.isNaN(date.getTime())) return raw
  const now = new Date()
  const pad = (n: number) => String(n).padStart(2, '0')
  const hm = `${pad(date.getHours())}:${pad(date.getMinutes())}`
  if (date.toDateString() === now.toDateString()) return `今天 ${hm}`
  if (date.getFullYear() === now.getFullYear()) return `${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${hm}`
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}`
}

function reasonText(item: ForumMyPostSummary): string {
  if (item.status === 'rejected') {
    return item.reviewReason || item.review?.reason || '审核未通过，请修改内容后重新提交。'
  }
  if (item.status === 'hidden') {
    return item.moderationReason || '该帖子已被版务隐藏，目前仅你本人可见，不可继续编辑。'
  }
  return ''
}

function onSearchInput(event: Event): void {
  const target = event.target as HTMLInputElement
  emit('update:search', target.value)
}

function handleCoverError(postId: number): void {
  failedCovers.value = {...failedCovers.value, [postId]: true}
}
</script>

<template>
  <!-- ~ 我的帖子与本地草稿管理双栏舞台 -->
  <!-- * 说明：左侧 196px 导航与托管空间配额卡，右侧为主管理列表或本地草稿箱 -->
  <!-- * 交互：支持按状态切换、关键词防抖搜索、预览/编辑/删除帖子与恢复/删除本地草稿 -->
  <!-- * 边界：删除操作均需弹窗确认并清晰说明回复与空间影响；草稿箱仅存本机 SQLite -->
  <div class="mine-scroll">
    <div class="mine-shell">
      <!-- 左侧导航与配额栏 -->
      <aside class="mine-sidebar">
        <nav class="mine-card nav-card" aria-label="创作管理导航">
          <button
            type="button"
            class="nav-item"
            :class="{'is-active': section === 'posts'}"
            @click="emit('update:section', 'posts')"
          >
            <FileText :size="15" aria-hidden="true" />
            <span class="nav-label">我的帖子</span>
            <span class="nav-count">{{ overview?.postCounts.all ?? 0 }}</span>
          </button>
          <button
            type="button"
            class="nav-item"
            :class="{'is-active': section === 'drafts'}"
            @click="emit('update:section', 'drafts')"
          >
            <FileEdit :size="15" aria-hidden="true" />
            <span class="nav-label">草稿箱</span>
            <span class="nav-count">{{ localDrafts.length }}</span>
          </button>
        </nav>

        <section class="mine-card quota-card" aria-label="托管空间使用情况">
          <div class="quota-head">
            <HardDrive :size="14" aria-hidden="true" />
            <span>托管空间</span>
          </div>
          <div class="quota-numbers">
            <strong>{{ formatFileSize(quotaUsed) }}</strong>
            <span>/ {{ formatFileSize(quotaLimit) }}</span>
          </div>
          <div class="quota-track" role="progressbar" :aria-valuenow="quotaPercent" aria-valuemin="0" aria-valuemax="100">
            <div class="quota-fill" :class="quotaToneClass" :style="{width: `${quotaPercent}%`}" />
          </div>
          <p class="quota-note">包含帖子与回复中的图片、视频和附件；删帖后立即释放空间。</p>
        </section>
      </aside>

      <!-- 右侧主管理区 -->
      <section class="mine-card main-card">
        <!-- 分区一：我的帖子 -->
        <template v-if="section === 'posts'">
          <header class="main-head">
            <div class="main-title-wrap">
              <h1>我的帖子</h1>
            </div>

            <div class="main-head-controls">
              <div class="search-pill">
                <Search :size="14" class="search-icon" aria-hidden="true" />
                <input
                  :value="search"
                  type="text"
                  maxlength="120"
                  placeholder="搜索标题或正文…"
                  aria-label="搜索我的帖子"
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

              <n-tooltip>
                <template #trigger>
                  <n-button class="icon-btn" :loading="postsLoading" aria-label="刷新列表" @click="emit('refresh')">
                    <template #icon><RefreshCw :size="14" /></template>
                  </n-button>
                </template>
                刷新
              </n-tooltip>

              <n-button type="primary" size="small" @click="emit('open-compose')">
                <template #icon><PenSquare :size="14" /></template>
                发布帖子
              </n-button>
            </div>
          </header>

          <!-- 状态软筛选条 -->
          <div class="status-bar" role="tablist" aria-label="帖子状态筛选">
            <button
              v-for="tab in statusTabs"
              :key="tab.key"
              type="button"
              role="tab"
              class="status-pill"
              :class="{'is-active': status === tab.key}"
              :aria-selected="status === tab.key"
              @click="emit('update:status', tab.key)"
            >
              <span>{{ tab.label }}</span>
              <span class="pill-count" :class="{'is-alert': tab.alert}">{{ tab.count }}</span>
            </button>
          </div>

          <!-- 列表状态 -->
          <div v-if="postsError" class="main-state">
            <p class="state-desc">{{ postsError }}</p>
            <n-button size="small" secondary @click="emit('refresh')">重新加载</n-button>
          </div>

          <div v-else-if="postsLoading && posts.length === 0" class="main-skeletons">
            <div v-for="i in 4" :key="i" class="skeleton-row">
              <n-skeleton width="58%" height="18px" />
              <n-skeleton width="36%" height="13px" style="margin-top: 10px;" />
            </div>
          </div>

          <div v-else-if="posts.length === 0" class="main-state">
            <template v-if="search.trim()">
              <p class="state-title">没有找到匹配的帖子</p>
              <p class="state-desc">尝试缩短关键词，或切换回「全部」状态查看。</p>
              <n-button size="small" secondary @click="emit('update:search', '')">清空搜索</n-button>
            </template>
            <template v-else-if="status !== 'all'">
              <p class="state-title">当前状态下没有帖子</p>
              <n-button size="small" secondary @click="emit('update:status', 'all')">查看全部帖子</n-button>
            </template>
            <template v-else>
              <p class="state-title">你还没有发布过帖子</p>
              <p class="state-desc">分享你的蓝图产线、游戏心得或实用模组给社区伙伴。</p>
              <n-button size="small" type="primary" @click="emit('open-compose')">发布第一篇帖子</n-button>
            </template>
          </div>

          <ul v-else class="manage-list">
            <li v-for="item in posts" :key="item.id" class="manage-row">
              <div
                v-if="item.coverResourceId && !failedCovers[item.id]"
                class="row-thumb"
                @click="emit('open-post', item)"
              >
                <img
                  :src="buildForumMediaUrl(item.coverResourceId)"
                  alt=""
                  loading="lazy"
                  @error="handleCoverError(item.id)"
                />
              </div>

              <div class="row-body">
                <div class="row-title-line">
                  <button type="button" class="row-title-btn" @click="emit('open-post', item)">
                    {{ item.title }}
                  </button>
                  <span
                    v-if="statusBadgeMeta(item.status)"
                    class="row-status-tag"
                    :class="statusBadgeMeta(item.status)!.toneClass"
                  >
                    {{ statusBadgeMeta(item.status)!.label }}
                  </span>
                </div>

                <div class="row-meta">
                  <span>{{ item.category?.name || '未分类' }}</span>
                  <span class="dot" aria-hidden="true">·</span>
                  <span>更新于 {{ formatDateTime(item.updatedAt || item.createdAt) }}</span>
                  <template v-if="item.status === 'published'">
                    <span class="dot" aria-hidden="true">·</span>
                    <span>{{ item.replyCount }} 条回复</span>
                  </template>
                  <template v-if="item.storageBytes > 0">
                    <span class="dot" aria-hidden="true">·</span>
                    <span>占用 {{ formatFileSize(item.storageBytes) }}</span>
                  </template>
                </div>

                <div
                  v-if="reasonText(item)"
                  class="row-reason"
                  :class="item.status === 'rejected' ? 'is-rejected' : 'is-hidden'"
                >
                  <span class="reason-prefix">{{ item.status === 'rejected' ? '未通过原因：' : '下架说明：' }}</span>
                  <span>{{ reasonText(item) }}</span>
                </div>
              </div>

              <div class="row-actions">
                <button
                  type="button"
                  class="row-primary-btn"
                  :class="{'is-emphasis': item.status === 'rejected'}"
                  :disabled="deletingPostId === item.id"
                  @click="handlePrimaryAction(item)"
                >
                  {{ primaryActionLabel(item) }}
                </button>

                <n-dropdown
                  trigger="click"
                  placement="bottom-end"
                  :options="buildRowMenuOptions(item)"
                  @select="handleRowMenuSelect($event, item)"
                >
                  <button
                    type="button"
                    class="row-more-btn"
                    :disabled="deletingPostId === item.id"
                    aria-label="更多操作"
                  >
                    <MoreHorizontal :size="16" />
                  </button>
                </n-dropdown>
              </div>
            </li>
          </ul>

          <footer v-if="postsTotal > postsPageSize" class="main-pager">
            <n-pagination
              :page="postsPage"
              :page-size="postsPageSize"
              :item-count="postsTotal"
              @update:page="emit('change-page', $event)"
            />
          </footer>
        </template>

        <!-- 分区二：本地草稿箱 -->
        <template v-else>
          <header class="main-head">
            <div class="main-title-wrap">
              <h1>草稿箱</h1>
              <span class="main-sub">保存在本机设备，不占用云端托管空间</span>
            </div>

            <div class="main-head-controls">
              <n-button type="primary" size="small" @click="emit('open-compose')">
                <template #icon><PenSquare :size="14" /></template>
                新建帖子
              </n-button>
            </div>
          </header>

          <div v-if="localDraftsLoading && localDrafts.length === 0" class="main-skeletons">
            <div v-for="i in 3" :key="i" class="skeleton-row">
              <n-skeleton width="48%" height="18px" />
              <n-skeleton width="68%" height="13px" style="margin-top: 10px;" />
            </div>
          </div>

          <div v-else-if="localDrafts.length === 0" class="main-state">
            <p class="state-title">草稿箱为空</p>
            <p class="state-desc">在写帖子时点击「存草稿」，可随时回来继续完善后再发布。</p>
            <n-button size="small" secondary @click="emit('open-compose')">去写一篇帖子</n-button>
          </div>

          <ul v-else class="manage-list">
            <li v-for="draft in localDrafts" :key="draft.id" class="manage-row">
              <div class="row-body">
                <div class="row-title-line">
                  <button type="button" class="row-title-btn" @click="emit('open-draft', draft.id)">
                    {{ draft.title || '无标题草稿' }}
                  </button>
                </div>
                <p v-if="draft.excerpt" class="draft-excerpt">{{ draft.excerpt }}</p>
                <div class="row-meta">
                  <span>保存于 {{ formatDateTime(draft.updatedAt) }}</span>
                  <template v-if="draft.hasCover">
                    <span class="dot" aria-hidden="true">·</span>
                    <span>已选封面</span>
                  </template>
                  <template v-if="draft.resourceSummary">
                    <span class="dot" aria-hidden="true">·</span>
                    <span>{{ draft.resourceSummary }}</span>
                  </template>
                </div>
              </div>

              <div class="row-actions">
                <button type="button" class="row-primary-btn" @click="emit('open-draft', draft.id)">
                  继续编辑
                </button>
                <button
                  type="button"
                  class="row-more-btn is-danger"
                  title="删除草稿"
                  aria-label="删除草稿"
                  @click="deleteDraftTarget = draft"
                >
                  <Trash2 :size="14" />
                </button>
              </div>
            </li>
          </ul>
        </template>
      </section>
    </div>

    <!-- 删帖确认弹窗 -->
    <n-modal
      :show="Boolean(deleteTarget)"
      preset="card"
      title="确认删除帖子"
      style="width: min(92vw, 430px);"
      @update:show="handleDeleteModalShow"
    >
      <div v-if="deleteTarget" class="confirm-body">
        <p>确定要永久删除帖子<strong>「{{ deleteTarget.title }}」</strong>吗？</p>
        <p class="confirm-note">
          删除后内容无法恢复
          <template v-if="deleteTarget.replyCount > 0">，该帖下的 {{ deleteTarget.replyCount }} 条回复也会一并移除</template>
          <template v-if="deleteTarget.storageBytes > 0">，并立即释放 {{ formatFileSize(deleteTarget.storageBytes) }} 托管空间</template>
          。
        </p>
      </div>
      <template #footer>
        <div class="confirm-footer">
          <n-button secondary @click="deleteTarget = null">取消</n-button>
          <n-button type="error" @click="confirmDeletePost">确认删除</n-button>
        </div>
      </template>
    </n-modal>

    <!-- 删草稿确认弹窗 -->
    <n-modal
      :show="Boolean(deleteDraftTarget)"
      preset="card"
      title="删除本地草稿"
      style="width: min(92vw, 400px);"
      @update:show="handleDeleteDraftModalShow"
    >
      <div v-if="deleteDraftTarget" class="confirm-body">
        <p>确定要删除本地草稿<strong>「{{ deleteDraftTarget.title || '无标题草稿' }}」</strong>吗？</p>
        <p class="confirm-note">仅删除此草稿记录，不会影响硬盘上的原始本地文件。</p>
      </div>
      <template #footer>
        <div class="confirm-footer">
          <n-button secondary @click="deleteDraftTarget = null">取消</n-button>
          <n-button type="error" @click="confirmDeleteDraft">删除草稿</n-button>
        </div>
      </template>
    </n-modal>
  </div>
</template>

<style scoped lang="scss">
.mine-scroll {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  padding: 10px 0 36px;
}

.mine-shell {
  width: 100%;
  max-width: 1020px;
  margin: 0 auto;
  display: grid;
  grid-template-columns: 196px minmax(0, 1fr);
  align-items: start;
  gap: 12px;
}

.mine-card {
  border-radius: 4px;
  border: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-panel-elevated);
  box-shadow: 0 1px 3px rgba(0, 0, 0, 0.04);
}

// =============== 左侧导航与托管空间 ===============
.mine-sidebar {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.nav-card {
  padding: 8px;
  display: flex;
  flex-direction: column;
  gap: 3px;
}

.nav-item {
  display: flex;
  align-items: center;
  gap: 10px;
  width: 100%;
  height: 38px;
  padding: 0 12px;
  border: none;
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-secondary);
  font: inherit;
  font-size: 13.5px;
  cursor: pointer;
  transition: background-color 140ms ease, color 140ms ease;

  &:hover {
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }

  &.is-active {
    background: var(--ds-active-bg);
    color: var(--ds-brand);
    font-weight: 600;
  }
}

.nav-label {
  flex: 1;
  text-align: left;
}

.nav-count {
  font-size: 12px;
  color: var(--ds-text-muted);
}

.quota-card {
  padding: 15px 14px;
}

.quota-head {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 13px;
  font-weight: 600;
  color: var(--ds-text-primary);
}

.quota-numbers {
  margin-top: 10px;
  display: flex;
  align-items: baseline;
  gap: 4px;
  font-size: 12px;
  color: var(--ds-text-muted);

  strong {
    font-size: 14px;
    font-weight: 700;
    color: var(--ds-text-primary);
  }
}

.quota-track {
  margin-top: 8px;
  height: 5px;
  border-radius: 999px;
  background: var(--ds-active-bg);
  overflow: hidden;
}

.quota-fill {
  height: 100%;
  border-radius: 999px;
  background: var(--ds-brand);
  transition: width 240ms ease;

  &.is-warning {
    background: var(--ds-warning);
  }

  &.is-danger {
    background: var(--ds-error);
  }
}

.quota-note {
  margin: 10px 0 0;
  font-size: 11.5px;
  line-height: 1.55;
  color: var(--ds-text-muted);
}

// =============== 右侧主区 ===============
.main-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 12px;
  padding: 16px 22px;
  border-bottom: 1px solid var(--ds-border-subtle);
}

.main-title-wrap {
  display: flex;
  align-items: baseline;
  gap: 10px;

  h1 {
    margin: 0;
    font-size: 16.5px;
    font-weight: 700;
    color: var(--ds-text-primary);
  }
}

.main-sub {
  font-size: 12.5px;
  color: var(--ds-text-muted);
}

.main-head-controls {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
}

.search-pill {
  display: inline-flex;
  align-items: center;
  width: 210px;
  height: 30px;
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
    font-size: 12.5px;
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

.icon-btn {
  width: 30px;
  height: 30px;
  padding: 0;
}

// =============== 状态软筛选栏 ===============
.status-bar {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
  padding: 12px 22px;
  border-bottom: 1px solid var(--ds-border-subtle);
}

.status-pill {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 28px;
  padding: 0 11px;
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

  &.is-active {
    background: var(--ds-active-bg);
    color: var(--ds-brand);
    font-weight: 600;
  }
}

.pill-count {
  font-size: 12px;
  color: var(--ds-text-muted);

  &.is-alert {
    color: var(--ds-error);
    font-weight: 700;
  }
}

// =============== 帖子管理行 ===============
.manage-list {
  list-style: none;
  margin: 0;
  padding: 0;
}

.manage-row {
  display: flex;
  align-items: flex-start;
  gap: 16px;
  padding: 18px 22px;
  border-bottom: 1px solid var(--ds-border-subtle);
  transition: background-color 140ms ease;

  &:last-child {
    border-bottom: none;
  }

  &:hover {
    background: var(--ds-hover-bg);
  }
}

.row-thumb {
  width: 108px;
  aspect-ratio: 16 / 9;
  border-radius: 4px;
  overflow: hidden;
  background: var(--ds-bg-panel);
  flex-shrink: 0;
  cursor: pointer;

  img {
    width: 100%;
    height: 100%;
    object-fit: cover;
    display: block;
  }
}

.row-body {
  flex: 1;
  min-width: 0;
}

.row-title-line {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
}

.row-title-btn {
  border: none;
  padding: 0;
  background: transparent;
  color: var(--ds-text-primary);
  font: inherit;
  font-size: 15.5px;
  font-weight: 600;
  line-height: 1.45;
  text-align: left;
  cursor: pointer;
  transition: color 140ms ease;

  &:hover {
    color: var(--ds-brand);
  }
}

.row-status-tag {
  display: inline-flex;
  align-items: center;
  height: 20px;
  padding: 0 7px;
  border-radius: 3px;
  font-size: 11.5px;
  font-weight: 500;
  flex-shrink: 0;

  &.is-pending {
    background: var(--ds-warning-bg);
    color: var(--ds-warning);
  }

  &.is-rejected {
    background: var(--ds-error-bg);
    color: var(--ds-error);
  }

  &.is-hidden {
    background: var(--ds-active-bg);
    color: var(--ds-text-muted);
  }
}

.row-meta {
  margin-top: 6px;
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
  font-size: 12.5px;
  color: var(--ds-text-muted);
}

.dot {
  opacity: 0.6;
}

.draft-excerpt {
  margin: 6px 0 0;
  font-size: 13.5px;
  line-height: 1.6;
  color: var(--ds-text-secondary);
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow: hidden;
}

.row-reason {
  margin-top: 10px;
  padding: 8px 12px;
  border-radius: 3px;
  border-left: 3px solid var(--ds-border-default);
  background: var(--ds-bg-panel);
  font-size: 12.5px;
  line-height: 1.55;
  color: var(--ds-text-secondary);

  &.is-rejected {
    border-left-color: var(--ds-error);
    background: var(--ds-error-bg);
    color: var(--ds-error);
  }

  &.is-hidden {
    border-left-color: var(--ds-text-muted);
  }
}

.reason-prefix {
  font-weight: 600;
}

.row-actions {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  flex-shrink: 0;
  padding-top: 1px;
}

.row-primary-btn {
  height: 30px;
  padding: 0 12px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 4px;
  background: var(--ds-bg-panel-elevated);
  color: var(--ds-text-primary);
  font: inherit;
  font-size: 12.5px;
  cursor: pointer;
  transition: background-color 140ms ease, border-color 140ms ease, color 140ms ease;

  &:hover:enabled {
    background: var(--ds-hover-bg);
    border-color: var(--ds-border-default);
  }

  &.is-emphasis {
    border-color: var(--ds-error-border);
    background: var(--ds-error-bg);
    color: var(--ds-error);
    font-weight: 600;

    &:hover:enabled {
      border-color: var(--ds-error);
    }
  }

  &:disabled {
    opacity: 0.5;
    cursor: default;
  }
}

.row-more-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 30px;
  height: 30px;
  border: none;
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-muted);
  cursor: pointer;
  transition: background-color 140ms ease, color 140ms ease;

  &:hover:enabled {
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }

  &.is-danger:hover:enabled {
    background: var(--ds-error-bg);
    color: var(--ds-error);
  }
}

.main-state {
  padding: 52px 24px;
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

.main-skeletons {
  padding: 4px 22px 12px;
}

.skeleton-row {
  padding: 18px 0;
  border-bottom: 1px solid var(--ds-border-subtle);

  &:last-child {
    border-bottom: none;
  }
}

.main-pager {
  display: flex;
  justify-content: center;
  padding: 16px 22px;
  border-top: 1px solid var(--ds-border-subtle);
}

.confirm-body {
  font-size: 13.5px;
  line-height: 1.65;
  color: var(--ds-text-primary);

  p {
    margin: 0;
  }
}

.confirm-note {
  margin-top: 8px !important;
  font-size: 12.5px;
  color: var(--ds-text-muted);
}

.confirm-footer {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
}

@media (max-width: 820px) {
  .mine-shell {
    grid-template-columns: 1fr;
  }

  .mine-sidebar {
    display: grid;
    grid-template-columns: 1fr 1fr;
  }
}
</style>

<script setup lang="ts">
import {computed, onActivated, onDeactivated, ref, watch} from 'vue'
import {useRouter} from 'vue-router'
import {
  activateStudioTab,
  closeStudioTab,
  reviseRejectedStudioTab,
  openStudioNewPost,
  updateStudioTab,
  useCreatorStudio,
  type CreatorStudioReceipt,
  type CreatorStudioTab,
} from '../../../composables/community/useCreatorStudio'
import {useStudioPostSession} from '../../../composables/community/useStudioPostSession'
import {accountSessionKey} from '../../../services/system/account'
import {forumReviewTarget, forumSelfStudioTarget} from '../../../services/forum/forum'
import ForumPostEditorView from '../../forum/editor/forum-post-editor-view.vue'
import CreatorStudioReceiptView from './creator-studio-receipt-view.vue'

// =============== 创作台「帖子 / 文档」临时标签适配器 ===============
// 说明：为单个帖子临时标签实例化隔离的 useStudioPostSession，将实时标题、未保存状态与提交回执同步至工作台 Tab 轨；
//       编辑态复用 ForumPostEditorView 并以嵌入式单行顶栏模式将其右侧操作控件 Teleport 至创作台顶栏宿主。
// 边界：由 /community/studio 通过 KeepAlive 按 tab.id 保活，切到其他标签或页面时立即停用 Teleport，杜绝重复操作按钮。

const props = withDefaults(defineProps<{
  readonly tab: CreatorStudioTab
  readonly pageActive?: boolean
  readonly actionsTeleportTarget?: string | HTMLElement | null
}>(), {
  pageActive: true,
  actionsTeleportTarget: '#creator-studio-header-actions',
})

const router = useRouter()
const {activeTabId} = useCreatorStudio()
const tabActive = ref(true)

onActivated(() => {
  tabActive.value = true
})

onDeactivated(() => {
  tabActive.value = false
})

const studioActionsActive = computed(() => (
  tabActive.value && props.pageActive && !props.tab.receipt && activeTabId.value === props.tab.id
))
const session = useStudioPostSession({
  postId: props.tab.postId,
  revisionFeedback: () => props.tab.revisionFeedback,
  localDraftId: props.tab.localDraftId,
  initialCategoryId: props.tab.initialCategoryId,
  tourDemo: props.tab.isTourDemo,
})

const {draft, resolvedCoverState, enabledCategories, muteStatus, isDirty, postModerationFeedback, editingReviewFeedback} = session

watch(
  () => [draft.title, draft.body] as const,
  () => {
    if (postModerationFeedback.value) postModerationFeedback.value = null
  },
)

watch(
  () => [draft.title, draft.editingPostId, draft.loadingEditDetail, isDirty.value, draft.submitting, draft.localDraftId] as const,
  ([title, editingId, loading, dirty, submitting, localDraftId]) => {
    if (props.tab.isTourDemo) {
      updateStudioTab(props.tab.id, {
        title: '引导示例 · 帖子',
        dirty: false,
        submitting: false,
      })
      return
    }
    const trimmed = title.trim()
    const resolvedTitle = trimmed || (loading ? '读取帖子中…' : editingId > 0 ? `编辑帖子 #${editingId}` : '未命名帖子')
    updateStudioTab(props.tab.id, {
      title: resolvedTitle,
      dirty: props.tab.receipt ? false : dirty,
      submitting,
      localDraftId: localDraftId || undefined,
    })
  },
  {immediate: true, flush: 'post'},
)

async function handleSubmit(): Promise<void> {
  const receipt = await session.submitPost()
  if (receipt) {
    updateStudioTab(props.tab.id, {
      title: receipt.title || props.tab.title,
      dirty: false,
      receipt,
    })
  }
}

function handleBack(): void {
  activateStudioTab('home')
}

function handleOpenTarget(): void {
  const receipt = props.tab.receipt
  if (!receipt) return
  if (receipt.state === 'published' && receipt.targetId > 0) {
    forumReviewTarget.value = {
      sessionKey: accountSessionKey.value,
      postId: receipt.targetId,
      replyId: 0,
    }
    void router.push('/community/forum')
    return
  }
  forumSelfStudioTarget.value = {
    sessionKey: accountSessionKey.value,
    section: 'posts',
    status: receipt.state === 'rejected' ? 'rejected' : 'pending',
    force: true,
  }
  void router.push('/community/profile')
}

function handleReceiptUpdated(next: CreatorStudioReceipt): void {
  updateStudioTab(props.tab.id, {
    title: next.title || props.tab.title,
    dirty: false,
    receipt: next,
  })
}

function handleReviseRejected(): void {
  reviseRejectedStudioTab(props.tab.id)
}

function handleCreateAnother(): void {
  const categoryId = draft.categoryId ?? undefined
  closeStudioTab(props.tab.id)
  openStudioNewPost({categoryId})
}
</script>

<template>
  <!-- ~ 稳定根容器：避免 KeepAlive 直接托管根级 Transition 导致切入审核回执时首帧渲染延迟 -->
  <div class="studio-tab-stage">
    <CreatorStudioReceiptView
      v-if="tab.receipt"
      :receipt="tab.receipt"
      @open-target="handleOpenTarget"
      @create-another="handleCreateAnother"
      @revise-rejected="handleReviseRejected"
      @receipt-updated="handleReceiptUpdated"
      @close-tab="closeStudioTab(tab.id)"
    />

    <ForumPostEditorView
      v-else
      :draft="draft"
      :resolved-cover-state="resolvedCoverState"
      :enabled-categories="enabledCategories"
      back-label="创作台首页"
      :mute-status="muteStatus"
      :revision-feedback="editingReviewFeedback"
      :moderation-feedback="postModerationFeedback"
      :embedded-in-studio="true"
      :studio-active="studioActionsActive"
      :actions-teleport-target="actionsTeleportTarget"
      @back="handleBack"
      @reset="session.resetDraft()"
      @save-draft="session.saveCurrentDraft()"
      @submit="handleSubmit"
      @retry-load="tab.postId ? session.loadEditPost(tab.postId) : tab.localDraftId ? session.loadLocalDraft(tab.localDraftId) : undefined"
      @remove-plain-resource="session.removePlainKeepResource($event)"
    />
  </div>
</template>

<style scoped lang="scss">
.studio-tab-stage {
  display: flex;
  flex: 1 1 auto;
  min-height: 0;
  height: 100%;
  width: 100%;
  flex-direction: column;
  overflow: hidden;
}
</style>

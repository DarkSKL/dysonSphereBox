<script setup lang="ts">
import {
  AlertCircle,
  ArrowLeft,
  FileArchive,
  FileCode2,
  Package,
  RotateCcw,
  Save,
  Send,
  Trash2,
  X,
} from '@lucide/vue'
import {computed, ref, watch} from 'vue'
import {buildForumMediaUrl} from '../../services/forum'
import type {
  ForumCategory,
  ForumCoverAction,
  ForumDraftBindings,
  ForumPostStatus,
  ForumResource,
} from '../../types/forum'
import {formatFileSize} from '../../utils/format'
import ForumCoverPicker from './forum-cover-picker.vue'
import ForumEditor from './forum-editor.vue'

// =============== 社区论坛发帖与编辑画布（知乎专栏风格） ===============
// 说明：居中单栏写作页，承接新建发帖、已发帖编辑、审核中改稿与驳回重提；支持本地存草稿与封面三态操作。
// 交互：顶部工具栏提供返回、存草稿与发布/保存入口；驳回原因以柔和可折叠提示条展示在画布顶部。
// 边界：编辑已停用分类的旧帖时允许保留原分类；旧纯文本帖提供原附件保留/移除清单而不强改格式。

export interface ForumPostDraftModel {
  editingPostId: number
  editingStatus: '' | ForumPostStatus
  editingReviewReason: string
  editingOriginalCategory: ForumCategory | null
  editingOriginalCoverId: number
  coverAction: ForumCoverAction
  bodyFormat: 'markdown' | 'plain'
  plainKeepResources: ForumResource[]
  localDraftId: number
  categoryId: number | null
  title: string
  coverJpeg: string
  croppingCover: boolean
  body: string
  bindings: ForumDraftBindings
  requestId: string
  submitting: boolean
  savingDraft: boolean
  loadingEditDetail: boolean
  editLoadError: string
  lastError: string
}

const props = defineProps<{
  readonly draft: ForumPostDraftModel
  readonly enabledCategories: ForumCategory[]
  readonly backLabel: string
}>()

const emit = defineEmits<{
  (event: 'back'): void
  (event: 'reset'): void
  (event: 'save-draft'): void
  (event: 'submit'): void
  (event: 'retry-load'): void
  (event: 'remove-plain-resource', resourceId: number): void
}>()

const reviewNoticeDismissed = ref(false)

watch(() => props.draft.editingPostId, () => {
  reviewNoticeDismissed.value = false
})

const isEditing = computed(() => props.draft.editingPostId > 0)
const isRejectedEdit = computed(() => isEditing.value && props.draft.editingStatus === 'rejected')
const titleCharCount = computed(() => Array.from(props.draft.title || '').length)
const plainBodyCount = computed(() => Array.from(props.draft.body || '').length)

const headerModeLabel = computed(() => {
  if (!isEditing.value) return props.draft.localDraftId > 0 ? '编辑草稿' : '写帖子'
  if (props.draft.editingStatus === 'rejected') return '修改并重新提交'
  if (props.draft.editingStatus === 'pending') return '修改待审帖子'
  return '编辑帖子'
})

const submitLabel = computed(() => {
  if (props.draft.lastError) return '重试提交'
  if (props.draft.editingStatus === 'rejected') return '重新提交审核'
  if (isEditing.value) return '保存修改'
  return '发布帖子'
})

const existingCoverUrl = computed(() => (
  isEditing.value && props.draft.editingOriginalCoverId > 0
    ? buildForumMediaUrl(props.draft.editingOriginalCoverId)
    : ''
))

// 编辑旧帖时，若原分类已停用，仍允许保留原分类提交。
const selectableCategories = computed<Array<{id: number; name: string; disabledHint?: boolean}>>(() => {
  const list: Array<{id: number; name: string; disabledHint?: boolean}> = props.enabledCategories.map((item) => ({
    id: item.id,
    name: item.name,
  }))
  const orig = props.draft.editingOriginalCategory
  if (isEditing.value && orig && orig.id > 0 && !list.some((item) => item.id === orig.id)) {
    list.unshift({id: orig.id, name: `${orig.name}（原分类，已停用）`, disabledHint: true})
  }
  return list
})

const categorySelectOptions = computed(() => selectableCategories.value.map((item) => ({
  label: item.name,
  value: item.id,
})))

const pickerResetKey = computed(() => `${props.draft.editingPostId}:${props.draft.localDraftId}:${props.draft.requestId}`)

function resourceKindLabel(type: ForumResource['type']): string {
  if (type === 'blueprint') return '蓝图'
  if (type === 'mod') return '模组'
  if (type === 'save') return '存档'
  if (type === 'video') return '视频'
  return '图片'
}
</script>

<template>
  <!-- ~ 居中单栏发帖与编辑视图 -->
  <!-- * 说明：顶部工具条 + 760px 居中写作卡片，覆盖新发帖、草稿续写与旧帖编辑全流程 -->
  <!-- * 交互：可保存本地草稿、切换封面三态、可视化插入媒体与游戏资源，并实时校验字数 -->
  <!-- * 边界：加载编辑原稿或裁剪封面期间自动禁用提交，避免提交不完整内容 -->
  <div class="editor-view">
    <header class="editor-topbar">
      <div class="topbar-inner">
        <div class="topbar-left">
          <button type="button" class="topbar-back" :disabled="draft.submitting" @click="emit('back')">
            <ArrowLeft :size="15" />
            <span>{{ backLabel }}</span>
          </button>
          <span class="topbar-divider" aria-hidden="true" />
          <span class="topbar-title">{{ headerModeLabel }}</span>
        </div>

        <div class="topbar-right">
          <template v-if="!isEditing">
            <n-button
              quaternary
              size="small"
              :disabled="draft.submitting || draft.croppingCover"
              :loading="draft.savingDraft"
              @click="emit('save-draft')"
            >
              <template #icon><Save :size="14" /></template>
              存草稿
            </n-button>
            <n-button
              quaternary
              size="small"
              :disabled="draft.submitting"
              @click="emit('reset')"
            >
              <template #icon><RotateCcw :size="14" /></template>
              清空
            </n-button>
          </template>

          <n-button
            type="primary"
            size="small"
            :disabled="draft.croppingCover || draft.loadingEditDetail || Boolean(draft.editLoadError)"
            :loading="draft.submitting"
            @click="emit('submit')"
          >
            <template #icon><Send :size="14" /></template>
            {{ submitLabel }}
          </n-button>
        </div>
      </div>
    </header>

    <div class="editor-scroll">
      <div class="editor-sheet">
        <!-- 加载编辑原稿骨架 -->
        <div v-if="draft.loadingEditDetail" class="sheet-loading">
          <n-skeleton width="100%" height="160px" />
          <n-skeleton width="68%" height="32px" style="margin-top: 20px;" />
          <n-skeleton text :repeat="5" style="margin-top: 16px;" />
        </div>

        <!-- 加载编辑原稿失败 -->
        <div v-else-if="draft.editLoadError" class="sheet-state">
          <p class="state-title">读取帖子原稿失败</p>
          <p class="state-desc">{{ draft.editLoadError }}</p>
          <div class="state-actions">
            <n-button size="small" secondary @click="emit('retry-load')">重试</n-button>
            <n-button size="small" @click="emit('back')">{{ backLabel }}</n-button>
          </div>
        </div>

        <template v-else>
          <!-- 审核未通过原因提示条 -->
          <div v-if="isRejectedEdit && !reviewNoticeDismissed" class="notice-banner is-rejected" role="status">
            <AlertCircle :size="16" class="notice-icon" aria-hidden="true" />
            <div class="notice-body">
              <strong>上次审核未通过</strong>
              <p>{{ draft.editingReviewReason || '请根据社区规范修改内容后重新提交审核。' }}</p>
            </div>
            <button type="button" class="notice-close" aria-label="收起提示" @click="reviewNoticeDismissed = true">
              <X :size="14" />
            </button>
          </div>

          <!-- 已发帖编辑轻提示 -->
          <p v-else-if="isEditing && draft.editingStatus === 'published'" class="edit-subtle-note">
            保存修改后，若站点开启审核，帖子将在复审通过前暂停对外显示，通过后自动恢复并保留原有回复。
          </p>

          <!-- 提交失败提示 -->
          <div v-if="draft.lastError" class="notice-banner is-error" role="alert">
            <AlertCircle :size="16" class="notice-icon" aria-hidden="true" />
            <div class="notice-body">
              <strong>提交失败</strong>
              <p>{{ draft.lastError }}（已为你保留当前内容与已选附件，可直接点击右上角「重试提交」。）</p>
            </div>
          </div>

          <!-- 封面区 -->
          <ForumCoverPicker
            :key="pickerResetKey"
            v-model="draft.coverJpeg"
            v-model:cover-action="draft.coverAction"
            :existing-cover-url="existingCoverUrl"
            :disabled="draft.submitting"
            @editing="draft.croppingCover = $event"
          />

          <!-- 大标题输入 -->
          <div class="title-field">
            <input
              v-model="draft.title"
              type="text"
              class="title-input"
              maxlength="120"
              placeholder="请输入标题（最多 120 字）"
              :disabled="draft.submitting"
              aria-label="帖子标题"
            />
            <span class="title-counter type-mono" :class="{'is-over': titleCharCount > 120}">
              {{ titleCharCount }} / 120
            </span>
          </div>

          <!-- 板块分类选择 -->
          <div class="category-row">
            <span class="category-label">发布板块</span>
            <div v-if="selectableCategories.length <= 8" class="category-pills" role="radiogroup" aria-label="选择帖子分类">
              <button
                v-for="cat in selectableCategories"
                :key="cat.id"
                type="button"
                role="radio"
                class="cat-pill"
                :class="{'is-selected': draft.categoryId === cat.id, 'is-disabled-orig': cat.disabledHint}"
                :aria-checked="draft.categoryId === cat.id"
                :disabled="draft.submitting"
                @click="draft.categoryId = cat.id"
              >
                {{ cat.name }}
              </button>
            </div>
            <div v-else class="category-select">
              <n-select
                v-model:value="draft.categoryId"
                :options="categorySelectOptions"
                size="small"
                placeholder="选择分类"
                :disabled="draft.submitting"
              />
            </div>
          </div>

          <!-- 正文区：Markdown 可视化编辑器 -->
          <ForumEditor
            v-if="draft.bodyFormat === 'markdown'"
            v-model="draft.body"
            :bindings="draft.bindings"
            mode="post"
            :min-height="360"
            :disabled="draft.submitting"
            placeholder="请输入正文内容，可直接通过工具栏插入图片、视频、蓝图、模组或存档…"
          />

          <!-- 兼容旧纯文本帖编辑 -->
          <div v-else class="plain-editor-box">
            <textarea
              v-model="draft.body"
              class="plain-textarea"
              :disabled="draft.submitting"
              placeholder="请输入帖子正文…"
              maxlength="10000"
            />
            <div class="plain-footer">
              <span>当前帖子为旧版纯文本格式</span>
              <span class="type-mono" :class="{'is-over': plainBodyCount > 10000}">{{ plainBodyCount }} / 10000</span>
            </div>

            <div v-if="draft.plainKeepResources.length > 0" class="plain-attachments">
              <div class="plain-att-head">已附带资源</div>
              <div v-for="res in draft.plainKeepResources" :key="res.id" class="plain-att-row">
                <FileCode2 v-if="res.type === 'blueprint'" :size="15" />
                <Package v-else-if="res.type === 'mod'" :size="15" />
                <FileArchive v-else :size="15" />
                <span class="plain-att-name">{{ res.name || resourceKindLabel(res.type) }}</span>
                <span v-if="(res.size ?? 0) > 0" class="plain-att-size">{{ formatFileSize(res.size ?? 0) }}</span>
                <button
                  type="button"
                  class="plain-att-remove"
                  :disabled="draft.submitting"
                  @click="emit('remove-plain-resource', res.id)"
                >
                  <Trash2 :size="13" />移除
                </button>
              </div>
            </div>
          </div>
        </template>
      </div>
    </div>
  </div>
</template>

<style scoped lang="scss">
.editor-view {
  display: flex;
  flex-direction: column;
  flex: 1;
  min-height: 0;
}

.editor-topbar {
  flex-shrink: 0;
  border-bottom: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-panel-elevated);
  border-radius: 4px 4px 0 0;
}

.topbar-inner {
  max-width: 780px;
  height: 50px;
  margin: 0 auto;
  padding: 0 20px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}

.topbar-left,
.topbar-right {
  display: flex;
  align-items: center;
  gap: 8px;
}

.topbar-back {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 5px 8px 5px 4px;
  border: none;
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-secondary);
  font: inherit;
  font-size: 13px;
  cursor: pointer;
  transition: background-color 140ms ease, color 140ms ease;

  &:hover:enabled {
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }
}

.topbar-divider {
  width: 1px;
  height: 14px;
  background: var(--ds-border-default);
}

.topbar-title {
  font-size: 13.5px;
  font-weight: 600;
  color: var(--ds-text-primary);
}

.editor-scroll {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  padding: 16px 0 48px;
}

.editor-sheet {
  width: 100%;
  max-width: 780px;
  margin: 0 auto;
  padding: 26px 32px 36px;
  border-radius: 4px;
  border: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-panel-elevated);
  box-shadow: 0 1px 3px rgba(0, 0, 0, 0.04);
  display: flex;
  flex-direction: column;
  gap: 18px;
}

.sheet-loading {
  padding: 12px 0;
}

.sheet-state {
  padding: 40px 20px;
  text-align: center;
}

.state-title {
  margin: 0 0 6px;
  font-size: 15px;
  font-weight: 600;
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

.notice-banner {
  display: flex;
  align-items: flex-start;
  gap: 10px;
  padding: 12px 14px;
  border-radius: 4px;
  border-left: 3px solid var(--ds-error);
  background: var(--ds-error-bg);
  color: var(--ds-error);

  strong {
    display: block;
    font-size: 13.5px;
    font-weight: 600;
  }

  p {
    margin: 4px 0 0;
    font-size: 12.5px;
    line-height: 1.6;
  }
}

.notice-icon {
  margin-top: 2px;
  flex-shrink: 0;
}

.notice-body {
  flex: 1;
  min-width: 0;
}

.notice-close {
  border: none;
  background: transparent;
  color: inherit;
  padding: 2px;
  cursor: pointer;
  opacity: 0.72;

  &:hover {
    opacity: 1;
  }
}

.edit-subtle-note {
  margin: 0;
  padding: 9px 12px;
  border-radius: 4px;
  background: var(--ds-bg-panel);
  font-size: 12.5px;
  color: var(--ds-text-muted);
}

.title-field {
  display: flex;
  align-items: baseline;
  gap: 12px;
  padding-bottom: 10px;
  border-bottom: 1px solid var(--ds-border-subtle);
}

.title-input {
  flex: 1;
  min-width: 0;
  border: none;
  outline: none;
  background: transparent;
  color: var(--ds-text-primary);
  font: inherit;
  font-size: 24px;
  font-weight: 700;
  line-height: 1.35;

  &::placeholder {
    color: var(--ds-text-muted);
    font-weight: 600;
  }
}

.title-counter {
  font-size: 12px;
  color: var(--ds-text-muted);
  flex-shrink: 0;

  &.is-over {
    color: var(--ds-error);
    font-weight: 600;
  }
}

.category-row {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 10px;
}

.category-label {
  font-size: 13px;
  color: var(--ds-text-muted);
  flex-shrink: 0;
}

.category-pills {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
}

.cat-pill {
  height: 28px;
  padding: 0 12px;
  border-radius: 4px;
  border: 1px solid var(--ds-border-subtle);
  background: transparent;
  color: var(--ds-text-secondary);
  font: inherit;
  font-size: 12.5px;
  cursor: pointer;
  transition: background-color 140ms ease, border-color 140ms ease, color 140ms ease;

  &:hover:enabled {
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }

  &.is-selected {
    border-color: var(--ds-brand);
    background: var(--ds-active-bg);
    color: var(--ds-brand);
    font-weight: 600;
  }

  &.is-disabled-orig {
    border-style: dashed;
  }
}

.category-select {
  width: 240px;
}

.plain-editor-box {
  display: flex;
  flex-direction: column;
  border-radius: 4px;
  border: 1px solid var(--ds-border-default);
  background: var(--ds-bg-panel);
  overflow: hidden;
}

.plain-textarea {
  width: 100%;
  min-height: 300px;
  padding: 14px;
  border: none;
  outline: none;
  resize: vertical;
  background: transparent;
  color: var(--ds-text-primary);
  font: inherit;
  font-size: 14px;
  line-height: 1.75;
}

.plain-footer {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 7px 12px;
  border-top: 1px solid var(--ds-border-subtle);
  font-size: 12px;
  color: var(--ds-text-muted);

  .is-over {
    color: var(--ds-error);
    font-weight: 600;
  }
}

.plain-attachments {
  padding: 10px 12px;
  border-top: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-panel-elevated);
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.plain-att-head {
  font-size: 12px;
  font-weight: 600;
  color: var(--ds-text-secondary);
}

.plain-att-row {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 13px;
  color: var(--ds-text-primary);
}

.plain-att-name {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.plain-att-size {
  font-size: 12px;
  color: var(--ds-text-muted);
}

.plain-att-remove {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 24px;
  padding: 0 8px;
  border-radius: 4px;
  border: 1px solid var(--ds-border-subtle);
  background: transparent;
  color: var(--ds-text-secondary);
  font-size: 12px;
  cursor: pointer;

  &:hover:enabled {
    border-color: var(--ds-error-border);
    background: var(--ds-error-bg);
    color: var(--ds-error);
  }
}

@media (max-width: 680px) {
  .editor-sheet {
    padding: 18px 16px 28px;
  }
}
</style>

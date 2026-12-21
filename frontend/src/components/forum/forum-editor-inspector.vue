<script setup lang="ts">
import {
  AlertCircle,
  Camera,
  CheckCircle2,
  ChevronUp,
  ChevronsRight,
  Circle,
  FileArchive,
  FileCode2,
  Film,
  Image as ImageIcon,
  ImagePlus,
  Package,
  RotateCcw,
  Save,
  Trash2,
  X,
} from '@lucide/vue'
import {computed, ref, watch} from 'vue'
import type {
  DocPublishCheckItem,
  DocSelectableCategory,
  ForumPostDraftModel,
} from './forum-editor-types'
import {resolveForumCategoryTone} from './forum-editor-types'
import ForumMediaImage from './forum-media-image.vue'

// =============== 帖子编辑器右侧发布设置检查器 ===============
// 说明：与资源发布检查器共用同一套骨架（_studio-inspector.scss：300px 宽度、42px 嵌入式两段分段器、统一拖放槽与底部折叠发布检查条）。
// 交互：Markdown 模式下分段切换「发布（板块/封面/草稿）」与「附带（正文资源配额）」；旧版纯文本模式保持单视图顶栏。
// 边界：不捏造不存在的后端字段，每项配置和检查规则严格对齐 submitPost 校验逻辑；审核驳回与修订提示收拢在检查器内不挤压正文。

type PostInspectorTab = 'publish' | 'attachments'

const props = defineProps<{
  readonly draft: ForumPostDraftModel
  readonly selectableCategories: DocSelectableCategory[]
  readonly activeCoverUrl: string
  readonly canRestoreCover: boolean
  readonly imageCount: number
  readonly maxImages: number
  readonly videoLabel: string
  readonly blueprintLabel: string
  readonly modLabel: string
  readonly saveLabel: string
  readonly checks: DocPublishCheckItem[]
  readonly isEditing: boolean
  readonly isOverlay: boolean
}>()

const emit = defineEmits<{
  (event: 'close'): void
  (event: 'select-category', categoryId: number): void
  (event: 'pick-cover'): void
  (event: 'drop-cover-file', file: File): void
  (event: 'restore-cover'): void
  (event: 'remove-cover'): void
  (event: 'insert-images'): void
  (event: 'insert-video'): void
  (event: 'insert-blueprint'): void
  (event: 'insert-mod'): void
  (event: 'insert-save'): void
  (event: 'save-draft'): void
}>()

const activeTab = ref<PostInspectorTab>('publish')
const checklistExpanded = ref(false)
const coverDragOver = ref(false)
const reviewNoticeDismissed = ref(false)

watch(() => props.draft.editingPostId, () => {
  reviewNoticeDismissed.value = false
})

watch(() => props.draft.bodyFormat, (format) => {
  if (format !== 'markdown') activeTab.value = 'publish'
})

const hasAttachmentsTab = computed(() => props.draft.bodyFormat === 'markdown')
const isRejectedEdit = computed(() => props.isEditing && props.draft.editingStatus === 'rejected')
const isPublishedEdit = computed(() => props.isEditing && props.draft.editingStatus === 'published')

const categorySelectOptions = computed(() => props.selectableCategories.map((item) => ({
  label: item.name,
  value: item.id,
})))

const passedCount = computed(() => props.checks.filter((item) => item.status === 'ok').length)
const hasErrorCheck = computed(() => props.checks.some((item) => item.status === 'error'))
const footerTone = computed<'ok' | 'pending' | 'error'>(() => {
  if (hasErrorCheck.value) return 'error'
  return passedCount.value === props.checks.length ? 'ok' : 'pending'
})

const attachmentsTabHasError = computed(() => (
  props.checks.some((item) => item.key === 'resources' && item.status === 'error')
))

function onCoverDragOver(event: DragEvent): void {
  const transfer = event.dataTransfer
  if (!transfer?.types.includes('Files')) return
  coverDragOver.value = !props.draft.submitting
  transfer.dropEffect = props.draft.submitting ? 'none' : 'copy'
}

function onCoverDragLeave(event: DragEvent): void {
  const current = event.currentTarget as HTMLElement | null
  const related = event.relatedTarget as Node | null
  if (!related || (current && !current.contains(related))) {
    coverDragOver.value = false
  }
}

function onCoverDrop(event: DragEvent): void {
  coverDragOver.value = false
  if (props.draft.submitting) return
  const file = event.dataTransfer?.files?.[0]
  if (file) emit('drop-cover-file', file)
}
</script>

<template>
  <!-- ~ 右侧帖子发布设置检查器 -->
  <!-- * 说明：与资源设置检查器保持统一宽度、顶栏分段器、封面拖放样式与底部折叠发布检查条 -->
  <!-- * 交互：可切换板块、拖拽封面、补充正文附带资源、保存草稿或收起面板进入专注写作 -->
  <!-- * 依赖：依赖 _studio-inspector.scss、ForumPostDraftModel 与 ForumMediaImage -->
  <!-- * 边界：窄窗口以浮层模式展示；旧版纯文本帖隐藏「附带」分段并回退单栏标题 -->
  <aside
    class="studio-inspector-rail"
    :class="{'is-overlay': isOverlay}"
    aria-label="发布设置面板"
  >
    <header class="inspector-head">
      <div v-if="hasAttachmentsTab" class="inspector-tabs" role="tablist" aria-label="发布设置视图">
        <button
          type="button"
          role="tab"
          class="inspector-tab"
          :class="{'is-active': activeTab === 'publish'}"
          :aria-selected="activeTab === 'publish'"
          @click="activeTab = 'publish'"
        >
          <span>发布</span>
        </button>

        <button
          type="button"
          role="tab"
          class="inspector-tab"
          :class="{'is-active': activeTab === 'attachments'}"
          :aria-selected="activeTab === 'attachments'"
          @click="activeTab = 'attachments'"
        >
          <span>附带</span>
          <i v-if="attachmentsTabHasError" class="inspector-tab-error-dot" aria-hidden="true" />
        </button>
      </div>
      <span v-else class="inspector-title">发布设置</span>

      <n-tooltip placement="left">
        <template #trigger>
          <button
            type="button"
            class="inspector-close-btn"
            :aria-label="isOverlay ? '关闭发布设置' : '收起发布设置栏'"
            @click="emit('close')"
          >
            <X v-if="isOverlay" :size="15" :stroke-width="1.9" />
            <ChevronsRight v-else :size="15" :stroke-width="1.9" />
          </button>
        </template>
        {{ isOverlay ? '关闭面板' : '收起发布设置' }}
      </n-tooltip>
    </header>

    <div class="inspector-scroll">
      <!-- 编辑审核上下文提示（收拢在检查器内，绝不挤压正文画布） -->
      <Transition name="inspector-notice-fade">
        <div
          v-if="(isRejectedEdit && !reviewNoticeDismissed) || isPublishedEdit"
          class="inspector-notices"
        >
        <div v-if="isRejectedEdit && !reviewNoticeDismissed" class="inspector-notice is-error" role="status">
          <div class="notice-head">
            <AlertCircle :size="13.5" class="notice-icon" aria-hidden="true" />
            <strong>上次审核未通过</strong>
            <button
              type="button"
              class="notice-close"
              aria-label="收起提示"
              @click="reviewNoticeDismissed = true"
            >
              <X :size="12.5" />
            </button>
          </div>
          <p>{{ draft.editingReviewReason || '请根据社区规范修改内容后重新提交审核。' }}</p>
        </div>

        <div v-else-if="isPublishedEdit" class="inspector-notice is-muted" role="status">
          <div class="notice-head">
            <AlertCircle :size="13.5" class="notice-icon" aria-hidden="true" />
            <strong>已发布帖子修订</strong>
          </div>
          <p>保存修改后若站点开启审核，复审通过前将暂不对其他玩家展示，通过后自动恢复并保留原回复。</p>
        </div>
        </div>
      </Transition>

      <!-- ==================== 分段一：发布（板块 / 封面 / 草稿） ==================== -->
      <Transition name="inspector-pane">
        <div v-show="activeTab === 'publish' || !hasAttachmentsTab" role="tabpanel">
        <section class="inspector-section" aria-label="发布板块">
          <div class="section-head">
            <h3>发布板块</h3>
            <span class="section-req">必选</span>
          </div>

          <div
            v-if="selectableCategories.length <= 8"
            class="category-grid"
            role="radiogroup"
            aria-label="选择帖子发布板块"
          >
            <button
              v-for="cat in selectableCategories"
              :key="cat.id"
              type="button"
              role="radio"
              class="cat-option"
              :class="{
                'is-selected': draft.categoryId === cat.id,
                'is-disabled-orig': cat.disabledHint,
              }"
              :aria-checked="draft.categoryId === cat.id"
              :disabled="draft.submitting"
              @click="emit('select-category', cat.id)"
            >
              <i class="cat-dot" :class="resolveForumCategoryTone(cat)" aria-hidden="true" />
              <span class="cat-name">{{ cat.name }}</span>
            </button>
          </div>

          <n-select
            v-else
            :value="draft.categoryId"
            :options="categorySelectOptions"
            size="small"
            placeholder="选择发布板块"
            :disabled="draft.submitting"
            @update:value="(val: number) => emit('select-category', val)"
          />
        </section>

        <section class="inspector-section" aria-label="题图封面">
          <div class="section-head">
            <h3>题图封面</h3>
            <span class="section-hint type-mono">16:9</span>
          </div>

          <Transition name="inspector-swap" mode="out-in">
            <div
              v-if="activeCoverUrl"
              key="cover-preview"
              class="inspector-media-card"
              :class="{'is-over': coverDragOver}"
              @dragover.prevent.stop="onCoverDragOver"
              @dragleave="onCoverDragLeave"
              @drop.prevent.stop="onCoverDrop"
            >
            <div class="inspector-cover-stage">
              <ForumMediaImage
                :src="activeCoverUrl"
                alt="帖子封面预览"
                mode="cover"
                loading="eager"
                :draggable="false"
                keep-placeholder-on-error
              />
            </div>
            <div class="inspector-mini-bar">
              <button type="button" class="mini-action-btn" :disabled="draft.submitting" @click="emit('pick-cover')">
                <Camera :size="12" />
                <span>更换</span>
              </button>
              <button
                v-if="canRestoreCover"
                type="button"
                class="mini-action-btn"
                :disabled="draft.submitting"
                @click="emit('restore-cover')"
              >
                <RotateCcw :size="12" />
                <span>恢复</span>
              </button>
              <button
                type="button"
                class="mini-action-btn is-danger"
                :disabled="draft.submitting"
                @click="emit('remove-cover')"
              >
                <Trash2 :size="12" />
                <span>移除</span>
              </button>
            </div>
          </div>

            <div v-else key="cover-empty" class="upload-slot-stack">
              <button
                type="button"
                class="inspector-dropzone"
                :class="{'is-over': coverDragOver}"
                :disabled="draft.submitting"
                @click="emit('pick-cover')"
                @dragover.prevent.stop="onCoverDragOver"
                @dragleave="onCoverDragLeave"
                @drop.prevent.stop="onCoverDrop"
              >
                <ImagePlus :size="18" :stroke-width="1.65" />
                <span>{{ coverDragOver ? '松开以裁剪封面' : '点击或拖入封面图' }}</span>
                <small>自动裁剪为 960 × 540 横版</small>
              </button>

              <button
                v-if="canRestoreCover"
                type="button"
                class="restore-cover-link"
                :disabled="draft.submitting"
                @click="emit('restore-cover')"
              >
                <RotateCcw :size="12" />
                <span>已标记移除，点此恢复原封面</span>
              </button>
            </div>
          </Transition>
        </section>

        <section v-if="!isEditing" class="inspector-section" aria-label="本地草稿状态">
          <div class="section-head">
            <h3>本地草稿</h3>
            <span v-if="draft.localDraftId > 0" class="section-hint type-mono">#{{ draft.localDraftId }}</span>
          </div>
          <p class="draft-note">
            {{ draft.localDraftId > 0 ? '已关联本地草稿箱条目，按 Ctrl+S 可随时更新保存。' : '草稿仅保存在本机，不占用社区托管配额。' }}
          </p>
          <n-button
            size="small"
            secondary
            block
            :loading="draft.savingDraft"
            :disabled="draft.submitting || draft.croppingCover"
            @click="emit('save-draft')"
          >
            <template #icon><Save :size="13" /></template>
            {{ draft.localDraftId > 0 ? '更新本地草稿' : '保存到草稿箱' }}
          </n-button>
        </section>
        </div>
      </Transition>

      <!-- ==================== 分段二：附带资源（仅 Markdown 帖子） ==================== -->
      <Transition name="inspector-pane">
        <div v-if="hasAttachmentsTab" v-show="activeTab === 'attachments'" role="tabpanel">
        <section class="inspector-section" aria-label="正文附带资源">
          <div class="section-head">
            <h3>附带资源</h3>
            <span class="section-hint">插入光标处</span>
          </div>

          <div class="resource-ledger">
            <div class="ledger-row">
              <ImageIcon :size="14" class="ledger-icon" />
              <div class="ledger-text">
                <span class="ledger-label">图片</span>
                <span class="ledger-val type-mono">{{ imageCount }} / {{ maxImages }}</span>
              </div>
              <button
                type="button"
                class="ledger-btn"
                :disabled="draft.submitting || imageCount >= maxImages"
                @click="emit('insert-images')"
              >
                添加
              </button>
            </div>

            <div class="ledger-row">
              <Film :size="14" class="ledger-icon" />
              <div class="ledger-text">
                <span class="ledger-label">视频</span>
                <span class="ledger-val" :title="videoLabel || '未附带'">{{ videoLabel || '未附带' }}</span>
              </div>
              <button
                type="button"
                class="ledger-btn"
                :disabled="draft.submitting"
                @click="emit('insert-video')"
              >
                {{ videoLabel ? '替换' : '添加' }}
              </button>
            </div>

            <div class="ledger-row">
              <FileCode2 :size="14" class="ledger-icon" />
              <div class="ledger-text">
                <span class="ledger-label">蓝图</span>
                <span class="ledger-val" :title="blueprintLabel || '未附带'">{{ blueprintLabel || '未附带' }}</span>
              </div>
              <button
                type="button"
                class="ledger-btn"
                :disabled="draft.submitting"
                @click="emit('insert-blueprint')"
              >
                {{ blueprintLabel ? '替换' : '添加' }}
              </button>
            </div>

            <div class="ledger-row">
              <Package :size="14" class="ledger-icon" />
              <div class="ledger-text">
                <span class="ledger-label">模组</span>
                <span class="ledger-val" :title="modLabel || '未附带'">{{ modLabel || '未附带' }}</span>
              </div>
              <button
                type="button"
                class="ledger-btn"
                :disabled="draft.submitting"
                @click="emit('insert-mod')"
              >
                {{ modLabel ? '替换' : '添加' }}
              </button>
            </div>

            <div class="ledger-row">
              <FileArchive :size="14" class="ledger-icon" />
              <div class="ledger-text">
                <span class="ledger-label">存档</span>
                <span class="ledger-val" :title="saveLabel || '未附带'">{{ saveLabel || '未附带' }}</span>
              </div>
              <button
                type="button"
                class="ledger-btn"
                :disabled="draft.submitting"
                @click="emit('insert-save')"
              >
                {{ saveLabel ? '替换' : '添加' }}
              </button>
            </div>
          </div>
        </section>
        </div>
      </Transition>
    </div>

    <!-- 底部固定发布检查折叠条 -->
    <footer class="inspector-check-footer">
      <div
        class="check-tray-collapse"
        :class="{'is-open': checklistExpanded}"
        :aria-hidden="!checklistExpanded"
      >
        <div class="check-tray-inner">
          <div class="check-tray">
            <ul class="check-tray-list">
              <li
                v-for="item in checks"
                :key="item.key"
                class="check-tray-row"
                :class="`is-${item.status}`"
              >
                <CheckCircle2 v-if="item.status === 'ok'" :size="13.5" class="check-icon" aria-hidden="true" />
                <AlertCircle v-else-if="item.status === 'error'" :size="13.5" class="check-icon" aria-hidden="true" />
                <Circle v-else :size="13.5" class="check-icon" aria-hidden="true" />
                <div class="check-copy">
                  <span class="check-label">{{ item.label }}</span>
                  <span class="check-detail" :title="item.detail">{{ item.detail }}</span>
                </div>
              </li>
            </ul>
          </div>
        </div>
      </div>

      <button
        type="button"
        class="check-footer-trigger"
        :aria-expanded="checklistExpanded"
        @click="checklistExpanded = !checklistExpanded"
      >
        <span class="check-footer-left" :class="`is-${footerTone}`">
          <CheckCircle2 v-if="footerTone === 'ok'" :size="14" aria-hidden="true" />
          <AlertCircle v-else-if="footerTone === 'error'" :size="14" aria-hidden="true" />
          <Circle v-else :size="14" aria-hidden="true" />
          <span>发布检查</span>
        </span>
        <span class="check-footer-right type-mono">
          <span>{{ passedCount }}/{{ checks.length }}</span>
          <ChevronUp
            :size="14"
            class="check-footer-arrow"
            :class="{'is-open': checklistExpanded}"
            aria-hidden="true"
          />
        </span>
      </button>
    </footer>
  </aside>
</template>

<style scoped lang="scss">
@use "../../styles/studio-inspector" as inspector;

@include inspector.studio-inspector-base;

.category-grid {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.cat-option {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 28px;
  max-width: 100%;
  padding: 0 10px;
  border-radius: 4px;
  border: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-panel-elevated);
  color: var(--ds-text-secondary);
  font: inherit;
  font-size: 12.5px;
  cursor: pointer;
  transition: border-color 140ms ease, background-color 140ms ease, color 140ms ease;

  &:hover:not(:disabled) {
    border-color: var(--ds-border-default);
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

  &:disabled {
    opacity: 0.45;
    cursor: not-allowed;
  }
}

.cat-dot {
  width: 3px;
  height: 11px;
  border-radius: 1px;
  flex-shrink: 0;

  &.tone-brand { background: var(--ds-brand); }
  &.tone-emerald { background: var(--ds-res-on); }
  &.tone-gold { background: var(--ds-folder-accent); }
  &.tone-muted { background: var(--ds-text-muted); }
}

.cat-name {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.draft-note {
  margin: 0;
  font-size: 11.5px;
  line-height: 1.55;
  color: var(--ds-text-muted);
}

.resource-ledger {
  display: flex;
  flex-direction: column;
}

.ledger-row {
  display: flex;
  align-items: center;
  gap: 8px;
  min-height: 34px;
  padding: 5px 0;
  border-bottom: 1px solid var(--ds-border-subtle);

  &:last-child {
    border-bottom: none;
    padding-bottom: 0;
  }

  &:first-child {
    padding-top: 0;
  }
}

.ledger-icon {
  color: var(--ds-text-secondary);
  flex-shrink: 0;
}

.ledger-text {
  flex: 1;
  min-width: 0;
  display: flex;
  align-items: center;
  gap: 8px;
}

.ledger-label {
  font-size: 12px;
  font-weight: 500;
  color: var(--ds-text-primary);
  flex-shrink: 0;
}

.ledger-val {
  flex: 1;
  min-width: 0;
  font-size: 11.5px;
  color: var(--ds-text-muted);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.ledger-btn {
  display: inline-flex;
  align-items: center;
  gap: 2px;
  height: 24px;
  padding: 0 7px;
  border: 1px solid transparent;
  border-radius: 3px;
  background: transparent;
  color: var(--ds-text-secondary);
  font: inherit;
  font-size: 11.5px;
  font-weight: 500;
  cursor: pointer;
  flex-shrink: 0;
  transition: border-color 140ms ease, background-color 140ms ease, color 140ms ease;

  &:hover:not(:disabled) {
    border-color: var(--ds-border-subtle);
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }

  &:disabled {
    opacity: 0.4;
    cursor: not-allowed;
  }
}
</style>

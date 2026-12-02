<script setup lang="ts">
import {
  AlertTriangle,
  ChevronDown,
  ChevronRight,
  ChevronsLeft,
  FileArchive,
  FileCode2,
  Film,
  Heading2,
  Image as ImageIcon,
  LocateFixed,
  Package,
  Plus,
  Trash2,
} from '@lucide/vue'
import {computed, ref, watch} from 'vue'
import type {DocAttachmentItem, DocOutlineHeading, DocOutlineTab} from './forum-editor-types'

// =============== 文档左侧悬浮大纲与附件卡片 ===============
// 说明：贴靠写作画布左侧的悬浮卡片，高度随内容自适应（不铺满整列），提供实时可折叠多级标题目录与正文附件资产清单双标签。
// 交互：点击标题平滑滚动至对应段落并聚焦；点击折叠箭头收起/展开子标题；附件页支持定位、插入与移除；支持一键收起为左上角唤出按钮。
// 边界：内容超出可视高度时仅内部滚动，始终保留上下呼吸间距；旧版纯文本帖无标题结构时自动展示说明态。

const props = defineProps<{
  readonly headings: DocOutlineHeading[]
  readonly activeHeadingId: string
  readonly attachments: DocAttachmentItem[]
  readonly activeTab: DocOutlineTab
  readonly isPlainMode: boolean
  readonly disabled: boolean
  readonly imageCount: number
  readonly maxImages: number
}>()

const emit = defineEmits<{
  (event: 'update:activeTab', tab: DocOutlineTab): void
  (event: 'collapse'): void
  (event: 'jump-heading', heading: DocOutlineHeading): void
  (event: 'insert-heading'): void
  (event: 'locate-attachment', slot: string): void
  (event: 'insert-attachment', slot: string): void
  (event: 'remove-attachment', item: DocAttachmentItem): void
}>()

// =============== 目录折叠状态管理 ===============
// 说明：按标题索引记录已收起的父标题，文档大纲长度大幅收缩时自动清理越界记录。
const collapsedIndexes = ref<Set<number>>(new Set())

watch(() => props.headings.length, (len) => {
  if (collapsedIndexes.value.size === 0) return
  const next = new Set<number>()
  for (const idx of collapsedIndexes.value) {
    if (idx < len) next.add(idx)
  }
  collapsedIndexes.value = next
})

function toggleHeadingFold(index: number): void {
  const next = new Set(collapsedIndexes.value)
  if (next.has(index)) {
    next.delete(index)
  } else {
    next.add(index)
  }
  collapsedIndexes.value = next
}

function isHiddenByAncestor(heading: DocOutlineHeading): boolean {
  let cursor = heading.parentIndex
  let guard = 0
  while (cursor !== null && guard < 16) {
    if (collapsedIndexes.value.has(cursor)) return true
    cursor = props.headings[cursor]?.parentIndex ?? null
    guard += 1
  }
  return false
}

const visibleHeadings = computed(() => props.headings.filter((item) => !isHiddenByAncestor(item)))

const warningAttachmentCount = computed(() => (
  props.attachments.filter((item) => !item.referenced || item.isTakenDown).length
))
</script>

<template>
  <!-- ~ 左侧悬浮文档大纲与附件卡片 -->
  <!-- * 说明：贴靠工作台左侧的自适应高度悬浮卡片，顶部提供收起按钮与「目录 / 附件」轻量下划线标签，下方按内容高度自适应并在超长时内部滚动 -->
  <!-- * 交互：支持父级标题折叠、点击跳转正文、定位或清理未引用/已下架附件 -->
  <!-- * 边界：无标题或无附件时保持紧凑引导高度，不纵向铺满整个画布左侧 -->
  <aside class="doc-outline-rail" aria-label="文档目录与附件导航">
    <header class="rail-header">
      <n-tooltip placement="right">
        <template #trigger>
          <button
            type="button"
            class="rail-collapse-btn"
            aria-label="收起左侧目录栏"
            @click="emit('collapse')"
          >
            <ChevronsLeft :size="15" :stroke-width="1.9" />
          </button>
        </template>
        收起目录栏
      </n-tooltip>

      <div class="rail-tabs" role="tablist" aria-label="导航视图切换">
        <button
          type="button"
          role="tab"
          class="rail-tab"
          :class="{'is-active': activeTab === 'outline'}"
          :aria-selected="activeTab === 'outline'"
          @click="emit('update:activeTab', 'outline')"
        >
          <span>目录</span>
          <span v-if="headings.length > 0" class="tab-count type-mono">{{ headings.length }}</span>
        </button>

        <button
          type="button"
          role="tab"
          class="rail-tab"
          :class="{'is-active': activeTab === 'attachments'}"
          :aria-selected="activeTab === 'attachments'"
          @click="emit('update:activeTab', 'attachments')"
        >
          <span>附件</span>
          <span v-if="attachments.length > 0" class="tab-count type-mono">{{ attachments.length }}</span>
          <i v-if="warningAttachmentCount > 0" class="tab-alert-dot" aria-label="存在待处理附件" />
        </button>
      </div>
    </header>

    <!-- 目录视图 -->
    <div v-if="activeTab === 'outline'" class="rail-body">
      <div v-if="isPlainMode" class="rail-empty">
        <p class="empty-title">纯文本旧帖</p>
        <p class="empty-desc">旧版纯文本帖子不包含标题大纲结构，可直接编辑正文或管理右侧附件。</p>
      </div>

      <div v-else-if="headings.length === 0" class="rail-empty">
        <p class="empty-title">暂无目录结构</p>
        <p class="empty-desc">在正文中插入一级至四级标题，或输入 <code>## 标题</code>，此处会自动生成可跳转大纲。</p>
        <button
          type="button"
          class="empty-action-btn"
          :disabled="disabled"
          @click="emit('insert-heading')"
        >
          <Heading2 :size="14" />
          <span>插入二级标题</span>
        </button>
      </div>

      <nav v-else class="outline-tree" aria-label="正文标题目录">
        <div
          v-for="item in visibleHeadings"
          :key="item.id"
          class="outline-row"
          :class="{
            'is-active': activeHeadingId === item.id,
            [`depth-${item.depth}`]: true,
          }"
        >
          <button
            v-if="item.hasChildren"
            type="button"
            class="fold-btn"
            :aria-label="collapsedIndexes.has(item.index) ? '展开子目录' : '收起子目录'"
            @click.stop="toggleHeadingFold(item.index)"
          >
            <ChevronRight v-if="collapsedIndexes.has(item.index)" :size="12" :stroke-width="2" />
            <ChevronDown v-else :size="12" :stroke-width="2" />
          </button>
          <span v-else class="fold-spacer" aria-hidden="true" />

          <button
            type="button"
            class="outline-link"
            :title="item.text"
            @click="emit('jump-heading', item)"
          >
            <span class="outline-text">{{ item.text }}</span>
          </button>
        </div>
      </nav>
    </div>

    <!-- 附件资产清单视图 -->
    <div v-else class="rail-body">
      <div class="attachment-summary">
        <span>图片 <strong class="type-mono">{{ imageCount }}/{{ maxImages }}</strong></span>
        <span>总计 <strong class="type-mono">{{ attachments.length }}</strong> 项</span>
      </div>

      <div v-if="attachments.length === 0" class="rail-empty">
        <p class="empty-title">尚未附带资源</p>
        <p class="empty-desc">通过上方工具栏或右侧发布面板添加截图、演示视频、蓝图、模组或存档。</p>
      </div>

      <ul v-else class="attachment-list">
        <li
          v-for="item in attachments"
          :key="item.slot"
          class="attachment-item"
          :class="{'is-warning': !item.referenced || item.isTakenDown}"
        >
          <div class="att-thumb">
            <img v-if="item.kind === 'image' && item.previewUrl" :src="item.previewUrl" :alt="item.label" />
            <AlertTriangle v-else-if="item.isTakenDown" :size="15" />
            <ImageIcon v-else-if="item.kind === 'image'" :size="15" />
            <Film v-else-if="item.kind === 'video'" :size="15" />
            <FileCode2 v-else-if="item.kind === 'blueprint'" :size="15" />
            <Package v-else-if="item.kind === 'mod'" :size="15" />
            <FileArchive v-else :size="15" />
          </div>

          <div class="att-info">
            <div class="att-name" :title="item.label">{{ item.label }}</div>
            <div class="att-meta">
              <span v-if="item.isTakenDown" class="att-state is-danger">已下架，请移除</span>
              <span v-else-if="!item.referenced" class="att-state is-warn">未插入正文</span>
              <span v-else>{{ item.detail }}</span>
            </div>
          </div>

          <div class="att-actions">
            <button
              v-if="!item.referenced && !item.isRemote && !item.isTakenDown"
              type="button"
              class="att-btn is-accent"
              title="插入到正文"
              aria-label="插入到正文"
              :disabled="disabled"
              @click="emit('insert-attachment', item.slot)"
            >
              <Plus :size="13" />
            </button>
            <button
              v-else-if="item.referenced"
              type="button"
              class="att-btn"
              title="定位到正文位置"
              aria-label="定位到正文位置"
              @click="emit('locate-attachment', item.slot)"
            >
              <LocateFixed :size="13" />
            </button>
            <button
              type="button"
              class="att-btn is-danger"
              title="移除此资源"
              aria-label="移除此资源"
              :disabled="disabled"
              @click="emit('remove-attachment', item)"
            >
              <Trash2 :size="13" />
            </button>
          </div>
        </li>
      </ul>
    </div>
  </aside>
</template>

<style scoped lang="scss">
.doc-outline-rail {
  display: flex;
  flex-direction: column;
  width: 232px;
  height: auto;
  min-height: 0;
  border: 1px solid var(--ds-border-default);
  border-radius: 6px;
  background: var(--ds-bg-panel);
  overflow: hidden;
  user-select: none;
}

.rail-header {
  display: flex;
  align-items: center;
  gap: 6px;
  height: 38px;
  padding: 0 10px 0 8px;
  border-bottom: 1px solid var(--ds-border-subtle);
  flex-shrink: 0;
}

.rail-collapse-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 26px;
  height: 26px;
  padding: 0;
  border: none;
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-muted);
  cursor: pointer;
  flex-shrink: 0;
  transition: background-color 140ms ease, color 140ms ease;

  &:hover {
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }
}

.rail-tabs {
  display: flex;
  align-items: stretch;
  gap: 14px;
  height: 100%;
  min-width: 0;
}

.rail-tab {
  position: relative;
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 0 2px;
  border: none;
  background: transparent;
  color: var(--ds-text-muted);
  font: inherit;
  font-size: 13px;
  font-weight: 500;
  cursor: pointer;
  transition: color 140ms ease;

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
      bottom: 0;
      height: 2px;
      background: var(--ds-brand);
    }
  }
}

.tab-count {
  display: inline-flex;
  align-items: center;
  font-size: 11px;
  line-height: 1;
  color: var(--ds-text-muted);
}

.tab-alert-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: var(--ds-warning);
}

.rail-body {
  flex: 0 1 auto;
  min-height: 0;
  overflow-y: auto;
  padding: 10px 10px 12px;
}

.outline-tree {
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.outline-row {
  display: flex;
  align-items: center;
  min-height: 30px;
  border-radius: 4px;
  color: var(--ds-text-secondary);
  transition: background-color 140ms ease, color 140ms ease;

  &.depth-0 {
    padding-left: 2px;
    font-weight: 500;
  }

  &.depth-1 {
    padding-left: 14px;
  }

  &.depth-2 {
    padding-left: 26px;
  }

  &.depth-3 {
    padding-left: 38px;
  }

  &:hover {
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }

  &.is-active {
    background: var(--ds-active-bg);
    color: var(--ds-brand);

    .outline-text {
      font-weight: 600;
    }
  }
}

.fold-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 20px;
  height: 20px;
  padding: 0;
  border: none;
  border-radius: 3px;
  background: transparent;
  color: var(--ds-text-muted);
  cursor: pointer;
  flex-shrink: 0;

  &:hover {
    color: var(--ds-text-primary);
    background: var(--ds-hover-bg);
  }
}

.fold-spacer {
  width: 14px;
  flex-shrink: 0;
}

.outline-link {
  flex: 1;
  min-width: 0;
  display: flex;
  align-items: center;
  height: 30px;
  padding: 0 8px 0 2px;
  border: none;
  background: transparent;
  color: inherit;
  font: inherit;
  font-size: 13px;
  text-align: left;
  cursor: pointer;
}

.outline-text {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.rail-empty {
  padding: 8px 6px 6px;
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.empty-title {
  margin: 0;
  font-size: 13px;
  font-weight: 600;
  color: var(--ds-text-primary);
}

.empty-desc {
  margin: 0;
  font-size: 12px;
  line-height: 1.65;
  color: var(--ds-text-muted);

  code {
    padding: 1px 4px;
    border-radius: 3px;
    background: var(--ds-active-bg);
    color: var(--ds-text-primary);
    font-size: 11px;
  }
}

.empty-action-btn {
  margin-top: 4px;
  align-self: flex-start;
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 28px;
  padding: 0 10px;
  border: 1px solid var(--ds-border-default);
  border-radius: 4px;
  background: var(--ds-bg-panel-elevated);
  color: var(--ds-text-primary);
  font: inherit;
  font-size: 12px;
  cursor: pointer;
  transition: border-color 140ms ease, background-color 140ms ease;

  &:hover:not(:disabled) {
    border-color: var(--ds-border-strong);
    background: var(--ds-hover-bg);
  }

  &:disabled {
    opacity: 0.45;
    cursor: not-allowed;
  }
}

.attachment-summary {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 0 4px 10px;
  margin-bottom: 8px;
  border-bottom: 1px solid var(--ds-border-subtle);
  font-size: 12px;
  color: var(--ds-text-muted);

  strong {
    color: var(--ds-text-primary);
    font-weight: 600;
  }
}

.attachment-list {
  list-style: none;
  margin: 0;
  padding: 0;
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.attachment-item {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 7px 8px;
  border-radius: 4px;
  border: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-panel-elevated);
  transition: border-color 140ms ease;

  &.is-warning {
    border-color: var(--ds-warning-border);
    background: var(--ds-warning-bg);
  }
}

.att-thumb {
  width: 32px;
  height: 32px;
  border-radius: 4px;
  border: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-panel);
  color: var(--ds-text-secondary);
  display: flex;
  align-items: center;
  justify-content: center;
  overflow: hidden;
  flex-shrink: 0;

  img {
    width: 100%;
    height: 100%;
    object-fit: cover;
  }
}

.att-info {
  flex: 1;
  min-width: 0;
}

.att-name {
  font-size: 12.5px;
  font-weight: 500;
  color: var(--ds-text-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.att-meta {
  margin-top: 2px;
  font-size: 11px;
  color: var(--ds-text-muted);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.att-state.is-warn {
  color: var(--ds-warning);
  font-weight: 600;
}

.att-state.is-danger {
  color: var(--ds-error);
  font-weight: 600;
}

.att-actions {
  display: inline-flex;
  align-items: center;
  gap: 2px;
  flex-shrink: 0;
}

.att-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 24px;
  height: 24px;
  padding: 0;
  border: none;
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-muted);
  cursor: pointer;
  transition: background-color 140ms ease, color 140ms ease;

  &:hover:not(:disabled) {
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }

  &.is-accent {
    color: var(--ds-warning);
  }

  &.is-danger:hover:not(:disabled) {
    background: var(--ds-error-bg);
    color: var(--ds-error);
  }

  &:disabled {
    opacity: 0.4;
    cursor: not-allowed;
  }
}
</style>

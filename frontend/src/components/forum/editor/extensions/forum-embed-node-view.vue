<script setup lang="ts">
import {AlertTriangle, Globe, Pencil, ShieldCheck, Trash2} from '@lucide/vue'
import {NodeViewWrapper, type NodeViewProps} from '@tiptap/vue-3'
import {computed} from 'vue'
import type {ForumDraftBindings, ForumEmbedDraft} from '../../../../types/forum'
import {extractEmbedHostname, formatEmbedWidthModeLabel} from '../../content/forum-block-meta'

// =============== 编辑器内嵌内联页面块节点视图 ===============
// 说明：在 TipTap 所见即所得正文中渲染清晰的网页配置预览卡，支持直接点击「编辑」重开配置弹窗或「删除」移除节点。
// 边界：不加载真实 iframe；已下架或未绑定槽位展示警示占位并保留移除入口。

const props = defineProps<NodeViewProps>()

const slot = computed(() => String(props.node.attrs.slot || ''))
const bindings = computed<ForumDraftBindings>(() => {
  const getter = props.extension.options?.getBindings as (() => ForumDraftBindings) | undefined
  return getter ? getter() : {
    images: {}, videos: {}, blueprints: {}, mods: {}, saves: {},
    embeds: {}, surveys: {}, remoteEmbeds: {}, remoteSurveys: {}, surveyUpdates: [],
  }
})

const embedData = computed<ForumEmbedDraft | null>(() => (
  bindings.value.embeds[slot.value] ?? bindings.value.remoteEmbeds[slot.value] ?? null
))

const isTakenDown = computed(() => Boolean(
  !embedData.value
  && bindings.value.takenDownRichBlocks?.some((blk) => blk.type === 'embed' && String(blk.embedId) === slot.value),
))

const hostname = computed(() => (embedData.value ? extractEmbedHostname(embedData.value.url) : ''))
const displayTitle = computed(() => embedData.value?.title?.trim() || hostname.value || '内联页面')
const canEdit = computed(() => Boolean(
  embedData.value
  && props.editor?.isEditable
  && typeof props.extension.options?.onEditSlot === 'function',
))

function handleEdit(): void {
  const onEdit = props.extension.options?.onEditSlot as ((slot: string) => void) | undefined
  if (onEdit && slot.value) onEdit(slot.value)
}

function handleRemove(): void {
  props.deleteNode()
}
</script>

<template>
  <!-- ~ 编辑器内嵌网页块预览卡 -->
  <NodeViewWrapper
    class="forum-rich-node"
    :class="{'is-selected': selected, 'is-warning': !embedData}"
    :data-slot="slot"
    contenteditable="false"
  >
    <div v-if="embedData" class="rich-card">
      <span class="rich-icon" aria-hidden="true">
        <Globe :size="17" :stroke-width="1.75" />
      </span>
      <div class="rich-main">
        <div class="rich-top">
          <span class="rich-kind-pill">内联页面</span>
          <strong class="rich-title" :title="displayTitle">{{ displayTitle }}</strong>
          <span class="rich-safe-badge">
            <ShieldCheck :size="11.5" aria-hidden="true" />
            <span>默认收起沙箱</span>
          </span>
        </div>
        <div class="rich-meta">
          <span class="rich-url type-mono" :title="embedData.url">{{ embedData.url }}</span>
          <span class="meta-dot" aria-hidden="true">·</span>
          <span>{{ formatEmbedWidthModeLabel(embedData.widthMode) }}</span>
          <span class="meta-dot" aria-hidden="true">·</span>
          <span class="type-mono">{{ embedData.widthMode === 'ratio16x9' ? '16:9' : `${embedData.height}px` }}</span>
        </div>
      </div>
      <div class="rich-actions">
        <button
          v-if="canEdit"
          type="button"
          class="rich-act-btn"
          title="编辑内联页面配置"
          @click.stop="handleEdit"
        >
          <Pencil :size="12.5" />
          <span>编辑</span>
        </button>
        <button
          v-if="editor?.isEditable"
          type="button"
          class="rich-act-btn is-danger"
          title="移除此内联页面"
          @click.stop="handleRemove"
        >
          <Trash2 :size="12.5" />
          <span>删除</span>
        </button>
      </div>
    </div>

    <div v-else class="rich-card is-unbound">
      <span class="rich-icon is-warn" aria-hidden="true">
        <AlertTriangle :size="16" />
      </span>
      <div class="rich-main">
        <strong class="rich-title">{{ isTakenDown ? '内联页面已被版务下架' : '未绑定的内联页面占位' }}</strong>
        <div class="rich-meta">
          <span>{{ isTakenDown ? '保留将显示已下架占位，也可从正文移除。' : `槽位 ${slot} 缺少配置数据，建议删除后重新插入。` }}</span>
        </div>
      </div>
      <div class="rich-actions">
        <button
          v-if="editor?.isEditable"
          type="button"
          class="rich-act-btn is-danger"
          @click.stop="handleRemove"
        >
          <Trash2 :size="12.5" />
          <span>删除</span>
        </button>
      </div>
    </div>
  </NodeViewWrapper>
</template>

<style scoped lang="scss">
.forum-rich-node {
  margin: 12px 0;
  user-select: none;

  &.is-selected .rich-card {
    border-color: var(--ds-brand);
    box-shadow: 0 0 0 1px var(--ds-brand);
  }
}

.rich-card {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 10px 12px;
  border: 1px solid var(--ds-border-default);
  border-radius: 4px;
  background: var(--ds-bg-panel);
  transition: border-color 140ms ease, background-color 140ms ease;

  &.is-unbound {
    border-style: dashed;
    border-color: var(--ds-warning-border);
    background: var(--ds-warning-bg);
  }
}

.rich-icon {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 34px;
  height: 34px;
  border-radius: 4px;
  border: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-panel-elevated);
  color: var(--ds-brand);
  flex-shrink: 0;

  &.is-warn {
    color: var(--ds-warning);
  }
}

.rich-main {
  flex: 1;
  min-width: 0;
}

.rich-top {
  display: flex;
  align-items: center;
  gap: 7px;
  min-width: 0;
}

.rich-kind-pill {
  flex-shrink: 0;
  padding: 0 6px;
  border: 1px solid var(--ds-border-default);
  border-radius: 3px;
  background: var(--ds-bg-panel-elevated);
  color: var(--ds-text-secondary);
  font-size: 11px;
  font-weight: 600;
  line-height: 18px;
}

.rich-title {
  font-size: 13.5px;
  font-weight: 600;
  color: var(--ds-text-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.rich-safe-badge {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  flex-shrink: 0;
  color: var(--ds-success);
  font-size: 11px;
}

.rich-meta {
  display: flex;
  align-items: center;
  gap: 6px;
  margin-top: 3px;
  font-size: 11.5px;
  color: var(--ds-text-muted);
  min-width: 0;
}

.rich-url {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  max-width: 360px;
}

.meta-dot {
  opacity: 0.45;
  flex-shrink: 0;
}

.rich-actions {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  flex-shrink: 0;
}

.rich-act-btn {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 26px;
  padding: 0 8px;
  border: 1px solid var(--ds-border-default);
  border-radius: 4px;
  background: var(--ds-bg-panel-elevated);
  color: var(--ds-text-secondary);
  font: inherit;
  font-size: 12px;
  cursor: pointer;
  transition: border-color 140ms ease, background-color 140ms ease, color 140ms ease;

  &:hover {
    border-color: var(--ds-border-strong);
    color: var(--ds-text-primary);
  }

  &.is-danger:hover {
    border-color: var(--ds-error-border);
    background: var(--ds-error-bg);
    color: var(--ds-error);
  }
}
</style>

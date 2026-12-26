<script setup lang="ts">
import {Icon} from '@iconify/vue'
import trophyIcon from '@iconify-icons/game-icons/trophy-cup'
import {NodeViewWrapper, type NodeViewProps} from '@tiptap/vue-3'
import {computed, onMounted} from 'vue'
import {useForumCodex} from '../../../../composables/forum/useForumCodex'
import type {ForumCodexKind, ForumCodexMode} from '../../../../types/forum'
import EntryIcon from '../../../dysonSphere/encyclopedia/entry-icon.vue'
import {FORUM_CODEX_KIND_LABELS, resolveForumCodexEntrySync} from '../../content/forum-codex-meta'

// =============== 编辑器内嵌游戏图鉴行内节点视图 ===============
// 说明：在 TipTap 所见即所得正文中直接渲染 6 类游戏图鉴的真实精灵图图标，支持「图标 + 名称徽章」与「纯图标」双样式。
// 边界：尚未加载完成或遇到未收录 ID 时优雅回退为类别图标与作者快照名称，不阻断编辑。

const props = defineProps<NodeViewProps>()

const {ready, load} = useForumCodex()

onMounted(() => {
  void load()
})

const kind = computed<ForumCodexKind>(() => (props.node.attrs.kind || 'item') as ForumCodexKind)
const id = computed(() => String(props.node.attrs.id || ''))
const mode = computed<ForumCodexMode>(() => (props.node.attrs.mode === 'icon' ? 'icon' : 'badge'))
const label = computed(() => String(props.node.attrs.label || id.value || '图鉴'))

const resolvedEntry = computed(() => {
  void ready.value
  return resolveForumCodexEntrySync(kind.value, id.value)
})

const iconSize = computed(() => (mode.value === 'icon' ? 20 : 16))
const tooltipTitle = computed(() => `${FORUM_CODEX_KIND_LABELS[kind.value] ?? '图鉴'} · ${label.value}`)
</script>

<template>
  <!-- ~ 编辑器行内图鉴微徽章 -->
  <NodeViewWrapper
    as="span"
    class="forum-editor-codex"
    :class="[
      `is-mode-${mode}`,
      `is-kind-${kind}`,
      {'is-selected': selected},
    ]"
    :title="tooltipTitle"
    contenteditable="false"
  >
    <span class="codex-node-icon" :class="{'is-achievement': kind === 'achievement'}" aria-hidden="true">
      <EntryIcon v-if="resolvedEntry" :entry="resolvedEntry" :size="iconSize" />
      <Icon v-else-if="kind === 'achievement'" :icon="trophyIcon" :width="iconSize - 2" :height="iconSize - 2" />
      <span v-else class="codex-node-glyph">◈</span>
    </span>
    <span v-if="mode === 'badge'" class="codex-node-label">{{ label }}</span>
  </NodeViewWrapper>
</template>

<style scoped lang="scss">
.forum-editor-codex {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  vertical-align: -3px;
  margin: 0 2px;
  padding: 1px 6px 1px 4px;
  border: 1px solid var(--ds-border-default);
  border-radius: 3px;
  background: var(--ds-bg-panel);
  color: var(--ds-text-primary);
  font-size: 12.5px;
  font-weight: 500;
  line-height: 1.4;
  user-select: none;
  white-space: nowrap;
  transition: border-color 140ms ease, background-color 140ms ease;

  &.is-mode-icon {
    padding: 1px 3px;
    vertical-align: -5px;
  }

  &.is-kind-achievement {
    border-color: var(--ds-warning-border);
    background: var(--ds-warning-bg);
  }

  &.is-selected {
    border-color: var(--ds-brand);
    box-shadow: 0 0 0 1px var(--ds-brand);
  }
}

.codex-node-icon {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  flex-shrink: 0;

  &.is-achievement {
    color: var(--ds-warning);
  }
}

.codex-node-glyph {
  font-size: 12px;
  line-height: 1;
  color: var(--ds-text-muted);
}

.codex-node-label {
  max-width: 180px;
  overflow: hidden;
  text-overflow: ellipsis;
}
</style>

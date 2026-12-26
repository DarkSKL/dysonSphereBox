<script setup lang="ts">
import {AlertTriangle, BarChart3, Lock, Pencil, PieChart, Trash2, TrendingUp} from '@lucide/vue'
import {NodeViewWrapper, type NodeViewProps} from '@tiptap/vue-3'
import {computed} from 'vue'
import type {ForumDraftBindings, ForumSurveyDraft} from '../../../../types/forum'
import {formatSurveyChartLabel, formatSurveyQuestionTypeLabel} from '../../content/forum-block-meta'

// =============== 编辑器内嵌收集表块节点视图 ===============
// 说明：在 TipTap 所见即所得正文中渲染收集表摘要预览卡（标题、题型、默认图表与选项预览），支持一键重开弹窗编辑或删除。
// 边界：编辑已有远端收集表时合并已暂存的 surveyUpdates 增量，若已有填报记录则展示结构锁定提示。

const props = defineProps<NodeViewProps>()

const slot = computed(() => String(props.node.attrs.slot || ''))
const bindings = computed<ForumDraftBindings>(() => {
  const getter = props.extension.options?.getBindings as (() => ForumDraftBindings) | undefined
  return getter ? getter() : {
    images: {}, videos: {}, blueprints: {}, mods: {}, saves: {},
    embeds: {}, surveys: {}, remoteEmbeds: {}, remoteSurveys: {}, surveyUpdates: [],
  }
})

const remoteSurvey = computed(() => bindings.value.remoteSurveys[slot.value] ?? null)
const stagedUpdate = computed(() => bindings.value.surveyUpdates.find((item) => String(item.id) === slot.value) ?? null)

const effectiveSurvey = computed<ForumSurveyDraft | null>(() => {
  const local = bindings.value.surveys[slot.value]
  if (local) return local
  const remote = remoteSurvey.value
  if (!remote) return null
  return {
    title: stagedUpdate.value?.title ?? remote.title,
    description: stagedUpdate.value?.description ?? remote.description,
    questionType: stagedUpdate.value?.questionType ?? remote.questionType,
    maxChoices: stagedUpdate.value?.maxChoices ?? remote.maxChoices,
    defaultChart: stagedUpdate.value?.defaultChart ?? remote.defaultChart,
    options: stagedUpdate.value?.options ?? remote.options,
    allowChange: stagedUpdate.value?.allowChange ?? remote.allowChange,
    resultVisibility: stagedUpdate.value?.resultVisibility ?? remote.resultVisibility,
    deadline: stagedUpdate.value?.deadline !== undefined ? stagedUpdate.value.deadline : remote.deadline,
  }
})

const isTakenDown = computed(() => Boolean(
  !effectiveSurvey.value
  && bindings.value.takenDownRichBlocks?.some((blk) => blk.type === 'survey' && String(blk.surveyId) === slot.value),
))

const responseCount = computed(() => remoteSurvey.value?.responseCount ?? 0)
const canEdit = computed(() => Boolean(
  effectiveSurvey.value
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
  <!-- ~ 编辑器内嵌收集表预览卡 -->
  <NodeViewWrapper
    class="forum-rich-node"
    :class="{'is-selected': selected, 'is-warning': !effectiveSurvey}"
    :data-slot="slot"
    contenteditable="false"
  >
    <div v-if="effectiveSurvey" class="rich-card">
      <div class="survey-head">
        <span class="rich-icon" aria-hidden="true">
          <PieChart v-if="effectiveSurvey.defaultChart === 'pie'" :size="17" :stroke-width="1.8" />
          <TrendingUp v-else-if="effectiveSurvey.defaultChart === 'line'" :size="17" :stroke-width="1.8" />
          <BarChart3 v-else :size="17" :stroke-width="1.8" />
        </span>

        <div class="rich-main">
          <div class="rich-top">
            <span class="rich-kind-pill">收集表</span>
            <strong class="rich-title" :title="effectiveSurvey.title">{{ effectiveSurvey.title }}</strong>
            <span v-if="responseCount > 0" class="locked-chip">
              <Lock :size="11" aria-hidden="true" />
              <span>已有 {{ responseCount }} 人填报</span>
            </span>
          </div>
          <div class="rich-meta">
            <span>{{ formatSurveyQuestionTypeLabel(effectiveSurvey.questionType, effectiveSurvey.maxChoices) }}</span>
            <span class="meta-dot" aria-hidden="true">·</span>
            <span>默认{{ formatSurveyChartLabel(effectiveSurvey.defaultChart) }}</span>
            <span class="meta-dot" aria-hidden="true">·</span>
            <span>{{ effectiveSurvey.resultVisibility === 'afterSubmit' ? '提交后可见' : '实时可见' }}</span>
            <span class="meta-dot" aria-hidden="true">·</span>
            <span>{{ effectiveSurvey.allowChange ? '允许修改' : '单次锁定' }}</span>
          </div>
        </div>

        <div class="rich-actions">
          <button
            v-if="canEdit"
            type="button"
            class="rich-act-btn"
            title="编辑收集表配置"
            @click.stop="handleEdit"
          >
            <Pencil :size="12.5" />
            <span>编辑</span>
          </button>
          <button
            v-if="editor?.isEditable"
            type="button"
            class="rich-act-btn is-danger"
            title="删除此收集表"
            @click.stop="handleRemove"
          >
            <Trash2 :size="12.5" />
            <span>删除</span>
          </button>
        </div>
      </div>

      <div v-if="effectiveSurvey.options.length" class="survey-options-preview">
        <span
          v-for="(opt, idx) in effectiveSurvey.options.slice(0, 5)"
          :key="opt.key"
          class="opt-chip"
        >
          <em class="type-mono">{{ idx + 1 }}</em>
          <span>{{ opt.label }}</span>
        </span>
        <span v-if="effectiveSurvey.options.length > 5" class="opt-more type-mono">
          +{{ effectiveSurvey.options.length - 5 }} 项
        </span>
      </div>
    </div>

    <div v-else class="rich-card is-unbound">
      <div class="survey-head">
        <span class="rich-icon is-warn" aria-hidden="true">
          <AlertTriangle :size="16" />
        </span>
        <div class="rich-main">
          <strong class="rich-title">{{ isTakenDown ? '收集表已被版务下架' : '未绑定的收集表占位' }}</strong>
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
  flex-direction: column;
  gap: 8px;
  padding: 10px 12px;
  border: 1px solid var(--ds-border-default);
  border-radius: 4px;
  background: var(--ds-bg-panel);
  transition: border-color 140ms ease;

  &.is-unbound {
    border-style: dashed;
    border-color: var(--ds-warning-border);
    background: var(--ds-warning-bg);
  }
}

.survey-head {
  display: flex;
  align-items: center;
  gap: 12px;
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

.locked-chip {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  flex-shrink: 0;
  padding: 0 6px;
  border: 1px solid var(--ds-warning-border);
  border-radius: 3px;
  background: var(--ds-warning-bg);
  color: var(--ds-warning);
  font-size: 11px;
  line-height: 18px;
}

.rich-meta {
  display: flex;
  align-items: center;
  gap: 6px;
  margin-top: 3px;
  font-size: 11.5px;
  color: var(--ds-text-muted);
  flex-wrap: wrap;
}

.meta-dot {
  opacity: 0.45;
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

.survey-options-preview {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
  padding-top: 8px;
  border-top: 1px solid var(--ds-border-subtle);
}

.opt-chip {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  max-width: 200px;
  padding: 2px 7px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 3px;
  background: var(--ds-bg-panel-elevated);
  color: var(--ds-text-secondary);
  font-size: 11.5px;

  em {
    font-style: normal;
    font-size: 10.5px;
    color: var(--ds-text-muted);
  }

  span {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
}

.opt-more {
  font-size: 11px;
  color: var(--ds-text-muted);
}
</style>

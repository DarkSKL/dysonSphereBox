<script setup lang="ts">
import {computed, onDeactivated} from 'vue'
import {ArrowLeft, Gamepad2, ChevronDown, ChevronUp, ListTree, PanelLeftClose, PanelLeftOpen, Settings, SquarePen} from '@lucide/vue'
import {useControlChat} from '../../../composables/useControlChat'
import {useRouter} from 'vue-router'
import {GAME_ASSISTANT_PATH} from '../../../services/control-navigation'
import ChatSettings from './chat-settings.vue'
import ChatActions from './chat-actions.vue'

const {current, chat} = useControlChat()
const router = useRouter()

// =============== 单行动态会话工具栏 ===============
// 说明：将原多层顶栏压平为唯一 46px 栏位；长对话向上溯源时，中央标题原地平滑切换为当前轮次摘要并附轻量上下跳轮按钮。
const props = defineProps<{
  expanded: boolean
  busy: boolean
  traceOpen: boolean
  turnCount: number
  activeTurnIndex: number
  activeTurnTitle: string
  showTurnContext: boolean
}>()

defineEmits<{
  back: []
  create: []
  expand: []
  toggleTrace: []
  stepPrev: []
  stepNext: []
}>()

const {closeSettings} = chat
function settings(): void { void chat.openSettings() }
defineExpose({settings})
onDeactivated(closeSettings)

const displayTitle = computed(() => (
  props.showTurnContext && props.activeTurnTitle
    ? props.activeTurnTitle
    : (current.value?.title || '新对话')
))
const canStepPrev = computed(() => props.turnCount > 1 && props.activeTurnIndex > 0)
const canStepNext = computed(() => props.turnCount > 1 && props.activeTurnIndex < props.turnCount - 1)
</script>

<template>
  <!-- ~ 单行会话工具栏 -->
  <!-- * 说明：左侧导航（历史开关与返回主控），中央动态标题与轻上下跳轮，右侧溯源索引、会话操作与设置 -->
  <!-- * 交互：所有操作保持 4px 轻触态与按压微缩反馈；标题随阅读轮次原地交叉淡变 -->
  <!-- * 边界：窄屏自动收起文字标签，仅保留图标与标题 -->
  <header class="chat-toolbar">
    <div class="bar-left">
      <button
        type="button"
        :title="expanded ? '收起历史会话' : '展开历史会话'"
        :aria-label="expanded ? '收起历史会话' : '展开历史会话'"
        :class="{'is-on': expanded}"
        @click="$emit('expand')"
      >
        <PanelLeftClose v-if="expanded" :size="17" />
        <PanelLeftOpen v-else :size="17" />
      </button>
      <button type="button" class="back-btn" title="返回主控" aria-label="返回主控" @click="$emit('back')">
        <ArrowLeft :size="15" />
        <span>工具助手</span>
      </button>
      <button type="button" class="game-assistant-btn" title="游戏助手" aria-label="切换到游戏助手" @click="router.push(GAME_ASSISTANT_PATH)">
        <Gamepad2 :size="16" />
      </button>
    </div>

    <div class="bar-center">
      <Transition name="title-swap" mode="out-in">
        <h2 :key="displayTitle" class="title" :title="displayTitle">{{ displayTitle }}</h2>
      </Transition>
      <div v-if="turnCount >= 2" class="step-controls" role="group" aria-label="切换对话轮次">
        <button type="button" class="step-btn" :disabled="!canStepPrev" title="上一轮（悬浮球上移）" aria-label="上一轮" @click="$emit('stepPrev')">
          <ChevronUp :size="14" />
        </button>
        <button type="button" class="step-btn" :disabled="!canStepNext" title="下一轮（悬浮球下移）" aria-label="下一轮" @click="$emit('stepNext')">
          <ChevronDown :size="14" />
        </button>
      </div>
    </div>

    <div class="bar-right">
      <button v-if="!expanded" type="button" title="新对话" aria-label="新对话" @click="$emit('create')">
        <SquarePen :size="16" />
      </button>
      <button
        v-if="turnCount >= 1 || traceOpen"
        type="button"
        :class="{'is-on': traceOpen}"
        title="聊天内溯源与检索"
        aria-label="聊天内溯源与检索"
        :aria-pressed="traceOpen"
        @click="$emit('toggleTrace')"
      >
        <ListTree :size="16" />
        <span class="trace-label">溯源</span>
      </button>
      <ChatActions v-if="current" :item="current" :busy="busy" />
      <button type="button" title="AI 设置" aria-label="AI 设置" @click="settings">
        <Settings :size="16" />
      </button>
    </div>
  </header>
  <ChatSettings />
</template>

<style scoped lang="scss">
.chat-toolbar {
  display: grid;
  grid-template-columns: minmax(108px, 1fr) minmax(0, auto) minmax(108px, 1fr);
  align-items: center;
  gap: 8px;
  height: 46px;
  padding: 0 14px;
  border-bottom: 1px solid var(--ds-border-subtle);
  background: color-mix(in srgb, var(--ds-bg-shell) 72%, transparent);
  backdrop-filter: blur(8px);
}

.bar-left,
.bar-center,
.bar-right {
  display: flex;
  align-items: center;
  gap: 4px;
  min-width: 0;
}

.bar-center {
  justify-content: center;
  max-width: min(620px, 54cqw);
}

.bar-right {
  justify-content: flex-end;
}

button {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 5px;
  min-width: 32px;
  height: 32px;
  padding-inline: 7px;
  border: 1px solid transparent;
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-secondary);
  font-size: 13px;
  cursor: pointer;
  transition: background-color 140ms ease-out, border-color 140ms ease-out, color 140ms ease-out, transform 100ms ease-out;

  &:hover:enabled,
  &[aria-expanded='true'] {
    color: var(--ds-text-primary);
    background: var(--ds-active-bg);
  }

  &:active:enabled {
    transform: scale(0.95);
  }

  &.is-on {
    color: var(--ds-text-primary);
    background: var(--ds-active-bg);
    border-color: var(--ds-border-subtle);
  }

  &:disabled {
    opacity: 0.34;
    cursor: default;
  }
}

.title {
  margin: 0;
  min-width: 0;
  font-size: 14px;
  font-weight: 600;
  color: var(--ds-text-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.step-controls {
  display: inline-flex;
  align-items: center;
  flex: none;
  margin-left: 2px;
}

.step-btn {
  min-width: 24px;
  width: 24px;
  height: 24px;
  padding: 0;
}

// 标题原地交叉微模糊切换
.title-swap-enter-active,
.title-swap-leave-active {
  transition: opacity 140ms ease-out, filter 140ms ease-out, transform 140ms cubic-bezier(0.22, 1, 0.36, 1);
}

.title-swap-enter-from {
  opacity: 0;
  filter: blur(1.5px);
  transform: translateY(3px);
}

.title-swap-leave-to {
  opacity: 0;
  filter: blur(1.5px);
  transform: translateY(-3px);
}

@container (max-width: 560px) {
  .chat-toolbar {
    padding: 0 8px;
    gap: 4px;
  }
  .back-btn span,
  .trace-label {
    display: none;
  }
  .title {
    font-size: 13px;
  }
}

:global(.ds-page-animations-off) .chat-toolbar *,
:global(.ds-page-animations-off) .title-swap-enter-active,
:global(.ds-page-animations-off) .title-swap-leave-active {
  transition: none !important;
}

@media (prefers-reduced-motion: reduce) {
  .chat-toolbar *,
  .title-swap-enter-active,
  .title-swap-leave-active {
    transition: none !important;
  }
}
</style>

<script setup lang="ts">
import {computed, onDeactivated} from 'vue'
import {ArrowLeft, ChevronDown, ChevronUp, ListTree, PanelLeftOpen, Settings, SquarePen} from '@lucide/vue'
import {useThemeParts} from '../../../services/theme/port'
import {useControlChat} from '../../../composables/useControlChat'
import ChatSettings from './chat-settings.vue'
import GameControls from './game-controls.vue'
import PlanningDrawer from './planning-drawer.vue'
import ChatActions from './chat-actions.vue'

const parts = useThemeParts()
const {current, chat} = useControlChat()

// =============== 统一轻悬浮会话顶栏 ===============
// 说明：与主控首页保持同一套 46px 透明无边框悬浮顶栏与 32px 轻图标按钮语言；
//       历史栏展开时由历史栏提供收起和新对话操作。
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
  <!-- ~ 透明轻悬浮会话顶栏 -->
  <!-- * 说明：与主控首页对齐 46px 高度与 32px 轻图标按钮，历史开关在历史栏展开时归入历史栏 -->
  <!-- * 交互：左侧在历史收起时提供展开历史与新对话；中央显示标题与轮次跳转，右侧提供溯源、更多与 AI 设置 -->
  <!-- * 边界：窄屏自动隐藏溯源文字标签，仅保留图标与标题 -->
  <header class="chat-toolbar">
    <div class="bar-left">
      <!-- ~ 兼容旧主题中分开的返回引导和新对话入口，两者遵守同一会话退出流程。 -->
      <button v-if="parts().has('game.chat.back')" type="button" class="icon-action" title="返回主控" aria-label="返回主控" @click="$emit('create')">
        <ArrowLeft :size="17" />
      </button>
      <button
        v-if="!expanded || parts().has('game.chat.expand')"
        type="button"
        class="icon-action"
        title="展开历史会话"
        aria-label="展开历史会话"
        @click="$emit('expand')"
      >
        <PanelLeftOpen :size="17" />
      </button>
      <button
        v-if="!expanded || parts().has('game.chat.create')"
        type="button"
        class="icon-action"
        title="新对话（返回主控）"
        aria-label="新对话（返回主控）"
        @click="$emit('create')"
      >
        <SquarePen :size="16" />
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
      <GameControls conversation />
      <button
        v-if="turnCount >= 1 || traceOpen"
        type="button"
        class="trace-btn"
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
      <button type="button" class="icon-action" title="AI 设置" aria-label="AI 设置" @click="settings">
        <Settings :size="17" />
      </button>
    </div>
  </header>
  <PlanningDrawer />
  <ChatSettings />
</template>

<style scoped lang="scss">
.chat-toolbar {
  display: grid;
  grid-template-columns: auto minmax(0, 1fr) auto;
  align-items: center;
  gap: 8px;
  height: 46px;
  padding: 0 14px;
  background: linear-gradient(
    180deg,
    color-mix(in srgb, var(--ds-bg-shell) 54%, transparent) 0%,
    transparent 100%
  );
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
  max-width: min(620px, 56cqw);
}

.bar-right {
  justify-content: flex-end;
}

button {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 5px;
  height: 32px;
  padding-inline: 7px;
  border: 1px solid transparent;
  border-radius: 5px;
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
  }

  &:disabled {
    opacity: 0.34;
    cursor: default;
  }
}

.icon-action {
  width: 32px;
  padding: 0;
}

.trace-btn {
  padding-inline: 8px;
}

.title {
  margin: 0;
  min-width: 0;
  font-size: 13.5px;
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

@container (max-width: 950px) {
  .trace-label { display: none; }
}
@container (max-width: 550px) {
  .bar-center { display: none; }
  .chat-toolbar { grid-template-columns: auto minmax(0, 1fr); }
  .bar-right { gap: 1px; }
}
@container (max-width: 560px) {
  .chat-toolbar {
    padding: 0 10px;
    gap: 4px;
  }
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

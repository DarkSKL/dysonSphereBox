<script setup lang="ts">
import {ArrowUp, ChevronDown, Cpu, LoaderCircle, Square} from '@lucide/vue'
import ModelPanel from './model-panel.vue'
import AccountQuotaPopover from './account-quota-popover.vue'
import {accountIsAuthenticated} from '../../../services/system/account'
import {accountProviderId, findAgentProvider} from '../../../services/agent-providers'
import {effortLabel} from '../../../composables/agent/model-effort'
import {computed, onActivated, onDeactivated, onMounted, reactive, ref, toRefs, watch} from 'vue'
import {preferences, useControlChat} from '../../../composables/useControlChat'
const {assistantType} = useControlChat()
import {modelCatalogKey, useModelCatalog} from '../../../composables/agent/useModelCatalog'
import {useAccountAIQuota} from '../../../composables/agent/useAccountAIQuota'
import {openSponsorModal} from '../../../composables/system/useSponsorModal'

// =============== 对话输入与模型选择 ===============
// 说明：主控与对话页共用同一输入栏；左下角承载模型选择、思考等级面板与账号 AI 额度弹层，右下角承载三态形变发送/停止键。
const props = defineProps<{busy: boolean; running?: boolean; initial: boolean; buffer?: {draft: string}}>()
const emit = defineEmits<{stop: []; focus: []; typing: []; send: [question: string]}>()
const {draft} = toRefs(props.buffer ?? reactive({draft: ''}))
const {active, profiles, switching, refreshActiveConnection} = useModelCatalog()
const {accountModels, isExhaustedQuota, findAccountModel, ensureAccountAIReady} = useAccountAIQuota()
const open = ref(false)
const builtin = computed(() => active.provider === accountProviderId)
const showExhaustedHint = computed(() => builtin.value && isExhaustedQuota.value)
const profile = computed(() => profiles.value.find(p => modelCatalogKey(p.provider, p.baseUrl) === modelCatalogKey(active.provider, active.provider === accountProviderId ? '' : active.baseUrl)))
const accountMeta = computed(() => builtin.value ? findAccountModel(active.model) : undefined)
const providerLabel = computed(() => profile.value?.label || findAgentProvider(active.provider).label)
const displayName = computed(() => accountMeta.value?.name || profile.value?.models?.find(m => m.id === active.model)?.label || active.model)
const level = computed(() => {
  if (builtin.value) {
    if (accountMeta.value) return effortLabel(active.accountEffort || profile.value?.efforts?.[active.model])
    if (active.accountEffort) return effortLabel(active.accountEffort)
    return accountModels.loaded && accountModels.models.length > 0 ? '' : 'Auto'
  }
  return effortLabel(profile.value?.efforts?.[active.model])
})
const sendVisualState = computed<'running' | 'busy' | 'ready' | 'idle'>(() => {
  if (props.running) return 'running'
  if (props.busy) return 'busy'
  return draft.value.trim() ? 'ready' : 'idle'
})

function submit(): void {
  const question = draft.value.trim()
  if (!question || props.busy) return
  emit('send', question)
  if (!props.buffer) draft.value = ''
}

function handleKey(event: KeyboardEvent): void {
  if (event.key !== 'Enter' || event.shiftKey || event.isComposing || event.keyCode === 229) return
  if (preferences.value.ctrlEnter && !event.ctrlKey && !event.metaKey) return
  event.preventDefault()
  if (!event.repeat) submit()
}

function syncAccountQuotaIfNeeded(): void {
  if (builtin.value && accountIsAuthenticated.value) {
    void ensureAccountAIReady(false)
  }
}

watch([builtin, accountIsAuthenticated], syncAccountQuotaIfNeeded)

onMounted(() => {
  void refreshActiveConnection()
  syncAccountQuotaIfNeeded()
})
onActivated(() => {
  void refreshActiveConnection()
  syncAccountQuotaIfNeeded()
})
onDeactivated(() => { open.value = false })
</script>

<template>
  <!-- ~ 对话输入栏 -->
  <!-- * 说明：克制磨砂平层卡片承载文字输入、模型切换和三态发送控制 -->
  <!-- * 交互：聚焦细边提亮、模型按钮箭头平滑旋转、发送键在空态/就绪/生成中顺滑形变 -->
  <!-- * 依赖：父级持有会话与提问进度，模型目录状态来自 useModelCatalog -->
  <!-- * 边界：中文输入法选词期间回车不提交，空白或忙碌态防重复触发 -->
  <form class="composer" @submit.prevent="submit">
    <n-input
      v-model:value="draft"
      type="textarea"
      :bordered="false"
      :placeholder="initial ? (assistantType === 'game' ? '询问当前游戏状态或规划目标…' : '想聊点什么？') : '继续对话…'"
      :input-props="{'aria-label': '对话内容', spellcheck: false}"
      :autosize="{minRows: 2, maxRows: 4}"
      @focus="emit('focus')"
      @input="emit('typing')"
      @keydown="handleKey"
    />

    <div class="composer-actions">
      <!-- ~ 模型选择：锚定左下角弹出本地模型目录与思考等级滑动条 -->
      <n-popover
        v-model:show="open"
        trigger="click"
        placement="top-start"
        :show-arrow="false"
        :style="{padding: 0}"
        @update:show="show => show && refreshActiveConnection()"
      >
        <template #trigger>
          <button
            type="button"
            class="model"
            aria-haspopup="dialog"
            :aria-expanded="open"
            :title="active.model ? [builtin ? '' : providerLabel, active.model, level].filter(Boolean).join(' / ') : '选择模型'"
          >
            <LoaderCircle v-if="switching" class="spin" :size="14" />
            <Cpu v-else :size="14" />
            <span v-if="active.model && !builtin" class="provider">{{ providerLabel }} /</span>
            <span class="model-name">{{ displayName || (active.loaded ? '选择模型' : '加载模型…') }}</span>
            <span v-if="level" class="level">{{ level }}</span>
            <ChevronDown class="chev" :class="{'is-open': open}" :size="13" />
          </button>
        </template>
        <ModelPanel v-if="open" @close="open = false" />
      </n-popover>

      <!-- ~ 账号 AI Token 额度环形指示器：仅在选中官方账号模型时展示，悬停展开额度与流水详情 -->
      <AccountQuotaPopover v-if="builtin" compact trigger="hover" show-switch-action @switch-model="open = true" />

      <button
        v-if="showExhaustedHint"
        type="button"
        class="assistant-label is-exhausted"
        title="额度耗尽，点击前往赞助"
        aria-label="额度耗尽，点击前往赞助"
        @click="openSponsorModal()"
      >
        <span class="assistant-label-text">额度耗尽，点击前往赞助</span>
      </button>
      <span v-else class="assistant-label">{{ preferences.assistant.trim() || 'AI 助手' }}</span>
      <span class="key-hint">{{ preferences.ctrlEnter ? 'Ctrl + Enter 发送' : 'Enter 发送' }}</span>

      <button
        v-if="running"
        type="button"
        class="send is-running"
        aria-label="停止生成"
        title="停止生成"
        @click="emit('stop')"
      >
        <Transition name="send-glyph" mode="out-in">
          <Square key="stop" :size="13" fill="currentColor" />
        </Transition>
      </button>
      <button
        v-else
        type="submit"
        class="send"
        :class="`is-${sendVisualState}`"
        :disabled="!draft.trim() || busy"
        aria-label="发送"
        :title="preferences.ctrlEnter ? '发送（Ctrl + Enter）' : '发送（Enter）'"
      >
        <Transition name="send-glyph" mode="out-in">
          <LoaderCircle v-if="busy" key="busy" class="spin" :size="16" />
          <ArrowUp v-else key="go" :size="18" :stroke-width="2.3" />
        </Transition>
      </button>
    </div>
  </form>
</template>

<style scoped lang="scss">
.composer {
  position: relative;
  padding: 16px 15px 12px;
  border: 1px solid var(--ds-border-default);
  border-radius: 12px;
  background: color-mix(in srgb, var(--ds-bg-panel-elevated) 82%, transparent);
  backdrop-filter: blur(18px) saturate(118%);
  box-shadow: 0 12px 34px -22px rgb(0 0 0 / 0.22);
  transition: border-color 180ms ease-out, box-shadow 220ms ease-out, background-color 180ms ease-out;

  &:focus-within {
    border-color: var(--ds-border-strong);
    background: color-mix(in srgb, var(--ds-bg-panel-elevated) 92%, transparent);
    box-shadow: 0 12px 38px -22px var(--ds-brand-glow);
  }
}

.composer :deep(.n-input) {
  background: transparent;
  box-shadow: none;
  font-size: 15px;
  line-height: 1.65;
}

.composer :deep(.n-input-wrapper) {
  padding: 0 4px;
}

.composer :deep(.n-input__textarea-el),
.composer :deep(.n-input__textarea-mirror) {
  padding-block: 0;
}

.composer :deep(.n-input__placeholder) {
  padding-block: 0;
  color: var(--ds-text-muted);
}

.composer-actions {
  display: flex;
  align-items: center;
  gap: 10px;
  margin-top: 12px;
}

button {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
  transition: color 140ms ease-out, background-color 140ms ease-out, border-color 140ms ease-out, transform 120ms cubic-bezier(0.22, 1, 0.36, 1), border-radius 180ms cubic-bezier(0.22, 1, 0.36, 1), opacity 140ms ease-out, box-shadow 180ms ease-out;
}

.model {
  min-width: 0;
  max-width: min(360px, 58%);
  height: 31px;
  padding: 0 10px;
  gap: 6px;
  color: var(--ds-text-primary);
  border: 1px solid var(--ds-border-default);
  border-radius: 6px;
  background: var(--ds-hover-bg);
  font-size: 12.5px;

  &:hover,
  &[aria-expanded='true'] {
    border-color: var(--ds-border-strong);
    background: var(--ds-active-bg);
  }

  &:active {
    transform: scale(0.97);
  }
}

.model svg,
.level {
  flex: none;
}

.provider,
.level {
  color: var(--ds-text-secondary);
  white-space: nowrap;
}

.level {
  font-family: var(--ds-font-mono);
  font-size: 11px;
}

.model-name {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.chev {
  color: var(--ds-text-muted);
  transition: transform 180ms cubic-bezier(0.22, 1, 0.36, 1);

  &.is-open {
    transform: rotate(180deg);
  }
}

.spin {
  animation: spin 0.9s linear infinite;
}

@keyframes spin {
  to {
    transform: rotate(1turn);
  }
}

.assistant-label,
.key-hint {
  font-size: 12px;
  color: var(--ds-text-muted);
}

.assistant-label {
  margin-right: auto;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;

  &.is-exhausted {
    display: inline-flex;
    align-items: center;
    justify-content: flex-start;
    max-width: 100%;
    padding: 2px 5px;
    margin-left: -5px;
    border: none;
    border-radius: 4px;
    background: transparent;
    color: var(--ds-error);
    font-family: inherit;
    font-weight: 500;
    line-height: 1.4;
    text-align: left;

    &:hover {
      background: var(--ds-error-bg);
      text-decoration: underline;
      text-underline-offset: 2px;
    }

    &:active {
      transform: scale(0.98);
    }

    &:focus-visible {
      outline: 1.5px solid var(--ds-error-border);
      outline-offset: 1px;
    }
  }
}

.assistant-label-text {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.key-hint {
  font-family: var(--ds-font-mono);
  font-size: 11px;
  opacity: 0.72;
}

.send {
  flex: none;
  width: 34px;
  height: 34px;
  border: none;
  border-radius: 6px;
  color: var(--ds-brand-contrast-text);
  background: var(--ds-brand);

  &.is-idle {
    opacity: 0.36;
    cursor: default;
  }

  &.is-ready:hover:enabled {
    transform: translateY(-1px);
    box-shadow: 0 5px 16px -4px var(--ds-brand-glow);
  }

  &:active:enabled {
    transform: scale(0.93);
  }

  &.is-running {
    border-radius: 50%;
  }

  &:disabled {
    box-shadow: none;
  }
}

.send-glyph-enter-active,
.send-glyph-leave-active {
  transition: opacity 110ms ease-out, transform 130ms cubic-bezier(0.22, 1, 0.36, 1), filter 110ms ease-out;
}

.send-glyph-enter-from,
.send-glyph-leave-to {
  opacity: 0.2;
  filter: blur(1.5px);
  transform: scale(0.8);
}

@container (max-width: 720px) {
  .composer {
    padding: 13px 12px 10px;
    border-radius: 10px;
  }
  .composer-actions {
    margin-top: 9px;
  }
  .key-hint {
    display: none;
  }
}

@container (max-width: 520px) {
  .composer :deep(.n-input) {
    font-size: 14px;
  }
  .composer-actions {
    gap: 7px;
  }
  .model {
    padding-inline: 8px;
    font-size: 12px;
  }
  .send {
    width: 32px;
    height: 32px;
  }
}

@container (max-width: 420px) {
  .provider,
  .model svg:first-child {
    display: none;
  }
}

@container (max-width: 340px) {
  .composer-actions {
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto;
  }
  .assistant-label {
    grid-column: 1 / -1;
    grid-row: 1;
    margin-left: 4px;

    &.is-exhausted {
      margin-left: 0;
    }
  }
  .model {
    max-width: 100%;
    justify-self: start;
  }
}

:global(.ds-page-animations-off) .composer,
:global(.ds-page-animations-off) .composer * {
  transition: none !important;
  animation: none !important;
}

@media (prefers-reduced-motion: reduce) {
  .composer,
  .composer * {
    transition: none !important;
    animation: none !important;
  }
}
</style>

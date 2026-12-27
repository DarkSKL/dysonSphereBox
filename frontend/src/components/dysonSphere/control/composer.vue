<script setup lang="ts">
import {ArrowUp, Square, ChevronDown, Cpu, LoaderCircle} from '@lucide/vue'
import type {InputInst} from 'naive-ui'
import ModelPanel from './model-panel.vue'
import {accountProviderId, findAgentProvider} from '../../../services/agent-providers'
import {effortLabel} from '../../../composables/agent/model-effort'
import {computed, onActivated, onDeactivated, onMounted, reactive, ref, toRefs} from 'vue'
import {preferences} from '../../../composables/useControlChat'
import {modelCatalogKey, useModelCatalog} from '../../../composables/agent/useModelCatalog'

// =============== 对话输入与模型选择 ===============
// 说明：移除工具示例下拉，左下角改为当前模型列表；缓存页保留未发送的草稿，中文输入法确认候选项时不触发发送。
const props = defineProps<{busy: boolean; running?: boolean; initial: boolean; buffer?: {draft: string}}>()
const emit = defineEmits<{stop: []; focus: []; typing: []; send: [question: string]}>()
const input = ref<InputInst>()
const {draft} = toRefs(props.buffer ?? reactive({draft: ''}))
const {active, profiles, switching, refreshActiveConnection} = useModelCatalog()
const open = ref(false)
const builtin = computed(() => active.provider === accountProviderId)
const profile = computed(() => profiles.value.find(p => modelCatalogKey(p.provider, p.baseUrl) === modelCatalogKey(active.provider, active.baseUrl)))
const providerLabel = computed(() => profile.value?.label || findAgentProvider(active.provider).label)
const displayName = computed(() => profile.value?.models?.find(m => m.id === active.model)?.label || active.model)
const level = computed(() => builtin.value ? 'Auto' : effortLabel(profile.value?.efforts?.[active.model]))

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

onMounted(() => { void refreshActiveConnection() })
onActivated(() => { void refreshActiveConnection() })
onDeactivated(() => { open.value = false })
</script>

<template>
  <!-- ~ 对话输入栏 -->
  <!-- * 说明：文字输入和模型选择共用一条操作栏 -->
  <!-- * 交互：回车或 Ctrl+Enter 发送，模型菜单可切换当前模型或刷新列表 -->
  <!-- * 依赖：父级持有会话与提问进度，模型目录状态来自 useModelCatalog -->
  <!-- * 边界：提问中允许继续编辑草稿，空白或重复提交不会发送 -->
  <form class="composer" @submit.prevent="submit">
    <n-input
      ref="input"
      v-model:value="draft"
      type="textarea"
      :bordered="false"
      :placeholder="initial ? '想聊点什么？' : '继续对话…'"
      :input-props="{'aria-label': '对话内容', spellcheck: false}"
      :autosize="{minRows: 2, maxRows: 4}"
      @focus="emit('focus')"
      @input="emit('typing')"
      @keydown="handleKey"
    />
    <div class="composer-actions">
      <!-- ~ 模型选择：面板打开时读取本地档案，切换成功后同步所有会话。 -->
      <n-popover v-model:show="open" trigger="click" placement="top-start" :show-arrow="false"
        :style="{padding: 0}" @update:show="show => show && refreshActiveConnection()">
        <template #trigger>
          <button type="button" class="model" aria-haspopup="dialog" :aria-expanded="open"
            :title="active.model ? [builtin ? '' : providerLabel, active.model, level].filter(Boolean).join(' / ') : '选择模型'">
            <LoaderCircle v-if="switching" class="spin" :size="15" />
            <Cpu v-else :size="15" />
            <span v-if="active.model && !builtin" class="provider">{{ providerLabel }} /</span>
            <span class="model-name">{{ displayName || (active.loaded ? '选择模型' : '加载模型…') }}</span>
            <span v-if="level" class="level">{{ level }}</span>
            <ChevronDown :size="13" />
          </button>
        </template>
        <ModelPanel v-if="open" @close="open = false" />
      </n-popover>
      <span class="assistant-label">{{ preferences.assistant.trim() || 'AI 助手' }}</span>
      <span class="key-hint">{{ preferences.ctrlEnter ? 'Ctrl + Enter 发送' : 'Shift + Enter 换行' }}</span>
      <button v-if="running" type="button" class="send" aria-label="停止生成" title="停止生成" @click="emit('stop')">
        <Square :size="15" fill="currentColor" />
      </button>
      <button v-else type="submit" class="send" :disabled="!draft.trim() || busy" aria-label="发送" :title="preferences.ctrlEnter ? '发送（Ctrl + Enter）' : '发送（Enter）'">
        <LoaderCircle v-if="busy" :size="17" />
        <ArrowUp v-else :size="21" :stroke-width="2.3" />
      </button>
    </div>
  </form>
</template>

<style scoped lang="scss">
.composer {
  position: relative;
  padding: 20px 16px 15px;
  border-radius: 22px;
  background: linear-gradient(120deg, var(--ds-acrylic-edge), transparent),
    color-mix(in srgb, var(--ds-bg-panel-elevated) 67%, transparent);
  backdrop-filter: blur(24px) saturate(130%);
  box-shadow: 0 16px 58px -24px var(--ds-border-default), inset 0 1px var(--ds-acrylic-edge);
  transition: box-shadow .32s;
}
// 说明：玻璃边缘的反光只保留在细描边上，避免文字区域随背景闪动。
.composer::before {
  position: absolute;
  inset: 0;
  padding: 1px;
  border-radius: inherit;
  background: linear-gradient(128deg, var(--control-highlight), var(--ds-border-default) 36%, var(--ds-border-default) 66%, var(--ds-brand));
  mask: linear-gradient(black 0 0) content-box, linear-gradient(black 0 0);
  mask-composite: exclude;
  opacity: .56;
  content: '';
  pointer-events: none;
  transition: opacity .25s;
}
.composer:focus-within::before { opacity: 1; }
.composer:focus-within { box-shadow: 0 12px 56px -24px var(--ds-brand-glow), inset 0 1px var(--ds-acrylic-edge); }
.composer :deep(.n-input) { background: transparent; box-shadow: none; font-size: 16px; line-height: 1.7; }
.composer :deep(.n-input-wrapper) { padding: 0 7px; }
.composer :deep(.n-input__textarea-el), .composer :deep(.n-input__textarea-mirror) { padding-block: 0; }
.composer :deep(.n-input__placeholder) { padding-block: 0; color: var(--ds-text-secondary); }
.composer-actions { display: flex; align-items: center; gap: 12px; margin-top: 16px; }
button {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border-radius: 30px;
  cursor: pointer;
  transition: color .2s, background-color .2s, transform .2s, box-shadow .2s;
}
.model {
  min-width: 0;
  max-width: min(380px, 60%);
  height: 34px;
  padding: 0 13px;
  gap: 7px;
  color: var(--ds-text-primary);
  border: 1px solid var(--ds-border-default);
  background: var(--ds-hover-bg);
  font-size: 13px;
}
.model svg, .level { flex: none; }
.provider, .level { color: var(--ds-text-secondary); white-space: nowrap; }
.model-name { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.model:hover, .model[aria-expanded='true'] { color: var(--ds-brand); background: var(--ds-active-bg); }
.spin { animation: spin .9s linear infinite; }
@keyframes spin { to { transform: rotate(1turn); } }
.assistant-label, .key-hint { font-size: 12px; color: var(--ds-text-secondary); }
.assistant-label { margin-right: auto; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.composer:not(:focus-within) .key-hint { display: none; }
.send {
  flex: none;
  width: 38px;
  height: 38px;
  color: var(--ds-brand-contrast-text);
  background: linear-gradient(125deg, var(--control-highlight), var(--ds-brand));
  box-shadow: 0 3px 18px -4px var(--ds-brand-glow);
}
.send:hover:enabled { transform: translateY(-2px); box-shadow: 0 3px 24px -3px var(--ds-brand-glow); }
.send:active:enabled { transform: scale(.94); }
.send:disabled { cursor: default; opacity: .72; box-shadow: none; }
@container (max-width: 850px) {
  .composer { padding: 16px 13px 13px; border-radius: 18px; }
  .composer-actions { margin-top: 10px; }
  .key-hint { display: none; }
}
@container (max-width: 600px) {
  .composer { padding: 13px 10px 10px; }
  .composer :deep(.n-input) { font-size: 14px; }
  .composer-actions { gap: 8px; margin-top: 6px; }
  .model { padding-inline: 10px; }
  .send { width: 32px; height: 32px; }
}
@container (max-width: 460px) {
  .composer-actions { gap: 5px; }
  .model { gap: 4px; padding-inline: 7px; font-size: 12px; }
  .provider, .model svg:first-child { display: none; }
}
@container (max-width: 340px) {
  .composer-actions { display: grid; grid-template-columns: minmax(0, 1fr) auto; }
  .assistant-label { grid-column: 1 / -1; grid-row: 1; margin-left: 6px; }
  .model { max-width: 100%; justify-self: start; }
}
:global(.ds-page-animations-off .composer::before) { transition: none; }
@media (prefers-reduced-motion: reduce) {
  button, .composer, .composer::before { transition: none; }
  .spin { animation: none; }
}
</style>

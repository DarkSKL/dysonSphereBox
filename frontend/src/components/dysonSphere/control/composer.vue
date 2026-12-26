<script setup lang="ts">
import {ArrowUp, Square, ChevronDown, LoaderCircle, MessageCircle, Blocks} from '@lucide/vue'
import type {InputInst} from 'naive-ui'
import {h, nextTick, onDeactivated, reactive, ref, toRefs} from 'vue'
import {examples, type ExampleKey} from './examples'

// =============== 对话输入与工具选择 ===============
// 说明：工具菜单仅切换预设提问，缓存页保留未发送的草稿。中文输入法确认候选项时不触发发送。
const props = defineProps<{busy: boolean; running?: boolean; initial: boolean; buffer?: {draft: string; tool: ExampleKey | undefined}}>()
const emit = defineEmits<{stop: []; focus: []; typing: []; send: [question: string, tool?: ExampleKey]}>()
const input = ref<InputInst>()
const {draft, tool} = toRefs(props.buffer ?? reactive({draft: '', tool: undefined as ExampleKey | undefined}))
const open = ref(false)
const options = [
  {key: 'chat', label: '普通对话', icon: () => h(MessageCircle, {size: 15})},
  ...Object.entries(examples).map(([key, item]) => ({key, label: item.label, icon: () => h(item.icon, {size: 15})})),
]

function selectTool(value: ExampleKey | 'chat'): void {
  const useExample = !draft.value || (tool.value && draft.value === examples[tool.value].question)
  tool.value = value === 'chat' ? undefined : value
  if (useExample) draft.value = tool.value ? examples[tool.value].question : ''
  nextTick(() => input.value?.focus())
}

function submit(): void {
  const question = draft.value.trim()
  if (!question || props.busy) return
  emit('send', question, tool.value)
  if (!props.buffer) draft.value = ''
  tool.value = undefined
}

function handleKey(event: KeyboardEvent): void {
  if (event.key !== 'Enter' || event.shiftKey || event.isComposing || event.keyCode === 229) return
  event.preventDefault()
  if (!event.repeat) submit()
}

// 历史栏选取工具与输入框菜单共用同一套草稿保护规则。
defineExpose({selectTool})
onDeactivated(() => { open.value = false })
</script>

<template>
  <!-- ~ 对话输入栏 -->
  <!-- * 说明：文字输入和工具提问共用一条操作栏 -->
  <!-- * 交互：回车发送，Shift + 回车换行。选择示例时不覆盖手写内容 -->
  <!-- * 依赖：父级持有会话与提问进度 -->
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
      <n-dropdown
        v-model:show="open" trigger="click" placement="top-start" :options="options"
        :value="tool ?? 'chat'" keyboard @select="selectTool"
      >
        <button type="button" class="tool" :class="{'is-selected': tool}" aria-haspopup="menu" :aria-expanded="open">
          <Blocks :size="15" />{{ tool ? examples[tool].label : '工具' }}<ChevronDown :size="13" />
        </button>
      </n-dropdown>
      <span class="assistant-label">AI 助手</span>
      <span class="key-hint">Shift + Enter 换行</span>
      <button v-if="running" type="button" class="send" aria-label="停止生成" title="停止生成" @click="emit('stop')">
        <Square :size="15" fill="currentColor" />
      </button>
      <button v-else type="submit" class="send" :disabled="!draft.trim() || busy" aria-label="发送" title="发送（Enter）">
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
.tool {
  height: 34px;
  padding: 0 13px;
  gap: 7px;
  color: var(--ds-text-primary);
  border: 1px solid var(--ds-border-default);
  background: var(--ds-hover-bg);
  font-size: 13px;
}
.tool:hover, .tool[aria-expanded='true'], .tool.is-selected { color: var(--ds-brand); background: var(--ds-active-bg); }
.assistant-label, .key-hint { font-size: 12px; color: var(--ds-text-secondary); }
.assistant-label { margin-right: auto; }
.composer:not(:focus-within) .key-hint { display: none; }
.send {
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
  .tool { padding-inline: 10px; }
  .send { width: 32px; height: 32px; }
}
@container (max-width: 460px) {
  .composer-actions { gap: 5px; }
  .tool { gap: 4px; padding-inline: 7px; font-size: 12px; }
  .tool svg:first-child { display: none; }
}
@container (max-width: 340px) {
  .composer-actions { display: grid; grid-template-columns: 1fr auto; }
  .assistant-label { grid-column: 1 / -1; grid-row: 1; margin-left: 6px; }
  .tool { justify-self: start; }
}
:global(.ds-page-animations-off .composer::before) { transition: none; }
@media (prefers-reduced-motion: reduce) {
  button, .composer, .composer::before { transition: none; }
}
</style>

<script setup lang="ts">
import {Sparkles, Check, LoaderCircle, SquarePen} from '@lucide/vue'
import {nextTick, onBeforeUnmount, onDeactivated, ref, watch} from 'vue'
import {usePageAnimations} from '../../../composables/usePageAnimations'
import {dispatchPetCommand} from '../../../services/box-pet'
import Composer from './composer.vue'
import {examples, type ExampleKey} from './examples'

// =============== 对话演示 ===============
// 说明：只在页面内预览固定回复和工具动画，草稿与内容随页面缓存，不写入磁盘。
interface Turn {
  question: string
  tool?: ExampleKey
  reply: string
}
const emit = defineEmits<{send: []}>()
const turns = ref<Turn[]>([])
const messages = ref<HTMLElement>()
const busy = ref(false)
const {pageAnimationsEnabled} = usePageAnimations()
let timer: number | undefined

function scrollToReply(): void {
  nextTick(() => {
    const el = messages.value
    if (el) el.scrollTop = el.scrollHeight
  })
}

function finish(): void {
  window.clearTimeout(timer)
  busy.value = false
}

function newChat(): void {
  finish()
  turns.value = []
}

function send(question: string, tool?: ExampleKey): void {
  if (busy.value) return
  const example = tool && examples[tool]
  const reply = example?.reply ?? '收到，工程师。当前是演示模式，可以从「工具」里选一个示例，看看调用过程。'
  turns.value.push({question, tool, reply})
  emit('send')
  scrollToReply()
  if (!pageAnimationsEnabled.value || window.matchMedia('(prefers-reduced-motion: reduce)').matches) return
  busy.value = true
  timer = window.setTimeout(() => {
    finish()
    scrollToReply()
    dispatchPetCommand({type: 'action', action: tool ? 'bounce' : 'greet'})
  }, tool ? 920 : 500)
}

// 离开页面时直接展示末帧，延迟动作不能落到快捷栏或下一轮对话中。
watch(pageAnimationsEnabled, enabled => { if (!enabled) finish() })
onDeactivated(finish)
onBeforeUnmount(finish)
</script>

<template>
  <!-- ~ 主控对话栏 -->
  <!-- * 说明：初始提问居中，开始对话后为记录留出可滚动区域，输入栏保持可见 -->
  <!-- * 交互：选择示例预览模拟调用，也可输入自定义消息或开始新对话 -->
  <!-- * 依赖：固定示例仅驱动界面，短动作通过宠物接口派发 -->
  <!-- * 边界：没有模型、工具或数据服务调用，不自动唤醒宠物 -->
  <section class="dialogue" :class="{'has-chat': turns.length}" aria-label="主控对话">
    <header v-if="turns.length">
      <h2><Sparkles :size="19" />主控对话</h2>
      <button type="button" @click="newChat">
        <SquarePen :size="15" />新对话
      </button>
    </header>
    <div v-else class="welcome">
      <h1>你好，<span>工程师</span>
        <svg class="spark" viewBox="0 0 50 50" fill="currentColor" aria-hidden="true">
          <path d="M 20 7 C 22 19 26 23 38 25 C 26 27 22 31 20 43 C 18 31 14 27 2 25 C 14 23 18 19 20 7" />
          <path d="M 39 0 Q 40 9 49 10 Q 40 11 39 20 Q 38 11 29 10 Q 38 9 39 0" />
        </svg>
      </h1>
      <p>今天想一起探索什么？</p>
    </div>
    <div v-if="turns.length" ref="messages" class="messages" role="log" aria-label="对话记录">
      <article v-for="(turn, i) in turns" :key="i">
        <p class="question">{{ turn.question }}</p>
        <div v-if="busy && i === turns.length - 1" class="tool-log">
          <LoaderCircle class="spinner" :size="14" />{{ turn.tool ? `模拟调用 · ${examples[turn.tool].label}…` : '正在回复…' }}
        </div>
        <div v-else class="answer">
          <div v-if="turn.tool" class="tool-log">
            <Check :size="14" />模拟调用 · {{ examples[turn.tool].label }}
          </div>
          <p>{{ turn.reply }}</p>
        </div>
      </article>
    </div>
    <Composer :busy="busy" :initial="!turns.length" @send="send" />
    <div v-if="!turns.length" class="suggestions">
      <button v-for="(example, key) in examples" :key="key" type="button" @click="send(example.question, key)">
        <component :is="example.icon" :size="15" />{{ example.question }}
      </button>
    </div>
  </section>
</template>

<style scoped lang="scss">
.dialogue {
  position: absolute;
  top: 50%;
  left: 31%;
  width: min(49%, 736px);
  transform: translate(-50%, -50%);
  color: var(--ds-text-primary);
}
.welcome { margin: 0 0 32px 4px; }
h1, h2, header, button, .suggestions, .tool-log { display: flex; align-items: center; }
h1 { font-size: 44px; font-weight: 700; line-height: 1.35; margin: 0; }
h1 span {
  background: linear-gradient(110deg, var(--control-highlight), var(--ds-brand));
  background-clip: text;
  color: transparent;
}
.spark { width: .98em; margin: -.15em 0 0 .28em; color: var(--control-highlight); }
.spark path + path { color: var(--ds-brand); transform-origin: 39px 10px; animation: twinkle 4s ease-in-out infinite; }
.welcome p { margin-top: 7px; font-size: 24px; line-height: 1.55; color: var(--ds-text-secondary); }
header { justify-content: space-between; }
h2 { gap: 8px; margin: 0; font-size: 18px; font-weight: 700; }
h2 svg { color: var(--control-highlight); }
button {
  gap: 7px;
  min-height: 34px;
  padding: 5px 13px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 36px;
  background: color-mix(in srgb, var(--ds-bg-panel-elevated) 48%, transparent);
  color: var(--ds-text-secondary);
  font-size: 13px;
  transition: background-color .2s, border-color .2s, color .2s;
}
button:hover { color: var(--ds-text-primary); border-color: var(--ds-border-strong); background: var(--ds-active-bg); }
.suggestions { flex-wrap: wrap; gap: 10px; margin-top: 18px; }
.suggestions svg { color: var(--control-highlight); }
.suggestions button:nth-child(2) svg { color: var(--ds-brand); }
.has-chat {
  display: grid;
  height: min(79%, 840px);
  grid-template-rows: auto minmax(0, 1fr) auto;
  gap: 16px;
}
.messages {
  margin-right: -18px;
  padding: 8px 18px 10px 0;
  overflow-y: auto;
  overscroll-behavior: contain;
  user-select: text;
  font-size: 15px;
  line-height: 1.8;
}
article + article { margin-top: 28px; }
p { margin: 0; white-space: pre-wrap; overflow-wrap: anywhere; }
.question {
  width: fit-content;
  max-width: 88%;
  margin: 0 0 20px auto;
  padding: 10px 17px;
  border: 1px solid var(--ds-border-default);
  border-radius: 18px 18px 3px 18px;
  background: var(--ds-active-bg);
}
.answer { animation: reply-in .4s ease-out both; }
.answer p { text-wrap: balance; }
.tool-log { gap: 6px; margin-bottom: 8px; color: var(--ds-text-secondary); font-size: 13px; }
.tool-log > svg { color: var(--ds-success); }
.tool-log .spinner { color: var(--ds-brand); animation: spin .9s linear infinite; }
@keyframes spin { to { transform: rotate(1turn); } }
@keyframes twinkle { 50% { transform: scale(.5) rotate(45deg); opacity: .65; } }
@keyframes reply-in { from { opacity: 0; } }
@container (max-width: 1100px) {
  h1 { font-size: 38px; }
  .welcome p { font-size: 22px; }
}
@container (max-width: 850px) {
  .dialogue { left: 30%; width: 51%; }
  h1 { font-size: 34px; }
  .welcome { margin-bottom: 24px; }
  .welcome p { font-size: 19px; }
  .suggestions { gap: 6px; margin-top: 14px; }
  .suggestions button { padding-inline: 9px; font-size: 12px; }
}
@container (max-width: 620px) {
  .dialogue { width: 53%; left: 30%; }
  h1 { font-size: 28px; }
  .welcome p { font-size: 16px; }
  .suggestions { gap: 4px; }
  .suggestions button { padding-inline: 5px; }
}
@container (max-width: 460px) {
  .dialogue { width: 58%; left: 33%; }
  h1 { font-size: min(26px, 7cqw); }
  h2 { gap: 4px; font-size: 15px; }
  header button { gap: 4px; padding-inline: 7px; font-size: 12px; }
  .welcome p { font-size: 14px; }
}
@container (max-height: 540px) {
  .has-chat { height: 92%; gap: 6px; }
  .welcome { margin-bottom: 18px; }
}
:global(.ds-page-animations-off .dialogue *) { animation: none !important; transition: none !important; }
@media (prefers-reduced-motion: reduce) {
  .dialogue * { animation: none !important; transition: none !important; }
}
</style>

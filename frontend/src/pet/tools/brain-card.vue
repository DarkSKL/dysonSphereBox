<script setup lang="ts">
import {computed, nextTick, ref, watch} from 'vue'
import {actions, command, companion, feedback, pending, problem, ready, session} from '../overlay/surface'
import {actionLabels, recoverable} from '../../services/game-display'

// =============== 当前聊天的轻量视图 ===============
// 说明：只显示可见问答与原始操作的审批摘要，工具调用和推理过程不会进入外窗正文。
const input = ref('')
const history = ref<HTMLElement>()
const messages = computed(() => (session.value?.messages ?? []).filter(m =>
  m.role === 'user' || (m.role === 'assistant' && m.kind !== 'intermediate' && !!m.content)))
const actionable = computed(() => actions.value.filter(row => row.status === 'proposed' || recoverable(row.status)))
const lastReceipt = computed(() => actions.value.find(row => row.status !== 'proposed' && !recoverable(row.status)))
const suggestions = computed(() => !input.value && !session.value?.running && companion.value?.sessionId === session.value?.id
  ? companion.value?.suggestions ?? [] : [])
function submit(): void {
  if (!input.value.trim() || pending.value || !ready.value || session.value?.running) return
  command('chat-send', input.value.trim())
}
function key(event: KeyboardEvent) {
  if (event.key !== 'Enter' || event.shiftKey || event.isComposing || event.repeat) return
  event.preventDefault()
  submit()
}
watch(() => session.value?.revision, async () => {
  const node = history.value
  const follow = !node || node.scrollHeight - node.clientHeight - node.scrollTop < 36
  const last = messages.value.at(-1)
  if (last?.role === 'user' && last.content === input.value.trim() && pending.value === 'chat-send') input.value = ''
  if (follow) {
    await nextTick()
    if (history.value) history.value.scrollTop = history.value.scrollHeight
  }
})
watch(pending, (next, old) => { if (old === 'chat-send' && !next && !problem.value) input.value = '' })
</script>

<template>
  <!-- ~ 最近消息和实时回执，所有操作只发白名单命令 -->
  <section class="pet-live brain-card" aria-label="主控智脑">
    <header class="surface-row">
      <strong class="truncate">{{ session?.title || '新对话' }}</strong>
      <button class="danger" type="button" @click="command('game-stop')">■ 急停</button>
    </header>
    <div ref="history" class="transcript" role="log" aria-label="最近消息">
      <p v-if="!messages.length" class="muted">{{ ready ? '从这里提问，回复会同步到盒子。' : '正在读取会话…' }}</p>
      <p v-for="m in messages" :key="m.id" class="chat-line" :class="m.role">{{ m.content }}</p>
      <p v-if="session?.running && messages.at(-1)?.role !== 'assistant'" class="muted">{{ session.status === 'calling_tool' ? '正在调用工具…' : '正在思考…' }}</p>
      <section v-for="row in actionable" :key="row.id" class="proposal">
        <strong>{{ actionLabels[row.status] }} · {{ row.name }}</strong>
        <p>{{ row.effect || '此操作将改变游戏存档' }}</p>
        <details>
          <summary>查看参数和预演</summary>
          <pre>{{ JSON.stringify(row.arguments, null, 2) }}
{{ JSON.stringify(row.preview, null, 2) }}</pre>
        </details>
        <div class="choices">
          <template v-if="row.status === 'proposed'">
            <button :disabled="!!pending" @click="command('action-reject', row.id)">拒绝</button>
            <button class="primary" :disabled="!!pending" @click="command('action-approve', row.id)">确认执行</button>
          </template>
          <button v-else :disabled="!!pending" @click="command('action-recover', row.id)">查回结果</button>
        </div>
      </section>
      <small v-if="lastReceipt">{{ lastReceipt.name }} · {{ actionLabels[lastReceipt.status] ?? lastReceipt.status }}</small>
    </div>
    <p v-if="problem || feedback" role="status" :class="{warning: problem}">{{ problem || feedback }}</p>
    <div v-if="suggestions.length" class="chips">
      <button v-for="text in suggestions" :key="text" :title="text" @click="input = text">{{ text }}</button>
    </div>
    <div class="ask">
      <textarea v-model="input" rows="2" maxlength="4000" placeholder="问问主控智脑…" aria-label="对话内容" @keydown="key" />
      <button v-if="session?.running" class="danger" @click="command('chat-cancel')" :disabled="!!pending">停止</button>
      <button v-else class="primary" :disabled="!ready || !input.trim() || !!pending" @click="submit">发送</button>
    </div>
  </section>
</template>

<style scoped>
.brain-card { display: flex; flex-direction: column; gap: 9px; container: brain / size; }
.transcript { min-height: 65px; flex: 1; overflow: auto; overscroll-behavior: contain; scrollbar-width: thin; padding-right: 3px; }
.chat-line { margin: 6px 0; padding: 4px 0; white-space: pre-wrap; user-select: text; }
.user { width: fit-content; max-width: 92%; margin-left: auto; padding: 6px 10px; background: #29465a; border-radius: 6px 6px 2px 6px; }
.proposal { border-left: 2px solid #ffc95a; padding: 5px 0 5px 10px; margin-top: 10px; }
.proposal strong { color: #ffd37d; }
.proposal details { margin: 4px 0 7px; }
.proposal summary { cursor: pointer; color: #c1d6e9; }
pre { font: inherit; white-space: pre-wrap; user-select: text; }
.ask { position: relative; }
.ask textarea { padding-right: 64px; }
.ask button { position: absolute; bottom: 8px; right: 7px; }
.chips { display: flex; gap: 5px; overflow: auto; scrollbar-width: thin; flex: none; }
.chips button { max-width: 87%; flex: none; overflow: hidden; text-overflow: ellipsis; }
/* 窄小预设里保持急停和输入框可见，正文自己滚动。 */
@container brain (max-height: 260px) {
  .transcript { min-height: 45px; }
  .ask textarea { min-height: 38px; height: 38px; padding-block: 6px; }
  .ask button { bottom: 5px; }
  .chips { margin-block: -3px; }
}
@container brain (max-height: 175px) {
  .chips { display: none; }
  .transcript { min-height: 38px; }
  .chat-line { margin-block: 1px; }
}
</style>

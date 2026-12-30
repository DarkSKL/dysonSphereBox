<script setup lang="ts">
import {computed, nextTick, onActivated, onBeforeUnmount, onDeactivated, onMounted, ref, watch} from 'vue'
import {useDialog, useMessage} from 'naive-ui'
import {ChevronDown, Cpu, CircleStop, Send, SquarePen, Workflow, RefreshCw, Link2} from '@lucide/vue'
import ModelPanel from '../../../components/dysonSphere/control/model-panel.vue'
import {useModelCatalog} from '../../../composables/agent/useModelCatalog'
import AssistantSwitch from '../../../components/dysonSphere/control/assistant-switch.vue'
import MarkdownContent from '../../agent/MarkdownContent.vue'
import {gameAssistantRepository} from '../../../services/game-assistant-repository'
import {CONTROL_HOME_PATH, setControlAssistantMode} from '../../../services/control-navigation'
import {parseAgentError} from '../../../services/agent'

definePage({meta: {layout: 'main', title: '游戏助手', keepAlive: true, fullBleed: true}})

// =============== 游戏助手独立规划视图 ===============
// 说明：快照和运行状态均来自仓库，局部仅保存输入、操作等待和页面事件订阅。
const active = ref(false)
const {active: connection, switching, refreshActiveConnection} = useModelCatalog()
const modelOpen = ref(false)
const {data: snapshot, isPending, error, refetch} = gameAssistantRepository.useSnapshot(() => active.value)
const {data: savedGoals, refetch: refetchGoals} = gameAssistantRepository.useGoals(() => active.value)
const message = useMessage()
const dialog = useDialog()
const draft = ref('')
const sending = ref(false)
const stopping = ref(false)
const resetting = ref(false)
const worldLoading = ref(false)
const binding = ref(false)
const actionLoading = ref(false)
const transcript = ref<HTMLElement>()
let unsubscribe: (() => void) | undefined
const messages = computed(() => snapshot.value?.messages ?? [])
const running = computed(() => !!snapshot.value?.running)
const control = computed(() => snapshot.value?.control)
const controlLabels: Record<string, string> = {paused:'暂停', normal:'动作执行', defense:'防御优先', review:'等待核对'}
const actionLabels: Record<string, string> = {proposed:'待确认', expired:'已失效', blocked:'已拦截', submitting:'提交中', pending:'待完成', applied:'已应用', partial:'部分完成', rejected:'已拒绝', unchanged:'未改变', satisfied:'已满足', unverified:'待验证', unknown:'结果未知', reviewed:'玩家已核对'}
const actionBusy = computed(() => !!control.value?.busy || actionLoading.value)
const goal = computed(() => snapshot.value?.goal?.objective || messages.value.find(item => item.role === 'user')?.content || '')
const goalOptions = computed(() => (savedGoals.value ?? []).map(item => ({label: item.objective.slice(0, 80), value: item.id})))
const world = computed(() => snapshot.value?.world)
const worldLabels: Record<string, string> = {unknown: '待观测', ready: '已读取', stale: '观测过期', no_world: '尚未进档', unavailable: '连接不可用', refreshing: '读取中'}
const worldLabel = computed(() => worldLabels[world.value?.status || 'unknown'] || '待观测')
const canBind = computed(() => !!snapshot.value?.id && world.value?.status === 'ready' && world.value.sessionId !== snapshot.value?.goal?.boundSessionId)
const statusLabel = computed(() => {
  if (stopping.value && running.value) return '正在停止'
  if (running.value && snapshot.value?.status === 'calling_tool') return '子智能体执行中'
  if (running.value || sending.value) return '正在规划'
  const last = messages.value.at(-1)
  if (last?.status === 'canceled') return '已停止'
  if (snapshot.value?.status === 'interrupted') return '上次运行中断'
  if (snapshot.value?.status === 'error') return '规划失败'
  return messages.value.length ? '等待下一步' : '等待目标'
})
const delegationLabels: Record<string, string> = {running: '执行中', done: '已完成', error: '失败', canceled: '已停止'}
const busy = computed(() => running.value || sending.value || resetting.value || worldLoading.value || binding.value || actionBusy.value)
const canSend = computed(() => !!snapshot.value?.configured && !!draft.value.trim() && !busy.value && !switching.value)

// 共享模型配置写入后回读游戏助手的发送条件，覆盖首次配置模型的场景。
watch(switching, pending => {
  if (!pending && active.value) void refetch()
  void refetchGoals()
})

function activate(): void {
  if (active.value) return
  active.value = true
  setControlAssistantMode('game')
  void refreshActiveConnection()
  unsubscribe = gameAssistantRepository.subscribe()
  void refetch()
}
function deactivate(): void {
  modelOpen.value = false
  active.value = false
  unsubscribe?.()
  unsubscribe = undefined
}
onMounted(activate)
onActivated(activate)
onDeactivated(deactivate)
onBeforeUnmount(deactivate)

watch([running, messages], async () => {
  if (!running.value) stopping.value = false
  if (!active.value) return
  await nextTick()
  const el = transcript.value
  if (el) el.scrollTop = el.scrollHeight
})

async function send(): Promise<void> {
  if (!canSend.value) return
  modelOpen.value = false
  const text = draft.value.trim()
  sending.value = true
  try {
    await gameAssistantRepository.send(text)
    if (draft.value.trim() === text) draft.value = ''
  } catch (error) {
    message.error(parseAgentError(error))
  } finally { sending.value = false }
}

async function stop(): Promise<void> {
  if (stopping.value) return
  stopping.value = true
  try { await gameAssistantRepository.stop() }
  catch (error) { stopping.value = false; message.error(parseAgentError(error)) }
  finally { if (!running.value) stopping.value = false }
}

// 说明：操作编号及参数由后端预演生成，确认框只提交原编号。
function approveAction(action: NonNullable<typeof control.value>['actions'][number]): void {
  if (busy.value || !action.canApprove) return
  dialog.warning({
    title: '确认执行游戏动作',
    content: `${action.name}\n参数：${action.args}\n本次操作会修改当前游戏世界，是否确认？`,
    positiveText: '确认执行', negativeText: '取消',
    async onPositiveClick() {
      actionLoading.value = true
      try { await gameAssistantRepository.approveAction(action.id) }
      catch (error) { message.warning(parseAgentError(error)) }
      finally { actionLoading.value = false }
    },
  })
}
async function recoverAction(id: string): Promise<void> {
  if (busy.value) return
  actionLoading.value = true
  try { await gameAssistantRepository.recoverAction(id) }
  catch (error) { message.warning(parseAgentError(error)) }
  finally { actionLoading.value = false }
}
function reviewAction(id: string): void {
  if (busy.value) return
  dialog.warning({title:'确认现场核对', content:'确认你已检查游戏中的实际物品、设施及任务状态。解除该动作的待核对限制后，仍需重新复核计划。', positiveText:'已核对现场',negativeText:'取消',async onPositiveClick(){
    actionLoading.value = true
    try { await gameAssistantRepository.reviewAction(id) }
    catch (error) { message.warning(parseAgentError(error)) }
    finally { actionLoading.value = false }
  }})
}

function newGoal(): void {
  if (busy.value) return
  dialog.warning({
    title: '创建新目标',
    content: '当前目标和规划历史将保留，可在历史目标中重新打开。',
    positiveText: '创建新目标',
    negativeText: '取消',
    async onPositiveClick() {
      resetting.value = true
      try {
        await gameAssistantRepository.reset()
        draft.value = ''
      } catch (error) {
        message.error(parseAgentError(error))
        return false
      } finally { resetting.value = false }
    },
  })
}
// 说明：世界刷新只读，切换或重新绑定目标由后端核对当前进档身份。
async function refreshWorld(): Promise<void> {
  if (worldLoading.value) return
  worldLoading.value = true
  try { await gameAssistantRepository.refreshWorld() }
  catch (error) { message.warning(parseAgentError(error)) }
  finally { worldLoading.value = false }
}
async function bindWorld(): Promise<void> {
  if (!canBind.value || busy.value) return
  binding.value = true
  try { await gameAssistantRepository.bindWorld() }
  catch (error) { message.error(parseAgentError(error)) }
  finally { binding.value = false }
}
async function openGoal(id: string | null): Promise<void> {
  if (!id || id === snapshot.value?.id || busy.value) return
  resetting.value = true
  try { await gameAssistantRepository.openGoal(id); draft.value = '' }
  catch (error) { message.error(parseAgentError(error)) }
  finally { resetting.value = false }
}
</script>

<template>
  <section class="game-assistant" aria-label="游戏助手">
    <!-- ~ 工作区模式与规划状态 -->
    <header class="assistant-header">
      <AssistantSwitch active="game" />
      <div class="flex items-center gap-3 min-w-0">
        <n-tag size="small" :type="running ? 'info' : 'default'" :bordered="false">{{ statusLabel }}</n-tag>
        <n-button size="small" :disabled="busy || !messages.length" @click="newGoal">
          <template #icon><SquarePen :size="15" /></template>新目标
        </n-button>
      </div>
    </header>

    <div class="assistant-body">
      <!-- ~ 当前目标和状态信息 -->
      <aside class="goal-panel">
        <h2>当前目标</h2>
        <n-select v-if="goalOptions.length" size="small" class="mb-3" :value="snapshot?.id || null" :options="goalOptions" placeholder="历史目标" :disabled="busy" @update:value="openGoal" />
        <p class="goal-content" :class="{'is-empty': !goal}">{{ goal || '等待输入游戏目标' }}</p>
        <dl class="state-list">
          <div><dt>控制模式</dt><dd>{{ controlLabels[control?.mode || 'paused'] }}</dd></div>
          <div><dt>游戏数据</dt><dd :title="world?.error">{{ worldLabel }}</dd></div>
          <div v-if="world?.sessionId"><dt>进档</dt><dd class="truncate" :title="world.sessionId">{{ world.saveRef || world.sessionId.slice(0, 8) }}</dd></div>
          <div v-if="world?.planetId != null"><dt>星球 ID</dt><dd class="type-mono">{{ world.planetId }}</dd></div>
          <div v-if="world?.tick"><dt>游戏刻</dt><dd class="type-mono">{{ world.tick }}</dd></div>
          <div v-if="snapshot?.goal?.boundSessionId"><dt>目标绑定</dt><dd :title="snapshot.goal.boundSessionId">{{ snapshot.goal.boundSessionId.slice(0, 8) }}</dd></div>
        </dl>
        <div class="world-actions">
          <n-button size="small" :loading="worldLoading" :disabled="running || binding || actionBusy" @click="refreshWorld"><template #icon><RefreshCw :size="14" /></template>刷新游戏</n-button>
          <n-button v-if="canBind" size="small" :loading="binding" :disabled="busy" @click="bindWorld"><template #icon><Link2 :size="14" /></template>{{ snapshot?.goal?.boundSessionId ? '重新绑定' : '绑定进档' }}</n-button>
        </div>
        <p v-if="world?.error" class="prototype-note">{{ world.error }}</p>
        <p v-if="world?.needsReview" class="prototype-note">世界或计划需要重新核对，旧进档进度仅供参考。</p>
        <p v-if="control?.message" class="prototype-note">{{ control.message }}</p>
        <div v-if="control?.actions?.length" class="plan-section">
          <h2>游戏动作</h2>
          <div v-for="action in control.actions" :key="action.id" class="plan-stage">
            <div class="flex items-center justify-between gap-2"><strong class="break-all">{{ action.name }}</strong><n-tag size="small" :type="action.canApprove ? 'warning' : action.canRecover ? 'error' : 'default'">{{ actionLabels[action.status] || action.status }}</n-tag></div>
            <p v-if="action.message">{{ action.message }}</p>
            <details class="my-2"><summary>参数与证据</summary><pre class="whitespace-pre-wrap break-all type-mono">{{ action.args }}\n{{ action.preview }}\n{{ action.receipt }}</pre></details>
            <div class="flex flex-wrap gap-2">
              <n-button v-if="action.canApprove" size="tiny" type="primary" :disabled="busy" @click="approveAction(action)">确认执行</n-button>
              <n-button v-if="action.canRecover" size="tiny" :disabled="busy" @click="recoverAction(action.id)">查询回执</n-button>
              <n-button v-if="action.canReview" size="tiny" :disabled="busy" @click="reviewAction(action.id)">现场已核对</n-button>
            </div>
          </div>
        </div>
        <p v-if="snapshot?.persistenceError" class="prototype-note" style="color:var(--ds-error)">{{ snapshot.persistenceError }}</p>
        <div v-if="snapshot?.goal?.stages?.length" class="plan-section">
          <h2>阶段计划 <small>V{{ snapshot.goal.planVersion }}</small></h2>
          <div v-for="stage in snapshot.goal.stages" :key="stage.id" class="plan-stage">
            <strong>{{ stage.title }}</strong> <small>待执行</small><p>{{ stage.objective }}</p>
            <small v-if="stage.dependsOn.length">依赖 {{ stage.dependsOn.join('、') }}</small>
            <ul><li v-for="criterion in stage.criteria" :key="criterion">{{ criterion }}</li></ul>
          </div>
        </div>
        <p class="prototype-note">目标和阶段计划会自动保存，重新启动后可恢复历史目标。</p>
      </aside>

      <!-- ~ 独立规划对话 -->
      <main class="conversation">
        <div ref="transcript" class="transcript" role="log" aria-label="规划对话" aria-live="polite">
          <n-spin v-if="isPending && !snapshot" class="center-state" />
          <div v-else-if="error && !snapshot" class="center-state">
            <n-alert type="error" :title="parseAgentError(error)" />
            <n-button class="mt-3" @click="refetch()">重试</n-button>
          </div>
          <div v-else-if="!messages.length" class="center-state welcome-state">
            <Workflow :size="38" :stroke-width="1.3" />
            <h1>规划你的下一项游戏目标</h1>
            <p>描述当前发展阶段、资源情况和希望达成的目标，游戏助手将分析依赖、阶段任务与验收条件。</p>
          </div>
          <article v-for="item in messages" :key="item.id" class="message-row" :class="{'is-user': item.role === 'user'}">
            <div class="message-content">
              <div class="message-role">{{ item.role === 'user' ? '玩家' : item.kind === 'delegation' ? (item.toolName || '工具助手') + ' · ' + (delegationLabels[item.status || ''] || '查询') : '游戏助手' }}</div>
              <div v-if="item.role === 'user' || item.status !== 'done'" class="plain-message" :class="{'is-error': item.status === 'error'}">{{ item.content }}</div>
              <MarkdownContent v-else :content="item.content" />
            </div>
          </article>
          <div v-if="running" class="thinking-row"><n-spin :size="15" />{{ stopping ? '正在停止规划…' : snapshot?.status === 'calling_tool' ? '等待子智能体任务结果…' : '游戏助手正在分析目标…' }}</div>
        </div>

        <!-- ~ 玩家需求输入及运行控制 -->
        <footer class="composer-area">
          <n-alert v-if="snapshot && !snapshot.configured" type="warning" :show-icon="false" class="mb-3">
            请先在<RouterLink :to="CONTROL_HOME_PATH" class="settings-link">工具助手</RouterLink>中配置共享的模型连接。
          </n-alert>
          <n-input v-model:value="draft" type="textarea" :maxlength="4000" :autosize="{minRows: 2, maxRows: 5}" placeholder="输入游戏目标或补充当前存档的信息…" :disabled="resetting" @keydown.ctrl.enter.prevent="send" />
          <div class="composer-actions">
            <!-- ~ 使用工具助手的模型目录和思考等级，下一次规划读取已保存的连接 -->
            <n-popover v-model:show="modelOpen" trigger="click" placement="top-start"
              :show-arrow="false" :style="{padding: 0}" @update:show="show => show && refreshActiveConnection()">
              <template #trigger>
                <button type="button" class="model-picker" :disabled="busy || switching"
                  aria-haspopup="dialog" :aria-expanded="modelOpen"
                  :title="'与工具助手共用模型 · ' + (connection.model || snapshot?.model || '选择模型')">
                  <Cpu :size="15" />
                  <span class="truncate">{{ switching ? '切换中…' : connection.model || snapshot?.model || '选择模型' }}</span>
                  <ChevronDown :size="14" />
                </button>
              </template>
              <ModelPanel v-if="modelOpen" @close="modelOpen = false" />
            </n-popover>
            <span class="key-hint">Ctrl + Enter 发送</span>
            <n-button v-if="running || actionBusy || control?.monitoring || control?.actions?.some(action => action.status === 'proposed') || control?.mode === 'defense'" size="small" :loading="stopping" @click="stop">
              <template #icon><CircleStop :size="15" /></template>{{ running ? '停止规划' : '停止控制' }}
            </n-button>
            <n-button v-if="!running && !actionBusy" size="small" type="primary" :disabled="!canSend" :loading="sending" @click="send">
              <template #icon><Send :size="15" /></template>发送
            </n-button>
          </div>
        </footer>
      </main>
    </div>
  </section>
</template>

<style scoped lang="scss">
.game-assistant {
  display: flex;
  flex-direction: column;
  height: 100%;
  min-height: 0;
  min-width: 0;
  color: var(--ds-text-primary);
}
.assistant-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  flex-shrink: 0;
  padding: 8px 18px;
  border-bottom: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-shell);
}
.assistant-body { display: flex; flex: 1; min-height: 0; }
.goal-panel {
  flex: 0 0 244px;
  min-width: 0;
  padding: 22px 18px;
  border-right: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-shell);
  overflow: auto;
  h2 { font-size: 14px; font-weight: 700; margin: 0 0 12px; }
}
.goal-content { margin: 0 0 22px; line-height: 1.7; overflow-wrap: anywhere; white-space: pre-wrap; }
.is-empty, .world-actions { display: flex; flex-wrap: wrap; gap: 6px; margin-top: 12px; }
.plan-section { margin-top: 18px; padding-top: 14px; border-top: 1px solid var(--ds-border-subtle); }
.plan-section h2 small { font-weight: 400; color: var(--ds-text-secondary); }
.plan-stage { padding: 10px 0; border-bottom: 1px solid var(--ds-border-subtle); overflow-wrap: anywhere; font-size: 12px; }
.plan-stage p, .plan-stage ul { margin: 5px 0; }
.plan-stage ul { padding-left: 16px; list-style: disc; color: var(--ds-text-secondary); }
.plan-stage small { color: var(--ds-text-secondary); }
.prototype-note { color: var(--ds-text-secondary); }
.state-list {
  display: grid;
  gap: 12px;
  border-top: 1px solid var(--ds-border-subtle);
  padding-top: 16px;
  font-size: 12px;
  > div { display: flex; justify-content: space-between; align-items: baseline; gap: 12px; }
  dt { color: var(--ds-text-secondary); flex: none; }
  dd { min-width: 0; margin: 0; text-align: right; }
}
.model-picker {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
  max-width: min(60%, 320px);
  padding: 6px 8px;
  border: 0;
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-primary);
  cursor: pointer;
  svg { flex: none; }
  &:hover:enabled, &[aria-expanded='true'] { background: var(--ds-active-bg); }
  &:disabled { cursor: default; opacity: .65; }
}
.key-hint { margin-left: auto; white-space: nowrap; }
.composer-actions { gap: 10px; container-type: inline-size; }
@container (max-width: 420px) { .key-hint { display: none; } }
.prototype-note { margin: 18px 0 0; font-size: 12px; line-height: 1.65; }
.conversation { display: flex; flex-direction: column; flex: 1; min-width: 0; min-height: 0; }
.transcript { flex: 1; min-height: 0; overflow-y: auto; padding: 24px clamp(16px, 4vw, 52px); }
.center-state { max-width: 540px; margin: 64px auto 0; text-align: center; }
.welcome-state {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 10px;
  color: var(--ds-text-secondary);
  h1 { font-size: 19px; font-weight: 700; color: var(--ds-text-primary); margin: 0; }
  p { font-size: 13px; line-height: 1.8; margin: 0; }
}
.message-row { display: flex; margin: 0 auto 20px; max-width: 780px; }
.message-content { min-width: 0; max-width: 100%; overflow-wrap: anywhere; }
.message-role { font-size: 12px; color: var(--ds-text-secondary); margin-bottom: 8px; }
.is-user { justify-content: flex-end; .message-content { max-width: min(85%, 600px); } .message-role { text-align: right; } }
.plain-message { white-space: pre-wrap; line-height: 1.7; }
.is-user .plain-message { border-radius: 4px; background: var(--ds-bg-panel-elevated); border: 1px solid var(--ds-border-subtle); padding: 10px 14px; }
.is-error { color: var(--ds-error); }
.thinking-row { display: flex; gap: 8px; align-items: center; max-width: 780px; margin: 0 auto; color: var(--ds-text-secondary); font-size: 13px; }
.composer-area { padding: 12px clamp(16px, 4vw, 52px) 18px; border-top: 1px solid var(--ds-border-subtle); flex-shrink: 0; }
.composer-actions { display: flex; align-items: center; justify-content: space-between; margin-top: 10px; color: var(--ds-text-secondary); font-size: 12px; }
.settings-link { text-decoration: underline; color: var(--ds-brand); }
@media (max-width: 900px) { .goal-panel { flex-basis: 184px; padding: 16px 12px; } }
@media (max-width: 670px) {
  .assistant-body { flex-direction: column; }
  .goal-panel { flex: none; border-right: 0; border-bottom: 1px solid var(--ds-border-subtle); padding: 8px 14px; max-height: 140px; }
  .goal-panel h2 { margin-bottom: 4px; }
  .goal-content { margin-bottom: 8px; max-height: 42px; overflow: auto; }
  .state-list { display: flex; gap: 10px; flex-wrap: wrap; padding-top: 8px; }
  .state-list > div { gap: 5px; }
  .prototype-note { display: none; }
  .assistant-header { padding-inline: 8px; }
  .center-state { margin-top: 20px; }
}
</style>

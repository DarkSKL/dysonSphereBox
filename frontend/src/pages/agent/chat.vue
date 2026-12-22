<script setup lang="ts">
import {
  AlertCircle,
  CheckCircle2,
  Plus,
  RefreshCw,
  SendHorizontal,
  Settings2,
  Sparkles,
  Square,
  Trash2,
  Wrench,
} from '@lucide/vue'
import {computed, nextTick, ref, watch} from 'vue'
import {useAgentChat} from '../../composables/agent/useChat'

definePage({meta: {layout: 'main', title: 'AI 助手', keepAlive: true, fullBleed: true}})

// =============== 聊天页编排 ===============
// 说明：页面只负责渲染状态、收集输入和展示任务卡片；会话、工具与蓝图任务状态全部来自 useAgentChat。
// 边界：消息文本按纯文本展示，不解析 Markdown 或执行工具返回内容中的任何指令。
const chat = useAgentChat()
const {
  status,
  sessions,
  activeSessionId,
  activeSession,
  tasks,
  draft,
  initializing,
  creating,
  sending,
  error,
  settingsOpen,
  settingsSaving,
  settingsError,
  hasApiKey,
  settingsForm,
  configured,
  activeRunning,
  anyRunning,
  sendDisabled,
  enabledTools,
  tools,
  activeStatusLabel,
} = chat

const messageListRef = ref<HTMLElement | null>(null)

const quickPrompts = [
  {label: '查看应用与开服状态', prompt: '请帮我查看当前应用状态和开服状态。'},
  {label: '检查 Mod 更新', prompt: '检查已安装的 Mod 有没有可用更新。'},
  {label: '列出可用数据集', prompt: '列出当前可用的量化数据集，并说明物品如何查询。'},
  {label: '做一条蓝糖生产线', prompt: '帮我规划一条每分钟 60 个蓝糖的生产线，并生成蓝图。'},
] as const

const writePermissions = computed(() => {
  const result: string[] = []
  if (status.value?.allowModWrite) result.push('Mod')
  if (status.value?.allowBlueprintWrite) result.push('蓝图')
  if (status.value?.allowMultiplayerWrite) result.push('联机')
  return result
})

const composerHint = computed(() => {
  if (!configured.value) return '请先在「设置与工具」中配置模型连接'
  if (activeRunning.value) return '正在执行，可点击停止中断本次回复'
  if (anyRunning.value) return '已有会话正在运行，请等待完成或停止'
  return 'Enter 发送，Shift+Enter 换行'
})

function formatTime(value: number): string {
  if (!value) return ''
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return ''
  return date.toLocaleString('zh-CN', {month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', hour12: false})
}

function formatBytes(value: number): string {
  if (!value || value <= 0) return '0 B'
  if (value < 1024) return `${value} B`
  if (value < 1024 * 1024) return `${(value / 1024).toFixed(1)} KB`
  return `${(value / 1024 / 1024).toFixed(2)} MB`
}

function taskStatusLabel(value: string): string {
  switch (value) {
    case 'queued':
      return '排队中'
    case 'running':
      return '生成中'
    case 'saving':
      return '保存中'
    case 'succeeded':
      return '已完成'
    case 'failed':
      return '失败'
    case 'canceled':
      return '已取消'
    default:
      return value || '未知'
  }
}

function taskStatusType(value: string): 'default' | 'info' | 'success' | 'warning' | 'error' {
  switch (value) {
    case 'running':
    case 'saving':
      return 'info'
    case 'succeeded':
      return 'success'
    case 'failed':
      return 'error'
    case 'canceled':
      return 'default'
    default:
      return 'default'
  }
}

function domainLabel(value: string): string {
  switch (value) {
    case 'read':
      return '只读'
    case 'mod':
      return 'Mod'
    case 'blueprint':
      return '蓝图'
    case 'multiplayer':
      return '联机'
    default:
      return value || '未知'
  }
}

interface TaskNotificationSummary {
  taskId: string
  status: string
  statusMessage: string
  isError: boolean
  result: Record<string, unknown> | null
  errorMessage: string
}

function parseTaskNotification(content: string): TaskNotificationSummary {
  try {
    const parsed = JSON.parse(content) as Record<string, unknown>
    const result = parsed.result && typeof parsed.result === 'object'
      ? parsed.result as Record<string, unknown>
      : null
    const error = parsed.error && typeof parsed.error === 'object'
      ? parsed.error as Record<string, unknown>
      : null
    return {
      taskId: typeof parsed.taskId === 'string' ? parsed.taskId : '',
      status: typeof parsed.status === 'string' ? parsed.status : '',
      statusMessage: typeof parsed.statusMessage === 'string' ? parsed.statusMessage : '',
      isError: parsed.isError === true,
      result,
      errorMessage: error && typeof error.message === 'string' ? error.message : '',
    }
  } catch {
    return {taskId: '', status: '', statusMessage: content, isError: false, result: null, errorMessage: ''}
  }
}

function taskNotificationLabel(status: string): string {
  switch (status) {
    case 'completed':
      return '已完成'
    case 'failed':
      return '执行异常'
    case 'cancelled':
      return '已取消'
    case 'working':
      return '进行中'
    case 'input_required':
      return '需要输入'
    default:
      return status || '任务通知'
  }
}

function taskNotificationType(summary: TaskNotificationSummary): 'default' | 'info' | 'success' | 'warning' | 'error' {
  if (summary.isError || summary.status === 'failed') return 'error'
  if (summary.status === 'cancelled') return 'default'
  if (summary.status === 'completed') return 'success'
  return 'info'
}

function taskNotificationResultText(summary: TaskNotificationSummary, key: string): string {
  const value = summary.result?.[key]
  return typeof value === 'string' || typeof value === 'number' ? String(value) : ''
}

function scrollToBottom(): void {
  void nextTick(() => {
    const element = messageListRef.value
    if (element) element.scrollTop = element.scrollHeight
  })
}

watch(
  [() => activeSession.value?.messages.length ?? 0, () => activeSessionId.value, activeRunning],
  () => scrollToBottom(),
)

async function refreshAll(): Promise<void> {
  await Promise.all([chat.refreshStatus(), chat.refreshSessions(), chat.refreshTasks()])
  await chat.refreshActiveSession()
}

function handleKeydown(event: KeyboardEvent): void {
  if (event.key !== 'Enter' || event.shiftKey) return
  if (event.isComposing || event.keyCode === 229) return
  event.preventDefault()
  void chat.send()
}

function handleSettingsVisibility(value: boolean): void {
  if (value) {
    settingsOpen.value = true
    return
  }
  chat.closeSettings()
}

// 包装 composable 方法，避免模板直接引用未解包的 composable 对象。
function openSettings(): void { void chat.openSettings() }
function closeSettings(): void { chat.closeSettings() }
function saveSettings(): void { void chat.saveSettings() }
function createSession(): void { void chat.createSession() }
function selectSession(sessionId: string): void { void chat.selectSession(sessionId) }
function removeSession(sessionId: string): void { void chat.removeSession(sessionId) }
function sendMessage(): void { void chat.send() }
function sendPrompt(text: string): void { void chat.sendPrompt(text) }
function stopRun(): void { void chat.stopRun() }
function clearError(): void { chat.clearError() }
</script>

<template>
  <section class="agent-page" aria-label="AI 助手">
    <!-- ~ 会话侧栏 -->
    <!-- * 说明：展示新建会话入口、会话列表与当前模型/权限摘要 -->
    <!-- * 交互：点击会话切换，悬停后可删除；运行中会话显示状态点 -->
    <!-- * 依赖：sessions、activeSessionId、status -->
    <aside class="agent-sidebar">
      <header class="agent-sidebar-header">
        <div class="agent-sidebar-heading">
          <h1>AI 助手</h1>
          <p>应用内工具调用与蓝图生成</p>
        </div>
        <n-tooltip>
          <template #trigger>
            <n-button circle secondary size="small" aria-label="新建会话" :loading="creating" @click="createSession">
              <template #icon><Plus :size="16" /></template>
            </n-button>
          </template>
          新建会话
        </n-tooltip>
      </header>

      <div class="agent-session-list" role="list">
        <div
          v-for="session in sessions"
          :key="session.id"
          role="listitem"
          class="agent-session"
          :class="{ 'is-active': session.id === activeSessionId }"
        >
          <button type="button" class="agent-session-main" :aria-current="session.id === activeSessionId ? 'true' : undefined" @click="selectSession(session.id)">
            <span class="agent-session-title">{{ session.title }}</span>
            <span class="agent-session-meta">
              <span v-if="session.running" class="agent-running-dot" aria-hidden="true"></span>
              {{ session.running ? '运行中' : `${session.messageCount} 条消息` }} · {{ formatTime(session.updatedAt) }}
            </span>
          </button>
          <n-popconfirm @positive-click="removeSession(session.id)">
            <template #trigger>
              <n-button class="agent-session-delete" quaternary circle size="tiny" :aria-label="`删除会话 ${session.title}`">
                <template #icon><Trash2 :size="14" /></template>
              </n-button>
            </template>
            删除该会话及其消息记录？
          </n-popconfirm>
        </div>
        <div v-if="!sessions.length" class="agent-session-empty">
          {{ initializing ? '正在加载会话…' : '还没有会话，点击右上角新建。' }}
        </div>
      </div>

      <footer class="agent-sidebar-footer">
        <div class="agent-param-row">
          <span>模型</span>
          <strong :title="status?.model || '未配置'">{{ status?.model || '未配置' }}</strong>
        </div>
        <div class="agent-param-row">
          <span>可用工具</span>
          <strong>{{ status?.toolCount ?? 0 }}</strong>
        </div>
        <div class="agent-param-row">
          <span>写入权限</span>
          <strong>{{ writePermissions.length ? writePermissions.join(' / ') : '全部关闭' }}</strong>
        </div>
      </footer>
    </aside>

    <!-- ~ 对话主区域 -->
    <!-- * 说明：顶部状态、蓝图任务条、消息列表与输入区组成纵向布局 -->
    <!-- * 交互：消息区独立滚动；发送/停止按钮随运行状态变化 -->
    <!-- * 依赖：activeSession、tasks、configured、sendDisabled -->
    <section class="agent-main">
      <header class="agent-main-header">
        <div class="agent-main-title">
          <h2>{{ activeSession?.title || '新对话' }}</h2>
          <span v-if="activeSession" class="agent-status-line">
            <span v-if="activeRunning" class="agent-running-dot" aria-hidden="true"></span>
            {{ activeStatusLabel }} · {{ activeSession.messages.length }} 条消息
          </span>
          <span v-else class="agent-status-line">配置模型后即可用自然语言操作应用能力</span>
        </div>
        <div class="agent-header-actions">
          <n-tag v-if="!configured" type="warning" size="small" round>未配置模型</n-tag>
          <n-tag v-else type="success" size="small" round>{{ status?.model }}</n-tag>
          <n-tooltip>
            <template #trigger>
              <n-button secondary size="small" :loading="initializing" aria-label="刷新状态" @click="refreshAll">
                <template #icon><RefreshCw :size="15" /></template>
              </n-button>
            </template>
            刷新状态
          </n-tooltip>
          <n-button secondary size="small" @click="openSettings">
            <template #icon><Settings2 :size="15" /></template>
            设置与工具
          </n-button>
        </div>
      </header>

      <n-alert v-if="error" type="error" closable class="agent-alert" @close="clearError">
        {{ error }}
      </n-alert>

      <section v-if="tasks.length" class="agent-tasks" aria-label="蓝图生成任务">
        <div class="agent-tasks-header">
          <span>蓝图任务</span>
          <span class="agent-tasks-count">{{ tasks.length }} 个最近任务</span>
        </div>
        <div class="agent-task-list">
          <article v-for="task in tasks" :key="task.taskId" class="agent-task" :class="`is-${task.status}`">
            <div class="agent-task-top">
              <n-tag :type="taskStatusType(task.status)" size="small" :bordered="false">{{ taskStatusLabel(task.status) }}</n-tag>
              <span class="agent-task-name">{{ task.name || '未命名蓝图' }}</span>
              <span class="agent-task-id type-mono">{{ task.taskId }}</span>
            </div>
            <p class="agent-task-message">{{ task.message || '等待生成' }}</p>
            <div class="agent-task-metrics">
              <span v-if="task.buildingCount">建筑 {{ task.buildingCount }}</span>
              <span v-if="task.areas">区域 {{ task.areas }}</span>
              <span v-if="task.blueprintLength">{{ formatBytes(task.blueprintLength) }}</span>
              <span v-if="task.saved">已保存{{ task.blueprintItemId ? `：${task.blueprintItemId}` : '' }}</span>
              <span v-else-if="task.status === 'succeeded'">尚未保存</span>
            </div>
            <p v-if="task.saveError" class="agent-task-error">保存失败：{{ task.saveError }}（可在对话中要求重试保存）</p>
            <details v-if="task.warnings?.length" class="agent-task-warnings">
              <summary>{{ task.warnings.length }} 条警告</summary>
              <ul>
                <li v-for="(warning, index) in task.warnings" :key="index">{{ warning }}</li>
              </ul>
            </details>
          </article>
        </div>
      </section>

      <div ref="messageListRef" class="agent-messages" :aria-busy="activeRunning">
        <div v-if="!activeSession || !activeSession.messages.length" class="agent-empty">
          <div class="agent-empty-icon"><Sparkles :size="26" /></div>
          <template v-if="!configured">
            <h3>先配置模型连接</h3>
            <p>填写 OpenAI 兼容接口的 Base URL、模型名与 API Key 后即可开始对话；写入能力默认关闭，可在设置中按域开启。</p>
            <n-button type="primary" @click="openSettings">
              <template #icon><Settings2 :size="15" /></template>
              配置模型连接
            </n-button>
          </template>
          <template v-else>
            <h3>用自然语言操作戴森球盒子</h3>
            <p>例如安装或更新 Mod、查询开服状态、生成产线蓝图，或连接联机房间。模型会通过内置 MCP 工具调用应用能力。</p>
            <div class="agent-prompts">
              <button
                v-for="prompt in quickPrompts"
                :key="prompt.label"
                type="button"
                class="agent-prompt"
                :disabled="anyRunning"
                @click="sendPrompt(prompt.prompt)"
              >
                {{ prompt.label }}
              </button>
            </div>
          </template>
        </div>

        <template v-else>
          <template v-for="message in activeSession.messages" :key="message.id">
            <div v-if="message.role === 'user'" class="agent-message is-user">
              <div class="agent-message-label">你</div>
              <div class="agent-bubble">{{ message.content }}</div>
            </div>
            <div v-else-if="message.role === 'assistant'" class="agent-message is-assistant">
              <div class="agent-message-label">AI 助手</div>
              <div v-if="message.content" class="agent-bubble" :class="{ 'is-error': message.isError }">{{ message.content }}</div>
              <div v-if="message.toolCalls?.length" class="agent-tool-calls">
                <details v-for="call in message.toolCalls" :key="call.id" class="agent-tool-call">
                  <summary>
                    <Wrench :size="13" aria-hidden="true" />
                    <span class="agent-tool-call-name">{{ call.name }}</span>
                    <span class="agent-tool-call-hint">参数</span>
                  </summary>
                  <pre class="agent-tool-pre">{{ call.arguments || '{}' }}</pre>
                </details>
              </div>
            </div>
            <div v-else-if="message.role === 'tool'" class="agent-message is-tool">
              <details class="agent-tool-result" :class="{ 'is-error': message.isError }">
                <summary>
                  <AlertCircle v-if="message.isError" :size="13" aria-hidden="true" />
                  <CheckCircle2 v-else :size="13" aria-hidden="true" />
                  <span class="agent-tool-call-name">{{ message.toolName || '工具' }}</span>
                  <span class="agent-tool-result-hint">{{ message.isError ? '失败' : '结果' }}</span>
                </summary>
                <pre class="agent-tool-pre">{{ message.content }}</pre>
              </details>
            </div>
            <div v-else-if="message.role === 'notification'" class="agent-message is-notification">
              <div class="agent-message-label">系统任务通知</div>
              <div class="agent-notification-card" :class="{ 'is-error': message.isError }">
                <div class="agent-notification-head">
                  <span class="agent-notification-title">
                    蓝图任务 <code v-if="parseTaskNotification(message.content).taskId" class="type-mono">{{ parseTaskNotification(message.content).taskId }}</code>
                  </span>
                  <n-tag :type="taskNotificationType(parseTaskNotification(message.content))" size="small" :bordered="false">
                    {{ taskNotificationLabel(parseTaskNotification(message.content).status) }}
                  </n-tag>
                </div>
                <p class="agent-notification-message">{{ parseTaskNotification(message.content).statusMessage || '任务状态已更新' }}</p>
                <div v-if="parseTaskNotification(message.content).result" class="agent-task-metrics">
                  <span v-if="taskNotificationResultText(parseTaskNotification(message.content), 'buildingCount')">建筑 {{ taskNotificationResultText(parseTaskNotification(message.content), 'buildingCount') }}</span>
                  <span v-if="taskNotificationResultText(parseTaskNotification(message.content), 'areas')">区域 {{ taskNotificationResultText(parseTaskNotification(message.content), 'areas') }}</span>
                  <span v-if="taskNotificationResultText(parseTaskNotification(message.content), 'blueprintLength')">{{ formatBytes(Number(taskNotificationResultText(parseTaskNotification(message.content), 'blueprintLength'))) }}</span>
                  <span v-if="parseTaskNotification(message.content).result?.saved === true">已保存{{ taskNotificationResultText(parseTaskNotification(message.content), 'blueprintItemId') ? `：${taskNotificationResultText(parseTaskNotification(message.content), 'blueprintItemId')}` : '' }}</span>
                  <span v-else-if="parseTaskNotification(message.content).result?.saveError">保存失败：{{ taskNotificationResultText(parseTaskNotification(message.content), 'saveError') }}</span>
                </div>
                <p v-if="parseTaskNotification(message.content).errorMessage" class="agent-task-error">{{ parseTaskNotification(message.content).errorMessage }}</p>
                <details class="agent-notification-raw">
                  <summary>查看通知数据</summary>
                  <pre class="agent-tool-pre">{{ message.content }}</pre>
                </details>
              </div>
            </div>
          </template>
          <div v-if="activeRunning" class="agent-typing">
            <n-spin size="small" />
            <span>{{ activeStatusLabel || '正在处理' }}…</span>
          </div>
        </template>
      </div>

      <footer class="agent-composer">
        <n-input
          v-model:value="draft"
          type="textarea"
          :autosize="{minRows: 2, maxRows: 6}"
          :disabled="!configured"
          placeholder="描述你想让助手完成的操作，例如：检查 Mod 更新，或做一条每分钟 60 个蓝糖的生产线并生成蓝图……"
          aria-label="消息内容"
          @keydown="handleKeydown"
        />
        <div class="agent-composer-actions">
          <span class="agent-composer-hint">{{ composerHint }}</span>
          <div class="agent-composer-buttons">
            <n-button v-if="activeRunning" secondary type="error" :loading="sending" @click="stopRun">
              <template #icon><Square :size="14" /></template>
              停止
            </n-button>
            <n-button type="primary" :loading="sending" :disabled="sendDisabled" @click="sendMessage">
              <template #icon><SendHorizontal :size="15" /></template>
              发送
            </n-button>
          </div>
        </div>
      </footer>
    </section>

    <!-- ~ 设置与工具抽屉 -->
    <!-- * 说明：编辑模型连接、按域开启写入权限并查看当前工具清单 -->
    <!-- * 交互：保存前不关闭抽屉；API Key 为空表示保留已保存值 -->
    <!-- * 依赖：settingsForm、hasApiKey、tools、settingsError -->
    <n-drawer
      :show="settingsOpen"
      :width="520"
      placement="right"
      :mask-closable="!settingsSaving"
      @update:show="handleSettingsVisibility"
    >
      <n-drawer-content title="AI 助手设置" closable>
        <div class="agent-settings">
          <section class="agent-settings-section">
            <h3>模型连接</h3>
            <div class="agent-field">
              <span>Base URL</span>
              <n-input v-model:value="settingsForm.baseUrl" placeholder="https://api.openai.com/v1" clearable :disabled="settingsSaving" />
            </div>
            <div class="agent-field">
              <span>模型名称</span>
              <n-input v-model:value="settingsForm.model" placeholder="例如 gpt-4o-mini" clearable :disabled="settingsSaving" />
            </div>
            <div class="agent-field">
              <span>API Key</span>
              <n-input
                v-model:value="settingsForm.apiKey"
                type="password"
                show-password-on="click"
                :placeholder="hasApiKey ? '已保存，留空保持不变' : '输入 API Key（可留空）'"
                clearable
                :disabled="settingsSaving"
              />
            </div>
            <p class="agent-field-hint">接口使用 OpenAI 兼容的 <code>/chat/completions</code>；密钥仅保存于本地后端，不会回显或写入日志。</p>
          </section>

          <section class="agent-settings-section">
            <h3>工具写入权限</h3>
            <div class="agent-permission-row">
              <div>
                <strong>Mod 写入</strong>
                <p>安装、更新、卸载、启停 Mod 与开服</p>
              </div>
              <n-switch v-model:value="settingsForm.allowModWrite" :disabled="settingsSaving" />
            </div>
            <div class="agent-permission-row">
              <div>
                <strong>蓝图写入</strong>
                <p>量化求解、生成、取消与保存蓝图</p>
              </div>
              <n-switch v-model:value="settingsForm.allowBlueprintWrite" :disabled="settingsSaving" />
            </div>
            <div class="agent-permission-row">
              <div>
                <strong>联机写入</strong>
                <p>连接、开房、进房、邀请、踢人、关房与重试链路</p>
              </div>
              <n-switch v-model:value="settingsForm.allowMultiplayerWrite" :disabled="settingsSaving" />
            </div>
            <p class="agent-field-hint">默认全部关闭；只读查询工具始终启用。关闭后对应写入工具不会出现在模型可用工具清单中。</p>
          </section>

          <section class="agent-settings-section">
            <div class="agent-tools-header">
              <h3>可用工具</h3>
              <span>{{ enabledTools.length }} / {{ tools.length }} 已启用</span>
            </div>
            <div class="agent-tool-list">
              <div
                v-for="tool in tools"
                :key="tool.name"
                class="agent-tool-item"
                :class="{'is-disabled': !tool.enabled}"
              >
                <div class="agent-tool-item-top">
                  <code>{{ tool.name }}</code>
                  <n-tag size="small" :bordered="false" :type="tool.enabled ? (tool.readOnly ? 'default' : 'info') : 'default'">
                    {{ domainLabel(tool.domain) }}{{ tool.destructive ? ' · 破坏性' : '' }}
                  </n-tag>
                  <span v-if="!tool.enabled" class="agent-tool-disabled">未启用</span>
                </div>
                <p>{{ tool.description }}</p>
              </div>
            </div>
          </section>

          <n-alert v-if="settingsError" type="error" class="agent-settings-error">{{ settingsError }}</n-alert>

          <div class="agent-settings-actions">
            <n-button :disabled="settingsSaving" @click="closeSettings">取消</n-button>
            <n-button type="primary" :loading="settingsSaving" @click="saveSettings">保存设置</n-button>
          </div>
        </div>
      </n-drawer-content>
    </n-drawer>
  </section>
</template>

<style scoped lang="scss">
.agent-page {
  display: flex;
  gap: 16px;
  width: 100%;
  height: 100%;
  padding: 16px clamp(16px, 2vw, 28px) 18px;
  box-sizing: border-box;
  overflow: hidden;
  color: var(--ds-text-primary);
}

.agent-sidebar,
.agent-main {
  display: flex;
  flex-direction: column;
  min-width: 0;
  min-height: 0;
  border: 1px solid var(--ds-border-default);
  border-radius: 4px;
  background: var(--ds-bg-panel);
}

.agent-sidebar { flex: 0 0 272px; }

.agent-sidebar-header {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 10px;
  padding: 16px 14px 12px;
  border-bottom: 1px solid var(--ds-border-subtle);
}

.agent-sidebar-heading h1 {
  margin: 0;
  font-size: 16px;
  font-weight: 700;
  letter-spacing: 0.02em;
}

.agent-sidebar-heading p {
  margin: 4px 0 0;
  font-size: 11px;
  color: var(--ds-text-muted);
}

.agent-session-list {
  flex: 1 1 auto;
  min-height: 0;
  overflow-y: auto;
  padding: 8px;
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.agent-session {
  display: flex;
  align-items: center;
  gap: 4px;
  border: 1px solid transparent;
  border-radius: 4px;
  padding: 8px 6px 8px 10px;
  transition: background 120ms ease, border-color 120ms ease;
}

.agent-session:hover { background: var(--ds-hover-bg); }
.agent-session.is-active { background: var(--ds-active-bg); border-color: var(--ds-border-default); }

.agent-session-main {
  flex: 1 1 auto;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 4px;
  border: 0;
  padding: 0;
  background: transparent;
  color: inherit;
  text-align: left;
  cursor: pointer;
  font: inherit;
}

.agent-session-title {
  overflow: hidden;
  white-space: nowrap;
  text-overflow: ellipsis;
  font-size: 13px;
  font-weight: 600;
}

.agent-session-meta {
  display: flex;
  align-items: center;
  gap: 5px;
  font-size: 11px;
  color: var(--ds-text-muted);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.agent-session-delete {
  flex: 0 0 auto;
  opacity: 0;
}

.agent-session:hover .agent-session-delete,
.agent-session:focus-within .agent-session-delete { opacity: 1; }

.agent-session-empty {
  padding: 24px 10px;
  color: var(--ds-text-muted);
  font-size: 12px;
  text-align: center;
}

.agent-sidebar-footer {
  flex: 0 0 auto;
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding: 12px 14px;
  border-top: 1px solid var(--ds-border-subtle);
  font-size: 11px;
}

.agent-param-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  color: var(--ds-text-muted);
}

.agent-param-row strong {
  min-width: 0;
  overflow: hidden;
  white-space: nowrap;
  text-overflow: ellipsis;
  color: var(--ds-text-secondary);
  font-weight: 500;
}

.agent-main { flex: 1 1 auto; }

.agent-main-header {
  flex: 0 0 auto;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 12px 18px;
  border-bottom: 1px solid var(--ds-border-subtle);
}

.agent-main-title {
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.agent-main-title h2 {
  margin: 0;
  font-size: 14px;
  font-weight: 700;
  overflow: hidden;
  white-space: nowrap;
  text-overflow: ellipsis;
}

.agent-status-line {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 11px;
  color: var(--ds-text-muted);
}

.agent-header-actions {
  flex: 0 0 auto;
  display: flex;
  align-items: center;
  gap: 8px;
}

.agent-running-dot {
  display: inline-block;
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: var(--ds-success);
  animation: agent-pulse 1.2s ease-in-out infinite;
}

@keyframes agent-pulse {
  0%, 100% { opacity: 0.4; }
  50% { opacity: 1; }
}

.agent-alert { margin: 10px 18px 0; }

.agent-tasks {
  flex: 0 0 auto;
  padding: 10px 18px 12px;
  border-bottom: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-panel-elevated);
}

.agent-tasks-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 8px;
  font-size: 12px;
  font-weight: 600;
  color: var(--ds-text-secondary);
}

.agent-tasks-count { font-weight: 400; color: var(--ds-text-muted); }

.agent-task-list {
  display: flex;
  gap: 10px;
  overflow-x: auto;
  padding-bottom: 2px;
}

.agent-task {
  flex: 0 0 auto;
  width: 286px;
  min-width: 0;
  padding: 8px 10px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 4px;
  background: var(--ds-bg-panel);
}

.agent-task.is-failed { border-color: var(--ds-error-border); }

.agent-task-top {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
}

.agent-task-name {
  flex: 1 1 auto;
  min-width: 0;
  overflow: hidden;
  white-space: nowrap;
  text-overflow: ellipsis;
  font-size: 12px;
  font-weight: 600;
}

.agent-task-id {
  flex: 0 0 auto;
  max-width: 88px;
  overflow: hidden;
  white-space: nowrap;
  text-overflow: ellipsis;
  font-size: 10px;
  color: var(--ds-text-muted);
}

.agent-task-message {
  margin: 6px 0 4px;
  font-size: 11px;
  color: var(--ds-text-secondary);
  overflow-wrap: anywhere;
}

.agent-task-metrics {
  display: flex;
  flex-wrap: wrap;
  gap: 3px 10px;
  font-size: 11px;
  color: var(--ds-text-muted);
}

.agent-task-error {
  margin: 5px 0 0;
  font-size: 11px;
  color: var(--ds-error);
  overflow-wrap: anywhere;
}

.agent-task-warnings {
  margin-top: 6px;
  font-size: 11px;
  color: var(--ds-warning);
}

.agent-task-warnings summary { cursor: pointer; }
.agent-task-warnings ul { margin: 4px 0 0; padding-left: 16px; color: var(--ds-text-muted); }

.agent-messages {
  flex: 1 1 auto;
  min-height: 0;
  overflow-y: auto;
  padding: 18px 20px;
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.agent-empty {
  margin: auto;
  max-width: 540px;
  padding: 18px;
  text-align: center;
  color: var(--ds-text-secondary);
}

.agent-empty-icon {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 54px;
  height: 54px;
  margin-bottom: 12px;
  border: 1px solid var(--ds-border-default);
  border-radius: 50%;
  color: var(--ds-text-primary);
  background: var(--ds-bg-panel-elevated);
}

.agent-empty h3 {
  margin: 0 0 8px;
  font-size: 16px;
  color: var(--ds-text-primary);
}

.agent-empty p {
  margin: 0 0 14px;
  font-size: 12px;
  line-height: 1.7;
}

.agent-prompts {
  display: flex;
  flex-wrap: wrap;
  justify-content: center;
  gap: 8px;
}

.agent-prompt {
  padding: 7px 11px;
  border: 1px solid var(--ds-border-default);
  border-radius: 4px;
  background: var(--ds-bg-panel-elevated);
  color: var(--ds-text-secondary);
  font-size: 12px;
  font-family: inherit;
  cursor: pointer;
  transition: background 120ms ease, color 120ms ease, border-color 120ms ease;
}

.agent-prompt:hover:not(:disabled) {
  background: var(--ds-hover-bg);
  border-color: var(--ds-border-strong);
  color: var(--ds-text-primary);
}

.agent-prompt:disabled { opacity: 0.5; cursor: not-allowed; }

.agent-message {
  display: flex;
  flex-direction: column;
  gap: 5px;
  max-width: 100%;
}

.agent-message.is-user { align-items: flex-end; }

.agent-message-label {
  font-size: 11px;
  color: var(--ds-text-muted);
}

.agent-bubble {
  max-width: min(760px, 92%);
  padding: 10px 12px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 4px;
  background: var(--ds-bg-panel-elevated);
  font-size: 13px;
  line-height: 1.7;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}

.agent-message.is-user .agent-bubble {
  background: var(--ds-active-bg);
  border-color: var(--ds-border-default);
}

.agent-bubble.is-error {
  border-color: var(--ds-error-border);
  color: var(--ds-error);
}

.agent-tool-calls {
  display: flex;
  flex-direction: column;
  gap: 6px;
  width: min(760px, 100%);
}

.agent-tool-call,
.agent-tool-result {
  border: 1px solid var(--ds-border-subtle);
  border-radius: 4px;
  background: var(--ds-bg-panel);
  padding: 7px 9px;
}

.agent-tool-call summary,
.agent-tool-result summary {
  display: flex;
  align-items: center;
  gap: 6px;
  cursor: pointer;
  font-size: 12px;
  color: var(--ds-text-secondary);
  list-style: none;
}

.agent-tool-call summary::-webkit-details-marker,
.agent-tool-result summary::-webkit-details-marker { display: none; }

.agent-tool-call-name {
  font-family: var(--ds-font-mono);
  font-size: 11px;
  color: var(--ds-text-primary);
}

.agent-tool-call-hint,
.agent-tool-result-hint {
  margin-left: auto;
  font-size: 11px;
  color: var(--ds-text-muted);
}

.agent-tool-result.is-error { border-color: var(--ds-error-border); }
.agent-tool-result.is-error summary { color: var(--ds-error); }

.agent-message.is-notification {
  align-items: stretch;
  width: min(760px, 100%);
}

.agent-notification-card {
  display: flex;
  flex-direction: column;
  gap: 7px;
  padding: 9px 11px;
  border: 1px solid var(--ds-border-default);
  border-left: 3px solid var(--ds-info);
  border-radius: 4px;
  background: var(--ds-bg-panel);
}

.agent-notification-card.is-error {
  border-color: var(--ds-error-border);
  border-left-color: var(--ds-error);
}

.agent-notification-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
}

.agent-notification-title {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
  font-size: 12px;
  font-weight: 600;
  color: var(--ds-text-secondary);
}

.agent-notification-title code {
  overflow: hidden;
  white-space: nowrap;
  text-overflow: ellipsis;
  font-weight: 400;
  color: var(--ds-text-muted);
}

.agent-notification-message {
  margin: 0;
  font-size: 12px;
  line-height: 1.6;
  color: var(--ds-text-primary);
  overflow-wrap: anywhere;
}

.agent-notification-raw {
  font-size: 11px;
  color: var(--ds-text-muted);
}

.agent-notification-raw summary { cursor: pointer; }
.agent-notification-raw .agent-tool-pre { margin-top: 6px; }

.agent-tool-call[open] summary,
.agent-tool-result[open] summary { margin-bottom: 7px; }

.agent-tool-pre {
  margin: 0;
  padding: 8px 10px;
  max-height: 280px;
  overflow: auto;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 4px;
  background: var(--ds-bg-panel-elevated);
  color: var(--ds-text-secondary);
  font-family: var(--ds-font-mono);
  font-size: 11px;
  line-height: 1.6;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}

.agent-typing {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 2px 4px;
  font-size: 12px;
  color: var(--ds-text-muted);
}

.agent-composer {
  flex: 0 0 auto;
  padding: 10px 16px 12px;
  border-top: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-panel);
}

.agent-composer-actions {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  margin-top: 8px;
}

.agent-composer-hint {
  min-width: 0;
  font-size: 11px;
  color: var(--ds-text-muted);
  overflow: hidden;
  white-space: nowrap;
  text-overflow: ellipsis;
}

.agent-composer-buttons {
  flex: 0 0 auto;
  display: flex;
  align-items: center;
  gap: 8px;
}

.agent-settings {
  display: flex;
  flex-direction: column;
  gap: 18px;
}

.agent-settings-section {
  display: flex;
  flex-direction: column;
  gap: 10px;
  padding-bottom: 16px;
  border-bottom: 1px solid var(--ds-border-subtle);
}

.agent-settings-section h3 {
  margin: 0;
  font-size: 13px;
  font-weight: 700;
}

.agent-field {
  display: flex;
  flex-direction: column;
  gap: 5px;
  font-size: 12px;
  color: var(--ds-text-secondary);
}

.agent-field-hint {
  margin: 0;
  font-size: 11px;
  line-height: 1.6;
  color: var(--ds-text-muted);
}

.agent-field-hint code {
  font-family: var(--ds-font-mono);
  font-size: 10px;
}

.agent-permission-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 14px;
  padding: 8px 10px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 4px;
  background: var(--ds-bg-panel);
}

.agent-permission-row strong { font-size: 12px; }
.agent-permission-row p { margin: 3px 0 0; font-size: 11px; color: var(--ds-text-muted); }

.agent-tools-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
}

.agent-tools-header span { font-size: 11px; color: var(--ds-text-muted); }

.agent-tool-list {
  display: flex;
  flex-direction: column;
  gap: 6px;
  max-height: 280px;
  overflow-y: auto;
  padding-right: 2px;
}

.agent-tool-item {
  padding: 7px 9px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 4px;
  background: var(--ds-bg-panel);
}

.agent-tool-item.is-disabled { opacity: 0.55; }

.agent-tool-item-top {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
}

.agent-tool-item code {
  font-family: var(--ds-font-mono);
  font-size: 11px;
  color: var(--ds-text-primary);
}

.agent-tool-disabled { margin-left: auto; font-size: 11px; color: var(--ds-text-muted); }

.agent-tool-item p {
  margin: 4px 0 0;
  font-size: 11px;
  line-height: 1.55;
  color: var(--ds-text-muted);
  overflow-wrap: anywhere;
}

.agent-settings-error { margin: 0; }

.agent-settings-actions {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
}

@media (max-width: 900px) {
  .agent-page { flex-direction: column; }
  .agent-sidebar { flex: 0 0 auto; max-height: 196px; }
  .agent-session-list { flex-direction: row; overflow-x: auto; overflow-y: hidden; }
  .agent-session { min-width: 190px; }
  .agent-sidebar-footer { display: none; }
  .agent-header-actions { flex-wrap: wrap; justify-content: flex-end; }
  .agent-task-list { max-height: 132px; }
}
</style>

<script setup lang="ts">
import {
  Plus,
  RefreshCw,
  ArrowLeft,
  Settings2,
  Sparkles,
  Square,
  Trash2,
} from '@lucide/vue'
import {useDialog} from 'naive-ui'
import {reactive, computed, nextTick, ref, watch} from 'vue'
import {useRouter} from 'vue-router'
import AgentTurnItem from '../../../components/agent/AgentTurnItem.vue'
import {buildAgentChatGroups, formatBytes, taskInProgress, taskStatusLabel, taskStatusType} from '../../../composables/agent/chat-message-model'
import {useAgentChat} from '../../../composables/agent/useChat'
import {requestBlueprintLibrary} from '../../../services/dysonSphere/blueprint-navigation'

import Composer from '../../../components/dysonSphere/control/composer.vue'
import {usePagePetDock} from '../../../composables/layout/usePetDock'
import {useControlPet} from '../../../composables/useControlPet'
import {petState} from '../../../services/box-pet'

definePage({meta: {layout: 'main', title: '主控对话', pageTransition: 'fade', keepAlive: true, fullBleed: true}})

// =============== 聊天页编排 ===============
// 说明：页面只负责渲染状态、收集输入和展示分层消息；会话、工具与蓝图任务状态来自 useAgentChat，展示层级由 chat-message-model 派生。
// 边界：Markdown 结论经 MarkdownContent 安全渲染；工具与通知原始数据只在折叠诊断区以只读文本展示。
const chat = useAgentChat()
const {
  status,
  sessions,
  activeSessionId,
  activeSession,
  tasks,
  seedTasks,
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

  enabledTools,
  tools,
  activeStatusLabel,
} = chat

// 主控输入框直接绑定真实草稿，发送失败或需要配置模型时保留原文。
const buffer = reactive({draft, tool: undefined})
const {petDock} = usePagePetDock()
const {wake, listen, show} = useControlPet()
watch(activeRunning, running => show(running ? 'thinking' : null))
const router = useRouter()
const dialog = useDialog()
const messageListRef = ref<HTMLElement | null>(null)

// =============== 蓝图任务栏可见性 ===============
// 说明：任务栏是否渲染由任务数量与弹窗开关共同决定，清空任务后需要等弹窗关闭再隐藏。
// 使用：模板任务栏 v-if、popover v-model:show 与清空/删除操作。
// 边界：仅控制页面显隐，不改变 composable 中的任务列表与后端任务。
const tasksPanelOpen = ref(false)
const tasksBarVisible = ref(tasks.value.length > 0)
const hasClearableTasks = computed(() => tasks.value.some((task) => !taskInProgress(task.status)))

watch(() => tasks.value.length, (count) => {
  if (count > 0) tasksBarVisible.value = true
})

watch(tasksPanelOpen, (open) => {
  if (!open && tasks.value.length === 0) tasksBarVisible.value = false
})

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
  if (status.value?.allowCommunity) result.push('社区')
  return result
})

const tasksSummary = computed(() => {
  const list = tasks.value
  if (!list.length) return {type: 'default' as const, text: '', recent: ''}

  let running = 0
  let succeeded = 0
  let failed = 0
  let other = 0
  for (const task of list) {
    if (taskInProgress(task.status)) running += 1
    else if (task.status === 'succeeded') succeeded += 1
    else if (task.status === 'failed' || task.status === 'canceled') failed += 1
    else other += 1
  }

  const parts: string[] = []
  if (running) parts.push(`${running} 个进行中`)
  if (succeeded) parts.push(`${succeeded} 个已完成`)
  if (failed) parts.push(`${failed} 个失败/取消`)
  if (other) parts.push(`${other} 个其他`)

  let type: 'default' | 'info' | 'success' | 'warning' | 'error' = 'default'
  if (running) type = 'info'
  else if (failed && !succeeded) type = 'error'
  else if (failed) type = 'warning'
  else if (succeeded) type = 'success'

  const recent = list[0]
  const recentLabel = recent
    ? `${recent.name || '未命名蓝图'}${recent.status === 'succeeded' ? ' ✅' : recent.status == 'failed' ? ' ⚠️' : ''}`
    : ''

  return {type, text: parts.join(' / '), recent: recentLabel}
})

const composerHint = computed(() => {
  if (!configured.value) return '请先在「设置与工具」中配置模型连接'
  if (activeRunning.value) return '正在执行，可点击停止中断本次回复'
  if (anyRunning.value) return '已有会话正在运行，请等待完成或停止'
  return 'Enter 发送，Shift+Enter 换行'
})

const taskMap = computed(() => new Map(tasks.value.map((task) => [task.taskId, task])))
const seedTaskMap = computed(() => new Map(seedTasks.value.map((task) => [task.taskId, task])))
const chatGroups = computed(() => buildAgentChatGroups(
  activeSession.value?.messages ?? [],
  taskMap.value,
  {
    activeRunning: activeRunning.value,
    activeStatusLabel: activeStatusLabel.value,
  },
  seedTaskMap.value,
))

function formatTime(value: number): string {
  if (!value) return ''
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return ''
  return date.toLocaleString('zh-CN', {month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', hour12: false})
}

function domainLabel(value: string): string {
  switch (value) {
    case 'read':
      return '只读'
    case 'community':
      return '社区'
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

function handleRefreshTask(taskId: string): void {
  if (taskId.startsWith('seed_')) {
    void chat.refreshSeedTask(taskId)
    return
  }
  void chat.refreshTask(taskId)
}

function openBlueprintLibrary(): void {
  requestBlueprintLibrary()
  void router.push('/dysonSphere/environment')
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
  await Promise.all([chat.refreshStatus(), chat.refreshSessions(), chat.refreshTasks(), chat.refreshSeedTasks()])
  await chat.refreshActiveSession()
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
function deleteTask(taskId: string): void { chat.removeTask(taskId) }
function clearTasks(): void {
  if (!hasClearableTasks.value) return
  dialog.warning({
    title: '清空任务列表？',
    content: '将从任务栏移除已完成的任务卡片，运行中的任务会保留；后端任务记录不受影响。',
    positiveText: '清空',
    negativeText: '取消',
    onPositiveClick: () => { chat.clearTasks() },
  })
}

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
          <span>权限域</span>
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
        <n-button circle quaternary aria-label="返回主控" @click="router.push('/dysonSphere/control')">
          <ArrowLeft :size="18" />
        </n-button>
        <div ref="petDock" class="size-10 shrink-0" :data-state="petState" />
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

<section v-if="tasksBarVisible" class="agent-tasks" :class="`is-${tasksSummary.type}`" aria-label="蓝图生成任务">
  <n-popover
    v-model:show="tasksPanelOpen"
    trigger="click"
    placement="bottom-start"
    :show-arrow="false"
    :content-style="{width: 'min(720px, 92vw)'}"
  >
    <template #trigger>
      <button
        type="button"
        class="agent-tasks-bar"
        :aria-label="`蓝图任务：${tasksSummary.text || '暂无任务'}`"
      >
        <span class="agent-tasks-bar-label">蓝图任务</span>
        <span v-if="tasksSummary.type === 'info'" class="agent-tasks-bar-dot" aria-hidden="true" />
        <span class="agent-tasks-bar-summary" :class="`is-${tasksSummary.type}`">{{ tasksSummary.text || '任务已清空' }}</span>
        <span v-if="tasksSummary.recent" class="agent-tasks-bar-recent">最近：{{ tasksSummary.recent }}</span>
        <span class="agent-tasks-bar-toggle">详情</span>
      </button>
    </template>
    <div class="agent-tasks-panel">
      <div class="agent-tasks-header">
        <span>蓝图任务</span>
        <div class="agent-tasks-header-actions">
          <span class="agent-tasks-count">{{ tasks.length }} 个最近任务</span>
          <button
            type="button"
            class="agent-tasks-clear"
            :disabled="!hasClearableTasks"
            :title="hasClearableTasks ? '清空已完成任务' : '没有可清空的任务'"
            @click="clearTasks"
          >
            清空
          </button>
        </div>
      </div>
      <div v-if="tasks.length" class="agent-task-list">
        <article v-for="task in tasks" :key="task.taskId" class="agent-task" :class="`is-${task.status}`">
          <div class="agent-task-top">
            <n-tag :type="taskStatusType(task.status)" size="small" :bordered="false">{{ taskStatusLabel(task.status) }}</n-tag>
            <span class="agent-task-name">{{ task.name || '未命名蓝图' }}</span>
            <span class="agent-task-id type-mono">{{ task.taskId }}</span>
            <button
              type="button"
              class="agent-task-delete"
              :disabled="taskInProgress(task.status)"
              :title="taskInProgress(task.status) ? '任务运行中，暂不可删除' : '删除任务'"
              :aria-label="`删除任务 ${task.name || task.taskId}`"
              @click.stop="deleteTask(task.taskId)"
            >
              <Trash2 :size="13" />
            </button>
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
      <p v-else class="agent-tasks-empty">暂无任务，新的蓝图生成任务会显示在这里。</p>
    </div>
  </n-popover>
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

        <!-- ~ 分层消息列表 -->
        <!-- * 说明：按用户请求组渲染 L1 交付结果、L2 状态条、L3 执行步骤与 L4 折叠诊断 -->
        <!-- * 交互：执行步骤自动折叠/展开，系统通知降噪为事件行，蓝图卡片可刷新或打开资源库 -->
        <!-- * 依赖：chatGroups（由 messages、tasks 与当前运行状态聚合） -->
        <!-- * 边界：旧消息缺少语义字段时按相邻 role 关系兼容分组 -->
        <template v-else>
          <AgentTurnItem
            v-for="group in chatGroups"
            :key="group.id"
            :group="group"
            @refresh-task="handleRefreshTask"
            @open-library="openBlueprintLibrary"
          />
          <div v-if="activeRunning && !chatGroups.length" class="agent-typing">
            <n-spin size="small" />
            <span>{{ activeStatusLabel || '正在处理' }}…</span>
          </div>
        </template>
      </div>

      <footer class="agent-composer">
        <Composer :buffer="buffer" :busy="initializing || creating || sending || anyRunning"
          :initial="!activeSession?.messages.length" @focus="wake" @typing="listen" @send="chat.sendPrompt" />
        <div class="agent-composer-actions">
          <span class="agent-composer-hint">{{ composerHint }}</span>
          <div class="agent-composer-buttons">
            <n-button v-if="activeRunning" secondary type="error" :loading="sending" @click="stopRun">
              <template #icon><Square :size="14" /></template>
              停止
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
            <h3>工具权限</h3>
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
            <div class="agent-permission-row">
              <div>
                <strong>社区工具</strong>
                <p>论坛只读查询、帖子回复与评论回复</p>
              </div>
              <n-switch v-model:value="settingsForm.allowCommunity" :disabled="settingsSaving" />
            </div>
            <p class="agent-field-hint">除基础只读查询外默认全部关闭；社区开关同时控制论坛只读查询与回复写入。关闭后对应工具不会出现在模型可用工具清单中。</p>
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
  min-width: 0;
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

.agent-main { flex: 1 1 0; min-width: 0; }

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
  min-width: 0;
  padding: 7px 14px 7px 10px;
  border-bottom: 1px solid var(--ds-border-default);
  border-left: 3px solid var(--ds-info);
  background: var(--ds-bg-panel-elevated); /* 旧浏览器兜底 */
  background: color-mix(in srgb, var(--ds-info) 10%, var(--ds-bg-panel));
  transition: background 160ms ease, border-color 160ms ease;
}

.agent-tasks.is-info {
  border-left-color: var(--ds-info);
  background: color-mix(in srgb, var(--ds-info) 12%, var(--ds-bg-panel));
}
.agent-tasks.is-success {
  border-left-color: var(--ds-success);
  background: color-mix(in srgb, var(--ds-success) 12%, var(--ds-bg-panel));
}
.agent-tasks.is-warning {
  border-left-color: var(--ds-warning);
  background: color-mix(in srgb, var(--ds-warning) 14%, var(--ds-bg-panel));
}
.agent-tasks.is-error {
  border-left-color: var(--ds-error);
  background: color-mix(in srgb, var(--ds-error) 12%, var(--ds-bg-panel));
}
.agent-tasks.is-default {
  border-left-color: var(--ds-border-strong, var(--ds-border-default));
  background: var(--ds-bg-panel-elevated);
}

.agent-tasks-bar {
  display: flex;
  align-items: center;
  gap: 8px;
  width: 100%;
  min-width: 0;
  padding: 4px 6px;
  border: 1px solid transparent;
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-secondary);
  font-family: inherit;
  font-size: 12px;
  text-align: left;
  cursor: pointer;
  transition: background 120ms ease, border-color 120ms ease;
}

.agent-tasks-bar:hover,
.agent-tasks-bar:focus-visible {
  background: color-mix(in srgb, var(--ds-text-primary) 6%, transparent);
  border-color: var(--ds-border-default);
}

.agent-tasks-bar-label {
  flex: 0 0 auto;
  font-weight: 700;
  color: var(--ds-text-secondary);
  letter-spacing: 0.01em;
}

.agent-tasks-bar-summary {
  flex: 0 1 auto;
  min-width: 0;
  padding: 2px 8px;
  border-radius: 999px;
  overflow: hidden;
  white-space: nowrap;
  text-overflow: ellipsis;
  font-weight: 600;
  color: var(--ds-text-primary);
  background: color-mix(in srgb, var(--ds-text-primary) 7%, transparent);
}
.agent-tasks-bar-summary.is-info {
  color: var(--ds-info);
  background: color-mix(in srgb, var(--ds-info) 16%, transparent);
}
.agent-tasks-bar-summary.is-success {
  color: var(--ds-success);
  background: color-mix(in srgb, var(--ds-success) 16%, transparent);
}
.agent-tasks-bar-summary.is-warning {
  color: var(--ds-warning);
  background: color-mix(in srgb, var(--ds-warning) 18%, transparent);
}
.agent-tasks-bar-summary.is-error {
  color: var(--ds-error);
  background: color-mix(in srgb, var(--ds-error) 16%, transparent);
}

.agent-tasks-bar-recent {
  flex: 1 1 0;
  min-width: 0;
  overflow: hidden;
  white-space: nowrap;
  text-overflow: ellipsis;
  color: var(--ds-text-secondary);
}

.agent-tasks-bar-toggle {
  flex: 0 0 auto;
  margin-left: auto;
  padding: 2px 9px;
  border: 1px solid currentColor;
  border-radius: 999px;
  color: var(--ds-info);
  font-size: 11px;
  font-weight: 600;
  line-height: 1.5;
  opacity: 0.9;
  transition: background 120ms ease, opacity 120ms ease;
}

.agent-tasks-bar:hover .agent-tasks-bar-toggle,
.agent-tasks-bar:focus-visible .agent-tasks-bar-toggle {
  opacity: 1;
  background: color-mix(in srgb, var(--ds-info) 14%, transparent);
}

.agent-tasks-bar-dot {
  flex: 0 0 auto;
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: var(--ds-info);
  animation: agent-pulse 1.2s ease-in-out infinite;
}

.agent-messages {
  flex: 1 1 0;
  min-height: 0;
  overflow-y: auto;
  overflow-x: hidden;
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
  .agent-tasks { padding: 4px 12px; }
  .agent-tasks-bar-recent { display: none; }
}
</style>
<style lang="scss">
/* 仅用于 popover 内部（teleport 到 body），全局生效不影响其他页面 */
.agent-tasks-panel {
  display: flex;
  flex-direction: column;
  gap: 8px;
  width: 100%;
  max-height: 60vh;
  overflow-y: auto;
}

.agent-tasks-panel .agent-tasks-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 2px;
  font-size: 12px;
  font-weight: 600;
  color: var(--ds-text-secondary);
}

.agent-tasks-panel .agent-tasks-count {
  font-weight: 400;
  color: var(--ds-text-muted);
}

.agent-tasks-panel .agent-tasks-header-actions {
  display: flex;
  align-items: center;
  gap: 10px;
}

.agent-tasks-panel .agent-tasks-clear {
  padding: 0;
  border: none;
  background: transparent;
  color: var(--ds-info);
  font-family: inherit;
  font-size: 12px;
  font-weight: 600;
  cursor: pointer;
  transition: color 120ms ease;
}

.agent-tasks-panel .agent-tasks-clear:hover:not(:disabled) { text-decoration: underline; }

.agent-tasks-panel .agent-tasks-clear:disabled {
  color: var(--ds-text-muted);
  cursor: not-allowed;
}

.agent-tasks-panel .agent-tasks-empty {
  margin: 0;
  padding: 10px 2px;
  font-size: 12px;
  color: var(--ds-text-muted);
}

.agent-tasks-panel .agent-task-list {
  display: flex;
  gap: 10px;
  width: 100%;
  max-width: 100%;
  overflow-x: auto;
  overflow-y: hidden;
  padding-bottom: 2px;
}

.agent-tasks-panel .agent-task {
  flex: 0 0 auto;
  width: 286px;
  min-width: 0;
  max-width: calc(100vw - 80px);
  padding: 8px 10px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 4px;
  background: var(--ds-bg-panel);
}

.agent-tasks-panel .agent-task.is-failed { border-color: var(--ds-error-border); }

.agent-tasks-panel .agent-task-top {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
}

.agent-tasks-panel .agent-task-name {
  flex: 1 1 auto;
  min-width: 0;
  overflow: hidden;
  white-space: nowrap;
  text-overflow: ellipsis;
  font-size: 12px;
  font-weight: 600;
}

.agent-tasks-panel .agent-task-id {
  flex: 0 0 auto;
  max-width: 88px;
  overflow: hidden;
  white-space: nowrap;
  text-overflow: ellipsis;
  font-size: 10px;
  color: var(--ds-text-muted);
}

.agent-tasks-panel .agent-task-delete {
  flex: 0 0 auto;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  padding: 2px;
  border: none;
  border-radius: 3px;
  background: transparent;
  color: var(--ds-text-muted);
  cursor: pointer;
  transition: color 120ms ease, background 120ms ease;
}

.agent-tasks-panel .agent-task-delete:hover:not(:disabled) {
  color: var(--ds-error);
  background: color-mix(in srgb, var(--ds-error) 12%, transparent);
}

.agent-tasks-panel .agent-task-delete:disabled {
  opacity: 0.45;
  cursor: not-allowed;
}

.agent-tasks-panel .agent-task-message {
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow: hidden;
  margin: 6px 0 4px;
  font-size: 11px;
  color: var(--ds-text-secondary);
  overflow-wrap: anywhere;
}

.agent-tasks-panel .agent-task-metrics {
  display: flex;
  flex-wrap: wrap;
  gap: 3px 10px;
  font-size: 11px;
  color: var(--ds-text-muted);
}

.agent-tasks-panel .agent-task-error {
  margin: 5px 0 0;
  font-size: 11px;
  color: var(--ds-error);
  overflow-wrap: anywhere;
}

.agent-tasks-panel .agent-task-warnings {
  margin-top: 6px;
  font-size: 11px;
  color: var(--ds-warning);
}
.agent-tasks-panel .agent-task-warnings summary { cursor: pointer; }
.agent-tasks-panel .agent-task-warnings ul {
  margin: 4px 0 0;
  padding-left: 16px;
  color: var(--ds-text-muted);
}
</style>
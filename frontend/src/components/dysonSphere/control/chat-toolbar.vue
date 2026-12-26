<script setup lang="ts">
import {onDeactivated} from 'vue'
import {ArrowLeft, PanelLeftOpen, Settings, SquarePen} from '@lucide/vue'
import {useControlChat} from '../../../composables/useControlChat'
import ChatActions from './chat-actions.vue'

const {current, preferences, saveChats, chat} = useControlChat()

// =============== 会话工具栏 ===============
// 说明：侧栏和顶部齿轮共用一个设置面板，切换路由时关闭。
defineProps<{expanded: boolean; busy: boolean}>()
defineEmits<{back: []; create: []; expand: []}>()
const {settingsOpen, settingsForm, settingsSaving, settingsError, hasApiKey, enabledTools, tools, closeSettings, saveSettings} = chat
function settings(): void { void chat.openSettings() }
defineExpose({settings})
onDeactivated(closeSettings)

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

</script>

<template>
  <!-- ~ 会话工具栏 -->
  <!-- * 说明：左侧负责导航，右侧区分当前会话操作与通用设置 -->
  <!-- * 交互：列表收起时仍可新建、展开或直接进入设置 -->
  <!-- * 依赖：当前会话与侧栏展开状态 -->
  <!-- * 边界：标题过长时截断，悬停查看全文 -->
  <header>
    <div class="flex items-center">
      <button v-if="!expanded" title="展开历史会话" aria-label="展开历史会话" @click="$emit('expand')"><PanelLeftOpen :size="18" /></button>
      <button title="返回主控" aria-label="返回主控" @click="$emit('back')"><ArrowLeft :size="16" /><span>主控</span></button>
    </div>
    <h2 class="truncate text-center text-base font-semibold" :title="current?.title">{{ current?.title }}</h2>
    <div class="flex items-center justify-end">
      <button v-if="!expanded" title="新对话" aria-label="新对话" @click="$emit('create')"><SquarePen :size="17" /></button>
      <ChatActions v-if="current" :item="current" :busy="busy" />
      <button title="AI 设置" aria-label="AI 设置" @click="settings"><Settings :size="17" /></button>
    </div>
  </header>
  <!-- ~ AI 设置 -->
  <!-- * 说明：显示偏好与模型连接 -->
  <!-- * 交互：开关即时保存 -->
  <!-- * 依赖：本地会话仓库 -->
  <!-- * 边界：权限和连接由后端保存 -->
  <n-modal :show="settingsOpen" :mask-closable="!settingsSaving" @update:show="!$event && closeSettings()" preset="card" style="width: min(420px, 92vw)" title="AI 设置" :bordered="false">
    <div class="flex flex-col gap-5" style="max-height: 70vh; overflow-y: auto">
      <label class="flex justify-between">分段显示回复<n-switch v-model:value="preferences.stream" @update:value="saveChats" /></label>
      <label class="flex justify-between">显示工具调用记录<n-switch v-model:value="preferences.toolLog" @update:value="saveChats" /></label>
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
    </div>
  </n-modal>
</template>

<style scoped lang="scss">
header {
  display: grid; grid-template-columns: minmax(102px, 1fr) minmax(0, auto) minmax(102px, 1fr);
  align-items: center; gap: 8px; padding: 11px 14px;
  border-bottom: 1px solid var(--ds-border-subtle);
}
button {
  display: flex; align-items: center; justify-content: center; gap: 5px; min-width: 34px;
  height: 34px; padding-inline: 7px; color: var(--ds-text-secondary); border-radius: 4px;
}
button:hover, button[aria-expanded=true] { color: var(--ds-text-primary); background: var(--ds-active-bg); }
.hint { color: var(--ds-text-secondary); font-size: 13px; }
@container (max-width: 480px) {
  header { padding: 6px; gap: 2px; }
  button span { display: none; }
  h2 { font-size: 14px; }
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

</style>

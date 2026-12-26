<script setup lang="ts">
import {computed, ref, watch} from 'vue'
import {BookOpen, Boxes, Database, Orbit, RefreshCw, Server, ShieldCheck, SlidersHorizontal, Sparkles, X} from '@lucide/vue'
import {useMessage} from 'naive-ui'
import {useControlChat} from '../../../composables/useControlChat'
import {modelCatalogKey, useModelCatalog} from '../../../composables/agent/useModelCatalog'
import {agentProviderPresets, findAgentProvider, normalizeProviderId} from '../../../services/agent-providers'
import {createPet, stateLabels, type PetState} from '../../../pet/renderer'
import {useThemeMode} from '../../../composables/useThemeMode'
import {usePageAnimations} from '../../../composables/usePageAnimations'

// =============== 设置导航与保存 ===============
// 说明：界面偏好立即写入本机；连接、密钥与权限统一由后端显式保存，各厂商连接配置分别保留。
const {resetPreferences, chat, preferences, saveChats, storageFailed, sessions, current, conversation} = useControlChat()
const {settingsOpen, settingsReady, settingsForm, settingsSaving, settingsError, hasApiKey, enabledTools, tools, closeSettings, saveSettings} = chat
const {catalogs, ensureCatalog, fetchModelsFor} = useModelCatalog()
const pages = [
  {id:'general', title:'通用设置', icon:SlidersHorizontal, hint:'调整消息展示和发送方式。'},
  {id:'model', title:'模型服务', icon:Server, hint:'连接支持 OpenAI 接口的模型服务。'},
  {id:'persona', title:'助手个性', icon:Sparkles, hint:'自定义主控问候语和空白会话中的助手名称。'},
  {id:'pet', title:'小球交互', icon:Orbit, hint:'预览小球表情，调整主控和会话中的交互。'},
  {id:'tools', title:'工具管理', icon:Boxes, hint:'查看已注册的 MCP 工具。可用状态以已保存的权限为准。'},
  {id:'knowledge', title:'知识库', icon:BookOpen, hint:'通过只读工具查询游戏资料。当前版本暂不支持导入个人文档。'},
  {id:'permissions', title:'权限与安全', icon:ShieldCheck, hint:'按功能授权助手使用工具，只开启你需要的权限。'},
  {id:'data', title:'数据管理', icon:Database, hint:'查看会话用量，导出当前对话或重置界面偏好。'},
] as const
const page = ref<typeof pages[number]>(pages[0])
// 从工具清单直接进入权限页，保留连接表单草稿。
function openPermissions(): void {
  page.value = pages[6]
}
const keyword = ref('')
const remote = computed(() => ['model','permissions','tools','knowledge'].includes(page.value.id))
const dirty = computed(() => {
  const saved = chat.settings.value
  const form = settingsForm.value
  return settingsReady.value && saved && (
    normalizeProviderId(form.provider) !== normalizeProviderId(saved.provider) ||
    !!form.apiKey || form.model !== saved.model || form.baseUrl.trim().replace(/\/+$/, '') !== saved.baseUrl ||
    form.allowBlueprintWrite !== saved.allowBlueprintWrite || form.allowModWrite !== saved.allowModWrite ||
    form.allowMultiplayerWrite !== saved.allowMultiplayerWrite || form.allowCommunity !== saved.allowCommunity)
})
const providerOptions = agentProviderPresets.map(item => ({label: item.label, value: item.id}))
const providerDrafts = ref<Record<string, {baseUrl: string; model: string}>>({})
const manualModel = ref(false)
const fetchingModels = ref(false)
const providerId = computed(() => normalizeProviderId(settingsForm.value.provider))
const providerPreset = computed(() => findAgentProvider(providerId.value))
const catalog = computed(() => {
  const key = modelCatalogKey(providerId.value, settingsForm.value.baseUrl)
  return catalogs[key] ?? ensureCatalog(providerId.value, settingsForm.value.baseUrl)
})
const hasSavedKey = computed(() => {
  const saved = chat.settings.value
  if (!saved) return false
  if (providerId.value === normalizeProviderId(saved.provider)) return hasApiKey.value
  return saved.profiles?.some(item => normalizeProviderId(item.provider) === providerId.value && item.hasApiKey) ?? false
})
const modelOptions = computed(() => {
  const models = [...catalog.value.models]
  const currentModel = settingsForm.value.model.trim()
  if (currentModel && !models.includes(currentModel)) models.unshift(currentModel)
  return models.map(model => ({label: model, value: model}))
})
watch(settingsOpen, open => {
  if (open) {
    page.value = pages[0]
    providerDrafts.value = {}
    manualModel.value = false
  }
})
watch(providerId, () => { manualModel.value = false })

// =============== 厂商切换与模型拉取 ===============
// 说明：切换厂商时只保留未保存的地址和模型草稿，密钥输入框立即清空，避免把密钥带到其他服务。
function selectProvider(value: string): void {
  const next = normalizeProviderId(value)
  const current = providerId.value
  if (next === current) return
  providerDrafts.value[current] = {
    baseUrl: settingsForm.value.baseUrl,
    model: settingsForm.value.model,
  }
  const draft = providerDrafts.value[next]
  const saved = chat.settings.value?.profiles?.find(item => normalizeProviderId(item.provider) === next)
  const preset = findAgentProvider(next)
  settingsForm.value.provider = next
  settingsForm.value.baseUrl = draft?.baseUrl ?? saved?.baseUrl ?? preset.baseUrl
  settingsForm.value.model = draft?.model ?? saved?.model ?? ''
  settingsForm.value.apiKey = ''
  manualModel.value = false
}

// fetchModelList 调用后端拉取当前表单厂商的模型列表。
// 使用：设置页“获取模型列表”按钮；边界：请求使用当前输入密钥，密钥留空时后端仅在同一厂商且 Base URL 相同的情况下复用已保存密钥。
async function fetchModelList(): Promise<void> {
  const baseUrl = settingsForm.value.baseUrl.trim()
  if (!baseUrl) {
    message.warning('请先填写 Base URL')
    return
  }
  fetchingModels.value = true
  try {
    const models = await fetchModelsFor({
      provider: providerId.value,
      baseUrl,
      apiKey: settingsForm.value.apiKey,
    })
    if (!models.length) {
      manualModel.value = true
      message.warning('未获取到模型列表，可手动填写模型名称')
    } else {
      manualModel.value = false
      message.success(`已获取 ${models.length} 个模型`)
    }
  } catch (error) {
    manualModel.value = true
    message.error(error instanceof Error ? error.message : '获取模型列表失败')
  } finally {
    fetchingModels.value = false
  }
}
watch(page, () => { keyword.value = '' })
const filtered = computed(() => tools.value.filter(tool => {
  const text = tool.name + ' ' + tool.description
  if (page.value.id === 'knowledge' && !(tool.readOnly && /dataset|recipe|item|encyclopedia|图鉴|配方|物品|数据集/.test(text))) return false
  return text.toLowerCase().includes(keyword.value.trim().toLowerCase())
}))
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


// =============== 独立预览与数据导出 ===============
// 说明：切页和关闭弹窗都销毁预览画布，导出使用已有对话文本，不包含密钥和工具参数。
const canvas = ref<HTMLCanvasElement>()
const pose = ref<PetState>('idle')
const poses = ['idle','sleeping','listening','thinking','working','happy','confused'] as const
const {themeMode} = useThemeMode()
const {pageAnimationsEnabled} = usePageAnimations()
watch([canvas, themeMode, pageAnimationsEnabled], ([el, theme, motion], _, cleanup) => {
  if (!el) return
  const pet = createPet(el, {theme, motionEnabled: motion, initialState: pose.value, autoSleep: false})
  const stop = watch(pose, state => pet.setState(state))
  cleanup(() => { stop(); pet.destroy() })
})
const message = useMessage()
async function exportChat(): Promise<void> {
  if (!current.value) return
  try {
    const text = await conversation(current.value.id)
    const link = document.createElement('a')
    link.href = URL.createObjectURL(new Blob([text], {type:'text/plain;charset=utf-8'}))
    link.download = '助手对话-' + Date.now() + '.txt'
    link.click()
    setTimeout(() => URL.revokeObjectURL(link.href), 10000)
  } catch { message.error('无法导出当前会话') }
}
</script>

<template>
  <!-- ~ AI 设置中心 -->
  <!-- * 说明：左栏固定分类，右栏独立滚动，底部提示保存范围 -->
  <!-- * 交互：切换分类保留未保存的连接及权限草稿 -->
  <!-- * 依赖：主控会话仓库和后端设置快照 -->
  <!-- * 边界：设置加载失败时禁止覆盖后端配置 -->
  <n-modal :show="settingsOpen" :mask-closable="!settingsSaving && !dirty" :close-on-esc="!settingsSaving && !dirty"
    @update:show="!$event && closeSettings()">
    <div role="dialog" aria-modal="true" class="ai-center" aria-label="AI 设置">
      <header><Sparkles :size="19" />AI 设置
        <button class="ml-auto" aria-label="关闭设置" title="关闭设置" :disabled="settingsSaving" @click="closeSettings"><X :size="18" /></button>
      </header>
      <nav aria-label="设置分类">
        <button v-for="tab in pages" :key="tab.id" :aria-current="tab.id === page.id ? 'page' : undefined" @click="page = tab">
          <component :is="tab.icon" :size="17" />{{ tab.title }}
        </button>
      </nav>
      <main :key="page.id">
        <h2>{{ page.title }}</h2>
        <p>{{ page.hint }}</p>
        <template v-if="page.id === 'general'">
          <h3>对话显示</h3>
          <label>分段显示回复<n-switch v-model:value="preferences.stream" @update:value="saveChats" /></label>
          <label>显示工具调用记录<n-switch v-model:value="preferences.toolLog" @update:value="saveChats" /></label>
          <label>宽窗口展开历史会话<n-switch v-model:value="preferences.expanded" @update:value="saveChats" /></label>
          <h3>键盘</h3>
          <label>发送快捷键<n-switch v-model:value="preferences.ctrlEnter" @update:value="saveChats">
            <template #checked>Ctrl + Enter</template><template #unchecked>Enter</template>
          </n-switch></label>
          <p>{{ preferences.ctrlEnter ? '按 Enter 换行' : '按 Shift + Enter 换行' }}</p>
        </template>
        <template v-else-if="page.id === 'persona'">
          <h3>助手名称</h3><n-input v-model:value="preferences.assistant" maxlength="16" placeholder="AI 助手" @update:value="saveChats" />
          <h3>对你的称呼</h3><n-input v-model:value="preferences.name" maxlength="8" placeholder="工程师" @update:value="saveChats" />
          <h3>问候预览</h3><p>{{ preferences.name.trim() || '工程师' }}，想聊点什么？</p>
        </template>
        <template v-else-if="page.id === 'pet'">
          <canvas ref="canvas" class="mx-auto size-32" aria-label="小球预览" />
          <div class="flex flex-wrap justify-center gap-1">
            <button v-for="state in poses" :key="state" :aria-pressed="pose === state" @click="pose = state">{{ stateLabels[state] }}</button>
          </div>
          <h3>交互行为</h3>
          <label>聚焦输入框时唤醒<n-switch v-model:value="preferences.wake" @update:value="saveChats" /></label>
          <label>输入时显示倾听表情<n-switch v-model:value="preferences.listen" @update:value="saveChats" /></label>
          <label>主控页自动休眠<n-select v-model:value="preferences.idle" style="width:120px"
            :options="[0,30,90,180,300].map(value => ({value,label:value ? value+' 秒' : '关闭'}))" @update:value="saveChats" /></label>
        </template>
        <template v-else-if="page.id === 'data'">
          <label>会话数量<strong>{{ sessions.length }}</strong></label>
          <label>消息总数<strong>{{ sessions.reduce((n,s) => n+s.messageCount,0) }}</strong></label>
          <label>当前会话<n-button :disabled="!current?.messageCount || current.running" @click="exportChat">导出文本</n-button></label>
          <label>界面和小球偏好<n-button @click="resetPreferences">恢复默认</n-button></label>
          <p>恢复默认不会更改模型连接、权限或历史会话。删除单条会话请使用历史列表右侧的菜单。</p>
        </template>
        <n-spin v-else-if="!settingsReady && !settingsError" class="mt-6" />
        <n-button v-else-if="!settingsReady" class="mt-6" @click="chat.openSettings()">重新加载</n-button>
        <template v-else-if="page.id === 'model'">
            <div class="agent-field">
              <span>服务厂商</span>
              <n-select :value="providerId" :options="providerOptions" :disabled="settingsSaving" @update:value="selectProvider" />
              <p class="agent-field-hint">{{ providerPreset.hint }}</p>
            </div>
            <div class="agent-field">
              <span>Base URL</span>
              <n-input v-model:value="settingsForm.baseUrl" :placeholder="providerPreset.baseUrl || 'https://example.com/v1'" clearable :disabled="settingsSaving" />
            </div>
            <div class="agent-field">
              <span>API Key</span>
              <n-input
                v-model:value="settingsForm.apiKey"
                type="password"
                show-password-on="click"
                :placeholder="hasSavedKey ? '已保存，留空保持不变' : '输入 API Key（可留空）'"
                clearable
                :disabled="settingsSaving"
              />
            </div>
            <div class="agent-field">
              <span>模型</span>
              <n-select
                v-if="!manualModel"
                v-model:value="settingsForm.model"
                :options="modelOptions"
                filterable
                :loading="fetchingModels || catalog.loading"
                placeholder="请先获取模型列表"
                :disabled="settingsSaving"
              />
              <n-input
                v-else
                v-model:value="settingsForm.model"
                placeholder="输入模型 ID，例如 gpt-4o-mini"
                clearable
                :disabled="settingsSaving"
              />
              <div class="model-actions">
                <n-button size="small" :loading="fetchingModels || catalog.loading" :disabled="settingsSaving || !settingsForm.baseUrl.trim()" @click="fetchModelList">
                  <template #icon><RefreshCw :size="14" /></template>获取模型列表
                </n-button>
                <button type="button" class="link-button" :disabled="settingsSaving" @click="manualModel = !manualModel">
                  {{ manualModel ? '使用模型列表' : '手动填写模型' }}
                </button>
                <span v-if="catalog.error" role="alert" class="field-error">{{ catalog.error }}</span>
                <span v-else-if="catalog.models.length" class="field-status">已获取 {{ catalog.models.length }} 个模型</span>
              </div>
            </div>
            <p class="agent-field-hint">接口使用 OpenAI 兼容的 <code>/chat/completions</code>，模型列表按 <code>/models</code> 获取；每个厂商分别保存连接配置，密钥仅保存于本地后端，不会回显或写入日志。</p>
        </template>
        <template v-else-if="page.id === 'permissions'">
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
        </template>
        <template v-else>
          <div class="flex items-center gap-3 my-4">
            <n-input v-model:value="keyword" placeholder="搜索名称或说明" clearable />
            <n-button v-if="page.id === 'tools'" @click="openPermissions">配置权限</n-button>
          </div>
          <p v-if="page.id === 'tools'">已启用 {{ enabledTools.length }} / {{ tools.length }} 个工具</p>
          <p v-if="!filtered.length">暂无匹配的查询结果</p>
            <div class="agent-tool-list">
              <div
                v-for="tool in filtered"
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
        </template>
      </main>
      <footer>
        <span v-if="storageFailed" role="alert">本地偏好保存失败</span>
        <span v-else-if="remote && settingsError" role="alert">{{ settingsError }}</span>
        <span v-else>{{ dirty ? '模型或权限有未保存的修改' : '显示偏好自动保存在本机' }}</span>
        <n-button :disabled="settingsSaving" @click="closeSettings">{{ dirty ? '放弃修改' : '完成' }}</n-button>
        <n-button v-if="dirty || page.id === 'model' || page.id === 'permissions'" type="primary" :disabled="!dirty" :loading="settingsSaving" @click="saveSettings">保存设置</n-button>
      </footer>
    </div>
  </n-modal>
</template>

<style scoped lang="scss">
.ai-center {
  display: grid;
  grid-template-columns: 190px minmax(0,1fr);
  grid-template-rows: 56px minmax(0,1fr) auto;
  width: min(920px,92vw);
  height: min(680px,88vh);
  overflow: hidden;
  color: var(--ds-text-primary);
  background: var(--ds-bg-panel-elevated);
  border: 1px solid var(--ds-border-default);
  border-radius: 12px;
  box-shadow: 0 24px 80px #0003;
}
header, footer, button:where(:not(.n-button)), label, .agent-permission-row, .agent-tool-item-top {
  display: flex;
  align-items: center;
  gap: 10px;
}
header {
  grid-column: 1 / -1;
  padding: 0 18px 0 24px;
  font-size: 17px;
  font-weight: 600;
  border-bottom: 1px solid var(--ds-border-subtle);
}
nav {
  grid-row: 2 / 4;
  padding: 16px 12px;
  background: var(--ds-bg-panel);
  border-right: 1px solid var(--ds-border-subtle);
  overflow-y: auto;
}
button:where(:not(.n-button)) {
  padding: 7px 10px;
  border-radius: 5px;
  color: var(--ds-text-secondary);
  font-size: 14px;
}
nav button { width: 100%; padding: 11px 14px; margin-bottom: 3px; }
nav button:nth-child(5), nav button:last-child { margin-top: 20px; position: relative; }
nav button:nth-child(5)::before, nav button:last-child::before {
  content: ''; position: absolute; inset: -10px 8px auto; border-top: 1px solid var(--ds-border-subtle);
}
button:where(:not(.n-button)):hover, button[aria-current], button[aria-pressed=true] {
  background: var(--ds-active-bg);
  color: var(--ds-text-primary);
}
button[aria-current] { font-weight: 600; }
main { overflow-y: auto; padding: 26px 32px; overflow-wrap: anywhere; }
h2 { font-size: 22px; font-weight: 650; margin: 0 0 5px; }
h3 { font-weight: 600; margin: 24px 0 9px; font-size: 14px; }
p, footer, .agent-tool-disabled { color: var(--ds-text-secondary); font-size: 13px; line-height: 1.65; margin: 0; }
label, .agent-permission-row, .agent-tool-item {
  justify-content: space-between; padding: 16px 0; border-bottom: 1px solid var(--ds-border-subtle);
}
label:last-child, .agent-permission-row:last-child { border-bottom: 0; }
.agent-field { display: grid; gap: 8px; margin: 20px 0; }
.agent-field :deep(input), code { font-family: var(--ds-font-mono); }
.agent-field-hint { margin-top: 16px; }
.agent-field .agent-field-hint { margin-top: 0; }
.model-actions { display: flex; align-items: center; flex-wrap: wrap; gap: 10px; }
.model-actions button.link-button { padding: 0; border: 0; background: transparent; color: var(--ds-brand); font-size: 13px; }
.model-actions button.link-button:hover { background: transparent; text-decoration: underline; }
.model-actions button.link-button:disabled { cursor: default; opacity: .55; }
.field-error { color: var(--ds-error); font-size: 12px; }
.field-status { color: var(--ds-text-secondary); font-size: 12px; }
.agent-tool-item-top { flex-wrap: wrap; margin-bottom: 6px; }
.agent-tool-item code { font-size: 13px; }
footer { border-top: 1px solid var(--ds-border-subtle); padding: 14px 28px; }
footer span { flex: 1; overflow-wrap: anywhere; max-height: 70px; overflow-y: auto; }
[role=alert] { color: var(--ds-error); }
@media (max-width: 780px) {
  .ai-center { grid-template-columns: 144px minmax(0,1fr); width: 96vw; height: 94vh; }
  nav { padding: 10px 6px; }
  nav button { padding: 9px; }
  main, footer { padding: 14px; }
}
@media (max-width: 560px) {
  footer { flex-wrap: wrap; }
  footer span { flex-basis: 100%; }
}
</style>

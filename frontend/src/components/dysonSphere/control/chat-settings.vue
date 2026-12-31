<script setup lang="ts">
import {computed, nextTick, onBeforeUnmount, reactive, ref, watch, type ComponentPublicInstance} from 'vue'
import {BookOpen, Boxes, Brain, Database, Orbit, Server, ShieldCheck, SlidersHorizontal, Sparkles, X} from '@lucide/vue'
import {useMessage} from 'naive-ui'
import {useControlChat} from '../../../composables/useControlChat'
import {GetConfig, SetConfig} from '../../../../wailsjs/go/system/ConfigurationService'
import ModelManager from './model-manager.vue'
import ModelSlots from './model-slots.vue'
import ContextManager from './context-manager.vue'
import HarnessManager from './harness-manager.vue'
import {gameStages, gameStageHints} from '../../../services/game-display'
import type {GamePermissionStage} from '../../../services/agent'
import {normalizeProviderId} from '../../../services/agent-providers'
import {createPet, stateLabels, type PetState} from '../../../pet/renderer'
import {useThemeMode} from '../../../composables/useThemeMode'
import {usePageAnimations} from '../../../composables/usePageAnimations'
import {sponsorModalOpen} from '../../../composables/system/useSponsorModal'

// =============== 设置导航与保存 ===============
// 说明：界面偏好立即写入本机；连接、密钥与权限统一由后端显式保存，各厂商连接配置分别保留。
const {resetPreferences, chat, game, preferences, saveChats, storageFailed, sessions, current, conversation} = useControlChat()
const {settingsOpen, settingsReady, settingsForm, settingsSaving, settingsError, tools, closeSettings, saveSettings} = chat

// 游戏免确认档位在修改草稿时同样提示真实风险，保存时复用后端校验。
function chooseGameStage(value: GamePermissionStage) {
  if (value !== settingsForm.value.gamePermissionStage) {
    game.confirmStage(value, () => { settingsForm.value.gamePermissionStage = value })
  }
}

const pages = [
  {id:'general', title:'通用设置', icon:SlidersHorizontal, hint:'调整消息展示和发送方式。'},
  {id:'model', title:'模型管理', icon:Server, hint:'管理模型提供商、API 密钥及可用模型。'},
  {id:'persona', title:'助手个性', icon:Sparkles, hint:'设置助手名称、问候语和角色身份。'},
  {id:'pet', title:'小球交互', icon:Orbit, hint:'预览小球表情，调整主控和会话中的交互。'},
  {id:'tools', title:'工具管理', icon:Boxes, hint:'点击标签切换开关。有底色表示已启用，带锁表示执行受限。分组按组内最高风险标色。'},
  {id:'context', title:'上下文', icon:Brain, hint:'管理助手能记住的内容，查看本次对话使用的资料。'},
  {id:'knowledge', title:'知识库', icon:BookOpen, hint:'通过只读工具查询游戏资料。个人 Markdown 文档可在「上下文」中导入。'},
  {id:'permissions', title:'权限与安全', icon:ShieldCheck, hint:'按功能授权助手使用工具，只开启你需要的权限。'},
  {id:'data', title:'数据管理', icon:Database, hint:'查看会话用量，导出当前对话或重置界面偏好。'},
] as const
const page = ref<typeof pages[number]>(pages[0])
// 从工具清单直接进入权限页，保留连接表单草稿。
function openPermissions(): void {
  page.value = pages.find(item => item.id === 'permissions')!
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
    form.gamePermissionStage !== saved.gamePermissionStage || form.allowMultiplayerWrite !== saved.allowMultiplayerWrite || form.allowCommunity !== saved.allowCommunity)
})
watch(settingsOpen, open => {
  if (open) page.value = pages[0]
})
// 在设置弹窗或其子弹窗内触发全局赞助弹窗时自动收起设置中心，避免 Naive UI 模态层遮挡赞助弹窗。
watch(sponsorModalOpen, opened => {
  if (opened && settingsOpen.value) closeSettings()
})
watch(page, () => {
  keyword.value = ''
  void nextTick(() => navRef.value?.querySelector('[aria-current]')?.scrollIntoView({block:'nearest', inline:'nearest'}))
  if (navIndicator.ready) syncNavIndicator(true)
  else void nextTick(() => syncNavIndicator(false))
})

// =============== 左侧导航位移指示条 ===============
// 说明：按当前激活分类按钮的真实几何位置驱动单元素 translateY 位移，跨分组分隔线也能平滑过渡；
//       首次打开弹窗与窗口尺寸变化时直接落位，不产生首帧滑入抖动。
const navRef = ref<HTMLElement>()
const navButtonRefs: Array<HTMLButtonElement | null> = []
const navIndicator = reactive({
  ready: false,
  animated: false,
  top: 0,
  height: 0,
})
let navFrameId: number | null = null

function setNavButtonRef(index: number, el: Element | ComponentPublicInstance | null): void {
  navButtonRefs[index] = el instanceof HTMLButtonElement ? el : null
}

function cancelNavFrame(): void {
  if (navFrameId !== null) {
    window.cancelAnimationFrame(navFrameId)
    navFrameId = null
  }
}

function syncNavIndicator(animate: boolean): void {
  const idx = pages.findIndex(item => item.id === page.value.id)
  const target = idx >= 0 ? navButtonRefs[idx] : null
  if (!target || target.offsetHeight <= 0) return
  navIndicator.animated = animate && navIndicator.ready
  navIndicator.top = target.offsetTop
  navIndicator.height = target.offsetHeight
  if (!navIndicator.ready) {
    navIndicator.ready = true
    cancelNavFrame()
    navFrameId = window.requestAnimationFrame(() => {
      navFrameId = null
      navIndicator.animated = true
    })
  }
}

const navIndicatorStyle = computed(() => ({
  height: `${navIndicator.height}px`,
  transform: `translateY(${navIndicator.top}px)`,
}))

watch(navRef, (el, _, onCleanup) => {
  cancelNavFrame()
  navIndicator.ready = false
  navIndicator.animated = false
  if (!el) return
  void nextTick(() => syncNavIndicator(false))
  const observer = new ResizeObserver(() => syncNavIndicator(false))
  observer.observe(el)
  onCleanup(() => {
    observer.disconnect()
    cancelNavFrame()
  })
})

onBeforeUnmount(() => {
  cancelNavFrame()
})
const filtered = computed(() => tools.value.filter(tool => {
  const text = tool.displayName + ' ' + tool.name + ' ' + tool.groupName + ' ' + tool.description
  if (page.value.id === 'knowledge' && !(tool.readOnly && /dataset|recipe|item|encyclopedia|图鉴|配方|物品|数据集/.test(text))) return false
  return text.toLowerCase().includes(keyword.value.trim().toLowerCase())
}))
const filteredGroups = computed(() => {
  const groups = new Map<string, { name: string; items: typeof filtered.value }>()
  for (const tool of filtered.value) {
    const key = tool.group || tool.domain
    const group = groups.get(key)
    if (group) group.items.push(tool)
    else groups.set(key, { name: tool.groupName || domainLabel(tool.domain), items: [tool] })
  }
  return [...groups.entries()].map(([id, group]) => ({ id, ...group }))
})
function domainLabel(value: string): string {
  switch (value) {
    case 'read':
      return '只读'
    case 'community':
      return '社区'
    case 'game':
      return '游戏操作'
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

// =============== 角色身份 ===============
// 单独保存第一章正文，清空时由后端提供默认值。按 Unicode 码点计数，与后端一致。
const identity = ref('')
const savedIdentity = ref('')
const identityBusy = ref(false)
const identityReady = ref(false)
const countCharacters = (text: string) => Array.from(text).length
async function syncIdentity(value?: string) {
  if (identityBusy.value) return
  identityBusy.value = true
  try {
    if (value !== undefined) await SetConfig('System', 'AssistantIdentity', value)
    identity.value = savedIdentity.value = await GetConfig('System', 'AssistantIdentity')
    identityReady.value = true
    if (value !== undefined) message.success('角色身份已保存，下次请求生效')
  } catch {
    message.error('角色身份读写失败，请重试')
  } finally {
    identityBusy.value = false
  }
}
watch(settingsOpen, open => {
  if (open) {
    identityReady.value = false
    void syncIdentity()
  }
}, {immediate: true})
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
      <nav ref="navRef" aria-label="设置分类" :class="{'has-indicator': navIndicator.ready}">
        <span
          v-show="navIndicator.ready"
          class="nav-indicator"
          :class="{'is-animated': navIndicator.animated}"
          :style="navIndicatorStyle"
          aria-hidden="true"
        />
        <button
          v-for="(tab, index) in pages"
          :key="tab.id"
          :ref="el => setNavButtonRef(index, el)"
          type="button"
          :aria-current="tab.id === page.id ? 'page' : undefined"
          @click="page = tab"
        >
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
          <div class="agent-permission-row">
            <div>
              <span>使用 Ctrl + Enter 发送</span>
              <p>{{ preferences.ctrlEnter ? '当前按 Ctrl + Enter 发送，按 Enter 换行' : '当前按 Enter 发送，按 Shift + Enter 换行' }}</p>
            </div>
            <n-switch v-model:value="preferences.ctrlEnter" @update:value="saveChats" />
          </div>
        </template>
        <template v-else-if="page.id === 'persona'">
          <h3>助手名称</h3><n-input v-model:value="preferences.assistant" maxlength="16" placeholder="AI 助手" @update:value="saveChats" />
          <h3>对你的称呼</h3><n-input v-model:value="preferences.name" maxlength="8" placeholder="工程师" @update:value="saveChats" />
          <h3>问候预览</h3><p>{{ preferences.name.trim() || '工程师' }}，想聊点什么？</p>
          <!-- 身份偏好与权限、模型配置独立保存。 -->
          <h3>自定义角色身份</h3>
          <p>只调整小球的身份、称呼和表达风格，不改变工具权限和行为规则。请勿填写敏感信息。</p>
          <n-input v-model:value="identity" type="textarea" aria-label="自定义角色身份"
            :autosize="{minRows: 4, maxRows: 7}" :maxlength="200" :count-graphemes="countCharacters"
            show-count :disabled="identityBusy || !identityReady" />
          <div class="mt-2 flex justify-end gap-2">
            <n-button v-if="!identityReady" :loading="identityBusy" @click="syncIdentity()">重新读取</n-button>
            <template v-else>
              <n-button :disabled="identityBusy" @click="syncIdentity('')">恢复默认身份</n-button>
              <n-button type="primary" :loading="identityBusy" :disabled="identity === savedIdentity || countCharacters(identity) > 200"
                @click="syncIdentity(identity)">保存身份</n-button>
            </template>
          </div>
        </template>
        <template v-else-if="page.id === 'pet'">
          <canvas ref="canvas" class="mx-auto size-32" aria-label="小球预览" />
          <div class="flex flex-wrap justify-center gap-1">
            <button v-for="state in poses" :key="state" :aria-pressed="pose === state" @click="pose = state">{{ stateLabels[state] }}</button>
          </div>
          <h3>交互行为</h3>
          <label>聚焦输入框时唤醒<n-switch v-model:value="preferences.wake" @update:value="saveChats" /></label>
          <label>输入时显示倾听表情<n-switch v-model:value="preferences.listen" @update:value="saveChats" /></label>
          <label>小球自动休眠<n-select v-model:value="preferences.idle" style="width:120px"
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
          <ModelManager />
          <ModelSlots />
        </template>
        <template v-else-if="page.id === 'context'">
          <ContextManager v-if="settingsOpen" />
        </template>
        <HarnessManager v-else-if="page.id === 'tools'" @permissions="openPermissions" />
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
                <strong>游戏权限</strong>
                <p>{{ gameStageHints[settingsForm.gamePermissionStage] }}联机时仅可读取。</p>
              </div>
              <n-select :value="settingsForm.gamePermissionStage" :options="gameStages" @update:value="chooseGameStage"
                aria-label="游戏权限" style="width: 120px; flex: none" :disabled="settingsSaving" />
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
            <p class="agent-field-hint">游戏权限不会开启其他写入权限。社区开关同时控制论坛查询、回复与资源市场。</p>
        </template>
        <template v-else>
          <div class="flex items-center gap-3 my-4">
            <n-input v-model:value="keyword" placeholder="搜索名称或说明" clearable />
          </div>
          <p v-if="!filtered.length">暂无匹配的查询结果</p>
            <div v-for="group in filteredGroups" :key="group.id" class="agent-tool-list">
              <h3>{{ group.name }} ({{ group.items.length }})</h3>
              <div
                v-for="tool in group.items"
                :key="tool.name"
                class="agent-tool-item"
                :class="{'is-disabled': !tool.enabled}"
              >
                <div class="agent-tool-item-top">
                  <strong>{{ tool.displayName }}</strong>
                  <code>{{ tool.name }}</code>
                  <n-tag size="small" :bordered="false" :type="tool.enabled ? (tool.readOnly ? 'default' : 'info') : 'default'">
                    {{ tool.groupName || domainLabel(tool.domain) }}{{ tool.destructive ? ' · 破坏性' : '' }}
                  </n-tag>
                  <span v-if="!tool.enabled" class="agent-tool-disabled">{{ tool.permissionKey === 'group_disabled' ? '工具组未开启' : '未启用' }}</span>
                </div>
                <p>{{ tool.description }}</p>
              </div>
            </div>
        </template>
      </main>
      <footer v-if="page.id !== 'model'">
        <span v-if="storageFailed" role="alert">本地偏好保存失败</span>
        <span v-else-if="remote && settingsError" role="alert">{{ settingsError }}</span>
        <span v-else>{{ dirty ? '权限有未保存的修改' : page.id === 'persona' ? '角色身份需单独保存' : page.id === 'context' ? '实际生效状态以当前账号和插件状态为准' : page.id === 'tools' ? '工具开关已自动保存' : '显示偏好自动保存在本机' }}</span>
        <n-button :disabled="settingsSaving" @click="closeSettings">{{ dirty ? '放弃修改' : '完成' }}</n-button>
        <n-button v-if="dirty || page.id === 'permissions'" type="primary" :disabled="!dirty" :loading="settingsSaving" @click="saveSettings">保存设置</n-button>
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
  position: relative;
  grid-row: 2 / 4;
  padding: 16px 12px;
  background: var(--ds-bg-panel);
  border-right: 1px solid var(--ds-border-subtle);
  overflow-y: auto;
  scrollbar-width: none;

  &::-webkit-scrollbar {
    display: none;
  }
}
.nav-indicator {
  position: absolute;
  top: 0;
  left: 12px;
  right: 12px;
  z-index: 0;
  border-radius: 5px;
  background: var(--ds-active-bg);
  pointer-events: none;
  will-change: transform;

  &.is-animated {
    transition: transform 220ms cubic-bezier(0.23, 1, 0.32, 1);
  }
}
button:where(:not(.n-button)) {
  padding: 7px 10px;
  border-radius: 5px;
  color: var(--ds-text-secondary);
  font-size: 14px;
}
nav button {
  position: relative;
  z-index: 1;
  width: 100%;
  padding: 11px 14px;
  margin-bottom: 3px;
  background: transparent;
  transition:
    color 150ms ease,
    background-color 150ms ease,
    transform 140ms cubic-bezier(0.23, 1, 0.32, 1);

  &:active {
    transform: scale(0.98);
  }
}
nav button:nth-of-type(5), nav button:last-of-type { margin-top: 20px; }
nav button:nth-of-type(5)::before, nav button:last-of-type::before {
  content: ''; position: absolute; inset: -10px 8px auto; border-top: 1px solid var(--ds-border-subtle);
}
@media (hover: hover) and (pointer: fine) {
  button:where(:not(.n-button)):hover {
    background: var(--ds-active-bg);
    color: var(--ds-text-primary);
  }
  nav button:not([aria-current]):hover {
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }
  nav.has-indicator button[aria-current]:hover {
    background: transparent;
  }
}
button[aria-current], button[aria-pressed=true] {
  background: var(--ds-active-bg);
  color: var(--ds-text-primary);
}
nav.has-indicator button[aria-current] {
  background: transparent;
}
button[aria-current] { font-weight: 600; }
main {
  overflow-y: auto;
  padding: 24px 30px;
  overflow-wrap: anywhere;
  scrollbar-width: none;

  &::-webkit-scrollbar {
    display: none;
  }
}
h2 { font-size: 22px; font-weight: 650; margin: 0 0 5px; }
h3 { font-weight: 600; margin: 24px 0 9px; font-size: 14px; }
p, footer, .agent-tool-disabled { color: var(--ds-text-secondary); font-size: 13px; line-height: 1.65; margin: 0; }
label, .agent-permission-row, .agent-tool-item {
  justify-content: space-between; padding: 16px 0; border-bottom: 1px solid var(--ds-border-subtle);
}
label:last-child, .agent-permission-row:last-child { border-bottom: 0; }
.agent-field-hint { margin-top: 16px; }
.agent-tool-item-top { flex-wrap: wrap; margin-bottom: 6px; }
.agent-tool-item code { font-size: 13px; }
footer { border-top: 1px solid var(--ds-border-subtle); padding: 14px 28px; }
footer span { flex: 1; overflow-wrap: anywhere; max-height: 70px; overflow-y: auto; }
[role=alert] { color: var(--ds-error); }
@media (max-width: 780px) {
  .ai-center { grid-template-columns: 144px minmax(0,1fr); width: 96vw; height: 94vh; }
  nav { padding: 10px 6px; }
  .nav-indicator { left: 6px; right: 6px; }
  nav button { padding: 9px; }
  main, footer { padding: 14px; }
}
@media (max-width: 560px) {
  .ai-center { grid-template-columns: minmax(0,1fr); grid-template-rows: auto auto minmax(0,1fr) auto; }
  nav { display: flex; grid-row: 2; overflow-x: auto; padding: 4px; }
  header { min-height: 46px; }
  nav button { flex: none; width: auto; margin: 0 !important; }
  nav.has-indicator button[aria-current] { background: var(--ds-active-bg); }
  nav button:not(.n-button), footer :deep(.n-button:not(.n-button--primary-type)) { color: var(--ds-text-primary); }
  nav button::before, .nav-indicator { display: none; }
  footer { flex-wrap: wrap; padding: 9px 14px; }
  footer span { flex-basis: 56%; }
}
@media (prefers-reduced-motion: reduce) {
  .nav-indicator.is-animated {
    transition: opacity 150ms ease;
  }
  nav button {
    transition: color 150ms ease, background-color 150ms ease;

    &:active {
      transform: none;
    }
  }
}
:global(.ds-page-animations-off) .nav-indicator,
:global(.ds-page-animations-off) nav button {
  transition: none !important;
}
:global(.ds-page-animations-off) nav button:active {
  transform: none !important;
}
</style>

<script setup lang="ts">
import {FileText, LayoutGrid, Package, Plus, X} from '@lucide/vue'
import type {DropdownOption} from 'naive-ui'
import {useMessage} from 'naive-ui'
import {computed, h, onActivated, onBeforeUnmount, onDeactivated, onMounted, ref, watch, type VNode} from 'vue'
import CreatorStudioHome from '../../components/community/studio/creator-studio-home.vue'
import StudioPostTab from '../../components/community/studio/studio-post-tab.vue'
import StudioResourceTab from '../../components/community/studio/studio-resource-tab.vue'
import ResourceTabIcon from '../../components/dysonSphere/environment/resource-tab-icon.vue'
import {resourceTypeMeta} from '../../components/dysonSphere/market/market-helpers'
import {
  activateStudioTab,
  closeStudioTab,
  MAX_CREATOR_STUDIO_TABS,
  openStudioNewPost,
  openStudioNewResource,
  useCreatorStudio,
  type CreatorStudioTab,
} from '../../composables/community/useCreatorStudio'
import type {EnvironmentTabId} from '../../composables/dysonSphere/useEnvironmentState'
import {destroyTutorialByKeys, usePageTutorial} from '../../composables/usePageTutorial'
import {useInTheme} from '../../services/theme/port'
import type {ResourceType} from '../../types/market'
import {accountIsAuthenticated, requestOpenAccountModal} from '../../services/system/account'

// =============== 社区创作工作台页面（/community/studio） ===============
// 说明：统一承接论坛帖子（文档）与 5 类游戏资源的创作与编辑，顶部常驻「创作台」总览标签与最多 6 个临时编辑标签；
//       通过 KeepAlive 按 tab.id 保活，切换标签或切离至论坛/资源市场页面均完整保留编辑器上下文与撤销栈。
// 交互：点击临时标签即切入对应编辑器，点击「+ 新建」可随时追加帖子或 5 类资源标签；关闭存在未保存改动的标签时二次确认。
// 边界：依赖社区账号登录；退出登录或切换服务器时由 useCreatorStudio 自动清空全部临时标签并释放本机预览令牌。

definePage({
  meta: {
    layout: 'main',
    title: '创作台',
    keepAlive: true,
    fullBleed: true,
  },
})

const message = useMessage()
const {tabs, activeTabId, activeTab} = useCreatorStudio()
const pageActive = ref(true)
const keepAliveEpoch = ref(0)
const headerActionsEl = ref<HTMLElement | null>(null)
const {tryAutoStartTutorial: tryAutoStartStudioTutorial} = usePageTutorial('community-studio')
const embedded = useInTheme()

const STUDIO_TUTORIAL_KEYS = [
  'community-studio',
  'community-studio-post',
  'community-studio-resource',
] as const

// =============== 创作台首次进入默认漫游引导 ===============
// 说明：仅在页面激活、已登录且位于「创作台」总览页时尝试首次自动引导；若用户从论坛/市场直达编辑标签，
//       不打断当前写作，待切回创作台总览页时再按进度自动展示一次。
function scheduleStudioAutoTutorial(): void {
  if (embedded || !pageActive.value || !accountIsAuthenticated.value || activeTabId.value !== 'home') {
    return
  }
  void tryAutoStartStudioTutorial()
}

onMounted(() => {
  scheduleStudioAutoTutorial()
})

onActivated(() => {
  pageActive.value = true
  scheduleStudioAutoTutorial()
})

onDeactivated(() => {
  pageActive.value = false
  if (!embedded) destroyTutorialByKeys(STUDIO_TUTORIAL_KEYS)
})

onBeforeUnmount(() => {
  pageActive.value = false
  if (!embedded) destroyTutorialByKeys(STUDIO_TUTORIAL_KEYS)
})

watch([accountIsAuthenticated, activeTabId], ([authed, tabId]) => {
  if (authed && tabId === 'home' && pageActive.value) {
    scheduleStudioAutoTutorial()
  }
})

// 当所有临时标签全部清空（含切号/切服）时刷新 KeepAlive 宿主，立即释放缓存中的编辑器实例与预览令牌。
watch(
  () => tabs.value.length,
  (count, previous) => {
    if (count === 0 && (previous ?? 0) > 0) {
      keepAliveEpoch.value++
    }
  },
)

const pendingCloseTab = ref<CreatorStudioTab | null>(null)
const closeConfirmVisible = computed({
  get: () => pendingCloseTab.value !== null,
  set: (value: boolean) => {
    if (!value) pendingCloseTab.value = null
  },
})

const RESOURCE_ICON_KIND: Record<ResourceType, EnvironmentTabId> = {
  mod: 'mods',
  blueprint: 'blueprints',
  save: 'saves',
  mecha: 'mechas',
  shell: 'shells',
}

function renderResourceIcon(kind: EnvironmentTabId): () => VNode {
  return () => h(ResourceTabIcon, {kind, size: 14})
}

const newTabOptions = computed<DropdownOption[]>(() => [
  {
    key: 'post',
    label: '新建论坛帖子',
    icon: () => h(FileText, {size: 14}),
  },
  {
    key: 'resource-menu',
    label: '新建资源',
    icon: () => h(Package, {size: 14}),
    children: [
      {key: 'resource:blueprint', label: '蓝图 / 整合包', icon: renderResourceIcon('blueprints')},
      {key: 'resource:mod', label: '模组', icon: renderResourceIcon('mods')},
      {key: 'resource:save', label: '存档', icon: renderResourceIcon('saves')},
      {key: 'resource:mecha', label: '机甲', icon: renderResourceIcon('mechas')},
      {key: 'resource:shell', label: '球壳', icon: renderResourceIcon('shells')},
    ],
  },
])

function handleSelectNewTab(key: string): void {
  let result: {opened: boolean; limitReached?: boolean}
  if (key === 'post') {
    result = openStudioNewPost({returnTo: '/community/studio'})
  } else if (key.startsWith('resource:')) {
    const resourceType = key.slice('resource:'.length) as ResourceType
    result = openStudioNewResource(resourceType, {returnTo: '/community/studio'})
  } else {
    return
  }
  if (result.limitReached) {
    message.warning(`工作台最多同时打开 ${MAX_CREATOR_STUDIO_TABS} 个临时编辑标签，请先关闭不需要的标签。`)
  }
}

function handleRequestCloseTab(tab: CreatorStudioTab): void {
  if (tab.isTourDemo) {
    closeStudioTab(tab.id)
    return
  }
  if (tab.submitting) {
    message.warning('当前标签正在提交中，请稍候完成再关闭。')
    return
  }
  if (tab.dirty && !tab.receipt) {
    pendingCloseTab.value = tab
    return
  }
  closeStudioTab(tab.id)
}

function confirmCloseTab(): void {
  const target = pendingCloseTab.value
  pendingCloseTab.value = null
  if (target) {
    closeStudioTab(target.id)
  }
}

function tabResourceIconKind(tab: CreatorStudioTab): EnvironmentTabId {
  return RESOURCE_ICON_KIND[tab.resourceType ?? 'blueprint']
}

// 说明：子标签收束为纯图标展示，通过悬停提示承载类型、标题与未保存状态，确保多标签并行时仍可清晰辨识。
function tabTooltipLabel(tab: CreatorStudioTab): string {
  const kindLabel = tab.kind === 'post' ? '帖子' : resourceTypeMeta(tab.resourceType).shortLabel
  const stateSuffix = tab.submitting
    ? '（提交中）'
    : tab.dirty && !tab.receipt
      ? ' · 未保存'
      : tab.receipt
        ? ' · 已提交'
        : ''
  return `${kindLabel} · ${tab.title}${stateSuffix}`
}
</script>

<template>
  <section class="creator-studio-page">
    <!-- 未登录兜底 -->
    <div v-if="!accountIsAuthenticated" class="studio-unauth">
      <LayoutGrid :size="26" class="studio-unauth-icon" />
      <h2 class="studio-unauth-title">登录后开启社区创作台</h2>
      <p class="studio-unauth-desc">
        登录社区账号即可统一撰写论坛帖子、上传 5 类游戏资源，并支持多标签并行编辑。
      </p>
      <n-button type="primary" size="small" @click="requestOpenAccountModal()">
        登录账号
      </n-button>
    </div>

    <!-- 已登录：单行 42px 合并顶栏（左侧多标签轨 + 新建，右侧当前编辑标签操作宿主）+ 内容区 -->
    <template v-else>
      <header class="studio-tabbar" role="tablist" aria-label="创作工作台顶栏" data-tour="studio-tabbar">
        <div class="studio-tabbar__left">
          <!-- 固定总览标签 -->
          <button
            type="button"
            role="tab"
            class="studio-tab is-home"
            :class="{'is-active': activeTabId === 'home'}"
            :aria-selected="activeTabId === 'home'"
            @click="activateStudioTab('home')"
          >
            <LayoutGrid :size="14.5" class="studio-tab-icon" />
            <span>创作台</span>
          </button>

          <span v-if="tabs.length > 0" class="studio-tabbar-sep" aria-hidden="true" />

          <!-- ~ 临时编辑子标签（图标 + 临时标题，紧随创作台后可横向滚动与优雅收缩） -->
          <!-- * 说明：每个子标签展示类型图标与当前临时标题名，悬停通过 Tooltip 查看完整信息，点击右侧关闭或中键关闭 -->
          <!-- * 边界：多标签并行时先温和收缩宽度再允许横向滚动，绝不挤出右侧发布操作区 -->
          <div v-if="tabs.length > 0" class="studio-tabs-scroll">
            <n-tooltip
              v-for="tab in tabs"
              :key="tab.id"
              placement="bottom"
              :delay="320"
            >
              <template #trigger>
                <div
                  role="tab"
                  tabindex="0"
                  class="studio-tab is-temp"
                  :class="{
                    'is-active': activeTabId === tab.id,
                    'is-dirty': tab.dirty && !tab.receipt,
                    'is-done': Boolean(tab.receipt),
                  }"
                  :aria-selected="activeTabId === tab.id"
                  :aria-label="tabTooltipLabel(tab)"
                  @click="activateStudioTab(tab.id)"
                  @auxclick.middle.prevent="handleRequestCloseTab(tab)"
                  @keydown.enter.self.prevent="activateStudioTab(tab.id)"
                >
                  <span class="studio-tab-icon">
                    <FileText v-if="tab.kind === 'post'" :size="14" />
                    <ResourceTabIcon v-else :kind="tabResourceIconKind(tab)" :size="14" />
                  </span>
                  <span class="studio-tab-title">{{ tab.title }}</span>
                  <span
                    v-if="tab.dirty && !tab.receipt"
                    class="studio-tab-dirty"
                    title="存在未保存改动"
                    aria-hidden="true"
                  />
                  <span
                    v-else-if="tab.receipt"
                    class="studio-tab-done"
                    title="已提交"
                    aria-hidden="true"
                  />
                  <button
                    type="button"
                    class="studio-tab-close"
                    :disabled="tab.submitting"
                    :aria-label="tab.submitting ? '正在提交中' : `关闭 ${tab.title}`"
                    @click.stop="handleRequestCloseTab(tab)"
                  >
                    <X :size="12" :stroke-width="2" />
                  </button>
                </div>
              </template>
              <span>{{ tabTooltipLabel(tab) }}</span>
            </n-tooltip>
          </div>

          <!-- 紧跟末标签后的紧凑「+」新建按钮 -->
          <n-dropdown
            trigger="click"
            placement="bottom-start"
            :options="newTabOptions"
            @select="handleSelectNewTab"
          >
            <button
              type="button"
              class="studio-new-tab-btn"
              :title="tabs.length >= MAX_CREATOR_STUDIO_TABS ? `最多同时打开 ${MAX_CREATOR_STUDIO_TABS} 个标签` : '新建帖子或资源标签'"
              aria-label="新建创作标签"
              data-tour="studio-new-tab"
            >
              <Plus :size="14.5" :stroke-width="2" />
            </button>
          </n-dropdown>
        </div>

        <!-- 右侧动态操作宿主：由当前激活的帖子/资源编辑页通过 Teleport 直接挂载至 DOM ref，避免首屏挂载时序下选择器查询为空 -->
        <div
          id="creator-studio-header-actions"
          ref="headerActionsEl"
          class="studio-tabbar__actions"
          :class="{'is-empty': activeTabId === 'home' || Boolean(activeTab?.receipt)}"
          data-tour="studio-tabbar-actions"
        />
      </header>

      <!-- 主内容宿主：总览页 / 保活的临时编辑器标签（切换采用仅入场淡入，避免离场延迟阻塞 Teleport 与保活状态） -->
      <main class="studio-stage">
        <Transition name="studio-view">
          <CreatorStudioHome
            v-show="activeTabId === 'home'"
            :active="pageActive && activeTabId === 'home'"
          />
        </Transition>

        <Transition name="studio-view">
          <div v-show="activeTabId !== 'home'" class="studio-editor-host">
            <Transition name="studio-tab-enter">
              <KeepAlive :key="keepAliveEpoch" :max="MAX_CREATOR_STUDIO_TABS">
                <component
                  :is="activeTab.kind === 'post' ? StudioPostTab : StudioResourceTab"
                  v-if="activeTab"
                  :key="activeTab.id"
                  :tab="activeTab"
                  :page-active="pageActive"
                  :actions-teleport-target="headerActionsEl"
                />
              </KeepAlive>
            </Transition>
          </div>
        </Transition>
      </main>

      <!-- 关闭未保存标签确认弹窗 -->
      <n-modal
        v-model:show="closeConfirmVisible"
        preset="dialog"
        type="warning"
        title="关闭未保存的创作标签"
        positive-text="仍要关闭"
        negative-text="继续编辑"
        @positive-click="confirmCloseTab"
      >
        <p class="studio-confirm-text">
          「{{ pendingCloseTab?.title }}」还有未保存的编辑内容，关闭标签将丢弃本次未提交改动。建议先按
          <kbd>Ctrl+S</kbd> 暂存草稿再关闭。
        </p>
      </n-modal>
    </template>
  </section>
</template>

<style scoped lang="scss">
.creator-studio-page {
  height: 100%;
  min-height: 0;
  width: 100%;
  display: flex;
  flex-direction: column;
  background: transparent;
  overflow: hidden;
}

.studio-unauth {
  flex: 1 1 auto;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 10px;
  padding: 32px;
  text-align: center;
}

.studio-unauth-icon {
  color: var(--ds-text-muted);
}

.studio-unauth-title {
  margin: 0;
  font-size: 16px;
  font-weight: 600;
  color: var(--ds-text-primary);
}

.studio-unauth-desc {
  margin: 0 0 6px;
  max-width: 380px;
  font-size: 12.5px;
  line-height: 1.6;
  color: var(--ds-text-secondary);
}

/* =============== 顶部 44px 合并单行命令栏（左多标签轨 + 右动态编辑操作宿主，左右齐平全局页面留白） =============== */
.studio-tabbar {
  min-height: 44px;
  height: 44px;
  flex-shrink: 0;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 0 var(--ds-page-padding-x);
  border-bottom: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-panel);
  user-select: none;
  overflow: hidden;
}

.studio-tabbar__left {
  flex: 1 1 auto;
  min-width: 0;
  height: 100%;
  display: flex;
  align-items: center;
  gap: 0;
  overflow: hidden;
}

.studio-tabbar-sep {
  width: 1px;
  height: 14px;
  align-self: center;
  margin: 0 8px;
  background: var(--ds-border-subtle);
  flex-shrink: 0;
}

.studio-tabs-scroll {
  flex: 0 1 auto;
  min-width: 0;
  height: 100%;
  display: flex;
  align-items: stretch;
  gap: 2px;
  overflow-x: auto;
  overflow-y: hidden;
  scrollbar-width: none;

  &::-webkit-scrollbar {
    display: none;
  }
}

.studio-tab {
  position: relative;
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 44px;
  padding: 0 6px;
  border: none;
  border-bottom: 2px solid transparent;
  border-radius: 0;
  background: transparent;
  color: var(--ds-text-muted);
  font: inherit;
  font-size: 12.5px;
  font-weight: 400;
  cursor: pointer;
  white-space: nowrap;
  flex-shrink: 0;
  transition: color 140ms ease, border-color 140ms ease;

  &:hover {
    color: var(--ds-text-primary);

    .studio-tab-icon {
      opacity: 1;
    }
  }

  &.is-active {
    border-bottom-color: var(--ds-brand);
    color: var(--ds-text-primary);
    font-weight: 600;

    .studio-tab-icon {
      color: var(--ds-brand);
      opacity: 1;
    }
  }

  &:focus-visible {
    outline: 2px solid var(--ds-focus-ring);
    outline-offset: -2px;
  }

  &.is-home {
    padding: 0 2px;
  }

  &.is-temp {
    flex: 0 1 auto;
    min-width: 76px;
    max-width: 192px;
    padding: 0 8px;
    gap: 5px;

    &:hover,
    &:focus-within,
    &.is-active {
      .studio-tab-close {
        opacity: 1;
      }
    }
  }
}

.studio-tab-icon {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  flex-shrink: 0;
  opacity: 0.85;
  transition: color 140ms ease, opacity 140ms ease;
}

.studio-tab-title {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.studio-tab-dirty,
.studio-tab-done {
  width: 5px;
  height: 5px;
  border-radius: 50%;
  flex-shrink: 0;
}

.studio-tab-dirty {
  background: var(--ds-warning);
}

.studio-tab-done {
  background: var(--ds-success);
}

.studio-tab-close {
  width: 17px;
  height: 17px;
  padding: 0;
  border: none;
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-muted);
  display: inline-flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
  flex-shrink: 0;
  opacity: 0.56;
  transition: opacity 120ms ease, background-color 120ms ease, color 120ms ease;

  &:hover:not(:disabled) {
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }

  &:disabled {
    opacity: 0.35;
    cursor: not-allowed;
  }
}

.studio-new-tab-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 28px;
  height: 28px;
  margin-left: 6px;
  padding: 0;
  border: 1px solid transparent;
  border-radius: 6px;
  background: transparent;
  color: var(--ds-text-secondary);
  flex-shrink: 0;
  cursor: pointer;
  transition: color 140ms ease, background-color 140ms ease, border-color 140ms ease;

  &:hover {
    color: var(--ds-text-primary);
    background: var(--ds-hover-bg);
  }

  &:focus-visible {
    outline: 1.5px solid var(--ds-focus-ring);
    outline-offset: 1px;
  }
}

.studio-tabbar__actions {
  flex: 0 0 auto;
  display: flex;
  align-items: center;
  gap: 6px;
  padding-left: 8px;

  &.is-empty {
    padding-left: 0;
  }
}

/* =============== 主工作台宿主 =============== */
.studio-stage {
  flex: 1 1 auto;
  min-height: 0;
  position: relative;
  overflow: hidden;
  display: flex;
  flex-direction: column;
}

.studio-editor-host {
  flex: 1 1 auto;
  min-height: 0;
  height: 100%;
  display: flex;
  flex-direction: column;
  overflow: hidden;
}

:deep(.studio-view-enter-active),
:deep(.studio-tab-enter-enter-active) {
  transition: opacity 170ms cubic-bezier(0.23, 1, 0.32, 1);
}

:deep(.studio-view-leave-active),
:deep(.studio-tab-enter-leave-active) {
  display: none;
}

:deep(.studio-view-enter-from),
:deep(.studio-tab-enter-enter-from) {
  opacity: 0;
}

@media (prefers-reduced-motion: reduce) {
  :deep(.studio-view-enter-active),
  :deep(.studio-tab-enter-enter-active) {
    transition: opacity 110ms ease;
  }
}

:global(.ds-page-animations-off) :deep(.studio-view-enter-active),
:global(.ds-page-animations-off) :deep(.studio-tab-enter-enter-active) {
  transition: none;
}

.studio-confirm-text {
  margin: 0;
  font-size: 13px;
  line-height: 1.6;
  color: var(--ds-text-secondary);

  kbd {
    display: inline-block;
    padding: 0 5px;
    border-radius: 4px;
    border: 1px solid var(--ds-border-default);
    background: var(--ds-bg-panel-elevated);
    font-family: inherit;
    font-size: 11.5px;
    color: var(--ds-text-primary);
  }
}
</style>

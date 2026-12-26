<script setup lang="ts">
import { CircleHelp } from '@lucide/vue';
import { computed } from 'vue';
import { useRoute } from 'vue-router';
import { useCreatorStudio } from '../../composables/community/useCreatorStudio';
import { startTutorialByKey } from '../../composables/usePageTutorial';
import { accountIsAuthenticated } from '../../services/system/account';
import {
  getStudioPostTourController,
  getStudioResourceTourController,
} from '../../tutorials/studio-tour-bridge';
import type { TutorialPageKey } from '../../tutorials/types';

const route = useRoute();
const { activeTabId, activeTab } = useCreatorStudio();

// =============== 上下文教程目标解析 ===============
// 说明：左下角问号按钮根据当前路由与创作台所处标签动态决定引导内容：
//       1. 社区创作台总览页（或提交回执页）-> 启动完整三章节创作台漫游引导；
//       2. 社区创作台帖子 / 资源编辑标签 -> 就地启动对应编辑器专项指引（不打断当前草稿）；
//       3. 其余页面或未登录创作台 -> 重播应用框架全局教程。
const resolvedTutorialContext = computed<{ readonly pageKey: TutorialPageKey; readonly label: string }>(() => {
  if (route.path === '/community/studio' && accountIsAuthenticated.value) {
    const tab = activeTab.value;
    if (activeTabId.value !== 'home' && tab && !tab.receipt && !tab.isTourDemo) {
      if (tab.kind === 'post') {
        const postCtrl = getStudioPostTourController();
        if (!postCtrl?.isLoadingOrError()) {
          return { pageKey: 'community-studio-post', label: '查看帖子创作引导' };
        }
      }
      if (tab.kind === 'resource') {
        const resCtrl = getStudioResourceTourController();
        if (!resCtrl?.isLoadingOrError()) {
          return { pageKey: 'community-studio-resource', label: '查看资源发布引导' };
        }
      }
    }
    return { pageKey: 'community-studio', label: '重新打开创作台引导' };
  }
  return { pageKey: 'global', label: '查看应用教程' };
});

// =============== 手动重看 ===============
// 说明：忽略数据库完成/跳过记录，立即启动当前页面对应的漫游引导。
const restartCurrentTutorial = async (): Promise<void> => {
  await startTutorialByKey(resolvedTutorialContext.value.pageKey, {
    ignoreProgress: true,
    delayMs: 80,
  });
};
</script>

<template>
  <!-- ~ 漫游引导重看入口 -->
  <!-- * 说明：固定在左侧快捷栏底部的问号按钮，样式与快捷栏按钮保持一致 -->
  <!-- * 交互：点击后忽略本地完成/跳过记录，按当前页面上下文重新播放创作台引导或应用框架教程 -->
  <!-- * 依赖：startTutorialByKey、useCreatorStudio、当前路由与 main-tutorial-launcher 选择器 -->
  <!-- * 边界：不拦截外部快捷键，窄屏同步缩小至 38px 匹配快捷栏节奏 -->
  <button
    type="button"
    class="tutorial-launcher-button"
    :title="resolvedTutorialContext.label"
    :aria-label="resolvedTutorialContext.label"
    data-tour="main-tutorial-launcher"
    @click="restartCurrentTutorial"
  >
    <CircleHelp :size="19" :stroke-width="1.8" aria-hidden="true" />
  </button>
</template>

<style scoped lang="scss">
.tutorial-launcher-button {
  display: grid;
  width: 46px;
  height: 46px;
  flex: 0 0 auto;
  place-items: center;
  border: 1px solid transparent;
  border-radius: 4px;
  background: transparent;
  color: var(--ds-nav-text);
  cursor: pointer;
  transition:
    border-color 160ms ease,
    background-color 160ms ease,
    color 160ms ease;
  --wails-draggable: no-drag;
}

.tutorial-launcher-button:hover {
  border-color: var(--ds-border-strong);
  background: var(--ds-active-bg);
  color: var(--ds-brand);
}

.tutorial-launcher-button:focus-visible {
  outline: 2px solid var(--ds-brand);
  outline-offset: 2px;
}

@media (max-width: 640px) {
  .tutorial-launcher-button {
    width: 38px;
    height: 38px;
  }
}
</style>

<script lang="ts" setup>
import { darkTheme, dateZhCN, zhCN } from 'naive-ui'
import {desktopOverrides} from './services/theme/desktop'
import { computed, onMounted } from 'vue'
import { useRoute } from 'vue-router'
import PageTransition from './components/layout/page-transition.vue'
import ForumDeepLinkListener from './components/forum/forum-deep-link-listener.vue'
import RoutePageFrame from './components/layout/route-page-frame.vue'
import BlankLayout from './layouts/BlankLayout.vue'
import MainLayout from './layouts/MainLayout.vue'
import { useDisplayScale } from './composables/useDisplayScale'
import { usePageAnimations } from './composables/usePageAnimations'
import { usePetOverlaySync } from './composables/usePetOverlaySync'
import { useThemeMode } from './composables/useThemeMode'
import { findWorkspace } from './navigation/registry'

const route = useRoute()
const { isDarkMode, loadThemeMode } = useThemeMode()
const { pageAnimationsEnabled, loadPageAnimations } = usePageAnimations()
const { loadDisplayScale } = useDisplayScale()
// 悬浮状态跟随应用壳订阅，切换布局或缓存页面时继续接收原生显隐回执。
usePetOverlaySync()

const layouts = {
  main: MainLayout,
  blank: BlankLayout,
}

const layoutComponent = computed(() => layouts[route.meta.layout || 'main'])
const naiveTheme = computed(() => (isDarkMode.value ? darkTheme : null))
const naiveThemeOverrides = computed(() => desktopOverrides(isDarkMode.value))

onMounted(() => {
  void loadThemeMode()
  void loadPageAnimations()
  void loadDisplayScale()
})
</script>

<template>
  <n-config-provider
    :theme="naiveTheme"
    :theme-overrides="naiveThemeOverrides"
    :locale="zhCN"
    :date-locale="dateZhCN"
    :class="{ 'ds-page-animations-off': !pageAnimationsEnabled }"
  >
    <n-message-provider>
      <ForumDeepLinkListener />
      <n-dialog-provider>
      <component :is="layoutComponent">
        <!-- ~ 路由页面渲染 -->
        <!-- * 说明：默认先出后进，画布密集页面直接切换并短暂淡入。 -->
        <!-- * 交互：正文在固定的可视区内过渡，各页面拥有自己的滚动容器。 -->
        <!-- * 依赖：使用 RouterView 插槽中的路由决定缓存身份。 -->
        <!-- * 边界：工作区子页面按 path 各保留一个实例，其他页面沿用 meta.keepAlive 和 fullPath。 -->
        <RouterView v-slot="{ Component, route }">
          <div class="app-route-viewport">
            <PageTransition :fade-only="route.meta.pageTransition === 'fade'">
              <KeepAlive include="RoutePageFrame">
                <component
                  :is="findWorkspace(route) || route.meta.keepAlive === true ? RoutePageFrame : 'div'"
                  v-if="Component"
                  :key="findWorkspace(route) ? route.path : route.fullPath"
                  class="app-route-page"
                >
                  <div class="app-route-scroll" :class="{ 'is-full-bleed': route.meta.fullBleed }">
                    <component :is="Component" />
                  </div>
                </component>
              </KeepAlive>
            </PageTransition>
          </div>
        </RouterView>
      </component>
      </n-dialog-provider>
    </n-message-provider>
  </n-config-provider>
</template>

<style scoped lang="scss">
.app-route-viewport {
  position: relative;
  height: 100%;
  overflow: clip;
}

.app-route-page {
  position: relative;
  min-width: 0;
  height: 100%;
}

.app-route-scroll {
  position: relative;
  height: 100%;
  overflow: auto;
  scrollbar-gutter: stable;
}

// 全幅场景页由页面自身锁定可视区，不预留滚动条槽位，确保画布铺满至最右侧边缘。
.app-route-scroll.is-full-bleed {
  overflow: clip;
  scrollbar-gutter: auto;
}
</style>

<script lang="ts" setup>
import { darkTheme, type GlobalThemeOverrides } from 'naive-ui'
import { computed, onMounted, ref, watch, type ComponentPublicInstance } from 'vue'
import { useRoute, useRouter, type RouteLocationNormalizedLoaded } from 'vue-router'
import PageTransition from './components/layout/page-transition.vue'
import RoutePageFrame from './components/layout/route-page-frame.vue'
import BlankLayout from './layouts/BlankLayout.vue'
import MainLayout from './layouts/MainLayout.vue'
import { usePageAnimations } from './composables/usePageAnimations'
import { useThemeMode } from './composables/useThemeMode'
import { findWorkspace, findWorkspaceNavIndex } from './navigation/registry'

const route = useRoute()
const router = useRouter()
const { isDarkMode, loadThemeMode } = useThemeMode()
const { pageAnimationsEnabled, loadPageAnimations } = usePageAnimations()

// =============== 正文过渡方向 ===============
// 说明：以实际挂载的页面为起点，避免失焦退场期间经过的中间路由改变推页方向。
let displayedRoute: RouteLocationNormalizedLoaded | undefined
const pushDirection = ref<'up' | 'down'>()

function trackDisplayedRoute(displayed: RouteLocationNormalizedLoaded) {
  return (frame: Element | ComponentPublicInstance | null): void => {
    if (frame) {
      displayedRoute = displayed
    }
  }
}

watch(router.currentRoute, (to, from) => {
  pushDirection.value = undefined
  const previous = displayedRoute ?? from
  const workspace = findWorkspace(to)
  if (!workspace || findWorkspace(previous) !== workspace) {
    return
  }
  const previousIndex = findWorkspaceNavIndex(workspace, previous.path)
  const nextIndex = findWorkspaceNavIndex(workspace, to.path)
  if (previousIndex >= 0 && nextIndex >= 0 && previousIndex !== nextIndex) {
    pushDirection.value = nextIndex > previousIndex ? 'up' : 'down'
  }
}, { flush: 'sync' })

const layouts = {
  main: MainLayout,
  blank: BlankLayout,
}

const layoutComponent = computed(() => layouts[route.meta.layout || 'main'])
const naiveTheme = computed(() => (isDarkMode.value ? darkTheme : null))
// =============== 主题组件映射 ===============
// 说明：让 Naive UI 控件跟随全局色彩（日间白灰黑无彩色、夜间深邃黑加炫蓝），色值需与 style.scss 中的 --ds-* Token 保持同步。
const naiveThemeOverrides = computed<GlobalThemeOverrides>(() => {
  const dark = isDarkMode.value
  const brand = dark ? '#4cc2ff' : '#1c1c1e'
  const brandHover = dark ? '#7dd4ff' : '#3a3a3d'
  const brandPressed = dark ? '#2a9be6' : '#000000'
  const brandContrast = dark ? '#03101f' : '#f5f5f5'
  const textPrimary = dark ? '#eceef8' : '#18181a'
  const textSecondary = dark ? 'rgb(214 216 236 / 0.76)' : 'rgb(24 24 26 / 0.74)'
  const textMuted = dark ? 'rgb(170 172 200 / 0.6)' : '#707072'
  const border = dark ? 'rgb(140 170 230 / 0.15)' : 'rgb(0 0 0 / 0.13)'
  const surface = dark ? '#0a0f1a' : '#f3f3f3'
  const surfaceRaised = dark ? '#0f1624' : '#f8f8f8'
  const page = dark ? '#03060d' : '#ebebeb'
  const input = dark ? '#060a13' : '#f8f8f8'

  return {
    common: {
      primaryColor: brand,
      primaryColorHover: brandHover,
      primaryColorPressed: brandPressed,
      primaryColorSuppl: brand,
      successColor: dark ? '#3ee0b0' : '#4a7560',
      infoColor: dark ? '#6aa8ff' : '#5a5a5e',
      warningColor: dark ? '#ffc15a' : '#94682a',
      errorColor: dark ? '#ff6b7f' : '#a8434a',
      bodyColor: page,
      cardColor: surface,
      modalColor: surfaceRaised,
      popoverColor: surfaceRaised,
      tableColor: surface,
      baseColor: page,
      borderColor: border,
      dividerColor: dark ? 'rgb(140 170 230 / 0.09)' : 'rgb(0 0 0 / 0.07)',
      textColorBase: textPrimary,
      textColor1: textPrimary,
      textColor2: textSecondary,
      textColor3: textMuted,
      placeholderColor: dark ? 'rgb(170 172 200 / 0.4)' : 'rgb(24 24 26 / 0.4)',
      inputColor: input,
      inputColorDisabled: surface,
      hoverColor: dark ? 'rgb(190 190 255 / 0.06)' : 'rgb(0 0 0 / 0.045)',
      fontFamily: "'Source Han Sans SC', 'Microsoft YaHei', 'PingFang SC', sans-serif",
      fontFamilyMono: "'JetBrains Mono', ui-monospace, 'Source Han Sans SC', 'Microsoft YaHei', monospace",
    },
    Button: {
      borderRadiusMedium: '4px',
      borderRadiusSmall: '4px',
      textColorPrimary: brandContrast,
      textColorHoverPrimary: brandContrast,
      textColorPressedPrimary: brandContrast,
      textColorFocusPrimary: brandContrast,
      colorPrimary: brand,
      colorHoverPrimary: brandHover,
      colorPressedPrimary: brandPressed,
      borderPrimary: `1px solid ${brand}`,
      borderHoverPrimary: `1px solid ${brandHover}`,
      borderPressedPrimary: `1px solid ${brandPressed}`,
    },
    Card: {
      borderRadius: '4px',
      color: surface,
      borderColor: border,
      titleTextColor: textPrimary,
      textColor: textSecondary,
    },
    Input: {
      borderRadius: '4px',
      color: input,
      colorFocus: input,
      border: `1px solid ${border}`,
      borderHover: `1px solid ${dark ? 'rgb(76 194 255 / 0.45)' : 'rgb(0 0 0 / 0.36)'}`,
      borderFocus: `1px solid ${brand}`,
      boxShadowFocus: `0 0 0 2px ${dark ? 'rgb(76 194 255 / 0.28)' : 'rgb(0 0 0 / 0.12)'}`,
      textColor: textPrimary,
      placeholderColor: textMuted,
    },
    Dialog: {
      borderRadius: '4px',
      color: surfaceRaised,
      titleTextColor: textPrimary,
      textColor: textSecondary,
    },
  }
})

onMounted(() => {
  void loadThemeMode()
  void loadPageAnimations()
})
</script>

<template>
  <n-config-provider
    :theme="naiveTheme"
    :theme-overrides="naiveThemeOverrides"
    :class="{ 'ds-page-animations-off': !pageAnimationsEnabled }"
  >
    <n-message-provider>
      <n-dialog-provider>
      <component :is="layoutComponent">
        <!-- ~ 路由页面渲染 -->
        <!-- * 说明：同工作区子导航使用纵向推页，其余路由使用失焦过渡。 -->
        <!-- * 交互：正文在固定的可视区内过渡，各页面拥有自己的滚动容器。 -->
        <!-- * 依赖：使用 RouterView 插槽中的路由决定缓存身份。 -->
        <!-- * 边界：工作区子页面按 path 各保留一个实例，其他页面沿用 meta.keepAlive 和 fullPath。 -->
        <RouterView v-slot="{ Component, route }">
          <div class="app-route-viewport" :data-page-animations="pageAnimationsEnabled ? 'on' : 'off'">
            <PageTransition :push-direction="pushDirection">
              <KeepAlive include="RoutePageFrame">
                <component
                  :is="findWorkspace(route) || route.meta.keepAlive === true ? RoutePageFrame : 'div'"
                  v-if="Component"
                  :key="findWorkspace(route) ? route.path : route.fullPath"
                  :ref="trackDisplayedRoute(route)"
                  class="app-route-page"
                >
                  <div class="app-route-scroll">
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

.app-route-page:is(.ds-page-push-up-leave-active, .ds-page-push-down-leave-active) {
  position: absolute;
  inset: 0;
}

// 连续导航时，先退出的页面由 Vue 完成卸载，视口只显示最近离开的页面。
.app-route-page[inert]:has(~ .app-route-page[inert]) {
  visibility: hidden;
}

@media (prefers-reduced-motion: no-preference) {
  // 蒙版以新页前缘为中心，随页面移动并在经过视口边缘时淡出。
  .app-route-page:is(.ds-page-push-up-enter-active, .ds-page-push-down-enter-active) {
    z-index: 1;
  }

  .app-route-viewport[data-page-animations='on']
  .app-route-page:is(.ds-page-push-up-enter-to, .ds-page-push-down-enter-to)::after {
    position: absolute;
    z-index: 1;
    inset-inline: 0;
    height: 56px;
    pointer-events: none;
    content: '';
    background: color-mix(in srgb, var(--ds-bg-shell) 12%, transparent);
    backdrop-filter: blur(8px);
    mask-image: linear-gradient(to bottom, transparent, #000 42%, #000 58%, transparent);
    animation: app-route-seam-mask var(--ds-page-push-duration) ease-in-out both;
  }

  .ds-page-push-up-enter-to::after {
    top: -28px;
  }

  .ds-page-push-down-enter-to::after {
    bottom: -28px;
  }
}

@keyframes app-route-seam-mask {
  0%, 100% { opacity: 0; }
  18%, 82% { opacity: 1; }
}
</style>

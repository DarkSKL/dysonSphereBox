<script setup lang="ts">
import {computed, onErrorCaptured, provide, ref, shallowRef} from 'vue'
import {CircleAlert, X} from '@lucide/vue'
import {officialPage} from '../../services/theme/official-page'
import {provideInstanceRoute} from '../../services/theme/instance-router'
import {usePortVariables} from '../../services/theme/port-variables'
import {contextViewKey, type ContextView} from '../../services/theme/port'
import type {HomeScene} from '../../services/theme/background'
import {themePortKey, themePartsKey, ownsKeysKey, homeSceneKey, type ThemeParts, type ThemePort} from '../../services/theme/port'
import {providePetDock} from '../../composables/layout/usePetDock'
import {byModule, pagePath} from '../../services/theme/catalog'
import {accountSessionKey, requestOpenAccountModal} from '../../services/system/account'

// =============== 每份业务实例只启动一次 ===============
// 说明：Teleports 保留原来的依赖注入、表单状态、确认流程和组件生命周期。
// 边界：只在正式使用时加载。社区内容按原工作区门禁挂载，失效时销毁，独立设计器不引用此入口。
const props = defineProps<{module: string; slug?: string; port: ThemePort; parts: ThemeParts; popup: boolean; ownsKeys: boolean; first?: HTMLElement; scene?: HomeScene}>()
const emit = defineEmits<{close: []; failed: [reason: string]}>()
const after = ref<HTMLElement>()
const host = ref<HTMLElement>()
usePortVariables(host, props)
const official = byModule.get(props.module)!
const output = computed(() => props.port(props.module + '.results'))
const destination = computed(() => output.value ?? after.value)
const context = shallowRef<ContextView>()
const expanded = computed(() => !!context.value || props.popup)
provide(contextViewKey, view => { context.value = view })
const failure = shallowRef('')
const access = computed(() => !props.module.startsWith('community.') || Boolean(accountSessionKey.value))
const view = officialPage(props.module)
provide(themePortKey, key => key === props.module + '.results' ? destination.value : props.port(key))
provide(themePartsKey, () => props.parts)
provide(ownsKeysKey, () => props.ownsKeys)
// 主控副本只使用自己的停靠上下文，不移动原有快捷栏的宠物或改动桌面宠物。
if (props.module === 'game.chat' || props.module === 'game.control') providePetDock()
if (props.module === 'game.home') provide(homeSceneKey, () => props.scene)
const achievement = props.parts.has('encyclopedia.achievements') || props.parts.has('encyclopedia.achievementFilter')
provideInstanceRoute(pagePath(props.module, props.slug) + (achievement ? '?category=achievement' : ''))
onErrorCaptured((err, _instance, info) => {
  if (/event handler/i.test(info)) return
  if (!failure.value) {
    console.error('主题控件载入失败', props.module, err)
    failure.value = official.label + '加载失败，可从顶部栏的「我的主题」恢复官方界面'
    emit('failed', failure.value)
  }
  return false
})
</script>

<template>
  <!-- ~ 未单独放置结果区的搜索框在浮层中复用同一实例 -->
  <section v-if="!output" class="theme-floating-results" :class="{'is-stowed': !expanded}" :inert="!expanded"
    :aria-label="official.label + '结果'">
    <header>{{ context?.title || official.label }}
      <button v-if="!context || context.back" type="button" aria-label="关闭结果"
        @click="context?.back ? context.back() : emit('close')"><X :size="16" /></button>
    </header>
    <div ref="after" class="floating-content" />
  </section>
  <Teleport v-if="!access || failure" :to="output || first || after || 'body'" :disabled="!output && !first && !after">
    <button v-if="!access" type="button" class="theme-gate" @click="requestOpenAccountModal()">
      登录后使用{{ official.label }}
    </button>
    <div v-else class="theme-gate" role="alert"><CircleAlert :size="16" />{{ failure }}</div>
  </Teleport>
  <Teleport v-else-if="destination" :to="destination">
    <div ref="host" class="theme-official" :data-business="module">
      <KeepAlive :max="1">
        <component :is="view" :key="module.startsWith('community.') ? accountSessionKey : module" />
      </KeepAlive>
    </div>
  </Teleport>
</template>

<style scoped lang="scss">
.theme-official, .floating-content {
  position: relative; box-sizing: border-box; width: 100%; height: 100%; min-width: 0; min-height: 0;
  --ds-page-padding-top: 12px; --ds-page-padding-bottom: 12px; --ds-page-padding-x: 12px;
}
.theme-official { overflow: auto; overscroll-behavior: contain; }
.theme-official[data-business="game.industry"] {
  container: industry-host / size;
}
@container industry-host (max-width: 800px) {
  .theme-official :deep(.industry-page) { overflow: auto; }
  .theme-official :deep(.workbench) { display: flex; flex: 1 0 auto; flex-direction: column; }
  .theme-official :deep(.controls) { max-height: 38cqh; border-right: 0; }
  .theme-official :deep(.visual-workspace) { min-height: 400px; }
  .theme-official :deep(.save-toolbar) { width: 100%; min-width: 0; flex-wrap: wrap; }
  .theme-official :deep(.directory-mode) { display: none; }
  .theme-official :deep(.save-select) { flex: 1; min-width: 0; }
}
.theme-official :deep(.encyclopedia-header:empty), .theme-official :deep(.mod-toolbar-actions:empty) { display: none; }
.theme-official :deep(.encyclopedia-header) { background: var(--ds-bg-panel); }
@container mod-market (max-width: 780px) {
  .theme-official :deep(.mod-grid) { grid-template-columns: repeat(auto-fill, minmax(min(176px, 100%), 1fr)); }
  .theme-official :deep(.mod-toolbar), .theme-official :deep(.mod-toolbar-actions) { flex-wrap: wrap; min-width: 0; }
  .theme-official :deep(.mod-toolbar-actions > .mod-search) { flex: 1 0 min(184px, 100%); min-width: 0; }
}
.theme-floating-results {
  position: absolute; z-index: 10000; inset: 14% 4% 4%; max-width: 1100px; margin-inline: auto;
  display: flex; flex-direction: column; background: var(--ds-bg-panel-elevated); color: var(--ds-text-primary);
  border: 1px solid var(--ds-border-default); border-radius: 5px; box-shadow: 0 12px 50px #0004;
  &.is-stowed { visibility: hidden; pointer-events: none; z-index: -1; overflow: hidden; }
  header { display: flex; justify-content: space-between; align-items: center; padding: 7px 14px; border-bottom: 1px solid var(--ds-border-subtle); }
  button { display: grid; place-items: center; width: 30px; height: 30px; cursor: pointer; }
}
.theme-gate { display: flex; align-items: center; gap: 8px; padding: 6px; font-size: 13px; color: var(--ds-text-secondary); }
</style>

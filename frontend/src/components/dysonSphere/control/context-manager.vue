<script setup lang="ts">
import {computed, ref} from 'vue'
import {useContextAccess} from '../../../composables/agent/useContextAccess'
import {contextError} from '../../../services/agent-context'
import ContextOptions from './context-options.vue'
import ContextLibrary from './context-library.vue'

// =============== 宿主开关与账号偏好 ===============
// 插件目录独立于资料授权。只有当前代次核验成功才挂载模型槽、学习样本和私有资料。
const {settings, busy, error, catalogError, catalog, readOnly, verified, identityNotice, generation, load, save, toggle} = useContextAccess()
const tabs = {engine: '记忆设置', learner: '主动学习', library: '资料管理', diagnostic: '使用诊断'}
const tab = ref<keyof typeof tabs>('engine')
const plugin = computed(() => catalog.value?.plugins?.find(item =>
  item.id === (tab.value === 'learner' ? 'learner' : 'contextengine')))

// 授权撤回时先卸载详情，禁止重新挂载资料列表造成失权重试环。
function revoked() {
  tab.value = 'engine'
  void load()
}
const pending = computed(() => settings.value?.accessMode === 'pending')
const main = computed(() => tab.value === 'engine' || tab.value === 'learner')
const warning = computed(() => {
  const issue = settings.value?.issue
  if (!issue || issue === 'ACCOUNT_PENDING' || issue === 'ACCOUNT_PASSWORD_REQUIRED') return ''
  return contextError(issue)
})
// 只展示已确认的公开通知，异常分支通过固定错误码映射，不透传网关文本。
const pendingHint = computed(() => {
  const preset = settings.value?.notice
  if (preset === '账号服务暂不可用，当前身份待验证。临时偏好不保存，验证后恢复账号设置。') {
    return '偏好只保留在内存中，当前不生效。验证后自动恢复账号设置。'
  }
  return '临时偏好不写入磁盘，当前不生效。验证恢复后会自动读取账号设置。'
})
const notice = computed(() => {
  if (settings.value?.issue === 'ACCOUNT_PASSWORD_REQUIRED') return contextError('ACCOUNT_PASSWORD_REQUIRED')
  if (pending.value) return '账号服务暂不可用，账号尚待验证。'
  if (settings.value?.accessMode === 'verified' || warning.value) return ''
  if (identityNotice.value) return identityNotice.value
  if (settings.value?.accessMode === 'local') return '匿名工作区 · 偏好只在本次运行中保留，登录后不带入账号。'
  if (settings.value?.readOnly && !warning.value) return '当前只有只读权限。'
  return ''
})
</script>

<template>
  <!-- ~ 目录与配置分别报告状态。未核验时不挂载任何私有数据面板。 -->
  <section class="context-panel">
    <div class="tools">
      <n-button v-for="(label, id) in tabs" :key="id" size="small" :type="id === tab ? 'primary' : 'default'"
        :aria-pressed="id === tab" @click="tab = id">{{ label }}</n-button>
    </div>
    <div v-if="main || !verified || catalogError" class="row">
      <h3>{{ main ? (tab === 'engine' ? '上下文引擎' : '主动学习') : tabs[tab] }}</h3>
      <n-button text :disabled="busy" @click="load">{{ error || catalogError || warning ? '重试' : '刷新' }}</n-button>
      <n-switch v-if="main && plugin" :value="plugin?.enabled ?? false" :disabled="busy || !plugin"
        :aria-label="tab === 'engine' ? '上下文引擎' : '主动学习'" @update:value="plugin && toggle(plugin.id, $event)" />
    </div>
    <p v-if="main" class="owner">总开关由宿主管理。实际可用功能取决于身份和权限。</p>
    <p v-if="main && !plugin && !busy && !catalogError" role="status">此插件当前未挂载，请刷新插件目录。</p>
    <p v-if="catalogError" role="alert">{{ catalogError }}</p>
    <p v-if="error || warning" role="alert">{{ error || warning }}</p>
    <div v-if="notice" class="notice" role="status">
      <strong>{{ notice }}</strong>
      <p v-if="pending">{{ pendingHint }}</p>
    </div>
    <p v-if="busy && !settings" role="status">正在核对设置…</p>
    <template v-else-if="settings">
      <ContextOptions v-if="tab === 'engine' || (tab === 'learner' && verified)" :key="generation + tab"
        :settings="settings" :learning="tab === 'learner'" :busy="busy || readOnly || (!plugin && !pending)" :available="!!plugin"
        @save="save" @refresh="load" @revoked="revoked" />
      <ContextLibrary v-else-if="verified && tab !== 'learner'" :key="generation + tab" :diagnostic="tab === 'diagnostic'"
        :knowledge="!!settings.features.longMemory?.effective" :experience="!!settings.features.experiences?.effective"
        :enabled="!!catalog?.plugins?.some(item => item.id === 'contextengine' && item.enabled)" @revoked="revoked" />
      <p v-else>完成账号验证后才能查看{{ tab === 'learner' ? '独立学习模型、额度和样本' : tab === 'diagnostic' ? '请求用量和诊断记录' : '已保存的知识、经验与记忆' }}。</p>
    </template>
  </section>
</template>

<style lang="scss" scoped>
.context-panel {
  margin-top: 12px;
  container-type: inline-size;
  font-size: 13px;
  overflow-wrap: anywhere;
  > .tools { margin-bottom: 4px; }
  .notice { margin: 12px 0; padding: 10px 12px; background: var(--ds-bg-panel); border-left: 3px solid var(--ds-brand); }
  .notice p { margin-bottom: 0; }
  .notice strong { color: var(--ds-text-primary); font-size: 13px; }
  .owner { margin-top: 8px; }
  :deep(.row), :deep(.tools) { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
  :deep(.row) { padding: 12px 0; border-bottom: 1px solid var(--ds-border-subtle); }
  :deep(.copy), h3 { flex: 1; min-width: 90px; }
  > .tools { gap: 6px; }
  @container (max-width: 360px) {
    > .tools { display: grid; grid-template-columns: 1fr 1fr; }
  }
  :deep(h3) { font-size: 15px; margin: 0; }
  :deep(p) { color: var(--ds-text-secondary); line-height: 1.65; margin: 4px 0; font-size: 12px; }
  :deep([role=alert]) { color: var(--ds-error); }
  :deep(pre) { white-space: pre-wrap; overflow-wrap: anywhere; font-size: 12px; padding: 12px; background: var(--ds-bg-panel); }
}
</style>

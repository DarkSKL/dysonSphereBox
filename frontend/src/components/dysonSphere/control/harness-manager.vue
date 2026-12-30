<script setup lang="ts">
import {computed, onMounted, ref} from 'vue'
import {ChevronRight, Search} from '@lucide/vue'
import {useMessage} from 'naive-ui'
import {useControlChat} from '../../../composables/useControlChat'
import {control} from '../../../services/agent-control'
import {parseAgentError} from '../../../services/agent'

// =============== 分层能力设置 ===============
// 说明：插件、分组、单项保留各自的开关。不可用状态还取决于权限、依赖与真实连接。
defineEmits<{permissions: []}>()
const {game, chat} = useControlChat()
const {harness} = game
const message = useMessage()
const keyword = ref('')
const pending = ref('')
const expanded = ref(new Set<string>())
const plugins = computed(() => {
  const view = harness.value
  if (!view) return []
  const search = keyword.value.toLowerCase().trim()
  return (view.plugins ?? []).map(plugin => {
    const matchesPlugin = (plugin.name + plugin.description + plugin.id).toLowerCase().includes(search)
    const groups = (view.groups ?? []).filter(group => group.pluginId === plugin.id).map(group => {
      const matchesGroup = matchesPlugin || (group.name + group.id).toLowerCase().includes(search)
      const items = (view.capabilities ?? []).filter(c => c.pluginId === plugin.id && c.group === group.id
        && (matchesGroup || (c.displayName + c.name + c.toolName).toLowerCase().includes(search)))
      return {...group, items}
    }).filter(group => group.items.length)
    return {...plugin, matchesPlugin, groups}
  }).filter(plugin => plugin.matchesPlugin || plugin.groups.length)
})
function expand(id: string) {
  if (expanded.value.has(id)) expanded.value.delete(id)
  else expanded.value.add(id)
}
async function toggle(kind: 'plugin' | 'group' | 'tool', id: string, value: boolean) {
  if (pending.value) return
  pending.value = id
  try {
    const set = {plugin: control.SetPluginEnabled, group: control.SetToolGroupEnabled, tool: control.SetCapabilityEnabled}[kind]
    game.acceptHarness(await set(id, value))
    await chat.refreshTools()
  } catch (error) { message.error(parseAgentError(error)); await game.refreshHarness() }
  finally { pending.value = '' }
}
onMounted(game.refreshHarness)
</script>

<template>
  <!-- ~ 真实注册表分组展示，折叠时不挂载单能力行 -->
  <section class="registry">
    <div class="line">
      <n-input v-model:value="keyword" clearable placeholder="搜索插件、分组或能力" aria-label="搜索工具">
        <template #prefix><Search :size="15" /></template>
      </n-input>
      <n-button @click="$emit('permissions')">配置权限</n-button>
    </div>
    <p v-if="harness" class="counts">可用 {{ harness.availableCount }} 项，已启用 {{ harness.capabilityCount }} 项 · 目录版本 {{ harness.registryVersion }}</p>
    <p v-if="!plugins.length">没有匹配的工具</p>
    <section v-for="plugin in plugins" :key="plugin.id" class="plugin">
      <div class="line">
        <div class="title"><strong>{{ plugin.name }}</strong><p>{{ plugin.description }}</p></div>
        <n-switch :value="plugin.enabled" :disabled="!!pending" :loading="pending === plugin.id" :aria-label="plugin.name"
          @update:value="toggle('plugin', plugin.id, $event)" />
      </div>
      <p v-if="plugin.id === 'gamebridge' && !plugin.groups.length && plugin.enabled" class="empty">连接游戏后，已注册的能力会自动出现在这里。</p>
      <div v-for="group in plugin.groups" :key="group.id" class="group">
        <div class="line">
          <button type="button" :aria-expanded="expanded.has(group.id) || !!keyword" @click="expand(group.id)">
            <ChevronRight :size="14" />{{ group.name || group.id }} <span>{{ group.id }}</span><small>{{ group.items.length }}</small>
          </button>
          <n-switch size="small" :value="group.enabled" :disabled="!!pending || !plugin.enabled" :aria-label="'分组 ' + group.id"
            @update:value="toggle('group', group.id, $event)" />
        </div>
        <template v-if="expanded.has(group.id) || keyword">
          <div v-for="item in group.items" :key="item.name" class="line item">
            <div class="title">{{ item.displayName }}<p v-if="item.displayName !== item.name">{{ item.name }}</p></div>
            <small v-if="item.enabled && !item.available">受限</small>
            <n-switch size="small" :value="item.enabled" :disabled="!!pending || !plugin.enabled || !group.enabled"
              :aria-label="'能力 ' + item.name" @update:value="toggle('tool', item.name, $event)" />
          </div>
        </template>
      </div>
    </section>
  </section>
</template>

<style scoped lang="scss">
.registry { font-size: 13px; margin-top: 14px; }
.line :deep(.n-button) { flex: none; padding-inline: 12px; }
.line, button { display: flex; align-items: center; gap: 10px; }
.line { justify-content: space-between; min-height: 35px; }
.title { min-width: 0; overflow-wrap: anywhere; }
.title strong { font-size: 14px; }
.plugin { padding: 14px 0; border-top: 1px solid var(--ds-border-default); }
p, small, span { color: var(--ds-text-muted); font-size: 12px; margin: 3px 0 0; line-height: 1.55; }
.counts { margin: 10px 0; }
.empty, .group { padding-left: 14px; margin-top: 6px; }
button { background: none; border: none; color: var(--ds-text-primary); padding: 4px 0; cursor: pointer; overflow-wrap: anywhere; text-align: left; }
button[aria-expanded="true"] svg { transform: rotate(90deg); }
.item { padding: 6px 0 6px 22px; border-top: 1px solid var(--ds-border-subtle); }
.item small { margin-left: auto; color: var(--ds-warning); white-space: nowrap; }
</style>

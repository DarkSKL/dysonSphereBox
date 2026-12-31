<script setup lang="ts">
import {computed, onMounted, ref, watch} from 'vue'
import {ChevronDown, LockKeyhole, Search, ShieldAlert} from '@lucide/vue'
import {useMessage} from 'naive-ui'
import {useControlChat} from '../../../composables/useControlChat'
import {control} from '../../../services/agent-control'
import {parseAgentError} from '../../../services/agent'

// =============== 分层能力设置 ===============
// 说明：工具按分组和单项管理，球体陪伴独立切换。可执行性仍取决于权限、依赖与真实连接。
defineEmits<{permissions: []}>()
const {game, chat} = useControlChat()
const {harness} = game
const message = useMessage()
const keyword = ref('')
const search = computed(() => keyword.value.trim().toLowerCase())
const pending = ref('')
const expanded = ref(new Set<string>())
const collapsedMatches = ref(new Set<string>())

// =============== 目录风险与筛选 ===============
// 风险只用于展示，与权限、连接和开关独立。缺失或未知等级不能归入只读。
const unknownRisk = {id: 'unknown', label: '未分级', color: 'var(--ds-text-secondary)', hint: '未提供可识别的风险等级'}
const riskLevels = [
  {id: 'readonly', label: '只读', color: 'var(--ds-brand)', hint: '只读工具、游戏查询与订阅'},
  {id: 'low', label: '低风险', color: 'var(--ds-success)', hint: '会话规划调度或低风险游戏动作'},
  {id: 'medium', label: '中风险', color: 'var(--ds-warning)', hint: '普通写入或中风险游戏动作'},
  // 含未分级动作的组不能误标为只读或普通操作，已知的高风险与禁忌仍优先提示。
  unknownRisk,
  {id: 'high', label: '高风险', color: 'var(--ds-error)', hint: '破坏性操作或高风险游戏动作'},
  {id: 'forbidden', label: '禁忌', color: 'var(--ds-error)', hint: '仅禁忌权限档允许的游戏能力'},
]
const capabilities = computed(() => (harness.value?.capabilities ?? []).map(item => ({
  ...item,
  risk: riskLevels.find(level => level.id === item.riskLevel) ?? unknownRisk,
  restricted: item.enabled && !item.available,
})))
const legend = computed(() => riskLevels.filter(level =>
  level !== unknownRisk || capabilities.value.some(item => item.risk === unknownRisk)))

// 搜索默认展开命中工具，临时收起不改变清空搜索后的展开状态。
watch(search, () => collapsedMatches.value.clear())
const plugins = computed(() => {
  const view = harness.value
  if (!view) return []
  const query = search.value
  return (view.plugins ?? []).map(plugin => {
    const matchesPlugin = (plugin.name + plugin.description + plugin.id).toLowerCase().includes(query)
    const groups = (view.groups ?? []).filter(group => group.pluginId === plugin.id).map(group => {
      const matchesGroup = matchesPlugin || (group.name + group.id).toLowerCase().includes(query)
      // 整组开关作用于全部工具，按过滤前的目录汇总，搜索和单项停用均不降低提示等级。
      const all = capabilities.value.filter(c => c.pluginId === plugin.id && c.group === group.id)
      const risk = riskLevels.findLast(level => all.some(item => item.risk === level)) ?? unknownRisk
      const items = matchesGroup ? all : all.filter(c => (c.displayName + c.name + c.toolName).toLowerCase().includes(query))
      return {...group, name: group.name || group.id, items, risk}
    }).filter(group => group.items.length)
    const open = query ? !collapsedMatches.value.has(plugin.id) : expanded.value.has(plugin.id)
    const managedByTags = ['box', 'gamebridge', 'coordinator'].includes(plugin.id)
    return {...plugin, matchesPlugin, groups, open, managedByTags}
  }).filter(plugin => plugin.matchesPlugin || plugin.groups.length)
})

// =============== 标签交互 ===============
// 展开只改变当前视图，分组与单项开关分别提交，关闭上级时保留下级选择。
function toggleTools(id: string): void {
  const ids = search.value ? collapsedMatches.value : expanded.value
  if (ids.has(id)) ids.delete(id)
  else ids.add(id)
}

// 串行提交开关，以后端返回的完整目录刷新两处视图，失败时重新读取。
async function toggle(kind: 'plugin' | 'group' | 'tool', id: string, value: boolean): Promise<void> {
  if (pending.value) return
  pending.value = kind + ':' + id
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
  <!-- ~ 工具目录 -->
  <!-- * 说明：按插件展示实时目录，区分已启用和实际可用的数量。 -->
  <!-- * 交互：搜索插件、分组或工具，也可前往权限页调整授权。 -->
  <!-- * 依赖：主控共享的 harness 快照。 -->
  <!-- * 边界：游戏桥尚未连接时保留连接提示。 -->
  <section class="registry">
    <div class="line">
      <n-input v-model:value="keyword" clearable placeholder="搜索插件、分组或工具" aria-label="搜索工具">
        <template #prefix><Search :size="15" /></template>
      </n-input>
      <n-button @click="$emit('permissions')">配置权限</n-button>
    </div>
    <div v-if="harness" class="summary flex flex-wrap items-center justify-between gap-2">
      <span>可用 {{ harness.availableCount }} 项，已启用 {{ harness.capabilityCount }} 项 · 目录版本 {{ harness.registryVersion }}</span>
      <div class="flex flex-wrap items-center gap-x-3 gap-y-1" role="group" aria-label="风险等级">
        <span v-for="risk in legend" :key="risk.id" class="risk-key inline-flex items-center gap-1"
          :style="{'--risk-color': risk.color}" :title="risk.hint">
          <ShieldAlert v-if="risk.id === 'forbidden'" :size="13" aria-hidden="true" />
          <i v-else class="size-2 rounded-sm" aria-hidden="true" />{{ risk.label }}
        </span>
      </div>
    </div>
    <p v-if="!plugins.length">没有匹配的工具</p>
    <section v-for="plugin in plugins" :key="plugin.id" class="plugin">
      <div class="line">
        <div class="title flex-1">
          <strong>{{ plugin.name }}</strong>
          <p>{{ plugin.description }}</p>
          <!-- 旧配置可能已停用整个插件，仅在此时提供恢复入口，不自动改写开关。 -->
          <p v-if="plugin.managedByTags && !plugin.enabled">
            插件已关闭
            <n-button text type="primary" size="tiny" :disabled="!!pending" :aria-label="'重新启用' + plugin.name"
              @click="toggle('plugin', plugin.id, true)">重新启用</n-button>
          </p>
        </div>
        <button v-if="plugin.groups.length" type="button" class="expand" :aria-expanded="plugin.open"
          :aria-label="(plugin.open ? '收起工具' : '展开工具') + ' · ' + plugin.name" @click="toggleTools(plugin.id)">
          {{ plugin.open ? '收起工具' : '展开工具' }}<ChevronDown :size="14" aria-hidden="true" />
        </button>
        <n-switch v-if="!plugin.managedByTags" :value="plugin.enabled" :disabled="!!pending"
          :loading="pending === 'plugin:' + plugin.id" :aria-label="plugin.name"
          @update:value="toggle('plugin', plugin.id, $event)" />
      </div>
      <p v-if="plugin.id === 'gamebridge' && !plugin.groups.length && plugin.enabled" class="empty">连接游戏后，已注册的能力会自动出现在这里。</p>
      <!-- ~ 分组与单项标签 -->
      <!-- * 说明：底色表示本级开关已启用，锁形图标表示实际执行受限。 -->
      <!-- * 交互：点击标签直接切换开关，展开后按分组展示单项。 -->
      <!-- * 依赖：分组使用目录 ID，单项使用能力全名，搜索时分组开关仍作用于整组。 -->
      <!-- * 边界：上级关闭时只允许查看下级，折叠后不挂载单项。 -->
      <div v-if="plugin.groups.length" class="groups mt-3" :class="{'show-tools': plugin.open}" :aria-busy="!!pending">
        <section v-for="group in plugin.groups" :key="group.id" class="tool-group">
          <div class="group-heading">
            <button type="button" class="toggle" :aria-pressed="group.enabled" :style="{'--risk-color': group.risk.color}"
              :aria-label="'分组 ' + group.name + ' · ' + group.risk.label" :disabled="!plugin.enabled" :aria-disabled="!!pending || !plugin.enabled"
              :title="group.id + ' · 共 ' + group.count + ' 项 · ' + group.risk.label + ' · ' + (group.enabled ? '已启用' : '已关闭')"
              @click="toggle('group', group.id, !group.enabled)">
              <ShieldAlert v-if="group.risk.id === 'forbidden'" class="shrink-0" :size="14" aria-hidden="true" />
              {{ group.name }}
            </button>
            <p v-if="plugin.open">
              <template v-if="group.items.length < group.count">匹配 {{ group.items.length }} / </template>{{ group.count }} 项
              <span v-if="!plugin.enabled || !group.enabled"> · {{ !plugin.enabled ? '插件' : '分组' }}已关闭</span>
            </p>
          </div>
          <div v-if="plugin.open" class="tools" role="group" :aria-label="group.name">
            <button v-for="item in group.items" :key="item.name" type="button" class="toggle tool"
              :aria-pressed="item.enabled" :style="{'--risk-color': item.risk.color}"
              :title="item.name + ' · ' + item.risk.label + (item.restricted ? ' · 受限' : '')"
              :disabled="!plugin.enabled || !group.enabled" :aria-disabled="!!pending || !plugin.enabled || !group.enabled"
              @click="toggle('tool', item.name, !item.enabled)">
              <ShieldAlert v-if="item.risk.id === 'forbidden'" class="shrink-0" :size="13" aria-hidden="true" />
              <span :class="{'font-mono': !item.displayName || item.displayName === item.name}">{{ item.displayName || item.name }}</span>
              <span class="sr-only">{{ item.risk.label }}</span>
              <LockKeyhole v-if="plugin.enabled && group.enabled && item.restricted"
                class="shrink-0" :size="12" role="img" aria-label="受限" />
            </button>
          </div>
        </section>
      </div>
    </section>
  </section>
</template>

<style scoped lang="scss">
.registry { font-size: 13px; margin-top: 14px; }
.line :deep(.n-button) { flex: none; padding-inline: 12px; }
.line { display: flex; align-items: center; justify-content: space-between; gap: 10px; min-height: 35px; }
.title { min-width: 0; overflow-wrap: anywhere; }
.title strong { font-size: 14px; }
.plugin { padding: 14px 0; border-top: 1px solid var(--ds-border-default); }
p { color: var(--ds-text-muted); font-size: 12px; margin: 3px 0 0; line-height: 1.55; }
.summary { margin: 10px 0; color: var(--ds-text-muted); font-size: 12px; }
.risk-key { color: var(--ds-text-secondary); }
.risk-key i { background: var(--risk-color); }
.risk-key svg { color: var(--risk-color); }
.empty { margin-top: 6px; }

.expand {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 4px;
  color: var(--ds-text-secondary);
  font-size: 12px;
  white-space: nowrap;
  cursor: pointer;
  &:hover { color: var(--ds-brand); }
  &[aria-expanded="true"] svg { transform: rotate(180deg); }
}

.groups, .tools {
  display: flex;
  flex-wrap: wrap;
  align-items: flex-start;
  gap: 10px 12px;
}
.tool-group, .group-heading { min-width: 0; max-width: 100%; }
.show-tools {
  display: block;
  .tool-group {
    display: grid;
    grid-template-columns: 136px minmax(0, 1fr);
    gap: 12px;
    & + .tool-group {
      margin-top: 14px;
      padding-top: 14px;
      border-top: 1px solid var(--ds-border-subtle);
    }
  }
  .group-heading p { margin: 4px 0 0 7px; }
}
.tools { gap: 8px; }
.toggle {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  max-width: 100%;
  min-height: 28px;
  padding: 4px 7px;
  border-radius: 3px;
  color: var(--ds-text-secondary);
  font-size: 14px;
  line-height: 20px;
  overflow-wrap: anywhere;
  text-align: left;
  cursor: pointer;

  &[aria-pressed="true"] {
    color: color-mix(in srgb, var(--risk-color) 75%, var(--ds-text-primary));
    background: color-mix(in srgb, var(--risk-color) 15%, transparent);
  }
  &[aria-disabled="false"]:hover { background: var(--ds-hover-bg); }
  &[aria-disabled="false"][aria-pressed="true"]:hover {
    background: color-mix(in srgb, var(--risk-color) 24%, transparent);
  }
  &:disabled { opacity: 0.5; cursor: not-allowed; }
  &[aria-disabled="true"]:enabled { cursor: progress; }
}
.tool { font-size: 13px; }
.tool .font-mono { font-size: 12px; }

@media (max-width: 780px) {
  .show-tools .tool-group { grid-template-columns: minmax(0, 1fr); gap: 8px; }
  .group-heading { display: flex; align-items: center; }
  .show-tools .group-heading p { margin-top: 0; }
}
</style>

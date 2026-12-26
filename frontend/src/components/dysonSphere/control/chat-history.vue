<script setup lang="ts">
import {computed, h, ref, watch} from 'vue'
import {Blocks, MessageSquare, PanelLeftClose, Pin, Search, Settings, SquarePen} from '@lucide/vue'
import {useControlChat} from '../../../composables/useControlChat'
import ChatActions from './chat-actions.vue'
import {examples, type ExampleKey} from './examples'

const {current, sessions, storageFailed, conversation} = useControlChat()

// =============== 历史记录筛选 ===============
// 说明：置顶组和最近组沿用打开顺序，同时匹配标题、用户提问与回答。
defineProps<{busy: boolean}>()
const emit = defineEmits<{select: [id: string]; close: []; create: []; settings: []; tool: [key: ExampleKey]}>()
const query = ref('')
// 仅在搜索正文时读取历史，查询变化后停止读取。
const hits = ref(new Set<string>())
watch([query, sessions], ([value, items], _, onCleanup) => {
  const term = value.trim().toLowerCase()
  hits.value = new Set()
  if (!term) return
  let canceled = false
  const timer = window.setTimeout(async () => {
    for (const item of items) {
      if (canceled) return
      if (item.title.toLowerCase().includes(term)) continue
      try {
        const text = await conversation(item.id)
        if (!canceled && text.toLowerCase().includes(term)) hits.value.add(item.id)
      } catch { /* 列表刷新前会话可能已被删除。 */ }
    }
  }, 250)
  onCleanup(() => { canceled = true; window.clearTimeout(timer) })
})
const groups = computed(() => {
  const term = query.value.trim().toLowerCase()
  const matches = sessions.value.filter(item => !term || item.title.toLowerCase().includes(term) ||
    hits.value.has(item.id))
  return [
    {label: '置顶', items: matches.filter(item => item.pinned)},
    {label: '最近会话', items: matches.filter(item => !item.pinned)},
  ].filter(group => group.items.length)
})
const tools = Object.entries(examples).map(([key, item]) => ({
  key, label: item.label, icon: () => h(item.icon, {size: 16}),
}))

// 下拉菜单返回通用键，只有已注册的示例才交给输入栏。
function selectTool(key: string): void {
  if (Object.prototype.hasOwnProperty.call(examples, key)) emit('tool', key as ExampleKey)
}
</script>

<template>
  <!-- ~ 历史会话栏 -->
  <!-- * 说明：在固定栏和窄屏抽屉内共用，只有记录区域滚动 -->
  <!-- * 交互：搜索、切换会话或新建空白会话 -->
  <!-- * 依赖：本机会话仓库，外层负责折叠和导航 -->
  <!-- * 边界：搜索无结果时保留工具与设置入口 -->
  <aside class="history" aria-label="历史会话">
    <div class="flex items-center justify-between px-1">
      <strong>历史会话</strong>
      <button title="收起历史会话" aria-label="收起历史会话" @click="$emit('close')"><PanelLeftClose :size="17" /></button>
    </div>
    <button class="create" @click="$emit('create')"><SquarePen :size="16" />新对话</button>
    <n-input v-model:value="query" clearable placeholder="搜索会话" :input-props="{'aria-label': '搜索会话'}">
      <template #prefix><Search :size="15" /></template>
    </n-input>
    <nav class="min-h-0 flex-1 overflow-y-auto">
      <section v-for="group in groups" :key="group.label">
        <h3>{{ group.label }}</h3>
        <div v-for="item in group.items" :key="item.id" class="row">
          <button class="item" :title="item.title" :aria-current="item.id === current?.id ? 'page' : undefined"
            @click="$emit('select', item.id)">
            <component :is="item.pinned ? Pin : MessageSquare" class="shrink-0" :size="15" />
            <span class="truncate">{{ item.title }}</span>
          </button>
          <ChatActions row :item="item" :busy="busy && item.id === current?.id" />
        </div>
      </section>
      <p v-if="!groups.length" class="text-center text-sm mt-6">没有匹配的会话</p>
    </nav>
    <!-- ~ 常用操作 -->
    <!-- * 说明：固定在列表底部，工具选择与输入栏联动 -->
    <!-- * 交互：选择工具只填入草稿，由用户确认发送 -->
    <!-- * 依赖：本地示例和统一设置面板 -->
    <!-- * 边界：本地存储不可用时提示保留当前运行期间的记录 -->
    <div class="bottom">
      <p v-if="storageFailed" role="alert">本机保存失败，当前更改仅在本次运行中有效。</p>
      <n-dropdown trigger="click" placement="top-start" :options="tools" @select="selectTool">
        <button><Blocks :size="16" />工具</button>
      </n-dropdown>
      <button @click="$emit('settings')"><Settings :size="16" />AI 设置</button>
    </div>
  </aside>
</template>

<style scoped lang="scss">
.history {
  height: 100%; display: flex; flex-direction: column; gap: 10px;
  padding: 12px; color: var(--ds-text-primary); background: var(--ds-bg-sidebar);
  border-right: 1px solid var(--ds-border-subtle);
}
button {
  display: flex; align-items: center; gap: 10px; min-height: 36px; padding: 7px 9px;
  color: var(--ds-text-secondary); border-radius: 4px; font-size: 14px;
}
.row { display: flex; align-items: center; border-radius: 4px; }
.row:has([aria-current]) { background: var(--ds-active-bg); }
.item { flex: 1; min-width: 0; }
.bottom button { width: 100%; }
.create { border: 1px solid var(--ds-border-default); color: var(--ds-text-primary); }
button:hover { color: var(--ds-text-primary); background: var(--ds-active-bg); }
button[aria-current] { font-weight: 600; color: var(--ds-text-primary); }
h3 { margin: 12px 9px 6px; font-size: 12px; color: var(--ds-text-muted); }
.bottom { padding-top: 8px; border-top: 1px solid var(--ds-border-subtle); }
.bottom p { font-size: 12px; color: var(--ds-error); }
</style>

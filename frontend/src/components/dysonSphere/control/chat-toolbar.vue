<script setup lang="ts">
import {onDeactivated, ref} from 'vue'
import {ArrowLeft, PanelLeftOpen, Settings, SquarePen} from '@lucide/vue'
import {useChatView} from '../../../composables/useControlChat'
import {useThemeParts} from '../../../services/theme/port'
import ChatActions from './chat-actions.vue'

// =============== 会话工具栏 ===============
// 说明：侧栏和顶部齿轮共用一个设置面板，切换路由时关闭。
defineProps<{expanded: boolean; busy: boolean}>()
defineEmits<{back: []; create: []; expand: []}>()
const {current, preferences, saveChats} = useChatView()
const parts = useThemeParts()
const visible = ref(false)
function settings(): void {
  visible.value = true
}
defineExpose({settings})
onDeactivated(() => { visible.value = false })
</script>

<template>
  <!-- ~ 会话工具栏 -->
  <!-- * 说明：左侧负责导航，右侧区分当前会话操作与通用设置 -->
  <!-- * 交互：列表收起时仍可新建、展开或直接进入设置 -->
  <!-- * 依赖：当前会话与侧栏展开状态 -->
  <!-- * 边界：标题过长时截断，悬停查看全文 -->
  <header>
    <div class="flex items-center">
      <button v-if="!expanded || parts().has('game.chat.expand')" title="展开历史会话" aria-label="展开历史会话" @click="$emit('expand')"><PanelLeftOpen :size="18" /></button>
      <button title="返回主控" aria-label="返回主控" @click="$emit('back')"><ArrowLeft :size="16" /><span>主控</span></button>
    </div>
    <h2 class="truncate text-center text-base font-semibold" :title="current?.title">{{ current?.title }}</h2>
    <div class="flex items-center justify-end">
      <button v-if="!expanded || parts().has('game.chat.create')" title="新对话" aria-label="新对话" @click="$emit('create')"><SquarePen :size="17" /></button>
      <ChatActions v-if="current" :item="current" :busy="busy" />
      <button title="AI 设置" aria-label="AI 设置" @click="settings"><Settings :size="17" /></button>
    </div>
  </header>
  <!-- ~ AI 设置 -->
  <!-- * 说明：展示当前可用的演示偏好 -->
  <!-- * 交互：开关即时保存 -->
  <!-- * 依赖：本地会话仓库 -->
  <!-- * 边界：仅控制展示，不发起模型请求 -->
  <n-modal v-model:show="visible" preset="card" style="width: min(420px, 92vw)" title="AI 设置" :bordered="false">
    <div class="flex flex-col gap-5">
      <label class="flex justify-between">分段显示模拟回复<n-switch v-model:value="preferences.stream" @update:value="saveChats" /></label>
      <label class="flex justify-between">显示工具调用记录<n-switch v-model:value="preferences.toolLog" @update:value="saveChats" /></label>
      <p class="hint">当前为演示模式。会话和设置仅保存在本机，访客共用访客记录。</p>
    </div>
  </n-modal>
</template>

<style scoped lang="scss">
header {
  display: grid; grid-template-columns: minmax(102px, 1fr) minmax(0, auto) minmax(102px, 1fr);
  align-items: center; gap: 8px; padding: 11px 14px;
  border-bottom: 1px solid var(--ds-border-subtle);
}
button {
  display: flex; align-items: center; justify-content: center; gap: 5px; min-width: 34px;
  height: 34px; padding-inline: 7px; color: var(--ds-text-secondary); border-radius: 4px;
}
button:hover, button[aria-expanded=true] { color: var(--ds-text-primary); background: var(--ds-active-bg); }
.hint { color: var(--ds-text-secondary); font-size: 13px; }
@container (max-width: 480px) {
  header { padding: 6px; gap: 2px; }
  button span { display: none; }
  h2 { font-size: 14px; }
}
</style>

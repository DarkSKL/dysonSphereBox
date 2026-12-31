<script setup lang="ts">
import {computed, h, onDeactivated, ref, watch} from 'vue'
import {useMessage} from 'naive-ui'
import {Copy, Ellipsis, Pencil, Pin, PinOff, Trash2} from '@lucide/vue'
import {useControlChat, type Session} from '../../../composables/useControlChat'

const {removeChat, updateLabel, conversation} = useControlChat()

// =============== 单条会话操作 ===============
// 说明：顶部和历史行共用明确的操作对象；管理其他会话不切换当前消息或草稿。
const props = defineProps<{item: Session; busy: boolean; row?: boolean}>()
const message = useMessage()
const panel = ref<'rename' | 'delete'>()
const menu = ref(false)
const name = ref('')
const options = computed(() => [
  {key: 'rename', label: '重命名', icon: () => h(Pencil, {size: 16})},
  {key: 'pin', label: props.item?.pinned ? '取消置顶' : '置顶会话', icon: () => h(props.item?.pinned ? PinOff : Pin, {size: 16})},
  {key: 'copy', label: '复制完整对话', disabled: props.busy || !props.item.messageCount || props.item.running, icon: () => h(Copy, {size: 16})},
  {key: 'divider', type: 'divider' as const},
  {key: 'delete', label: '删除会话', disabled: props.item.running, icon: () => h(Trash2, {size: 16})},
])

function close(): void {
  panel.value = undefined
  menu.value = false
}
watch(() => props.item.id, close)
onDeactivated(close)

// 回复完成后才允许复制，避免复制尚未显示的回复。
async function act(key: string): Promise<void> {
  const item = props.item
  if (!item) return
  if (key === 'rename' || key === 'delete') {
    name.value = item.title
    panel.value = key
  } else if (key === 'pin') {
    updateLabel(item.id, {pinned: !item.pinned})
    message.success(!item.pinned ? '会话已置顶' : '已取消置顶')
  } else if (key === 'copy') {
    try {
      await navigator.clipboard.writeText(await conversation(item.id))
      message.success('已复制完整对话')
    } catch {
      message.error('读取会话或写入剪贴板失败')
    }
  }
}

// 只有明确确认才删除，空标题不能覆盖原名。
function confirm(): void {
  if (!props.item) return
  if (panel.value === 'delete') removeChat(props.item.id)
  if (panel.value === 'rename' && name.value.trim()) {
    updateLabel(props.item.id, {title: name.value.trim()})
  }
  close()
}
</script>

<template>
  <!-- ~ 会话菜单 -->
  <!-- * 说明：管理传入的单条会话 -->
  <!-- * 交互：置顶、复制、重命名和删除，删除需要二次确认 -->
  <!-- * 依赖：会话对象及其回复状态 -->
  <!-- * 边界：没有完整内容时不允许复制 -->
  <n-dropdown v-model:show="menu" trigger="click" placement="bottom-end" :options="options" @select="act">
    <button class="chat-menu-trigger" title="会话操作" :aria-label="row ? '会话设置：' + item.title : '会话操作'" @click.stop aria-haspopup="menu" :aria-expanded="menu"><Ellipsis :size="17" /></button>
  </n-dropdown>
  <n-modal :show="!!panel" preset="card" style="width: min(420px, 92vw)"
    :title="panel === 'rename' ? '重命名会话' : '删除会话'"
    :bordered="false" @update:show="!$event && close()">
      <n-input v-if="panel === 'rename'" v-model:value="name" maxlength="60" show-count placeholder="会话名称"
        @keydown.enter="!$event.isComposing && name.trim() && confirm()" />
      <p v-else class="break-words">确定删除「{{ item.title }}」？删除后无法恢复。</p>
      <div class="flex justify-end gap-2 mt-5">
        <n-button @click="close">取消</n-button>
        <n-button v-if="panel === 'delete'" type="error" @click="confirm">确认删除</n-button>
        <n-button v-else type="primary" :disabled="!name.trim()" @click="confirm">保存</n-button>
      </div>
  </n-modal>
</template>

<style scoped lang="scss">
.chat-menu-trigger {
  display: grid;
  place-items: center;
  flex: none;
  width: 32px;
  height: 32px;
  border: 1px solid transparent;
  background: transparent;
  color: var(--ds-text-secondary);
  border-radius: 5px;
  cursor: pointer;
  transition: background-color 140ms ease-out, color 140ms ease-out, transform 100ms ease-out;
}
.chat-menu-trigger:hover, .chat-menu-trigger[aria-expanded=true] { background: var(--ds-active-bg); color: var(--ds-text-primary); }
.chat-menu-trigger:active { transform: scale(0.94); }
</style>

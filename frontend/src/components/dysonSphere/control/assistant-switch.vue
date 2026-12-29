<script setup lang="ts">
import {computed} from 'vue'
import {CONTROL_CHAT_PATH, CONTROL_HOME_PATH, GAME_ASSISTANT_PATH, controlSessionOpen} from '../../../services/control-navigation'

// =============== 两种助手入口 ===============
// 说明：切换助手只切换页面，工具助手仍按独立会话的打开状态恢复。
const props = defineProps<{active: 'tool' | 'game'}>()
const toolPath = computed(() => controlSessionOpen.value ? CONTROL_CHAT_PATH : CONTROL_HOME_PATH)
</script>

<template>
  <nav class="assistant-switch" aria-label="切换助手">
    <RouterLink :to="toolPath" :class="{'is-active': props.active === 'tool'}" :aria-current="props.active === 'tool' ? 'page' : undefined">工具助手</RouterLink>
    <RouterLink :to="GAME_ASSISTANT_PATH" :class="{'is-active': props.active === 'game'}" :aria-current="props.active === 'game' ? 'page' : undefined">游戏助手</RouterLink>
  </nav>
</template>

<style scoped lang="scss">
.assistant-switch {
  display: inline-flex;
  align-items: center;
  padding: 2px;
  gap: 2px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 4px;
  background: var(--ds-bg-shell);
  pointer-events: auto;

  a {
    padding: 5px 12px;
    border-radius: 3px;
    color: var(--ds-text-secondary);
    font-size: 13px;
    white-space: nowrap;
    text-decoration: none;

    &:hover { color: var(--ds-text-primary); }
    &.is-active {
      background: var(--ds-active-bg);
      color: var(--ds-text-primary);
      font-weight: 700;
    }
  }
}
</style>

<script setup lang="ts">
import {ArrowUp, ChevronDown, Cpu} from '@lucide/vue'

// 设计器仅模拟输入栏外观，预览不初始化模型目录、账号额度或会话。
defineProps<{initial: boolean; own: (key: string) => boolean}>()
</script>

<template>
  <div class="composer">
    <n-input v-if="own('question')" type="textarea" :bordered="false" :autosize="{minRows: 2, maxRows: 4}"
      :placeholder="initial ? '想聊点什么？' : '继续对话…'" />
    <div class="composer-actions">
      <button v-if="own('tool')" type="button" class="model"><Cpu :size="14" />选择模型<ChevronDown :size="13" /></button>
      <span class="assistant-label">AI 助手</span>
      <span class="key-hint">Enter 发送</span>
      <button v-if="own('send')" type="button" class="send is-idle" aria-label="发送"><ArrowUp :size="18" /></button>
    </div>
  </div>
</template>

<style scoped lang="scss" src="../dysonSphere/control/composer-visual.scss"></style>

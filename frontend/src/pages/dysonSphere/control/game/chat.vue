<script setup lang="ts">
import ChatWorkspace from '../../../../components/dysonSphere/control/chat-workspace.vue'

// 独立路由保留各自的草稿、历史选择和阅读位置。
definePage({meta: {layout: 'main', title: '游戏助手', keepAlive: true, fullBleed: true}})
</script>

<template>
  <ChatWorkspace :game-mode="true" />
</template>

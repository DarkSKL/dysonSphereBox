<script setup lang="ts">
import ControlHome from '../../../../components/dysonSphere/control/control-home.vue'

// 游戏助手首页复用盒子助手主控布局，但会话、导航与快捷提问全部归属游戏助手。
definePage({meta: {layout: 'main', title: '游戏助手', fullBleed: true}})
</script>

<template>
  <ControlHome :game-mode="true" />
</template>

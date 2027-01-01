<script setup lang="ts">
import ControlHome from '../../../components/dysonSphere/control/control-home.vue'

// 盒子助手首页与游戏助手首页共用同一套布局、样式和交互。
definePage({meta: {layout: 'main', title: '主控', fullBleed: true}})
</script>

<template>
  <ControlHome :game-mode="false" />
</template>

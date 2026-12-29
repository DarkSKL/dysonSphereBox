<script setup lang="ts">
// 自定义路由保留主窗口的路由历史与官方页面缓存。实际内容由主布局中不随路由重建的主题视口承载。
definePage({meta: {layout: 'main', title: '我的主题', keepAlive: false, fullBleed: true}})
</script>
<template><div hidden aria-hidden="true" /></template>

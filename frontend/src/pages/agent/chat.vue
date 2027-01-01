<script setup lang="ts">
import {useRouter} from 'vue-router'

// 兼容旧快捷入口，所有会话共用主控页。
definePage({meta: {layout: 'main', title: 'AI 助手', keepAlive: false}})
void useRouter().replace('/dysonSphere/control/chat')
</script>

<template><div /></template>

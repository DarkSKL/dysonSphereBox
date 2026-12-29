<script setup lang="ts">
import {computed, ref, watch} from 'vue'
import {darkTheme, dateZhCN, zhCN} from 'naive-ui'
import {desktopOverrides} from '../services/theme/desktop'
import StudioWorkspace from './StudioWorkspace.vue'

// 独立窗口跟随系统初始外观，切换预览日夜不会写入主程序设置。
const dark = ref(window.matchMedia('(prefers-color-scheme: dark)').matches)
const overrides = computed(() => desktopOverrides(dark.value))
watch(dark, value => {
  document.documentElement.dataset.theme = value ? 'dark' : 'light'
  document.documentElement.style.colorScheme = value ? 'dark' : 'light'
}, {immediate: true})
</script>
<template>
  <!-- ~ 设计器拥有独立的提示与弹窗容器 -->
  <n-config-provider :theme="dark ? darkTheme : null" :theme-overrides="overrides" :locale="zhCN" :date-locale="dateZhCN">
    <n-message-provider><n-dialog-provider>
      <StudioWorkspace :dark="dark" @theme="dark = !dark" @initial-theme="dark = $event" />
    </n-dialog-provider></n-message-provider>
  </n-config-provider>
</template>

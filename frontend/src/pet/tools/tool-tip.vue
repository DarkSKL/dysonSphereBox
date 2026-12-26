<script setup lang="ts">
// =============== 示例文章 ===============
// 说明：首句保留直接文本节点，后文按外壳可用空间收起。
defineProps<{ lead: string; detail: string }>()
</script>

<template>
  <!-- ~ 工具提示 -->
  <!-- * 说明：六张占位卡片共用提示段落，正文沿球窝绕排。 -->
  <!-- * 交互：缩小时保留完整首句，轮盘盖住正文时由外壳统一淡出。 -->
  <!-- * 依赖：沿用 shell-content 的浮动轮廓和 shell-tip 的后文选择器。 -->
  <!-- * 边界：段落外不增加会隔断绕排的容器。 -->
  <p class="shell-tip">{{ lead }}<span>{{ detail }}</span></p>
</template>

<script setup lang="ts">
import BepInExSection from '../../components/dysonSphere/settings/bepinex-section.vue'
import GamePathSection from '../../components/dysonSphere/settings/game-path-section.vue'
import PetOverlaySection from '../../components/dysonSphere/settings/pet-overlay-section.vue'

definePage({ meta: { layout: 'main', title: '游戏设置' } })
</script>

<template>
  <!-- ~ 游戏设置页面 -->
  <!-- * 说明：管理游戏目录、BepInEx 前置框架和桌面悬浮宠物 -->
  <!-- * 交互：游戏目录变化后自动重新检测 BepInEx，悬浮宠物可独立设置 -->
  <!-- * 依赖：游戏目录与框架共享目录状态，宠物分区由桌面窗口同步状态 -->
  <!-- * 边界：应用主题、服务器地址与应用更新等全局偏好放在全局设置页，不在此处展示 -->
  <section class="game-settings-page" aria-label="游戏设置">
    <GamePathSection />
    <BepInExSection />
    <PetOverlaySection />
  </section>
</template>

<style scoped lang="scss">
// 与全局设置页保持同一版心：宽于 --ds-page-max-width 时水平居中
.game-settings-page {
  width: 100%;
  max-width: var(--ds-page-max-width);
  margin-inline: auto;
  padding: var(--ds-page-padding-top) var(--ds-page-padding-x) var(--ds-page-padding-bottom);
  container: settings-page / inline-size;
}
</style>

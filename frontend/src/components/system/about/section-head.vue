<script setup lang="ts">
// =============== 档案分区抬头 ===============
// 说明：统一「航迹记录 / 乘员名册 / 致谢频段」三个工程档案分区的 HUD 角标与延伸细线排版。
// 边界：纯展示组件，不持有业务状态。
interface SectionHeadProps {
  readonly id: string
  readonly title: string
  readonly meta?: string
}

withDefaults(defineProps<SectionHeadProps>(), {
  meta: '',
})
</script>

<template>
  <!-- ~ 工程档案分区抬头 -->
  <!-- * 说明：左侧为角标与分区标题，中间以渐变细线贯穿，右侧可选展示补充说明 -->
  <!-- * 交互：纯视觉结构，配合 aria-labelledby 供外层 section 关联无障碍标题 -->
  <!-- * 依赖：复用 --ds-brand、--ds-border-default 与 --ds-text-* 全局语义色 -->
  <!-- * 边界：窄窗口下右侧 meta 自动隐藏或换行，避免挤压标题 -->
  <header class="about-sec-head">
    <span class="about-sec-mark" aria-hidden="true" />
    <h2 :id="id" class="about-sec-title">{{ title }}</h2>
    <span class="about-sec-rule" aria-hidden="true" />
    <span v-if="meta" class="about-sec-meta">{{ meta }}</span>
  </header>
</template>

<style scoped lang="scss">
.about-sec-head {
  display: flex;
  align-items: center;
  gap: 10px;
  margin-bottom: 14px;
}

.about-sec-mark {
  width: 9px;
  height: 9px;
  flex: 0 0 auto;
  border-top: 2px solid var(--ds-brand);
  border-left: 2px solid var(--ds-brand);
}

.about-sec-title {
  margin: 0;
  color: var(--ds-text-primary);
  font-size: 14px;
  font-weight: 700;
  line-height: 1.3;
  white-space: nowrap;
}

.about-sec-rule {
  flex: 1 1 auto;
  min-width: 24px;
  height: 1px;
  background: linear-gradient(90deg, var(--ds-border-default), transparent);
}

.about-sec-meta {
  color: var(--ds-text-muted);
  font-size: 11px;
  white-space: nowrap;
}

@media (max-width: 560px) {
  .about-sec-meta {
    display: none;
  }
}
</style>

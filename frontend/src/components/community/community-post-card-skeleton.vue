<script setup lang="ts">
import {computed} from 'vue'

// =============== 社区首页通透帖子卡片骨架 ===============
// 说明：严格复刻 CommunityPostCard 的 16:9 封面帧（资源角标、回复热度、分类竖标）与无底框底部元信息（单行标题、17px 圆形头像、作者与时间）。
// 使用：由社区首页首屏加载与横滑追加分页共用，通过 variantIndex 产生自然的标题/作者/资源角标长短节奏。
// 边界：纯展示占位，不响应点击与键盘聚焦；完全复用全局 .ds-skel 主题变量与减少动态降级。

const props = withDefaults(defineProps<{
  readonly variantIndex?: number
  readonly ariaLabel?: string
}>(), {
  variantIndex: 0,
  ariaLabel: '',
})

const titleWidths = ['86%', '72%', '92%', '68%', '82%', '76%', '88%', '74%']
const authorWidths = ['66px', '84px', '58px', '76px', '72px', '90px', '62px', '78px']
const categoryWidths = ['44px', '54px', '48px', '52px']
const chipLayouts = [[36], [], [36, 36], [42], [], [36], [40], []]

const slot = computed(() => Math.abs(props.variantIndex))
const titleWidth = computed(() => titleWidths[slot.value % titleWidths.length])
const authorWidth = computed(() => authorWidths[slot.value % authorWidths.length])
const categoryWidth = computed(() => categoryWidths[slot.value % categoryWidths.length])
const chipWidths = computed(() => chipLayouts[slot.value % chipLayouts.length])
</script>

<template>
  <!-- ~ 社区帖子通透卡骨架 -->
  <!-- * 说明：与 CommunityPostCard 保持一致的 16:9 封面比例、角标落位与底部作者时间行高，避免数据返回时卡片网格跳动 -->
  <!-- * 依赖：全局 .ds-skel 骨架原语与主题 token -->
  <!-- * 边界：仅在首屏或追加分页加载态渲染，不参与交互 -->
  <article
    class="post-card-skeleton"
    :role="ariaLabel ? 'status' : undefined"
    :aria-label="ariaLabel || undefined"
    :aria-hidden="!ariaLabel || undefined"
  >
    <div class="post-cover-skel">
      <div class="cover-surface ds-skel ds-skel-soft" />
      <div class="cover-grad" />

      <div v-if="chipWidths.length" class="res-chips">
        <span
          v-for="(width, idx) in chipWidths"
          :key="idx"
          class="res-chip-skel ds-skel ds-skel-strong"
          :style="{width: `${width}px`}"
        />
      </div>

      <span class="reply-pill-skel ds-skel" />

      <span class="cat-badge-skel">
        <i class="cat-bar-skel ds-skel ds-skel-strong" />
        <span class="cat-text-skel ds-skel" :style="{width: categoryWidth}" />
      </span>
    </div>

    <div class="post-meta">
      <div class="post-title-row">
        <span class="post-title-skel ds-skel ds-skel-strong" :style="{width: titleWidth}" />
      </div>
      <div class="post-foot">
        <span class="post-author">
          <span class="author-avatar-skel ds-skel ds-skel-circle" />
          <span class="author-name-skel ds-skel" :style="{width: authorWidth}" />
        </span>
        <span class="post-time-skel ds-skel ds-skel-soft" />
      </div>
    </div>
  </article>
</template>

<style scoped lang="scss">
.post-card-skeleton {
  display: flex;
  flex-direction: column;
  gap: 8px;
  min-width: 0;
}

.post-cover-skel {
  position: relative;
  aspect-ratio: 16 / 9;
  border-radius: 4px;
  overflow: hidden;
  border: 1px solid var(--ds-border-subtle);
  background:
    linear-gradient(to right, var(--ds-border-subtle) 1px, transparent 1px) 0 0 / 22px 22px,
    linear-gradient(to bottom, var(--ds-border-subtle) 1px, transparent 1px) 0 0 / 22px 22px,
    var(--ds-bg-panel);
}

.cover-surface {
  position: absolute;
  inset: 0;
  border-radius: 0;
}

.cover-grad {
  position: absolute;
  inset: auto 0 0 0;
  height: 48%;
  background: linear-gradient(to top, color-mix(in srgb, var(--ds-bg-panel) 92%, transparent), transparent);
  pointer-events: none;
}

.res-chips {
  position: absolute;
  top: 7px;
  left: 7px;
  z-index: 2;
  display: flex;
  gap: 4px;
}

.res-chip-skel {
  height: 18px;
  border-radius: 3px;
  border: 1px solid var(--ds-border-subtle);
}

.reply-pill-skel {
  position: absolute;
  top: 7px;
  right: 7px;
  z-index: 2;
  width: 36px;
  height: 18px;
  border-radius: 3px;
  border: 1px solid var(--ds-border-subtle);
}

.cat-badge-skel {
  position: absolute;
  left: 8px;
  bottom: 7px;
  z-index: 2;
  display: inline-flex;
  align-items: center;
  gap: 5px;
}

.cat-bar-skel {
  width: 2px;
  height: 10px;
  border-radius: 1px;
}

.cat-text-skel {
  height: 11px;
  border-radius: 2px;
}

.post-meta {
  display: flex;
  flex-direction: column;
  gap: 5px;
  min-width: 0;
  padding: 0 2px;
}

.post-title-row {
  display: flex;
  align-items: center;
  height: 18.5px;
}

.post-title-skel {
  height: 13px;
  border-radius: 3px;
}

.post-foot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  min-width: 0;
  height: 17px;
}

.post-author {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
}

.author-avatar-skel {
  width: 17px;
  height: 17px;
  border: 1px solid var(--ds-border-subtle);
}

.author-name-skel {
  height: 11px;
  border-radius: 2px;
}

.post-time-skel {
  width: 40px;
  height: 10px;
  border-radius: 2px;
}
</style>

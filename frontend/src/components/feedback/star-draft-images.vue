<script setup lang="ts">
import {Loader2, Plus, X} from '@lucide/vue'
import {computed} from 'vue'

import type {DraftFeedbackImage} from '../../types/feedback'

// =============== 反馈草稿图片预览条 ===============
// 说明：统一承接新建反馈、编辑正文、追评与留言四类编辑器中的待发图片缩略图条，
//       兼容服务端保留图（existing）与本机暂存图（local），支持单张移除与快捷补选。
// 边界：不直接读写文件或释放令牌，所有增删事件交由父级转调 useFeedbackEditor。

const props = withDefaults(defineProps<{
  readonly images: readonly DraftFeedbackImage[]
  readonly limit: number
  readonly busy?: boolean
  readonly disabled?: boolean
  readonly compact?: boolean
}>(), {
  busy: false,
  disabled: false,
  compact: false,
})

const emit = defineEmits<{
  remove: [index: number]
  add: []
}>()

const canAddMore = computed(() => !props.disabled && !props.busy && props.images.length < props.limit)

function itemKey(image: DraftFeedbackImage, index: number): string {
  return image.kind === 'existing' ? `existing:${image.id}` : `local:${image.previewToken || image.path || index}`
}

function itemLabel(image: DraftFeedbackImage, index: number): string {
  return image.kind === 'local' ? (image.name || `待上传图片 ${index + 1}`) : `已有附图 #${image.id}`
}
</script>

<template>
  <!-- ~ 待发图片缩略图条 -->
  <!-- * 说明：展示已选附件缩略图、原图标记、单张移除按钮与末尾快捷加图格，紧凑排布不挤占输入空间。 -->
  <!-- * 交互：点击右上角 × 移除单张；未达上限时点击末尾 + 格打开系统选图。 -->
  <!-- * 边界：加载或提交期间禁用增删；无已选图时不占位。 -->
  <div v-if="images.length > 0" class="draft-image-strip" :class="{'is-compact': compact}">
    <div class="draft-image-list" role="list" :aria-label="`已选 ${images.length} / ${limit} 张图片`">
      <div
        v-for="(image, index) in images"
        :key="itemKey(image, index)"
        class="draft-thumb"
        role="listitem"
        :title="itemLabel(image, index)"
      >
        <img
          class="draft-thumb-img"
          :src="image.previewUrl"
          :alt="itemLabel(image, index)"
          decoding="async"
          draggable="false"
        />
        <span v-if="image.kind === 'existing'" class="draft-thumb-tag">原图</span>
        <button
          type="button"
          class="draft-thumb-remove"
          :aria-label="`移除图片 ${itemLabel(image, index)}`"
          title="移除图片"
          :disabled="disabled || busy"
          @click="emit('remove', index)"
        >
          <X :size="11" :stroke-width="2.4" aria-hidden="true" />
        </button>
      </div>

      <button
        v-if="images.length < limit"
        type="button"
        class="draft-thumb-add"
        :disabled="!canAddMore"
        :aria-label="`继续添加图片（还可添加 ${limit - images.length} 张）`"
        :title="`继续添加图片（${images.length}/${limit}）`"
        @click="emit('add')"
      >
        <Loader2 v-if="busy" :size="15" class="draft-spin" aria-hidden="true" />
        <Plus v-else :size="16" :stroke-width="1.9" aria-hidden="true" />
      </button>
    </div>
    <span class="draft-image-quota type-display">{{ images.length }}/{{ limit }}</span>
  </div>
</template>

<style scoped lang="scss">
.draft-image-strip {
  display: flex;
  align-items: flex-end;
  justify-content: space-between;
  gap: 8px;
}

.draft-image-list {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 7px;
  min-width: 0;
}

.draft-thumb {
  position: relative;
  flex: none;
  width: 72px;
  height: 54px;
  border-radius: 4px;
  overflow: hidden;
  border: 1px solid var(--ds-border-default);
  background: var(--ds-bg-panel);

  .is-compact & {
    width: 62px;
    height: 46px;
  }
}

.draft-thumb-img {
  display: block;
  width: 100%;
  height: 100%;
  object-fit: cover;
  user-select: none;
}

.draft-thumb-tag {
  position: absolute;
  left: 3px;
  bottom: 3px;
  padding: 0 4px;
  border-radius: 3px;
  background: rgb(6 10 20 / 0.72);
  color: #edf3ff;
  font-size: 9.5px;
  font-weight: 600;
  line-height: 1.45;
  pointer-events: none;
}

.draft-thumb-remove {
  position: absolute;
  top: 3px;
  right: 3px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 18px;
  height: 18px;
  padding: 0;
  border: 1px solid rgb(255 255 255 / 0.22);
  border-radius: 50%;
  background: rgb(6 10 20 / 0.76);
  color: #f4f7fc;
  cursor: pointer;
  transition: background-color 130ms ease, border-color 130ms ease, transform 120ms ease;

  &:hover:not(:disabled) {
    border-color: rgb(255 107 127 / 0.72);
    background: rgb(214 54 74 / 0.92);
    color: #fff;
  }

  &:active:not(:disabled) {
    transform: scale(0.92);
  }

  &:disabled {
    opacity: 0.42;
    cursor: not-allowed;
  }
}

.draft-thumb-add {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  flex: none;
  width: 54px;
  height: 54px;
  padding: 0;
  border: 1px dashed var(--ds-border-default);
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-muted);
  cursor: pointer;
  transition: border-color 140ms ease, background-color 140ms ease, color 140ms ease;

  .is-compact & {
    width: 46px;
    height: 46px;
  }

  &:hover:not(:disabled) {
    border-color: var(--ds-brand);
    background: var(--ds-hover-bg);
    color: var(--ds-brand);
  }

  &:disabled {
    opacity: 0.42;
    cursor: not-allowed;
  }
}

.draft-image-quota {
  flex: none;
  color: var(--ds-text-muted);
  font-size: 11px;
  line-height: 1.4;
}

.draft-spin {
  animation: draft-img-spin 800ms linear infinite;
}

@keyframes draft-img-spin {
  to {
    transform: rotate(360deg);
  }
}

@media (prefers-reduced-motion: reduce) {
  .draft-spin {
    animation: none;
  }
}
</style>

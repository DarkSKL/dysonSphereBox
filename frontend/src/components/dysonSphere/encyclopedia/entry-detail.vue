<script setup lang="ts">
import {ArrowLeft} from '@lucide/vue'
import {computed} from 'vue'
import {encyclopediaKindLabels} from '../../../pages/services/encyclopedia/categories'
import type {EncyclopediaEntry, EncyclopediaGuide, EncyclopediaKey} from '../../../types/encyclopedia'
import EntryDetailContent from './entry-detail-content.vue'

// =============== 图鉴条目详情容器（支持侧栏抽屉 / 居中弹窗双形态） ===============
// 说明：图鉴独立页沿用右侧抽屉（drawer）；社区帖子内点击图鉴条目传入 presentation="modal"，与成就详情弹窗保持完全一致的居中弹窗形态与尺寸。
// 边界：正文渲染全部委托给 EntryDetailContent，保证双形态视觉与交互零分叉。

const props = withDefaults(defineProps<{
  readonly show: boolean
  readonly entry?: EncyclopediaEntry
  readonly level?: number
  readonly guide?: EncyclopediaGuide
  readonly canGoBack: boolean
  readonly presentation?: 'drawer' | 'modal'
}>(), {
  presentation: 'drawer',
})

const emit = defineEmits<{
  (event: 'close'): void
  (event: 'back'): void
  (event: 'open', key: EncyclopediaKey, level?: number): void
  (event: 'level', value: number | null): void
  (event: 'navigate', path: string): void
}>()

const headerTitle = computed(() => (
  props.entry ? `${encyclopediaKindLabels[props.entry.kind]}详情` : '图鉴阅读'
))
</script>

<template>
  <!-- ~ 居中弹窗形态（社区帖子图鉴查阅，与成就详情弹窗对齐） -->
  <n-modal
    v-if="presentation === 'modal'"
    :show="show"
    preset="card"
    :auto-focus="false"
    :segmented="{content: true}"
    transform-origin="center"
    class="entry-detail-modal"
    style="width: min(92vw, 560px);"
    :content-style="{padding: '0'}"
    @update:show="value => !value && emit('close')"
  >
    <template #header>
      <div class="detail-bar">
        <button
          v-if="canGoBack"
          type="button"
          aria-label="返回上一条目"
          class="back-button"
          @click="emit('back')"
        >
          <ArrowLeft :size="17" />
        </button>
        <span>{{ headerTitle }}</span>
      </div>
    </template>

    <n-scrollbar style="max-height: min(74vh, 620px);" content-style="padding: 20px 24px 24px;">
      <EntryDetailContent
        :entry="entry"
        :level="level"
        :guide="guide"
        @open="(key, lv) => emit('open', key, lv)"
        @level="value => emit('level', value)"
        @navigate="path => emit('navigate', path)"
      />
    </n-scrollbar>
  </n-modal>

  <!-- ~ 右侧抽屉形态（图鉴独立页查阅） -->
  <n-drawer
    v-else
    :show="show"
    :width="'min(560px, calc(100vw - 24px))'"
    placement="right"
    @update:show="value => !value && emit('close')"
  >
    <n-drawer-content closable :native-scrollbar="false" body-content-style="padding: 24px;">
      <template #header>
        <div class="detail-bar">
          <button
            v-if="canGoBack"
            type="button"
            aria-label="返回上一条目"
            class="back-button"
            @click="emit('back')"
          >
            <ArrowLeft :size="18" />
          </button>
          <span>{{ headerTitle }}</span>
        </div>
      </template>

      <EntryDetailContent
        :entry="entry"
        :level="level"
        :guide="guide"
        @open="(key, lv) => emit('open', key, lv)"
        @level="value => emit('level', value)"
        @navigate="path => emit('navigate', path)"
      />
    </n-drawer-content>
  </n-drawer>
</template>

<style scoped lang="scss">
.detail-bar {
  display: flex;
  align-items: center;
  gap: 10px;
  font-size: 15px;
  font-weight: 600;
}

.back-button {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border: 0;
  border-radius: 4px;
  padding: 4px;
  background: transparent;
  color: var(--ds-text-primary);
  cursor: pointer;
  transition: background-color 140ms ease;

  &:hover {
    background: var(--ds-hover-bg);
  }
}
</style>

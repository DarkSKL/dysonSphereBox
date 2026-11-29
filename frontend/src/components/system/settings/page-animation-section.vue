<script setup lang="ts">
import { useMessage } from 'naive-ui';
import { usePageAnimations } from '../../../composables/usePageAnimations';
import { formatErrorMessage } from '../../../utils/format';
import SettingsSection from './section.vue';

const message = useMessage();
const {
  pageAnimationsEnabled, pageAnimationsReady, savingPageAnimations, setPageAnimations,
} = usePageAnimations();

// 说明：按当前控件值保存全局偏好，失败时保留拨动前的状态并说明原因。
async function updatePageAnimations(enabled: boolean): Promise<void> {
  try {
    await setPageAnimations(enabled);
  } catch (error) {
    message.error(`页面动画设置保存失败。${formatErrorMessage(error)}`);
  }
}
</script>

<template>
  <!-- ~ 页面动画设置 -->
  <!-- * 说明：一个开关控制路由和内部视图的页面过渡。 -->
  <!-- * 交互：拨动后立即保存，等待读取或保存时禁用开关。 -->
  <SettingsSection
    id="settings-page-animation"
    title="页面动画"
    description="开启后在切换页面时播放过渡动画。"
  >
    <template #extra>
      <n-switch
        size="small"
        :value="pageAnimationsEnabled"
        :disabled="!pageAnimationsReady || savingPageAnimations"
        :loading="savingPageAnimations"
        aria-labelledby="settings-page-animation-title"
        aria-describedby="settings-page-animation-hint"
        @update:value="updatePageAnimations"
      />
    </template>
  </SettingsSection>
</template>

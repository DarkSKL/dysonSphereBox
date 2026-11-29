<script setup lang="ts">
import { usePageAnimations } from '../../composables/usePageAnimations';

interface PageTransitionProps {
  readonly pushDirection?: 'up' | 'down';
}

defineProps<PageTransitionProps>();
const { pageAnimationsEnabled } = usePageAnimations();

// =============== 退场期间的交互 ===============
// 说明：退场节点会短暂留在 DOM。冻结其焦点和操作，缓存页重新入场时恢复。
function suspendInteraction(element: Element): void {
  element.setAttribute('inert', '');
}

function restoreInteraction(element: Element): void {
  element.removeAttribute('inert');
}
</script>

<template>
  <!-- ~ 页面过渡 -->
  <!-- * 说明：默认先出后进，传入方向时让相邻页面同向移动。 -->
  <!-- * 交互：用于路由正文和独立子视图，插槽提供单个有独立身份的根节点。 -->
  <Transition
    :css="pageAnimationsEnabled"
    :name="pushDirection ? `ds-page-push-${pushDirection}` : 'ds-page'"
    :mode="pageAnimationsEnabled && !pushDirection ? 'out-in' : undefined"
    @before-leave="suspendInteraction"
    @before-enter="restoreInteraction"
  >
    <slot />
  </Transition>
</template>

<style lang="scss">
.ds-page-enter-active {
  transition: opacity 420ms ease, filter 420ms ease;
}

.ds-page-leave-active {
  transition: opacity 280ms ease, filter 280ms ease;
}

.ds-page-enter-from,
.ds-page-leave-to {
  filter: blur(8px);
}

.ds-page-enter-from {
  opacity: 0.1;
}

.ds-page-leave-to {
  opacity: 0;
}

:is(
  .ds-page-push-up-enter-active, .ds-page-push-up-leave-active,
  .ds-page-push-down-enter-active, .ds-page-push-down-leave-active
) {
  --ds-page-push-duration: 380ms;
  transition: transform var(--ds-page-push-duration) ease-in-out;
}

.ds-page-push-up-enter-from,
.ds-page-push-down-leave-to {
  transform: translateY(100%);
}

.ds-page-push-down-enter-from,
.ds-page-push-up-leave-to {
  transform: translateY(-100%);
}

// 关闭开关时清掉仍在播放的页面动画，后续切页由 Vue 直接替换视图。
.ds-page-animations-off :is(
  .ds-page-enter-active, .ds-page-leave-active,
  .ds-page-push-up-enter-active, .ds-page-push-up-leave-active,
  .ds-page-push-down-enter-active, .ds-page-push-down-leave-active
) {
  opacity: 1;
  filter: none;
  transform: none;
  transition: none;
}

.ds-page-animations-off :is(
  .ds-page-leave-active, .ds-page-push-up-leave-active, .ds-page-push-down-leave-active
) {
  visibility: hidden;
}

@media (prefers-reduced-motion: reduce) {
  .ds-page-enter-active,
  .ds-page-push-up-enter-active,
  .ds-page-push-down-enter-active {
    transition-property: opacity;
  }

  .ds-page-leave-active {
    transition: none;
  }

  .ds-page-enter-from,
  .ds-page-leave-to {
    filter: none;
  }

  .ds-page-enter-from,
  .ds-page-push-up-enter-from,
  .ds-page-push-down-enter-from {
    opacity: 0.85;
    transform: none;
  }

  .ds-page-push-up-leave-active,
  .ds-page-push-down-leave-active {
    visibility: hidden;
    transition: none;
  }

  .ds-page-push-up-leave-to,
  .ds-page-push-down-leave-to {
    transform: none;
  }
}
</style>

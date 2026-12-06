<script setup lang="ts">
defineProps<{readonly animate: boolean}>()

function pinLeavingRow(element: Element): void {
  if (element instanceof HTMLElement) element.style.top = `${element.offsetTop}px`
}

function clearLeavingPosition(element: Element): void {
  if (element instanceof HTMLElement) element.style.removeProperty('top')
}
</script>

<template>
  <!-- * 说明：仅同一查询键的静默增量提交启用退场和 FLIP 补位。 -->
  <TransitionGroup
    tag="ul"
    class="forum-quiet-list"
    name="forum-quiet"
    :css="animate"
    :move-class="animate ? 'forum-quiet-move' : 'forum-quiet-static'"
    :on-before-leave="animate ? pinLeavingRow : undefined"
    @leave-cancelled="clearLeavingPosition"
  >
    <slot />
  </TransitionGroup>
</template>

<style scoped lang="scss">
.forum-quiet-list {
  position: relative;

  > :deep(.forum-quiet-move),
  > :deep(.forum-quiet-enter-active),
  > :deep(.forum-quiet-leave-active) {
    transition: transform 220ms cubic-bezier(0.23, 1, 0.32, 1), opacity 220ms cubic-bezier(0.23, 1, 0.32, 1);
  }

  > :deep(.forum-quiet-enter-from),
  > :deep(.forum-quiet-leave-to) {
    opacity: 0;
    transform: translateY(4px);
  }

  > :deep(.forum-quiet-leave-active) {
    position: absolute;
    left: 0;
    right: 0;
    pointer-events: none;
  }

  > :deep(.forum-quiet-leave-active.ds-bracket-hover::after) {
    visibility: hidden;
    animation: none;
  }
}

@mixin disable-list-motion {
  > :deep(.forum-quiet-move),
  > :deep(.forum-quiet-enter-active),
  > :deep(.forum-quiet-leave-active) {
    transition: none;
  }

  > :deep(.forum-quiet-leave-active) {
    visibility: hidden;
  }
}

:global(.ds-page-animations-off) .forum-quiet-list {
  @include disable-list-motion;
}

@media (prefers-reduced-motion: reduce) {
  .forum-quiet-list {
    @include disable-list-motion;
  }
}
</style>

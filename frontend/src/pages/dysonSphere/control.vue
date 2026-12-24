<script setup lang="ts">
import {ref} from 'vue'
import Dialogue from '../../components/dysonSphere/control/dialogue.vue'
import Flow from '../../components/dysonSphere/control/flow.vue'
import {usePagePetDock} from '../../composables/layout/usePetDock'
import {petState} from '../../services/box-pet'

definePage({meta: {layout: 'main', title: '主控', fullBleed: true, pageTransition: 'fade'}})

// =============== 主控场景 ===============
// 说明：提供宠物落点，进入、离开缓存页时由外壳原地收放，表情和动作不重置。
const {petDock, settled, appearance} = usePagePetDock()
const signal = ref(0)
</script>

<template>
  <!-- ~ 主控工作台 -->
  <!-- * 说明：沿用外壳星空，在左侧中央对话，宠物悬浮在画面右侧 -->
  <!-- * 交互：直接操作从快捷栏移入的宠物，对话内容独立滚动 -->
  <!-- * 依赖：usePagePetDock 关联外壳中的唯一宠物实例 -->
  <!-- * 边界：全幅页面不滚动，缩放时由容器尺寸确定球体大小 -->
  <section class="control-scene" aria-label="主控">
    <Flow :signal="signal" :anchor="settled ? petDock : null" :appearance="appearance" />
    <Dialogue @send="signal++" />
    <div ref="petDock" class="control-pet-dock">
      <span v-if="settled && petState === 'sleeping'" class="pet-hint">双击唤醒</span>
    </div>
  </section>
</template>

<style scoped lang="scss">
.control-scene {
  --control-highlight: var(--ds-info);
  position: absolute;
  inset: 0;
  // 聚焦多行输入框时 WebKit 会尝试滚动祖先容器，装饰光影超出画面也不能形成滚动范围。
  overflow: clip;
  container-type: size;
  isolation: isolate;
  background: color-mix(in srgb, var(--ds-bg-shell) 36%, transparent);
}

:root[data-theme='dark'] .control-scene {
  --control-highlight: color-mix(in srgb, var(--ds-brand-hover), var(--ds-text-primary) 38%);
}

.control-scene:has(.has-chat) .control-flow {
  mask-image: linear-gradient(90deg, rgb(0 0 0 / .08) 52%, black 70%);
}

.control-pet-dock {
  --pet-size: min(24cqw, 39cqh, 360px);
  position: absolute;
  top: 50%;
  left: 78%;
  width: var(--pet-size);
  height: var(--pet-size);
  transform: translate(-50%, -50%);
}

.control-pet-dock::before {
  position: absolute;
  z-index: -1;
  inset: -90%;
  border-radius: 50%;
  background: radial-gradient(closest-side, var(--ds-brand-glow), transparent 85%);
  opacity: .35;
  pointer-events: none;
  content: '';
}

.pet-hint {
  position: absolute;
  top: 105%;
  width: 100%;
  text-align: center;
  font-size: 12px;
  color: var(--ds-text-secondary);
  pointer-events: none;
}

@container (max-aspect-ratio: 6/5) {
  .control-pet-dock {
    --pet-size: min(25cqw, 36cqh, 290px);
  }
}
@container (max-width: 460px) {
  .control-pet-dock { left: 82%; }
}
</style>

<script setup lang="ts">
import {ref} from 'vue'
import {History} from '@lucide/vue'
import {useRouter} from 'vue-router'
import Composer from '../../../components/dysonSphere/control/composer.vue'
import {useControlPet} from '../../../composables/useControlPet'
import {examples, type ExampleKey} from '../../../components/dysonSphere/control/examples'
import {chatScope, sessions, startChat} from '../../../composables/useControlChat'
import Flow from '../../../components/dysonSphere/control/flow.vue'
import {usePagePetDock} from '../../../composables/layout/usePetDock'
import {useInTheme} from '../../../services/theme/port'
import {petState} from '../../../services/box-pet'

definePage({meta: {layout: 'main', title: '主控', fullBleed: true, pageTransition: 'fade'}})

// =============== 主控场景 ===============
// 说明：提供宠物落点，进入、离开缓存页时由外壳原地收放，表情和动作不重置。
const {petDock, settled, appearance} = usePagePetDock()
const router = useRouter()
// 组合页面只有业务控件，没有原版快捷栏提供的宠物宿主。不能在空落点显示提示或启动休眠计时。
const embedded = useInTheme()
const pet = embedded ? undefined : useControlPet(true)
const suggestions = {catalog: examples.catalog, recipe: examples.recipe}
const entry = ref<HTMLElement>()
const opening = ref(false)

// 记录输入框起点，仅在首条消息提交时触发跨页位移动画。
async function send(question: string, tool?: ExampleKey): Promise<void> {
  if (opening.value) return
  opening.value = true
  try {
    startChat(question, tool, entry.value?.getBoundingClientRect())
    await router.push('/dysonSphere/control/chat')
  } finally {
    opening.value = false
  }
}
</script>

<template>
  <!-- ~ 主控工作台 -->
  <!-- * 说明：沿用外壳星空，在左侧中央对话，宠物悬浮在画面右侧 -->
  <!-- * 交互：直接操作从快捷栏移入的宠物，发送后进入独立会话 -->
  <!-- * 依赖：usePagePetDock 关联外壳中的唯一宠物实例 -->
  <!-- * 边界：全幅页面不滚动，缩放时由容器尺寸确定球体大小 -->
  <section class="control-scene" aria-label="主控">
    <Flow v-if="!embedded" :signal="Number(opening)" :anchor="settled ? petDock : null" :appearance="appearance" />
    <div class="dialogue">
      <div class="welcome">
        <h1>你好，<span>工程师</span>
          <svg class="spark" viewBox="0 0 50 50" fill="currentColor" aria-hidden="true">
            <path d="M 20 7 C 22 19 26 23 38 25 C 26 27 22 31 20 43 C 18 31 14 27 2 25 C 14 23 18 19 20 7" />
            <path d="M 39 0 Q 40 9 49 10 Q 40 11 39 20 Q 38 11 29 10 Q 38 9 39 0" />
          </svg>
        </h1>
        <p>今天想一起探索什么？</p>
      </div>
      <div ref="entry"><Composer :key="chatScope" :busy="opening" initial @focus="pet?.wake()" @typing="pet?.listen()" @send="send" /></div>
      <div class="suggestions">
        <button v-for="(example, key) in suggestions" :key="key" type="button" @click="send(example.question, key)">
          <component :is="example.icon" :size="15" />{{ example.question }}
        </button>
      </div>
    </div>
    <button v-if="sessions.length" class="resume" type="button" @click="router.push('/dysonSphere/control/chat')">
      <History :size="15" />继续上次对话
    </button>
    <div v-if="!embedded" ref="petDock" class="control-pet-dock">
      <span v-if="settled && petState === 'sleeping'" class="pet-hint">双击唤醒</span>
    </div>
  </section>
</template>

<style scoped lang="scss" src="../../../components/dysonSphere/control/control-visual.scss"></style>
<style scoped lang="scss">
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
.resume { position: absolute; right: 20px; top: 16px; border-color: transparent; background: transparent; }
</style>


<script setup lang="ts">
import {PanelLeftOpen, Settings} from '@lucide/vue'
import ControlComposerSample from './ControlComposerSample.vue'
import {examples} from '../dysonSphere/control/examples'

// =============== 主控排版预览 ===============
// 与主控使用相同的控件和尺寸规则，单独拉出的区域留给对应图层，不建立会话或挂载宠物。
defineProps<{own: (key: string) => boolean}>()
const emit = defineEmits<{example: []}>()
</script>

<template>
  <!-- ~ 与正式主控的业务插槽一一对应 -->
  <div class="control-scene" @click.stop="emit('example')">
    <header class="home-topbar">
      <button v-if="own('history')" type="button" class="topbar-btn" aria-label="打开会话列表"><PanelLeftOpen :size="17" /></button>
      <span />
      <button type="button" class="topbar-btn" aria-label="AI 设置"><Settings :size="17" /></button>
    </header>
    <div class="focal-column">
      <div class="welcome">
        <h1 v-if="own('title')">你好，<span>工程师</span>
          <svg class="spark" viewBox="0 0 50 50" fill="currentColor" aria-hidden="true">
            <path d="M 20 7 C 22 19 26 23 38 25 C 26 27 22 31 20 43 C 18 31 14 27 2 25 C 14 23 18 19 20 7" />
            <path d="M 39 0 Q 40 9 49 10 Q 40 11 39 20 Q 38 11 29 10 Q 38 9 39 0" />
          </svg>
        </h1>
        <p v-if="own('intro')">今天想一起探索什么？</p>
      </div>
      <div class="entry-anchor"><ControlComposerSample v-if="own('composer')" :own="own" initial /></div>
      <div v-if="own('suggestions') && own('example')" class="suggestions">
        <button v-for="item in [examples.multiplayer, examples.catalog, examples.recipe, examples.join]"
          :key="item.label" class="suggestion-chip" type="button">
          <component :is="item.icon" class="chip-icon" :size="14" />{{ 'summary' in item ? item.label : item.question }}
        </button>
      </div>
    </div>
  </div>
</template>

<style scoped lang="scss" src="../dysonSphere/control/control-visual.scss"></style>

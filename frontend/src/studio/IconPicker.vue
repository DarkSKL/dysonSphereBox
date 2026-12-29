<script setup lang="ts">
import {ChevronDown, X} from '@lucide/vue'
import {glyphs, glyph} from '../services/theme/icons'

const name = defineModel<string>()
</script>
<template>
  <!-- ~ 图标来自内置集合，不能加载外部资源 -->
  <n-popover trigger="click" placement="bottom-end" :show-arrow="false">
    <template #trigger>
      <button type="button" class="studio-btn line icon-choice" :title="name || '选择图标'" aria-label="选择图标">
        <component v-if="name" :is="glyph(name)" :size="16" /><span v-else>无</span><ChevronDown :size="12" />
      </button>
    </template>
    <div class="icon-matrix">
      <button title="无图标" @click="name = undefined"><X :size="16" /></button>
      <button v-for="(symbol,id) in glyphs" :key="id" :title="id" :class="{active: name === id}" @click="name = id">
        <component :is="symbol" :size="17" :stroke-width="1.7" />
      </button>
    </div>
  </n-popover>
</template>
<style scoped lang="scss">
.icon-choice { width: 54px; }
.icon-matrix {
  display: grid; grid-template-columns: repeat(7,30px); gap: 4px;
  button { display: grid; place-items: center; width: 30px; height: 30px; border-radius: 3px; cursor: pointer;
    &.active, &:hover { background: var(--ds-hover-bg); color: var(--ds-brand); } }
}
</style>

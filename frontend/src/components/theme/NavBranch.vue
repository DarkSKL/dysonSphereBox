<script setup lang="ts">
import {ref} from 'vue'
import {ChevronDown, ChevronRight} from '@lucide/vue'
import type {NavItem} from '../../services/theme/types'
import {glyph} from '../../services/theme/icons'
import {useSurface} from '../../services/theme/surface'

// 组内项目递归展开。上层控制菜单边界，不向窗口标题栏传递任意层级。
defineProps<{items: NavItem[]; current?: string}>()
const emit = defineEmits<{done: []}>()
const surface = useSurface()
const opened = ref('')
function choose(item: NavItem) {
  if (item.children?.length) opened.value = opened.value === item.id ? '' : item.id
  else { surface.target(item); emit('done') }
}
</script>
<template>
  <!-- ~ 二级及更深的导航项目 -->
  <template v-for="item in items" :key="item.id">
    <template v-if="!item.hidden">
      <button type="button" :class="{active: current && item.page === current}"
        :aria-expanded="item.children?.length ? opened === item.id : undefined"
        :aria-current="current && item.page === current ? 'page' : undefined" @click="choose(item)">
        <component v-if="item.icon" :is="glyph(item.icon)" :size="15" />{{ item.title }}
        <component v-if="item.children?.length" :is="opened === item.id ? ChevronDown : ChevronRight" :size="14" />
      </button>
      <div v-if="item.children && opened === item.id" class="nav-sub">
        <NavBranch :items="item.children" :current="current" @done="emit('done')" />
      </div>
    </template>
  </template>
</template>
<style scoped>
button { display: flex; align-items: center; gap: 7px; width: 100%; padding: 8px 10px; cursor: pointer; text-align: left; }
button:hover, .active { background: var(--ds-hover-bg); color: var(--ds-brand); }
.nav-sub { margin-left: 12px; border-left: 1px solid var(--ds-border-default); }
</style>

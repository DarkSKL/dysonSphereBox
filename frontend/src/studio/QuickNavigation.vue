<script setup lang="ts">
import {computed} from 'vue'
import {ArrowDown, ArrowUp, Eye, EyeOff, PanelBottom, PanelLeft, PanelRight, PanelTop} from '@lucide/vue'
import {useStudio} from './store'
import {pageLinks} from './quick'
import QuickBackground from './QuickBackground.vue'
import RangeField from './RangeField.vue'
import ColorField from './ColorField.vue'
import type {NavItem} from '../services/theme/types'

// =============== 常用导航调整 ===============
// 只在明确改变位置、宽窄或入口后创建导航；纯切换面板不会把自动导航变成固定导航。
const {model, quick} = useStudio()
const nav = computed(() => model.doc.navigation)
const dock = computed(() => nav.value?.dock || 'left')
const vertical = computed(() => ['left','right'].includes(dock.value))
const where = [['left','左侧',PanelLeft], ['top','顶部',PanelTop], ['right','右侧',PanelRight], ['bottom','底部',PanelBottom]] as const
const rows = computed(() => nav.value?.items?.map(item => ({id:item.id, title:item.title, hidden:item.hidden})) ??
  model.doc.pages?.map(p => ({id:p.id, title:p.title, hidden:false})) ?? [])
const missing = computed(() => !nav.value ? [] : model.doc.pages?.filter(p =>
  !pageLinks(nav.value?.items).some(l => l.item.page === p.id)) ?? [])
function size(value: number) {
  const bar = model.ensureNav()
  if (vertical.value) bar.width = value
  else bar.height = value
}
function color(value?: string) {
  ;(model.ensureNav().style ??= {}).color = value
}
function change(index: number, direction: number) {
  model.transaction(() => {
    const list: NavItem[] = model.ensureNav().items ?? []
    const item = list[index]
    if (!item) return
    if (direction === 0) item.hidden = !item.hidden
    else if (list[index+direction]) {
      const neighbour = list[index+direction]
      if (item.page && neighbour.page && item.page !== neighbour.page) {
        const pages = model.doc.pages ?? []
        const a = pages.findIndex(p => p.id === item.page), b = pages.findIndex(p => p.id === neighbour.page)
        if (a !== -1 && b !== -1) [pages[a],pages[b]] = [pages[b],pages[a]]
      }
      list.splice(index+direction,0,...list.splice(index,1))
    }
  })
}
</script>
<template>
  <!-- ~ 导航排列和入口 -->
  <section class="studio-group studio-stack">
    <strong>导航栏放在哪边？</strong>
    <div class="positions">
      <button v-for="[value,name,icon] in where" :key="value" class="studio-btn line" :aria-pressed="!!nav && dock === value"
        :class="{active:dock === value && (!!nav || (model.doc.pages?.length ?? 0)>1)}" @click="quick.dock(value)">
        <component :is="icon" :size="19" />{{ name }}
      </button>
    </div>
    <p v-if="dock==='hidden' || (!nav && (model.doc.pages?.length ?? 0) < 2)" class="studio-muted">当前没有显示导航栏，选一个位置即可开启。</p>
    <p v-else-if="dock === 'free'" class="studio-muted">正在使用悬浮导航，可在进阶编辑中自由定位。</p>
    <RangeField v-else-if="vertical" label="导航栏宽度" unit="px" :min="104" :max="360" :value="nav ? nav.width ?? 180 : 164" @change="size" />
    <RangeField v-else label="导航栏高度" unit="px" :min="48" :max="160" :value="nav?.height ?? 58" @change="size" />
    <ColorField label="导航文字" presets :value="nav?.style?.color" @change="color" />
  </section>
  <QuickBackground :surface="nav" title="导航栏背景" nav />
  <section class="studio-group studio-stack">
    <strong>导航顺序</strong>
    <div v-for="(item,i) in rows" :key="item.id" class="studio-row link" :class="{muted:item.hidden}">
      <span class="studio-grow studio-truncate">{{ item.title }}</span>
      <button class="studio-ico" :aria-label="'上移'+item.title" title="上移" :disabled="!i" @click="change(i,-1)"><ArrowUp :size="14" /></button>
      <button class="studio-ico" :aria-label="'下移'+item.title" title="下移" :disabled="i===rows.length-1" @click="change(i,1)"><ArrowDown :size="14" /></button>
      <button class="studio-ico" :aria-label="(item.hidden?'显示':'隐藏')+item.title+'入口'" :title="item.hidden?'显示入口':'隐藏入口'" @click="change(i,0)">
        <component :is="item.hidden?EyeOff:Eye" :size="14" />
      </button>
    </div>
    <button v-for="p in missing" :key="p.id" class="studio-btn line" @click="quick.togglePage(p)"><span class="studio-truncate">添加「{{ p.title }}」入口</span></button>
    <button class="studio-btn" @click="quick.changeMode(false)">管理分组和快捷入口</button>
  </section>
</template>
<style scoped lang="scss">
.positions { display: grid; grid-template-columns: repeat(4,minmax(0,1fr)); gap: 5px;
  .studio-btn { flex-direction: column; font-size: 12px; gap: 4px; padding: 8px 0; }
}
.link { font-size: 12px; margin-bottom: -6px; gap: 1px; }
.muted { color: var(--ds-text-muted); }
</style>

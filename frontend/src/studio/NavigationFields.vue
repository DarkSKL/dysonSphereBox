<script setup lang="ts">
import {computed, ref} from 'vue'
import {useDialog} from 'naive-ui'
import {ArrowDown, ArrowUp, ChevronRight, Eye, EyeOff, FolderPlus, Plus, Trash2} from '@lucide/vue'
import type {Navigation, NavItem} from '../services/theme/types'
import {keyOf} from '../services/theme/catalog'
import {useStudio} from './store'
import NumberField from './NumberField.vue'
import IconPicker from './IconPicker.vue'
import TargetField from './TargetField.vue'
import FrameFields from './FrameFields.vue'
import LayoutFields from './LayoutFields.vue'
import AppearanceFields from './AppearanceFields.vue'
import BackdropFields from './BackdropFields.vue'

// =============== 导航结构编辑 ===============
// 子菜单可以多层嵌套。空组会移除，避免留下无法到达的入口。
const {model} = useStudio()
const dialog = useDialog()
const nav = computed(() => model.doc.navigation)
const selected = ref('')
interface Row {item: NavItem; depth: number; list: NavItem[]; index: number; parent?: NavItem}
function tree(list: NavItem[], depth = 0, parent?: NavItem): Row[] {
  return list.flatMap((item,index): Row[] => [{item, depth, list, index, parent}, ...tree(item.children ?? [], depth + 1, item)])
}
const rows = computed(() => tree(nav.value?.items ?? []))
const row = computed(() => rows.value.find(r => r.item.id === selected.value))
const item = computed(() => row.value?.item)
const groups = computed(() => {
  const excluded = new Set([item.value?.id,...tree(item.value?.children ?? []).map(r => r.item.id)])
  return rows.value.filter(r => r.item.children?.length && !excluded.has(r.item.id))
})
function dock(e: Event) {
  const bar = model.ensureNav()
  const where = (e.target as HTMLSelectElement).value as Navigation['dock']
  const vertical = where === 'left' || where === 'right'
  bar.dock = where
  bar.direction = vertical ? 'vertical' : 'horizontal'
  bar.width = vertical ? 168 : undefined
  bar.height = vertical ? undefined : 58
  if (where === 'free') bar.frame ??= {x: 20, y: 20, width: 520, height: 56}
}
function newItem(): NavItem {
  return {id: keyOf('link'), title: '我的主题', icon: 'palette', action: 'themes'}
}
function add(group = false, parent?: NavItem) {
  const node: NavItem = group ? {id: keyOf('menu'), title: '新分组', icon: 'menu', children: [newItem()]} : newItem()
  const dest = parent ? parent.children ??= [] : model.ensureNav().items ??= []
  dest.push(node)
  selected.value = node.id
}
function shift(delta: number) {
  if (!row.value) return
  const {list,index} = row.value
  if (index + delta < 0 || index + delta >= list.length) return
  list.splice(index + delta,0,...list.splice(index,1))
}
function removeEmpty(items: NavItem[]) {
  for (let i = items.length - 1; i >= 0; i--) {
    const sub = items[i].children
    if (!sub) continue
    removeEmpty(sub)
    if (!sub.length) items.splice(i,1)
  }
}
function relocate(parent?: string) {
  if (!row.value || !nav.value?.items) return
  const {list,index,item} = row.value
  const dest = parent ? groups.value.find(r => r.item.id === parent)?.item.children : nav.value.items
  if (!dest || list === dest) return
  list.splice(index,1)
  dest.push(item)
  removeEmpty(nav.value.items)
}
function remove() {
  if (!row.value) return
  const {list,index} = row.value
  list.splice(index,1)
  removeEmpty(nav.value?.items ?? [])
  selected.value = ''
}
function reset() {
  dialog.warning({title:'恢复自动导航？', content:'自定义菜单和导航内的图层将被移除，页面内容保留。', positiveText:'恢复', negativeText:'取消',
    onPositiveClick: () => {
      delete model.doc.navigation
      model.editArea('page')
      model.inspector = 'navigation'
      selected.value = ''
    }})
}
</script>
<template>
  <!-- ~ 位置、尺寸与菜单层次 -->
  <section v-if="!nav" class="studio-group studio-stack">
    <strong>自动导航</strong>
    <p class="studio-muted">根据页面列表生成入口。开启自定义后，可以调整位置、添加分组，也能在导航栏内放置控件。</p>
    <button class="studio-btn line" @click="model.editArea('navigation')">自定义导航栏</button>
  </section>
  <template v-else>
    <section class="studio-group studio-stack">
      <div class="studio-fields">
        <label class="studio-field"><span>停靠位置</span>
          <select class="studio-input" :value="nav.dock || 'left'" aria-label="停靠位置" @change="dock">
            <option value="left">左侧</option><option value="right">右侧</option><option value="top">顶部</option>
            <option value="bottom">底部</option><option value="free">浮动</option><option value="hidden">隐藏</option>
          </select>
        </label>
        <label class="studio-field"><span>菜单方向</span>
          <select v-model="nav.direction" class="studio-input">
            <option :value="undefined">跟随停靠</option><option value="vertical">纵向</option><option value="horizontal">横向</option>
          </select>
        </label>
        <template v-if="nav.dock !== 'free'">
          <NumberField label="导航宽度" :value="nav.width" @change="nav.width = $event" />
          <NumberField label="导航高度" :value="nav.height" @change="nav.height = $event" />
        </template>
      </div>
      <FrameFields v-if="nav.dock === 'free'" :node="nav" />
      <button class="studio-btn line" :class="{active:model.area === 'navigation'}" @click="model.editArea(model.area === 'page' ? 'navigation' : 'page')">
        {{ model.area === 'page' ? '在导航栏内添加组件' : '返回编辑页面' }}
      </button>
    </section>
    <section class="studio-group">
      <h4>菜单入口<span class="studio-grow" />
        <button class="studio-ico" title="添加分组" aria-label="添加分组" @click="add(true)"><FolderPlus :size="16" /></button>
        <button class="studio-ico" title="添加入口" aria-label="添加入口" @click="add()"><Plus :size="16" /></button>
      </h4>
      <button v-for="link in rows" :key="link.item.id" class="studio-btn menu-item" :class="{active: link.item.id === selected}"
        :style="{paddingLeft: 4 + Math.min(6,link.depth) * 10 + 'px'}" @click="selected = link.item.id">
        <ChevronRight v-if="link.item.children" :size="13" />
        <span class="studio-truncate">{{ link.item.title || '未命名' }}</span>
        <EyeOff v-if="link.item.hidden" :size="13" />
      </button>
      <div v-if="item && row" :key="item.id" class="studio-stack menu-edit">
        <div class="studio-row">
          <IconPicker v-model="item.icon" /><input v-model="item.title" maxlength="48" class="studio-input" aria-label="入口名称" />
        </div>
        <div class="studio-row">
          <button class="studio-ico" title="上移" :disabled="!row.index" @click="shift(-1)"><ArrowUp :size="15" /></button>
          <button class="studio-ico" title="下移" :disabled="row.index === row.list.length-1" @click="shift(1)"><ArrowDown :size="15" /></button>
          <button class="studio-ico" :title="item.hidden ? '显示' : '隐藏'" @click="item.hidden = !item.hidden"><component :is="item.hidden ? EyeOff : Eye" :size="15" /></button>
          <span class="studio-grow" /><button class="studio-ico danger" title="移除入口" @click="remove"><Trash2 :size="15" /></button>
        </div>
        <div v-if="item.children" class="studio-row">
          <button class="studio-btn line" @click="add(false,item)">添加子项</button>
          <button class="studio-btn line" @click="add(true,item)">添加子组</button>
        </div>
        <TargetField v-else :target="item" required />
        <label v-if="groups.length" class="studio-field"><span>所属分组</span>
          <select class="studio-input" :value="row.parent?.id || ''" @change="relocate(($event.target as HTMLSelectElement).value)">
            <option value="">顶层菜单</option>
            <option v-for="g in groups" :key="g.item.id" :value="g.item.id">{{ g.item.title }}</option>
          </select>
        </label>
      </div>
    </section>
    <LayoutFields :surface="nav" />
    <AppearanceFields :surface="nav" />
    <BackdropFields :surface="nav" title="导航背景" />
    <div class="studio-group"><button class="studio-btn line" @click="reset">恢复自动导航</button></div>
  </template>
</template>
<style scoped>
.menu-item.studio-btn { display: flex; width: 100%; justify-content: flex-start; }
.menu-edit { border-top: 1px solid var(--studio-rule); margin-top: 10px; padding-top: 12px; }
</style>

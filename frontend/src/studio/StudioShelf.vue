<script setup lang="ts">
import {computed, ref} from 'vue'
import {useDialog} from 'naive-ui'
import {Blocks, BookOpen, Box, ChevronDown, Copy, Ellipsis, Eye, EyeOff, FilePlus2, Files,
  House, Layers, LayoutTemplate, LockKeyhole, LockKeyholeOpen, Plus, Search, Trash2} from '@lucide/vue'
import {useStudio} from './store'
import {basic, byType, catalog, comparisonTheme, labelOf} from '../services/theme/catalog'
import {glyph, layerIcons} from '../services/theme/icons'
import type {ThemePage} from '../services/theme/types'
import type {Shelf} from './document'

// =============== 资源栏 ===============
// 说明：组件可单击插入或拖到具体容器。官方模板和手写起点共享目录，插入后按普通图层编辑。
const {model, session, controls, commands, insert} = useStudio()
const dialog = useDialog()
const query = ref('')
const active = ref('encyclopedia')
const collapsed = ref<string[]>([])
const tabs = [
  {id: 'controls' as Shelf, title: '组件', icon: Blocks}, {id: 'pages' as Shelf, title: '页面', icon: Files},
  {id: 'layers' as Shelf, title: '图层', icon: Layers}, {id: 'templates' as Shelf, title: '模板', icon: LayoutTemplate},
]
const categories = [
  {name: '基础组件', keys: ['text','image','icon','button']},
  {name: '形状与装饰', keys: ['rectangle','circle','line','divider','gradient']},
  {name: '布局容器', keys: ['container','group','row','column','grid']},
]
const filter = (v: string) => v.toLowerCase().includes(query.value.trim().toLowerCase())
const basics = computed(() => categories.map(group => ({...group,
  keys: group.keys.filter(k => filter(basic[k] + k))})).filter(group => group.keys.length))
const business = computed(() => catalog.map(module => ({...module, parts: module.parts.filter(p =>
  filter(p.name + module.label + module.id + '.' + p.key))})).filter(module => module.parts.length))
const visibleTree = computed(() => {
  const hiddenParents = new Set<string>()
  return model.tree.filter(row => {
    const parent = 'id' in row.parent ? String(row.parent.id) : ''
    const nested = hiddenParents.has(parent)
    if (nested || collapsed.value.includes(row.node.id)) hiddenParents.add(row.node.id)
    return !nested
  })
})
function toggle(id: string) {
  collapsed.value = collapsed.value.includes(id) ? collapsed.value.filter(key => key !== id) : [...collapsed.value, id]
}
function begin(e: DragEvent, type: string) {
  controls.source = type
  if (e.dataTransfer) { e.dataTransfer.effectAllowed = 'copy'; e.dataTransfer.setData('text/plain', type) }
}
function pageOperation(key: string, p: ThemePage) {
  if (key === 'home') { model.doc.home = p.id; return }
  if (key === 'duplicate') { model.addPage(undefined,p); return }
  if (key === 'delete') {
    dialog.warning({title: '删除页面？', content: '「' + p.title + '」及指向它的导航入口将被移除。可通过撤销恢复。',
      negativeText:'取消', positiveText:'删除页面', onPositiveClick: () => model.deletePage(p.id)})
    return
  }
  model.movePage(p.id, key === 'up' ? -1 : 1)
}
</script>

<template>
  <!-- ~ 组件、页面、图层和官方起点 -->
  <aside class="shelf">
    <nav class="studio-tabs" aria-label="设计资源">
      <button v-for="tab in tabs" :key="tab.id" :title="tab.title" :class="{active: model.shelf === tab.id}"
        @click="model.shelf = tab.id; query = ''"><component :is="tab.icon" :size="14" />{{ tab.title }}</button>
    </nav>
    <div v-if="model.shelf === 'controls' || model.shelf === 'templates'" class="find">
      <n-input v-model:value="query" clearable size="small" :placeholder="model.shelf === 'controls' ? '查找组件或页面' : '查找官方模板'">
        <template #prefix><Search :size="14" /></template>
      </n-input>
    </div>
    <div v-if="model.shelf === 'controls'" class="studio-scroll">
      <section v-for="group in basics" :key="group.name" class="tool-group">
        <h4>{{ group.name }}</h4>
        <div class="tile-list">
          <button v-for="key in group.keys" :key="key" :data-add="key" class="tile" draggable="true"
            @dragstart="begin($event, key)" @dragend="controls.source = ''" @click="insert(key)">
            <component :is="layerIcons[key]" :size="18" :stroke-width="1.55" />{{ basic[key] }}
          </button>
        </div>
      </section>
      <section v-if="business.length" class="tool-group business">
        <h4>盒子功能 <span class="studio-num">{{ business.length }}</span></h4>
        <div v-for="module in business" :key="module.id">
          <button class="group-title" :aria-expanded="!!query || active === module.id" @click="active = active === module.id ? '' : module.id">
            <ChevronDown :size="14" :class="{folded: !query && active !== module.id}" />{{ module.label }}
            <span class="studio-grow" /><span class="studio-num">{{ module.parts.length }}</span>
          </button>
          <template v-if="query || active === module.id">
            <button v-for="part in module.parts" :key="part.key" :data-add="module.id + '.' + part.key" class="part-btn" draggable="true"
              :title="[module.label, part.name, part.hint].filter(Boolean).join(' · ')" @dragstart="begin($event, module.id + '.' + part.key)"
              @dragend="controls.source = ''" @click="insert(module.id + '.' + part.key)">
              <component :is="layerIcons[part.kind] || Box" :size="15" :stroke-width="1.6" />
              <span class="studio-truncate">{{ part.name }}</span>
              <span class="studio-grow" /><Plus :size="13" />
            </button>
          </template>
        </div>
      </section>
      <p v-if="!basics.length && !business.length" class="studio-empty">没有找到匹配的控件</p>
    </div>

    <div v-else-if="model.shelf === 'pages'" class="studio-scroll pages">
      <div class="studio-row heading">
        <strong>页面</strong><span class="studio-num">{{ model.doc.pages?.length || 0 }}</span><span class="studio-grow" />
        <button class="studio-ico" aria-label="添加页面" title="添加页面" @click="model.addPage()"><Plus :size="17" /></button>
      </div>
      <div v-for="(page,index) in model.doc.pages" :key="page.id" class="studio-row tree-item" :class="{active: page.id === model.current && model.area === 'page'}">
        <button class="studio-row name" @click="model.switchPage(page.id)">
          <component :is="glyph(page.icon || 'dashboard')" :size="15" /><span class="studio-truncate">{{ page.title }}</span>
          <House v-if="page.id === (model.doc.home || model.doc.pages?.[0]?.id)" :size="12" aria-label="首页" />
        </button>
        <n-dropdown trigger="click" :options="[
          {label:'设为首页',key:'home'}, {label:'复制页面',key:'duplicate'}, {label:'上移',key:'up',disabled:!index},
          {label:'下移',key:'down',disabled:index === (model.doc.pages?.length ?? 0)-1}, {label:'删除页面',key:'delete'},
        ]" @select="key => pageOperation(key,page)">
          <button class="studio-ico" aria-label="页面操作"><Ellipsis :size="16" /></button>
        </n-dropdown>
      </div>
      <button class="studio-btn line full" @click="model.shelf = 'templates'"><FilePlus2 :size="15" />从官方模板添加</button>
      <button class="studio-btn full" @click="model.editArea('navigation')"><Layers :size="15" />编辑导航栏</button>
    </div>

    <div v-else-if="model.shelf === 'layers'" class="studio-scroll pages">
      <div class="studio-row heading"><strong class="studio-truncate">{{ model.area === 'page' ? model.page?.title || '页面' : '导航栏' }}</strong>
        <span class="studio-num">{{ model.tree.length }}</span><span class="studio-grow" />
        <button class="studio-ico" aria-label="复制所选" title="复制所选" :disabled="!model.selected.length" @click="commands.duplicate"><Copy :size="14" /></button>
        <button class="studio-ico danger" aria-label="删除所选" title="删除所选" :disabled="!model.editable.length" @click="commands.remove"><Trash2 :size="14" /></button>
      </div>
      <div v-for="row in visibleTree" :key="row.node.id" :style="{paddingLeft: Math.min(row.depth, 6) * 11 + 'px'}"
        class="studio-row tree-item" :class="{active:model.selection.includes(row.node.id), muted:row.hidden}">
        <button v-if="row.node.children?.length" class="fold" aria-label="折叠或展开" @click="toggle(row.node.id)">
          <ChevronDown :size="13" :class="{folded: collapsed.includes(row.node.id)}" />
        </button>
        <button class="studio-row name" :title="labelOf(row.node)" @click="model.select(row.node.id,$event.shiftKey || $event.ctrlKey)">
          <component :is="layerIcons[byType.get(row.node.type)?.part.kind || row.node.type] || Box" :size="15" />
          <span class="studio-truncate">{{ labelOf(row.node) }}</span>
        </button>
        <button class="studio-ico" :aria-label="row.node.locked ? '解锁' : '锁定'" @click="commands.toggle('locked',row.node)">
          <component :is="row.node.locked ? LockKeyhole : LockKeyholeOpen" :size="13" />
        </button>
        <button class="studio-ico" :aria-label="row.node.hidden ? '显示' : '隐藏'" @click="commands.toggle('hidden',row.node)">
          <component :is="row.node.hidden ? EyeOff : Eye" :size="14" />
        </button>
      </div>
      <p v-if="!model.tree.length" class="studio-empty">这里还没有图层。<br />从组件库拖入第一个控件。</p>
    </div>

    <div v-else class="studio-scroll pages">
      <button class="template-row" v-if="!query" @click="session.newWork(comparisonTheme())">
        <BookOpen :size="18" /><span>双图鉴 · 星空对照<small>新建完整示例</small></span><Plus :size="14" />
      </button>
      <p class="studio-muted template-intro">官方模板可拆成独立图层。当前页有内容时会新增页面。</p>
      <button v-for="module in catalog.filter(m => filter(m.label + m.id))" :key="module.id" class="template-row"
        draggable="true" @click="model.insertTemplate(module)" @dragstart="begin($event,'template:' + module.id)" @dragend="controls.source = ''">
        <LayoutTemplate :size="17" /><span>{{ module.label }}</span><Plus :size="14" />
      </button>
    </div>
  </aside>
</template>

<style scoped lang="scss">
.shelf { min-height: 0; display: flex; flex-direction: column; border-right: 1px solid var(--studio-rule); background: var(--studio-side); }
.find { padding: 13px 13px 3px; }
button { cursor: pointer; }
.tool-group { padding: 12px 12px 14px; border-bottom: 1px solid var(--studio-faint);
  h4 { margin: 0 0 9px 2px; font-weight: 600; display: flex; align-items: center; gap: 8px; } }
.tile-list { display: grid; grid-template-columns: repeat(2,minmax(0,1fr)); gap: 6px; }
.tile, .part-btn, .group-title, .template-row {
  color: var(--ds-text-secondary); display: flex; align-items: center; gap: 8px; min-width: 0; border-radius: 4px;
  text-align: left; font-size: 12px;
  svg { flex: none; }
  &:hover { color: var(--ds-brand); background: var(--ds-hover-bg); }
}
.tile { padding: 9px; border: 1px solid var(--studio-faint); cursor: grab; min-height: 43px; }
.business { padding-inline: 10px; }
.group-title { width: 100%; font-size: 13px; font-weight: 500; padding: 7px 5px; }
.part-btn { width: 100%; padding: 7px 8px 7px 26px; cursor: grab; &:not(:hover) > svg:last-child { opacity: 0; } }
.studio-num { color: var(--ds-text-muted); }
.pages { padding: 8px; }
.heading { padding: 5px 6px 10px; }
.tree-item {
  height: 34px; gap: 0; border-radius: 3px;
  &.active { color: var(--ds-brand); background: var(--studio-active); }
  &.muted { color: var(--ds-text-muted); }
  &:not(.active):hover { background: var(--ds-hover-bg); }
  .name { padding: 0 6px; text-align: left; flex: 1; height: 100%; font-size: 12px; svg { flex: none; } }
  .studio-ico { width: 24px; }
}
.folded { transform: rotate(-90deg); }
.fold { width: 15px; }
.full { width: 100%; margin-top: 10px; }
.template-intro { margin: 12px 6px; }
.template-row { padding: 8px; width: 100%; min-height: 48px; gap: 12px; cursor: grab;
  span { flex: 1; font-size: 13px; } small { display: block; font-size: 11px; color: var(--ds-text-muted); } }
@media (max-width: 1310px) { .studio-tabs button svg { display: none; } .tile { padding: 7px 5px; gap: 5px; } }
</style>

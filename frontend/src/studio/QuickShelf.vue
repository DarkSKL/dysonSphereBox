<script setup lang="ts">
import {computed, ref, watch} from 'vue'
import {useDialog} from 'naive-ui'
import {Blocks, ChevronDown, ChevronLeft, Ellipsis, Eye, EyeOff, Files, House, Image, MousePointer2, Orbit,
  PanelLeft, Plus, Search, SquareDashed, Star, Type} from '@lucide/vue'
import {glyph, layerIcons} from '../services/theme/icons'
import {moduleGroups, moduleIcon} from '../services/theme/starter'
import {byType} from '../services/theme/catalog'
import type {ThemePage} from '../services/theme/types'
import {useStudio} from './store'

// =============== 页面与完整模块 ===============
// 页面按用户导航分组，组外的页面保留入口。添加模块只列完整功能，不列内部控件和计数。
const {model, quick, commands, controls, insert} = useStudio()
const dialog = useDialog()
const query = ref('')
const adding = computed(() => quick.tab === 'templates')
const available = computed(() => new Set(quick.modules.map(n => byType.get(n.type)?.module.id)))
const pageList = ref<HTMLElement>()
const contentList = ref<HTMLElement>()
const basics = [
  {key:'text', name:'文字', icon:Type}, {key:'image', name:'图片', icon:Image},
  {key:'button', name:'快捷按钮', icon:MousePointer2}, {key:'icon', name:'图标', icon:Star},
  {key:'game.home.scene', name:'戴森球', icon:Orbit},
]
const matches = (v: string) => v.toLowerCase().includes(query.value.trim().toLowerCase())
const tools = computed(() => basics.filter(i => matches(i.name) || (i.key === 'game.home.scene' && matches('球体'))))
const groups = computed(() => moduleGroups.map(group => ({
  label: group.label, items: group.items.filter(m => matches(m.label + m.id)),
})).filter(group => group.items.length))
const blocks = computed(() => {
  const pages = model.doc.pages ?? []
  const groups = new Map<string, ThemePage[]>()
  for (const page of pages) {
    const group = quick.links.find(l => l.item.page === page.id)?.group ?? ''
    if (!groups.has(group)) groups.set(group, [])
    groups.get(group)!.push(page)
  }
  return [...groups]
})
const folded = ref(new Set<string>())
function resetGroups() {
  folded.value = new Set(blocks.value.filter(([name, pages]) => name && !pages.includes(model.page!)).map(([name]) => name))
}
resetGroups()
watch(() => model.doc.pages?.length, resetGroups)
watch(() => model.current, () => {
  const group = blocks.value.find(([, pages]) => pages.includes(model.page!))?.[0]
  if (group) folded.value.delete(group)
}, {immediate: true})
watch(() => quick.tab, () => { query.value = '' })
watch([() => model.current, () => quick.tab], () => {
  pageList.value?.querySelector('.entry.active')?.scrollIntoView({block:'nearest'})
}, {flush:'post'})
watch(() => quick.active?.id, () => {
  contentList.value?.querySelector('.entry.active')?.scrollIntoView({block:'nearest'})
}, {flush:'post'})
function operate(action: string, p: ThemePage) {
  if (action === 'start') model.transaction(() => { model.doc.home = p.id })
  else if (action === 'copy') model.addPage(undefined, p)
  else if (action === 'remove') {
    dialog.warning({title: '删除「' + p.title + '」？', content: '这一页和它的导航入口将一起移除。删除后可以撤销。',
      negativeText: '取消', positiveText: '删除页面', onPositiveClick: () => model.deletePage(p.id)})
  } else model.movePage(p.id, action === 'up' ? -1 : 1)
}
function actions(p: ThemePage, pages: ThemePage[]) {
  const all = model.doc.pages ?? []
  const index = all.indexOf(p)
  return [
    {label:'设为首页', key:'start', disabled:(model.doc.home ?? all[0]?.id) === p.id},
    {label:'复制页面', key:'copy', disabled: all.length >= 64},
    {label:'上移', key:'up', disabled:!pages.includes(all[index-1])},
    {label:'下移', key:'down', disabled:!pages.includes(all[index+1])},
    {label:'删除页面', key:'remove'},
  ]
}
function drag(e: DragEvent, key: string) {
  controls.source = key
  if (e.dataTransfer) { e.dataTransfer.effectAllowed = 'copy'; e.dataTransfer.setData('text/plain', key) }
}
function select(id: string) { model.editArea('page'); model.select(id) }
</script>
<template>
  <!-- ~ 已有页面与本页内容 -->
  <aside class="quick-shelf">
    <nav class="studio-tabs" aria-label="简易资源">
      <button :class="{active: quick.tab !== 'modules'}" @click="quick.tab = 'pages'"><Files :size="15" />页面</button>
      <button :class="{active: quick.tab === 'modules'}" @click="quick.tab = 'modules'"><Blocks :size="15" />加模块</button>
    </nav>
    <template v-if="quick.tab === 'pages'">
      <div ref="pageList" class="studio-scroll page-list">
        <template v-for="[name, pages] in blocks" :key="name">
          <button v-if="name" class="list-item folder" :aria-expanded="!folded.has(name)"
            @click="folded.has(name) ? folded.delete(name) : folded.add(name)">
            <ChevronDown :size="15" :class="{folded:folded.has(name)}" />{{ name }}
          </button>
          <template v-if="!folded.has(name)">
            <div v-for="page in pages" :key="page.id" class="entry" :class="{active:model.current === page.id, indent: name}">
              <button class="list-item" :aria-current="model.current === page.id ? 'page' : undefined" :title="page.title" @click="quick.showPage(page.id)">
                <component :is="glyph(page.icon || 'dashboard')" :size="16" />
                <span class="studio-truncate">{{ page.title || '未命名页面' }}</span>
                <House v-if="page.id === (model.doc.home ?? model.doc.pages?.[0]?.id) && page.icon !== 'house'" :size="12" aria-label="首页" />
              </button>
              <n-dropdown trigger="click" :options="actions(page,pages)" @select="key => operate(key,page)">
                <button class="studio-ico" :aria-label="page.title+'的页面操作'" title="复制、排序或删除页面"><Ellipsis :size="16" /></button>
              </n-dropdown>
            </div>
          </template>
        </template>
        <button class="studio-btn line add-page" :disabled="(model.doc.pages?.length ?? 0) >= 64" @click="quick.tab = 'templates'"><Plus :size="15" />添加页面</button>
      </div>
      <section v-if="model.page" class="contents">
        <h4 class="studio-row">本页内容<span class="studio-grow" /><button class="studio-ico" aria-label="往本页加模块" title="往本页加模块" @click="quick.tab='modules'"><Plus :size="16" /></button></h4>
        <div ref="contentList" class="studio-scroll">
          <div v-for="node in model.page.children" :key="node.id" class="entry" :class="{active: quick.active?.id === node.id}">
            <button class="list-item" :class="{dim:node.hidden}" @click="select(node.id)" :title="quick.label(node)">
              <component :is="byType.has(node.type) ? glyph(moduleIcon(byType.get(node.type)!.module.id)) : layerIcons[node.type] || Blocks" :size="15" />
              <span class="studio-truncate">{{ quick.label(node) }}</span>
            </button>
            <button class="studio-ico" :aria-label="(node.hidden?'显示':'隐藏')+quick.label(node)" :title="node.hidden?'显示':'隐藏'"
              :disabled="node.locked" @click="commands.toggle('hidden',node)"><component :is="node.hidden?EyeOff:Eye" :size="15" /></button>
          </div>
          <button v-if="!model.page.children?.length" class="studio-btn" @click="quick.tab='modules'">添加第一个模块</button>
        </div>
      </section>
      <button class="studio-btn edit-nav" @click="quick.showPage(); model.inspector='navigation'"><PanelLeft :size="15" />调整导航栏</button>
    </template>

    <!-- ~ 加页和加模块互斥，收藏在作品中的模板始终可返回页面列表 -->
    <div v-else class="studio-scroll pick">
      <button class="studio-btn" @click="quick.tab='pages'"><ChevronLeft :size="15" />返回页面</button>
      <h4>{{ adding ? '新建一页' : '加到「' + (model.page?.title || '新页面') + '」' }}</h4>
      <n-input v-model:value="query" size="small" clearable :placeholder="adding ? '查找页面模板' : '查找模块'">
        <template #prefix><Search :size="14" /></template>
      </n-input>
      <button v-if="adding && matches('空白页')" class="list-item blank" @click="quick.addPage()"><SquareDashed :size="16" />空白页</button>
      <div v-if="!adding && tools.length" class="add-tools">
        <button v-for="item in tools" :key="item.key" class="studio-btn line"
          draggable="true" @dragstart="drag($event,item.key)" @dragend="controls.source=''" @click="insert(item.key)">
          <component :is="item.icon" :size="15" />{{ item.name }}
        </button>
      </div>
      <section v-for="group in groups" :key="group.label">
        <h5>{{ group.label }}</h5>
        <button v-for="m in group.items" :key="m.id" class="list-item" :draggable="!adding"
          :title="!adding && available.has(m.id) ? '本页已有，可再加一份独立的' + m.label : m.label"
          :data-quick-add="m.id" @dragstart="drag($event,'module:'+m.id)" @dragend="controls.source=''"
          @click="adding ? quick.addPage(m.id) : quick.addModule(m.id)">
          <component :is="glyph(moduleIcon(m.id))" :size="16" /><span class="studio-truncate">{{ m.label }}</span><span class="studio-grow" />
          <small v-if="!adding && available.has(m.id)">再加一份</small><Plus :size="14" />
        </button>
      </section>
      <p v-if="!groups.length && !(adding ? matches('空白页') : tools.length)" class="studio-empty">没有匹配项，换个词试试</p>
    </div>
  </aside>
</template>
<style lang="scss" scoped>
.quick-shelf { display: flex; min-height: 0; flex-direction: column; background: var(--studio-side); border-right: 1px solid var(--studio-rule); }
.page-list, .pick { padding: 11px 12px 14px; }
.entry { display: flex; align-items: center; border-radius: 4px; padding-right: 3px; }
.list-item {
  padding: 7px 10px; min-height: 35px; font-size: 13px; min-width: 0; text-align: left;
  display: flex; align-items: center; gap: 10px; cursor: pointer; width: 100%; border-radius: 4px;
  svg { flex: none; stroke-width: 1.65; }
  &.dim { color: var(--ds-text-muted); }
}
.entry .list-item { flex: 1; }
.entry.indent { padding-left: 16px; }
.entry:hover, .list-item:hover { background: var(--ds-hover-bg); color: var(--ds-brand); }
.entry:hover .list-item, .entry.active .list-item { background: none; }
.entry.active { background: var(--studio-active); color: var(--ds-brand); font-weight: 600; }
.entry:not(.active):not(:hover):not(:focus-within) .studio-ico { color: var(--ds-text-muted); }
.add-page { width: 100%; margin-top: 10px; min-height: 33px; }
.folder { color: var(--ds-text-secondary); .folded { transform: rotate(-90deg); } }
.contents {
  display: flex; flex-direction: column; flex: none; max-height: 31%; min-height: 0;
  padding: 10px 12px 12px; border-top: 1px solid var(--studio-faint);
  h4 { font-weight: 600; margin: 0 0 4px 8px; }
  .list-item { font-size: 12px; }
}
.edit-nav { margin: 0 12px 12px; min-height: 34px; }
.pick {
  .list-item { gap: 6px; small { white-space: nowrap; color: var(--ds-text-secondary); } }
  > .studio-btn { padding: 0; font-size: 12px; }
  h4 { margin: 9px 0 12px; font-weight: 600; overflow-wrap: anywhere; }
  h5 { font-size: 12px; color: var(--ds-text-muted); margin: 12px 7px 4px; font-weight: 500; }
  section + section { margin-top: 6px; border-top: 1px solid var(--studio-faint); }
  .blank { margin-top: 10px; }
}
.add-tools { display: grid; grid-template-columns: repeat(2,minmax(0,1fr)); margin-top: 12px; gap: 6px;
  button { min-height: 36px; padding-inline: 2px; }
  button:last-child:nth-child(odd) { grid-column: 1 / -1; }
}
</style>

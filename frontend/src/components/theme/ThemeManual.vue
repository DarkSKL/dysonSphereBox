<script setup lang="ts">
import {computed, ref} from 'vue'
import {useMessage} from 'naive-ui'
import {ArrowLeft, Check, Copy, Search} from '@lucide/vue'
import MarkdownIt from 'markdown-it'
import {ClipboardSetText} from '../../../wailsjs/runtime/runtime'
import guide from '../../../../guide/themes/主题编写手册.md?raw'
import {authoringSchema} from '../../services/theme/authoring'
import {starterTheme} from '../../services/theme/starter'
import {actionLabels, blankTheme, catalog, comparisonTheme, officialTheme} from '../../services/theme/catalog'
import {glyphs} from '../../services/theme/icons'
import {itemTypes} from '../../services/theme/items'

// =============== 开放手册 ===============
// 说明：随程序发布，可离线查阅。仅提供官方空白起点、预设和规范，不读取或导出用户作品。
const emit = defineEmits<{back: []}>()
const sections = ['编写指南', '起始配置', '控件目录', '格式规范']
const tab = ref(0)
const selected = ref('intro')
const query = ref('')
const copied = ref('')
const message = useMessage()
const schema = computed(authoringSchema)
const html = new MarkdownIt({html: false, linkify: false}).render(guide)
const options = [
  {label: '入门 · 观测台', value: 'intro'}, {label: '盒子原版布局', value:'box'}, {label: '空白画布', value: 'blank'},
  {label: '双图鉴 · 星空对照', value: 'compare'}, {label: '本地背景', value: 'background'},
  {label: '导航搜索 · 模组工作台', value: 'market'},
  {label: '透明首页', value: 'transparent'},
  {label: '自定义顶部栏 · 星海顶栏', value: 'titleBar'},
  ...catalog.map(module => ({label: '官方 · ' + module.label, value: module.id})),
]
const starts = new Map(Array.from(guide.matchAll(/```json\s+([\s\S]*?)```/g), hit => [JSON.parse(hit[1]).name as string, hit[1].trim()]))
const names: Record<string, string> = {intro:'观测台', background:'星空', market:'模组工作台', transparent:'透明首页', titleBar:'星海顶栏'}
const example = computed(() => {
  const id = selected.value
  if (names[id]) return starts.get(names[id]) ?? ''
  const doc = id === 'box' ? starterTheme() : id === 'blank' ? blankTheme() : id === 'compare' ? comparisonTheme()
    : officialTheme(catalog.find(module => module.id === id)!)
  return JSON.stringify(doc, null, 2)
})
const filtered = computed(() => {
  const q = query.value.trim().toLowerCase()
  return catalog.map(m => ({...m, parts: m.parts.filter(p =>
    (m.label + m.id + '.' + p.key + p.name).toLowerCase().includes(q))})).filter(m => m.parts.length)
})
async function copy(value: string) {
  try {
    const runtime = (window as Window & {runtime?: {ClipboardSetText?: unknown}}).runtime
    if (!runtime?.ClipboardSetText || !await ClipboardSetText(value)) await navigator.clipboard.writeText(value)
    copied.value = value
    message.success('已复制')
  } catch { message.warning('无法自动复制，请选中文字后复制') }
}
</script>

<template>
  <!-- ~ 仅渲染内置 Markdown，目录和模板直接读取发布清单 -->
  <section class="manual">
    <header>
      <button type="button" class="manual-back" @click="emit('back')"><ArrowLeft :size="16" />主题编写手册</button>
      <nav><button v-for="(section,i) in sections" :key="section" :class="{active: tab === i}" @click="tab = i">{{ section }}</button></nav>
    </header>
    <article v-if="tab === 0" class="reader" v-html="html" />
    <template v-else-if="tab === 1 || tab === 3">
      <div class="tools">
        <n-select v-if="tab === 1" v-model:value="selected" size="small" :options="options" filterable style="width:245px" />
        <code>{{ tab === 1 ? 'theme.json' : 'theme.schema.json' }}</code>
        <n-button size="small" type="primary" @click="copy(tab === 1 ? example : schema)">
          <template #icon><Check v-if="copied === (tab === 1 ? example : schema)" :size="15" /><Copy v-else :size="15" /></template>
          {{ tab === 1 ? '复制配置' : '复制规范' }}
        </n-button>
      </div>
      <pre class="reader source">{{ tab === 1 ? example : schema }}</pre>
    </template>
    <template v-else>
      <div class="tools">
        <n-input v-model:value="query" size="small" clearable placeholder="按页面、控件名或编号查找">
          <template #prefix><Search :size="15" /></template>
        </n-input>
      </div>
      <article class="reader directory">
        <p>点击编号复制。每个模块也可直接作为 <code>route</code> 的值。</p>
        <h3 v-if="!filtered.length">未找到匹配的业务控件</h3>
        <section v-for="mod in filtered" :key="mod.id">
          <h3>{{ mod.label }} <button @click="copy(mod.id)">{{ mod.id }}</button>
            <n-button size="tiny" quaternary @click="selected = mod.id; tab = 1">查看起始配置</n-button>
          </h3>
          <div class="part" v-for="part in mod.parts" :key="part.key">
            <span>{{ part.name }}<small v-if="part.hint" class="part-note">{{ part.hint }}</small></span>
            <button @click="copy(mod.id + '.' + part.key)">{{ mod.id }}.{{ part.key }}</button>
            <div v-if="itemTypes.has(mod.id + '.' + part.key)" class="item-keys">
              <span>条目模板 <code>items.parts</code></span>
              <button v-for="(entry,id) in itemTypes.get(mod.id + '.' + part.key)?.parts" :key="id"
                @click="copy(String(id))">{{ entry.name }} · {{ id }}</button>
              <span v-if="itemTypes.get(mod.id + '.' + part.key)?.grid">可设置 minWidth 和 gap</span>
            </div>
          </div>
        </section>
        <h3>快捷动作</h3>
        <div v-for="(name,id) in actionLabels" :key="id" class="part"><span>{{ name }}</span><button @click="copy(id)">{{ id }}</button></div>
        <h3>图标</h3>
        <div class="icon-index">
          <button v-for="(symbol,id) in glyphs" :key="id" @click="copy(id)"><component :is="symbol" :size="18" />{{ id }}</button>
        </div>
      </article>
    </template>
  </section>
</template>

<style scoped lang="scss">
.manual { display: flex; flex: 1; min-height: 0; flex-direction: column; }
header, nav, .tools, .manual-back { display: flex; align-items: center; gap: 10px; }
header { justify-content: space-between; padding: 0 22px; border-bottom: 1px solid var(--ds-border-subtle); }
.manual-back { font-size: 14px; font-weight: 600; }
button { cursor: pointer; }
nav button { padding: 14px 10px; color: var(--ds-text-secondary); font-size: 13px; border-bottom: 2px solid transparent; }
nav button.active { border-color: var(--ds-brand); color: var(--ds-brand); }
.tools { padding: 14px 24px; border-bottom: 1px solid var(--ds-border-subtle); }
.tools code { margin-right: auto; }
.reader { flex: 1; overflow: auto; padding: 15px 34px 40px; line-height: 1.8; user-select: text; font-size: 14px; }
.reader :deep(h1) { font-size: 23px; font-weight: 650; margin: 10px 0 14px; }
.reader :deep(h2) { font-size: 17px; font-weight: 600; margin: 28px 0 12px; }
.reader :deep(p), .reader :deep(li) { margin: 9px 0; }
.reader :deep(ul), .reader :deep(ol) { padding-left: 24px; }
.reader :deep(ol) { list-style: decimal; }
.reader :deep(ul) { list-style: disc; }
.reader :deep(code), .reader :deep(pre), .source, code { font: 12px/1.85 var(--ds-font-mono); }
.reader :deep(code) { border-radius: 3px; padding: 2px 4px; background: var(--ds-hover-bg); }
.reader :deep(pre), .source { padding: 16px 22px; overflow: auto; background: var(--ds-bg-app); margin: 0; }
.reader :deep(pre code) { background: none; padding: 0; }
.reader :deep(td), .reader :deep(th) { padding: 8px 12px; border: 1px solid var(--ds-border-default); text-align: left; }
.reader :deep(table) { width: 100%; font-size: 13px; }
.directory {
  h3 { display: flex; align-items: center; gap: 16px; margin: 16px 0 5px; padding: 8px 0; font-weight: 600; border-bottom: 1px solid var(--ds-border-default); }
  .part { display: grid; grid-template-columns: 220px 1fr; padding: 4px 0; }
  .part-note { display: block; margin: 2px 12px 5px 0; line-height: 1.5; font-size: 11px; color: var(--ds-text-muted); }
  .item-keys { grid-column: 1 / -1; display: flex; flex-wrap: wrap; align-items: center; gap: 6px 14px;
    color: var(--ds-text-secondary); font-size: 12px; padding: 6px 10px; background: var(--ds-bg-app); }
  button { text-align: left; font: 12px var(--ds-font-mono); color: var(--ds-brand); &:hover { text-decoration: underline; } }
  .icon-index { display: grid; grid-template-columns: repeat(auto-fill,minmax(112px,1fr)); gap: 10px; }
  .icon-index button { display: flex; align-items: center; gap: 9px; padding: 8px; }
}
@media (max-width: 680px) {
  .manual-back, nav button { white-space: nowrap; }
  header, nav, .tools, .manual-back { gap: 5px; }
  header { padding-inline: 10px; overflow: auto; }
  nav button { padding: 10px 4px; }
  .tools { padding: 8px 12px; }
  .tools :deep(.n-select) { min-width: 0; }
  .reader { padding: 10px 14px 24px; }
  .directory .part { grid-template-columns: minmax(120px, 42%) 1fr; overflow-wrap: anywhere; }
  .directory h3 { flex-wrap: wrap; gap: 6px; }
}
</style>

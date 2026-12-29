<script setup lang="ts">
import {computed, onMounted, ref, watch} from 'vue'
import {ChevronLeft, ChevronRight, Eye, EyeOff, PanelTop, Plus, RotateCcw} from '@lucide/vue'
import {useStudio} from './store'
import {windowPainted} from '../services/theme/background'
import {defaultTitleBar, isTitleAction, titleHeight, titleKinds, titleLabels, titleOpacity, titleSize,
  titleZone, titleZoneLabels, titleZones} from '../services/theme/title-bar'
import type {TitleBar, TitleBarItem, TitleBarKind, TitleBarZone} from '../services/theme/types'
import ColorField from './ColorField.vue'
import RangeField from './RangeField.vue'

// =============== 顶部栏设置 ===============
// 画布直接点选、面板列表和简洁预设共用一份配置。移动只改变同区顺序，隐藏保留原有样式。
const {model} = useStudio()
const root = ref<HTMLElement>()
const bar = computed(() => model.doc.titleBar ?? defaultTitleBar())
const selection = computed(() => model.titleSelection)
const chosen = computed(() => titleKinds.find(type => selection.value === type))
const item = computed(() => bar.value.items.find(i => i.type === chosen.value))
const painted = computed(() => windowPainted(model.doc,model.page))
const alpha = computed(() => titleOpacity(bar.value,painted.value))
const groups = computed(() => titleZones.map(zone => ({
  zone, items:bar.value.items.filter(i => !i.hidden && titleZone(i) === zone),
})).filter(g => g.items.length))
const available = computed(() => titleKinds.filter(kind => !bar.value.items.some(i => !i.hidden && i.type === kind)))
const shown = computed(() => groups.value.find(g => g.zone === (item.value && titleZone(item.value)))?.items ?? [])
const pos = computed(() => shown.value.findIndex(i => i.type === chosen.value))
const modes = [{id:'icon',label:'图标'},{id:'text',label:'文字'},{id:'both',label:'图文'}] as const
const windows = [{id:'left',label:'靠左'},{id:'right',label:'靠右'}] as const
const placements = [{id:'normal',label:'原版排列'},{id:'center',label:'标题居中'},{id:'simple',label:'精简'}] as const
function scrollTop() {
  const panel = root.value?.closest('.studio-scroll')
  if (panel) panel.scrollTop = 0
}
onMounted(scrollTop)
watch(selection,scrollTop,{flush:'post'})
function patch(values:Partial<TitleBar>) { Object.assign(model.ensureTitle(),values) }
function ensure(type:TitleBarKind) {
  const target = model.ensureTitle()
  const found = target.items.find(i => i.type === type)
  if (found) return found
  target.items.push({type})
  return target.items[target.items.length-1]
}
function edit(values:Partial<TitleBarItem>) {
  if (chosen.value) Object.assign(ensure(chosen.value), values)
}
function change(type:TitleBarKind, show:boolean) {
  model.transaction(() => {
    const value = ensure(type)
    if (show) delete value.hidden
    else value.hidden = true
  })
  if (show) model.openTitle(type)
}
function place(align:TitleBarZone) {
  if (chosen.value && item.value && titleZone(item.value) !== align) model.moveTitle(chosen.value,align)
}
function reorder(step:number) {
  if (!chosen.value || !item.value || !shown.value[pos.value + step]) return
  const next = pos.value + (step < 0 ? -1 : 2)
  model.moveTitle(chosen.value,titleZone(item.value),shown.value[next]?.type)
}
function arrange(mode:typeof placements[number]['id']) {
  model.transaction(() => {
    const target = model.ensureTitle()
    const order = defaultTitleBar().items.map(i => i.type)
    const visible = mode === 'simple' ? ['brand','themes','toggleMode'] : order
    const all = [...order,...target.items.map(i=>i.type).filter(type=>!order.includes(type))]
    target.items = all.map(type => {
      const original = target.items.find(i=>i.type===type)
      const value:TitleBarItem = {...original,type}
      delete value.align
      if (mode === 'center' && (type === 'brand' || type === 'pageTitle')) value.align = 'center'
      if (visible.includes(type)) delete value.hidden
      else value.hidden = true
      return value
    })
    target.windowSide = 'right'
  })
  model.openTitle()
}
function reset() {
  model.transaction(() => { model.doc.titleBar = defaultTitleBar() })
  model.openTitle()
}
function setColor(color?:string) {
  model.transaction(() => {
    if (!color) patch({backgroundColor:undefined,backgroundOpacity:undefined})
    else patch({backgroundColor:color,backgroundOpacity:alpha.value || 1})
  })
}
</script>

<template>
  <!-- ~ 先看选中项，所有入口均可在下面的列表中找回 -->
  <div ref="root" class="title-fields">
    <section v-if="selection !== 'bar'" class="studio-group studio-stack selected-fields">
      <div class="studio-row">
        <button class="studio-ico" aria-label="返回顶部栏设置" title="返回顶部栏设置" @click="model.openTitle()"><ChevronLeft :size="16" /></button>
        <strong>{{ chosen ? titleLabels[chosen] : '窗口按钮' }}</strong><span class="studio-grow" />
        <button v-if="chosen" class="studio-btn line" :aria-label="(item && !item.hidden ? '隐藏' : '显示')+titleLabels[chosen]"
          @click="change(chosen,!item || !!item.hidden)">{{ item && !item.hidden ? '隐藏' : '显示' }}</button>
      </div>
      <template v-if="selection==='window'">
        <p class="studio-muted">最小化、最大化和关闭始终在一起。</p>
        <div class="choices">
          <button v-for="w in windows" :key="w.id" class="studio-btn line" :class="{active:(bar.windowSide || 'right')===w.id}"
            @click="patch({windowSide:w.id})">{{ w.label }}</button>
        </div>
      </template>
      <template v-else-if="chosen && item && !item.hidden">
        <label v-if="chosen==='brand' || chosen==='pageTitle'" class="studio-field">
          <span>{{ chosen==='brand' ? '标题文字' : '页面名称' }}</span>
          <input class="studio-input" maxlength="48" :value="item.text" :placeholder="chosen==='brand' ? 'DSBOX' : '自动跟随当前页面'"
            @input="edit({text:($event.target as HTMLInputElement).value || undefined})" />
        </label>
        <div v-if="isTitleAction(chosen)" class="choices" role="group" aria-label="按钮样式">
          <button v-for="mode in modes" :key="mode.id" class="studio-btn line" :class="{active:(item.display || 'icon')===mode.id}"
            @click="edit({display:mode.id})">{{ mode.label }}</button>
        </div>
        <div class="choices" role="group" aria-label="顶部栏位置">
          <button v-for="zone in titleZones" :key="zone" class="studio-btn line" :class="{active:titleZone(item)===zone}"
            @click="place(zone)">{{ titleZoneLabels[zone] }}</button>
        </div>
        <div v-if="shown.length>1" class="choices">
          <button class="studio-btn line" :disabled="pos<=0" @click="reorder(-1)"><ChevronLeft :size="14" />往左移</button>
          <button class="studio-btn line" :disabled="pos===shown.length-1" @click="reorder(1)">往右移<ChevronRight :size="14" /></button>
        </div>
        <RangeField label="大小" :min="10" :max="26" unit="px" :value="item.size ?? titleSize(chosen)" @change="edit({size:$event})" />
        <ColorField label="颜色" :value="item.color" presets opaque @change="edit({color:$event})" />
        <p v-if="chosen==='themes'" class="studio-muted">这是切换和恢复主题的入口，保存时必须可见。</p>
        <p v-if="chosen==='version'" class="studio-muted">随盒子显示真实版本，有更新时可以点这里查看。</p>
      </template>
      <p v-else class="studio-muted">已隐藏，重新显示后会保留原来的设置。</p>
    </section>
    <template v-else>
      <section class="studio-group">
        <div class="studio-row bar-heading">
          <strong>顶部栏</strong><span class="studio-grow" />
          <button class="studio-btn" title="恢复盒子默认顶部栏，可撤销" @click="reset"><RotateCcw :size="13" />恢复默认</button>
        </div>
        <p class="studio-muted">点击标题或按钮改样式，拖动换位置。所有页面共用这一栏。</p>
        <div class="choices">
          <button v-for="preset in placements" :key="preset.id" class="studio-btn line" @click="arrange(preset.id)">{{ preset.label }}</button>
        </div>
      </section>
      <section class="studio-group studio-stack">
        <div class="studio-row">
          <strong>顶部背景</strong><span class="studio-grow" />
          <button class="studio-btn line" :class="{active:bar.backgroundColor==null && bar.backgroundOpacity==null}"
            @click="setColor()">跟随背景</button>
          <button class="studio-btn line" :class="{active:bar.backgroundOpacity===0}" @click="patch({backgroundOpacity:0})">透明</button>
        </div>
        <p class="studio-muted">{{ painted ? '图片和视频会从窗口上沿铺到底。' : '在「全局」或页面里设置背景，就会铺满顶部。' }}</p>
        <RangeField label="顶部底色透明度" :value="Math.round((1-alpha)*100)" @change="patch({backgroundOpacity:(100-$event)/100})" />
        <ColorField label="顶部底色" :value="bar.backgroundColor" opaque @change="setColor" />
        <ColorField label="文字和图标" :value="bar.color" presets opaque @change="patch({color:$event})" />
      </section>
    </template>
    <section class="studio-group title-list">
      <h4>栏内内容<span class="studio-grow" /><button v-if="selection!=='bar'" class="studio-btn" @click="model.openTitle()">整栏设置</button></h4>
      <div v-for="group in groups" :key="group.zone">
        <p class="studio-muted">{{ titleZoneLabels[group.zone] }}</p>
        <div v-for="part in group.items" :key="part.type" class="studio-row part-row" :class="{current:selection===part.type}">
          <button class="studio-btn choose" :aria-label="'编辑'+titleLabels[part.type]" @click="model.openTitle(part.type)">
            {{ titleLabels[part.type] }}
            <small v-if="part.type==='themes'">必留</small>
            <span v-if="part.type==='brand'" class="studio-muted studio-truncate">{{ part.text || 'DSBOX' }}</span>
          </button>
          <button class="studio-ico" :aria-label="'隐藏'+titleLabels[part.type]" :title="'隐藏'+titleLabels[part.type]"
            @click="change(part.type,false)"><Eye :size="15" /></button>
        </div>
      </div>
      <div class="studio-row part-row" :class="{current:selection==='window'}">
        <button class="studio-btn choose" @click="model.openTitle('window')"><PanelTop :size="14" />窗口按钮<span class="studio-grow" />
          <span class="studio-muted">{{ titleZoneLabels[bar.windowSide || 'right'] }}</span><ChevronRight :size="14" /></button>
      </div>
      <template v-if="available.length">
        <p class="studio-muted"><EyeOff :size="13" />可添加</p>
        <div class="extras">
          <button v-for="kind in available" :key="kind" class="studio-btn line" :aria-label="'添加'+titleLabels[kind]"
            @click="change(kind,true)"><Plus :size="13" />{{ titleLabels[kind] }}</button>
        </div>
      </template>
    </section>
    <section v-if="selection==='bar'" class="studio-group studio-stack">
      <strong>尺寸和边线</strong>
      <RangeField label="顶部栏高度" :min="40" :max="88" unit="px" :value="titleHeight(bar)" @change="patch({height:$event})" />
      <RangeField label="按钮间距" :max="20" unit="px" :value="bar.gap ?? 7" @change="patch({gap:$event})" />
      <RangeField label="按钮圆角" :max="24" unit="px" :value="bar.radius ?? 4" @change="patch({radius:$event})" />
      <label class="studio-check"><input type="checkbox" :checked="bar.divider ?? !painted"
        @change="patch({divider:($event.target as HTMLInputElement).checked})" />显示底部分隔线</label>
    </section>
  </div>
</template>

<style scoped>
.title-fields .studio-btn { padding-inline:6px; font-size:12px; }
.title-fields p { margin:0; line-height:1.65; }
.bar-heading { margin-bottom:4px; }
.bar-heading + p { margin-bottom:10px; }
.choices { display:flex; gap:4px; }
.choices .studio-btn { flex:1; min-width:0; padding:4px 2px; }
.choices .active { border-color:currentColor; }
.title-list p { display:flex; align-items:center; gap:5px; margin:8px 0 3px; }
.title-list .choose { flex:1; justify-content:flex-start; min-width:0; font-size:13px; }
.part-row { border-radius:4px; min-height:31px; }
.part-row.current { background:var(--studio-active); }
.part-row small { color:var(--ds-text-secondary); font-size:11px; }
.extras { display:flex; gap:5px; flex-wrap:wrap; }
</style>

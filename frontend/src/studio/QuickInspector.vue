<script setup lang="ts">
import {computed} from 'vue'
import {ChevronLeft, Columns2, Copy, Crop, House, RotateCcw, Rows2, Trash2} from '@lucide/vue'
import {useStudio} from './store'
import {byType} from '../services/theme/catalog'
import type {Appearance, Layer, Surface} from '../services/theme/types'
import {initialSphereX, sphereFrame} from '../services/theme/sphere-frame'
import {homeScene, innerLevel} from '../services/theme/background'
import QuickBackground from './QuickBackground.vue'
import QuickNavigation from './QuickNavigation.vue'
import TitleBarFields from './TitleBarFields.vue'
import HomeFields from './HomeFields.vue'
import IconPicker from './IconPicker.vue'
import TargetField from './TargetField.vue'
import RangeField from './RangeField.vue'
import ColorField from './ColorField.vue'

// =============== 面向页面和功能的调整 ===============
// 只展示当前对象的常用操作。进阶编辑沿用同一选区与撤销记录，返回时保留完整配置。
const {model, quick, commands, session} = useStudio()
const page = computed(() => model.page)
const selected = computed(() => quick.active)
const layer = computed(() => selected.value || quick.sole)
const official = computed(() => byType.get(selected.value?.type ?? ''))
const title = computed(() => selected.value ? quick.label(selected.value) : page.value?.title)
const home = computed(() => selected.value ? selected.value.type === 'game.home.results' ? selected.value : undefined : quick.home)
const showScene = computed(() => home.value && homeScene(home.value, innerLevel(page.value, innerLevel(model.doc))).opacity > 0)
const linked = computed(() => quick.links.find(l => l.item.page === page.value?.id))
const start = computed(() => page.value?.id === (model.doc.home || model.doc.pages?.[0]?.id))
const panel = computed(() => model.inspector === 'properties' ? 'here' : model.inspector === 'navigation' ? 'nav' : model.inspector)
function openTab(tab: 'theme'|'navigation'|'properties') {
  model.editArea('page')
  model.inspector = tab
}
function set<K extends keyof Appearance>(object: Surface, key: K, value: Appearance[K]) {
  if (value == null) {
    if (object.style) delete object.style[key]
  } else (object.style ??= {})[key] = value
}
async function changeImage(node: Layer) {
  const asset = await session.pick()
  if (asset && node === selected.value) (node.props ??= {}).source = asset
}
function placeSphere(x?: number) {
  const node = selected.value
  if (node?.type !== 'game.home.scene' || node.locked) return
  // 选靠左、居中或靠右只调整水平方向。还原时才重置大小和纵向位置。
  const row = model.lookup.get(node.id)
  const parent = row && commands.plane(row.parent)
  let frame = sphereFrame(x ?? initialSphereX(page.value?.children))
  if (x != null && row && parent?.clientWidth && parent.clientHeight && quick.freelyMovable(node)) {
    const box = commands.measure(row)
    const w = box.width / parent.clientWidth, h = box.height / parent.clientHeight
    if (w > 0 && w <= 1 && h > 0 && h <= 1) {
      frame = sphereFrame(x, (box.y + box.height / 2) / parent.clientHeight, w, h)
    }
  }
  model.transaction(() => { node.frame = frame })
}
function showDetails() {
  quick.changeMode(false)
  model.shelf = selected.value ? 'layers' : 'pages'
}
</script>
<template>
  <!-- ~ 本页 / 导航栏 / 全部页面 -->
  <aside class="quick-inspector">
    <nav class="studio-tabs" aria-label="常用设置">
      <button :class="{active:panel==='here'}" @click="openTab('properties')">本页</button>
      <button :class="{active:panel==='nav'}" @click="openTab('navigation')">导航栏</button>
      <button :class="{active:panel==='titleBar'}" @click="model.openTitle()">顶部栏</button>
      <button :class="{active:panel==='theme'}" @click="openTab('theme')">全局</button>
    </nav>
    <div :key="panel + (panel==='here' ? selected?.id || page?.id || '' : '')" class="studio-scroll">
      <TitleBarFields v-if="panel==='titleBar'" />
      <template v-else-if="panel==='theme'">
        <QuickBackground :surface="model.doc" title="全局背景" />
        <section class="studio-group studio-stack">
          <p class="studio-muted">有单独背景的页面会保留自己的设置。</p>
          <ColorField label="默认文字颜色" :value="model.doc.style?.color" @change="set(model.doc,'color',$event)" />
          <ColorField label="强调色" :value="model.doc.style?.accent" @change="set(model.doc,'accent',$event)" />
          <label class="studio-field"><span>打开盒子时显示</span>
            <select class="studio-input" aria-label="打开盒子时显示" v-model="model.doc.home">
              <option :value="undefined">第一个页面</option>
              <option v-for="p in model.doc.pages" :key="p.id" :value="p.id">{{ p.title }}</option>
            </select>
          </label>
        </section>
      </template>
      <QuickNavigation v-else-if="panel==='nav'" />
      <template v-else-if="page">
        <section v-if="!selected" class="studio-group studio-stack">
          <div class="studio-row">
            <strong>页面名称</strong><span class="studio-grow" />
            <button class="studio-btn small" :class="{active:start}" @click="model.doc.home=page.id">
              <House :size="13" />{{ start?'当前首页':'设为首页' }}
            </button>
          </div>
          <div class="studio-row">
            <IconPicker :model-value="page.icon" @update:model-value="quick.setPageIcon" />
            <input class="studio-input" aria-label="页面名称" :value="page.title" maxlength="48"
              @input="model.renamePage(($event.target as HTMLInputElement).value)"
              @blur="!page.title.trim() && model.renamePage('未命名页面')" />
          </div>
          <label v-if="model.doc.navigation?.dock !== 'hidden' && (model.doc.navigation || (model.doc.pages?.length || 0)>1)" class="studio-check">
            <input type="checkbox" :checked="model.doc.navigation ? !!linked && !linked.item.hidden : true" @change="quick.togglePage(page)" />
            在导航栏中显示
          </label>
        </section>
        <section v-else class="studio-group studio-stack selected-info">
          <button class="studio-btn small" @click="openTab('properties')"><ChevronLeft :size="15" />返回页面设置</button>
          <div class="studio-row">
            <strong class="studio-grow studio-truncate" :title="title">{{ title }}</strong>
            <button class="studio-ico" aria-label="复制模块" title="复制" @click="commands.duplicate"><Copy :size="15" /></button>
            <button class="studio-ico danger" aria-label="删除模块" title="删除，可撤销" :disabled="!model.editable.length" @click="commands.remove"><Trash2 :size="15" /></button>
          </div>
          <p v-if="selected.locked" class="studio-muted">已锁定，进入进阶编辑即可解锁。</p>
          <button v-if="selected.hidden" class="studio-btn line" @click="commands.toggle('hidden',selected)">显示这个模块</button>
          <template v-if="!selected.locked && !selected.hidden">
            <label v-if="['text','button','game.home.title'].includes(selected.type)" class="studio-field">
              <span>{{ selected.type === 'button' ? '按钮文字' : '显示文字' }}</span>
              <textarea class="studio-input" maxlength="2000" :value="selected.props?.text ?? (selected.type==='game.home.title' ? '欢迎回来，工程师' : selected.title)"
                @input="(selected.props ??= {}).text=($event.target as HTMLTextAreaElement).value" />
            </label>
            <div v-if="['icon','button'].includes(selected.type)" class="studio-row">
              <span>图标</span><IconPicker :model-value="selected.props?.icon" @update:model-value="(selected.props ??= {}).icon=$event" />
            </div>
            <button v-if="selected.type==='image'" class="studio-btn line" @click="changeImage(selected)">更换图片</button>
            <TargetField v-if="['button','icon','image'].includes(selected.type)" :target="selected" />
            <RangeField v-if="['button','text'].includes(selected.type)" :value="selected.style?.fontSize ?? 14" :min="8" :max="120" unit="px"
              label="文字大小" @change="set(selected,'fontSize',$event)" />
            <button v-if="official?.part.kind==='results' && (selected.frame?.position==='absolute' || page.layout?.type==='free' || selected.frame?.height || selected.frame?.width || selected.frame?.x || selected.frame?.y)"
              class="studio-btn line" @click="quick.fill"><Crop :size="15" />恢复自动大小</button>
          </template>
        </section>
        <template v-if="!selected?.locked && !selected?.hidden">
          <section v-if="selected?.type === 'game.home.scene'" class="studio-group studio-stack">
            <div class="studio-row">
              <strong>球体位置</strong><span class="studio-grow" />
              <button class="studio-btn small" aria-label="还原球体大小和位置" title="还原球体大小和位置" @click="placeSphere()">
                <RotateCcw :size="13" />还原
              </button>
            </div>
            <div class="studio-row">
              <button v-for="(name, i) of ['靠左', '居中', '靠右']" :key="name" class="studio-btn line studio-grow"
                @click="placeSphere([.23, .5, .77][i])">{{ name }}</button>
            </div>
            <p class="studio-muted">拖动球体调整位置，拖动边框调整大小。选好位置后，窗口缩放也能保持相对位置。</p>
          </section>
          <section v-if="quick.canArrange && (!selected || quick.modules.includes(selected))" class="studio-group studio-stack">
            <strong>模块怎么排？</strong>
            <div class="studio-fields">
              <button class="studio-btn line" :class="{active:page.layout?.type==='row'}" @click="quick.arrange('row')"><Columns2 :size="15" />左右并排</button>
              <button class="studio-btn line" :class="{active:page.layout?.type==='column'}" @click="quick.arrange('column')"><Rows2 :size="15" />上下排列</button>
            </div>
          </section>
          <QuickBackground :surface="selected || page" :title="selected?'模块背景':'本页背景'" :home="home"
            :readable="!selected || official?.part.kind === 'results'"
            :inherited="selected && (page.background || page.style?.backgroundColor) ? page : model.doc" :scene="showScene" />
          <HomeFields v-if="home && !home.locked" :node="home" />
          <section class="studio-group studio-stack">
            <ColorField v-if="!home || !selected && !quick.sole || home.locked" :label="selected ? '文字颜色' : '本页文字颜色'"
              presets :value="(selected || page).style?.color" @change="set(selected || page,'color',$event)" />
            <RangeField v-if="layer" label="圆角" :value="layer.style?.radius ?? (byType.has(layer.type) ? 4 : 0)" :max="48" unit="px"
              @change="!layer.locked && set(layer,'radius',$event)" />
            <label v-if="!selected" class="studio-field"><span>窗口大小变化时</span>
              <select v-model="page.adapt" class="studio-input">
                <option value="reflow">自动调整布局</option>
                <option value="scale">整页等比缩放</option>
              </select>
            </label>
          </section>
        </template>
      </template>
      <template v-else>
        <QuickBackground :surface="model.doc" title="全局背景" :scene="innerLevel(model.doc).panel > 0" />
        <section class="studio-group studio-stack">
          <p class="studio-muted">这套主题沿用盒子原有页面，画布展示首页效果。要单独调整某一页，可以从添加页面开始。</p>
          <button class="studio-btn line" @click="quick.tab='templates'">添加页面</button>
        </section>
      </template>
      <button v-if="panel!=='nav' && panel!=='titleBar'" class="studio-btn details" @click="showDetails">更多设置 · 进阶编辑</button>
    </div>
  </aside>
</template>
<style scoped lang="scss">
.quick-inspector { min-width: 0; min-height: 0; display: flex; flex-direction: column; background: var(--studio-side); border-left: 1px solid var(--studio-rule); }
.studio-scroll { scrollbar-gutter: stable; }
.studio-group { gap: 11px; padding: 14px 15px; }
.small { font-size: 12px; min-height: 25px; padding: 2px 6px; }
.selected-info > button { align-self: flex-start; padding-left: 0; }
.details { width: calc(100% - 30px); margin: 14px 15px; font-size: 12px; }
</style>

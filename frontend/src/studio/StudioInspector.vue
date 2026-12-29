<script setup lang="ts">
import {computed} from 'vue'
import {AlignCenterHorizontal, AlignCenterVertical, AlignEndHorizontal, AlignEndVertical, AlignHorizontalSpaceBetween,
  AlignStartHorizontal, AlignStartVertical, AlignVerticalSpaceBetween, ArrowDown, ArrowDownToLine, ArrowUp,
  ArrowUpToLine, Copy, Eye, EyeOff, Group, House, LockKeyhole, LockKeyholeOpen, Plus, Trash2, Ungroup} from '@lucide/vue'
import {useStudio} from './store'
import {allLayers, byType, containers, labelOf, typeTitle} from '../services/theme/catalog'
import {effectiveLayout} from '../services/theme/layout'
import {clearUnused} from './document'
import {asLayer} from './geometry'
import type {Layer} from '../services/theme/types'
import AppearanceFields from './AppearanceFields.vue'
import BackdropFields from './BackdropFields.vue'
import FrameFields from './FrameFields.vue'
import ItemFields from './ItemFields.vue'
import {itemTypes} from '../services/theme/items'
import LayoutFields from './LayoutFields.vue'
import NavigationFields from './NavigationFields.vue'
import TitleBarFields from './TitleBarFields.vue'
import NumberField from './NumberField.vue'
import TargetField from './TargetField.vue'
import IconPicker from './IconPicker.vue'
import HomeFields from './HomeFields.vue'

// =============== 上下文属性栏 ===============
// 说明：空选区编辑当前页面，单选编辑图层，多选显示对齐与分组。总览、导航和页面的作用域相互独立。
const {model, commands, session} = useStudio()
const node = computed(() => model.primary)
const page = computed(() => model.page)
const row = computed(() => model.selected.at(-1))
const official = computed(() => byType.get(node.value?.type ?? ''))
const alignments = [
  ['left','左对齐',AlignStartVertical], ['centerX','水平居中',AlignCenterVertical], ['right','右对齐',AlignEndVertical],
  ['top','顶对齐',AlignStartHorizontal], ['centerY','垂直居中',AlignCenterHorizontal], ['bottom','底对齐',AlignEndHorizontal],
  ['gapX','水平等间距',AlignHorizontalSpaceBetween], ['gapY','垂直等间距',AlignVerticalSpaceBetween],
] as const
const order = [
  ['front','置顶',ArrowUpToLine], ['up','上移一层',ArrowUp], ['down','下移一层',ArrowDown], ['back','置底',ArrowDownToLine],
] as const
const links = computed(() => {
  const layers = allLayers(model.doc)
  return Object.entries(model.doc.instances ?? {}).filter(([,value]) => value === official.value?.module.id)
    .map(([id],i) => ({id,label: (official.value?.module.label ?? '') + ' ' + (i+1) + ' · ' + (id.startsWith('view-') ? id.slice(-4) : id),
      used: layers.some(layer => layer.id !== node.value?.id && layer.type === node.value?.type && layer.instance === id)}))
})
const availableParts = computed(() => {
  const source = node.value
  const group = official.value
  if (!source || !group) return []
  const peers = source.instance ? allLayers(model.doc).filter(item => item.instance === source.instance) : [source]
  const placed = new Set(peers.map(item => item.type))
  const panel = peers.map(item => byType.get(item.type)?.part.panel).find(Boolean)
  return group.module.parts
    .filter(part => !part.panel || !panel || panel === part.panel)
    .map(part => ({type: group.module.id + '.' + part.key, name: part.name}))
    .filter(item => !placed.has(item.type))
})
function addCompanion(event: Event) {
  const select = event.target as HTMLSelectElement
  const type = select.value
  select.value = ''
  if (node.value && !row.value?.locked && availableParts.value.some(part => part.type === type)) {
    commands.add(type, {companion: node.value})
  }
}
function assign(id: string) {
  if (!node.value) return
  const target = node.value
  model.transaction(() => {
    model.assignInstance(target, id)
    clearUnused(model.doc)
  })
}
const activityParts = computed(() => {
  const source = node.value
  if (!source || official.value?.module.id !== 'community.activity') return []
  return source.instance ? allLayers(model.doc).filter(item => item.instance === source.instance) : [source]
})
function setActivity(value: string) {
  for (const item of activityParts.value) {
    const data = item.props ??= {}
    data.slug = value.trim() || undefined
  }
}
function setProp<K extends keyof NonNullable<Layer['props']>>(key: K, value: NonNullable<Layer['props']>[K]) {
  if (!node.value) return
  const data = node.value.props ??= {}
  data[key] = value
}
async function picture() {
  const current = node.value
  const file = await session.pick()
  if (file && node.value === current) setProp('source',file)
}
</script>

<template>
  <!-- ~ 以当前选区为对象更新设计稿 -->
  <aside class="inspector">
    <nav class="studio-tabs" aria-label="设计属性">
      <button :class="{active:model.inspector === 'properties'}" @click="model.inspector = 'properties'">属性</button>
      <button :class="{active:model.inspector === 'navigation'}" @click="model.inspector = 'navigation'">导航</button>
      <button :class="{active:model.inspector === 'titleBar'}" @click="model.openTitle()">顶部栏</button>
      <button :class="{active:model.inspector === 'theme'}" @click="model.inspector = 'theme'">全局</button>
    </nav>
    <div :key="model.inspector + (model.inspector === 'properties' ? node?.id || page?.id || '' : '')" class="studio-scroll">
      <TitleBarFields v-if="model.inspector === 'titleBar'" />
      <template v-else-if="model.inspector === 'theme'">
        <section class="studio-group studio-stack">
          <h4>主题设置</h4>
          <label class="studio-field"><span>作品名称</span><input v-model="model.doc.name" class="studio-input" maxlength="60" /></label>
          <label class="studio-field"><span>默认首页</span>
            <select v-model="model.doc.home" class="studio-input">
              <option :value="undefined">自动选择</option>
              <option v-for="p in model.doc.pages" :key="p.id" :value="p.id">{{ p.title }}</option>
            </select>
          </label>
        </section>
        <BackdropFields :surface="model.doc" expanded title="全局背景" />
        <AppearanceFields :surface="model.doc" expanded />
      </template>
      <NavigationFields v-else-if="model.inspector === 'navigation'" />
      <template v-else-if="node && row">
        <section class="studio-group studio-stack action-block">
          <div class="studio-row">
            <strong class="studio-truncate">{{ model.selected.length > 1 ? '已选 ' + model.selected.length + ' 层' : typeTitle(node.type) }}</strong>
            <span class="studio-grow" />
            <button class="studio-ico" :title="node.locked ? '解锁' : '锁定'" @click="commands.toggle('locked')">
              <component :is="node.locked ? LockKeyhole : LockKeyholeOpen" :size="15" />
            </button>
            <button class="studio-ico" :title="node.hidden ? '显示' : '隐藏'" @click="commands.toggle('hidden')">
              <component :is="node.hidden ? EyeOff : Eye" :size="15" />
            </button>
            <button class="studio-ico" aria-label="复制图层" title="复制图层 (Ctrl + D)" @click="commands.duplicate"><Copy :size="15" /></button>
            <button class="studio-ico danger" aria-label="删除图层" title="删除 (Delete)" :disabled="!model.editable.length" @click="commands.remove"><Trash2 :size="15" /></button>
          </div>
          <div class="studio-row">
            <button v-for="[action,title,icon] in order" :key="action" class="studio-ico" :title="title" :aria-label="title" :disabled="!model.editable.length" @click="commands.order(action)">
              <component :is="icon" :size="15" />
            </button>
            <span class="studio-grow" />
            <button v-if="model.selected.length > 1" class="studio-btn line" title="Ctrl + G" :disabled="!commands.canGroup.value" @click="commands.group"><Group :size="15" />分组</button>
            <button v-else-if="containers.has(node.type)" class="studio-btn line" title="Ctrl + Shift + G" :disabled="row.locked" @click="commands.ungroup"><Ungroup :size="15" />解组</button>
          </div>
          <div v-if="model.selected.length > 1" class="studio-row alignments">
            <button v-for="[action,title,icon] in alignments" :key="action" class="studio-ico" :title="title" :aria-label="title"
              :disabled="!commands.canGroup.value || (action.startsWith('gap') && model.editable.length < 3)" @click="commands.align(action)">
              <component :is="icon" :size="15" />
            </button>
          </div>
          <label v-if="model.containerOptions.length || asLayer(row.parent)" class="studio-field">
            <span>移到容器</span>
            <select class="studio-input" :disabled="row.locked" :value="asLayer(row.parent)?.id || ''" @change="commands.moveTo(($event.target as HTMLSelectElement).value)">
              <option value="">当前画布顶层</option>
              <option v-for="opt in model.containerOptions" :key="opt.node.id" :value="opt.node.id">{{ labelOf(opt.node) }}</option>
            </select>
          </label>
          <label class="studio-field">
            <span>移动到</span>
            <select class="studio-input" aria-label="移动到" :disabled="!model.editable.length" value=""
              @change="commands.transfer(($event.target as HTMLSelectElement).value); ($event.target as HTMLSelectElement).value = ''">
              <option value="" disabled>选择页面或导航栏</option>
              <option v-if="model.area !== 'navigation'" value="navigation">导航栏</option>
              <option v-for="p in model.doc.pages" :key="p.id" :value="'page/' + p.id"
                :disabled="model.area === 'page' && model.current === p.id">{{ p.title }}</option>
            </select>
          </label>
        </section>
        <p v-if="model.selected.length > 1" class="studio-empty">选择同一容器里的图层即可对齐。<br />至少选择三层可设置等间距。</p>
        <p v-else-if="row.locked" class="studio-empty">图层或其父级已锁定</p>
        <template v-else>
          <div class="studio-group studio-stack">
            <label class="studio-field"><span>图层名称</span>
              <input v-model="node.title" class="studio-input" maxlength="80" :placeholder="typeTitle(node.type)" />
            </label>
            <template v-if="official">
              <p v-if="official.part.hint" class="studio-muted">{{ official.part.hint }}</p>
              <label class="studio-field"><span>所属功能实例</span>
                <select :value="node.instance || ''" class="studio-input" @change="assign(($event.target as HTMLSelectElement).value)">
                  <option value="">{{ node.instance ? '新建独立实例' : '单独使用' }}</option>
                  <option v-for="opt in links" :key="opt.id" :value="opt.id" :disabled="opt.used">{{ opt.label }}{{ opt.used ? '（已有此部件）' : '' }}</option>
                </select>
              </label>
              <label v-if="availableParts.length" class="studio-field">
                <span>添加同组控件</span>
                <select class="studio-input" :disabled="row.locked" @change="addCompanion">
                  <option value="">选择要单独摆放的控件</option>
                  <option v-for="opt in availableParts" :key="opt.type" :value="opt.type">{{ opt.name }}</option>
                </select>
              </label>
              <p class="studio-muted">同组控件共用搜索和结果。复制一组时，副本会独立工作。</p>
              <label v-if="official.part.kind === 'search' || official.part.kind === 'input'" class="studio-field"><span>输入提示</span>
                <input class="studio-input" :value="node.props?.placeholder" maxlength="120" placeholder="沿用默认提示" @input="setProp('placeholder',($event.target as HTMLInputElement).value)" />
              </label>
              <label v-if="official.module.id === 'community.activity'" class="studio-field"><span>活动标识</span>
                <input class="studio-input" :value="activityParts.find(item => item.props?.slug)?.props?.slug" maxlength="64"
                  placeholder="co-creator" @input="setActivity(($event.target as HTMLInputElement).value)" />
              </label>
            </template>
            <template v-else>
              <label v-if="['text','button','image'].includes(node.type)" class="studio-field"><span>{{ node.type === 'image' ? '图片描述' : '显示文字' }}</span>
                <textarea class="studio-input" :value="node.props?.text" maxlength="2000" @input="setProp('text',($event.target as HTMLTextAreaElement).value)" />
              </label>
              <div v-if="['text','button','icon'].includes(node.type)" class="studio-row">
                <span class="studio-muted">图标</span><span class="studio-grow" /><IconPicker :model-value="node.props?.icon" @update:model-value="setProp('icon',$event)" />
              </div>
              <div v-if="node.type === 'image'" class="studio-row">
                <button class="studio-btn line" @click="picture">更换图片</button>
                <select class="studio-input" :value="node.props?.fit ?? 'cover'" @change="setProp('fit',($event.target as HTMLSelectElement).value as 'cover' | 'contain' | 'stretch')">
                  <option value="cover">铺满</option><option value="contain">完整显示</option><option value="stretch">拉伸</option>
                </select>
              </div>
              <TargetField :target="node" />
            </template>
            <label class="studio-field"><span>悬停提示</span>
              <input class="studio-input" :value="node.props?.tooltip" maxlength="200" @input="setProp('tooltip',($event.target as HTMLInputElement).value)" />
            </label>
          </div>
          <HomeFields v-if="node.type === 'game.home.results'" :node="node" />
          <details class="studio-group" open>
            <summary>位置和大小</summary>
            <div class="studio-stack">
              <FrameFields :node="node" :flow="effectiveLayout(row.parent).type !== 'free'" />
              <div class="studio-fields">
                <NumberField label="旋转" unit="°" :value="node.rotation" :min="-360" :max="360" :step=".1" :fallback="0" @change="node.rotation = $event" />
                <NumberField label="层级" unit="Z" :value="node.z" :min="-9999" :max="9999" :fallback="0" @change="node.z = $event" />
                <NumberField label="不透明度" :value="node.opacity" :max="1" :step=".05" :fallback="1" @change="node.opacity = $event" />
                <label class="studio-check"><input type="checkbox" v-model="node.passThrough" />点击穿透</label>
              </div>
            </div>
          </details>
          <LayoutFields v-if="containers.has(node.type)" :surface="node" />
          <ItemFields v-if="itemTypes.has(node.type)" :key="node.id" :node="node" />
          <AppearanceFields :surface="node" expanded />
          <BackdropFields :surface="node" title="图层背景" />
        </template>
      </template>
      <template v-else-if="page">
        <section class="studio-group studio-stack">
          <div class="studio-row">
            <strong>页面设置</strong><span class="studio-grow" />
            <button class="studio-btn" :class="{active: page.id === model.doc.home}" @click="model.doc.home = page.id">
              <House :size="14" />{{ page.id === model.doc.home ? '当前首页' : '设为首页' }}
            </button>
          </div>
          <div class="studio-row">
            <IconPicker v-model="page.icon" />
            <input class="studio-input" :value="page.title" maxlength="60" aria-label="页面名称" placeholder="页面名称"
              @input="model.renamePage(($event.target as HTMLInputElement).value)" @blur="!page.title.trim() && model.renamePage('未命名页面')" />
          </div>
          <div class="studio-fields">
            <NumberField label="设计宽度" unit="px" :value="page.width" :fallback="1280" :min="240" :max="8192" @change="page.width = $event" />
            <NumberField label="设计高度" unit="px" :value="page.height" :fallback="760" :min="160" :max="8192" @change="page.height = $event" />
          </div>
          <label class="studio-field"><span>窗口适配</span>
            <select class="studio-input" :value="page.adapt || 'reflow'" @change="page.adapt = ($event.target as HTMLSelectElement).value as 'reflow' | 'scale'">
              <option value="reflow">自动重排</option><option value="scale">等比缩放</option>
            </select>
          </label>
        </section>
        <LayoutFields :surface="page" />
        <BackdropFields :surface="page" expanded title="页面背景" />
        <AppearanceFields :surface="page" />
        <div class="studio-group studio-stack">
          <button class="studio-btn line" @click="model.addPage()"><Plus :size="15" />添加页面</button>
          <button class="studio-btn" @click="model.shelf = 'templates'">浏览官方模板</button>
        </div>
      </template>
      <div v-else class="studio-group studio-stack">
        <strong>沿用官方页面</strong>
        <button class="studio-btn line" @click="model.addPage()">添加自定义页面</button>
        <button class="studio-btn line" @click="model.inspector = 'theme'">修改全局背景</button>
      </div>
    </div>
  </aside>
</template>
<style scoped>
.inspector { display: flex; flex-direction: column; min-height: 0; border-left: 1px solid var(--studio-rule); background: var(--studio-side); }
.action-block { gap: 4px; }
.action-block .studio-row { gap: 2px; }
.alignments { flex-wrap: wrap; }
.alignments .studio-ico { flex: 1; min-width: 24px; }
p { margin: 0; line-height: 1.7; }
</style>

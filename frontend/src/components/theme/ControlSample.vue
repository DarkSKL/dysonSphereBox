<script setup lang="ts">
import {computed, defineAsyncComponent, reactive} from 'vue'
import {ArrowLeft, ChevronLeft, ChevronRight, Search, RefreshCw, Box, Orbit, Database, Languages, BookOpen, Layers} from '@lucide/vue'
import {businessKey, byType} from '../../services/theme/catalog'
import {itemTypes, useItemEditor} from '../../services/theme/items'
import HomeSample from './HomeSample.vue'
import ItemSamples from './ItemSamples.vue'
import ControlComposerSample from './ControlComposerSample.vue'
import WorkspaceSample from './WorkspaceSample.vue'
import {useSurface} from '../../services/theme/surface'
import type {Layer} from '../../services/theme/types'
import type {BackgroundLevel} from '../../services/theme/background'

// =============== 无副作用的样例数据 ===============
// 说明：设计和预览不挂载真实页面、不订阅通知、不提交任务。查询、分页与详情按实例隔离。
const PlanningSample = defineAsyncComponent(() => import('./PlanningSample.vue'))
const AtlasSample = defineAsyncComponent(() => import('./AtlasSample.vue'))
const CatalogSample = defineAsyncComponent(() => import('./CatalogSample.vue'))
const CommunitySample = defineAsyncComponent(() => import('./CommunitySample.vue'))
const ConsoleSample = defineAsyncComponent(() => import('./ConsoleSample.vue'))
const ChronicleSample = defineAsyncComponent(() => import('./ChronicleSample.vue'))
const editor = useItemEditor()
const props = defineProps<{node: Layer; base?: BackgroundLevel}>()
const surface = useSurface()
const official = computed(() => byType.get(props.node.type)!)
const part = computed(() => official.value.part)
const module = computed(() => official.value.module)
const list = computed(() => itemTypes.get(props.node.type))
const visual = new Set(['game.control','game.chat','game.blueprint','game.settings','system.settings','system.about','community.feedback','community.activity'])
const whole = computed(() => part.value.kind === 'results')
const original = computed(() => whole.value && !props.node.items && editor?.id !== props.node.id &&
  (!props.node.instance || (surface.parts.get(props.node.instance)?.size ?? 0) <= 1))
const markets = new Set(['game.mods', 'game.resources', 'community.market', 'community.forum', 'community.home'])
const social = new Set(['community.multiplayer','community.feedback','community.studio','community.profile','system.credits'])
function inside(key: string) {
  return whole.value && (!props.node.instance || !surface.parts.get(props.node.instance)?.has(module.value.id + '.' + key))
}
const search = computed(() => inside('search') && module.value.parts.find(p => p.key === 'search' && p.kind === 'search'))
const tabs: Record<string, string[]> = {
  'game.resources':['模组','蓝图','存档','机甲','球壳'],
  'community.market':['全部','模组','蓝图','存档','机甲','球壳'],
  'community.studio':['我的作品','草稿'],
}
const sample = computed(() => {
  const id = businessKey(props.node)
  if (!surface.samples.has(id)) surface.samples.set(id, reactive({keyword: '', page: 1, detail: ''}))
  return surface.samples.get(id)!
})
const items: Record<string, string[]> = {
  encyclopedia: ['铁矿', '铜矿', '磁铁', '电动机', '电磁矩阵', '铁块', '铜块', '磁线圈', '蓄电器', '传送带', '分拣器', '行星内物流运输站'],
  'game.mods': ['建设辅助', '蓝图工具', '星图导航', '物流统计', '背包整理', '配方查询', '建筑清单', '生产线管理'],
  'game.resources': ['建设辅助', '物流统计', '蓝图工具', '背包整理', '配方查询'],
  'game.blueprint': ['铁块', '铜块', '磁铁', '电动机', '电磁矩阵', '磁线圈', '传送带', '分拣器'],
  'game.chat': ['生产线规划', '如何快速开局', '蓝图编辑'],
  'game.headless': ['正在读取服务器状态', '检查本地依赖', '等待玩家连接'],
  'community.home': ['初到银河', '极地科研站', '新手蓝图集', '能源网络'],
  'community.market': ['物流站蓝图', '矩阵产线', '赤道环带', '冶炼基地'],
  'community.forum': ['萌新问答', '蓝图交流', '基地展示', '星际物流'],
  'community.multiplayer': ['极昼星系', '初始行星', '深空探索'],
  'community.feedback': ['搜索体验建议', '反馈记录', '新增分类'],
  'community.studio': ['我的第一条产线', '处理器量产', '运载火箭'],
  'community.profile': ['赤道冶炼基地', '处理器量产', '第一颗恒星', '星际航线', '无人机网络'],
  'community.activity': ['共创计划', '活动介绍', '参与方式'],
  'system.credits': ['晨昏线', '北极星', '长河', '星海'],
  'system.log': ['主题预览已打开', '读取本机主题', '启动戴森球盒子'],
}
const categories: Record<string, string[]> = {
  物品: items.encyclopedia, 建筑: ['传送带', '分拣器', '行星内物流运输站'], 资源: ['铁矿', '铜矿'],
  配方: ['铁块', '铜块', '磁线圈'], 科技: ['电磁学', '自动化冶金', '基础物流系统'], 成就: ['起航', '星际旅行'],
}
const samples = computed(() => {
  if (module.value.id === 'encyclopedia' && sample.value.category) return categories[sample.value.category]
  if (props.node.type === 'game.headless.dependency') return ['核心框架', '联机组件']
  if (['community.forum.replyList', 'community.forum.discussion'].includes(props.node.type)) return ['晨星', '天琴座', '轨道工程师']
  if (props.node.type === 'community.profile.myFavorites') return ['蓝图精选', '入门指南', '产线对照']
  if (['community.profile.myResources', 'community.profile.resourceEntries'].includes(props.node.type)) return items['community.market']
  return items[module.value.id] ?? [module.value.label]
})
function chooseCategory(name: string) {
  if (surface.mode === 'design') return
  sample.value.category = name
  sample.value.detail = ''
  sample.value.page = 1
}
function choose(name: string) {
  if (surface.mode !== 'design') sample.value.detail = name
}
const matches = computed(() => samples.value.filter(n => n.includes(sample.value.keyword.trim())))
const pageCount = computed(() => Math.max(1, Math.ceil(matches.value.length / 6)))
const current = computed(() => matches.value.slice((sample.value.page - 1) * 6, sample.value.page * 6))
const icon = computed(() => ({refresh: RefreshCw, language: Languages, source: Database, library: BookOpen, layout: Layers})[part.value.key as 'refresh'] ?? Box)
function hint() {
  if (surface.mode === 'design') return
  surface.notice('预览 · ' + module.value.label + ' / ' + part.value.name + '，不会执行实际操作')
}
</script>

<template>
  <!-- ~ 模拟交互限制在当前预览 -->
  <HomeSample v-if="module.id === 'game.home'" :node="node" :base="base" />
  <AtlasSample v-else-if="original && module.id==='encyclopedia'" />
  <CatalogSample v-else-if="original && markets.has(module.id)" :module="module.id" />
  <CommunitySample v-else-if="original && social.has(module.id)" :module="module.id" />
  <ConsoleSample v-else-if="original && (module.id==='game.headless' || module.id==='system.log')" :module="module.id" />
  <ChronicleSample v-else-if="original && module.id==='system.about'" />
  <PlanningSample v-else-if="module.id==='game.industry' || module.id==='game.seed'"
    :module="module" :node="node" :part="part.key" @hint="hint" />
  <ControlComposerSample v-else-if="(module.id==='game.control' || module.id==='game.chat') && part.key==='composer'"
    :initial="module.id==='game.control'" :own="key => !node.instance || !surface.parts.get(node.instance)?.has(module.id+'.'+key)" @click="hint" />
  <WorkspaceSample v-else-if="whole && visual.has(module.id)" :node="node" :module="module.id" />
  <label v-else-if="part.kind === 'input'" class="sample-search">
    <input :placeholder="node.props?.placeholder || part.name" :aria-label="part.name" />
  </label>
  <label v-else-if="part.kind === 'search'" class="sample-search">
    <Search :size="15" /><input v-model="sample.keyword" :placeholder="node.props?.placeholder || '搜索' + module.label"
      :aria-label="'预览搜索' + module.label" @input="sample.page = 1; sample.detail = ''" />
  </label>
  <ItemSamples v-else-if="node.type === 'encyclopedia.categories'" :type="node.type" :rows="Object.keys(categories)"
    :current="sample.category || '物品'" @choose="chooseCategory" @hint="hint" />
  <div v-else-if="part.kind === 'results' || list" class="sample-body">
    <div v-if="tabs[module.id] && inside('tabs')" class="sample-tabs">
      <button v-for="name in tabs[module.id]" :key="name" @click="hint">{{ name }}</button>
    </div>
    <div class="sample-tools">
      <h3 v-if="!whole || inside('title')">
        <Orbit :size="18" />{{ module.id === 'game.mods' ? 'BepInEx' : module.label }}
      </h3>
      <span class="fill" />
      <button v-if="module.id==='game.mods' && inside('language')" class="sample-tool" @click="hint"><Languages :size="16" /></button>
      <label v-if="search" class="sample-search">
        <Search :size="15" /><input v-model="sample.keyword" :placeholder="search.name" :aria-label="'预览搜索' + module.label"
          @input="sample.page = 1; sample.detail = ''" />
      </label>
      <button v-if="module.id==='game.mods' && inside('source')" class="sample-tool" @click="hint">Thunderstore</button>
      <button v-if="inside('refresh') && module.parts.some(p=>p.key==='refresh')" class="sample-tool" @click="hint">
        <RefreshCw :size="14" />刷新
      </button>
    </div>
    <ItemSamples v-if="module.id==='encyclopedia' && inside('categories')" type="encyclopedia.categories" :rows="Object.keys(categories)"
      :current="sample.category || '物品'" @choose="chooseCategory" @hint="hint" />
    <template v-if="sample.detail">
      <button class="sample-back" @click="sample.detail = ''"><ArrowLeft :size="15" />返回列表</button>
      <strong>{{ sample.detail }}</strong>
    </template>
    <template v-else>
      <ItemSamples :type="node.type" :rows="current" @choose="choose" @hint="hint" />
      <p v-if="!matches.length">没有匹配的示例</p>
      <footer v-if="pageCount > 1">
        <button aria-label="上一页" :disabled="sample.page === 1" @click="sample.page--"><ChevronLeft :size="14" /></button>
        {{ sample.page }} / {{ pageCount }}
        <button aria-label="下一页" :disabled="sample.page === pageCount" @click="sample.page++"><ChevronRight :size="14" /></button>
      </footer>
    </template>
  </div>
  <strong v-else-if="part.kind === 'text'" class="sample-title">{{ part.key === 'title' ? module.label : part.name }}</strong>
  <button v-else class="sample-action" :class="{'is-area': part.kind === 'region'}" @click="hint">
    <component :is="icon" :size="part.kind === 'region' ? 28 : 16" :stroke-width="1.6" />{{ part.name }}
  </button>
</template>

<style scoped lang="scss">
.sample-search, .sample-action, .sample-body, .sample-title {
  display: flex; align-items: center; gap: 9px; width: 100%; height: 100%; min-height: 0; box-sizing: border-box;
  border-radius: inherit; font: inherit; color: inherit;
}
.sample-search, .sample-body, .sample-action {
  padding: 0 12px; background: color-mix(in srgb, var(--ds-bg-panel-elevated) 72%, transparent); border: 1px solid var(--ds-border-default);
}
input { font: inherit; flex: 1; min-width: 0; outline: none; color: inherit; background: none; }
.sample-title { font-size: 1.2em; font-weight: 600; }
.sample-action { justify-content: center; white-space: nowrap; &.is-area { flex-direction: column; } }
.sample-body {
  flex-direction: column; align-items: stretch; padding: 16px; overflow: auto; gap: 16px;
  .compact { flex: none; height: auto; min-height: 54px; }
  .sample-tools, .sample-tabs { display:flex; align-items:center; gap:9px; flex-wrap:wrap; }
  .sample-tools:has(> :only-child.fill) { display:none; }
  .sample-tabs { gap: 18px; border-bottom: 1px solid var(--ds-border-default); button { padding-block: 5px 9px; } button:first-child { border-bottom: 2px solid var(--ds-brand); } }
  .fill { flex: 1; }
  .sample-search { width: min(300px,100%); height: 34px; min-width: 0; flex: 0 1 236px; }
  .sample-tool { display: flex; gap: 6px; align-items: center; padding: 0 10px; height:34px; border-radius:4px; border: 1px solid var(--ds-border-default); }
  h3, footer, .sample-back { display: flex; align-items: center; gap: 10px; margin: 0; font-size: 1em; font-weight: 600; }
  small { margin-left: auto; font-weight: 400; font-size: 11px; opacity: 0.7; }
  footer { justify-content: center; font: 12px var(--ds-font-display); margin-top: auto; }
  footer button { width: 26px; height: 26px; display: grid; place-items: center; &:disabled { opacity: 0.3; } }
}
.mode-design .sample-body { scrollbar-width: thin; }
button { cursor: pointer; &:hover { color: var(--ds-brand); background: var(--ds-hover-bg); } }
</style>

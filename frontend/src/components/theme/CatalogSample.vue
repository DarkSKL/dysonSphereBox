<script setup lang="ts">
import {computed, ref} from 'vue'
import {ArrowLeft, Boxes, CheckCircle2, ChevronDown, Database, Heart, Languages, Plus, RefreshCw, Search, Upload} from '@lucide/vue'
import ModPackCard from '../dysonSphere/mod/pack-card.vue'
import ResourceCard from '../dysonSphere/environment/resource-card.vue'
import ResourceTabIcon from '../dysonSphere/environment/resource-tab-icon.vue'
import MarketResourceCard from '../dysonSphere/market/market-resource-card.vue'
import ForumPostCard from '../forum/feed/forum-post-card.vue'
import {market, mods, posts, resourceRows, type ResourceTab} from '../../services/theme/sample-data'
import {useSurface} from '../../services/theme/surface'

// =============== 原版列表的只读外观 ===============
// 只在没有拆出其他控件、没有自定义条目时使用。卡片沿用原版样式，以静态数据替代用户的账号、路径和联网内容。
// 搜索、切换类别和返回都局限于当前副本。卡片内部的分享、安装及收藏入口不可聚焦或执行。
const props = defineProps<{module: string}>()
const surface = useSurface()
const catalog = computed(() => props.module === 'game.mods')
const local = computed(() => props.module === 'game.resources')
const bazaar = computed(() => props.module === 'community.market')
const front = computed(() => props.module === 'community.home')
const selected = ref<ResourceTab>('模组')
const filter = ref<ResourceTab | '全部'>('全部')
const tabs = {模组:'mods', 蓝图:'blueprints', 存档:'saves', 机甲:'mechas', 球壳:'shells'} as const
const read = ref('')
const keyword = ref('')
const featured = ref(false)
const query = computed(() => keyword.value.toLowerCase().trim())
const match = (s: string) => s.toLowerCase().includes(query.value)
const packages = computed(() => mods.filter(([title,desc]) => match(title + desc)))
const resources = computed(() => resourceRows[selected.value].filter(match))
const goods = computed(() => market.filter(item => (filter.value === '全部' || filter.value === item.categoryName) && match(item.title+item.summary)))
const feed = computed(() => posts.filter(p => (!featured.value || p.isFeatured) && match(p.title + p.excerpt)))
const placeholder = computed(() => catalog.value ? '搜索模组' : local.value ? '搜索' + selected.value : bazaar.value ? '搜索资源…' : '搜索帖子')
const action = () => surface.notice('当前为预览，可在盒子里使用这项功能。')
function open(title: string) {
  if (surface.mode === 'preview') read.value = title
}
function change(tab: ResourceTab | '全部') {
  if (local.value && tab !== '全部') selected.value = tab
  else filter.value = tab
  keyword.value = ''
  read.value = ''
}
</script>
<template>
  <!-- ~ 页面工具条 -->
  <div class="catalog-sample">
    <div v-if="local || bazaar" class="tabs">
      <button v-if="bazaar" :class="{active:filter==='全部'}" @click="change('全部')">全部</button>
      <button v-for="(kind,label) in tabs" :key="kind" :class="{active:(local ? selected : filter)===label}" @click="change(label)">
        <ResourceTabIcon :kind="kind" />{{ label }}
      </button>
      <span class="grow" />
      <small v-if="local">{{ resources.length }} 项</small>
    </div>
    <div v-if="front" class="dispatch">
      <small>COMMUNITY DISPATCH</small><strong>星际物流站蓝图集</strong>
      <span>从第一条产线开始，探索工程师们的最新设计。</span>
    </div>
    <div v-else class="tools">
      <template v-if="catalog">
        <div class="ready"><CheckCircle2 :size="15" />BepInEx 已就绪</div>
        <button aria-label="模组翻译" @click="action"><Languages :size="16" /></button>
      </template>
      <template v-if="module==='community.forum'">
        <button @click="action">全部<ChevronDown :size="13" /></button>
        <button :class="{active:featured}" @click="featured=!featured;read=''">只看精华</button>
        <button @click="action">最新<ChevronDown :size="13" /></button>
        <span class="grow" />
      </template>
      <label class="sample-search">
        <Search :size="15" /><input v-model="keyword" :aria-label="'预览'+placeholder" :placeholder="placeholder" @input="read=''" />
      </label>
      <button v-if="catalog" @click="action"><Database :size="14" />Thunderstore</button>
      <template v-if="local">
        <span class="grow" />
        <button @click="action"><Upload :size="15" />{{ selected === '模组' ? '导入 Mod (.zip / .dll)' : '导入' + selected }}</button>
      </template>
      <template v-if="bazaar"><span class="grow" /><button @click="action">最新更新<ChevronDown :size="13" /></button></template>
      <button aria-label="刷新" @click="action"><RefreshCw :size="15" /><span v-if="catalog">刷新</span></button>
      <button v-if="module==='community.forum'" class="write" aria-label="发布帖子" @click="action"><Plus :size="17" /></button>
    </div>

    <!-- ~ 只有外侧的预览按钮接收操作，内部展示组件不能执行真实动作 -->
    <div v-if="read" class="detail">
      <button @click="read=''"><ArrowLeft :size="16" />返回列表</button><h3>{{ read }}</h3>
      <p>这是示例内容，应用主题后可以在盒子里打开实际详情。</p>
    </div>
    <div v-else-if="catalog" class="cards mods">
      <div v-for="([title,desc],i) in packages" :key="title" class="entry" role="button" tabindex="0"
        :aria-label="title" @click="open(title)" @keydown.enter.self="open(title)">
        <div inert>
          <ModPackCard :package-key="'sample-'+i" :title="title" :description="desc" image-url="" author="星际工程师"
            :file-count="i+1" :download-count="896+i*97" :like-count="12+i" :installed="false" :installing="false"
            :cancellable="false" :failed="false" :conflicted="false" :progress="0" progress-status="" download-speed="" failure-message="" />
        </div>
      </div>
    </div>
    <template v-else-if="local">
      <div class="rail"><strong>资源库</strong><small>{{ resources.length }}</small></div>
      <div class="cards files">
        <ResourceCard v-for="(item,i) in resources" :key="item" :name="item" :meta="selected==='模组' ? 'v1.0.'+i : '12.8 MB'"
          :tone="selected==='存档' ? 'save' : selected==='模组' ? 'enabled' : 'default'" :status="selected==='模组'?'已启用':''" @click="open(item)">
          <ResourceTabIcon :kind="tabs[selected]" :size="23" />
        </ResourceCard>
      </div>
      <div v-if="selected==='模组'" class="rail"><strong>模组市场</strong><span class="grow" /><button @click="action">浏览市场</button></div>
      <div v-if="selected==='模组'" class="market-hint"><Boxes :size="18" />从模组市场安装的内容会显示在这里</div>
    </template>
    <div v-else-if="bazaar" class="cards market">
      <MarketResourceCard v-for="item in goods" :key="item.id" :item="item" @open="open(item.title)" @toggle-like="action" />
    </div>
    <template v-else>
      <div v-if="front" class="rail"><Heart :size="15" /><strong>热门讨论</strong></div>
      <div class="cards forum">
        <div v-for="post in feed" :key="post.id" class="entry" role="button" tabindex="0" :aria-label="post.title"
          @click="open(post.title)" @keydown.enter.self="open(post.title)">
          <div inert><ForumPostCard :post="post" server-address="" :server-address-ready="false" /></div>
        </div>
      </div>
    </template>
    <p v-if="!(catalog ? packages : local ? resources : bazaar ? goods : feed).length" class="unmatched">没有匹配的示例，换个词试试。</p>
  </div>
</template>
<style lang="scss" scoped>
.catalog-sample {
  width: 100%; height: 100%; overflow: auto; padding: 12px; min-width: 0; box-sizing: border-box; container-type: inline-size;
  font: 13px/1.5 var(--ds-font-ui); color: var(--ds-text-primary);
}
.tabs, .tools, .rail, .ready, .sample-search, .market-hint, .detail button, .tools button, .tabs button {
  display: flex; align-items: center; gap: 8px;
}
.tabs, .tools, .rail { gap: 12px; flex-wrap: wrap; padding-bottom: 12px; }
.grow, .ready { flex: 1; }
small, .market-hint, .unmatched, .detail p { color: var(--ds-text-secondary); font-size: 12px; }
.tabs { border-bottom: 1px solid var(--ds-border-default); margin-bottom: 10px; padding: 0; }
.tabs button, .tools button, .rail button, .detail button { cursor: pointer; padding: 5px; color: var(--ds-text-secondary); white-space: nowrap; &:hover, &.active { color: var(--ds-brand); } }
.tabs button { padding: 9px 1px; border-bottom: 2px solid transparent; &.active { border-color: var(--ds-brand); color: var(--ds-text-primary); } }
.ready { min-width: 156px; height: 34px; background: var(--ds-bg-panel); border: 1px solid var(--ds-border-default); border-radius: 4px; padding: 0 10px; }
.sample-search { width: min(240px,100%); height: 34px; color: var(--ds-text-secondary); border-radius: 4px; padding: 0 9px;
  border: 1px solid var(--ds-border-default); background: var(--ds-bg-panel); input { flex: 1; width: 100%; outline: none; background: none; color: inherit; } }
.cards { display: grid; grid-template-columns: repeat(auto-fill,minmax(min(var(--min,174px),100%),1fr)); gap: 14px; margin: 4px 0 16px; }
.files { --min: 128px; gap: 10px; }
.market { --min: 256px; }
.forum { --min: 268px; }
.entry { min-width: 0; cursor: pointer; &:focus-visible { outline: 1px solid var(--ds-brand); } }
.entry > [inert] { pointer-events: none; }
.market-hint { justify-content: center; border: 1px dashed var(--ds-border-default); border-radius: 4px; padding: 30px 8px; }
.dispatch { display: grid; align-content: end; gap: 10px; min-height: 192px; padding: 28px; margin-bottom: 20px; border-radius: 5px; border: 1px solid var(--ds-border-default);
  background: radial-gradient(ellipse at 86% 110%,color-mix(in srgb,var(--ds-brand) 24%, transparent),transparent 65%),var(--ds-bg-panel);
  strong { font-weight: 650; font-size: clamp(18px,3.5cqw,30px); } small { font-family: var(--ds-font-display); letter-spacing: 2px; } }
.detail h3 { font-size: 21px; margin: 25px 0 12px; }
@container (max-width: 540px) { .tools { gap: 5px; } .ready, .tools .grow { display: none; } .sample-search { flex: 1; min-width: 92px; } .tabs { gap: 6px; } }
</style>

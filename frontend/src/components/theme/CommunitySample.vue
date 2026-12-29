<script setup lang="ts">
import {ref} from 'vue'
import {Award, Book, ChevronRight, FileText, Heart, LayoutDashboard, Plus, Search, Star} from '@lucide/vue'
import LobbyBrowser from '../multiplayer/lobby-browser.vue'
import MapStatus from '../feedback/map-status.vue'
import GalaxyMap from '../feedback/galaxy-map.vue'
import MarqueeWall from '../system/credits/marquee-wall.vue'
import {HOME_CAMERA} from '../../composables/feedback/galaxy-camera'
import {useSurface} from '../../services/theme/surface'
import {posts} from '../../services/theme/sample-data'
import type {LobbyQuery} from '../../types/multiplayer'
import defaultAvatar from '../../../../resources/images/avatar_dsq.png?url'

// =============== 只读社区组件 ===============
// 联机和反馈使用原版的空大厅和星图。只有内置头像、静态帖子与本地开源名单，没有用户资料和真实连接。
const props = defineProps<{module: string}>()
const surface = useSurface()
const query = ref<LobbyQuery>({pageSize:10, keyword:'', sort:'createdAt', page:1})
const arrivals = new Set<string>()
const tab = ref(0)
const term = ref('')
const hint = () => surface.notice('这里仅预览布局，应用后可在盒子中操作。')
</script>
<template>
  <!-- ~ 联机、反馈与致谢不启动实际页面的业务流程 -->
  <div v-if="module==='community.multiplayer'" class="social lobby">
    <LobbyBrowser :state="null" :online="true" :admission-enabled="true" :query="query" :ready="true"
      :loading="false" :connecting="false" :busy="false" :notice="null" :has-network-alert="false"
      connection-title="离线预览" connection-hint="" error="" selected=""
      @sort="query.sort=$event" @search="query.keyword=$event" @refresh="hint" @create="hint" @invite="hint"
      @diagnostics="hint" @connect="hint" @join="hint" />
  </div>
  <div v-else-if="module==='community.feedback'" class="social stars-demo">
    <GalaxyMap :stars="[]" :sources="[]" :arrivals="arrivals" :active="true" :camera="HOME_CAMERA" hovered="" selected="" />
    <MapStatus kind="empty" message="" :retrying="false" @publish="hint" />
  </div>
  <div v-else-if="module==='system.credits'" class="social thanks">
    <h1>致谢</h1>
    <p>戴森球盒子免费开源，感谢每一位赞助者与开源社区伙伴的支持。<Heart :size="15" /></p>
    <MarqueeWall :groups="[]" :total-sponsors="0" :loaded-sponsors-count="0" :has-more-sponsors="false"
      :loading-more="false" as-of="" :animations-enabled="false" @open-url="hint" />
  </div>

  <!-- ~ 个人和创作台使用本地演示资料 -->
  <div v-else class="social">
    <template v-if="props.module==='community.studio'">
      <header class="rail"><LayoutDashboard :size="15" /><strong>创作台</strong><Plus :size="16" /></header>
      <div class="metrics">
        <div class="line"><b>8</b> 件作品<span>6 帖子</span><span>2 资源</span><em />近 30 天<span>近 6 个月</span></div>
        <svg viewBox="0 0 600 90" preserveAspectRatio="none" aria-hidden="true">
          <path d="M0 76 L60 76 L90 53 L120 76 L240 76 L260 26 L280 76 L370 76 L400 55 L420 76 L466 76 L490 12 L508 76 L600 76" />
          <path d="M0 76 L174 76 L197 56 L220 76 L370 76 L390 53 L420 76 L600 76" />
        </svg>
      </div>
    </template>
    <div v-else class="author">
      <div class="banner" />
      <div class="line profile">
        <img :src="defaultAvatar" alt="" draggable="false" />
        <div><strong>星际工程师</strong><small>我的主页</small><p>@engineer　 已发布 6 篇帖子</p></div>
        <em /><button class="publish" @click="hint">发布帖子</button>
      </div>
    </div>
    <div class="shelves" :class="{profile: module==='community.profile'}">
      <section>
        <div class="rail">
          <button v-for="(label,i) in module==='community.profile' ? ['我的帖子','我的收藏','我的资源'] : ['作品','草稿箱']"
            :key="label" :class="{current:i===tab}" @click="tab=i">
            <component :is="[FileText,Star,Book][i]" :size="14" />{{ label }}
          </button>
          <em /><label><Search :size="13" /><input v-model="term" placeholder="搜索作品…" /></label>
        </div>
        <button v-for="post in posts.filter(p=>p.title.includes(term.trim())).slice(0,tab===0 ? 4 : 2)" :key="post.id" class="entry" @click="hint">
          <strong>{{ post.title }}</strong><em /><span>{{ post.category.name }}</span><ChevronRight :size="14" />
        </button>
      </section>
      <aside v-if="module==='community.profile'">
        <div class="line"><Award :size="16" /><strong>成长与头衔</strong></div>
        <p>发布内容、参与讨论，积累经验并解锁新头衔。</p>
        <strong>创作成就</strong>
        <div class="line">公开发布<em />6 篇</div><div class="line">累计获赞<em />35 次</div>
      </aside>
    </div>
  </div>
</template>
<style scoped lang="scss">
.social { width: 100%; height: 100%; overflow: auto; position: relative; padding: 12px; box-sizing: border-box;
  container-type: inline-size; color: var(--ds-text-primary); font: 13px/1.5 var(--ds-font-ui); }
.lobby { display:flex; flex-direction:column; }
.stars-demo { padding: 0; overflow: hidden; }
.thanks { padding: 32px 12px; text-align: center;
  h1 { font-size: 30px; font-weight: 700; }
  p { display: flex; align-items: center; justify-content: center; gap: 8px; margin: 12px auto 34px; color: var(--ds-text-secondary); } }
.line, .rail, .rail button, .rail label, .entry { display: flex; align-items: center; gap: 10px; min-width: 0; }
em { flex: 1; }
.rail { flex-wrap: wrap; border-bottom: 1px solid var(--ds-border-default); padding: 0 0 12px; }
.rail label { padding: 4px 9px; border: 1px solid var(--ds-border-default); border-radius: 4px; input { width: 136px; outline: none; background: none; } }
.rail button, .entry { cursor: pointer; color: var(--ds-text-secondary); &:hover, &.current { color: var(--ds-brand); } }
.metrics { padding: 16px 0 26px; margin-bottom: 22px; border-bottom: 1px solid var(--ds-border-default);
  b { font: 700 34px var(--ds-font-display); }
  > svg { margin-top: 8px; height: 114px; width: 100%; }
  path { fill: none; stroke: var(--ds-brand); stroke-width: 1.5; &:last-child { stroke: var(--ds-success); } } }
.author, .profile > section, aside { border: 1px solid var(--ds-border-default); border-radius: 4px; }
.author { margin: 4px 0 14px; overflow:hidden;
  .banner { height: clamp(70px,22cqw,182px); background: linear-gradient(120deg, var(--ds-bg-panel),color-mix(in srgb,var(--ds-brand) 18%, transparent)); }
  .profile { padding: 12px 24px 26px; gap: 20px; flex-wrap: wrap; }
  img { width: clamp(64px,12cqw,110px); border: 4px solid var(--ds-bg-panel); border-radius: 5px; margin-top: -44px; }
  strong { font-size: 20px; }
  small { padding-left: 12px; color:var(--ds-text-secondary); }
}
.publish { background: var(--ds-brand); color: var(--ds-brand-contrast-text); padding: 8px 16px; border-radius: 4px; cursor:pointer; }
.shelves { display: grid; gap: 12px; &.profile { grid-template-columns: minmax(0, 2.4fr) minmax(0, 1fr); } }
.profile > section, aside { min-width: 0; padding: 16px; }
.entry { width: 100%; padding: 16px 5px; border-bottom: 1px solid var(--ds-border-subtle); }
aside .line { margin: 10px 0; }
aside p, .author p { color: var(--ds-text-secondary); margin: 8px 0; }
@container (max-width:650px) { .shelves.profile { grid-template-columns: minmax(0,1fr); } }
</style>

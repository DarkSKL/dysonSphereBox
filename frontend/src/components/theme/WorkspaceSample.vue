<script setup lang="ts">
import {computed} from 'vue'
import {ArrowLeft, ChevronRight, Ellipsis, MessageSquare, RefreshCw, Search, Settings, Sparkles, SquarePen} from '@lucide/vue'
import Composer from '../dysonSphere/control/composer.vue'
import {examples} from '../dysonSphere/control/examples'
import {useSurface} from '../../services/theme/surface'
import type {Layer} from '../../services/theme/types'

// =============== 非列表页的静态工作区 ===============
// 保留各页面的布局与主要视觉层次。只使用随包图标和预设文案，不连接真实配置、对话、服务器或计算服务。
const props = defineProps<{node: Layer; module: string}>()
const surface = useSurface()
const own = (part: string) => !props.node.instance || !surface.parts.get(props.node.instance)?.has(props.module + '.' + part)
const settings = computed(() => (props.module === 'game.settings' ? [
  {key:'path',title:'游戏路径',value:'例如  D:\\SteamLibrary\\steamapps\\common\\Dyson Sphere Program',actions:['选择','自动获取'],detail:'可手动选择，或从 Steam 库自动获取。'},
  {key:'bepin',title:'BepInEx',value:'尚未配置游戏路径',actions:['检查'],detail:'Mod 前置加载框架，请先配置游戏路径。'},
] : [
  {key:'server',title:'连接地址',value:'使用默认服务器',actions:['保存','测试','默认'],detail:'账号等应用服务的访问地址，留空恢复默认。'},
  {key:'scale',title:'界面缩放',value:'',actions:['默认'],detail:'可使用 Ctrl + / - 调整界面缩放。'},
  {key:'animation',title:'页面动画',value:'柔焦过渡',actions:[],detail:'切换页面与最近打开时播放淡入淡出过渡。'},
  {key:'update',title:'应用更新',value:'戴森球盒子',actions:['检查','更新'],detail:'查看新版本和更新内容。'},
]).filter(v => own(v.key)))
const resources = ['iron-ore','copper-ore','magnet','iron-plate','copper-plate','magnetism-wire','electric-motor','e-matrix']
const prompts = [examples.catalog, examples.recipe]
const example = () => {
  if (surface.mode === 'preview') surface.notice('这里仅预览布局。应用到盒子后可以使用实际功能。')
}
</script>
<template>
  <!-- ~ 所有交互止于当前预览 -->
  <div class="workspace-sample" :inert="surface.mode==='design'" @click="example">
    <div v-if="module==='game.control'" class="assistant-demo" @click.stop>
      <h2 v-if="own('title')">你好，<span>工程师</span><Sparkles :size="32" /></h2>
      <p v-if="own('intro')">今天想一起探索什么？</p>
      <Composer v-if="own('composer')" :busy="false" initial @send="example" />
      <div v-if="own('suggestions')" class="line suggestions">
        <button v-for="item in prompts" :key="item.label" type="button" @click="example">
          <component :is="item.icon" :size="15" />{{ item.question }}
        </button>
      </div>
    </div>
    <!-- ~ 只复用输入组件，不挂载会话记录、路由或对话服务 -->
    <div v-else-if="module==='game.chat'" class="chat-demo">
      <header class="line"><span class="line"><ArrowLeft :size="15" />主控</span><strong>新对话</strong><Ellipsis :size="15" /><Settings :size="16" /></header>
      <div class="workspace-body">
        <aside>
          <strong>历史会话</strong>
          <div class="line"><SquarePen :size="15" />新对话</div>
          <div class="line"><Search :size="15" />搜索会话</div>
          <small>最近会话</small><div class="line"><MessageSquare :size="15" />新对话</div>
        </aside>
        <p class="fill">工程师，想聊点什么？</p>
      </div>
      <div @click.stop><Composer :busy="false" initial @send="example" /></div>
    </div>
    <div v-else-if="module==='community.activity'" class="activity-demo">
      <header v-if="own('tools')" class="line"><ArrowLeft :size="15" />返回<strong>共创计划</strong><span class="fill" /><RefreshCw :size="14" /></header>
      <div v-if="own('frame')">
        <h2>银河数据中心</h2>
        <p>和其他工程师一起完善星系资料。</p>
        <label>活动昵称<input placeholder="请输入昵称" readonly /></label>
      </div>
    </div>
    <div v-else-if="module==='game.blueprint'" class="bench-demo">
      <header class="line">
        <template v-if="own('title')"><strong>量化与蓝图</strong><b>纯求解</b><span>联动蓝图</span></template>
        <span class="fill" /><span v-if="own('import')">导入</span><span v-if="own('library')">蓝图库</span><span v-if="own('export')">导出</span>
      </header>
      <div class="workspace-body">
        <aside v-if="own('palette')"><h4>物品库</h4>
          <div class="resources"><img v-for="id in resources" :key="id" :src="'/blueprint/img/item_recipe/' + id + '.png'" alt="" draggable="false" /></div>
        </aside>
        <div class="graph">
          <div v-if="own('canvasTools')" class="line strip"><span>添加目标</span><span>整理布局</span></div>
          <div class="chain">
            <div class="node"><img src="/blueprint/img/item_recipe/iron-ore.png" alt="" draggable="false" />铁矿<small>60 / min</small></div>
            <div class="wire" /><ChevronRight :size="15" />
            <div class="node"><img src="/blueprint/img/item_recipe/iron-plate.png" alt="" draggable="false" />铁块<small>60 / min</small></div>
          </div>
        </div>
        <aside v-if="own('cascadePanel')" class="target">
          <h4>量化设置</h4>
          <div>目标产物</div><b>铁块</b><div>每分钟产量</div><b>60</b>
        </aside>
      </div>
    </div>
    <div v-else-if="module==='system.about'" class="about-demo">
      <Sparkles :size="32" /><h2>戴森球盒子</h2><span>星纪</span>
      <div class="timeline" />
    </div>
    <div v-else-if="module==='community.feedback'" class="stars-demo">
      <h2>反馈星系</h2>
      <i v-for="index in 25" :key="index" :style="{left:(index*67%92 + 4)+'%',top:(index*27%87 + 7)+'%',width:(index%5+3)+'px'}" />
    </div>
    <div v-else class="settings-demo">
      <div v-for="row in settings" :key="row.key" class="setting">
        <strong>{{ row.title }}</strong>
        <div class="options">
          <div v-if="row.key==='scale'" class="fill scales">
            <span v-for="size in ['自动','100%','115%','125%','150%','175%','200%']" :key="size" :class="{chosen:size==='100%'}">{{ size }}</span>
          </div>
          <div v-else class="fill value" :class="{chosen:row.key==='animation'}">{{ row.value }}</div>
          <span v-for="action in row.actions" :key="action">{{ action }}</span>
        </div>
        <p>{{ row.detail }}</p>
      </div>
    </div>
  </div>
</template>
<style scoped lang="scss">
.workspace-sample { width: 100%; height: 100%; container-type: inline-size; overflow: auto; color: var(--ds-text-primary); }
.line { display: flex; align-items: center; gap: 14px; flex-wrap: wrap; }
.fill { flex: 1; }
.assistant-demo, .chat-demo { --control-highlight:var(--ds-info); }
:root[data-theme='dark'] :is(.assistant-demo,.chat-demo) { --control-highlight:color-mix(in srgb,var(--ds-brand-hover),var(--ds-text-primary) 38%); }
.assistant-demo {
  width:min(49%,736px); min-height:100%; margin-left:6.5%; display:flex; flex-direction:column; justify-content:center;
  h2 { display:flex; align-items:center; font-size:38px; line-height:1.35; font-weight:700; margin:0 0 0 4px; }
  h2 span, h2 svg, .suggestions svg { color:var(--control-highlight); }
  h2 svg { margin-left:12px; }
  p { font-size:22px; margin:7px 0 32px 4px; color:var(--ds-text-secondary); }
}
.suggestions { margin-top:18px; gap:10px;
  button { display:flex; align-items:center; gap:7px; border:1px solid var(--ds-border-subtle); padding:5px 13px; font-size:13px; border-radius:36px;
    color:var(--ds-text-secondary); background:color-mix(in srgb,var(--ds-bg-panel-elevated) 48%,transparent); cursor:pointer; }
}
.chat-demo {
  display:flex; flex-direction:column; height:100%; gap:12px;
  header { border:0; }
  header span, aside div { padding:6px 9px; border:1px solid var(--ds-border-default); border-radius:4px; gap:7px; }
  aside { width:226px; border-right:1px solid var(--ds-border-default); overflow:auto; }
  aside small { color:var(--ds-text-muted); }
  p { display:grid; place-items:center; color:var(--ds-text-secondary); font-size:16px; }
}
.activity-demo { padding:16px;
  h2 { font-size:30px; font-weight:700; margin:30px 0 16px; }
  p { margin-bottom:12px; }
  input { display:block; width:100%; padding:10px; border-radius:4px; border:1px solid var(--ds-border-default); background:var(--ds-bg-panel); margin-top:8px; }
}
@container (max-width:879px) { .chat-demo aside { display:none; } }
@container (max-width:850px) { .assistant-demo { width:51%; margin-left:4.5%; h2 { font-size:34px; } p { font-size:19px; margin-bottom:24px; } } }
.bench-demo { display: flex; flex-direction: column; height: 100%; }
header { padding: 14px 16px; font-size: 13px; border-bottom: 1px solid var(--ds-border-default); strong { font-size: 16px; } }
.workspace-body { flex: 1; display: flex; min-height: 0; }
aside { background: var(--ds-bg-panel); padding: 16px; width: clamp(150px, 24%, 250px);
  h4 { font-weight: 600; margin: 0 0 18px; }
  div { color: var(--ds-text-secondary); margin: 14px 0 8px; font-size: 12px; } }
img { width: 32px; height: 32px; object-fit: contain; }
.resources { display: grid; grid-template-columns: repeat(auto-fill,minmax(34px,1fr)); gap: 8px; }
.graph { flex: 1; min-width: 0; position: relative; background-image: radial-gradient(var(--ds-border-default) 1px,transparent 1px); background-size: 16px 16px; display: grid; place-items: center; }
.strip { position: absolute; top: 15px; left: 15px; font-size: 12px; background: var(--ds-bg-panel-elevated); border: 1px solid var(--ds-border-default); border-radius: 4px; padding: 8px; }
.chain { display: flex; gap: 0; align-items: center; width: min(90%,380px); }
.node { display: flex; flex-direction: column; align-items: center; min-width: min(95px,36%); gap: 6px; background: var(--ds-bg-panel-elevated); border: 1px solid var(--ds-border-default); border-radius: 4px; padding: 12px;
  small { font: 12px var(--ds-font-display); } }
.wire { height: 1px; flex: 1; background: var(--ds-brand); }
.settings-demo { padding: 14px 28px; max-width: 1000px; margin: auto; }
.setting { font-size: 13px; margin-bottom: 28px;
  p { font-size: 12px; margin-top: 7px; color: var(--ds-text-secondary); }
  .options, .scales { display:flex; align-items:center; gap:8px; min-width:0; }
  .options { margin-top: 8px; }
  .options > * { border:1px solid var(--ds-border-default); padding: 6px 12px; border-radius: 4px; color:var(--ds-text-secondary); }
  .options .value { background: var(--ds-bg-panel); white-space: nowrap; text-overflow: ellipsis; overflow: hidden; }
  .options .scales { gap:2px; flex-wrap:wrap; padding:2px; }
  .scales span { padding: 4px 6px; flex: 1; text-align:center; }
  .options .chosen { color:var(--ds-brand); background:color-mix(in srgb,var(--ds-brand) 10%,transparent); border-radius:3px; }
}
.about-demo { padding: 48px 10%; h2 { font-size: 30px; font-weight: 700; margin-block: 18px; } }
.timeline { margin-top: 20px; min-height: 60px; border-top: 1px solid var(--ds-border-strong); background: repeating-linear-gradient(90deg,var(--ds-border-default),var(--ds-border-default) 1px,transparent 1px,transparent 20px); }
.stars-demo { position: relative; width: 100%; height: 100%; padding: 20px;
  i { position: absolute; aspect-ratio: 1; border-radius: 50%; background: var(--ds-brand); box-shadow: 0 0 14px var(--ds-brand); } }
@container (max-width:690px) { .target { display: none; } .assistant-demo { width: 90%; margin: auto; h2 { font-size: 24px; } } }
@container (max-width:460px) { aside { display: none; } }
</style>

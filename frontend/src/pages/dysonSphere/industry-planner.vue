<script setup lang="ts">
import {computed, h, nextTick, reactive, ref, useId} from 'vue'
import type {CascaderOption, SelectOption} from 'naive-ui'
import {ChevronDown, Crosshair, FolderOpen, GitFork, Info, Orbit, Plus, X} from '@lucide/vue'
import {industryplan} from '../../../wailsjs/go/models'
import {useIndustryPlanner} from '../../composables/dysonSphere/useIndustryPlanner'
import PlanResult from '../../components/dysonSphere/industry/plan-result.vue'
import StarMap from '../../components/dysonSphere/industry/star-map.vue'
import RelationshipGraph from '../../components/dysonSphere/industry/relationship-graph.vue'
import DecisionTimeline from '../../components/dysonSphere/industry/decision-timeline.vue'
import EnergyChoice from '../../components/dysonSphere/industry/energy-choice.vue'
import ViewerPanel from '../../components/dysonSphere/blueprint/viewer-panel.vue'
import ItemIcon from '../../components/dysonSphere/factory/item-icon.vue'
import {ensureFactoryIcons} from '../services/dysonSphere/factory-icons'

definePage({meta:{layout:'main',title:'特殊蓝图',keepAlive:true}})
const w=reactive(useIndustryPlanner())
ensureFactoryIcons()
// =============== 交付目标显示 ===============
// 说明：卡片单独显示大图标，选项菜单保留小图标帮助辨认产物。
const renderTargetItem=(option:SelectOption, selected:boolean)=>selected ? String(option.label) : h('span',{class:'inline-flex min-w-0 items-center gap-2'},[
  h(ItemIcon,{name:String(option.label),size:16}),
  h('span',{class:'truncate'},String(option.label)),
])
// 与量化工坊一致，支持用物品名或数字 ID 搜索可合成成品。
const filterByproductProduct=(pattern:string,option:SelectOption)=>{
  const query=pattern.trim().toLowerCase()
  return String(option.label).toLowerCase().includes(query) || String(option.value).includes(query)
}
// 星球选项省略重复的星系前缀，搜索仍支持从存档复制的原名。
const renderSiteLabel=(option:CascaderOption)=>h('span',{title:option.label},option.label)
const filterSite=(pattern:string,option:CascaderOption,path:CascaderOption[])=>{
  const query=pattern.trim().toLowerCase().replace(/\s*›\s*/g,' / ')
  return (typeof option.value==='number' && w.siteName(option.value).toLowerCase().includes(query)) ||
    path.map(node=>node.label).join(' / ').toLowerCase().includes(query)
}
// =============== 工作区状态 ===============
// 说明：检查窗由用户开合；重新选星只更新窗口内容。生成与预览仍由用户触发。
const inspectorOpen=ref(false)
const inspectorId=useId()
const inspector=ref<HTMLElement|null>(null)
const systemOpen=ref(false)
const starMap=ref<InstanceType<typeof StarMap> | null>(null)
function selectMapPlanet(id:number|null) {
  // 返回银河后，重选同一颗星球也能再次进入它所在的星系。
  if (id===w.resourceSite) starMap.value?.showPlanet(id)
  w.resourceSite=id
}
const orbitEnabled=ref(!window.matchMedia('(prefers-reduced-motion: reduce)').matches)
const view=ref<'relationships'|'stars'>('relationships')
const visualSwitch=ref<HTMLElement|null>(null)
const gapFocus=ref<{itemId:number}|null>(null)
const revealView=()=>{void nextTick(()=>visualSwitch.value?.scrollIntoView({block:'start'}))}
const locatePlanet=(id:number)=>{w.resourceSite=id;inspectorOpen.value=true;view.value='stars';revealView()}
const locateGap=(itemId:number)=>{gapFocus.value={itemId};view.value='relationships';revealView()}
const startPlan=()=>{gapFocus.value=null;view.value='relationships';void w.start()}
const selectedPlan=computed(()=>w.report?.planets.find(p=>p.id===w.resourceSite))
const selectedEnergy=computed(()=>w.energy.overrides.findIndex(p=>p.planetId===w.resourceSite))
const starOptions=computed(()=>(w.selection?.starSystems??[]).map(s=>({label:s.name,value:s.starId})))
const warehouseOptions=computed<SelectOption[]>(()=>[{label:'自动集中到一颗星球',value:0},{label:'允许分散暂存',value:'distributed'},...w.sites])
const receiverOptions=(id:number)=>(w.selection?.sites??[]).filter(p=>!p.gas&&p.starId===id).map(p=>({label:p.name,value:p.id}))
const addSphere=()=>w.dyson.supplies.push(new industryplan.DysonSupply({starId:starOptions.value[0]?.value??0,planetIds:[],availableMw:1000,efficiency:.8,uptime:1}))
const preferences=[{label:'建造简单',value:'construction'},{label:'减少运输',value:'logistics'},{label:'减少能耗',value:'energy'},{label:'减少游戏负载',value:'game-load'}]
const foundations=[{label:'不铺地基',value:'none'},{label:'仅施工区域',value:'construction'},{label:'整星陆地区域',value:'planet'}]
const levels=[1,2,3,4].map(value=>({value,label:'Mk.'+['I','II','III','IV'][value-1]}))
const phases:Record<string,string>={quant:'计算物料平衡',resources:'调查矿源',assign:'安排星球分工',blueprint:'生成并核验蓝图',repair:'调整局部布局',verified:'本轮核验通过',consolidate:'优化同目标施工分工',packaging:'整理规划报告'}
const sources:Record<string,string>={saved:'存档记录',generated:'已核对资源',candidate:'待精算矿点',unknown:'资料不足'}
const number=(v:number)=>v.toLocaleString('zh-CN',{maximumFractionDigits:2})
// =============== 存档选项 ===============
// 说明：游戏自动生成的 _lastexit_ / _autosave_* 存档名对玩家不直观，单独分组并换成可读名称、附修改时间；手动存档保持原名在前。
const autoSaveLabel=(name:string)=>{
  if(name==='_lastexit_')return '退出游戏时自动保存'
  if(name==='_autosave_errored')return '出错时自动保存'
  const slot=/^_autosave_(\d+)$/.exec(name)
  return slot?`自动保存 ${Number(slot[1])+1}`:null
}
const savedAt=(value:string)=>{const d=new Date(value);return Number.isNaN(d.getTime())?'':d.toLocaleString('zh-CN',{month:'2-digit',day:'2-digit',hour:'2-digit',minute:'2-digit'})}
const saveOptions=computed(()=>{
  const manual:{label:string,value:string}[]=[],auto:{label:string,value:string}[]=[]
  for(const s of w.saves){const label=autoSaveLabel(s.name);if(label){const time=savedAt(s.lastModifiedAt);auto.push({label:time?`${label} · ${time}`:label,value:s.id})}else manual.push({label:s.name,value:s.id})}
  if(!auto.length)return manual
  return [...(manual.length?[{type:'group',label:'我的存档',key:'manual',children:manual}]:[]),{type:'group',label:'游戏自动存档',key:'auto',children:auto}]
})

// =============== 生成进度 ===============
// 说明：显示后台排除暂停后的用时。工地优化保持交付目标不变。
function duration(seconds:number, approximate = false) {
  if (seconds < 60) return `${seconds} 秒`
  const minutes = approximate ? Math.ceil(seconds / 60) : Math.floor(seconds / 60)
  if (minutes < 60) return `${minutes} 分钟`
  const hours = Math.floor(minutes / 60), rest = minutes % 60
  return `${hours} 小时${rest ? ` ${rest} 分钟` : ''}`
}
const estimateLabel = computed(() => {
  const task = w.task
  const phase = task?.progress.phase
  if (!task?.estimate) {
    if (phase === 'blueprint') return '正在核验本批施工，暂不估时'
    if (phase === 'consolidate') return '正在尝试减少施工星球，暂不估时'
    if (phase === 'repair') return '正在重排工地，暂不估时'
    if (phase === 'verified' || phase === 'packaging') return '正在整理本轮核验结果'
    return '正在按目标估算时间…'
  }
  const low = duration(task.estimate.minSeconds, true), high = duration(task.estimate.maxSeconds, true)
  const scope = phase === 'blueprint' ? '本批施工' : phase === 'consolidate' ? '本轮工地优化' : '目标产线'
  return `${scope}预计还需 ${low === high ? low : `${low} 至 ${high}`}`
})
const phaseLabel = computed(() => {
  if (w.task?.state === 'cancelling') return '正在取消规划'
  if (w.paused) return '计算已暂停'
  if (w.running) return phases[w.task?.progress.phase ?? ''] ?? '正在准备规划'
  return w.report ? '规划结果已更新' : '准备规划'
})
</script>

<template>
  <!-- ~ 特殊蓝图工作台：紧凑输入、真实星图与按需检查 -->
  <main class="industry-page">
    <header class="toolbar">
      <div class="page-title"><Orbit :size="19"/><h1>特殊蓝图</h1><span class="active-tool">跨星球产业线</span></div>
      <div class="save-toolbar">
        <span class="directory-mode" :title="w.root||w.suggested">{{w.temporaryRoot?'临时目录':'跟随游戏设置'}}</span>
        <n-select class="save-select" size="small" filterable :value="w.saveId" :loading="w.busy" :disabled="w.busy" :options="saveOptions" placeholder="选择存档" @update:value="w.chooseSave"/>
        <n-button size="small" quaternary :disabled="w.busy" title="临时选择其他存档目录" @click="w.openDirectory(true)"><FolderOpen :size="17"/></n-button>
        <n-button v-if="w.temporaryRoot" size="tiny" @click="w.restoreDirectory">恢复跟随</n-button>
      </div>
    </header>
    <div class="workbench">
      <aside class="controls">
        <!-- ~ 交付目标 -->
        <!-- * 说明：卡片突出产物与每分钟净产量，交付星球和移除操作放在次要行。 -->
        <!-- * 交互：没有目标时通过主按钮新增，已有目标时可以继续添加或移除。 -->
        <section class="control-section delivery-goals">
          <div class="goal-heading"><Crosshair :size="15" aria-hidden="true" /><h2>交付目标</h2></div>
          <div v-if="!w.targets.length" class="target-empty">
            <strong>还没有交付目标</strong>
            <span>选择要生产的物品和每分钟净产量。</span>
            <n-button size="small" type="primary" block @click="w.addTarget">
              <template #icon><Plus :size="15" /></template>添加目标
            </n-button>
          </div>
          <div v-else class="target-list">
            <div v-for="(target,index) in w.targets" :key="target.key" class="target-card ds-bracket">
              <div class="target-main">
                <ItemIcon :name="target.item ? w.itemName(target.item) : ''" :size="34" />
                <n-select v-model:value="target.item" size="small" filterable :options="w.items" :render-label="renderTargetItem" :title="target.item ? w.itemName(target.item) : undefined" placeholder="选择产物" class="target-item" aria-label="交付产物" />
                <n-input-number v-model:value="target.rate" size="small" :min=".001" :show-button="false" class="target-rate" aria-label="净产量（件/分钟）" title="每分钟净产量">
                  <template #suffix><span class="target-unit">/min</span></template>
                </n-input-number>
              </div>
              <div class="target-destination">
                <label>交付至<n-cascader v-model:value="target.delivery" class="target-planet-select" size="small" expand-trigger="click" check-strategy="child" separator=" › " filterable clearable :options="w.deliverySites" :filter="filterSite" :render-label="renderSiteLabel" placeholder="中心星球" aria-label="交付星球" /></label>
                <n-button size="tiny" quaternary class="target-remove" aria-label="移除目标" title="移除目标" @click="w.targets.splice(index,1)"><template #icon><X :size="14" /></template></n-button>
              </div>
            </div>
            <n-button size="small" dashed block class="target-add" :disabled="w.targets.length>=100" @click="w.addTarget">
              <template #icon><Plus :size="14" /></template>添加目标
            </n-button>
          </div>
        </section>
        <!-- ~ 副产物加工 -->
        <!-- * 说明：按主单的净余料和辅料来源列出可加工成品，选择顺序就是加工优先级。 -->
        <!-- * 交互：勾选后搜索并按优先顺序选择成品，同时选择辅料来源。 -->
        <!-- * 依赖：沿用量化中的可合成物品；产量由本次存档规划核验。 -->
        <!-- * 边界：未选择成品时不提交；剩余副产物是否入库由仓储设置独立控制。 -->
        <section class="control-section" aria-label="副产物加工">
          <n-checkbox v-model:checked="w.form.processByproducts">用副产物加工物品</n-checkbox>
          <template v-if="w.form.processByproducts">
            <label>辅料来源<n-select v-model:value="w.form.byproductMaterialSource" size="small"
              :options="[{label:'只用剩余物料',value:'leftovers'},{label:'允许产线补齐辅料',value:'supplement'}]" aria-label="副产物加工辅料来源" /></label>
            <p v-if="w.byproductPreview?.leftovers.length" class="hint">主单净余料：{{w.byproductPreview.leftovers.map(row => w.itemName(row.itemId) + ' ' + number(row.ratePerMinute) + '/min').join('、')}}</p>
            <n-select v-model:value="w.form.byproductProductIds" size="small" class="min-w-0" multiple filterable clearable
              :options="w.byproductProductOptions" :filter="filterByproductProduct" :render-label="renderTargetItem"
              :loading="w.byproductPreviewLoading" :disabled="!w.byproductProductOptions.length"
              aria-label="副产物加工成品" placeholder="按优先级选择成品，可搜索名称或 ID" />
            <p class="hint" role="status">{{w.byproductHint}}</p>
          </template>
        </section>
        <section class="control-section">
          <label>中心星球<n-select size="small" filterable clearable v-model:value="w.form.center" :options="w.sites" placeholder="自动选择"/></label>
          <label v-if="w.selection?.technology">
            <span class="label-line">规划科技<n-tooltip><template #trigger><Info :size="12" class="label-info" tabindex="0" aria-label="存档科技详情"/></template>存档采矿 ×{{number(w.selection.technology.miningSpeed)}} · 运输船 {{w.selection.technology.shipCargo}} 件/艘 · 运输机 {{w.selection.technology.droneCargo}} 件/架<br/>单图最多 {{number(w.selection.technology.blueprintLimit)}} 座建筑、{{number(w.selection.technology.foundationLimit)}} 格地基</n-tooltip></span>
            <n-select size="small" :value="w.form.technologyMode" :options="[{label:'使用存档科技',value:'save'},{label:'手动模拟科技',value:'custom'}]" @update:value="w.setTechnology"/>
          </label>
          <n-tooltip placement="right"><template #trigger><n-checkbox v-model:checked="w.form.developFully">充分开发规划星球</n-checkbox></template>保持设定的交付量不变，优先用足规划星球的矿源和可施工空间，尽量减少需要施工的星球。</n-tooltip>
        </section>
        <section class="control-section">
          <div class="section-title"><h2>能源</h2><n-checkbox v-model:checked="w.form.power">配套供电</n-checkbox></div>
          <EnergyChoice v-if="w.form.power" v-model="w.energy.default" :sites="w.sites" :item-name="w.itemName"/>
          <p v-else class="hint">结果会列出需要接入的电网功率。</p>
          <n-checkbox v-model:checked="w.form.fuel">制造发电燃料与透镜</n-checkbox>
        </section>
        <section class="control-section">
          <h2>临界光子</h2>
          <n-select size="small" v-model:value="w.dyson.mode" :options="[{label:'尚未配置戴森球',value:'unconfigured'},{label:'已有戴森球，自行接收',value:'sphere'},{label:'由玩家持续外供光子',value:'external'}]"/>
          <template v-if="w.dyson.mode==='external'">
            <label>持续外供上限
              <n-input-number v-model:value="w.dyson.externalPhotonLimitPerMinute" size="small" :min="0" :show-button="false" clearable placeholder="选填" :input-props="{'aria-label': '持续外供上限（件/分）'}">
                <template #suffix>件/分</template>
              </n-input-number>
            </label>
            <p class="hint">已将临界光子计入「持续外供物品」。</p>
          </template>
          <template v-if="w.dyson.mode==='sphere'">
            <div v-for="(sphere,index) in w.dyson.supplies" :key="index" class="sphere-source">
              <div class="target-row"><n-select size="small" :value="sphere.starId" filterable :options="starOptions" placeholder="戴森球所在恒星" @update:value="(id:number)=>{sphere.starId=id;sphere.planetIds=[]}"/><n-button size="tiny" quaternary title="移除戴森球" @click="w.dyson.supplies.splice(index,1)"><X :size="14"/></n-button></div>
              <n-select size="small" v-model:value="sphere.planetIds" multiple filterable :options="receiverOptions(sphere.starId)" placeholder="选择接收星球"/>
              <label>扣除其他用途后的可用功率 · MW<n-input-number size="small" v-model:value="sphere.availableMw" :min="1"/></label>
              <div class="two-fields"><label>接收效率<n-input-number size="small" v-model:value="sphere.efficiency" :min=".01" :max="1" :step=".05"/></label><label>可保证连续率<n-input-number size="small" v-model:value="sphere.uptime" :min=".01" :max="1" :step=".05"/></label></div>
            </div>
            <n-button size="tiny" :disabled="!w.selection" @click="addSphere">添加戴森球</n-button>
            <n-checkbox v-model:checked="w.dyson.lenses">使用普通引力透镜</n-checkbox>
            <p class="hint">光子和射线发电共用功率额度。接收效率、连续率按所选位置确认。</p>
          </template>
        </section>
        <details class="control-section"><summary>建造与量化设置</summary>
          <div class="check-list">
            <n-checkbox v-model:checked="w.form.mining">新建采矿设施</n-checkbox>
            <n-tooltip><template #trigger><n-checkbox :checked="w.form.mining && w.form.maximizeMining" :disabled="!w.form.mining" @update:checked="w.form.maximizeMining = $event">最大化矿机产出</n-checkbox></template>在本单供电和物流塔上限内，尽量提高已用固体矿堆的出矿带总产能。额外矿石进入矿区物流塔。</n-tooltip>
            <n-checkbox v-model:checked="w.form.logistics">规划星际运输</n-checkbox><n-checkbox v-model:checked="w.form.storage">储存剩余副产物</n-checkbox><n-checkbox v-model:checked="w.form.spray">增产剂喷涂</n-checkbox><n-checkbox v-model:checked="w.form.buffer">中转箱与储液罐</n-checkbox>
          </div>
          <label>优化偏好<n-select size="small" v-model:value="w.form.preference" :options="preferences"/></label>
          <label>计算档位<n-select size="small" v-model:value="w.form.profile" :options="[{label:'标准',value:'standard'},{label:'低算力',value:'low'}]"/></label>
          <n-checkbox v-model:checked="w.form.useGPU">使用 GPU 加速生成</n-checkbox>
          <n-checkbox v-model:checked="w.form.pauseBetweenWindows">分段计算，每 3 分钟暂停</n-checkbox>
          <label>固体采矿设备<n-select size="small" v-model:value="w.form.facility" :options="[{label:'小型采矿机',value:2301},{label:'大型采矿机',value:2316}]"/></label>
          <label>采矿科技倍率<n-input-number size="small" v-model:value="w.form.miningSpeed" :disabled="w.form.technologyMode==='save'" :min=".1" :step=".1"/></label>
          <label v-if="w.form.facility===2316">大矿机工作倍率<n-input-number size="small" v-model:value="w.form.minerSpeed" :min="1" :max="3" :step=".1"/></label>
          <label>地基<n-select size="small" v-model:value="w.form.foundation" :options="foundations"/></label>
          <template v-if="w.form.storage"><label>副产物仓储星<n-select size="small" v-model:value="w.form.warehouse" :options="warehouseOptions" filterable clearable placeholder="自动集中到一颗星球"/></label><label>空仓缓冲 · 分钟<n-input-number size="small" v-model:value="w.form.minutes" :min="1"/></label></template>
          <template v-if="w.form.spray"><label>喷涂方式<n-select size="small" v-model:value="w.form.sprayMode" :options="[{label:'额外产出',value:2},{label:'生产加速',value:1}]"/></label><label>增产等级<n-select size="small" v-model:value="w.form.sprayPoints" :options="[1,2,4].map(value=>({label:value+' 点',value}))"/></label></template>
          <div class="two-fields"><label>传送带<n-select size="small" v-model:value="w.form.belt" :options="levels.slice(0,3)"/></label><label>分拣器<n-select size="small" v-model:value="w.form.sorter" :options="levels"/></label></div>
        </details>
        <details class="control-section"><summary>配方与玩家外供</summary>
          <label>持续外供物品<n-select size="small" multiple filterable clearable v-model:value="w.externalItems" :options="w.externalItemOptions" placeholder="原料或半成品"/></label>
          <div class="target-row"><n-select size="small" filterable v-model:value="w.ruleItem" :options="w.items" placeholder="指定配方的物品"/><n-button size="tiny" :disabled="!w.ruleItem" @click="w.addRule">添加</n-button></div>
          <div v-for="(rule,index) in w.rules" :key="rule.item" class="recipe"><div class="section-title"><b>{{w.itemName(rule.item)}}</b><n-button size="tiny" quaternary @click="w.rules.splice(index,1)">移除</n-button></div><n-select size="small" :value="rule.choice" :options="w.recipeChoices(rule)" @update:value="(value:number)=>{rule.choice=value;rule.building=0}"/><n-select v-if="rule.choice>0" size="small" v-model:value="rule.building" :options="w.buildings(rule)"/></div>
        </details>
        <details class="control-section"><summary>运输船与航程</summary>
          <label>单船载货 · 件<n-input-number size="small" v-model:value="w.form.cargo" :disabled="w.form.technologyMode==='save'" :min="1"/></label>
          <label>巡航速度 · 米/秒<n-input-number size="small" v-model:value="w.form.cruise" :disabled="w.form.technologyMode==='save'" :min="1"/></label>
          <n-checkbox v-model:checked="w.form.warpEnabled" :disabled="w.form.technologyMode==='save'">启用曲速航行</n-checkbox>
          <label v-if="w.form.warpEnabled">曲速 · 米/秒<n-input-number size="small" v-model:value="w.form.warp" :disabled="w.form.technologyMode==='save'" :min="1"/></label>
          <label v-if="w.form.warpEnabled">启用曲速距离 · 米<n-input-number size="small" v-model:value="w.form.warpDistance" :min="20000" :max="2147483647" :precision="0"/></label><label>额外装卸等候 · 秒<n-input-number size="small" v-model:value="w.form.turnaround" :min="1"/></label><label>每塔船数<n-input-number size="small" v-model:value="w.form.ships" :min="1" :max="10"/></label>
        </details>
      </aside>
      <section class="visual-workspace" :class="{'has-report':!!w.report}">
        <header v-if="w.selection" ref="visualSwitch" class="visual-switch" aria-label="工作台视角">
          <button type="button" :aria-pressed="view==='relationships'" @click="view='relationships'"><GitFork :size="15" aria-hidden="true"/> 关系图与决策</button>
          <button type="button" :aria-pressed="view==='stars'" @click="view='stars'"><Orbit :size="15" aria-hidden="true"/> 存档星图</button>
        </header>
        <!-- ~ 切星图时停用关系图，拖动布局只保留在当前存档和任务内。 -->
        <div v-if="w.selection" v-show="view==='relationships'" class="planning-telemetry">
          <KeepAlive :key="`${w.selection.snapshotId}/${w.task?.id ?? ''}`">
            <RelationshipGraph v-if="view==='relationships'" :report="w.report" :graph="w.traceGraph" :task-id="w.task?.id" :gap-focus="gapFocus" :targets="w.targets" :item-name="w.itemName" :site-name="w.siteName" @locate="locatePlanet"/>
          </KeepAlive>
          <DecisionTimeline v-if="view==='relationships'" :events="w.traceEvents" :truncated="w.traceTruncated" :task-id="w.task?.id" :site-name="w.siteName" :item-name="w.itemName" @locate="locatePlanet"/>
        </div>
        <div v-if="!w.selection || view==='stars'" class="map-wrap">
          <StarMap v-if="w.selection" ref="starMap" :selection="w.selection" :report="w.report" :selected="w.resourceSite" :orbit-enabled="orbitEnabled" :loading="w.busy" :inspector="inspector" @select="(id:number)=>w.resourceSite=id" @system-change="(open:boolean)=>systemOpen=open"/>
          <div v-else class="empty-map"><Orbit :size="56" :stroke-width=".8"/><h2>{{w.busy?'正在读取星区':'从一份存档开始'}}</h2><p>选择顶部存档，查看资源与可建设星球。</p><n-button v-if="!w.saves.length&&!w.busy" size="small" @click="w.openDirectory(true)">选择存档目录</n-button></div>
          <!-- ~ 星球详情悬浮窗 -->
          <!-- * 交互：标题按钮通过鼠标或键盘开合，选星只更新标题与内容。 -->
          <!-- * 边界：展开内容在窗内滚动，收起后退出键盘顺序。 -->
          <aside v-if="w.selection" ref="inspector" class="inspector map-hud ds-bracket" :class="{'is-expanded':inspectorOpen}" aria-label="星球详情">
            <h2>
              <button type="button" class="inspector-toggle" :aria-expanded="inspectorOpen" :aria-controls="inspectorId" @click="inspectorOpen=!inspectorOpen">
                <span :title="w.currentResources?.name??'星球详情'">{{w.currentResources?.name??'星球详情'}}</span>
                <ChevronDown :size="16" aria-hidden="true" />
              </button>
            </h2>
            <div :id="inspectorId" class="inspector-drawer" :inert="!inspectorOpen">
              <div class="inspector-scroll">
                <div class="inspector-content">
                  <n-cascader :value="w.resourceSite" class="min-w-0" size="small" placement="bottom-end" expand-trigger="click" check-strategy="child" separator=" › " filterable clearable :options="w.inspectSites" :filter="filterSite" :render-label="renderSiteLabel" placeholder="搜索或点击星球" aria-label="搜索星球" @update:value="selectMapPlanet" />
                  <n-checkbox v-if="systemOpen" v-model:checked="orbitEnabled" size="small">公转动画</n-checkbox>
                  <template v-if="w.currentResources">
                    <p class="inspector-meta">{{w.currentResources.gas?'气态巨星':'固态星球'}} · {{sources[w.currentResources.source]??'资料待确认'}}</p>
                    <div v-if="selectedPlan" class="planet-summary"><strong>{{selectedPlan.modules}} 个制造模块</strong><span>{{number(selectedPlan.buildings)}} 座建筑</span><span>{{number(selectedPlan.power?.powerMw??selectedPlan.powerMw)}} MW</span><n-button v-for="(s,i) in selectedPlan.sheets" :key="s.id" size="small" @click="w.showPreview(s.id)">预览施工图 {{i+1}}</n-button></div>
                    <details><summary>星球资源 <span class="inspector-count">{{w.currentResources.resources.length}} 种</span></summary><ul><li v-for="res in w.currentResources.resources" :key="res.itemId"><span>{{w.itemName(res.itemId)}}</span><span v-if="res.availableCount!=null">{{number(res.availableCount)}} 处可用</span><span v-else-if="res.count!=null">{{number(res.count)}} 处</span><span v-else>待调查</span></li></ul><n-button v-if="w.currentResources.source==='candidate'" size="tiny" :disabled="w.running" :loading="w.inspecting" @click="w.inspectResources">调查这颗星球</n-button></details>
                    <details v-if="!w.currentResources.gas"><summary>这颗星球的电源</summary><EnergyChoice v-if="selectedEnergy>=0" v-model="w.energy.overrides[selectedEnergy]!.choice" :sites="w.sites" :item-name="w.itemName"/><n-button v-else size="small" @click="w.overrideEnergy(w.currentResources.id)">单独指定</n-button><n-button v-if="selectedEnergy>=0" size="tiny" quaternary @click="w.energy.overrides.splice(selectedEnergy,1)">恢复默认策略</n-button></details>
                  </template>
                </div>
              </div>
            </div>
          </aside>
        </div>
        <div class="run-bar">
          <div class="run-status">
            <strong role="status">{{phaseLabel}}</strong>
            <div v-if="w.task && (w.task.state==='running' || w.paused)" class="run-time" role="timer" aria-live="off" title="按本次分工和本机速度估算，重排布局时会更新。暂停时间不计入用时。">
              <b>{{estimateLabel}}</b><span>已计算 {{duration(w.task.elapsedSeconds)}}</span>
            </div>
            <span v-else-if="w.report && w.task">计算用时 {{duration(w.task.elapsedSeconds)}}<template v-if="w.report.gpu"> · {{w.report.gpu.device || 'CPU'}}<template v-if="w.report.gpu.batches"> · GPU 筛查 {{w.report.gpu.batches}} 批</template><template v-if="w.report.gpu.fallback"> · {{w.report.gpu.fallback}}，已转 CPU</template><template v-else-if="!w.report.gpu.batches"> · 本单无需批量筛查</template></template></span>
            <span v-else-if="!w.running">按存档资源、已有建筑与所选条件安排新产线。</span>
            <div v-if="w.developmentProgress && (w.task?.state==='running' || w.paused)" class="run-time" aria-label="工地优化进度" aria-live="off">
              <span><b>同目标工地数</b> 基准 {{w.developmentProgress.total}} 颗 → 已核验 {{w.developmentProgress.completed}} 颗</span>
              <span v-if="w.developmentProgress.planetId">
                <b>{{w.developmentProgress.kind==='consolidate-accepted'?'最近通过撤站核验':'最近试排撤站'}}</b>
                <n-button size="tiny" text @click="locatePlanet(w.developmentProgress.planetId)">{{w.siteName(w.developmentProgress.planetId)}}</n-button>
              </span>
            </div>
          </div>
          <n-button v-if="w.running||w.paused" size="small" :disabled="w.task?.state==='cancelling'" @click="w.cancel">取消</n-button>
          <n-button v-if="w.paused" type="primary" @click="w.resume">继续计算</n-button>
          <n-button v-else type="primary" :loading="w.running" :disabled="!w.ready||w.busy||w.running" @click="startPlan">生成规划</n-button>
        </div>
        <p v-if="w.directResourceError||w.error" class="problem" role="alert">{{w.directResourceError||w.error}}</p>
        <p v-if="w.task?.state==='cancelled'" class="hint result-message">规划已取消，可以调整条件后重新生成。</p>
        <p v-if="w.exported" class="hint result-message">已导出至 {{w.exported}}</p>
        <PlanResult v-if="w.report" :report="w.report" :byproduct-requested="w.form.processByproducts" :item-name="w.itemName" :site-name="w.siteName" :exporting="w.exporting" @preview="w.showPreview" @export="w.exportPack" @select-gap="locateGap" @select-planet="locatePlanet"/>
      </section>
    </div>
    <n-modal :show="w.previewId!=null" @update:show="(open:boolean)=>{if(!open)w.closePreview()}"><div class="planet-preview"><div class="section-title"><h2>{{w.previewName}}</h2><n-button size="small" @click="w.closePreview">关闭</n-button></div><ViewerPanel v-if="w.previewCode" :code="w.previewCode" interactive/><p v-else-if="w.previewError">{{w.previewError}}</p><n-spin v-else size="small"/></div></n-modal>
  </main>
</template>

<style scoped lang="scss">
.run-time{display:flex;align-items:baseline;flex-wrap:wrap;gap:4px 12px;font-variant-numeric:tabular-nums}.run-time b{font-weight:500}
.industry-page{height:100%;display:flex;flex-direction:column;overflow:hidden;color:var(--ds-text-primary)}
.toolbar,.page-title,.save-toolbar,.section-title,.target-row,.run-bar{display:flex;align-items:center;gap:10px}.toolbar{padding:12px 18px;border-bottom:1px solid var(--ds-border-default);justify-content:space-between;flex-wrap:wrap}.page-title{white-space:nowrap}.active-tool{font-size:12px;border-left:1px solid var(--ds-border-default);padding-left:12px;color:var(--ds-text-secondary)}h1,h2,p{margin:0}h1{font-size:18px;font-weight:600}h2{font-size:14px;font-weight:600}.save-select{width:240px}.directory-mode{font-size:11px;color:var(--ds-text-secondary)}
.workbench{display:grid;grid-template-columns:clamp(266px,calc(15vw + 93px),310px) minmax(0,1fr);flex:1;min-height:0}
// 预留滚动条槽位，避免分组展开时表单变窄、交付目标卡片跨过容器断点。
.controls{overflow:auto;scrollbar-gutter:stable;border-right:1px solid var(--ds-border-default);background:var(--ds-bg-sidebar)}
.control-section{padding:16px;border-bottom:1px solid var(--ds-border-subtle);display:grid;gap:10px}.section-title{justify-content:space-between}.sphere-source,.recipe{display:grid;gap:8px;padding:10px 0;border-bottom:1px solid var(--ds-border-subtle)}.target-row>:first-child{flex:1;min-width:0}label{display:grid;gap:5px;font-size:12px;color:var(--ds-text-secondary)}.two-fields{display:grid;grid-template-columns:1fr 1fr;gap:8px;min-width:0}.check-list{display:grid;gap:8px}.hint{font-size:12px;line-height:1.65;color:var(--ds-text-secondary)}details.control-section{display:block}summary{display:flex;gap:7px;align-items:center;cursor:pointer;list-style:none;font-size:13px;font-weight:600}summary::before{content:'›';display:inline-block;font-size:17px;line-height:1;transition:transform .15s}details[open]>summary::before{transform:rotate(90deg)}details[open]>summary{margin-bottom:12px}details.control-section>label,details.control-section>.two-fields,details.control-section>.target-row,details.control-section>.check-list{margin-bottom:10px}
.visual-workspace{min-width:0;min-height:0;overflow:auto;display:flex;flex-direction:column;container-type:inline-size}
.visual-workspace>*{flex:none}
.visual-switch{display:flex;gap:3px;align-items:center;padding:6px 10px;border-bottom:1px solid var(--ds-border-default);background:var(--ds-bg-sidebar)}
.visual-switch button{display:inline-flex;gap:6px;align-items:center;padding:6px 9px;color:var(--ds-text-secondary);border-radius:2px;font-size:12px}
.visual-switch button:hover,.visual-switch button[aria-pressed=true]{background:var(--ds-hover-bg);color:var(--ds-text-primary)}
.visual-switch button[aria-pressed=true]{box-shadow:inset 0 -1px var(--ds-brand)}
.planning-telemetry{
  --telemetry-panel:var(--ds-bg-panel);--telemetry-line:var(--ds-border-default);--telemetry-text:var(--ds-text-primary);--telemetry-muted:var(--ds-text-secondary);
  --telemetry-accent:var(--ds-brand);--telemetry-highlight:var(--ds-hover-bg);--telemetry-alert:var(--ds-warning);
  display:grid;grid-template-columns:minmax(0,1fr) clamp(194px,26%,255px);height:clamp(360px,57vh,655px);border-bottom:1px solid var(--ds-border-default);
}
@container (max-width:570px){.planning-telemetry{height:auto;grid-template-columns:minmax(0,1fr);grid-template-rows:minmax(300px,auto) minmax(150px,235px)}}
.map-wrap{--map-inspector-width:min(248px,48%);position:relative;flex:1 0 auto;min-height:300px;display:grid;grid-template-columns:minmax(0,1fr);grid-template-rows:1fr;border-bottom:1px solid var(--ds-border-default)}
.map-wrap>.star-map,.map-wrap>.empty-map{height:auto;min-height:0}
.visual-workspace.has-report>.map-wrap{min-height:clamp(360px,58vh,720px);flex-grow:0}
.empty-map{display:flex;flex-direction:column;align-items:center;justify-content:center;gap:12px;padding:16px;text-align:center;color:var(--ds-text-secondary)}
.empty-map h2{font-size:19px;color:var(--ds-text-primary)}.empty-map p{font-size:13px}

// ~ 面包屑、视角工具与详情窗共用日夜主题的括角和边框。
.map-wrap :deep(.map-hud){
  --bracket-size:12px;
  border:1px solid var(--ds-border-default);
  border-radius:2px;
  background:var(--ds-bg-panel-elevated);
  color:var(--ds-text-primary);
  box-shadow:var(--ds-active-glow);
}
.inspector{
  position:absolute;z-index:1;top:12px;right:12px;
  width:var(--map-inspector-width);max-height:min(62%,440px);
  display:grid;grid-template-rows:auto minmax(0,1fr);
}
.inspector-toggle{
  width:100%;min-height:34px;display:flex;align-items:center;justify-content:space-between;gap:8px;
  padding:4px 10px 4px 12px;border-radius:inherit;text-align:left;font:inherit;
  &:hover,&:focus-visible{background:var(--ds-hover-bg);color:var(--ds-brand)}
  span{min-width:0;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
  svg{flex:none;color:var(--ds-text-secondary);transition:transform .18s ease-out}
}
.inspector-drawer{display:grid;grid-template-rows:0fr;min-height:0;transition:grid-template-rows .18s ease-out}
.inspector.is-expanded{
  .inspector-drawer{grid-template-rows:1fr}
  .inspector-toggle svg{transform:rotate(180deg)}
  .inspector-scroll{overflow:auto}
}
.inspector-scroll{min-height:0;overflow:hidden;overscroll-behavior:contain}
.inspector-content{display:grid;gap:8px;padding:10px 12px 12px;border-top:1px solid var(--ds-border-default)}
.inspector-meta{font-size:12px;color:var(--ds-text-secondary)}
.inspector-count,.inspector li span:last-child,.planet-summary span{font-family:var(--ds-font-display);font-variant-numeric:tabular-nums}
.inspector-count,.inspector li span:last-child{color:var(--ds-text-secondary)}
.inspector details{padding-top:8px;border-top:1px solid var(--ds-border-subtle)}
.inspector ul{list-style:none;margin:0 0 10px;padding:0;display:grid;gap:7px}
.inspector li{display:flex;justify-content:space-between;font-size:12px;gap:6px}
.planet-summary{display:grid;grid-template-columns:1fr 1fr;gap:6px;font-size:12px}.planet-summary strong,.planet-summary button{grid-column:1/-1}
.run-bar{padding:14px 18px;border-bottom:1px solid var(--ds-border-subtle)}.run-status{flex:1;display:grid;gap:3px;font-size:13px}.run-status span{font-size:12px;color:var(--ds-text-secondary)}.problem{margin:14px 18px;border-left:3px solid var(--ds-border-strong);padding:8px 12px;font-size:13px}.result-message{padding:10px 18px}.planet-preview{display:grid;grid-template-rows:auto 1fr;height:min(80vh,850px);width:min(90vw,1200px);padding:14px;gap:12px;box-sizing:border-box;background:var(--ds-bg-panel);border:1px solid var(--ds-border-default);border-radius:4px}

// ~ 目标卡片沿用量化页的括角、物品图标与产量数字样式。
.delivery-goals{container-type:inline-size}
.goal-heading{display:flex;align-items:center;gap:8px;color:var(--ds-brand)}
.goal-heading h2{font-size:16px;color:var(--ds-text-primary)}
.target-list{display:grid;gap:8px}
.target-empty{display:grid;gap:5px;padding:12px;border:1px dashed var(--ds-border-strong);border-radius:2px;background:var(--ds-bg-panel);font-size:12px;color:var(--ds-text-secondary)}
.target-empty strong{font-size:13px;color:var(--ds-text-primary)}
.target-empty button{margin-top:5px}
.target-card{display:grid;gap:8px;padding:9px 10px 7px;border-radius:2px;background:var(--ds-bg-panel-elevated)}
.target-card:hover,.target-card:focus-within{--bracket-color:var(--ds-brand)}
.target-main{--target-rate-width:116px;display:grid;grid-template-columns:auto minmax(0,1fr) var(--target-rate-width);align-items:center;gap:6px}
.target-item :deep(.n-base-selection){--n-border:1px solid transparent!important;--n-color:transparent!important;--n-text-color:var(--ds-text-primary)!important;--n-padding-single-left:2px!important;--n-font-size:14px!important;font-weight:700}
.target-rate :deep(.n-input){--n-color:var(--ds-hover-bg)!important;--n-border:1px solid transparent!important;--n-font-size:17px!important;--n-padding-left:6px!important;--n-padding-right:5px!important;font-family:var(--ds-font-display);font-weight:650;font-variant-numeric:tabular-nums}
.target-unit{font-size:10px;font-weight:500;color:var(--ds-text-secondary)}
.target-destination{display:flex;align-items:center;gap:5px;padding-top:5px;border-top:1px solid var(--ds-border-subtle)}
.target-destination label{display:flex;flex:1;min-width:0;align-items:center;gap:8px;white-space:nowrap}
.target-planet-select{flex:1;min-width:0}
.target-destination :deep(.n-base-selection){--n-border:1px solid transparent!important;--n-color:transparent!important;--n-padding-single-left:3px!important}
.target-remove{color:var(--ds-text-secondary)}
.label-line{display:inline-flex;align-items:center;gap:4px}.label-info{color:var(--ds-text-muted);cursor:help}.label-info:hover,.label-info:focus-visible{color:var(--ds-brand);outline:none}
@media(prefers-reduced-motion:reduce){summary::before,.inspector-drawer,.inspector-toggle svg{transition:none}}
@media(max-width:1150px){.directory-mode{display:none}}
@container (max-width:280px){
  .target-main{grid-template-columns:auto minmax(0,1fr);column-gap:8px;row-gap:2px}
  .target-main>.factory-item-icon{grid-row:span 2}
  .target-rate{width:min(100%,var(--target-rate-width))}
}
@container (max-width:520px){.inspector{top:54px;width:min(220px,44%);max-height:39%}}
@media(max-width:800px){
  .industry-page{overflow:auto}
  .workbench{display:flex;flex-direction:column;flex:none}
  .controls{max-height:38vh;border-right:0;border-bottom:1px solid var(--ds-border-default)}
  .visual-workspace{overflow:visible}
  .map-wrap,.visual-workspace.has-report>.map-wrap{--map-inspector-width:min(220px,44%);min-height:0}
  .map-wrap>.star-map,.map-wrap>.empty-map{height:clamp(300px,49vh,540px)}
  .inspector{max-height:43%}
  .save-toolbar{width:100%}.save-select{flex:1;min-width:0}.toolbar{padding:12px}
}
</style>

<script setup lang="ts">
import {computed} from 'vue'
import {demand} from '../../../utils/industry-quantities'
import type {industryplan} from '../../../../wailsjs/go/models'
// =============== 单星的开工、补给与电力条件 ===============
const props=defineProps<{entries:industryplan.External[];itemName:(id:number)=>string;siteName:(id:number)=>string}>()
const drones=computed(()=>[...new Set(props.entries.filter(e=>e.kind==='local-drones').map(e=>props.itemName(e.itemId)))])
const supplies=computed(()=>props.entries.filter(e=>!['local-drones','battery-startup','solar-conditions','grid-power','charging-peak'].includes(e.kind)))
const power=computed(()=>props.entries.filter(e=>e.kind==='grid-power'||e.kind==='charging-peak'))
const reasons:Record<string,string>={'declared-input':'外供','fuel-input':'补给燃料',warpers:'补给翘曲器',transport:'由玩家运输','mining-disabled':'采集已关闭，需外供','collector-disabled':'外供巨星资源','collector-placement':'供应巨星采集物','resource-data':'待确认资源','resource-shortfall':'补足采集或运力','surplus-removal':'持续移出','external-photons':'外供临界光子'}
const number=(value:number)=>value.toLocaleString('zh-CN',{maximumFractionDigits:3})
</script>
<template>
  <section v-if="entries.length" class="conditions">
    <p v-if="drones.length"><strong>开工配备</strong>　本地物流运输机，负责{{drones.join('、')}}。</p>
    <p v-if="entries.some(e=>e.kind==='battery-startup')"><strong>启动物资</strong>　投入第一批空蓄电器。</p>
    <p v-if="entries.some(e=>e.kind==='solar-conditions')"><strong>启动供电</strong>　确认日照并充满跨夜蓄电器。</p>
    <p v-for="e in power" :key="e.kind"><strong>{{e.kind==='grid-power'?'持续接入电网':'物流塔充电峰值'}}</strong>　{{number(e.powerMw??0)}} MW</p>
    <p v-if="power.some(e=>e.kind==='charging-peak')">此上限按这颗星球图中所有物流塔同时以设定功率充电计算。实际平均耗电随发船、配送和充电设置变化。</p>
    <!-- ~ 逐星外供与轨道采集指引 -->
    <!-- * 说明：从同一条逐星外供记录展示物料、收货星、速率和轨道采集候选。 -->
    <!-- * 交互：玩家在游戏内选星、施工并实测到货量，或调整持续外供后重算。 -->
    <!-- * 依赖：报告的 orbitalSupply 及后端按禁运规则筛选的 candidates。 -->
    <!-- * 边界：旧报告和普通外供沿用原有显示，空候选时仅提示改用其他供货方式。 -->
    <template v-for="(e,i) in supplies" :key="i">
      <p v-if="!e.orbitalSupply"><strong>{{reasons[e.kind]??'持续补给'}}</strong>　{{itemName(e.itemId)}} {{demand(e.ratePerMinute)}} 件/分<span v-if="e.peerPlanetId"> → {{siteName(e.peerPlanetId)}}</span></p>
      <div v-else class="my-2 border-l-2 border-[var(--ds-border-strong)] pl-3">
        <p><strong>{{!e.orbitalSupply.candidates?.length?'轨道采集缺口':e.kind==='declared-input'?'持续外供':'手动轨道采集指引'}}</strong>　{{itemName(e.itemId)}} {{demand(e.ratePerMinute)}} 件/分 · 固态收货星 {{siteName(e.planetId)}}</p>
        <template v-if="e.orbitalSupply.candidates?.length">
          <p v-if="e.kind==='declared-input'">可尝试手动轨道采集，也可用其他方式持续供货。若选择轨道采集，请从下列存档资源候选中自行选择气态星：</p>
          <p v-else>请从存档资源候选中自行选择气态星：</p>
          <ul class="list-disc pl-5">
            <li v-for="source in e.orbitalSupply.candidates" :key="source.planetId">{{source.name?`${source.name}（${source.planetId}）`:`星球 ${source.planetId}`}}</li>
          </ul>
          <ol class="my-1 list-decimal pl-5">
            <li>原版气态星无法粘贴蓝图。请在选定气态星的赤道手动放置轨道采集器。</li>
            <li>确认收货星上该物料的本地外供接入口。在星际物流塔的对应货槽设为「星际需求」，启用「轨道采集器」，给塔供电并装入运输船。</li>
            <li>若接入塔使用指定航线或受规划站组约束，且承担规划内航线，请保留它的航线和站组。另建专用收货塔，允许普通配对且不加入规划站组，再用传送带把采集物送到原外供接入口。</li>
          </ol>
          <p>核对天体航线、禁运与运输船航程，跨恒星时按实际航程准备翘曲器。请在游戏中持续观察到货量，再按实测增补采集器和运输船。</p>
          <p v-if="e.kind==='collector-placement'">将该物料加入「持续外供物品」后重新规划。</p>
        </template>
        <p v-else>当前没有可用的轨道采集候选。请改用其他方式持续供货，并将该物料加入「持续外供物品」后重新规划。</p>
      </div>
    </template>
  </section>
</template>
<style scoped>
.conditions{margin:10px 0}.conditions p{margin:4px 0}.conditions p,.conditions li{font-size:12px;line-height:1.7;color:var(--ds-text-secondary)}.conditions strong{color:var(--ds-text-primary);font-weight:500}
</style>

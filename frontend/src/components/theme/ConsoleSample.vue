<script setup lang="ts">
import {computed, defineAsyncComponent, ref} from 'vue'
import {Activity, Archive, FolderOpen, Play, RefreshCw, Search, Server, Settings2, Terminal, Users, Wrench} from '@lucide/vue'
import {useSurface} from '../../services/theme/surface'

// =============== 设备模块的只读演示 ===============
// 复用网速图的无采样视图，日志允许按示例内容本地过滤，不读网卡、进程和日志文件。
const NetworkTrendChart = defineAsyncComponent(() => import('../dysonSphere/network-trend-chart.vue'))
defineProps<{module:string}>()
const surface = useSurface()
const text = ref('')
const entries = [
  ['14:25:03','应用个人主题','已切换到我的盒子'],
  ['14:24:37','保存主题','已保存到个人主题库'],
  ['14:22:01','打开主题设计器','已打开独立设计窗口'],
  ['14:20:26','启动戴森球盒子','已载入用户界面设置'],
]
const rows = computed(() => entries.filter(row=>row.join(' ').includes(text.value.trim())))
const hint = () => surface.notice('预览只显示示例，不会启动服务或访问真实日志。')
</script>
<template>
  <!-- ~ 开服控制台与日志均沿用原生页面的内容顺序 -->
  <div v-if="module==='game.headless'" class="console-sample" @click="hint">
    <header>
      <div class="line">
        <Server :size="22" /><h1>服务器控制台</h1><small>未运行</small><em />
        <RefreshCw :size="16" /><Settings2 :size="16" /><Wrench :size="16" /><Play :size="16" />
      </div>
      <div class="line caption"><strong>Nebula · 无头服务器</strong><span>端口　8469</span><span>运行时长　--</span></div>
    </header>
    <div class="sections">
      <section>
        <h2><Activity :size="17" />网络趋势</h2>
        <div class="line rates"><span v-for="name in ['上行','下行','上行峰值','下行峰值']" :key="name">{{ name }}<b>0 Mbps</b></span></div>
        <div class="plot"><NetworkTrendChart :samples="[]" /></div>
      </section>
      <section>
        <h2><Settings2 :size="17" />开服依赖</h2>
        <div class="none">等待环境检查</div>
      </section>
      <section>
        <h2><Terminal :size="17" />服务器日志</h2>
        <div class="line"><span>BepInEx</span><span>全部等级</span><span>搜索日志</span></div>
        <div class="none frame">日志文件尚未生成</div>
      </section>
      <section><h2><Users :size="17" />在线连接</h2><div class="none">玩家连接数据不可用</div></section>
    </div>
  </div>
  <div v-else class="console-sample">
    <header class="line">
      <label class="line"><Search :size="15" /><input v-model="text" placeholder="搜索行为、原因或数据" /></label>
      <button @click="hint"><Settings2 :size="16" />高级筛选</button>
      <button aria-label="刷新日志" @click="hint"><RefreshCw :size="16" /></button>
      <button aria-label="打开日志目录" @click="hint"><FolderOpen :size="16" /></button>
      <button aria-label="打包日志" @click="hint"><Archive :size="16" /></button>
    </header>
    <div class="line caption">示例日志　共 {{ rows.length }} 条</div>
    <div class="timeline">
      <article v-for="[time,title,summary] in rows" :key="time">
        <small>{{ time }}　 Info</small><strong>{{ title }}</strong><span>{{ summary }}</span>
      </article>
      <p v-if="!rows.length">没有匹配的示例</p>
    </div>
  </div>
</template>
<style scoped lang="scss">
.console-sample { width:100%; height:100%; overflow:auto; padding:14px; box-sizing:border-box; container-type:inline-size;
  color:var(--ds-text-primary); font:13px/1.5 var(--ds-font-ui); }
.line, h2, button { display:flex; align-items:center; gap:12px; flex-wrap:wrap; min-width:0; }
h1, h2 { font-weight:650; margin:0; font-size:clamp(16px,2.45cqw,24px); }
h2 { font-size:15px; margin-bottom:18px; }
button {cursor:pointer; padding:5px 10px; &:hover { color:var(--ds-brand); } }
em, label, input { flex:1; }
label.line { min-width:min(215px,100%); flex-wrap:nowrap; }
input { min-width:0; outline:none; background:none; }
small,.caption,.none,.rates span { color:var(--ds-text-secondary); font-size:12px; }
.caption { padding:13px 0; }
header { border-bottom:1px solid var(--ds-border-default); }
header.line { padding-bottom:12px; }
.sections { display:grid; grid-template-columns:minmax(0,3fr) minmax(0,2fr); gap:32px; padding:24px 0; }
.rates { gap:24px; b { display:block; margin-top:6px; font:600 16px var(--ds-font-display); color:var(--ds-text-primary); } }
.plot { width:100%; height:200px; margin-top:16px; }
.none { text-align:center; padding:22px 10px; }
.frame { min-height:132px; margin-top:12px; border:1px solid var(--ds-border-default); }
.timeline { margin-left:10px; padding-left:18px; border-left:1px solid var(--ds-border-default); }
article { position:relative; display:grid; gap:8px; padding:16px; margin-bottom:12px;
  border-radius:4px; border:1px solid var(--ds-border-default); background:var(--ds-bg-panel);
  &::before { content:''; position:absolute; left:-23px; top:19px; width:8px; height:8px; border-radius:50%; border:2px solid var(--ds-brand); }
  small { font-family:var(--ds-font-mono); } span { color:var(--ds-text-secondary); } }
@container (max-width:580px) { .sections {grid-template-columns: minmax(0,1fr); } }
</style>

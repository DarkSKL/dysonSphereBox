<script setup lang="ts">
import {computed, ref, watch} from 'vue'
import {bridge, command, feedback, pending, problem, ready, stage} from '../overlay/surface'
import {bridgeLabels, gameStages, gameStageHints, locationLabel, percent, threatText, watts} from '../../services/game-display'
import type {GamePermissionStage} from '../../services/agent'

// =============== 推送式游戏监控 ===============
// 说明：数值只来自当前进档遥测，缺失的传感项不显示为零。免确认授权必须再次确认。
const summary = computed(() => bridge.value?.summary)
const mecha = computed(() => summary.value?.mecha)
const proposed = ref<GamePermissionStage>()
const gauges = computed(() => [
  {name: '能量', value: mecha.value?.energyRatio},
  {name: '护盾', value: mecha.value?.shieldRatio},
  {name: '生命', value: mecha.value?.hpRatio},
])
function select(value: GamePermissionStage) {
  proposed.value = undefined
  if (stage.value === value) return
  if (value === 'auto' || value === 'forbidden') proposed.value = value
  else command('game-stage', value)
}
function confirm() {
  if (proposed.value) command('game-stage', proposed.value)
  proposed.value = undefined
}
watch(stage, () => { proposed.value = undefined })
</script>

<template>
  <!-- ~ 状态与控制始终位于详情之前，旧桥不补查业务能力 -->
  <section class="pet-live monitor-card" aria-label="游戏监控">
    <header class="surface-row">
      <strong class="link" :class="{online: bridge?.state === 'connected_ingame'}">{{ bridgeLabels[bridge?.state ?? ''] ?? '正在连接' }}</strong>
      <button :disabled="!ready || !!pending" @click="command('bridge-reconnect')">复检</button>
      <button class="danger" @click="command('game-stop')">■ 急停</button>
    </header>
    <p v-if="bridge?.lastError" class="warning">{{ bridge.lastError }}</p>
    <div class="stages" role="group" aria-label="游戏权限">
      <button v-for="choice in gameStages" :key="choice.value" :disabled="!ready || !!pending"
        :aria-pressed="stage === choice.value" @click="select(choice.value)">{{ choice.label }}</button>
    </div>
    <section v-if="proposed" class="confirm">
      <p>{{ gameStageHints[proposed] }}设置会在重启后保留。</p>
      <div class="choices"><button @click="proposed = undefined">取消</button><button class="danger" @click="confirm">确认切换</button></div>
    </section>
    <p v-if="problem || feedback" role="status" :class="{warning: problem}">{{ problem || feedback }}</p>
    <template v-if="bridge">
      <div v-if="bridge.state === 'connected_ingame'" class="surface-row planet">
        <strong>{{ locationLabel(bridge) }}</strong>
        <small>{{ bridge.session.mode !== 'single' ? '联机只读' : bridge.session.phase === 'paused' ? '已暂停' : '单机' }}</small>
      </div>
      <p v-if="bridge.state === 'connected_ingame'" :class="bridge.threat?.active || bridge.threat?.incomplete ? 'warning' : 'muted'">
        {{ threatText(bridge) }}<template v-if="bridge.threat?.active"> · {{ bridge.threat.planetId ? '星球 ' + bridge.threat.planetId : '恒星 ' + (bridge.threat.starId ?? '—') }}</template>
      </p>
      <p v-else class="muted">{{ bridge.state === 'bridge_missing' ? '请检查游戏插件目录，安装后重新检测。' : '进入游戏存档后可查看实时数据。' }}</p>
    </template>
    <template v-if="summary">
      <section class="gauge-list">
        <div v-for="gauge in gauges" :key="gauge.name" class="gauge">
          <span>{{ gauge.name }}</span><progress :value="gauge.value ?? 0" max="1" :class="{low: gauge.value != null && gauge.value < .2}" />
          <b>{{ percent(gauge.value) }}</b>
        </div>
        <div class="surface-row"><span>沙土 {{ mecha?.sandCount?.toLocaleString() ?? '—' }}</span><span>背包 {{ mecha?.inventoryUsed ?? '—' }}/{{ mecha?.inventorySize ?? '—' }}</span></div>
      </section>
      <dl>
        <dt>本地电网</dt>
        <dd :class="{warning: summary.localPower?.shortage}">{{ watts(summary.localPower?.capacityW) }} / {{ watts(summary.localPower?.requiredW) }}</dd>
        <template v-if="summary.localPower?.shortage"><dt class="warning">供电缺口</dt><dd class="warning">{{ watts(summary.localPower.deficitW) }}</dd></template>
        <dt>全局电网</dt><dd>{{ watts(summary.globalPower?.capacityW) }} / {{ watts(summary.globalPower?.requiredW) }}</dd>
        <dt>科研</dt><dd>{{ summary.research?.currentTechName || '暂无项目' }} {{ percent(summary.research?.progress) }}</dd>
        <dt>戴森球发电</dt><dd>{{ watts(summary.dyson?.generatedW) }}</dd>
      </dl>
      <small>电网为容量 / 需求 · 游戏时钟 {{ summary.tick }}</small>
    </template>
  </section>
</template>

<style scoped>
.link { flex: 1; }
.link::before { content: ''; display: inline-block; width: 7px; height: 7px; background: #9cabbb; margin-right: 7px; border-radius: 50%; }
.online::before { background: #6fe0bb; }
.stages { display: grid; grid-template-columns: repeat(4,1fr); gap: 4px; margin: 10px 0; }
.stages button { padding: 2px; }
button[aria-pressed="true"] { color: #ffd06e; border-color: #e9ab47a8; background: #e9ab471c; }
.confirm { border-left: 2px solid #ff8b80; padding-left: 10px; margin: 12px 0; }
.confirm .choices { margin-top: 6px; }
.planet { padding-top: 7px; }
.gauge-list { margin: 10px 0; display: grid; gap: 6px; }
.gauge { display: grid; grid-template-columns: auto minmax(25px, 1fr) 44px; gap: 9px; align-items: center; }
progress { appearance: none; height: 5px; width: 100%; }
progress::-webkit-progress-bar { background: #5c73894d; border-radius: 2px; }
progress::-webkit-progress-value { background: #77cbe9; border-radius: 2px; }
progress.low::-webkit-progress-value { background: #ff957a; }
dl { display: grid; grid-template-columns: max-content minmax(0,1fr); border-top: 1px solid #ffffff24; margin: 8px 0; padding-top: 10px; gap: 8px; }
dd, b { text-align: right; font-variant-numeric: tabular-nums; margin: 0; font-weight: 500; }
dt { color: #acbed1; }
</style>

<script setup lang="ts">
import {computed} from 'vue'
import {X} from '@lucide/vue'
import {useControlChat} from '../../../composables/useControlChat'
import {bridgeLabels, locationLabel, percent, watts, planLabels, threatText} from '../../../services/game-display'

// 只消费共享桥快照和当前会话黑板，不主动请求游戏能力。
defineEmits<{close: []}>()
const {game} = useControlChat()
const {status, board, drawer} = game
const mecha = computed(() => status.value?.summary?.mecha)
</script>

<template>
  <aside aria-label="游戏状态">
    <header>游戏状态<button aria-label="收起游戏状态" @click="$emit('close')"><X :size="16" /></button></header>
    <section>
      <strong>{{ status ? bridgeLabels[status.state] : '正在检测游戏' }}</strong>
      <p v-if="status?.lastError">{{ status.lastError }}</p>
      <template v-if="status?.state === 'connected_ingame'">
        <p>{{ locationLabel(status) }} · {{ status.session.mode === 'single' ? '单机' : '联机只读' }}</p>
        <p>{{ status.session.phase === 'paused' ? '已暂停' : '运行中' }} · {{ status.capabilityCount }} 项游戏能力</p>
      </template>
      <p v-else>进入存档并连接游戏桥后，这里会显示实时状态。</p>
      <button :disabled="game.checking.value" @click="game.reconnect">重新检测</button>
    </section>
    <template v-if="status?.state === 'connected_ingame'">
      <section>
        <h3>威胁监测</h3>
        <p :class="{alarm: status.threat?.active || status.threat?.incomplete}">{{ threatText(status) }}</p>
      </section>
      <section>
        <h3>机甲状态</h3>
        <template v-if="mecha">
          <p>能量　{{ percent(mecha.energyRatio) }}</p>
          <progress v-if="mecha.energyRatio != null" :value="mecha.energyRatio" max="1" aria-label="机甲能量" />
          <p>背包　{{ mecha.inventoryUsed ?? '—' }} / {{ mecha.inventorySize ?? '—' }}</p>
        </template>
        <p v-else>{{ status.telemetrySupported ? '等待机甲数据' : '当前游戏桥不支持实时遥测' }}</p>
      </section>
      <section v-if="status.summary?.localPower">
        <h3>本地电网</h3>
        <p>需求　{{ watts(status.summary.localPower.requiredW) }}</p>
        <p>供应　{{ watts(status.summary.localPower.servedW) }}</p>
        <p v-if="status.summary.localPower.shortage" class="alarm">缺口　{{ watts(status.summary.localPower.deficitW) }}</p>
      </section>
      <section v-if="status.summary?.research?.currentTechName">
        <h3>当前研究</h3>
        <p>{{ status.summary.research.currentTechName }} · {{ percent(status.summary.research.progress) }}</p>
      </section>
    </template>
    <section>
      <h3>长线规划</h3>
      <p>{{ board?.objective || '尚未设置目标' }}</p>
      <p v-for="step in board?.stages" :key="step.id">{{ planLabels[step.status] || step.status }} · {{ step.title }}</p>
      <p v-if="board?.lastError" class="alarm">{{ board.lastError }}</p>
      <button @click="drawer = true">查看规划</button>
    </section>
  </aside>
</template>

<style scoped>
aside { flex: 0 0 242px; overflow: auto; background: var(--ds-bg-panel); border-left: 1px solid var(--ds-border-subtle); padding: 0 18px; font-size: 13px; color: var(--ds-text-secondary); overflow-wrap: anywhere; }
header { display: flex; height: 46px; align-items: center; justify-content: space-between; }
header, h3 { margin: 0; color: var(--ds-text-primary); font-size: 14px; font-weight: 700; }
section { border-top: 1px solid var(--ds-border-subtle); padding: 18px 0; }
p { margin: 8px 0; line-height: 1.6; }
button { cursor: pointer; border: none; padding: 3px 0; background: transparent; color: var(--ds-info); }
progress { width: 100%; height: 6px; accent-color: var(--ds-info); }
.alarm { color: var(--ds-error); }
</style>

<script setup lang="ts">
import {computed} from 'vue'
import {ChevronDown, Waypoints, OctagonPause, RadioTower, RefreshCw} from '@lucide/vue'
import {useControlChat} from '../../../composables/useControlChat'
import {bridgeLabels, gameStageHints, gameStages, locationLabel, percent, threatText} from '../../../services/game-display'

// =============== 桥状态、游戏权限与独立急停 ===============
// 说明：主控和对话页共享同一套入口，标题空间优先让给状态与安全操作。
defineProps<{conversation?: boolean}>()
const {game} = useControlChat()
const {status, stage, changing, checking, board, planning, drawer, planningAvailable} = game
const state = computed(() => status.value?.state ?? '')
const label = computed(() => bridgeLabels[state.value] ?? '检测游戏')
const summary = computed(() => status.value?.summary)
const alarm = computed(() => !!status.value?.threat?.active)
const stageLabel = computed(() => gameStages.find(item => item.value === stage.value)?.label)
const choices = gameStages.map(item => ({label: item.label, key: item.value}))
function choose(key: string) {
  const value = gameStages.find(item => item.value === key)?.value
  if (value) game.setStage(value)
}
</script>

<template>
  <!-- ~ 连接指示只消费内存快照，显式点击才请求重新检测 -->
  <div class="game-controls" role="group" aria-label="游戏控制">
    <n-popover trigger="hover" placement="bottom" :delay="180">
      <template #trigger>
        <button type="button" class="bridge" :class="{alarm}" :data-state="state"
          :aria-label="label + '，点击复检'" :disabled="checking" @click="game.reconnect">
          <RefreshCw v-if="checking" :size="14" />
          <RadioTower v-else :size="14" />
          <span>{{ alarm ? '黑雾警报' : label }}</span>
        </button>
      </template>
      <div class="bridge-tip">
        <strong>{{ label }}</strong>
        <template v-if="status">
          <span v-if="status.lastError">{{ status.lastError }}</span>
          <span v-if="state === 'connected_ingame'">
            {{ locationLabel(status) }}
            · {{ status.session.mode === 'single' ? '单机' : '联机只读' }}
            · {{ status.session.phase === 'paused' ? '已暂停' : '运行中' }}
          </span>
          <span v-if="state === 'connected_ingame'">{{ threatText(status) }}</span>
          <span v-if="summary?.mecha">能量 {{ percent(summary.mecha.energyRatio) }} · 背包 {{ summary.mecha.inventoryUsed ?? '—' }}/{{ summary.mecha.inventorySize ?? '—' }}</span>
          <span v-if="status.capabilityCount">{{ status.capabilityCount }} 项能力 · 目录版本 {{ status.catalogRevision }}</span>
        </template>
        <small>点击重新检测游戏和桥接插件</small>
      </div>
    </n-popover>

    <!-- ~ 免确认档位由共享控制器展示二次确认 -->
    <n-dropdown trigger="click" :options="choices" @select="choose">
      <button type="button" class="mode" :data-stage="stage" :disabled="changing"
        :title="gameStageHints[stage]" :aria-label="'游戏权限，当前' + stageLabel">
        {{ stageLabel }}<ChevronDown :size="12" />
      </button>
    </n-dropdown>
    <template v-if="conversation">
      <div class="planning" :class="{active: board?.enabled}">
        <n-switch :value="!!board?.enabled" size="small" :loading="planning" :disabled="!planningAvailable"
          aria-label="长线规划" @update:value="game.updatePlan('toggle')" />
        <button type="button" class="plans" :title="planningAvailable ? '展开共享黑板' : '请在工具管理中启用长线规划插件'"
          aria-label="查看长线规划黑板" @click="drawer = true">
          <Waypoints :size="15" /><span><span v-if="board?.status !== 'planning'" class="long">长线</span>{{ board?.status === 'planning' ? '规划中' : '规划' }}</span>
        </button>
      </div>
    </template>
    <button type="button" class="stop" aria-label="游戏急停" title="停止在途游戏操作并撤销待审批动作" @click="game.emergency">
      <OctagonPause :size="15" /><span>急停</span>
    </button>
  </div>
</template>

<style scoped lang="scss">
.game-controls, .planning, button { display: inline-flex; align-items: center; gap: 5px; white-space: nowrap; }
.game-controls { pointer-events: auto; gap: 6px; font: 12px var(--ds-font-ui); }
button {
  height: 28px; padding: 0 7px; border: 1px solid transparent; border-radius: 5px;
  background: transparent; color: var(--ds-text-secondary); cursor: pointer;
  &:hover:enabled { background: var(--ds-active-bg); }
  &:focus-visible { outline: 2px solid var(--ds-info); outline-offset: 2px; }
  &:disabled { opacity: .55; cursor: wait; }
}
.bridge { border-color: var(--ds-border-default); border-radius: 14px; padding-inline: 9px; }
.bridge[data-state="connected_ingame"] { color: var(--ds-success); border-color: var(--ds-success-border); background: var(--ds-success-bg); }
.bridge[data-state="bridge_waiting"], .bridge[data-state="bridge_missing"], .mode[data-stage="auto"] { color: var(--ds-warning); }
.bridge[data-state="endpoint_conflict"], .mode[data-stage="forbidden"], .bridge.alarm { color: var(--ds-error); border-color: var(--ds-error-border); }
.planning { padding-left: 8px; border-left: 1px solid var(--ds-border-default); }
.plans { padding-inline: 4px; }
.active .plans { color: var(--ds-info); }
.stop { color: var(--ds-error); background: var(--ds-error-bg); border-color: var(--ds-error-border); }
.bridge-tip { display: grid; gap: 5px; max-width: 300px; word-break: break-word; font-size: 13px; }
.bridge-tip small { color: var(--ds-text-muted); }
@container (max-width: 890px) { .plans .long { display: none; } }
@container (max-width: 580px) { .plans > span { display: none; } }
@container (max-width: 720px) { .bridge span, .stop span { display: none; } .game-controls { gap: 3px; } }
@container (max-width: 490px) { .game-controls { gap: 1px; } button { padding-inline: 4px; } .planning { padding-left: 3px; } }
</style>

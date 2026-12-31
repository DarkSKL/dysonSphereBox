<script setup lang="ts">
import {computed} from 'vue'
import {ShieldCheck} from '@lucide/vue'
import {actionLabels, recoverable, type GameAction} from '../../../services/game-display'
import {useControlChat} from '../../../composables/useControlChat'

// =============== 原操作审批与回执 ===============
// 边界：参数、预演和操作号均来自后端台账，卡片只回传原始操作号。
const props = defineProps<{row: GameAction}>()
const {game} = useControlChat()
const busy = computed(() => game.busy.value.has(props.row.id))
const pending = computed(() => props.row.status === 'proposed')

// 只读摘要保留扩展字段的原名，完整参数与预演可随时展开核对。
function describe(value: Record<string, unknown> | undefined) {
  const labels: Record<string, string> = {count: '数量', planetId: '星球', cost: '消耗', executable: '可执行', message: '说明', itemId: '物品'}
  return Object.entries(value ?? {}).filter(([, v]) => v !== null && ['number', 'string', 'boolean'].includes(typeof v))
    .slice(0, 4).map(([k, v]) => (Object.hasOwn(labels, k) ? labels[k] : k) + ' ' + (v === true ? '是' : v === false ? '否' : String(v).slice(0, 52))).join(' · ')
}
const inputs = computed(() => describe(props.row.arguments))
const preview = computed(() => describe(props.row.preview))
</script>

<template>
  <!-- ~ 按原请求组展示，历史终态仅保留摘要和可展开凭据 -->
  <section class="action-receipt" :class="{pending}" @click.stop>
    <header>
      <ShieldCheck :size="16" />
      <strong>{{ actionLabels[row.status] ?? row.status }}</strong>
      <code>{{ row.name }}</code>
    </header>
    <p>{{ row.effect || '此操作会改变当前游戏存档。' }}</p>
    <p v-if="row.message">{{ row.message }}</p>
    <dl v-if="pending && (inputs || preview)">
      <template v-if="inputs"><dt>操作参数</dt><dd>{{ inputs }}</dd></template>
      <template v-if="preview"><dt>预演结果</dt><dd>{{ preview }}</dd></template>
    </dl>
    <details>
      <summary>完整参数与预演</summary>
      <pre>{{ JSON.stringify(row.arguments, null, 2) }}</pre>
      <pre v-if="row.preview">{{ JSON.stringify(row.preview, null, 2) }}</pre>
    </details>
    <details v-if="row.receipt">
      <summary>游戏回执</summary>
      <pre>{{ JSON.stringify(row.receipt, null, 2) }}</pre>
    </details>
    <div v-if="pending" class="buttons">
      <small>等待你确认，尚未执行</small>
      <n-button size="small" :disabled="busy" @click="game.resolve(row, 'reject')">拒绝</n-button>
      <n-button size="small" type="primary" :loading="busy" @click="game.resolve(row, 'approve')">确认执行</n-button>
    </div>
    <div v-else-if="recoverable(row.status)" class="buttons">
      <small>只查询原操作，不重复执行</small>
      <n-button size="small" :loading="busy" @click="game.resolve(row, 'recover')">查回结果</n-button>
    </div>
  </section>
</template>

<style scoped lang="scss">
.action-receipt {
  margin: 10px 0; padding: 11px 14px; border: 1px solid var(--ds-border-default);
  border-left: 3px solid var(--ds-text-muted); border-radius: 5px;
  font-size: 13px; line-height: 1.65; color: var(--ds-text-secondary); overflow-wrap: anywhere;
}
.pending { border-color: var(--ds-warning-border); border-left-color: var(--ds-warning); background: var(--ds-warning-bg); }
header, .buttons { display: flex; align-items: center; flex-wrap: wrap; gap: 8px; }
header { color: var(--ds-text-primary); }
.pending header { color: var(--ds-warning); }
.buttons { margin-top: 10px; justify-content: flex-end; }
small { margin-right: auto; font-size: 12px; }
p, details { margin-top: 5px; }
dl { display: grid; grid-template-columns: max-content 1fr; gap: 3px 16px; margin: 9px 0; }
dt { color: var(--ds-text-secondary); }
dd { margin: 0; font-variant-numeric: tabular-nums; color: var(--ds-text-primary); }
summary { cursor: pointer; font-size: 12px; }
pre, code { font: 12px/1.6 var(--ds-font-mono); }
pre { white-space: pre-wrap; max-height: 155px; overflow: auto; margin-top: 4px; }
</style>

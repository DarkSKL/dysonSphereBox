<script setup lang="ts">
import {computed, ref, watch} from 'vue'
import {useControlChat} from '../../../composables/useControlChat'
import {planLabels} from '../../../services/game-display'

// =============== 单会话黑板 ===============
// 说明：目标由玩家主动提交，阶段只显示规划结果，验收与游戏写入仍须经过原网关。
const {game, chat} = useControlChat()
const {drawer, board, planningAvailable, planning} = game
const objective = ref('')
const titles = computed(() => new Map((board.value?.stages ?? []).map(s => [s.id, s.title])))
const done = computed(() => board.value?.stages?.filter(s => s.status === 'done').length ?? 0)
watch([drawer, chat.activeSessionId], ([open]) => { if (open) objective.value = board.value?.objective ?? '' })
watch(() => board.value?.objective, next => { if (next && !objective.value.trim()) objective.value = next })
</script>

<template>
  <!-- ~ 目标和执行控制，关闭抽屉不等同于停止规划 -->
  <n-drawer v-model:show="drawer" placement="right" :width="406" :auto-focus="false" style="max-width: 96vw">
    <n-drawer-content title="共享黑板" closable>
      <div class="board">
        <div class="row">
          <strong>长线规划</strong>
          <n-switch :value="!!board?.enabled" :disabled="!planningAvailable" :loading="planning"
            aria-label="启用本会话长线规划" @update:value="game.updatePlan('toggle')" />
        </div>
        <p v-if="!planningAvailable">请在 AI 设置的工具管理中启用长线规划插件。</p>
        <p v-else>启用后可在本会话中安排只读查询和后台规划。切离会话会暂停后台工作。</p>
        <n-input v-model:value="objective" type="textarea" :maxlength="512" show-count :autosize="{minRows: 3, maxRows: 6}"
          :disabled="!board?.enabled || !planningAvailable" placeholder="例如，规划一条每分钟产出 120 件处理器的产线" aria-label="规划目标" />
        <div class="row">
          <span>{{ planLabels[board?.status ?? 'idle'] }} · 第 {{ board?.planEpoch ?? 0 }} 轮</span>
          <n-button v-if="board?.status === 'planning'" size="small" :loading="planning" @click="game.updatePlan('pause')">暂停规划</n-button>
          <n-button v-else size="small" type="primary" :loading="planning"
            :disabled="!planningAvailable || !board?.enabled || !objective.trim()" @click="game.updatePlan('start', objective)">发起规划</n-button>
        </div>
        <p v-if="board?.lastError" class="notice">{{ board.lastError }}</p>
        <!-- ~ 按拓扑顺序显示阶段，并直接标明每条前置依赖 -->
        <h3>阶段进度 <small v-if="board?.stages?.length">{{ done }} / {{ board.stages.length }}</small></h3>
        <ol v-if="board?.stages?.length">
          <li v-for="step in board.stages" :key="step.id" :data-state="step.status">
            <div class="row"><strong>{{ step.title }}</strong><small>{{ planLabels[step.status] || step.status }}</small></div>
            <p v-if="step.dependsOn?.length">依赖 {{ step.dependsOn.map(dep => titles.get(dep) ?? dep).join('、') }}</p>
            <p v-if="step.acceptance">验收条件 · {{ step.acceptance }}</p>
            <p v-if="step.summary">{{ step.summary }}</p>
          </li>
        </ol>
        <p v-else>提交目标后，阶段和验收条件会显示在这里。</p>
        <section v-if="board?.evidence?.length">
          <h3>只读证据</h3>
          <details v-for="(item, i) in board.evidence" :key="i">
            <summary>{{ item.capability }}</summary><pre>{{ item.summary }}</pre>
          </details>
        </section>
        <section v-if="board?.artifacts?.length">
          <h3>产物引用</h3>
          <p v-for="item in board.artifacts" :key="item.ref"><code>{{ item.ref }}</code> {{ item.summary }}</p>
        </section>
      </div>
    </n-drawer-content>
  </n-drawer>
</template>

<style scoped lang="scss">
.board { display: grid; gap: 12px; font-size: 13px; color: var(--ds-text-secondary); overflow-wrap: anywhere; }
.row, h3 { display: flex; align-items: center; justify-content: space-between; gap: 12px; }
strong, h3 { color: var(--ds-text-primary); font-weight: 600; }
h3 { margin: 8px 0 0; padding-top: 16px; border-top: 1px solid var(--ds-border-default); font-size: 14px; }
p, ol { margin: 0; line-height: 1.7; }
ol { padding: 0 0 0 7px; list-style: none; }
li { position: relative; padding: 0 0 18px 17px; border-left: 1px solid var(--ds-border-default); }
li::before { content: ''; position: absolute; left: -5px; top: 6px; width: 9px; height: 9px; border-radius: 50%; background: var(--ds-text-muted); }
li[data-state="active"]::before { background: var(--ds-info); outline: 3px solid var(--ds-active-bg); }
li[data-state="done"]::before { background: var(--ds-success); }
li[data-state="blocked"]::before { background: var(--ds-warning); }
li:last-child { padding-bottom: 0; }
small { white-space: nowrap; color: var(--ds-text-muted); font-size: 12px; }
details { padding: 9px 0; border-bottom: 1px solid var(--ds-border-subtle); }
summary { cursor: pointer; }
pre, code { font: 12px/1.6 var(--ds-font-mono); white-space: pre-wrap; }
.notice { color: var(--ds-warning); }
</style>

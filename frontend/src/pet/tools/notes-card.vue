<script setup lang="ts">
import {computed} from 'vue'
import {board, command, memo, pending, problem, ready} from '../overlay/surface'
import {planLabels} from '../../services/game-display'

// =============== 会话计划与本地便签 ===============
// 说明：黑板由主控持有，便签只随布局偏好保存在盒子本地，绝不交给模型。
const stages = computed(() => board.value?.stages ?? [])
const done = computed(() => stages.value.filter(s => s.status === 'done').length)
</script>

<template>
  <!-- ~ 只允许切换当前会话的规划开关，不接收任意任务参数 -->
  <section class="pet-live notes-card" aria-label="便签计划">
    <div class="surface-row">
      <strong>长线规划</strong>
      <button role="switch" aria-label="长线规划" :aria-checked="!!board?.enabled" :disabled="!ready || !!pending"
        @click="command('planning-toggle', String(!board?.enabled))">{{ board?.enabled ? '已开启' : '已关闭' }}</button>
    </div>
    <p v-if="problem" class="warning" role="alert">{{ problem }}</p>
    <p class="objective">{{ board?.objective || (board?.enabled ? '在主控对话中提出目标或打开共享黑板。' : '开启后，可在对话中安排长线规划。') }}</p>
    <div v-if="stages.length" class="surface-row muted">
      <span>{{ planLabels[board?.status ?? 'idle'] }}</span><span>{{ done }} / {{ stages.length }} 阶段</span>
    </div>
    <p v-if="board?.lastError" class="warning">{{ board.lastError }}</p>
    <ol v-if="stages.length">
      <li v-for="step in stages" :key="step.id" :data-state="step.status">
        <strong>{{ step.title }}</strong>
        <small>{{ planLabels[step.status] ?? step.status }}</small>
        <p v-if="step.acceptance" class="muted">{{ step.acceptance }}</p>
      </li>
    </ol>
    <label for="orb-memo">随手记 <small>{{ memo.length }} / 240</small></label>
    <textarea id="orb-memo" v-model="memo" rows="3" maxlength="240" placeholder="留在本机的便签…" />
  </section>
</template>

<style scoped>
[aria-checked="true"] { color: #85e2c8; border-color: #4c9689; }
.objective { margin: 10px 0; user-select: text; }
ol { list-style: none; padding: 0 0 0 5px; margin-bottom: 6px; }
li { position: relative; padding: 0 0 12px 14px; border-left: 1px solid #65809680; }
li::before { content: ''; position: absolute; top: 7px; left: -4px; width: 7px; height: 7px; border-radius: 50%; background: #8196aa; }
li[data-state="active"]::before { background: #ffc95a; }
li[data-state="done"]::before { background: #75d8ba; }
li small { margin-left: 7px; }
label { display: flex; justify-content: space-between; padding: 10px 0 6px; border-top: 1px solid #ffffff24; }
</style>

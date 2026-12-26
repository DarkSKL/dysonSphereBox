<script setup lang="ts">
import {AlertCircle, Boxes, Clock3, FolderOpen, LoaderCircle, RefreshCw} from '@lucide/vue'
import {computed} from 'vue'
import {
  formatBytes,
  taskStatusLabel,
  taskStatusType,
  type AgentBlueprintDelivery,
} from '../../composables/agent/chat-message-model'

// =============== 蓝图交付卡 ===============
// 说明：把异步蓝图任务摘要提升为 L1 交付结果，展示状态、规模指标、保存结果与操作入口。
// 使用：AgentFinalResult 在请求组关联任务或任务通知时渲染。
// 交互：刷新状态事件交给页面刷新任务；已保存蓝图可跳转资源库蓝图页。
// 边界：不包含完整蓝图文本；taskId、planId 等诊断字段默认折叠。
const props = defineProps<{
  delivery: AgentBlueprintDelivery
}>()

const emit = defineEmits<{
  refresh: [taskId: string]
  openLibrary: []
}>()

const active = computed(() => (
  props.delivery.status === 'queued'
  || props.delivery.status === 'running'
  || props.delivery.status === 'saving'
))
const statusText = computed(() => taskStatusLabel(props.delivery.status))
const statusTone = computed(() => taskStatusType(props.delivery.status))

function handleRefresh(): void {
  emit('refresh', props.delivery.taskId)
}
</script>

<template>
  <!-- ~ 蓝图交付主卡片 -->
  <!-- * 说明：标题、状态徽章、规模指标、保存结果和操作按钮构成 L1 交付结果 -->
  <!-- * 交互：刷新状态触发后端任务刷新；已保存时显示打开蓝图库入口 -->
  <!-- * 依赖：delivery（任务列表与聊天消息合并后的蓝图任务视图） -->
  <!-- * 边界：失败原因置顶显示；警告和内部 ID 折叠到详情 -->
  <section class="agent-blueprint-card" :class="`is-${delivery.status}`" aria-label="蓝图交付">
    <header class="agent-blueprint-head">
      <div class="agent-blueprint-title">
        <Boxes :size="16" aria-hidden="true" />
        <div class="agent-blueprint-title-text">
          <strong>{{ delivery.name || '未命名蓝图' }}</strong>
          <span>{{ delivery.message || delivery.saveError || '等待生成状态更新' }}</span>
        </div>
      </div>
      <span class="agent-blueprint-status" :class="`is-${statusTone}`">
        <LoaderCircle v-if="active" class="agent-spin" :size="13" aria-hidden="true" />
        <AlertCircle v-else-if="delivery.status === 'failed'" :size="13" aria-hidden="true" />
        <Clock3 v-else-if="delivery.status === 'canceled'" :size="13" aria-hidden="true" />
        <span>{{ statusText }}</span>
      </span>
    </header>

    <div class="agent-blueprint-metrics">
      <div class="agent-blueprint-metric">
        <span>建筑</span>
        <strong class="type-display">{{ delivery.buildingCount || '—' }}</strong>
      </div>
      <div class="agent-blueprint-metric">
        <span>区域</span>
        <strong class="type-display">{{ delivery.areas || '—' }}</strong>
      </div>
      <div class="agent-blueprint-metric">
        <span>蓝图大小</span>
        <strong class="type-display">{{ delivery.blueprintLength ? formatBytes(delivery.blueprintLength) : '—' }}</strong>
      </div>
      <div class="agent-blueprint-metric">
        <span>资源库</span>
        <strong :class="delivery.saved ? 'is-saved' : ''">{{ delivery.saved ? '已保存' : active ? '生成中' : '未保存' }}</strong>
      </div>
    </div>

    <p v-if="delivery.saveError" class="agent-blueprint-error">保存失败：{{ delivery.saveError }}</p>
    <p v-if="delivery.saved && delivery.blueprintItemId" class="agent-blueprint-saved">
      已保存到资源库<code v-if="delivery.saveName" class="type-mono"> · {{ delivery.saveName }}</code>
    </p>

    <details v-if="delivery.warnings.length" class="agent-blueprint-warnings">
      <summary>{{ delivery.warnings.length }} 条生成警告</summary>
      <ul>
        <li v-for="(warning, index) in delivery.warnings" :key="index">{{ warning }}</li>
      </ul>
    </details>

    <footer class="agent-blueprint-actions">
      <n-button size="small" secondary @click="handleRefresh">
        <template #icon><RefreshCw :size="13" /></template>
        刷新状态
      </n-button>
      <n-button v-if="delivery.saved" size="small" type="primary" @click="emit('openLibrary')">
        <template #icon><FolderOpen :size="13" /></template>
        打开蓝图库
      </n-button>
      <span v-if="!delivery.saved && !active" class="agent-blueprint-hint">可在对话中要求保存或重试保存</span>
    </footer>

    <details class="agent-blueprint-diagnostic">
      <summary>查看诊断信息</summary>
      <dl>
        <dt>任务 ID</dt>
        <dd class="type-mono">{{ delivery.taskId }}</dd>
        <template v-if="delivery.planId">
          <dt>方案 ID</dt>
          <dd class="type-mono">{{ delivery.planId }}</dd>
        </template>
        <template v-if="delivery.mode">
          <dt>生成模式</dt>
          <dd class="type-mono">{{ delivery.mode }}</dd>
        </template>
        <template v-if="delivery.density">
          <dt>布局密度</dt>
          <dd class="type-mono">{{ delivery.density }}</dd>
        </template>
        <template v-if="delivery.saveName">
          <dt>保存名称</dt>
          <dd>{{ delivery.saveName }}</dd>
        </template>
        <template v-if="delivery.parentId">
          <dt>保存目录</dt>
          <dd class="type-mono">{{ delivery.parentId }}</dd>
        </template>
        <template v-if="delivery.blueprintItemId">
          <dt>资源 ID</dt>
          <dd class="type-mono">{{ delivery.blueprintItemId }}</dd>
        </template>
        <template v-if="delivery.createdAt">
          <dt>创建时间</dt>
          <dd class="type-mono">{{ new Date(delivery.createdAt).toLocaleString('zh-CN', {hour12: false}) }}</dd>
        </template>
      </dl>
    </details>
  </section>
</template>

<style scoped lang="scss">
.agent-blueprint-card {
  display: flex;
  flex-direction: column;
  gap: 9px;
  width: min(860px, 100%);
  padding: 12px 14px;
  border: 1px solid var(--ds-border-default);
  border-left: 3px solid var(--ds-info);
  border-radius: 4px;
  background: var(--ds-bg-panel-elevated);
}

.agent-blueprint-card.is-failed { border-color: var(--ds-error-border); border-left-color: var(--ds-error); }
.agent-blueprint-card.is-succeeded { border-left-color: var(--ds-success); }
.agent-blueprint-card.is-canceled { border-left-color: var(--ds-border-strong); }

.agent-blueprint-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
}

.agent-blueprint-title {
  display: flex;
  align-items: flex-start;
  gap: 8px;
  min-width: 0;
  color: var(--ds-text-primary);
}

.agent-blueprint-title-text {
  display: flex;
  flex-direction: column;
  gap: 3px;
  min-width: 0;
}

.agent-blueprint-title-text strong {
  font-size: 13px;
  font-weight: 700;
  overflow-wrap: anywhere;
}

.agent-blueprint-title-text span {
  font-size: 11px;
  line-height: 1.55;
  color: var(--ds-text-muted);
  overflow-wrap: anywhere;
}

.agent-blueprint-status {
  flex: 0 0 auto;
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 3px 8px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 4px;
  background: var(--ds-bg-panel);
  font-size: 11px;
  color: var(--ds-text-secondary);
}

.agent-blueprint-status.is-info { color: var(--ds-info); border-color: var(--ds-border-default); }
.agent-blueprint-status.is-success { color: var(--ds-success); border-color: var(--ds-success-border); background: var(--ds-success-bg); }
.agent-blueprint-status.is-error { color: var(--ds-error); border-color: var(--ds-error-border); background: var(--ds-error-bg); }
.agent-blueprint-status.is-warning { color: var(--ds-warning); border-color: var(--ds-warning-border); background: var(--ds-warning-bg); }

.agent-blueprint-metrics {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 1px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 4px;
  overflow: hidden;
  background: var(--ds-border-subtle);
}

.agent-blueprint-metric {
  display: flex;
  flex-direction: column;
  gap: 3px;
  padding: 7px 10px;
  background: var(--ds-bg-panel);
}

.agent-blueprint-metric span { font-size: 11px; color: var(--ds-text-muted); }
.agent-blueprint-metric strong { font-size: 14px; font-weight: 600; color: var(--ds-text-primary); font-variant-numeric: tabular-nums; }
.agent-blueprint-metric strong.is-saved { color: var(--ds-success); }

.agent-blueprint-error { margin: 0; font-size: 12px; color: var(--ds-error); overflow-wrap: anywhere; }
.agent-blueprint-saved { margin: 0; font-size: 11px; color: var(--ds-success); }

.agent-blueprint-warnings { font-size: 11px; color: var(--ds-warning); }
.agent-blueprint-warnings summary { cursor: pointer; }
.agent-blueprint-warnings ul { margin: 4px 0 0; padding-left: 18px; color: var(--ds-text-secondary); line-height: 1.6; }

.agent-blueprint-actions {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
}

.agent-blueprint-hint { font-size: 11px; color: var(--ds-text-muted); }

.agent-blueprint-diagnostic { font-size: 11px; color: var(--ds-text-muted); }
.agent-blueprint-diagnostic summary { cursor: pointer; }
.agent-blueprint-diagnostic dl { display: grid; grid-template-columns: auto 1fr; gap: 3px 10px; margin: 5px 0 0; }
.agent-blueprint-diagnostic dt { color: var(--ds-text-muted); }
.agent-blueprint-diagnostic dd { margin: 0; min-width: 0; overflow-wrap: anywhere; color: var(--ds-text-secondary); }

.agent-spin { animation: agent-blueprint-spin 1s linear infinite; }

@keyframes agent-blueprint-spin {
  to { transform: rotate(360deg); }
}

@media (max-width: 720px) {
  .agent-blueprint-metrics { grid-template-columns: repeat(2, minmax(0, 1fr)); }
}
</style>

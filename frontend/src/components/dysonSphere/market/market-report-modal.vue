<script setup lang="ts">
import {computed, ref, watch} from 'vue'

// =============== 资源市场举报弹窗 ===============
// 说明：支持举报资源或玩家评价，提供预设举报理由快填与自定义说明（5~500 字，与后端协议一致）。
// 边界：输入不足 5 字或提交中禁用提交按钮；同用户对同目标的未处理举报由后端幂等防重。

export interface MarketReportTarget {
  readonly type: 'resource' | 'review'
  readonly id: number
  readonly title: string
}

const props = withDefaults(defineProps<{
  readonly show: boolean
  readonly target: MarketReportTarget | null
  readonly submitting?: boolean
}>(), {
  submitting: false,
})

const emit = defineEmits<{
  (event: 'update:show', value: boolean): void
  (event: 'submit', payload: {type: 'resource' | 'review'; id: number; reason: string}): void
}>()

const resourcePresets = [
  '文件损坏、无法导入或与描述严重不符',
  '包含违规广告引流或恶意可疑内容',
  '封面或说明存在不当、违规图文内容',
  '未经授权搬运抄袭他人原创作品',
]

const reviewPresets = [
  '包含人身攻击、辱骂或不当言论',
  '广告引流、刷屏或无关灌水内容',
  '恶意捏造不实信息或误导性差评',
]

const reason = ref('')

watch(() => props.show, (open) => {
  if (open) reason.value = ''
})

const presets = computed(() => (props.target?.type === 'review' ? reviewPresets : resourcePresets))
const targetLabel = computed(() => (props.target?.type === 'review' ? '评价' : '资源'))
const trimmedLen = computed(() => Array.from(reason.value.trim()).length)
const canSubmit = computed(() => Boolean(props.target && trimmedLen.value >= 5 && !props.submitting))

function handleSubmit(): void {
  if (!canSubmit.value || !props.target) return
  emit('submit', {
    type: props.target.type,
    id: props.target.id,
    reason: reason.value.trim(),
  })
}
</script>

<template>
  <!-- ~ 资源与评价举报弹窗 -->
  <!-- * 说明：提供常见违规理由快捷选择与详细举报说明输入框 -->
  <!-- * 交互：点击预设填充理由，校验不少于 5 字后提交给后台风控审核队列 -->
  <!-- * 依赖：依赖父级传入的 target 与 submitting 状态 -->
  <!-- * 边界：提交期间禁用关闭与重复提交 -->
  <n-modal :show="show" :mask-closable="!submitting" @update:show="emit('update:show', $event)">
    <n-card
      class="market-report-modal"
      :bordered="false"
      role="dialog"
      aria-modal="true"
      :title="`举报${targetLabel}`"
    >
      <div class="report-body">
        <div v-if="target" class="report-target">
          举报对象：<strong>{{ target.title }}</strong>
        </div>

        <div class="report-presets">
          <button
            v-for="item in presets"
            :key="item"
            type="button"
            class="report-preset-chip"
            :class="{'is-active': reason === item}"
            @click="reason = item"
          >
            {{ item }}
          </button>
        </div>

        <n-input
          v-model:value="reason"
          type="textarea"
          :autosize="{minRows: 3, maxRows: 6}"
          :maxlength="500"
          show-count
          placeholder="请填写至少 5 字的具体举报说明，以便管理员核查处置"
        />
      </div>

      <template #footer>
        <div class="report-footer">
          <span v-if="trimmedLen > 0 && trimmedLen < 5" class="report-min-hint">
            还需输入 {{ 5 - trimmedLen }} 字
          </span>
          <n-button size="small" secondary :disabled="submitting" @click="emit('update:show', false)">
            取消
          </n-button>
          <n-button size="small" type="error" :loading="submitting" :disabled="!canSubmit" @click="handleSubmit">
            提交举报
          </n-button>
        </div>
      </template>
    </n-card>
  </n-modal>
</template>

<style scoped lang="scss">
.market-report-modal {
  width: min(92vw, 480px);
}

.report-body {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.report-target {
  padding: 8px 10px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 4px;
  background: var(--ds-bg-panel);
  color: var(--ds-text-secondary);
  font-size: 12.5px;

  strong {
    color: var(--ds-text-primary);
  }
}

.report-presets {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.report-preset-chip {
  padding: 4px 10px;
  border: 1px solid var(--ds-border-default);
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-secondary);
  font-size: 12px;
  cursor: pointer;

  &:hover {
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }

  &.is-active {
    border-color: var(--ds-brand);
    background: var(--ds-active-bg);
    color: var(--ds-text-primary);
    font-weight: 600;
  }
}

.report-footer {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: 8px;
}

.report-min-hint {
  margin-right: auto;
  color: var(--ds-warning);
  font-size: 11.5px;
}
</style>

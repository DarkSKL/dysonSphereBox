<script setup lang="ts">
import {AlertCircle, AlertTriangle, EyeOff, ShieldAlert} from '@lucide/vue'
import {computed, ref, watch} from 'vue'

// =============== 资源市场治理确认弹窗 ===============
// 说明：统一承接资源市场三类版务治理意图（下架市场资源、隐藏玩家评价、隐藏作者回复），
//       视觉语言与 forum-governance-modal.vue 及戴森球工业极简规范完全对齐（8px 弹窗圆角、6px 利落按钮、克制警示语义、昼夜双主题）。
// 交互：必填 2–200 字治理理由并提供 3 条常见违规快捷理由胶囊；提交态由父级绑定 market.busy 防重复点击。
// 边界：是否展示入口由服务端实时下发的 governanceCapabilities 决定，服务端仍执行最终多角色 Casbin 与防越权校验；
//       提交失败（如 protectedTarget / cannotModifySelf）保留弹窗与已填理由并内联回显中文错误提示。

export type MarketGovernanceIntent =
  | {
    readonly kind: 'take-down-resource'
    readonly resourceId: number
    readonly title: string
    readonly authorName: string
  }
  | {
    readonly kind: 'hide-review'
    readonly reviewId: number
    readonly authorName: string
    readonly excerpt: string
  }
  | {
    readonly kind: 'hide-reply'
    readonly reviewId: number
    readonly authorName: string
    readonly excerpt: string
  }

const props = withDefaults(defineProps<{
  readonly show: boolean
  readonly intent: MarketGovernanceIntent | null
  readonly submitting?: boolean
  readonly errorMessage?: string
}>(), {
  submitting: false,
  errorMessage: '',
})

const emit = defineEmits<{
  (event: 'update:show', value: boolean): void
  (event: 'submit', payload: {intent: MarketGovernanceIntent; reason: string}): void
}>()

// =============== 表单状态与快捷理由 ===============
// 说明：维护治理理由输入、2–200 字 Unicode 字符计数与三类意图的常见违规预设胶囊。
const reason = ref('')

watch(
  () => [props.show, props.intent] as const,
  ([open]) => {
    if (!open) return
    reason.value = ''
  },
)

const reasonLength = computed(() => Array.from(reason.value.trim()).length)
const reasonValid = computed(() => reasonLength.value >= 2 && reasonLength.value <= 200)

const presetReasons = computed<readonly string[]>(() => {
  switch (props.intent?.kind) {
    case 'take-down-resource':
      return [
        '包含违规内容、不当图文或恶意可疑文件',
        '文件损坏无法导入，或与资源描述严重不符',
        '未经授权搬运抄袭他人原创作品',
      ]
    case 'hide-review':
      return [
        '评价包含人身攻击、辱骂引战或不当言论',
        '评价存在广告引流、刷屏或无关灌水内容',
        '评价含违规外链、隐私泄露或恶意误导信息',
      ]
    case 'hide-reply':
      return [
        '作者回复包含人身攻击、辱骂引战或不当言论',
        '作者回复存在广告引流、违规外链或无关内容',
        '作者回复违反社区规范或骚扰评价用户',
      ]
    default:
      return []
  }
})

const modalTitle = computed(() => {
  switch (props.intent?.kind) {
    case 'take-down-resource':
      return '下架市场资源'
    case 'hide-review':
      return '隐藏玩家评价'
    case 'hide-reply':
      return '隐藏作者回复'
    default:
      return '资源市场治理'
  }
})

const confirmText = computed(() => {
  switch (props.intent?.kind) {
    case 'take-down-resource':
      return '确认下架资源'
    case 'hide-review':
      return '确认隐藏评价'
    case 'hide-reply':
      return '确认隐藏回复'
    default:
      return '确认提交'
  }
})

const noticeText = computed(() => {
  switch (props.intent?.kind) {
    case 'take-down-resource':
      return '下架后将立即停止公开展示与下载、失效公开分享短链，并向作者发送署名站内通知。'
    case 'hide-review':
      return '隐藏后该评价将不对外展示并重新计算资源评分，同时向评价作者发送署名站内通知。'
    case 'hide-reply':
      return '隐藏后该作者回复将不对外展示，并向资源作者发送署名站内通知。'
    default:
      return ''
  }
})

const isDangerNotice = computed(() => props.intent?.kind === 'take-down-resource')

const canSubmit = computed(() => Boolean(props.intent && !props.submitting && reasonValid.value))

// =============== 提交动作 ===============
// 说明：校验通过后将清洗后的理由与意图交由宿主执行市场治理写操作。
function handleSubmit(): void {
  if (!props.intent || !canSubmit.value) return
  emit('submit', {
    intent: props.intent,
    reason: reason.value.trim(),
  })
}
</script>

<template>
  <!-- ~ 资源市场治理确认弹窗 -->
  <!-- * 说明：承接市场资源下架、玩家评价隐藏与作者回复隐藏三种治理意图，统一校验 2–200 字必填理由 -->
  <!-- * 交互：点击快捷理由胶囊快填原因，实时计数并在合法范围内启用提交；提交期间锁定弹窗防重复操作 -->
  <!-- * 依赖：父级传入 intent、submitting（绑定 market.busy）与 errorMessage -->
  <!-- * 边界：服务端若返回 protectedTarget / cannotModifySelf 等错误，保留已填内容并在弹窗底部内联提示 -->
  <n-modal
    :show="show"
    preset="card"
    :title="modalTitle"
    class="market-gov-modal"
    style="width: min(94vw, 520px); border-radius: 8px;"
    :mask-closable="!submitting"
    :close-on-esc="!submitting"
    @update:show="emit('update:show', $event)"
  >
    <div v-if="intent" class="market-gov-body">
      <!-- 处置对象摘要 -->
      <div class="market-gov-target">
        <span class="target-icon" aria-hidden="true">
          <ShieldAlert v-if="intent.kind === 'take-down-resource'" :size="15" :stroke-width="1.9" />
          <EyeOff v-else :size="15" :stroke-width="1.9" />
        </span>
        <div class="target-copy">
          <template v-if="intent.kind === 'take-down-resource'">
            <span class="target-label">处置资源（作者：{{ intent.authorName }}）</span>
            <strong class="target-value">{{ intent.title }}</strong>
          </template>
          <template v-else-if="intent.kind === 'hide-review'">
            <span class="target-label">处置评价（评价作者：{{ intent.authorName }}）</span>
            <strong class="target-value">{{ intent.excerpt }}</strong>
          </template>
          <template v-else>
            <span class="target-label">处置作者回复（资源作者：{{ intent.authorName }}）</span>
            <strong class="target-value">{{ intent.excerpt }}</strong>
          </template>
        </div>
      </div>

      <!-- 处置影响说明 -->
      <div class="market-gov-callout" :class="isDangerNotice ? 'is-danger' : 'is-warning'" role="note">
        <ShieldAlert v-if="isDangerNotice" :size="15" :stroke-width="1.9" class="callout-icon" aria-hidden="true" />
        <AlertTriangle v-else :size="15" :stroke-width="1.9" class="callout-icon" aria-hidden="true" />
        <p>{{ noticeText }}</p>
      </div>

      <!-- 治理理由输入（2-200 字必填） -->
      <div class="market-gov-field">
        <div class="field-head">
          <span>治理理由（必填，将附带在署名站内通知与操作留痕中）</span>
          <span
            class="field-counter type-mono"
            :class="{'is-warn': reasonLength > 0 && !reasonValid, 'is-ok': reasonValid}"
          >
            {{ reasonLength }} / 200
          </span>
        </div>

        <div v-if="presetReasons.length > 0" class="preset-chips">
          <button
            v-for="item in presetReasons"
            :key="item"
            type="button"
            class="preset-chip"
            :class="{'is-active': reason === item}"
            :disabled="submitting"
            @click="reason = item"
          >
            {{ item }}
          </button>
        </div>

        <n-input
          v-model:value="reason"
          type="textarea"
          :autosize="{minRows: 3, maxRows: 5}"
          :maxlength="200"
          :disabled="submitting"
          placeholder="请输入 2 至 200 字的具体治理原因…"
        />
      </div>

      <!-- 提交错误提示 -->
      <div v-if="errorMessage" class="market-gov-error" role="alert">
        <AlertCircle :size="14" :stroke-width="1.9" aria-hidden="true" />
        <span>{{ errorMessage }}</span>
      </div>
    </div>

    <template #footer>
      <div class="market-gov-footer">
        <n-button
          class="market-gov-btn"
          secondary
          :disabled="submitting"
          @click="emit('update:show', false)"
        >
          取消
        </n-button>
        <n-button
          class="market-gov-btn"
          type="error"
          :loading="submitting"
          :disabled="!canSubmit"
          @click="handleSubmit"
        >
          {{ confirmText }}
        </n-button>
      </div>
    </template>
  </n-modal>
</template>

<style scoped lang="scss">
.market-gov-body {
  display: flex;
  flex-direction: column;
  gap: 13px;
}

.market-gov-target {
  display: flex;
  align-items: flex-start;
  gap: 10px;
  padding: 10px 12px;
  border-radius: 6px;
  border: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-panel);
}

.target-icon {
  margin-top: 2px;
  color: var(--ds-text-secondary);
  flex-shrink: 0;
}

.target-copy {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.target-label {
  font-size: 11.5px;
  color: var(--ds-text-muted);
}

.target-value {
  font-size: 13.5px;
  color: var(--ds-text-primary);
  word-break: break-word;
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow: hidden;
}

.market-gov-callout {
  display: flex;
  align-items: flex-start;
  gap: 9px;
  padding: 10px 12px;
  border-radius: 6px;
  font-size: 12.5px;
  line-height: 1.6;

  p {
    margin: 0;
    color: var(--ds-text-secondary);
  }

  &.is-warning {
    border: 1px solid var(--ds-warning-border);
    background: var(--ds-warning-bg);

    .callout-icon {
      color: var(--ds-warning);
    }
  }

  &.is-danger {
    border: 1px solid var(--ds-error-border);
    background: var(--ds-error-bg);

    .callout-icon {
      color: var(--ds-error);
    }
  }
}

.callout-icon {
  margin-top: 2px;
  flex-shrink: 0;
}

.market-gov-field {
  display: flex;
  flex-direction: column;
  gap: 7px;
}

.field-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 4px 10px;
  font-size: 12.5px;
  font-weight: 600;
  color: var(--ds-text-primary);
}

.field-counter {
  font-size: 11px;
  font-weight: 400;
  color: var(--ds-text-muted);

  &.is-warn {
    color: var(--ds-warning);
  }

  &.is-ok {
    color: var(--ds-success);
  }
}

.preset-chips {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.preset-chip {
  padding: 4px 9px;
  border-radius: 6px;
  border: 1px solid var(--ds-border-default);
  background: transparent;
  color: var(--ds-text-secondary);
  font: inherit;
  font-size: 11.5px;
  cursor: pointer;
  transition: border-color 140ms ease, background-color 140ms ease, color 140ms ease;

  &:hover:enabled {
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }

  &.is-active {
    border-color: var(--ds-brand);
    background: var(--ds-active-bg);
    color: var(--ds-text-primary);
    font-weight: 600;
  }

  &:disabled {
    opacity: 0.45;
    cursor: not-allowed;
  }
}

.market-gov-error {
  display: flex;
  align-items: center;
  gap: 7px;
  padding: 8px 11px;
  border-radius: 6px;
  border: 1px solid var(--ds-error-border);
  background: var(--ds-error-bg);
  color: var(--ds-error);
  font-size: 12.5px;
  line-height: 1.5;
}

.market-gov-footer {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
}

.market-gov-btn {
  border-radius: 6px;
}
</style>

<script setup lang="ts">
import {CheckCircle2, CircleAlert, Clock3, Gift, Sparkles} from '@lucide/vue'
import {useMessage} from 'naive-ui'
import {computed, ref, watch} from 'vue'
import {claimOpsGift, getOpsGiftDetail, parseAgentError, type OpsGiftDetail} from '../../../services/agent'
import {accountSessionKey} from '../../../services/system/account'
import {syncAvailableTokensFromGift} from '../../../composables/agent/useAccountAIQuota'
import {
  formatShortDateTime,
  formatTokenCompact,
  formatTokenExact,
  formatValidityDays,
} from '../../../composables/agent/account-ai-format'
import OrbitalLoader from '../../common/orbital-loader.vue'

// =============== 站内信 Token 礼包卡片 ===============
// 说明：挂载于站内信展开星轨节点中，仅在展开 bizType === 'ops.gift' 条目时按需查询礼包实时状态。
// 交互：待领取态支持一键领取并同步刷新全局账号 AI 额度；已领取、已自动到账与已过期态展示清晰只读回执。
// 边界：按 accountSessionKey 与请求序号隔离切号与过期响应，避免跨账号串显或重复提交。

const props = withDefaults(defineProps<{
  readonly recipientId: string
  readonly giftSummary?: string
  readonly expanded: boolean
  readonly refreshRevision?: number
}>(), {
  giftSummary: '',
  refreshRevision: 0,
})

const emit = defineEmits<{
  (event: 'claimed', detail: OpsGiftDetail): void
}>()

const message = useMessage()
const loading = ref(false)
const claiming = ref(false)
const error = ref('')
const gift = ref<OpsGiftDetail | null>(null)
let requestSeq = 0

const statusKey = computed<'pending' | 'claimed' | 'auto_granted' | 'expired' | 'other'>(() => {
  const status = gift.value?.giftStatus
  if (status === 'pending' || status === 'claimed' || status === 'auto_granted' || status === 'expired') {
    return status
  }
  return 'other'
})

const statusLabel = computed(() => {
  switch (statusKey.value) {
    case 'pending':
      return '待领取'
    case 'claimed':
      return '已领取'
    case 'auto_granted':
      return '已自动到账'
    case 'expired':
      return '已过期'
    default:
      return ''
  }
})

const metaCaption = computed(() => {
  const data = gift.value
  if (!data) return ''
  if (statusKey.value === 'pending') {
    const expireText = formatShortDateTime(data.claimExpireAt)
    return expireText ? `领取截止 ${expireText}` : '领取后立即计入账号 AI 可用额度'
  }
  if (statusKey.value === 'claimed') {
    const claimedText = formatShortDateTime(data.claimedAt)
    return claimedText ? `已于 ${claimedText} 领取入账` : '已领取并计入账号 AI 额度'
  }
  if (statusKey.value === 'auto_granted') {
    return '已自动发放至您的账号 AI 额度包'
  }
  if (statusKey.value === 'expired') {
    const expireText = formatShortDateTime(data.claimExpireAt)
    return expireText ? `已于 ${expireText} 截止领取` : '已超过领取截止时间'
  }
  return ''
})

async function loadGift(force = false): Promise<void> {
  const id = props.recipientId.trim()
  const sessionKey = accountSessionKey.value
  if (!id || !sessionKey) return
  if (!force && (loading.value || gift.value)) return
  const seq = ++requestSeq
  loading.value = true
  error.value = ''
  try {
    const detail = await getOpsGiftDetail(id)
    if (seq !== requestSeq || accountSessionKey.value !== sessionKey) return
    gift.value = detail
  } catch (cause) {
    if (seq !== requestSeq || accountSessionKey.value !== sessionKey) return
    error.value = parseAgentError(cause)
  } finally {
    if (seq === requestSeq) loading.value = false
  }
}

async function handleClaim(): Promise<void> {
  const id = props.recipientId.trim()
  const sessionKey = accountSessionKey.value
  if (!id || !sessionKey || claiming.value || statusKey.value !== 'pending') return
  const seq = ++requestSeq
  claiming.value = true
  error.value = ''
  try {
    const updated = await claimOpsGift(id)
    if (seq !== requestSeq || accountSessionKey.value !== sessionKey) return
    gift.value = updated
    syncAvailableTokensFromGift(updated.availableTokens)
    emit('claimed', updated)
    message.success(`礼包已领取：+${formatTokenExact(updated.giftTokens)} Tokens`)
  } catch (cause) {
    if (seq !== requestSeq || accountSessionKey.value !== sessionKey) return
    const text = parseAgentError(cause)
    message.error(text)
    if (/过期|expired/i.test(text)) {
      void loadGift(true)
    }
  } finally {
    if (seq === requestSeq) claiming.value = false
  }
}

watch(
  () => props.expanded,
  (isOpen) => {
    if (isOpen) void loadGift(false)
  },
  {immediate: true},
)

watch(
  () => props.refreshRevision,
  (next, prev) => {
    if (!next || next === prev) return
    error.value = ''
    if (props.expanded) {
      void loadGift(true)
    } else {
      requestSeq += 1
      gift.value = null
    }
  },
)

watch(
  () => props.recipientId,
  (next, prev) => {
    if (next === prev) return
    requestSeq += 1
    gift.value = null
    error.value = ''
    if (props.expanded) void loadGift(true)
  },
)

watch(accountSessionKey, () => {
  requestSeq += 1
  gift.value = null
  error.value = ''
  loading.value = false
  claiming.value = false
})
</script>

<template>
  <!-- ~ Token 礼包卡片 -->
  <!-- * 说明：展示官方站内信附带的 AI Token 额度包、有效期、领取截止时间与操作状态 -->
  <!-- * 交互：点击「领取礼包」提交幂等领取并同步刷新全局 Token 余额；失败提供内联重试 -->
  <!-- * 依赖：GetOpsGiftDetail / ClaimOpsGift Wails 桥接与 useAccountAIQuota 全局余额同步 -->
  <!-- * 边界：仅展开时懒加载；切号或列表重载时自动丢弃旧状态 -->
  <div class="gift-card" :class="`is-${statusKey}`">
    <div v-if="loading && !gift" class="gift-loading">
      <OrbitalLoader size="xs" inline label="正在读取礼包状态…" />
    </div>

    <div v-else-if="error && !gift" class="gift-error" role="alert">
      <CircleAlert :size="14" class="gift-error-icon" aria-hidden="true" />
      <span class="gift-error-text">{{ error }}</span>
      <button type="button" class="gift-retry" @click="loadGift(true)">重试</button>
    </div>

    <template v-else-if="gift">
      <div class="gift-head">
        <span class="gift-title" :title="gift.campaignTitle || '官方 Token 礼包'">
          <Gift :size="14" class="gift-title-icon" aria-hidden="true" />
          <span class="gift-title-text">{{ gift.campaignTitle || '官方 Token 礼包' }}</span>
        </span>
        <span v-if="statusLabel" class="gift-status-pill" :class="`is-${statusKey}`">{{ statusLabel }}</span>
      </div>

      <div class="gift-amount-row">
        <div class="gift-amount-main">
          <strong class="gift-amount-value type-display">+{{ formatTokenExact(gift.giftTokens) }}</strong>
          <span class="gift-amount-unit">Tokens</span>
          <span v-if="gift.giftTokens >= 10000" class="gift-amount-compact type-display">
            约 {{ formatTokenCompact(gift.giftTokens) }}
          </span>
        </div>
        <span class="gift-validity">{{ formatValidityDays(gift.giftValidDays) }}</span>
      </div>

      <div class="gift-footer">
        <span class="gift-meta">{{ metaCaption }}</span>
        <n-button
          v-if="statusKey === 'pending'"
          size="small"
          type="primary"
          class="gift-claim-btn"
          :loading="claiming"
          :disabled="claiming"
          @click="handleClaim"
        >
          <template #icon><Sparkles :size="13" aria-hidden="true" /></template>
          领取礼包
        </n-button>
        <span v-else-if="statusKey === 'claimed'" class="gift-state-chip is-claimed">
          <CheckCircle2 :size="13" aria-hidden="true" />
          已领取
        </span>
        <span v-else-if="statusKey === 'auto_granted'" class="gift-state-chip is-auto">
          <CheckCircle2 :size="13" aria-hidden="true" />
          已自动到账
        </span>
        <span v-else-if="statusKey === 'expired'" class="gift-state-chip is-expired">
          <Clock3 :size="13" aria-hidden="true" />
          已过期
        </span>
      </div>
    </template>

    <div v-else-if="props.giftSummary" class="gift-fallback">
      <Gift :size="14" aria-hidden="true" />
      <span>{{ props.giftSummary }}</span>
    </div>
  </div>
</template>

<style scoped lang="scss">
.gift-card {
  --gift-accent: var(--ds-warning);
  --gift-border: var(--ds-warning-border);
  --gift-bg: var(--ds-bg-panel);
  --gift-tint: color-mix(in srgb, var(--ds-warning-bg) 52%, var(--ds-bg-panel));
  display: flex;
  min-width: 0;
  max-width: 100%;
  box-sizing: border-box;
  flex-direction: column;
  gap: 8px;
  padding: 10px 11px;
  border: 1px solid var(--gift-border);
  border-radius: 4px;
  background: var(--gift-tint);
  font-size: 12px;
  line-height: 1.5;
  transition: border-color 180ms ease, background-color 180ms ease;

  &.is-claimed,
  &.is-auto_granted {
    --gift-accent: var(--ds-success);
    --gift-border: var(--ds-success-border);
    --gift-tint: color-mix(in srgb, var(--ds-success-bg) 48%, var(--ds-bg-panel));
  }

  &.is-expired {
    --gift-accent: var(--ds-text-muted);
    --gift-border: var(--ds-border-default);
    --gift-tint: var(--ds-bg-panel);
  }
}

:global(:root[data-theme='dark']) .gift-card.is-pending,
:global(:root[data-theme='dark']) .gift-card.is-other {
  --gift-accent: var(--ds-folder-accent);
}

.gift-loading,
.gift-error,
.gift-fallback {
  display: flex;
  align-items: center;
  gap: 6px;
}

.gift-loading,
.gift-fallback {
  color: var(--ds-text-secondary);
}

.gift-error {
  align-items: flex-start;
  color: var(--ds-error);
}

.gift-error-icon {
  flex: none;
  margin-top: 2px;
}

.gift-error-text {
  flex: 1;
  min-width: 0;
  overflow-wrap: anywhere;
}

.gift-retry {
  flex: none;
  padding: 0 7px;
  border: 1px solid var(--ds-error-border);
  border-radius: 4px;
  background: transparent;
  color: var(--ds-error);
  font: inherit;
  font-size: 11px;
  line-height: 20px;
  cursor: pointer;

  &:hover {
    background: var(--ds-error-bg);
  }
}

.gift-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  min-width: 0;
}

.gift-title {
  display: inline-flex;
  flex: 1 1 auto;
  align-items: center;
  gap: 6px;
  min-width: 0;
  overflow: hidden;
  color: var(--ds-text-primary);
  font-weight: 600;
}

.gift-title-text {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.gift-title-icon {
  flex: none;
  color: var(--gift-accent);
}

.gift-status-pill {
  flex: none;
  padding: 1px 6px;
  border-radius: 3px;
  font-size: 11px;
  font-weight: 600;
  line-height: 1.4;
  white-space: nowrap;

  &.is-pending {
    border: 1px solid var(--ds-warning-border);
    background: var(--ds-warning-bg);
    color: var(--ds-warning);
  }

  &.is-claimed,
  &.is-auto_granted {
    border: 1px solid var(--ds-success-border);
    background: var(--ds-success-bg);
    color: var(--ds-success);
  }

  &.is-expired {
    border: 1px solid var(--ds-border-default);
    background: var(--ds-hover-bg);
    color: var(--ds-text-muted);
  }
}

.gift-amount-row {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 6px 8px;
  padding: 6px 0;
  border-top: 1px solid var(--ds-border-subtle);
  border-bottom: 1px solid var(--ds-border-subtle);
}

.gift-amount-main {
  display: inline-flex;
  flex: 1 1 auto;
  min-width: 0;
  flex-wrap: wrap;
  align-items: baseline;
  gap: 2px 5px;
}

.gift-amount-value {
  font-size: 18px;
  font-weight: 700;
  line-height: 1.15;
  color: var(--gift-accent);
}

.gift-card.is-expired .gift-amount-value {
  color: var(--ds-text-secondary);
}

.gift-amount-unit {
  font-size: 12px;
  color: var(--ds-text-secondary);
  font-weight: 500;
}

.gift-amount-compact {
  font-size: 11px;
  color: var(--ds-text-muted);
  white-space: nowrap;
}

.gift-validity {
  flex: none;
  padding: 1px 6px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 3px;
  background: var(--ds-bg-panel-elevated);
  color: var(--ds-text-secondary);
  font-size: 11px;
  line-height: 1.45;
  white-space: nowrap;
}

.gift-footer {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 6px 8px;
}

.gift-meta {
  flex: 1 1 130px;
  min-width: 0;
  color: var(--ds-text-secondary);
  font-size: 11.5px;
  font-variant-numeric: tabular-nums;
  line-height: 1.45;
  overflow-wrap: anywhere;
}

.gift-claim-btn {
  flex: none;
  margin-left: auto;
  white-space: nowrap;
}

.gift-state-chip {
  display: inline-flex;
  flex: none;
  align-items: center;
  gap: 4px;
  margin-left: auto;
  padding: 3px 8px;
  border-radius: 4px;
  font-size: 11.5px;
  font-weight: 600;
  line-height: 1.2;
  white-space: nowrap;

  &.is-claimed,
  &.is-auto {
    border: 1px solid var(--ds-success-border);
    background: var(--ds-success-bg);
    color: var(--ds-success);
  }

  &.is-expired {
    border: 1px solid var(--ds-border-default);
    background: var(--ds-hover-bg);
    color: var(--ds-text-muted);
  }
}
</style>

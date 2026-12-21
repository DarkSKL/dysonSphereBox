<script setup lang="ts">
import {AlertCircle, Compass, RefreshCw, ServerOff, Upload} from '@lucide/vue'
import type {MarketImportStatus, ResourceSummary} from '../../../types/market'
import MarketResourceCard from './market-resource-card.vue'

// =============== 资源市场无外框画廊网格与列表态 ===============
// 说明：沿用论坛网格的无外框骨架屏与通透空态，统一承载资源市场卡片网格、服务未开启降级态、错误重试与分页栏。
// 边界：不持有业务查询，仅透传分页变更、打开详情、点赞与快捷动作事件。

withDefaults(defineProps<{
  readonly items: readonly ResourceSummary[]
  readonly total: number
  readonly page: number
  readonly pageSize: number
  readonly loading: boolean
  readonly marketUnsupported?: boolean
  readonly errorMessage?: string
  readonly busyKeys?: ReadonlySet<string>
  readonly getCoverUrl?: (item: ResourceSummary) => Promise<string>
  readonly getImportStatus?: (item: ResourceSummary) => MarketImportStatus
  readonly showTypeBadge?: boolean
  readonly showPublish?: boolean
  readonly emptyTitle?: string
  readonly emptyDesc?: string
  readonly hasFilter?: boolean
}>(), {
  marketUnsupported: false,
  errorMessage: '',
  showTypeBadge: true,
  showPublish: false,
  emptyTitle: '暂无符合条件的资源',
  emptyDesc: '可以调整筛选条件，或稍后刷新再试。',
  hasFilter: false,
})

const emit = defineEmits<{
  (event: 'open', item: ResourceSummary): void
  (event: 'toggle-like', item: ResourceSummary): void
  (event: 'update:page', page: number): void
  (event: 'refresh'): void
  (event: 'reset-filters'): void
  (event: 'publish'): void
}>()
</script>

<template>
  <!-- ~ 资源市场画廊列表区 -->
  <!-- * 说明：采用无外框通透卡片网格与无外框骨架屏，空态与降级态直接轻落于深空画布 -->
  <!-- * 交互：点击卡片打开详情、点击点赞切换状态、空态提供清空筛选或上传资源 -->
  <!-- * 依赖：依赖 items、total、page、loading、marketUnsupported 与 errorMessage -->
  <!-- * 边界：连接未开启市场服务的服务端时展示清晰降级说明，不渲染空网格 -->
  <div class="market-grid-wrap">
    <div v-if="marketUnsupported" class="market-state-box" role="status">
      <ServerOff :size="26" :stroke-width="1.6" class="market-state-icon" aria-hidden="true" />
      <h3 class="market-state-title">当前服务器暂未开启资源市场服务</h3>
      <p class="market-state-desc">
        你连接的服务端版本暂不支持资源市场，本机资源管理不受影响。
      </p>
      <n-button size="small" secondary @click="emit('refresh')">
        <template #icon><RefreshCw :size="13" :stroke-width="1.8" /></template>
        重新检测
      </n-button>
    </div>

    <div v-else-if="errorMessage && items.length === 0 && !loading" class="market-state-box is-error" role="alert">
      <AlertCircle :size="26" :stroke-width="1.6" class="market-state-icon" aria-hidden="true" />
      <h3 class="market-state-title">资源列表加载失败</h3>
      <p class="market-state-desc">{{ errorMessage }}</p>
      <n-button size="small" type="error" secondary @click="emit('refresh')">
        <template #icon><RefreshCw :size="13" :stroke-width="1.8" /></template>
        重试
      </n-button>
    </div>

    <div v-else-if="loading && items.length === 0" class="market-grid" aria-busy="true" aria-label="正在加载资源">
      <div v-for="idx in 8" :key="`skel-${idx}`" class="market-skel-card" aria-hidden="true">
        <span class="ds-skel ds-skel-soft market-skel-cover" />
        <div class="market-skel-body">
          <span class="ds-skel ds-skel-strong" style="width: 74%; height: 14px;" />
          <div class="market-skel-foot">
            <span class="ds-skel ds-skel-soft" style="width: 64px; height: 11px;" />
            <span class="ds-skel ds-skel-soft" style="width: 88px; height: 11px;" />
          </div>
        </div>
      </div>
    </div>

    <div v-else-if="!loading && items.length === 0" class="market-state-box">
      <Compass :size="26" :stroke-width="1.6" class="market-state-icon" aria-hidden="true" />
      <h3 class="market-state-title">{{ emptyTitle }}</h3>
      <p class="market-state-desc">{{ emptyDesc }}</p>
      <div v-if="hasFilter || showPublish" class="market-state-actions">
        <n-button v-if="hasFilter" size="small" secondary @click="emit('reset-filters')">
          清空筛选
        </n-button>
        <n-button v-if="showPublish" size="small" secondary @click="emit('publish')">
          <template #icon><Upload :size="13" :stroke-width="1.8" /></template>
          上传资源
        </n-button>
      </div>
    </div>

    <template v-else>
      <div v-if="errorMessage" class="market-inline-error" role="alert">
        <AlertCircle :size="14" :stroke-width="1.9" />
        <span>{{ errorMessage }}</span>
        <n-button text size="tiny" type="error" @click="emit('refresh')">重试</n-button>
      </div>

      <div class="market-grid" :class="{'is-refreshing': loading}">
        <MarketResourceCard
          v-for="item in items"
          :key="item.id"
          :item="item"
          :get-cover-url="getCoverUrl"
          :import-status="getImportStatus?.(item) ?? 'none'"
          :show-type-badge="showTypeBadge"
          :like-busy="busyKeys?.has(`like:${item.id}`) ?? false"
          @open="emit('open', $event)"
          @toggle-like="emit('toggle-like', $event)"
        />
      </div>

      <div v-if="total > pageSize" class="market-pagination">
        <n-pagination
          :page="page"
          :page-size="pageSize"
          :item-count="total"
          size="small"
          @update:page="emit('update:page', $event)"
        />
      </div>
    </template>
  </div>
</template>

<style scoped lang="scss">
.market-grid-wrap {
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.market-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(256px, 1fr));
  gap: 22px 16px;
  transition: opacity 160ms ease;

  &.is-refreshing {
    opacity: 0.72;
  }
}

.market-skel-card {
  display: flex;
  flex-direction: column;
  gap: 9px;
}

.market-skel-cover {
  width: 100%;
  aspect-ratio: 16 / 9;
  border-radius: 6px;
}

.market-skel-body {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 0 2px;
}

.market-skel-foot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-top: 2px;
}

.market-state-box {
  display: flex;
  min-height: 15rem;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 10px;
  padding: 32px 20px;
  text-align: center;

  &.is-error {
    .market-state-icon,
    .market-state-title {
      color: var(--ds-error);
    }
  }
}

.market-state-icon {
  color: var(--ds-text-muted);
}

.market-state-title {
  margin: 0;
  color: var(--ds-text-primary);
  font-size: 14px;
  font-weight: 600;
}

.market-state-desc {
  max-width: 30rem;
  margin: 0;
  color: var(--ds-text-muted);
  font-size: 12.5px;
  line-height: 1.65;
}

.market-state-actions {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-top: 4px;
}

.market-inline-error {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 8px 12px;
  border: 1px solid var(--ds-error-border);
  border-radius: 4px;
  background: var(--ds-error-bg);
  color: var(--ds-error);
  font-size: 12.5px;

  span {
    flex: 1;
    min-width: 0;
  }
}

.market-pagination {
  display: flex;
  justify-content: center;
  padding: 10px 0 6px;
}
</style>

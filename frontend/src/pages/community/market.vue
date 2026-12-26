<script setup lang="ts">
import {
  ArrowUpDown,
  ChevronDown,
  Link2,
  RefreshCw,
  Search,
} from '@lucide/vue'
import {computed, ref} from 'vue'
import ResourceTabIcon from '../../components/dysonSphere/environment/resource-tab-icon.vue'
import MarketModalsHost from '../../components/dysonSphere/market/market-modals-host.vue'
import MarketResourceGrid from '../../components/dysonSphere/market/market-resource-grid.vue'
import {RESOURCE_SORT_OPTIONS} from '../../components/dysonSphere/market/market-helpers'
import PageTransition from '../../components/layout/page-transition.vue'
import type {EnvironmentTabId} from '../../composables/dysonSphere/useEnvironmentState'
import {useResourceMarket} from '../../composables/dysonSphere/useResourceMarket'
import {accountIsAuthenticated} from '../../services/system/account'
import type {AllResourceFilter, ResourceSort} from '../../types/market'

definePage({meta: {layout: 'main', title: '资源市场', keepAlive: true, fullBleed: true}})

// =============== 社区资源市场主页面 ===============
// 说明：聚合社区 5 类原生资源（模组 / 蓝图 / 存档 / 机甲 / 球壳）的无外框通透画廊浏览、搜索筛选、详情导入、
//       评分评价与分享码直达；顶栏收束为唯一一行 44px 极简命令栏（左 6 项底线筛选，右搜索/分类/排序/分享码/刷新）。
// 交互：创作发布由独立侧栏「创作台」承接、个人作品管理由「个人」页承接，本页专注浏览、检索与导入。
// 边界：依赖社区登录态，未登录态展示居中门禁提示；业务查询与深链消费统一收口于 useResourceMarket({mode: 'all'})。

const shareCodeVisible = ref(false)

const market = useResourceMarket({
  mode: 'all',
  enabled: () => accountIsAuthenticated.value,
})

// =============== 顶栏 6 项资源类型筛选（全部 + 5 类定制实心剪影图标） ===============
interface MarketTypeTab {
  readonly value: AllResourceFilter
  readonly label: string
  readonly iconKind?: EnvironmentTabId
}

const marketTypeTabs: readonly MarketTypeTab[] = [
  {value: '', label: '全部'},
  {value: 'mod', label: '模组', iconKind: 'mods'},
  {value: 'blueprint', label: '蓝图', iconKind: 'blueprints'},
  {value: 'save', label: '存档', iconKind: 'saves'},
  {value: 'mecha', label: '机甲', iconKind: 'mechas'},
  {value: 'shell', label: '球壳', iconKind: 'shells'},
]

// =============== 动态细分分类与排序下拉 ===============
const activeMarketTabKey = computed(() => market.resourceType.value || 'all')
const isModFilter = computed(() => market.resourceType.value === 'mod')

const filteredResourceCategories = computed(() => {
  const kind = market.resourceType.value
  return market.resourceCategories.value
    .filter((cat) => cat.enabled && (!kind || !cat.resourceType || cat.resourceType === kind))
    .sort((a, b) => a.sort - b.sort || a.id - b.id)
})

const activeCategoryId = computed(() => (
  isModFilter.value ? market.modCategoryId.value : market.categoryId.value
))

const categoryOptions = computed(() => {
  const list = isModFilter.value ? market.modCategories.value : filteredResourceCategories.value
  return [
    {label: '全部分类', value: 0},
    ...list.map((cat) => ({label: cat.name, value: cat.id})),
  ]
})

const activeCategoryLabel = computed(() => {
  const id = activeCategoryId.value
  if (!id) return '分类'
  const list = isModFilter.value ? market.modCategories.value : filteredResourceCategories.value
  return list.find((cat) => cat.id === id)?.name || '分类'
})

function handleCategoryChange(value: string | number | null): void {
  const nextId = Number(value) || 0
  if (isModFilter.value) {
    market.modCategoryId.value = nextId
  } else {
    market.categoryId.value = nextId
  }
}

const sortOptions = RESOURCE_SORT_OPTIONS.map((item) => ({label: item.label, value: item.value}))

const activeSortLabel = computed(() => (
  RESOURCE_SORT_OPTIONS.find((item) => item.value === market.sortBy.value)?.label || '排序'
))

const hasFilters = computed(() => Boolean(
  market.resourceType.value
  || market.categoryId.value > 0
  || market.modCategoryId.value > 0
  || market.keyword.value.trim(),
))

function resetFilters(): void {
  market.resourceType.value = ''
  market.categoryId.value = 0
  market.modCategoryId.value = 0
  market.keyword.value = ''
  market.submitSearch()
  market.sortBy.value = 'latest'
}

const refreshTitle = computed(() => (
  !market.marketUnsupported.value && market.total.value > 0
    ? `刷新资源市场（共 ${market.total.value} 项）`
    : '刷新资源市场'
))
</script>

<template>
  <!-- ~ 社区资源市场主页面 -->
  <!-- * 说明：采用与论坛页对齐的外框留白结构，顶栏收束为唯一 44px 单行极简命令栏（左 6 类底线页签，右紧凑搜索/分类/排序/分享码/刷新） -->
  <!-- * 交互：切换全部/5类资源、动态细分分类与排序、关键词搜索与分享码直达 -->
  <!-- * 依赖：useResourceMarket({mode: 'all'})、ResourceTabIcon、MarketResourceGrid 与 MarketModalsHost -->
  <!-- * 边界：未登录态展示居中提示，未开启市场服务的服务端不支持市场时由 MarketResourceGrid 展示降级说明 -->
  <section
    class="community-market-page"
    aria-label="社区资源市场"
  >
    <div v-if="!accountIsAuthenticated" class="market-auth-hint">
      <h2>登录后浏览社区资源市场</h2>
      <p>点击左侧栏头像登录戴森球盒子账号，即可浏览、下载、评分与分享社区模组、蓝图、存档、机甲与球壳。</p>
    </div>

    <template v-else>
      <!-- ~ 单行 44px 极简顶栏：左 6 项底线筛选 + 右搜索/分类/排序/分享码/刷新 -->
      <header class="market-command-bar">
        <div class="market-type-tabs" role="tablist" aria-label="资源类型筛选">
          <button
            v-for="tab in marketTypeTabs"
            :key="tab.value || 'all'"
            type="button"
            role="tab"
            class="market-type-tab"
            :class="{'is-active': market.resourceType.value === tab.value}"
            :aria-selected="market.resourceType.value === tab.value"
            @click="market.resourceType.value = tab.value"
          >
            <ResourceTabIcon
              v-if="tab.iconKind"
              class="market-tab-icon"
              :kind="tab.iconKind"
              :size="14.5"
            />
            <span>{{ tab.label }}</span>
          </button>
        </div>

        <div class="market-command-right">
          <n-input
            v-model:value="market.keyword.value"
            class="market-search"
            size="small"
            clearable
            placeholder="搜索资源…"
            :disabled="market.marketUnsupported.value"
            :input-props="{spellcheck: false, autocomplete: 'off', 'aria-label': '搜索社区资源市场'}"
            @keyup.enter="market.submitSearch()"
          >
            <template #prefix>
              <Search :size="13.5" :stroke-width="1.8" />
            </template>
          </n-input>

          <n-popselect
            v-if="!market.marketUnsupported.value && categoryOptions.length > 1"
            :value="activeCategoryId"
            :options="categoryOptions"
            trigger="click"
            @update:value="handleCategoryChange"
          >
            <button
              type="button"
              class="market-ghost-trigger"
              :class="{'is-filtered': activeCategoryId > 0}"
              aria-label="筛选细分分类"
            >
              <span class="market-ghost-label">{{ activeCategoryLabel }}</span>
              <ChevronDown :size="12" :stroke-width="1.8" aria-hidden="true" />
            </button>
          </n-popselect>

          <n-popselect
            :value="market.sortBy.value"
            :options="sortOptions"
            :disabled="market.marketUnsupported.value"
            trigger="click"
            @update:value="market.sortBy.value = $event as ResourceSort"
          >
            <button
              type="button"
              class="market-ghost-trigger"
              :disabled="market.marketUnsupported.value"
              aria-label="切换资源排序"
            >
              <ArrowUpDown :size="13" :stroke-width="1.8" aria-hidden="true" />
              <span class="market-ghost-label">{{ activeSortLabel }}</span>
              <ChevronDown :size="12" :stroke-width="1.8" aria-hidden="true" />
            </button>
          </n-popselect>

          <n-tooltip>
            <template #trigger>
              <button
                type="button"
                class="market-ghost-trigger market-sharecode-trigger"
                :disabled="market.marketUnsupported.value"
                aria-label="通过分享码打开资源"
                @click="shareCodeVisible = true"
              >
                <Link2 :size="13.5" :stroke-width="1.8" aria-hidden="true" />
                <span class="market-sharecode-text">分享码</span>
              </button>
            </template>
            粘贴 8 位分享码或链接直达资源详情
          </n-tooltip>

          <n-tooltip>
            <template #trigger>
              <button
                type="button"
                class="market-refresh-btn"
                :disabled="market.loading.value"
                :aria-label="refreshTitle"
                :aria-busy="market.loading.value"
                @click="market.refresh()"
              >
                <RefreshCw :size="14.5" :stroke-width="1.8" :class="{'is-spinning': market.loading.value}" />
              </button>
            </template>
            {{ refreshTitle }}
          </n-tooltip>
        </div>
      </header>

      <!-- ~ 主画廊滚动区（按资源类型页签走全站统一 PageTransition 过渡） -->
      <!-- * 说明：与本机「资源」页保持一致，切换全部/模组/蓝图/存档/机甲/球壳时执行 out-in 失焦淡入淡出，并自动遵循全局页面动画开关与减少动态偏好 -->
      <!-- * 边界：仅按 resourceType 变更触发过渡；同页签内搜索、细分分类、排序与翻页保持就地刷新，不重复整页重播 -->
      <PageTransition>
        <div :key="activeMarketTabKey" class="market-scroll">
          <MarketResourceGrid
            :items="market.resources.value"
            :total="market.total.value"
            :page="market.page.value"
            :page-size="market.pageSize.value"
            :loading="market.loading.value"
            :market-unsupported="market.marketUnsupported.value"
            :error-message="market.errorMessage.value"
            :busy-keys="market.busy.value"
            :get-cover-url="market.getCoverURL"
            :get-import-status="market.getImportStatus"
            :show-type-badge="!market.resourceType.value"
            :has-filter="hasFilters"
            empty-title="暂无符合条件的社区资源"
            empty-desc="可以切换资源类型、调整搜索与分类条件，或发布你的第一份社区作品。"
            @open="market.openDetail($event)"
            @toggle-like="market.toggleLike($event)"
            @update:page="market.page.value = $event"
            @refresh="market.refresh()"
            @reset-filters="resetFilters"
          />
        </div>
      </PageTransition>

      <!-- ~ 资源详情、分享卡片、举报与分享码弹窗宿主 -->
      <MarketModalsHost
        v-model:share-code-modal-visible="shareCodeVisible"
        :market="market"
        :show-owner-actions="true"
      />
    </template>
  </section>
</template>

<style scoped lang="scss">
.community-market-page {
  position: relative;
  display: flex;
  height: 100%;
  min-height: 0;
  flex-direction: column;
  overflow: hidden;
  padding: var(--ds-page-padding-top) 0 0;
  color: var(--ds-text-primary);
}

.market-auth-hint {
  max-width: 440px;
  margin: auto;
  padding: 0 20px;
  text-align: center;

  h2 {
    margin: 0 0 10px;
    font-size: 19px;
    font-weight: 700;
    color: var(--ds-text-primary);
  }

  p {
    margin: 0;
    font-size: 13px;
    line-height: 1.8;
    color: var(--ds-text-muted);
  }
}

// =============== 单行 44px 极简命令栏（左 6 项底线筛选 + 右紧凑搜索/筛选/分享码/刷新） ===============
.market-command-bar {
  position: relative;
  z-index: 1;
  display: flex;
  height: 44px;
  flex-shrink: 0;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  margin: 0 var(--ds-page-padding-x);
  padding: 0;
  border-bottom: 1px solid var(--ds-border-subtle);
}

.market-type-tabs {
  display: flex;
  min-width: 0;
  flex: 0 1 auto;
  align-items: stretch;
  gap: 15px;
  overflow-x: auto;
  scrollbar-width: none;

  &::-webkit-scrollbar {
    display: none;
  }
}

.market-type-tab {
  display: inline-flex;
  height: 44px;
  flex-shrink: 0;
  align-items: center;
  gap: 5px;
  padding: 0 2px;
  border: none;
  border-bottom: 2px solid transparent;
  background: transparent;
  color: var(--ds-text-muted);
  font: inherit;
  font-size: 13px;
  white-space: nowrap;
  cursor: pointer;
  transition:
    color 160ms ease,
    border-color 160ms ease;

  &:hover {
    color: var(--ds-text-primary);

    .market-tab-icon {
      opacity: 1;
    }
  }

  &.is-active {
    border-bottom-color: var(--ds-brand);
    color: var(--ds-text-primary);
    font-weight: 600;

    .market-tab-icon {
      color: var(--ds-brand);
      opacity: 1;
    }
  }

  &:focus-visible {
    outline: 2px solid var(--ds-focus-ring);
    outline-offset: -2px;
  }
}

.market-tab-icon {
  opacity: 0.85;
}

.market-command-right {
  display: flex;
  min-width: 0;
  flex: 1 1 auto;
  align-items: center;
  justify-content: flex-end;
  gap: 4px;
}

.market-search {
  flex: 0 1 190px;
  min-width: 108px;
  max-width: 210px;
  --n-padding-left: 2px !important;
  --n-border: none !important;
  --n-border-hover: none !important;
  --n-border-focus: none !important;
  --n-box-shadow-focus: none !important;
  --n-color: transparent !important;
  --n-color-focus: transparent !important;
  --n-text-color: var(--ds-text-secondary) !important;
  --n-placeholder-color: var(--ds-text-disabled) !important;
}

.market-ghost-trigger {
  display: inline-flex;
  height: 28px;
  flex-shrink: 0;
  align-items: center;
  gap: 4px;
  padding: 0 7px;
  border: 1px solid transparent;
  border-radius: 6px;
  background: transparent;
  color: var(--ds-text-secondary);
  font: inherit;
  font-size: 12.5px;
  font-weight: 500;
  white-space: nowrap;
  cursor: pointer;
  transition:
    color 140ms ease,
    background-color 140ms ease;

  &:hover:not(:disabled) {
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }

  &.is-filtered {
    color: var(--ds-brand);
    font-weight: 600;
  }

  &:disabled {
    cursor: not-allowed;
    opacity: 0.45;
  }

  &:focus-visible {
    outline: 1.5px solid var(--ds-focus-ring);
    outline-offset: 1px;
  }
}

.market-ghost-label {
  max-width: 82px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.market-refresh-btn {
  display: inline-flex;
  width: 28px;
  height: 28px;
  flex-shrink: 0;
  align-items: center;
  justify-content: center;
  border: none;
  border-radius: 6px;
  background: transparent;
  color: var(--ds-text-muted);
  cursor: pointer;
  transition:
    background-color 160ms ease,
    color 160ms ease;

  &:hover:not(:disabled) {
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }

  &:focus-visible {
    outline: 2px solid var(--ds-focus-ring);
    outline-offset: 1px;
  }

  &:disabled {
    cursor: not-allowed;
    opacity: 0.45;
  }
}

.is-spinning {
  animation: market-spin 0.9s linear infinite;
}

@keyframes market-spin {
  to {
    transform: rotate(360deg);
  }
}

// =============== 主画廊滚动区 ===============
// 说明：右缘延展至视口最右侧承接全局通用滚动条，通过 scrollbar-gutter: stable 与右侧内边距补偿
//       保持画廊卡片右界与顶栏对齐，切换短/长列表分类时不发生水平抖动。
.market-scroll {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  overflow-x: hidden;
  scrollbar-gutter: stable;
  padding:
    16px
    max(6px, calc(var(--ds-page-padding-x) - var(--ds-scrollbar-size) + 2px))
    var(--ds-page-padding-bottom)
    calc(var(--ds-page-padding-x) + 2px);
}

@media (max-width: 1180px) {
  .market-command-bar {
    gap: 8px;
  }

  .market-type-tabs {
    gap: 9px;
  }

  .market-type-tab {
    gap: 4px;
    font-size: 12.5px;
  }

  .market-search {
    flex-basis: 126px;
    min-width: 82px;
  }

  .market-ghost-trigger {
    padding: 0 5px;
    font-size: 12px;
  }

  .market-sharecode-text {
    display: none;
  }
}
</style>

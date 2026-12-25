<script setup lang="ts">
import {AlertCircle, ChevronRight, Orbit} from '@lucide/vue'
import {computed, nextTick, onDeactivated, ref, watch} from 'vue'
import PlanetDetail from '../../components/dysonSphere/seed/planet-detail.vue'
import ResourceSummary from '../../components/dysonSphere/seed/resource-summary.vue'
import RuleEditor from '../../components/dysonSphere/seed/rule-editor.vue'
import SearchPanel from '../../components/dysonSphere/seed/search-panel.vue'
import {useSeedSearch, type Mode} from '../../composables/dysonSphere/useSeedSearch'
import SeedForm from '../../components/dysonSphere/seed/seed-form.vue'
import StarList from '../../components/dysonSphere/seed/star-list.vue'
import {useSeedFinder} from '../../composables/dysonSphere/useSeedFinder'
import {ENGINE_VERSION, PROTOCOL_VERSION, RULE_VERSION, formatSeed, type RuleDraft, type SearchHit, type SearchPlan} from '../../packages/DSP-Seed-Finder/index'
import {describeParams} from '../services/dysonSphere/seed-presentation'

definePage({meta: {layout: 'main', title: '地图种子', keepAlive: true}})

// =============== 地图种子页面协调 ===============
// 说明：页面仅负责布局与事件转发；表单草稿、规则校验、请求代次和任务回收由 composable 与仓库负责。
// 边界：页面不直接导入 Worker、WASM 或原始算法文件；所有数值来自已校验投影。
const finder = useSeedFinder()
const tab = ref<Mode | 'viewer'>('star')
const viewerTab = ref<'resources' | 'stars'>('resources')
const active = ref<Mode | null>(null)
const searches = {star: useSeedSearch('star', active), galaxy: useSeedSearch('galaxy', active)}
const modes = ['star', 'galaxy'] as const
const titles = {star: '找恒星', galaxy: '找星系'}
const root = ref<HTMLElement>()
const offsets = {star: 0, galaxy: 0, viewer: 0}
// 三个标签共用工作区滚动容器；从长列表进入详情时回到顶部，返回时恢复列表位置。
watch(tab, async (next, previous) => {
  const scroller = root.value?.closest('.app-route-scroll')
  if (!scroller) return
  offsets[previous] = scroller.scrollTop
  await nextTick()
  scroller.scrollTop = offsets[next]
})
const {
  seedText,
  paramDraft,
  ruleDraft,
  onlyMatched,
  galaxy,
  filterResult,
  filterSource,
  singleError,
  filterError,
  singleLoading,
  filterLoading,
  draftStale,
  filterApplied,
  filterIndexSet,
  filterRuleMatchesDraft,
  visibleStars,
  selectedStar,
  selectedPlanet,
  ruleDraftSummary,
  canSubmitSingle,
  canApplyRule,
  setParam,
  randomizesSeed,
  copyCurrentSeed,
  copySeedValue,
  submitGalaxy,
  clearAppliedFilter,
  clearRuleDraft,
  selectStar,
  selectPlanet,
  openHit,
} = finder

const sourceOpen = ref(false)
onDeactivated(() => {
  sourceOpen.value = false
})

const filterHitCount = computed(() => filterApplied.value && filterResult.value ? filterResult.value.indexes.length : 0)
const filterSummaryText = computed(() => {
  if (!filterApplied.value) return ''
  return filterSource.value === 'search'
    ? `当前列表按该命中种子的搜索结果规则展示 ${filterHitCount.value} 颗恒星`
    : `当前星系按规则筛选出 ${filterHitCount.value} 颗恒星`
})

// =============== 表单事件适配 ===============
// 说明：组件只通过事件提交草稿更新，避免直接修改组合式函数持有的响应式对象。
function updateSeedText(value: string): void {
  seedText.value = value
}

function updateParam(key: keyof typeof paramDraft, value: number): void {
  setParam(key, value)
}

function updateRuleDraft(value: RuleDraft): void {
  ruleDraft.value = value
}

function viewHit(hit: SearchHit, plan: SearchPlan): void {
  offsets.viewer = 0
  viewerTab.value = plan.mode === 'star' ? 'stars' : 'resources'
  tab.value = 'viewer'
  openHit(hit, plan)
}

// 恒星筛选只影响详细列表；资源总览始终显示整个星系的汇总。
function applyViewerFilter(): void {
  viewerTab.value = 'stars'
  void finder.applyRuleToCurrent()
}

function updateOnlyMatched(value: boolean): void {
  onlyMatched.value = value
}
</script>

<template>
  <!-- ~ 地图种子查找器 -->
  <!-- * 说明：在游戏工作区内离线查看单个种子星系，并按规则区间搜索命中种子 -->
  <!-- * 交互：种子输入/随机/复制、参数选择、规则编辑、单查筛选、批量暂停/继续/取消/重试与命中查看 -->
  <!-- * 依赖：packages/DSP-Seed-Finder 公开入口、seed-repository 与 useSeedFinder -->
  <!-- * 边界：只保存搜索档案，不读写游戏存档；切换标签继续搜索，离开工作区暂停 -->
  <div ref="root" class="seed-page">
    <header class="seed-header">
      <div class="seed-heading">
        <h1>地图种子</h1>
        <span class="header-tag">离线本地计算</span>
        <span class="header-tag">估算矿量</span>
        <span class="header-version type-mono">{{ ENGINE_VERSION }}</span>
      </div>
      <button type="button" class="source-link" @click="sourceOpen = true">来源与许可<ChevronRight :size="13" /></button>
    </header>

    <!-- ~ 搜索与查看切换 -->
    <!-- * 说明：两个搜索页分别保存草稿，共享一个搜索名额；查看详情不停止 Worker -->
    <n-tabs v-model:value="tab" class="seed-tabs" type="line">
      <n-tab v-for="mode in modes" :key="mode" :name="mode">{{ titles[mode] }}{{ active === mode ? ' · 搜索中' : '' }}</n-tab>
      <n-tab name="viewer">星系查看</n-tab>
    </n-tabs>
    <SearchPanel v-for="mode in modes" v-show="tab === mode" :key="mode" :mode="mode" :search="searches[mode]"
      :blocked="!!active && active !== mode" :viewer-busy="!canSubmitSingle" @open="viewHit" @copy="copySeedValue" />
    <div v-show="tab === 'viewer'" class="seed-layout mt-4">
      <aside class="seed-controls" aria-label="种子查询与搜索条件">
        <SeedForm
          :seed-text="seedText"
          :params="paramDraft"
          :loading="singleLoading"
          :disabled="singleLoading || filterLoading"
          :error="singleError"
          :stale="draftStale"
          @update:seed-text="updateSeedText"
          @update:param="updateParam"
          @random="randomizesSeed"
          @copy="copyCurrentSeed"
          @submit="submitGalaxy"
        />
        <RuleEditor
          :draft="ruleDraft"
          :disabled="singleLoading || filterLoading"
          :busy="filterLoading"
          :error="filterError"
          :summary="ruleDraftSummary"
          :can-apply="canApplyRule"
          :filter-applied="filterApplied"
          :filter-source="filterSource"
          :filter-rule-matches-draft="filterRuleMatchesDraft"
          @update:draft="updateRuleDraft"
          @apply="applyViewerFilter"
          @clear="clearRuleDraft"
          @clear-filter="clearAppliedFilter"
        />
      </aside>

      <main class="seed-workspace" aria-label="星系查看结果">
        <div v-if="galaxy" class="viewer-toolbar">
          <div class="viewer-title-row">
            <h2 class="type-mono">{{ formatSeed(galaxy.seed) }}</h2>
            <span v-if="filterApplied" class="filter-badge">筛选命中 {{ filterHitCount }} 颗</span>
            <span v-if="draftStale" class="stale-badge">草稿已修改 · 当前为上次结果</span>
            <span v-if="singleLoading" class="loading-badge" aria-live="polite">正在刷新…</span>
          </div>
          <p class="viewer-meta">{{ describeParams(galaxy.params) }} · 估算矿量 · 引擎 {{ galaxy.engineVersion }}</p>
          <p v-if="filterSummaryText" class="viewer-filter-note">
            {{ filterSummaryText }}
            <button type="button" class="text-link" :disabled="singleLoading" @click="clearAppliedFilter">清除筛选</button>
          </p>
        </div>

        <div v-if="singleError" class="workspace-error" role="alert">
          <AlertCircle :size="16" />
          <div class="error-copy">
            <b>无法刷新当前星系</b>
            <p>{{ singleError }}</p>
          </div>
          <n-button size="tiny" :disabled="!canSubmitSingle" @click="submitGalaxy">重试</n-button>
        </div>

        <div v-if="!galaxy && singleLoading" class="workspace-state" aria-busy="true" aria-label="正在加载并生成星系">
          <n-skeleton :sharp="false" height="210px" />
          <n-skeleton :sharp="false" height="140px" />
        </div>
        <div v-else-if="!galaxy" class="workspace-state">
          <Orbit :size="32" />
          <h2>输入种子开始查看</h2>
          <p>在左侧填写 1 至 8 位种子并点击“查看星系”，即可离线查看恒星、行星与估算资源。也可以先添加规则，再按区间搜索种子。</p>
        </div>

        <!-- ~ 星系查看子标签 -->
        <!-- * 交互：切换标签保留恒星与行星选择；从恒星搜索进入时直接显示命中详情 -->
        <!-- * 边界：资源为全星系估算汇总，不随恒星筛选变化 -->
        <template v-else>
          <n-tabs v-model:value="viewerTab" type="line" size="small" aria-label="星系查看内容">
            <n-tab name="resources">星系资源总览</n-tab>
            <n-tab name="stars">恒星详细列表</n-tab>
          </n-tabs>
          <div v-show="viewerTab === 'resources'" :class="{'viewer-loading': singleLoading}">
            <ResourceSummary title="星系资源估算" :items="galaxy.totals" empty-text="当前星系没有矿脉资源" />
          </div>
          <div v-show="viewerTab === 'stars'" class="viewer-grid" :class="{'viewer-loading': singleLoading}">
            <StarList
              :stars="visibleStars"
              :selected-index="selectedStar?.index ?? null"
              :matched-set="filterIndexSet"
              :filter-applied="filterApplied"
              :only-matched="onlyMatched"
              :total-count="galaxy.stars.length"
              :loading="singleLoading"
              @select="selectStar"
              @update:only-matched="updateOnlyMatched"
            />
            <PlanetDetail :star="selectedStar" :planet="selectedPlanet" @select-planet="selectPlanet" />
          </div>
        </template>

      </main>
    </div>

    <footer class="seed-footer">
      <span>所有计算均在本地专用 Worker 中完成，不上传种子或参数。</span>
      <button type="button" @click="sourceOpen = true">数据来源与版本<ChevronRight :size="13" /></button>
    </footer>

    <!-- ~ 来源与许可说明 -->
    <!-- * 说明：提供本地算法包版本、来源边界、能力限制和随包许可位置 -->
    <!-- * 交互：从页头或页脚打开，关闭后保留当前星图与草稿 -->
    <!-- * 边界：不宣称已核实精确上游构建提交，不访问外部网络 -->
    <n-modal v-model:show="sourceOpen" preset="card" title="地图种子计算来源" class="seed-source-modal" style="width: min(560px, calc(100vw - 32px))">
      <dl class="source-properties">
        <dt>算法包</dt><dd>DSP-Seed-Finder 预构建 WebAssembly 批次</dd>
        <dt>引擎版本</dt><dd class="type-mono">{{ ENGINE_VERSION }}</dd>
        <dt>协议 / 规则</dt><dd class="type-mono">{{ PROTOCOL_VERSION }} / {{ RULE_VERSION }}</dd>
        <dt>矿量口径</dt><dd>仅估算矿量；当前产物不支持实际矿量模式与 HiveCount 规则</dd>
        <dt>上游项目</dt><dd>DoubleUTH/DSP-Seed-Finder · Apache-2.0</dd>
        <dt>来源边界</dt><dd>参考提交 49c02c55… 未核实为当前产物的精确构建来源；真实身份以包清单中的逐文件 SHA-256 为准</dd>
        <dt>许可位置</dt><dd>frontend/public/licenses/dsp-seed-finder/（随应用打包的本地离线文件）</dd>
      </dl>
      <p class="source-note">计算在专用模块 Worker 内加载本地 WASM 完成，不访问外部种子服务，也不读取游戏存档或修改游戏目录。原油阈值按每秒产量录入并在提交前换算；矿脉汇总均标注为估算值。</p>
    </n-modal>
  </div>
</template>

<style scoped lang="scss">
.seed-page { container: seed-finder / inline-size; min-height: 100%; box-sizing: border-box; padding: 14px var(--ds-page-padding-x) var(--ds-page-padding-bottom); color: var(--ds-text-primary); }
.seed-tabs { position: sticky; top: 0; z-index: 5; background: var(--ds-bg-panel); }
.seed-header { display: flex; min-height: 28px; align-items: center; justify-content: space-between; gap: 12px; margin-bottom: 12px; border-bottom: 1px solid var(--ds-border-subtle); padding-bottom: 10px; }
.seed-heading { display: flex; min-width: 0; flex-wrap: wrap; align-items: center; gap: 7px; }
h1 { margin: 0; font-size: 19px; font-weight: 700; line-height: 1.3; }
.header-tag { border: 1px solid var(--ds-border-subtle); border-radius: 2px; padding: 0 5px; color: var(--ds-text-muted); font-size: 10px; line-height: 1.6; }
.header-version { color: var(--ds-text-muted); font-size: 10px; }
.source-link, .seed-footer button { display: inline-flex; flex: 0 0 auto; align-items: center; gap: 3px; border: 0; padding: 0; background: transparent; color: var(--ds-text-muted); font-size: 12px; cursor: pointer; }
.source-link:hover, .seed-footer button:hover { color: var(--ds-text-primary); }
.source-link:focus-visible, .seed-footer button:focus-visible, .text-link:focus-visible { outline: 2px solid var(--ds-focus-ring); outline-offset: 2px; }
.seed-layout { display: grid; grid-template-columns: minmax(300px, 350px) minmax(0, 1fr); align-items: start; gap: 22px; }
.seed-controls { display: flex; min-width: 0; flex-direction: column; gap: 16px; }
.seed-workspace { display: flex; min-width: 0; flex-direction: column; gap: 14px; }
.viewer-toolbar { border-top: 1px solid var(--ds-border-default); padding-top: 10px; }
.viewer-title-row { display: flex; flex-wrap: wrap; align-items: baseline; gap: 7px; }
.viewer-title-row h2 { margin: 0; font-size: 18px; font-weight: 600; }
.filter-badge, .stale-badge, .loading-badge { border: 1px solid var(--ds-border-subtle); border-radius: 2px; padding: 0 5px; font-size: 10px; line-height: 1.6; }
.filter-badge { border-color: var(--ds-success-border, rgb(74 117 96 / 0.3)); background: var(--ds-success-bg, rgb(74 117 96 / 0.1)); color: var(--ds-success, #4a7560); }
.stale-badge { border-color: var(--ds-warning-border, rgb(148 104 42 / 0.32)); color: var(--ds-warning, #94682a); }
.loading-badge { color: var(--ds-text-muted); }
.viewer-meta { margin: 4px 0 0; color: var(--ds-text-muted); font-size: 11px; line-height: 1.5; }
.viewer-filter-note { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; margin: 5px 0 0; color: var(--ds-text-secondary); font-size: 11px; line-height: 1.5; }
.text-link { border: 0; padding: 0; background: transparent; color: var(--ds-brand); font-size: inherit; cursor: pointer; }
.text-link:disabled { color: var(--ds-text-disabled); cursor: not-allowed; }
.workspace-error { display: flex; align-items: center; gap: 9px; border-left: 2px solid var(--ds-danger, #b45454); padding: 8px 10px; background: var(--ds-danger-bg, rgb(180 84 84 / 0.08)); color: var(--ds-danger, #b45454); }
.workspace-error > svg { flex: 0 0 auto; }
.error-copy { min-width: 0; flex: 1; }
.error-copy b { display: block; font-size: 12px; }
.error-copy p { margin: 2px 0 0; font-size: 11px; line-height: 1.5; }
.workspace-state { display: flex; min-height: 240px; flex-direction: column; align-items: center; justify-content: center; gap: 10px; padding: 24px; color: var(--ds-text-muted); text-align: center; }
.workspace-state h2 { margin: 0; color: var(--ds-text-primary); font-size: 15px; }
.workspace-state p { max-width: 380px; margin: 0; font-size: 12px; line-height: 1.7; }
.viewer-grid { --seed-viewer-list-max-height: 520px; display: grid; grid-template-columns: minmax(220px, 280px) minmax(0, 1fr); align-items: start; gap: 20px; transition: opacity 120ms; }
.viewer-loading { opacity: 0.62; }
.seed-footer { display: flex; align-items: center; justify-content: space-between; gap: 12px; margin-top: 24px; border-top: 1px solid var(--ds-border-subtle); padding-top: 14px; color: var(--ds-text-muted); font-size: 12px; }
.source-properties { display: grid; grid-template-columns: 82px minmax(0, 1fr); gap: 9px 12px; margin: 0 0 16px; font-size: 12px; line-height: 1.6; }
.source-properties dt { color: var(--ds-text-secondary); }
.source-properties dd { margin: 0; color: var(--ds-text-primary); overflow-wrap: anywhere; }
.source-note { margin: 0; color: var(--ds-text-secondary); font-size: 12px; line-height: 1.8; }
.type-mono { font-family: var(--ds-font-mono); }
@container seed-finder (max-width: 860px) { .seed-layout { grid-template-columns: 1fr; } .viewer-grid { grid-template-columns: minmax(220px, 280px) minmax(0, 1fr); } }
@container seed-finder (max-width: 620px) { .viewer-grid { grid-template-columns: 1fr; } .seed-footer { align-items: flex-start; flex-direction: column; } }
</style>

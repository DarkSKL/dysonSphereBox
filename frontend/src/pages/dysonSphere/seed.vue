<script setup lang="ts">
import {AlertCircle, ChevronRight, Orbit} from '@lucide/vue'
import {computed, onDeactivated, ref} from 'vue'
import {BrowserOpenURL} from '../../../wailsjs/runtime/runtime'
import PlanetDetail from '../../components/dysonSphere/seed/planet-detail.vue'
import ResourceSummary from '../../components/dysonSphere/seed/resource-summary.vue'
import RuleEditor from '../../components/dysonSphere/seed/rule-editor.vue'
import SearchPanel from '../../components/dysonSphere/seed/search-panel.vue'
import {useSeedSearch, type Mode} from '../../composables/dysonSphere/useSeedSearch'
import SeedForm from '../../components/dysonSphere/seed/seed-form.vue'
import StarList from '../../components/dysonSphere/seed/star-list.vue'
import {useSeedFinder} from '../../composables/dysonSphere/useSeedFinder'
import {useSeedSectionNavigation} from '../../composables/dysonSphere/useSeedSectionNavigation'
import {ENGINE_VERSION, PROTOCOL_VERSION, RULE_VERSION, formatSeed, type RuleDraft, type SearchHit, type SearchPlan} from '../../packages/DSP-Seed-Finder/index'
import {describeParams} from '../../services/dysonSphere/seed-presentation'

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
const {viewport, showingResults, slideStyle, moveTo, onWheel, onKeydown, onTouchStart, onTouchEnd} = useSeedSectionNavigation(tab)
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
// 固定到本次对照的源码版本；此链接不表示随包引擎由该提交构建。
const upstreamRuleUrl = 'https://github.com/DoubleUTH/DSP-Seed-Finder/blob/c050ff02ac59923ae318e04c613c98ecf92ee9f8/src/transform_rules.rs'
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

// =============== 条件与结果导航 ===============
// 搜索和查看按钮从结果屏顶部开始展示，手势翻页则保留屏内滚动位置。
function showResults(mode: typeof tab.value): void {
  void moveTo(mode, true, true)
}

function showConditions(): void {
  void moveTo(tab.value, false)
}

// 本地校验通过并开始生成后进入结果区，输入错误仍在表单旁提示。
function viewGalaxy(): void {
  void submitGalaxy()
  if (singleLoading.value) showResults('viewer')
}

function viewHit(hit: SearchHit, plan: SearchPlan, useSavedMatches: boolean): void {
  viewerTab.value = plan.mode === 'star' ? 'stars' : 'resources'
  tab.value = 'viewer'
  openHit(hit, plan, useSavedMatches)
  showResults('viewer')
}

// 恒星筛选只影响详细列表；资源总览始终显示整个星系的汇总。
function applyViewerFilter(): void {
  viewerTab.value = 'stars'
  void finder.applyRuleToCurrent()
  if (filterLoading.value) showResults('viewer')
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
  <div class="seed-page">
    <header class="seed-header">
      <div class="seed-heading">
        <h1>地图种子</h1>
        <span class="header-tag">离线本地计算</span>
        <span class="header-tag">星系查看：估算矿量</span>
        <span class="header-version type-mono">{{ ENGINE_VERSION }}</span>
      </div>
      <button type="button" class="source-link" @click="sourceOpen = true">规则参考与来源<ChevronRight :size="13" /></button>
    </header>

    <!-- ~ 搜索与查看切换 -->
    <!-- * 说明：两个搜索页分别保存草稿，共享一个搜索名额；查看详情不停止 Worker -->
    <n-tabs v-model:value="tab" class="seed-tabs" type="line">
      <n-tab v-for="mode in modes" :key="mode" :name="mode">{{ titles[mode] }}{{ active === mode ? ' · 搜索中' : '' }}</n-tab>
      <n-tab name="viewer">星系查看</n-tab>
    </n-tabs>
    <!-- ~ 整屏查询与结果 -->
    <!-- * 交互：同一条轨道上下平移，每次对齐一屏；较长内容可在屏内滚动 -->
    <div ref="viewport" class="seed-viewport" :style="slideStyle"
      @wheel="onWheel" @keydown="onKeydown" @touchstart.passive="onTouchStart" @touchend.passive="onTouchEnd">
    <SearchPanel v-for="mode in modes" v-show="tab === mode" :key="mode" :mode="mode" :search="searches[mode]"
      :showing-results="showingResults[mode]"
      :blocked="!!active && active !== mode" :viewer-busy="!canSubmitSingle" @open="viewHit" @copy="copySeedValue"
      @show-results="showResults(mode)" @show-conditions="showConditions" />
    <div v-show="tab === 'viewer'" class="seed-track" :class="{'is-results': showingResults.viewer}">
      <!-- ~ 星系查询条件 -->
      <!-- * 交互：提交种子或应用筛选后，滚动到下方查看结果 -->
      <section id="seed-conditions-viewer" class="seed-stage seed-controls" tabindex="-1"
        :inert="showingResults.viewer" aria-label="种子查询与搜索条件">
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
          @submit="viewGalaxy"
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
        <div v-if="galaxy || singleLoading" class="viewer-condition-actions">
          <n-button size="small" @click="showResults('viewer')">查看结果</n-button>
        </div>
      </section>

      <!-- ~ 星系查看结果 -->
      <!-- * 说明：独立展示查询状态、资源总览和恒星详情 -->
      <section id="seed-results-viewer" class="seed-stage seed-results seed-workspace" tabindex="-1"
        :inert="!showingResults.viewer" aria-label="星系查看结果">
        <header class="viewer-result-heading">
          <h2>星系查看结果</h2>
          <n-button size="small" @click="showConditions">返回条件</n-button>
        </header>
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
        <div v-if="filterError" class="workspace-error" role="alert">
          <AlertCircle :size="16" />
          <div class="error-copy">
            <b>无法筛选当前星系</b>
            <p>{{ filterError }}</p>
          </div>
        </div>

        <div v-if="!galaxy && singleLoading" class="workspace-state" aria-busy="true" aria-label="正在加载并生成星系">
          <n-skeleton :sharp="false" height="210px" />
          <n-skeleton :sharp="false" height="140px" />
        </div>
        <div v-else-if="!galaxy" class="workspace-state">
          <Orbit :size="32" />
          <h2>输入种子开始查看</h2>
          <p>在上方填写 1 至 8 位种子并点击“查看星系”，即可离线查看恒星、行星与估算资源。</p>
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

      </section>
    </div>
    </div>

    <footer class="seed-footer">
      <span>所有计算均在本地专用 Worker 中完成，不上传种子或参数。</span>
    </footer>

    <!-- ~ 规则参考、来源与许可 -->
    <!-- * 说明：列出本地规则的统计口径、能力范围和随包许可位置 -->
    <!-- * 交互：从页头打开；点击上游参考链接时用系统浏览器打开源码 -->
    <!-- * 依赖：随包引擎版本、规则参考提交与 BrowserOpenURL -->
    <!-- * 边界：参考提交仅用于对照；查看说明和扫描均在本地进行 -->
    <n-modal v-model:show="sourceOpen" preset="card" title="地图种子规则参考与来源" class="seed-source-modal" style="width: min(560px, calc(100vw - 32px))">
      <dl class="source-properties">
        <dt>算法包</dt><dd>DSP-Seed-Finder 预构建 WebAssembly 批次</dd>
        <dt>引擎版本</dt><dd class="type-mono">{{ ENGINE_VERSION }}</dd>
        <dt>协议 / 规则</dt><dd class="type-mono">{{ PROTOCOL_VERSION }} / {{ RULE_VERSION }}</dd>
        <dt>统计层级</dt><dd>找恒星逐个恒星系判断；找星系按组统计命中的恒星系。同一恒星可计入多个组，同组的行星条件也可分别由不同的行星满足。</dd>
        <dt>矿量口径</dt><dd>扫描可按恒星系估算矿量(速度快，不准确)或模拟矿量(速度慢，准确)筛选；原油按每秒产量输入。星系查看仍显示估算矿量。</dd>
        <dt>新增条件</dt><dd>支持黑雾初始／最大巢穴数、排除行星主题，以及分别比较周围恒星的数量和距离。</dd>
        <dt>上游项目</dt><dd>DoubleUTH/DSP-Seed-Finder · Apache-2.0</dd>
        <dt>规则参考</dt>
        <dd><a class="text-link" :href="upstreamRuleUrl" @click.prevent="BrowserOpenURL(upstreamRuleUrl)">查看上游规则定义（c050ff0）</a>；在扫描条件中可导入、导出规则 JSON。</dd>
        <dt>构建来源</dt><dd>由上游 c050ff0 提交与桌面扫描适配补丁构建；产物信息可查包清单。</dd>
        <dt>许可位置</dt><dd>frontend/public/licenses/dsp-seed-finder/（随应用打包的本地离线文件）</dd>
      </dl>
      <p class="source-note">扫描在本地完成，不访问外部种子服务，不读取游戏存档或修改游戏目录。</p>
    </n-modal>
  </div>
</template>

<style scoped lang="scss">
/* 工作区只裁切轨道，超出单屏的内容由各屏自行滚动。 */
:global(.app-route-scroll:has(> .seed-page)) { overflow: clip; scrollbar-gutter: auto; }
.seed-page { container: seed-finder / inline-size; display: flex; height: 100%; flex-direction: column; box-sizing: border-box; padding: 14px var(--ds-page-padding-x) var(--ds-page-padding-bottom); color: var(--ds-text-primary); }
.seed-header, .seed-tabs, .seed-footer { flex: 0 0 auto; }
.seed-tabs { background: var(--ds-bg-panel); }
.seed-viewport { flex: 1 1 0; min-height: 0; overflow: clip; }
.seed-viewport :deep(.seed-track) {
  height: 100%;
  transform: translate3d(0, 0, 0);
  transition: transform var(--seed-slide-duration) cubic-bezier(0.645, 0.045, 0.355, 1);
}
.seed-viewport :deep(.seed-track.is-results) { transform: translate3d(0, -100%, 0); }
.seed-viewport :deep(.seed-stage) {
  height: 100%;
  box-sizing: border-box;
  overflow: auto;
  overscroll-behavior: contain;
  scrollbar-gutter: stable;
  padding-block: 16px;
}
.seed-viewport :deep(.seed-stage:focus) { outline: none; }
@media (prefers-reduced-motion: reduce) {
  .seed-viewport :deep(.seed-track) { transition: none; }
}
.seed-header { display: flex; min-height: 28px; align-items: center; justify-content: space-between; gap: 12px; margin-bottom: 12px; border-bottom: 1px solid var(--ds-border-subtle); padding-bottom: 10px; }
.seed-heading { display: flex; min-width: 0; flex-wrap: wrap; align-items: center; gap: 7px; }
h1 { margin: 0; font-size: 19px; font-weight: 700; line-height: 1.3; }
.header-tag { border: 1px solid var(--ds-border-subtle); border-radius: 2px; padding: 0 5px; color: var(--ds-text-muted); font-size: 10px; line-height: 1.6; }
.header-version { color: var(--ds-text-muted); font-size: 10px; }
.source-link { display: inline-flex; flex: 0 0 auto; align-items: center; gap: 3px; border: 0; padding: 0; background: transparent; color: var(--ds-text-muted); font-size: 12px; cursor: pointer; }
.source-link:hover { color: var(--ds-text-primary); }
.source-link:focus-visible, .text-link:focus-visible { outline: 2px solid var(--ds-focus-ring); outline-offset: 2px; }
.seed-page :deep(.seed-results) { border-top: 1px solid var(--ds-border-default); }
.seed-controls { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); align-content: start; align-items: start; gap: 16px 22px; }
.viewer-condition-actions { grid-column: 1 / -1; justify-self: end; }
.seed-workspace { display: flex; min-width: 0; flex-direction: column; gap: 14px; }
.viewer-result-heading { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 8px; }
.viewer-result-heading h2 { margin: 0; font-size: 15px; font-weight: 600; }
.viewer-toolbar { border-top: 1px solid var(--ds-border-subtle); padding-top: 10px; }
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
.viewer-grid {
  display: grid;
  min-height: 160px;
  flex: 1 1 0;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  grid-template-rows: minmax(0, 1fr);
  gap: 16px;
  transition: opacity 120ms;
}
.viewer-loading { opacity: 0.62; }
.seed-footer { margin-top: 24px; border-top: 1px solid var(--ds-border-subtle); padding-top: 14px; color: var(--ds-text-muted); font-size: 12px; }
.source-properties { display: grid; grid-template-columns: 82px minmax(0, 1fr); gap: 9px 12px; margin: 0 0 16px; font-size: 12px; line-height: 1.6; }
.source-properties dt { color: var(--ds-text-secondary); }
.source-properties dd { margin: 0; color: var(--ds-text-primary); overflow-wrap: anywhere; }
.source-note { margin: 0; color: var(--ds-text-secondary); font-size: 12px; line-height: 1.8; }
.type-mono { font-family: var(--ds-font-mono); }
/* 按应用视口宽度切换三列，不受侧栏宽度或结果区内边距影响。 */
@media (max-width: 720px) {
  .viewer-grid { flex: 0 0 auto; grid-template-columns: minmax(0, 1fr); grid-template-rows: auto; }
  .viewer-grid :deep(.star-panel) { max-height: 45dvh; }
}
@container seed-finder (max-width: 620px) { .seed-controls { grid-template-columns: 1fr; } }
</style>

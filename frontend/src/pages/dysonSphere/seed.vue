<script setup lang="ts">
import {AlertCircle} from '@lucide/vue'
import {computed, ref, watch} from 'vue'
import {BrowserOpenURL} from '../../../wailsjs/runtime/runtime'
import BridgeToolbar from '../../components/dysonSphere/seed/bridge-toolbar.vue'
import GalaxyStarmap from '../../components/dysonSphere/seed/galaxy-starmap.vue'
import HitRibbon from '../../components/dysonSphere/seed/hit-ribbon.vue'
import ScannerRail from '../../components/dysonSphere/seed/scanner-rail.vue'
import StarInspector from '../../components/dysonSphere/seed/star-inspector.vue'
import {useSeedGalaxy, type SeedParamDraft} from '../../composables/dysonSphere/useSeedGalaxy'
import {useSeedScanner, type Mode} from '../../composables/dysonSphere/useSeedScanner'
import {useSeedViewport} from '../../composables/dysonSphere/useSeedViewport'
import {usePageAnimations} from '../../composables/usePageAnimations'
import {useThemeMode} from '../../composables/useThemeMode'
import {describeStarType, formatDecimal} from '../../services/dysonSphere/seed-presentation'

definePage({meta: {layout: 'main', title: '地图种子', keepAlive: true, fullBleed: true, pageTransition: 'fade'}})

// =============== 星图与扫描面板协调 ===============
// 说明：界面草稿可同步生成参数，扫描与检验均使用后端确认的独立快照。
const {isDarkMode} = useThemeMode()
const {pageAnimationsEnabled} = usePageAnimations()
const reducedMotion = computed(() => !pageAnimationsEnabled.value)
const finder = useSeedGalaxy()
const {meta, resourceMode} = finder
const activeMode = ref<Mode | null>(null)
const searchMode = ref<Mode>('star')
const searches = {
  star: useSeedScanner('star', activeMode, meta),
  galaxy: useSeedScanner('galaxy', activeMode, meta),
}
const activeSearch = computed(() => searches[searchMode.value])
const anyScanning = computed(() => activeMode.value !== null)
const paramsLocked = computed(() => activeSearch.value.running.value || activeSearch.value.saving.value)
const scanProgress = computed(() => {
  const profile = activeSearch.value.current.value
  return profile?.totalCount ? profile.nextPosition / profile.totalCount : 0
})
const {
    railTab, leftOpen, rightOpen, showLinks, showLabels, highlightOnly, sourceOpen, inspectedStarIndex,
    inspectorTarget, hoverInfo, starmapRef, scannerRailRef, starmapInsets, canHighlightOnly, handleQuickFilterStar,
    handleStarmapSelectStar, handleCatalogSelectStar, handleSelectPlanetFromStarmap, handleSelectPlanetFromInspector,
    handleInspectSystem, handleEnterSystem, handleExitSystem, handleFocusStar, handleResetCamera, handleToggleVein, handleOpenHit
} = useSeedViewport(finder, computed(() => !!activeSearch.value.current.value))

const upstreamRuleUrl = 'https://github.com/DoubleUTH/dsp-seed-finder/blob/c050ff02ac59923ae318e04c613c98ecf92ee9f8/src/transform_rules.rs'

const {
  seedText,
  paramDraft,
  onlyMatched,
  highlightedVein,
  galaxy,
  filterSource,
  singleError,
  filterError,
  singleLoading,
  filterLoading,
  draftStale,
  filterApplied,
  filterIndexSet,
  resourceHighlightSet,
  visibleStars,
  selectedStar,
  selectedPlanet,
  canSubmitSingle,
  canApplyRule,
  setParam,
  syncParamDraft,
  randomizesSeed,
  copyCurrentSeed,
  copySeedValue,
  submitGalaxy,
  applyRuleToCurrent,
  clearAppliedFilter,
} = finder

watch(() => activeSearch.value.params.value, params => syncParamDraft(params))
// 初次读取历史档案可能晚于星图回包，仅在首次恢复时按已选档案的倍率校正显示。
let initialProfileSettled = false
watch([searches.star.ready, singleLoading], ([ready, loading]) => {
  if (!ready || loading || initialProfileSettled) return
  initialProfileSettled = true
  if (searchMode.value === 'star' && searches.star.current.value && galaxy.value && draftStale.value
    && seedText.value === '00000001') void submitGalaxy()
})
// =============== 参数与表单联动 ===============
function handleUpdateParam(key: keyof SeedParamDraft, value: number): void {
  setParam(key, value)
  if (!searches.star.running.value) searches.star.params.value[key] = value
  if (!searches.galaxy.running.value) searches.galaxy.params.value[key] = value
}

function handleSwitchSearchMode(nextMode: Mode): void {
  searchMode.value = nextMode
  syncParamDraft(searches[nextMode].params.value)
}

function handleRandomSeed(): void {
  randomizesSeed(true)
}

function handlePreviewRule(): void {
  const draft = searches.star.conditionGroups.value[0]?.[0]?.draft
  if (!draft) return
  void applyRuleToCurrent(draft)
}

</script>

<template>
  <!-- ~ 地图种子星穹观测台 -->
  <!-- * 说明：全幅三维戴森球星图作为中心舞台，叠加顶部星桥指令栏、左侧寻种/星表/矿脉抽屉、右侧 DSP 风格天体台账与底部命中浮带 -->
  <!-- * 交互：可旋转缩放三维星团、点击展开三扇区轮盘、推镜进入三维行星轨道、随时启停原生多核扫描并即时预览命中种子 -->
  <!-- * 依赖：GalaxyStarmap、BridgeToolbar、ScannerRail、StarInspector、HitRibbon、useSeedGalaxy、useSeedScanner -->
  <!-- * 边界：全离线本地计算，不读写游戏存档；后台扫描独立于 WebGL 渲染循环 -->
  <div class="seed-observatory">
    <!-- 全幅三维戴森球星图舞台 -->
    <GalaxyStarmap
      ref="starmapRef"
      :galaxy="galaxy"
      :selected-star-index="selectedStar?.index ?? null"
      :selected-planet-index="selectedPlanet?.index ?? null"
      :inspected-star-index="inspectedStarIndex"
      :matched-set="filterIndexSet"
      :resource-highlight-set="resourceHighlightSet"
      :highlight-only="highlightOnly"
      :show-links="showLinks"
      :show-labels="showLabels"
      :scanning="anyScanning"
      :loading="singleLoading"
      :theme="isDarkMode ? 'dark' : 'light'"
      :reduced-motion="reducedMotion"
      :insets="starmapInsets"
      @select-star="handleStarmapSelectStar"
      @select-planet="handleSelectPlanetFromStarmap"
      @inspect-system="handleInspectSystem"
      @hover-star="hoverInfo = $event"
      @toggle-labels="showLabels = !showLabels"
      @toggle-links="showLinks = !showLinks"
    />

    <!-- 悬停恒星轻量浮签（紧随屏幕像素位置，不拦截指针） -->
    <div
      v-if="hoverInfo && inspectedStarIndex === null"
      class="hover-callout"
      :style="{left: `${hoverInfo.x + 14}px`, top: `${hoverInfo.y - 12}px`}"
      aria-hidden="true"
    >
      <div class="hc-name">
        <strong>{{ hoverInfo.star.name }}</strong>
        <span v-if="hoverInfo.matched" class="hc-hit">命中</span>
      </div>
      <div class="hc-meta type-mono">
        {{ describeStarType(hoverInfo.star.type, hoverInfo.star.spectr) }} · {{ hoverInfo.star.luminosity.toFixed(2) }} L☉ · {{ formatDecimal(hoverInfo.distanceToBirth, 1) }} ly
      </div>
    </div>

    <!-- 顶部星桥指令栏 -->
    <div class="hud-top">
      <BridgeToolbar
        :meta="meta"
        :seed-text="seedText"
        :params="paramDraft"
        :galaxy="galaxy"
        :params-locked="paramsLocked"
        :loading="singleLoading"
        :stale="draftStale"
        :show-links="showLinks"
        :show-labels="showLabels"
        :highlight-only="highlightOnly"
        :can-highlight-only="canHighlightOnly"
        :left-open="leftOpen"
        :right-open="rightOpen"
        @update:seed-text="seedText = $event"
        @update:param="handleUpdateParam"
        @submit="submitGalaxy"
        @random="handleRandomSeed"
        @copy="copyCurrentSeed"
        @quick-filter-star="handleQuickFilterStar"
        @toggle-links="showLinks = !showLinks"
        @toggle-labels="showLabels = !showLabels"
        @toggle-highlight-only="highlightOnly = !highlightOnly"
        @reset-camera="handleResetCamera"
        @toggle-left="leftOpen = !leftOpen"
        @toggle-right="rightOpen = !rightOpen"
        @open-source="sourceOpen = true"
      />
    </div>

    <!-- 中央悬浮工作区（左右抽屉 + 底部命中浮带，空白区域指针直通星图） -->
    <div class="hud-stage" :class="{'has-ribbon': activeSearch.current.value}">
      <div class="hud-left-slot">
        <Transition name="hud-left">
          <ScannerRail
            ref="scannerRailRef"
            v-show="leftOpen"
            :active-tab="railTab"
            :mode="searchMode"
            :search="activeSearch"
            :meta="meta"
            :resource-mode="resourceMode"
            :blocked="!!activeMode && activeMode !== searchMode"
            :galaxy="galaxy"
            :stars="visibleStars"
            :selected-star-index="selectedStar?.index ?? null"
            :matched-set="filterIndexSet"
            :filter-applied="filterApplied"
            :filter-source="filterSource"
            :only-matched="onlyMatched"
            :highlighted-vein="highlightedVein"
            :single-loading="singleLoading"
            :filter-loading="filterLoading"
            :can-apply-rule="canApplyRule"
            :dark="isDarkMode"
            @update:active-tab="railTab = $event"
            @update:mode="handleSwitchSearchMode"
            @update:only-matched="onlyMatched = $event"
            @select-star="handleCatalogSelectStar"
            @toggle-vein="handleToggleVein"
            @preview-rule="handlePreviewRule"
            @clear-filter="clearAppliedFilter"
            @close="leftOpen = false"
          />
        </Transition>
      </div>

      <div class="hud-center-slot">
        <!-- 错误反馈条 -->
        <div v-if="singleError || filterError" class="floating-error" role="alert">
          <AlertCircle :size="14" />
          <span>{{ singleError || filterError }}</span>
          <n-button v-if="singleError" size="tiny" :disabled="!canSubmitSingle" @click="submitGalaxy">重试</n-button>
        </div>

        <div class="hud-center-spacer" />

        <!-- 实时命中种子流 -->
        <div class="hud-bottom-dock">
          <HitRibbon
            :profile="activeSearch.current.value"
            :rows="activeSearch.rows.value"
            :page="activeSearch.page.value"
            :page-size="meta?.pageSize ?? 1"
            :running="activeSearch.running.value"
            :done="Boolean(activeSearch.done.value)"
            :is-legacy="activeSearch.isLegacyProfile.value"
            :active-seed="galaxy?.seed ?? null"
            :viewer-busy="!canSubmitSingle"
            :exporting="activeSearch.saving.value"
            :galaxy-mode="searchMode === 'galaxy'"
            :progress="scanProgress"
            @open="handleOpenHit"
            @copy="copySeedValue"
            @update:page="activeSearch.page.value = $event"
            @export="activeSearch.exportHits()"
          />
        </div>
      </div>

      <div class="hud-right-slot">
        <Transition name="hud-right">
          <StarInspector
            v-show="rightOpen"
            :star="selectedStar"
            v-model:resource-mode="resourceMode"
            :planet="selectedPlanet"
            :focus-target="inspectorTarget"
            :in-system-view="inspectedStarIndex !== null"
            :matched="Boolean(selectedStar && filterApplied && filterIndexSet.has(selectedStar.index))"
            :highlighted-vein="highlightedVein"
            :dark="isDarkMode"
            @select-planet="handleSelectPlanetFromInspector"
            @update:focus-target="inspectorTarget = $event"
            @focus-star="handleFocusStar"
            @enter-system="handleEnterSystem"
            @exit-system="handleExitSystem"
            @toggle-vein="handleToggleVein"
            @close="rightOpen = false"
          />
        </Transition>
      </div>
    </div>

    <!-- ~ 规则参考、来源与许可弹窗 -->
    <n-modal
      v-model:show="sourceOpen"
      preset="card"
      title="地图种子规则参考与来源"
      style="width: min(560px, calc(100vw - 32px))"
    >
      <dl class="source-properties">
        <dt>算法包</dt><dd>Go 原生多核引擎</dd>
        <dt>引擎版本</dt><dd class="type-mono">{{ meta?.engineVersion }}</dd>
        <dt>协议 / 规则</dt><dd class="type-mono">{{ meta?.protocolVersion }} / {{ meta?.ruleVersion }}</dd>
        <dt>统计层级</dt><dd>找恒星逐个恒星系判断；找星系按组统计命中的恒星系。同一恒星可计入多个组，同组的行星条件也可分别由不同的行星满足。</dd>
        <dt>矿量口径</dt><dd>默认显示精确模拟储量、矿群和节点数，采用 int64 防止大储量溢出。可切换估算均值。原油按每秒产量输入。选中恒星后按需计算行星适建区域。</dd>
        <dt>新增条件</dt><dd>支持黑雾初始／最大巢穴数、排除行星主题，以及分别比较周围恒星的数量和距离。</dd>
        <dt>上游项目</dt><dd>DoubleUTH/dsp-seed-finder · Apache-2.0</dd>
        <dt>规则参考</dt>
        <dd>
          <a class="text-link" :href="upstreamRuleUrl" @click.prevent="BrowserOpenURL(upstreamRuleUrl)">
            查看上游规则定义（c050ff0）
          </a>
          ；在寻种条件区可导入、导出规则 JSON。
        </dd>
        <dt>构建来源</dt><dd>基于上游 c050ff0 移植为纯 Go，档案、种子表和命中进度保存在本机 SQLite。</dd>
        <dt>许可位置</dt><dd class="type-mono">frontend/public/licenses/dsp-seed-finder/</dd>
      </dl>
      <p class="source-note">星系和规则均由本机 Go 引擎计算，不访问外部种子服务，不读取游戏存档或修改游戏目录。</p>
    </n-modal>
  </div>
</template>

<style scoped lang="scss">
.seed-observatory {
  position: relative;
  isolation: isolate;
  container-type: inline-size;
  display: flex;
  flex-direction: column;
  width: 100%;
  height: 100%;
  overflow: hidden;
  color: var(--ds-text-primary);
}

.hud-top {
  position: relative;
  z-index: 20;
  flex: 0 0 auto;
}

.hud-stage {
  position: relative;
  z-index: 10;
  display: flex;
  flex: 1 1 0;
  min-height: 0;
  justify-content: space-between;
  gap: 12px;
  padding: 10px 12px 12px;
  pointer-events: none;
}

.hud-left-slot,
.hud-right-slot {
  display: flex;
  flex-direction: column;
  justify-content: flex-start;
  height: 100%;
  min-height: 0;
  flex: 0 0 auto;
  pointer-events: none;
}

.hud-left-slot > * {
  pointer-events: auto;
}

.hud-center-slot {
  display: flex;
  min-width: 0;
  flex: 1 1 0;
  flex-direction: column;
  align-items: center;
  justify-content: space-between;
  pointer-events: none;
}

.hud-center-spacer {
  flex: 1;
}

.hud-bottom-dock {
  display: flex;
  justify-content: center;
  width: 100%;
  pointer-events: auto;
}

.floating-error {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  max-width: 520px;
  padding: 6px 10px;
  border: 1px solid var(--ds-error-border);
  border-radius: 4px;
  background: color-mix(in srgb, var(--ds-bg-panel-elevated) 92%, var(--ds-error-bg));
  color: var(--ds-error);
  font-size: 12px;
  pointer-events: auto;
}

.hover-callout {
  position: absolute;
  z-index: 15;
  padding: 5px 8px;
  border: 1px solid var(--ds-border-default);
  border-radius: 3px;
  background: color-mix(in srgb, var(--ds-bg-panel-elevated) 96%, transparent);
  pointer-events: none;
  white-space: nowrap;
  opacity: 1;
  transform: translateY(0) scale(1);
  transition:
    opacity 120ms cubic-bezier(0.23, 1, 0.32, 1),
    transform 120ms cubic-bezier(0.23, 1, 0.32, 1);

  @starting-style {
    opacity: 0;
    transform: translateY(3px) scale(0.98);
  }
}

/* 左右悬浮仪进出场（不对称时序：进入 210ms 阻尼到位，收起 150ms 利落退场） */
.hud-left-enter-active,
.hud-right-enter-active {
  transition:
    opacity 210ms cubic-bezier(0.23, 1, 0.32, 1),
    transform 210ms cubic-bezier(0.23, 1, 0.32, 1);
}

.hud-left-leave-active,
.hud-right-leave-active {
  transition:
    opacity 150ms cubic-bezier(0.23, 1, 0.32, 1),
    transform 150ms cubic-bezier(0.23, 1, 0.32, 1);
}

.hud-left-enter-from,
.hud-left-leave-to {
  opacity: 0;
  transform: translateX(-14px) scale(0.985);
}

.hud-right-enter-from,
.hud-right-leave-to {
  opacity: 0;
  transform: translateX(14px) scale(0.985);
}

.ds-page-animations-off {
  .hover-callout,
  .hud-left-enter-active,
  .hud-left-leave-active,
  .hud-right-enter-active,
  .hud-right-leave-active {
    transition: none;
  }
}

@media (prefers-reduced-motion: reduce) {
  .hover-callout {
    transition: opacity 110ms ease;
    @starting-style {
      opacity: 0;
      transform: none;
    }
  }
  .hud-left-enter-from,
  .hud-left-leave-to,
  .hud-right-enter-from,
  .hud-right-leave-to {
    transform: none;
  }
}

.hc-name {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 12px;

  strong {
    font-weight: 700;
  }
}

.hc-hit {
  padding: 0 4px;
  border: 1px solid var(--ds-success-border);
  border-radius: 2px;
  background: var(--ds-success-bg);
  color: var(--ds-success);
  font-size: 9.5px;
}

.hc-meta {
  margin-top: 2px;
  color: var(--ds-text-secondary);
  font-size: 10.5px;
}

.source-properties {
  display: grid;
  grid-template-columns: 82px minmax(0, 1fr);
  gap: 9px 12px;
  margin: 0 0 16px;
  font-size: 12px;
  line-height: 1.6;

  dt {
    color: var(--ds-text-secondary);
  }

  dd {
    margin: 0;
    color: var(--ds-text-primary);
    overflow-wrap: anywhere;
  }
}

.source-note {
  margin: 0;
  color: var(--ds-text-secondary);
  font-size: 12px;
  line-height: 1.7;
}

.text-link {
  color: var(--ds-brand);
  text-decoration: none;

  &:hover {
    text-decoration: underline;
  }
}

/* 两侧抽屉同时展开时，把命中流放到独立行，避免窄窗口下分页和导出按钮被裁掉。 */
@container (max-width: 1120px) {
  .hud-stage.has-ribbon {
    display: grid;
    grid-template-columns: auto minmax(0, 1fr) auto;
    grid-template-rows: minmax(0, 1fr) auto;

    .hud-left-slot { grid-area: 1 / 1; }
    .hud-right-slot { grid-area: 1 / 3; }
    .hud-center-slot { display: contents; }
    .hud-center-spacer { display: none; }
    .hud-bottom-dock { grid-area: 2 / 1 / 3 / -1; }
    .floating-error {
      position: absolute;
      top: 10px;
      left: 50%;
      transform: translateX(-50%);
      z-index: 1;
    }
  }
}

@media (max-width: 1080px) {
  .hud-stage {
    padding: 8px;
  }
}
</style>

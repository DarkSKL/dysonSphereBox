// 文件职责：协调抽屉、安全区、星表、星图轮盘与检验器的交互。
// 使用：观测台持有一份视口状态。边界：不承担数据生成、扫描控制和持久化。
import {computed, onDeactivated, ref, watch, type Ref} from 'vue'
import type {StarmapExpose, StarmapHoverInfo, StarmapInsets} from '../../components/dysonSphere/seed/starmap/types'
import type {RailTab} from '../../components/dysonSphere/seed/scanner-rail.vue'
import type {SearchHit, SearchPlan, VeinType} from '../../types/seed'
import type {useSeedGalaxy} from './useSeedGalaxy'

export function useSeedViewport(finder: ReturnType<typeof useSeedGalaxy>, hasRibbon: Ref<boolean>) {
  const {galaxy, filterApplied, highlightedVein, selectedStar, selectStar, selectPlanet, toggleHighlightedVein, openHit} = finder
  const railTab = ref<RailTab>('scanner')
  const leftOpen = ref(true)
  const rightOpen = ref(true)
  const showLinks = ref(true)
  const showLabels = ref(true)
  const highlightOnly = ref(false)
  const sourceOpen = ref(false)

  const inspectedStarIndex = ref<number | null>(null)
  const inspectorTarget = ref<'star' | 'planet'>('star')
  const hoverInfo = ref<StarmapHoverInfo | null>(null)
  const starmapRef = ref<StarmapExpose | null>(null)
  const scannerRailRef = ref<{applyStarFilter: (keyword: string) => void} | null>(null)

  const canHighlightOnly = computed(() => filterApplied.value || highlightedVein.value !== null)
  function handleQuickFilterStar(keyword: string): void {
    leftOpen.value = true
    railTab.value = 'stars'
    scannerRailRef.value?.applyStarFilter(keyword)
  }

  // 切换种子生成新星系时自动退出单恒星特写，展示新星团全景。
  watch(galaxy, () => {
    inspectedStarIndex.value = null
    inspectorTarget.value = 'star'
    hoverInfo.value = null
  })

  watch(canHighlightOnly, (allowed) => {
    if (!allowed) highlightOnly.value = false
  })

  // 在右侧与左侧面板展开/收起时动态更新三维星图安全区，保证星团始终居中在可视舞台中央。
  const starmapInsets = computed<StarmapInsets>(() => ({
    left: leftOpen.value ? 328 : 14,
    right: rightOpen.value ? 388 : 14,
    top: 58,
    bottom: hasRibbon.value ? 94 : 18,
  }))

  onDeactivated(() => {
    sourceOpen.value = false
    hoverInfo.value = null
  })

  // =============== 星图、星表与检验器联动 ===============
  // 星图单击选中恒星：保持三扇区轮盘展开，不主动调用 focusStar。
  function handleStarmapSelectStar(index: number): void {
    selectStar(index)
    inspectorTarget.value = 'star'
    rightOpen.value = true
  }

  // 左侧星表点击恒星：联动推镜聚焦该恒星。
  function handleCatalogSelectStar(index: number): void {
    selectStar(index)
    inspectorTarget.value = 'star'
    rightOpen.value = true
    if (inspectedStarIndex.value !== null && inspectedStarIndex.value !== index) {
      inspectedStarIndex.value = null
    }
    starmapRef.value?.focusStar(index)
  }

  function handleSelectPlanetFromStarmap(starIndex: number, planetIndex: number): void {
    if (selectedStar.value?.index !== starIndex) selectStar(starIndex)
    selectPlanet(planetIndex)
    inspectorTarget.value = 'planet'
    rightOpen.value = true
  }

  function handleSelectPlanetFromInspector(planetIndex: number): void {
    selectPlanet(planetIndex)
    inspectorTarget.value = 'planet'
    const starIdx = selectedStar.value?.index
    if (inspectedStarIndex.value !== null && starIdx !== undefined && inspectedStarIndex.value === starIdx) {
      starmapRef.value?.focusPlanet?.(starIdx, planetIndex)
    }
  }

  function handleInspectSystem(starIndex: number | null): void {
    inspectedStarIndex.value = starIndex
    if (starIndex !== null) {
      if (selectedStar.value?.index !== starIndex) selectStar(starIndex)
      rightOpen.value = true
    }
  }

  function handleEnterSystem(starIndex: number): void {
    if (selectedStar.value?.index !== starIndex) selectStar(starIndex)
    inspectedStarIndex.value = starIndex
    starmapRef.value?.enterSystemView?.(starIndex)
  }

  function handleExitSystem(): void {
    inspectedStarIndex.value = null
    inspectorTarget.value = 'star'
    starmapRef.value?.exitSystemView?.()
  }

  function handleFocusStar(index: number): void {
    if (inspectedStarIndex.value !== null && inspectedStarIndex.value !== index) {
      inspectedStarIndex.value = null
    }
    starmapRef.value?.focusStar(index)
  }

  function handleResetCamera(): void {
    inspectedStarIndex.value = null
    inspectorTarget.value = 'star'
    starmapRef.value?.resetView()
  }

  function handleToggleVein(vein: VeinType | null): void {
    toggleHighlightedVein(vein)
    if (highlightedVein.value) {
      inspectedStarIndex.value = null
    }
  }

  function handleOpenHit(hit: SearchHit, plan: SearchPlan, useSavedMatches: boolean): void {
    openHit(hit, plan, useSavedMatches)
    inspectedStarIndex.value = null
    inspectorTarget.value = 'star'
    rightOpen.value = true
  }

  return {railTab, leftOpen, rightOpen, showLinks, showLabels, highlightOnly, sourceOpen, inspectedStarIndex,
    inspectorTarget, hoverInfo, starmapRef, scannerRailRef, starmapInsets, canHighlightOnly, handleQuickFilterStar,
    handleStarmapSelectStar, handleCatalogSelectStar, handleSelectPlanetFromStarmap, handleSelectPlanetFromInspector,
    handleInspectSystem, handleEnterSystem, handleExitSystem, handleFocusStar, handleResetCamera, handleToggleVein, handleOpenHit}
}

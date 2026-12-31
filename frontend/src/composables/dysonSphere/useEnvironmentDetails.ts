import {useMessage} from 'naive-ui'
import {computed, ref, watch} from 'vue'
import type {contract, environment} from '../../../wailsjs/go/models'
import type {useEnvironmentState} from './useEnvironmentState'
import type {useInstalledModState} from './useInstalledModState'

type DetailState = Pick<ReturnType<typeof useEnvironmentState>,
  | 'selectedModDetail' | 'checkSelectedModDependencies' | 'closeModDetail'
  | 'selectedBlueprintDetail' | 'loadingBlueprintItem' | 'isLoadingBlueprintDetail' | 'closeBlueprintDetail'>

// =============== 资源详情展示 ===============
// 说明：复用资源和已安装包的选中状态，仅保留退场时的展示快照和当前依赖检查序号。
// 边界：关闭动作仍由原状态处理，不在此更改资源或执行安装、卸载。
export function useEnvironmentDetails(
  env: DetailState,
  installed: Pick<ReturnType<typeof useInstalledModState>, 'selectedInstalledPackage' | 'updateTasks' | 'closeInstalledPackage'>,
) {
  const message = useMessage()
  const {selectedModDetail, selectedBlueprintDetail, loadingBlueprintItem, isLoadingBlueprintDetail} = env
  const {selectedInstalledPackage, updateTasks} = installed

  const extractModRawDeps = (detail: environment.EnvironmentModDetail | null): string[] => {
    if (!detail) return []
    const fromPkg = (detail.modPackage?.dependencies ?? []).map((item) => item.trim()).filter(Boolean)
    if (fromPkg.length > 0) return fromPkg
    return (detail.dependencies ?? [])
      .map((dep) => (dep.version ? `${dep.name}-${dep.version}` : dep.name).trim())
      .filter(Boolean)
  }

  // =============== 详情弹窗退场快照 ===============
  // 说明：关闭弹窗时 selectedModDetail / selectedInstalledPackage 会立刻置空以驱动 v-model:show 为 false；
  //       内容渲染改由快照 ref 承接，直至 n-modal 触发 @after-leave 后再清空，避免退场动画中内容瞬间消失导致弹窗缩扁跳动。
  const renderedModDetail = ref<environment.EnvironmentModDetail | null>(null)
  const renderedInstalledPackage = ref<contract.InstalledPackageSummary | null>(null)

  const detailModRawDeps = computed<string[]>(() => extractModRawDeps(renderedModDetail.value))

  const modDetailDepReport = ref<environment.ModDependencyReport | null>(null)
  const modDetailDepLoading = ref(false)
  const modManifestExpanded = ref(false)
  const modManifestCopied = ref(false)
  let modManifestCopyTimer: number | undefined
  let modDetailDepSeq = 0

  const clearManifestCopyTimer = (): void => {
    if (modManifestCopyTimer !== undefined) window.clearTimeout(modManifestCopyTimer)
  }

  const copyModManifest = async (): Promise<void> => {
    const content = renderedModDetail.value?.rawManifest || '{}'
    try {
      await navigator.clipboard.writeText(content)
      modManifestCopied.value = true
      clearManifestCopyTimer()
      modManifestCopyTimer = window.setTimeout(() => {
        modManifestCopied.value = false
      }, 1800)
    } catch {
      message.error('复制 Manifest 失败')
    }
  }

  watch(selectedModDetail, (detail) => {
    modDetailDepSeq += 1
    if (!detail) {
      modDetailDepLoading.value = false
      return
    }
    const switched = renderedModDetail.value?.id !== detail.id
    renderedModDetail.value = detail
    if (switched) {
      modManifestExpanded.value = false
      modManifestCopied.value = false
    }
    const required = detail.modPackage?.bepinexRequired?.trim() || ''
    const deps = detailModRawDeps.value
    if (!required && deps.length === 0) {
      modDetailDepReport.value = null
      modDetailDepLoading.value = false
      return
    }
    const seq = modDetailDepSeq
    modDetailDepLoading.value = true
    modDetailDepReport.value = null
    void env.checkSelectedModDependencies(required, deps)
      .then((report) => {
        if (seq !== modDetailDepSeq) return
        modDetailDepReport.value = report
      })
      .catch(() => {
        if (seq !== modDetailDepSeq) return
        modDetailDepReport.value = null
      })
      .finally(() => {
        if (seq === modDetailDepSeq) {
          modDetailDepLoading.value = false
        }
      })
  }, {immediate: true, flush: 'sync'})

  watch(selectedInstalledPackage, (pack) => {
    if (pack) {
      renderedInstalledPackage.value = pack
    }
  }, {immediate: true, flush: 'sync'})

  const renderedPackageUpdateTask = computed(() => (
    renderedInstalledPackage.value ? updateTasks[renderedInstalledPackage.value.packageKey] ?? null : null
  ))

  // =============== 详情关闭与退场 ===============
  // 在退场结束时再次判断显隐，避免旧弹窗的回调清空刚刚打开的资源。
  const modDetailVisible = computed({
    get: () => selectedModDetail.value !== null,
    set: (visible: boolean) => {
      if (!visible) {
        env.closeModDetail()
      }
    },
  })

  const handleModDetailAfterLeave = (): void => {
    if (!modDetailVisible.value) {
      renderedModDetail.value = null
      modDetailDepReport.value = null
      modDetailDepLoading.value = false
      modManifestExpanded.value = false
      modManifestCopied.value = false
    }
  }

  const packDetailVisible = computed({
    get: () => selectedInstalledPackage.value !== null,
    set: (visible: boolean) => {
      if (!visible) {
        installed.closeInstalledPackage()
      }
    },
  })

  const handlePackDetailAfterLeave = (): void => {
    if (!packDetailVisible.value) {
      renderedInstalledPackage.value = null
    }
  }

  // =============== 蓝图详情分流 ===============
  // 工厂报告首次打开后保留挂载，戴森球蓝图抽屉由页面活跃状态控制。加载阶段也按列表中的类型决定视图。
  const blueprintReportMounted = ref(false)
  const isSphereBlueprintDetail = computed(
    () => selectedBlueprintDetail.value?.kind === 'sphere'
      || (isLoadingBlueprintDetail.value && loadingBlueprintItem.value?.blueprintKind === 'sphere'),
  )

  const blueprintDetailVisible = computed(() => selectedBlueprintDetail.value !== null || isLoadingBlueprintDetail.value)
  const blueprintVisibility = (sphere: boolean) => computed({
    get: () => isSphereBlueprintDetail.value === sphere && blueprintDetailVisible.value,
    set: (visible: boolean) => {
      if (!visible) env.closeBlueprintDetail()
    },
  })
  const sphereBlueprintDetailVisible = blueprintVisibility(true)
  const factoryBlueprintReportVisible = blueprintVisibility(false)

  watch(factoryBlueprintReportVisible, visible => {
    if (visible) blueprintReportMounted.value = true
  })

  const factoryBlueprintReportCode = computed(() => {
    const detail = selectedBlueprintDetail.value
    if (!detail || detail.kind === 'sphere') return ''
    return detail.previewCode || detail.code
  })

  const factoryBlueprintReportTitle = computed(
    () => selectedBlueprintDetail.value?.item.name || loadingBlueprintItem.value?.name || '工厂蓝图',
  )

  const blueprintDetailSummary = computed(() => {
    const detail = selectedBlueprintDetail.value
    if (!detail) {
      return ''
    }
    if (detail.kind === 'sphere' && detail.sphere) {
      const layers = detail.sphere.layers ?? []
      const orbits = detail.sphere.orbits ?? []
      if (layers.length > 0) {
        const nodeCount = layers.reduce((sum, layer) => sum + (layer.nodes?.length ?? 0), 0)
        const shellCount = layers.reduce((sum, layer) => sum + (layer.shells?.length ?? 0), 0)
        const orbitSuffix = orbits.length > 0 ? ` · ${orbits.length} 轨道` : ''
        return `${detail.item.name} · 戴森球 ${layers.length} 层 · ${nodeCount} 节点 · ${shellCount} 壳面${orbitSuffix}`
      }
      return `${detail.item.name} · 戴森云 ${orbits.length} 条太阳帆轨道`
    }
    return `${detail.item.name} · ${detail.parsed.summary.buildingCount} 个建筑`
  })

  return {
    renderedModDetail, detailModRawDeps, modDetailDepReport, modDetailDepLoading, modManifestExpanded, modManifestCopied,
    copyModManifest, clearManifestCopyTimer, modDetailVisible, handleModDetailAfterLeave,
    renderedInstalledPackage, renderedPackageUpdateTask, packDetailVisible, handlePackDetailAfterLeave,
    blueprintReportMounted, blueprintDetailVisible, isSphereBlueprintDetail, sphereBlueprintDetailVisible,
    factoryBlueprintReportVisible, factoryBlueprintReportCode, factoryBlueprintReportTitle, blueprintDetailSummary,
  }
}

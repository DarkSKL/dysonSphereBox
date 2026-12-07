import {computed, ref, watch} from 'vue'

type PreviewTab = 'preview' | 'algorithm' | 'analysis'

const previewTabs: {key: PreviewTab; label: string}[] = [
  {key: 'preview', label: '立体蓝图预览'},
  {key: 'algorithm', label: '平面预览（内测版）'},
  {key: 'analysis', label: '量化分析'},
]

// =============== 预览标签页 ===============
// 职责：记录当前标签和首次挂载状态。页面处理手动选择，差量转发层可在生成开始后展示平面预览。
// 边界：用户手动选择后，本轮生成不再切换标签；已挂载的舞台由页面控制可见性。
export const useBlueprintPreviewTabs = () => {
  const tab = ref<PreviewTab>('preview')
  const algorithmMounted = ref(false)
  const algorithmReady = ref(false)
  const analysisMounted = ref(false)
  const userSwitched = ref(false)
  const autoAlgorithmActive = computed(() => tab.value === 'algorithm' && !userSwitched.value)
  watch(tab, value => {
    if (value === 'algorithm') algorithmMounted.value = true
    if (value === 'analysis') analysisMounted.value = true
  })

  const selectTab = (key: PreviewTab): void => {
    userSwitched.value = true
    tab.value = key
  }
  const resetTabIntent = (): void => { userSwitched.value = false }
  const showAlgorithmTab = (): void => {
    if (algorithmReady.value && !userSwitched.value && tab.value === 'preview') tab.value = 'algorithm'
  }
  const showPreviewTab = (): void => {
    if (autoAlgorithmActive.value) tab.value = 'preview'
  }
  return {tab, previewTabs, algorithmMounted, algorithmReady, analysisMounted, selectTab, resetTabIntent, autoAlgorithmActive, showAlgorithmTab, showPreviewTab}
}

export type BlueprintPreviewTabs = ReturnType<typeof useBlueprintPreviewTabs>

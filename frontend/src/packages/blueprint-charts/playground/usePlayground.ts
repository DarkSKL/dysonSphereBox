import {computed, onScopeDispose, reactive, ref, shallowRef, watch} from 'vue'
import {
  analyzeBlueprint, defaultFloorplanLayers, renderFloorplan,
  type FloorplanScene, type FloorplanTheme, type RenderOptions,
} from '../src'
import {samples} from './samples'

interface BlueprintSource {code: string; label: string; sample: string}
interface Preview {canvas: HTMLCanvasElement; scene: FloorplanScene; label: string; title: string}

const errorText = (err: unknown) => err instanceof Error ? err.message : String(err)
const readInitialTheme = (): FloorplanTheme => {
  const param = new URLSearchParams(location.search).get('theme')
  return param === 'dark' ? 'dark' : 'light'
}
const initialSettings = (theme: FloorplanTheme = 'light') => ({
  title: '', theme, width: '1440', height: '', area: '', itemId: '', buildingList: true, occupancy: 'production' as FloorplanScene['occupancy'],
})

/** 协调输入、异步分析和出图。尺寸与图层变化复用已解析场景，界面仅接收最新请求的完整画布。 */
export function usePlayground() {
  const draft = ref('')
  const source = shallowRef<BlueprintSource | null>(null)
  const scene = shallowRef<FloorplanScene | null>(null)
  const preview = shallowRef<Preview | null>(null)
  const settings = reactive(initialSettings(readInitialTheme()))
  const layers = reactive({...defaultFloorplanLayers})
  const reading = ref(false), analyzing = ref(false), painting = ref(false), exporting = ref(false)
  const sourceError = ref(''), analysisError = ref(''), paintError = ref(''), exportError = ref('')
  const problem = computed(() => sourceError.value || analysisError.value || paintError.value || exportError.value)
  const busy = computed(() => reading.value || analyzing.value || painting.value)
  const canExport = computed(() => !!preview.value && !busy.value && !sourceError.value && !analysisError.value && !paintError.value)
  const dirty = computed(() => draft.value !== (source.value?.code ?? ''))
  let readJob: AbortController | undefined

  function stopReading() {
    readJob?.abort()
    readJob = undefined
    reading.value = false
  }

  function changeDraft(text: string) {
    stopReading()
    sourceError.value = ''
    draft.value = text
  }

  function applySource(text: string, label: string, sample: string) {
    const code = text.trim()
    if (!code) throw new Error('蓝图编码为空')
    if (!code.startsWith('BLUEPRINT:')) throw new Error('编码应以 BLUEPRINT: 开头，请粘贴完整蓝图。')
    if (code !== source.value?.code) settings.area = ''
    draft.value = code
    source.value = {code, label, sample}
    sourceError.value = ''
    exportError.value = ''
    const url = new URL(location.href)
    if (sample && sample !== 'matrix') url.searchParams.set('file', sample)
    else url.searchParams.delete('file')
    history.replaceState(history.state, '', url)
  }

  function applyDraft() {
    stopReading()
    try {
      const old = source.value
      if (old && old.code === draft.value.trim()) applySource(old.code, old.label, old.sample)
      else applySource(draft.value, '自定义编码', '')
    } catch (err) { sourceError.value = errorText(err) }
  }

  async function readSource(read: (signal: AbortSignal) => Promise<string>, label: string, sample = '') {
    stopReading()
    const job = new AbortController()
    readJob = job
    reading.value = true
    sourceError.value = ''
    try {
      const text = await read(job.signal)
      if (job.signal.aborted) return
      draft.value = text.trim()
      applySource(text, label, sample)
    } catch (err) {
      if (!job.signal.aborted) sourceError.value = errorText(err)
    } finally {
      if (readJob === job) { readJob = undefined; reading.value = false }
    }
  }

  function loadSample(key: string) {
    const sample = samples.find(item => item.key === key)
    if (!sample) return
    if (key === 'all' || key.startsWith('angle')) layers.directions = true
    return readSource(async signal => {
      const response = await fetch(sample.url, {signal})
      if (!response.ok) throw new Error(`无法载入示例（HTTP ${response.status}）`)
      return response.text()
    }, sample.name, sample.key)
  }

  function loadFile(file: File) {
    return readSource(async () => {
      if (file.size > 8 * 1024 * 1024) throw new Error('文件超过 8 MiB，请选择蓝图文本文件。')
      return file.text()
    }, file.name)
  }

  // =============== 分析参数 ===============
  // 编码、物品或占地口径变化时中止旧 Worker；非法输入和等待期间保留上次成功预览。
  watch([source, () => settings.occupancy, () => settings.itemId.trim()], ([input, occupancy, item], _, cleanup) => {
    scene.value = null
    analysisError.value = ''
    analyzing.value = false
    if (!input) return
    if (item && (!/^\d+$/.test(item) || !Number.isSafeInteger(Number(item)) || Number(item) < 1)) {
      analysisError.value = '高亮物品编号须为正整数，留空可自动识别。'
      return
    }
    const job = new AbortController()
    analyzing.value = true
    const timer = window.setTimeout(async () => {
      try {
        const value = await analyzeBlueprint(input.code, {occupancy, itemId: item ? Number(item) : undefined, signal: job.signal})
        if (job.signal.aborted) return
        if (!value.areas.some(area => String(area.index) === settings.area)) settings.area = ''
        scene.value = value
      } catch (err) {
        if (!job.signal.aborted) analysisError.value = errorText(err)
      } finally {
        if (!job.signal.aborted) analyzing.value = false
      }
    }, 100)
    cleanup(() => { clearTimeout(timer); job.abort() })
  })

  // =============== 主题同步 ===============
  // 说明：切换图表日夜主题时同步测试页宿主 data-theme 与地址栏参数，便于直接核对两套效果图。
  watch(() => settings.theme, theme => {
    document.documentElement.dataset.theme = theme
    const url = new URL(location.href)
    if (theme === 'dark') url.searchParams.set('theme', 'dark')
    else url.searchParams.delete('theme')
    history.replaceState(history.state, '', url)
  }, {immediate: true})

  const renderOptions = computed<RenderOptions>(() => ({
    title: settings.title.trim() || undefined,
    theme: settings.theme,
    buildingList: settings.buildingList,
    width: settings.width.trim() ? Number(settings.width) : undefined,
    height: settings.height.trim() ? Number(settings.height) : undefined,
    areaIndex: settings.area === '' ? undefined : Number(settings.area),
    layers: {...layers},
  }))

  // =============== 当前画布与导出 ===============
  watch([scene, renderOptions], ([value, options], _, cleanup) => {
    paintError.value = ''
    exportError.value = ''
    painting.value = false
    if (!value || !source.value) return
    const label = source.value.label
    let live = true
    painting.value = true
    const timer = window.setTimeout(async () => {
      try {
        const canvas = await renderFloorplan(value, options)
        if (live) preview.value = {canvas, scene: value, label, title: options.title ?? value.title}
      } catch (err) {
        if (live) paintError.value = errorText(err)
      } finally {
        if (live) painting.value = false
      }
    }, 75)
    cleanup(() => { live = false; clearTimeout(timer) })
  })

  function resetSettings() {
    const keepTheme = settings.theme
    Object.assign(settings, initialSettings(keepTheme))
    Object.assign(layers, defaultFloorplanLayers)
  }

  async function download() {
    const current = preview.value
    if (!current || !canExport.value || exporting.value) return
    exporting.value = true
    exportError.value = ''
    try {
      const blob = await new Promise<Blob | null>(resolve => current.canvas.toBlob(resolve, 'image/png'))
      if (!blob) throw new Error('PNG 编码失败')
      const link = document.createElement('a')
      link.href = URL.createObjectURL(blob)
      link.download = (current.title.replace(/[<>:"/\\|?*]/g, '_').slice(0, 96) || '蓝图俯视') + '.png'
      try { link.click() } finally { window.setTimeout(() => URL.revokeObjectURL(link.href), 1000) }
    } catch (err) { exportError.value = errorText(err) }
    finally { exporting.value = false }
  }

  onScopeDispose(stopReading)
  return {draft, source, scene, preview, settings, layers, dirty, busy, reading, analyzing, exporting, canExport,
    problem, changeDraft, applyDraft, loadSample, loadFile, resetSettings, download}
}

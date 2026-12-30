import {onBeforeUnmount, ref, shallowRef, watch, type ShallowRef} from 'vue'
import {builderRepository, createSessionRepository, type Snapshot} from '../../services/blueprint-builder-repository'
import {gameFileName} from '../../services/blueprint-sync-file'
import {useBuilderSync} from './useBuilderSync'
import {BuilderCodec} from '../../pages/services/dysonSphere/builder-codec'
import {
  copyTextWithDesktopFallback,
  enableBoxBlueprint,
  hasBoxBlueprintLibrary,
  listBoxBlueprints,
  loadBoxBlueprint,
  saveBoxBlueprint,
  type BoxBlueprintListing,
} from '../../pages/services/dysonSphere/builder-box-bridge'
import {exportGame} from '../../packages/blueprint-builder/game'
import {coverOf} from '../../packages/blueprint-builder/cover'
import {importNearby} from '../../packages/blueprint-builder/relocation'
import {makeDraft, readDraft} from '../../packages/blueprint-builder/draft'
import {projectBlob, projectText} from '../../packages/blueprint-builder/project-file'
import {copySelection} from '../../packages/blueprint-builder/placement'
import {example} from '../../packages/blueprint-builder/examples'
import {remap, type Workshop} from '../../packages/blueprint-builder/store'
import type {Interaction} from '../../packages/blueprint-builder/interaction'
import type {Design, Draft, Example} from '../../packages/blueprint-builder/types'

// =============== 蓝图建造文件工作区 ===============
// 说明：同时支持本机工程、原生游戏码与桌面端盒子蓝图库读写。
// 边界：切图前自动保护未保存改动；跨页载入外部蓝图时先严格解码校验，再按宿主确认决定备份或替换。

export type ReplaceDraftDecision = 'save-and-open' | 'discard-and-open' | 'cancel'

export interface DraftOriginMeta {
  readonly source: 'generator' | 'environment' | 'box-library'
  readonly label: string
  readonly itemId?: string
  readonly parentId?: string
  readonly name?: string
}

export interface BuilderHostHooks {
  /** 当前工程有未保存改动时，询问用户是否先保存本机版本再打开外部蓝图 */
  readonly confirmReplaceDraft?: (currentName: string, incomingName: string) => Promise<ReplaceDraftDecision>
  /** 蓝图存入盒子蓝图库后，询问是否立即启用同步到游戏蓝图目录 */
  readonly confirmEnableSavedBlueprint?: (name: string) => Promise<boolean>
  /** 跳转到盒子的「资源 → 蓝图库」页面 */
  readonly openBoxLibraryPage?: () => void
  /** 桌面端 Wails 拖放认领回调；独立网页模式省略 */
  readonly claimFileDrop?: (event: DragEvent, onFile: (file?: File, paths?: string[]) => void) => () => void
}

interface FileActions {
  message: (s: string, error?: boolean) => void
  replace: (d: Draft) => void
  editor: () => Interaction | undefined
}

interface ApplyDraftOptions {
  readonly skipBackup?: boolean
  readonly fromSyncFile?: boolean
  readonly origin?: DraftOriginMeta
}

export function useBuilderLibrary(
  work: ShallowRef<Workshop>,
  actions: FileActions,
  host?: BuilderHostHooks,
  isolated = false,
) {
  const repository = isolated ? createSessionRepository() : builderRepository
  const list = shallowRef<Snapshot[]>([])
  const busy = ref(false)
  const status = ref('')
  const code = ref('')
  const codeScope = ref<'all' | 'selection'>('all')
  const codeCount = ref(0)
  const origin = shallowRef<DraftOriginMeta | undefined>(undefined)

  // =============== 盒子蓝图库状态 ===============
  // 说明：仅在桌面端环境管理服务就绪时启用，独立预览与离线包保持隐藏。
  const boxAvailable = ref(hasBoxBlueprintLibrary())
  const boxPage = shallowRef<BoxBlueprintListing | null>(null)
  const boxLoading = ref(false)
  const boxError = ref('')
  const boxParentId = ref('')
  const boxQuery = ref('')
  const boxSaving = ref(false)
  const boxLastSaved = shallowRef<{readonly itemId?: string; readonly name: string} | null>(null)
  let boxSerial = 0

  const codec = new BuilderCodec()
  const sync = useBuilderSync(work, codec, actions.message)
  const error = (e: unknown) => actions.message(e instanceof Error ? e.message : String(e), true)
  let timer = 0,
    serial = 0,
    unversioned = false,
    latest = 0
  let writes = Promise.resolve()
  let expected: number | undefined
  const snapshot = (): Draft => {
    const camera = actions.editor()?.rig.current
    return makeDraft(work.value.design(), camera && {...camera})
  }
  const refresh = async () => {
    boxAvailable.value = hasBoxBlueprintLibrary()
    try {
      list.value = await repository.list()
    } catch (e) {
      error(e)
    }
  }
  async function persist(manual = false): Promise<void> {
    window.clearTimeout(timer)
    const w = work.value,
      revision = w.revision,
      stamp = ++serial
    const current = snapshot()
    current.updated = latest = Math.max(current.updated, latest + 1)
    // IDB 连接可异步返回。按产生快照的顺序提交，较早的自动保存不能覆盖之后的切图或手动保存。
    let recovered = false
    const pending = writes.then(async () => {
      recovered = await repository.save(current, manual, expected)
      latest = Math.max(latest, current.updated)
      expected = current.updated
    })
    writes = pending.catch(() => undefined)
    try {
      await pending
      if (manual) {
        w.saved = revision
        if (work.value === w) unversioned = false
        actions.message((isolated ? '已在当前会话保存「' : '已在本机保存工程「') + w.name + '」')
        await refresh()
      }
      if (recovered) {
        actions.message('检测到另一窗口的改动，已在本机存档保留恢复版本')
        if (!manual) await refresh()
      }
      if (stamp === serial)
        status.value =
          (isolated ? '会话暂存 ' : '已保存 ') + new Date(current.updated).toLocaleTimeString('zh-CN', {hour12: false})
    } catch (e) {
      if (stamp !== serial && !manual) return
      status.value = '存档失败，请导出工程'
      if (manual) throw e
      actions.message(status.value, true)
    }
  }
  const schedule = () => {
    status.value = '保存中'
    window.clearTimeout(timer)
    timer = window.setTimeout(() => {
      void persist()
    }, 850)
  }
  const action = async (task: () => Promise<void>) => {
    if (busy.value) return
    busy.value = true
    try {
      await task()
    } catch (e) {
      error(e)
    } finally {
      busy.value = false
    }
  }
  async function apply(draft: Draft, options?: ApplyDraftOptions): Promise<void> {
    if (!options?.skipBackup && (work.value.dirty || unversioned)) await persist(true)
    const warning = options?.fromSyncFile ? '' : await sync.finish(options?.skipBackup)
    actions.replace(draft)
    if (options?.fromSyncFile) sync.attach()
    unversioned = false
    clearCode()
    origin.value = options?.origin
    boxLastSaved.value = null
    await persist()
    if (warning) actions.message('已切换工程。上一张蓝图未写入游戏文件，请核对本机存档。' + warning, true)
    else actions.message('已打开「' + draft.name + '」')
  }
  async function resolveReplaceDecision(incomingName: string, confirmDirty: boolean): Promise<ReplaceDraftDecision> {
    if (!confirmDirty || !work.value.dirty || !host?.confirmReplaceDraft) return 'save-and-open'
    // 弹窗询问期间暂时收起加载遮罩，避免遮挡桌面宿主确认对话框。
    const wasBusy = busy.value
    busy.value = false
    try {
      return await host.confirmReplaceDraft(work.value.name || '当前工程', incomingName || '新蓝图')
    } finally {
      busy.value = wasBusy
    }
  }
  const restore = async () => {
    try {
      const draft = await repository.load()
      if (draft) {
        const rows = await repository.list()
        unversioned = !rows.some((row) => row.key !== 'autosave' && row.updated === draft.updated)
        expected = latest = draft.updated
        status.value = '上次保存 ' + new Date(draft.updated).toLocaleTimeString('zh-CN', {hour12: false})
        return draft
      }
    } catch {
      status.value = '无法读取自动存档，请手动导出工程'
    }
    return makeDraft(example(isolated ? 'new' : 'line'))
  }
  const open = (key: string) =>
    action(async () => {
      const stored = await repository.load(key)
      if (!stored) throw Error('没有找到该存档')
      await apply(stored)
    })
  const remove = (key: string) =>
    action(async () => {
      await repository.remove(key)
      await refresh()
    })
  const save = () =>
    action(async () => {
      await Promise.all([persist(true), sync.flush()])
    })
  async function openExample(key: Example) {
    const design = example(key)
    if (key !== 'sorter') return apply(makeDraft(design))
    // 竖屏把三条带放在左手边，宽屏放在下方。示例进入时即可点槽，不改变导入工程的工具或视角。
    const aspect = actions.editor()?.rig.camera.aspect ?? 1
    const portrait = aspect < 0.91
    const camera = {
      x: 0,
      y: portrait ? -0.25 : -0.67,
      elevation: 0,
      azimuth: portrait ? 251 : 348,
      pitch: 65,
      distance: Math.max(21, 16 / aspect),
    }
    await apply(makeDraft(design, camera))
    actions.editor()?.part(2013)
  }
  const create = (key: Example) => action(() => openExample(key))
  const decode = async (s: string) => {
    const text = s.trim().replace(/^"(BLUEPRINT:.*)"$/s, '$1')
    if (!text) throw Error('请粘贴游戏蓝图或选择工程文件')
    const game = text.startsWith('BLUEPRINT:')
    const draft = game
      ? makeDraft(importNearby(await codec.decode(text), actions.editor()?.rig.center))
      : readDraft(JSON.parse(text))
    return {draft, game}
  }
  const parse = async (s: string) => {
    const {draft, game} = await decode(s)
    await apply(draft)
    if (game) actions.message('已按当前视角附近的兼容纬带定位，可另存工程保留经纬度')
  }
  const openSyncFile = () =>
    action(async () => {
      const code = sync.original()
      if (!code) return
      const data = await codec.decode(code)
      const design = importNearby(data, actions.editor()?.rig.center)
      await apply(makeDraft(design), {fromSyncFile: true})
      actions.message('已打开「' + design.name + '」，下一次修改将同步到所选文件')
    })
  const importText = (s: string) => action(() => parse(s))
  const importFile = (file?: File) =>
    action(async () => {
      if (file) await parse(await projectText(file))
    })

  // =============== 跨页送入与盒子蓝图库读写 ===============
  /** 接收来自「量化与蓝图」等外部页面的蓝图编码副本，先严格校验再按需提示保护未保存改动。 */
  const openExternalCode = (
    rawCode: string,
    options?: {readonly name?: string; readonly source?: 'generator' | 'environment'; readonly confirmDirty?: boolean},
  ) =>
    action(async () => {
      const text = rawCode.trim().replace(/^"(BLUEPRINT:.*)"$/s, '$1')
      if (!text.startsWith('BLUEPRINT:')) throw Error('仅支持在蓝图建造中打开以 BLUEPRINT: 开头的地面工厂蓝图')
      const design = importNearby(await codec.decode(text), actions.editor()?.rig.center)
      if (options?.name?.trim() && (!design.name.trim() || design.name === '蓝图')) {
        design.name = options.name.trim()
      }
      const decision = await resolveReplaceDecision(design.name || options?.name || '新蓝图', !!options?.confirmDirty)
      if (decision === 'cancel') return
      const source = options?.source ?? 'generator'
      const sourceLabel = source === 'generator' ? '量化与蓝图' : '资源库'
      await apply(makeDraft(design), {
        skipBackup: decision === 'discard-and-open',
        origin: {source, label: sourceLabel, name: design.name},
      })
      actions.message(
        source === 'generator'
          ? '已从量化与蓝图载入「' + design.name + '」的独立副本，修改不影响原方案'
          : '已打开「' + design.name + '」，已按当前视角附近的兼容纬带定位',
      )
    })

  /** 列出盒子资源库中的托管蓝图目录与文件。 */
  const loadBoxLibrary = async (parentId = boxParentId.value, query = boxQuery.value): Promise<void> => {
    boxAvailable.value = hasBoxBlueprintLibrary()
    if (!boxAvailable.value) {
      boxPage.value = null
      boxError.value = ''
      return
    }
    const stamp = ++boxSerial
    boxParentId.value = parentId
    boxQuery.value = query
    boxLoading.value = true
    boxError.value = ''
    try {
      const page = await listBoxBlueprints(parentId, query)
      if (stamp !== boxSerial) return
      boxPage.value = page
      boxParentId.value = page.parentId
    } catch (e) {
      if (stamp !== boxSerial) return
      boxError.value = e instanceof Error ? e.message : String(e)
    } finally {
      if (stamp === boxSerial) boxLoading.value = false
    }
  }

  /** 按短标识从盒子蓝图库读取工厂蓝图并载入球面编辑器。 */
  const openBoxBlueprint = (
    itemId: string,
    options?: {
      readonly name?: string
      readonly parentId?: string
      readonly source?: 'environment' | 'box-library'
      readonly confirmDirty?: boolean
    },
  ) =>
    action(async () => {
      boxAvailable.value = hasBoxBlueprintLibrary()
      const loaded = await loadBoxBlueprint(itemId)
      if (loaded.kind === 'sphere') throw Error('戴森球球壳蓝图暂不支持在蓝图建造中打开')
      const text = loaded.code.trim()
      if (!text.startsWith('BLUEPRINT:')) throw Error('该文件不是可编辑的地面工厂蓝图')
      const design = importNearby(await codec.decode(text), actions.editor()?.rig.center)
      const displayName = loaded.name.trim() || options?.name?.trim() || design.name
      if (displayName) design.name = displayName
      const decision = await resolveReplaceDecision(design.name, !!options?.confirmDirty)
      if (decision === 'cancel') return
      const source = options?.source ?? 'box-library'
      const targetParentId = loaded.parentId || options?.parentId || ''
      if (targetParentId) boxParentId.value = targetParentId
      await apply(makeDraft(design), {
        skipBackup: decision === 'discard-and-open',
        origin: {
          source,
          label: source === 'environment' ? '资源库' : '盒子蓝图库',
          itemId: loaded.itemId,
          parentId: targetParentId,
          name: design.name,
        },
      })
      actions.message('已打开盒子蓝图「' + design.name + '」，已按当前视角附近的兼容纬带定位')
    })

  // =============== 选区与导出结果 ===============
  // 选区变化不会改动工程修订号。单独监听选区，防止旧文本被复制、下载或存入另一个选区。
  function clearCode() {
    code.value = ''
    codeScope.value = 'all'
    codeCount.value = 0
  }
  watch(
    () => actions.editor()?.state.selected,
    () => {
      if (codeScope.value === 'selection') clearCode()
    },
    {flush: 'sync'},
  )
  function selection(): Design {
    const ids = actions.editor()?.state.selected
    if (!ids?.size) throw Error('请先在画布中选择建筑')
    const nodes = copySelection(work.value, ids)
    if (!nodes.length) throw Error('选区没有可独立导出的建筑，请同时选择底座或接驳端点')
    const map = new Map(nodes.map((n, i) => [n.id, i + 1]))
    return {
      name: work.value.name + ' · 选区',
      createdAt: work.value.createdAt,
      // 选区生成新信封，但沿用用户当前看到的封面，包括原图中未编辑的图标。
      cover: work.value.origin ? coverOf(work.value) : work.value.cover,
      description: work.value.description,
      entities: nodes.map((n) => remap(n, map, false)),
    }
  }
  async function encodeDesign(design: Design, selected: boolean, display = true) {
    const project = work.value
    const revision = project.revision
    const ids = selected && actions.editor()?.state.selected
    const result = await codec.encode(exportGame(design))
    if (
      project !== work.value ||
      project.revision !== revision ||
      (selected && ids !== actions.editor()?.state.selected)
    )
      throw Error('工程或选区已改变，请重新生成游戏码')
    if (!display) return result
    codeScope.value = selected ? 'selection' : 'all'
    codeCount.value = design.entities.length
    code.value = result
    return result
  }
  const generate = (selected = false) =>
    action(async () => {
      clearCode()
      const design = selected ? selection() : work.value.design()
      await encodeDesign(design, selected)
      actions.message('游戏码格式校验通过，共 ' + design.entities.length + ' 个对象。可点「检查布局」核对落点')
    })
  const copyCode = async () => {
    if (!code.value) return
    try {
      await copyTextWithDesktopFallback(code.value)
      actions.message('已复制到剪贴板')
    } catch {
      actions.message('剪贴板不可用，请选中文本后手动复制', true)
    }
  }
  /** 编码校验并将当前蓝图（或已生成的选区）存入盒子蓝图库，可选立即启用同步到游戏目录。 */
  const saveToBoxLibrary = async (selectedOnly = false): Promise<void> => {
    if (busy.value || boxSaving.value) return
    boxAvailable.value = hasBoxBlueprintLibrary()
    if (!boxAvailable.value) {
      actions.message('请在戴森球盒子桌面端使用存入蓝图库功能', true)
      return
    }
    busy.value = true
    boxSaving.value = true
    let savedItem: {readonly itemId?: string; readonly name: string} | null = null
    try {
      const useSelection = selectedOnly || (!!code.value && codeScope.value === 'selection')
      if (codeScope.value !== (useSelection ? 'selection' : 'all')) clearCode()
      const design = useSelection ? selection() : work.value.design()
      if (!design.entities.length) throw Error('当前蓝图没有可保存的建筑')
      const encoded = code.value || (await encodeDesign(design, useSelection))
      const targetParentId = boxParentId.value || origin.value?.parentId || ''
      const saveName = (design.name || work.value.name || '蓝图').trim()
      const result = await saveBoxBlueprint(targetParentId, saveName, encoded)
      savedItem = {itemId: result.itemId, name: result.name || saveName}
      boxLastSaved.value = savedItem
      actions.message(result.message)
      if (boxPage.value) void loadBoxLibrary(boxParentId.value, boxQuery.value)
    } catch (e) {
      error(e)
    } finally {
      boxSaving.value = false
      busy.value = false
    }
    if (!savedItem?.itemId || !host?.confirmEnableSavedBlueprint) return
    const confirmed = await host.confirmEnableSavedBlueprint(savedItem.name)
    if (!confirmed) return
    try {
      const enabledMessage = await enableBoxBlueprint(savedItem.itemId)
      actions.message(enabledMessage)
      if (boxPage.value) void loadBoxLibrary(boxParentId.value, boxQuery.value)
    } catch (e) {
      actions.message('蓝图已存入库，但启用失败：' + (e instanceof Error ? e.message : String(e)), true)
    }
  }
  const openBoxLibraryPage = (): void => {
    host?.openBoxLibraryPage?.()
  }
  async function saveFile(project: boolean, gameCode: string, name: string) {
    if (!project && !gameCode) return
    if (!project && sync.mode === 'desktop') {
      const path = await codec.saveCode(name, gameCode)
      if (path) actions.message('已导出蓝图文本')
      return
    }
    const file = project ? await projectBlob(snapshot()) : new Blob([gameCode], {type: 'text/plain;charset=utf-8'})
    const link = document.createElement('a')
    const url = URL.createObjectURL(file)
    link.href = url
    link.download = project
      ? gameFileName(name).slice(0, -4) + (file.type === 'application/gzip' ? '.dsbox.json.gz' : '.dsbox.json')
      : gameFileName(name)
    link.click()
    window.setTimeout(() => URL.revokeObjectURL(url), 2000)
  }
  const download = (project: boolean) =>
    action(() =>
      saveFile(project, code.value, work.value.name + (!project && codeScope.value === 'selection' ? ' · 选区' : '')),
    )
  const exportAll = () =>
    action(async () => {
      const design = work.value.design()
      const full = codeScope.value === 'all' && code.value ? code.value : await encodeDesign(design, false)
      await saveFile(false, full, design.name)
    })
  const flush = () => {
    void sync.flush()
    if (status.value === '保存中') void persist()
  }
  const visibility = () => {
    if (document.hidden) flush()
  }
  const beforeUnload = (event: BeforeUnloadEvent) => {
    if (!sync.pending()) return
    flush()
    event.preventDefault()
    event.returnValue = true
  }
  window.addEventListener('beforeunload', beforeUnload)
  document.addEventListener('visibilitychange', visibility)
  window.addEventListener('pagehide', flush)
  onBeforeUnmount(() => {
    window.removeEventListener('beforeunload', beforeUnload)
    window.removeEventListener('pagehide', flush)
    document.removeEventListener('visibilitychange', visibility)
    window.clearTimeout(timer)
    if (status.value === '保存中') void persist()
    void sync.finish().finally(() => codec.dispose())
  })
  // 与 UI 共用解析、切图保护、存档和游戏码校验。宿主自行处理异常，导出不改变当前窗口的选区或文本。
  async function hostAction<T>(task: () => Promise<T>): Promise<T> {
    if (busy.value || boxSaving.value) throw Error('工程正在读写')
    busy.value = true
    try {
      return await task()
    } finally {
      busy.value = false
    }
  }
  const transfer = {
    snapshot,
    decode,
    open: (text: string) => hostAction(() => parse(text)),
    create: (key: Example) => hostAction(() => openExample(key)),
    save: () => hostAction(() => persist(true)),
    encode: (selected = false) => encodeDesign(selected ? selection() : work.value.design(), selected, false),
  }
  return {
    transfer,
    list,
    busy,
    status,
    code,
    codeScope,
    codeCount,
    origin,
    boxAvailable,
    boxPage,
    boxLoading,
    boxError,
    boxParentId,
    boxQuery,
    boxSaving,
    boxLastSaved,
    refresh,
    schedule,
    restore,
    open,
    remove,
    save,
    create,
    importFile,
    importText,
    openSyncFile,
    openExternalCode,
    loadBoxLibrary,
    openBoxBlueprint,
    saveToBoxLibrary,
    openBoxLibraryPage,
    generate,
    copyCode,
    download,
    exportAll,
    sync,
    flush,
    changed: (displayOnly = false) => {
      if (!displayOnly) sync.changed()
      clearCode()
      boxLastSaved.value = null
      schedule()
    },
  }
}

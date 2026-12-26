import {NButton, useDialog, useMessage} from 'naive-ui'
import {computed, h, ref, shallowReactive, watch} from 'vue'
import type {contract, updates} from '../../../wailsjs/go/models'
import {installedMods, isBackedUpPackage, modOperations} from '../../services/dysonSphere/mod/installed-mod-repository'
import {hasModCleanupFailure, modConflictActions, modPackageIdentity} from '../../services/dysonSphere/mod/mod-operation-progress'
import {checkInstalledModUpdates} from '../../services/dysonSphere/mod/mod-updates'
import type {InstallConflictAction} from '../../types/mod'
import type {InstalledModUpdateTask} from '../../types/mod-update'
import {eventBus} from '../../utils/event-bus'
import {formatErrorMessage} from '../../utils/format'
import {modConflictPresentation} from '../../components/dysonSphere/mod/mod-conflict-details'
import {useModOperations} from './useModOperations'

// 缓存回退也可能经过一次网络超时，检查结束后再开始冷却。
const AUTO_CHECK_COOLDOWN_MS = 30_000

/** 资源页把安装器的目标包进度投影到旧版本卡片，并在写入提交后刷新已安装记录。 */
export const useInstalledModState = (onUpdated?: () => Promise<void>) => {
  const message = useMessage()
  const dialog = useDialog()
  const installedQuery = installedMods.use(() => true)
  const installedPackages = computed(() => installedQuery.data.value ?? [])
  const isLoadingInstalledPackages = installedQuery.isFetching
  const selectedInstalledPackageKey = ref('')
  const packageUpdates = ref<Record<string, updates.PackageUpdate>>({})
  const isCheckingUpdates = ref(false)
  const selectedInstalledPackage = computed(() => (
    installedPackages.value.find((pack) => pack.packageKey === selectedInstalledPackageKey.value) ?? null
  ))
  let repairDialog: {key: string; conflict: contract.InstallConflictDTO; close: () => void} | undefined
  const {active, isDisposed} = useModOperations(() => {
    repairDialog?.close()
    clearScheduledCheck()
  })
  let checking: Promise<void> | null = null
  let scheduledCheck: ReturnType<typeof setTimeout> | undefined
  let nextAutomaticCheckAt = 0
  let checkedRevision = -1
  let updatesEnabled = false
  let installedRevision = 0
  const fingerprint = (): string => installedPackages.value
    .filter((pack) => pack.source === 'thunderstore' && !isBackedUpPackage(pack))
    .map((pack) => pack.packageKey).sort().join('|')

  // =============== 已装模组任务投影 ===============
  // 说明：后端只回传目标 key。没有本地映射时，按旧卡片的 Thunderstore 身份恢复活动任务。
  const projectedUpdates = computed<Record<string, InstalledModUpdateTask>>(() => {
    const tasks: Record<string, InstalledModUpdateTask> = {}
    const installedByKey = new Map(installedPackages.value.map(pack => [pack.packageKey, pack]))
    const eligible = installedPackages.value.filter((pack) =>
      pack.source === 'thunderstore' && !isBackedUpPackage(pack),
    )
    for (const operation of modOperations.operations.value) {
      const {key, progress, previousKey, requesting, cancelling} = operation
      const cleanupFailure = hasModCleanupFailure(progress.failure)
      if (operation.kind === 'uninstall' ? !cleanupFailure
        : ['idle', 'cancelled', 'source-cancelled', 'abandoned'].includes(progress.state)) continue
      const exact = installedByKey.get(key)
      const identity = modPackageIdentity(key)
      // 同版修复和已备份的卡片也可能有待决任务，完整包键优先于跨版匹配。
      if (exact && progress.state !== 'running' && progress.state !== 'conflict' && !cleanupFailure) continue
      const previous = exact ? exact
        : operation.kind === 'uninstall' || !identity ? undefined
        : eligible.find(pack => previousKey
          ? pack.packageKey === previousKey
          : (progress.state === 'running' || progress.state === 'conflict' || cleanupFailure
              || progress.failure === '安装已中断')
            && modPackageIdentity(pack.packageKey) === identity)
      if (!previous) continue
      const packageKey = previous.packageKey
      const current = tasks[packageKey]
      const currentPriority = current?.running || current?.requesting ? 3 : current?.conflict ? 2 : 1
      const priority = requesting || progress.state === 'running' ? 3 : progress.state === 'conflict' ? 2 : 1
      if (current && currentPriority >= priority) continue
      tasks[packageKey] = {
        packageKey, targetKey: key, requesting, running: progress.state === 'running',
        cancelRequested: cancelling, percent: progress.percent, downloadSpeed: progress.speed,
        status: cancelling && progress.stage !== 'cleanup' ? '正在取消更新'
          : progress.state === 'installed' ? '更新完成' : progress.status || '正在更新',
        failureMessage: progress.failure,
        conflict: progress.conflict,
      }
    }
    return tasks
  })
  // 资源页脚本直接枚举对象，保留原有的响应式字典接口。
  const updateTasks = shallowReactive<Record<string, InstalledModUpdateTask>>({})
  watch(projectedUpdates, (tasks, previous) => {
    for (const key of Object.keys(previous ?? {})) {
      if (!tasks[key]) delete updateTasks[key]
    }
    Object.assign(updateTasks, tasks)
    if (repairDialog && tasks[repairDialog.key]?.conflict !== repairDialog.conflict) repairDialog.close()
    // 活动任务来自市场页时也跟进新版本，避免详情退回旧 key。
    const oldKey = selectedInstalledPackageKey.value
    const target = previous?.[oldKey]?.targetKey
    if (target && !tasks[oldKey] && installedPackages.value.some((pack) => pack.packageKey === target)) {
      selectedInstalledPackageKey.value = target
    }
  }, {immediate: true, flush: 'sync'})

  const uninstallingPackageKeys = computed(() => Object.fromEntries(modOperations.operations.value
    .filter((task) => task.kind === 'uninstall')
    .map((task) => [task.key, task.requesting || task.progress.state === 'running'])))
  // 暂停的冲突仍可修复或放弃，只有实际运行的请求占用设备写入入口。
  const hasActiveOperation = modOperations.busy

  // =============== 后台检查更新 ===============
  // 说明：自动读取沿用后端的目录缓存和离线回退。只有用户点击检查更新时才强刷并反馈结果。
  // 边界：同一次请求不补发强刷，自动检查仅在已装列表变更后安排一次延后回读。
  function clearScheduledCheck(): void {
    clearTimeout(scheduledCheck)
    scheduledCheck = undefined
  }

  const checkUpdates = (manual = false): Promise<void> => {
    if (!active.value || isDisposed()) return Promise.resolve()
    if (!fingerprint()) {
      packageUpdates.value = {}
      clearScheduledCheck()
      return Promise.resolve()
    }
    if (checking) return checking
    if (hasActiveOperation.value) return Promise.resolve()
    const wait = nextAutomaticCheckAt - Date.now()
    if (!manual && wait > 0) {
      if (installedRevision !== checkedRevision && scheduledCheck === undefined) {
        scheduledCheck = setTimeout(() => {
          scheduledCheck = undefined
          void checkUpdates()
        }, wait)
      }
      return Promise.resolve()
    }
    clearScheduledCheck()
    const requestRevision = installedRevision
    isCheckingUpdates.value = true
    checking = (async (): Promise<void> => {
      try {
        const results = await checkInstalledModUpdates(manual)
        if (isDisposed() || installedRevision !== requestRevision) return
        packageUpdates.value = Object.fromEntries(results.map((item) => [item.packageKey, item]))
        if (manual && active.value) {
          message.success(results.length ? `发现 ${results.length} 个模组可更新` : '市场模组已是最新版本')
        }
      } catch (error) {
        if (manual && active.value && !isDisposed()) {
          message.error(`检查模组更新失败：${formatErrorMessage(error)}`)
        }
      } finally {
        nextAutomaticCheckAt = Date.now() + AUTO_CHECK_COOLDOWN_MS
        checkedRevision = requestRevision
        isCheckingUpdates.value = false
        checking = null
        if (installedRevision !== requestRevision) void checkUpdates()
      }
    })()
    return checking
  }


  // 本机列表和写入后的回读都复用安装记录查询。挂载和激活之间的快照读取由仓库合并。
  const loadInstalledPackages = async (checkForUpdates = true): Promise<void> => {
    if (isDisposed()) return
    if (checkForUpdates) updatesEnabled = true
    try {
      await installedMods.load(true, true)
    } catch (error) {
      if (active.value) message.error(`读取已安装模组失败：${formatErrorMessage(error)}`)
      return
    }
    if (!active.value) return
    try {
      await modOperations.restore()
    } catch (error) {
      console.warn('无法恢复模组更新进度', error)
    }
    if (updatesEnabled && active.value && !hasActiveOperation.value) void checkUpdates()
  }

  watch(fingerprint, () => { installedRevision += 1 }, {flush: 'sync'})
  watch([fingerprint, hasActiveOperation], () => {
    const keys = new Set(installedPackages.value.map((pack) => pack.packageKey))
    packageUpdates.value = Object.fromEntries(Object.entries(packageUpdates.value)
      .filter(([key]) => keys.has(key)))
    if (updatesEnabled && active.value && !hasActiveOperation.value) void checkUpdates()
  })

  const openInstalledPackage = (key: string): void => { selectedInstalledPackageKey.value = key }
  const closeInstalledPackage = (): void => { selectedInstalledPackageKey.value = '' }

  // =============== 更新执行与反馈 ===============
  // 说明：资源页只处理自己的选中项和提示，安装器仓库负责请求去重、继续冲突和刷新。
  const notifyUpdated = onUpdated && (async (): Promise<void> => {
    // 失活的 KeepAlive 页仍同步资源概览，真正卸载后由应用总线通知其它订阅者。
    if (isDisposed()) eventBus.emit('mod:resources:after', 'installer')
    else await onUpdated()
  })

  const executeUpdate = async (
    key: string, previous?: InstalledModUpdateTask, decision: Exclude<InstallConflictAction, 'fail'> = 'overwrite',
  ): Promise<void> => {
    if (!active.value || (!previous && hasActiveOperation.value)) return
    const targetKey = previous?.targetKey ?? packageUpdates.value[key]?.latestPackage.key
    if (!targetKey) return
    if (!previous && updateTasks[key]?.conflict) return repairPackageUpdate(key)
    const outcome = previous?.conflict
      ? await modOperations.continueInstall(targetKey, decision, previous.conflict, false, notifyUpdated)
      : await modOperations.update(key, targetKey, notifyUpdated)
    if (isDisposed()) return
    if (outcome.type === 'success') {
      if (selectedInstalledPackageKey.value === key) selectedInstalledPackageKey.value = outcome.result.packageKey
      delete packageUpdates.value[key]
      if (active.value) message.success(outcome.result.message || '模组更新完成')
    }
    if (!active.value) return
    if (outcome.type === 'source-cancelled') message.info('已保留原来的模组来源')
    if (outcome.type === 'cancelled') message.warning('已取消模组更新')
    if (outcome.type === 'failed' || outcome.type === 'conflict') {
      if (/更新目标不存在|更新目标版本已不可用|更新目标已废弃/.test(outcome.error)) {
        if (packageUpdates.value[key]?.latestPackage.key === targetKey) delete packageUpdates.value[key]
        void checkUpdates()
      }
      message.error(`模组更新未完成：${outcome.error}`)
    }
  }

  const updateInstalledPackage = (key: string): Promise<void> => executeUpdate(key)

  const cancelPackageUpdate = async (key: string): Promise<void> => {
    const task = updateTasks[key]
    if (!active.value || !task) return
    const outcome = await modOperations.cancel(task.targetKey)
    if (!active.value) return
    switch (outcome.type) {
      case 'cancelled':
        message.warning('已取消模组更新')
        break
      case 'finished':
        message.info('该模组更新已完成')
        break
      case 'missing': {
        await loadInstalledPackages(false)
        if (!active.value) return
        const current = updateTasks[key]
        if (!installedPackages.value.some((pack) => pack.packageKey === key)) {
          message.info('该模组更新已完成')
        } else if (current?.conflict) {
          message.warning('更新存在文件冲突，请点击修复按钮处理')
        } else if (current?.failureMessage) {
          message.error(`模组更新未完成：${current.failureMessage}`)
        } else {
          message.info('未检测到正在运行的更新任务，已刷新最新状态')
        }
        break
      }
      case 'cleanup-failed':
        message.error(`模组更新未完成：${outcome.error}`)
        break
      case 'failed':
        message.error(`取消更新失败：${outcome.error}`)
        break
    }
  }

  const abandonPackageUpdate = async (key: string, task = updateTasks[key]): Promise<void> => {
    if (!active.value || !task?.conflict) return
    const outcome = await modOperations.continueInstall(task.targetKey, 'fail', task.conflict, true, notifyUpdated)
    if (!active.value) return
    if (outcome.type === 'abandoned' || outcome.type === 'success') message.info('已放弃本次模组操作')
    if (outcome.type === 'failed' || outcome.type === 'conflict') message.error(`放弃更新失败：${outcome.error}`)
  }

  // 冲突决策携带打开弹窗时的文件证据。页面失活和重复打开都释放已有弹窗。
  const repairPackageUpdate = (key: string): void => {
    const task = updateTasks[key]
    const conflict = task?.conflict
    if (!active.value || !conflict || task.requesting || repairDialog) return
    if (hasActiveOperation.value) {
      message.warning('请等待当前模组操作完成，再处理冲突。')
      return
    }
    const clear = (): void => { if (repairDialog?.close === close) repairDialog = undefined }
    const close = (): void => {
      clear()
      conflictDialog.destroy()
    }
    const decide = (action: () => Promise<void>): void => {
      if (repairDialog?.close !== close) return
      close()
      void action()
    }
    const actions = modConflictActions(conflict)
    const canOverwrite = actions.includes('overwrite')
    // 文件冲突先聚焦无副作用的“暂不处理”，覆盖需要主动选择。
    const actionOrder: readonly InstallConflictAction[] = ['skip', 'fail', 'overwrite']
    const actionLabels: Record<InstallConflictAction, string> = {
      overwrite: '覆盖并继续', skip: '跳过并继续', fail: '放弃本次操作',
    }
    const conflictDialog = dialog.warning({
      title: task.targetKey === key ? '处理模组修复冲突' : '处理模组更新冲突',
      ...modConflictPresentation(conflict),
      onClose: clear,
      onAfterLeave: clear,
      action: () => [
        ...(canOverwrite ? [h(NButton, {
          size: 'small',
          type: 'primary',
          onClick: close,
        }, {default: () => '暂不处理'})] : []),
        ...actionOrder.filter(action => actions.includes(action)).map(action => h(NButton, {
          size: 'small',
          type: action === 'fail' ? 'error' : !canOverwrite && action === 'skip' ? 'primary' : 'default',
          secondary: canOverwrite || action !== 'skip',
          onClick: () => decide(() => action === 'fail'
            ? abandonPackageUpdate(key, task) : executeUpdate(key, task, action)),
        }, {default: () => actionLabels[action]})),
      ],
    })
    repairDialog = {key, conflict, close}
  }

  const uninstallInstalledPackage = async (key: string): Promise<void> => {
    if (!active.value) return
    if (hasActiveOperation.value) { message.warning('请等待当前模组操作完成'); return }
    const pack = installedPackages.value.find(item => item.packageKey === key)
    if (!pack) return
    if (isBackedUpPackage(pack)) { message.warning('请先禁用接替它的本机模组。'); return }
    const outcome = await modOperations.uninstall(key, notifyUpdated)
    if (outcome.type === 'success' && !isDisposed()) {
      if (selectedInstalledPackageKey.value === key) closeInstalledPackage()
      if (active.value) message.success(outcome.result.message || '模组已卸载')
    }
    if (outcome.type === 'failed' || outcome.type === 'conflict') {
      if (active.value) message.error(`模组卸载失败：${outcome.error}`)
      throw outcome.cause
    }
  }

  return {
    installedPackages, isLoadingInstalledPackages, uninstallingPackageKeys, selectedInstalledPackage,
    packageUpdates, isCheckingUpdates, hasActiveOperation, updateTasks,
    loadInstalledPackages, openInstalledPackage, closeInstalledPackage, uninstallInstalledPackage,
    checkUpdates, updateInstalledPackage, cancelPackageUpdate, repairPackageUpdate, abandonPackageUpdate,
  }
}

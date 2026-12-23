<script setup lang="ts">
import {CloudDownload, RefreshCw, Trash2} from '@lucide/vue'
import {useDialog, useMessage} from 'naive-ui'
import {computed, h, nextTick, onActivated, onBeforeUnmount, onDeactivated, ref, watch} from 'vue'
import {
  gameDirectory,
  gameDirectoryLoaded,
  getBepInExStatus,
  getLatestBepInExPackage,
  installBepInEx,
  isSameGameDirectory,
  loadGameDirectory,
  readSavedGameDirectory,
  uninstallBepInEx,
  type BepInExPackage,
  type BepInExStatus,
} from '../../../pages/services/dysonSphere/game'
import {formatErrorMessage} from '../../../utils/format'
import SettingsSection, {type SettingsHintTone} from '../../system/settings/section.vue'
import SettingsValueBox, {type SettingsValueTone} from '../../system/settings/value-box.vue'

type BepInExState = 'no-game' | 'checking' | 'installed' | 'broken' | 'missing' | 'error'

const message = useMessage()
const dialog = useDialog()
const status = ref<BepInExStatus | null>(null)
const latestPackage = ref<BepInExPackage | null>(null)
const statusError = ref('')
const operationError = ref('')
const isReadingDirectory = ref(false)
const isCheckingStatus = ref(false)
const isChecking = computed(() => isReadingDirectory.value || isCheckingStatus.value)
const isCheckingLatest = ref(false)
const installingDirectory = ref('')
const uninstalling = ref<{gameDir: string; recordsOnly: boolean} | null>(null)
const isOperating = computed(() => Boolean(installingDirectory.value) || uninstalling.value !== null)
const isInstalling = computed(() => Boolean(installingDirectory.value) && installingDirectory.value === gameDirectory.value)
const currentUninstall = computed(() => uninstalling.value?.gameDir === status.value?.gameDir ? uninstalling.value : null)
let directoryRevision = 0
let statusRead = 0
let disposed = false
let closeConfirmation: (() => void) | undefined

// =============== 状态归纳 ===============
// 说明：未安装与“部分文件存在但不完整”分开展示，后者需要重新安装修复。
// 边界：没有有效游戏目录时不检测，直接提示先配置游戏路径。
const state = computed<BepInExState>(() => {
  if (isReadingDirectory.value) return 'checking'
  if (statusError.value) return 'error'
  if (!gameDirectory.value) return 'no-game'
  if (!status.value) return 'checking'
  if (status.value.installed) return 'installed'
  const hasAnyFile = status.value.coreExists || status.value.preloaderExists
    || status.value.winHTTPExists || status.value.doorstopExists
  return hasAnyFile ? 'broken' : 'missing'
})
const installAction = computed(() => state.value === 'broken' ? '修复' : '安装')
const hasInstallAction = computed(() => state.value === 'broken' || state.value === 'missing')
const canInstall = computed(() => hasInstallAction.value && !isChecking.value && !isOperating.value)
const canClearMissingRecords = computed(() => status.value?.canClearMissingRecords === true)

// =============== 值框与提示行 ===============
// 说明：值框一句话说明安装状态与版本；提示行补充文件检测结论与 Thunderstore 最新版本。
const valueText = computed(() => {
  switch (state.value) {
    case 'no-game':
      return '未配置游戏路径'
    case 'checking':
      return '正在检测 BepInEx…'
    case 'installed':
      return `已安装 BepInEx ${status.value?.installedVersion || ''}`.trim()
    case 'broken':
      return 'BepInEx 文件不完整'
    case 'missing':
      return '未安装 BepInEx'
    default:
      return '检测失败'
  }
})
const valueTone = computed<SettingsValueTone>(() => {
  if (state.value === 'broken' || state.value === 'missing') return 'warning'
  if (state.value === 'error') return 'error'
  if (state.value === 'no-game' || state.value === 'checking') return 'muted'
  return 'default'
})
const latestText = computed(() => {
  if (isCheckingLatest.value) return '最新版本查询中'
  return latestPackage.value?.version ? `最新版本 ${latestPackage.value.version}` : '最新版本查询失败'
})
const hint = computed<{text: string, tone: SettingsHintTone}>(() => {
  if (isReadingDirectory.value) {
    return {text: '正在读取已保存的游戏目录…', tone: 'muted'}
  }
  if (isInstalling.value) {
    return {text: '正在检查框架文件，缺失文件将从 Thunderstore 下载。', tone: 'muted'}
  }
  switch (state.value) {
    case 'no-game':
      return {text: 'Mod 前置加载框架，请先在上方配置游戏路径。', tone: 'muted'}
    case 'checking':
      return {text: '正在检查游戏目录中的 BepInEx 文件…', tone: 'muted'}
    case 'installed':
      return {text: `检测到 BepInEx 文件与 Doorstop 配置正常，${latestText.value}。`, tone: 'success'}
    case 'broken':
      return {text: `待修复：${(status.value?.missingFiles ?? []).join('、')}。点击「修复」可补齐。`, tone: 'warning'}
    case 'missing':
      return {text: `安装 Mod 前需先安装 BepInEx，将从 Thunderstore 下载，${latestText.value}。`, tone: 'warning'}
    default:
      return {text: statusError.value, tone: 'error'}
  }
})

// =============== 状态检测 ===============
// 说明：游戏目录就绪或变化后检测本地状态，并查询 Thunderstore 上的最新版本。
// 边界：最新版本查询失败只影响提示文案，不影响本地状态与安装操作。
const refreshStatus = async ({force = false, verifySavedDirectory = false} = {}): Promise<boolean> => {
  const dir = gameDirectory.value
  if (disposed || !dir || isReadingDirectory.value || (isCheckingStatus.value && !force)) return false
  const read = ++statusRead
  const isCurrent = (): boolean => !disposed && read === statusRead
  isCheckingStatus.value = true
  statusError.value = ''
  try {
    const next = await getBepInExStatus()
    if (!isCurrent()) return false
    // 后端读取配置的时点可能晚于前端。
    if (!isSameGameDirectory(next.gameDir, dir)
      || (verifySavedDirectory && !isSameGameDirectory(await readSavedGameDirectory(), dir))) {
      throw new Error('游戏目录已变化，请点击「检查」重新读取。')
    }
    if (!isCurrent()) return false
    status.value = next
    return true
  } catch (error) {
    if (isCurrent()) {
      status.value = null
      statusError.value = formatErrorMessage(error)
    }
    return false
  } finally {
    if (isCurrent()) isCheckingStatus.value = false
  }
}

const refreshLatest = async (): Promise<void> => {
  if (disposed || !gameDirectory.value || isCheckingLatest.value) return
  const revision = directoryRevision
  const isCurrent = (): boolean => !disposed && revision === directoryRevision
  isCheckingLatest.value = true
  try {
    const next = await getLatestBepInExPackage()
    if (isCurrent()) latestPackage.value = next
  } catch {
    if (isCurrent()) latestPackage.value = null
  } finally {
    if (isCurrent()) isCheckingLatest.value = false
  }
}

const refreshAll = (): void => {
  void refreshStatus()
  void refreshLatest()
}

const handleCheck = async (): Promise<void> => {
  if (disposed || isReadingDirectory.value || isOperating.value) return
  const revision = directoryRevision
  const isCurrent = (): boolean => !disposed && revision === directoryRevision
  closeConfirmation?.()
  statusRead++
  isReadingDirectory.value = true
  isCheckingStatus.value = false
  status.value = null
  statusError.value = ''
  try {
    await loadGameDirectory()
  } catch (error) {
    if (isCurrent()) statusError.value = `读取游戏路径失败：${formatErrorMessage(error)}`
    return
  } finally {
    if (isCurrent()) isReadingDirectory.value = false
  }
  // 新目录由下方监听处理，原目录才由本次点击重新检测。
  if (isCurrent()) refreshAll()
}

watch(
  [gameDirectoryLoaded, gameDirectory],
  ([loaded, dir], previous) => {
    if (dir !== previous?.[1]) {
      // 每次切换都作废旧确认和查询，切回同一路径也需要重新检查。
      directoryRevision++
      statusRead++
      closeConfirmation?.()
      status.value = null
      statusError.value = ''
      operationError.value = ''
      latestPackage.value = null
      isReadingDirectory.value = false
      isCheckingStatus.value = false
      isCheckingLatest.value = false
    }
    if (loaded && dir) refreshAll()
  },
  {immediate: true, flush: 'sync'},
)

// 说明：游戏设置页被 KeepAlive 缓存，用户从模组页或开服页安装/卸载 BepInEx 后切回时需重新检测本地状态。
// 边界：目录未加载、未配置有效目录或当前正在执行安装/卸载时跳过。
onActivated(() => {
  if (!gameDirectoryLoaded.value || !gameDirectory.value || isOperating.value) return
  void refreshStatus()
  if (!latestPackage.value) {
    void refreshLatest()
  }
})
onDeactivated(() => closeConfirmation?.())
onBeforeUnmount(() => {
  disposed = true
  closeConfirmation?.()
})

// =============== 安装与卸载 ===============
// 说明：安装会从 Thunderstore 下载最新 BepInEx；文件不完整时重新安装修复。
// 边界：卸载会删除 BepInEx 目录（含其中的 Mod）与 Doorstop 注入文件，因此需二次确认。
const handleInstall = async (): Promise<void> => {
  const dir = gameDirectory.value
  const targetDir = status.value?.gameDir
  if (!dir || !targetDir || !canInstall.value) return
  const expectedState = state.value
  const action = installAction.value
  const revision = directoryRevision
  installingDirectory.value = dir
  operationError.value = ''
  let submitted = false
  try {
    // 预检重新核对页面状态，提交始终固定使用点击时的后端目录快照。
    const checking = refreshStatus({verifySavedDirectory: true})
    const read = statusRead
    const checked = await checking
    if (!checked || disposed || revision !== directoryRevision || read !== statusRead || state.value !== expectedState) return
    submitted = true
    const result = await installBepInEx(targetDir)
    if (!disposed && revision === directoryRevision) {
      message.success(action === '修复' ? 'BepInEx 修复完成。' : result.message || 'BepInEx 安装完成。')
    }
  } catch (error) {
    if (!disposed && revision === directoryRevision) {
      operationError.value = `BepInEx ${action}失败：${formatErrorMessage(error)}`
    }
  } finally {
    if (submitted) void refreshStatus({force: true})
    installingDirectory.value = ''
  }
}

const handleUninstall = async (targetDir: string, recordsOnly: boolean): Promise<void> => {
  const revision = directoryRevision
  uninstalling.value = {gameDir: targetDir, recordsOnly}
  operationError.value = ''
  try {
    const result = await uninstallBepInEx(targetDir, recordsOnly)
    if (disposed || revision !== directoryRevision) return
    if (result.skipped) {
      message.info(result.message || (recordsOnly ? '未找到失效登记。' : '未检测到可卸载的 BepInEx 文件。'))
    } else {
      message.success(result.message || (recordsOnly ? '失效登记已清理。' : 'BepInEx 已卸载。'))
    }
  } catch (error) {
    if (!disposed && revision === directoryRevision) {
      const action = recordsOnly ? '清理失效登记' : 'BepInEx 卸载'
      operationError.value = `${action}失败：${formatErrorMessage(error)}`
    }
  } finally {
    // 切回原目录时，写入期间发起的检查也要用提交后的新读数替换。
    if (isSameGameDirectory(gameDirectory.value, targetDir)) void refreshStatus({force: true})
    uninstalling.value = null
  }
}

const canUninstall = (recordsOnly: boolean): boolean => !isChecking.value && !isOperating.value
  && (recordsOnly ? canClearMissingRecords.value : state.value === 'installed')

const confirmUninstall = (recordsOnly: boolean): void => {
  const targetDir = status.value?.gameDir
  if (closeConfirmation || !targetDir || !canUninstall(recordsOnly)) return

  const label = recordsOnly ? '清理失效登记' : '卸载 BepInEx'
  const clear = (): void => {
    if (closeConfirmation === close) closeConfirmation = undefined
  }
  const close = (): void => {
    clear()
    void nextTick(() => confirmation.destroy())
  }
  const confirmation = dialog.warning({
    title: label,
    style: {width: 'min(460px, calc(100vw - 32px))'},
    content: () => h('div', {class: 'space-y-2'}, [
      h('p', recordsOnly
        ? '只清理此游戏目录的失效登记，不删除任何文件。'
        : '将删除此游戏目录下的 BepInEx 文件夹（含所有插件及配置）和属于 BepInEx 的 Doorstop 注入文件。'),
      h('p', {class: 'font-mono text-xs [overflow-wrap:anywhere]'}, targetDir),
    ]),
    positiveText: recordsOnly ? '清理登记' : '卸载',
    negativeText: '取消',
    positiveButtonProps: {type: recordsOnly ? 'warning' : 'error'},
    onPositiveClick: () => {
      if (closeConfirmation !== close) return
      clear()
      if (status.value?.gameDir === targetDir && canUninstall(recordsOnly)) {
        void handleUninstall(targetDir, recordsOnly)
      }
    },
    onNegativeClick: clear,
    onClose: clear,
    onMaskClick: clear,
    onAfterLeave: clear,
  })
  closeConfirmation = close
}
</script>

<template>
  <!-- ~ BepInEx -->
  <!-- * 说明：值框展示安装状态与版本，右侧为检查与安装/卸载；提示行展示文件检测结论与最新版本 -->
  <!-- * 交互：已安装时可确认卸载，文件不完整时可修复，后端许可时可单独清理失效登记 -->
  <!-- * 依赖：依赖 services/dysonSphere/game 的 BepInEx 状态、安装与卸载方法 -->
  <!-- * 边界：检查会重读已保存的目录；本地状态确认后才允许安装或修复 -->
  <SettingsSection id="game-settings-bepinex" title="BepInEx" :hint-tone="hint.tone">
    <SettingsValueBox :tone="valueTone" :title="valueText">{{ valueText }}</SettingsValueBox>
    <n-button
      :loading="isReadingDirectory"
      :disabled="isReadingDirectory || isOperating"
      @click="handleCheck"
    >
      <template #icon>
        <RefreshCw :size="15" :stroke-width="1.8" />
      </template>
      检查
    </n-button>
    <n-button
      v-if="state === 'installed'"
      type="error"
      secondary
      :loading="currentUninstall?.recordsOnly === false"
      :disabled="isChecking || isOperating"
      @click="confirmUninstall(false)"
    >
      <template #icon>
        <Trash2 :size="15" :stroke-width="1.8" />
      </template>
      卸载
    </n-button>
    <n-button
      v-else-if="hasInstallAction"
      type="primary"
      secondary
      :loading="isInstalling"
      :disabled="!canInstall"
      @click="handleInstall"
    >
      <template #icon>
        <CloudDownload :size="15" :stroke-width="1.8" />
      </template>
      {{ isInstalling ? `正在${installAction}…` : installAction }}
    </n-button>
    <n-button
      v-if="canClearMissingRecords"
      type="warning"
      secondary
      :loading="currentUninstall?.recordsOnly === true"
      :disabled="isChecking || isOperating"
      @click="confirmUninstall(true)"
    >
      清理失效登记
    </n-button>
    <template #hint><span :title="hint.text">{{ hint.text }}</span></template>
    <template #after>
      <p v-if="operationError" role="alert" class="mt-1 break-words text-xs text-[var(--ds-error)]">
        {{ operationError }}
      </p>
    </template>
  </SettingsSection>
</template>

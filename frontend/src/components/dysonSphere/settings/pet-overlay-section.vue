<script setup lang="ts">
import {computed, onActivated, onMounted} from 'vue'
import {isPetSize, petSizes} from '../../../pet/size'
import {
  petOverlayCommandError,
  petOverlayConnection,
  petOverlayPending,
  petOverlayState,
  petOverlayVisible,
  refreshPetOverlayState,
  sendPetOverlayCommand,
  syncPetOverlayState,
  type PetOverlaySetting,
} from '../../../services/pet-overlay'
import SettingsSection from '../../system/settings/section.vue'

// =============== 已生效的窗口状态 ===============
// 说明：开关和尺寸仅显示桌面端确认的值。悬浮偏好不依赖游戏目录或 BepInEx 安装状态。
const settings = [
  {key: 'enabled', label: '启用悬浮宠物', description: '最小化时自动放出，恢复盒子时自动收回。'},
  {key: 'independent', label: '独立悬浮', description: '恢复盒子后仍留在桌面，手动收回会保留此设置。'},
  {key: 'size', label: '宠物大小', description: '同步调整小球、轮盘和卡片大小，默认中档。'},
  {key: 'passthrough', label: '鼠标穿透', description: '让点击穿过整个宠物窗口。关闭此项即可恢复交互。'},
] satisfies ReadonlyArray<{key: PetOverlaySetting; label: string; description: string}>

// 游戏设置随工作区缓存，返回时也要回读桌面快捷操作。首次挂载与激活共用服务中的在途同步。
function refreshOnEnter(): void {
  if (petOverlayConnection.value !== 'syncing') refreshPetOverlayState()
}
onMounted(refreshOnEnter)
onActivated(refreshOnEnter)

const connected = computed(() => petOverlayConnection.value === 'ready')
const busy = computed(() => !!petOverlayPending.value)
const statusText = computed(() => {
  const state = petOverlayState.value
  if (petOverlayConnection.value === 'unavailable') return state ? '与桌面客户端的连接已断开' : '未连接桌面客户端'
  if (petOverlayConnection.value === 'timed-out') return '同步超时'
  if (!connected.value || !state) return '正在同步状态…'
  if (!state.supported) return '当前平台不支持悬浮'
  if (petOverlayVisible.value && !state.enabled) return '正在收回悬浮宠物…'
  if (petOverlayVisible.value) return state.passthrough ? '悬浮中 · 鼠标穿透' : '悬浮中'
  if (!state.enabled) return '已停用'
  if (state.hidden) return '已临时隐藏'
  return state.independent ? '已收回 · 独立悬浮' : '已收回 · 跟随盒子'
})

// 两组快捷键由宿主成对注册，主窗只显示最近一次确认的组合，不在本地猜测占用情况。
const shortcutPrefix = computed(() => petOverlayState.value?.shortcutShift ? 'Ctrl+Alt+Shift' : 'Ctrl+Alt')

const hint = computed(() => {
  if (!connected.value) {
    return petOverlayState.value ? '下方保留上次确认的设置。' : '请在 Windows 桌面客户端中使用悬浮宠物。'
  }
  if (!petOverlayState.value?.supported) return '仍可在盒子内与宠物互动。'
  if (!petOverlayState.value.enabled) return '关闭悬浮不会影响盒子内的宠物。'
  return '透明区域默认允许点击穿过。宠物跟随页面动画设置。'
})

// =============== 桌面操作 ===============
// 说明：快捷键冲突时禁止新开穿透，始终允许关闭已有的穿透偏好。
function settingDisabled(key: PetOverlaySetting): boolean {
  const state = petOverlayState.value
  if (!connected.value || !state?.supported) return true
  // 切档时禁用原生单选框会丢失键盘焦点。保留焦点和 aria-busy，由指令层拦截重复提交。
  if (key === 'size') return !state.enabled || (busy.value && petOverlayPending.value !== 'size')
  if (busy.value) return true
  if (key === 'enabled') return false
  if (key === 'passthrough') return !state.passthrough && (!state.enabled || !!state.shortcutError)
  return !state.enabled
}

/** 单选组仅提交共用尺寸表中的档位，等待桌面端确认后才更新选中态。 */
function selectSize(value: unknown): void {
  if (isPetSize(value) && !settingDisabled('size')) sendPetOverlayCommand('size', value)
}

/** 暂时隐藏保留本轮唤回快捷键，显式收回由独立的返回按钮处理。 */
function toggleWindow(): void {
  sendPetOverlayCommand(petOverlayVisible.value ? 'hide' : 'show')
}
</script>

<template>
  <!-- ~ 悬浮宠物 -->
  <!-- * 说明：展示桌面可见状态、宠物大小与已生效的偏好 -->
  <!-- * 交互：可临时隐藏、恢复显示或明确收回到盒子 -->
  <!-- * 依赖：应用壳订阅的悬浮宠物状态与指令回执 -->
  <!-- * 边界：断线后只允许重新同步，不支持悬浮的平台保留原有盒内互动 -->
  <SettingsSection id="game-settings-pet-overlay" title="悬浮宠物" :description="hint">
    <template #extra>
      <n-button size="small" secondary @click="$router.push('/dysonSphere/pet-preview')">表情预览与调试</n-button>
    </template>
    <div class="pet-window-status" role="status">
      <span>桌面状态</span>
      <strong>{{ statusText }}</strong>
    </div>
    <n-button v-if="!connected" :loading="petOverlayConnection === 'syncing'" @click="syncPetOverlayState">
      重新同步
    </n-button>
    <template v-else-if="petOverlayState?.supported">
      <n-button
        v-if="petOverlayState.enabled && (petOverlayVisible || petOverlayState.hidden)"
        :loading="petOverlayPending === 'restore'"
        :disabled="busy"
        @click="sendPetOverlayCommand('restore')"
      >
        收回到盒子
      </n-button>
      <n-button
        type="primary"
        secondary
        :loading="petOverlayPending === 'show' || petOverlayPending === 'hide'"
        :disabled="busy || !petOverlayState.enabled"
        @click="toggleWindow"
      >
        {{ petOverlayVisible ? '暂时隐藏' : petOverlayState.hidden ? '恢复显示' : '显示悬浮宠物' }}
      </n-button>
    </template>

    <template #after>
      <!-- ~ 悬浮偏好和恢复方式 -->
      <!-- * 说明：桌面宠物无法点击时，仍可在此关闭穿透或恢复显示 -->
      <!-- * 交互：更改一项后等待确认，失败时可重新操作 -->
      <!-- * 依赖：原生层确认当前平台支持悬浮后才展示设置 -->
      <!-- * 边界：快捷键冲突时不引导用户继续使用失效的组合键 -->
      <template v-if="petOverlayState?.supported">
        <ul class="pet-settings">
          <li
            v-for="option in settings"
            :key="option.key"
            class="pet-setting"
            :class="{'is-size': option.key === 'size'}"
          >
            <div class="pet-setting-copy">
              <span :id="`pet-setting-${option.key}`">{{ option.label }}</span>
              <span :id="`pet-setting-${option.key}-hint`">{{ option.description }}</span>
            </div>
            <!-- ~ 悬浮球尺寸 -->
            <!-- * 说明：圆点按球径同比缩放，文字和像素值共同标明档位。 -->
            <!-- * 交互：整段可选，提交期间暂停重复操作。 -->
            <!-- * 依赖：与悬浮窗口共用 petSizes，当前档位来自桌面状态。 -->
            <!-- * 边界：悬浮界面按档位联动，盒子主窗的界面缩放保持不变。 -->
            <n-radio-group
              v-if="option.key === 'size'"
              name="pet-overlay-size"
              size="small"
              class="pet-size-picker"
              aria-labelledby="pet-setting-size"
              aria-describedby="pet-setting-size-hint"
              :aria-busy="petOverlayPending === 'size'"
              :disabled="settingDisabled('size')"
              :value="petOverlayState.size"
              @update:value="selectSize"
            >
              <n-radio-button v-for="size in petSizes" :key="size.value" :value="size.value">
                <span class="pet-size-option">
                  <span class="pet-size-dot" :style="{width: size.ball / 6 + 'px'}" aria-hidden="true" />
                  {{ size.label }}
                  <span class="pet-size-diameter">{{ size.ball }} px</span>
                </span>
              </n-radio-button>
            </n-radio-group>
            <n-switch
              v-else
              size="small"
              :aria-labelledby="`pet-setting-${option.key}`"
              :aria-describedby="`pet-setting-${option.key}-hint`"
              :loading="petOverlayPending === option.key"
              :disabled="settingDisabled(option.key)"
              :value="petOverlayState?.[option.key] ?? false"
              @update:value="sendPetOverlayCommand(option.key, Boolean($event))"
            />
          </li>
        </ul>
        <p v-if="connected && petOverlayState.shortcutError" class="pet-notice is-warning" role="alert">
          {{ petOverlayState.shortcutError }}。可在游戏设置中恢复显示或关闭鼠标穿透。
        </p>
        <div v-else-if="connected && petOverlayState.enabled" class="pet-shortcuts" aria-label="悬浮宠物全局快捷键">
          <span><kbd>{{ shortcutPrefix }}+P</kbd> 暂时隐藏或恢复</span>
          <span><kbd>{{ shortcutPrefix }}+O</kbd> 悬浮时切换鼠标穿透</span>
          <span v-if="!petOverlayVisible && !petOverlayState.hidden">快捷键被占用时自动加按 Shift。</span>
        </div>
        <p v-if="petOverlayState.error" class="pet-notice" role="alert">{{ petOverlayState.error }}</p>
      </template>
      <p v-if="petOverlayCommandError" class="pet-notice" role="alert">{{ petOverlayCommandError }}</p>
    </template>
  </SettingsSection>
</template>

<style scoped lang="scss">
.pet-window-status {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 4px 10px;
  min-height: var(--ds-settings-control-height, 34px);
  padding: 4px 10px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 4px;
  background: var(--ds-bg-panel);
  color: var(--ds-text-secondary);
  font-size: 12px;

  strong {
    color: var(--ds-text-primary);
    font-weight: 700;
  }
}

.pet-settings {
  margin: 8px 0 0;
  padding: 0;
  list-style: none;
}

.pet-setting {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 12px;
  min-height: 40px;
  padding: 7px 2px;
  border-top: 1px solid var(--ds-border-subtle);
  font-size: 13px;
}

.pet-setting-copy {
  display: flex;
  min-width: 0;
  flex-wrap: wrap;
  align-items: baseline;
  gap: 2px 10px;
  color: var(--ds-text-primary);

  span + span {
    color: var(--ds-text-secondary);
    font-size: 12px;
  }
}

.pet-setting :deep(.n-switch),
.pet-size-picker {
  flex: none;
}

// 沿用单选按钮的主题、选中和焦点样式，仅用不同比例的圆点补充尺寸信息。
.pet-size-option {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  white-space: nowrap;
  vertical-align: middle;
}

.pet-size-dot {
  aspect-ratio: 1;
  border-radius: 50%;
  background: currentColor;
}

.pet-size-diameter {
  font-family: var(--ds-font-display);
  font-size: 12px;
  font-variant-numeric: tabular-nums;
}

// 窄内容区先让整组选择器换行，再收起辅助读数，避免拆散三档。
@container settings-page (max-width: 540px) {
  .pet-setting.is-size {
    flex-direction: column;
    align-items: flex-start;
    gap: 6px;
  }
}

@container settings-page (max-width: 320px) {
  .pet-size-diameter {
    display: none;
  }
}

.pet-shortcuts {
  display: flex;
  flex-wrap: wrap;
  gap: 6px 16px;
  padding: 8px 2px 0;
  border-top: 1px solid var(--ds-border-subtle);
  color: var(--ds-text-secondary);
  font-size: 12px;

  kbd {
    white-space: nowrap;
    margin-inline-end: 4px;
    color: var(--ds-text-primary);
  }
}

.pet-notice {
  margin: 6px 0 0;
  color: var(--ds-error);
  font-size: 12px;
  overflow-wrap: anywhere;

  &.is-warning {
    color: var(--ds-warning);
  }
}
</style>

<script setup lang="ts">
import { RotateCcw } from '@lucide/vue';
import { useMessage } from 'naive-ui';
import { computed, onMounted, ref } from 'vue';
import {
  DISPLAY_SCALE_MODE_AUTO,
  useDisplayScale,
  type DisplayScaleMode,
} from '../../../composables/useDisplayScale';
import { formatErrorMessage } from '../../../utils/format';
import SettingsSection, { type SettingsHintTone } from './section.vue';

interface ScaleOptionItem {
  readonly value: DisplayScaleMode;
  readonly label: string;
  readonly isAuto: boolean;
  readonly percent: number | null;
  readonly isRecommended: boolean;
  readonly ariaLabel: string;
  readonly title: string;
}

const message = useMessage();
const {
  scaleMode,
  effectivePercent,
  recommendedPercent,
  scalePresets,
  screenInfo,
  screenSummary,
  isAutoDisplayScale,
  nativeSupported,
  displayScaleReady,
  savingDisplayScale,
  loadDisplayScale,
  setDisplayScale,
  resetDisplayScaleToAuto,
} = useDisplayScale();

const optionButtons = ref<Array<HTMLButtonElement | null>>([]);
const isBusy = computed(() => !displayScaleReady.value || savingDisplayScale.value);

// =============== 预设档位组装 ===============
// 说明：首项为面向高分屏自动推导的“自动”档位，其余按后端预设升序展开；
//       当屏幕命中高分屏推荐倍率（>100%）时，在对应固定档位上标注推荐指示点。
const scaleOptions = computed<ScaleOptionItem[]>(() => {
  const rec = recommendedPercent.value;
  const autoItem: ScaleOptionItem = {
    value: DISPLAY_SCALE_MODE_AUTO,
    label: '自动',
    isAuto: true,
    percent: null,
    isRecommended: false,
    ariaLabel: `自动适配（当前推荐 ${rec}%）`,
    title: `按当前显示器分辨率自动适配（当前推荐 ${rec}%）`,
  };
  const fixedItems = scalePresets.value.map<ScaleOptionItem>((percent) => {
    const isRec = rec > 100 && percent === rec;
    return {
      value: String(percent),
      label: `${percent}%`,
      isAuto: false,
      percent,
      isRecommended: isRec,
      ariaLabel: isRec ? `${percent}%（当前屏幕推荐）` : `${percent}%`,
      title: isRec ? `固定缩放 ${percent}%（当前高分屏推荐）` : `固定缩放 ${percent}%`,
    };
  });
  return [autoItem, ...fixedItems];
});

// =============== 副标读数与说明文案 ===============
// 说明：标题行右侧展示当前生效倍率与显示器物理规格，下方提示行说明生效状态与快捷键。
const currentScaleBadge = computed(() => {
  if (!displayScaleReady.value) {
    return '读取中';
  }
  return isAutoDisplayScale.value
    ? `自动 · ${effectivePercent.value}%`
    : `${effectivePercent.value}%`;
});

const hint = computed<{ readonly text: string; readonly tone: SettingsHintTone }>(() => {
  if (!displayScaleReady.value) {
    return { text: '正在检测当前屏幕分辨率与界面缩放偏好…', tone: 'muted' };
  }
  if (!nativeSupported.value) {
    return {
      text: '当前处于预览环境，缩放设置已保存，完整原生缩放将在桌面端生效。',
      tone: 'warning',
    };
  }
  if (isAutoDisplayScale.value) {
    if (screenInfo.value?.highDpi && recommendedPercent.value > 100) {
      return {
        text: `已针对高分辨率屏幕自动缩放至 ${effectivePercent.value}%；支持 Ctrl + / - 调节，Ctrl + 0 恢复自动。`,
        tone: 'muted',
      };
    }
    return {
      text: '当前屏幕按 100% 标准显示，移至 2K/4K 高分屏时自动适配；支持 Ctrl + / - / 0 快捷调节。',
      tone: 'muted',
    };
  }
  return {
    text: `已固定为 ${effectivePercent.value}% 缩放（当前屏幕推荐 ${recommendedPercent.value}%）；支持 Ctrl + / - 调节，Ctrl + 0 恢复自动。`,
    tone: 'muted',
  };
});

// =============== 档位切换与键盘导航 ===============
// 说明：点选或方向键切换后立即应用原生 WebView2 缩放并持久化，失败时由后端回读状态并弹出错误提示。
const selectScaleMode = async (mode: DisplayScaleMode): Promise<void> => {
  if (isBusy.value || scaleMode.value === mode) {
    return;
  }
  try {
    await setDisplayScale(mode);
  } catch (error) {
    message.error(`界面缩放保存失败：${formatErrorMessage(error)}`);
  }
};

const handleResetAuto = async (): Promise<void> => {
  if (isBusy.value || isAutoDisplayScale.value) {
    return;
  }
  try {
    await resetDisplayScaleToAuto();
  } catch (error) {
    message.error(`恢复自动缩放失败：${formatErrorMessage(error)}`);
  }
};

// 说明：符合 WAI-ARIA radiogroup 键盘约定，支持左右/上下方向键及 Home/End 切换档位并同步焦点。
const handleOptionKeydown = (event: KeyboardEvent, index: number): void => {
  const options = scaleOptions.value;
  if (options.length === 0) {
    return;
  }
  let nextIndex = -1;
  if (event.key === 'ArrowRight' || event.key === 'ArrowDown') {
    nextIndex = (index + 1) % options.length;
  } else if (event.key === 'ArrowLeft' || event.key === 'ArrowUp') {
    nextIndex = (index - 1 + options.length) % options.length;
  } else if (event.key === 'Home') {
    nextIndex = 0;
  } else if (event.key === 'End') {
    nextIndex = options.length - 1;
  }
  if (nextIndex < 0) {
    return;
  }
  event.preventDefault();
  optionButtons.value[nextIndex]?.focus();
  void selectScaleMode(options[nextIndex].value);
};

onMounted(() => {
  // 进入全局设置页时主动刷新当前显示器信息，确保拖拽跨屏或修改 Windows 缩放后读数最新。
  void loadDisplayScale({ force: true });
});
</script>

<template>
  <!-- ~ 界面缩放设置 -->
  <!-- * 说明：面向 2K/4K 高分辨率玩家的整窗缩放预设切换，展示当前生效倍率与显示器规格 -->
  <!-- * 交互：点击预设档位或使用方向键立即应用原生缩放并保存；右侧“默认”一键恢复自动适配 -->
  <!-- * 依赖：复用 SettingsSection 外壳与 useDisplayScale 共享状态 -->
  <!-- * 边界：窄视口下分段条自动折行不溢出；初始化或保存期间禁用交互，预览环境给出降级提示 -->
  <SettingsSection id="settings-display-scale" title="界面缩放" :hint-tone="hint.tone">
    <template #extra>
      <div class="scale-telemetry" aria-live="polite">
        <span
          class="scale-telemetry-current"
          :class="{
            'type-display': !isAutoDisplayScale && displayScaleReady,
            'is-scaled': effectivePercent > 100,
          }"
        >
          {{ currentScaleBadge }}
        </span>
        <span v-if="screenSummary" class="scale-telemetry-sep" aria-hidden="true">/</span>
        <span v-if="screenSummary" class="scale-telemetry-screen type-mono" :title="screenSummary">
          {{ screenSummary }}
        </span>
      </div>
    </template>

    <div
      class="scale-track"
      :class="{ 'is-busy': isBusy }"
      role="radiogroup"
      aria-labelledby="settings-display-scale-title"
      aria-describedby="settings-display-scale-hint"
      :aria-busy="isBusy"
    >
      <button
        v-for="(item, index) in scaleOptions"
        :key="item.value"
        :ref="(el) => { optionButtons[index] = el as HTMLButtonElement | null }"
        type="button"
        role="radio"
        class="scale-option ds-bracket-hover"
        :class="{
          'is-active': scaleMode === item.value,
          'is-recommended': item.isRecommended,
          'type-display': !item.isAuto,
        }"
        :aria-checked="scaleMode === item.value"
        :aria-label="item.ariaLabel"
        :title="item.title"
        :tabindex="scaleMode === item.value ? 0 : -1"
        :disabled="isBusy"
        @click="selectScaleMode(item.value)"
        @keydown="handleOptionKeydown($event, index)"
      >
        <span class="scale-option-label">{{ item.label }}</span>
        <span v-if="item.isRecommended" class="scale-rec-dot" aria-hidden="true" />
      </button>
    </div>

    <n-button :disabled="isAutoDisplayScale || isBusy" @click="handleResetAuto">
      <template #icon>
        <RotateCcw :size="15" :stroke-width="1.8" />
      </template>
      默认
    </n-button>

    <template #hint>
      <span :title="hint.text">{{ hint.text }}</span>
    </template>
  </SettingsSection>
</template>

<style scoped lang="scss">
// =============== 标题行显示器遥测信息 ===============
.scale-telemetry {
  display: inline-flex;
  align-items: baseline;
  gap: 6px;
  min-width: 0;
  margin-left: auto;
  font-size: 11px;
  line-height: 16px;
}

.scale-telemetry-current {
  flex-shrink: 0;
  color: var(--ds-text-secondary);
  font-weight: 600;
  font-variant-numeric: tabular-nums;
  white-space: nowrap;

  &.is-scaled {
    color: var(--ds-brand);
  }
}

.scale-telemetry-sep {
  flex-shrink: 0;
  color: var(--ds-text-disabled);
}

.scale-telemetry-screen {
  overflow: hidden;
  color: var(--ds-text-muted);
  text-overflow: ellipsis;
  white-space: nowrap;
}

// =============== 分段档位轨道 ===============
.scale-track {
  --scale-bg: var(--ds-bg-panel-elevated);
  display: grid;
  box-sizing: border-box;
  grid-template-columns: repeat(7, minmax(0, 1fr));
  min-height: var(--ds-settings-control-height, 34px);
  padding: 2px;
  gap: 2px;
  border: 1px solid var(--ds-border-default);
  border-radius: 4px;
  background: var(--scale-bg);
  transition:
    border-color 180ms ease,
    opacity 180ms ease;

  &:hover:not(.is-busy) {
    border-color: color-mix(in srgb, var(--ds-border-strong) 70%, var(--ds-border-default));
  }

  &.is-busy {
    opacity: 0.72;
  }
}

:root[data-theme='dark'] .scale-track {
  --scale-bg: var(--ds-bg-panel);
}

.scale-option {
  --bracket-size: 8px;
  --bracket-width: 1px;
  --bracket-inset: 0px;
  position: relative;
  display: inline-flex;
  box-sizing: border-box;
  align-items: center;
  justify-content: center;
  min-width: 0;
  height: calc(var(--ds-settings-control-height, 34px) - 6px);
  padding: 0 6px;
  border: 1px solid transparent;
  border-radius: 3px;
  background: transparent;
  color: var(--ds-text-secondary);
  font-size: 12px;
  font-weight: 500;
  line-height: 1;
  white-space: nowrap;
  appearance: none;
  cursor: pointer;
  transition:
    color 160ms ease,
    background-color 160ms ease,
    border-color 160ms ease,
    transform 100ms ease;

  &:hover:not(:disabled):not(.is-active) {
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }

  &:active:not(:disabled) {
    transform: scale(0.98);
  }

  &:disabled {
    cursor: wait;
  }

  &.is-active {
    --bracket-color: var(--ds-brand);
    border-color: color-mix(in srgb, var(--ds-brand) 30%, transparent);
    background: color-mix(in srgb, var(--ds-brand) 10%, var(--scale-bg));
    color: var(--ds-text-primary);
    font-weight: 700;
  }
}

:root[data-theme='dark'] .scale-option.is-active {
  border-color: color-mix(in srgb, var(--ds-brand) 38%, transparent);
  background: color-mix(in srgb, var(--ds-brand) 14%, var(--scale-bg));
  color: var(--ds-brand);
}

.scale-option-label {
  position: relative;
  z-index: 1;
}

// 高分屏自动推荐的固定档位右上角微光指示点，便于用户识别与屏幕匹配的倍率。
.scale-rec-dot {
  position: absolute;
  top: 4px;
  right: 4px;
  z-index: 1;
  width: 4px;
  height: 4px;
  border-radius: 50%;
  background: var(--ds-brand);
  opacity: 0.72;
  pointer-events: none;
}

.scale-option.is-active .scale-rec-dot {
  opacity: 1;
}

// =============== 窄视口响应 ===============
@container settings-page (max-width: 560px) {
  .scale-telemetry-sep,
  .scale-telemetry-screen {
    display: none;
  }
}

@container settings-page (max-width: 460px) {
  .scale-track {
    grid-template-columns: repeat(4, minmax(0, 1fr));
  }

  .scale-option {
    height: 30px;
    padding: 0 4px;
  }
}
</style>

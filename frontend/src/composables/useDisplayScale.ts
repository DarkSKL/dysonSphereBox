import { computed, readonly, ref } from 'vue';
import {
  GetDisplayScaleState,
  SetDisplayScale,
  SyncAutoDisplayScale,
} from '../../wailsjs/go/system/DisplayService';
import type { display } from '../../wailsjs/go/models';

export const DEFAULT_DISPLAY_SCALE_PRESETS = [100, 115, 125, 150, 175, 200] as const;
export const DISPLAY_SCALE_MODE_AUTO = 'auto' as const;

export type DisplayScaleMode = typeof DISPLAY_SCALE_MODE_AUTO | string;

export interface DisplayScreenSnapshot {
  readonly physicalWidth: number;
  readonly physicalHeight: number;
  readonly logicalWidth: number;
  readonly logicalHeight: number;
  readonly osScalePercent: number;
  readonly highDpi: boolean;
}

export interface DisplayScaleFeedback {
  readonly mode: DisplayScaleMode;
  readonly effectivePercent: number;
  readonly recommendedPercent: number;
  readonly changed: boolean;
  readonly boundary?: 'min' | 'max';
  readonly nativeSupported: boolean;
}

export interface DisplayScaleShortcutCallbacks {
  readonly onFeedback?: (feedback: DisplayScaleFeedback) => void;
  readonly onError?: (error: unknown) => void;
}

// =============== 模块共享缩放状态 ===============
// 说明：集中维护全应用唯一的界面缩放模式、生效倍率、预设档位与当前显示器参数。
// 使用：由 App.vue 启动加载，MainLayout.vue 挂载全局快捷键与跨屏同步，全局设置页读写展示。
const scaleMode = ref<DisplayScaleMode>(DISPLAY_SCALE_MODE_AUTO);
const effectivePercent = ref<number>(100);
const recommendedPercent = ref<number>(100);
const scalePresets = ref<readonly number[]>([...DEFAULT_DISPLAY_SCALE_PRESETS]);
const screenInfo = ref<DisplayScreenSnapshot | null>(null);
const nativeSupported = ref<boolean>(true);
const displayScaleReady = ref<boolean>(false);
const savingDisplayScale = ref<boolean>(false);

let initialLoadPromise: Promise<void> | null = null;
let autoSyncPromise: Promise<void> | null = null;
// 缩放切换代次：覆盖异步保存与 WebView2 缩放全过程，避免快速连按快捷键或重复点击导致旧响应反写。
let changeSequence = 0;
// 记录连按快捷键期间的最新目标倍率，确保连续步进沿着目标档位推进。
let pendingEffectivePercent: number | null = null;

// =============== 状态映射与文案格式化 ===============
// 说明：把后端返回的 display.State 归一化写入响应式状态，并对缺失字段做兜底保护。
function applyDisplayState(state: display.State): void {
  const presets = Array.isArray(state.presets) && state.presets.length > 0
    ? state.presets.filter((value) => Number.isFinite(value) && value > 0)
    : [...DEFAULT_DISPLAY_SCALE_PRESETS];
  scalePresets.value = presets.length > 0 ? presets : [...DEFAULT_DISPLAY_SCALE_PRESETS];
  scaleMode.value = state.mode === DISPLAY_SCALE_MODE_AUTO || state.mode ? state.mode : DISPLAY_SCALE_MODE_AUTO;
  recommendedPercent.value = state.recommendedPercent > 0 ? state.recommendedPercent : 100;
  effectivePercent.value = state.effectivePercent > 0 ? state.effectivePercent : recommendedPercent.value;
  nativeSupported.value = Boolean(state.nativeSupported);
  if (state.screen) {
    screenInfo.value = {
      physicalWidth: state.screen.physicalWidth || 0,
      physicalHeight: state.screen.physicalHeight || 0,
      logicalWidth: state.screen.logicalWidth || 0,
      logicalHeight: state.screen.logicalHeight || 0,
      osScalePercent: state.screen.osScalePercent || 100,
      highDpi: Boolean(state.screen.highDpi),
    };
  }
}

/** 格式化当前显示器物理分辨率与操作系统缩放信息，用于设置页副标与说明行。 */
export function formatDisplayScreenSummary(screen: DisplayScreenSnapshot | null): string {
  if (!screen || screen.physicalWidth <= 0 || screen.physicalHeight <= 0) {
    return '';
  }
  return `${screen.physicalWidth}×${screen.physicalHeight} · 系统 ${screen.osScalePercent}%`;
}

// =============== 状态加载与跨屏同步 ===============
// 说明：首次挂载读取持久化偏好与当前屏状态；force=true 时同步刷新当前屏检测结果。
// 边界：纯浏览器预览缺少 Wails 绑定时静默降级为 nativeSupported=false，不阻塞界面渲染。
async function loadDisplayScale(options?: { readonly force?: boolean }): Promise<void> {
  if (options?.force) {
    await syncAutoDisplayScale();
    return;
  }
  if (!initialLoadPromise) {
    const startSeq = changeSequence;
    // 将桌面桥未就绪时的同步异常也交给回退分支，确保缩放状态完成初始化。
    initialLoadPromise = Promise.resolve()
      .then(() => GetDisplayScaleState())
      .then((state) => {
        if (startSeq === changeSequence) {
          applyDisplayState(state);
        }
      })
      .catch(() => {
        if (startSeq === changeSequence) {
          scaleMode.value = DISPLAY_SCALE_MODE_AUTO;
          effectivePercent.value = 100;
          recommendedPercent.value = 100;
          nativeSupported.value = false;
        }
      })
      .finally(() => {
        displayScaleReady.value = true;
      });
  }
  await initialLoadPromise;
}

// 说明：在窗口回焦、跨显示器移动或重新打开设置页时刷新显示器规格，并在自动模式下同步缩放倍率。
// 边界：正在保存手动切换时跳过同步；并发调用复用同一在途请求。
async function syncAutoDisplayScale(): Promise<void> {
  if (savingDisplayScale.value) {
    return;
  }
  if (autoSyncPromise) {
    await autoSyncPromise;
    return;
  }
  const startSeq = changeSequence;
  autoSyncPromise = SyncAutoDisplayScale()
    .then((state) => {
      if (startSeq === changeSequence) {
        applyDisplayState(state);
      }
    })
    .catch(() => {
      // 非致命同步失败保留上次已知状态，由用户主动切换或下次聚焦再同步。
    })
    .finally(() => {
      displayScaleReady.value = true;
      autoSyncPromise = null;
    });
  await autoSyncPromise;
}

// =============== 档位切换与快捷步进 ===============
// 说明：提交目标模式到后端应用原生 WebView2 缩放并持久化；仅最新代次允许提交结果与释放忙态。
// 边界：保存失败时回读后端真实状态以保证设置页与窗口倍率一致，再将错误抛给调用方提示。
async function setDisplayScale(mode: DisplayScaleMode): Promise<DisplayScaleFeedback> {
  const normalizedTarget = mode.trim() || DISPLAY_SCALE_MODE_AUTO;
  const targetEffective = normalizedTarget === DISPLAY_SCALE_MODE_AUTO
    ? recommendedPercent.value
    : Number(normalizedTarget) || effectivePercent.value;
  const previousMode = scaleMode.value;
  const previousEffective = effectivePercent.value;

  const sequence = ++changeSequence;
  pendingEffectivePercent = targetEffective;
  savingDisplayScale.value = true;

  try {
    const nextState = await SetDisplayScale(normalizedTarget);
    if (sequence === changeSequence) {
      applyDisplayState(nextState);
      pendingEffectivePercent = null;
    }
    return {
      mode: nextState.mode,
      effectivePercent: nextState.effectivePercent,
      recommendedPercent: nextState.recommendedPercent,
      changed: previousMode !== nextState.mode || previousEffective !== nextState.effectivePercent,
      nativeSupported: Boolean(nextState.nativeSupported),
    };
  } catch (error) {
    if (sequence === changeSequence) {
      pendingEffectivePercent = null;
      try {
        const latest = await GetDisplayScaleState();
        if (sequence === changeSequence) {
          applyDisplayState(latest);
        }
      } catch {
        // 回读失败时保留当前内存快照，错误交由调用方呈现。
      }
    }
    throw error;
  } finally {
    if (sequence === changeSequence) {
      savingDisplayScale.value = false;
      displayScaleReady.value = true;
    }
  }
}

// 说明：按预设档位向上或向下步进一级；当前处于自动模式时，以当前实际生效倍率为起点步进为对应固定档位。
async function stepDisplayScale(direction: 1 | -1): Promise<DisplayScaleFeedback> {
  const presets = scalePresets.value;
  const anchor = pendingEffectivePercent ?? effectivePercent.value;
  let nextPreset: number | undefined;

  if (direction > 0) {
    nextPreset = presets.find((value) => value > anchor);
    if (nextPreset === undefined) {
      return {
        mode: scaleMode.value,
        effectivePercent: anchor,
        recommendedPercent: recommendedPercent.value,
        changed: false,
        boundary: 'max',
        nativeSupported: nativeSupported.value,
      };
    }
  } else {
    for (let index = presets.length - 1; index >= 0; index -= 1) {
      if (presets[index] < anchor) {
        nextPreset = presets[index];
        break;
      }
    }
    if (nextPreset === undefined) {
      return {
        mode: scaleMode.value,
        effectivePercent: anchor,
        recommendedPercent: recommendedPercent.value,
        changed: false,
        boundary: 'min',
        nativeSupported: nativeSupported.value,
      };
    }
  }

  return setDisplayScale(String(nextPreset));
}

// 说明：恢复为“自动”推荐模式；若当前已是自动模式，仍主动触发一次屏幕同步并返回当前有效倍率。
async function resetDisplayScaleToAuto(): Promise<DisplayScaleFeedback> {
  if (scaleMode.value === DISPLAY_SCALE_MODE_AUTO && pendingEffectivePercent === null) {
    await syncAutoDisplayScale();
    return {
      mode: scaleMode.value,
      effectivePercent: effectivePercent.value,
      recommendedPercent: recommendedPercent.value,
      changed: false,
      nativeSupported: nativeSupported.value,
    };
  }
  return setDisplayScale(DISPLAY_SCALE_MODE_AUTO);
}

// =============== 全局快捷键与跨屏监听 ===============
// 说明：统一注册 Ctrl + / Ctrl - / Ctrl 0 全局缩放快捷键，并在跨屏拖拽导致 screen 尺寸变化时同步自动缩放。
// 边界：使用微任务延迟读取 event.defaultPrevented，确保工厂总线表等局部页面对同类快捷键优先接管，不冲突。
export function installDisplayScaleShortcuts(callbacks?: DisplayScaleShortcutCallbacks): () => void {
  let lastScreenKey = `${window.screen.width}x${window.screen.height}`;
  let resizeSyncTimer: number | null = null;

  const handleKeydown = (event: KeyboardEvent): void => {
    if (event.defaultPrevented || event.isComposing || event.altKey || !(event.ctrlKey || event.metaKey)) {
      return;
    }

    let action: 'in' | 'out' | 'reset' | null = null;
    if (event.key === '+' || event.key === '=' || event.code === 'Equal' || event.code === 'NumpadAdd') {
      action = 'in';
    } else if (
      !event.shiftKey
      && (event.key === '-' || event.code === 'Minus' || event.code === 'NumpadSubtract')
    ) {
      action = 'out';
    } else if (
      !event.shiftKey
      && (event.key === '0' || event.code === 'Digit0' || event.code === 'Numpad0')
    ) {
      action = 'reset';
    }

    if (!action) {
      return;
    }

    queueMicrotask(() => {
      if (event.defaultPrevented) {
        return;
      }
      const task = action === 'in'
        ? stepDisplayScale(1)
        : action === 'out'
          ? stepDisplayScale(-1)
          : resetDisplayScaleToAuto();
      void task
        .then((feedback) => {
          callbacks?.onFeedback?.(feedback);
        })
        .catch((error) => {
          callbacks?.onError?.(error);
        });
    });
  };

  // 说明：仅在 window.screen 尺寸变化（跨显示器移动或系统分辨率变更）时防抖同步，
  // 避免普通窗口拖动或缩放引发的 resize 产生无意义调用。
  const handleResize = (): void => {
    const nextScreenKey = `${window.screen.width}x${window.screen.height}`;
    if (nextScreenKey === lastScreenKey) {
      return;
    }
    lastScreenKey = nextScreenKey;
    if (resizeSyncTimer !== null) {
      window.clearTimeout(resizeSyncTimer);
    }
    resizeSyncTimer = window.setTimeout(() => {
      resizeSyncTimer = null;
      void syncAutoDisplayScale();
    }, 240);
  };

  window.addEventListener('keydown', handleKeydown);
  window.addEventListener('resize', handleResize);

  return () => {
    window.removeEventListener('keydown', handleKeydown);
    window.removeEventListener('resize', handleResize);
    if (resizeSyncTimer !== null) {
      window.clearTimeout(resizeSyncTimer);
      resizeSyncTimer = null;
    }
  };
}

/** 提供全局设置页、应用入口与快捷键共用的界面缩放偏好状态与操作。 */
export function useDisplayScale() {
  const isAutoDisplayScale = computed(() => scaleMode.value === DISPLAY_SCALE_MODE_AUTO);
  const screenSummary = computed(() => formatDisplayScreenSummary(screenInfo.value));

  return {
    scaleMode: readonly(scaleMode),
    effectivePercent: readonly(effectivePercent),
    recommendedPercent: readonly(recommendedPercent),
    scalePresets: readonly(scalePresets),
    screenInfo: readonly(screenInfo),
    screenSummary,
    isAutoDisplayScale,
    nativeSupported: readonly(nativeSupported),
    displayScaleReady: readonly(displayScaleReady),
    savingDisplayScale: readonly(savingDisplayScale),
    loadDisplayScale,
    syncAutoDisplayScale,
    setDisplayScale,
    stepDisplayScale,
    resetDisplayScaleToAuto,
  };
}

import { isPetState, type PetAction, type PetState } from './catalog';
import { isPetShape, type PetShape } from './orb-shapes';
import { mix } from './orb-surface';
import type { PetTheme } from './palette';
import { createRenderer, type Appearance } from './renderer';
import { Timeline } from './timeline';

// =============== 宿主接入 ===============
// 说明：主窗和悬浮页共用同一套表情与画布时钟，各自决定交互方式和可见性。
export { stateLabels, type PetAction, type PetState } from './catalog';
export type { PetShape } from './orb-shapes';
export { petPalettes } from './palette';
export type { PetTheme } from './palette';

export interface PetOptions {
  /** 调试预览按帧读取播放倍率；普通宿主沿用实时速度。 */
  playbackRate?: () => number;
  theme?: PetTheme;
  motionEnabled?: boolean;
  /** 为桌面悬浮球启用独立镜片高光和小尺寸超采样。 */
  instrument?: boolean;
  /** 首帧就绘制指定的表情，避免睡眠启动时短暂睁眼。 */
  initialState?: PetState | null;
  /** 快捷栏只需要显示中的表情和实际动效偏好。未提供时不维护回调状态。 */
  onStatus?: (state: PetState, reduced: boolean) => void;
  /** 日常陪伴默认会在长时间无交互后入睡，手动控制睡眠的宿主可关闭。 */
  autoSleep?: boolean;
  /** 向同场景的光效提供眼睛亮度和相对球半径的悬浮高度，不改变动作。 */
  onFrame?: (power: number, lift: number) => void;
}

/** 宿主管理事件和元素生命周期，各实例独立持有动画时钟。 */
export interface Pet {
  setTheme(theme: PetTheme): void;
  /** 应用关闭动画或系统要求减少动态效果时，保留一帧当前业务状态。 */
  setMotionEnabled(enabled: boolean): void;
  /** 指定表情从头播放，传入空值恢复日常陪伴。 */
  setState(id: PetState | null): void;
  /** 从清醒状态逐渐入睡，切换表情或恢复陪伴可以中断。 */
  sleep(): void;
  /** 指定上半球图形，auto 和 none 均不叠加手选图形。 */
  setShape(id: PetShape): void;
  setOutline(value: boolean): void;
  setPaused(value: boolean): void;
  /** 悬浮球进入高亮；连续传入 true 时提示选中了另一项。 */
  setExcitation(value: boolean): void;
  trigger(id: PetAction): void;
  /** 屏幕坐标归一化到 [-1, 1]，向右、向下为正。 */
  setGaze(x: number, y: number): void;
  /** 桌面拖动时传入归一化速度，松手后传零使球面回正。 */
  setDragDirection(x: number, y: number): void;
  clearGaze(): void;
  destroy(): void;
}

const excitationDuration = .18;

/** 宿主负责设置画布的 CSS 尺寸和绑定指针事件。 */
export function createPet(canvas: HTMLCanvasElement, options: PetOptions = {}): Pet {
  const doc = canvas.ownerDocument;
  const view = doc.defaultView ?? window;
  const motion = view.matchMedia('(prefers-reduced-motion: reduce)');
  const timeline = new Timeline(options.autoSleep);
  if (options.initialState !== undefined) timeline.select(options.initialState);
  const instrument = options.instrument ?? false;
  const draw = createRenderer(canvas, instrument, options.onFrame);

  const appearance: Appearance = {
    theme: options.theme ?? 'light', shape: 'auto', outline: false, excitation: 0, backingScale: 1,
  };
  let motionEnabled = options.motionEnabled ?? true;
  let paused = false;
  let reduced = !motionEnabled || motion.matches;
  let destroyed = false;
  let inView = true;
  let ready = false;
  let frameId: number | undefined;
  let previousTime: number | undefined;
  let resolution: MediaQueryList | undefined;

  // =============== 仪表增亮 ===============
  // 说明：复用表情的虚拟时钟。暂停或减少动态效果时直接绘制目标亮度。
  let excited = false;
  let excitationStart = 0;
  let excitationAge = excitationDuration;

  function advanceExcitation(delta: number): void {
    excitationAge = Math.min(excitationDuration, excitationAge + delta);
    const t = excitationAge / excitationDuration;
    const progress = t * t * (3 - 2 * t);
    const cue = excited ? .27 * Math.sin(Math.PI * t) ** 2 : 0;
    appearance.excitation = Math.min(1.27, mix(excitationStart, Number(excited), progress) + cue);
  }

  // =============== 渲染调度 ===============
  // 说明：仅在首帧、表情变化或动效偏好变化时回报，主题与暂停只影响绘制。
  let reportedState: PetState | undefined;
  let reportedReduced: boolean | undefined;

  function notify(): void {
    if (destroyed || !options.onStatus) return;
    const state = timeline.displayState(reduced);
    if (reportedState === state && reportedReduced === reduced) return;
    reportedState = state;
    reportedReduced = reduced;
    options.onStatus(state, reduced);
  }

  function visible(): boolean {
    return !destroyed && !doc.hidden && inView && ready;
  }

  function running(): boolean {
    return visible() && !paused && !reduced;
  }

  function paint(): void {
    draw(timeline.frame(reduced), appearance);
  }

  // 宿主可在 onFrame 内暂停或销毁，回调结束后再检查是否仍需下一帧。
  function schedule(): void {
    if (frameId === undefined && running()) frameId = view.requestAnimationFrame(tick);
  }

  function tick(now: number): void {
    frameId = undefined;
    if (!running()) {
      previousTime = undefined;
      return;
    }
    const rate = options.playbackRate?.() ?? 1;
    const elapsed = Math.max(0, now - (previousTime ?? now)) / 1000;
    const delta = elapsed * (Number.isFinite(rate) ? Math.max(0, rate) : 1);
    previousTime = now;
    timeline.tick(delta);
    if (excitationAge < excitationDuration) advanceExcitation(delta);
    paint();
    schedule();
    notify();
  }

  function refresh(): void {
    if (destroyed) {
      return;
    }
    if (!running()) {
      if (frameId !== undefined) {
        view.cancelAnimationFrame(frameId);
        frameId = undefined;
      }
      previousTime = undefined;
      appearance.excitation = Number(excited);
      excitationAge = excitationDuration;
      if (!visible() || reduced) {
        timeline.clearGaze(true);
      }
    } else {
      schedule();
    }
    if (visible()) {
      paint();
    }
    notify();
  }

  // 在同一次变更中更新动画和宿主状态，避免动画帧提前读到新偏好。
  function onMotionChange(): void {
    const next = !motionEnabled || motion.matches;
    if (destroyed || next === reduced) return;
    timeline.settleMotion(next);
    reduced = next;
    refresh();
  }

  function resize(): void {
    if (destroyed) {
      return;
    }
    // 按布局尺寸分配像素，原地收放时的临时缩放不改变画布清晰度。
    const { clientWidth: width, clientHeight: height } = canvas;
    const wasReady = ready;
    ready = width > 0 && height > 0 && inView && !doc.hidden;
    if (ready) {
      const ratio = view.devicePixelRatio || 1;
      const scale = instrument ? Math.max(2, ratio) : ratio;
      const w = Math.max(1, Math.round(width * scale));
      const h = Math.max(1, Math.round(height * scale));
      // 窗口与布局观察器可能同时通知。重回视口时即使尺寸相同也必须补画首帧。
      if (wasReady && scale === appearance.backingScale && canvas.width === w && canvas.height === h) return;
      appearance.backingScale = scale;
      if (canvas.width !== w) {
        canvas.width = w;
      }
      if (canvas.height !== h) {
        canvas.height = h;
      }
    }
    refresh();
  }

  // 跨显示器移动时 CSS 尺寸可能不变，需要重新监听当前像素比。
  function watchResolution(): void {
    if (destroyed) return;
    resolution?.removeEventListener('change', watchResolution);
    resolution = view.matchMedia(`(resolution: ${view.devicePixelRatio}dppx)`);
    resolution.addEventListener('change', watchResolution);
    resize();
  }

  const sizes = new view.ResizeObserver(resize);
  const visibility = new view.IntersectionObserver((entries) => {
    const entry = entries[entries.length - 1];
    if (!destroyed && entry && inView !== entry.isIntersecting) {
      inView = entry.isIntersecting;
      resize();
    }
  });
  sizes.observe(canvas);
  visibility.observe(canvas);
  doc.addEventListener('visibilitychange', resize);
  view.addEventListener('resize', resize);
  motion.addEventListener('change', onMotionChange);
  watchResolution();

  return {
    setTheme(value) {
      if (appearance.theme === value || destroyed) return;
      appearance.theme = value;
      refresh();
    },
    setMotionEnabled(value) {
      motionEnabled = value;
      onMotionChange();
    },
    setState(id) {
      if (!destroyed && (id === null || isPetState(id))) {
        timeline.select(id);
        refresh();
      }
    },
    sleep() {
      if (destroyed || timeline.fallingAsleep) return;
      // 半醒后只需合上左眼。不可见或关闭动效时，直接切到最终的睡眠表情。
      if (running() && timeline.state !== 'peeking' && timeline.state !== 'sleeping') {
        timeline.fallAsleep();
      } else {
        timeline.select('sleeping');
      }
      refresh();
    },
    setShape(id) {
      if (appearance.shape !== id && isPetShape(id)) {
        appearance.shape = id;
        refresh();
      }
    },
    setOutline(value) {
      if (appearance.outline !== value) {
        appearance.outline = value;
        refresh();
      }
    },
    setPaused(value) {
      if (paused !== value) {
        paused = value;
        refresh();
      }
    },
    setExcitation(value) {
      if (!instrument || destroyed || (!value && !excited)) return;
      excited = value;
      excitationStart = appearance.excitation;
      excitationAge = 0;
      if (!running()) refresh();
    },
    trigger(id) {
      if (running()) {
        timeline.trigger(id);
        refresh();
      }
    },
    setDragDirection(x, y) {
      appearance.dragX = x;
      appearance.dragY = y;
    },
    setGaze(x, y) {
      if (running()) {
        timeline.setGaze(x, y);
        notify();
      }
    },
    clearGaze() {
      timeline.clearGaze(!running());
    },
    destroy() {
      if (destroyed) {
        return;
      }
      destroyed = true;
      if (frameId !== undefined) {
        view.cancelAnimationFrame(frameId);
      }
      sizes.disconnect();
      visibility.disconnect();
      doc.removeEventListener('visibilitychange', resize);
      view.removeEventListener('resize', resize);
      motion.removeEventListener('change', onMotionChange);
      resolution?.removeEventListener('change', watchResolution);
    },
  };
}

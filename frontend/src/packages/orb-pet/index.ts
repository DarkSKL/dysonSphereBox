import { modes, shapes, states, type PetAction, type PetMode, type PetShape, type PetState } from './catalog';
import type { PetTheme } from './palette';
import { createRenderer } from './renderer';
import { Timeline } from './timeline';

export { actions, modes, shapes, states, type PetAction, type PetMode, type PetOption, type PetShape, type PetState } from './catalog';
export { petPalettes } from './palette';
export type { PetTheme } from './palette';

export interface PetOptions {
  theme?: PetTheme;
  motionEnabled?: boolean;
  /** 首帧就绘制指定的表情，避免睡眠启动时短暂睁眼。 */
  initialState?: PetState;
  /** 日常陪伴默认会在长时间无交互后入睡，手动控制睡眠的宿主可关闭。 */
  autoSleep?: boolean;
  /** 向同场景的光效提供眼睛亮度和相对球半径的悬浮高度，不改变动作。 */
  onFrame?: (power: number, lift: number) => void;
}

/** 控件选择与当前表情。暂停和跟随保留用户偏好，系统减少动态效果单独报告。 */
export interface PetStatus {
  readonly theme: PetTheme;
  readonly mode: PetMode;
  readonly state: PetState;
  readonly shape: PetShape;
  readonly outline: boolean;
  readonly follow: boolean;
  readonly paused: boolean;
  readonly reduced: boolean;
  /** “全部动作”从 1 开始计数，其他模式固定为 1 / 1。 */
  readonly step: number;
  readonly total: number;
}

/** 各实例独立持有时钟、播放位置和订阅。 */
export interface Pet {
  setTheme(theme: PetTheme): void;
  /** 应用关闭动画或系统要求减少动态效果时，保留一帧当前业务状态。 */
  setMotionEnabled(enabled: boolean): void;
  setMode(id: PetMode): void;
  /** 进入单项查看，重选同一项从头播放。 */
  setState(id: PetState): void;
  /** 从清醒状态逐渐入睡，再次切换表情或模式可以中断。 */
  sleep(): void;
  /** 接受图形 id、auto（随表情）或 none（关闭）。 */
  setShape(id: PetShape): void;
  setOutline(value: boolean): void;
  setFollow(value: boolean): void;
  setPaused(value: boolean): void;
  trigger(id: PetAction): void;
  /** 屏幕坐标归一化到 [-1, 1]，向右、向下为正。 */
  setGaze(x: number, y: number): void;
  clearGaze(): void;
  /** 立即发送一次快照，之后仅在状态改变时发送。返回取消订阅函数。 */
  subscribe(listener: (status: PetStatus) => void): () => void;
  destroy(): void;
}

/** 宿主负责设置画布的 CSS 尺寸和绑定指针事件。 */
export function createPet(canvas: HTMLCanvasElement, options: PetOptions = {}): Pet {
  const doc = canvas.ownerDocument;
  const view = doc.defaultView ?? window;
  const motion = view.matchMedia('(prefers-reduced-motion: reduce)');
  const timeline = new Timeline(options.autoSleep);
  if (options.initialState) timeline.select('manual', options.initialState);
  const draw = createRenderer(canvas, options.onFrame);
  const listeners = new Set<(status: PetStatus) => void>();

  let theme = options.theme ?? 'light';
  let motionEnabled = options.motionEnabled ?? true;
  let shape: PetShape = 'auto';
  let outline = false;
  let follow = true;
  let paused = false;
  let reduced = !motionEnabled || motion.matches;
  let destroyed = false;
  let inView = true;
  let hasSize = false;
  let frameId: number | undefined;
  let previousTime: number | undefined;
  let resolution: MediaQueryList | undefined;

  function snapshot(): PetStatus {
    return Object.freeze({
      theme,
      mode: timeline.mode,
      state: timeline.displayState(reduced),
      shape,
      outline,
      follow,
      paused,
      reduced,
      step: timeline.step,
      total: timeline.mode === 'all' ? states.length : 1,
    });
  }

  let status = snapshot();

  function notify(): void {
    const next = snapshot();
    const keys = Object.keys(next) as (keyof PetStatus)[];
    if (keys.some((key) => next[key] !== status[key])) {
      status = next;
      for (const listener of listeners) {
        listener(status);
      }
    }
  }

  function visible(): boolean {
    return !destroyed && !doc.hidden && inView && hasSize;
  }

  function running(): boolean {
    return visible() && !paused && !reduced;
  }

  function paint(): void {
    draw(timeline.frame(shape, outline, reduced), theme);
  }

  function tick(now: number): void {
    frameId = undefined;
    if (!running()) {
      previousTime = undefined;
      return;
    }
    const delta = Math.max(0, now - (previousTime ?? now)) / 1000;
    previousTime = now;
    timeline.tick(delta);
    paint();
    frameId = view.requestAnimationFrame(tick);
    if (timeline.state !== status.state || timeline.step !== status.step) {
      notify();
    }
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
      if (!visible() || reduced) {
        timeline.clearGaze(true);
      }
    } else if (frameId === undefined) {
      frameId = view.requestAnimationFrame(tick);
    }
    if (visible()) {
      paint();
    }
    notify();
  }

  // 在同一次变更中更新动画和订阅，避免动画帧提前读到新偏好。
  function onMotionChange(): void {
    const next = !motionEnabled || motion.matches;
    if (next && timeline.fallingAsleep) timeline.select('manual', 'sleeping');
    // 静态模式已显示睁眼后的待机表情，恢复动画时不再重播唤醒片段。
    if (reduced && !next && timeline.mode === 'footer' && timeline.state === 'waking') {
      timeline.select('footer');
    }
    reduced = next;
    refresh();
  }

  function resize(): void {
    if (destroyed) {
      return;
    }
    // 按布局尺寸分配像素，原地收放时的临时缩放不改变画布清晰度。
    const { clientWidth: width, clientHeight: height } = canvas;
    hasSize = width > 0 && height > 0;
    if (hasSize && !doc.hidden && inView) {
      const ratio = view.devicePixelRatio || 1;
      const w = Math.max(1, Math.round(width * ratio));
      const h = Math.max(1, Math.round(height * ratio));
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
    resolution?.removeEventListener('change', watchResolution);
    resolution = view.matchMedia(`(resolution: ${view.devicePixelRatio}dppx)`);
    resolution.addEventListener('change', watchResolution);
    resize();
  }

  const sizes = new view.ResizeObserver(resize);
  const visibility = new view.IntersectionObserver(([entry]) => {
    if (entry) {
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
      if (theme === value || destroyed) return;
      theme = value;
      refresh();
    },
    setMotionEnabled(value) {
      motionEnabled = value;
      onMotionChange();
    },
    setMode(id) {
      if (!destroyed && modes.some((mode) => mode.id === id)) {
        timeline.select(id);
        refresh();
      }
    },
    setState(id) {
      if (!destroyed && states.some((state) => state.id === id)) {
        timeline.select('manual', id);
        refresh();
      }
    },
    sleep() {
      if (destroyed || timeline.fallingAsleep) return;
      // 半醒后只需合上左眼。不可见或关闭动效时，直接切到最终的睡眠表情。
      if (running() && timeline.state !== 'peeking' && timeline.state !== 'sleeping') {
        timeline.fallAsleep();
      } else {
        timeline.select('manual', 'sleeping');
      }
      refresh();
    },
    setShape(id) {
      if (shape !== id && (id === 'auto' || id === 'none' || shapes.some((s) => s.id === id))) {
        shape = id;
        refresh();
      }
    },
    setOutline(value) {
      if (outline !== value) {
        outline = value;
        refresh();
      }
    },
    setFollow(value) {
      if (follow !== value) {
        follow = value;
        timeline.clearGaze(true);
        refresh();
      }
    },
    setPaused(value) {
      if (paused !== value) {
        paused = value;
        refresh();
      }
    },
    trigger(id) {
      if (running()) {
        timeline.trigger(id);
        refresh();
      }
    },
    setGaze(x, y) {
      if (running() && follow) {
        timeline.setGaze(x, y);
        if (timeline.state !== status.state) {
          notify();
        }
      }
    },
    clearGaze() {
      timeline.clearGaze(!running());
    },
    subscribe(listener) {
      if (destroyed) {
        return () => {};
      }
      listeners.add(listener);
      listener(status);
      return () => listeners.delete(listener);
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
      listeners.clear();
    },
  };
}

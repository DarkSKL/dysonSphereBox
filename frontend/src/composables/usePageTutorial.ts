import { driver, type DriveStep, type Driver, type PopoverDOM } from 'driver.js';
import 'driver.js/dist/driver.css';
import { nextTick, onBeforeUnmount, onDeactivated, ref } from 'vue';

import {
  GetTutorialProgress,
  MarkTutorialCompleted,
  SkipTutorial,
} from '../../wailsjs/go/system/TutorialService';
import { tutorialRegistry } from '../tutorials/registry';
import type {
  TutorialDefinition,
  TutorialPageKey,
  TutorialStep,
  TutorialTargetSelector,
} from '../tutorials/types';
import {
  FORUM_EMOJI_UNKNOWN_FALLBACK,
  getForumEmojiByKey,
  isSafeForumEmojiSrc,
} from '../utils/forum/forum-emojis';

export interface StartTutorialOptions {
  readonly ignoreProgress?: boolean;
  readonly delayMs?: number;
}

export interface PageTutorialController {
  readonly isTutorialRunning: typeof isTutorialRunning;
  readonly tryAutoStartTutorial: () => Promise<void>;
  readonly restartTutorial: () => Promise<void>;
  readonly destroyTutorial: () => void;
}

const DEFAULT_START_DELAY_MS = 160;
const AUTO_RETRY_DELAY_MS = 900;
const MAX_AUTO_RETRY_COUNT = 60;
const TOUR_STAGE_PADDING = 4;
const TOUR_STAGE_RADIUS = 4;

// =============== 全局教程运行态 ===============
// 说明：全应用同一时刻仅允许运行一个 Driver.js 引导实例；集中托管运行标志、清理回调、浮层阻塞态与自动重试队列。
const isTutorialRunning = ref(false);
const tutorialOverlayBlocked = ref(false);
let activeDriver: Driver | null = null;
let activePageKey: TutorialPageKey | null = null;
let activeCleanup: (() => Promise<void> | void) | null = null;
let activeCleanupDone = false;
let programmaticDestroy = false;
let startSequence = 0;
let navigationSequence = 0;
let isNavigatingStep = false;
const autoRetryTimers = new Map<TutorialPageKey, number>();
const autoRetryCounts = new Map<TutorialPageKey, number>();

// =============== 全局浮层互斥同步 ===============
// 说明：由 MainLayout 同步账号弹窗、公告弹窗、赞助弹窗与更新弹窗的显隐，防止自动引导与重要浮层叠层打断。
export const setTutorialOverlayBlocked = (blocked: boolean): void => {
  tutorialOverlayBlocked.value = blocked;
};

const hasBlockingOverlay = (): boolean => (
  tutorialOverlayBlocked.value
  || Boolean(document.querySelector('.n-modal-mask, .n-modal-container'))
);

// =============== 文本转义与结构化描述拼装 ===============
// 说明：将静态注册表中的引导文案转换为带要点列表与快捷键徽章的结构化 HTML，先转义实体杜绝注入风险。
const escapeHtml = (raw: string): string => (
  raw
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&#39;')
);

const renderForumEmojiImg = (key: string, className: string): string => {
  const emoji = getForumEmojiByKey(key);
  if (!emoji || !isSafeForumEmojiSrc(emoji.src)) {
    return escapeHtml(FORUM_EMOJI_UNKNOWN_FALLBACK);
  }
  const safeLabel = escapeHtml(emoji.label);
  const safeSrc = escapeHtml(emoji.src);
  return `<img class="${className}" src="${safeSrc}" alt="${safeLabel}" title="${safeLabel}" draggable="false" decoding="async" />`;
};

const formatInlineMarkup = (raw: string): string => (
  escapeHtml(raw)
    .replace(/\[\[emoji:([a-z][a-z0-9_-]{0,23}:[a-z][a-z0-9_-]{0,31})\]\]/g, (_match, key: string) => (
      renderForumEmojiImg(key, 'ds-tour-inline-emoji')
    ))
    .replace(/\*\*([^*]+)\*\*/g, '<strong class="ds-tour-strong">$1</strong>')
    .replace(/`([^`]+)`/g, '<kbd class="ds-tour-kbd">$1</kbd>')
);

const buildStepTitleHtml = (step: TutorialStep): string => {
  const safeTitle = `<span class="ds-tour-title-text">${escapeHtml(step.title)}</span>`;
  if (!step.emoji) {
    return safeTitle;
  }
  const emoji = getForumEmojiByKey(step.emoji);
  if (!emoji || !isSafeForumEmojiSrc(emoji.src)) {
    return safeTitle;
  }
  return `<span class="ds-tour-title-row">${renderForumEmojiImg(step.emoji, 'ds-tour-title-emoji')}${safeTitle}</span>`;
};

const buildStepDescriptionHtml = (step: TutorialStep): string => {
  const parts: string[] = [
    `<p class="ds-tour-lead">${formatInlineMarkup(step.description)}</p>`,
  ];
  if (step.tips && step.tips.length > 0) {
    const items = step.tips
      .map((tip) => `<li class="ds-tour-tip-item">${formatInlineMarkup(tip)}</li>`)
      .join('');
    parts.push(`<ul class="ds-tour-tips">${items}</ul>`);
  }
  if (step.footnote) {
    parts.push(`<p class="ds-tour-footnote">${formatInlineMarkup(step.footnote)}</p>`);
  }
  return parts.join('');
};

// =============== 目标元素可见性解析 ===============
// 说明：兼容 v-show 隐藏的同选择器节点，优先返回当前实际可见且具备非零尺寸的 DOM 元素。
const isElementVisible = (el: Element | null): el is Element => {
  if (!el || !el.isConnected) {
    return false;
  }
  const rect = el.getBoundingClientRect();
  if (rect.width <= 0 || rect.height <= 0) {
    return false;
  }
  const style = window.getComputedStyle(el);
  return style.display !== 'none' && style.visibility !== 'hidden' && style.opacity !== '0';
};

const resolveVisibleElement = (selector?: TutorialTargetSelector): Element | null => {
  if (!selector) {
    return null;
  }
  if (typeof selector === 'function') {
    const target = selector();
    return isElementVisible(target) ? target : null;
  }
  const matches = Array.from(document.querySelectorAll(selector));
  for (const candidate of matches) {
    if (isElementVisible(candidate)) {
      return candidate;
    }
  }
  return null;
};

// =============== 教程清理与运行态复位 ===============
// 说明：确保无论完成、跳过、按 Esc、切换页面还是组件卸载，当前引导声明的 onCleanup 都会幂等执行一次。
const runActiveCleanup = (): void => {
  if (activeCleanupDone) {
    return;
  }
  activeCleanupDone = true;
  const cleanup = activeCleanup;
  activeCleanup = null;
  if (cleanup) {
    try {
      void Promise.resolve(cleanup()).catch((error) => {
        console.warn('[tutorial] 清理引导场景失败：', error);
      });
    } catch (error) {
      console.warn('[tutorial] 清理引导场景异常：', error);
    }
  }
};

const resetTutorialState = (expectedDriver?: Driver): void => {
  if (expectedDriver && activeDriver && activeDriver !== expectedDriver) {
    return;
  }
  activeDriver = null;
  activePageKey = null;
  isTutorialRunning.value = false;
  isNavigatingStep = false;
};

// =============== 教程实例主动销毁 ===============
// 说明：程序主动销毁当前 Driver.js 实例（如切路由、卸载、打开弹窗或切换引导模式），同时作废在途等待与切换，不写入跳过状态。
export const destroyTutorial = (): void => {
  startSequence += 1;
  navigationSequence += 1;
  isNavigatingStep = false;
  const currentDriver = activeDriver;
  resetTutorialState();
  runActiveCleanup();
  if (currentDriver?.isActive()) {
    programmaticDestroy = true;
    try {
      currentDriver.destroy();
    } finally {
      programmaticDestroy = false;
    }
  }
};

export const destroyTutorialByKeys = (pageKeys: readonly TutorialPageKey[]): void => {
  for (const key of pageKeys) {
    clearAutoRetry(key);
  }
  if (activePageKey && pageKeys.includes(activePageKey)) {
    destroyTutorial();
  }
};

// =============== 等待页面稳定 ===============
// 说明：等待 Vue 渲染和 Naive UI 控件挂载，减少教程启动时找不到目标元素的概率。
const waitForTutorialTargets = async (delayMs: number): Promise<void> => {
  await nextTick();
  await new Promise<void>((resolve) => {
    window.setTimeout(resolve, delayMs);
  });
};

// =============== 步骤转换 ===============
// 说明：动态多场景教程保留完整步骤序列并在切换时按需准备 DOM；静态教程预过滤当前可见目标。
const isDynamicTutorial = (definition: TutorialDefinition): boolean => (
  Boolean(definition.onBeforeStart || definition.onCleanup)
  || definition.steps.some((step) => Boolean(step.dynamic || step.prepare))
);

const toDriveStep = (step: TutorialStep): DriveStep => ({
  element: step.selector
    ? () => (resolveVisibleElement(step.selector) ?? undefined) as Element
    : undefined,
  popover: {
    title: buildStepTitleHtml(step),
    description: buildStepDescriptionHtml(step),
    side: step.side,
    align: step.align,
  },
  data: {
    badge: step.badge,
    chapterId: step.chapterId,
  },
});

const resolveStaticSteps = (steps: readonly TutorialStep[]): {
  readonly sourceSteps: readonly TutorialStep[];
  readonly driveSteps: DriveStep[];
} => {
  const missingSelectors: string[] = [];
  const sourceSteps: TutorialStep[] = [];
  const driveSteps: DriveStep[] = [];

  for (const step of steps) {
    if (step.selector && !resolveVisibleElement(step.selector)) {
      if (typeof step.selector === 'string') {
        missingSelectors.push(step.selector);
      }
      continue;
    }
    sourceSteps.push(step);
    driveSteps.push(toDriveStep(step));
  }

  if (missingSelectors.length > 0) {
    console.warn('[tutorial] 当前页面缺少部分引导目标：', missingSelectors);
  }

  return { sourceSteps, driveSteps };
};

// =============== 状态写回 ===============
// 说明：完成或跳过教程后写入数据库；写入失败只记录控制台，避免遮罩无法关闭。
const markTutorialSkipped = async (definition: TutorialDefinition): Promise<void> => {
  try {
    await SkipTutorial(definition.pageKey, definition.version);
  } catch (error) {
    console.warn('[tutorial] 跳过状态写入失败：', error);
  }
};

const markTutorialCompleted = async (definition: TutorialDefinition): Promise<void> => {
  try {
    await MarkTutorialCompleted(definition.pageKey, definition.version);
  } catch (error) {
    console.warn('[tutorial] 完成状态写入失败：', error);
  }
};

// =============== 自动启动重试 ===============
// 说明：全局教程优先展示；页面教程遇到全局教程未结束、重要弹窗打开或当前有教程运行时，短暂重试。
const clearAutoRetry = (pageKey: TutorialPageKey): void => {
  const timer = autoRetryTimers.get(pageKey);
  if (timer !== undefined) {
    window.clearTimeout(timer);
  }
  autoRetryTimers.delete(pageKey);
  autoRetryCounts.delete(pageKey);
};

const isTutorialSettled = async (definition: TutorialDefinition): Promise<boolean> => {
  try {
    const progress = await GetTutorialProgress(definition.pageKey, definition.version);
    return Boolean(progress?.completed || progress?.skipped);
  } catch (error) {
    console.warn('[tutorial] 查询教程进度失败：', error);
    return true;
  }
};

// =============== 章节栏与模式切换渲染 ===============
// 说明：通过 Driver.js 的 onPopoverRender 在气泡标题上方渲染紧凑的章节导航或模式切换条，且参与气泡坐标测算。
const decoratePopoverHeader = (
  popover: PopoverDOM,
  definition: TutorialDefinition,
  activeStep: TutorialStep | undefined,
  onSelectChapter: (chapterId: string) => void,
  onSwitchTutorial: (pageKey: TutorialPageKey) => void,
): void => {
  popover.wrapper.querySelectorAll('.ds-tour-header-bar').forEach((node) => node.remove());

  const hasChapters = Boolean(definition.chapters && definition.chapters.length > 0);
  const hasTopbar = Boolean(activeStep?.badge || definition.switchTarget);
  if (!hasChapters && !hasTopbar) {
    return;
  }

  const bar = document.createElement('div');
  bar.className = 'ds-tour-header-bar';

  if (hasChapters && definition.chapters) {
    const list = document.createElement('div');
    list.className = 'ds-tour-chapters';
    list.setAttribute('role', 'tablist');
    list.setAttribute('aria-label', '引导章节切换');

    for (const chapter of definition.chapters) {
      const btn = document.createElement('button');
      btn.type = 'button';
      btn.className = 'ds-tour-chapter-btn';
      btn.setAttribute('role', 'tab');
      const isCurrent = activeStep?.chapterId === chapter.id;
      if (isCurrent) {
        btn.classList.add('is-active');
      }
      btn.setAttribute('aria-selected', String(isCurrent));
      btn.innerHTML = `<span class="ds-tour-chapter-idx">${escapeHtml(chapter.indexLabel)}</span><span>${escapeHtml(chapter.label)}</span>`;
      btn.addEventListener('click', (event) => {
        event.preventDefault();
        event.stopPropagation();
        if (!isCurrent) {
          onSelectChapter(chapter.id);
        }
      });
      list.appendChild(btn);
    }

    bar.appendChild(list);
  } else {
    const row = document.createElement('div');
    row.className = 'ds-tour-topbar';
    if (activeStep?.badge) {
      const badge = document.createElement('span');
      badge.className = 'ds-tour-badge';
      badge.textContent = activeStep.badge;
      row.appendChild(badge);
    }
    if (definition.switchTarget) {
      const target = definition.switchTarget;
      const switchBtn = document.createElement('button');
      switchBtn.type = 'button';
      switchBtn.className = 'ds-tour-switch-btn';
      switchBtn.textContent = target.label;
      switchBtn.addEventListener('click', (event) => {
        event.preventDefault();
        event.stopPropagation();
        onSwitchTutorial(target.pageKey);
      });
      row.appendChild(switchBtn);
    }
    bar.appendChild(row);
  }

  popover.wrapper.insertBefore(bar, popover.title);
};

// =============== 统一启动引擎 ===============
// 说明：按 pageKey 启动指定引导，支持静态与动态多场景步骤、双向翻页、章节直达与安全回退清理。
export const startTutorialByKey = async (
  pageKey: TutorialPageKey,
  options: StartTutorialOptions = {},
): Promise<void> => {
  const definition = tutorialRegistry[pageKey];
  if (!definition || isTutorialRunning.value) {
    return;
  }

  const sequence = ++startSequence;
  try {
    if (!options.ignoreProgress) {
      if (await isTutorialSettled(definition)) {
        if (sequence === startSequence) {
          clearAutoRetry(definition.pageKey);
        }
        return;
      }
      if (sequence !== startSequence || isTutorialRunning.value) {
        return;
      }
    }

    await waitForTutorialTargets(options.delayMs ?? DEFAULT_START_DELAY_MS);
    if (sequence !== startSequence || isTutorialRunning.value) {
      return;
    }

    const dynamicMode = isDynamicTutorial(definition);
    let sourceSteps: readonly TutorialStep[];
    let driveSteps: DriveStep[];

    if (dynamicMode) {
      sourceSteps = definition.steps;
      driveSteps = sourceSteps.map(toDriveStep);
    } else {
      const resolved = resolveStaticSteps(definition.steps);
      sourceSteps = resolved.sourceSteps;
      driveSteps = resolved.driveSteps;
    }

    if (driveSteps.length === 0) {
      console.warn(`[tutorial] ${definition.pageKey} 没有可用引导目标，已跳过启动。`);
      return;
    }

    clearAutoRetry(definition.pageKey);
    const previousDriver = activeDriver;
    resetTutorialState();
    runActiveCleanup();
    if (previousDriver?.isActive()) {
      programmaticDestroy = true;
      try {
        previousDriver.destroy();
      } finally {
        programmaticDestroy = false;
      }
    }

    isTutorialRunning.value = true;
    activePageKey = definition.pageKey;
    activeCleanup = definition.onCleanup ?? null;
    activeCleanupDone = false;

    if (definition.onBeforeStart) {
      await definition.onBeforeStart();
      if (sequence !== startSequence || activePageKey !== definition.pageKey) {
        runActiveCleanup();
        return;
      }
    }

    const findValidStepIndex = async (
      startIndex: number,
      direction: 1 | -1,
      navSeq: number,
    ): Promise<number> => {
      for (let idx = startIndex; idx >= 0 && idx < sourceSteps.length; idx += direction) {
        if (navSeq !== navigationSequence || sequence !== startSequence) {
          return -2;
        }
        const candidate = sourceSteps[idx];
        if (candidate.prepare) {
          await candidate.prepare();
          if (navSeq !== navigationSequence || sequence !== startSequence) {
            return -2;
          }
        }
        if (!candidate.selector || resolveVisibleElement(candidate.selector)) {
          return idx;
        }
      }
      return -1;
    };

    const initialNavSeq = ++navigationSequence;
    const firstStepIndex = dynamicMode
      ? await findValidStepIndex(0, 1, initialNavSeq)
      : 0;

    if (firstStepIndex < 0 || sequence !== startSequence || activePageKey !== definition.pageKey) {
      if (activePageKey === definition.pageKey) {
        resetTutorialState();
      }
      runActiveCleanup();
      return;
    }

    let finalized = false;
    let driverObj!: Driver;

    // 统一收口用户触发的完成或关闭（含按钮、Esc 与点击遮罩）：
    // 先可靠复位运行态并执行场景清理，再调用 driverObj.destroy()，避免动画期关闭遗漏状态或残留演示标签。
    const finishTutorial = (reason: 'complete' | 'skip'): void => {
      if (finalized) {
        return;
      }
      finalized = true;
      navigationSequence += 1;
      isNavigatingStep = false;
      resetTutorialState(driverObj);
      runActiveCleanup();
      if (driverObj.isActive()) {
        programmaticDestroy = true;
        try {
          driverObj.destroy();
        } finally {
          programmaticDestroy = false;
        }
      }
      if (reason === 'complete') {
        void markTutorialCompleted(definition);
      } else {
        void markTutorialSkipped(definition);
      }
    };

    const moveDynamicStep = async (targetIndex: number, direction: 1 | -1): Promise<void> => {
      if (isNavigatingStep || finalized || !driverObj.isActive()) {
        return;
      }
      isNavigatingStep = true;
      const navSeq = ++navigationSequence;
      try {
        const nextIndex = await findValidStepIndex(targetIndex, direction, navSeq);
        if (navSeq !== navigationSequence || finalized || !driverObj.isActive()) {
          return;
        }
        if (nextIndex >= 0) {
          driverObj.moveTo(nextIndex);
        } else if (direction > 0) {
          finishTutorial('complete');
        }
      } catch (error) {
        console.warn(`[tutorial] 切换 ${definition.pageKey} 引导步骤失败：`, error);
      } finally {
        if (navSeq === navigationSequence) {
          isNavigatingStep = false;
        }
      }
    };

    const handleSelectChapter = (chapterId: string): void => {
      const targetIndex = sourceSteps.findIndex((step) => step.chapterId === chapterId);
      if (targetIndex < 0) {
        return;
      }
      if (dynamicMode) {
        void moveDynamicStep(targetIndex, 1);
      } else if (driverObj.isActive()) {
        driverObj.moveTo(targetIndex);
      }
    };

    const handleSwitchTutorial = (targetPageKey: TutorialPageKey): void => {
      finalized = true;
      destroyTutorial();
      void startTutorialByKey(targetPageKey, { ignoreProgress: true, delayMs: 80 });
    };

    driverObj = driver({
      animate: true,
      duration: 240,
      allowClose: true,
      allowKeyboardControl: true,
      allowScroll: true,
      disableActiveInteraction: definition.disableActiveInteraction ?? false,
      overlayOpacity: 0.62,
      popoverClass: 'driverjs-theme-dsb',
      stagePadding: TOUR_STAGE_PADDING,
      stageRadius: TOUR_STAGE_RADIUS,
      showButtons: ['previous', 'next', 'close'],
      showProgress: true,
      progressText: '{{current}} / {{total}}',
      nextBtnText: '下一步',
      prevBtnText: '上一步',
      doneBtnText: '完成教程',
      steps: driveSteps,
      onPopoverRender: (popover, opts) => {
        const idx = opts.state.activeIndex ?? 0;
        decoratePopoverHeader(
          popover,
          definition,
          sourceSteps[idx],
          handleSelectChapter,
          handleSwitchTutorial,
        );
      },
      ...(dynamicMode
        ? {
            onNextClick: (_el, _step, opts) => {
              const currentIndex = opts.state.activeIndex ?? 0;
              if (currentIndex >= sourceSteps.length - 1) {
                finishTutorial('complete');
                return;
              }
              void moveDynamicStep(currentIndex + 1, 1);
            },
            onPrevClick: (_el, _step, opts) => {
              const currentIndex = opts.state.activeIndex ?? 0;
              if (currentIndex <= 0) {
                return;
              }
              void moveDynamicStep(currentIndex - 1, -1);
            },
          }
        : {}),
      onCloseClick: () => {
        finishTutorial('skip');
      },
      onDoneClick: () => {
        finishTutorial('complete');
      },
      onDestroyStarted: () => {
        if (programmaticDestroy) {
          return;
        }
        finishTutorial('skip');
      },
      onDestroyed: () => {
        resetTutorialState(driverObj);
        if (!programmaticDestroy) {
          runActiveCleanup();
        }
      },
    });

    activeDriver = driverObj;
    driverObj.drive(firstStepIndex);
  } catch (error) {
    console.warn(`[tutorial] 启动 ${definition.pageKey} 引导失败：`, error);
    if (activePageKey === definition.pageKey) {
      resetTutorialState();
    }
    runActiveCleanup();
  }
};

// =============== 页面教程控制 ===============
// 说明：统一控制页面教程的自动展示、手动重看、关闭写库和生命周期销毁。
export const usePageTutorial = (pageKey: TutorialPageKey): PageTutorialController => {
  const definition = tutorialRegistry[pageKey];

  const scheduleAutoRetry = (): void => {
    const currentCount = autoRetryCounts.get(pageKey) ?? 0;
    if (currentCount >= MAX_AUTO_RETRY_COUNT) {
      clearAutoRetry(pageKey);
      return;
    }

    const timer = autoRetryTimers.get(pageKey);
    if (timer !== undefined) {
      window.clearTimeout(timer);
    }

    autoRetryCounts.set(pageKey, currentCount + 1);
    autoRetryTimers.set(pageKey, window.setTimeout(() => {
      void tryAutoStartTutorial();
    }, AUTO_RETRY_DELAY_MS));
  };

  const tryAutoStartTutorial = async (): Promise<void> => {
    try {
      if (!definition?.autoStart) {
        return;
      }
      if (hasBlockingOverlay()) {
        scheduleAutoRetry();
        return;
      }
      if (definition.pageKey !== 'global' && !(await isTutorialSettled(tutorialRegistry.global))) {
        scheduleAutoRetry();
        return;
      }
      if (isTutorialRunning.value) {
        scheduleAutoRetry();
        return;
      }

      await startTutorialByKey(pageKey);
    } catch (error) {
      console.warn(`[tutorial] 自动启动 ${definition.pageKey} 引导失败：`, error);
    }
  };

  const restartTutorial = async (): Promise<void> => {
    await startTutorialByKey(pageKey, { ignoreProgress: true, delayMs: 80 });
  };

  onDeactivated(() => {
    clearAutoRetry(pageKey);
    if (activePageKey === pageKey) {
      destroyTutorial();
    }
  });

  onBeforeUnmount(() => {
    clearAutoRetry(pageKey);
    if (activePageKey === pageKey) {
      destroyTutorial();
    }
  });

  return {
    isTutorialRunning,
    tryAutoStartTutorial,
    restartTutorial,
    destroyTutorial,
  };
};

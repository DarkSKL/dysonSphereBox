import { nextTick } from 'vue';
import type { DocOutlineTab } from '../components/forum/forum-editor-types';

// =============== 创作台漫游引导视图桥接器 ===============
// 说明：为创作台总览、论坛帖子编辑器与 5 类游戏资源编辑器提供轻量的面板开关与滚动控制桥接，
//       让多章节漫游引导在窄屏抽屉、大纲侧栏与检查器分段间精准展开、滚动定位并在结束时还原状态。
// 边界：只注册当前处于激活态的控制器，不持有任何业务表单或网络请求状态。

export interface StudioHomeTourController {
  readonly setLedgerTab: (tab: 'works' | 'drafts' | 'rejected') => void;
  readonly scrollToTop: () => void;
  readonly scrollToSelector: (selector: string) => void;
  readonly getState: () => { readonly ledgerTab: 'works' | 'drafts' | 'rejected' };
}

export interface StudioPostPanelSnapshot {
  readonly leftOpen: boolean;
  readonly rightOpen: boolean;
  readonly outlineTab: DocOutlineTab;
}

export interface StudioPostTourController {
  readonly setLeftOpen: (open: boolean) => void;
  readonly setRightOpen: (open: boolean) => void;
  readonly setOutlineTab: (tab: DocOutlineTab) => void;
  readonly scrollCanvasToTop: () => void;
  readonly scrollInspectorTo: (key: 'cover' | 'category' | 'quota' | 'attachments' | 'draft') => Promise<void> | void;
  readonly isRightOverlay: () => boolean;
  readonly isPlainMode: () => boolean;
  readonly isLoadingOrError: () => boolean;
  readonly getSnapshot: () => StudioPostPanelSnapshot;
  readonly restoreSnapshot: (snapshot: StudioPostPanelSnapshot) => void;
}

export interface StudioResourcePanelSnapshot {
  readonly leftOpen: boolean;
  readonly rightOpen: boolean;
  readonly previewMode: boolean;
}

export interface StudioResourceTourController {
  readonly setLeftOpen: (open: boolean) => void;
  readonly setRightOpen: (open: boolean) => void;
  readonly setPreviewMode: (preview: boolean) => void;
  readonly scrollCanvasToTop: () => void;
  readonly scrollInspectorTo: (
    key: 'cover' | 'type' | 'file' | 'version' | 'summary' | 'tags' | 'quota',
  ) => Promise<void> | void;
  readonly isRightOverlay: () => boolean;
  readonly isLoadingOrError: () => boolean;
  readonly getSnapshot: () => StudioResourcePanelSnapshot;
  readonly restoreSnapshot: (snapshot: StudioResourcePanelSnapshot) => void;
}

let homeController: StudioHomeTourController | null = null;
let postController: StudioPostTourController | null = null;
let resourceController: StudioResourceTourController | null = null;

// =============== 控制器注册与读取 ===============
export const registerStudioHomeTourController = (controller: StudioHomeTourController): (() => void) => {
  homeController = controller;
  return () => {
    if (homeController === controller) {
      homeController = null;
    }
  };
};

export const registerStudioPostTourController = (controller: StudioPostTourController): (() => void) => {
  postController = controller;
  return () => {
    if (postController === controller) {
      postController = null;
    }
  };
};

export const registerStudioResourceTourController = (controller: StudioResourceTourController): (() => void) => {
  resourceController = controller;
  return () => {
    if (resourceController === controller) {
      resourceController = null;
    }
  };
};

export const getStudioHomeTourController = (): StudioHomeTourController | null => homeController;
export const getStudioPostTourController = (): StudioPostTourController | null => postController;
export const getStudioResourceTourController = (): StudioResourceTourController | null => resourceController;

// =============== 过渡与挂载等待工具 ===============
// 说明：等待 Vue 渲染帧、侧栏/抽屉滑出动画与动态组件注册完成，确保 Driver.js 按最终布局坐标绘制高亮框。
export const waitForStudioUiSettle = async (delayMs = 120): Promise<void> => {
  await nextTick();
  await new Promise<void>((resolve) => {
    window.requestAnimationFrame(() => {
      if (delayMs <= 0) {
        resolve();
        return;
      }
      window.setTimeout(() => {
        window.requestAnimationFrame(() => resolve());
      }, delayMs);
    });
  });
};

export const waitForStudioController = async <T>(
  getter: () => T | null,
  timeoutMs = 1600,
): Promise<T | null> => {
  const startedAt = Date.now();
  while (Date.now() - startedAt < timeoutMs) {
    const current = getter();
    if (current) {
      return current;
    }
    await new Promise<void>((resolve) => {
      window.setTimeout(resolve, 35);
    });
  }
  return getter();
};

export const waitForVisibleSelector = async (
  selector: string | (() => Element | null),
  timeoutMs = 1200,
): Promise<boolean> => {
  const startedAt = Date.now();
  while (Date.now() - startedAt < timeoutMs) {
    const found = typeof selector === 'function'
      ? selector()
      : Array.from(document.querySelectorAll(selector)).find((el) => {
          const rect = el.getBoundingClientRect();
          return rect.width > 0 && rect.height > 0;
        }) ?? null;
    if (found) {
      const rect = found.getBoundingClientRect();
      if (rect.width > 0 && rect.height > 0) {
        return true;
      }
    }
    await new Promise<void>((resolve) => {
      window.setTimeout(resolve, 25);
    });
  }
  return false;
};

export const scrollSelectorIntoViewInstant = (selector: string): void => {
  const candidates = Array.from(document.querySelectorAll<HTMLElement>(selector));
  for (const el of candidates) {
    const rect = el.getBoundingClientRect();
    if (rect.width > 0 && rect.height > 0) {
      el.scrollIntoView({ behavior: 'instant', block: 'center', inline: 'nearest' });
      return;
    }
  }
};

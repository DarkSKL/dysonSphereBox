import type { Alignment, Side } from 'driver.js';

export type TutorialPageKey =
  | 'global'
  | 'community-studio'
  | 'community-studio-post'
  | 'community-studio-resource';

export type TutorialTargetSelector = string | (() => Element | null);

export interface TutorialChapter {
  readonly id: string;
  readonly indexLabel: string;
  readonly label: string;
}

export interface TutorialSwitchTarget {
  readonly pageKey: TutorialPageKey;
  readonly label: string;
}

export interface TutorialStep {
  readonly selector?: TutorialTargetSelector;
  readonly title: string;
  readonly description: string;
  readonly emoji?: string;
  readonly badge?: string;
  readonly chapterId?: string;
  readonly tips?: readonly string[];
  readonly footnote?: string;
  readonly side?: Side;
  readonly align?: Alignment;
  readonly dynamic?: boolean;
  readonly prepare?: () => Promise<void> | void;
}

export interface TutorialDefinition {
  readonly pageKey: TutorialPageKey;
  readonly version: number;
  readonly autoStart: boolean;
  readonly disableActiveInteraction?: boolean;
  readonly chapters?: readonly TutorialChapter[];
  readonly switchTarget?: TutorialSwitchTarget;
  readonly onBeforeStart?: () => Promise<void> | void;
  readonly onCleanup?: () => Promise<void> | void;
  readonly steps: readonly TutorialStep[];
}

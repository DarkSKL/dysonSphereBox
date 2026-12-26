import {computed, shallowReactive, type ComputedRef} from 'vue';
import {
  CancelRemotePackageInstall,
  ContinueRemotePackageInstall,
  InstallRemotePackage,
  ListInstallProgressSnapshots,
  UninstallRemotePackage,
} from '../../../../wailsjs/go/modDependence/InstallerService';
import {EventsOn} from '../../../../wailsjs/runtime/runtime';
import type {contract, modDependence} from '../../../../wailsjs/go/models';
import type {InstallConflictAction, InstallProgressPayload} from '../../../types/mod';
import {formatErrorMessage} from '../../../utils/format';
import {
  compareModProgressTime, hasModCleanupFailure, modConflictActions, modConflictKey, modFailureState, modProgress, modProgressTime,
  projectModProgress, type ModOperationKind, type ModOperationProgress, type ModProgressTime,
} from './mod-operation-progress';
import {updateInstalledMod} from './mod-updates';

type AfterChange = () => Promise<void>;
type Conflict = contract.InstallConflictDTO;

type Command =
  | {type: 'install'; pack: modDependence.RemoteModPackageDTO}
  | {type: 'update'; key: string; targetKey: string}
  | {type: 'continue'; key: string; decision: InstallConflictAction; conflict: Conflict; abandon: boolean}
  | {type: 'uninstall'; key: string};

/** 供市场和已安装页读取的同一次模组写入。 */
export interface ModOperation {
  readonly key: string;
  readonly kind: ModOperationKind;
  readonly previousKey?: string;
  readonly progress: Readonly<ModOperationProgress>;
  readonly requesting: boolean;
  readonly cancelling: boolean;
}

interface Entry extends Omit<ModOperation, 'requesting' | 'cancelling'> {
  revision: number;
  stamp?: ModProgressTime;
  startedAt?: ModProgressTime;
  snapshotFloor?: ModProgressTime;
  request?: Command;
  cancel?: 'requesting' | 'accepted' | 'reported';
  restored?: boolean;
  awaitingConflictCheck?: boolean;
}

type PausedConflictRead =
  | {type: 'present'; conflict: Conflict}
  | {type: 'absent' | 'unavailable'};

type ActionResult =
  | {type: 'blocked' | 'abandoned' | 'source-cancelled' | 'cancelled'}
  | {type: 'success'; result: contract.PackageInstallResult}
  | {type: 'conflict' | 'failed'; error: string; cause: unknown};

type CancelResult =
  | {type: 'blocked' | 'pending' | 'cancelled' | 'finished' | 'missing'}
  | {type: 'failed' | 'cleanup-failed'; error: string};

const progressEvent = 'modDependence:installProgress';
const succeeded = (progress: ModOperationProgress): boolean =>
  progress.state === 'installed' || progress.state === 'uninstalled';
const active = (entry: Entry): boolean =>
  Boolean(entry.request) || entry.cancel === 'requesting' || entry.progress.state === 'running';
const cancelling = (entry: Entry): boolean =>
  entry.progress.state === 'running' && (Boolean(entry.cancel) || entry.progress.stage === 'cleanup');
function projectEntry(entry: Entry): ModOperation {
  const {key, kind, previousKey, progress} = entry;
  return {key, kind, previousKey, progress,
    requesting: Boolean(entry.request), cancelling: cancelling(entry)};
}

const now = (): ModProgressTime => ({milliseconds: Date.now(), nanoseconds: 0});
// JS 的时钟只精确到毫秒，同一毫秒发出的旧通知可能带有 Go 的纳秒尾数。
const afterCurrentMillisecond = (): ModProgressTime => ({milliseconds: Date.now() + 1, nanoseconds: 0});

/** 设备范围内的安装器读取、写入和监听接口。 */
export interface ModOperations {
  readonly operations: ComputedRef<readonly ModOperation[]>;
  readonly busy: ComputedRef<boolean>;
  retain(): () => void;
  restore(fresh?: boolean): Promise<ReadonlySet<string> | undefined>;
  get(key: string): ModOperation | undefined;
  install(pack: modDependence.RemoteModPackageDTO): Promise<ActionResult>;
  update(key: string, targetKey: string, notify?: AfterChange): Promise<ActionResult>;
  continueInstall(
    key: string, decision: InstallConflictAction, conflict: Conflict, abandon?: boolean, notify?: AfterChange,
  ): Promise<ActionResult>;
  uninstall(key: string, notify?: AfterChange): Promise<ActionResult>;
  cancel(key: string): Promise<CancelResult>;
}

// =============== 设备安装任务仓库 ===============
// 说明：按后端目标 key 合并通知与快照，已安装页可通过 previousKey 投影到旧卡片。
// 边界：安装器只允许一个写入任务，取消单独跟踪同一任务的清理结果。
/** 建立与设备安装记录配套的任务仓库，应用入口和页面共同持有一个运行时监听。 */
export function createModOperations(
  refresh: (notify?: AfterChange) => Promise<void>,
  previousVersion: (key: string) => string | undefined,
): ModOperations {
  const entries = shallowReactive(new Map<string, Entry>());
  const operations = computed<readonly ModOperation[]>(() =>
    Array.from(entries.values()).sort((a, b) => b.revision - a.revision).map(projectEntry),
  );
  const busy = computed(() => Array.from(entries.values()).some(active));
  let consumers = 0;
  let listenerGeneration = 0;
  let stopListener: (() => void) | undefined;
  let snapshotRead: Promise<ReadonlySet<string> | undefined> | undefined;
  let snapshotGeneration = 0;
  let revision = 0;
  let recoveryPoll: ReturnType<typeof setTimeout> | undefined;
  let recoveringProgress = false;

  // 无本地请求可负责收尾时，定期核对后端任务。漏收终态也能释放操作入口。
  function scheduleRecovery(): void {
    if (!consumers || !Array.from(entries.values()).some(entry =>
      (entry.progress.state === 'running' || entry.awaitingConflictCheck) && !entry.request)) {
      clearTimeout(recoveryPoll);
      recoveryPoll = undefined;
      return;
    }
    if (recoveringProgress) return;
    recoveryPoll ??= setTimeout(() => {
      recoveryPoll = undefined;
      recoveringProgress = true;
      void reconcile(false).finally(() => {
        recoveringProgress = false;
        scheduleRecovery();
      });
    }, 2500);
  }

  function save(entry: Entry): void {
    entries.set(entry.key, {...entry, revision: ++revision});
    scheduleRecovery();
  }

  async function refreshAfterCommit(notify?: AfterChange): Promise<void> {
    try {
      await refresh(notify);
    } catch (error) {
      console.warn('模组写入已完成，刷新资源状态失败', error);
    }
  }

  // 实时事件和本地请求每次更新都递增版本。快照只应用到读取开始时未变化的包。
  function receive(
    payload: InstallProgressPayload,
    checkpoint?: number,
  ): void {
    if (typeof payload?.packageKey !== 'string' || !payload.packageKey) return;
    const current = entries.get(payload.packageKey);
    const stamp = modProgressTime(payload.updatedAt);
    const progress = projectModProgress(payload);
    // 本轮拒绝可能晚于仍有效的原冲突，仅完整回读可以解除时间门槛。
    const verifiedPaused = checkpoint !== undefined && current?.awaitingConflictCheck && progress.state === 'conflict';
    if (current && checkpoint !== undefined && (current.revision > checkpoint || current.request)) return;
    if (current && !verifiedPaused) {
      // 请求返回或回读收尾后，在桥接队列里等待过的旧事件也不能重开本次任务。
      if (current.snapshotFloor && (!stamp || compareModProgressTime(stamp, current.snapshotFloor) < 0)) return;
      const timeOrder = stamp && current.stamp ? compareModProgressTime(stamp, current.stamp) : undefined;
      if (timeOrder !== undefined && timeOrder < 0) return;
      if (stamp && current.startedAt && compareModProgressTime(stamp, current.startedAt) < 0) return;
      if (checkpoint !== undefined) {
        if ((current.stamp !== undefined || current.startedAt !== undefined) && stamp === undefined) return;
      }
      const previousConflict = current.progress.state === 'conflict' ? current.progress.conflict : undefined;
      const sameConflict = previousConflict && progress.conflict
        && modConflictKey(previousConflict) === modConflictKey(progress.conflict);
      const sameState = current.progress.state === progress.state
        && (progress.state !== 'conflict' || sameConflict);
      // 中断恢复可以把同一时刻的运行记录转为失败。
      if (timeOrder === 0 && (sameState
        || (current.progress.state !== 'running' && progress.state === 'running'))) return;
      if (sameConflict) progress.conflict = previousConflict;
    }
    const uninstall = progress.state === 'uninstalled' || payload.stage === 'uninstall'
      || (current?.kind === 'uninstall' && (current.request || current.progress.state === 'running'));
    const previousKey = uninstall ? undefined : current?.previousKey ?? (
      progress.state === 'running' || progress.state === 'conflict' || progress.failure === '安装已中断'
        || hasModCleanupFailure(progress.failure) ? previousVersion(payload.packageKey) : undefined
    );
    const kind = uninstall ? 'uninstall' : previousKey ? 'update' : 'install';
    save({
      key: payload.packageKey,
      kind,
      previousKey,
      progress,
      revision: 0,
      stamp: verifiedPaused ? stamp : stamp ?? current?.stamp,
      startedAt: verifiedPaused ? undefined : current?.startedAt,
      // 回读核实冲突仍有效时，以后端原冲突的时间重新接收进度。
      snapshotFloor: verifiedPaused ? undefined
        : stamp === undefined && checkpoint === undefined && progress.state !== 'running'
          ? afterCurrentMillisecond() : current?.snapshotFloor,
      request: current?.request,
      restored: checkpoint !== undefined,
      awaitingConflictCheck: checkpoint === undefined && progress.state === 'failed'
        && (current?.awaitingConflictCheck || (!current?.request && current?.progress.state === 'conflict')),
      cancel: current?.cancel === 'accepted' && progress.state !== 'running' && !current.request
        ? undefined : current?.cancel,
    });
    if (checkpoint === undefined && !current?.request && succeeded(progress)
      && current?.progress.state !== progress.state) void refreshAfterCommit();
  }

  // Vue 页面和应用入口可以重复挂载，释放最后一个订阅时也废弃该代的在途读取。
  function retain(): () => void {
    consumers += 1;
    const runtime = typeof window === 'undefined'
      ? undefined : (window as Window & {runtime?: {EventsOnMultiple?: unknown}}).runtime;
    if (!stopListener && typeof runtime?.EventsOnMultiple === 'function') {
      const generation = ++listenerGeneration;
      stopListener = EventsOn(progressEvent, (payload: InstallProgressPayload) => {
        if (generation === listenerGeneration) receive(payload);
      });
    }
    scheduleRecovery();
    let released = false;
    return () => {
      if (released) return;
      released = true;
      if (--consumers !== 0) return;
      listenerGeneration += 1;
      snapshotGeneration += 1;
      snapshotRead = undefined;
      scheduleRecovery();
      stopListener?.();
      stopListener = undefined;
    };
  }

  // 空列表同样有含义，补齐离开页面期间漏收的任务收尾。只清理本次读取覆盖的非请求任务。
  function restore(fresh = false): Promise<ReadonlySet<string> | undefined> {
    if (snapshotRead && !fresh) return snapshotRead;
    const requested = ++snapshotGeneration;
    const checkpoint = revision;
    const read = (async (): Promise<ReadonlySet<string> | undefined> => {
      try {
        const snapshots = (await ListInstallProgressSnapshots()) ?? [];
        if (requested !== snapshotGeneration) return;
        const keys = new Set(snapshots.map(({packageKey}) => packageKey));
        for (const snapshot of snapshots) receive(snapshot, checkpoint);
        let missedTerminal = false;
        for (const entry of entries.values()) {
          if (entry.revision > checkpoint || entry.request) continue;
          if (entry.awaitingConflictCheck) {
            // 有效冲突会在 receive 中清除待确认标记。成功回读仍未确认则收束为本次失败。
            save({...entry, awaitingConflictCheck: false, snapshotFloor: afterCurrentMillisecond()});
            continue;
          }
          if (keys.has(entry.key)) continue;
          if (!entry.restored && entry.progress.state !== 'running' && entry.progress.state !== 'conflict') continue;
          if (entry.progress.state === 'running' && !entry.cancel) missedTerminal = true;
          save({...entry, progress: modProgress('idle'),
            cancel: entry.cancel === 'requesting' ? entry.cancel : undefined, snapshotFloor: afterCurrentMillisecond()});
        }
        if (missedTerminal) void refreshAfterCommit();
        return keys;
      } catch (error) {
        if (requested !== snapshotGeneration) return;
        throw error;
      }
    })().finally(() => {
      if (snapshotRead === read) snapshotRead = undefined;
    });
    snapshotRead = read;
    return read;
  }

  async function reconcile(fresh = true): Promise<ReadonlySet<string> | undefined> {
    try {
      return await restore(fresh);
    } catch (error) {
      console.warn('无法核对模组安装状态', error);
      return;
    }
  }

  // 继续前的资格检查可能失败，但后端保留原冲突。只有后端仍报告冲突才恢复修复入口。
  async function readPausedConflict(key: string): Promise<PausedConflictRead> {
    try {
      const snapshots = (await ListInstallProgressSnapshots()) ?? [];
      const snapshot = snapshots.find(item => item.packageKey === key);
      const conflict = snapshot?.state === 'conflict' ? projectModProgress(snapshot).conflict : undefined;
      return conflict ? {type: 'present', conflict} : {type: 'absent'};
    } catch (error) {
      console.warn('无法核对安装冲突是否仍待处理', error);
      return {type: 'unavailable'};
    }
  }

  // =============== 写入、冲突决策和取消 ===============
  // 说明：调用前占用设备写入状态，重复提交和旧对话框的决策在调用 Wails 前被拦截。
  function startStatus(command: Command, kind: ModOperationKind): string {
    switch (command.type) {
      case 'install': return '准备安装';
      case 'update': return '准备更新';
      case 'uninstall': return '准备卸载';
      case 'continue':
        if (command.abandon) return '正在放弃更新';
        if (kind === 'update') return '正在继续更新';
        return command.decision === 'skip' ? '跳过冲突并继续安装' : '处理冲突并继续安装';
    }
  }

  function invoke(command: Command): Promise<contract.PackageInstallResult> {
    switch (command.type) {
      case 'install': return InstallRemotePackage(command.pack);
      case 'update': return updateInstalledMod(command.key, command.targetKey);
      case 'continue': return ContinueRemotePackageInstall(command.key, command.decision);
      case 'uninstall': return UninstallRemotePackage(command.key);
    }
  }

  function finish(entry: Entry, progress: ModOperationProgress, awaitingConflictCheck = false): void {
    save({...entry, progress, awaitingConflictCheck,
      snapshotFloor: awaitingConflictCheck ? undefined : afterCurrentMillisecond()});
  }

  async function execute(command: Command, notify?: AfterChange): Promise<ActionResult> {
    const key = command.type === 'install' ? command.pack.key
      : command.type === 'update' ? command.targetKey : command.key;
    const prior = entries.get(key);
    if (busy.value || (command.type === 'continue'
      ? prior?.progress.state !== 'conflict' || prior.progress.conflict !== command.conflict
        || !modConflictActions(command.conflict).includes(command.decision)
      : command.type !== 'uninstall' && prior?.progress.state === 'conflict')) return {type: 'blocked'};

    const kind = command.type === 'continue' ? (prior?.previousKey || previousVersion(key) ? 'update' : 'install')
      : command.type;
    const previousKey = command.type === 'update' ? command.key
      : kind !== 'uninstall' ? prior?.previousKey ?? previousVersion(key) : undefined;
    const start = modProgress('running', startStatus(command, kind),
      kind === 'update' ? (command.type === 'continue' ? prior?.progress.percent ?? 0 : 0) : 1);
    const release = retain();
    save({
      key, kind, previousKey, progress: start,
      revision: 0, stamp: prior?.stamp, startedAt: now(), snapshotFloor: prior?.snapshotFloor, request: command,
    });
    try {
      const result = await invoke(command);
      const current = entries.get(key);
      if (current?.request !== command) return {type: 'blocked'};
      const progressState = current.progress.state;
      if (progressState === 'abandoned') return {type: 'abandoned'};
      if (progressState === 'cancelled' || progressState === 'source-cancelled') {
        return {type: progressState === 'cancelled' && cancelOwnsFeedback(current) ? 'blocked' : progressState};
      }
      if (progressState === 'conflict' || progressState === 'failed') {
        const error = current.progress.failure;
        if (progressState === 'failed' && cancelOwnsFeedback(current)) return {type: 'blocked'};
        return {type: progressState, error, cause: new Error(error)};
      }
      const state = kind === 'uninstall' ? 'uninstalled' : 'installed';
      const defaultMessage = kind === 'update' ? '更新完成' : kind === 'install' ? '安装完成' : '卸载完成';
      finish(current, modProgress(state, result.message || defaultMessage, 100));
      await refreshAfterCommit(notify);
      return {type: 'success', result};
    } catch (cause) {
      const error = formatErrorMessage(cause);
      const failure = modFailureState(error);
      const discarding = command.type === 'continue' && command.decision === 'fail';
      const initial = entries.get(key);
      if (initial?.request !== command) return {type: 'blocked'};
      const ended = /用户选择终止安装|没有待处理的安装冲突|没有可继续处理的安装冲突|当前没有正在安装的整合包/.test(error);
      const paused = failure === 'failed' && !ended && !initial.progress.conflict
        && (command.type !== 'uninstall' || prior?.progress.state === 'conflict')
        ? await readPausedConflict(key) : undefined;
      const current = entries.get(key);
      if (current?.request !== command) return {type: 'blocked'};
      const {progress} = current;
      if (succeeded(progress) && !hasModCleanupFailure(error)) {
        finish(current, progress);
        await refreshAfterCommit(notify);
        return {type: 'blocked'};
      }
      if (!hasModCleanupFailure(error) && (progress.state === 'abandoned' || (discarding && ended))) {
        finish(current, modProgress('abandoned'));
        await refreshAfterCommit(notify);
        return {type: 'abandoned'};
      }
      if (!hasModCleanupFailure(error) && !hasModCleanupFailure(progress.failure)
        && (failure !== 'failed' || progress.state === 'cancelled' || progress.state === 'source-cancelled')) {
        const state = failure === 'failed' ? progress.state : failure;
        finish(current, state === 'cancelled' ? modProgress('cancelled') : modProgress('source-cancelled'));
        // 取消请求还在等待时，由发起取消的一页统一反馈。
        if (state === 'cancelled' && cancelOwnsFeedback(current)) return {type: 'blocked'};
        return {type: state === 'cancelled' ? 'cancelled' : 'source-cancelled'};
      }
      const previousConflict = prior?.progress.conflict;
      const readConflict = paused?.type === 'present' ? paused.conflict : undefined;
      const verified = readConflict && previousConflict && modConflictKey(readConflict) === modConflictKey(previousConflict)
        ? previousConflict : readConflict;
      const progressChanged = progress !== initial.progress;
      const conflict = progress.state === 'conflict' ? progress.conflict
        : progressChanged && progress.state !== 'failed' ? undefined : verified;
      if (conflict && !hasModCleanupFailure(error)) {
        finish(current, {...modProgress('conflict', '等待处理文件冲突', 100), conflict,
          failure: conflict.message || error});
        return {type: 'conflict', error, cause};
      }
      const detail = hasModCleanupFailure(progress.failure) ? progress.failure : error;
      const status = kind === 'update'
        ? (hasModCleanupFailure(detail) && current.cancel ? '取消清理失败' : '更新失败')
        : kind === 'uninstall' ? '卸载失败' : '安装失败';
      const awaitingConflictCheck = (paused?.type === 'unavailable' || (verified !== undefined && progressChanged))
        && !hasModCleanupFailure(detail);
      finish(current, modProgress('failed', status, 100, detail), awaitingConflictCheck);
      if (cancelOwnsFeedback(current) && hasModCleanupFailure(detail)) return {type: 'blocked'};
      return {type: 'failed', error: detail, cause};
    } finally {
      const current = entries.get(key);
      if (current?.request === command) {
        save({...current, request: undefined,
          cancel: current.cancel === 'reported' || (current.cancel === 'accepted' && !cancelling(current))
            ? undefined : current.cancel});
      }
      release();
    }
  }

  // 发起取消的一侧正在反馈或已反馈时，原命令不再重复通知。
  function cancelOwnsFeedback(entry: Entry): boolean {
    return entry.cancel === 'requesting' || entry.cancel === 'reported';
  }

  // 已接受取消时后台可能继续清理，运行中进度继续显示，直到事件或快照确认终态。
  async function cancel(key: string): Promise<CancelResult> {
    const initial = entries.get(key);
    if (!initial || initial.kind === 'uninstall' || initial.progress.state !== 'running'
      || initial.cancel || initial.progress.stage === 'cleanup'
      || (initial.request?.type === 'continue' && initial.request.decision === 'fail')) {
      return {type: 'blocked'};
    }
    const release = retain();
    save({...initial, cancel: 'requesting'});
    let reported = false;
    function report(result: CancelResult): CancelResult {
      reported = true;
      return result;
    }
    try {
      await CancelRemotePackageInstall(key);
      if (!entries.get(key)?.request && entries.get(key)?.progress.state === 'running') {
        await reconcile();
      }
      const current = entries.get(key);
      if (!current) return {type: 'missing'};
      if (succeeded(current.progress)) return {type: 'finished'};
      if (current.progress.state === 'failed') {
        return report({type: hasModCleanupFailure(current.progress.failure) ? 'cleanup-failed' : 'failed',
          error: current.progress.failure});
      }
      if (current.progress.state === 'idle') {
        finish(current, modProgress('cancelled'));
        return report({type: 'cancelled'});
      }
      if (current.progress.state === 'cancelled' || current.progress.state === 'abandoned') {
        return report({type: 'cancelled'});
      }
      if (current.progress.state !== 'running') return {type: 'missing'};
      save({...current, cancel: 'accepted'});
      return {type: 'pending'};
    } catch (cause) {
      const error = formatErrorMessage(cause);
      await reconcile();
      const current = entries.get(key);
      if (hasModCleanupFailure(error)) {
        if (current && !succeeded(current.progress)) {
          finish(current, modProgress('failed', '取消清理失败', 100, error));
        }
        return report({type: 'cleanup-failed', error});
      }
      if (current && succeeded(current.progress)) return {type: 'finished'};
      if (current?.progress.state === 'cancelled' || current?.progress.state === 'abandoned') {
        return report({type: 'cancelled'});
      }
      if (current?.progress.state === 'failed' && hasModCleanupFailure(current.progress.failure)) {
        return report({type: 'cleanup-failed', error: current.progress.failure});
      }
      if (error.includes('当前没有正在安装的整合包') && current?.progress.state !== 'running') {
        return {type: 'missing'};
      }
      return {type: 'failed', error};
    } finally {
      const current = entries.get(key);
      if (current?.cancel === 'requesting') {
        save({...current, cancel: reported && current.request ? 'reported' : undefined});
      }
      release();
    }
  }

  return {
    operations, busy, retain, restore, cancel,
    get: (key) => {
      const entry = entries.get(key);
      return entry && projectEntry(entry);
    },
    install: (pack: modDependence.RemoteModPackageDTO) => execute({type: 'install', pack}),
    update: (key: string, targetKey: string, notify?: AfterChange) =>
      execute({type: 'update', key, targetKey}, notify),
    continueInstall: (key: string, decision: InstallConflictAction, conflict: Conflict,
      abandon = false, notify?: AfterChange) =>
      execute({type: 'continue', key, decision, conflict, abandon}, notify),
    uninstall: (key: string, notify?: AfterChange) => execute({type: 'uninstall', key}, notify),
  };
}

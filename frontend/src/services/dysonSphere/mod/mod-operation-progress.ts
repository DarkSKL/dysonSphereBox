import type {contract} from '../../../../wailsjs/go/models';
import type {InstallConflictAction, InstallProgressPayload} from '../../../types/mod';
import {formatDownloadSpeed} from '../../../utils/format';

// =============== 安装器状态归一化 ===============
// 说明：保留后端进度字段的业务含义，只在投影时补默认文案和下载速度。
/** 页面共用的模组任务种类。 */
export type ModOperationKind = 'install' | 'update' | 'uninstall';

/** 两页共用的单包进度，取消和来源切换由后端证据区分。 */
export interface ModOperationProgress {
  state: 'idle' | 'running' | 'conflict' | 'failed' | 'cancelled'
    | 'source-cancelled' | 'installed' | 'uninstalled' | 'abandoned';
  status: string;
  percent: number;
  speed: string;
  failure: string;
  stage?: string;
  conflict?: InstallProgressPayload['conflict'];
}

/** 构建启动、终止或已无后端任务时的本地进度。 */
export function modProgress(
  state: ModOperationProgress['state'],
  status = '',
  percent = 0,
  failure = '',
): ModOperationProgress {
  return {state, status, percent, speed: '', failure};
}

/** 清理或恢复失败必须继续显示，即使同一错误也指出操作已经取消。 */
export function hasModCleanupFailure(text: string): boolean {
  return /清理失败|恢复失败|回滚失败/.test(text);
}

/** 识别安装器通信中的用户取消、来源切换拒绝及其它失败。 */
export function modFailureState(text: string): 'cancelled' | 'source-cancelled' | 'failed' {
  if (hasModCleanupFailure(text)) return 'failed';
  if (text.includes('已取消切换模组来源')) return 'source-cancelled';
  if (text.includes('安装已取消')) return 'cancelled';
  return 'failed';
}

/** 拆开 Go 纳秒时间，保留亚毫秒顺序并兼容 WebView 的编译目标。 */
export interface ModProgressTime {
  readonly milliseconds: number;
  readonly nanoseconds: number;
}

/** 旧事件或无效的时间字段由仓库按接收顺序处理。 */
export function modProgressTime(value: unknown): ModProgressTime | undefined {
  if (typeof value !== 'string' || value.startsWith('0001-')) return;
  const parts = /^(\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2})(?:\.(\d{1,9}))?(Z|[+-]\d{2}:\d{2})$/.exec(value);
  if (!parts) return;
  const milliseconds = Date.parse(parts[1] + parts[3]);
  if (!Number.isFinite(milliseconds)) return;
  const fraction = (parts[2] ?? '').padEnd(9, '0');
  return {
    milliseconds: milliseconds + Number(fraction.slice(0, 3)),
    nanoseconds: Number(fraction.slice(3)),
  };
}

/** 比较同设备的两个时间，Wails 事件与 SQLite 快照可能出现在同一毫秒。 */
export function compareModProgressTime(a: ModProgressTime, b: ModProgressTime): number {
  return a.milliseconds - b.milliseconds || a.nanoseconds - b.nanoseconds;
}

/** 统一实时事件和恢复快照，百分比和速度可安全传给两页卡片。 */
export function projectModProgress(payload: InstallProgressPayload): ModOperationProgress {
  const {state, stage, status, message, errorMessage, conflict} = payload;
  const error = errorMessage || conflict?.message || message || status;
  const result: ModOperationProgress = {
    ...modProgress('running', status || message, Math.max(0, Math.min(
      100, Number.isFinite(payload.percent) ? payload.percent : 0,
    ))),
    stage,
  };
  switch (state) {
    case 'done':
    case 'installed':
      result.state = 'installed';
      break;
    case 'uninstalled':
      result.state = 'uninstalled';
      break;
    case 'running':
      if (stage === 'download') result.speed = formatDownloadSpeed(payload.bytesPerSecond || 0);
      break;
    case 'conflict':
      return conflict?.componentKey && conflict.targetPath
        ? {...result, state, conflict, failure: error || '等待处理安装冲突'}
        : modProgress('failed', '安装失败', 100, '安装冲突证据已失效，请重新开始');
    case 'failed': {
      if (stage === 'abandoned' || error?.startsWith('用户选择终止安装')) return modProgress('abandoned');
      result.state = modFailureState([errorMessage, message, status].filter(Boolean).join(' '));
      if (result.state !== 'failed') return modProgress(result.state);
      if (stage === 'cancelled' && !hasModCleanupFailure(error)) return modProgress('cancelled');
      result.failure = error || '操作失败';
      break;
    }
    default:
      return modProgress('idle');
  }
  return result;
}

/** 市场卡片的稳定安装优先；取消恢复常态，回滚故障和待处理冲突仍显示。 */
export function showsModFailure(progress: ModOperationProgress, installed: boolean): boolean {
  return progress.state === 'conflict'
    || (progress.state === 'failed' && (!installed || hasModCleanupFailure(progress.failure)));
}

// Thunderstore 完整键使用冒号分隔来源、作者、包名和版本，保留字段原有的连字符。
function thunderstoreKeyParts(key: string): [namespace: string, name: string, version: string] | undefined {
  const [source, namespace, name, version, ...rest] = key.split(':');
  if (source !== 'thunderstore' || rest.length || !namespace?.trim() || !name?.trim() || !version?.trim()) return;
  return [namespace, name, version];
}

/** 用来源和模组身份把新版本任务投影到仍在列表中的旧版本。 */
export function modPackageIdentity(key: string): string | undefined {
  const parts = thunderstoreKeyParts(key);
  if (parts) return `thunderstore:${parts[0]}:${parts[1]}`.toLowerCase();
}

/** 在缺少安装摘要时用完整键展示标题，旧格式继续显示原键。 */
export function modPackageKeyTitle(key: string): string {
  const parts = thunderstoreKeyParts(key);
  return parts ? `${parts[1]}（${parts[0]}，${parts[2]}）` : key;
}

/** 为冲突说明和处理动作读取同一目标类型，兼容旧快照的目录提示和文件摘要。 */
export function modConflictTargetKind(conflict: contract.InstallConflictDTO): 'file' | 'directory' | 'missing' | 'unknown' {
  const kind = conflict.targetKind;
  if (kind === 'file' || kind === 'directory' || kind === 'missing') return kind;
  if (kind !== undefined && kind !== '') return 'unknown';
  const relativePath = (conflict.relativePath || '').replace(/[\\/]+$/, '');
  const path = relativePath || (conflict.targetPath || '').replace(/[\\/]+$/, '');
  const basename = path.split(/[\\/]/).at(-1);
  if (basename && conflict.message === `${basename} 已存在且是目录，请跳过或终止安装`) return 'directory';
  return conflict.existingSha256?.trim() ? 'file' : 'unknown';
}

/** 读取冲突附带的归属保护提示，兼容没有这条提示的旧快照。 */
export function modConflictOverwriteBlockedReason(conflict: contract.InstallConflictDTO): string {
  const reason = 'overwriteBlockedReason' in conflict ? conflict.overwriteBlockedReason : undefined;
  return typeof reason === 'string' ? reason.trim() : '';
}

/** 市场和已安装页共用可执行决策，目录和受保护的目标只允许跳过或中止。 */
export function modConflictActions(
  conflict: contract.InstallConflictDTO,
): readonly InstallConflictAction[] {
  return modConflictTargetKind(conflict) === 'file' && !modConflictOverwriteBlockedReason(conflict)
    ? ['overwrite', 'skip', 'fail'] : ['skip', 'fail'];
}

/** 按后端授权证据区分冲突，目录变为普通文件时必须重新确认。 */
export function modConflictKey(conflict: contract.InstallConflictDTO): string {
  const path = (value?: string): string => (value ?? '').replaceAll('\\', '/').toLowerCase();
  return JSON.stringify([
    conflict.packageKey ?? '',
    conflict.componentKey ?? '',
    path(conflict.targetPath),
    path(conflict.relativePath),
    conflict.incomingSha256?.toLowerCase() ?? '',
    conflict.existingSha256?.toLowerCase() ?? '',
    conflict.existingPackageKey ?? '',
    conflict.existingComponentKey ?? '',
    modConflictTargetKind(conflict),
    modConflictOverwriteBlockedReason(conflict),
  ]);
}

// 文件职责：统一种子查找器的错误分类、用户可操作文案与脱敏日志输出。
// 使用：Worker 错误、Engine 调度与仓库在抛出或记录失败前调用；界面只展示 userMessageForError 的结果。
// 边界：不记录原始异常栈、完整星图或用户剪贴板内容；取消使用独立终态，不作为工具故障日志输出。

import type {SeedFinderErrorInfo} from './types'
import {ENGINE_VERSION} from './version'

export type SeedFinderErrorCode =
  | 'INVALID_INPUT'
  | 'LOAD_FAILED'
  | 'VERSION_MISMATCH'
  | 'TIMEOUT'
  | 'ENGINE_FAILED'
  | 'INVALID_RESULT'
  | 'LIMIT_EXCEEDED'
  | 'SUPERSEDED'

const ERROR_MESSAGES: Readonly<Record<SeedFinderErrorCode, string>> = {
  INVALID_INPUT: '输入有误，请检查后重试',
  LOAD_FAILED: '离线计算引擎加载失败，请重试；若仍失败请重新安装完整版本',
  VERSION_MISMATCH: '计算引擎版本与当前应用不匹配，请重新安装完整版本',
  TIMEOUT: '计算超时，已完成的结果已保留，请重试',
  ENGINE_FAILED: '计算引擎异常退出，请重试',
  INVALID_RESULT: '计算结果校验失败，未写入当前结果，请重试',
  LIMIT_EXCEEDED: '查询规模超过单次上限，请缩小范围或减少规则后重试',
  SUPERSEDED: '查询已被更新的请求替代',
}

export const SEED_FINDER_ERROR_CODES = Object.keys(ERROR_MESSAGES) as readonly SeedFinderErrorCode[]

export function isSeedFinderErrorCode(value: unknown): value is SeedFinderErrorCode {
  return typeof value === 'string' && (SEED_FINDER_ERROR_CODES as readonly string[]).includes(value)
}

export function defaultErrorMessage(code: SeedFinderErrorCode): string {
  return ERROR_MESSAGES[code]
}

// =============== 错误对象 ===============
// 说明：保留错误码与阶段供内部调度判断，同时为界面提供直接可展示的中文文案。
export class SeedFinderError extends Error {
  readonly code: SeedFinderErrorCode
  readonly stage?: string
  readonly engineVersion: string

  constructor(code: SeedFinderErrorCode, message?: string, options: {stage?: string; engineVersion?: string} = {}) {
    super(message || ERROR_MESSAGES[code])
    this.name = 'SeedFinderError'
    this.code = code
    this.stage = options.stage
    this.engineVersion = options.engineVersion || ENGINE_VERSION
  }

  toInfo(): SeedFinderErrorInfo {
    return {
      code: this.code,
      message: this.message,
      ...(this.stage ? {stage: this.stage} : {}),
    }
  }
}

// =============== 文案归一 ===============
// 说明：非预期异常不向界面泄露原始堆栈或底层 WASM 细节，统一转换为可操作提示。
export function userMessageForError(error: unknown): string {
  return error instanceof SeedFinderError ? error.message : ERROR_MESSAGES.ENGINE_FAILED
}

export function toSeedFinderError(error: unknown, fallbackCode: SeedFinderErrorCode = 'ENGINE_FAILED', stage?: string): SeedFinderError {
  if (error instanceof SeedFinderError) return error
  return new SeedFinderError(fallbackCode, undefined, {stage})
}

export function errorFromInfo(info: SeedFinderErrorInfo): SeedFinderError {
  const code: SeedFinderErrorCode = isSeedFinderErrorCode(info.code) ? info.code : 'ENGINE_FAILED'
  const message = typeof info.message === 'string' && info.message.trim()
    ? info.message.trim().slice(0, 200)
    : undefined
  return new SeedFinderError(code, message || ERROR_MESSAGES[code], {stage: info.stage})
}

// =============== 脱敏日志 ===============
// 说明：仅输出阶段、错误码与引擎版本，便于诊断分类，不附加用户输入或原始异常内容。
export function logSeedFinderFailure(stage: string, error: unknown): void {
  const normalized = toSeedFinderError(error, 'ENGINE_FAILED', stage)
  if (normalized.code === 'SUPERSEDED') return
  console.warn('[seed-finder]', {
    stage: normalized.stage || stage,
    code: normalized.code,
    engineVersion: normalized.engineVersion,
  })
}

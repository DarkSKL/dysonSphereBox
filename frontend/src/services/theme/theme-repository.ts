import {shallowRef} from 'vue'
import type {library} from '../../../wailsjs/go/models'
import * as bridge from '../../../wailsjs/go/theme/ThemeService'
import {scopedQueries} from '../query'
import type {Theme} from './types'
import {recoverSphereFrames} from './sphere-frame'

// =============== 主题服务边界 ===============
// 由 Go 根据当前进程、服务端档位和本机登录决定允许的操作。窗口只持有不可推导账号的主题会话标识。
export type Summary = library.Summary
export type Review = library.Review
export type LibraryState = library.State
export type SavedWork = library.File
export type Management = 'create' | 'copy' | 'rename' | 'apply' | 'reset' | 'delete'
const scope = shallowRef('')
const query = scopedQueries('personal-theme', scope)
const files = query('work', (key: {id: string; draft: boolean}) => bridge.OpenWork(scope.value, key.id, key.draft))
let generation = 0
let latestRequest = 0

export function forgetLibrary() {
  generation++
  scope.value = ''
}

export async function readLibrary(verify = false): Promise<LibraryState> {
  const now = generation
  const request = ++latestRequest
  const snapshot = await bridge.GetState(verify)
  if (now !== generation) throw new Error('账号已切换，请重新打开主题库')
  if (request === latestRequest) scope.value = snapshot.session
  return snapshot
}

export async function readWork(session: string, id: string, draft = false): Promise<SavedWork> {
  if (!session || scope.value !== session) throw new Error('账号已切换')
  return files.load({id, draft}, true)
}

export const themeRepository = {
  startDesigner: bridge.OpenDesigner,
  deleteWorks: bridge.DeleteWorks,
  history: bridge.ListHistory, revision: bridge.PreviewRevision,
  inspect: bridge.PreviewImport, changeBackground: bridge.PreviewBackground, relink: bridge.Relink,
  applyReview: bridge.ConfirmImport, discardReview: bridge.CancelImport,
  pickAsset: bridge.PickAsset, save: bridge.SaveDesign, draft: bridge.SaveDraft, discardDraft: bridge.RemoveDraft,
  manage: (session: string, action: Management, item?: Summary, name = '') =>
    bridge.Manage(session, action, item?.id ?? '', name, item?.revision ?? 0),
}

export function asTheme(file: Pick<SavedWork, 'content'>): Theme {
  const item = JSON.parse(file.content) as Theme
  if (item?.version !== 1) throw new Error('主题版本不受支持，请升级盒子或检查文件')
  recoverSphereFrames(item)
  return item
}

export function failureText(error: unknown) {
  if (error instanceof Error) return error.message
  if (typeof error === 'string') return error
  return '主题操作失败，请稍后重试'
}

export const dateOf = (value: number) => new Intl.DateTimeFormat('zh-CN', {
  month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', hourCycle: 'h23',
}).format(value)

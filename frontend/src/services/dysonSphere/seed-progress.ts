// 文件职责：订阅原生有序扫描进度。使用：页面挂载后注册。边界：无 Wails 时安全空转。
import {EventsOn} from '../../../wailsjs/runtime/runtime'
import type {SearchProgressEvent} from '../../types/seed'

export function observeSeedSearch(listener: (progress: SearchProgressEvent) => void): () => void {
  const host = window as Window & {runtime?: {EventsOnMultiple?: unknown}}
  if (typeof host.runtime?.EventsOnMultiple !== 'function') return () => {}
  return EventsOn('seed:searchProgress', listener)
}

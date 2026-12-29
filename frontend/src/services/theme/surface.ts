import {inject, type InjectionKey} from 'vue'
import type {HomeSphereConfig} from '../../composables/dysonSphere/useHomeSphereConfig'
import type {Layer, MediaScope, SurfaceMode, Target} from './types'

// =============== 画布上下文 ===============
// 表层只知道请求跳转、挂接控件和素材位置，预览不会取得主窗口的命令处理器。
export interface SurfaceContext {
  mode: SurfaceMode
  media: MediaScope
  selected: string[]
  parts: Map<string, Set<string>>
  sphere?: HomeSphereConfig
  target: (to: Target) => void
  mount: (node: Layer, el: HTMLElement | null) => void
  pointer: (node: Layer, event: PointerEvent, handle?: string) => void
  notice: (text: string) => void
  samples: Map<string, {keyword: string; page: number; detail: string; category?: string}>
}
export const surfaceKey: InjectionKey<SurfaceContext> = Symbol('theme-surface')
export const sphereSnapshotKey: InjectionKey<() => HomeSphereConfig | undefined> = Symbol('home-scene')
export const useSurface = () => {
  const s = inject(surfaceKey)
  if (!s) throw new Error('缺少主题画布')
  return s
}

export function mediaUrl(scope: MediaScope, ref?: string) {
  if (!ref || !scope.session || !/^assets\/[a-f0-9]{64}\.(?:jpg|jpeg|png|webp|gif|mp4)$/.test(ref)) return ''
  const query = scope.ticket ? '?preview=' + scope.ticket : scope.work ? '?work=' + scope.work : ''
  return '/_dsbox-theme/' + scope.session + '/' + ref + query
}

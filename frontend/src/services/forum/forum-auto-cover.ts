import {accountSessionKey} from '../system/account'
import type {ForumCoverTheme, ForumResource, ForumSelectedLocalFile} from '../../types/forum'
import {readLocalBlueprintText} from './forum'

// =============== 工程图封面缓存 ===============
// 按会话隔离生成结果与在途请求；同一路径重新选择时使用新的文件对象，避免沿用变更前的图。
export type ForumCoverBlueprint =
  | {kind: 'inline'; code: string}
  | {kind: 'file'; file: ForumSelectedLocalFile}
  | {kind: 'remote'; resource: ForumResource}

export interface ForumBlueprintCover {
  jpeg: string
  bytes: number
}

const fileKeys = new WeakMap<ForumSelectedLocalFile, number>()
let nextFileKey = 0
let scope = ''
const cache = new Map<string, ForumBlueprintCover>()
const pending = new Map<string, Promise<ForumBlueprintCover | null>>()

export function blueprintSourceKey(source: ForumCoverBlueprint): string {
  if (source.kind === 'inline') return 'inline:' + source.code
  if (source.kind === 'remote') return 'remote:' + source.resource.id + ':' + (source.resource.sha256 ?? '')
  if (!fileKeys.has(source.file)) fileKeys.set(source.file, ++nextFileKey)
  return 'file:' + fileKeys.get(source.file)
}

/** JPEG 只在提交时传入桌面桥，按 Base64 尾部填充还原原始字节数。 */
export function coverJpegBytes(base64 = ''): number {
  return Math.max(0, Math.floor(base64.length * 3 / 4) - (base64.endsWith('==') ? 2 : base64.endsWith('=') ? 1 : 0))
}

// =============== 离屏渲染 ===============
// 仅复用工程图引擎的纯图模式，最终以双倍分辨率等比缩放到带留白的标准封面，不创建 WebGL 实例。
async function renderCover(source: ForumCoverBlueprint, theme: ForumCoverTheme, session: string, signal: AbortSignal): Promise<ForumBlueprintCover> {
  let code: string
  if (source.kind === 'inline') code = source.code
  else if (source.kind === 'file') code = await readLocalBlueprintText(source.file.path)
  else {
    const {ensureForumBlueprintCode} = await import('./forum-blueprint-preview-cache')
    if (session !== accountSessionKey.value || signal.aborted) throw new Error('预览已失效')
    code = await ensureForumBlueprintCode(session, source.resource)
  }
  if (session !== accountSessionKey.value || signal.aborted) throw new Error('预览已失效')
  const [{renderBlueprintFloorplan, defaultFloorplanLayers}, {resolveFloorplanPalette}] = await Promise.all([
    import('../../packages/blueprint-charts/src'), import('../../packages/blueprint-charts/src/theme'),
  ])
  const drawing = await renderBlueprintFloorplan(code, {
    occupancy: 'production', theme, signal, pure: true, buildingList: false,
    width: 1824, height: 984, layers: {...defaultFloorplanLayers, emptyRects: false, recipeIcons: true},
  })
  signal.throwIfAborted()
  const canvas = document.createElement('canvas')
  canvas.width = 960
  canvas.height = 540
  const ctx = canvas.getContext('2d')
  if (!ctx) throw new Error('工程图画布不可用')
  ctx.fillStyle = resolveFloorplanPalette(theme).sheetBg
  ctx.fillRect(0, 0, canvas.width, canvas.height)
  const scale = Math.min((canvas.width - 48) / drawing.width, (canvas.height - 48) / drawing.height)
  const width = drawing.width * scale
  const height = drawing.height * scale
  ctx.imageSmoothingQuality = 'high'
  ctx.drawImage(drawing, (canvas.width - width) / 2, (canvas.height - height) / 2, width, height)
  const data = canvas.toDataURL('image/jpeg', 0.92)
  if (!data.startsWith('data:image/jpeg;base64,')) throw new Error('工程图导出失败')
  const jpeg = data.slice(data.indexOf(',') + 1)
  return {jpeg, bytes: coverJpegBytes(jpeg)}
}

/** 解析失败、切号或超时均回退自动预设。失败结果不缓存，允许后续重新选择。 */
export function generateForumBlueprintCover(source: ForumCoverBlueprint, theme: ForumCoverTheme = 'dark'): Promise<ForumBlueprintCover | null> {
  const session = accountSessionKey.value
  if (scope !== session) {
    cache.clear()
    pending.clear()
    scope = session
  }
  const key = theme + ':' + blueprintSourceKey(source)
  const hit = cache.get(key)
  if (hit) return Promise.resolve(hit)
  const inflight = pending.get(key)
  if (inflight) return inflight
  const controller = new AbortController()
  let timer: ReturnType<typeof setTimeout>
  const timeout = new Promise<null>(resolve => {
    timer = setTimeout(() => { controller.abort(); resolve(null) }, 6000)
  })
  const task = Promise.race([renderCover(source, theme, session, controller.signal), timeout])
    .then(result => {
      if (!result || accountSessionKey.value !== session || scope !== session) return null
      if (cache.size >= 6) cache.delete(cache.keys().next().value!)
      cache.set(key, result)
      return result
    }).catch(() => null).finally(() => {
      clearTimeout(timer)
      if (pending.get(key) === task) pending.delete(key)
    })
  pending.set(key, task)
  return task
}

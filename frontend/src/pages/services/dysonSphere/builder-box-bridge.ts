// =============== 蓝图建造 · 盒子桌面桥接 ===============
// 说明：封装桌面端盒子蓝图库读写与系统剪贴板访问，供蓝图建造工作区按需调用。
// 边界：独立预览与离线构建（MODE === 'builder-preview'）绝不引入 Wails 运行时或环境管理绑定，避免增加独立包体积。

export interface BoxBlueprintEntry {
  readonly id: string
  readonly parentId: string
  readonly type: 'folder' | 'blueprint'
  readonly name: string
  readonly state: string
  readonly updatedAt: string
  readonly childCount: number
  readonly blueprintKind: string
  readonly sizeBytes: number
}

export interface BoxBlueprintBreadcrumb {
  readonly id: string
  readonly name: string
}

export interface BoxBlueprintListing {
  readonly parentId: string
  readonly breadcrumbs: readonly BoxBlueprintBreadcrumb[]
  readonly items: readonly BoxBlueprintEntry[]
  readonly totalBlueprints: number
  readonly enabledBlueprints: number
  readonly totalFolders: number
}

export interface BoxBlueprintLoaded {
  readonly itemId: string
  readonly parentId: string
  readonly name: string
  readonly code: string
  readonly kind: string
  readonly libraryPath: string
}

export interface BoxBlueprintSaveResult {
  readonly message: string
  readonly itemId?: string
  readonly name?: string
}

interface DesktopBridgeWindow extends Window {
  go?: {
    environment?: {
      EnvironmentManagerService?: {
        ListBlueprints?: unknown
        GetBlueprintDetail?: unknown
        SaveGeneratedBlueprint?: unknown
        EnableGeneratedBlueprint?: unknown
      }
    }
  }
  runtime?: {
    ClipboardSetText?: unknown
  }
}

/** 判断当前环境是否具备桌面端盒子蓝图库绑定。 */
export function hasBoxBlueprintLibrary(): boolean {
  if (import.meta.env.MODE === 'builder-preview' || typeof window === 'undefined') return false
  const service = (window as DesktopBridgeWindow).go?.environment?.EnvironmentManagerService
  return (
    typeof service?.ListBlueprints === 'function' &&
    typeof service?.GetBlueprintDetail === 'function' &&
    typeof service?.SaveGeneratedBlueprint === 'function'
  )
}

/** 写入剪贴板：桌面端优先调用 Wails 原生剪贴板，非桌面环境自动回退浏览器 API。 */
export async function copyTextWithDesktopFallback(text: string): Promise<void> {
  if (import.meta.env.MODE !== 'builder-preview') {
    if (typeof window !== 'undefined' && typeof (window as DesktopBridgeWindow).runtime?.ClipboardSetText === 'function') {
      const {ClipboardSetText} = await import('../../../../wailsjs/runtime/runtime')
      const ok = await ClipboardSetText(text)
      if (ok) return
    }
  }
  await navigator.clipboard.writeText(text)
}

/** 分目录列出盒子蓝图库条目，保留面包屑与启停状态。 */
export async function listBoxBlueprints(parentId: string, query: string): Promise<BoxBlueprintListing> {
  if (import.meta.env.MODE === 'builder-preview' || !hasBoxBlueprintLibrary()) {
    throw Error('请在戴森球盒子桌面端访问盒子蓝图库')
  }
  const {listEnvironmentBlueprints} = await import('./environment')
  const page = await listEnvironmentBlueprints(parentId, query)
  return {
    parentId: page.parentId ?? '',
    breadcrumbs: (page.breadcrumbs ?? []).map((item) => ({
      id: item.id,
      name: item.name,
    })),
    items: (page.items ?? []).map((item) => ({
      id: item.id,
      parentId: item.parentId ?? '',
      type: item.type === 'folder' ? 'folder' : 'blueprint',
      name: item.name,
      state: item.state ?? '',
      updatedAt: item.updatedAt ?? '',
      childCount: item.childCount ?? 0,
      blueprintKind: item.blueprintKind ?? '',
      sizeBytes: item.sizeBytes ?? 0,
    })),
    totalBlueprints: page.totalBlueprints ?? 0,
    enabledBlueprints: page.enabledBlueprints ?? 0,
    totalFolders: page.totalFolders ?? 0,
  }
}

/** 按蓝图库短标识读取完整蓝图编码与元信息。 */
export async function loadBoxBlueprint(itemId: string): Promise<BoxBlueprintLoaded> {
  if (import.meta.env.MODE === 'builder-preview' || !hasBoxBlueprintLibrary()) {
    throw Error('请在戴森球盒子桌面端读取盒子蓝图库')
  }
  const {getEnvironmentBlueprintDetail} = await import('./environment')
  const detail = await getEnvironmentBlueprintDetail(itemId)
  return {
    itemId: detail.item?.id ?? itemId,
    parentId: detail.item?.parentId ?? '',
    name: detail.item?.name ?? '蓝图',
    code: detail.code ?? '',
    kind: detail.kind ?? detail.item?.blueprintKind ?? '',
    libraryPath: detail.libraryPath ?? '',
  }
}

/** 将通过严格校验的游戏蓝图编码存入盒子蓝图库（同名覆盖客户端镜像，不自动改写游戏目录）。 */
export async function saveBoxBlueprint(
  parentId: string,
  name: string,
  code: string,
): Promise<BoxBlueprintSaveResult> {
  if (import.meta.env.MODE === 'builder-preview' || !hasBoxBlueprintLibrary()) {
    throw Error('请在戴森球盒子桌面端存入盒子蓝图库')
  }
  const {saveGeneratedEnvironmentBlueprint} = await import('./environment')
  const result = await saveGeneratedEnvironmentBlueprint(parentId, name, code)
  return {
    message: result.message || '已存入盒子蓝图库',
    itemId: result.blueprint?.id,
    name: result.blueprint?.name || name,
  }
}

/** 启用刚保存到盒子蓝图库的蓝图，将其同步到游戏蓝图目录。 */
export async function enableBoxBlueprint(itemId: string): Promise<string> {
  if (import.meta.env.MODE === 'builder-preview' || !hasBoxBlueprintLibrary()) {
    throw Error('请在戴森球盒子桌面端启用蓝图')
  }
  const {enableGeneratedEnvironmentBlueprint} = await import('./environment')
  const result = await enableGeneratedEnvironmentBlueprint(itemId)
  return result.message || '已启用并同步到游戏蓝图目录'
}

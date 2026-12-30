import {readonly, ref} from 'vue'

// =============== 蓝图跨页导航与交接 ===============
// 说明：统一承载资源库一次性标签请求与向「蓝图建造」送入蓝图的内存交接，不将大段蓝图编码写入路由地址栏。
// 边界：所有请求均在目标页挂载或 KeepAlive 激活后一次性消费，消费后立即释放内存引用。

let libraryRequested: 'blueprints' | 'mods' | undefined
export const requestBlueprintLibrary = (): void => { libraryRequested = 'blueprints' }
export const requestModLibrary = (): void => { libraryRequested = 'mods' }
export const consumeLibraryRequest = (): 'blueprints' | 'mods' | undefined => {
  const requested = libraryRequested
  libraryRequested = undefined
  return requested
}

export type BuilderImportSource = 'generator' | 'environment'

export interface BuilderImportRequest {
  readonly token: number
  readonly kind: 'code' | 'library-item'
  readonly source: BuilderImportSource
  readonly code?: string
  readonly itemId?: string
  readonly name?: string
  readonly parentId?: string
}

let builderRequestToken = 0
let pendingBuilderRequest: BuilderImportRequest | undefined
const builderRequestRevision = ref(0)

/** 供蓝图建造页监听同路径重复送入的只读序号。 */
export const blueprintBuilderImportRevision = readonly(builderRequestRevision)

/** 将量化生成或外部蓝图编码副本交接给「蓝图建造」页面。 */
export const requestBlueprintBuilderCode = (payload: {
  readonly code: string
  readonly name?: string
  readonly source: BuilderImportSource
}): number => {
  const token = ++builderRequestToken
  pendingBuilderRequest = {
    token,
    kind: 'code',
    source: payload.source,
    code: payload.code,
    name: payload.name,
  }
  builderRequestRevision.value = token
  return token
}

/** 将盒子资源库中的工厂蓝图条目交接给「蓝图建造」页面，仅传递短标识。 */
export const requestBlueprintBuilderLibraryItem = (payload: {
  readonly itemId: string
  readonly name?: string
  readonly parentId?: string
  readonly source?: BuilderImportSource
}): number => {
  const token = ++builderRequestToken
  pendingBuilderRequest = {
    token,
    kind: 'library-item',
    source: payload.source ?? 'environment',
    itemId: payload.itemId,
    name: payload.name,
    parentId: payload.parentId,
  }
  builderRequestRevision.value = token
  return token
}

/** 查看当前待处理的跨页蓝图交接请求但不消费。 */
export const peekBlueprintBuilderRequest = (): BuilderImportRequest | undefined => pendingBuilderRequest

/** 一次性消费跨页蓝图交接请求，若传入 expectedToken 则仅在令牌匹配时消费。 */
export const consumeBlueprintBuilderRequest = (expectedToken?: number): BuilderImportRequest | undefined => {
  if (!pendingBuilderRequest) return undefined
  if (expectedToken !== undefined && pendingBuilderRequest.token !== expectedToken) return undefined
  const request = pendingBuilderRequest
  pendingBuilderRequest = undefined
  return request
}

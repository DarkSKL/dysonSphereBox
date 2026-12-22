// 说明：生成器入库与模组页手动导入共用一次性标签请求，首次挂载或缓存页激活时消费，不改变路由缓存键。
let libraryRequested: 'blueprints' | 'mods' | undefined
export const requestBlueprintLibrary = (): void => { libraryRequested = 'blueprints' }
export const requestModLibrary = (): void => { libraryRequested = 'mods' }
export const consumeLibraryRequest = (): 'blueprints' | 'mods' | undefined => {
  const requested = libraryRequested
  libraryRequested = undefined
  return requested
}

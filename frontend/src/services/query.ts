import {QueryClient, useQuery, type QueryFilters, type QueryFunctionContext} from '@tanstack/vue-query'
import {watch, type Ref} from 'vue'

// Wails 负责连接与重试。网页的在线状态无法判定桌面桥和本地数据库是否可用。
export const queryClient = new QueryClient({
  defaultOptions: {queries: {retry: false, networkMode: 'always', staleTime: 15_000, refetchOnWindowFocus: false}},
})

/** 写入成功后让旧请求退出，并从当前已提交状态刷新所有订阅者。 */
export async function refreshQueries(filter: QueryFilters): Promise<void> {
  await queryClient.cancelQueries(filter)
  await queryClient.invalidateQueries(filter)
}

/** 为同一业务域的查询绑定身份边界，身份变更时移除旧查询和在途响应。 */
export function scopedQueries(domain: string, scope: Readonly<Ref<string>>) {
  watch(scope, (_, previous) => {
    if (previous) queryClient.removeQueries({queryKey: [domain, previous]})
  }, {flush: 'sync'})

  return function resource<K, T>(name: string, fetch: (key: K, force: boolean) => Promise<T>) {
    const keyOf = (key?: K) => [domain, scope.value, name, key] as const

    function options(key: K | undefined, enabled = true, force = false) {
      const expectedScope = scope.value
      return {
        queryKey: keyOf(key),
        enabled: enabled && Boolean(expectedScope) && key !== undefined,
        ...(force ? {staleTime: 0} : {}),
        queryFn: async ({queryKey, signal}: QueryFunctionContext): Promise<T> => {
          signal.throwIfAborted()
          if (!expectedScope || expectedScope !== scope.value || key === undefined) {
            throw new Error('数据作用域已切换')
          }
          // 写后失效也绕过 Go 的读缓存，覆盖服务端异步审核改变公开状态的场景。
          const result = await fetch(key, force || Boolean(queryClient.getQueryState(queryKey)?.isInvalidated))
          signal.throwIfAborted()
          return result
        },
      }
    }

    function use(key: () => K | undefined, enabled?: () => boolean) {
      return useQuery<T>(() => options(key(), enabled?.()), queryClient)
    }

    function load(key: K, force = false): Promise<T> {
      return queryClient.fetchQuery(options(key, true, force))
    }

    function filter(key?: K) {
      return {queryKey: key === undefined ? keyOf().slice(0, 3) : keyOf(key), exact: key !== undefined}
    }

    return {options, use, load, filter, keyOf}
  }
}

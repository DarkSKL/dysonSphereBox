import {provide, shallowReactive, shallowRef} from 'vue'
import {routeLocationKey, routerKey, useRouter, type RouteLocationRaw, type Router, type RouteLocationNormalizedLoaded} from 'vue-router'

// =============== 业务副本的页面状态 ===============
// 说明：复用主路由的记录和参数解析，但同功能的查询与详情历史只改变当前副本。
// 边界：切换功能、登录、业务弹窗仍由原页面和主路由处理。不增加监听全局 hash 的 history。
export function provideInstanceRoute(path: string) {
  const shell = useRouter()
  const initial = shell.resolve(path)
  const here = shallowReactive({...initial})
  const currentRoute = shallowRef(initial)
  const history = [initial]
  let index = 0
  function select(at: number) {
    index = Math.min(history.length - 1, Math.max(0, at))
    currentRoute.value = history[index]
    Object.assign(here, history[index])
  }
  async function navigate(to: RouteLocationRaw, replace: boolean) {
    const destination = shell.resolve(to, currentRoute.value)
    if (destination.path !== initial.path) return replace ? shell.replace(to) : shell.push(to)
    if (!replace) index++
    history.splice(index, history.length - index, destination)
    select(index)
  }
  const local: Router = {
    ...shell, currentRoute,
    resolve: ((to: RouteLocationRaw, from?: RouteLocationNormalizedLoaded) =>
      shell.resolve(to, from ?? currentRoute.value)) as Router['resolve'],
    push: to => navigate(to, false),
    replace: to => navigate(to, true),
    go: offset => select(index + offset),
    back: () => select(index - 1),
    forward: () => select(index + 1),
  }
  provide(routerKey, local)
  provide(routeLocationKey, here)
  return local
}

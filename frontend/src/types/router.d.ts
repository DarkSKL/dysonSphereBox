import 'vue-router'

export type RouteLayout = 'main' | 'blank'

declare module 'vue-router' {
  interface RouteMeta {
    layout?: RouteLayout
    keepAlive?: boolean
    title?: string
    /** 全幅非滚动场景页：关闭路由容器的滚动条槽位预留，避免最右侧出现未铺满场景的缝隙 */
    fullBleed?: boolean
  }
}

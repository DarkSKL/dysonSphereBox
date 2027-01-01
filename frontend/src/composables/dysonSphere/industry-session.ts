import {effectScope, inject, onActivated, onBeforeUnmount, onDeactivated, onMounted, provide, type InjectionKey} from 'vue'
import type {createIndustryPlanner} from './useIndustryPlanner'

// =============== 产业线工作区生命周期 ===============
// 后端只保留一个存档快照和一项规划任务。布局拥有状态，首个可见页面才读取目录。
// 主题和原版页面可以同时展示同一任务，最后一个视图离开时暂停轮询，关闭布局时释放授权。
type Planner = ReturnType<typeof createIndustryPlanner>
const key: InjectionKey<(create: () => Planner) => Planner> = Symbol('industry-session')

export function provideIndustrySession() {
  const scope = effectScope()
  let current: Planner | undefined
  provide(key, create => current ??= scope.run(create)!)
}

export function useIndustrySession(create: () => Planner) {
  const resolve = inject(key)
  const session = resolve ? resolve(create) : create()
  const owner = Symbol('industry-view')
  let visible = false
  function enter() {
    if (visible) return
    visible = true
    session.enter()
  }
  function leave() {
    if (!visible) return
    visible = false
    if (session.viewer.value === owner) {
      session.closePreview()
      session.closePlacement()
      session.viewer.value = undefined
    }
    session.leave()
  }
  onMounted(enter)
  onActivated(enter)
  onDeactivated(leave)
  onBeforeUnmount(leave)
  return {
    ...session,
    owner,
    showPreview(id: number) {
      session.viewer.value = owner
      return session.showPreview(id)
    },
    showPlacement(id: number) {
      session.viewer.value = owner
      return session.showPlacement(id)
    },
  }
}

import {ArrowRight} from '@lucide/vue'
import {useDialog} from 'naive-ui'
import {h, nextTick, onBeforeUnmount, onMounted} from 'vue'
import {EventsEmit, EventsOn} from '../../../wailsjs/runtime/runtime'
import {formatErrorMessage} from '../../utils/format'

// =============== 跨来源切换确认 ===============
// 说明：主布局统一接收本机启用和安装器请求，页面切换不重复订阅。每个请求从收到时起独立计时。
interface SwitchRequest {
  requestId: string
  name: string
  from: string
  to: string
  fileCount: number
  paths: string[]
}
const timeoutMs = 120_000

// 用户拒绝和超时都保留原样，清理或恢复出现问题时仍保留实际失败反馈。
export function isModSourceSwitchCancelled(error: unknown): boolean {
  const text = formatErrorMessage(error)
  return text.includes('已取消切换模组来源') && !/清理失败|恢复失败|回滚失败/.test(text)
}

// 来源和文件名均以文本节点显示，只展示相对路径示例。
function switchContent(request: SwitchRequest) {
  const source = (label: string, name: string) => h('div', {class: 'min-w-0'}, [
    h('div', {class: 'text-xs text-[var(--ds-text-secondary)]'}, label),
    h('strong', {class: 'text-[var(--ds-text-primary)]'}, name),
  ])
  const paths = (Array.isArray(request.paths) ? request.paths : [])
    .filter(path => typeof path === 'string' && path && !/^(?:[a-z]:|[\\/])|(?:^|[\\/])\.\.(?:[\\/]|$)/i.test(path))
    .slice(0, 3)
  return h('div', {
    class: 'space-y-3 text-sm [overflow-wrap:anywhere] max-h-[60vh] overflow-y-auto',
    role: 'group',
    'aria-label': `${request.name}，从${request.from}切换到${request.to}`,
  }, [
    h('p', {class: 'font-bold text-[var(--ds-text-primary)]'}, request.name),
    h('div', {class: 'grid grid-cols-[1fr_auto_1fr] items-center gap-4 border-y border-[var(--ds-border-default)] py-3'}, [
      source('当前来源', request.from),
      h(ArrowRight, {size: 18, 'aria-hidden': true}),
      source('切换到', request.to),
    ]),
    h('p', [
      '切换前会自动备份当前版本。切换失败，或之后禁用、卸载新版本时，会自动恢复原版本。',
      h('strong', {class: 'text-[var(--ds-text-primary)]'}, '已有配置始终保留。'),
    ]),
    h('div', {class: 'space-y-1 text-xs'}, [
      h('p', `涉及 ${request.fileCount} 个文件${paths.length && paths.length < request.fileCount ? '（部分示例）' : ''}`),
      ...paths.map(path => h('code', {class: 'block font-mono'}, path)),
    ]),
    h('p', {class: 'text-xs'}, '关闭弹窗或 2 分钟内未确认，将保留原样。'),
  ])
}

export function useModSourceSwitch(): void {
  const dialog = useDialog()
  const pending = new Map<string, {request: SwitchRequest; expires: number; timer: number}>()
  const seen = new Set<string>()
  let active: {id: string; close: () => void} | undefined
  let stopRequest: (() => void) | undefined
  let stopClosed: (() => void) | undefined

  // 只保留最近结束的请求。正在排队的编号由 pending 单独保护，不能因历史淘汰而重复入队。
  function remember(id: string): void {
    seen.add(id)
    if (seen.size > 256) {
      const oldest = seen.values().next().value
      if (oldest !== undefined) seen.delete(oldest)
    }
  }

  // 先移出队列再通知 Go，防止同步关闭、重复点击或退场回调再次提交。后端关闭不回发决策。
  function finish(id: string, confirmed?: boolean): void {
    const entry = pending.get(id)
    if (!entry) return
    pending.delete(id)
    remember(id)
    window.clearTimeout(entry.timer)
    // 后端可能在弹窗挂载前就撤销请求，此时立即 destroy 会找不到实例。
    if (active?.id === id) void nextTick(() => { if (active?.id === id) active.close() })
    if (confirmed !== undefined) {
      EventsEmit('modDependence:sourceSwitchDecision', id, confirmed && Date.now() < entry.expires)
    }
  }

  // 同时到达的请求按顺序展示，前一弹窗完全退场后才允许下一个请求接收点击。
  function present(): void {
    if (active) return
    const entry = pending.values().next().value
    if (!entry) return
    const {request} = entry
    const id = request.requestId
    const modal = dialog.warning({
      ...{'aria-label': '切换模组来源', 'aria-modal': 'true'},
      title: '切换模组来源？',
      showIcon: false,
      style: {width: 'min(460px, calc(100vw - 32px))'},
      content: () => switchContent(request),
      negativeText: '保留原样',
      positiveText: '备份并切换',
      positiveButtonProps: {type: 'primary'},
      onPositiveClick: () => finish(id, true),
      onNegativeClick: () => finish(id, false),
      onClose: () => finish(id, false),
      onMaskClick: () => finish(id, false),
      onAfterLeave: () => {
        if (active?.id !== id) return
        active = undefined
        finish(id, false)
        present()
      },
    })
    active = {id, close: () => modal.destroy()}
  }

  // 只响应信息完整且未处理的请求，迟到的重复通知不能重新打开已结束的弹窗。
  function receive(request: SwitchRequest): void {
    const id = request?.requestId
    if (typeof id !== 'string' || !id.trim() || seen.has(id) || pending.has(id)) return
    if (![request.name, request.from, request.to].every(value => typeof value === 'string' && value.trim())
      || !Number.isSafeInteger(request.fileCount) || request.fileCount < 0) {
      remember(id)
      EventsEmit('modDependence:sourceSwitchDecision', id, false)
      return
    }
    pending.set(id, {request, expires: Date.now() + timeoutMs, timer: window.setTimeout(() => finish(id, false), timeoutMs)})
    // 同一轮到达的关闭事件优先消费，避免已经结束的请求短暂闪现。
    queueMicrotask(present)
  }

  onMounted(() => {
    const runtime = (window as Window & {runtime?: {EventsOnMultiple?: unknown; EventsEmit?: unknown}}).runtime
    if (typeof runtime?.EventsOnMultiple !== 'function' || typeof runtime.EventsEmit !== 'function') return
    stopClosed = EventsOn('modDependence:sourceSwitchClosed', (id: string) => {
      if (typeof id !== 'string' || !id) return
      if (pending.has(id)) finish(id)
      else remember(id)
    })
    stopRequest = EventsOn('modDependence:sourceSwitchRequest', receive)
  })
  onBeforeUnmount(() => {
    stopRequest?.()
    stopClosed?.()
    for (const id of pending.keys()) finish(id, false)
  })
}

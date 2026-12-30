// 文件职责：维护游戏助手设备作用域快照与独立运行操作。
// 使用：游戏助手页面订阅快照，用户操作经仓库调用 Wails；边界：不维护输入草稿，不读取工具助手会话。
import {computed} from 'vue'
import {accountSessionKey} from './system/account'
import {ApproveGameAction, BindCurrentWorld, GetSnapshot, ListGoals, OpenGoal, RecoverGameAction, RefreshWorld, ResetConversation, ReviewGameAction, SendMessage, Stop} from '../../wailsjs/go/agent/GameAssistantService'
import {EventsOn} from '../../wailsjs/runtime/runtime'
import {scopedQueries} from './query'

const goalScope = computed(() => accountSessionKey.value || 'device')
const queries = scopedQueries('game-assistant', goalScope, true)
const current = queries('snapshot', (_key: 'current') => GetSnapshot())
const goals = queries('goals', (_key: 'all') => ListGoals())
const event = 'agent:gameAssistantUpdated'

// 说明：写操作完成后统一回读服务端快照，后台规划完成通过独立事件静默更新。
export const gameAssistantRepository = {
  useSnapshot: (enabled: () => boolean) => current.use(() => 'current', enabled),
  useGoals: (enabled: () => boolean) => goals.use(() => 'all', enabled),
  subscribe(): () => void {
    // 仅回读快照有效期，不自动发起游戏桥观测。
    const timer = window.setInterval(() => { void current.sync('current').catch(() => undefined) }, 5000)
    let off: (() => void) | undefined
    try {
      off = EventsOn(event, () => {
        void current.sync('current').catch(() => undefined)
        void goals.sync('all').catch(() => undefined)
      })
    } catch { /* 网页预览没有 Wails 事件接口 */ }
    return () => { window.clearInterval(timer); off?.() }
  },
  async send(text: string): Promise<void> {
    await SendMessage(text)
    await Promise.all([current.refresh('current'), goals.refresh('all')])
  },
  async stop(): Promise<void> {
    await Stop()
    await current.refresh('current')
  },
  async reset(): Promise<void> {
    await ResetConversation()
    await Promise.all([current.refresh('current'), goals.refresh('all')])
  },
  async openGoal(id: string): Promise<void> {
    await OpenGoal(id)
    await Promise.all([current.refresh('current'), goals.refresh('all')])
  },
  async refreshWorld(): Promise<void> {
    try { await RefreshWorld() } finally { await current.refresh('current') }
  },
  async bindWorld(): Promise<void> {
    await BindCurrentWorld()
    await current.refresh('current')
  },
  async approveAction(id: string): Promise<void> {
    try { await ApproveGameAction(id) } finally { await current.refresh('current') }
  },
  async recoverAction(id: string): Promise<void> {
    try { await RecoverGameAction(id) } finally { await current.refresh('current') }
  },
  async reviewAction(id: string): Promise<void> {
    try { await ReviewGameAction(id) } finally { await current.refresh('current') }
  },
}

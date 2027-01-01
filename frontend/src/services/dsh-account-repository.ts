// =============== DSH 账号共享状态 ===============
// 说明：跨设置页重建保留正在进行的登录，前端只接收脱敏快照。
import {ref} from 'vue'
import {DSHAccount} from '../../wailsjs/go/agent/AgentService'
import type {dsh} from '../../wailsjs/go/models'

type Action = 'login' | 'logout' | 'status'
export const dshSnapshot = ref<dsh.Account>()
export const dshPending = ref<Action>()
export const dshError = ref('')

// 取消不覆盖原请求的结束状态，关闭登录窗口时仍能通过刷新核实凭证。
export async function manageDSH(action: Action | 'cancel'): Promise<void> {
  if (action === 'cancel') {
    if (dshPending.value === 'login') await DSHAccount('cancel').catch(() => {dshError.value = '取消失败，请稍后重试'})
    return
  }
  if (dshPending.value) return
  dshPending.value = action
  dshError.value = ''
  try {
    dshSnapshot.value = await DSHAccount(action)
  } catch (error) {
    dshError.value = String(error)
  } finally {
    dshPending.value = undefined
  }
}

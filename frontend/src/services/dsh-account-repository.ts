// =============== DSH 账号共享状态 ===============
// 说明：跨设置页重建保留正在进行的登录，前端只接收脱敏快照与模型目录。
import {ref} from 'vue'
import {DSHAccount, DSHModels} from '../../wailsjs/go/agent/AgentService'
import type {dsh} from '../../wailsjs/go/models'

type Action = 'login' | 'logout' | 'status'
export const dshSnapshot = ref<dsh.Account>()
export const dshPending = ref<Action>()
export const dshError = ref('')
export const dshModels = ref<dsh.Model[]>([])
export const dshModelsLoaded = ref(false)
export const dshModelsLoading = ref(false)
export const dshModelsError = ref('')

let modelsSeq = 0

// 清空模型目录和所有在途响应，解绑或重新登录后不复用旧账号列表。
function resetModels(): void {
  modelsSeq += 1
  dshModels.value = []
  dshModelsLoaded.value = false
  dshModelsLoading.value = false
  dshModelsError.value = ''
}

// 刷新当前账号模型列表；失败保留现有列表，便于网络抖动后继续选择。
export async function refreshDSHModels(force = false): Promise<void> {
  if (dshModelsLoading.value) return
  if (!force && dshModelsLoaded.value) return
  const seq = ++modelsSeq
  dshModelsLoading.value = true
  dshModelsError.value = ''
  try {
    const result = await DSHModels()
    if (seq !== modelsSeq) return
    dshModels.value = Array.isArray(result) ? result : []
    dshModelsLoaded.value = true
  } catch (error) {
    if (seq !== modelsSeq) return
    dshModelsError.value = String(error)
  } finally {
    if (seq === modelsSeq) dshModelsLoading.value = false
  }
}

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
    const result = await DSHAccount(action)
    dshSnapshot.value = result
    if (result.status === 'connected') {
      void refreshDSHModels(action === 'login')
    } else if (action === 'logout' || result.status === 'signed-out') {
      resetModels()
    }
  } catch (error) {
    dshError.value = String(error)
  } finally {
    dshPending.value = undefined
  }
}

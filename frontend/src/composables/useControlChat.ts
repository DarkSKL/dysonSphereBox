import {computed, watch} from 'vue'
import {verifiedAccountSession} from '../services/system/account'

// =============== 主控首条提问 ===============
// 说明：只在内存中跨页传递一次，切换账号时丢弃，历史由 AgentService 管理。
export const chatScope = computed(() => {
  const account = verifiedAccountSession.value
  return 'dsbox:control:v1:' + (account ? JSON.stringify([account.serverKey, account.subjectId]) : 'guest')
})

let opening: {question: string; origin?: DOMRect} | undefined
watch(chatScope, () => { opening = undefined }, {flush: 'sync'})

export function startChat(question: string, origin?: DOMRect): void {
  opening = {question, origin}
}

export function takeOpening() {
  const result = opening
  opening = undefined
  return result
}

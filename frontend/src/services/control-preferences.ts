import {computed, ref, watch} from 'vue'
import {verifiedAccountSession} from './system/account'

// =============== 账号显示偏好 ===============
// 说明：全局宠物和主控页共用同一份自动休眠配置，切换账号时同步切换存储范围。
export const chatScope = computed(() => {
  const account = verifiedAccountSession.value
  return 'dsbox:control:v1:' + (account ? JSON.stringify([account.serverKey, account.subjectId]) : 'guest')
})

export interface Labels {title?: string; pinned?: boolean}
// 主控和会话共用显示偏好，避免缓存页面保留上个账号的称呼。
export const defaults = {stream: true, timelineDetail: 3, gameTimelineDetail: 4, gameExpanded: false, expanded: true, ctrlEnter: false, name: '工程师', assistant: 'AI 助手', wake: true, listen: true, idle: 90}
export const preferences = ref({...defaults})
export const labels = ref<Record<string, Labels>>({})
export const storageFailed = ref(false)
const storageKey = computed(() => chatScope.value + ':display')
watch(storageKey, name => {
  storageFailed.value = false
  labels.value = {}
  preferences.value = {...defaults}
  try {
    const saved = JSON.parse(localStorage.getItem(name) || '{}')
    labels.value = saved.labels ?? {}
    // 旧版关闭工具记录的用户沿用极简展示，正文始终保留。
    const {toolLog, timelineDetail, gameTimelineDetail, ...rest} = saved.preferences ?? {}
    Object.assign(preferences.value, rest)
    preferences.value.timelineDetail = [1, 2, 3, 4, 5].includes(timelineDetail)
      ? timelineDetail : toolLog === false ? 1 : defaults.timelineDetail
    preferences.value.gameTimelineDetail = [1, 2, 3, 4, 5].includes(gameTimelineDetail)
      ? gameTimelineDetail : toolLog === false || timelineDetail === 1 ? 1 : defaults.gameTimelineDetail
  } catch { storageFailed.value = true }
}, {immediate: true, flush: 'sync'})

export function saveChats() {
  try {
    localStorage.setItem(storageKey.value, JSON.stringify({preferences: preferences.value, labels: labels.value}))
    storageFailed.value = false
  } catch { storageFailed.value = true }
}

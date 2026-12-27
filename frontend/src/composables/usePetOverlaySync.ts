import {petState} from '../services/box-pet'
import {onBeforeUnmount, onMounted, watch} from 'vue'
import {
  petOverlayConnection,
  petOverlayState,
  refreshPetOverlayState,
  sendPetOverlayCommand,
  stopPetOverlaySync,
  syncPetOverlayState,
} from '../services/pet-overlay'
import {usePageAnimations} from './usePageAnimations'

// =============== 整个应用的悬浮宠物同步 ===============
// 说明：随应用壳维护唯一订阅，主窗恢复时补读最小化期间可能错过的回执。
export function usePetOverlaySync(): void {
  const {pageAnimationsEnabled, pageAnimationsReady} = usePageAnimations()
  let refreshTimer: number | undefined

  onMounted(() => {
    syncPetOverlayState()
    window.addEventListener('focus', refreshPetOverlayState)
    document.addEventListener('visibilitychange', refreshPetOverlayState)
    refreshTimer = window.setInterval(refreshPetOverlayState, 30_000)
  })
  onBeforeUnmount(() => {
    window.clearInterval(refreshTimer)
    window.removeEventListener('focus', refreshPetOverlayState)
    document.removeEventListener('visibilitychange', refreshPetOverlayState)
    stopPetOverlaySync()
  })

  // 仅向可见外窗同步当前表情，重新放出时补发，避免隐藏期间唤醒宿主。
  watch([petOverlayConnection, () => petOverlayState.value?.visible, petState], ([connection, visible, state]) => {
    if (connection === 'ready' && visible) sendPetOverlayCommand('expression', state)
  }, {immediate: true})

  // 首次连接和断线重连后补送当前动画偏好，普通显隐回执不会重复发送。
  watch([petOverlayConnection, () => petOverlayState.value?.supported, pageAnimationsReady, pageAnimationsEnabled],
    ([connection, supported, ready, enabled]) => {
      if (connection === 'ready' && supported && ready) sendPetOverlayCommand('motion', enabled)
    },
  )
}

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

  onMounted(() => {
    syncPetOverlayState()
    window.addEventListener('focus', refreshPetOverlayState)
    document.addEventListener('visibilitychange', refreshPetOverlayState)
  })
  onBeforeUnmount(() => {
    window.removeEventListener('focus', refreshPetOverlayState)
    document.removeEventListener('visibilitychange', refreshPetOverlayState)
    stopPetOverlaySync()
  })

  // 表情由后端实时通道直接裁剪并投递，主窗不再重复中转。
  // 首次连接和断线重连后补送当前动画偏好，普通显隐回执不会重复发送。
  watch([petOverlayConnection, () => petOverlayState.value?.supported, pageAnimationsReady, pageAnimationsEnabled],
    ([connection, supported, ready, enabled]) => {
      if (connection === 'ready' && supported && ready) sendPetOverlayCommand('motion', enabled)
    },
  )
}

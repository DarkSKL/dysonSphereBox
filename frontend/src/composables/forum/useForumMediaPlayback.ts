import {onBeforeUnmount, onDeactivated} from 'vue'

// =============== 论坛视频互斥播放 ===============
// 只跟踪实际开始播放的论坛视频，编辑器、附件卡与选择弹窗共享同一席位。
let playing: HTMLVideoElement | null = null

export function useForumMediaPlayback() {
  let owned: HTMLVideoElement | null = null
  function playForumVideo(event: Event): void {
    const video = event.currentTarget
    if (!(video instanceof HTMLVideoElement) || video.paused) return
    if (playing !== video) playing?.pause()
    playing = owned = video
  }
  function release(): void {
    if (owned && owned === playing) {
      owned.pause()
      playing = null
    }
    owned = null
  }
  onBeforeUnmount(release)
  onDeactivated(release)
  return {playForumVideo}
}

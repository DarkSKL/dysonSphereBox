import {computed} from 'vue'
import {useThemeMode} from './useThemeMode'
import {createRenderer} from '../pet/renderer/renderer'
import {Timeline} from '../pet/renderer/timeline'

// =============== 小球静态画面 ===============
// 首页投影和聊天头像按各自尺寸按需渲染，主题变化时重新生成。
export function useOrbAvatar(size = 96) {
  const {themeMode} = useThemeMode()
  return computed(() => {
    const canvas = document.createElement('canvas')
    canvas.width = canvas.height = size
    createRenderer(canvas, false)(new Timeline(false).frame(true), {
      theme: themeMode.value, shape: 'auto', outline: false, excitation: 0, backingScale: 1,
    })
    return canvas.toDataURL()
  })
}

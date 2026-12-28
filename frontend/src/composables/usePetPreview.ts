import {computed, nextTick, onActivated, onBeforeUnmount, onDeactivated, onMounted, ref, shallowRef, watch, type Directive} from 'vue'
import {useMessage} from 'naive-ui'
import {usePageAnimations} from './usePageAnimations'
import {useThemeMode} from './useThemeMode'
import {copyMultiplayerText as copyText} from '../utils/multiplayer'
import {stateLabels, type PetState} from '../pet/renderer/catalog'
import type {PetTheme} from '../pet/renderer/palette'
import {createPreviewCanvases} from '../pet/preview/canvas'
import {PreviewPlayer, sampleFrame, type Selection} from '../pet/preview/player'
import {actionInfo, expressions, states, stories, type Category} from '../pet/preview/program'

// 全部表情连播时，每格仍小于 1/30 秒。
export const SEEK_STEPS = 10000

export function usePetPreview() {
  // =============== 页面偏好与节目 ===============
  // 说明：独立预览外观只影响本页画布，跟随时响应应用主题，所有操作均不向宠物宿主发送指令。
  const message = useMessage()
  const {themeMode} = useThemeMode()
  const {pageAnimationsEnabled} = usePageAnimations()
  const motion = window.matchMedia('(prefers-reduced-motion: reduce)')
  const systemReduced = ref(motion.matches)
  const reduced = computed(() => systemReduced.value || !pageAnimationsEnabled.value)
  const themeChoice = ref<'auto' | PetTheme>('auto')
  const theme = computed(() => themeChoice.value === 'auto' ? themeMode.value : themeChoice.value)
  const size = ref(0)
  const speed = ref(1)
  const paused = ref(false)
  const active = ref(false)
  const visible = ref(!document.hidden)
  const running = computed(() => active.value && visible.value && !paused.value && !reduced.value)
  const player = shallowRef(new PreviewPlayer({kind: 'story', story: stories[0]}, reduced.value))
  const selection = computed(() => player.value.selection)
  const current = ref(player.value.frame().state)
  const position = ref(0)
  const companion = computed(() => selection.value.kind === 'companion')
  const touring = computed(() => selection.value.kind === 'playlist')
  const action = computed(() => selection.value.kind === 'action' ? selection.value.action : undefined)
  const name = computed(() => action.value ? actionInfo[action.value].name : stateLabels[current.value])
  const note = computed(() => action.value ? actionInfo[action.value].note : expressions[current.value].note)
  const now = computed(() => {
    const item = selection.value
    switch (item.kind) {
      case 'story': return item.story.title
      case 'playlist': return `连播 ${position.value + 1} / ${item.states.length}`
      case 'companion': return '自动陪伴'
      case 'action': return '短动作'
      case 'single': return '单个表情'
    }
  })

  // =============== 图鉴与筛选 ===============
  // 说明：搜索跨分类，清空时恢复之前的分类。只有连播需要随筛选重建播放列表。
  const query = ref('')
  const category = ref<Category>('全部')
  const keyword = computed(() => query.value.trim().toLowerCase())
  const activeCategory = computed(() => keyword.value ? '全部' : category.value)
  const filtered = computed(() => states.filter(id => keyword.value
    ? (stateLabels[id] + id).toLowerCase().includes(keyword.value)
    : category.value === '全部' || expressions[id].category === category.value))

  const workspace = ref<HTMLElement>()
  const gallery = ref<HTMLElement>()
  const canvas = ref<HTMLCanvasElement>()
  const tiny = ref<HTMLCanvasElement>()
  const seek = ref<HTMLInputElement>()
  const clock = ref<HTMLElement>()
  const canvases = createPreviewCanvases(() => theme.value)
  type View = ReturnType<typeof canvases.attach>
  const views: View[] = []
  const thumbnails = new Map<PetState, View>()
  let hover: PetState | undefined
  let hoverAge = 0

  const vThumbnail: Directive<HTMLCanvasElement, PetState> = {
    mounted(el, {value}) {
      thumbnails.set(value, canvases.attach(el, sampleFrame(value)))
    },
    unmounted(el, {value}) {
      if (hover === value) hover = undefined
      thumbnails.delete(value)
      canvases.detach(el)
    },
  }

  // 离开缩略图时回到特征最清楚的一帧。暂停与静态模式下没有独立的悬停时钟。
  function previewThumbnail(id?: PetState): void {
    if (id === hover) return
    if (hover) thumbnails.get(hover)?.paint(sampleFrame(hover), true)
    hover = id
    hoverAge = 0
  }

  // 仅在图鉴容器内跟随当前项，避免在窄屏把主舞台一起滚走。
  function revealCurrent(): void {
    const list = gallery.value
    const item = thumbnails.get(current.value)?.element.parentElement
    if (!touring.value || !list || !item) return
    const bounds = list.getBoundingClientRect()
    const rect = item.getBoundingClientRect()
    if (rect.top < bounds.top || rect.bottom > bounds.bottom) list.scrollTop += rect.top - bounds.top - 6
  }

  // =============== 画面同步 ===============
  // 说明：进度条和读数直接跟随画布刷新。只有片段切换才更新 Vue 状态，避免每帧重建整份图鉴。
  function paint(reset = false): void {
    const {cursor, duration, index} = player.value
    const frame = player.value.frame()
    if (reset || current.value !== frame.state || position.value !== index) {
      current.value = frame.state
      position.value = index
      if (touring.value) void nextTick(revealCurrent)
    }
    const entry = reset ? player.value.entryFrames() : undefined
    for (const view of views) {
      if (entry) {
        view.paint(entry[0], true)
        view.paint(entry[1])
      }
      view.paint(frame, reset && !entry)
    }
    const elapsed = cursor.toFixed(1)
    if (seek.value) {
      const fraction = duration ? cursor / duration : 0
      seek.value.value = String(Math.round(fraction * SEEK_STEPS))
      seek.value.style.setProperty('--played', `${fraction * 100}%`)
      seek.value.setAttribute('aria-valuetext', `${elapsed} 秒`)
    }
    const text = duration ? `${elapsed} / ${duration.toFixed(1)} s` : `${elapsed} s`
    if (clock.value && clock.value.textContent !== text) clock.value.textContent = text
  }

  let request = 0
  let previous: number | undefined
  function tick(time: number): void {
    request = 0
    if (!running.value) return
    const delta = Math.min(.08, Math.max(0, (time - (previous ?? time)) / 1000))
    previous = time
    player.value.advance(delta, speed.value)
    paint()
    if (hover) {
      hoverAge = (hoverAge + delta * speed.value) % expressions[hover].duration
      thumbnails.get(hover)?.paint(sampleFrame(hover, hoverAge))
    }
    request = requestAnimationFrame(tick)
  }

  // 隐藏和缓存停用时取消待绘帧；恢复首帧没有时间差，手动暂停状态不随窗口切换而改变。
  watch(running, enabled => {
    if (request) cancelAnimationFrame(request)
    previous = undefined
    request = enabled ? requestAnimationFrame(tick) : 0
    if (!enabled) player.value.clearGaze()
  }, {flush: 'sync'})

  function choose(item: Selection, showStage = true): void {
    player.value = new PreviewPlayer(item, reduced.value || paused.value)
    previous = undefined
    paint(true)
    if (showStage && workspace.value) workspace.value.scrollTop = 0
  }

  function playList(showStage: boolean): void {
    const [first, ...rest] = filtered.value
    if (first) choose({kind: 'playlist', states: [first, ...rest]}, showStage)
    else choose({kind: 'single', state: current.value}, false)
  }

  // 主动启动连播或陪伴时解除拖动暂停，筛选重建列表和切换单项沿用原状态。
  function togglePlaylist(): void {
    if (!touring.value && !reduced.value) paused.value = false
    if (touring.value) choose({kind: 'single', state: current.value})
    else playList(true)
  }

  function toggleCompanion(): void {
    if (!companion.value && !reduced.value) paused.value = false
    choose(companion.value ? {kind: 'single', state: current.value} : {kind: 'companion'})
  }

  function selectCategory(value: Category): void {
    query.value = ''
    category.value = value
  }

  function selectFirst(event: KeyboardEvent): void {
    const first = filtered.value[0]
    if (!event.isComposing && first) choose({kind: 'single', state: first})
  }

  watch(filtered, () => {
    if (gallery.value) gallery.value.scrollTop = 0
    if (touring.value) playList(false)
  })

  // =============== 播放控制 ===============
  // 说明：拖动和逐帧前后查看后保持暂停。选择其他表情仍可查看静帧。
  function scrub(seconds: number): void {
    if (companion.value) return
    paused.value = true
    player.value.seek(seconds)
    paint(true)
  }

  function onSeek(event: Event): void {
    scrub((event.target as HTMLInputElement).valueAsNumber * player.value.duration / SEEK_STEPS)
  }

  function replay(): void {
    if (reduced.value) return
    player.value.seek(0)
    previous = undefined
    paint(true)
    paused.value = false
  }

  function togglePause(): void {
    if (reduced.value) return
    if (paused.value && !companion.value && player.value.cursor >= player.value.duration) replay()
    else paused.value = !paused.value
  }

  function follow(event: PointerEvent): void {
    if (!running.value || event.pointerType === 'touch' || !canvas.value) return
    const box = canvas.value.getBoundingClientRect()
    if (box.width && box.height) {
      player.value.setGaze(2 * (event.clientX - box.left) / box.width - 1, 2 * (event.clientY - box.top) / box.height - 1)
    }
  }

  function clearGaze(): void {
    player.value.clearGaze()
  }

  // 只响应预览区空白处的快捷键，不抢占搜索输入、下拉菜单、原生范围控件与其他页面。
  function onKeydown(event: KeyboardEvent): void {
    if (!active.value || !visible.value || event.defaultPrevented || event.isComposing
      || event.altKey || event.metaKey || event.ctrlKey || event.shiftKey) return
    const el = event.target
    if (!(el instanceof HTMLElement) || (el !== document.body && !workspace.value?.contains(el))
      || el.closest('input,select,button,textarea,[contenteditable],.n-select,.n-radio-group')) return
    if (event.code === 'Space' && !event.repeat && !reduced.value) {
      event.preventDefault()
      togglePause()
    } else if (!companion.value && (event.key === 'ArrowRight' || event.key === 'ArrowLeft')) {
      event.preventDefault()
      scrub(player.value.cursor + (event.key === 'ArrowRight' ? 1 : -1) / 30)
    }
  }

  // 固定场景复制当前状态，短动作复制对应动作，预览始终只生成文本。
  async function copyState(): Promise<void> {
    const code = action.value
      ? `dispatchPetCommand({ type: 'action', action: '${action.value}' })`
      : `dispatchPetCommand({ type: 'state', state: '${current.value}' })`
    try {
      await copyText(code)
      message.success('已复制表情调用代码')
    } catch {
      message.error('复制失败，请检查剪贴板权限')
    }
  }

  // =============== 页面生命周期 ===============
  // 说明：工作区缓存页离开后不接收快捷键或动画帧，重新激活时仍显示离开前的节目。
  function onMotionChange(): void {
    systemReduced.value = motion.matches
  }

  function onVisibilityChange(): void {
    visible.value = !document.hidden
    if (!visible.value) previewThumbnail()
    else if (active.value) canvases.refresh()
  }

  watch(theme, canvases.refresh, {flush: 'post'})
  watch(reduced, disabled => {
    if (disabled) {
      previewThumbnail()
      if (!paused.value && !companion.value) {
        player.value.seek(player.value.sample)
        paint(true)
      }
    }
  })

  onMounted(() => {
    for (const el of [canvas.value, tiny.value]) {
      if (el) views.push(canvases.attach(el, player.value.frame()))
    }
    paint()
    motion.addEventListener('change', onMotionChange)
    document.addEventListener('visibilitychange', onVisibilityChange)
    document.addEventListener('keydown', onKeydown)
    window.addEventListener('resize', canvases.refresh)
    active.value = true
  })
  onDeactivated(() => {
    active.value = false
    previewThumbnail()
  })
  onActivated(() => {
    active.value = true
    canvases.refresh()
  })
  onBeforeUnmount(() => {
    active.value = false
    if (request) cancelAnimationFrame(request)
    motion.removeEventListener('change', onMotionChange)
    document.removeEventListener('visibilitychange', onVisibilityChange)
    document.removeEventListener('keydown', onKeydown)
    window.removeEventListener('resize', canvases.refresh)
    canvases.destroy()
    thumbnails.clear()
    views.length = 0
  })

  return {
    workspace, gallery, canvas, tiny, seek, clock, vThumbnail,
    themeChoice, theme, size, speed, paused, reduced, running,
    selection, current, companion, touring, action, name, note, now,
    query, activeCategory, filtered, selectCategory, selectFirst,
    choose, togglePlaylist, toggleCompanion, previewThumbnail,
    onSeek, replay, togglePause, follow, clearGaze, copyState,
  }
}

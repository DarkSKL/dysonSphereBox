import {computed, inject, onBeforeUnmount, onMounted, provide, reactive, ref, watch, type InjectionKey} from 'vue'
import {useMessage} from 'naive-ui'
import {createDocument} from './document'
import {createCommands} from './commands'
import {createSession} from './session'
import {createGestures} from './gestures'
import {createQuick} from './quick'
import {inPlane, asPoint} from './geometry'
import {containers} from '../services/theme/catalog'
import {itemEditorKey} from '../services/theme/items'

// =============== 设计窗口唯一的编辑现场 ===============
// 只在独立宿主创建。内部剪贴板、键盘和拖放不注册到主程序。
function createStudio() {
  const message = useMessage()
  const model = createDocument()
  const commands = createCommands(model, text => message.warning(text))
  const session = createSession(model)
  const quick = createQuick(model, commands)
  const gestures = createGestures(model, commands, quick)
  const pan = ref(false)
  const guides = ref(true)
  const source = ref('')
  watch(() => session.fileId, () => {
    commands.clipboard.value = []
    quick.tab = 'pages'
    source.value = ''
    pan.value = false
  })
  watch(() => quick.simple, () => { pan.value = false; source.value = '' })
  const canEdit = computed(() => session.authorized && !session.loading && !session.preview && !session.browsing &&
    !session.recover && !session.saving)
  async function insert(type: string, event?: DragEvent) {
    if (!canEdit.value || !type) return
    if (quick.simple && type.startsWith('module:')) { quick.addModule(type.slice(7)); return }
    const target = event?.target as HTMLElement | undefined
    let container: string | undefined
    if (quick.simple) {
      if (model.area !== 'page') model.editArea('page')
      container = ''
    } else if (target) {
      const area = target.closest('[data-theme-nav]') ? 'navigation' : 'page'
      if (model.area !== area) model.editArea(area)
      const id = target.closest<HTMLElement>('[data-layer]')?.dataset.layer
      const row = id ? model.lookup.get(id) : undefined
      container = row && containers.has(row.node.type) ? row.node.id :
        row?.parent && 'type' in row.parent && 'id' in row.parent ? String(row.parent.id) : ''
    }
    const parent = commands.plane(container ? model.lookup.get(container)?.node : model.root)
    const point = event && parent ? inPlane(parent, asPoint(event)) : undefined
    const page = model.page
    const asset = type === 'image' ? await session.pick() : undefined
    if ((type === 'image' && !asset) || !canEdit.value || page !== model.page) return
    commands.add(type, {target: container, point, asset, floating: quick.simple})
    if (quick.simple) quick.tab = 'pages'
  }
  function keydown(e: KeyboardEvent) {
    if (e.key === 'Escape' && session.preview) { session.preview = false; return }
    if (!canEdit.value || gestures.active || e.isComposing || e.defaultPrevented) return
    const command = e.ctrlKey || e.metaKey
    const key = e.key.toLowerCase()
    if (command && key === 's') { e.preventDefault(); void session.save(e.shiftKey); return }
    const target = e.target as HTMLElement
    if (target?.closest('input,textarea,select,[contenteditable=true],.n-select,.n-popover,.n-base-select-menu,.n-dialog,.n-modal')) return
    if (quick.simple && (command && ['a','g'].includes(key) || !command && ['v','h'].includes(key))) return
    if (quick.simple && key.startsWith('arrow') && model.primary && !quick.freelyMovable(model.primary)) return
    const delta = e.shiftKey ? 10 : 1
    const actions: Record<string, () => void> = command ? {
      z: e.shiftKey ? model.redo : model.undo, y: model.redo, d: commands.duplicate, c: commands.copy,
      v: () => commands.paste(true), g: e.shiftKey ? commands.ungroup : commands.group,
      a: () => { model.selection = model.tree.filter(row => !row.locked && !row.depth && !row.hidden).map(row => row.node.id) },
    } : {
      delete: commands.remove, backspace: commands.remove, escape: () => model.select(),
      arrowleft: () => commands.nudge(-delta,0,quick.simple), arrowright: () => commands.nudge(delta,0,quick.simple),
      arrowup: () => commands.nudge(0,-delta,quick.simple), arrowdown: () => commands.nudge(0,delta,quick.simple),
      v: () => { pan.value = false }, h: () => { pan.value = true },
    }
    if (Object.hasOwn(actions, key)) { e.preventDefault(); actions[key]() }
  }
  onMounted(() => window.addEventListener('keydown', keydown))
  onBeforeUnmount(() => window.removeEventListener('keydown', keydown))
  return {model, commands, session, gestures, quick, controls: reactive({pan, guides, source, canEdit}), insert}
}
type Studio = ReturnType<typeof createStudio>
const studioKey: InjectionKey<Studio> = Symbol('studio')
export function provideStudio() {
  const studio = createStudio()
  provide(itemEditorKey, reactive({id: '', part: 'card'}))
  provide(studioKey, studio)
  return studio
}
export function useStudio() { return inject(studioKey)! }

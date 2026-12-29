import {computed, onBeforeUnmount, onMounted, reactive, ref, shallowRef, watch} from 'vue'
import {useDialog, useMessage} from 'naive-ui'
import {EventsEmit, EventsOn, Quit} from '../../wailsjs/runtime/runtime'
import {asTheme, failureText, forgetLibrary, readLibrary, readWork, themeRepository as repo,
  type LibraryState, type Summary} from '../services/theme/theme-repository'
import {blankTheme, freshId} from '../services/theme/catalog'
import {starterTheme} from '../services/theme/starter'
import {titleIssue} from '../services/theme/title-bar'
import type {Target, Theme} from '../services/theme/types'
import type {StudioDocument} from './document'

// =============== 独立窗口的登录与存档 ===============
// 说明：首次核验通过前不建立可用画布。定时暂存与正式提交按顺序执行；发生冲突时保留当前现场。
// 边界：已打开的设计器可以断网暂存，但重新启动和正式保存必须联网。完全不提供导出。
export function createSession(model: StudioDocument) {
  const message = useMessage()
  const dialog = useDialog()
  const library = shallowRef<LibraryState>()
  const authorized = ref(false)
  const loading = ref(true)
  const saving = ref(false)
  const online = ref(false)
  const notice = ref('')
  const fileId = ref(freshId())
  const revision = ref(0)
  const committed = ref(model.json)
  const drafted = ref(model.json)
  const issue = ref('')
  const browsing = ref(false)
  const preview = ref(false)
  const visit = ref<Target>()
  function showPreview(to?: Target) {
    visit.value = to
    preview.value = true
  }
  const recover = ref<Summary>()
  const progress = ref('')
  const dirty = computed(() => model.json !== committed.value)
  const titleProblem = computed(() => titleIssue(model.doc))
  const status = computed(() => {
    if (titleProblem.value) return '顶部栏待修正'
    if (saving.value) return '正在保存'
    if (issue.value) return '暂存失败'
    if (progress.value) return progress.value
    if (!dirty.value) return revision.value ? '已保存' : model.page?.children?.length ? '尚未保存' : '空白画布'
    return model.json === drafted.value ? '草稿已暂存' : '正在编辑'
  })
  const session = computed(() => library.value?.session ?? '')
  let timer = 0
  let write: Promise<boolean> = Promise.resolve(true)
  let leaving = false
  let discardOnExit = false
  let blocked = false
  const stops: (() => void)[] = []
  // 新建时给同名作品自动编号。只建议新作品的名字，打开已有作品时始终沿用作者的原名。
  const recentNames = new Set<string>()
  function suggestedName(name: string) {
    const taken = new Set([...(library.value?.works ?? []), ...(library.value?.drafts ?? [])].map(item => item.name))
    for (const previous of recentNames) taken.add(previous)
    if (!taken.has(name)) return name
    for (let i = 2; ; i++) {
      const next = name.slice(0, 54) + ' ' + i
      if (!taken.has(next)) return next
    }
  }

  async function refresh(verify = false) {
    const state = await readLibrary(verify)
    if (!state.designer || !state.session || state.level < 2 || (session.value && session.value !== state.session)) {
      throw new Error('需要当前账号的第二档赞助权益。请回到盒子登录后再打开设计器。')
    }
    library.value = state
    online.value = state.online
    notice.value = state.notice
    return state
  }
  function schedule() {
    window.clearTimeout(timer)
    if (!titleProblem.value && authorized.value && !saving.value && !leaving && model.json !== drafted.value) {
      timer = window.setTimeout(() => { void flushDraft() }, 650)
    }
  }
  watch(() => model.json, schedule)
  function flushDraft() {
    window.clearTimeout(timer)
    // 临时移除入口时仅保留画布现场，不覆盖上一次有效的草稿或正式作品。
    if (titleProblem.value) return Promise.resolve(false)
    const key = session.value, id = fileId.value, base = revision.value, text = model.json
    if (!key || saving.value) return write
    write = write.then(async () => {
      if (id !== fileId.value || base !== revision.value || text === drafted.value) return true
      progress.value = '正在暂存'
      try {
        if (text === committed.value) await repo.discardDraft(key, id)
        else await repo.draft(key, id, base, text)
        drafted.value = text
        issue.value = ''
        return true
      } catch (error) {
        issue.value = failureText(error)
        return false
      } finally { progress.value = '' }
    })
    return write
  }
  function replace(doc: Theme, id = freshId(), base = 0, resumed = false) {
    model.reset(doc)
    fileId.value = id
    revision.value = base
    committed.value = resumed ? '' : model.json
    drafted.value = model.json
    issue.value = ''
    recover.value = undefined
    browsing.value = false
    preview.value = false
  }
  async function newWork(doc = starterTheme()) {
    if (loading.value || saving.value || leaving) return
    if (!await flushDraft()) { message.error(titleProblem.value || issue.value); return }
    if (!authorized.value || leaving) return
    const example = doc.name !== '未命名主题' && doc.name !== '我的盒子'
    if ((dirty.value || revision.value) && model.doc.name) recentNames.add(model.doc.name)
    replace({...doc, name: suggestedName(doc.name || '未命名主题')})
    if (example) {
      committed.value = ''
      drafted.value = ''
      schedule()
    }
  }
  async function open(id: string, draft?: boolean) {
    if (saving.value || !authorized.value) return
    try {
      if (!await flushDraft()) { message.error(titleProblem.value || issue.value); return }
      if (draft === undefined) {
        const state = await refresh()
        const found = state.drafts.find(d => d.id === id)
        if (found) { recover.value = found; return }
      }
      loading.value = true
      const saved = await readWork(session.value, id, !!draft)
      if (!authorized.value) return
      replace(asTheme(saved), saved.id, saved.revision, !!draft)
    } catch (e) { message.error(failureText(e)) }
    finally { loading.value = false }
  }
  async function browse() {
    try {
      if (!await flushDraft()) { message.warning(titleProblem.value || issue.value); return }
      await refresh()
      browsing.value = true
    } catch (error) { message.error(failureText(error)) }
  }
  async function discard(id: string) {
    try {
      await repo.discardDraft(session.value, id)
      if (id === fileId.value) {
        const work = library.value?.works.find(w => w.id === id)
        if (work) {
          const saved = await readWork(session.value, id)
          replace(asTheme(saved), id, saved.revision)
        } else replace(blankTheme())
      }
      await refresh()
      message.success('已删除草稿')
    } catch (e) { message.error(failureText(e)) }
  }
  async function save(asCopy = false) {
    if (!authorized.value || saving.value || loading.value || leaving) return
    if (titleProblem.value) { message.warning(titleProblem.value); return }
    if (!model.doc.name?.trim()) { message.warning('请先填写主题名称'); return }
    model.flush()
    // 在等待远程复核前将最后一笔修改落入本地草稿，关窗或断网不会丢失这次编辑。
    const pending = flushDraft()
    saving.value = true
    const original = fileId.value
    const text = model.json
    const id = asCopy ? freshId() : original
    const content = asCopy ? JSON.stringify({...model.doc, name: suggestedName(model.doc.name.slice(0, 56) + ' 副本')}) : text
    try {
      if (!await pending && !asCopy) { message.error(issue.value); return }
      if (leaving || !authorized.value) return
      const saved = await repo.save(session.value, id, asCopy ? 0 : revision.value, content)
      if (leaving || !authorized.value) return
      const work = asTheme(saved)
      if (work.name) recentNames.add(work.name)
      if (asCopy) {
        const previous = fileId.value
        if (model.json === text) replace(work, saved.id, saved.revision)
        if (previous === original && previous !== fileId.value) {
          // 原草稿仍在原作品下，避免覆盖冲突后丢失工作。
          await refresh().catch(() => undefined)
        }
      } else {
        revision.value = saved.revision
        committed.value = text
        drafted.value = text
      }
      issue.value = ''
      notice.value = ''
      online.value = true
      message.success('作品已保存。回到盒子，打开「我的主题」即可使用')
    } catch (e) {
      message.error(failureText(e), {duration: 5500})
      await refresh().catch(() => undefined)
    } finally {
      saving.value = false
      schedule()
    }
  }
  async function pick(video = false) {
    if (!authorized.value || saving.value) return
    try {
      const ref = await repo.pickAsset(session.value)
      if (!authorized.value || !ref) return
      if (!video && ref.endsWith('.mp4')) { message.warning('图片层与封面请使用图片或 GIF'); return }
      return ref
    } catch (e) { message.error(failureText(e)) }
  }
  async function start() {
    if (leaving || blocked) return
    if (authorized.value) {
      // 重新联网核验不得重开最初请求的作品、覆盖画布或弹出别的草稿。
      try { await refresh(true) } catch (error) { notice.value = failureText(error) }
      return
    }
    loading.value = true
    notice.value = ''
    try {
      const state = await refresh(true)
      if (leaving || blocked) return
      if (!state.online) throw new Error('请联网核验赞助档位后再打开设计器')
      authorized.value = true
      const start = starterTheme()
      replace({...start, name: suggestedName(start.name!)})
      if (state.requested) await open(state.requested)
      else if (state.drafts.length) recover.value = state.drafts[0]
    } catch (e) {
      notice.value = failureText(e)
      authorized.value = false
    } finally { loading.value = false }
  }
  async function closeWindow(revoked = false) {
    leaving = true
    if (revoked) {
      blocked = true
      authorized.value = false
      preview.value = false
      browsing.value = false
      recover.value = undefined
      dialog.destroyAll()
      notice.value = '账号或赞助权益已变更，正在保存草稿并关闭设计器。'
    }
    const stored = discardOnExit || await flushDraft()
    if (blocked) {
      recentNames.clear()
      forgetLibrary()
      library.value = undefined
      model.reset(blankTheme())
    } else if (!stored) {
      leaving = false
      dialog.warning({
        title: '草稿未能保存', content: (titleProblem.value || issue.value) + '。可以返回画布修正，或放弃最后一次未保存的修改。',
        positiveText: '返回画布', negativeText: '放弃并关闭',
        onNegativeClick: () => { discardOnExit = true; Quit() },
      })
    }
    EventsEmit('theme:flushed', stored || blocked)
  }
  function onlineAgain() {
    if (authorized.value && !online.value) void refresh(true).catch(error => { notice.value = failureText(error) })
  }
  function background() { if (document.hidden) void flushDraft() }
  onMounted(() => {
    if ('runtime' in window) {
      stops.push(EventsOn('theme:open', (id: string) => { if (id) void open(id) }),
        EventsOn('theme:close', (revoked: boolean) => { void closeWindow(revoked) }),
        EventsOn('theme:verification', (value: boolean, text: string) => { online.value = value; notice.value = text }))
    }
    window.addEventListener('online', onlineAgain)
    document.addEventListener('visibilitychange', background)
    void start()
  })
  onBeforeUnmount(() => {
    window.removeEventListener('online', onlineAgain)
    document.removeEventListener('visibilitychange', background)
    window.clearTimeout(timer)
    stops.forEach(stop => stop?.())
  })
  return reactive({authorized, loading, saving, online, notice, session, library, fileId, revision, dirty, issue, status, titleProblem,
    browsing, recover, preview, visit, showPreview, start, refresh, newWork, open, save, pick, browse, discard, quit: Quit})
}

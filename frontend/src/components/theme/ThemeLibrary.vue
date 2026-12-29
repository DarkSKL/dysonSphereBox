<script setup lang="ts">
import {computed, defineAsyncComponent, onBeforeUnmount, onMounted, ref, shallowRef, watch} from 'vue'
import {useMessage} from 'naive-ui'
import {BookOpen, Check, ChevronRight, CircleAlert, CirclePlus, CloudOff, Ellipsis, Eye, FileJson2,
  FolderOpen, History, ImagePlus, Layers, Monitor, Palette, PenTool, RefreshCw, Search, Upload, X} from '@lucide/vue'
import {claimDomFileDrop, hasDraggedFiles, retainWailsFileDrop} from '../../services/wails-file-drop'
import {asTheme, dateOf, failureText, readWork, themeRepository as repo,
  type LibraryState, type Management, type Review, type Summary} from '../../services/theme/theme-repository'
import type {Target, Theme} from '../../services/theme/types'
import {homePage} from '../../services/theme/catalog'
import ThemePreview from './ThemePreview.vue'
import {titleIssue} from '../../services/theme/title-bar'

// =============== 我的主题 ===============
// 说明：两档使用同一个列表、切换和恢复入口。文件先交给 Go 暂存，只有确认按钮才可应用。
// 边界：关闭或切号释放预览，拖入真实文件路径由 Wails 接收。本窗口从不提供画布编辑或作品导出。
const ThemeManual = defineAsyncComponent(() => import('./ThemeManual.vue'))
const props = defineProps<{state?: LibraryState; loading: boolean; error: string; authenticated: boolean; currentPage?: string}>()
const emit = defineEmits<{
  close: []; refresh: [verify: boolean, apply?: boolean]; login: []; sponsor: []; navigate: [target: Target]
}>()
const message = useMessage()
const session = computed(() => props.state?.session ?? '')
const enabled = computed(() => Boolean(session.value && props.state?.level))
const online = computed(() => enabled.value && props.state?.online)
const designer = computed(() => (props.state?.level ?? 0) >= 2)
const works = computed(() => props.state?.works ?? [])
const active = computed(() => props.state?.applied)
const appliedWork = computed(() => works.value.find(w => w.id === active.value?.id))
const query = ref('')
const filtered = computed(() => works.value.filter(w => w.name.toLowerCase().includes(query.value.trim().toLowerCase())))
const manual = ref(false)
const busy = ref(false)
const dragging = ref(false)
const error = ref('')
const editor = ref<{operation: Management; item?: Summary}>()
const title = ref('')
const ticket = shallowRef<Review>()
const preview = shallowRef<Theme>()
const history = shallowRef<{work: Summary; entries: Summary[]}>()
const restoring = ref<number>()
const reviewing = shallowRef<Summary>()
const replacing = shallowRef<{work: Summary; choices: {label: string; value: string}[]; warning: string}>()
const scope = ref('')
const initial = ref('')
let releaseDrop: (() => void) | undefined
let releaseClaim: (() => void) | undefined
let alive = true
const verbs: Partial<Record<Management, string>> = {create: '新建主题', rename: '重命名', copy: '复制主题', delete: '删除主题'}
const displayMode = computed(() => manual.value ? '主题编写手册' : preview.value ? '预览主题' : '我的主题')
const subtitle = computed(() => enabled.value ? (designer.value ? '文件导入与独立设计器' : '文件导入') : '个人主题库')

async function perform(job: () => Promise<void>) {
  if (busy.value) return
  busy.value = true
  error.value = ''
  try { await job() }
  catch (e) {
    error.value = failureText(e)
    if (alive) emit('refresh', false)
  } finally { busy.value = false }
}
function done(text: string, apply = false) {
  emit('refresh', false, apply)
  message.success(text)
  if (apply) emit('close')
}
function openEdit(operation: Management, item?: Summary) {
  error.value = ''
  editor.value = {operation, item}
  title.value = item ? (operation === 'copy' ? item.name.slice(0, 54) + ' 副本' : item.name) : ''
}
function manage(operation: Management, item?: Summary) {
  void perform(async () => {
    await repo.manage(session.value, operation, item, title.value.trim())
    editor.value = undefined
    const apply = operation === 'apply' || operation === 'reset'
    done(apply ? (item ? '已应用「' + item.name + '」' : '已恢复官方界面') : '个人主题库已更新', apply)
  })
}

// =============== 预览票据 ===============
// 列表中已有的正式作品允许离线直接切换。新导入、重新载入和更换背景统一预览后提交。
async function showReview(result: Review) {
  if (!result.ticket) return
  if (!alive) { await repo.discardReview(session.value, result.ticket); return }
  ticket.value = result
  preview.value = asTheme(result)
}
function inspect(item?: Summary, path = '') {
  if (!online.value) return
  void perform(async () => {
    reviewing.value = item
    await showReview(await repo.inspect(session.value, path, item?.id ?? '', item?.revision ?? 0))
  })
}
async function pickBackground(item?: Summary, page = '') {
  const result = await repo.changeBackground(session.value, item?.id ?? '', item?.revision ?? 0, page)
  if (!result.ticket) return
  reviewing.value = item
  initial.value = page
  replacing.value = undefined
  await showReview(result)
}
function background(item?: Summary) {
  if (!designer.value || !online.value) return
  void perform(async () => {
    if (!item) return pickBackground()
    const file = await readWork(session.value, item.id)
    const doc = asTheme(file)
    const work = {...item, revision: file.revision} as Summary
    const pages = doc.pages ?? []
    const newer = active.value?.id === item.id && active.value.revision !== file.revision
    const hasDraft = props.state?.drafts.some(d => d.id === item.id)
    if (!pages.length && !newer && !hasDraft) return pickBackground(work)
    const current = item.id === active.value?.id && pages.find(page => page.id === props.currentPage)
    const suggested = current || homePage(doc)
    scope.value = suggested?.background ? suggested.id : ''
    replacing.value = {
      work,
      choices: [
        {label: '全局背景（不覆盖单独设置的页面）', value: ''},
        ...pages.map(page => ({label: '仅此页 · ' + page.title, value: page.id})),
      ],
      warning: [newer ? '确认后会一并应用已保存的新版。' : '', hasDraft ? '未保存的草稿将单独保留。' : ''].join(''),
    }
  })
}
function savedPreview(item: Summary) {
  void perform(async () => {
    reviewing.value = item
    const file = await readWork(session.value, item.id)
    reviewing.value = {...item, revision: file.revision} as Summary
    preview.value = asTheme(file)
  })
}
function showHistory(item: Summary) {
  void perform(async () => {
    const entries = await repo.history(session.value, item.id)
    if (alive) history.value = {work: item, entries}
  })
}
function inspectHistory(item: Summary, version: number) {
  void perform(async () => {
    const review = await repo.revision(session.value, item.id, item.revision, version)
    reviewing.value = item
    restoring.value = version
    await showReview(review)
  })
}
function discard() {
  const pending = ticket.value
  ticket.value = undefined
  preview.value = undefined
  reviewing.value = undefined
  initial.value = ''
  restoring.value = undefined
  error.value = ''
  if (pending) void repo.discardReview(session.value, pending.ticket).catch(() => undefined)
}
function relink(path: string) {
  void perform(async () => {
    if (ticket.value) await showReview(await repo.relink(session.value, ticket.value.ticket, path))
  })
}
function confirm() {
  const pending = ticket.value
  if (!pending?.ticket || pending.missing?.length) return
  if (!preview.value) return
  const problem = titleIssue(preview.value)
  if (problem) { error.value = problem; return }
  void perform(async () => {
    await repo.applyReview(session.value, pending.ticket)
    ticket.value = undefined
    done('主题已保存并应用', true)
  })
}
function launch(item?: Summary) {
  void perform(async () => {
    await repo.startDesigner(session.value, item?.id ?? '')
    message.success('已请求打开独立设计器')
  })
}
function close() {
  if (busy.value) return
  if (manual.value) { manual.value = false; return }
  if (preview.value) { discard(); return }
  if (editor.value || replacing.value) { editor.value = undefined; replacing.value = undefined; error.value = ''; return }
  if (history.value) { history.value = undefined; error.value = ''; return }
  emit('close')
}
function options(w: Summary) {
  return [
    {key: 'copy', label: '复制主题'}, {key: 'rename', label: '重命名'},
    {key: 'import', label: w.imported ? '重新导入' : '从文件替换'},
    ...(designer.value ? [{key: 'background', label: '更换背景'}] : []),
    ...(w.revision > 1 ? [{key: 'history', label: '历史版本'}] : []),
    {key: 'delete', label: '删除主题'},
  ]
}
function more(key: string, item: Summary) {
  if (key === 'import') return inspect(item)
  if (key === 'background') return background(item)
  if (key === 'history') return showHistory(item)
  openEdit(key as Management, item)
}
function drop(event: DragEvent) {
  dragging.value = false
  if (!hasDraggedFiles(event)) return
  event.preventDefault()
  releaseClaim?.()
  releaseClaim = claimDomFileDrop(event, ({paths}) => {
    if (!alive || !online.value || busy.value || preview.value || replacing.value || editor.value || manual.value || history.value) return
    if (paths.length !== 1 || !/\.json$/i.test(paths[0])) { error.value = '请拖入一个本地 JSON 文件，或点「导入文件」选择。'; return }
    inspect(undefined, paths[0])
  })
}
watch(() => props.state?.level, level => {
  if (!level) discard()
  if (!level || level < 2) replacing.value = undefined
})
onMounted(() => { releaseDrop = retainWailsFileDrop() })
onBeforeUnmount(() => { alive = false; discard(); releaseClaim?.(); releaseDrop?.() })
</script>

<template>
  <!-- ~ 固定主题入口与关闭路径独立于用户图层，所有操作仅针对当前账号 -->
  <!-- 当前版本的 Naive UI 以首个 div 定位弹窗焦点范围，保留该根节点以支持键盘操作和文本输入。 -->
  <n-modal :show="true" :mask-closable="!busy" :close-on-esc="!busy" @update:show="value => !value && close()">
    <div class="library" role="dialog" aria-modal="true" :aria-label="displayMode" :class="{expanded: manual || preview}"
      @dragover.prevent="dragging = !!online && hasDraggedFiles($event)" @dragleave.self="dragging = false" @drop="drop">
      <header class="library-head">
        <Palette :size="20" :stroke-width="1.7" /><h2>我的主题</h2>
        <span class="subtitle">{{ subtitle }}</span>
        <span v-if="enabled && !online" class="offline"><CloudOff :size="14" />离线可切换</span>
        <div class="filler" />
        <n-button v-if="!manual && !preview && !history" quaternary size="small" @click="manual = true">
          <template #icon><BookOpen :size="16" /></template>主题编写手册
        </n-button>
        <button type="button" aria-label="关闭" :disabled="busy" class="close" @click="close"><X :size="18" /></button>
      </header>
      <div v-if="!manual && (error || props.error || state?.notice)" class="alert" role="status">
        <CircleAlert :size="16" /><span>{{ error || props.error || state?.notice }}</span>
        <n-button v-if="!preview" text size="tiny" :disabled="busy || loading" @click="emit('refresh', true)">重新核验</n-button>
      </div>
      <ThemeManual v-if="manual" @back="manual = false" />
      <template v-else-if="preview">
        <div v-if="ticket?.missing?.length" class="missing">
          <strong>以下素材需要补齐</strong>
          <div v-for="path of ticket.missing" :key="path">
            <code>{{ path }}</code><n-button size="tiny" :loading="busy" @click="relink(path)">补选</n-button>
          </div>
        </div>
        <div class="preview-fit">
          <ThemePreview :theme="preview" :version="state?.appVersion" :initial="initial" :media="{session, ticket: ticket?.ticket, work: reviewing?.id}" @back="!busy && discard()">
            <div class="preview-foot">
              <span v-if="restoring">将第 {{ restoring }} 版恢复为最新版本</span>
              <span v-else-if="ticket && reviewing">将替换「{{ reviewing.name }}」</span>
              <n-button :disabled="busy" size="small" @click="discard">取消</n-button>
              <n-button v-if="ticket" type="primary" size="small" :loading="busy"
                :disabled="!!ticket.missing?.length || !online" @click="confirm">确认应用</n-button>
              <n-button v-else-if="reviewing" type="primary" size="small" :loading="busy" @click="manage('apply', reviewing)">应用主题</n-button>
            </div>
          </ThemePreview>
        </div>
      </template>
      <template v-else-if="history && enabled">
        <!-- ~ 旧版纳入相同的预览确认流程，绝不直接覆盖 -->
        <div class="manage">
          <History :size="17" /><strong>历史版本</strong>
          <span class="history-title" :title="history.work.name">{{ history.work.name }}</span>
          <span class="filler" />
          <n-button size="small" :disabled="busy" @click="close">返回主题库</n-button>
        </div>
        <div class="works">
          <div v-for="version in history.entries" :key="version.revision" class="work">
            <div class="work-info">
              <h3>第 {{ version.revision }} 版　{{ version.name }}</h3>
              <span>{{ dateOf(version.updated) }} 保存</span>
            </div>
            <n-button size="small" :disabled="!online || busy" @click="inspectHistory(history.work, version.revision)">预览并恢复</n-button>
          </div>
          <div v-if="!history.entries.length" class="empty-work">暂无可恢复的版本</div>
        </div>
        <footer>最多保留 10 个旧版本。确认应用后会新增一版，原作品和草稿可继续找回。</footer>
      </template>
      <section v-else-if="!enabled" class="empty-access">
        <Palette :size="40" :stroke-width="1.3" />
        <h3>{{ loading ? '正在核验主题权益' : authenticated ? '定制你的盒子' : '登录后使用个人主题库' }}</h3>
        <p>第一档赞助起可编写并导入主题，第二档起还可使用独立设计器。两种方式可修改的内容相同。</p>
        <n-button v-if="!loading" type="primary" @click="authenticated ? emit('sponsor') : emit('login')">
          {{ authenticated ? '查看赞助档位' : '打开账号窗口' }}
        </n-button>
      </section>
      <template v-else>
        <!-- ~ 列表与仅限本机的管理操作 -->
        <div v-if="replacing" class="manage background-target">
          <div class="work-info">
            <h3>更换「{{ replacing.work.name }}」的背景</h3>
            <span v-if="replacing.warning">{{ replacing.warning }}</span>
          </div>
          <n-select v-model:value="scope" aria-label="背景范围" size="small" :options="replacing.choices"
            :disabled="busy" style="width: 280px" />
          <n-button size="small" :disabled="busy" @click="close">取消</n-button>
          <n-button size="small" type="primary" :disabled="!online" :loading="busy"
            @click="perform(() => pickBackground(replacing?.work, scope))">选择图片或视频</n-button>
        </div>
        <div v-else class="library-tools" :inert="!!editor">
          <n-button type="primary" size="small" :disabled="!online || busy" @click="inspect()">
            <template #icon><Upload :size="15" /></template>导入文件
          </n-button>
          <n-button size="small" :disabled="!online || busy" @click="openEdit('create')">
            <template #icon><CirclePlus :size="15" /></template>新建
          </n-button>
          <n-button v-if="designer" size="small" :disabled="!online || busy" @click="background(appliedWork)">
            <template #icon><ImagePlus :size="15" /></template>更换背景
          </n-button>
          <n-button v-if="designer" size="small" :disabled="!online || busy" @click="launch()">
            <template #icon><PenTool :size="15" /></template>打开设计器
          </n-button>
          <div class="filler" />
          <n-input v-if="works.length" v-model:value="query" size="small" clearable placeholder="查找主题" aria-label="查找主题" class="find-work">
            <template #prefix><Search :size="15" /></template>
          </n-input>
          <n-button size="small" quaternary :loading="loading" :disabled="busy" title="刷新作品和权益" @click="emit('refresh', true)">
            <template #icon><RefreshCw :size="15" /></template>
          </n-button>
        </div>
        <form v-if="editor" class="manage" @submit.prevent="manage(editor.operation, editor.item)">
          <strong>{{ verbs[editor.operation] }}</strong>
          <span v-if="editor.operation === 'delete'">确定删除「{{ editor.item?.name }}」及其草稿和历史版本？{{ editor.item?.id === active?.id ? '将恢复官方界面。' : '' }}</span>
          <n-input v-else v-model:value="title" :maxlength="60" size="small" placeholder="主题名称" autofocus clearable style="max-width:360px" />
          <div class="filler" />
          <n-button size="small" :disabled="busy" @click="close">取消</n-button>
          <n-button size="small" attr-type="submit" :type="editor.operation === 'delete' ? 'error' : 'primary'"
            :disabled="editor.operation !== 'delete' && !title.trim()" :loading="busy">{{ editor.operation === 'delete' ? '确认删除' : '确定' }}</n-button>
        </form>
        <div class="works" :inert="!!editor || !!replacing">
          <div class="work" :class="{current: !active}">
            <Monitor :size="22" :stroke-width="1.5" />
            <div class="work-info"><h3>官方默认</h3><span>盒子原有页面与导航</span></div>
            <span v-if="!active" class="current-flag"><Check :size="15" />使用中</span>
            <n-button v-else size="small" :disabled="busy" @click="manage('reset')">恢复官方界面</n-button>
          </div>
          <div v-for="work in filtered" :key="work.id" class="work" :class="{current: active?.id === work.id}">
            <component :is="work.imported ? FileJson2 : Layers" :size="21" :stroke-width="1.55" />
            <div class="work-info">
              <h3 :title="work.name">{{ work.name }}</h3>
              <span>{{ work.imported ? '文件导入' : '本地作品' }}　{{ dateOf(work.updated) }} 更新</span>
            </div>
            <span v-if="active?.id === work.id" class="current-flag"><Check :size="15" />使用中</span>
            <n-button size="small" quaternary :disabled="busy" @click="savedPreview(work)">
              <template #icon><Eye :size="15" /></template>预览
            </n-button>
            <n-button v-if="designer" size="small" quaternary :disabled="!online || busy" @click="launch(work)">在设计器打开</n-button>
            <n-button v-if="active?.id !== work.id || active.revision !== work.revision" size="small" secondary
              :disabled="busy" @click="manage('apply', work)">{{ active?.id === work.id ? '应用新版' : '使用' }}</n-button>
            <n-dropdown trigger="click" :options="options(work)" @select="key => more(key, work)">
              <n-button size="small" quaternary :disabled="!online || busy" :aria-label="work.name + '更多操作'">
                <template #icon><Ellipsis :size="17" /></template>
              </n-button>
            </n-dropdown>
          </div>
          <div v-if="!works.length" class="empty-work">
            <FolderOpen :size="36" :stroke-width="1.3" /><h3>从一份主题文件开始</h3>
            <p>将 theme.json 拖到这里，或从手册复制一份可运行的示例。</p>
            <button class="manual-link" @click="manual = true">查看编写手册 <ChevronRight :size="14" /></button>
          </div>
          <p v-else-if="!filtered.length" class="empty-work">没有找到匹配的主题</p>
        </div>
        <footer>
          <span>已保存 {{ works.length }} 套</span>
          <span>{{ busy ? '正在处理…' : online ? '可拖入 JSON 文件，预览确认后再应用' : '已保存的主题可以离线使用' }}</span>
        </footer>
      </template>
      <div v-if="dragging && !manual && !preview && !history" class="drop-zone"><Upload :size="26" />松开以预览主题文件</div>
    </div>
  </n-modal>
</template>

<style scoped lang="scss">
.library {
  box-sizing: border-box; position: relative; display: flex; flex-direction: column; background: var(--ds-bg-panel-elevated);
  color: var(--ds-text-primary); border: 1px solid var(--ds-border-default); border-radius: 6px; overflow: hidden;
  width: min(870px, 92vw); height: min(620px, 84vh); box-shadow: 0 12px 60px #0003;
  &.expanded { width: min(1380px, 94vw); height: 91vh; }
}
.library-head, .library-tools, footer, .work, .current-flag, .offline, .preview-foot, .manage, .alert, .missing div {
  display: flex; align-items: center; gap: 9px;
}
.library-head, .library-tools, footer, .manage, .alert { flex: none; padding: 14px 22px; border-bottom: 1px solid var(--ds-border-subtle); }
.library-head h2 { font-size: 17px; font-weight: 600; margin: 0 6px 0 0; }
.library-head span, footer, .work-info span, .offline, .preview-foot span { font-size: 12px; color: var(--ds-text-muted); }
.filler { flex: 1; }
.find-work { width: 158px; }
.close { display: grid; place-items: center; width: 28px; height: 28px; cursor: pointer; border-radius: 3px; &:hover { background: var(--ds-hover-bg); } }
.alert, .manage { font-size: 13px; background: var(--ds-hover-bg); }
.alert { max-height: 110px; overflow: auto; align-items: flex-start; span { white-space: pre-line; overflow-wrap: anywhere; flex: 1; user-select: text; } }
.manage { strong { flex: none; } }
.history-title { max-width: 60%; text-overflow: ellipsis; white-space: nowrap; overflow: hidden; }
.works { flex: 1; min-height: 0; overflow-y: auto; }
.work {
  gap: 12px; min-height: 74px; padding: 12px 22px; box-sizing: border-box; border-bottom: 1px solid var(--ds-border-subtle);
  &.current { background: color-mix(in srgb,var(--ds-brand) 5%,transparent); box-shadow: inset 3px 0 var(--ds-brand); }
  > svg { flex: none; color: var(--ds-text-secondary); }
}
.work-info { flex: 1; min-width: 0; h3 { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: 14px; font-weight: 600; margin: 0 0 3px; } }
.current-flag { color: var(--ds-brand); font-size: 12px; gap: 4px; }
.empty-access, .empty-work, .drop-zone {
  flex: 1; display: flex; flex-direction: column; align-items: center; justify-content: center; gap: 12px; padding: 38px;
  color: var(--ds-text-muted); text-align: center;
  h3 { margin: 0; font-size: 17px; font-weight: 600; color: var(--ds-text-primary); }
  p { max-width: 410px; margin: 0 0 10px; line-height: 1.8; font-size: 13px; }
}
.empty-work { padding: 64px 24px; }
.manual-link { display: flex; align-items: center; gap: 6px; color: var(--ds-brand); font-size: 13px; cursor: pointer; }
footer { justify-content: space-between; padding-block: 12px; border-top: 1px solid var(--ds-border-subtle); border-bottom: none; }
.preview-fit { flex: 1; min-height: 0; }
.preview-foot { flex-shrink: 0; }
.missing { padding: 12px 22px; overflow: auto; max-height: 140px; font-size: 13px; background: var(--ds-hover-bg);
  div { justify-content: space-between; padding: 4px 0; } code { overflow-wrap: anywhere; user-select: text; } }
.drop-zone { position: absolute; inset: 10px; background: var(--ds-bg-panel); border: 1px dashed var(--ds-brand); pointer-events: none; }
// 1024 × 768 的窗口放大到 200% 后只剩 512 × 384 逻辑像素。让工具换行，保留搜索和独立的恢复入口。
@media (max-width: 750px) {
  .library-head, .library-tools, footer, .work, .manage, .alert, .missing { padding: 8px 12px; gap: 6px; }
  .library-tools, .manage { flex-wrap: wrap; }
  .library-tools .filler { display: none; }
  .find-work { flex: 1 0 118px; min-width: 0; }
  .subtitle { display: none; }
  .work { min-height: 58px; }
  .work-info span { display: block; overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }
  .manage .work-info { flex-basis: 100%; }
  .manage :deep(.n-select), .manage :deep(.n-input) { min-width: 0; flex: 1; }
  .empty-work, .empty-access { padding: 14px; gap: 5px; }
  .empty-access { overflow: auto; justify-content: safe center; }
  .alert, .missing { max-height: 22vh; }
}
@media (max-width: 620px) {
  .library { width: 96vw; height: 94vh; }
  .library-head { padding-block: 5px; }
  .library-head h2 { font-size: 15px; }
  .work { flex-wrap: wrap; }
  .work-info { flex-basis: 128px; }
  .work > svg { display: none; }
  .work .current-flag { white-space: nowrap; }
  .work :deep(.n-button) { padding-inline: 6px; }
  .manage > span { flex-basis: 100%; }
  footer { padding-block: 6px; }
}
@media (max-height: 460px) {
  .library-tools:has(+ form.manage), .library-head:has(~ .preview-fit) { display: none; }
  .alert, .missing { max-height: 18vh; }
}
</style>
